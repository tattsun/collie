// The desktop app (desktop/), on a Mac or on Windows: its window shows this
// page from the Collie it runs. Its web view shows no notifications (the
// Mac's WKWebView has no Notification API, WebView2 doesn't show them), so
// the page hands them to the app, which shows them in the notification
// center or as Windows' toasts (desktop/src-tauri/src/notify.rs).

interface Tauri {
  invoke(cmd: string, args?: Record<string, unknown>): Promise<unknown>
}

const tauri = (window as { __TAURI_INTERNALS__?: Tauri }).__TAURI_INTERNALS__

/** Whether this page is in the desktop app's window. */
export const inApp = typeof tauri?.invoke === 'function'

/** Whether that app is the Windows one (Collie runs in WSL there). */
export const appOnWindows = inApp && /Windows/.test(navigator.userAgent)

/** Shows a notification from the app; clicking it opens url (a route:
 *  '#/s/…'). One with the same tag takes the place of the last. It fails
 *  with 'denied' when macOS or Windows doesn't let Collie notify. */
export async function appNotify(title: string, body: string, tag: string, url: string): Promise<void> {
  if (!tauri) throw new Error('not in the desktop app')
  await tauri.invoke('notify', { title, body, tag, url })
}
