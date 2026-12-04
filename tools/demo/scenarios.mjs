// The canned conversations fake-claude.mjs plays, picked by the prompt.
// A step is one of:
//   { think | say: text }                       streamed thinking / reply
//   { tool, input, output?, apply?, ask?, error?, background?, ms? }
// input / output / apply may be functions of the session's cwd. `ask`
// makes the tool wait for the user's approval in Collie; `error` marks the
// output as a failed call; `background` runs a Bash command for real, left
// running as a background task (as with run_in_background). A tool named
// mcp__collie__* is Collie's real tool (show_media, Home's start_session…).
//
// Asked in Japanese, it answers in Japanese: the texts are translated with
// scenarios.ja.mjs (the user manual's Japanese screenshots).
import { execSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { searchEdits } from './repos.mjs'
import { japanese } from './scenarios.ja.mjs'

const catN = (s) =>
  s
    .replace(/\n$/, '')
    .split('\n')
    .map((l, i) => `${String(i + 1).padStart(6)}\t${l}`)
    .join('\n')

const read = (file) => ({
  tool: 'Read',
  input: (cwd) => ({ file_path: path.join(cwd, file) }),
  output: (cwd) => catN(fs.readFileSync(path.join(cwd, file), 'utf8')),
  ms: 300,
})

const edit = (file, [from, to]) => ({
  tool: 'Edit',
  input: (cwd) => ({ file_path: path.join(cwd, file), old_string: from, new_string: to }),
  apply: (cwd) => {
    const p = path.join(cwd, file)
    fs.writeFileSync(p, fs.readFileSync(p, 'utf8').replace(from, to))
  },
  output: (cwd) => `The file ${path.join(cwd, file)} has been updated successfully.`,
})

const write = (file, content) => ({
  tool: 'Write',
  input: (cwd) => ({ file_path: path.join(cwd, file), content }),
  apply: (cwd) => {
    fs.mkdirSync(path.dirname(path.join(cwd, file)), { recursive: true })
    fs.writeFileSync(path.join(cwd, file), content)
  },
  output: (cwd) => `File created successfully at: ${path.join(cwd, file)}`,
})

const bash = (command, description, more = {}) => ({
  tool: 'Bash',
  input: { command, description, ...(more.background && { run_in_background: true }) },
  ...more,
})
const allowFor = (rule) => ({ suggestions: [{ type: 'addRules', rules: [{ toolName: 'Bash', ruleContent: rule }], behavior: 'allow', destination: 'session' }] })

const run = (cwd, command) => {
  try {
    return execSync(command, { cwd, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'], env: { ...process.env, NO_COLOR: '1' } })
  } catch (e) {
    return (e.stdout || '') + (e.stderr || '')
  }
}

const media = process.env.DEMO_MEDIA || '/tmp/collie-demo/media'
const devPort = Number(process.env.DEMO_DEV_PORT || 5173)

// ---- recipe-box: add a search box (the one the README walks through) ----

const search = [
  { think: 'The list is drawn by renderList in src/app.js, and ingredients are an array in recipes.js. If the filter is a pure function outside the DOM code it is easy to test.' },
  { say: "Let me look at how the list is rendered and what a recipe looks like." },
  read('src/app.js'),
  read('src/recipes.js'),
  { say: "I'll put the filter in `src/filter.js` (matching titles and ingredients) and re-render the list on every keystroke." },
  write('src/filter.js', searchEdits.filter),
  edit('src/app.js', searchEdits.app),
  edit('src/app.js', searchEdits.app2),
  edit('index.html', searchEdits.html),
  edit('src/style.css', searchEdits.css),
  write('test/filter.test.js', searchEdits.test),
  { say: 'Added tests — running them now.' },
  bash('npm test', 'Run the test suite', {
    ask: allowFor('npm test:*'),
    output: (cwd) => run(cwd, 'npm test --silent 2>&1'),
    ms: 900,
  }),
  { say: 'All 4 pass. Starting the dev server to check it on a phone-sized screen.' },
  bash('npm run dev', 'Start the dev server', { background: true }),
  { tool: 'mcp__playwright__browser_navigate', input: { url: `http://localhost:${devPort}/` }, output: `### Page\n- Page URL: http://localhost:${devPort}/\n- Page Title: Recipe Box`, ms: 600 },
  { tool: 'mcp__playwright__browser_type', input: { element: 'search box', ref: 'e7', text: 'tomato' }, output: 'Typed "tomato"', ms: 500 },
  { tool: 'mcp__playwright__browser_take_screenshot', input: { filename: 'search-tomato.png' }, output: 'Took the viewport screenshot and saved it as search-tomato.png', ms: 500 },
  {
    tool: 'mcp__collie__show_media',
    input: {
      title: 'The recipe list with the new search box (390px wide)',
      files: [
        { path: `${media}/app-all.png`, caption: 'A: before typing' },
        { path: `${media}/app-tomato.png`, caption: 'B: "tomato" (matches ingredients too)' },
      ],
    },
  },
  {
    say: [
      'The recipe list now has a search box.',
      '',
      '- Matches recipe titles **and ingredients**; several words narrow it down (AND)',
      '- Filters as you type, and says "No recipes found" when nothing matches',
      '- The filter is a pure function in `src/filter.js`, with 4 tests in `test/filter.test.js`',
      '',
      `The dev server is still running on port ${devPort} (**Preview** tab), and the diff is in **Changes**.`,
    ].join('\n'),
  },
]

// ---- recipe-box: a follow-up that needs the LAN, which the sandbox blocks ----
// The output is what curl prints in a Collie container on a real server:
// connections to LAN and host addresses are refused at once.

const nas = [
  bash('curl -sS -m 3 http://192.168.1.20/', 'Check that the NAS is reachable', {
    ask: allowFor('curl:*'),
    output: "Exit code 7\ncurl: (7) Failed to connect to 192.168.1.20 port 80 after 2 ms: Couldn't connect to server",
    error: true,
    ms: 300,
  }),
  { say: "I can't reach 192.168.1.20 from here: this project's container isn't allowed to connect to your local network. If you copy the photos into the project, I'll add them." },
]

// ---- recipe-box: dark mode (waits on a question) ----

const darkMode = [
  { say: 'Two quick questions before I start.' },
  {
    tool: 'AskUserQuestion',
    ask: {},
    input: {
      questions: [
        {
          question: 'How should dark mode be switched on?',
          header: 'Switching',
          multiSelect: false,
          options: [
            { label: 'Follow the OS', description: 'prefers-color-scheme only, no button' },
            { label: 'Toggle button', description: 'A button in the header; the choice is remembered' },
            { label: 'Both', description: 'Follow the OS by default, the button overrides it' },
          ],
        },
        {
          question: 'Which palette for the cards?',
          header: 'Palette',
          multiSelect: false,
          options: [
            { label: 'Warm, just darker', description: 'Keep the beige tones, darkened' },
            { label: 'Neutral grays', description: 'Quieter, gray-based cards' },
          ],
        },
      ],
    },
    output: 'User has answered your questions.',
  },
  { say: 'Got it — going with that.' },
]

// ---- shop-api: idempotent webhooks (still running when shot) ----

const webhook = [
  { think: 'Stripe resends the same event.id after a timeout or a 5xx. Record processed ids and reject duplicates in the same transaction as the order update.' },
  { say: 'Let me find the webhook handler.' },
  { tool: 'Grep', input: { pattern: 'stripe.Event', path: 'internal' }, output: 'internal/webhook/handler.go:14:\t\tvar ev stripe.Event', ms: 400 },
  read('internal/webhook/handler.go'),
  { say: 'Stripe redelivers an event with the same `event.id` when we answer slowly, so I will record handled ids in `processed_events` and skip duplicates inside the same transaction as the order update.' },
  write(
    'internal/db/migrations/0007_processed_events.sql',
    'CREATE TABLE processed_events (\n  event_id   TEXT PRIMARY KEY,\n  type       TEXT NOT NULL,\n  created_at TIMESTAMPTZ NOT NULL DEFAULT now()\n);\n',
  ),
  edit('internal/webhook/handler.go', [
    '\t\tswitch ev.Type {',
    '\t\tfresh, err := claimEvent(r.Context(), db, ev.ID, string(ev.Type))\n\t\tif err != nil {\n\t\t\thttp.Error(w, "retry later", http.StatusInternalServerError)\n\t\t\treturn\n\t\t}\n\t\tif !fresh { // a retry of an event we already applied\n\t\t\tw.WriteHeader(http.StatusOK)\n\t\t\treturn\n\t\t}\n\t\tswitch ev.Type {',
  ]),
  bash('go test ./internal/webhook/...', 'Run the webhook tests', { output: 'ok  \texample.com/shop-api/internal/webhook\t0.412s', ms: 3_600_000 }),
]

// ---- blog: pagination fix (finished) ----

const pagination = [
  { say: 'Looking for why page 2 onwards comes out empty.' },
  read('src/lib/paginate.ts'),
  { say: "`slice`'s second argument is an end index, not a count, so page 2 is `slice(10, 10)` — always empty." },
  edit('src/lib/paginate.ts', ['items.slice(i * pageSize, pageSize)', 'items.slice(i * pageSize, (i + 1) * pageSize)']),
  { say: 'Fixed: every page now shows its 10 posts.' },
]

// ---- the user manual's extras ----

// recipe-box: the search box, committed when asked (Changes lists the commit).
const commitCmd = 'git add -A && git commit -m "Add a search box to the recipe list"'
const commit = [
  bash(commitCmd, 'Commit the changes', { output: (cwd) => run(cwd, commitCmd), ms: 400 }),
  { say: 'Committed to this session’s branch. The **Changes** tab shows the commit and the diff.' },
]

// Home: what needs the user, then a session started for them, both with
// Collie's real tools (list_sessions reads the demo's sessions as they are).
const home = [
  { tool: 'mcp__collie__list_sessions', input: {} },
  {
    say: [
      'Two sessions in **recipe-box** are waiting for you:',
      '',
      '- **Add a search box** asks to run `npm test`. Approve it in the session and it carries on.',
      '- **Dark mode** has two questions: how to switch it on, and which colors to use.',
      '',
      '**Make Stripe webhooks idempotent** (shop-api) is still running its tests, and **Fix empty pages after page 1** (blog) is done.',
    ].join('\n'),
  },
  {
    tool: 'mcp__collie__start_session',
    input: {
      project: 'blog',
      title: 'Add an RSS feed',
      prompt: 'Add an RSS feed at /rss.xml with the 20 latest posts (title, link, date and summary), and link it from the <head> of every page. Build the site to check it.',
      mode: 'acceptEdits',
      watch: false,
    },
  },
  { say: 'I started **Add an RSS feed** in blog. It works on a branch of its own, and if it needs an approval, the request comes to you.' },
]

// blog: the RSS feed Home asked for (still building when shot).
const rss = [
  { say: 'I’ll generate the feed with `@astrojs/rss`, from the same posts the list pages load.' },
  write(
    'src/pages/rss.xml.ts',
    `import rss from '@astrojs/rss'

export async function GET(context) {
  const posts = Object.values(import.meta.glob('../content/*.md', { eager: true }))
    .sort((a, b) => +new Date(b.frontmatter.date) - +new Date(a.frontmatter.date))
    .slice(0, 20)
  return rss({
    title: 'Blog',
    site: context.site,
    items: posts.map((p) => ({ title: p.frontmatter.title, link: p.url, pubDate: new Date(p.frontmatter.date), description: p.frontmatter.summary })),
  })
}
`,
  ),
  bash('npm run build', 'Build the site', { output: 'Complete!', ms: 3_600_000 }),
]

const fallback = [{ say: '(demo) Sure.' }]

const japaneseText = /[\u3040-\u30ff\u3400-\u9fff]/

export function pickScenario(prompt) {
  const steps =
    (/\bNAS\b/.test(prompt) && nas) ||
    (/needs me|対応が必要/.test(prompt) && home) ||
    (/\bcommit|コミット/i.test(prompt) && commit) ||
    (/\bRSS\b/.test(prompt) && rss) ||
    (/search|検索/i.test(prompt) && search) ||
    (/dark|ダーク/i.test(prompt) && darkMode) ||
    (/webhook/i.test(prompt) && webhook) ||
    (/page|ページ/i.test(prompt) && pagination) ||
    fallback
  return { steps: japaneseText.test(prompt) ? translate(steps, japanese(devPort)) : steps }
}

// The steps with every text the dictionary has put in Japanese (functions,
// which make inputs and outputs from the files, are left as they are).
function translate(x, dict) {
  if (typeof x === 'string') return dict[x] ?? x
  if (Array.isArray(x)) return x.map((v) => translate(v, dict))
  if (x && typeof x === 'object') return Object.fromEntries(Object.entries(x).map(([k, v]) => [k, translate(v, dict)]))
  return x
}
