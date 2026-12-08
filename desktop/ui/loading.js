// The page the app shows while Collie starts. When Collie can't start, or
// stops, the app opens it again as index.html?error=…&log=…: what went
// wrong, and where Collie's log is.
const ja = (navigator.languages || [navigator.language]).some((l) => l && l.toLowerCase().startsWith('ja'))
const text = ja
  ? {
      starting: 'Collie を起動しています…',
      failed: 'Collie を起動できませんでした',
      hint: 'ログ: {log}\nもう一度試すには、メニューバーの Collie のメニューから「Collie を再起動」を選んでください。',
    }
  : {
      starting: 'Starting Collie…',
      failed: 'Collie couldn’t start',
      hint: 'Log: {log}\nTo try again, choose Restart Collie from Collie’s menu in the menu bar.',
    }

const q = new URLSearchParams(location.search)
const error = q.get('error')
const status = document.getElementById('status')
if (error === null) {
  document.body.className = 'starting'
  status.textContent = text.starting
} else {
  status.textContent = text.failed
  const detail = document.getElementById('detail')
  detail.textContent = error
  detail.hidden = !error
  const hint = document.getElementById('hint')
  hint.textContent = text.hint.replace('{log}', q.get('log') || '')
  hint.hidden = false
}
