// What this server is called: the name its admin gave it (Settings → Look
// and language → Server name), or Collie. It stands in for "Collie" in the
// tab, the list's header and the sign-in page, so people with several
// servers can tell them apart.
// The server writes it into index.html and the web app manifest too.
import { computed, signal } from '@preact/signals'

/** The admin's name for the server ('' when none). */
export const serverName = signal('')

export const appName = computed(() => serverName.value || 'Collie')
