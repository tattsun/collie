// Schedules › Have Home tell you how the runs went: what goes to the
// conversation with Home, and what comes to your devices directly.
export default {
  width: 360,
  height: 342,
  title: (L) => L('How you hear about the runs', '実行の結果があなたに届くまで'),
  draw(d, L) {
    d.text(16, 16, L('A run of the schedule …', '定期実行の 1 回が…'), { size: 11.5, bold: true, dim: true })
    const BW = 146
    const done = d.box(16, 40, BW, 50, { tone: 'green', title: L('finished', '終わった') })
    const g = d.group(16, 116, BW, 158, { tone: 'amber' })
    d.box(26, 126, BW - 20, 64, { title: L('needs you', '対応待ち'), sub: L('an approval,\na question', '承認・質問') })
    d.box(26, 200, BW - 20, 64, { title: L('went wrong', '失敗'), sub: L('failed,\nor couldn’t start', '始められないときも') })

    const RX = 216, RW = 128, HX = RX + RW / 2
    const home = d.box(RX, 40, RW, 84, { tone: 'accent', icon: 'home', align: 'left', title: 'Home', sub: L('in the\nconversation\nyou chose', '選んだ会話に\n知らせる') })
    const you = d.box(RX, 206, RW, 64, { icon: 'phone', align: 'left', title: L('Your devices', 'あなたの\n端末'), sub: L('notifications', '通知') })

    d.arrow([[done.x + done.w, 65], [RX, 65]])
    d.arrow([[g.x + g.w, 155], [189, 155], [189, 100], [RX, 100]])
    d.arrow([[g.x + g.w, 238], [RX, 238]], { tone: 'amber' })
    d.arrow([[HX, home.y + home.h], [HX, you.y]], { label: L('Home’s\nreply', 'Home の\n返事') })

    d.text(180, 288, L('What needs you or went wrong reaches you\ndirectly, too: it doesn’t wait for Home.', '対応待ちや失敗は、Home を待たずに\nあなたにも直接届く'), { size: 11.5, dim: true, anchor: 'middle', maxWidth: 330 })
  },
}
