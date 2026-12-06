// Issues and epics › Work across projects: epics. An epic groups one
// issue per project; each issue's session works in its own project and
// can't read the other's code, so the epic's contract and notes carry
// what the projects must agree on.
export default {
  width: 360,
  height: 408,
  title: (L) => L('An epic across two projects', '2 つのプロジェクトにまたがる Epic'),
  draw(d, L) {
    const epic = d.group(12, 12, 336, 112, { label: L('Epic “Passkey sign-in”', 'Epic「パスキーでサインイン」'), icon: 'doc' })
    const parts = [
      [L('Contract', '契約'), L('what both projects agree on', '両方で合わせること')],
      [L('Notes', '引き継ぎメモ'), L('left for the other project', 'ほかのプロジェクトへの申し送り')],
    ]
    parts.forEach(([name, what], i) => {
      const y = 40 + i * 40
      d.box(24, y, 312, 34, { rx: 8 })
      d.text(36, y + 17, name, { bold: true, baseline: 'middle' })
      d.text(132, y + 17, what, { size: 11.5, dim: true, baseline: 'middle', maxWidth: 196 })
    })

    // Agents of both issues read the contract and the notes, and add notes.
    const PY = 188
    for (const x of [90, 270]) d.arrow([[x, epic.y + epic.h], [x, PY]], { head: 'both' })
    d.text(180, (epic.y + epic.h + PY) / 2, L('agents read them,\nadd notes', 'エージェントが読み\nメモを残す'), { size: 11.5, dim: true, anchor: 'middle', baseline: 'middle', maxWidth: 140 })

    const cols = [
      { x: 12, name: 'api-server', key: 'API-41', what: L('register API', '登録の API') },
      { x: 192, name: 'web-client', key: 'WEB-7', what: L('sign-in screen\nwaits for API-41', 'サインイン画面\nAPI-41 を待つ') },
    ]
    const cards = []
    for (const c of cols) {
      d.group(c.x, PY, 156, 174, { label: c.name, icon: 'folder', tone: 'blue' })
      cards.push(d.box(c.x + 12, PY + 28, 132, 58, { title: c.key, sub: c.what, align: 'left' }))
      d.arrow([[c.x + 78, PY + 86], [c.x + 78, PY + 110]])
      d.box(c.x + 12, PY + 110, 132, 52, { title: L('Its session', 'セッション'), sub: L('own branch', '専用のブランチ') })
    }
    // The client waits for the server.
    d.arrow([[cards[0].x + cards[0].w, PY + 57], [cards[1].x, PY + 57]])

    // The sessions can't read each other's projects.
    const ny = PY + 174 + 23
    d.icon('x', 22, ny - 8, { tone: 'red', size: 16 })
    d.text(44, ny, L('A session can’t read the other project’s code.', 'セッションは相手のプロジェクトのコードを読めない'), { size: 11.5, dim: true, baseline: 'middle', maxWidth: 300 })
  },
}
