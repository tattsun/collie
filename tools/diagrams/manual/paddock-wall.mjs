// Paddocks › What a paddock is: each paddock has a Home of its own, which
// sees only its projects; a wall between the Homes; the paddock's Home goes
// out only through Collie's proxy. You (and your sessions) see everything.
export default {
  width: 360,
  height: 464,
  title: (L) => L('A paddock and its Home', 'パドックとその Home'),
  draw(d, L) {
    const you = d.box(16, 14, 328, 46, { icon: 'user', title: L('You', 'あなた'), sub: L('see every project, as before', '今までどおり全プロジェクトが見える') })

    const left = d.group(10, 84, 160, 236, { label: L('Default paddock', 'デフォルトのパドック') })
    const right = d.group(190, 84, 160, 236, { label: L('Acme paddock', 'A社パドック'), icon: 'lock', tone: 'accent' })
    d.arrow([[left.cx, you.y + you.h], [left.cx, left.y]])
    d.arrow([[right.cx, you.y + you.h], [right.cx, right.y]])

    const homes = [
      [left, 'home', 'Home', L('as you have now', '今までの Home'), ['billing', 'blog'], undefined],
      [right, 'lock', L('Home · Acme', 'Home · A社'), L('its own memory', '専用のメモリ'), ['acme-api', 'acme-web'], 'accent'],
    ]
    for (const [g, icon, title, sub, names, tone] of homes) {
      const h = d.box(g.x + 10, 112, 140, 54, { icon, tone, align: 'left', title, sub })
      names.forEach((n, i) => {
        const y = 206 + i * 40
        d.box(g.x + 10, y, 140, 30, { icon: 'folder', align: 'left', title: n, size: 12 })
      })
      d.arrow([[g.x + 40, h.y + h.h], [g.x + 40, 206]], { dash: true, label: L('reads', '読む') })
    }

    // The wall between them.
    d.line([[180, 92], [180, 312]], { tone: 'red' })
    d.icon('x', 171, 180, { tone: 'red', size: 18 })
    d.text(180, 290, L('wall', '壁'), { size: 11.5, bold: true, tone: 'red', anchor: 'middle', halo: true })

    // Where each Home goes out.
    const net = d.box(20, 344, 140, 70, { icon: 'globe', align: 'left', title: L('The internet', 'インターネット'), sub: L('as before', '今までどおり') })
    const proxy = d.box(200, 344, 140, 70, {
      tone: 'accent',
      align: 'left',
      title: L('Collie’s proxy', 'Collie のプロキシ'),
      sub: L('agents’ services and\nAcme’s hosts only', 'エージェントの\nサービスと\nA社のホストだけ'),
    })
    d.arrow([[left.cx, left.y + left.h], [left.cx, net.y]])
    d.arrow([[right.cx, right.y + right.h], [right.cx, proxy.y]], { tone: 'accent' })

    d.text(180, 430, L('The wall is around Home: no web search, and only the\nGitHub you choose for Acme. Sessions keep their network.', '壁が囲むのは Home。Web 検索はなく、GitHub は A社用に\n選んだ接続だけ。セッションのネットワークはそのまま'), { size: 11.5, dim: true, anchor: 'middle', maxWidth: 340 })
  },
}
