import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vite'
import { pdfjsData } from './pdfjs-data'

export default defineConfig({
  // What pdf.js fetches as it reads a PDF (the Files tab).
  plugins: [pdfjsData()],
  resolve: {
    alias: {
      // Screens another build adds (src/modules.ts): none in this one.
      '@collie/modules': fileURLToPath(new URL('./src/modules-none.ts', import.meta.url)),
      // The mark and name in the header and on the sign-in page.
      '@collie/brand': fileURLToPath(new URL('./src/brand-plain.tsx', import.meta.url)),
    },
  },
  oxc: {
    jsx: { runtime: 'automatic', importSource: 'preact' },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    target: 'es2022',
    cssCodeSplit: true,
    reportCompressedSize: true,
    chunkSizeWarningLimit: 600,
  },
  server: {
    proxy: {
      // xfwd tells Collie who is really asking: `collie --no-auth` serves
      // only this machine, also when the dev server listens on the LAN.
      '/api': { target: 'http://127.0.0.1:7878', ws: true, xfwd: true },
    },
  },
})
