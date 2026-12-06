// What is Collie › The big picture: your devices, the server, Home,
// projects, containers and sessions, and your own agent accounts.
export default {
  width: 360,
  height: 540,
  title: (L) => L('Collie at a glance', 'Collie の全体像'),
  draw(d, L) {
    const you = d.box(16, 14, 328, 52, {
      icon: 'phone',
      title: L('Your phone or computer', 'スマホや PC'),
      sub: L('Collie in a web browser', 'Web ブラウザで Collie を開く'),
    })
    d.arrow([[130, you.y + you.h], [130, 126]], { label: L('Instructions, answers', '指示・承認の答え'), labelAnchor: 'end', labelDx: -8 })
    d.arrow([[230, 126], [230, you.y + you.h]], { label: L('Progress, alerts', '進み具合・通知'), labelDx: 0 })

    const server = d.group(12, 126, 336, 348, { label: L('The server Collie runs on', 'Collie が動くサーバ'), icon: 'server' })
    d.box(28, 156, 304, 46, {
      tone: 'accent',
      icon: 'home',
      title: 'Home',
      sub: L('An agent that sees all your projects', '全プロジェクトを見渡す相談役'),
    })

    d.group(28, 218, 304, 160, { label: L('Project “shop”: a folder', 'プロジェクト「shop」: フォルダ'), icon: 'folder', tone: 'blue' })
    d.group(40, 246, 280, 120, { label: L('Your container: a closed box', 'あなたのコンテナ: 閉じた箱'), icon: 'box', tone: 'green' })
    for (const [i, x] of [[1, 52], [2, 186]]) {
      d.box(x, 276, 122, 76, {
        title: L(`Session ${i}`, `セッション ${i}`),
        sub: L('own branch\n', '専用のブランチ\n') + 'collie/…',
      })
    }

    d.group(28, 392, 304, 70, { label: L('Project “blog”', 'プロジェクト「blog」'), icon: 'folder', tone: 'blue' })
    d.box(40, 420, 280, 30, { tone: 'green', title: L('Your container › Session 3', 'あなたのコンテナ › セッション 3'), size: 12 })

    d.text(180, server.y + server.h + 14, L('Agents run on your own accounts', 'エージェントはあなた自身のアカウントで動く'), { size: 11.5, dim: true, anchor: 'middle' })
    d.pill(126, 508, 'Claude (Anthropic)', { tone: 'claude' })
    d.pill(250, 508, 'Codex (OpenAI)', { tone: 'codex' })
  },
}
