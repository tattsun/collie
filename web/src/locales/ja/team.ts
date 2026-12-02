// Working as a team, and on a phone: getting started, invitations, failed
// turns, whose sessions the list shows.
const ja: Record<string, string> = {
  // ---- Getting started (Checklist.tsx)
  'Getting started': 'はじめに',
  '{done} of {n} done': '{done}/{n} 完了',
  Hide: '隠す',
  'Hide (Account menu → Getting started shows it again)': '隠す（アカウント → はじめに でまた表示できます）',
  'Create a passkey': 'パスキーを作成',
  'Connect your Claude account': 'Claude のアカウントを接続',
  'Your agents work on your own account: a paid Claude plan (Pro, Max, Ultra, Team or Enterprise), or an API key or Bedrock from your company.':
    'エージェントはあなた自身のアカウントで動きます。Claude の有料プラン（Pro・Max・Ultra・Team・Enterprise）か、会社の API キーや Bedrock が必要です。',
  'So agents can push branches and open pull requests as you.': 'エージェントがあなたとしてブランチを push し、プルリクエストを作れるようになります。',
  'Turn on notifications': '通知をオンにする',
  'Turn on': 'オンにする',
  'Hear when an agent needs you or finishes, also while Collie is closed.': 'エージェントが確認を求めたときや終わったときに、Collie を閉じていても知らせます。',
  'On iPhone, add Collie to the Home Screen first (Share → Add to Home Screen) and open it from there. Then turn notifications on.':
    'iPhone では、まず Collie をホーム画面に追加し（共有 → ホーム画面に追加）、そこから開いてください。そのあと通知をオンにします。',
  'Check your groups': '所属グループを確認',
  'You are in {names}. Their projects and shared sessions are in your lists.': '{names} に所属しています。グループのプロジェクトと共有セッションが一覧に出ます。',
  'You are not in a group yet. Ask an admin to add you to your team’s group.': 'まだグループに入っていません。管理者にチームのグループへ追加してもらってください。',
  'Try Home': 'Home を試す',
  'Ask it anything, such as “What is everyone working on?”': '「みんな今なにをしてる？」のように、何でも聞けます。',
  // composer / new session without a Claude account
  'Connect your Claude account first': '先に Claude のアカウントを接続してください',
  'Agents run on your own Claude account. None is set up for this project yet, so a message would only fail.':
    'エージェントはあなた自身の Claude アカウントで動きます。このプロジェクトで使えるアカウントがまだないため、送信しても失敗します。',
  'Set up an account': 'アカウントを設定',
  'Set up some other way? Send anyway': '別の方法で設定済みならそのまま送信',
  'Uses a paid Claude plan: Pro, Max, Ultra, Team or Enterprise (on older Enterprise plans, a seat that includes Claude Code). The free plan can’t be used; without a paid plan, use an API key or Bedrock from your company. Collie runs the sign-in for you — no terminal needed.':
    'Claude の有料プラン（Pro・Max・Ultra・Team・Enterprise。旧来の Enterprise プランでは Claude Code を含むシート）を使います。無料プランでは使えません。有料プランがなければ、会社の API キーか Bedrock を使ってください。ログインは Collie が代わりに行うので、ターミナルは要りません。',

  // ---- Sidebar
  'Whose sessions': '誰のセッション',
  'Whole team': 'チーム全体',
  Mine: '自分',
  'No sessions here.': 'ここにはセッションがありません。',
  'Usage limit reached': 'プランの上限に達しました',
  'Usage limit reached · resumes around {time}': 'プランの上限 · {time} ごろ再開',
  'Usage limit': '上限',
  'Hit your plan’s usage limit': 'プランの使用上限に達しました',

  // ---- Timeline: how a turn ended
  'Reached the plan’s usage limit. It can continue around {time}.': 'プランの上限に達しました。{time} ごろに再開できます。',
  'Reached the plan’s usage limit.': 'プランの上限に達しました。',
  'Send a message such as “continue” then and it picks up where it stopped.': 'その頃に「続けて」などと送ると、止まったところから再開します。',
  'Once it resets, send a message such as “continue” and it picks up where it stopped. The usage panel shows when.':
    '上限が戻ったら「続けて」などと送ると、止まったところから再開します。戻る時刻は使用量の表示で確認できます。',
  'Stopped: it reached the maximum number of turns': '停止: ターン数の上限に達しました',
  'Stopped: it reached its spending limit': '停止: 費用の上限に達しました',
  'Stopped: it could not give its answer in the required format': '停止: 指定の形式で回答できませんでした',
  'Ended with an error ({status})': 'エラーで終わりました（{status}）',
  'Show details': '詳細を表示',
  'Hide details': '詳細を隠す',

  // ---- Admin: invitations
  'Invite…': '招待…',
  'Invite someone': 'メンバーを招待',
  Administrator: '管理者',
  'Who is it for? (note)': '誰あての招待？（メモ）',
  'e.g. Hanako (design)': '例: 花子（デザイン）',
  'Admins manage users, containers and settings for everyone.': '管理者はユーザー・コンテナ・全体の設定を管理できます。',
  'Members use their own and their groups’ projects.': 'メンバーは自分とグループのプロジェクトを使えます。',
  'Groups to join': '参加するグループ',
  'Not a member': '参加しない',
  'They join these groups when they accept the invitation, so their team’s projects are there from the start.':
    '招待を受けた時点でこれらのグループに入るので、最初からチームのプロジェクトが見えます。',
  'Create invitation link': '招待リンクを作成',
  'joins {groups}': '参加: {groups}',

  // ---- Invite page
  'You’ll join: {groups}': '参加するグループ: {groups}',
  'This looks like a browser inside another app (LINE, Slack…), where passkeys often can’t be created. Open this link in Safari or Chrome instead.':
    'LINE や Slack などアプリ内のブラウザで開いているようです。ここではパスキーを作れないことが多いので、Safari か Chrome でこのリンクを開いてください。',
  'Opened from LINE, Slack or another app? Passkeys often fail in their built-in browsers: open the link in Safari or Chrome.':
    'LINE や Slack などから開いた場合、アプリ内のブラウザではパスキーを作れないことがあります。Safari か Chrome で開いてください。',
}

export default ja
