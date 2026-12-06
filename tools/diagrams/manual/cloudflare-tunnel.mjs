// Behind Cloudflare Tunnel and Access: a request goes through Access,
// down the tunnel that cloudflared opened from the server, to Collie,
// which checks Access's token and still wants a passkey.
export default {
  width: 360,
  height: 456,
  title: (L) => L('Collie behind Cloudflare Tunnel and Access', 'Cloudflare Tunnel と Access の後ろの Collie'),
  draw(d, L) {
    const you = d.box(16, 14, 328, 50, {
      icon: 'phone',
      title: L('Your phone or computer', 'スマホや PC'),
      sub: 'collie.example.com',
    })

    const cf = d.group(12, 90, 336, 84, { label: 'Cloudflare', icon: 'cloud' })
    const access = d.box(28, 116, 304, 46)
    step(d, 44, access.y + access.h / 2, 1, [
      ['Cloudflare Access', true],
      [L('Email, then a one-time PIN', 'メールアドレスとワンタイム PIN')],
    ])
    d.arrow([[180, you.y + you.h], [180, cf.y]])

    const server = d.group(12, 234, 336, 210, { label: L('The server', 'サーバ'), icon: 'server' })
    d.pill(332, server.y + 7, L('No open ports', 'ポートは開けない'), { tone: 'green', anchor: 'end' })
    const tunnel = d.box(28, 264, 304, 46, {
      icon: 'terminal',
      title: 'cloudflared',
      sub: L('as a user of its own', '専用のユーザーで動く'),
    })
    // Requests come down the tunnel, which cloudflared opened from inside.
    d.arrow([[120, access.y + access.h], [120, tunnel.y]], { label: L('Tunnel', 'トンネル'), labelAnchor: 'end', labelDx: -10 })
    d.arrow([[200, tunnel.y], [200, cf.y + cf.h]], { dash: true, label: L('cloudflared\nconnects out', 'cloudflared が\nサーバから接続') })

    const collie = d.box(28, 352, 304, 78, { tone: 'accent' })
    d.text(180, 360, 'Collie', { bold: true, anchor: 'middle' })
    d.arrow([[120, tunnel.y + tunnel.h], [120, collie.y]], { label: ':7878', labelAnchor: 'end', labelDx: -10 })
    d.arrow([[220, tunnel.y + tunnel.h], [220, collie.y]], { label: L(':7879 previews', ':7879 プレビュー') })
    step(d, 44, 403, 2, [[L('Checks the Access', 'Access のトークンを')], [L('token every request', 'リクエストごとに確認')]])
    step(d, 200, 403, 3, [[L('Your passkey', 'パスキーで')], [L('signs you in', 'ログイン')]])
  },
}

/** A numbered step: the number, then lines of text beside it. */
function step(d, x, cy, n, lines) {
  d.num(x, cy, n)
  const lh = 15.5
  lines.forEach(([t, bold], i) => {
    const y = cy - (lh * lines.length) / 2 + i * lh
    d.text(x + 16, y + 1, t, { size: bold ? 13 : 11.5, bold, dim: !bold && lines.some((l) => l[1]) })
  })
}
