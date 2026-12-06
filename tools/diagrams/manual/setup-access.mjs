// Setup › Choose a way: the five ways people reach Collie, what sits in
// front of it on the server, and which ports each one opens.
export default {
  width: 360,
  height: 476,
  title: (L) => L('The ways to reach Collie', 'Collie に届く道'),
  draw(d, L) {
    const top = 40
    const pitch = 78
    const rows = [
      {
        way: 'Tailscale',
        who: L('Tailnet devices\n(Funnel: anywhere)', 'tailnet の端末\nFunnel ならどこでも'),
        port: L('No open ports', 'ポートは開けない'),
        portTone: 'green',
        front: { title: 'Tailscale', sub: 'HTTPS' },
      },
      {
        way: L('Your own domain', '独自ドメイン'),
        who: L('From anywhere', 'どこからでも'),
        port: L('Ports 80, 443', '80・443 番を開ける'),
        via: 'HTTPS',
      },
      {
        way: 'Cloudflare Tunnel',
        who: L('Anywhere, through\nCloudflare Access', 'どこからでも\n手前に Access'),
        port: L('No open ports', 'ポートは開けない'),
        portTone: 'green',
        front: { title: 'cloudflared', sub: L('tunnel', 'トンネル') },
      },
      {
        way: L('Reverse proxy', 'リバースプロキシ'),
        who: L('Whatever address\nyour proxy serves', 'プロキシが公開する\nアドレスから'),
        port: L('Proxy ports', 'プロキシのポート'),
        front: { title: L('Your proxy', 'プロキシ'), sub: 'HTTPS' },
      },
      {
        way: L('Just trying it', '試すだけ'),
        who: L('A network\nyou trust', '信頼できる\nネットワーク'),
        port: L('Port 7878', '7878 番'),
        portTone: 'red',
        via: L('plain HTTP', 'HTTP のまま'),
        viaTone: 'red',
      },
    ]

    const ax = 12, aw = 132
    const gx = 153
    const bx = 163, bw = 96
    const cx = 282, cw = 52
    const bottom = top + rows.length * pitch - 14

    d.group(gx, 10, 346 - gx, bottom - 10 + 12, { label: L('The server', 'サーバ'), icon: 'server' })
    d.box(cx, top, cw, bottom - top, { tone: 'accent', title: 'Collie' })

    rows.forEach((row, i) => {
      const y = top + i * pitch
      const a = d.box(ax, y, aw, 64, { title: row.way, sub: row.who, align: 'left' })
      const ay = y + 42
      d.pill(bx + bw / 2, y, row.port, { tone: row.portTone })
      if (row.front) {
        const b = d.box(bx, y + 26, bw, 38, { title: row.front.title, sub: row.front.sub, size: 12.5, subSize: 11 })
        d.arrow([[a.x + a.w, ay], [b.x, ay]])
        d.arrow([[b.x + b.w, ay], [cx, ay]])
      } else {
        d.arrow([[a.x + a.w, ay], [cx, ay]], { tone: row.viaTone })
        d.text(bx + bw / 2, ay - 15, row.via, { size: 11.5, anchor: 'middle', tone: row.viaTone, dim: !row.viaTone })
      }
    })

    d.text(180, bottom + 22, L('Passkeys work only at the address they were\nmade on: choose before the first one.', 'パスキーは作ったアドレスでしか使えません。\n最初のパスキーを作る前に決めてください。'), {
      size: 11.5,
      dim: true,
      anchor: 'middle',
    })
  },
}
