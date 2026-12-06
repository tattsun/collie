// Amazon Bedrock: signing in to AWS. Collie keeps the sign-in on the
// server; Claude Code in a container asks Collie for short-lived
// credentials of one role, and calls Bedrock with them.
export default {
  width: 360,
  height: 476,
  title: (L) => L('How sessions get AWS credentials for Bedrock', 'セッションが Bedrock 用の AWS 認証情報を得るしくみ'),
  draw(d, L) {
    const aws = d.group(226, 10, 122, 318, { label: 'AWS', icon: 'cloud' })
    const signin = d.box(236, 38, 102, 56, { title: L('Sign-in', 'サインイン'), sub: L('SSO or\naws login', 'SSO か\naws login') })
    const bedrock = d.box(236, 248, 102, 58, { title: 'Amazon\nBedrock' })

    const browser = d.box(12, 38, 196, 44, {
      icon: 'laptop',
      title: L('Your browser', 'ブラウザ'),
      sub: L('Sign in with AWS', 'AWS でサインイン'),
    })
    d.arrow([[browser.x + browser.w, 60], [signin.x, 60]])
    d.num(217, 48, 1)

    d.group(8, 100, 206, 228, { label: L('The server', 'サーバ'), icon: 'server' })
    const collie = d.box(20, 128, 182, 58, {
      tone: 'accent',
      icon: 'key',
      title: 'Collie',
      sub: L('keeps the sign-in', 'サインインを保管'),
    })
    // Collie signs in, renews and gets role credentials from AWS itself.
    d.arrow([[collie.x + collie.w, 157], [287, 157], [287, signin.y + signin.h]], { head: 'both' })
    d.num(244, 157, 2)

    const box = d.group(20, 222, 182, 94, { label: L('Your container', 'あなたのコンテナ'), icon: 'box', tone: 'green' })
    const cc = d.box(32, 252, 158, 50, { tone: 'claude', title: 'Claude Code' })
    d.arrow([[70, box.y], [70, collie.y + collie.h]])
    d.num(70, 204, 3)
    d.arrow([[150, collie.y + collie.h], [150, box.y]])
    d.num(150, 204, 4)
    d.arrow([[cc.x + cc.w, 277], [bedrock.x, 277]])
    d.num(213, 277, 5)

    const steps = [
      L('You sign in on AWS’s page', 'AWS のページでサインイン'),
      L('Collie keeps the sign-in and renews it', 'Collie がサインインを保管し、更新する'),
      L('Claude Code asks Collie through its tool socket', 'Claude Code がツールソケットで Collie に頼む'),
      L('It gets short-lived credentials for one role only', '1 つのロールの短期間の認証情報だけを返す'),
      L('Claude Code calls Bedrock with them', 'Claude Code がそれで Bedrock を呼ぶ'),
    ]
    steps.forEach((s, i) => {
      const y = 350 + i * 26
      d.num(26, y, i + 1)
      d.text(42, y, s, { size: 12, baseline: 'middle', maxWidth: 304 })
    })
  },
}
