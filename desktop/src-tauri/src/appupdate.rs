//! The app's own updates (tauri-plugin-updater). Each release puts the app
//! and latest-<os>.json, its version and signature, next to it (`release
//! app` in tools/release); the app looks there a few minutes after it
//! starts and every six hours, and downloads a newer app. The updater takes
//! only an app signed with Collie's release key (tauri.conf.json) for the
//! version it says.
//!
//! What follows is Settings → Updates in Collie: with Install updates
//! automatically on, the app installs the update once Collie has had
//! nothing in use for ten minutes (its own count, GET /api/desktop/state),
//! and starts again; with it off, it tells you in a notification, and the
//! menu's item becomes Update and Restart. Installing stops Collie and its
//! agents, as quitting does.
//!
//! Builds of a release only, which `mise run desktop` and
//! tools/desktop-windows.sh mark (COLLIE_APP_UPDATES): not those of other
//! commits, nor `tauri dev`'s.

use std::fs;
use std::sync::atomic::{AtomicBool, Ordering::SeqCst};
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::{Duration, Instant};

use tauri::menu::MenuItem;
use tauri::{AppHandle, Manager, Wry};
use tauri_plugin_updater::{Update, UpdaterExt};

use crate::{Desktop, collie, japanese, notify};

/// When the app first looks for an update, and then how often.
const FIRST: Duration = Duration::from_secs(3 * 60);
const EVERY: Duration = Duration::from_secs(6 * 60 * 60);
/// How long Collie must have had nothing in use before the app installs an
/// update by itself (Collie waits as long for its own: internal/update).
const QUIET: Duration = Duration::from_secs(10 * 60);
/// How long looking for an update and downloading it may take.
const TIMEOUT: Duration = Duration::from_secs(20 * 60);

/// The menu item's id.
pub const ITEM: &str = "update";

#[derive(Default)]
pub struct Updates {
    /// The update downloaded and checked, waiting to be installed.
    ready: Mutex<Option<Ready>>,
    /// Looking for an update, downloading or installing one: one at a time.
    busy: AtomicBool,
    /// The version the app has told you about.
    told: Mutex<Option<String>>,
    /// The menu's item for updates.
    item: Mutex<Option<MenuItem<Wry>>>,
}

struct Ready {
    update: Update,
    bytes: Vec<u8>,
}

/// Whether this build updates itself.
pub fn enabled() -> bool {
    !cfg!(debug_assertions) && option_env!("COLLIE_APP_UPDATES") == Some("1")
}

/// The menu's item for updates, which `start` keeps saying what there is.
pub fn item(app: &AppHandle, d: &Desktop) -> tauri::Result<MenuItem<Wry>> {
    let item = MenuItem::with_id(app, ITEM, text(&State::Idle), true, None::<&str>)?;
    *d.update.item.lock().unwrap() = Some(item.clone());
    Ok(item)
}

/// Looks for updates from now on, and installs them as Collie's settings
/// say.
pub fn start(app: &AppHandle, d: &Arc<Desktop>) {
    let (app, d) = (app.clone(), d.clone());
    thread::spawn(move || {
        thread::sleep(FIRST);
        let mut checked: Option<Instant> = None;
        let mut quiet: Option<Instant> = None;
        loop {
            if d.quitting.load(SeqCst) {
                return;
            }
            if checked.is_none_or(|t| t.elapsed() >= EVERY) {
                checked = Some(Instant::now());
                match check(&app, &d) {
                    Err(e) if e != BUSY => collie::note(&d.paths.log, &format!("looking for an update of the app: {e}")),
                    _ => {}
                }
            }
            let version = d.update.ready.lock().unwrap().as_ref().map(|r| r.update.version.clone());
            if let Some(version) = version {
                match ask(&d) {
                    Some(s) if s.auto_update => {
                        quiet = if s.busy == 0 { quiet.or(Some(Instant::now())) } else { None };
                        if quiet.is_some_and(|t| t.elapsed() >= QUIET) {
                            quiet = None;
                            install(&app, &d);
                        }
                    }
                    Some(_) => {
                        quiet = None;
                        if d.update.told.lock().unwrap().as_deref() != Some(version.as_str()) {
                            tell(&d, &version);
                        }
                    }
                    // Collie isn't running (or is starting again): nothing
                    // to go by.
                    None => quiet = None,
                }
            }
            thread::sleep(Duration::from_secs(60));
        }
    });
}

/// The menu's item was chosen: update and restart, or look for an update
/// now and say what there is.
pub fn chosen(app: &AppHandle, d: &Arc<Desktop>) {
    let (app, d) = (app.clone(), d.clone());
    thread::spawn(move || {
        if d.update.ready.lock().unwrap().is_some() {
            install(&app, &d);
            return;
        }
        let current = app.package_info().version.to_string();
        let ja = japanese();
        match check(&app, &d) {
            Ok(Some(version)) => tell(&d, &version),
            Ok(None) if ja => notify::tell("Collie は最新です", &format!("バージョン {current} が最新です。"), "app-update"),
            Ok(None) => notify::tell("Collie is up to date", &format!("Version {current} is the latest."), "app-update"),
            Err(e) if e == BUSY => {}
            Err(e) if ja => notify::tell("アップデートを確認できませんでした", &e, "app-update"),
            Err(e) => notify::tell("Couldn't check for updates", &e, "app-update"),
        }
    });
}

const BUSY: &str = "busy";

/// Looks for a newer app and downloads it: its version, if there is one.
fn check(app: &AppHandle, d: &Desktop) -> Result<Option<String>, String> {
    if d.update.busy.swap(true, SeqCst) {
        return Err(BUSY.into());
    }
    show(d, &State::Checking);
    let found = fetch(app, d);
    d.update.busy.store(false, SeqCst);
    show(d, &state(d));
    found
}

fn fetch(app: &AppHandle, d: &Desktop) -> Result<Option<String>, String> {
    let updater = app.updater_builder().timeout(TIMEOUT).build().map_err(|e| e.to_string())?;
    let Some(update) = tauri::async_runtime::block_on(updater.check()).map_err(|e| e.to_string())? else {
        return Ok(None);
    };
    let version = update.version.clone();
    if d.update.ready.lock().unwrap().as_ref().is_some_and(|r| r.update.version == version) {
        return Ok(Some(version));
    }
    // (download checks the signature)
    let bytes = tauri::async_runtime::block_on(update.download(|_, _| {}, || {})).map_err(|e| e.to_string())?;
    collie::note(&d.paths.log, &format!("downloaded the app's update to {version}"));
    *d.update.ready.lock().unwrap() = Some(Ready { update, bytes });
    Ok(Some(version))
}

/// What Collie says that matters here.
#[derive(serde::Deserialize)]
#[serde(rename_all = "camelCase")]
struct CollieState {
    /// Settings → Updates → Install updates automatically.
    auto_update: bool,
    /// How many things are in use: sessions at work, terminals, previews.
    busy: u64,
}

fn ask(d: &Desktop) -> Option<CollieState> {
    let (port, token) = d.at.lock().unwrap().clone()?;
    serde_json::from_str(&collie::get(port, &token, "/api/desktop/state")?).ok()
}

/// Tells you that version is ready.
fn tell(d: &Desktop, version: &str) {
    *d.update.told.lock().unwrap() = Some(version.to_string());
    // Where the menu is.
    let (en_menu, ja_menu) = if cfg!(windows) {
        ("the Collie icon in the taskbar's corner", "タスクバーの隅の Collie アイコン")
    } else {
        ("the Collie icon in the menu bar", "メニューバーの Collie アイコン")
    };
    if japanese() {
        notify::tell(
            &format!("Collie {version} にアップデートできます"),
            &format!("{ja_menu}から「アップデートして再起動」を選んでください。Collie とエージェントはいったん止まります。"),
            "app-update",
        );
    } else {
        notify::tell(
            &format!("Collie {version} is ready"),
            &format!("Choose Update and Restart from {en_menu}. Collie and its agents stop for a moment."),
            "app-update",
        );
    }
}

/// Installs the update downloaded and starts the app again.
fn install(app: &AppHandle, d: &Arc<Desktop>) {
    if d.quitting.load(SeqCst) || d.update.busy.swap(true, SeqCst) {
        return;
    }
    let Some(ready) = d.update.ready.lock().unwrap().take() else {
        d.update.busy.store(false, SeqCst);
        return;
    };
    show(d, &State::Installing);
    let version = ready.update.version.clone();
    collie::note(&d.paths.log, &format!("updating the app to {version}"));
    // Opened again as it was: with the window closed, it stays closed.
    let hidden = app.get_webview_window(crate::MAIN).is_some_and(|w| !w.is_visible().unwrap_or(true));
    if hidden {
        let _ = fs::write(d.paths.app.join(HIDDEN), b"");
    }
    match put(app, d, &ready) {
        // (macOS: it quits, stopping Collie as quitting does, and opens
        // again.)
        Ok(()) => app.restart(),
        Err(e) => {
            let _ = fs::remove_file(d.paths.app.join(HIDDEN));
            collie::note(&d.paths.log, &format!("updating the app: {e}"));
            *d.update.ready.lock().unwrap() = Some(ready);
            d.update.busy.store(false, SeqCst);
            show(d, &state(d));
            if japanese() {
                notify::tell("Collie をアップデートできませんでした", &e, "app-update");
            } else {
                notify::tell("Couldn't update Collie", &e, "app-update");
            }
        }
    }
}

/// Puts the new app in place of this one. On Windows, its installer does,
/// once the app has ended (Update::install ends it): so Collie stops first,
/// and starts again if the installer couldn't.
fn put(app: &AppHandle, d: &Arc<Desktop>, ready: &Ready) -> Result<(), String> {
    #[cfg(windows)]
    {
        crate::quit(app, d);
        let e = match ready.update.install(&ready.bytes) {
            Ok(()) => "the installer didn't start".to_string(),
            Err(e) => e.to_string(),
        };
        // Still here: the installer didn't start.
        d.quitting.store(false, SeqCst);
        crate::show_main(app);
        if !d.starting.swap(true, SeqCst) {
            let (app, d) = (app.clone(), d.clone());
            thread::spawn(move || crate::run(&app, &d));
        }
        Err(e)
    }
    #[cfg(not(windows))]
    {
        let _ = (app, d);
        ready.update.install(&ready.bytes).map_err(|e| e.to_string())
    }
}

/// A file in the app's folder while it updates with the window closed.
const HIDDEN: &str = "update-hidden";

/// Whether the app starts again after an update with its window closed.
pub fn start_hidden(d: &Desktop) -> bool {
    fs::remove_file(d.paths.app.join(HIDDEN)).is_ok()
}

enum State {
    Idle,
    Checking,
    Ready(String),
    Installing,
}

fn state(d: &Desktop) -> State {
    match d.update.ready.lock().unwrap().as_ref() {
        Some(r) => State::Ready(r.update.version.clone()),
        None => State::Idle,
    }
}

fn text(s: &State) -> String {
    let ja = japanese();
    match s {
        State::Idle if ja => "アップデートを確認…".into(),
        State::Idle => "Check for Updates…".into(),
        State::Checking if ja => "アップデートを確認中…".into(),
        State::Checking => "Checking for Updates…".into(),
        State::Ready(v) if ja => format!("アップデートして再起動 ({v})"),
        State::Ready(v) => format!("Update and Restart ({v})"),
        State::Installing if ja => "アップデート中…".into(),
        State::Installing => "Updating…".into(),
    }
}

fn show(d: &Desktop, s: &State) {
    if let Some(item) = d.update.item.lock().unwrap().as_ref() {
        let _ = item.set_text(text(s));
        let _ = item.set_enabled(matches!(s, State::Idle | State::Ready(_)));
    }
}
