// What Collie is › Worktrees, and Sessions › Advanced settings: in a git
// project, each session works in a folder and on a branch of its own, and
// its work reaches the project's folder or GitHub only by a merge or a
// pull request.
export default {
  width: 360,
  height: 306,
  title: (L) => L('A worktree for each session', 'セッションごとの worktree'),
  draw(d, L) {
    d.text(180, 14, L('In a git project, each session works in\na folder and on a branch of its own:', 'git のプロジェクトでは、セッションごとに\n専用のフォルダとブランチで作業する:'), {
      size: 11.5,
      dim: true,
      anchor: 'middle',
      maxWidth: 328,
    })

    const cards = [1, 2, 3].map((i) => {
      const x = 16 + (i - 1) * 112
      const y = 58
      const b = d.box(x, y, 104, 76)
      d.text(b.cx, y + 10, L(`Session ${i}`, `セッション ${i}`), { bold: true, anchor: 'middle', maxWidth: 88 })
      d.icon('folder', x + 12, y + 33, { size: 14 })
      d.text(x + 31, y + 33, 'worktree', { size: 11.5, dim: true })
      d.icon('branch', x + 12, y + 53, { size: 14 })
      d.text(x + 31, y + 54, 'collie/…', { size: 11.5, dim: true, cls: 'dg-mono' })
      return b
    })

    const by = 212
    const folder = d.box(16, by, 192, 52, { tone: 'blue', title: L('The project’s folder', 'プロジェクトのフォルダ'), sub: L('main branch', 'main ブランチ') })
    const gh = d.box(224, by, 120, 52, { tone: 'blue', title: 'GitHub', sub: L('the remote', 'リモート') })

    const [s1, s2, s3] = cards
    d.arrow([[s1.cx, s1.y + s1.h], [s1.cx, folder.y]], { tone: 'blue', label: L('merge', 'マージ') })
    d.arrow([[s3.cx, s3.y + s3.h], [s3.cx, gh.y]], { tone: 'blue', label: L('pull request', 'プルリクエスト'), labelAnchor: 'end', labelDx: -8, labelPos: 0.62 })
    d.text(s2.cx, s2.y + s2.h + 10, L('still working', 'まだ作業中'), { size: 11.5, dim: true, anchor: 'middle' })

    d.text(180, by + 52 + 12, L('Neither changes until you merge or open a pull request.', 'マージかプルリクエストまで、どちらも変わらない。'), {
      size: 11.5,
      dim: true,
      anchor: 'middle',
      maxWidth: 328,
    })
  },
}
