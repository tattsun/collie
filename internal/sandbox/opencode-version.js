// Goes before the scripts Collie runs next to OpenCode (opencode-db.js,
// opencode-models.js), on OpenCode's own runtime or Node: which OpenCode it
// is. OpenCode 2 says "opencode v2.6.7", 1 only "1.19.6".
const openCodeVersion = () => {
  const fs = require("node:fs"), path = require("node:path")
  const bun = typeof Bun !== "undefined"
  if (bun) {
    let dir = path.dirname(fs.realpathSync(process.execPath))
    for (let i = 0; i < 3; i++, dir = path.dirname(dir)) {
      try {
        const p = JSON.parse(fs.readFileSync(path.join(dir, "package.json"), "utf8"))
        if (p.name.startsWith("@opencode/cli")) return { version: p.version, v2: true }
        if (p.name.startsWith("opencode-")) return { version: p.version, v2: false }
      } catch {}
    }
  }
  const env = { ...process.env }
  delete env.BUN_BE_BUN
  const out = String(require("node:child_process").spawnSync(bun ? process.execPath : "opencode", ["--version"], { env, timeout: 15000 }).stdout ?? "")
  const m = /(\d+)\.\d+\.\d+\S*/.exec(out)
  return m ? { version: m[0], v2: /opencode v/i.test(out) || Number(m[1]) >= 2 } : { version: "", v2: false }
}
