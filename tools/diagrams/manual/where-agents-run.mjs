// Projects › Where the agents run: a container for each project and
// person, what it sees, a group project's members each in their own, and
// host-run projects as the exception.
export default {
  width: 360,
  height: 402,
  title: (L) => L('Where the agents run', 'エージェントが動く場所'),
  draw(d, L) {
    d.group(10, 12, 340, 380, { label: L('The server Collie runs on', 'Collie が動くサーバ'), icon: 'server' })

    // A personal project: your container, and what it can reach.
    d.group(22, 40, 316, 132, { label: L('Personal project “blog”', '個人のプロジェクト「blog」'), icon: 'folder', tone: 'blue' })
    d.group(34, 66, 292, 94, { label: L('Your container', 'あなたのコンテナ'), icon: 'box', tone: 'green' })
    d.box(46, 92, 268, 28, { title: L('Your agents and terminals', 'あなたのエージェントとターミナル'), size: 12 })
    d.icon('check', 48, 126, { tone: 'green', size: 14 })
    d.text(68, 126, L('this project’s folder, your worktrees', 'このプロジェクトのフォルダ、自分の worktree'), { size: 11.5, maxWidth: 250 })
    d.icon('x', 48, 143, { tone: 'red', size: 14 })
    d.text(68, 143, L('other projects, the server, your LAN', 'ほかのプロジェクト、サーバ自身、LAN'), { size: 11.5, dim: true, maxWidth: 250 })

    // A group project: each member in a container of their own.
    d.group(22, 186, 316, 120, { label: L('Group project “shop”', 'グループのプロジェクト「shop」'), icon: 'folder', tone: 'blue' })
    for (const [x, who, text] of [
      [34, L('Your container', 'あなたのコンテナ'), L('your accounts', '自分のアカウント')],
      [186, L('Ken’s container', 'Ken のコンテナ'), L('Ken’s accounts', 'Ken のアカウント')],
    ]) {
      d.group(x, 212, 140, 62, { label: who, icon: 'box', tone: 'green' })
      d.icon('key', x + 12, 242, { size: 14 })
      d.text(x + 32, 242, text, { size: 11.5, dim: true, maxWidth: 100 })
    }
    d.text(180, 284, L('each member in a container of their own', 'メンバーごとに専用のコンテナ'), { size: 11.5, dim: true, anchor: 'middle', maxWidth: 300 })

    // The exception: no container.
    d.box(22, 318, 316, 60, {
      tone: 'red',
      ghost: true,
      title: L('Host-run project (admins only)', 'ホスト実行のプロジェクト（管理者のみ）'),
      sub: L('no container: agents reach all\nthat Collie’s own user can', 'コンテナなし。エージェントは Collie 自身の\nユーザーが届くものすべてに届く'),
    })
  },
}
