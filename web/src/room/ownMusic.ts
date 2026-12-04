// Music a person adds for the room from their own device. It is kept in
// this browser (IndexedDB), on this device only, and never sent to the
// server.
import { signal } from '@preact/signals'
import { t } from '../i18n'

export interface OwnTrack {
  id: string
  name: string
}

interface Row extends OwnTrack {
  blob: Blob
  at: number
}

/** The music added on this device, oldest first (once loadOwn ran). */
export const ownTracks = signal<OwnTrack[]>([])

/** The biggest file taken. */
const MAX = 50 << 20

let db: Promise<IDBDatabase> | null = null

function open(): Promise<IDBDatabase> {
  db ??= new Promise<IDBDatabase>((resolve, reject) => {
    const r = indexedDB.open('collie-room', 1)
    r.onupgradeneeded = () => r.result.createObjectStore('music', { keyPath: 'id' })
    r.onsuccess = () => resolve(r.result)
    r.onerror = () => reject(r.error)
  })
  db.catch(() => (db = null))
  return db
}

function req<T>(r: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    r.onsuccess = () => resolve(r.result)
    r.onerror = () => reject(r.error)
  })
}

async function store(mode: IDBTransactionMode): Promise<IDBObjectStore> {
  return (await open()).transaction('music', mode).objectStore('music')
}

let loaded = false

/** Reads the list of music added on this device (once). */
export async function loadOwn() {
  if (loaded) return
  loaded = true
  try {
    const rows = await req((await store('readonly')).getAll() as IDBRequest<Row[]>)
    ownTracks.value = rows.sort((a, b) => a.at - b.at).map(({ id, name }) => ({ id, name }))
  } catch {
    loaded = false // no IndexedDB here (yet): nothing added
  }
}

/** Adds a file; its id. */
export async function addOwn(f: File): Promise<string> {
  if (f.size > MAX) throw new Error(t('{name} is too big: music files up to 50 MB.', { name: f.name }))
  if (!f.type.startsWith('audio/') || !new Audio().canPlayType(f.type)) throw new Error(t('{name} can’t be played in this browser.', { name: f.name }))
  const row: Row = { id: Date.now().toString(36) + Math.random().toString(36).slice(2, 8), name: f.name.replace(/\.[a-z0-9]{2,5}$/i, ''), blob: f, at: Date.now() }
  await req((await store('readwrite')).put(row))
  ownTracks.value = [...ownTracks.value, { id: row.id, name: row.name }]
  return row.id
}

export async function removeOwn(id: string) {
  await req((await store('readwrite')).delete(id))
  ownTracks.value = ownTracks.value.filter((x) => x.id !== id)
}

/** A track's file, if it is still here. */
export async function ownBlob(id: string): Promise<Blob | null> {
  const row = await req((await store('readonly')).get(id) as IDBRequest<Row | undefined>)
  return row?.blob ?? null
}
