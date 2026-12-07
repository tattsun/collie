// PDF.js and its worker: a chunk of its own, loaded with the first PDF
// opened in the Files tab. Collie only draws a PDF's pages with it: its
// scripts don't run, and its forms and links do nothing.
import { getDocument, GlobalWorkerOptions, InvalidPDFException, PasswordException, version } from 'pdfjs-dist'
import worker from 'pdfjs-dist/build/pdf.worker.min.mjs?url'

export type { PDFDocumentLoadingTask, PDFDocumentProxy, PDFPageProxy, RenderTask } from 'pdfjs-dist'

GlobalWorkerOptions.workerSrc = worker

/** Where the build puts what the worker fetches by name (pdfjs-data.ts). */
const data = new URL(`/assets/pdfjs-${version}/`, location.href).href

/** Starts reading the PDF at url (a file of Collie's, read in parts as
 *  pages are drawn), asking with headers. (This chunk imports none of the
 *  app's modules, which would then be split out of its main chunk.) */
export function openPdf(url: string, headers: Record<string, string>) {
  return getDocument({
    url: new URL(url, location.href).href,
    httpHeaders: headers,
    cMapUrl: data + 'cmaps/',
    standardFontDataUrl: data + 'standard_fonts/',
    wasmUrl: data + 'wasm/',
    // Collie's CSP has no WebAssembly: the image decoders run as JavaScript.
    useWasm: false,
    enableXfa: false,
  })
}

/** Why a PDF couldn't be read: locked, or not a PDF; else null. */
export function pdfProblem(e: unknown): 'password' | 'invalid' | null {
  if (e instanceof PasswordException) return 'password'
  if (e instanceof InvalidPDFException) return 'invalid'
  return null
}
