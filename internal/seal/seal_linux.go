//go:build linux

package seal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// outer runs the command's inner part in a user namespace of its own, with
// CAP_SYS_ADMIN there (as an ambient capability, so it outlives the exec),
// and a mount namespace of its own; it waits for it and passes on how it
// ended.
func outer(spec string, argv []string, stderr io.Writer) int {
	// The death signal goes with the thread that started the child.
	runtime.LockOSThread()
	uid, gid := os.Getuid(), os.Getgid()
	cmd := exec.Command("/proc/self/exe", append([]string{innerCommand, spec, "--"}, argv...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:                 syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS,
		UidMappings:                []syscall.SysProcIDMap{{ContainerID: uid, HostID: uid, Size: 1}},
		GidMappings:                []syscall.SysProcIDMap{{ContainerID: gid, HostID: gid, Size: 1}},
		GidMappingsEnableSetgroups: false,
		AmbientCaps:                []uintptr{unix.CAP_SYS_ADMIN},
		Pdeathsig:                  syscall.SIGKILL,
	}
	// Signals reach the command themselves (collie-kill signals the whole
	// session): this process only waits for it to end. Caught, not
	// ignored, so that the command gets them as usual.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stderr, "collie seal: the container doesn't let Collie make a user namespace, which sealing the agent off needs: %v\n", err)
		return 125
	}
	err := cmd.Wait()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ee):
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ee.ExitCode()
	default:
		fmt.Fprintf(stderr, "collie seal: %v\n", err)
		return 125
	}
}

// inner makes the view, restricts itself and runs the command.
func inner(s Spec, argv []string, stderr io.Writer) int {
	// Landlock and the capabilities are the thread's: the exec must come
	// from this one.
	runtime.LockOSThread()
	fail := func(err error) int {
		fmt.Fprintf(stderr, "collie seal: %v\n", err)
		return 125
	}
	if err := makeView(s); err != nil {
		return fail(err)
	}
	if err := restrict(); err != nil {
		return fail(err)
	}
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return fail(err)
	}
	return fail(unix.Exec(path, argv, gitConfigEnv(os.Environ(), s.GitConfig)))
}

// openNoLinks opens path (O_PATH) without following a symbolic link in it
// anywhere: what an agent can change could otherwise send the view
// elsewhere.
func openNoLinks(dirfd int, path string) (int, error) {
	return unix.Openat2(dirfd, path, &unix.OpenHow{
		Flags:   unix.O_PATH | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
}

func fdPath(fd int) string { return fmt.Sprintf("/proc/self/fd/%d", fd) }

func isDir(fd int) bool {
	var st unix.Stat_t
	return unix.Fstat(fd, &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFDIR
}

// source is a kept file or folder, opened before anything covers it.
type source struct {
	Keep
	fd int
}

func makeView(s Spec) error {
	// What happens here stays here.
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return fmt.Errorf("make the mounts private: %w", err)
	}
	var opened []int
	defer func() {
		for _, fd := range opened {
			unix.Close(fd)
		}
	}()
	home, err := openNoLinks(unix.AT_FDCWD, s.Home)
	if err != nil {
		return fmt.Errorf("open the home %s: %w", s.Home, err)
	}
	opened = append(opened, home)
	if !isDir(home) {
		return fmt.Errorf("the home %s isn't a folder", s.Home)
	}
	tmp := -1
	if s.Tmp != "" {
		if tmp, err = openNoLinks(unix.AT_FDCWD, s.Tmp); err != nil {
			return fmt.Errorf("open %s: %w", s.Tmp, err)
		}
		opened = append(opened, tmp)
		if !isDir(tmp) {
			return fmt.Errorf("%s isn't a folder", s.Tmp)
		}
	}
	// Outer ones first: one inside another goes into it.
	keeps := slices.Clone(s.Keep)
	slices.SortStableFunc(keeps, func(a, b Keep) int { return strings.Count(a.Path, "/") - strings.Count(b.Path, "/") })
	var srcs []source
	for _, k := range keeps {
		if k.MakeDir {
			if err := mkdirNoLinks(k.Path); err != nil {
				return fmt.Errorf("make %s: %w", k.Path, err)
			}
		}
		fd, err := openNoLinks(unix.AT_FDCWD, k.Path)
		switch {
		case (errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ELOOP)) && !k.Need:
			// Left out (hidden), also if it is reached through a link.
			continue
		case errors.Is(err, unix.ELOOP):
			return fmt.Errorf("%s is or goes through a symbolic link", k.Path)
		case err != nil:
			return fmt.Errorf("open %s: %w", k.Path, err)
		}
		opened = append(opened, fd)
		srcs = append(srcs, source{k, fd})
	}
	var shows []int
	for _, sh := range s.Show {
		fd, err := openNoLinks(unix.AT_FDCWD, sh.From)
		if err != nil {
			return fmt.Errorf("open %s: %w", sh.From, err)
		}
		opened = append(opened, fd)
		if !isDir(fd) {
			return fmt.Errorf("%s isn't a folder", sh.From)
		}
		shows = append(shows, fd)
	}

	// The hidden folders: an empty file system on each (one inside
	// another is hidden with it).
	var hides []string
	for _, h := range slices.Sorted(slices.Values(s.Hide)) {
		if slices.ContainsFunc(hides, func(o string) bool { return within(h, o) }) {
			continue
		}
		if _, err := os.Lstat(h); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := unix.Mount("tmpfs", h, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=0755,size=1m"); err != nil {
			return fmt.Errorf("hide %s: %w", h, err)
		}
		hides = append(hides, h)
	}
	if err := unix.Mount(fdPath(home), s.HomeAt, "", unix.MS_BIND, ""); err != nil {
		return fmt.Errorf("put the home in place: %w", err)
	}
	for i, sh := range s.Show {
		at, err := openNoLinks(unix.AT_FDCWD, sh.At)
		if err != nil {
			return fmt.Errorf("open %s: %w", sh.At, err)
		}
		err = unix.Mount(fdPath(shows[i]), fdPath(at), "", unix.MS_BIND, "")
		unix.Close(at)
		if err != nil {
			return fmt.Errorf("show %s at %s: %w", sh.From, sh.At, err)
		}
	}
	for _, src := range srcs {
		if err := put(src); err != nil {
			return err
		}
	}
	if tmp >= 0 {
		for _, d := range []string{"/tmp", "/var/tmp"} {
			if _, err := os.Lstat(d); err != nil {
				continue
			}
			if err := unix.Mount(fdPath(tmp), d, "", unix.MS_BIND, ""); err != nil {
				return fmt.Errorf("put %s in place: %w", d, err)
			}
		}
	}
	if s.Shm {
		if _, err := os.Lstat("/dev/shm"); err == nil {
			if err := unix.Mount("tmpfs", "/dev/shm", "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=1777"); err != nil {
				return fmt.Errorf("make /dev/shm: %w", err)
			}
		}
	}
	// Now that what they show is in them.
	for _, h := range hides {
		if err := readOnly(h); err != nil {
			return fmt.Errorf("make %s read-only: %w", h, err)
		}
	}
	if err := unix.Chdir(s.Dir); err != nil {
		return fmt.Errorf("go to %s: %w", s.Dir, err)
	}
	return nil
}

// put mounts a kept file or folder at its path in the view.
func put(src source) error {
	dir := isDir(src.fd)
	target, err := makeTarget(src.Path, dir)
	if err != nil {
		return fmt.Errorf("make room for %s: %w", src.Path, err)
	}
	defer unix.Close(target)
	if err := unix.Mount(fdPath(src.fd), fdPath(target), "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return fmt.Errorf("put %s in place: %w", src.Path, err)
	}
	if src.ReadOnly {
		if err := readOnly(src.Path); err != nil {
			return fmt.Errorf("make %s read-only: %w", src.Path, err)
		}
	}
	return nil
}

// makeTarget opens what a kept file or folder is mounted on in the view,
// making it (and the folders it is in) if it isn't there.
func makeTarget(path string, dir bool) (int, error) {
	fd, err := openNoLinks(unix.AT_FDCWD, path)
	if err == nil {
		if isDir(fd) != dir {
			unix.Close(fd)
			return -1, errors.New("a file is where a folder goes, or the other way round")
		}
		return fd, nil
	}
	if !errors.Is(err, unix.ENOENT) {
		return -1, err
	}
	parent := filepath.Dir(path)
	if err := mkdirNoLinks(parent); err != nil {
		return -1, err
	}
	pfd, err := openNoLinks(unix.AT_FDCWD, parent)
	if err != nil {
		return -1, err
	}
	defer unix.Close(pfd)
	name := filepath.Base(path)
	if dir {
		err = unix.Mkdirat(pfd, name, 0o700)
	} else {
		var f int
		if f, err = unix.Openat(pfd, name, unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_WRONLY|unix.O_CLOEXEC, 0o600); err == nil {
			unix.Close(f)
		}
	}
	if err != nil && !errors.Is(err, unix.EEXIST) {
		return -1, err
	}
	return openNoLinks(pfd, name)
}

// mkdirNoLinks makes the folder path and those it is in, as needed,
// without following a symbolic link.
func mkdirNoLinks(path string) error {
	fd, err := openNoLinks(unix.AT_FDCWD, path)
	if err == nil {
		defer unix.Close(fd)
		if !isDir(fd) {
			return fmt.Errorf("%s isn't a folder", path)
		}
		return nil
	}
	if !errors.Is(err, unix.ENOENT) || path == "/" {
		return err
	}
	if err := mkdirNoLinks(filepath.Dir(path)); err != nil {
		return err
	}
	pfd, err := openNoLinks(unix.AT_FDCWD, filepath.Dir(path))
	if err != nil {
		return err
	}
	defer unix.Close(pfd)
	if err := unix.Mkdirat(pfd, filepath.Base(path), 0o755); err != nil && !errors.Is(err, unix.EEXIST) {
		return err
	}
	return nil
}

// readOnly makes the mount at path read-only. Flags the namespace can't
// clear (those of the container's mounts) are kept.
func readOnly(path string) error {
	fd, err := openNoLinks(unix.AT_FDCWD, path)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var st unix.Statfs_t
	if err := unix.Fstatfs(fd, &st); err != nil {
		return err
	}
	flags := uintptr(unix.MS_BIND | unix.MS_REMOUNT | unix.MS_RDONLY)
	for bit, ms := range map[int64]uintptr{
		unix.ST_NOSUID: unix.MS_NOSUID, unix.ST_NODEV: unix.MS_NODEV, unix.ST_NOEXEC: unix.MS_NOEXEC,
		unix.ST_NOATIME: unix.MS_NOATIME, unix.ST_NODIRATIME: unix.MS_NODIRATIME, unix.ST_RELATIME: unix.MS_RELATIME,
	} {
		if int64(st.Flags)&bit != 0 {
			flags |= ms
		}
	}
	return unix.Mount("", fdPath(fd), "", flags, "")
}

// restrict puts this thread in a Landlock domain (which keeps it from
// what the container's other processes have, see the package doc) and
// drops its capabilities. The exec that follows passes both on.
func restrict() error {
	abi, _, e := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if e != 0 || int(abi) < 1 {
		return errors.New("Landlock isn't available here (it needs Linux 5.13 or later, with Landlock enabled), and without it Collie can't keep the agent from the container's other processes")
	}
	// The file system rules allow everything: the view is what limits
	// it. Handling a file system access is what makes the domain keep the
	// command from mounting.
	attr := unix.LandlockRulesetAttr{Handled_access_fs: unix.LANDLOCK_ACCESS_FS_EXECUTE}
	size := unsafe.Sizeof(attr.Handled_access_fs)
	if abi >= 6 {
		// No signals to processes outside it, and no connecting to the
		// abstract UNIX sockets they listen on.
		attr.Scoped = unix.LANDLOCK_SCOPE_SIGNAL | unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
		// (Up to there: the fields after it are of later ABIs.)
		size = unsafe.Offsetof(attr.Scoped) + unsafe.Sizeof(attr.Scoped)
	}
	rs, _, e := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), size, 0)
	if e != 0 {
		return fmt.Errorf("make a Landlock ruleset: %w", e)
	}
	defer unix.Close(int(rs))
	root, err := unix.Open("/", unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(root)
	rule := unix.LandlockPathBeneathAttr{Allowed_access: unix.LANDLOCK_ACCESS_FS_EXECUTE, Parent_fd: int32(root)}
	if _, _, e := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, rs, unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); e != 0 {
		return fmt.Errorf("add a Landlock rule: %w", e)
	}
	// Nothing it runs gains privileges (setuid or file capabilities).
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("set no_new_privs: %w", err)
	}
	if _, _, e := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, rs, 0, 0); e != 0 {
		return fmt.Errorf("enter the Landlock domain: %w", e)
	}
	if err := unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0); err != nil {
		return fmt.Errorf("drop the ambient capabilities: %w", err)
	}
	var none [2]unix.CapUserData
	if err := unix.Capset(&unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}, &none[0]); err != nil {
		return fmt.Errorf("drop the capabilities: %w", err)
	}
	return nil
}
