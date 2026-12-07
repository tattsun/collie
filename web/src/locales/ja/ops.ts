// Admin → Storage, the server's alerts and messages about the disk.
const ja: Record<string, string> = {
  Storage: 'ストレージ',
  'The disk with {path} is {pct}% full ({free} free).': '{path} のディスクの使用率が {pct}% です（空き {free}）。',
  'The disk with {path} is {pct}% full: new sessions and containers are refused until space is freed.':
    '{path} のディスクの使用率が {pct}% です。空きができるまで、新しいセッションやコンテナは開始されません。',
  'Collie can’t save its data ({error}). Changes are kept in memory until saving works again; if Collie stops before that, they are lost.':
    'Collie のデータを保存できません（{error}）。変更は保存できるようになるまでメモリに残りますが、それまでに Collie が止まると失われます。',
  'state.json could not be read, so Collie started from its previous version. Check that recent changes are there.':
    'state.json を読み込めなかったため、ひとつ前の版から起動しました。最近の変更が残っているか確認してください。',
  'auth.json could not be read, so Collie started from its previous version. Check users and passkeys.':
    'auth.json を読み込めなかったため、ひとつ前の版から起動しました。ユーザーとパスキーを確認してください。',
  'The server’s disk is almost full: new sessions and containers don’t start until space is freed.':
    'サーバのディスクがほぼいっぱいです。空きができるまで、新しいセッションやコンテナは開始されません。',
  'The server’s disk is almost full: new sessions and containers don’t start until an admin frees space.':
    'サーバのディスクがほぼいっぱいです。管理者が空きを作るまで、新しいセッションやコンテナは開始されません。',
  Dismiss: '閉じる',
  '{n} more alerts': 'ほかに {n} 件のお知らせ',
  'Dismiss all': 'すべて閉じる',
  '{pct}% used · {free} free of {total}': '{pct}% 使用中・空き {free}（全体 {total}）',
  folder: 'フォルダ',
  worktrees: 'worktree',
  'agent homes': 'エージェントのホーム',
  containers: 'コンテナ',
  'containers inside': '内側のコンテナ',
  'timelines & attachments': '履歴と添付',
  'Delete {path} and everything in it from the server? This can’t be undone.\n\nType the folder’s name ({name}) to confirm.':
    '{path} を中身ごとサーバから削除しますか？元に戻せません。\n\n確認のため、フォルダ名（{name}）を入力してください。',
  Disks: 'ディスク',
  'Admins are warned at 85% full. At 95%, new sessions and containers don’t start until space is freed.':
    '使用率が 85% を超えると管理者に通知します。95% を超えると、空きができるまで新しいセッションやコンテナは開始されません。',
  'Clean-up': '自動削除',
  'Sessions kept per schedule (the latest runs)': '定期実行ごとに残すセッション（新しい実行から）',
  All: 'すべて',
  'Older runs’ sessions are deleted with their worktrees, except sessions someone continued, sessions still at work and worktrees with uncommitted changes.':
    'それより古い実行のセッションは、worktree ごと削除します。続けて使ったセッション、作業中のセッション、コミットしていない変更がある worktree は残します。',
  'Delete archived sessions': 'アーカイブしたセッションを削除',
  Never: 'しない',
  'after {n} days': '{n} 日後',
  'Counted from a session’s last activity. Worktrees with uncommitted changes are kept. A branch is deleted only when the default branch has all its commits.':
    'セッションの最後の動きから数えます。コミットしていない変更がある worktree は残します。ブランチは、そのコミットがすべてデフォルトブランチに入っているときだけ削除します。',
  'Scanning…': '集計中…',
  'Scan again': 'もう一度集計',
  Scan: '集計',
  'Scanning measures every project, worktree and container folder. It can take a few minutes on a big server.':
    'すべてのプロジェクト・worktree・コンテナのフォルダを調べます。大きなサーバでは数分かかることがあります。',
  'Scanned {time}, in {secs} s. Sizes are what the files take on disk.': '{time}に集計（{secs} 秒）。サイズはディスク上の使用量です。',
  'Some folders couldn’t be read completely; their sizes are too low: {list}': '一部のフォルダを読みきれなかったため、サイズが実際より小さくなっています: {list}',
  'By project': 'プロジェクト別',
  'group {name}': 'グループ {name}',
  'By user': 'ユーザー別',
  'Their containers’ home folders and storage, and the sessions they started (worktrees, timelines, attachments). Personal projects’ folders are counted under projects.':
    'コンテナのホームフォルダとストレージ、そのユーザーが始めたセッション（worktree・履歴・添付）の合計です。個人プロジェクトのフォルダはプロジェクト別に数えます。',
  sessions: 'セッション',
  'settings & Home': '設定と Home',
  'Largest sessions': '大きいセッション',
  'Worktrees of archived sessions take {size} ({n} sessions). Their owners can remove them, keeping the branches and conversations: Show archived, then Remove worktrees… at the bottom of the session list.':
    'アーカイブしたセッションの worktree が {size} 使っています（{n} セッション）。セッションを始めた人が、ブランチと会話を残したまま削除できます。セッション一覧のいちばん下の「アーカイブを表示」から「worktree を削除…」を選びます。',
  'archived worktrees {size}': 'アーカイブ済みの worktree {size}',
  'worktree removed': 'worktree 削除済み',
  'No sessions.': 'セッションはありません。',
  scheduled: '定期実行',
  archived: 'アーカイブ済み',
  timeline: '履歴',
  attachments: '添付',
  Podman: 'Podman',
  Images: 'イメージ',
  '{n} images': '{n} 個のイメージ',
  '{size} unused': '未使用 {size}',
  Volumes: 'ボリューム',
  'Data folder': 'データフォルダ',
  'other files': 'その他のファイル',
  'Left over': '残っているもの',
  'Folders no project uses: what deleted projects left in people’s project folders (Collie keeps a deleted project’s files), and Collie’s own data of deleted projects and sessions. A Home agent can also make folders next to the projects. Check before you delete.':
    'どのプロジェクトも使っていないフォルダです。削除したプロジェクトのファイル（Collie はプロジェクトを削除してもファイルを残します）と、削除したプロジェクトやセッションの Collie 側のデータです。Home のエージェントがプロジェクトの横にフォルダを作ることもあるので、中身を確認してから削除してください。',
  'Nothing left over.': '残っているものはありません。',
  'not a project (any more)': 'プロジェクトではありません',
  'Collie’s data of something deleted': '削除済みのものの Collie のデータ',
  'changed {time}': '{time}に変更',
  'Collie stopped unexpectedly (it crashed or was killed) and has started again. Agents that were working stopped; `journalctl --user -u collie` shows why.':
    'Collie が予期せず止まり（クラッシュまたは強制終了）、起動し直しました。作業中だったエージェントは止まっています。原因は `journalctl --user -u collie` で確認できます。',
  'The server restarted without stopping Collie first (a crash, a power cut or a forced reboot). Agents that were working stopped.':
    'Collie を止めないままサーバが再起動しました（クラッシュ、停電、強制的な再起動など）。作業中だったエージェントは止まっています。',
  'Building the agent image {name} failed. Projects keep the image they run; Admin → Containers shows the log.':
    'エージェント用イメージ {name} の作成に失敗しました。プロジェクトは今のイメージのまま動きます。ログは 管理 → コンテナ で確認できます。',
  'The update to v{to} failed before Collie restarted: {error}': 'v{to} へのアップデートが、再起動の前に失敗しました: {error}',
  'The update to v{to} failed and Collie went back to v{from}: {error}': 'v{to} へのアップデートに失敗し、v{from} に戻しました: {error}',
  'A process in {user}’s container for {project} ran out of memory and was killed. If it keeps happening, raise the project’s memory limit or run fewer memory-hungry jobs at once.':
    '{user} の {project} のコンテナで、メモリ不足のためプロセスが強制終了されました。繰り返すようなら、プロジェクトのメモリ上限を上げるか、メモリを多く使う処理を同時に動かさないようにしてください。',
  'Health check “{check}” fails: {error}': 'ヘルスチェック「{check}」が失敗しています: {error}',
  'Collie restarts for an update in {n} min. Running agents and terminals stop then; conversations resume with your next message.':
    '{n} 分後に、アップデートのため Collie が再起動します。そのとき動いているエージェントとターミナルは止まります。会話は次のメッセージで再開できます。',
  'Collie is restarting for an update. This page reloads by itself.': 'アップデートのため Collie を再起動しています。このページは自動で読み込み直します。',
  'Running containers per person': '1 人が同時に動かせるコンテナ',
  'No limit': '制限なし',
  'Each project someone works in runs a container of theirs. Over the limit, starting another one asks them to stop one first; their Home doesn’t count. Idle containers stop by themselves after 30 minutes.':
    'プロジェクトで作業すると、その人のコンテナがプロジェクトごとに動きます。上限を超えて開こうとすると、先にどれかを止めるよう案内します。Home は数えません。使われていないコンテナは 30 分で自動的に止まります。',
  'Everyone was told; Collie restarts at the announced time': '全員に知らせました。予告した時刻に再起動します',
  '{n} running session(s), terminal(s) or preview(s) will be interrupted (conversations resume with the next message). Restart now?':
    '動いているセッション・ターミナル・プレビュー（{n} 件）が中断されます（会話は次のメッセージで再開できます）。今すぐ再起動しますか？',
  'Collie restarts for a moment. Restart now?': 'Collie が少しの間再起動します。今すぐ再起動しますか？',
  'Rolled back by hand from v{from} to v{to} · {time}': 'v{from} から v{to} に手動で戻しました · {time}',
  'Collie restarts to update. {n} session(s), terminal(s) or preview(s) in use now would be interrupted (conversations resume with the next message). When?':
    'アップデートのため Collie が再起動します。今使われているセッション・ターミナル・プレビュー（{n} 件）は中断されます（会話は次のメッセージで再開できます）。いつ再起動しますか？',
  'Collie restarts to update. Nothing is in use right now. When?': 'アップデートのため Collie が再起動します。今は何も使われていません。いつ再起動しますか？',
  'In 5 minutes, telling everyone': '5 分後（全員に予告）',
  'When nothing is in use': '何も使われていないとき',
  Now: '今すぐ',
  'The new version is downloaded and prepared first. “In 5 minutes” then shows everyone a banner and sends a notification; “when nothing is in use” waits until no agent, terminal or preview has been in use for 10 minutes.':
    'どれを選んでも、先に新しいバージョンをダウンロードして準備します。「5 分後」は、そのあと全員にバナーと通知で予告します。「何も使われていないとき」は、エージェント・ターミナル・プレビューが 10 分間使われていない状態になるまで待ちます。',
  '{n} session(s), terminal(s) or preview(s) in use right now.': '今使われているセッション・ターミナル・プレビュー: {n} 件',
  'Restarts at {time}.': '{time} に再起動します。',
  // Admin → Metrics, More → Server metrics
  Metrics: 'メトリクス',
  'Server metrics': 'サーバーメトリクス',
  '1 hour': '1 時間',
  '24 hours': '24 時間',
  '7 days': '7 日',
  '30 days': '30 日',
  '{name} is offline. Its metrics show once it is back.': '{name} はオフラインです。つながるとメトリクスが出ます。',
  '{name} didn’t answer: {error}': '{name} から返事がありません: {error}',
  Servers: 'サーバー',
  'no answer': '返事なし',
  CPU: 'CPU',
  Disk: 'ディスク',
  'load {load} on {n} cores': 'ロードアベレージ {load}（{n} コア）',
  '{n} cores': '{n} コア',
  '{used} of {total}': '{used} / {total}',
  'swap {used}': 'スワップ {used}',
  'In use': '使用中',
  'the fullest disk Collie uses': 'Collie が使うディスクのうち、いちばん埋まっているもの',
  Used: '使用率',
  Received: '受信',
  Sent: '送信',
  Agents: 'エージェント',
  '{n} waiting for an answer': '{n} 件が返事待ち',
  'At work': '作業中',
  'Waiting for an answer': '返事待ち',
  People: '人',
  'with Collie open': 'Collie を開いている人',
  'With Collie open': 'Collie を開いている',
  'project containers running': '動いているプロジェクトのコンテナ',
  'peak {v}': '最大 {v}',
  'Who is using it now': 'いま使っている人',
  'No one right now.': '今は誰もいません。',
  Person: '人',
  'Agents at work': '作業中のエージェント',
  Waiting: '返事待ち',
  'Collie is open': 'Collie を開いています',
  'Only admins see who is using the server.': '誰が使っているかは管理者にしか見えません。',
  'Who sees these': '見られる人',
  'Let everyone see the server’s metrics': '全員にサーバーメトリクスを見せる',
  'They see how loaded the server is and how much Collie is used (Server metrics, in the account menu or under More), but not who is using it or the disks’ paths.':
    'サーバーの負荷と Collie の使われ具合が見られます（アカウントのメニューか「その他」の「サーバーメトリクス」）。誰が使っているかと、ディスクのパスは見えません。',
}

export const patterns: [RegExp, string][] = [
  [
    /^The server's disk is almost full \((\d+)% used at (.+)\), so Collie doesn't start new sessions or containers\. Ask an admin to free space \(Admin → Storage\)\.$/,
    'サーバのディスクがほぼいっぱいです（$2 の使用率 $1%）。新しいセッションやコンテナは開始できません。管理者に空きを作ってもらってください（管理 → ストレージ）。',
  ],
  [
    /^(.+) already exists: the files of a deleted project stay on the server\. Pick another name, or ask an admin to delete the folder \(Admin → Storage\)$/,
    '$1 はすでにあります。プロジェクトを削除してもファイルはサーバに残ります。別の名前にするか、管理者にフォルダを削除してもらってください（管理 → ストレージ）。',
  ],
  [/^type the folder's name \((.+)\) to delete it$/, '削除するには、フォルダ名（$1）を入力してください'],
  [/^that is not a leftover folder \(any more\): scan again$/, 'そのフォルダは削除対象ではありません。もう一度集計してください'],
  [/^keep between 1 and 1000 runs, or 0 for all of them$/, '残す数は 1〜1000 にするか、すべて残すなら 0 にしてください'],
  [/^give a number of days between 1 and 3650, or 0 for never$/, '日数は 1〜3650 にするか、削除しないなら 0 にしてください'],
  [/^allow between 1 and 100 containers per person, or 0 for no limit$/, '1 人あたり 1〜100 にするか、制限しないなら 0 にしてください'],
  [
    /^you already have (\d+) project containers running, the most an admin allows per person\. Stop one first \(Project → Settings → Stop mine\), or wait: containers stop by themselves after (\d+) minutes without use$/,
    'すでにプロジェクトのコンテナが $1 個動いていて、管理者が決めた 1 人あたりの上限です。先にどれかを止めてください（プロジェクト → 設定 → 自分の分を停止）。使われていないコンテナは $2 分で自動的に止まります。',
  ],
  [
    /^you already have (\d+) project containers running, the most an admin allows per person\. Stop one first \(Project → Settings → Stop mine\)$/,
    'すでにプロジェクトのコンテナが $1 個動いていて、管理者が決めた 1 人あたりの上限です。先にどれかを止めてください（プロジェクト → 設定 → 自分の分を停止）。',
  ],
]

export default ja
