// A sign-in proxy in front of Collie, such as Cloudflare Access, answers
// some requests itself: when its own sign-in has expired, or when it
// refuses an upload. These tell its answers from Collie's (always JSON).
import { t } from './i18n'

/** Sent with Collie's own requests: a sign-in proxy in front of Collie
 *  (Cloudflare Access) then answers 401 when its sign-in has expired,
 *  rather than a redirect to its login page, which fetch can't follow. */
export const XHR = 'X-Requested-With'

/** A 401 that isn't Collie's own (those are JSON): the sign-in of a proxy
 *  in front of Collie has expired. */
export function frontDoorExpired(status: number, contentType: string | null): boolean {
  return status === 401 && !(contentType || '').includes('application/json')
}

/** Reloads the page, so that the proxy in front can ask the user to sign
 *  in again; not more than once a minute, should it keep answering so. */
export function signInAtFrontDoor(): boolean {
  const last = Number(sessionStorage.getItem('collie.frontDoor') || 0)
  if (Date.now() - last < 60_000) return false
  sessionStorage.setItem('collie.frontDoor', String(Date.now()))
  location.reload()
  return true
}

/** What a failed upload's answer means when it isn't Collie's own (JSON):
 *  a proxy in front of Collie refused it. */
export function uploadError(status: number, contentType: string | null): string {
  if ((contentType || '').includes('application/json')) return ''
  if (status === 413) return t('The proxy in front of Collie refused the file as too large (Cloudflare takes up to 100 MB per upload on its Free and Pro plans).')
  if (frontDoorExpired(status, contentType)) return t('Your sign-in in front of Collie has expired. Reload the page to sign in again.')
  return ''
}
