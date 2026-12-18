// Issues and epics › Start a session from an issue / From In Review to
// Done: an issue's statuses, and who moves it from one to the next.
export default {
  width: 360,
  height: 440,
  title: (L) => L('How an issue moves to Done', 'Issue が Done になるまで'),
  draw(d, L) {
    const X = 18, W = 116, H = 32, STEP = 80
    const ax = X + W / 2
    const rows = [
      { s: 'Triage', tone: 'amber', note: L('where an agent’s proposals wait', 'エージェントの提案はここで待つ') },
      { s: 'Todo', note: L('or Backlog', 'または Backlog') },
      { s: 'In Progress' },
      { s: 'In Review', tone: 'amber', note: L('you look at the work', 'あなたが作業を確かめる') },
      { s: 'Done', tone: 'green' },
    ]
    const moves = [
      { icon: 'user', who: L('You:', 'あなた:'), what: L('Accept into Todo', 'Todo に受け入れる') },
      { icon: 'user', who: L('You:', 'あなた:'), what: L('Start session', 'セッションを開始') },
      { icon: 'spark', who: L('The agent:', 'エージェント:'), what: L('work is ready', '作業ができた') },
      { icon: 'merge', who: 'Collie:', what: L('merged, or “Closes API-41”', 'マージか「Closes API-41」') },
    ]
    rows.forEach((row, i) => {
      const y = 16 + i * STEP
      d.box(X, y, W, H, { title: row.s, tone: row.tone, rx: H / 2 })
      if (row.note) d.text(X + W + 14, y + H / 2, row.note, { size: 11.5, dim: true, baseline: 'middle', maxWidth: 200 })
      if (i < moves.length) {
        const m = moves[i]
        d.arrow([[ax, y + H], [ax, y + STEP]])
        const my = y + H + (STEP - H) / 2
        d.icon(m.icon, ax + 12, my - 9, { size: 18 })
        const who = d.text(ax + 36, my, m.who, { size: 11.5, dim: true, baseline: 'middle' })
        d.text(ax + 36 + who.w + 5, my, m.what, { bold: true, baseline: 'middle', maxWidth: 340 - (ax + 36 + who.w + 5) })
      }
    })

    // The session that works on it.
    const ip = 16 + 2 * STEP
    d.box(X + W + 14, ip - 8, 340 - (X + W + 14), H + 16, {
      align: 'left',
      title: L('Its session', 'その Issue のセッション'),
      sub: 'collie/api-41-…',
      mono: true,
    })

    // Only people, and Collie on a merge or a closing commit, mark it Done.
    const fy = 16 + 4 * STEP + H + 18
    d.raw(`<path d="M18 ${fy}H342" class="dg-line" style="stroke:var(--dg-line);stroke-width:1"/>`)
    d.icon('lock', 18, fy + 12, { tone: 'red', size: 18 })
    d.text(44, fy + 21, L('Agents can’t mark an issue Done or Canceled.\nSquashed without “Closes API-41”? Mark it Done.', 'エージェントは Done や Canceled にできない\n「Closes API-41」なしの squash なら自分で Done に'), {
      size: 11.5,
      dim: true,
      baseline: 'middle',
      maxWidth: 296,
    })
  },
}
