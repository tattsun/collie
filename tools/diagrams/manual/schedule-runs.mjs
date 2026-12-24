// Schedules › What a schedule does: at each planned time a new session
// starts with the same instructions; a time is skipped while the previous
// run still goes on; you're notified as for any session.
export default {
  width: 360,
  height: 344,
  title: (L) => L('What a schedule does', '定期実行がすること'),
  draw(d, L) {
    d.box(16, 14, 328, 54, {
      icon: 'clock',
      align: 'left',
      title: L('Schedule: weekdays at 9:00', '定期実行: 平日の 9:00'),
      sub: L('same instructions, project “shop”', '同じ指示・プロジェクト「shop」'),
    })

    const LX = 76, BX = 100, BW = 344 - BX, BH = 58, STEP = 74
    const rows = [
      { day: L('Mon 9:00', '月 9:00'), title: L('New session', '新しいセッション'), sub: L('fresh: doesn’t see earlier runs', 'まっさら: 前回の実行は知らない'), pill: L('Succeeded', '成功'), tone: 'green' },
      { day: L('Tue 9:00', '火 9:00'), title: L('New session', '新しいセッション'), sub: L('the agent waits for your approval', 'エージェントが承認を待つ'), pill: L('Needs you', '要対応'), tone: 'amber' },
      { day: L('Wed 9:00', '水 9:00'), title: L('Skipped', 'スキップ'), sub: L('the previous run still waits for you', '前回の実行がまだ対応を待っている'), ghost: true },
    ]
    const y0 = 88
    d.line([[LX, 68], [LX, y0 + 2 * STEP + BH / 2]])
    rows.forEach((row, i) => {
      const y = y0 + i * STEP
      const cy = y + BH / 2
      d.dot(LX, cy, { rad: 4 })
      d.text(LX - 10, cy, row.day, { size: 11.5, bold: true, anchor: 'end', baseline: 'middle', dim: row.ghost })
      d.arrow([[LX + 6, cy], [BX, cy]], { dash: row.ghost })
      d.box(BX, y, BW, BH, { ghost: row.ghost })
      d.text(BX + 12, y + 11, row.title, { bold: true, dim: row.ghost, maxWidth: 140 })
      if (row.pill) d.pill(BX + BW - 10, y + 9, row.pill, { tone: row.tone, anchor: 'end' })
      d.text(BX + 12, y + 33, row.sub, { size: 11.5, dim: true, maxWidth: BW - 20 })
    })

    const fy = y0 + 3 * STEP + 2
    d.icon('bell', 20, fy + 1, { size: 18 })
    d.text(46, fy + 10, L('You’re notified as for any session of yours.', 'ほかのセッションと同じように通知が届く'), { size: 11.5, dim: true, baseline: 'middle', maxWidth: 296 })
  },
}
