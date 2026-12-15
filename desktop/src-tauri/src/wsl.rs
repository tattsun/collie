//! Collie in WSL, for the Windows app. Collie is a Linux program: the app
//! runs it in a WSL 2 distribution you choose, one you have or a new one it
//! makes, as your user there and with your login shell's PATH there, as the
//! Mac app does on a Mac. Collie's data and the copy of Collie that runs
//! are in that distribution (~/.collie-desktop); the app's own files are
//! in %LOCALAPPDATA%\Collie.
//!
//! The app talks to WSL through wsl.exe only: Collie in WSL listens on
//! 127.0.0.1, which WSL forwards to Windows, and stops when the stdin the
//! app gave wsl.exe closes (internal/desktop in Collie).

#![cfg_attr(not(windows), allow(dead_code))]

use std::fs;
use std::path::Path;

use serde::Serialize;

/// A WSL distribution, as `wsl.exe --list --verbose` shows it.
#[derive(Debug, PartialEq, Clone, Serialize)]
pub struct Distro {
    pub name: String,
    /// 1 or 2: Collie needs WSL 2.
    pub version: u8,
    /// WSL's default distribution.
    pub default: bool,
}

/// The distribution a new one is made from (WSL's default).
pub const IMAGE: &str = "Ubuntu";

/// Text wsl.exe printed: its own messages are UTF-16 unless WSL_UTF8 is
/// set (older versions ignore it); what Linux programs print is UTF-8.
pub fn text(b: &[u8]) -> String {
    if let Some(b) = b.strip_prefix(&[0xFF, 0xFE]) {
        return utf16(b);
    }
    // UTF-16 of mostly ASCII text: every other byte is 0.
    let zeros = b.iter().skip(1).step_by(2).filter(|&&c| c == 0).count();
    if b.len() >= 2 && zeros * 4 >= b.len() { utf16(b) } else { String::from_utf8_lossy(b).into_owned() }
}

fn utf16(b: &[u8]) -> String {
    let units: Vec<u16> = b.chunks_exact(2).map(|c| u16::from_le_bytes([c[0], c[1]])).collect();
    String::from_utf16_lossy(&units)
}

/// The distributions in `wsl.exe --list --verbose`. Its words are in
/// Windows' language, so this goes by the columns: an optional * for the
/// default, the name, its state, its WSL version. Distributions that
/// belong to other apps (Docker Desktop, Podman, Rancher Desktop) are left
/// out.
pub fn parse_list(s: &str) -> Vec<Distro> {
    s.lines()
        .filter_map(|line| {
            let line = line.trim();
            let (default, line) = match line.strip_prefix('*') {
                Some(rest) => (true, rest.trim_start()),
                None => (false, line),
            };
            let mut words = line.split_whitespace();
            let name = words.next()?;
            let version = words.last()?.parse::<u8>().ok()?;
            (valid_name(name) && !others(name)).then(|| Distro { name: name.into(), version, default })
        })
        .collect()
}

/// What WSL takes as a distribution's name, starting with a letter or a
/// digit (not read as one of wsl.exe's options).
pub fn valid_name(name: &str) -> bool {
    (1..=64).contains(&name.len())
        && name.bytes().next().is_some_and(|b| b.is_ascii_alphanumeric())
        && name.bytes().all(|b| b.is_ascii_alphanumeric() || b"._-".contains(&b))
}

/// Distributions that other apps made for themselves.
fn others(name: &str) -> bool {
    let n = name.to_ascii_lowercase();
    ["docker-desktop", "rancher-desktop", "podman-machine"].iter().any(|p| n.starts_with(p))
}

/// A name for a new distribution: Collie, or Collie-2… if taken.
pub fn new_name(have: &[Distro]) -> String {
    let taken = |n: &str| have.iter().any(|d| d.name.eq_ignore_ascii_case(n));
    (1..)
        .map(|i| if i == 1 { "Collie".to_string() } else { format!("Collie-{i}") })
        .find(|n| !taken(n))
        .unwrap()
}

/// The distribution chosen last time (%LOCALAPPDATA%\Collie\distro).
pub fn chosen(app: &Path) -> Option<String> {
    let name = fs::read_to_string(app.join("distro")).ok()?.trim().to_string();
    valid_name(&name).then_some(name)
}

pub fn choose(app: &Path, name: &str) -> Result<(), String> {
    fs::create_dir_all(app).map_err(|e| format!("{}: {e}", app.display()))?;
    fs::write(app.join("distro"), name).map_err(|e| format!("{}: {e}", app.display()))
}

/// Whether the bundled Collie, of version `new`, should take the place of
/// the copy in WSL, of version `old` (None: there is none): when it is a
/// newer release, as Collie updates the copy itself. A build of your own
/// replaces it every time (the app can't compare their bytes cheaply
/// across WSL).
pub fn replaces(new: &str, old: Option<&str>) -> bool {
    let new = new.trim().trim_start_matches('v');
    match old.map(|o| o.trim().trim_start_matches('v')) {
        None => true,
        Some(old) => match (crate::collie::release(new), crate::collie::release(old)) {
            (Some(n), Some(o)) => n > o,
            _ => true,
        },
    }
}

/// Whether Collie's answer to GET /api/desktop/awake says to keep Windows
/// awake.
pub fn awake_answer(response: &str) -> bool {
    let ok = response.lines().next().is_some_and(|l| l.split_whitespace().nth(1) == Some("200"));
    ok && response.split_once("\r\n\r\n").is_some_and(|(_, body)| body.replace(' ', "").contains("\"awake\":true"))
}

/// The script that starts `collie desktop` in WSL, on the port in $1: with
/// your login shell's PATH (mise's shims first when you use mise), as the
/// Mac app does. It writes Collie's process id, for `stop`, and says in the
/// log how far it got.
///
/// What wsl.exe starts has a terminal, wsl.exe's hidden console. Both the
/// login shell and Collie run without it (setsid), as on a Mac or a server:
/// an interactive shell would wait forever to take it over, and an agent's
/// sudo or ssh would ask there for a password no one sees, rather than fail.
/// The login shell writes to a file, not a pipe: something it starts in the
/// background (an ssh agent, a daemon) would keep a pipe open. And an
/// interactive shell ignores SIGTERM, so `timeout` kills it.
pub const START: &str = r#"d="$HOME/.collie-desktop"
cd "$HOME" || exit 1
mkdir -p "$d" || exit 1
echo "collie-desktop: in ${WSL_DISTRO_NAME:-WSL} as $(id -un); asking your login shell for its PATH" >&2
shell=$(getent passwd "$(id -un)" | cut -d: -f7)
[ -x "$shell" ] || shell=/bin/sh
case "$shell" in
*/fish) print='printf "\n__COLLIE_PATH__%s__COLLIE_PATH__\n" (string join : $PATH)' ;;
*) print='printf "\n__COLLIE_PATH__%s__COLLIE_PATH__\n" "$PATH"' ;;
esac
nott=
setsid -w true 2>/dev/null && nott="setsid -w"
out="$d/login-path"
timeout -s KILL 10 $nott "$shell" -l -i -c "$print" </dev/null >"$out" 2>/dev/null
p=$(sed -n 's/^__COLLIE_PATH__\(.*\)__COLLIE_PATH__$/\1/p' "$out" | tail -n 1)
rm -f "$out"
if [ -n "$p" ]; then
  PATH=$p
else
  echo "collie-desktop: $shell -l -i gave no PATH within 10 seconds; using $PATH" >&2
fi
shims="${MISE_DATA_DIR:-$HOME/.local/share/mise}/shims"
if [ -d "$shims" ]; then
  case ":$PATH:" in *":$shims:"*) ;; *) PATH="$shims:$PATH" ;; esac
fi
export PATH SHELL="$shell" LANG="${LANG:-C.UTF-8}"
echo "collie-desktop: starting $d/bin/collie on 127.0.0.1:$1" >&2
exec $nott sh -c 'echo $$ > "$1/desktop.pid"; exec "$1/bin/collie" desktop --data "$1" --addr "127.0.0.1:$2"' sh "$d" "$1"
"#;

/// The script that puts the Collie on its stdin at ~/.collie-desktop/bin.
const COPY: &str = r#"set -e
d="$HOME/.collie-desktop"
mkdir -p "$d/bin"
chmod 700 "$d"
cat > "$d/bin/.collie.new"
chmod 755 "$d/bin/.collie.new"
mv -f "$d/bin/.collie.new" "$d/bin/collie"
"#;

/// Asks `collie desktop` to stop, should it not have when its stdin closed.
const STOP: &str = r#"p=$(cat "$HOME/.collie-desktop/desktop.pid" 2>/dev/null) && kill -TERM "$p""#;

#[cfg(windows)]
pub use sys::*;

#[cfg(windows)]
mod sys {
    use std::fs::File;
    use std::io::{Read, Write};
    use std::net::{SocketAddr, TcpStream};
    use std::os::windows::process::CommandExt;
    use std::path::{Path, PathBuf};
    use std::process::{Child, Command, Stdio};
    use std::sync::mpsc;
    use std::thread;
    use std::time::{Duration, Instant};

    use super::{COPY, Distro, IMAGE, START, STOP, parse_list, text};
    use crate::collie::{Running, note, open_log};

    const CREATE_NO_WINDOW: u32 = 0x0800_0000;
    const CREATE_NEW_CONSOLE: u32 = 0x0000_0010;

    /// wsl.exe, from Windows' own folder (not whichever the PATH finds).
    fn exe() -> PathBuf {
        std::env::var_os("SystemRoot")
            .map(PathBuf::from)
            .unwrap_or_else(|| PathBuf::from(r"C:\Windows"))
            .join(r"System32\wsl.exe")
    }

    /// wsl.exe with args, without a window of its own.
    fn wsl(args: &[&str]) -> Command {
        let mut c = Command::new(exe());
        c.args(args).env("WSL_UTF8", "1").creation_flags(CREATE_NO_WINDOW).stdin(Stdio::null());
        c
    }

    /// What a command printed (stdout, then stderr), and whether it
    /// succeeded, or an error if it couldn't start or took longer than
    /// `within` (it is killed then).
    fn run(mut cmd: Command, within: Duration) -> Result<(bool, String), String> {
        let mut child = cmd
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| format!("wsl.exe: {e}"))?;
        let (mut out, mut err) = (child.stdout.take().unwrap(), child.stderr.take().unwrap());
        let (tx, rx) = mpsc::channel();
        let tx2 = tx.clone();
        thread::spawn(move || {
            let mut b = Vec::new();
            let _ = out.read_to_end(&mut b);
            let _ = tx.send((0, b));
        });
        thread::spawn(move || {
            let mut b = Vec::new();
            let _ = err.read_to_end(&mut b);
            let _ = tx2.send((1, b));
        });
        let deadline = Instant::now() + within;
        let mut got: [Vec<u8>; 2] = [Vec::new(), Vec::new()];
        for _ in 0..2 {
            match rx.recv_timeout(deadline.saturating_duration_since(Instant::now())) {
                Ok((i, b)) => got[i] = b,
                Err(_) => {
                    let _ = child.kill();
                    let _ = child.wait();
                    return Err(format!("wsl.exe took more than {} seconds", within.as_secs()));
                }
            }
        }
        let ok = child.wait().map(|s| s.success()).unwrap_or(false);
        let mut s = text(&got[0]);
        let e = text(&got[1]);
        if !e.trim().is_empty() {
            if !s.is_empty() {
                s.push('\n');
            }
            s.push_str(&e);
        }
        Ok((ok, s.replace('\0', "").trim().to_string()))
    }

    /// A command in the distribution, as its default user.
    fn sh(distro: &str, script: &str) -> Command {
        wsl(&["-d", distro, "--exec", "sh", "-c", script])
    }

    /// Whether WSL is installed, in a version that can run Collie: the one
    /// from the Microsoft Store, which has `wsl --version`.
    pub fn installed() -> bool {
        run(wsl(&["--version"]), Duration::from_secs(30)).is_ok_and(|(ok, _)| ok)
    }

    pub fn distros() -> Result<Vec<Distro>, String> {
        // With no distributions, wsl.exe says so and fails: nothing parses.
        let (_, out) = run(wsl(&["--list", "--verbose"]), Duration::from_secs(60))?;
        Ok(parse_list(&out))
    }

    /// Why Collie can't run in the distribution, if it can't: "missing",
    /// "wsl1" or "root" (Claude Code doesn't run as root), or a message.
    pub fn check(name: &str) -> Result<(), String> {
        let d = distros()?
            .into_iter()
            .find(|d| d.name.eq_ignore_ascii_case(name))
            .ok_or("missing")?;
        if d.version != 2 {
            return Err("wsl1".into());
        }
        // Starting the distribution can take a while the first time.
        let (ok, out) = run(sh(name, "id -u"), Duration::from_secs(120))?;
        match out.lines().last().map(str::trim).map(str::parse::<u32>) {
            Some(Ok(0)) => Err("root".into()),
            Some(Ok(_)) if ok => Ok(()),
            _ => Err(if out.is_empty() { format!("{name} doesn't start") } else { out }),
        }
    }

    /// Makes a distribution called name from Ubuntu, in a console window
    /// where WSL asks for your Linux user name and password; or, if it is
    /// there already without a user, opens it there to ask again. Returns
    /// when you close that window, with check's answer.
    pub fn create(name: &str) -> Result<(), String> {
        let have = distros()?;
        let exists = have.iter().any(|d| d.name.eq_ignore_ascii_case(name));
        if exists && check(name).is_ok() {
            return Ok(());
        }
        let mut cmd = Command::new(exe());
        if exists {
            cmd.args(["-d", name]);
        } else {
            cmd.args(["--install", IMAGE, "--name", name]);
        }
        let mut child = cmd
            .creation_flags(CREATE_NEW_CONSOLE)
            .spawn()
            .map_err(|e| format!("wsl.exe: {e}"))?;
        let _ = child.wait();
        check(name)
    }

    /// The version of the Collie in the distribution, if there is one.
    fn installed_version(distro: &str) -> Option<String> {
        let (ok, out) = run(
            sh(distro, r#"exec "$HOME/.collie-desktop/bin/collie" --version"#),
            Duration::from_secs(60),
        )
        .ok()?;
        let v = out.lines().last()?.trim().to_string();
        (ok && !v.is_empty()).then_some(v)
    }

    /// Puts the app's Collie (bundled, of version) in the distribution,
    /// unless the copy there is as new.
    pub fn install(distro: &str, bundled: &Path, version: &str) -> Result<(), String> {
        if !super::replaces(version, installed_version(distro).as_deref()) {
            return Ok(());
        }
        let f = File::open(bundled).map_err(|e| format!("{}: {e}", bundled.display()))?;
        let mut cmd = sh(distro, COPY);
        cmd.stdin(Stdio::from(f));
        match run(cmd, Duration::from_secs(300))? {
            (true, _) => Ok(()),
            (false, out) => Err(format!("copy Collie into {distro}: {out}")),
        }
    }

    /// Starts `collie desktop` in the distribution on 127.0.0.1:port,
    /// writing to the log. Its output comes through pipes, which the app
    /// copies into the log: wsl.exe relays pipes, as `run` reads them.
    pub fn start(distro: &str, port: u16, log: &Path) -> Result<Running, String> {
        note(log, &format!("starting Collie in WSL ({distro}) on 127.0.0.1:{port}"));
        let out = open_log(log)?;
        let err = out.try_clone().map_err(|e| e.to_string())?;
        // Not WSL_UTF8: Collie's own output passes as it is.
        let mut child: Child = Command::new(exe())
            .args(["-d", distro, "--exec", "sh", "-c", START, "sh", &port.to_string()])
            .creation_flags(CREATE_NO_WINDOW)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| format!("wsl.exe: {e}"))?;
        copy(child.stdout.take(), out);
        copy(child.stderr.take(), err);
        let distro = distro.to_string();
        Ok(Running::new(child, Some(Box::new(move || stop(&distro)))))
    }

    /// Copies what comes from `from` into the log until it ends.
    fn copy(from: Option<impl Read + Send + 'static>, mut to: File) {
        if let Some(mut from) = from {
            thread::spawn(move || {
                let _ = std::io::copy(&mut from, &mut to);
            });
        }
    }

    /// Asks `collie desktop` in the distribution to stop (SIGTERM).
    fn stop(distro: &str) {
        let _ = run(sh(distro, STOP), Duration::from_secs(30));
    }

    /// The setup token in the distribution (see collie::token).
    pub fn token(distro: &str) -> Result<String, String> {
        let deadline = Instant::now() + Duration::from_secs(10);
        loop {
            let (ok, out) = run(sh(distro, r#"cat "$HOME/.collie-desktop/token""#), Duration::from_secs(30))?;
            let t = out.lines().last().unwrap_or("").trim();
            if ok && !t.is_empty() && t.bytes().all(|b| b.is_ascii_graphic()) {
                return Ok(t.to_string());
            }
            if Instant::now() > deadline {
                return Err(format!("no setup token in {distro}: {out}"));
            }
            thread::sleep(Duration::from_millis(300));
        }
    }

    /// Keeps Windows from going to sleep on its own while an agent works,
    /// as the Mac app does: it asks Collie (`at`: its port and token, while
    /// it runs) every 15 seconds. The display still turns off, and closing
    /// a laptop's lid still puts it to sleep.
    pub fn keep_awake(at: impl Fn() -> Option<(u16, String)> + Send + 'static) {
        use windows::Win32::System::Power::{ES_CONTINUOUS, ES_SYSTEM_REQUIRED, SetThreadExecutionState};
        thread::spawn(move || {
            let mut on = false;
            loop {
                let want = at().is_some_and(|(port, token)| ask_awake(port, &token));
                if want != on {
                    // SAFETY: only flags; they hold for this thread until
                    // changed.
                    let flags = if want { ES_CONTINUOUS | ES_SYSTEM_REQUIRED } else { ES_CONTINUOUS };
                    unsafe { SetThreadExecutionState(flags) };
                    on = want;
                }
                thread::sleep(Duration::from_secs(15));
            }
        });
    }

    fn ask_awake(port: u16, token: &str) -> bool {
        let addr = SocketAddr::from(([127, 0, 0, 1], port));
        let Ok(mut s) = TcpStream::connect_timeout(&addr, Duration::from_secs(2)) else {
            return false;
        };
        let _ = s.set_read_timeout(Some(Duration::from_secs(5)));
        let req = format!(
            "GET /api/desktop/awake HTTP/1.1\r\nHost: 127.0.0.1:{port}\r\nAuthorization: Bearer {token}\r\nConnection: close\r\n\r\n"
        );
        if s.write_all(req.as_bytes()).is_err() {
            return false;
        }
        let mut b = Vec::new();
        let _ = s.take(64 << 10).read_to_end(&mut b);
        super::awake_answer(&String::from_utf8_lossy(&b))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn utf16le(s: &str) -> Vec<u8> {
        s.encode_utf16().flat_map(u16::to_le_bytes).collect()
    }

    #[test]
    fn lists() {
        let out = "  NAME              STATE           VERSION\r\n\
                   * Ubuntu            Running         2\r\n\
                   \x20 Debian            Stopped         1\r\n\
                   \x20 docker-desktop    Stopped         2\r\n\
                   \x20 Collie-2          Stopped         2\r\n";
        let want = vec![
            Distro { name: "Ubuntu".into(), version: 2, default: true },
            Distro { name: "Debian".into(), version: 1, default: false },
            Distro { name: "Collie-2".into(), version: 2, default: false },
        ];
        assert_eq!(parse_list(out), want);
        assert_eq!(parse_list(&text(&utf16le(out))), want);
        // In Japanese, as WSL prints it there.
        let ja = "  名前      状態      バージョン\n* Ubuntu    実行中    2\n";
        assert_eq!(parse_list(&text(&utf16le(ja))), want[..1]);
        assert_eq!(parse_list(ja), want[..1]);
        // None yet: a message, nothing to parse.
        assert_eq!(parse_list("Windows Subsystem for Linux has no installed distributions.\r\n"), vec![]);
    }

    #[test]
    fn decodes() {
        assert_eq!(text(b"0.7.59\n"), "0.7.59\n");
        assert_eq!(text(&utf16le("WSL version: 2.6.1")), "WSL version: 2.6.1");
        let mut bom = vec![0xFF, 0xFE];
        bom.extend(utf16le("状態"));
        assert_eq!(text(&bom), "状態");
        assert_eq!(text("ログ".as_bytes()), "ログ");
    }

    #[test]
    fn names() {
        assert!(valid_name("Ubuntu-24.04"));
        assert!(valid_name("my_distro"));
        assert!(!valid_name(""));
        assert!(!valid_name("a b"));
        assert!(!valid_name("a;b"));
        assert!(!valid_name("-d"));
        assert!(!valid_name(".hidden"));
        assert!(!valid_name(&"a".repeat(65)));
        let d = |n: &str| Distro { name: n.into(), version: 2, default: false };
        assert_eq!(new_name(&[]), "Collie");
        assert_eq!(new_name(&[d("collie")]), "Collie-2");
        assert_eq!(new_name(&[d("Collie"), d("Collie-2")]), "Collie-3");
    }

    #[test]
    fn replacing() {
        assert!(replaces("0.7.60", None));
        assert!(replaces("v0.7.60", Some("0.7.59")));
        assert!(!replaces("0.7.60", Some("0.7.60")));
        // Collie updated itself past the app's.
        assert!(!replaces("0.7.60", Some("0.7.61")));
        assert!(replaces("0.7.60-2-gabc1234-dirty", Some("0.7.60-2-gabc1234-dirty")));
        assert!(replaces("0.7.60", Some("dev-abc1234")));
    }

    #[test]
    fn awake_answers() {
        let at = |status: &str, body: &str| format!("HTTP/1.1 {status}\r\nContent-Type: application/json\r\n\r\n{body}");
        assert!(awake_answer(&at("200 OK", "{\"awake\":true}\n")));
        assert!(awake_answer(&at("200 OK", "{\"awake\": true}")));
        assert!(!awake_answer(&at("200 OK", "{\"awake\":false}")));
        assert!(!awake_answer(&at("401 Unauthorized", "{\"awake\":true}")));
        assert!(!awake_answer(""));
    }

    #[test]
    fn choices() {
        let dir = std::env::temp_dir().join(format!("collie-wsl-test-{}", std::process::id()));
        assert_eq!(chosen(&dir), None);
        choose(&dir, "Ubuntu").unwrap();
        assert_eq!(chosen(&dir).as_deref(), Some("Ubuntu"));
        fs::write(dir.join("distro"), "bad name").unwrap();
        assert_eq!(chosen(&dir), None);
        let _ = fs::remove_dir_all(&dir);
    }
}
