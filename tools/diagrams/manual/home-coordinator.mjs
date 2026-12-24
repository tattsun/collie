// Home › What Home is: you talk to Home; Home reads your projects but
// edits none, starts and instructs sessions, and Collie wakes it when a
// session it watches finishes, waits or fails. A session's approvals skip
// Home and come to you, under Needs you; questions too, unless a rule of
// yours lets Home answer them.
export default {
  width: 360,
  height: 460,
  title: (L) => L('How Home works with your sessions', 'Home とセッションの関係'),
  draw(d, L) {
    const you = d.box(16, 14, 328, 46, { icon: 'user', title: L('You', 'あなた') })

    const home = d.box(16, 100, 204, 62, {
      tone: 'accent',
      icon: 'home',
      align: 'left',
      title: 'Home',
      sub: L('reads all your projects,\nedits none of them', '全プロジェクトを読む\n編集はしない'),
    })
    d.arrow([[90, you.y + you.h], [90, home.y]], { head: 'both', label: L('chat', '会話') })

    const needs = d.box(236, 100, 108, 62, {
      tone: 'amber',
      title: L('Needs you', '要対応'),
      sub: L('approvals,\nquestions', '承認・質問'),
    })
    d.arrow([[needs.cx, needs.y], [needs.cx, you.y + you.h]], { tone: 'amber' })

    // The group's label goes at the bottom: the arrows come in at the top.
    const proj = d.group(16, 240, 328, 136, { tone: 'blue' })
    d.icon('folder', 24, proj.y + proj.h - 25, { tone: 'blue', size: 16 })
    d.text(44, proj.y + proj.h - 24, L('Your projects', 'あなたのプロジェクト'), { size: 11.5, bold: true, tone: 'blue' })
    const files = d.box(28, 252, 74, 90, { title: L('Files', 'ファイル'), sub: L('read-only\nfor Home', 'Home には\n読み取り\n専用') })
    const session = d.box(110, 252, 222, 90, {
      icon: 'branch',
      align: 'left',
      title: L('Session', 'セッション'),
      sub: L('does the editing,\non its own branch', '専用のブランチで\n編集する'),
    })

    const yTop = home.y + home.h
    d.arrow([[48, yTop], [48, files.y]], { dash: true, label: L('reads', '読む') })
    d.arrow([[126, yTop], [126, session.y]], { label: L('starts,\ninstructs', '立てる\n指示する') })
    d.arrow([[200, session.y], [200, yTop]], { tone: 'accent', dash: true, label: L('wakes\nHome', '起こす'), labelDx: 0 })
    d.arrow([[needs.cx, session.y], [needs.cx, needs.y + needs.h]], { tone: 'amber' })

    d.text(180, proj.y + proj.h + 14, L('Collie wakes Home with a Notification from Collie\nwhen a session it watches finishes, waits or fails.\nQuestions your rules cover, Home may answer.', '見守っているセッションが終わる・待つ・失敗すると\nCollie が「Collie からの通知」で Home を起こす\nルールに当たる質問には Home が答えることもある'), { size: 11.5, dim: true, anchor: 'middle', maxWidth: 330 })
  },
}
