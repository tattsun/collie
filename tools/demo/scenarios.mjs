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

// ---- the landing page's extras (lp.mjs) ----

// infra: Postgres 17 in staging, waiting to run terraform plan.
const postgres = [
  { think: 'Staging runs Postgres 16.4 (db.tf). A major upgrade needs the engine version, a parameter group of the new family, and allow_major_version_upgrade.' },
  { say: 'Staging’s database is defined in `db.tf`.' },
  read('db.tf'),
  edit('db.tf', ['  engine_version       = "16.4"', '  engine_version       = "17.2"\n  allow_major_version_upgrade = true']),
  edit('db.tf', ['  name   = "shop-staging-pg16"\n  family = "postgres16"', '  name   = "shop-staging-pg17"\n  family = "postgres17"']),
  { say: 'Bumped the engine to 17.2 with a parameter group for it. Now a plan, to see what would change in staging. It applies nothing.' },
  bash('terraform plan -out=pg17.tfplan', 'Plan the upgrade of staging (applies nothing)', {
    ask: allowFor('terraform plan:*'),
    output: 'Plan: 1 to add, 1 to change, 0 to destroy.\n\nSaved the plan to: pg17.tfplan',
    ms: 1500,
  }),
  { say: 'The plan adds the new parameter group and upgrades the instance in place. Say the word and I’ll apply it.' },
]

// shop-api: rate limiting (still running its tests when shot).
const rateLimit = [
  { think: 'The public routes are registered in main.go. A token bucket per API key, as middleware; 429 with Retry-After when it is empty.' },
  { say: 'I’ll put a token bucket per API key in front of the public routes, answering 429 with `Retry-After` when it runs dry.' },
  read('main.go'),
  write(
    'internal/ratelimit/limiter.go',
    `package ratelimit

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Limiter allows n requests a minute per API key.
type Limiter struct {
	mu      sync.Mutex
	n       int
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func New(n int) *Limiter { return &Limiter{n: n, buckets: map[string]*bucket{}} }

func (l *Limiter) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wait := l.take(r.Header.Get("X-API-Key")); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}
`,
  ),
  write('internal/ratelimit/limiter_test.go', 'package ratelimit\n\nimport "testing"\n\nfunc TestBurstThenWait(t *testing.T) {\n\t// 60 go through, the 61st waits about a second\n}\n'),
  edit('main.go', ['\thttp.Handle("POST /webhooks/stripe", webhook.Handler(db()))', '\thttp.Handle("POST /webhooks/stripe", webhook.Handler(db()))\n\thttp.Handle("/v1/", ratelimit.New(60).Wrap(publicAPI()))']),
  bash('go test ./internal/ratelimit/...', 'Run the rate limiter tests', { output: 'ok  \texample.com/shop-api/internal/ratelimit\t0.231s', ms: 3_600_000 }),
]

// recipe-box: three directions for the recipe card, shown as an HTML page
// (lp.mjs writes it into the media folder).
const cards = [
  { say: 'I drew three directions for the recipe card, with the same recipes in each so they are easy to compare.' },
  {
    tool: 'mcp__collie__show_media',
    input: {
      title: 'Three directions for the recipe card',
      files: [{ path: `${media}/card-designs.html`, caption: 'A, B and C with the same recipes' }],
    },
  },
  {
    say: [
      '- **A: Photo first** puts a big picture on top; best when every recipe has a photo.',
      '- **B: Compact list** fits about twice as many recipes on a phone screen.',
      '- **C: Ingredients up front** shows the ingredients as chips, which goes well with the new search.',
      '',
      'Which one should I build? I can also mix them, say B’s size with C’s chips.',
    ].join('\n'),
  },
]

// A scheduled dependency check that finds one safe update.
const deps = [
  { say: 'Checking the modules for updates.' },
  bash('go list -m -u all', 'List modules with updates', { output: 'example.com/shop-api\ngithub.com/stripe/stripe-go/v82 v82.1.0 [v82.3.0]', ms: 500 }),
  bash('go get github.com/stripe/stripe-go/v82@v82.3.0 && go test ./...', 'Update stripe-go and run the tests', {
    output: 'ok  \texample.com/shop-api/internal/webhook\t0.388s\nok  \texample.com/shop-api/internal/ratelimit\t0.212s',
    ms: 700,
  }),
  { say: 'One update: **stripe-go v82.1.0 → v82.3.0** (bug fixes only). Updated it and all tests pass; it is on this run’s branch, ready for review in **Changes**.' },
]

// Home, asked to hear how the schedule's runs went, and then told of one.
const reportHere = [{ say: 'I will. After each run you’ll find here what it did, and whether you need to do anything.' }]
const reported = [
  {
    say: [
      'The weekly dependency check is done:',
      '',
      '- **stripe-go** went from v82.1.0 to v82.3.0, with bug fixes only.',
      '- All tests pass. The update is on the run’s own branch.',
      '',
      'Shall I have it open a pull request?',
    ].join('\n'),
  },
]

// Home: what is going on across the projects, then a session started for
// the user (list_sessions reads the sessions as they are).
const homeLP = [
  { tool: 'mcp__collie__list_sessions', input: {} },
  {
    say: [
      'Three sessions are waiting for you:',
      '',
      '- **Add a search box** (recipe-box) asks to run `npm test`.',
      '- **Dark mode** (recipe-box) has two questions about how it should switch and look.',
      '- **Upgrade staging to Postgres 17** (infra) wants to run `terraform plan`. It only previews the change.',
      '',
      'In shop-api, **Make Stripe webhooks idempotent** and **Rate-limit the public API** are running their tests. **Fix empty pages after page 1** (blog) is done.',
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
  { say: 'I started **Add an RSS feed** in blog, on a branch of its own. If it needs an approval, the request comes to you.' },
]

const fallback = [{ say: '(demo) Sure.' }]

const japaneseText = /[\u3040-\u30ff\u3400-\u9fff]/

// ---- recipe-box: a request with a masked part (the user manual) ----
const publish = [
  { say: 'The build is ready. A call to the deploy hook publishes it.' },
  bash("npm run build && curl -X POST -H 'Authorization: Bearer made-up-for-the-demo' https://example.com/hooks/publish", 'Publish the recipe site', { ask: {}, output: 'ok' }),
]

export function pickScenario(prompt) {
  const steps =
    (/^\[Collie\] How runs of schedules/.test(prompt) && reported) ||
    (/^(Tell me here|結果をここで)/.test(prompt) && reportHere) ||
    (/across my projects|プロジェクト全体/.test(prompt) && homeLP) ||
    (/Publish the recipe site|サイトを公開して/.test(prompt) && publish) ||
    (/Postgres 17/.test(prompt) && postgres) ||
    (/rate limit|レート制限/i.test(prompt) && rateLimit) ||
    (/card designs|カードのデザイン案/i.test(prompt) && cards) ||
    (/dependenc|依存パッケージ/i.test(prompt) && deps) ||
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
