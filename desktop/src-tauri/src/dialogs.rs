//! JavaScript's alert(), confirm() and prompt() as macOS alerts.
//!
//! WKWebView shows them only through its UI delegate, and the one Tauri's
//! webview library (wry) sets has no methods for them: without these,
//! confirm() returns false at once, and Collie's "Delete …?" questions do
//! nothing. So the methods are added to the delegate's class, which every
//! window's webview shares.

use std::ffi::{CStr, c_void};

use block2::Block;
use objc2::rc::Retained;
use objc2::runtime::{AnyClass, AnyObject, Bool, Imp, Sel};
use objc2::{class, ffi, msg_send, sel};
use objc2_foundation::{NSPoint, NSRect, NSSize, NSString};

type AlertFn = unsafe extern "C-unwind" fn(&AnyObject, Sel, &AnyObject, &NSString, &AnyObject, &Block<dyn Fn()>);
type ConfirmFn = unsafe extern "C-unwind" fn(&AnyObject, Sel, &AnyObject, &NSString, &AnyObject, &Block<dyn Fn(Bool)>);
type PromptFn = unsafe extern "C-unwind" fn(
    &AnyObject,
    Sel,
    &AnyObject,
    &NSString,
    Option<&NSString>,
    &AnyObject,
    &Block<dyn Fn(*mut NSString)>,
);

/// Adds the methods to the class of `webview`'s UI delegate (once), and
/// sets the delegate again: WebKit looks at what a delegate can do when it
/// is set. Webviews made after this get them from the start.
///
/// `webview` is a WKWebView (tauri's PlatformWebview::inner); call this on
/// the main thread.
pub fn install(webview: *mut c_void) {
    if webview.is_null() {
        return;
    }
    // SAFETY: a live WKWebView, on the main thread (with_webview). The
    // functions match the WKUIDelegate methods' signatures, which the type
    // encodings describe: v(oid) @(self) :(_cmd), then the arguments, with
    // @? for the completion handler block.
    unsafe {
        let wk = &*(webview as *const AnyObject);
        let delegate: Option<Retained<AnyObject>> = msg_send![wk, UIDelegate];
        let Some(delegate) = delegate else {
            return;
        };
        let cls = delegate.class();
        add(
            cls,
            sel!(webView:runJavaScriptAlertPanelWithMessage:initiatedByFrame:completionHandler:),
            std::mem::transmute::<AlertFn, Imp>(alert),
            c"v@:@@@@?",
        );
        add(
            cls,
            sel!(webView:runJavaScriptConfirmPanelWithMessage:initiatedByFrame:completionHandler:),
            std::mem::transmute::<ConfirmFn, Imp>(confirm),
            c"v@:@@@@?",
        );
        add(
            cls,
            sel!(webView:runJavaScriptTextInputPanelWithPrompt:defaultText:initiatedByFrame:completionHandler:),
            std::mem::transmute::<PromptFn, Imp>(prompt),
            c"v@:@@@@@?",
        );
        let _: () = msg_send![wk, setUIDelegate: &*delegate];
    }
}

/// Adds a method, unless the class has it (wry may add it one day).
unsafe fn add(cls: &AnyClass, sel: Sel, imp: Imp, types: &CStr) {
    if cls.instance_method(sel).is_some() {
        return;
    }
    // SAFETY: see install.
    unsafe {
        ffi::class_addMethod(cls as *const AnyClass as *mut AnyClass, sel, imp, types.as_ptr());
    }
}

unsafe extern "C-unwind" fn alert(
    _this: &AnyObject,
    _cmd: Sel,
    _webview: &AnyObject,
    message: &NSString,
    _frame: &AnyObject,
    done: &Block<dyn Fn()>,
) {
    show(&message.to_string(), false, None);
    done.call(());
}

unsafe extern "C-unwind" fn confirm(
    _this: &AnyObject,
    _cmd: Sel,
    _webview: &AnyObject,
    message: &NSString,
    _frame: &AnyObject,
    done: &Block<dyn Fn(Bool)>,
) {
    let (ok, _) = show(&message.to_string(), true, None);
    done.call((Bool::new(ok),));
}

unsafe extern "C-unwind" fn prompt(
    _this: &AnyObject,
    _cmd: Sel,
    _webview: &AnyObject,
    message: &NSString,
    default: Option<&NSString>,
    _frame: &AnyObject,
    done: &Block<dyn Fn(*mut NSString)>,
) {
    let default = default.map(|d| d.to_string()).unwrap_or_default();
    match show(&message.to_string(), true, Some(&default)) {
        (true, Some(text)) => {
            let text = NSString::from_str(&text);
            done.call((Retained::as_ptr(&text) as *mut NSString,));
        }
        _ => done.call((std::ptr::null_mut(),)),
    }
}

/// Shows an alert with OK (and Cancel, and a text field) and waits for it:
/// whether OK was chosen, and the text.
fn show(message: &str, cancel: bool, input: Option<&str>) -> (bool, Option<String>) {
    let ja = crate::japanese();
    // SAFETY: AppKit on the main thread (WebKit calls the delegate there),
    // with methods NSAlert and NSTextField have had since macOS 10.12.
    unsafe {
        let alert: Retained<AnyObject> = msg_send![class!(NSAlert), new];
        let _: () = msg_send![&*alert, setMessageText: &*NSString::from_str(message)];
        let ok = NSString::from_str("OK");
        let _: Option<Retained<AnyObject>> = msg_send![&*alert, addButtonWithTitle: &*ok];
        if cancel {
            let title = NSString::from_str(if ja { "キャンセル" } else { "Cancel" });
            let _: Option<Retained<AnyObject>> = msg_send![&*alert, addButtonWithTitle: &*title];
        }
        let field: Option<Retained<AnyObject>> = input.map(|text| {
            let field: Retained<AnyObject> =
                msg_send![class!(NSTextField), textFieldWithString: &*NSString::from_str(text)];
            let frame = NSRect::new(NSPoint::new(0.0, 0.0), NSSize::new(300.0, 24.0));
            let _: () = msg_send![&*field, setFrame: frame];
            let _: () = msg_send![&*alert, setAccessoryView: &*field];
            let window: Retained<AnyObject> = msg_send![&*alert, window];
            let _: () = msg_send![&*window, setInitialFirstResponder: &*field];
            field
        });
        // NSAlertFirstButtonReturn: OK.
        let response: isize = msg_send![&*alert, runModal];
        let text = field.map(|f| {
            let s: Retained<NSString> = msg_send![&*f, stringValue];
            s.to_string()
        });
        (response == 1000, text)
    }
}
