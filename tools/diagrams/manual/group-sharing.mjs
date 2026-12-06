// Working as a team › Who sees what: in a group project each member's
// sessions run in their own container on their own accounts; a shared
// session can be read by the members but only its starter drives it;
// "Continue as my own session" carries the work on in your own session.
export default {
  width: 360,
  height: 398,
  title: (L) => L('A shared session in a group project', 'グループのプロジェクトの共有セッション'),
  draw(d, L) {
    d.group(12, 12, 336, 374, { label: L('Group project “shop”', 'グループのプロジェクト「shop」'), icon: 'folder', tone: 'blue' })

    // Ken's container and his shared session.
    d.group(24, 40, 312, 156, { label: L('Ken’s container', 'Ken さんのコンテナ'), icon: 'box', tone: 'green' })
    const ken = d.box(36, 66, 288, 118, {})
    d.icon('chat', 46, 76)
    d.text(74, 78, L('Ken’s session', 'Ken さんのセッション'), { bold: true, maxWidth: 160 })
    d.pill(314, 76, L('Shared', '共有'), { anchor: 'end' })
    d.text(74, 98, L('runs on Ken’s Claude, GitHub, env', 'Ken さんの Claude・GitHub・環境変数で動く'), { size: 11.5, dim: true, maxWidth: 240 })
    d.raw('<path d="M46 122H314" class="dg-line" style="stroke:var(--dg-line);stroke-width:1"/>')
    d.icon('eye', 47, 132, { tone: 'green', size: 18 })
    d.text(74, 133, L('Members: read, comment', 'メンバー: 読む・コメントする'), { maxWidth: 240 })
    d.icon('lock', 47, 156, { tone: 'red', size: 18 })
    d.text(74, 157, L('Only Ken: instruct, approve', 'Ken さんだけ: 指示・承認'), { maxWidth: 240 })

    // Carry it on in your own session.
    d.text(280, 210, L('Continue as my own session', '自分のセッションとして続ける'), { bold: true, anchor: 'end', maxWidth: 236 })
    d.text(280, 229, L('starts a session of yours from it', 'それをもとに自分のセッションを始める'), { size: 11.5, dim: true, anchor: 'end', maxWidth: 236 })

    d.group(24, 258, 312, 116, { label: L('Your container', 'あなたのコンテナ'), icon: 'box', tone: 'green' })
    const yours = d.box(36, 284, 288, 78, {})
    d.arrow([[292, ken.y + ken.h], [292, yours.y]])
    d.icon('chat', 46, 294)
    d.text(74, 296, L('Your session', 'あなたのセッション'), { bold: true, maxWidth: 240 })
    d.text(
      74,
      316,
      L('new branch from Ken’s branch\non your Claude, GitHub, env\nKen’s conversation only as reference', 'Ken さんのブランチから新しいブランチ\nあなたの Claude・GitHub・環境変数で動く\nKen さんの会話は参考資料として渡る'),
      { size: 11.5, dim: true, maxWidth: 240, lh: 1.3 },
    )
  },
}
