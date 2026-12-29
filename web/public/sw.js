// Minimal service worker: shows notifications (the page's own, and Web Push
// ones while Collie is closed) and focuses the app when one is tapped.
// It deliberately does not cache anything, so the UI is never stale.
self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()))

// What a push says, by its status. This file is not bundled, so the texts
// can't come from src/locales: keep them in line with the page's.
const TEXTS = {
  en: {
    approval: 'Needs your approval',
    question: 'Has a question for you',
    done: 'Finished',
    error: 'Stopped with an error',
    'aws-signin': 'AWS sign-in ended. Agents can’t use Bedrock and scheduled runs are skipped until you sign in again under Settings → Agent accounts.',
    'aws-signin-soon': 'AWS sign-in may end within the hour. Sign in again under Settings → Agent accounts to keep agents and scheduled runs going.',
    test: 'Test notification: this device gets notifications from Collie.',
    limit: 'Hit your plan’s usage limit',
    'limit-continues': 'Hit your plan’s usage limit · continues automatically around {time}',
    'recovery-approval': 'A passkey recovery link is waiting for your approval.',
    'recovery-link': 'An admin made a link that adds a passkey to your account.',
    'recovery-used': 'A passkey was added to your account with a recovery link.',
    firewall: 'The firewall that keeps agents off your network needs attention.',
    bedtime: '{n} sessions need you',
    'bedtime-1': '1 session needs you',
  },
  ja: {
    approval: '承認待ちです',
    question: '質問への回答を待っています',
    done: '完了しました',
    error: 'エラーで停止しました',
    'aws-signin': 'AWS のサインインが切れました。設定 → エージェントのアカウント でサインインし直すまで、エージェントは Bedrock を使えず、スケジュール実行はスキップされます。',
    'aws-signin-soon': 'AWS のサインインが 1 時間以内に切れる見込みです。エージェントとスケジュール実行を止めないよう、設定 → エージェントのアカウント でサインインし直してください。',
    test: 'テスト通知です。この端末で Collie の通知を受け取れます。',
    limit: 'プランの使用上限に達しました',
    'limit-continues': 'プランの使用上限に達しました · {time} ごろに自動で続けます',
    'recovery-approval': 'パスキー復旧リンクがあなたの承認を待っています。',
    'recovery-link': '管理者が、あなたのアカウントにパスキーを追加するリンクを作りました。',
    'recovery-used': '復旧リンクで、あなたのアカウントにパスキーが追加されました。',
    firewall: 'エージェントをネットワークから隔てるファイアウォールを確認してください。',
    bedtime: '要対応のセッションが {n} 件あります',
    'bedtime-1': '要対応のセッションが 1 件あります',
  },
}

// What a push about the server says (status "system"), by its kind (see
// package ops); {n} is the number it carries. Admins get these.
const SYSTEM = {
  en: {
    'disk.warn': 'The server’s disk is {n}% full.',
    'disk.full': 'The server’s disk is {n}% full: new sessions and containers don’t start.',
    'state.save_failed': 'Collie can’t save its data. Check the server’s disk.',
    'state.restored': 'Collie started from the previous version of its data. Check that nothing is missing.',
    'auth.restored': 'Collie started from the previous version of its users and passkeys.',
    'collie.crashed': 'Collie stopped unexpectedly and has started again.',
    'collie.unclean_reboot': 'The server restarted without stopping Collie first.',
    'image.build_failed': 'Building an agent image failed.',
    'update.failed': 'An update of Collie failed.',
    'update.rolled_back': 'An update of Collie failed and it went back to the previous version.',
    'container.oom': 'A container ran out of memory and a process in it was killed.',
    'health.failed': 'A health check of the server fails.',
    'update.scheduled': 'Collie restarts for an update in {n} min. Running agents and terminals stop then.',
    _: 'Something on the server needs an admin. Open Collie to see what.',
  },
  ja: {
    'disk.warn': 'サーバのディスクの使用率が {n}% です。',
    'disk.full': 'サーバのディスクの使用率が {n}% です。新しいセッションやコンテナは開始されません。',
    'state.save_failed': 'Collie のデータを保存できません。サーバのディスクを確認してください。',
    'state.restored': 'Collie のデータをひとつ前の版から読み込んで起動しました。抜けがないか確認してください。',
    'auth.restored': 'ユーザーとパスキーのデータをひとつ前の版から読み込んで起動しました。',
    'collie.crashed': 'Collie が予期せず止まり、起動し直しました。',
    'collie.unclean_reboot': 'Collie を止めないままサーバが再起動しました。',
    'image.build_failed': 'エージェント用イメージの作成に失敗しました。',
    'update.failed': 'Collie のアップデートに失敗しました。',
    'update.rolled_back': 'Collie のアップデートに失敗し、前のバージョンに戻しました。',
    'container.oom': 'コンテナでメモリが足りなくなり、プロセスが強制終了されました。',
    'health.failed': 'サーバのヘルスチェックが失敗しています。',
    'update.scheduled': '{n} 分後に、アップデートのため Collie が再起動します。そのとき動いているエージェントとターミナルは止まります。',
    _: 'サーバで管理者の対応が必要なことがあります。Collie を開いて確認してください。',
  },
}

// What a push about one of the user's schedules says (status "schedule"),
// by its kind. The title is the schedule's.
const SCHEDULE = {
  en: {
    failed: 'Scheduled run couldn’t start',
    missed: 'It didn’t run at its time. Open it to run it now or choose a new time.',
    paused: 'Schedule paused after failing several times in a row',
  },
  ja: {
    failed: '定期実行を開始できませんでした',
    missed: '決めた日時に実行できませんでした。開いて、今すぐ実行するか、日時を選び直してください。',
    paused: '続けて失敗したため、定期実行を一時停止しました',
  },
}

// What a push about a comment says (status "comment"), by its kind; {by}
// is who wrote it. The title is the session's.
const COMMENT = {
  en: {
    comment: '{by} commented',
    reply: '{by} replied in a thread',
    mention: '{by} mentioned you in a comment',
    someone: 'Someone',
  },
  ja: {
    comment: '{by}さんがコメントしました',
    reply: '{by}さんがスレッドに返信しました',
    mention: '{by}さんがコメントであなたをメンションしました',
    someone: '誰か',
  },
}

// Notifications about the user's account or the server open the page that
// explains them.
const PAGES = {
  'aws-signin': '/#/settings/accounts?at=claude',
  'recovery-approval': '/#/settings/users?at=recoveries,users',
  'recovery-link': '/#/settings/devices?at=passkeys',
  'recovery-used': '/#/settings/devices?at=passkeys',
  firewall: '/#/settings/resources?at=containers',
}

// The server sends only {sid, project, title, status, lang} (for the
// server's own news {status: "system", kind, n}, at the end of bedtime
// {status: "bedtime", n}, for a schedule {status:
// "schedule", kind, schedule, title}, for a comment also {kind, by}, for
// another build's news {status: "notice", title, body, url, tag}):
// never what was said in a session or a comment, or a schedule's
// instructions (for aws-signin, the title is the account's name). Every push shows a notification (browsers require it).
self.addEventListener('push', (e) => {
  let d = {}
  try {
    d = (e.data && e.data.json()) || {}
  } catch (_) {
    /* not JSON: show the generic text */
  }
  if (d.status === 'system') {
    const sys = SYSTEM[d.lang] || SYSTEM.en
    const kind = String(d.kind || '')
    const body = (sys[kind] || sys._).replace('{n}', String(Number(d.n) || 0))
    e.waitUntil(
      self.registration.showNotification('Collie', {
        body,
        tag: 'collie-' + kind,
        renotify: true,
        icon: '/icon-192.png',
        data: { url: kind.startsWith('disk.') ? '/#/settings/resources?at=disks' : '/' },
      }),
    )
    return
  }
  if (d.status === 'schedule') {
    const st = SCHEDULE[d.lang] || SCHEDULE.en
    const kind = Object.hasOwn(st, d.kind) ? d.kind : 'failed'
    const id = /^[0-9a-f]{1,64}$/.test(String(d.schedule || '')) ? d.schedule : ''
    e.waitUntil(
      self.registration.showNotification(d.title || 'Collie', {
        body: st[kind],
        tag: 'collie-schedule-' + id,
        renotify: true,
        icon: '/icon-192.png',
        data: { url: id ? `/#/schedules/${id}` : '/#/schedules' },
      }),
    )
    return
  }
  // Another build's news (Notify in internal/server/notice.go): its own
  // text, and a page of Collie's UI to open.
  if (d.status === 'notice') {
    const url = typeof d.url === 'string' && d.url.startsWith('/#/') ? d.url : '/'
    const tag = /^[A-Za-z0-9_-]{1,24}$/.test(String(d.tag || '')) ? d.tag : ''
    e.waitUntil(
      self.registration.showNotification(String(d.title || 'Collie'), {
        body: String(d.body || ''),
        tag: 'collie-notice-' + (tag || Date.now()),
        renotify: true,
        icon: '/icon-192.png',
        data: { url },
      }),
    )
    return
  }
  // Bedtime ended, and sessions need the user (n of them): one push for all.
  if (d.status === 'bedtime') {
    const texts = TEXTS[d.lang] || TEXTS.en
    const n = Number(d.n) || 0
    e.waitUntil(
      self.registration.showNotification('Collie', {
        body: n === 1 ? texts['bedtime-1'] : texts.bedtime.replace('{n}', String(n)),
        tag: 'collie-bedtime',
        renotify: true,
        icon: '/icon-192.png',
        data: { url: '/' },
      }),
    )
    return
  }
  if (d.status === 'comment') {
    const ct = COMMENT[d.lang] || COMMENT.en
    const kind = ct[d.kind] && d.kind !== 'someone' ? d.kind : 'comment'
    const state = ct[kind].replace('{by}', String(d.by || ct.someone))
    const sid = /^[A-Za-z0-9_-]{1,64}$/.test(String(d.sid || '')) ? d.sid : ''
    e.waitUntil(
      self.registration.showNotification(d.title || 'Collie', {
        body: d.project ? `${d.project} · ${state}` : state,
        // Apart from the session's own state, which it doesn't replace.
        tag: 'collie-comment-' + sid,
        renotify: true,
        icon: '/icon-192.png',
        data: { url: sid ? `/#/s/${sid}/comments` : '/' },
      }),
    )
    return
  }
  const texts = TEXTS[d.lang] || TEXTS.en
  // reason, if any, says more than status (an error that is the plan's usage limit).
  let state = (d.reason && texts[d.reason]) || texts[d.status] || texts.done
  if (d.reason === 'limit' && Number(d.continues)) {
    const time = new Date(Number(d.continues)).toLocaleTimeString(d.lang === 'ja' ? 'ja-JP' : undefined, { hour: '2-digit', minute: '2-digit' })
    state = texts['limit-continues'].replace('{time}', time)
  }
  const title = d.status === 'test' || (PAGES[d.status] && d.status !== 'aws-signin') ? 'Collie' : d.title || 'Collie'
  e.waitUntil(
    self.registration.showNotification(title, {
      body: d.project ? `${d.project} · ${state}` : state,
      // One notification per session: a newer state replaces the older.
      tag: d.sid || 'collie-' + (d.status || 'push'),
      renotify: true,
      icon: '/icon-192.png',
      data: { url: d.sid ? `/#/s/${d.sid}` : PAGES[d.status] || '/' },
    }),
  )
})

// The browser renewed the subscription: register the new one in place of the old.
self.addEventListener('pushsubscriptionchange', (e) => {
  e.waitUntil(
    (async () => {
      const old = e.oldSubscription
      const sub = e.newSubscription || (old && (await self.registration.pushManager.subscribe(old.options)))
      if (!sub) return
      const j = sub.toJSON()
      await fetch('/api/push/subscriptions', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ endpoint: j.endpoint, keys: j.keys, replaces: old ? old.endpoint : '' }),
      })
    })().catch(() => {}),
  )
})

self.addEventListener('notificationclick', (e) => {
  e.notification.close()
  const url = (e.notification.data && e.notification.data.url) || '/'
  e.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((list) => {
      for (const c of list) {
        if ('focus' in c) {
          if ('navigate' in c) c.navigate(url).catch(() => {})
          else c.postMessage({ t: 'open', url }) // the page goes there itself (notify.ts)
          return c.focus()
        }
      }
      return self.clients.openWindow(url)
    }),
  )
})
