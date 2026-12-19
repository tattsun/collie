// Package workfs lets people browse the folders agents work in (a
// project's folder, a session's worktree), download from them, add files
// to them, and edit, rename and delete what is there.
//
// Agents can write everything in those folders, symlinks included, and
// can swap what is there while Collie works. Collie reads and writes them
// as the server's user, so everything here goes through an os.Root of the
// folder, which no link leads out of; nothing waits on a FIFO or reads a
// device; and a file is added by renaming a new one into place, never by
// writing through what is there; a link is deleted or renamed itself,
// never what it leads to.
//
// os.Root follows links one path component at a time, which an agent can
// make slow (long chains of long links). Each call costs at most that
// much, so what calls it for many entries has a time budget (a listing)
// or doesn't follow links at all (a zip, which walks its folders by their
// file descriptors).
package workfs

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// Limits (variables, so that tests can lower them).
var (
	// MaxEntries is how many entries of a folder a listing holds.
	MaxEntries = 5000
	// MaxUpload is the largest file that can be added.
	MaxUpload int64 = 2 << 30
	// MaxZipFiles, MaxZipBytes and MaxZipDepth (folders in folders)
	// bound a folder downloaded as a zip.
	MaxZipFiles       = 50000
	MaxZipBytes int64 = 4 << 30
	MaxZipDepth       = 100
	// linkBudget is how long a listing spends finding where its links
	// lead; those left over are listed as leading nowhere.
	linkBudget = 2 * time.Second
)

var (
	ErrBadPath  = errors.New("not a path inside the folder")
	ErrBadName  = errors.New("file and folder names can't be empty, \".\" or \"..\", contain \"/\" or control characters, or be longer than 255 bytes")
	ErrExists   = errors.New("a file with this name is already there")
	ErrIsDir    = errors.New("a folder with this name is already there")
	ErrNotDir   = errors.New("not a folder")
	ErrNotFile  = errors.New("not a regular file")
	ErrTooBig   = fmt.Errorf("files can be up to %d GB", MaxUpload>>30)
	ErrZipLarge = fmt.Errorf("this folder is too large to download as a zip (more than %d files or %d GB); download its subfolders or files instead", MaxZipFiles, MaxZipBytes>>30)
	ErrZipDeep  = fmt.Errorf("this folder has folders nested more than %d deep, too many to download as a zip; download its subfolders instead", MaxZipDepth)
	ErrGit      = errors.New(`".git" holds the repository, so it can't be deleted or renamed here`)
	ErrInto     = errors.New("a folder can't be moved into itself")
	ErrChanged  = errors.New("the file changed since it was opened")
	ErrLink     = errors.New("this is a link: edit the file it leads to instead")
)

// Clean turns a path from a request into one relative to the root ("."
// for the root itself), refusing any that leads out of it.
func Clean(p string) (string, error) {
	if strings.IndexByte(p, 0) >= 0 {
		return "", ErrBadPath
	}
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return ".", nil
	}
	c := path.Clean(p)
	if !filepath.IsLocal(c) {
		return "", ErrBadPath
	}
	return c, nil
}

// ValidName reports whether s can name a file or folder people add.
// Hidden names (.env) are fine; "/" and control characters are not.
func ValidName(s string) bool {
	if s == "" || s == "." || s == ".." || len(s) > 255 || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == '/' || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// Entry is one file or folder in a listing.
type Entry struct {
	Name string `json:"name"`
	// Kind is "dir", "file" or "other": a socket, FIFO or device, or a
	// link that leads nowhere or out of the folder.
	Kind string `json:"kind"`
	// Link: a symlink, described by what it leads to.
	Link  bool  `json:"link,omitempty"`
	Size  int64 `json:"size"`
	MTime int64 `json:"mtime"` // Unix milliseconds
}

// Listing is a folder's entries: folders first, then by name.
type Listing struct {
	Path      string  `json:"path"` // "" for the root
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated,omitempty"` // more than MaxEntries
}

func entryOf(name string, fi fs.FileInfo) Entry {
	e := Entry{Name: name, Kind: "other", MTime: fi.ModTime().UnixMilli()}
	switch {
	case fi.IsDir():
		e.Kind = "dir"
	case fi.Mode().IsRegular():
		e.Kind, e.Size = "file", fi.Size()
	}
	return e
}

// openDir opens dir in root as a folder (dir may be a symlink to one in
// the root: os.Root follows those, O_NOFOLLOW or not).
func openDir(root *os.Root, dir string) (*os.File, error) {
	// O_DIRECTORY refuses anything else, and O_NONBLOCK keeps a FIFO
	// swapped in meanwhile from hanging the open.
	f, err := root.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ENOTDIR) {
		return nil, ErrNotDir
	}
	return f, err
}

// List lists dir (from Clean) in root.
func List(ctx context.Context, root *os.Root, dir string) (Listing, error) {
	l := Listing{Path: dir, Entries: []Entry{}}
	if dir == "." {
		l.Path = ""
	}
	f, err := openDir(root, dir)
	if err != nil {
		return l, err
	}
	defer f.Close()
	// Of a huge folder (an agent can make millions of files), only part
	// is read and sorted, not all of it into Collie's memory.
	ents, more, err := readDir(f, 10*MaxEntries)
	if err != nil {
		return l, err
	}
	l.Truncated = more
	budget := time.Now().Add(linkBudget)
	for _, d := range ents {
		// In a folder opened from a Root, Info is an lstat of the entry
		// in that folder, not of a path.
		fi, err := d.Info()
		if err != nil {
			continue // gone since
		}
		e := entryOf(d.Name(), fi)
		if fi.Mode()&fs.ModeSymlink != 0 {
			// What it leads to, as long as that is in the root.
			if time.Now().Before(budget) && ctx.Err() == nil {
				if ti, err := root.Stat(path.Join(dir, d.Name())); err == nil {
					e = entryOf(d.Name(), ti)
				}
			}
			e.Link = true
		}
		if !utf8.ValidString(e.Name) {
			// It would reach the browser mangled, and couldn't be asked for.
			e.Kind = "other"
		}
		l.Entries = append(l.Entries, e)
	}
	sort.Slice(l.Entries, func(i, j int) bool {
		a, b := l.Entries[i], l.Entries[j]
		if (a.Kind == "dir") != (b.Kind == "dir") {
			return a.Kind == "dir"
		}
		if la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name); la != lb {
			return la < lb
		}
		return a.Name < b.Name
	})
	if len(l.Entries) > MaxEntries {
		l.Entries, l.Truncated = l.Entries[:MaxEntries], true
	}
	return l, nil
}

// readDir reads at most max entries of the folder f, and says whether it
// holds more.
func readDir(f *os.File, max int) ([]fs.DirEntry, bool, error) {
	var out []fs.DirEntry
	for {
		ents, err := f.ReadDir(1024)
		out = append(out, ents...)
		if len(out) > max {
			return out[:max], true, nil
		}
		if errors.Is(err, io.EOF) || (err == nil && len(ents) == 0) {
			return out, false, nil
		}
		if err != nil {
			return nil, false, err
		}
	}
}

// Open opens a regular file in root for reading (name may be a symlink to
// one in the root).
func Open(root *os.Root, name string) (*os.File, fs.FileInfo, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		if fi.IsDir() {
			return nil, nil, ErrIsDir
		}
		return nil, nil, ErrNotFile
	}
	return f, fi, nil
}

// Write adds what r holds as name (from Clean) in root, making the folders
// on the way. An existing file is only replaced with replace, and never a
// folder. It reads at most MaxUpload bytes.
func Write(root *os.Root, name string, r io.Reader, replace bool) (Entry, error) {
	if name == "." {
		return Entry{}, ErrBadName
	}
	for _, part := range strings.Split(name, "/") {
		if !ValidName(part) {
			return Entry{}, ErrBadName
		}
	}
	dir, base := path.Split(name)
	dir = strings.TrimSuffix(dir, "/")
	if dir != "" {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, fs.ErrExist) {
				return Entry{}, ErrNotDir
			}
			return Entry{}, err
		}
	}
	if err := checkTarget(root, name, replace); err != nil {
		return Entry{}, err
	}
	tmp, err := writeTemp(root, dir, r)
	if err != nil {
		return Entry{}, err
	}
	err = place(root, tmp, name, replace)
	_ = root.Remove(tmp) // left after a link, or a failure
	if err != nil {
		return Entry{}, err
	}
	fi, err := root.Lstat(name)
	if err != nil {
		return Entry{}, err
	}
	return entryOf(base, fi), nil
}

// writeTemp writes what r holds (at most MaxUpload bytes) into a new file
// in dir, and says what it is called. A failed one is removed.
func writeTemp(root *os.Root, dir string, r io.Reader) (string, error) {
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmp := path.Join(dir, ".collie-upload-"+hex.EncodeToString(rnd[:]))
	out, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, io.LimitReader(r, MaxUpload+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > MaxUpload {
		err = ErrTooBig
	}
	if err != nil {
		_ = root.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// place puts the new file tmp at name. Without replace, a hard link puts
// it there only if nothing is there yet, whatever came since checkTarget
// (another upload, the agent); where links can't be made, it checks again
// and renames.
func place(root *os.Root, tmp, name string, replace bool) error {
	if !replace {
		err := root.Link(tmp, name)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, fs.ErrExist):
			if err := checkTarget(root, name, false); errors.Is(err, ErrIsDir) {
				return err
			}
			return ErrExists
		}
		if err := checkTarget(root, name, false); err != nil {
			return err
		}
	}
	err := root.Rename(tmp, name)
	if errors.Is(err, syscall.EISDIR) || errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
		return ErrIsDir
	}
	return err
}

// checkTarget says whether a new file may take name's place: not a
// folder's (or a link's to one, which the listing shows as a folder), and
// only with replace a file's or another link's.
func checkTarget(root *os.Root, name string, replace bool) error {
	fi, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case fi.IsDir():
		return ErrIsDir
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		if ti, err := root.Stat(name); err == nil && ti.IsDir() {
			return ErrIsDir
		}
	}
	if !replace {
		return ErrExists
	}
	return nil
}

// Mkdir makes the folder name (from Clean) in root; its parent must be
// there.
func Mkdir(root *os.Root, name string) error {
	if name == "." || !ValidName(path.Base(name)) {
		return ErrBadName
	}
	err := root.Mkdir(name, 0o755)
	if errors.Is(err, fs.ErrExist) {
		if fi, serr := root.Lstat(name); serr == nil && fi.IsDir() {
			return ErrIsDir
		}
		return ErrExists
	}
	return err
}

// Version tells what a file holds by its size and when it was last
// written: an edit checks with it that nobody changed the file since it
// was read.
func Version(fi fs.FileInfo) string {
	return fmt.Sprintf(`"%x-%x"`, fi.ModTime().UnixNano(), fi.Size())
}

// Edit puts what r holds in place of the file name (from Clean) in root,
// keeping its permissions. With version (from Version), only if the file
// is still as it was then; without, whatever it holds now, and it may also
// be gone (then it is made again). A link is never replaced: what to edit
// is the file it leads to.
func Edit(root *os.Root, name string, r io.Reader, version string) (Entry, error) {
	if name == "." || !ValidName(path.Base(name)) {
		return Entry{}, ErrBadName
	}
	check := func() (fs.FileMode, error) {
		fi, err := root.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist) && version == "":
			return 0o644, nil
		case errors.Is(err, fs.ErrNotExist):
			return 0, ErrChanged
		case err != nil:
			return 0, err
		case fi.IsDir():
			return 0, ErrIsDir
		case fi.Mode()&fs.ModeSymlink != 0:
			return 0, ErrLink
		case !fi.Mode().IsRegular():
			return 0, ErrNotFile
		case version != "" && Version(fi) != version:
			return 0, ErrChanged
		}
		return fi.Mode().Perm(), nil
	}
	if _, err := check(); err != nil {
		return Entry{}, err
	}
	tmp, err := writeTemp(root, path.Dir(name), r)
	if err != nil {
		return Entry{}, err
	}
	defer root.Remove(tmp) // left after a failure
	// Again, now that what takes its place is written.
	perm, err := check()
	if err == nil {
		err = root.Chmod(tmp, perm)
	}
	if err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		return Entry{}, err
	}
	fi, err := root.Lstat(name)
	if err != nil {
		return Entry{}, err
	}
	return entryOf(path.Base(name), fi), nil
}

// isGit: git's own folder (or a worktree's .git file), which makes the
// folder it is in a repository.
func isGit(name string) bool { return path.Base(name) == ".git" }

// Remove deletes name (from Clean) in root: a file, a folder with all it
// holds, or a link (not what it leads to). Neither the folder itself nor
// git's own (.git) can be.
func Remove(root *os.Root, name string) error {
	if name == "." {
		return ErrBadPath
	}
	if isGit(name) {
		return ErrGit
	}
	if _, err := root.Lstat(name); err != nil {
		return err
	}
	return root.RemoveAll(name)
}

// Rename moves from to to (both from Clean) in root: a file, a folder or
// a link (not what it leads to), to a name nothing has yet in a folder
// that is there.
func Rename(root *os.Root, from, to string) error {
	switch {
	case from == "." || to == ".":
		return ErrBadPath
	case !ValidName(path.Base(to)):
		return ErrBadName
	case isGit(from) || isGit(to):
		return ErrGit
	case from == to:
		return nil
	case strings.HasPrefix(to, from+"/"):
		return ErrInto
	}
	if _, err := root.Lstat(from); err != nil {
		return err
	}
	err := renameNoReplace(root, from, to)
	if errors.Is(err, fs.ErrExist) {
		if fi, serr := root.Lstat(to); serr == nil && fi.IsDir() {
			return ErrIsDir
		}
		return ErrExists
	}
	return err
}

// Zip is a folder to download as a zip archive, checked by NewZip.
// Symlinks, FIFOs, sockets and devices are left out, and so is git's own
// folder (.git, also a worktree's .git file): the archive is the working
// files.
type Zip struct {
	root  *os.Root
	dir   string
	files int
	size  int64
	// oneName: files with other names too (hard links) are left out.
	oneName bool
}

// NewZip checks that a zip of dir (from Clean) in root stays within
// MaxZipFiles files, MaxZipBytes and MaxZipDepth.
func NewZip(ctx context.Context, root *os.Root, dir string) (*Zip, error) {
	return newZip(ctx, root, dir, false)
}

// NewZipOneName is NewZip leaving out the files that have another name
// too (hard links): one may be a file kept elsewhere, outside dir (a
// sign-in, say), which isn't to come along.
func NewZipOneName(ctx context.Context, root *os.Root, dir string) (*Zip, error) {
	return newZip(ctx, root, dir, true)
}

func newZip(ctx context.Context, root *os.Root, dir string, oneName bool) (*Zip, error) {
	z := &Zip{root: root, dir: dir, oneName: oneName}
	err := z.walk(ctx, func(rel string, fi fs.FileInfo, f *os.File) error {
		if f != nil {
			z.files++
			z.size += fi.Size()
		}
		if z.files > MaxZipFiles || z.size > MaxZipBytes {
			return ErrZipLarge
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return z, nil
}

// Files and Size are what the zip holds, as NewZip found it.
func (z *Zip) Files() int  { return z.files }
func (z *Zip) Size() int64 { return z.size }

// walk calls visit for each folder (f nil) and regular file (f open) in
// the zip's folder, depth first and by name. The folder itself may be a
// link to one in the root; below it, each folder and file is opened in its
// folder's file descriptor, never through a link (an entry swapped for one
// since it was read is left out).
func (z *Zip) walk(ctx context.Context, visit func(rel string, fi fs.FileInfo, f *os.File) error) error {
	top, err := openDir(z.root, z.dir)
	if err != nil {
		return err
	}
	defer top.Close()
	if z.oneName {
		all := visit
		visit = func(rel string, fi fs.FileInfo, f *os.File) error {
			if f != nil && linkCount(fi) > 1 {
				return nil
			}
			return all(rel, fi, f)
		}
	}
	return walkDir(ctx, top, "", 1, visit)
}

// linkCount is how many names a file has (1 where that can't be told).
func linkCount(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 1
}

func walkDir(ctx context.Context, d *os.File, rel string, depth int, visit func(string, fs.FileInfo, *os.File) error) error {
	if depth > MaxZipDepth {
		return ErrZipDeep
	}
	ents, more, err := readDir(d, MaxZipFiles)
	if err != nil {
		return err
	}
	if more {
		return ErrZipLarge
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
	for _, e := range ents {
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.Name() == ".git" {
			continue
		}
		r := path.Join(rel, e.Name())
		isDir := e.IsDir()
		if !isDir && !e.Type().IsRegular() {
			continue
		}
		f, err := openAt(d, e.Name(), isDir)
		if err != nil {
			continue // swapped for a link or something else since
		}
		fi, err := f.Stat()
		switch {
		case err != nil || fi.IsDir() != isDir || !(isDir || fi.Mode().IsRegular()):
		case isDir:
			if err = visit(r, fi, nil); err == nil {
				err = walkDir(ctx, f, r, depth+1, visit)
			}
		default:
			err = visit(r, fi, f)
		}
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// openAt opens name in the folder d: a folder (dir) or a file, never a
// link, and without waiting on a FIFO.
func openAt(d *os.File, name string, dir bool) (*os.File, error) {
	flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	if dir {
		flags |= unix.O_DIRECTORY
	}
	var (
		fd  int
		err error
	)
	cerr := withFd(d, func(dfd int) {
		for {
			fd, err = unix.Openat(dfd, name, flags, 0)
			if err != unix.EINTR {
				return
			}
		}
	})
	if cerr != nil {
		return nil, cerr
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

// withFd runs fn with f's file descriptor, kept open meanwhile.
func withFd(f *os.File, fn func(fd int)) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	return rc.Control(func(fd uintptr) { fn(int(fd)) })
}

// RootOf opens the folder f as an os.Root: the very folder f is, whatever
// now has its name.
func RootOf(f *os.File) (*os.Root, error) {
	fds := "/proc/self/fd/"
	if runtime.GOOS != "linux" {
		fds = "/dev/fd/"
	}
	var (
		root *os.Root
		err  error
	)
	if cerr := withFd(f, func(fd int) { root, err = os.OpenRoot(fds + strconv.Itoa(fd)) }); cerr != nil {
		return nil, cerr
	}
	return root, err
}

// stored are kinds of file that compressing again would not shrink.
var stored = map[string]bool{
	".zip": true, ".gz": true, ".tgz": true, ".bz2": true, ".xz": true, ".zst": true, ".7z": true, ".rar": true,
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".avif": true, ".heic": true,
	".mp4": true, ".mov": true, ".webm": true, ".mp3": true, ".m4a": true, ".ogg": true, ".pdf": true,
	".docx": true, ".xlsx": true, ".pptx": true, ".jar": true, ".woff": true, ".woff2": true,
}

// zipName is an entry's name in the archive. A backslash in a name (fine
// in a Linux file name) would be a folder separator to Windows tools,
// which could then put the file outside the folder it is extracted to.
func zipName(prefix, rel string) string {
	return strings.ReplaceAll(path.Join(prefix, rel), `\`, "_")
}

// Write writes the archive to w, its entries under prefix/, as the folder
// is now. Past the limits NewZip checked (the folder grew since), it
// stops with ErrZipLarge, leaving the archive unfinished.
func (z *Zip) Write(ctx context.Context, w io.Writer, prefix string) error {
	zw := zip.NewWriter(w)
	if err := z.AddTo(ctx, zw, prefix); err != nil {
		return err
	}
	return zw.Close()
}

// AddTo writes the zip's entries to an archive being written (zw), under
// prefix/, as Write does.
func (z *Zip) AddTo(ctx context.Context, zw *zip.Writer, prefix string) error {
	var (
		files int
		size  int64
	)
	return z.walk(ctx, func(rel string, fi fs.FileInfo, f *os.File) error {
		h, err := zip.FileInfoHeader(fi)
		if err != nil {
			return err
		}
		h.Name = zipName(prefix, rel)
		if f == nil {
			h.Name += "/"
			_, err := zw.CreateHeader(h)
			return err
		}
		files++
		size += fi.Size()
		if files > MaxZipFiles || size > MaxZipBytes {
			return ErrZipLarge
		}
		h.Method = zip.Deflate
		if stored[strings.ToLower(path.Ext(rel))] {
			h.Method = zip.Store
		}
		fw, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		// As large as it was when opened, at most (it may grow meanwhile).
		_, err = io.Copy(fw, io.LimitReader(f, fi.Size()))
		return err
	})
}
