// Project settings › Choose what the agents can reach: an isolated
// project's containers reach the internet (all of it, or only the
// allowlist), and never your LAN, your tailnet, the server itself or a
// cloud's metadata service.
export default {
  width: 360,
  height: 446,
  title: (L) => L('What a project’s agents can reach', 'プロジェクトのエージェントの接続先'),
  draw(d, L) {
    // The internet, as Settings → Network decides.
    const net = d.box(16, 14, 328, 132, {})
    d.icon('globe', 28, 25, { tone: 'green' })
    d.text(56, 27, L('The internet', 'インターネット'), { bold: true })
    d.text(28, 52, L('Settings → Network:', '設定 → ネットワーク:'), { size: 11.5, dim: true })
    const DX = 142
    d.pill(28, 72, L('Internet', 'インターネット'), { anchor: 'start' })
    d.text(DX, 82, L('any host', 'どのホストにも'), { size: 11.5, baseline: 'middle', maxWidth: 336 - DX })
    d.pill(28, 102, L('Allowlist only', '許可リストのみ'), { anchor: 'start' })
    d.text(DX, 112, L('the listed hosts, plus the\nagents’ own services', 'リストのホストと\nエージェント自身のサービス'), { size: 11.5, baseline: 'middle', maxWidth: 336 - DX })

    // The project's containers.
    const box = d.box(56, 196, 248, 52, {
      tone: 'green',
      icon: 'box',
      title: L('The project’s containers', 'プロジェクトのコンテナ'),
      sub: L('agents and terminals', 'エージェントとターミナル'),
    })
    d.arrow([[180, box.y], [180, net.y + net.h]], { tone: 'green' })
    d.icon('check', 190, 162, { tone: 'green', size: 18 })
    d.arrow([[180, box.y + box.h], [180, 296]], { tone: 'red', dash: true })
    d.icon('x', 190, 263, { tone: 'red', size: 18 })

    // What they never reach.
    d.group(16, 296, 328, 136, { label: L('Not reachable', '接続できない'), tone: 'red', icon: 'lock' })
    const blocked = [
      [L('Your LAN', 'LAN'), L('home or office', '自宅や会社')],
      [L('Your tailnet', 'tailnet'), 'Tailscale'],
      [L('The server itself', 'サーバ自身')],
      [L('Cloud metadata', 'クラウドの\nメタデータサービス')],
    ]
    blocked.forEach(([title, sub], i) => {
      const x = 28 + (i % 2) * 156
      const y = 324 + Math.floor(i / 2) * 52
      d.box(x, y, 148, 46, { title, sub, tone: 'red' })
    })
  },
}
