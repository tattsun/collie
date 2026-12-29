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
  'Hear when an agent needs you or finishes, also while the window is closed.': 'エージェントが確認を求めたときや終わったときに、ウィンドウを閉じていても知らせます。',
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
  'Sign in to Codex first': '先に Codex にサインインしてください',
  'Sign in to Codex again': 'Codex にサインインし直してください',
  'Codex runs on your own ChatGPT plan or OpenAI API key. You haven’t signed in yet, so a message would only fail.':
    'Codex はあなた自身の ChatGPT のプランか OpenAI の API キーで動きます。まだサインインしていないため、メッセージを送っても失敗します。',
  'OpenAI refused your Codex sign-in to an agent: it may have ended or been signed out. A message would only fail.':
    'OpenAI がエージェントの Codex のサインインを拒否しました。期限が切れたか、サインアウトされた可能性があります。メッセージを送っても失敗します。',
  'Other ways': 'ほかの方法',
  'Add a provider': 'プロバイダを追加',
  'Sign in to Antigravity first': '先に Antigravity にサインインしてください',
  'Antigravity runs on your own Google account or Gemini API key. You haven’t signed in yet, so a message would only fail.':
    'Antigravity はあなた自身の Google アカウントか Gemini の API キーで動きます。まだサインインしていないため、メッセージを送っても失敗します。',

  // ---- Sidebar
  'Whose sessions': '誰のセッション',
  'Whole team': 'チーム全体',
  Mine: '自分',
  'Mine · shared': '自分 · 共有',
  'No sessions here.': 'ここにはセッションがありません。',
  'Usage limit reached': 'プランの上限に達しました',
  'Usage limit reached · resets around {time}': 'プランの上限 · {time} ごろに戻ります',
  'Usage limit': '上限',
  'Hit your plan’s usage limit': 'プランの使用上限に達しました',
  'Hit your plan’s usage limit · continues automatically around {time}': 'プランの使用上限に達しました · {time} ごろに自動で続けます',

  // ---- Timeline: how a turn ended
  'Reached the plan’s usage limit. It can continue around {time}.': 'プランの上限に達しました。{time} ごろに再開できます。',
  'Reached the plan’s usage limit.': 'プランの上限に達しました。',
  'Send a message such as “continue” then and it picks up where it stopped.': 'その頃に「続けて」などと送ると、止まったところから再開します。',
  'Once it resets, send a message such as “continue” and it picks up where it stopped. The usage panel shows when.':
    '上限が戻ったら「続けて」などと送ると、止まったところから再開します。戻る時刻は使用量の表示で確認できます。',
  // AutoContinue.tsx: going on by itself then
  'Continue automatically at {time}': '{time} に自動で続ける',
  'Continues automatically around {time}': '{time} ごろに自動で続けます',
  'Don’t continue “{title}” automatically': '「{title}」を自動で続けるのをやめる',
  '(Your setting, under {where}.)': '（{where} の設定によるものです）',
  'Collie has continued it {n} times without a message from you, so it waits for you now.':
    'あなたのメッセージがないまま {n} 回続けて自動で再開したので、ここからはあなたのメッセージを待ちます。',
  'Sent automatically by Collie': 'Collie が自動で送信',
  'as you asked': 'あなたの予約',
  'as {name} asked': '{name} の予約',
  'Usage limits': 'プランの上限',
  'Continue automatically once the limit resets': '上限が戻ったら自動で続ける',
  'When your plan’s usage limit stops one of your sessions and resets within hours, Collie then has its agent go on: up to 3 times in a row without a message from you. This uses your plan while you are away. In Home, and for a limit that is back only days later, such as the weekly one, choose it on the session.':
    'プランの上限で止まったあなたのセッションが数時間以内に戻るとき、戻ったら Collie が続きを頼みます。あなたのメッセージがないまま続けるのは 3 回までです。離れているあいだにも、プランの枠を使います。Home の会話と、週の上限のように戻るのが何日も先のときは、セッションで選んでください。',
  'Stopped: it reached the maximum number of turns': '停止: ターン数の上限に達しました',
  'Stopped: it reached its spending limit': '停止: 費用の上限に達しました',
  'Stopped: it could not give its answer in the required format': '停止: 指定の形式で回答できませんでした',
  'Ended with an error ({status})': 'エラーで終わりました（{status}）',
  'Show details': '詳細を表示',
  'Hide details': '詳細を隠す',

  // ---- Settings → Users (SettingsUsers.tsx)
  Invitations: '招待',
  'An invitation that isn’t used yet is here until it expires, after 7 days. A link for a device or for recovery works for 30 minutes.':
    'まだ使われていない招待が、期限の 7 日が過ぎるまでここに出ます。端末追加と復旧のリンクの期限は 30 分です。',
  Revoked: '取り消しました',
  'Waiting for approval': '承認待ち',
  'waits for you': 'あなたの承認待ち',
  'for your account': 'あなたのアカウント',
  'asked for by {who}': '{who} が申請',
  'You get the link, to hand to them. It works once, for 30 minutes.': 'リンクはあなたに表示されるので、本人に渡してください。30 分以内に 1 回だけ使えます。',
  'No link is made.': 'リンクは作られません。',
  'It lets whoever opens it sign in as you. Only another admin can approve it: decline it if you didn’t ask for it.':
    '開いた人があなたとしてログインできるリンクです。承認できるのはほかの管理者だけです。頼んだ覚えがなければ却下してください。',
  'The link for {user}': '{user} のリンク',
  'The recovery link waits for another admin.': '復旧リンクは、ほかの管理者の承認待ちです。',
  'Stop being an admin?': '管理者をやめますか？',
  'Only another admin can make you one again.': 'もう一度管理者に戻せるのは、ほかの管理者だけです。',
  '{user} is an admin now': '{user} を管理者にしました',
  '{user} is no longer an admin': '{user} を管理者から外しました',
  'The only admin. The server needs one: make someone else an admin first.': 'ただ 1 人の管理者です。管理者は 1 人以上必要なので、先にほかの人を管理者にしてください。',
  'Disable {user}?': '{user} を無効にしますか？',
  'Disable your own account?': '自分のアカウントを無効にしますか？',
  'They are signed out everywhere, their agents and terminals are stopped at once, and their GitHub connections end. Nothing else of theirs is deleted.':
    'すべての端末からログアウトさせ、エージェントとターミナルをすぐに止め、GitHub の接続を切ります。ほかには何も削除しません。',
  'You are signed out everywhere, your agents and terminals are stopped at once, and your GitHub connections end. Only another admin can enable you again.':
    'すべての端末からログアウトし、エージェントとターミナルはすぐに止まり、GitHub の接続も切れます。もう一度有効にできるのは、ほかの管理者だけです。',
  'They can’t sign in, and their agents stop. What they made is kept.': 'ログインできなくなり、エージェントも止まります。作ったものは残ります。',
  'You are signed out everywhere, until another admin enables you again.': 'すべての端末からログアウトし、ほかの管理者が有効にするまで入れません。',
  'They can sign in again, with the passkeys they have.': '今あるパスキーで、またログインできるようになります。',
  '{user} is disabled': '{user} を無効にしました',
  '{user} can sign in again': '{user} を有効にしました',
  'If they left: replace any token of theirs in project secrets and environment variables, move their projects and schedules, then delete them.':
    'もう使わない人なら、プロジェクトのシークレットと環境変数にあるその人のトークンを置き換え、プロジェクトと定期実行を移してから、削除してください。',
  'To another user or a group. What isn’t moved is deleted with them.': 'ほかの人かグループに移します。移さなかったものは、削除するときに一緒に消えます。',
  'You see first what is deleted and what is kept.': '消えるものと残るものを、先に確かめられます。',
  'Make a recovery link': '復旧リンクを作る',
  'Withdraw the recovery link': '復旧リンクの申請を取り下げる',
  'For someone who lost their passkeys: it adds one to their account.': 'パスキーをなくした人のアカウントに、パスキーを追加するリンクです。',
  'Another admin has to approve it, and gets the link.': 'ほかの管理者の承認が必要です。リンクは承認した人に表示されます。',
  'When someone leaves a group, Collie keeps the Homes they had in its paddocks, with their conversations, files and memory. They no longer see them, also if they join again.':
    'グループを抜けた人が、そのグループのパドックで使っていた Home です。会話、ファイル、メモリごと残しています。本人からは、入り直しても見えません。',
  'A ZIP file with its conversations, files and memory.': '会話、ファイル、メモリの入った ZIP ファイルです。',
  'They see its conversations, files and memory again.': '会話、ファイル、メモリが、また本人に見えるようになります。',
  'For good. Download it first if you may need it.': '元に戻せません。必要になりそうなら、先にダウンロードしてください。',

  // ---- inviting someone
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
  // ---- New session
  'Choose a project': 'プロジェクトを選ぶ',
  'Advanced settings': '詳細設定',
  'Default model': 'デフォルトのモデル',
  Worktree: 'worktree',
  'Effort {level}': 'エフォート {level}',
  'In the project’s folder': 'プロジェクトのフォルダで作業',
  Shared: '共有',
  Private: '非公開',
  'Runs commands and changes files without asking you, including ones that delete or send things.': 'コマンドの実行やファイルの変更を、削除や外部への送信も含めて確認なしで行います。',
  Effort: 'エフォート',
  Examples: '例',
  'Show me a screenshot of the screen': '画面のスクショを見せて',
  'Start the app so I can open it in Preview': 'アプリを起動してプレビューを開けるようにして',
  'Turn the changes into a pull request': '変更をPRにして',
  'Explain what this project does': 'このプロジェクトが何をするものか教えて',
  'What is everyone working on right now?': 'みんな今なにをしてる？',
  'Archive the sessions that are finished': '終わったセッションをアーカイブして',
  'Tell me when the sessions I started finish': '始めたセッションが終わったら教えて',

  // ---- Composer: permissions
  'Permissions: {mode}': '権限モード: {mode}',
  'Let it act without asking?': '確認なしで実行させますか？',
  'In “{mode}”, the agent changes files and runs commands without asking you first, including ones that delete files, push to GitHub or send data out.':
    '「{mode}」では、エージェントがファイルの変更やコマンドの実行を、あなたに確認せずに行います。ファイルの削除、GitHub への push、外部へのデータ送信も含みます。',
  'It stays inside the project’s container, but what the container can reach (the project’s files, GitHub with your token) may be changed.':
    'プロジェクトのコンテナの中で動きますが、コンテナから届くもの（プロジェクトのファイルや、あなたのトークンで操作できる GitHub）は変更されることがあります。',
  'This project runs on the server itself, so that reaches the server’s files too, as far as Collie’s own user can.':
    'このプロジェクトはサーバー上で直接動くので、Collie のユーザーが触れる範囲のサーバーのファイルにも届きます。',
  'Allow without asking': '確認なしで実行させる',
  'Cost estimate': '費用の目安',
  'at API prices; not billed on a subscription': 'API 料金で換算。サブスクでは請求されません',
  'How much of the model’s context window this conversation fills. Near 100%, the agent compacts it: it summarizes the older part and carries on.':
    'この会話がモデルのコンテキストウィンドウをどれだけ使っているかです。100% 近くになると、エージェントが古い部分を要約してコンテキストを圧縮し、続けます。',
  'Estimate at API prices (not billed on a subscription)': 'API 料金に換算した目安（サブスクでは請求されません）',
  'in {n}': '入力 {n}',
  'cache read {n}': 'キャッシュ読み込み {n}',
  'cache write {n}': 'キャッシュ書き込み {n}',
  'out {n}': '出力 {n}',
  'price unknown': '単価不明',
  'priced by Collie at the model’s list prices': 'Collie がモデルの公表価格で計算',
  'Before it was kept by model': 'モデル別に記録する前のぶん',

  // ---- Approvals
  Network: 'ネットワーク',
  Deletes: '削除',
  'Outside the folder': 'フォルダの外',
  '“{option}” allows these without asking, until this session ends:': '「{option}」を選ぶと、このセッションの間は次を確認なしで許可します:',
  'Files in {dir}': '{dir} の中のファイル',
  'Mode: {mode}': 'モード: {mode}',
  'Show the other {n} lines': 'あと {n} 行を表示',
  'Show the other {n} characters': 'あと {n} 文字を表示',
  '(empty)': '（空）',
  'A character you can’t see': '目に見えない文字',
  'A part of this is hidden': '伏せた部分があります',
  'You see the hidden part': '伏せた部分を表示しています',
  'It looks like a secret, such as a key. If you allow this, the hidden part goes with it: look at it first.':
    '鍵などの秘密の値に見えるため、伏せています。許可すると、伏せた部分もそのまま使われます。先に中身を確かめてください。',
  'It looks like a secret, such as a key.': '鍵などの秘密の値に見えるため、伏せています。',
  'It looks like a secret, such as a key. Only {name} can see it.': '鍵などの秘密の値に見えるため、伏せています。見られるのは {name} だけです。',
  'Only you see it, and only here.': '見えるのはあなただけで、この画面だけです。',
  'Show the hidden part': '伏せた部分を表示',
  'Hide it again': 'もう一度伏せる',
  '{option} without looking': '{option}（中身を見ずに）',
  'Open a page in the browser': 'ブラウザでページを開く',
  'Go back in the browser': 'ブラウザで前のページに戻る',
  'Take a screenshot': 'スクリーンショットを撮る',
  'Read the page': 'ページの内容を読む',
  'Click in the browser': 'ブラウザでクリック',
  'Type in the browser': 'ブラウザで入力',
  'Fill in a form': 'フォームに入力',
  'Choose an option in the browser': 'ブラウザで選択',
  'Press a key in the browser': 'ブラウザでキーを押す',
  'Wait for the page': 'ページを待つ',
  'Run script in the page': 'ページでスクリプトを実行',
  'Close the browser': 'ブラウザを閉じる',
  'Resize the browser': 'ブラウザの大きさを変える',
  'Switch browser tabs': 'ブラウザのタブを切り替え',

  // ---- Long output
  'Show all ({n} lines)': '全部表示（{n} 行）',
  '⋯ {n} lines not shown': '⋯ {n} 行を省略',

  // ---- Delete
  'The conversation is deleted for everyone and can’t be brought back. To only take it out of the list, archive it: the conversation and its work stay.':
    '会話は全員の画面から消え、元に戻せません。一覧から外したいだけなら、アーカイブしてください。会話も作業も残ります。',
  'Checking for work that isn’t saved…': '保存されていない作業がないか確認しています…',
  'Couldn’t check its worktree for changes. Anything not committed there is lost.': 'worktree の変更を確認できませんでした。コミットしていないものは失われます。',
  '{n} files with changes that aren’t committed will be lost.': 'コミットしていない変更 {n} ファイルが失われます。',
  'Its worktree has no uncommitted changes.': 'worktree にコミットしていない変更はありません。',
  '{n} commits not pushed yet stay only on the branch {branch}, on this server.': 'push していないコミット {n} 件は、このサーバーのブランチ {branch} にだけ残ります。',
  'Its commits stay on the branch {branch}.': 'コミットはブランチ {branch} に残ります。',
  'I understand that these changes will be lost': '変更が失われることを理解しました',
  'Model id, e.g. claude-opus-5-5': 'モデル ID（例: claude-opus-5-5）',

  // ---- Preview
  'Once the app is running, you can open it from here.': 'アプリを起動すると、ここから開けます。',
  'Ask the agent to start it, or tap the button: it starts a dev server (npm run dev, for example) and it shows up here.':
    'エージェントに頼むか、ボタンを押してください。開発用のサーバー（npm run dev など）が起動すると、ここに出ます。',
  "The project's container isn't running right now, so nothing is open.": 'いまはプロジェクトのコンテナが止まっているので、開けるものはありません。',
  'Start the app': 'アプリを起動して',
  'Please start the app so I can open it from Preview, and keep it running.': 'アプリを起動して、プレビューから開けるようにしてください。起動したままにしておいてください。',
  'Asked the agent. The app shows up here once it is running.': 'エージェントに頼みました。起動するとここに出ます。',
}

export default ja
