// Approvals › Choose a permission mode: each agent's modes, from the one
// that asks you the most to the one that never asks, and what an isolated
// container still holds in even when nothing asks.
import { textWidth } from '../lib.mjs'

export default {
  width: 360,
  height: 520,
  title: (L) => L('The permission modes, from asking the most to never asking', '権限モード: いちばん確認するものから、確認しないものまで'),
  draw(d, L) {
    const c1 = { x: 34, w: 150 }, c2 = { x: 192, w: 152 }
    d.pill(c1.x + c1.w / 2, 14, 'Claude Code', { tone: 'claude', size: 12 })
    d.pill(c2.x + c2.w / 2, 14, 'Codex', { tone: 'codex', size: 12 })

    // The scale, down the left edge.
    const top = 50, bottom = 356
    d.text(18, top - 2, L('Asks\nmost', '確認\n多い'), { size: 10.5, dim: true, anchor: 'middle', baseline: 'top' })
    d.arrow([[18, top + 28], [18, bottom - 28]])
    d.text(18, bottom - 22, L('Never', 'なし'), { size: 10.5, dim: true, anchor: 'middle' })

    const h = 52
    const claude = [
      [L('Plan', 'Plan'), L('changes nothing until\nyou approve its plan', '計画を承認するまで\n何も変えない')],
      [L('Ask first', 'Ask first'), L('asks before every\nedit and command', 'ファイルの変更も\nコマンドも確認')],
      [L('Accept edits', 'Accept edits'), L('edits without asking,\nasks before commands', '編集は確認なし\nコマンドは確認')],
      [L('Auto (default)', 'Auto（既定）'), L('goes ahead if safe,\nholds back or asks', '安全なら進め、\n危険なら止めるか確認')],
    ]
    const codex = [
      [L('Read only', 'Read only'), L('asks before any change\nor network use', '変更やネットワークの\n前に確認')],
      [L('Untrusted', 'Untrusted'), L('asks before commands\nnot known to be safe', '安全とわかっていない\nコマンドは確認')],
      [L('Auto (default)', 'Auto（既定）'), L('free in its folder,\nasks to go beyond', 'フォルダの中は自由\n外に出るときは確認')],
    ]
    const n1 = claude.length + 1, n2 = codex.length + 1
    const step1 = (bottom - top - h) / (n1 - 1), step2 = (bottom - top - h) / (n2 - 1)
    claude.forEach(([title, sub], i) => d.box(c1.x, top + i * step1, c1.w, h, { title, sub }))
    codex.forEach(([title, sub], i) => d.box(c2.x, top + i * step2, c2.w, h, { title, sub }))
    d.box(c1.x, bottom - h, c1.w, h, { tone: 'red', title: 'Bypass', sub: L('never asks', '何も確認しない') })
    d.box(c2.x, bottom - h, c2.w, h, { tone: 'red', title: 'Full access', sub: L('never asks', '何も確認しない') })

    // What holds the agent in when nothing asks.
    const g = d.group(16, 376, 328, 128, { tone: 'green', icon: 'box', label: L('Isolated container (the default)', '隔離コンテナ（既定）') })
    d.text(30, g.y + 30, L('Even Bypass and Full access can’t leave\nthe project’s container. They can still change:', 'Bypass や Full access でも、プロジェクトの\nコンテナの外には出られない。変えられるのは:'), { size: 12, maxWidth: 300 })
    const pills = [L('the project’s files', 'プロジェクトのファイル'), L('GitHub, with your token', 'あなたのトークンで GitHub'), L('the internet', 'インターネット')]
    let px = 30, py = g.y + 70
    for (const p of pills) {
      const w = textWidth(p, 11, true) + 14
      if (px + w > g.x + g.w - 12) (px = 30), (py += 26)
      px += d.pill(px, py, p, { anchor: 'start', size: 11 }).w + 6
    }
  },
}
