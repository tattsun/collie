//! Running Collie for the app: where its files go, the copy of the binary
//! it runs, the PATH it needs, and `collie desktop` itself. On Windows,
//! Collie runs in WSL: wsl.rs has what differs there.

use std::fs::{self, File, OpenOptions, TryLockError};
use std::net::{SocketAddr, TcpListener, TcpStream};
#[cfg(unix)]
use std::os::unix::fs::{OpenOptionsExt, PermissionsExt};
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdin, ExitStatus};
#[cfg(unix)]
use std::process::{Command, Stdio};
#[cfg(unix)]
use std::sync::mpsc;
use std::thread;
use std::time::{Duration, Instant};

/// Where Collie keeps its files for the app.
pub struct Paths {
    /// The app's own files: Collie's port (desktop-port) and the lock that
    /// keeps a second copy of the app from running another Collie. On a
    /// Mac, Collie's data folder; on Windows, %LOCALAPPDATA%\Collie, as
    /// Collie's data is in WSL.
    pub app: PathBuf,
    /// Collie's data folder. Short on purpose: the agents' Unix sockets are
    /// in it, and macOS allows them 104 bytes of path. It is not ~/.collie,
    /// so that the app leaves alone a Collie installed with `mise run
    /// install` (which has passkeys: the app's Collie can't use them).
    #[cfg(unix)]
    pub data: PathBuf,
    /// The Collie binary that runs: a copy of the one in the app, out of
    /// the app so that Collie can update it (the app is signed and must
    /// stay as it is).
    #[cfg(unix)]
    pub exe: PathBuf,
    /// What Collie prints.
    pub log: PathBuf,
    #[cfg(unix)]
    pub home: PathBuf,
}

impl Paths {
    #[cfg(unix)]
    pub fn new() -> Result<Paths, String> {
        let home = std::env::var_os("HOME")
            .map(PathBuf::from)
            .filter(|h| h.is_absolute())
            .ok_or("HOME is not set")?;
        let data = home.join(".collie-desktop");
        Ok(Paths {
            app: data.clone(),
            exe: data.join("bin").join("collie"),
            log: home.join("Library/Logs/Collie/collie.log"),
            data,
            home,
        })
    }

    #[cfg(windows)]
    pub fn new() -> Result<Paths, String> {
        let app = std::env::var_os("LOCALAPPDATA")
            .map(PathBuf::from)
            .filter(|d| d.is_absolute())
            .ok_or("LOCALAPPDATA is not set")?
            .join("Collie");
        Ok(Paths { log: app.join("logs").join("collie.log"), app })
    }
}

/// Collie's address is 127.0.0.1 and the first of these ports that is
/// free, with the 4 after it for previews (Collie's default).
const PORTS: [u16; 4] = [7870, 17870, 27870, 37870];

/// The port for Collie: the one it had last time if it can be, as the web
/// UI keeps its settings in the window's storage for that address.
pub fn pick_port(p: &Paths) -> Option<u16> {
    let free = |q: u16| (q..=q + 4).all(|q| TcpListener::bind(("127.0.0.1", q)).is_ok());
    let saved = p.app.join("desktop-port");
    let last = fs::read_to_string(&saved)
        .ok()
        .and_then(|s| s.trim().parse::<u16>().ok())
        .filter(|&q| q > 1024 && q < 65530);
    let port = last
        .and_then(|q| {
            // Taken, most likely by the Collie this app ran a moment ago,
            // which can take 20 seconds to stop: two on one data folder
            // must not run at once.
            let deadline = Instant::now() + Duration::from_secs(30);
            loop {
                if free(q) {
                    return Some(q);
                }
                if Instant::now() > deadline {
                    return None;
                }
                thread::sleep(Duration::from_millis(500));
            }
        })
        .or_else(|| PORTS.into_iter().find(|&q| free(q)))?;
    let _ = fs::write(&saved, port.to_string());
    Some(port)
}

/// Holds Collie's data folder for this app while it runs: a second copy of
/// the app (from another folder, say) must not run another Collie on it.
pub fn lock(p: &Paths) -> Result<File, String> {
    fs::create_dir_all(&p.app).map_err(|e| format!("{}: {e}", p.app.display()))?;
    #[cfg(unix)]
    let _ = fs::set_permissions(&p.app, fs::Permissions::from_mode(0o700));
    let path = p.app.join("desktop.lock");
    let mut open = OpenOptions::new();
    open.create(true).truncate(false).write(true);
    #[cfg(unix)]
    open.mode(0o600);
    let f = open.open(&path).map_err(|e| format!("{}: {e}", path.display()))?;
    match f.try_lock() {
        Ok(()) => Ok(f),
        Err(TryLockError::WouldBlock) => Err("Collie is open already (another copy of the app runs it)".into()),
        Err(TryLockError::Error(e)) => Err(format!("{}: {e}", path.display())),
    }
}

/// Puts the app's Collie binary at `exe`, unless the copy there is as new:
/// Collie updates the copy itself, so it may be newer than the app's.
#[cfg(unix)]
pub fn install(bundled: &Path, exe: &Path) -> Result<(), String> {
    let new = version(bundled).ok_or_else(|| format!("{} does not run", bundled.display()))?;
    let replace = match version(exe) {
        None => true,
        Some(old) => match (release(&new), release(&old)) {
            (Some(n), Some(o)) => n > o,
            // A build of your own: whenever it is another one.
            _ => fs::read(bundled).ok() != fs::read(exe).ok(),
        },
    };
    if !replace {
        return Ok(());
    }
    let dir = exe.parent().ok_or("no folder for Collie")?;
    fs::create_dir_all(dir).map_err(|e| format!("{}: {e}", dir.display()))?;
    let tmp = dir.join(".collie.new");
    // Its bytes only: fs::copy would bring the app's extended attributes
    // along, a download's quarantine among them, and macOS would treat the
    // copy as a download of its own. The signature is in the bytes.
    let bytes = fs::read(bundled).map_err(|e| format!("{}: {e}", bundled.display()))?;
    let _ = fs::remove_file(&tmp);
    OpenOptions::new()
        .write(true)
        .create_new(true)
        .mode(0o755)
        .open(&tmp)
        .and_then(|mut f| std::io::Write::write_all(&mut f, &bytes))
        .map_err(|e| format!("copy Collie to {}: {e}", tmp.display()))?;
    fs::rename(&tmp, exe).map_err(|e| format!("{}: {e}", exe.display()))
}

/// The version `collie --version` prints: 0.7.47 for a release,
/// 0.7.47-3-gabc1234 after one, -dirty with changes, dev-abc1234.
#[cfg(unix)]
fn version(bin: &Path) -> Option<String> {
    if !bin.is_file() {
        return None;
    }
    let out = Command::new(bin).arg("--version").stdin(Stdio::null()).output().ok()?;
    let v = String::from_utf8_lossy(&out.stdout).trim().trim_start_matches('v').to_string();
    (out.status.success() && !v.is_empty()).then_some(v)
}

/// A release's version, or a commit after one, in order: (major, minor,
/// patch, commits after it). None for other builds.
pub fn release(v: &str) -> Option<(u64, u64, u64, u64)> {
    if v.ends_with("-dirty") {
        return None;
    }
    let (core, ahead) = match v.split_once('-') {
        Some((core, rest)) => {
            let (n, hash) = rest.split_once('-')?;
            hash.starts_with('g').then_some(())?;
            (core, n.parse().ok()?)
        }
        None => (v, 0),
    };
    let mut n = core.split('.').map(|p| p.parse::<u64>());
    let r = (n.next()?.ok()?, n.next()?.ok()?, n.next()?.ok()?, ahead);
    n.next().is_none().then_some(r)
}

/// The PATH for Collie, its agents and its terminals: your login shell's,
/// as a Mac app gets only /usr/bin:/bin:/usr/sbin:/sbin, with mise's shims
/// first when you use mise, as `mise run install` does for the service.
#[cfg(unix)]
pub fn shell_path(home: &Path) -> String {
    let shell = std::env::var("SHELL").ok().filter(|s| s.starts_with('/')).unwrap_or_else(|| "/bin/zsh".into());
    let mut path = login_path(&shell).unwrap_or_else(|| std::env::var("PATH").unwrap_or_default());
    let shims_dir = std::env::var_os("MISE_DATA_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(|| home.join(".local/share/mise"))
        .join("shims");
    let shims = shims_dir.to_string_lossy();
    if shims_dir.is_dir() && !path.split(':').any(|p| p == shims) {
        path = format!("{shims}:{path}");
    }
    path
}

/// The PATH an interactive login shell sets up (zsh reads ~/.zprofile and
/// ~/.zshrc, where Homebrew and mise usually go), or None if the shell
/// takes more than 10 seconds or fails.
#[cfg(unix)]
fn login_path(shell: &str) -> Option<String> {
    const MARK: &str = "__COLLIE_PATH__";
    let print = if shell.ends_with("/fish") {
        format!("printf '\\n{MARK}%s{MARK}\\n' (string join : $PATH)")
    } else {
        format!("printf '\\n{MARK}%s{MARK}\\n' \"$PATH\"")
    };
    let mut child = Command::new(shell)
        .args(["-l", "-i", "-c", print.as_str()])
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .spawn()
        .ok()?;
    let mut stdout = child.stdout.take()?;
    let (tx, rx) = mpsc::channel();
    thread::spawn(move || {
        let mut out = String::new();
        let _ = std::io::Read::read_to_string(&mut stdout, &mut out);
        let _ = tx.send(out);
    });
    let out = match rx.recv_timeout(Duration::from_secs(10)) {
        Ok(out) => out,
        Err(_) => {
            let _ = child.kill();
            let _ = child.wait();
            return None;
        }
    };
    let _ = child.wait();
    let start = out.find(MARK)? + MARK.len();
    let len = out[start..].find(MARK)?;
    let path = out[start..start + len].trim();
    (!path.is_empty()).then(|| path.to_string())
}

/// `collie desktop`, running.
pub struct Running {
    child: Child,
    /// Its stdin: when it closes (this app quits, or crashes), `collie
    /// desktop` stops Collie and its agents, and exits.
    stdin: Option<ChildStdin>,
    /// Asks it once more to stop, another way, if it hasn't after its stdin
    /// closed (Windows: through wsl.exe, see wsl::stop).
    nudge: Option<Box<dyn FnOnce() + Send>>,
}

impl Running {
    pub fn new(mut child: Child, nudge: Option<Box<dyn FnOnce() + Send>>) -> Running {
        let stdin = child.stdin.take();
        Running { child, stdin, nudge }
    }
}

/// Starts `collie desktop` on 127.0.0.1:port, writing to the log.
#[cfg(unix)]
pub fn start(p: &Paths, port: u16, path: &str) -> Result<Running, String> {
    let log = open_log(&p.log)?;
    let err = log.try_clone().map_err(|e| e.to_string())?;
    let mut cmd = Command::new(&p.exe);
    cmd.arg("desktop")
        .arg("--data")
        .arg(&p.data)
        .arg("--addr")
        .arg(format!("127.0.0.1:{port}"))
        .current_dir(&p.home)
        .env("PATH", path)
        .stdin(Stdio::piped())
        .stdout(log)
        .stderr(err);
    // A Mac app gets no locale and maybe no shell: the agents and the
    // terminals need both.
    if std::env::var_os("LANG").is_none() {
        cmd.env("LANG", "en_US.UTF-8");
    }
    if std::env::var_os("SHELL").is_none() {
        cmd.env("SHELL", "/bin/zsh");
    }
    let child = cmd.spawn().map_err(|e| format!("start {}: {e}", p.exe.display()))?;
    Ok(Running::new(child, None))
}

/// The log, appended to; the one before is kept as collie.log.1 once it
/// passes 10 MB.
pub fn open_log(path: &Path) -> Result<File, String> {
    if let Some(dir) = path.parent() {
        fs::create_dir_all(dir).map_err(|e| format!("{}: {e}", dir.display()))?;
    }
    if fs::metadata(path).map(|m| m.len() > 10 << 20).unwrap_or(false) {
        let _ = fs::rename(path, path.with_extension("log.1"));
    }
    let mut open = OpenOptions::new();
    open.create(true).append(true);
    #[cfg(unix)]
    open.mode(0o600);
    open.open(path).map_err(|e| format!("{}: {e}", path.display()))
}

/// Writes a line of the app's own into the log: what it is doing, and what
/// went wrong.
pub fn note(log: &Path, line: &str) {
    if let Ok(mut f) = open_log(log) {
        let _ = std::io::Write::write_all(&mut f, format!("Collie app: {line}\n").as_bytes());
    }
}

impl Running {
    /// Whether it ended, and how.
    pub fn exited(&mut self) -> Option<ExitStatus> {
        self.child.try_wait().ok().flatten()
    }

    /// Waits for Collie to take connections on port, for `within` at most.
    pub fn wait_ready(&mut self, port: u16, within: Duration) -> Result<(), String> {
        let addr = SocketAddr::from(([127, 0, 0, 1], port));
        let deadline = Instant::now() + within;
        loop {
            if TcpStream::connect_timeout(&addr, Duration::from_millis(500)).is_ok() {
                return Ok(());
            }
            if let Some(status) = self.exited() {
                return Err(format!("Collie stopped ({status})"));
            }
            if Instant::now() > deadline {
                return Err(format!("Collie did not start within {} seconds", within.as_secs()));
            }
            thread::sleep(Duration::from_millis(200));
        }
    }

    /// Stops Collie: closes its stdin and waits for `collie desktop` to
    /// stop the server and its agents. It gives the server 20 seconds
    /// before it kills it; after `within`, this nudges it (if it can) and
    /// waits as long again, then kills `collie desktop`.
    pub fn stop(mut self, within: Duration) {
        drop(self.stdin.take());
        if self.wait(within) {
            return;
        }
        if let Some(nudge) = self.nudge.take() {
            nudge();
            if self.wait(within) {
                return;
            }
        }
        let _ = self.child.kill();
        let _ = self.child.wait();
    }

    /// Whether it ends within `within`.
    fn wait(&mut self, within: Duration) -> bool {
        let deadline = Instant::now() + within;
        while Instant::now() < deadline {
            if self.exited().is_some() {
                return true;
            }
            thread::sleep(Duration::from_millis(100));
        }
        false
    }
}

/// Asks Collie on port, signed in with its setup token: the body of its
/// answer to GET path, if that is 200 OK. HTTP/1.0, so the body comes as
/// it is, without chunks.
pub fn get(port: u16, token: &str, path: &str) -> Option<String> {
    use std::io::{Read, Write};
    let addr = SocketAddr::from(([127, 0, 0, 1], port));
    let mut s = TcpStream::connect_timeout(&addr, Duration::from_secs(2)).ok()?;
    s.set_read_timeout(Some(Duration::from_secs(5))).ok()?;
    let req = format!("GET {path} HTTP/1.0\r\nHost: 127.0.0.1:{port}\r\nAuthorization: Bearer {token}\r\n\r\n");
    s.write_all(req.as_bytes()).ok()?;
    let mut b = Vec::new();
    let _ = s.take(64 << 10).read_to_end(&mut b);
    body(&String::from_utf8_lossy(&b))
}

/// The body of an HTTP response, if it is 200 OK.
fn body(response: &str) -> Option<String> {
    let (head, body) = response.split_once("\r\n\r\n")?;
    let ok = head.lines().next().is_some_and(|l| l.split_whitespace().nth(1) == Some("200"));
    ok.then(|| body.to_string())
}

/// The setup token Collie signs the app in with (in its data folder,
/// readable by you only). Collie writes it when it first starts.
#[cfg(unix)]
pub fn token(p: &Paths) -> Result<String, String> {
    let path = p.data.join("token");
    let deadline = Instant::now() + Duration::from_secs(10);
    loop {
        match fs::read_to_string(&path) {
            Ok(t) if !t.trim().is_empty() => return Ok(t.trim().to_string()),
            Err(e) if Instant::now() > deadline => return Err(format!("{}: {e}", path.display())),
            _ if Instant::now() > deadline => return Err(format!("{} is empty", path.display())),
            _ => thread::sleep(Duration::from_millis(200)),
        }
    }
}

/// The last lines of the log, to show when Collie didn't start.
pub fn log_tail(p: &Paths, lines: usize) -> String {
    let Ok(s) = fs::read_to_string(&p.log) else {
        return String::new();
    };
    let all: Vec<&str> = s.lines().collect();
    all[all.len().saturating_sub(lines)..].join("\n")
}

#[cfg(test)]
mod tests {
    use super::{body, release};

    #[test]
    fn bodies() {
        let at = |status: &str, b: &str| format!("HTTP/1.0 {status}\r\nContent-Type: application/json\r\n\r\n{b}");
        assert_eq!(body(&at("200 OK", "{\"awake\":true}\n")).as_deref(), Some("{\"awake\":true}\n"));
        assert_eq!(body(&at("401 Unauthorized", "{}")), None);
        assert_eq!(body(""), None);
        assert_eq!(body("HTTP/1.0 200 OK\r\n"), None);
    }

    #[test]
    fn releases_in_order() {
        assert_eq!(release("0.7.47"), Some((0, 7, 47, 0)));
        assert_eq!(release("0.7.47-3-gabc1234"), Some((0, 7, 47, 3)));
        assert_eq!(release("0.7.47-dirty"), None);
        assert_eq!(release("0.7.47-3-gabc1234-dirty"), None);
        assert_eq!(release("dev-abc1234"), None);
        assert_eq!(release("dev"), None);
        assert!(release("0.10.0") > release("0.9.9"));
        assert!(release("0.7.48") > release("0.7.47-3-gabc1234"));
    }
}
