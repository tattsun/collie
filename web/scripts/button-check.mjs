// Fails when a <button> could submit a form by accident. A button without a
// type is a submit button: one tap on a tab of the new-project form once
// started the clone it held. So
//   - the shared components in ui.tsx, which may end up inside any form,
//     give every button a type, and
//   - a button written inside a <form> says what it does (type="submit" for
//     the one that sends it).
//   node scripts/button-check.mjs   (run from web/)
import fs from 'fs'
import path from 'path'

const dir = path.resolve(import.meta.dirname, '../src/components')

// The opening tags of the buttons in s, with where they start. Quotes and
// {…} are skipped, so an arrow function's ">" doesn't end a tag.
function buttons(s) {
  const out = []
  for (let i = s.indexOf('<button'); i >= 0; i = s.indexOf('<button', i + 1)) {
    if (!/[\s>]/.test(s[i + 7])) continue
    let j = i + 7
    let depth = 0
    let quote = null
    for (; j < s.length; j++) {
      const c = s[j]
      if (quote) {
        if (c === quote && s[j - 1] !== '\\') quote = null
      } else if (c === '"' || c === "'" || c === '`') quote = c
      else if (c === '{') depth++
      else if (c === '}') depth--
      else if (c === '>' && depth === 0) break
    }
    out.push({ at: i, tag: s.slice(i, j + 1) })
  }
  return out
}

let problems = 0
for (const name of fs.readdirSync(dir).filter((n) => n.endsWith('.tsx'))) {
  const s = fs.readFileSync(path.join(dir, name), 'utf8')
  for (const { at, tag } of buttons(s)) {
    if (/\stype=/.test(tag)) continue
    const inForm = s.lastIndexOf('<form', at) > s.lastIndexOf('</form>', at)
    if (name === 'ui.tsx' || inForm) {
      problems++
      const line = s.slice(0, at).split('\n').length
      console.log(`${name}:${line}: <button> without a type ${inForm ? 'inside a <form>' : 'in a shared component'}`)
    }
  }
}
if (problems) {
  console.log(`buttons: ${problems} without a type (add type="button", or type="submit" for the one that sends the form)`)
  process.exit(1)
}
console.log('buttons: every one that could submit a form has a type')
