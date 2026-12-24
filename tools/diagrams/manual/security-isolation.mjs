// Security › What agents can reach: an isolated project's container sees
// its project's folder and its own person's worktrees, reaches the
// internet (or the allowlist), and nothing else.
export default {
  width: 360,
  height: 470,
  title: (L) => L('What an agent in a container can reach', 'コンテナのエージェントが届く範囲'),
  draw(d, L) {
    // Outside the server.
    const lan = d.box(12, 14, 184, 58, {
      tone: 'red',
      icon: 'x',
      align: 'left',
      title: L('LAN, tailnet', 'LAN・tailnet'),
      sub: L('this server, Collie’s API,\ncloud metadata', 'このサーバ、Collie の API\nクラウドのメタデータ'),
    })
    const net = d.box(206, 14, 142, 58, {
      tone: 'green',
      icon: 'globe',
      align: 'left',
      title: L('The internet', 'インターネット'),
      sub: L('or only the\nallowlist', 'または\n許可リストだけ'),
    })

    d.group(8, 96, 344, 362, { label: L('The server', 'サーバ'), icon: 'server' })
    d.group(18, 124, 324, 232, { label: L('Project “shop”', 'プロジェクト「shop」'), icon: 'folder', tone: 'blue' })

    d.group(28, 152, 108, 134, { label: L('A member’s', 'メンバーの'), icon: 'box', tone: 'green' })
    d.box(36, 178, 92, 96, { ghost: true, title: L('Their\nagents,\nworktrees', '相手の\nエージェント\nと worktree'), size: 11.5 })
    blocked(d, 141, 226)

    const mine = d.group(146, 152, 186, 134, { label: L('Your container', 'あなたのコンテナ'), icon: 'box', tone: 'green' })
    d.box(158, 178, 162, 40, { title: L('Your agents', 'あなたのエージェント'), sub: L('and terminals', 'とターミナル') })
    d.box(158, 228, 162, 46, { title: L('Your worktrees', 'あなたの worktree'), sub: L('one per session', 'セッションごとに 1 つ') })

    d.box(28, 298, 304, 46, {
      tone: 'blue',
      title: L('The project’s folder', 'プロジェクトのフォルダ'),
      sub: L('in each member’s container', 'メンバー全員のコンテナから見える'),
    })

    // The ways out of the container.
    d.arrow([[300, mine.y], [300, net.y + net.h]], { tone: 'green' })
    d.line([[186, mine.y], [186, lan.y + lan.h]], { tone: 'red', dash: true })
    blocked(d, 186, 110)

    // What the container doesn't have.
    d.text(18, 368, L('Out of its reach:', 'このコンテナから届かないもの:'), { size: 11.5, bold: true, tone: 'red' })
    const items = [
      L('Other\nprojects', 'ほかの\nプロジェクト'),
      L('Collie’s\ndata', 'Collie の\nデータ'),
      L('Your own\n~/.ssh etc.', 'あなた自身の\n~/.ssh など'),
    ]
    items.forEach((t, i) => d.box(18 + i * 110, 388, 104, 56, { tone: 'red', title: t, size: 12.5 }))
  },
}

/** A red ✕ in a small circle: the way is closed. */
function blocked(d, cx, cy) {
  d.raw(`<circle cx="${cx}" cy="${cy}" r="8.5" class="dg-box dg-red"/>`)
  d.icon('x', cx - 6, cy - 6, { tone: 'red', size: 12 })
}
