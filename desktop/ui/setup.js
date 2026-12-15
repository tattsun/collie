// Where you choose the WSL distribution Collie runs in (the Windows app):
// one you have, or a new one made from Ubuntu. The app (main.rs) opens it
// when none is chosen yet, and from "Change WSL Distribution…" in the tray
// icon's menu. It asks the app with the commands distros, use_distro and
// create_distro; once one is chosen, the app starts Collie there and opens
// it in this window.
const ja = (navigator.languages || [navigator.language]).some((l) => l && l.toLowerCase().startsWith('ja'))
const text = ja
  ? {
      title: 'Collie を動かす WSL のディストリビューション',
      intro: 'Collie は WSL 2 の Linux の中で、そこでのあなたのユーザーとして動きます。エージェントはそこに入れた claude や codex を使い、プロジェクトはそこの ~/projects に置かれます。',
      looking: 'WSL を確認しています…',
      existing: 'ふだん使っているもの',
      default: '既定',
      wsl1: 'WSL 1 のため使えません',
      create: '新しく作る',
      createHint: 'Ubuntu から作ります。ウィンドウが開き、Linux のユーザー名とパスワードを聞かれます。',
      name: '名前',
      start: 'このディストリビューションで始める',
      checking: '{name} を確認しています…',
      creating: '開いたウィンドウで、Linux のユーザー名とパスワードを決めてください。終わってプロンプト（$）が出たら、そのウィンドウを閉じてください。',
      starting: 'Collie を起動しています…',
      nowsl: 'WSL 2 が見つかりません',
      nowslIntro: 'Collie を動かすには WSL 2 が必要です。',
      steps: [
        'PowerShell かターミナルを開き、wsl --install --no-distribution を実行します（管理者の確認が出たら許可します）。WSL がもうあるなら、代わりに wsl --update を実行します。',
        '求められたら Windows を再起動します。',
        '「もう一度確認」を押します。',
      ],
      again: 'もう一度確認',
      errors: {
        missing: '{name} が見つかりません。',
        wsl1: '{name} は WSL 1 で動いています。Collie には WSL 2 が必要です。PowerShell で wsl --set-version {name} 2 を実行してください。',
        root: '{name} には root でサインインします。Claude Code は root では動かないため、一般のユーザーを作るか、別のディストリビューションを選んでください。',
        rootNew: '{name} にはまだユーザーがありません。もう一度押すと、ユーザーを作るウィンドウがまた開きます。',
        name: '名前には英数字と . _ - が使えます（先頭は英数字）。',
        taken: '{name} はもうあります。別の名前にするか、上から選んでください。',
        failed: 'うまくいきませんでした:',
      },
    }
  : {
      title: 'Where Collie runs',
      intro: 'Collie runs in Linux, in a WSL 2 distribution, as your user there. Its agents are the claude and codex you install there, and your projects go to ~/projects in it.',
      looking: 'Looking for WSL…',
      existing: 'One you have',
      default: 'default',
      wsl1: 'WSL 1: Collie needs WSL 2',
      create: 'Make a new one',
      createHint: 'Made from Ubuntu. A window opens where WSL asks for a Linux user name and password.',
      name: 'Name',
      start: 'Start Collie there',
      checking: 'Checking {name}…',
      creating: 'In the window that opened, choose a Linux user name and password. When it shows a prompt ($), close that window.',
      starting: 'Starting Collie…',
      nowsl: 'WSL 2 isn’t installed',
      nowslIntro: 'Collie needs WSL 2 to run.',
      steps: [
        'Open PowerShell or Terminal and run wsl --install --no-distribution (allow it when Windows asks). If you have WSL already, run wsl --update instead.',
        'Restart Windows if it asks you to.',
        'Press Check again.',
      ],
      again: 'Check again',
      errors: {
        missing: 'There is no {name}.',
        wsl1: '{name} runs on WSL 1, and Collie needs WSL 2. Run wsl --set-version {name} 2 in PowerShell.',
        root: '{name} signs you in as root, and Claude Code doesn’t run as root. Create a user of your own there, or choose another distribution.',
        rootNew: '{name} has no user yet. Press again, and the window to create one opens again.',
        name: 'A name has letters, digits, . _ and -, and starts with a letter or a digit.',
        taken: 'There is a {name} already. Choose another name, or choose it above.',
        failed: 'That didn’t work:',
      },
    }

const tauri = window.__TAURI_INTERNALS__
const $ = (id) => document.getElementById(id)
const fill = (s, name) => s.replaceAll('{name}', name)
// A new distribution whose window was closed before it had a user: pressing
// again opens that window again rather than calling the name taken.
let resuming = ''

document.documentElement.lang = ja ? 'ja' : 'en'
$('title').textContent = text.title
$('intro').textContent = text.intro
$('start').textContent = text.start
$('again').textContent = text.again
$('again').onclick = () => load()

function status(s) {
  $('status').textContent = s
  $('status').hidden = !s
}

function busy(on) {
  for (const el of $('form').elements) el.disabled = on || el.dataset.off === '1'
}

function error(code, name, detail) {
  const known = text.errors[code]
  $('error').textContent = known ? fill(known, name) : text.errors.failed
  $('error').hidden = false
  $('detail').textContent = known ? '' : String(code)
  $('detail').hidden = !!known
}

function clearError() {
  $('error').hidden = true
  $('detail').hidden = true
}

function radio(value, label, note, off, checked) {
  const row = document.createElement('label')
  row.className = 'choice' + (off ? ' off' : '')
  const input = document.createElement('input')
  input.type = 'radio'
  input.name = 'distro'
  input.value = value
  input.checked = checked
  input.disabled = off
  input.dataset.off = off ? '1' : ''
  row.append(input, ' ', label)
  if (note) {
    const n = document.createElement('span')
    n.className = 'note'
    n.textContent = note
    row.append(' ', n)
  }
  return row
}

let have = []

async function load() {
  $('form').hidden = true
  $('nowsl').hidden = true
  clearError()
  status(text.looking)
  let st
  try {
    st = await tauri.invoke('distros')
  } catch (e) {
    status('')
    $('form').hidden = false
    error(String(e), '')
    return
  }
  status('')
  if (!st.wsl) {
    $('title').textContent = text.nowsl
    $('intro').textContent = text.nowslIntro
    $('steps').replaceChildren(...text.steps.map((s) => Object.assign(document.createElement('li'), { textContent: s })))
    $('nowsl').hidden = false
    return
  }
  $('title').textContent = text.title
  $('intro').textContent = text.intro
  have = st.distros
  const usable = have.filter((d) => d.version === 2)
  const pick = (usable.find((d) => d.name === st.chosen) || usable.find((d) => d.default) || usable[0] || {}).name
  const box = $('choices')
  box.replaceChildren()
  if (have.length) {
    const legend = document.createElement('legend')
    legend.textContent = text.existing
    box.append(legend)
    for (const d of have) {
      const note = d.version !== 2 ? text.wsl1 : d.default ? text.default : ''
      box.append(radio(d.name, d.name, note, d.version !== 2, d.name === pick))
    }
  }
  const make = radio('', text.create, '', false, !pick)
  const hint = document.createElement('span')
  hint.className = 'note block'
  hint.textContent = text.createHint
  const name = document.createElement('input')
  name.id = 'name'
  name.value = st.suggested
  name.spellcheck = false
  name.setAttribute('aria-label', text.name)
  name.onfocus = () => {
    make.querySelector('input').checked = true
  }
  make.append(' ', name, hint)
  box.append(make)
  $('form').hidden = false
  busy(false)
}

$('form').onsubmit = async (ev) => {
  ev.preventDefault()
  clearError()
  const chosen = $('form').querySelector('input[name=distro]:checked')
  if (!chosen) return
  const create = chosen.value === ''
  const name = create ? $('name').value.trim() : chosen.value
  if (create) {
    if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(name)) return error('name', name)
    if (name.toLowerCase() !== resuming.toLowerCase() && have.some((d) => d.name.toLowerCase() === name.toLowerCase())) return error('taken', name)
  }
  busy(true)
  status(create ? text.creating : fill(text.checking, name))
  try {
    await tauri.invoke(create ? 'create_distro' : 'use_distro', { name })
    // The app starts Collie, and opens it here when it runs.
    status(text.starting)
  } catch (e) {
    status('')
    busy(false)
    const code = String(e)
    if (create && code === 'root') {
      resuming = name
      return error('rootNew', name)
    }
    error(code, name)
  }
}

load()
