// Connecting your accounts: what you connect in Account → Agent accounts,
// and what uses each one. All of it is yours: other people's agents use
// their own.
export default {
  width: 360,
  height: 360,
  title: (L) => L('Your accounts and what uses them', 'あなたのアカウントと、それを使うもの'),
  draw(d, L) {
    const LX = 16, LW = 170, RX = 210, RW = 344 - RX, H = 58, STEP = 66, Y0 = 38
    d.text(LX, 14, L('Agent accounts', 'エージェントのアカウント'), { size: 11.5, bold: true, dim: true, maxWidth: LW })
    d.text(RX, 14, L('Used by', '使うもの'), { size: 11.5, bold: true, dim: true })
    const rows = [
      {
        l: [L('Claude account', 'Claude のアカウント'), L('plan, API key, Bedrock…', 'プラン・API キー・Bedrock')],
        r: ['Claude Code', L('your sessions, Home', 'セッションと Home')],
        tone: 'claude',
      },
      {
        l: [L('Codex login', 'Codex のログイン'), L('once for all projects', '全プロジェクトで 1 回')],
        r: ['Codex', L('your sessions, Home', 'セッションと Home')],
        tone: 'codex',
      },
      {
        l: [L('GitHub connection', 'GitHub の接続'), L('repositories you choose', '選んだリポジトリだけ')],
        r: ['git, gh', L('clone, push,\npull requests', 'clone・push・\nプルリクエスト')],
      },
      {
        l: [L('My environment', '自分の環境変数'), 'KEY=VALUE'],
        r: [L('All your agents', '全エージェント'), L('and terminals', 'とターミナル')],
      },
    ]
    rows.forEach((row, i) => {
      const y = Y0 + i * STEP
      d.box(LX, y, LW, H, { title: row.l[0], sub: row.l[1], tone: row.tone, align: 'left', mono: row.l[1] === 'KEY=VALUE' })
      d.arrow([[LX + LW, y + H / 2], [RX, y + H / 2]])
      d.box(RX, y, RW, H, { title: row.r[0], sub: row.r[1], align: 'left' })
    })

    const fy = Y0 + 4 * STEP + 6
    d.icon('user', 18, fy + 6, { size: 18 })
    d.text(44, fy + 15, L('Always your own accounts: usage counts\nagainst your plan or bill, not anyone else’s.', 'どれもあなた自身のアカウント。使った分は\nほかの誰でもなく、あなたのプランや請求に'), {
      size: 11.5,
      dim: true,
      baseline: 'middle',
      maxWidth: 300,
    })
  },
}
