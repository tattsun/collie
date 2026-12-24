// Collie runs this next to OpenCode, on OpenCode's own runtime (or Node),
// to keep what OpenCode 2 has in its database in step with the user's
// credentials: opencode2.go says how, and decides everything. This only
// reads and writes. One JSON object per line: a request, what is there,
// what to change, done.
(async () => {
  const fs = require("node:fs"), os = require("node:os"), path = require("node:path")
  const bun = typeof Bun !== "undefined"
  const say = (o) => fs.writeSync(1, JSON.stringify(o) + "\n")
  const lines = require("node:readline").createInterface({ input: process.stdin })[Symbol.asyncIterator]()
  const read = async () => {
    const l = await lines.next()
    return l.done || !l.value.trim() ? null : JSON.parse(l.value)
  }
  // Nothing here takes long: never hold OpenCode's database if Collie is gone.
  setTimeout(() => process.exit(3), 20000).unref()

  const open = (file, readonly) => {
    if (bun) {
      const { Database } = require("bun:sqlite")
      const db = new Database(file, readonly ? { readonly: true } : { readwrite: true, create: false })
      return { all: (q, ...a) => db.query(q).all(...a), run: (q, ...a) => void db.query(q).run(...a) }
    }
    const { DatabaseSync } = require("node:sqlite")
    const db = new DatabaseSync(file, { readOnly: readonly })
    return { all: (q, ...a) => db.prepare(q).all(...a), run: (q, ...a) => void db.prepare(q).all(...a) }
  }

  const req = (await read()) ?? {}
  const v = openCodeVersion()
  const name = process.env.OPENCODE_DB || "opencode.db"
  const file = path.resolve(process.env.XDG_DATA_HOME || path.join(os.homedir(), ".local/share"), "opencode", name)
  if (!v.v2 || name === ":memory:" || !fs.existsSync(file)) return say(v)

  const db = open(file, req.do !== "sync")
  db.all("PRAGMA busy_timeout = 8000")
  const tables = new Set(db.all("SELECT name FROM sqlite_master WHERE type = 'table'").map((r) => r.name))
  const columns = (t) => new Set(db.all(`SELECT name FROM pragma_table_info('${t}')`).map((r) => r.name))
  const has = (t, ...names) => tables.has(t) && names.every((n) => columns(t).has(n))
  const kv = (key) => {
    if (!has("kv", "key", "value")) return undefined
    const r = db.all("SELECT value FROM kv WHERE key = ?", key)[0]
    try { return r && JSON.parse(r.value) } catch { return undefined }
  }
  // The conversations of OpenCode 1 still to be taken over: 2 does it on
  // its own as it starts, from the oldest to the newest.
  const left = () => {
    if (!has("session", "id")) return 0
    const state = kv("migration.v1-v2")
    if (state?.phase === "completed") return 0
    return state?.cursor
      ? db.all("SELECT count(*) AS n FROM session WHERE id < ?", state.cursor)[0].n
      : db.all("SELECT count(*) AS n FROM session")[0].n
  }
  if (req.do !== "sync") return say({ ...v, left: left() })

  // Until OpenCode 2 opened it, it takes the user's credentials in itself.
  const took = has("migration", "id", "time_completed")
    ? db.all("SELECT time_completed AS t FROM migration WHERE id = '20260805200742_import_legacy_credentials'")[0]
    : undefined
  if (!took) return say({ ...v, left: left() })
  if (!has("credential", "id", "integration_id", "label", "value", "active", "time_created", "time_updated") ||
    !has("kv", "key", "value", "time_created", "time_updated"))
    return say({ ...v, left: left(), unknown: true })

  db.all("PRAGMA secure_delete = ON")
  db.run("BEGIN IMMEDIATE")
  // (OpenCode leaves tables that start with an underscore to others.)
  db.run("CREATE TABLE IF NOT EXISTS _collie_credential (id TEXT PRIMARY KEY, sum TEXT NOT NULL)")
  const notes = {}
  for (const r of db.all("SELECT id, sum FROM _collie_credential")) notes[r.id] = r.sum
  const rows = db.all("SELECT * FROM credential WHERE integration_id IS NOT NULL").map((r) => {
    let value = null
    try { value = JSON.parse(r.value) } catch {}
    return { id: r.id, provider: r.integration_id, label: r.label, value, active: r.active, created: r.time_created, updated: r.time_updated }
  })
  const sources = kv("wellknown:sources")
  say({ ...v, left: left(), db: true, took: took.t, notes, rows, sources: Array.isArray(sources) ? sources : [] })

  const w = await read()
  if (!w) return db.run("ROLLBACK")
  const now = Date.now()
  for (const id of w.drop ?? []) db.run("DELETE FROM credential WHERE id = ?", id)
  for (const p of w.put ?? []) {
    if (p.was) db.run("UPDATE credential SET id = ? WHERE id = ?", p.id, p.was)
    if (p.active) db.run("UPDATE credential SET active = 0 WHERE integration_id = ?", p.provider)
    const value = JSON.stringify(p.value)
    if (db.all("SELECT 1 FROM credential WHERE id = ?", p.id).length)
      db.run("UPDATE credential SET value = ?, time_updated = ? WHERE id = ?", value, now, p.id)
    else
      db.run("INSERT INTO credential (id, integration_id, label, value, time_created, time_updated) VALUES (?, ?, ?, ?, ?, ?)",
        p.id, p.provider, p.label, value, now, now)
    if (p.active) db.run("UPDATE credential SET active = 1 WHERE id = ?", p.id)
  }
  if (w.sources)
    db.run("INSERT INTO kv (key, value, time_created, time_updated) VALUES ('wellknown:sources', ?, ?, ?) " +
      "ON CONFLICT (key) DO UPDATE SET value = excluded.value, time_updated = excluded.time_updated", JSON.stringify(w.sources), now, now)
  db.run("DELETE FROM _collie_credential")
  for (const [id, sum] of Object.entries(w.notes ?? {})) db.run("INSERT INTO _collie_credential (id, sum) VALUES (?, ?)", id, sum)
  db.run("COMMIT")
  // What was deleted goes from the write-ahead log too, unless OpenCode is using it right now.
  if (w.drop?.length || w.put?.length) try { db.all("PRAGMA wal_checkpoint(TRUNCATE)") } catch {}
  say({ done: true })
})().then(() => process.exit(0), (e) => {
  process.stderr.write(String(e?.message ?? e) + "\n")
  process.exit(1)
})
