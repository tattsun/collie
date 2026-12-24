//! Notifications in the macOS notification center, or as Windows' toasts: a
//! session needs your approval or an answer, finished or stopped, a comment
//! for you.
//!
//! The page Collie serves decides when to tell you, as it does in a browser
//! (maybeNotify in web/src/store.ts), and hands the notifications to the
//! app's `notify` command: WKWebView has no Notification API, and WebView2
//! doesn't show its notifications. Only that page, in the main window, may
//! call it (`allow`). Clicking one shows the window at its session. macOS
//! asks you once whether Collie may notify you; System Settings →
//! Notifications → Collie changes that later. Windows doesn't ask: Settings
//! → System → Notifications → Collie turns them off.

use std::collections::BTreeSet;
use std::sync::atomic::{AtomicU64, Ordering::SeqCst};
use std::sync::Mutex;
use std::thread;
use std::time::Duration;

use tauri::ipc::CapabilityBuilder;
use tauri::{AppHandle, Manager};

/// What a notification says and where it leads, as the page asked for it,
/// checked and clipped.
#[derive(Debug, PartialEq)]
struct Note {
    /// A notification with the same id takes the place of the last one (the
    /// page's tag: one per session).
    id: String,
    title: String,
    body: String,
    /// The page of Collie it opens: a route such as `#/s/<id>`.
    url: Option<String>,
}

impl Note {
    fn new(title: &str, body: &str, tag: &str, url: &str) -> Note {
        static N: AtomicU64 = AtomicU64::new(0);
        let title = clip(title.trim(), 200);
        Note {
            id: match clip(tag, 100) {
                t if t.is_empty() => format!("collie-{}", N.fetch_add(1, SeqCst)),
                t => t,
            },
            title: if title.is_empty() { "Collie".into() } else { title },
            body: clip(body, 500),
            url: route(url).then(|| url.to_string()),
        }
    }
}

fn clip(s: &str, max: usize) -> String {
    s.chars().take(max).collect()
}

/// Whether url is a route of Collie's page, which the app may put into the
/// page's address as it is.
fn route(url: &str) -> bool {
    url.len() <= 200
        && url
            .strip_prefix("#/")
            .is_some_and(|path| path.bytes().all(|b| b.is_ascii_alphanumeric() || b"/-_".contains(&b)))
}

/// Shows a notification. It returns when macOS has taken it (or after a
/// while, if you haven't yet answered whether Collie may notify you), with
/// "denied" when Collie may not.
#[tauri::command]
pub async fn notify(title: String, body: String, tag: String, url: String) -> Result<(), String> {
    let done = post(Note::new(&title, &body, &tag, &url))?;
    tauri::async_runtime::spawn_blocking(move || done.recv_timeout(Duration::from_secs(60)))
        .await
        .map_err(|e| e.to_string())?
        .unwrap_or(Ok(()))
}

/// Shows a notification of the app's own (its updates): clicking it shows
/// the window. One with the same tag takes the place of the last.
pub fn tell(title: &str, body: &str, tag: &str) {
    let _ = post(Note::new(title, body, tag, ""));
}

/// Lets the page Collie serves on port call `notify` from the main window
/// (the app's own pages and Collie's previews can't).
pub fn allow(app: &AppHandle, port: u16) {
    static ALLOWED: Mutex<BTreeSet<u16>> = Mutex::new(BTreeSet::new());
    if !ALLOWED.lock().unwrap().insert(port) {
        return;
    }
    let capability = CapabilityBuilder::new(format!("collie-{port}"))
        .remote(format!("http://127.0.0.1:{port}"))
        .local(false)
        .window(crate::MAIN)
        .permission("allow-notify");
    if let Err(e) = app.add_capability(capability) {
        eprintln!("Collie: notifications: {e}");
    }
}

/// Shows the main window at url, a clicked notification's page.
fn open(app: &AppHandle, url: Option<String>) {
    // Not inside the notification center's callback.
    let app = app.clone();
    thread::spawn(move || {
        crate::show_main(&app);
        let Some(w) = app.get_webview_window(crate::MAIN) else {
            return;
        };
        // Collie's page, not the app's own (it couldn't start).
        let at_collie = w.url().is_ok_and(|u| u.scheme() == "http" && u.host_str() == Some("127.0.0.1"));
        if let Some(url) = url.filter(|u| at_collie && route(u)) {
            let _ = w.eval(format!("location.hash = '{url}'"));
        }
    });
}

#[cfg(target_os = "macos")]
pub use mac::install;
#[cfg(target_os = "macos")]
use mac::post;

#[cfg(windows)]
pub use win::install;
#[cfg(windows)]
use win::post;

#[cfg(not(any(target_os = "macos", windows)))]
pub fn install(_app: &AppHandle) {}

#[cfg(not(any(target_os = "macos", windows)))]
fn post(_note: Note) -> Result<std::sync::mpsc::Receiver<Result<(), String>>, String> {
    Err("notifications are for macOS and Windows".into())
}

/// A toast's XML (Windows): the title and the text, which Windows shows
/// as plain text.
#[cfg_attr(not(windows), allow(dead_code))]
fn toast_xml(note: &Note) -> String {
    let esc = |s: &str| {
        s.chars()
            .filter(|&c| c == '\n' || c == '\t' || c >= ' ')
            .map(|c| match c {
                '&' => "&amp;".to_string(),
                '<' => "&lt;".to_string(),
                '>' => "&gt;".to_string(),
                '"' => "&quot;".to_string(),
                '\'' => "&apos;".to_string(),
                c => c.to_string(),
            })
            .collect::<String>()
    };
    format!(
        r#"<toast><visual><binding template="ToastGeneric"><text>{}</text><text>{}</text></binding></visual></toast>"#,
        esc(&note.title),
        esc(&note.body)
    )
}

#[cfg(windows)]
mod win {
    use std::sync::{Mutex, OnceLock, mpsc};

    use tauri::AppHandle;
    use windows::Data::Xml::Dom::XmlDocument;
    use windows::Foundation::TypedEventHandler;
    use windows::UI::Notifications::{NotificationSetting, ToastNotification, ToastNotificationManager};
    use windows::core::{HSTRING, IInspectable};

    use super::Note;

    static APP: OnceLock<AppHandle> = OnceLock::new();

    /// The toasts shown, newest last, by tag: a click reaches the app only
    /// while it holds the toast.
    static SHOWN: Mutex<Vec<(String, ToastNotification)>> = Mutex::new(Vec::new());

    pub fn install(app: &AppHandle) {
        let _ = APP.set(app.clone());
    }

    /// Shows the toast as the app: the installer gave the app's shortcut in
    /// the Start menu the app's identifier as its AppUserModelID, which
    /// Windows needs for an app's toasts. The receiver gets the outcome:
    /// "denied" when they are turned off for Collie.
    pub fn post(note: Note) -> Result<mpsc::Receiver<Result<(), String>>, String> {
        let (tx, rx) = mpsc::channel();
        let _ = tx.send(show(note).map_err(|e| e.to_string()));
        Ok(rx)
    }

    enum Failed {
        Denied,
        Windows(windows::core::Error),
    }

    impl std::fmt::Display for Failed {
        fn fmt(&self, f: &mut std::fmt::Formatter) -> std::fmt::Result {
            match self {
                Failed::Denied => f.write_str("denied"),
                Failed::Windows(e) => write!(f, "{}", e.message()),
            }
        }
    }

    impl From<windows::core::Error> for Failed {
        fn from(e: windows::core::Error) -> Failed {
            Failed::Windows(e)
        }
    }

    fn show(note: Note) -> Result<(), Failed> {
        let app = APP.get().ok_or(Failed::Denied)?;
        let notifier = ToastNotificationManager::CreateToastNotifierWithId(&HSTRING::from(&app.config().identifier))?;
        // Windows knows Collie's setting only once it has shown a toast of
        // Collie's: before that, asking fails ("Element not found"), and
        // the toast is to be shown.
        if notifier.Setting().is_ok_and(|s| s != NotificationSetting::Enabled) {
            return Err(Failed::Denied);
        }
        let xml = XmlDocument::new()?;
        xml.LoadXml(&HSTRING::from(super::toast_xml(&note)))?;
        let toast = ToastNotification::CreateToastNotification(&xml)?;
        // At most 64 characters: one per session, in the place of the last.
        let tag = super::clip(&note.id, 64);
        toast.SetTag(&HSTRING::from(&tag))?;
        let url = note.url.clone();
        toast.Activated(&TypedEventHandler::<ToastNotification, IInspectable>::new(move |_, _| {
            if let Some(app) = APP.get() {
                super::open(app, url.clone());
            }
            Ok(())
        }))?;
        notifier.Show(&toast)?;
        let mut shown = SHOWN.lock().unwrap();
        shown.retain(|(t, _)| *t != tag);
        shown.push((tag, toast));
        if shown.len() > 100 {
            shown.remove(0);
        }
        Ok(())
    }
}

#[cfg(target_os = "macos")]
mod mac {
    use std::sync::{OnceLock, mpsc};

    use block2::{DynBlock, RcBlock};
    use objc2::rc::Retained;
    use objc2::runtime::{Bool, NSObject, NSObjectProtocol, ProtocolObject};
    use objc2::{AllocAnyThread, define_class, msg_send};
    use objc2_foundation::{NSDictionary, NSError, NSString};
    use objc2_user_notifications::{
        UNAuthorizationOptions, UNMutableNotificationContent, UNNotification, UNNotificationPresentationOptions,
        UNNotificationRequest, UNNotificationResponse, UNNotificationSound, UNUserNotificationCenter,
        UNUserNotificationCenterDelegate,
    };
    use tauri::AppHandle;

    use super::Note;

    /// The key of a notification's page in its userInfo.
    const URL: &str = "url";

    static APP: OnceLock<AppHandle> = OnceLock::new();

    /// Whether the app runs from its bundle: macOS has notifications only
    /// for apps, and the notification center aborts the process without one
    /// (`cargo tauri dev`).
    fn bundled() -> bool {
        std::env::current_exe().is_ok_and(|p| p.to_string_lossy().contains(".app/Contents/MacOS/"))
    }

    define_class!(
        // SAFETY: NSObject has no subclassing requirements, and Delegate
        // doesn't implement Drop.
        #[unsafe(super(NSObject))]
        #[name = "CollieNotificationDelegate"]
        struct Delegate;

        unsafe impl NSObjectProtocol for Delegate {}

        unsafe impl UNUserNotificationCenterDelegate for Delegate {
            /// Shows them while the app is in front too: the page left out
            /// those about what you are looking at.
            #[unsafe(method(userNotificationCenter:willPresentNotification:withCompletionHandler:))]
            fn will_present(
                &self,
                _center: &UNUserNotificationCenter,
                _notification: &UNNotification,
                done: &DynBlock<dyn Fn(UNNotificationPresentationOptions)>,
            ) {
                done.call((UNNotificationPresentationOptions::Banner
                    | UNNotificationPresentationOptions::List
                    | UNNotificationPresentationOptions::Sound,));
            }

            #[unsafe(method(userNotificationCenter:didReceiveNotificationResponse:withCompletionHandler:))]
            fn did_receive(
                &self,
                _center: &UNUserNotificationCenter,
                response: &UNNotificationResponse,
                done: &DynBlock<dyn Fn()>,
            ) {
                let info = response.notification().request().content().userInfo();
                let url = info
                    .objectForKey(&NSString::from_str(URL))
                    .and_then(|o| o.downcast::<NSString>().ok())
                    .map(|s| s.to_string());
                if let Some(app) = APP.get() {
                    super::open(app, url);
                }
                done.call(());
            }
        }
    );

    impl Delegate {
        fn new() -> Retained<Self> {
            let this = Self::alloc().set_ivars(());
            // SAFETY: NSObject's init.
            unsafe { msg_send![super(this), init] }
        }
    }

    /// Takes the clicks on the app's notifications. Call it while the app
    /// starts (setup), on the main thread.
    pub fn install(app: &AppHandle) {
        let _ = APP.set(app.clone());
        if !bundled() {
            return;
        }
        let delegate = Delegate::new();
        UNUserNotificationCenter::currentNotificationCenter().setDelegate(Some(ProtocolObject::from_ref(&*delegate)));
        // The center holds it weakly: it lives as long as the app.
        std::mem::forget(delegate);
    }

    /// Hands the notification to macOS, asking you first whether Collie may
    /// notify you (only the first time). The receiver gets the outcome.
    pub fn post(note: Note) -> Result<mpsc::Receiver<Result<(), String>>, String> {
        if !bundled() {
            return Err("notifications need the app's bundle".into());
        }
        let content = UNMutableNotificationContent::new();
        content.setTitle(&NSString::from_str(&note.title));
        content.setBody(&NSString::from_str(&note.body));
        content.setSound(Some(&UNNotificationSound::defaultSound()));
        if let Some(url) = &note.url {
            let info = NSDictionary::<NSString, NSString>::from_slices(&[&*NSString::from_str(URL)], &[&*NSString::from_str(url)]);
            // SAFETY: a dictionary of strings, which userInfo may hold
            // (property list types only).
            unsafe { content.setUserInfo(&Retained::cast_unchecked::<NSDictionary>(info)) };
        }
        let request = UNNotificationRequest::requestWithIdentifier_content_trigger(&NSString::from_str(&note.id), &content, None);
        let (tx, rx) = mpsc::channel();
        let asked = RcBlock::new(move |granted: Bool, _error: *mut NSError| {
            // Whatever the reason (you said no, or turned them off in System
            // Settings), the page then says where to allow them.
            if !granted.as_bool() {
                let _ = tx.send(Err("denied".into()));
                return;
            }
            let tx = tx.clone();
            let added = RcBlock::new(move |error: *mut NSError| {
                let _ = tx.send(describe(error).map_or(Ok(()), Err));
            });
            UNUserNotificationCenter::currentNotificationCenter().addNotificationRequest_withCompletionHandler(&request, Some(&added));
        });
        UNUserNotificationCenter::currentNotificationCenter()
            .requestAuthorizationWithOptions_completionHandler(UNAuthorizationOptions::Alert | UNAuthorizationOptions::Sound, &asked);
        Ok(rx)
    }

    fn describe(error: *mut NSError) -> Option<String> {
        // SAFETY: the error a completion handler was given, or null.
        unsafe { error.as_ref() }.map(|e| e.localizedDescription().to_string())
    }
}

#[cfg(test)]
mod tests {
    use super::{Note, route};

    #[test]
    fn routes() {
        assert!(route("#/s/abc_D-9"));
        assert!(route("#/s/abc/comments"));
        assert!(!route(""));
        assert!(!route("/#/s/abc"));
        assert!(!route("#/s/a'b"));
        assert!(!route("#/s/a\\b"));
        assert!(!route("#/s/a b"));
        assert!(!route("#/s/a?b=c"));
        assert!(!route("https://example.com/#/s/abc"));
        assert!(!route(&format!("#/{}", "a".repeat(200))));
    }

    #[test]
    fn toasts() {
        let n = Note::new("Fix <b> & \"c\"", "it's\u{7}\ndone", "s1", "");
        assert_eq!(
            super::toast_xml(&n),
            "<toast><visual><binding template=\"ToastGeneric\"><text>Fix &lt;b&gt; &amp; &quot;c&quot;</text>\
             <text>it&apos;s\ndone</text></binding></visual></toast>"
        );
    }

    #[test]
    fn notes() {
        let n = Note::new("  Fix the build ", "Needs your approval", "s1", "#/s/s1");
        assert_eq!(
            n,
            Note { id: "s1".into(), title: "Fix the build".into(), body: "Needs your approval".into(), url: Some("#/s/s1".into()) }
        );
        let n = Note::new("", &"あ".repeat(600), "", "javascript:alert(1)");
        assert_eq!(n.title, "Collie");
        assert_eq!(n.body.chars().count(), 500);
        assert!(n.id.starts_with("collie-"));
        assert_eq!(n.url, None);
        assert_ne!(Note::new("", "", "", "").id, n.id);
    }
}
