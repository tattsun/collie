//! Collie for the Mac and for Windows: a window onto a Collie that runs on
//! this computer, for you alone. On Windows, Collie runs in WSL (wsl.rs).
//!
//! The app runs `collie desktop`, which runs the server, starts it again if
//! it stops and installs its updates (internal/desktop in Collie). It signs
//! you in with Collie's setup token, opens Collie's previews in windows of
//! its own (they need its sign-in) and other sites in your browser, shows
//! Collie's notifications in the notification center, and stops Collie and
//! its agents when you quit it. Closing the window leaves Collie running:
//! the menu bar icon (on Windows, the tray icon) opens it again. The app
//! updates itself as well (appupdate.rs).

// On Windows, an app without a console: otherwise Windows opens a terminal
// beside it, and closing that quits the app. (`tauri dev` keeps the console
// for the app's output.)
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod appupdate;
mod collie;
#[cfg(target_os = "macos")]
mod dialogs;
mod notify;
mod wsl;

use std::fs::File;
use std::sync::atomic::{AtomicBool, AtomicU16, AtomicUsize, Ordering::SeqCst};
use std::sync::{Arc, Mutex, OnceLock};
use std::thread;
use std::time::Duration;

use tauri::menu::{IsMenuItem, Menu, MenuItem, PredefinedMenuItem};
#[cfg(windows)]
use tauri::tray::{MouseButton, MouseButtonState, TrayIconEvent};
use tauri::tray::TrayIconBuilder;
use tauri::webview::{DownloadEvent, NewWindowFeatures, NewWindowResponse, PageLoadEvent};
use tauri::{AppHandle, Manager, RunEvent, Url, WebviewUrl, WebviewWindow, WebviewWindowBuilder, WindowEvent, Wry};
use tauri_plugin_opener::OpenerExt;

const MAIN: &str = "main";

/// The page the app shows while Collie starts, or when it can't
/// (desktop/ui). WebView2 serves the app's pages over http.
#[cfg(not(windows))]
const PAGE: &str = "tauri://localhost/index.html";
#[cfg(windows)]
const PAGE: &str = "http://tauri.localhost/index.html";

/// The page where you choose the WSL distribution Collie runs in (Windows).
#[cfg(windows)]
const SETUP: &str = "http://tauri.localhost/setup.html";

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
    /// Collie's port and setup token while it runs: for asking it
    /// (wsl::keep_awake, appupdate).
    at: Mutex<Option<(u16, String)>>,
    /// The app's own updates (appupdate.rs).
    update: appupdate::Updates,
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
        at: Mutex::new(None),
        update: appupdate::Updates::default(),
    });
    let (setup_d, window_d, run_d) = (d.clone(), d.clone(), d.clone());
    let builder = tauri::Builder::default();
    // Opening the app again (the Start menu, a second click) shows the one
    // that runs: macOS does that for apps by itself.
    #[cfg(windows)]
    let builder = builder.plugin(tauri_plugin_single_instance::init(|app, _, _| show_main(app)));
    builder
        // The opener opens links from here (open_outside, Show Log), not
        // from pages. Its script for pages would take every click on a
        // link to a new tab, cancel it and ask the opener, which Collie's
        // pages may not: the links did nothing. Without it, such a click
        // asks for a new window, and window() decides where it goes.
        .plugin(tauri_plugin_opener::Builder::new().open_js_links_on_click(false).build())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .manage(d.clone())
        .invoke_handler(tauri::generate_handler![notify::notify, distros, use_distro, create_distro])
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
        .visible(!appupdate::start_hidden(d))
        .build()?;
    #[cfg(target_os = "macos")]
    main.with_webview(|w| dialogs::install(w.inner()))?;
    #[cfg(not(target_os = "macos"))]
    let _ = main;
    notify::install(app);
    tray(app, d)?;
    #[cfg(windows)]
    {
        let d = d.clone();
        wsl::keep_awake(move || d.at.lock().unwrap().clone());
    }
    if appupdate::enabled() {
        appupdate::start(app, d);
    }
    d.starting.store(true, SeqCst);
    let (app, d) = (app.clone(), d.clone());
    thread::spawn(move || run(&app, &d));
    Ok(())
}

/// Starts Collie and opens it in the window, then watches it. The caller
/// has set `starting`. On Windows, without a WSL distribution chosen yet,
/// it shows the page to choose one instead.
fn run(app: &AppHandle, d: &Arc<Desktop>) {
    #[cfg(windows)]
    if wsl::chosen(&d.paths.app).is_none() {
        choose(app);
        d.starting.store(false, SeqCst);
        return;
    }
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
    #[cfg(unix)]
    let (mut running, port) = {
        let bundled = std::env::current_exe()
            .map_err(|e| e.to_string())?
            .with_file_name("collie-server");
        collie::install(&bundled, &d.paths.exe)?;
        let port = pick_port(d)?;
        let path = collie::shell_path(&d.paths.home);
        (collie::start(&d.paths, port, &path)?, port)
    };
    #[cfg(windows)]
    let distro = wsl::chosen(&d.paths.app).ok_or("no WSL distribution chosen")?;
    #[cfg(windows)]
    let (mut running, port) = {
        // The Linux build of Collie, and its version
        // (tools/desktop-windows.sh puts both into the app).
        let dir = app.path().resource_dir().map_err(|e| e.to_string())?;
        let bundled = dir.join("collie-linux");
        let version = std::fs::read_to_string(dir.join("collie-linux.version")).map_err(|e| format!("{}: {e}", dir.display()))?;
        wsl::install(&distro, &bundled, &version)?;
        let port = pick_port(d)?;
        (wsl::start(&distro, port, &d.paths.log)?, port)
    };
    #[cfg(unix)]
    let token = || collie::token(&d.paths);
    #[cfg(windows)]
    let token = || wsl::token(&distro);
    let ready = running.wait_ready(port, START).and_then(|()| token());
    let token = match ready {
        Ok(token) => token,
        Err(e) => {
            running.stop(STOP);
            return Err(e);
        }
    };
    *d.collie.lock().unwrap() = Some(running);
    *d.at.lock().unwrap() = Some((port, token.clone()));
    notify::allow(app, port);
    let mut url = Url::parse(&format!("http://127.0.0.1:{port}/")).map_err(|e| e.to_string())?;
    url.query_pairs_mut().append_pair("token", &token);
    let main = app.get_webview_window(MAIN).ok_or("the window is gone")?;
    main.navigate(url).map_err(|e| e.to_string())
}

fn pick_port(d: &Desktop) -> Result<u16, String> {
    let port = collie::pick_port(&d.paths).ok_or("no free ports for Collie: 7870–7874 and the others are in use")?;
    d.port.store(port, SeqCst);
    Ok(port)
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
            *d.at.lock().unwrap() = None;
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
    collie::note(&d.paths.log, error);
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
        stop_collie(&d);
        run(&app, &d);
    });
}

/// Stops Collie, if it runs, and waits for it.
fn stop_collie(d: &Desktop) {
    let old = d.collie.lock().unwrap().take();
    *d.at.lock().unwrap() = None;
    if let Some(old) = old {
        old.stop(STOP);
    }
}

/// Shows the page to choose the WSL distribution (Windows).
#[cfg(windows)]
fn choose(app: &AppHandle) {
    if let Some(w) = app.get_webview_window(MAIN) {
        let _ = w.navigate(Url::parse(SETUP).unwrap());
        let _ = w.show();
        let _ = w.set_focus();
    }
}

/// Change the WSL distribution (the tray icon, Windows): stop Collie and
/// show the page to choose one. Collie starts again from there, or from
/// Restart Collie in the one chosen before.
#[cfg(windows)]
fn change_distro(app: &AppHandle, d: &Arc<Desktop>) {
    if d.quitting.load(SeqCst) || d.starting.swap(true, SeqCst) {
        return;
    }
    let (app, d) = (app.clone(), d.clone());
    thread::spawn(move || {
        if let Some(w) = app.get_webview_window(MAIN) {
            let _ = w.navigate(Url::parse(PAGE).unwrap());
            let _ = w.show();
        }
        stop_collie(&d);
        choose(&app);
        d.starting.store(false, SeqCst);
    });
}

/// Starts Collie in the distribution just chosen (Windows), unless it is
/// being started already.
#[cfg(windows)]
fn begin(app: &AppHandle) {
    let d = app.state::<Arc<Desktop>>().inner().clone();
    if d.quitting.load(SeqCst) || d.starting.swap(true, SeqCst) {
        return;
    }
    if let Some(w) = app.get_webview_window(MAIN) {
        let _ = w.navigate(Url::parse(PAGE).unwrap());
    }
    let app = app.clone();
    thread::spawn(move || {
        stop_collie(&d);
        run(&app, &d);
    });
}

/// What the page to choose a distribution shows (setup.html, Windows).
#[derive(serde::Serialize)]
struct Distros {
    /// Whether WSL is there, in a version that can run Collie.
    wsl: bool,
    distros: Vec<wsl::Distro>,
    /// The one chosen before.
    chosen: Option<String>,
    /// A name for a new one.
    suggested: String,
}

/// The WSL distributions there are (setup.html).
#[tauri::command]
async fn distros(app: AppHandle) -> Result<Distros, String> {
    #[cfg(windows)]
    {
        let d = app.state::<Arc<Desktop>>().inner().clone();
        return tauri::async_runtime::spawn_blocking(move || {
            if !wsl::installed() {
                return Ok(Distros { wsl: false, distros: vec![], chosen: None, suggested: wsl::new_name(&[]) });
            }
            let distros = wsl::distros()?;
            Ok(Distros { wsl: true, suggested: wsl::new_name(&distros), chosen: wsl::chosen(&d.paths.app), distros })
        })
        .await
        .map_err(|e| e.to_string())?;
    }
    #[cfg(not(windows))]
    {
        let _ = app;
        Err("for Windows".into())
    }
}

/// Runs Collie in the distribution name from now on (setup.html): after
/// checking that it can (wsl::check's answer if not).
#[tauri::command]
async fn use_distro(app: AppHandle, name: String) -> Result<(), String> {
    #[cfg(windows)]
    {
        if !wsl::valid_name(&name) {
            return Err("missing".into());
        }
        let d = app.state::<Arc<Desktop>>().inner().clone();
        let a = app.clone();
        return tauri::async_runtime::spawn_blocking(move || {
            wsl::check(&name)?;
            wsl::choose(&d.paths.app, &name)?;
            begin(&a);
            Ok(())
        })
        .await
        .map_err(|e| e.to_string())?;
    }
    #[cfg(not(windows))]
    {
        let _ = (app, name);
        Err("for Windows".into())
    }
}

/// Makes a distribution called name for Collie and runs Collie in it
/// (setup.html): returns once you have closed the window where WSL asked
/// for your Linux user, with wsl::check's answer if Collie can't run there
/// yet.
#[tauri::command]
async fn create_distro(app: AppHandle, name: String) -> Result<(), String> {
    #[cfg(windows)]
    {
        if !wsl::valid_name(&name) {
            return Err("name".into());
        }
        let d = app.state::<Arc<Desktop>>().inner().clone();
        let a = app.clone();
        return tauri::async_runtime::spawn_blocking(move || {
            wsl::create(&name)?;
            wsl::choose(&d.paths.app, &name)?;
            begin(&a);
            Ok(())
        })
        .await
        .map_err(|e| e.to_string())?;
    }
    #[cfg(not(windows))]
    {
        let _ = (app, name);
        Err("for Windows".into())
    }
}

fn quit(app: &AppHandle, d: &Desktop) {
    if d.quitting.swap(true, SeqCst) {
        return;
    }
    for w in app.webview_windows().values() {
        let _ = w.hide();
    }
    stop_collie(d);
    // For the app opened again after an update, at once.
    d.lock.lock().unwrap().take();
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
        // (How WebView2 serves the app's pages, on Windows.)
        "http" | "https" if url.host_str() == Some("tauri.localhost") => Place::App,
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
    let mut items: Vec<&dyn IsMenuItem<Wry>> = vec![&open, &restart_item];
    #[cfg(windows)]
    let distro = MenuItem::with_id(
        app,
        "distro",
        label("Change WSL Distribution…", "WSL のディストリビューションを変更…"),
        true,
        None::<&str>,
    )?;
    #[cfg(windows)]
    items.push(&distro);
    items.push(&log);
    let update = match appupdate::enabled() {
        true => Some(appupdate::item(app, d)?),
        false => None,
    };
    if let Some(update) = &update {
        items.push(update);
    }
    items.extend([&separator as &dyn IsMenuItem<Wry>, &quit_item]);
    let menu = Menu::with_items(app, &items)?;
    let d = d.clone();
    let b = TrayIconBuilder::with_id("collie").tooltip("Collie").menu(&menu);
    // Drawn by its alpha alone: macOS colors it for the menu bar. Its menu
    // opens with a click there; on Windows, a click opens Collie, and the
    // menu is on the right button.
    #[cfg(not(windows))]
    let b = b.icon_templated(tauri::include_image!("icons/tray.png")).show_menu_on_left_click(true);
    #[cfg(windows)]
    let b = b
        .icon(tauri::include_image!("icons/32x32.png"))
        .show_menu_on_left_click(false)
        .on_tray_icon_event(|tray, event| {
            if let TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. } = event {
                show_main(tray.app_handle());
            }
        });
    b.on_menu_event(move |app, event| match event.id().as_ref() {
        "open" => show_main(app),
        "restart" => restart(app, &d),
        #[cfg(windows)]
        "distro" => change_distro(app, &d),
        appupdate::ITEM => appupdate::chosen(app, &d),
        "log" => {
            let _ = app.opener().reveal_item_in_dir(&d.paths.log);
        }
        "quit" => app.exit(0),
        _ => {}
    })
    .build(app)?;
    Ok(())
}

/// Whether your Mac's (or Windows') first language is Japanese (the app's
/// own words: the menu bar icon's menu and the alerts' Cancel).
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
        assert_eq!(at("http://tauri.localhost/setup.html"), Place::App);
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
