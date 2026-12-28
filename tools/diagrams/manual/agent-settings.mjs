// Making the agents yours › Where an agent's settings come from: the
// layers Collie puts together each time an agent starts, in order, a later
// one winning when they set the same thing.
export default {
  width: 360,
  height: 380,
  title: (L) => L('Where an agent’s settings come from', 'エージェントの設定はどこから来るか'),
  draw(d, L) {
    d.text(16, 14, L('Put together each time an agent starts.\nWhen two set the same thing, the later one wins.', 'エージェントが起動するたびに上から順に重ねる。\n同じものを設定していたら、あとのものが勝つ。'), {
      size: 11.5,
      dim: true,
      maxWidth: 328,
    })
    const X = 44, W = 344 - X
    const layers = [
      { name: L('The whole server', 'サーバー全体'), who: L('admins', '管理者'), what: L('skills & MCP, plugins, environment', 'skill と MCP・プラグイン・環境変数') },
      { name: L('Group', 'グループ'), who: L('the group’s owners', 'グループのオーナー'), what: L('plugins', 'プラグイン') },
      {
        name: L('You', 'あなた'),
        what: L('defaults, instructions for all sessions,\nskills & MCP, plugins, My environment', '既定値・全セッションへの指示・\nskill と MCP・プラグイン・自分の環境変数'),
      },
      { name: L('Project', 'プロジェクト'), who: L('the project’s owners', 'プロジェクトのオーナー'), what: L('plugins, project secrets', 'プラグイン・プロジェクトのシークレット') },
      { name: L('Repository', 'リポジトリ'), who: L('whoever commits', 'コミットした人'), what: 'CLAUDE.md, AGENTS.md, .claude/, .mcp.json', mono: true },
    ]
    let y = 52
    layers.forEach((l, i) => {
      const lines = l.what.split('\n').length
      const h = 30 + lines * 15
      d.box(X, y, W, h, { rx: 8 })
      d.num(X + 16, y + 17, i + 1)
      const n = d.text(X + 32, y + 9, l.name, { bold: true })
      if (l.who) d.text(X + 32 + n.w + 8, y + 10, l.who, { size: 11.5, dim: true, maxWidth: W - 48 - n.w })
      d.text(X + 32, y + 28, l.what, { size: 11.5, dim: true, cls: l.mono ? 'dg-mono' : '', maxWidth: W - 40 })
      y += h + 6
    })
    // In order, down to the agent.
    d.box(X, y + 2, W, 42, {
      tone: 'green',
      icon: 'box',
      title: L('Your agent in its container', 'コンテナの中のエージェント'),
    })
    d.arrow([[24, 56], [24, y + 23], [X, y + 23]], { corner: 10 })
  },
}
