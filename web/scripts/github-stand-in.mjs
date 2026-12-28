// A GitHub for settings-browser-check.mjs, on this machine: its pages for
// creating an app and for authorizing one, each with a button for yes and one
// for no, and as much of its API as Collie asks for them. Which account a
// token is of is in its name: ghp_example_acme_… is alice-acme's.
import http from 'node:http'

const ACCOUNTS = {
  dev: { id: 101, repos: ['alice-dev/shop', 'alice-dev/site'] },
  acme: { id: 102, repos: ['acme/app', 'acme/docs', 'acme/infra'] },
  client: { id: 103, repos: ['client-a/web'] },
}

export async function gitHubStandIn() {
  /** What its API was asked, and tokens it no longer takes. */
  const asked = []
  const refused = new Set()
  /** The account signed in on github.com in the browser. */
  const at = { account: 'dev' }
  let made = 0
  const apps = new Map()
  const page = (res, title, links) => {
    res.setHeader('content-type', 'text/html; charset=utf-8')
    res.end(`<!doctype html><title>${title}</title><h1>${title}</h1>${links.map(([id, href]) => `<p><a id="${id}" href="${href.replaceAll('&', '&amp;')}">${id}</a>`).join('')}`)
  }
  const server = http.createServer(async (req, res) => {
    const url = new URL(req.url, 'http://github.test')
    let body = ''
    for await (const x of req) body += x
    const json = (v, status = 200) => {
      asked.push(`${req.method} ${url.pathname}`)
      res.writeHead(status, { 'content-type': 'application/json', 'x-oauth-scopes': 'repo, read:org' }).end(JSON.stringify(v))
    }
    const back = (to, q) => `${to}?${new URLSearchParams({ ...q, state: url.searchParams.get('state') || '' })}`
    // Its pages, in the browser.
    if (/^(\/organizations\/[^/]+)?\/settings\/apps\/new$/.test(url.pathname)) {
      const m = JSON.parse(new URLSearchParams(body).get('manifest'))
      const code = `mcode${++made}`
      apps.set(code, m)
      return page(res, 'Create GitHub App', [['create', back(m.redirect_url, { code })]])
    }
    if (url.pathname === '/login/oauth/authorize') {
      const [m] = [...apps.values()].slice(-1)
      const to = m.callback_urls[0]
      return page(res, 'Authorize Collie', [
        ['authorize', back(to, { code: 'ucode-' + at.account })],
        ['cancel', back(to, { error: 'access_denied', error_description: 'The user has denied your application access.', error_uri: 'https://docs.github.com/' })],
        ['broken', back(to, { code: 'nocode' })],
      ])
    }
    // Its API, from the server.
    const code = /^\/app-manifests\/([^/]+)\/conversions$/.exec(url.pathname)?.[1]
    if (code) {
      const m = apps.get(code)
      if (!m) return json({ message: 'Not Found' }, 404)
      return json({ id: 990017, slug: 'collie-example', name: m.name, description: m.description, html_url: `${origin}/apps/collie-example`, client_id: 'Iv1.example', client_secret: 'app-secret-example', pem: '', owner: { login: 'alice-dev', type: 'User' } })
    }
    if (url.pathname === '/login/oauth/access_token') {
      const who = /^ucode-(\w+)$/.exec(new URLSearchParams(body).get('code'))?.[1]
      if (!who) return json({ error: 'bad_verification_code', error_description: 'The code passed is incorrect or expired.' })
      return json({ access_token: `ghu_example_${who}_000000000000`, expires_in: 28800, refresh_token: `ghr_example_${who}_000000000000` })
    }
    if (url.pathname.startsWith('/applications/')) return json({}, 200)
    const token = (req.headers.authorization || '').split(' ')[1] || ''
    const who = /_example_(\w+?)_/.exec(token)?.[1]
    const account = refused.has(token) ? undefined : ACCOUNTS[who]
    if (!account) return json({ message: 'Bad credentials' }, 401)
    const repos = account.repos.map((full_name) => ({ full_name, owner: { login: full_name.split('/')[0] } }))
    if (url.pathname === '/user') return json({ login: 'alice-' + who, id: account.id, name: 'Alice' })
    if (url.pathname === '/user/repos') return json(repos)
    if (url.pathname === '/user/installations') return json({ installations: [{ id: 1, account: { login: repos[0].owner.login, type: 'User' }, repository_selection: 'selected', html_url: origin }] })
    if (url.pathname === '/user/installations/1/repositories') return json({ total_count: repos.length, repositories: repos })
    json({ message: 'Not Found' }, 404)
  })
  await new Promise((ok) => server.listen(0, '127.0.0.1', ok))
  const origin = `http://127.0.0.1:${server.address().port}`
  return { url: origin, asked, refused, at, close: () => server.close() }
}

/** A gh for `gh auth login`: it prints its code and waits until the file
 *  `answer` says yes or no; `gh auth token` then has the token. */
export const ghStandIn = (answer, token) => `#!/bin/sh
case "$*" in
  *"auth login"*)
    echo "! First copy your one-time code: ABCD-1234"
    echo "Open this URL to continue in your web browser: https://github.com/login/device"
    rm -f '${answer}'
    while [ ! -s '${answer}' ]; do sleep 0.1; done
    grep -q yes '${answer}' && exit 0
    echo "failed to authenticate via web browser: access_denied"; exit 1 ;;
  *"auth token"*) echo '${token}' ;;
esac
`
