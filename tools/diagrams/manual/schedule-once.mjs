// Schedules › Run something once: what happens when the time of a schedule
// that runs once comes. It isn't skipped, and when it can't run, you're told.
export default {
  width: 360,
  height: 426,
  title: (L) => L('A schedule that runs once', '1 回だけの定期実行'),
  draw(d, L) {
    d.box(16, 14, 328, 54, {
      icon: 'clock',
      align: 'left',
      title: L('Once: Dec 28, 12:05', '1 回だけ: 12/28 12:05'),
      sub: L('project “shop”', 'プロジェクト「shop」'),
    })
    const LX = 122, BX = 142, BW = 344 - BX, BH = 52, STEP = 66, y0 = 106
    d.text(BX, 80, L('When its time comes:', 'その日時になると:'), { size: 11.5, dim: true })
    const rows = [
      { when: L('Usually', 'ふつうは'), title: L('New session', '新しいセッション'), sub: L('then under “Already run”', 'そのあと「済み」に並ぶ'), tone: 'green' },
      { when: L('A run before it\nstill goes on', '前の回が\nまだ動いている'), title: L('Waits', '待つ'), sub: L('starts when that one ends', 'それが終わったら始まる') },
      { when: L('Collie isn’t\nrunning', 'Collie が\n止まっている'), title: L('Late run', '遅れて実行'), sub: L('when Collie runs again', 'Collie が動いたら始まる') },
      { when: L('It can’t start', '始められない'), title: L('Didn’t run', '動きませんでした'), sub: L('you’re notified, and told why', '通知と理由が届く'), tone: 'amber' },
    ]
    const last = y0 + (rows.length - 1) * STEP + BH / 2
    d.line([[LX, 68], [LX, last]])
    rows.forEach((row, i) => {
      const y = y0 + i * STEP, cy = y + BH / 2
      d.dot(LX, cy, { rad: 4 })
      d.text(LX - 10, cy, row.when, { size: 11.5, bold: true, anchor: 'end', baseline: 'middle', maxWidth: 98 })
      d.arrow([[LX + 6, cy], [BX, cy]])
      d.box(BX, y, BW, BH, { align: 'left', title: row.title, sub: row.sub, tone: row.tone })
    })

    // What you can do then.
    const by = last + BH / 2
    const half = (BW - 8) / 2
    for (const x of [BX + half / 2, BX + half + 8 + half / 2]) d.arrow([[x, by], [x, by + 24]])
    d.icon('user', BX - 26, by + 30, { size: 18 })
    d.box(BX, by + 24, half, 30, { title: L('Run now', '今すぐ実行'), rx: 8 })
    d.box(BX + half + 8, by + 24, half, 30, { title: L('New time', '新しい日時'), rx: 8 })
  },
}
