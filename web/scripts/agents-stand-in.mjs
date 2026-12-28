// A podman for accounts-rounds.mjs that starts no container: in the place of
// a Home container's agents it signs them in, as the real ones do towards
// Collie (`claude setup-token`, Codex's app-server, `agy acp --login`), and
// writes what they would leave behind. No maker's page is asked.
import fs from 'node:fs'
import path from 'node:path'

/** Puts it into the folder. codex(yes): what OpenAI is told of the code that
 *  is waited for now. begun(): how many sign-ins were begun, by agent. */
export function agentsStandIn(dir) {
  fs.mkdirSync(dir, { recursive: true })
  const podman = path.join(dir, 'podman')
  fs.writeFileSync(podman, `#!${process.execPath}\n;(${standIn})(require('node:fs'), ${JSON.stringify(dir)})\n`, { mode: 0o755 })
  const log = path.join(dir, 'begun')
  return {
    podman,
    codex: (yes) => fs.writeFileSync(path.join(dir, 'codex-answer'), yes ? 'yes' : 'no'),
    begun: () => (fs.existsSync(log) ? fs.readFileSync(log, 'utf8') : '').split('\n').filter(Boolean),
  }
}

/** What the script does; it has nothing but its arguments from here. */
function standIn(fs, dir) {
  const args = process.argv.slice(2)
  const has = (...x) => x.every((y) => args.includes(y))
  const say = (x) => process.stdout.write(x + '\n')
  if (has('image', 'inspect')) return say('sha256:0123456789abcdef')
  if (has('--format', 'json')) return say('[]')
  if (has('version')) return say('5.4.0')
  if (has('build')) return process.exit(1)
  if (has('container', 'inspect')) return process.stderr.write('Error: no such container\n'), process.exit(125)
  const mounts = (name) => dir + '/' + name.replace(/\W/g, '_') + '.json'
  if (has('run')) {
    const vols = args.flatMap((x, i) => (args[i - 1] === '-v' ? [x.split(':')] : []))
    fs.writeFileSync(mounts(args[args.indexOf('--name') + 1]), JSON.stringify(Object.fromEntries(vols.map(([from, to]) => [to, from]))))
    return
  }
  const at = args.indexOf('collie-kill')
  const pids = dir + '/pid-'
  if (at > 0) {
    try {
      process.kill(Number(fs.readFileSync(pids + args[at + 1], 'utf8')), 'SIGKILL')
    } catch {
      /* it has ended */
    }
    return
  }
  const i = args.indexOf('collie-exec')
  if (i < 0) return process.exit(has('exec') ? 1 : 0)
  const [id, ...command] = args.slice(i + 1)
  const what = command.join(' ')
  fs.writeFileSync(pids + id, String(process.pid))
  /** Where the container's folder is here. */
  const here = (to) => JSON.parse(fs.readFileSync(mounts(args[i - 1]), 'utf8'))[to]
  const lines = (f) => {
    let rest = ''
    process.stdin.on('data', (b) => {
      const all = (rest + b).split(/\r?\n|\r/)
      rest = all.pop()
      all.filter(Boolean).forEach(f)
    })
  }
  const begun = (agent) => fs.appendFileSync(dir + '/begun', agent + '\n')
  if (what === 'claude setup-token') {
    begun('claude')
    say('Open https://claude.ai/oauth/authorize?code=true&state=example-state')
    // A code that isn't one: it goes on waiting, or gives up.
    lines((code) => {
      if (code.includes('good')) say('Your token:\r\nsk-ant-oat01-' + 'example'.repeat(8) + '\r')
      else if (code.includes('over')) process.exit(1)
    })
  } else if (what === 'codex app-server') {
    const answer = dir + '/codex-answer'
    const claims = { email: 'alice@example.com', 'https://api.openai.com/auth': { chatgpt_plan_type: 'plus' } }
    lines((l) => {
      const { id, method } = JSON.parse(l)
      if (method === 'account/login/start') {
        begun('codex')
        fs.rmSync(answer, { force: true })
        say(JSON.stringify({ id, result: { type: 'chatgptDeviceCode', loginId: 'l1', verificationUrl: 'https://auth.openai.com/codex/device', userCode: 'WXYZ-12345' } }))
        setInterval(() => {
          if (!fs.existsSync(answer)) return
          const yes = fs.readFileSync(answer, 'utf8') === 'yes'
          fs.rmSync(answer)
          if (yes) fs.writeFileSync(here('/home/agent/.codex-auth') + '/auth.json', JSON.stringify({ tokens: { id_token: ['e30', Buffer.from(JSON.stringify(claims)).toString('base64url'), 'x'].join('.') } }))
          say(JSON.stringify({ method: 'account/login/completed', params: { loginId: 'l1', success: yes, error: yes ? null : 'access denied' } }))
        }, 100)
      } else if (id) say(JSON.stringify({ id, result: {} }))
    })
  } else if (what.endsWith('/agy acp --login')) {
    begun('antigravity')
    say('https://accounts.google.com/o/oauth2/auth?state=example-state&redirect_uri=https%3A%2F%2Fantigravity.google%2Foauth-callback')
    lines((code) => {
      if (!code.includes('good')) return say('invalid_grant'), process.exit(1)
      const to = here('/home/agent') + '/.gemini/antigravity-cli'
      fs.mkdirSync(to, { recursive: true })
      fs.writeFileSync(to + '/antigravity-oauth-token', 'example')
      process.exit(0)
    })
  } else process.exit(1)
}
