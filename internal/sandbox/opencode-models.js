// Collie runs this next to OpenCode, on OpenCode's own runtime (or Node),
// to learn what OpenCode 2 offers without a session: opencode_models.go
// says how it is used. It starts OpenCode's server for itself alone, asks
// it, and stops it. One JSON object per line: what to ask, the answer.
//
//   {"do": "models", "dir": "/work"}: the models of the providers it has
//   keys for, as a session in that folder would list them
//   {"do": "providers"}: the providers it knows, and what each takes
//
// With "alone", it goes on when its input ends (its container goes instead).
;(async () => {
  const { spawn } = require("node:child_process")
  const say = (o) => new Promise((done) => process.stdout.write(JSON.stringify(o) + "\n", done))
  const lines = (stream) => require("node:readline").createInterface({ input: stream })[Symbol.asyncIterator]()
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
  const start = Date.now()

  const input = lines(process.stdin)
  const req = JSON.parse((await input.next()).value || "{}")
  const v = openCodeVersion()
  if (!v.v2) return say(v)

  const env = { ...process.env, OPENCODE_PASSWORD: require("node:crypto").randomBytes(24).toString("hex") }
  delete env.BUN_BE_BUN
  const dir = req.dir || process.cwd()
  const server = spawn(typeof Bun !== "undefined" ? process.execPath : "opencode", ["serve", "--stdio", "--port", "0"],
    { cwd: dir, env, stdio: ["pipe", "pipe", "ignore"] })
  const gone = new Promise((r) => { server.on("exit", r); server.on("error", r) })
  // It ends with its input; and never outlives Collie, or this.
  const stop = async () => {
    try { server.stdin.end() } catch {}
    await Promise.race([gone, sleep(3000)])
    server.kill("SIGKILL")
  }
  if (!req.alone) input.next().then(() => stop().then(() => process.exit(3)))
  setTimeout(() => stop().then(() => process.exit(3)), 25000).unref()
  process.on("exit", () => server.kill("SIGKILL"))

  try {
    const first = await Promise.race([lines(server.stdout).next(), gone.then(() => null)])
    const url = JSON.parse(first?.value || "{}").url
    if (!url) throw new Error("OpenCode's server didn't start")
    const authorization = "Basic " + Buffer.from("opencode:" + env.OPENCODE_PASSWORD).toString("base64")
    const get = async (path) => {
      const r = await fetch(url + path + "?location[directory]=" + encodeURIComponent(dir), { headers: { authorization }, signal: AbortSignal.timeout(10000) })
      if (!r.ok) throw new Error(`OpenCode's server answered ${r.status} to ${path}`)
      const data = (await r.json()).data
      return data
    }
    const list = async (path) => {
      const l = await get(path)
      if (!Array.isArray(l)) throw new Error(`OpenCode's server answered ${path} in a way Collie doesn't know`)
      return l
    }
    // A server just started lists nothing until its plugins have loaded,
    // and may find more after that: the list is what stays the same.
    const settled = async (path) => {
      while (Date.now() - start < 8000 && !(await list("/api/plugin")).length) await sleep(50)
      let last = await list(path), since = Date.now()
      while (Date.now() - start < 12000 && Date.now() - since < (last.length ? 500 : 2000)) {
        await sleep(200)
        const now = await list(path)
        if (now.length !== last.length) since = Date.now()
        last = now
      }
      return last
    }

    if (req.do === "providers") {
      const found = await settled("/api/integration")
      const providers = found.filter((i) => i.metadata?.source !== "mcp").map((i) => {
        const methods = Array.isArray(i.methods) ? i.methods : []
        const key = methods.find((m) => m.type === "key")
        return {
          id: i.id, name: i.name, key: !!key,
          signIn: methods.some((m) => m.type === "oauth"),
          env: methods.filter((m) => m.type === "env").flatMap((m) => m.names ?? []),
          fields: (key?.form ?? []).filter((f) => !f.hidden).map((f) => ({
            key: f.key, title: f.title, hint: f.description, placeholder: f.placeholder, required: !!f.required,
          })),
        }
      })
      await say({ ...v, providers })
    } else {
      const models = (await settled("/api/model")).filter((m) => m.enabled !== false)
      const names = Object.fromEntries((await list("/api/provider")).map((p) => [p.id, p.name]))
      const def = await get("/api/model/default").catch(() => null)
      const most = 20000
      await say({
        ...v, total: models.length, default: def ? def.providerID + "/" + def.id : "",
        models: models.slice(0, most).map((m) => {
          const cost = (m.cost ?? []).find((c) => !c.tier) ?? m.cost?.[0]
          return {
            id: m.providerID + "/" + m.id, label: m.name, provider: names[m.providerID] ?? m.providerID,
            efforts: (m.variants ?? []).map((x) => x.id), in: cost?.input, out: cost?.output, context: m.limit?.context,
          }
        }),
      })
    }
  } finally {
    await stop()
  }
})().then(() => process.exit(0), (e) => {
  process.stderr.write(String(e?.message ?? e) + "\n")
  process.exit(1)
})
