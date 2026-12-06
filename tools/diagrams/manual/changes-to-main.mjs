// Reviewing and landing the work › Get the work in: the session's branch
// waits in its worktree; you ask the agent to merge it into main on the
// server, or to push it and open a pull request on GitHub.
import { textWidth } from '../lib.mjs'

export default {
  width: 360,
  height: 520,
  title: (L) => L('Getting a session’s work into main', 'セッションの作業を main に取り込む'),
  draw(d, L) {
    const server = d.group(12, 12, 336, 300, { label: L('The server Collie runs on', 'Collie が動くサーバ'), icon: 'server' })
    const session = d.box(28, 40, 304, 52, {
      icon: 'branch',
      title: L('Session’s branch  collie/…', 'セッションのブランチ  collie/…'),
      sub: L('in its own worktree: not in main yet', '専用の worktree。main にはまだない'),
    })

    const lx = 102, rx = 258
    d.text(180, 104, L('ask the agent,\nor git in the Terminal', 'エージェントに頼むか\nターミナルで git'), { size: 11.5, dim: true, anchor: 'middle' })
    d.arrow([[lx, session.y + session.h], [lx, 140]])
    d.arrow([[rx, session.y + session.h], [rx, 140]])

    const cw = 148
    d.box(28, 140, cw, 62, {
      title: L('Merge', 'マージ'),
      sub: L('“Merge this branch\ninto main.”', '「このブランチを\nmain にマージして」'),
    })
    d.box(184, 140, cw, 62, {
      title: L('Pull request', 'プルリクエスト'),
      sub: L('“Push this branch and\nopen a pull request.”', '「push して\nPR を作って」'),
    })

    d.arrow([[lx, 202], [lx, 234]])
    const main = d.box(28, 234, cw, 62, {
      tone: 'blue',
      title: L('main', 'main'),
      sub: L('in the project’s folder;\nstays on the server', 'プロジェクトのフォルダ\n（サーバに留まる）'),
    })

    // GitHub's label goes between the arrows that come in, not at the left.
    const gh = d.group(12, 336, 336, 120)
    const ghLabel = L('GitHub (the remote)', 'GitHub（リモート）')
    const glx = 186 - (textWidth(ghLabel, 11.5, true) + 20) / 2
    d.icon('globe', glx, 343, { size: 16 })
    d.text(glx + 20, 344, ghLabel, { size: 11.5, bold: true, dim: true })
    const ghMain = d.box(28, 366, 124, 74, { tone: 'blue', title: 'main', sub: 'origin/main' })
    const pr = d.box(208, 366, 124, 74, {
      title: L('Pull request', 'プルリクエスト'),
      sub: L('needs your GitHub\nconnection and an\nhttps:// remote', 'GitHub の接続と\nhttps:// のリモート\nが必要'),
    })
    d.arrow([[rx, 202], [rx, pr.y]], { label: 'push', labelAt: 0, labelPos: 0.62 })
    d.arrow([[pr.x, pr.cy], [ghMain.x + ghMain.w, ghMain.cy]], { label: L('merge', 'マージ'), labelDy: -12 })
    d.arrow([[lx, main.y + main.h], [lx, ghMain.y]], { dash: true, label: L('push main', 'main を push'), labelPos: 0.4 })

    d.text(180, gh.y + gh.h + 14, L('Once main on GitHub has all its commits,\nArchive sessions… counts the session as finished.', 'GitHub の main にコミットがすべて入ると、\nセッションをアーカイブ… で完了と見なされる'), { size: 11.5, dim: true, anchor: 'middle', maxWidth: 330 })
  },
}
