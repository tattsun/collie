//! Collie for the Mac: a window onto a Collie that runs on this Mac, for
//! you alone.
//!
//! The app runs `collie desktop`, which runs the server, starts it again if
//! it stops and installs its updates (internal/desktop in Collie). It signs
//! you in with Collie's setup token, opens Collie's previews in windows of
//! its own (they need its sign-in) and other sites in your browser, shows
//! Collie's notifications in the notification center, and stops Collie and
//! its agents when you quit it. Closing the window leaves Collie running:
//! the menu bar icon opens it again.

mod collie;
#[cfg(target_os = "macos")]
mod dialogs;
mod notify;

use std::fs::File;
use std::sync::atomic::{AtomicBool, AtomicU16, AtomicUsize, Ordering::SeqCst};
use std::sync::{Arc, Mutex, OnceLock};
use std::thread;
use std::time::Duration;

use tauri::menu::{Menu, MenuItem, PredefinedMenuItem};
use tauri::tray::TrayIconBuilder;
use tauri::webview::{DownloadEvent, NewWindowFeatures, NewWindowResponse, PageLoadEvent};
use tauri::{AppHandle, Manager, RunEvent, Url, WebviewUrl, WebviewWindow, WebviewWindowBuilder, WindowEvent, Wry};
use tauri_plugin_opener::OpenerExt;

const MAIN: &str = "main";

/// The page the app shows while Collie starts, or when it can't
/// (desktop/ui).
const PAGE: &str = "tauri://localhost/index.html";

/// How long Collie may take to start, and to stop (it gives the server 20
/// seconds before it kills it).
const START: Duration = Duration::from_secs(90);
const STOP: Duration = Duration::from_secs(30);

struct Desktop {
    paths: collie::Paths,
    /// Collie's port, 0 until it is known.
    port: AtomicU16,
    collie: Mutex<Option<collie::Running>>,
    lock: Mutex<Option<File>>,
    /// Collie is being started: one start at a time.
    starting: AtomicBool,
    quitting: AtomicBool,
    windows: AtomicUsize,
}

fn main() {
    let paths = match collie::Paths::new() {
        Ok(p) => p,
        Err(e) => {
            eprintln!("Collie: {e}");
            std::process::exit(1);
        }
    };
    let d = Arc::new(Desktop {
        paths,
        port: AtomicU16::new(0),
        collie: Mutex::new(None),
        lock: Mutex::new(None),
        starting: AtomicBool::new(false),
        quitting: AtomicBool::new(false),
        windows: AtomicUsize::new(0),
    });
    let (setup_d, window_d, run_d) = (d.clone(), d.clone(), d.clone());
    tauri::Builder::default()
        .plugin(tauri_plugin_opener::init())
        .invoke_handler(tauri::generate_handler![notify::notify])
        .setup(move |app| {
            setup(app.handle(), &setup_d)?;
            Ok(())
        })
        .on_window_event(move |w, event| {
            // Closing the window keeps Collie running; the menu bar icon
            // and the Dock open it again.
            if let WindowEvent::CloseRequested { api, .. } = event {
                if w.label() == MAIN && !window_d.quitting.load(SeqCst) {
                    api.prevent_close();
                    let _ = w.hide();
                }
            }
        })
        .build(tauri::generate_context!())
        .expect("error while building the Collie app")
        .run(move |app, event| match event {
            RunEvent::ExitRequested { code: None, api, .. } => api.prevent_exit(),
            // Quit (⌘Q, the Dock, the menu bar icon, logging out): stop
            // Collie and its agents first.
            RunEvent::Exit => quit(app, &run_d),
            #[cfg(target_os = "macos")]
            RunEvent::Reopen { .. } => show_main(app),
            _ => {}
        });
}

fn setup(app: &AppHandle, d: &Arc<Desktop>) -> tauri::Result<()> {
    let main = window(app, d, MAIN, WebviewUrl::App("index.html".into()))
        .title("Collie")
        .inner_size(1200.0, 820.0)
        .min_inner_size(420.0, 360.0)
        .build()?;
    #[cfg(target_os = "macos")]
    main.with_webview(|w| dialogs::install(w.inner()))?;
    #[cfg(not(target_os = "macos"))]
    let _ = main;
    notify::install(app);
    tray(app, d)?;
    d.starting.store(true, SeqCst);
    let (app, d) = (app.clone(), d.clone());
    thread::spawn(move || run(&app, &d));
    Ok(())
}

/// Starts Collie and opens it in the window, then watches it. The caller
/// has set `starting`.
fn run(app: &AppHandle, d: &Arc<Desktop>) {
    let started = start(app, d);
    d.starting.store(false, SeqCst);
    match started {
        Ok(()) => watch(app, d),
        Err(e) => failed(app, d, &e),
    }
}

fn start(app: &AppHandle, d: &Desktop) -> Result<(), String> {
    {
        let mut lock = d.lock.lock().unwrap();
        if lock.is_none() {
            *lock = Some(collie::lock(&d.paths)?);
        }
    }
    let bundled = std::env::current_exe()
        .map_err(|e| e.to_string())?
        .with_file_name("collie-server");
    collie::install(&bundled, &d.paths.exe)?;
    let port = collie::pick_port(&d.paths).ok_or("no free ports for Collie: 7870–7874 and the others are in use")?;
    d.port.store(port, SeqCst);
    let path = collie::shell_path(&d.paths.home);
    let mut running = collie::start(&d.paths, port, &path)?;
    let ready = running.wait_ready(port, START).and_then(|()| collie::token(&d.paths));
    let token = match ready {
        Ok(token) => token,
        Err(e) => {
            running.stop(STOP);
            return Err(e);
        }
    };
    *d.collie.lock().unwrap() = Some(running);
    notify::allow(app, port);
    let mut url = Url::parse(&format!("http://127.0.0.1:{port}/")).map_err(|e| e.to_string())?;
    url.query_pairs_mut().append_pair("token", &token);
    let main = app.get_webview_window(MAIN).ok_or("the window is gone")?;
    main.navigate(url).map_err(|e| e.to_string())
}

/// Shows the page saying what went wrong when Collie stops for good
/// (`collie desktop` gave up starting it again).
fn watch(app: &AppHandle, d: &Desktop) {
    loop {
        thread::sleep(Duration::from_secs(1));
        if d.quitting.load(SeqCst) {
            return;
        }
        let mut cur = d.collie.lock().unwrap();
        let Some(running) = cur.as_mut() else {
            return; // started again: that start watches it
        };
        if let Some(status) = running.exited() {
            cur.take();
            drop(cur);
            failed(app, d, &format!("Collie stopped ({status})"));
            return;
        }
    }
}

fn failed(app: &AppHandle, d: &Desktop, error: &str) {
    if d.quitting.load(SeqCst) {
        return;
    }
    let tail = collie::log_tail(&d.paths, 30);
    let detail = if tail.is_empty() { error.to_string() } else { format!("{error}\n\n{tail}") };
    let mut url = Url::parse(PAGE).unwrap();
    url.query_pairs_mut()
        .append_pair("error", &detail)
        .append_pair("log", &d.paths.log.to_string_lossy());
    if let Some(w) = app.get_webview_window(MAIN) {
        let _ = w.navigate(url);
        let _ = w.show();
        let _ = w.set_focus();
    }
}

/// Restart Collie (the menu bar icon): stop it, start it again.
fn restart(app: &AppHandle, d: &Arc<Desktop>) {
    if d.quitting.load(SeqCst) || d.starting.swap(true, SeqCst) {
        return;
    }
    let (app, d) = (app.clone(), d.clone());
    thread::spawn(move || {
        if let Some(w) = app.get_webview_window(MAIN) {
            let _ = w.navigate(Url::parse(PAGE).unwrap());
            let _ = w.show();
        }
        let old = d.collie.lock().unwrap().take();
        if let Some(old) = old {
            old.stop(STOP);
        }
        run(&app, &d);
    });
}

fn quit(app: &AppHandle, d: &Desktop) {
    if d.quitting.swap(true, SeqCst) {
        return;
    }
    for w in app.webview_windows().values() {
        let _ = w.hide();
    }
    let running = d.collie.lock().unwrap().take();
    if let Some(running) = running {
        running.stop(STOP);
    }
}

fn show_main(app: &AppHandle) {
    if let Some(w) = app.get_webview_window(MAIN) {
        let _ = w.show();
        let _ = w.unminimize();
        let _ = w.set_focus();
    }
}

/// Where a page is.
#[derive(Debug, PartialEq)]
enum Place {
    /// The app's own page (desktop/ui).
    App,
    /// A blank window, or a page made in one (blob:, data:).
    Blank,
    Collie,
    /// One of Collie's previews of the agents' servers: these need
    /// Collie's sign-in, which only the app's windows have.
    Preview,
    /// Anywhere else: for your browser.
    Outside,
}

fn place(url: &Url, port: u16) -> Place {
    match url.scheme() {
        "tauri" => Place::App,
        "about" | "blob" | "data" => Place::Blank,
        "http" if port != 0 && matches!(url.host_str(), Some("127.0.0.1" | "localhost")) => match url.port() {
            Some(p) if p == port => Place::Collie,
            Some(p) if p > port && p <= port + 4 => Place::Preview,
            _ => Place::Outside,
        },
        _ => Place::Outside,
    }
}

/// A window of the app, with what every one of them does with links,
/// new windows and downloads.
fn window<'a>(app: &'a AppHandle, d: &Arc<Desktop>, label: &str, url: WebviewUrl) -> WebviewWindowBuilder<'a, Wry, AppHandle> {
    let main = label == MAIN;
    // Whether a page other than a blank one has been shown.
    let loaded = Arc::new(AtomicBool::new(false));
    let navigation = {
        let (app, d, loaded, label) = (app.clone(), d.clone(), loaded.clone(), label.to_string());
        move |url: &Url| match place(url, d.port.load(SeqCst)) {
            Place::App => main,
            Place::Blank | Place::Collie => true,
            Place::Preview if main => {
                open_window(&app, &d, url.clone());
                false
            }
            Place::Preview => true,
            Place::Outside => {
                open_outside(&app, url);
                if !main && !loaded.load(SeqCst) {
                    // A window opened for this link (window.open, then the
                    // address): it has nothing else to show.
                    close_later(&app, &label);
                }
                false
            }
        }
    };
    let new_window = {
        let (app, d) = (app.clone(), d.clone());
        move |url: Url, features: NewWindowFeatures| match place(&url, d.port.load(SeqCst)) {
            Place::Outside => {
                open_outside(&app, &url);
                NewWindowResponse::Deny
            }
            Place::App => NewWindowResponse::Deny,
            _ => match popup(&app, &d, features) {
                Some(window) => NewWindowResponse::Create { window },
                None => NewWindowResponse::Deny,
            },
        }
    };
    let mut b = WebviewWindowBuilder::new(app, label, url)
        .on_navigation(navigation)
        .on_new_window(new_window)
        .on_page_load(move |_, payload| {
            if matches!(payload.event(), PageLoadEvent::Finished) && payload.url().scheme() != "about" {
                loaded.store(true, SeqCst);
            }
        })
        // Downloads go to Downloads, numbered as in a browser when the name
        // is taken.
        .on_download(|_, event| {
            if let DownloadEvent::Finished { url, success: false, .. } = event {
                eprintln!("Collie: download failed: {url}");
            }
            true
        });
    if !main {
        b = b.on_document_title_changed(|w, title| {
            let _ = w.set_title(&title);
        });
    }
    b
}

/// A window a page asked for (window.open, a link to a new tab): it shares
/// the opener's settings, as WebKit needs.
fn popup(app: &AppHandle, d: &Arc<Desktop>, features: NewWindowFeatures) -> Option<WebviewWindow> {
    let label = format!("window-{}", d.windows.fetch_add(1, SeqCst));
    window(app, d, &label, WebviewUrl::External("about:blank".parse().ok()?))
        .title("Collie")
        .inner_size(1100.0, 780.0)
        .window_features(features)
        .build()
        .ok()
}

/// A window for url, opened after the navigation handler returns (it runs
/// inside WebKit's callback).
fn open_window(app: &AppHandle, d: &Arc<Desktop>, url: Url) {
    let (app, d) = (app.clone(), d.clone());
    thread::spawn(move || {
        let label = format!("window-{}", d.windows.fetch_add(1, SeqCst));
        let _ = window(&app, &d, &label, WebviewUrl::External(url))
            .title("Collie")
            .inner_size(1100.0, 780.0)
            .build();
    });
}

fn close_later(app: &AppHandle, label: &str) {
    let (app, label) = (app.clone(), label.to_string());
    thread::spawn(move || {
        if let Some(w) = app.get_webview_window(&label) {
            let _ = w.close();
        }
    });
}

/// Opens a link in your browser (or mail app): only web and mail links.
fn open_outside(app: &AppHandle, url: &Url) {
    if matches!(url.scheme(), "http" | "https" | "mailto") {
        let _ = app.opener().open_url(url.as_str(), None::<&str>);
    }
}

fn tray(app: &AppHandle, d: &Arc<Desktop>) -> tauri::Result<()> {
    let ja = japanese();
    let label = |en: &'static str, ja_text: &'static str| if ja { ja_text } else { en };
    let open = MenuItem::with_id(app, "open", label("Open Collie", "Collie を開く"), true, None::<&str>)?;
    let restart_item = MenuItem::with_id(app, "restart", label("Restart Collie", "Collie を再起動"), true, None::<&str>)?;
    let log = MenuItem::with_id(app, "log", label("Show Log", "ログを表示"), true, None::<&str>)?;
    let quit_item = MenuItem::with_id(app, "quit", label("Quit Collie", "Collie を終了"), true, None::<&str>)?;
    let separator = PredefinedMenuItem::separator(app)?;
    let menu = Menu::with_items(app, &[&open, &restart_item, &log, &separator, &quit_item])?;
    let d = d.clone();
    TrayIconBuilder::with_id("collie")
        // Drawn by its alpha alone: macOS colors it for the menu bar.
        .icon_templated(tauri::include_image!("icons/tray.png"))
        .tooltip("Collie")
        .menu(&menu)
        .show_menu_on_left_click(true)
        .on_menu_event(move |app, event| match event.id().as_ref() {
            "open" => show_main(app),
            "restart" => restart(app, &d),
            "log" => {
                let _ = app.opener().reveal_item_in_dir(&d.paths.log);
            }
            "quit" => app.exit(0),
            _ => {}
        })
        .build(app)?;
    Ok(())
}

/// Whether your Mac's first language is Japanese (the app's own words:
/// the menu bar icon's menu and the alerts' Cancel).
pub fn japanese() -> bool {
    static JA: OnceLock<bool> = OnceLock::new();
    *JA.get_or_init(|| {
        sys_locale::get_locales()
            .next()
            .is_some_and(|l| l.to_lowercase().starts_with("ja"))
    })
}

#[cfg(test)]
mod tests {
    use super::{Place, place};
    use tauri::Url;

    #[test]
    fn places() {
        let at = |u: &str| place(&Url::parse(u).unwrap(), 7870);
        assert_eq!(at("tauri://localhost/index.html"), Place::App);
        assert_eq!(at("about:blank"), Place::Blank);
        assert_eq!(at("http://127.0.0.1:7870/s/abc"), Place::Collie);
        assert_eq!(at("http://localhost:7870/"), Place::Collie);
        assert_eq!(at("http://127.0.0.1:7871/"), Place::Preview);
        assert_eq!(at("http://127.0.0.1:7874/x"), Place::Preview);
        assert_eq!(at("http://127.0.0.1:7875/"), Place::Outside);
        assert_eq!(at("http://localhost:3000/"), Place::Outside);
        assert_eq!(at("https://127.0.0.1:7870/"), Place::Outside);
        assert_eq!(at("https://github.com/tattsun/collie"), Place::Outside);
        // Before Collie has a port, nothing is Collie's.
        assert_eq!(place(&Url::parse("http://127.0.0.1:7870/").unwrap(), 0), Place::Outside);
    }
}
