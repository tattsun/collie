// Projects, project settings, new session page and sidebar.
const ja: Record<string, string> = {
  // ---- ProjectSettings: agent image
  'Agent image': 'エージェント用イメージ',
  Image: 'イメージ',
  Status: '状態',
  'Building…': 'ビルド中…',
  'Build failed': 'ビルド失敗',
  Ready: '待機中',
  Built: '作成済み',
  'Not built yet': '未ビルド',
  'Rebuild (update agents)': '再ビルド（エージェントを更新）',
  'It gets the newest agents. A container switches to it once nothing is at work in it.': '最新のエージェントが入ります。各コンテナは、作業しているものがなくなったときに新しいイメージに切り替わります。',
  'Building agent image…': 'エージェント用イメージをビルド中…',
  'Image build failed': 'イメージのビルドに失敗しました',

  // ---- Agent images (Settings → Containers and storage, Project → Settings)
  'Agent images': 'エージェント用イメージ',
  'New image': '新しいイメージ',
  'Your own steps, on top of Collie’s standard one': 'Collie 標準の上に、独自の手順を足します',
  'Collie standard': 'Collie 標準',
  Details: '詳細',
  'Default image': 'デフォルトのイメージ',
  'For Home, and projects that don’t pick one': 'Home と、イメージを選んでいないプロジェクト',
  'Projects that use it switch to the default image.': '使っているプロジェクトは、デフォルトのイメージに切り替わります。',
  'Default ({name})': 'デフォルト（{name}）',
  'Projects run Collie’s standard image unless you add images of your own on top of it, with what your teams need: packages, your company’s certificates, internal tools. Whoever manages a project picks one in its settings.':
    'プロジェクトは Collie の標準イメージで動きます。その上にチームに必要なもの（パッケージ、社内の証明書、社内ツールなど）を足した独自のイメージを追加でき、プロジェクトを管理する人がプロジェクトの設定で選べます。',
  'Projects that don’t pick an image, and everyone’s Home, run “{name}” from their next start. Continue?':
    'イメージを選んでいないプロジェクトと全員の Home が、次の起動から「{name}」で動きます。続行しますか？',
  'Delete the image “{name}”?\n\nProjects that use it switch to the default image the next time they start.':
    'イメージ「{name}」を削除しますか？\n\nこのイメージを使っているプロジェクトは、次の起動からデフォルトのイメージに切り替わります。',
  'e.g. Android, Data science': '例: Android、データ分析',
  'Added on top of Collie’s standard image, so no {from} line is needed. The steps run as root while building; agents still run as the server user. A multi-stage build ends with {base}.':
    'Collie の標準イメージの上に追加されるので、{from} 行は不要です。各ステップはビルド中に root で実行されますが、エージェントはこれまでどおりサーバのユーザーとして動きます。マルチステージビルドでは最後を {base} にしてください。',
  'Build again without the cache, to get newer packages': 'キャッシュを使わずにビルドし直して、新しいパッケージを取り込みます',
  Rebuild: '再ビルド',
  'Save & build': '保存してビルド',
  'Create & build': '作成してビルド',
  'Rebuilding… (projects run the previous build)': '再ビルド中…（プロジェクトは前回のビルドで動きます）',
  'Build failed — projects run the previous build': 'ビルド失敗（プロジェクトは前回のビルドで動きます）',
  'Built (older version)': '作成済み（古い版）',
  'Images are defined in {link}.': 'イメージは {link} で定義します。',
  'Settings → Containers and storage → Agent images': '設定 → コンテナと容量 → エージェント用イメージ',
  'Admins define the images; whoever manages the project picks one.': 'イメージは管理者が用意し、プロジェクトを管理する人が選びます。',

  // ---- ProjectSettings: where agents run
  'Agents in this project are working. Saving restarts them in the new environment. Continue?':
    'このプロジェクトのエージェントが作業中です。保存すると新しい環境で再起動します。続行しますか？',
  'Saved — agents use the new settings on their next message': '保存しました。エージェントは次のメッセージから新しい設定を使います',
  'Kill everything running in “{name}” right now (all members)?\n\nAgents and shells are terminated immediately. Conversations can be resumed afterwards.':
    '「{name}」で実行中のものをすべて今すぐ強制停止しますか？（全メンバー対象）\n\nエージェントとシェルは即座に終了します。会話は後から再開できます。',
  Killed: '強制停止しました',
  Stopped: '停止しました',
  'Where agents run': 'エージェントの実行場所',
  'Isolated container': '隔離コンテナ',
  'Directly on the server': 'ホスト実行',
  'Each member’s agents and terminals run in their own rootless container for this project: only this folder is visible, with resource limits and no access to your LAN or tailnet.':
    '各メンバーのエージェントとターミナルは、このプロジェクト専用の rootless コンテナで動きます。見えるのはこのフォルダだけで、リソース上限が適用され、LAN や tailnet にはアクセスできません。',
  'Agents run as the server user with full access to its files and network. Use only for projects you trust.':
    'エージェントはサーバのユーザーとして動き、そのファイルとネットワークにフルアクセスできます。信頼できるプロジェクトでのみ使ってください。',
  'Resource limits are not enforced on this server: Collie is not running under a systemd user session (see deploy/install.sh).':
    'このサーバではリソース上限が適用されません。Collie が systemd のユーザーセッション下で動いていません（deploy/install.sh を参照）。',
  Memory: 'メモリ',
  CPUs: 'CPU',
  Processes: 'プロセス数',
  '{value} (default)': '{value}（デフォルト）',
  none: 'なし',
  Save: '保存',

  // ---- ProjectSettings: its rows
  'As usual': 'ふだんと同じ',
  'As in {name}': '「{name}」と同じ',
  'For the paddock {name}': 'パドック「{name}」で',
  'Not set': '未設定',
  '{n} for this project only': 'うち {n} 個はこのプロジェクトだけ',
  'The server’s, yours, and what is in the repository': 'サーバー全体、自分、リポジトリのもの',
  Where: '実行場所',
  'Admins change this': '変えられるのは管理者だけです',
  'An owner of its group who is an admin changes this': '変えられるのは、管理者でもあるグループのオーナーだけです',
  'A group’s projects always run in containers.': 'グループのプロジェクトは、必ずコンテナで動きます。',
  'Projects in a paddock always run in containers.': 'パドックの中のプロジェクトは、必ずコンテナで動きます。',
  'No limits': '上限なし',
  'For each member’s container here. Empty: as for the others.': 'このプロジェクトの、メンバーそれぞれのコンテナの上限です。空ならデフォルトを使います。',
  'Containers inside (Podman)': 'コンテナの中のコンテナ（Podman）',
  'None running': '動いていない',
  'Whole internet': 'インターネット全体',
  'Allowlist, 1 host': '許可リスト（1 件）',
  'Allowlist, {n} hosts': '許可リスト（{n} 件）',
  'Hosts agents may reach': 'エージェントが接続できるホスト',
  'Code and issues': 'コードと Issue',
  'No longer read by agents': 'エージェントはもう読みません',
  '1 file': '1 ファイル',
  '{n} files': '{n} ファイル',
  'This was changed on another device meanwhile. Here is what it is now.': 'その間に、ほかの端末で変更されました。いまの内容を表示しています。',
  // ---- SettingsProjects.tsx: Settings → Projects
  'Your projects': '自分のプロジェクト',
  'What each is set to, and a new one': 'それぞれの設定と、新しいプロジェクト',
  'No projects yet': 'プロジェクトはまだありません',
  'A new folder, a repository to clone, or a folder on the server': '新しいフォルダ、clone するリポジトリ、サーバーにあるフォルダから',

  // ---- ProjectSettings: containers
  Containers: 'コンテナ',
  'None yet — they start with the first agent or terminal.': 'まだありません。最初のエージェントまたはターミナルの起動時に開始します。',
  You: '自分',
  '{n} procs': '{n} プロセス',
  stopped: '停止中',
  'Limits are configured but not enforced on this host.': 'リソース上限は設定されていますが、このホストでは適用されていません。',
  'Image: {status}': 'イメージ: {status}',
  'building…': 'ビルド中…',
  'build failed': 'ビルド失敗',
  ready: '準備完了',
  'built on first use': '初回使用時にビルド',
  details: '詳細',
  'Stop everything': 'すべて停止',
  'Kill now': '今すぐ強制停止',
  'Containers also stop by themselves when nothing has used them for a while.': 'コンテナはしばらく使われないと自動的に停止します。',

  // ---- ProjectSettings: secrets, skills & MCP
  'Project secrets': 'プロジェクトのシークレット',
  'KEY=VALUE lines exported in this project’s containers (for every member) — e.g. {code} scoped to this repository. Other members see their names, not their values.':
    'このプロジェクトのコンテナで export される KEY=VALUE 形式の行です（全メンバー共通）。例: このリポジトリ専用の {code}。ほかのメンバーには名前だけが見え、値は見えません。',
  'KEY=VALUE lines exported in this project’s containers — e.g. {code} scoped to this repository.':
    'このプロジェクトのコンテナで export される KEY=VALUE 形式の行です。例: このリポジトリ専用の {code}。',
  'KEY=VALUE lines exported to this project’s agents, shells and clones on the server — e.g. {code} scoped to this repository.':
    'このプロジェクトのサーバ上のエージェント・シェル・clone で export される KEY=VALUE 形式の行です。例: このリポジトリ専用の {code}。',
  'Saved — applies to agents and shells started from now on': '保存しました。これから起動するエージェントとシェルに反映されます',
  'Skills & MCP': 'skill・MCP',

  // ---- Projects: new project form
  'New folder': '新規フォルダ',
  'Clone repo': 'リポジトリをclone',
  'Existing folder': '既存フォルダ',
  'Repository URL': 'リポジトリの URL',
  "Cloned on the server with the server user's git setup and your environment, where private GitHub repositories use your GitHub connection (Settings → GitHub) or a GH_TOKEN.":
    'サーバ上で、サーバのユーザーの git の設定と自分の環境変数を使って clone します。private な GitHub リポジトリには、自分の GitHub の接続（設定 → GitHub）か GH_TOKEN が使われます。',
  'GitHub account': 'GitHub アカウント',
  'Clones with this account, which your agents then use in the project. Change it later in the project’s Settings.':
    'このアカウントで clone し、このプロジェクトのエージェントもこのアカウントを使います。あとからプロジェクトの設定で変えられます。',
  'https:// only. Cloned inside your container for the project, where private GitHub repositories use your GitHub connection (Settings → GitHub) or a GH_TOKEN.':
    'https:// のみ対応です。clone はこのプロジェクトの自分のコンテナの中で行い、private な GitHub リポジトリには、自分の GitHub の接続（設定 → GitHub）か GH_TOKEN が使われます。',
  'Path on the server': 'サーバ上のパス',
  '{home}/my-app or /srv/code/app': '{home}/my-app または /srv/code/app',
  Name: '名前',
  '(optional)': '（任意）',
  'derived from the URL': 'URL から自動設定',
  'Initialize a git repository': 'git リポジトリを初期化',
  Owner: '所有者',
  'Me (personal)': '自分（個人）',
  'Group: {name}': 'グループ: {name}',
  'Shared with every member of the group.': 'グループの全メンバーと共有されます。',
  'Run agents in an isolated container (recommended)': 'エージェントを隔離コンテナで実行（推奨）',
  'Its own sandbox with resource limits, only this folder visible, no LAN/tailnet access.':
    'リソース上限付きの専用サンドボックスです。見えるのはこのフォルダだけで、LAN/tailnet にはアクセスできません。',
  'Needs podman on the server.': 'サーバに Podman が必要です。',
  Clone: 'clone',
  'Add project': 'プロジェクトを追加',
  'Create project': 'プロジェクトを作成',

  // ---- Projects: list and project page
  Back: '戻る',
  Projects: 'プロジェクト',
  'New project': '新規プロジェクト',
  'Project not found.': 'プロジェクトが見つかりません。',
  'All projects': 'すべてのプロジェクト',
  'All except Home': 'Home 以外',
  // (ProjectPicker.tsx, the sidebar's project list: found by part of the name)
  'Find a project': 'プロジェクトを探す',
  'Find a project…': 'プロジェクトを探す…',
  'Filter projects': 'プロジェクトを絞り込む',
  'Press / to filter': '/ で絞り込み',
  'No projects match.': '一致するプロジェクトはありません。',
  Recent: '最近使ったもの',
  'cloning…': 'clone 中…',
  'Clear the search': '入力を消す',
  'Remove project “{name}” from Collie?\n\nIts {n} session(s), its {m} issue(s) and its schedules are deleted, for everyone. Files in {path} are NOT touched.':
    'プロジェクト「{name}」を Collie から削除しますか？\n\nこのプロジェクトのセッション {n} 件、Issue {m} 件、定期実行は、全員の分が削除されます。{path} 内のファイルには一切手を加えません。',
  isolated: '隔離',
  host: 'ホスト実行',
  cloning: 'clone 中',
  'clone failed': 'clone 失敗',
  'The clone failed': 'clone に失敗しました',
  'The clone runs inside the container of whoever clones it, with their environment: a private GitHub repository needs their GitHub connection to reach it (Settings → GitHub), or a GH_TOKEN that can read it in Settings → Environment and secrets or in this project’s secrets (Settings).':
    'clone は、clone する人のコンテナの中で、その人の環境変数を使って行います。private な GitHub リポジトリには、そのリポジトリを使える GitHub の接続（設定 → GitHub）か、読み取れる GH_TOKEN を「設定 → 環境変数とシークレット」かこのプロジェクトのシークレット（設定）に入れておく必要があります。',
  "The clone runs on the server with the server user's git setup and the environment of whoever clones it: a private GitHub repository needs their GitHub connection to reach it (Settings → GitHub), or a GH_TOKEN that can read it in Settings → Environment and secrets or in this project’s secrets (Settings).":
    'clone は、サーバ上で、サーバのユーザーの git の設定と clone する人の環境変数を使って行います。private な GitHub リポジトリには、そのリポジトリを使える GitHub の接続（設定 → GitHub）か、読み取れる GH_TOKEN を「設定 → 環境変数とシークレット」かこのプロジェクトのシークレット（設定）に入れておく必要があります。',
  'Clone again': 'もう一度 clone',
  'Its owner can clone it again.': 'もう一度 clone できるのは、このプロジェクトのオーナーです。',
  Session: 'セッション',
  Sessions: 'セッション',
  Changes: '変更',
  Terminal: 'ターミナル',
  Settings: '設定',
  'No sessions in this project yet.': 'このプロジェクトにはまだセッションがありません。',
  'Everything here is archived.': 'すべてアーカイブ済みです。',
  'Remove project': 'プロジェクトを削除',

  // ---- NewSession
  'Welcome to Collie': 'Collie へようこそ',
  'Create a project, then start Claude Code or Codex sessions on it from any device.':
    'プロジェクトを作成すると、どの端末からでも Claude Code や Codex のセッションを始められます。',
  'Create a project': 'プロジェクトを作成',
  'What should we work on?': '何に取り組みますか？',
  'Describe a task for {agent}…': '{agent} に頼むタスクを入力…',
  'Start session': 'セッションを開始',
  Project: 'プロジェクト',
  'Claude Code plugins installed for every member’s agents in this project. Plugins enabled in the repository’s {file} are installed too.':
    'このプロジェクトで、メンバー全員のエージェントに入れる Claude Code のプラグインです。リポジトリの {file} で有効にしたプラグインも入ります。',
  'Claude Code plugins installed for your agents in this project. Plugins enabled in the repository’s {file} are installed too.':
    'このプロジェクトでエージェントに入れる Claude Code のプラグインです。リポジトリの {file} で有効にしたプラグインも入ります。',
  'What your agents get here': 'このプロジェクトで自分のエージェントに入るもの',
  'Installed into your container before Claude starts; changes apply to agents started from now on.': 'Claude の起動前に自分のコンテナへインストールします。変更は、これから起動するエージェントに反映されます。',
  'Allow containers inside (Podman)': 'コンテナの中でコンテナを動かせるようにする（Podman）',
  'For projects that run containers, such as a docker compose setup, or that develop container tooling such as Collie itself. The containers keep running as the server user’s ids, but can switch between their own ids and reach more of the kernel (FUSE, tun devices, nested namespaces with their own /proc). Only for projects whose agents and images you trust.':
    'docker compose の構成のようにコンテナを動かすプロジェクトや、Collie 自体などコンテナを扱うものの開発用です。コンテナは引き続きサーバユーザーの ID で動きますが、コンテナ内の ID を切り替えられるようになり、カーネルの機能（FUSE、tun デバイス、独自の /proc を持つ入れ子の名前空間）にも触れられるようになります。エージェントとイメージを信頼できるプロジェクトだけに使ってください。',

  // ---- ProjectSettings: network
  Network: 'ネットワーク',
  Internet: 'インターネット',
  'Allowlist only': '許可リストのみ',
  'The project’s owner manages this setting.': 'この設定はプロジェクトのオーナーが管理します。',
  'Agents and terminals reach only the hosts below and the agents’ own services, through Collie’s proxy. Tools that use the HTTPS_PROXY variable work (curl, git over https, npm, pip, Go, browsers); SSH and other direct connections can’t get out.':
    'エージェントとターミナルは、Collie のプロキシを通して、下のホストとエージェント自身のサービスにだけ接続できます。HTTPS_PROXY 変数を使うツール（curl、https の git、npm、pip、Go、ブラウザなど）は動きますが、SSH などの直接の接続は外に出られません。',
  'Agents and terminals can reach any host on the internet, but not your LAN, tailnet or this server.':
    'エージェントとターミナルはインターネット上のどのホストにも接続できます。LAN・tailnet・このサーバには接続できません。',
  'One per line: {a} (that host), {b} (its subdomains), {c} (one port), or an IP address or range. Private addresses, such as a NAS, can be reached only when listed by address.':
    '1 行に 1 つ: {a}（そのホスト）、{b}（そのサブドメイン）、{c}（ポートを限定）、または IP アドレスや範囲。NAS などのプライベートアドレスは、アドレスで書いたときだけ接続できます。',
  'Always allowed: the agents’ own services': '常に許可: エージェント自身のサービス',
  'Also Amazon Bedrock (bedrock-runtime and bedrock in the account’s region) for members whose Claude account uses it.':
    'Claude アカウントで Amazon Bedrock を使うメンバーには、そのリージョンの Bedrock（bedrock-runtime と bedrock）も許可します。',
  'And Google’s, for members who use Antigravity or Claude on Vertex AI. Google’s front passes a request for any Google service on at each of its names (Cloud Storage among them), so only those members’ containers get them.':
    'Google のものは、Antigravity か Vertex AI の Claude を使うメンバーのコンテナにだけ許可します。Google の入口は、どの名前でも Google のほかのサービス（Cloud Storage など）へのリクエストを通すためです。',
  'Changes to the list apply right away. Switching between Internet and an allowlist restarts the project’s containers.':
    'リストの変更はすぐに反映されます。「インターネット」と「許可リストのみ」を切り替えると、プロジェクトのコンテナが再起動します。',
  'Saved — the project’s containers restart with the new network': '保存しました。プロジェクトのコンテナは新しいネットワーク設定で再起動します',
  'Saved — applies right away': '保存しました。すぐに反映されます',
  'Allowed {host}': '{host} を許可しました',
  'Recent connections': '最近の接続',
  'None since Collie started.': 'Collie の起動以降、まだありません。',
  'private address': 'プライベートアドレス',
  'not TLS for this host': 'このホスト宛ての TLS ではない',
  'asked for {name}': '{name} を求めた',
  '{name} (cloning…)': '{name}（clone 中…）',
  '{name} (clone failed)': '{name}（clone 失敗）',
  Agent: 'エージェント',
  "`{agent}` was not found on the server's PATH.": 'サーバの PATH に `{agent}` が見つかりません。',
  'How to install it for host-run projects': 'ホスト実行のプロジェクト向けのインストール方法',
  Permissions: '権限モード',
  Model: 'モデル',
  Default: 'デフォルト',
  'Make these my defaults': 'これを既定にする',
  'Saved as your default': '既定として保存しました',
  'Change defaults': '既定を変更',
  'Work on a new branch in its own checkout, so parallel sessions never collide.':
    '専用のチェックアウトで新しいブランチを作って作業するため、並行するセッション同士が衝突しません。',
  'Requires a git repository.': 'git リポジトリが必要です。',
  'collie/<id> from {base}': '{base} から collie/<id> を作成',
  Personal: '個人',
  Group: 'グループ',

  // ---- Sidebar
  Sidebar: 'サイドバー',
  'Hide the sidebar ({key})': 'サイドバーを畳む（{key}）',
  'Show the sidebar ({key})': 'サイドバーを開く（{key}）',
  'Needs your input': '入力待ち',
  'Needs you · {n}': '要対応 · {n}',
  // (what a waiting session asks, in its row: "Approval Run the test suite")
  Approval: '承認',
  'Home may answer': 'Home が答えるかも',
  // (the rows Home's conversations and other people have: SessionGroups.tsx)
  Background: '裏で実行中',
  'New reply': '新しい返事',
  'New result': '新しい結果',
  'Continues {time}': '{time} に続行',
  ', ': '、',
  '1 needs you': '要対応 1',
  '{n} need you': '要対応 {n}',
  '{n} working': '作業中 {n}',
  '1 new result': '新しい結果 1',
  '{n} new results': '新しい結果 {n}',
  '{n} finished': '終わった {n} 本',
  '{n} archived': 'アーカイブ済み {n} 本',
  'Archive…': 'アーカイブ…',
  'Sessions started from “{title}”': '「{title}」が始めたセッション',
  'Other sessions Home started': 'Home が始めたほかのセッション',
  'New conversation with Home': 'Home と新しい会話を始める',
  'Not used lately · {n}': 'しばらく使っていない会話 {n}',
  '{name}’s sessions': '{name}さんのセッション',
  'Other members': 'ほかのメンバー',
  'Create a project to get started.': 'まずはプロジェクトを作成しましょう。',
  'No sessions yet.': 'まだセッションがありません。',
  'New session': '新規セッション',
  'Hide archived ({n})': 'アーカイブを隠す（{n}）',
  'Show archived ({n})': 'アーカイブを表示（{n}）',
  '{busy} active · {n}': '{busy} 件稼働中 · {n}',
  online: 'オンライン',
  offline: 'オフライン',
  connecting: '接続中…',
  New: '新規',
  'Account menu': 'アカウントメニュー',
  '{name} — account': '{name} — アカウント',
  Groups: 'グループ',
  Admin: '管理',
  'Sign out': 'ログアウト',
  Notifications: '通知',
  'Notifications on': '通知オン',
  'Notifications off': '通知オフ',
  // settings that wait for a container to restart (Pending.tsx)
  'Saved — each container applies it when it next restarts': '保存しました。各コンテナの次の再起動で反映されます',
  'Changes to the settings or image apply at the next restart, as the container is in use. It restarts by itself once no agent is at work and no terminal is open.':
    '設定やイメージの変更は、使用中のため次の再起動で反映されます。作業中のエージェントがなくなり、ターミナルが閉じられると、自動で再起動します。',
  'Restart now': '今すぐ再起動',
  'Restart the container now?': 'コンテナを今すぐ再起動しますか？',
  'Restart the containers of {names} now?': '{names} のコンテナを今すぐ再起動しますか？',
  'Agents at work in it stop, and its terminals close, with anything running in them. Conversations resume on the next message.':
    '作業中のエージェントは止まり、ターミナルは中で動いているものごと閉じます。会話は、次のメッセージで再開します。',
  'Restarted — agents use the new settings from their next message': '再起動しました。エージェントは次のメッセージから新しい設定で動きます',
  'waiting to restart': '再起動待ち',
  'Raise the memory limit in the project’s settings': 'プロジェクトの設定でメモリの上限を上げる',
  // ---- ProjectSettings: a member's own container; personal credentials in project secrets
  'Stop mine': '自分の分を停止',
  'Kill mine now': '自分の分を今すぐ強制停止',
  'These stop your own agents, shells and container. The project’s owner or an admin can stop everyone’s.':
    'これらが止めるのは、あなた自身のエージェント、シェル、コンテナだけです。全員の分を止められるのは、プロジェクトのオーナーか管理者です。',
  'Kill everything running in your container for “{name}” right now?\n\nYour agents and shells are terminated immediately. Conversations can be resumed afterwards.':
    '「{name}」のあなたのコンテナで実行中のものをすべて今すぐ強制停止しますか？\n\nあなたのエージェントとシェルは即座に終了します。会話は後から再開できます。',
  '{names} looks like a personal credential. Every member’s agents in this project would use it, in place of their own, and could reveal it. Each member can set their own in Settings → Environment and secrets instead.':
    '{names} は個人の認証情報のようです。このプロジェクトでは全メンバーのエージェントが、各自のものの代わりにこれを使い、内容を漏らすこともありえます。各メンバーが「設定 → 環境変数とシークレット」に自分のものを設定するほうが安全です。',
  'Saved — every member’s agents in this project now use {names}': '保存しました。このプロジェクトでは全メンバーのエージェントが {names} を使います',
  'They can’t set what decides an agent’s account or traffic or what it runs (ANTHROPIC_*, CLAUDE_*, OPENAI_*, CODEX_*, proxies, certificates, NODE_OPTIONS, LD_*, PATH, git’s ssh and config…): each member’s own account settings win.':
    'エージェントのアカウント、通信先、実行するものを左右する変数（ANTHROPIC_*、CLAUDE_*、OPENAI_*、CODEX_*、プロキシ、証明書、NODE_OPTIONS、LD_*、PATH、git の ssh や設定など）は設定できません。各メンバー自身のアカウント設定が優先されます。',
  'Ignored: {names}. Project secrets can’t set an agent’s account, proxy, certificates or startup code; remove them to save.':
    '無視されています: {names}。プロジェクトのシークレットでは、エージェントのアカウント、プロキシ、証明書、起動時に読み込むコードは設定できません。保存するには削除してください。',
  'Your agents and terminals here also get these variables from the project’s secrets:': 'このプロジェクトのあなたのエージェントとターミナルには、プロジェクトのシークレットから次の変数も渡されます:',
  'This project has no secrets for your agents.': 'このプロジェクトには、あなたのエージェントに渡されるシークレットはありません。',
  'Only the project’s owner sees and changes their values. They never take the place of your own Claude account.':
    '値を見たり変えたりできるのはプロジェクトのオーナーだけです。あなた自身の Claude アカウントの代わりに使われることはありません。',
  // ---- Clean check (ProjectCheck in Checks.tsx)
  'Check command': 'チェックコマンド',
  'A shell command that checks a session’s committed work, such as its tests. Run it from a session’s Changes tab. It runs in a new container: a fresh clone of the session’s branch, with the project’s image and limits, without the agents’ files, anyone’s accounts or the project’s secrets.':
    'セッションのコミット済みの作業をチェックするシェルコマンドです（テストなど）。セッションの「変更」タブから実行します。新しいコンテナで、セッションのブランチを新しくクローンして動きます。プロジェクトのイメージと上限を使い、エージェントのファイル、誰のアカウントも、プロジェクトのシークレットも入りません。',
  'This project’s containers reach only allowed hosts, so the check has no network.': 'このプロジェクトのコンテナは許可したホストにしか接続できないため、チェックはネットワークなしで動きます。',
  'It can reach the internet, as the project’s containers do.': 'プロジェクトのコンテナと同じく、インターネットに接続できます。',
  'None set. The project’s owner can set one.': '未設定です。プロジェクトのオーナーが設定できます。',
  'Home has no checks': 'Home にはチェックはありません',

  // ---- ProjectSettings: old shared auto memory of group projects
  'Old shared auto memory': '以前の共有 auto memory',
  'Claude’s auto memory in this project used to be shared by all members, so what one member’s agent noted about them (their accounts, how they like to work) reached everyone’s agents. Now each member has their own, and agents no longer read these notes. Move what still helps everyone into the repository’s {file}, then delete them. Only the group’s owners see this.':
    'このプロジェクトの Claude の auto memory は、以前はメンバー全員で共有していました。そのため、あるメンバーのエージェントがその人について書いたこと（アカウントや、仕事の進め方の好み）が、全員のエージェントに届いていました。今はメンバーごとに別になり、エージェントはここにあるメモを読みません。全員に役立つものはリポジトリの {file} に移してから、削除してください。これが見えるのはグループのオーナーだけです。',
  'Only the start of this file is shown.': 'このファイルは先頭だけを表示しています。',
  'Other items (folders, links, or more files than shown): {n}. Deleting removes them too.': 'ほかの項目（フォルダ、リンク、表示しきれないファイル）: {n} 件。削除するとこれらも消えます。',
  'To have an agent do the moving, copy everything and paste it into a session.': 'エージェントに移してもらうときは、すべてコピーしてセッションに貼り付けてください。',
  'Delete the old shared auto memory of “{name}”? This can’t be undone.': '「{name}」の以前の共有 auto memory を削除しますか？元に戻せません。',
  // ---- GPU (ProjectSettings)
  GPU: 'GPU',
  None: 'なし',
  '(not on this server)': '（このサーバーにはありません）',
  '(not on {name})': '（{name} にはありません）',
  'Runs on another server': '別のサーバーで動いています',
  '{name} (offline)': '{name}（オフライン）',
  'The containers get this GPU of the server’s, shared with every project that has it. Agents then reach the GPU’s kernel driver, so give it only to projects whose agents and images you trust.':
    'コンテナにサーバーのこの GPU を渡します。同じ GPU を持つほかのプロジェクトと共有します。エージェントが GPU のカーネルドライバに触れるようになるので、エージェントとイメージを信頼できるプロジェクトにだけ渡してください。',
  'GPUs are for isolated projects': 'GPU はコンテナで動くプロジェクト用です',
}
export default ja
