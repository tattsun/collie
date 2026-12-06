// Your first task (the chapter's map) and What Collie is › A session from
// start to finish: one task, from the first message to the archived
// session, with the two times it comes back to you.

// An archive box, drawn like the library's icons (20×20, dg-icon).
const archive = (d, x, y) =>
  d.raw(`<g transform="translate(${x} ${y})" class="dg-icon"><rect x="2" y="3" width="16" height="4.5" rx="1"/><path d="M3.5 7.5v8a1.5 1.5 0 0 0 1.5 1.5h10a1.5 1.5 0 0 0 1.5-1.5v-8M8 11h4"/></g>`)

export default {
  width: 360,
  height: 520,
  title: (L) => L('One task, from start to finish', 'ひとつのタスクの始まりから終わりまで'),
  draw(d, L) {
    const X = 16, W = 216 // the main column
    const RX = 256, RW = 88 // the lane on the right, for the detours
    const H = 62, GAP = 24
    const ax = X + 108 // where the arrows between steps run
    const ys = [0, 1, 2, 3, 4, 5].map((i) => 14 + i * (H + GAP))
    const step = (i, o) => d.box(X, ys[i], W, H, { align: 'left', ...o })

    const start = step(0, {
      icon: 'chat',
      title: L('Start a session', 'セッションを始める'),
      sub: L('pick the project,\nwrite the task', 'プロジェクトを選び、\nタスクを書く'),
    })
    const work = step(1, {
      icon: 'branch',
      title: L('The agent works', 'エージェントが作業'),
      sub: L('in your container, on its\nown branch collie/…', 'あなたのコンテナで、\n専用のブランチ collie/… で'),
    })
    const done = step(2, {
      icon: 'bell',
      title: L('“Finished”', '「完了しました」'),
      sub: L('a notification; the label\nsays Ready', '通知が届き、ラベルは\n待機中になる'),
    })
    // Check the work: the title, then the two tabs as pills.
    const check = d.box(X, ys[3], W, H)
    d.icon('eye', X + 9, ys[3] + 11)
    d.text(X + 34, ys[3] + 11, L('Check the work', '作業を確かめる'), { bold: true, maxWidth: W - 42 })
    const p1 = d.pill(X + 34, ys[3] + 34, L('Changes', '変更'), { anchor: 'start' })
    d.pill(p1.x + p1.w + 8, ys[3] + 34, L('Preview', 'プレビュー'), { anchor: 'start' })
    const land = step(4, {
      icon: 'merge',
      tone: 'blue',
      title: L('Get it into your code', '作業を取り込む'),
      sub: L('ask the agent for a pull\nrequest, or to merge', 'プルリクエストか、マージを\nエージェントに頼む'),
    })
    // The library has no archive icon: the box's text is placed as box() would with one.
    const end = d.box(X, ys[5], W, H)
    archive(d, X + 9, ys[5] + H / 2 - 10)
    const ty = ys[5] + (H - (13 * 1.3 + 3 + 2 * 11.5 * 1.32)) / 2
    d.text(X + 34, ty, L('Archive the session', 'アーカイブする'), { bold: true, lh: 1.3, maxWidth: W - 42 })
    d.text(X + 34, ty + 13 * 1.3 + 3, L('hidden from the list;\nthe branch stays', '一覧から隠れる。\nブランチは残る'), { size: 11.5, dim: true, maxWidth: W - 42 })

    for (const [a, b] of [[start, work], [work, done], [done, check], [check, land], [land, end]]) d.arrow([[ax, a.y + a.h], [ax, b.y]])

    // The agent asks, and waits for you.
    const wait = d.box(RX, ys[1], RW, H, {
      tone: 'amber',
      title: L('Needs you', '要対応'),
      sub: L('Allow or\nDeny', '許可か拒否'),
    })
    d.arrow([[work.x + work.w, ys[1] + 22], [wait.x, ys[1] + 22]], { tone: 'amber' })
    d.arrow([[wait.x, ys[1] + 40], [work.x + work.w, ys[1] + 40]], { tone: 'amber' })

    // Not right yet? Say so, and it goes back to work.
    const lx = RX + RW / 2
    const my = ys[1] + H + GAP / 2
    d.arrow([[check.x + check.w, check.cy], [lx, check.cy], [lx, my], [work.x + work.w - 30, my], [work.x + work.w - 30, work.y + work.h]], {
      dash: true,
      label: L('Ask for\nchanges', '直しを\n頼む'),
      labelAt: 1,
      labelAnchor: 'middle',
    })
  },
}
