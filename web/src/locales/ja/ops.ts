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
  'work copies': '作業コピー',
  'work copy': '作業コピー',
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
  'Older runs’ sessions are deleted with their work copies, except sessions someone continued, sessions still at work and work copies with uncommitted changes.':
    'それより古い実行のセッションは、作業コピーごと削除します。続けて使ったセッション、作業中のセッション、コミットしていない変更がある作業コピーは残します。',
  'Delete archived sessions': 'アーカイブしたセッションを削除',
  Never: 'しない',
  'after {n} days': '{n} 日後',
  'Counted from a session’s last activity. Work copies with uncommitted changes are kept. A branch is deleted only when the default branch has all its commits.':
    'セッションの最後の動きから数えます。コミットしていない変更がある作業コピーは残します。ブランチは、そのコミットがすべてデフォルトブランチに入っているときだけ削除します。',
  'Scanning…': '集計中…',
  'Scan again': 'もう一度集計',
  Scan: '集計',
  'Scanning measures every project, work copy and container folder. It can take a few minutes on a big server.':
    'すべてのプロジェクト・作業コピー・コンテナのフォルダを調べます。大きなサーバでは数分かかることがあります。',
  'Scanned {time}, in {secs} s. Sizes are what the files take on disk.': '{time}に集計（{secs} 秒）。サイズはディスク上の使用量です。',
  'Some folders couldn’t be read completely; their sizes are too low: {list}': '一部のフォルダを読みきれなかったため、サイズが実際より小さくなっています: {list}',
  'By project': 'プロジェクト別',
  'group {name}': 'グループ {name}',
  'By user': 'ユーザー別',
  'Their containers’ home folders and storage, and the sessions they started (work copies, timelines, attachments). Personal projects’ folders are counted under projects.':
    'コンテナのホームフォルダとストレージ、そのユーザーが始めたセッション（作業コピー・履歴・添付）の合計です。個人プロジェクトのフォルダはプロジェクト別に数えます。',
  sessions: 'セッション',
  'settings & Home': '設定と Home',
  'Largest sessions': '大きいセッション',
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
]

export default ja
