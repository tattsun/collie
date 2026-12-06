// How it works › Isolation: when a project's container runs, stops and
// starts again, and when changed settings reach it.
export default {
  width: 360,
  height: 418,
  title: (L) => L('When a project’s container runs and stops', 'プロジェクトのコンテナが動くとき・止まるとき'),
  draw(d, L) {
    const x = 16, w = 248
    const busy = d.box(x, 14, w, 76, {
      tone: 'green',
      icon: 'box',
      align: 'left',
      title: L('In use', '使用中'),
      sub: L('agents at work, waiting for you\nor with background work;\nterminals, previews', 'エージェントが作業中・対応待ち・\nバックグラウンドの作業あり、\nターミナル、プレビュー'),
    })
    const idle = d.box(x, 150, w, 46, {
      icon: 'clock',
      align: 'left',
      title: L('Nothing in use', '使っているものがない'),
      sub: L('agents idle', 'エージェントは待機中'),
    })
    const stopped = d.box(x, 258, w, 62, {
      ghost: true,
      icon: 'x',
      align: 'left',
      title: L('Stopped', '停止'),
      sub: L('its dev servers too;\nconversations are kept', '開発サーバも止まる\n会話は残る'),
    })

    d.arrow([[96, busy.y + busy.h], [96, idle.y]], { label: L('all done', '作業が終わる') })
    d.arrow([[96, idle.y + idle.h], [96, stopped.y]], { label: L('after 30 min', '30 分後') })

    // Back to work: a message (or a terminal) starts it again.
    const cx = 312
    d.arrow([[stopped.x + stopped.w, stopped.cy], [cx, stopped.cy], [cx, busy.cy], [busy.x + busy.w, busy.cy]])
    d.line([[idle.x + idle.w, idle.cy], [cx, idle.cy]])
    d.text(cx - 8, 116, L('your next\nmessage', '次の\nメッセージ'), { size: 11.5, dim: true, anchor: 'end', baseline: 'middle', halo: true })
    d.text(cx - 8, 227, L('the agent\nresumes the\nconversation', 'エージェント\nが会話を\n再開'), { size: 11.5, dim: true, anchor: 'end', baseline: 'middle', halo: true })

    const notes = [
      ['gear', L('New limits or image: Collie restarts it\nonce nothing is in use', '上限やイメージの変更: 使っているものが\nなくなったら Collie が再起動して反映')],
      ['clock', L('An agent idle for 30 min stops too;\nyour next message resumes it', '30 分待機したエージェントも止まり、\n次のメッセージで再開')],
    ]
    notes.forEach(([icon, t], i) => {
      const y = 338 + i * 38
      d.icon(icon, 18, y + 2, { size: 16 })
      d.text(42, y, t, { size: 11.5, dim: true, maxWidth: 304 })
    })
  },
}
