// Sessions › The session list: the states a session's label shows, what
// moves a session from one to the next, and the agent's process stopping
// when idle and starting again with the next message.
import { textWidth } from '../lib.mjs'

// A state as the session's label shows it: a dot, then the state's name.
// dot: a tone, 'ring' (In background, as in the app) or none (grey: Ready).
// With sub, a box: the name and the dot at the top left, sub under them.
function state(d, x, y, w, name, o = {}) {
  const { tone, dot, sub, ghost = false, size = 13 } = o
  const box = !!sub
  const lines = String(name).split('\n')
  const h = box ? Math.round(10 + lines.length * size * 1.25 + 5 + 11.5 * 1.32 + 10) : 34
  d.raw(`<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${box ? 9 : h / 2}" class="${['dg-pill', tone && `dg-${tone}`, ghost && 'dg-box dg-ghost'].filter(Boolean).join(' ')}"/>`)
  const tw = Math.max(...lines.map((l) => textWidth(l, size, true)))
  const x0 = box ? x + 12 : x + w / 2 - (15 + tw) / 2
  const ty = box ? y + 10 + size * 0.55 : y + h / 2
  if (dot === 'ring') d.raw(`<circle cx="${x0 + 4}" cy="${ty}" r="3.3" class="dg-line dg-blue" style="stroke-width:1.8"/>`)
  else d.dot(x0 + 4, ty, { tone: dot, rad: 4 })
  if (box) {
    d.text(x0 + 15, y + 10, name, { bold: true, size, lh: 1.25, maxWidth: w - 35 })
    d.text(x0 + 15, y + 10 + lines.length * size * 1.25 + 5, sub, { size: 11.5, dim: true, maxWidth: w - 35 })
  } else d.text(x0 + 15, ty, name, { bold: true, baseline: 'middle', maxWidth: w - 30 })
  return { x, y, w, h, cx: x + w / 2, cy: y + h / 2 }
}

export default {
  width: 360,
  height: 470,
  title: (L) => L('A session’s states', 'セッションの状態'),
  draw(d, L) {
    // Starting → Working ⇄ Needs you.
    const top = 44
    d.text(61, 12, L('New session', '新しいセッション'), { size: 11.5, dim: true, anchor: 'middle' })
    d.arrow([[61, 28], [61, top]])
    const starting = state(d, 16, top, 90, L('Starting', '起動中'), { dot: 'blue' })
    const working = state(d, 126, top, 92, L('Working', '作業中'), { dot: 'blue' })
    const needs = state(d, 240, top, 104, L('Needs you', '要対応'), { dot: 'amber', tone: 'amber' })
    d.arrow([[starting.x + starting.w, starting.cy], [working.x, working.cy]])
    d.arrow([[working.x + working.w, top + 11], [needs.x, top + 11]], { tone: 'amber' })
    d.arrow([[needs.x, top + 23], [working.x + working.w, top + 23]], { tone: 'amber' })
    d.text(needs.cx, top + 40, L('it asks, you answer', '質問や承認に答える'), { size: 11.5, dim: true, anchor: 'middle' })

    // The turn ends: Ready, or In background while tasks still run.
    const ja = L('', 'ja') === 'ja'
    const bg = state(d, 206, 124, 138, L('In background', 'バックグラウンド\n実行中'), { dot: 'ring', sub: L('tasks still run', 'タスクが動いている'), size: ja ? 12 : 13 })
    const ready = state(d, 126, 220, 92, L('Ready', '待機中'))
    const dx = 188
    d.arrow([[dx, working.y + working.h], [dx, ready.y]], { label: L('turn ends', 'ターン終了'), labelPos: 0.24 })
    d.arrow([[dx, bg.y + 17], [bg.x, bg.y + 17]])
    d.arrow([[280, bg.y + bg.h], [280, ready.cy], [ready.x + ready.w, ready.cy]], { label: L('tasks end', 'タスク終了'), labelAt: 0 })

    // A message starts the next turn.
    d.arrow([[156, ready.y], [156, working.y + working.h]], { label: L('you send\na message', 'メッセージを\n送る'), labelAnchor: 'end', labelDx: -8 })

    // Idle for 30 minutes: the agent's process stops; the label stays Ready.
    const stopped = state(d, 126, 300, 218, L('Ready · agent stopped', '待機中 · プロセス停止'), { sub: L('frees memory; nothing is lost', 'メモリを空ける。失うものはない'), ghost: true })
    d.arrow([[ready.cx, ready.y + ready.h], [ready.cx, stopped.y]], { label: L('30 idle minutes', '30 分なにもしないと') })
    d.arrow([[stopped.x, stopped.cy], [starting.cx, stopped.cy], [starting.cx, starting.y + starting.h]], {
      label: L('your next\nmessage', '次の\nメッセージ'),
      labelAt: 1,
      labelPos: 0.25,
    })

    // A turn that ends in an error.
    const ey = 374
    d.line([[16, ey], [344, ey]], { dash: true })
    d.text(16, ey + 10, L('If a turn ends in an error:', 'ターンがエラーで終わると:'), { size: 11.5, dim: true })
    const err = state(d, 16, ey + 34, 96, L('Error', 'エラー'), { dot: 'red', tone: 'red' })
    const ready2 = state(d, 248, ey + 34, 96, L('Ready', '待機中'))
    d.arrow([[err.x + err.w, err.cy], [ready2.x, ready2.cy]], { label: L('you open the session', 'セッションを開く'), labelDy: -12 })
    d.text(err.cx, err.y + err.h + 6, L('under Needs you', '要対応に並ぶ'), { size: 11.5, dim: true, anchor: 'middle' })
  },
}
