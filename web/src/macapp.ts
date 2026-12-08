// The Mac app (desktop/): its window shows this page from the Collie on
// that Mac. Its web view has no Notification API, so the page hands its
// notifications to the app, which shows them in the notification center
// (desktop/src-tauri/src/notify.rs).

interface Tauri {
  invoke(cmd: string, args?: Record<string, unknown>): Promise<unknown>
}

const tauri = (window as { __TAURI_INTERNALS__?: Tauri }).__TAURI_INTERNALS__

/** Whether this page is in the Mac app's window. */
export const inMacApp = typeof tauri?.invoke === 'function'

/** Shows a notification on the Mac; clicking it opens url (a route: '#/s/…').
 *  One with the same tag takes the place of the last. It fails with
 *  'denied' when macOS doesn't let Collie notify. */
export async function macNotify(title: string, body: string, tag: string, url: string): Promise<void> {
  if (!tauri) throw new Error('not in the Mac app')
  await tauri.invoke('notify', { title, body, tag, url })
}
