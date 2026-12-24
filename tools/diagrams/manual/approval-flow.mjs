// Approvals › Why agents ask first: the agent reaches a step its
// permission mode says to ask about, stops and waits; Collie shows the
// request, lists the session under Needs you and notifies you; you allow,
// deny or decline with instructions, and the agent carries on.
export default {
  width: 360,
  height: 520,
  title: (L) => L('How a session waits for your approval', 'セッションが承認を待つ流れ'),
  draw(d, L) {
    const agent = d.box(16, 14, 328, 48, {
      icon: 'terminal',
      title: L('The agent works on its own', 'エージェントが自分で作業する'),
      sub: L('reads, searches, runs the tests', '読む・検索する・テストを実行する'),
    })
    d.arrow([[100, agent.y + agent.h], [100, 106]], {
      tone: 'amber',
      label: L('a step its permission\nmode says to ask about', '権限モードで\n確認が必要な手順'),
    })

    const wait = d.box(16, 106, 328, 48, {
      tone: 'amber',
      icon: 'clock',
      title: L('It stops and waits for you', '止まって、あなたを待つ'),
      sub: L('even for hours: it holds its place', '何時間でも、その場で待つ'),
    })
    d.arrow([[180, wait.y + wait.h], [180, 184]])

    const collie = d.group(16, 184, 328, 100, { label: 'Collie', icon: 'spark', tone: 'accent' })
    const cw = 98, cg = 8, cx0 = 25
    d.box(cx0, 210, cw, 60, { title: L('Session', 'セッション'), sub: L('a Permission\nneeded card', '許可が必要です\nのカード') })
    d.box(cx0 + cw + cg, 210, cw, 60, { tone: 'amber', title: L('Needs you', '要対応'), sub: L('top of the\nsession list', 'セッション一覧\nのいちばん上') })
    d.box(cx0 + 2 * (cw + cg), 210, cw, 60, { title: L('Notification', '通知'), sub: L('to your phone,\nif turned on', 'オンにした\nスマホなどに') })
    d.arrow([[180, collie.y + collie.h], [180, 314]])

    const you = d.group(16, 314, 328, 124, { label: L('You answer, from any device', 'あなたが答える（どの端末からでも）'), icon: 'user' })
    const bw = 98, by = 338, bh = 88
    const allow = d.box(cx0, by, bw, bh, { tone: 'green', title: L('Allow', '許可'), sub: L('it does\nthis step', 'その手順を\n実行する') })
    const deny = d.box(cx0 + bw + cg, by, bw, bh, { tone: 'red', title: L('Deny', '拒否'), sub: L('it skips it,\nlooks for\nanother way', '実行せず、\nほかの方法を\n探す') })
    const reply = d.box(cx0 + 2 * (bw + cg), by, bw, bh, {
      title: L('Decline with\ninstructions', '指示を添えて\n断る'),
      sub: L('it changes\ncourse', '指示に沿って\n進め方を変える'),
    })

    const end = d.box(16, 466, 328, 40, { title: L('The agent carries on', 'エージェントが作業を続ける') })
    for (const b of [allow, deny, reply]) d.arrow([[b.cx, you.y + you.h], [b.cx, end.y]])
  },
}
