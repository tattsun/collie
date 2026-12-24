// Connect GitHub › Personal and work accounts: one app for the server,
// a connection per GitHub account, and each project (and Home) using
// one of them, or none.
export default {
  width: 360,
  height: 404,
  title: (L) => L('Which GitHub account each project uses', 'プロジェクトごとに使う GitHub アカウント'),
  draw(d, L) {
    const app = d.box(16, 14, 328, 48, {
      icon: 'key',
      title: L('Collie’s GitHub App', 'Collie の GitHub App'),
      sub: L('created once, by an admin', '管理者が一度だけ作る'),
    })

    const mine = d.group(12, 104, 336, 92, { label: L('Your connections', 'あなたの接続'), icon: 'user' })
    d.arrow([[180, app.y + app.h], [180, mine.y]], { label: L('each person connects', '各自が接続') })
    const personal = d.box(28, 132, 144, 50, { title: L('Personal', '個人用'), sub: L('your Default', '既定') })
    const work = d.box(188, 132, 144, 50, { title: L('Work', '仕事用'), sub: L('another account', '別のアカウント') })

    // The label goes on the right, out of the arrows' way.
    const boxes = d.group(12, 238, 336, 108, { tone: 'green' })
    d.text(boxes.x + boxes.w - 10, boxes.y + 8, L('Their containers', 'それぞれのコンテナ'), { size: 11.5, bold: true, tone: 'green', anchor: 'end' })
    const cols = [
      { x: 24, icon: 'home', title: 'Home', sub: L('uses the\nDefault', '既定を\n使う'), tone: 'accent', from: personal },
      { x: 104, title: 'blog', sub: L('no choice:\nDefault', '選ばない:\n既定'), from: personal },
      { x: 184, title: 'shop', sub: L('chose\nWork', '仕事用を\n選ぶ'), from: work },
      { x: 264, title: 'notes', sub: L('Don’t use\nGitHub', 'GitHub を\n使わない'), ghost: true },
    ]
    for (const c of cols) {
      const b = d.box(c.x, 266, 72, 66, { title: c.title, sub: c.sub, tone: c.tone, ghost: c.ghost, size: 12.5, subSize: 11 })
      if (c.from) d.arrow([[b.cx, c.from.y + c.from.h], [b.cx, b.y]])
    }

    d.text(180, 360, L('Each container has only the token of its\nconnection, which Collie keeps fresh', 'コンテナにあるのは、その接続のトークンだけ\n（Collie が更新し続ける）'), {
      size: 11.5,
      dim: true,
      anchor: 'middle',
    })
  },
}
