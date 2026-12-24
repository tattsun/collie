// Notifications and your phone › What you are notified about: what about a
// session notifies you, what a notification shows, that it goes only to
// the devices you turned it on on, and what changes when Home started the
// turn.
export default {
  width: 360,
  height: 500,
  title: (L) => L('What notifies you, and where it goes', '何が通知され、どこに届くか'),
  draw(d, L) {
    const top = d.group(16, 14, 328, 138, { label: L('A session you started', '自分が始めたセッション'), icon: 'chat' })
    const w = 98, g = 8, x0 = 25
    d.box(x0, 40, w, 66, { size: 12, tone: 'amber', title: L('Needs your\napproval', '承認待ちです'), sub: L('or a question', '質問への回答\nを待っています') })
    d.box(x0 + w + g, 40, w, 66, { size: 12, tone: 'green', title: L('Finished', '完了しました'), sub: L('its turn\nis done', 'ターンが\n終わった') })
    d.box(x0 + 2 * (w + g), 40, w, 66, { size: 12, tone: 'red', title: L('Stopped with\nan error', 'エラーで\n停止しました'), sub: L('or a usage limit', '使用上限も') })
    d.text(28, 114, L('Also: comments, schedules, AWS sign-ins,\nyour account’s security, Collie updates', 'ほかに: コメント、定期実行、AWS のサインイン、\nアカウントのセキュリティ、Collie の再起動'), { size: 11.5, dim: true, maxWidth: 304 })
    d.arrow([[180, top.y + top.h], [180, 178]])

    const collie = d.box(16, 178, 328, 62, {
      tone: 'accent',
      icon: 'bell',
      align: 'left',
      title: 'Collie',
      sub: L('sends title, project and state only,\nnever what was said or the command', 'タイトル・プロジェクト・状態だけを送る\n会話やコマンドの中身は送らない'),
    })

    // Only the devices where it was turned on get it.
    const dy = 312, dh = 74
    const devices = [
      { icon: 'phone', name: L('Phone', 'スマホ'), on: true },
      { icon: 'laptop', name: L('Laptop', 'ノート PC'), on: true },
      { icon: 'laptop', name: L('Desktop', 'デスクトップ'), on: false },
    ]
    d.text(188, collie.y + collie.h + 6, L('through the browser’s\npush service', 'ブラウザのプッシュ\n通知サービス経由'), { size: 11.5, dim: true })
    devices.forEach((dev, i) => {
      const x = x0 + i * (w + g)
      const b = d.box(x, dy, w, dh, { ghost: !dev.on })
      d.icon(dev.icon, b.cx - 10, dy + 9)
      d.text(b.cx, dy + 33, dev.name, { size: 12.5, bold: true, anchor: 'middle', dim: !dev.on })
      d.pill(b.cx, dy + 50, dev.on ? L('on', 'オン') : L('not turned on', 'オフのまま'), { tone: dev.on ? 'green' : undefined, size: 10.5, h: 17 })
      if (dev.on) d.elbow([180, collie.y + collie.h], [b.cx, dy], { at: 0.62 })
    })
    d.text(180, dy + dh + 10, L('Each device: Turn on on this device', '端末ごとに「この端末で通知をオンにする」'), { size: 11.5, dim: true, anchor: 'middle' })

    d.box(16, 422, 328, 64, {
      tone: 'accent',
      icon: 'home',
      align: 'left',
      title: L('A turn Home started, and watches?', 'Home が始めて見守っているターンなら'),
      sub: L('Home tells you how it ended, in its reply.\nApprovals and questions still notify you.', '結果は通知でなく Home が返信で伝える\n承認と質問はこれまでどおり通知が届く'),
    })
  },
}
