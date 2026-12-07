// A Vite plugin, for this build and others of Collie's UI (they import it).
import { readdirSync, readFileSync } from 'node:fs'
import type { Plugin } from 'vite'

/**
 * The data pdf.js's worker fetches by name (src/pdf.ts): the CMaps (text in
 * PDFs, Japanese ones especially, whose fonts aren't embedded), the
 * standard fonts, and the image decoders as JavaScript (Collie's CSP has no
 * WebAssembly). Under assets/, in a folder named for pdf.js's version, so
 * that browsers keep them for good.
 */
export function pdfjsData(): Plugin {
  const pkg = new URL('./node_modules/pdfjs-dist/', import.meta.url)
  const { version } = JSON.parse(readFileSync(new URL('package.json', pkg), 'utf8'))
  const base = `assets/pdfjs-${version}/`
  const files = new Map<string, URL>()
  for (const dir of ['cmaps', 'standard_fonts']) for (const f of readdirSync(new URL(dir, pkg))) files.set(`${dir}/${f}`, new URL(`${dir}/${f}`, pkg))
  for (const f of readdirSync(new URL('wasm', pkg))) if (/^(openjpeg|jbig2)_nowasm_fallback\.js$|^LICENSE_(PDFJS_)?(OPENJPEG|JBIG2)$/.test(f)) files.set(`wasm/${f}`, new URL(`wasm/${f}`, pkg))
  return {
    name: 'pdfjs-data',
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const p = (req.url || '').split('?')[0]
        const file = p.startsWith('/' + base) && files.get(decodeURIComponent(p.slice(base.length + 1)))
        if (!file) return next()
        res.setHeader('Content-Type', p.endsWith('.js') ? 'text/javascript' : 'application/octet-stream')
        res.end(readFileSync(file))
      })
    },
    generateBundle() {
      for (const [name, file] of files) this.emitFile({ type: 'asset', fileName: base + name, source: readFileSync(file) })
    },
  }
}
