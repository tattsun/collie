// How it works › Clean check: only the session's commits go into a new
// container, without what the agent installed or any secrets, and run
// the project's check command there.
export default {
  width: 360,
  height: 472,
  title: (L) => L('A clean check', 'クリーンチェック'),
  draw(d, L) {
    d.group(12, 12, 336, 166, { label: L('The session’s own container', 'セッションのコンテナ'), icon: 'box', tone: 'green' })
    const rows = [
      [L('Its commits', 'コミット済みの作業'), 'check', 'blue'],
      [L('Uncommitted changes', 'コミットしていない変更'), 'x', 'red'],
      [L('What the agent installed', 'エージェントが入れたもの'), 'x', 'red'],
      [L('Secrets, accounts, tokens', 'シークレット・認証情報'), 'x', 'red'],
    ]
    let commits
    rows.forEach(([t, icon, tone], i) => {
      const y = 40 + i * 34
      const b = d.box(26, y, 240, 28, { tone: i ? undefined : tone, rx: 7 })
      d.icon(icon, 34, y + 6, { tone, size: 16 })
      d.text(58, y + 14, t, { size: 12.5, bold: !i, baseline: 'middle', maxWidth: 200 })
      if (!i) commits = b
    })

    const check = d.group(12, 210, 336, 172, { label: L('Clean check: a new container', 'クリーンチェック: 新しいコンテナ'), icon: 'box', tone: 'green' })
    d.arrow([[commits.x + commits.w, commits.cy], [314, commits.cy], [314, check.y]], { tone: 'blue' })
    d.text(306, 186, L('a fresh clone', '新しく clone'), { size: 11.5, tone: 'blue', anchor: 'end', halo: true })

    d.box(26, 238, 308, 50, {
      title: L('Your check command', 'チェックコマンド'),
      sub: 'npm ci && npm test',
      mono: true,
    })
    const facts = [
      [L('The project’s image and limits', 'プロジェクトのイメージと上限'), 'box'],
      [L('Can’t write to the project', 'プロジェクトには書き込めない'), 'lock'],
      [L('Network as the project’s; none on an allowlist', 'ネットワークは設定どおり、許可リストならなし'), 'globe'],
    ]
    facts.forEach(([t, icon], i) => {
      const y = 304 + i * 24
      d.icon(icon, 28, y - 1, { size: 16 })
      d.text(52, y, t, { size: 11.5, dim: true, maxWidth: 286 })
    })

    d.arrow([[180, check.y + check.h], [180, 406]])
    d.box(26, 406, 308, 52, {
      icon: 'eye',
      title: L('Result and log', '結果とログ'),
      sub: L('for everyone who can see the session', 'セッションを見られる人なら誰でも見られる'),
    })
  },
}
