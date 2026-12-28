// Paddocks (Paddocks.tsx, and where projects, sessions and Homes show
// their paddock), plus the server's paddock messages. Paddock is パドック.
const ja: Record<string, string> = {
  Paddock: 'パドック',
  Paddocks: 'パドック',
  'the default paddock': 'デフォルトのパドック',
  'The default paddock': 'デフォルトのパドック',
  'a paddock': 'パドック',
  'a paddock you no longer see': '見えなくなったパドック',
  'Open the Home of {name}': '{name} の Home を開く',
  'In the paddock {name}: only its Home sees it': 'パドック「{name}」に入っています。見えるのはそのパドックの Home だけです',
  'Home · {name}': 'Home · {name}',
  'Open Home · {name}': 'Home · {name} を開く',
  'Sees only the projects in {name}': '{name} のプロジェクトだけを見ます',
  'This Home is behind the wall of {name}.': 'この Home は {name} の壁の内側にあります。',
  'It sees only the {n} project(s) in {name}, their sessions, issues, epics and schedules. Your other Homes can’t see in here, nor this one out.':
    '見えるのは {name} の {n} 件のプロジェクトと、そのセッション、Issue、Epic、スケジュールだけです。あなたのほかの Home からはここが見えず、この Home からも外は見えません。',
  'It has no internet of its own: only your agents’ services and the hosts allowed for {name} ({n}).': '自分のインターネット接続はありません。出られるのは、エージェントのサービスと、{name} で許可したホスト（{n} 件）だけです。',
  'Your Home in the default paddock': 'デフォルトのパドックの Home',
  'Manage paddocks': 'パドックを管理',
  'The group’s owners choose it.': 'グループのオーナーが決めます。',
  'Its owner chooses it.': '持ち主が決めます。',
  'Sessions in this project can still reach the whole internet: the paddock walls off Home, not them. For a customer’s work, put the project on an allowlist (Network, below).':
    'このプロジェクトのセッションは、今もインターネット全体に出られます。パドックが囲うのは Home で、セッションではありません。顧客の作業なら、下の「ネットワーク」でプロジェクトを許可リストにしてください。',
  'Moved to {name}; {n} Home conversation(s) archived': '{name} へ移しました。Home の会話を {n} 件アーカイブしました',
  'Moved to {name}; {n} Home conversation(s) deleted': '{name} へ移しました。Home の会話を {n} 件削除しました',
  'Moved to {name}': '{name} へ移しました',
  'Move {project} to {name}': '{project} を {name} へ移す',
  'It can’t move yet:': 'まだ移せません:',
  'From now on only the Home of {name} sees it. The Home of {from} can’t any more, but what it already read stays with it.':
    'これからは {name} の Home だけが見ます。{from} の Home からは見えなくなりますが、すでに読んだ内容はその Home に残ります。',
  'Home conversations in {from} that may have read it': '{from} で、このプロジェクトを読んだかもしれない Home の会話',
  'None of yours.': 'あなたの会話にはありません。',
  'They still hold what they read. Archiving alone keeps them readable to that Home: delete the ones it must not keep.':
    'これらの会話には、読んだ内容が残っています。アーカイブするだけでは、その Home からはまだ読めます。残してはいけない会話は削除してください。',
  'What becomes of the ones you tick': 'チェックした会話をどうするか',
  'Delete them': '削除する',
  'Archive them': 'アーカイブする',
  'Deleted, they are gone for good, for that Home too.': '削除すると、その Home からも完全に消えます。',
  'Archived, they leave your list, but that Home can still read them and what they read.':
    'アーカイブすると一覧からは消えますが、その Home からは会話も、そこで読んだ内容もまだ読めます。',
  'Move it and delete {n}': '移して {n} 件を削除',
  'Move it and archive {n}': '移して {n} 件をアーカイブ',
  '(untitled)': '（無題）',
  'Archived · that Home still reads it': 'アーカイブ済み · その Home はまだ読めます',
  'That Home’s workspace and memory may hold notes about it too: look through them in its Terminal (CLAUDE.md and AGENTS.md are Collie’s; NOTES.md and the agents’ memory are its own).':
    'その Home の作業フォルダとメモリにも、このプロジェクトのことが残っているかもしれません。その Home のターミナルで見直してください（CLAUDE.md と AGENTS.md は Collie のもの、NOTES.md とエージェントのメモリは Home 自身のものです）。',
  '{n} other member(s) have a Home in {from} that may have read it: tell them.': 'ほかのメンバー {n} 人の {from} の Home も、このプロジェクトを読んだかもしれません。知らせてください。',
  'These schedules your Home made in it pause, as their instructions were written in {from}: {list}': '次のスケジュールは Home が {from} で作ったものなので、一時停止します: {list}',
  '{n} of your answer rules for it are deleted: they were for the Home of {from}.': 'このプロジェクトの答えのルールを {n} 件削除します。{from} の Home のためのルールだったからです。',
  'These epics move along with it, with their description, contract and notes: {list}': '次の Epic も、説明、契約、ノートごと一緒に移ります: {list}',
  'Moving asks for your passkey, unless you confirmed it in the last 2 minutes, and is recorded in the activity log.': '移すときは、2 分以内に確かめていなければパスキーの確認があり、アクティビティに記録されます。',
  'Move it': '移す',
  'Paddock {name} made': 'パドック「{name}」を作りました',
  'Put a project in a paddock in its Settings. A group’s projects go in the group’s paddocks, which its owners make.':
    'プロジェクトをパドックに入れるのは、そのプロジェクトの「設定」からです。グループのプロジェクトは、グループのオーナーが作ったグループのパドックに入れます。',
  'Paddocks need containers (Podman) on the server.': 'パドックを使うには、サーバーにコンテナ（Podman）が必要です。',
  'New paddock': '新しいパドック',
  'e.g. Acme': '例: A社',
  'Group {name}': 'グループ {name}',
  'Hosts its Home may reach, besides your agents’ services (one per line, *.example.com for subdomains)': 'エージェントのサービスのほかに、Home が出られるホスト（1 行に 1 つ。サブドメインは *.example.com）',
  'Make the paddock': 'パドックを作る',
  'Delete the paddock {name}?\n\nIts Homes are deleted with it: every member’s conversations there, its workspace and its memory. Its epics stay, for people.':
    'パドック「{name}」を削除しますか？\n\nそのパドックの Home も一緒に削除されます。メンバー全員のそこでの会話、作業フォルダ、メモリが消えます。Epic は人のために残ります。',
  'Paddock {name} deleted': 'パドック「{name}」を削除しました',
  '{n} project(s)': 'プロジェクト {n} 件',
  'Move its projects out first': '先にプロジェクトをほかへ移してください',
  'Its Home may reach: {hosts}': 'Home が出られる先: {hosts}',
  'only your agents’ services': 'エージェントのサービスだけ',
  'All projects in this paddock': 'このパドックのすべてのプロジェクト',

  // ---- Activity
  '{who} made the paddock {name}': '{who} がパドック「{name}」を作りました',
  '(its Home may reach {hosts})': '（Home が出られる先: {hosts}）',
  '{who} changed which hosts the Home of {name} may reach ({hosts})': '{who} が {name} の Home が出られるホストを変えました（{hosts}）',
  '(its Homes on the whole internet)': '（Home はインターネット全体）',
  '(hosts for its new projects: {hosts})': '（新しいプロジェクトのホスト: {hosts}）',
  '(its hosts now {hosts})': '（ホストは {hosts} に）',
  '(renamed to {name})': '（名前を {name} に）',
  '{who} put the Homes of {name} on the whole internet': '{who} が {name} の Home をインターネット全体に出られるようにしました',
  '{who} put the Homes of {name} back on its allowlist': '{who} が {name} の Home を許可リストに戻しました',
  '{who} renamed a paddock to {name}': '{who} がパドックの名前を「{name}」に変えました',
  '{who} deleted the paddock {name} and its Homes': '{who} がパドック「{name}」とその Home を削除しました',
  '{who} moved {project} from {from} to {to}': '{who} が {project} を {from} から {to} へ移しました',
  '({n} Home conversation(s) archived)': '（Home の会話を {n} 件アーカイブ）',
  '({n} Home conversation(s) deleted)': '（Home の会話を {n} 件削除）',
  '({n} GitHub choice(s) for it dropped)': '（個別に選んでいた GitHub の接続 {n} 人分を外しました）',
  '{who} chose a GitHub connection for {name} (@{login})': '{who} が {name} 用の GitHub の接続を選びました（@{login}）',
  '{who} chose no GitHub connection for {name}': '{who} が {name} 用の GitHub の接続を「なし」にしました',
  '{who} chose no GitHub for {project}': '{who} が {project} を「GitHub を使わない」にしました',
  '{who} chose a GitHub connection for {project} (@{login})': '{who} が {project} 用の GitHub の接続を選びました（@{login}）',
  '{who} let {project} use the paddock’s GitHub connection': '{who} が {project} の GitHub の接続を「パドックの接続」にしました',
  '{who} had Collie note the repository owners of {name} again ({owners})': '{who} が {name} のリポジトリの持ち主を書き留め直しました（{owners}）',
  '{who} changed their variables for {name} ({keys})': '{who} が {name} 用の環境変数を変えました（{keys}）',

  // ---- the server's messages
  'a paddock needs a name': 'パドックには名前が必要です',
  "a project goes only into its owner's paddocks: a group's project into one of that group's, your own into one of yours":
    'プロジェクトを入れられるのは、持ち主のパドックだけです。グループのプロジェクトはそのグループのパドックに、自分のプロジェクトは自分のパドックに入れます',
  "only the group's owners make, change and delete its paddocks": 'グループのパドックを作り、変え、削除できるのは、グループのオーナーだけです',
  "you are not allowed to do that: only the group's owners make, change and delete its paddocks": 'グループのパドックを作り、変え、削除できるのは、グループのオーナーだけです',
  "paddocks need containers (Podman on the server): a paddock's Home runs in one, without a network of its own":
    'パドックを使うには、サーバーにコンテナ（Podman）が必要です。パドックの Home は、自分のネットワークを持たないコンテナで動きます',
  'projects that run on another server stay in the default paddock': 'ほかのサーバーで動くプロジェクトは、デフォルトのパドックのままです',
  "Antigravity doesn't run in a paddock's Home that is on its allowlist: its web search works from Google's servers, past the paddock's wall. Use Claude Code, Codex or OpenCode there, or ask the paddock's owner to put its Homes on the whole internet":
    '許可リストのパドックの Home では Antigravity は使えません。Antigravity の Web 検索は Google のサーバーで動き、パドックの壁の外に出てしまうためです。Claude Code、Codex、OpenCode を使うか、パドックの持ち主に Home をインターネット全体にしてもらってください',
  'a paddock\'s Home network is "" (its allowlist) or "internet"': 'パドックの Home のネットワークは ""（許可リスト）か "internet" です',
  "this lets more out of the paddock: confirm it's you with your passkey": 'パドックの出口が広がるので、パスキーで本人確認をしてください',
  "a paddock's name is one line": 'パドックの名前は 1 行です',
  'a paddock stays with its owner': 'パドックの持ち主は変えられません',
  "move the paddock's projects out first": '先にパドックのプロジェクトをほかへ移してください',
  "you are not allowed to do that: only the project's owner (a group's owners, for a group's project) moves it to another paddock":
    'プロジェクトをほかのパドックへ移せるのは、持ち主（グループのプロジェクトはグループのオーナー）だけです',
  "an epic's projects are all in one paddock": 'Epic のプロジェクトは、すべて 1 つのパドックに入っている必要があります',
  'a Home of someone who sees the project runs directly on the server, not in a container, and reads every folder there':
    'このプロジェクトが見える人の Home が、コンテナではなくサーバー上で直接動いていて、サーバーのすべてのフォルダを読めます',
  'The Home of the default paddock sees it.': 'デフォルトのパドックの Home から見えます。',
  'Only this paddock’s Home sees it, from the start.': 'このパドックの Home からだけ見えます。作ったときから、ほかの Home には見えません。',
  'this Home runs directly on the server, and a Home walled off from the internet runs only in a container: ask an admin':
    'この Home はサーバー上で直接動いています。インターネットから切り離された Home は、コンテナの中でしか動きません。管理者に相談してください',
  'confirm it’s you with your passkey to move the project': 'プロジェクトを移すには、パスキーで本人確認をしてください',
  "confirm it's you with your passkey to move the project": 'プロジェクトを移すには、パスキーで本人確認をしてください',
  // A paddock's own page (PaddockPage.tsx) and GitHub in paddocks.
  'Runs on the server': 'サーバー上で直接動く',
  Allowlist: '許可リスト',
  'Whole internet': 'インターネット全体',
  'Allowlist (recommended)': '許可リスト（おすすめ）',
  'Hosts for the allowlists of new projects here (one per line, *.example.com for subdomains)': 'このパドックの新しいプロジェクトの許可リストに入れるホスト（1 行に 1 つ。サブドメインは *.example.com）',
  'The same way out as your Home in the default paddock: any host on the internet (not your LAN, tailnet or this server), web search and fetch, and Antigravity. It still sees only this paddock’s projects and gets only the GitHub connection and sign-ins chosen for it, and connectors only if allowed here, but what it reads and the keys it gets can go to any host.':
    'デフォルトのパドックの Home と同じ出口です。インターネットのどのホストにも出られ（LAN、tailnet、このサーバーには出られません）、Web 検索、Web の取得、Antigravity も使えます。見えるのはこのパドックのプロジェクトだけで、使うのはこのパドック用に選んだ GitHub の接続とサインインだけ、コネクタはここで許したときだけですが、読んだものと渡ったキーはどのホストにも送れます。',
  'Only your agents’ services and the hosts below. Web search and fetch are off, and Antigravity doesn’t run there.':
    'エージェントのサービスと、下のホストだけに出られます。Web 検索と Web の取得はオフで、Antigravity は動きません。',
  'Whole internet, with web search and fetch. Hosts for new projects: {hosts}': 'インターネット全体（Web 検索と Web の取得も使えます）。新しいプロジェクトのホスト: {hosts}',
  'New projects’ network': '新しいプロジェクトのネットワーク',
  'Projects made in this paddock or moved into it start on an allowlist with the hosts above (and a cloned one with the host it is cloned from). Each project’s can be changed later, in its Settings.':
    'このパドックに作るプロジェクトと移すプロジェクトは、上のホストを引き継いだ許可リストで始まります（clone したものには、clone 元のホストも入ります）。あとからプロジェクトごとに、その設定で変えられます。',
  'A Home of this paddock is at work. Saving stops it, to start again on the new network. Continue?':
    'このパドックの Home が動いています。保存すると止まり、新しいネットワークで始め直します。続けますか？',
  'Saved — its Homes start again on the new network': '保存しました。Home は新しいネットワークで始め直します',
  'It reaches the whole internet (not your LAN, tailnet or this server), with web search and fetch: {name}’s owner chose so. Claude.ai connectors stay off.':
    'インターネット全体に出られ（LAN、tailnet、このサーバーには出られません）、Web 検索と Web の取得も使えます。{name} の持ち主がそう決めています。claude.ai のコネクタはオフのままです。',
  'Its sessions reach the internet now. In {name} they reach only an allowlist, which starts as {name}’s hosts: {hosts}. You can change it in its Settings.':
    '今はセッションがインターネットに出られます。{name} の中では許可リストにだけ出られるようになり、許可リストは {name} のホストで始まります（{hosts}）。プロジェクトの設定で変えられます。',
  'Its allowlist becomes {name}’s hosts: {hosts}. You can change it in its Settings.': '許可リストが {name} のホストになります（{hosts}）。プロジェクトの設定で変えられます。',
  'only the agents’ services': 'エージェントのサービスだけ',
  'No such paddock (any more).': 'このパドックはありません（もうありません）。',
  'Noted again': '確かめ直しました',
  'The paddock of the group {name}': 'グループ「{name}」のパドック',
  'Your paddock': 'あなたのパドック',
  'The group’s owners manage it': 'グループのオーナーが管理しています',
  'Move one in or out from its Settings → Paddock.': '移すのは、プロジェクトの 設定 → パドック から。',
  'None yet.': 'まだありません。',
  'The whole paddock': 'パドック全体',
  'The group’s owners decide': 'グループのオーナーが決める',
  'Its owner decides': '持ち主が決める',
  'View only': '見るだけ',
  'Home’s network': 'Home のネットワーク',
  'Web search and fetch are off there.': 'Web 検索と Web の取得はオフです。',
  'Your settings': 'あなたの設定',
  'Yours only': 'あなただけ',
  'Each member’s own': 'メンバーそれぞれ',
  'Agent sign-ins': 'エージェントのサインイン',
  'Codex, Antigravity and OpenCode have sign-ins of their own in each paddock. Those on your Agent accounts page and those for your other paddocks don’t come in, and one made here isn’t used in any other paddock. Claude Code runs on one of your Claude accounts.':
    'Codex、Antigravity、OpenCode には、パドックごとに専用のサインインがあります。「エージェントのアカウント」のサインインもほかのパドックのサインインも入ってこず、ここでしたサインインがほかのパドックで使われることもありません。Claude Code は、あなたの Claude アカウントのどれか 1 つで動きます。',
  'GitHub connection': 'GitHub の接続',
  'This paddock’s Home and its projects whose connection is “The paddock’s” use it. A project here can have one of its own instead; one chosen for it before it moved in was dropped with the move.':
    'このパドックの Home と、接続を「パドックの接続」にしているプロジェクトのセッションが使います。プロジェクトで個別に選ぶこともできます。移し入れる前にプロジェクト用に選んでいた接続は、移したときに外れています。',
  'Agents here get no GitHub token from Collie: they can’t clone or push private repositories.':
    'ここのエージェントは、Collie から GitHub のトークンを受け取りません。非公開のリポジトリの clone や push はできません。',
  'The repositories of this paddock’s projects belong to: {owners}.': 'このパドックのプロジェクトのリポジトリの持ち主: {owners}。',
  'No project here has a GitHub remote yet.': 'このパドックには、GitHub のリモートを持つプロジェクトがまだありません。',
  'Look at their remotes again': 'リモートを確かめ直す',
  'Add a token connection (fine-grained: it can be limited to one organization)': 'トークンの接続を足す（fine-grained。1 つの Org に絞れます）',
  'Changes that let more out of the paddock ask for your passkey, unless you confirmed it in the last 2 minutes, and apply at once.': '出口を広げる変更には、2 分以内に確かめていなければパスキーの確認があります。変更はすぐに効きます。',
  'Delete the paddock (only when empty)': 'パドックを削除（空のときだけ）',
  'Web search and fetch are off.': 'Web 検索と Web の取得はオフです。',
  'It uses the GitHub connection you chose for {name}, none until you do.': 'GitHub は、{name} 用に選んだ接続を使います。選ぶまでは GitHub なしです。',
  'Paddock settings': 'パドックの設定',
  'Which of your Homes sees this project. The Home of a paddock sees only its projects and, unless its owner put it on the whole internet, reaches only your agents’ services and the hosts allowed for it; the default paddock’s Home sees all the rest. In a paddock, agents get the GitHub connection each member chose for it, none until they do. People see everything as before.':
    'このプロジェクトをどの Home が見るかを決めます。パドックの Home は、そのパドックのプロジェクトだけを見ます。持ち主がインターネット全体にしていなければ、出られるのはエージェントのサービスと、そのパドックで許可したホストだけです。デフォルトのパドックの Home は、それ以外をすべて見ます。パドックの中のエージェントが使う GitHub の接続は、メンバーそれぞれがそのパドック用に選んだものです。選ぶまでは GitHub なしです。人の画面は今までどおり、全部見えます。',
  'A paddock keeps a customer’s projects apart from the rest. You get a Home of its own there, which sees only its projects and has no internet of its own (only your agents’ services and the hosts you allow). Your other Homes don’t see its projects. In it, your agents get only the GitHub connection you choose for that paddock. You still see everything in Collie.':
    'パドックは、顧客のプロジェクトをほかから切り離します。パドックには専用の Home ができます。その Home が見るのはパドックのプロジェクトだけで、自分のインターネット接続はなく、出られるのはエージェントのサービスと、許可したホストだけです。あなたのほかの Home からは、そのプロジェクトが見えません。パドックの中のエージェントが使う GitHub の接続は、そのパドック用に選んだものだけです。Collie の画面では、今までどおり全部見えます。',
  'Clones with this account, which your agents then use in the project. In a paddock, the default is the connection you chose for the paddock (none until you do); another one asks for your passkey.':
    'この接続で clone し、そのあともエージェントはこのプロジェクトでこの接続を使います。パドックでは、パドック用に選んだ接続が既定です（選ぶまではなし）。ほかの接続を選ぶと、パスキーの確認があります。',
  'Paste a new token': '新しいトークンを貼り付ける',
  'A new token for {name}': '{name} の新しいトークン',
  'A token with a name of its own is a connection of its own, next to your other tokens for the same account: say, one fine-grained token per customer’s organization.':
    '名前を付けたトークンは、同じアカウントのほかのトークンとは別の接続になります。たとえば、顧客の Org ごとに fine-grained トークンを 1 つずつ持てます。',
  'Without a name, a token for an account you connected with a token before renews that connection.':
    '名前を付けないと、前にトークンでつないだアカウントのトークンは、その接続を新しくします。',
  'The paddock’s: {name}': 'パドックの接続: {name}',
  'In a paddock, the default is the connection you chose for the paddock. Choosing another one here asks for your passkey.':
    'パドックでは、パドック用に選んだ接続が既定です。ここでほかの接続を選ぶと、パスキーの確認があります。',
  'The paddock’s GitHub connection': 'パドックの GitHub の接続',
  '{n}+': '{n} 以上',
  'Reaches no repository on GitHub yet.': 'GitHub のリポジトリにはまだ届きません。',
  'Reaches only {n} repositories of {owners} ({repos}). That matches the remotes of this paddock’s projects.':
    '{owners} の {n} リポジトリにだけ届きます（{repos}）。このパドックのプロジェクトのリモートと合っています。',
  'Reaches only {n} repositories of {owners}. That matches the remotes of this paddock’s projects.':
    '{owners} の {n} リポジトリにだけ届きます。このパドックのプロジェクトのリモートと合っています。',
  'This connection also reaches beyond {owners} ({outside}: {n} repositories). Agents here could clone and push other customers’ repositories.':
    'この接続は {owners} 以外（{outside}: {n} リポジトリ）にも届きます。ほかの顧客のリポジトリを clone・push できてしまいます。',
  'This connection reaches {n} repositories ({outside}), and no project here has a GitHub remote to compare them with. Agents here could clone and push other customers’ repositories.':
    'この接続は {n} リポジトリ（{outside}）に届きますが、このパドックには比べられる GitHub のリモートを持つプロジェクトがありません。ほかの顧客のリポジトリを clone・push できてしまいます。',
  'Collie couldn’t ask GitHub where it reaches: {error}': '届く範囲を GitHub に確かめられませんでした: {error}',
  'Collie hasn’t asked GitHub where it reaches yet.': '届く範囲は、まだ GitHub に確かめていません。',
  'Its GitHub remotes are repositories of {list}. {name} notes them as its own: GitHub connections there should reach those, and no more.':
    'このプロジェクトの GitHub のリモートは、{list} のリポジトリです。{name} は、これを自分のリポジトリの持ち主として書き留めます。そこでの GitHub の接続が届いてよいのは、その範囲だけです。',
  'The GitHub connections chosen for this project alone are dropped: {n} in all. In {name} it uses the one each person chose for {name}, or none.':
    'このプロジェクト用に個別に選んでいた GitHub の接続（{n} 人分）は外れます。{name} では、それぞれが {name} 用に選んだ接続を使い、選んでいなければ GitHub なしになります。',
  'The GitHub connections chosen for this project alone are dropped: {n} in all. It uses each person’s default connection.':
    'このプロジェクト用に個別に選んでいた GitHub の接続（{n} 人分）は外れます。それぞれのデフォルトの接続を使います。',
  'This connection reaches more than {n} repositories. Those Collie counted are all {owners}’s, but it can’t tell whether the rest are other customers’.':
    'この接続は {n} 件より多くのリポジトリに届きます。Collie が数えた分はすべて {owners} のものでしたが、残りがほかの顧客のものかどうかは分かりません。',
  'this connection is used in a paddock: renewing it takes a fresh passkey check': 'この接続はパドックで使われています。新しくするには、パスキーの確認が必要です',
  'Environment variables (this paddock)': '環境変数（このパドック用）',
  'My environment doesn’t reach this paddock’s Home and sessions. Set what they need here, as KEY=VALUE lines.':
    '自分の環境変数は、このパドックの Home とセッションには渡りません。ここで必要なものを KEY=VALUE の形で 1 行に 1 つずつ設定します。',
  'From My environment, only your agents’ own sign-in and model settings come in: {keys}.':
    '自分の環境変数のうち、ここに渡るのはエージェント自身のサインインとモデルの設定だけです: {keys}',
  'Your Claude account’s other variables don’t come in either: {keys}.': 'Claude アカウントのほかの変数も渡りません: {keys}',
  'MCP servers and plugins': 'MCP サーバーとプラグイン',
  'claude.ai connectors': 'claude.ai のコネクタ',
  'Its agents and terminals at work stop with the move ({n} container(s)), and start again with only what {name} lets in.':
    '動いているエージェントとターミナルは、移すときに止まります（コンテナ {n} 個）。次に始めるときは、{name} に入れるものだけで動きます。',
  'Back in the default paddock, its agents get My environment, your own MCP servers, plugins and connectors, and your default GitHub connection again.':
    'デフォルトのパドックに戻ると、エージェントにはまた、自分の環境変数、自分の MCP サーバー・プラグイン・コネクタ、デフォルトの GitHub の接続が渡ります。',
  'Its container home folders, one for each person who used it ({n}), are made anew. Only the agents’ conversations with Claude Code and Codex come along, so that you can go on with them.':
    'コンテナのホームフォルダ（使った人ごとに 1 つ、{n} 人分）を作り直します。引き継ぐのは Claude Code と Codex の会話の記録だけで、移したあともその会話を続けられます。',
  'Everything else there is deleted: tools installed there, sign-ins, settings and MCP servers added there, Claude Code’s memory there, and the Antigravity and OpenCode conversations (their messages stay in Collie, but those agents start anew). Keep what matters in the project: CLAUDE.md, AGENTS.md or its files.':
    'ほかはすべて消えます。そこに入れたツール、サインイン、そこで足した設定と MCP サーバー、そこにある Claude Code のメモリ、Antigravity と OpenCode の会話です（会話のメッセージは Collie に残りますが、この 2 つのエージェントは新しく始めます）。残したいことは、プロジェクトの CLAUDE.md や AGENTS.md、ファイルに書いておいてください。',
  'Not noted for {name}: {list}. A remote with them came after you looked. If they are its, look at the remotes again on its page.':
    '{name} には {list} を書き留めていません。確認のあとで足されたリモートの持ち主です。{name} のものなら、パドックのページでリモートを確かめ直してください。',
  'Inside {name}, for your agents': '{name} の中で、あなたのエージェントに渡るもの',
  'Your variables for {from} don’t reach its agents in {name}. Tick only those {name} needs: they are of the paddock it leaves.':
    '{from} 用の環境変数は、{name} のエージェントには渡りません。チェックするのは {name} に要るものだけにしてください。出ていくパドック用のものです。',
  'My environment doesn’t reach its agents in {name}, but for the agents’ own keys. These of yours won’t. Tick only those {name} needs:':
    '{name} のエージェントには、自分の環境変数のうちエージェントの鍵しか渡りません。次のものは渡らなくなります。チェックするのは {name} に要るものだけにしてください：',
  'Copy the ticked ones to your variables for {name}': 'チェックしたものを {name} 用の環境変数にコピーする',
  'Copied {n} to your variables for {name}': '{name} 用の環境変数に {n} 個コピーしました',
  'Nothing to copy: your variables for {name} have them already': '{name} 用の環境変数にすでにあるので、コピーしたものはありません',
  'Of your own MCP servers and plugins, these don’t come in: {list}. Turn on what it needs on {name}’s page, if its owner allows it.':
    '自分の MCP サーバーとプラグインのうち、次のものは入りません：{list}。要るものは、{name} の持ち主が許していれば、{name} のページでオンにできます。',
  'Claude.ai connectors and Codex apps stay off for your agents there.': 'そこでは、あなたのエージェントの claude.ai のコネクタと Codex のアプリはオフのままです。',
  'Of the group’s plugins, these don’t come in: {list}. The paddock’s owner chooses them on its page.':
    'グループのプラグインのうち、次のものは入りません：{list}。入れるものは、パドックの持ち主がパドックのページで選びます。',
  'Each other member’s agents get what they chose for {name}: their own GitHub connection, variables and plugins.':
    'ほかのメンバーのエージェントには、それぞれが {name} 用に選んだもの（GitHub の接続、環境変数、プラグイン）が渡ります。',
  'GitHub: your agents there use your connection {conn}.': 'GitHub：そこではあなたのエージェントは接続「{conn}」を使います。',
  'GitHub: you have no connection for {name}, so your agents there get no GitHub token. Choose one here or later on its page.':
    'GitHub：{name} 用の接続を選んでいないので、そこではあなたのエージェントに GitHub のトークンが渡りません。ここで選ぶか、あとでパドックのページで選べます。',
  'GitHub connection for {name}': '{name} 用の GitHub の接続',
  'Use it for {name}': '{name} で使う',
  'Your agents in {name} use it from now on': '{name} のあなたのエージェントは、これからこの接続を使います',
  'Your agents in {name} get no GitHub connection': '{name} のあなたのエージェントには、GitHub の接続が渡りません',
  'Compared with the repositories {name} has now. After the move, with this project’s too.': '今の {name} のリポジトリと比べています。移したあとは、このプロジェクトのリポジトリとも比べます。',
  'Their remotes now also belong to: {list}': 'リモートには、次の持ち主のものも入っています：{list}',
  'No remote belongs to these any more: {list}': '次の持ち主のリモートは、もうありません：{list}',
  'More owners make more GitHub connections fit this paddock. Note them only if they are this customer’s: an agent can add a remote.':
    '持ち主が増えると、このパドックに合う GitHub の接続も増えます。リモートはエージェントでも足せるので、この顧客のものだけを書き留めてください。',
  'Note them': '書き留める',
  '({n} container home(s) made anew)': '（コンテナのホームを {n} 人分作り直し）',
  '(not noted, added after the preview: {owners})': '（確認のあとで足されたため書き留めず：{owners}）',
  '{who} copied {copied} into their variables for {name}, from {from}': '{who} が {from} から {name} 用の環境変数に {copied} をコピーしました',
  'look at what it does first: reload the page and try again': '先に何が変わるかを確かめてください。ページを読み込み直してから、もう一度試してください',
  'Their remotes say the same as noted.': 'リモートの持ち主は、書き留めたものと同じです。',
  // What comes in besides the paddock's own (PaddockBring.tsx).
  'What members may bring in': 'メンバーに許すこと',
  'What may come in here': 'このパドックで許すこと',
  'Bring their own MCP servers and plugins': '自分の MCP サーバーとプラグインを持ち込む',
  'Bring your own MCP servers and plugins': '自分の MCP サーバーとプラグインを持ち込む',
  'Each member then turns on those of theirs that come in here.': '許すと、各自が自分のものから選んでオンにできます。',
  'You then turn on those of yours that come in here.': '許すと、下の「あなたの設定」で、自分のものから選んでオンにできます。',
  'claude.ai connectors and Codex apps': 'claude.ai のコネクタと Codex のアプリ',
  'They reach the data of the whole account they belong to (Gmail, Drive, Linear…), through Anthropic’s and OpenAI’s servers.':
    'コネクタ（Gmail、Drive、Linear など）は、アカウント全体のデータに届きます。Anthropic と OpenAI のサーバーを通ります。',
  'Turned off, what each member had turned on goes off too: allowed again, nothing comes in until they turn it on again.':
    'オフにすると、メンバーがオンにしていたものもオフになります。もう一度許しても、各自がオンにし直すまでは入りません。',
  'Turned off, what you had turned on goes off too: allowed again, nothing comes in until you turn it on again.':
    'オフにすると、オンにしていたものもオフになります。もう一度許しても、オンにし直すまでは入りません。',
  'The group’s plugins': 'グループのプラグイン',
  'Those of the group’s plugins that this paddock’s projects get. Members’ Homes here get none of them.':
    'グループのプラグインのうち、このパドックのプロジェクトで使うもの。メンバーの Home には入りません。',
  'The group has no plugins turned on.': 'グループでオンにしているプラグインはありません。',
  'The group has it off now': '今はグループでオフになっています',
  'Each comes in as it was when chosen: pinned to that version. An update from its marketplace comes in only once the paddock’s owners take it in.':
    'どれも選んだときの版に固定して入ります。マーケットプレイスの更新は、パドックのオーナーが取り込むまで入りません。',
  'A plugin comes in pinned to its version when you turn it on: an update from its marketplace comes in once you take it in.':
    'プラグインは、オンにしたときの版に固定して入ります。マーケットプレイスの更新は、あなたが取り込むと入ります。',
  'Pinned at {at}': '{at} に固定',
  'Not pinned: it stays out until it is (check for updates).': '固定されていないので入りません（更新を確認すると固定できるようになります）',
  'Update available: {at}': '更新があります: {at}',
  'Not pinned: it can be at {at}': '固定されていません。{at} に固定できます',
  'Take it in': '取り込む',
  'From {source}': '取得元: {source}',
  'From another place than now: {source}': '取得元が今とは変わります: {source}',
  'the update changed since this page showed it: look at it again': '表示したあとで、更新の中身が変わりました。もう一度確認してください',
  'The paddock’s owners take it in.': '取り込むのはパドックのオーナーです。',
  'Couldn’t check: {why}': '確認できませんでした: {why}',
  '{id} was taken out: its marketplace no longer lists it. It was at {at}, {when}.': '{id} はマーケットプレイスに載らなくなったので外しました（{at}、{when}）。',
  'Checked for updates {ago}.': '{ago}に更新を確認しました。',
  'Not checked for updates yet.': 'まだ更新を確認していません。',
  'Agents are at work in this paddock. Taking it in stops those it comes in for, to start again with it. Continue?':
    'このパドックでエージェントが作業中です。取り込むと、それが入る先のエージェントを止めて、新しい版で始め直します。続けますか？',
  'Taken in': '取り込みました',
  Checked: '確認しました',
  'Collie took {items} out of what {user} brings into {name}: its marketplace no longer lists it': 'Collie が {user} の持ち込む {items} を {name} から外しました。マーケットプレイスに載らなくなったためです',
  'Collie took {items} out of the group’s plugins of {name}: its marketplace no longer lists it': 'Collie が {name} のグループのプラグインから {items} を外しました。マーケットプレイスに載らなくなったためです',
  '{who} took in the update of their own {items} for {name}': '{who} が {name} に持ち込む {items} の更新を取り込みました',
  '{who} took in the update of the group’s {items} for {name}': '{who} が {name} にグループの {items} の更新を取り込みました',
  Plugin: 'プラグイン',
  'Codex only': 'Codex だけ',
  'Claude Code only': 'Claude Code だけ',
  'MCP server (remote · {host})': 'MCP サーバー（リモート · {host}）',
  'MCP server (local)': 'MCP サーバー（ローカル）',
  'Of your own, only those you turn on come into this paddock’s Home and sessions, as they are when you turn them on. Those an admin set for everyone, and a project’s own, come in too.':
    'あなたのもののうち、オンにしたものだけが、オンにしたときのまま、このパドックの Home とセッションに入ります。管理者が全員向けに設定したものと、プロジェクト自身のものも入ります。',
  'You have none of your own (Settings → Skills, MCP and plugins → My skills & MCP, My plugins).': 'あなたのものはありません（設定 → skill・MCP・プラグイン → 自分の skill・MCP、自分のプラグイン）。',
  'Changed in your profile since you turned it on: it stays out until you turn it on again.': 'オンにしたあとで、プロフィールの中身が変わりました。もう一度オンにするまでは入りません。',
  'Can’t come in': '持ち込めません',
  'The paddock’s owners don’t let members bring their own in.': 'このパドックでは、オーナーが持ち込みを許していません。',
  'To bring yours in, allow it above.': '持ち込むには、上で許してください。',
  'Use my connectors and Codex apps in this paddock': 'このパドックで自分のコネクタと Codex のアプリを使う',
  'In its Home and its projects’ sessions. A connector reaches the data of the whole account it belongs to, other customers’ included.':
    'Home とプロジェクトのセッションで使えます。コネクタは、ほかの顧客のものも含め、アカウント全体のデータに届きます。',
  'Not allowed in this paddock (its owners decide): off in its Home and its projects’ sessions.':
    'このパドックでは許されていません（オーナーが決めます）。Home でもプロジェクトのセッションでもオフです。',
  'Off in this paddock, in its Home and its projects’ sessions. To use yours, allow them above.':
    'このパドックでは、Home でもプロジェクトのセッションでもオフです。使うには、上で許してください。',
  'Agents are at work in this paddock. Saving stops those it changes what comes in for, to start again with what comes in then. Continue?':
    'このパドックで動いているエージェントがあります。保存すると、入れるものが変わるエージェントは止まり、次は変えたあとのもので始まります。続けますか？',
  'Saved — agents at work here start again with what comes in now': '保存しました。動いていたエージェントは、今入れるもので始め直します',
  // Paddock secrets, and which GitHub connections are used (PaddockShared.tsx).
  'Paddock secrets (shared)': 'パドックのシークレット（共有）',
  'Variables for every member’s Home and sessions in this paddock: a project’s secrets, for the whole paddock. Collie shows no value again, you included: to change one, replace it. Every member’s agents and terminals here get them, so members can print them there. A project’s own secrets win over them.':
    'このパドックの全メンバーの Home とセッションに渡る変数です。プロジェクトのシークレットを、パドック全体に設定するものです。Collie は値を、あなたにも二度と表示しません。変えるときは置き換えます。全メンバーのここでのエージェントとターミナルには値が渡るので、メンバーはそこで値を表示できます。プロジェクト自身のシークレットに同じ名前があれば、そちらが使われます。',
  'Set by the group’s owners for every member’s Home and sessions here. Collie doesn’t show their values, but your agents and terminals here get them.':
    'グループのオーナーが、ここでの全メンバーの Home とセッション向けに設定したものです。Collie は値を表示しませんが、あなたのここでのエージェントとターミナルには渡ります。',
  'Set for your Home and sessions here. Collie doesn’t show their values again.': 'ここでのあなたの Home とセッション向けの変数です。Collie は値を二度と表示しません。',
  'hidden value': '値は非表示',
  'Projects only': 'プロジェクトだけ',
  'Members’ Homes here get only those named like credentials: ending in _KEY, _TOKEN, _SECRET, _PASSWORD, _DSN or _ID. The others reach the paddock’s projects only.':
    'メンバーの Home に渡るのは、資格情報の名前のもの（_KEY、_TOKEN、_SECRET、_PASSWORD、_DSN、_ID で終わるもの）だけです。ほかは、パドックのプロジェクトにだけ渡ります。',
  'Your Home here gets only those named like credentials: ending in _KEY, _TOKEN, _SECRET, _PASSWORD, _DSN or _ID. The others reach the paddock’s projects only.':
    'ここでのあなたの Home に渡るのは、資格情報の名前のもの（_KEY、_TOKEN、_SECRET、_PASSWORD、_DSN、_ID で終わるもの）だけです。ほかは、パドックのプロジェクトにだけ渡ります。',
  Replace: '置き換える',
  'Remove them': '削除する',
  Value: '値',
  'Remove {name} from the paddock’s secrets? Agents and shells started from now on won’t have it.':
    '{name} をパドックのシークレットから削除しますか？ これから起動するエージェントとシェルには渡らなくなります。',
  'Ignored: {names}. A paddock’s secrets can’t set an agent’s account or keys, its proxy or certificates, or what makes tools run code.':
    '無視しています: {names}。パドックのシークレットでは、エージェントのアカウントやキー、プロキシ、証明書、ツールにコードを実行させるものは設定できません。',
  'Giving a value asks for your passkey, unless you confirmed it in the last 2 minutes. It reaches agents and shells started from then on.':
    '値を設定するときは、2 分以内に確かめていなければパスキーの確認があります。設定した値は、そのあと起動するエージェントとシェルに渡ります。',
  'GitHub connections used here': 'ここで使う GitHub の接続',
  'Only connections that reach just this paddock’s repositories': 'このパドックのリポジトリにだけ届く接続に限る',
  'Each member’s chosen connection': '各メンバーが選んだ接続',
  'A connection that also reaches other repositories (⚠), or that Collie hasn’t checked yet, isn’t used here: that member’s agents get no GitHub token. Nor is a GitHub token from a member’s variables for this paddock, their Claude account or a project’s secrets; one in the paddock’s secrets is. Owners of repositories are added only from projects the paddock’s owner makes, clones or moves in here, or when they look at the remotes again.':
    'ほかのリポジトリにも届く接続（⚠）や、Collie がまだ確かめていない接続は、ここでは使いません。そのメンバーのエージェントには GitHub のトークンが渡りません。メンバーのこのパドック用の環境変数、Claude アカウント、プロジェクトのシークレットにある GitHub のトークンも使いません。パドックのシークレットにあるものは使います。リポジトリの持ち主が増えるのは、パドックのオーナーがここで作った・clone した・移し入れたプロジェクトからと、オーナーがリモートを確かめ直したときだけです。',
  'Each member’s chosen connection is used, also one that reaches other customers’ repositories (⚠).':
    '各メンバーが選んだ接続を使います。ほかの顧客のリポジトリにも届く接続（⚠）でも使います。',
  'Members’ connections': 'メンバーの接続',
  '✓ Reaches only this paddock’s repositories': '✓ このパドックのリポジトリにだけ届く',
  '⚠ Reaches other repositories too': '⚠ ほかのリポジトリにも届く',
  'No connection': '接続なし',
  'not used': '使われていません',
  'You see how each fits, not which connection it is or where it reaches.': '見えるのは合っているかどうかだけです。どの接続か、どこに届くかは見えません。',
  'The paddock’s secrets have a GitHub token: agents here use it instead of each member’s connection.':
    'パドックのシークレットに GitHub のトークンがあります。ここのエージェントは、各メンバーの接続の代わりにそれを使います。',
  'Not used here: this paddock takes only connections that reach just its repositories. Its agents get no GitHub token from this one.':
    'ここでは使われません。このパドックで使うのは、パドックのリポジトリにだけ届く接続だけです。この接続からは、エージェントに GitHub のトークンが渡りません。',
  'A {var} in the paddock’s secrets is used instead. This paddock takes only connections that reach just its repositories, so one in your variables for it, your Claude account or this project’s secrets isn’t used.':
    'パドックのシークレットに {var} があれば、そちらを使います。このパドックではリポジトリにだけ届く接続に限っているので、自分のパドック用の環境変数、Claude アカウント、このプロジェクトのシークレットにあるものは使いません。',
  'A {var} in the paddock’s secrets, your variables for it or this project’s secrets is used instead.':
    'パドックのシークレット、自分のパドック用の環境変数、このプロジェクトのシークレットのどれかに {var} があれば、そちらを使います。',
  // Activity.
  '(GitHub: only connections that reach just its repositories)': '（GitHub はリポジトリにだけ届く接続に限る）',
  '(GitHub: every member’s connection)': '（GitHub は各メンバーの接続）',
  '{who} limited {name} to GitHub connections that reach just its repositories': '{who} が {name} で使う GitHub の接続を、リポジトリにだけ届くものに限りました',
  '{who} let every member’s GitHub connection be used in {name}': '{who} が {name} で、各メンバーが選んだ GitHub の接続を使えるようにしました',
  'added {keys}': '{keys} を追加',
  'replaced {keys}': '{keys} を置き換え',
  'removed {keys}': '{keys} を削除',
  '{who} changed the secrets of {name} ({what})': '{who} が {name} のシークレットを変えました（{what}）',
  '{who} changed what may come into {name}': '{who} が {name} に入れてよいものを変えました',
  '(members may bring their own MCP servers and plugins)': '（メンバーが自分の MCP サーバーとプラグインを持ち込める）',
  '(members’ own MCP servers and plugins no longer)': '（メンバーの MCP サーバーとプラグインの持ち込みをやめる）',
  '(claude.ai connectors allowed)': '（claude.ai のコネクタを許す）',
  '(claude.ai connectors no longer)': '（claude.ai のコネクタを許すのをやめる）',
  '(the group’s plugins: {list})': '（グループのプラグイン: {list}）',
  '(turned off for {n} member(s))': '（{n} 人分をオフにしました）',
  '{who} changed what of theirs comes into {name} ({what})': '{who} が {name} に持ち込むものを変えました（{what}）',
  'on: {list}': 'オン: {list}',
  'off: {list}': 'オフ: {list}',
  'none of their MCP servers and plugins': 'MCP サーバーとプラグインはなし',
  'connectors on': 'コネクタはオン',
  'connectors off': 'コネクタはオフ',
  // The server's messages.
  'it runs directly on the server, not in a container, and gets everything the server has: make it run in a container first':
    'このプロジェクトはコンテナではなくサーバー上で直接動いていて、サーバーにあるものすべてに届きます。先にコンテナで動くようにしてください',
  'this project is in a paddock, and a project there runs only in a container: on the server it would get everything the server has. Make it run in a container (Settings), or move it to the default paddock':
    'このプロジェクトはパドックに入っています。パドックのプロジェクトはコンテナの中でしか動きません。サーバー上で動くと、サーバーにあるものすべてに届いてしまうためです。設定でコンテナで動くようにするか、デフォルトのパドックへ移してください',
  'this project is in a paddock, and a project there runs only in a container: make it run in a container (Settings), or move it to the default paddock':
    'このプロジェクトはパドックに入っています。パドックのプロジェクトはコンテナの中でしか動きません。設定でコンテナで動くようにするか、デフォルトのパドックへ移してください',
  "confirm it's you with your passkey: this lets more out of the paddock": 'パドックの出口が広がるので、パスキーで本人確認をしてください',
  'what is chosen changed while the plugins were being pinned: try again': 'プラグインを固定しているあいだに選択が変わりました。もう一度お試しください',
  'the plugins were checked a moment ago: try again in a minute': 'プラグインはさっき確認したばかりです。1 分ほどしてからお試しください',
  "its marketplace doesn't list it": 'マーケットプレイスに載っていません',
  'it depends on other plugins, which Claude Code would install unpinned': 'ほかのプラグインに依存していて、Claude Code がそれらを固定せずに入れてしまいます',
  "a Home uses the GitHub connection of its paddock (the default paddock's: your default)": 'Home は、そのパドックの GitHub の接続を使います（デフォルトのパドックでは、あなたのデフォルト）',
  'this token is for another GitHub account than the connection it was to renew': 'このトークンは、新しくしようとした接続とは別の GitHub アカウントのものです',
  // Leaving a group (HeldHomes.tsx, Activity.tsx)
  'Homes kept after leaving a group': 'グループを抜けた人の Home',
  'When someone leaves a group, or is removed from it, Collie keeps their Home in each of its paddocks: its conversations, files and memory. They no longer see it, also if they join again. Only admins can download it, give it back or delete it, each with your passkey; all of it is in the activity log.':
    'グループを抜けた人（外された人）の、そのグループのパドックの Home は、会話、ファイル、メモリごと Collie が残しています。本人からは見えず、グループに入り直しても見えません。ダウンロード、本人に戻す、削除ができるのは管理者だけで、どれもパスキーで確かめ、アクティビティに残ります。',
  'left {time}': '{time}に抜けた',
  '{n} conversation(s)': '会話 {n} 件',
  'paddock deleted': 'パドックは削除済み',
  'in the group again': 'グループに戻っています',
  'Collie couldn’t move its files away from their folder (the server’s log says why), and tries again at each change of groups. Until then they can’t open a new Home there.':
    'Collie はこの Home のファイルを本人のフォルダから移せませんでした（理由はサーバーのログにあります）。グループが変わるたびに移し直します。移せるまで、本人はそこで新しい Home を開けません。',
  'Give back': '本人に戻す',
  'Give {user} back their Home in {paddock}? They see its conversations, files and memory again.': '{paddock} の Home を {user} に戻しますか？ 会話、ファイル、メモリがまた本人に見えるようになります。',
  'The Home they have there now is kept here in its place.': '今その人がそこで使っている Home は、代わりにここに残します。',
  'Given back': '戻しました',
  'Delete {user}’s Home in {paddock} for good, with its conversations, files and memory? Download it first if you may need it.':
    '{user} の {paddock} の Home を、会話、ファイル、メモリごと削除しますか？ 元には戻せません。あとで要るかもしれないなら、先にダウンロードしてください。',
  '{n} Home(s) Collie kept when they left a group (see Homes kept after leaving a group): download them first if you may need them.':
    'グループを抜けたときに残した Home が {n} 個あります（「グループを抜けた人の Home」にあります）。あとで要るかもしれないなら、先にダウンロードしてください。',
  'Collie kept {user}’s Home in {name} for the admins: they left {group}': '{user} が {group} を抜けたので、Collie が {name} の Home を管理者のために残しました',
  '{who} gave {user} back an earlier Home in {name}, and Collie kept the one they had there for the admins':
    '{who} が {user} に {name} の以前の Home を戻したので、Collie はそれまで使っていた Home を管理者のために残しました',
  '{who} downloaded {user}’s Home in {name}': '{who} が {user} の {name} の Home をダウンロードしました',
  '{who} gave {user} back their Home in {name}, and kept the one they had there in its place': '{who} が {user} に {name} の Home を戻し、そこで使っていた Home を代わりに残しました',
  '{who} gave {user} back their Home in {name}': '{who} が {user} に {name} の Home を戻しました',
  '{who} deleted {user}’s Home in {name}, kept since they left a group': '{who} が、グループを抜けた {user} の {name} の Home を削除しました',
  "confirm it's you with your passkey: this is someone else's Home": 'ほかの人の Home なので、パスキーで本人確認をしてください',
  'this download link has expired: download it again from Settings → Users → Homes kept after leaving a group': 'このダウンロードのリンクは期限が切れました。設定 → ユーザー → グループを抜けた人の Home からもう一度ダウンロードしてください',
  "they aren't in the paddock's group (any more): add them to it first": 'その人はパドックのグループに入っていません。先にグループに入れてください',
  'its paddock was deleted: download it instead': 'パドックは削除されています。ダウンロードしてください',
  'they opened a new Home there meanwhile: try again': 'そのあいだに、その人がそこで新しい Home を開きました。もう一度お試しください',
  "its workspace isn't where Collie keeps it: see the server's log": '作業フォルダが、Collie が残した場所にありません。サーバーのログを見てください',
  "there is a folder where its workspace goes back: see the server's log": '作業フォルダを戻す場所に、別のフォルダがあります。サーバーのログを見てください',
  "Collie keeps your earlier Home here for the admins and couldn't move it away: ask an admin": '前の Home を管理者のために残していますが、それを移せませんでした。管理者に連絡してください',
  'you are not allowed to do that: only admins can': 'これができるのは管理者だけです',
}
export default ja

export const patterns: [RegExp, string][] = [
  [/^variables for a paddock can't set (.*): they would point the agents at other files or bring in configuration, past what the paddock lets in$/, 'パドック用の環境変数では $1 は設定できません。エージェントにほかのファイルを読ませたり、設定を持ち込んだりして、パドックに入るものを越えてしまうためです'],
  [/^a paddock's secrets can't set (.*): for every member, they would change which account an agent uses, where its traffic goes, or what their tools run\. Each member sets those for themselves, in their variables for the paddock$/, 'パドックのシークレットでは $1 は設定できません。全メンバーについて、エージェントが使うアカウント、通信の行き先、ツールが実行するものが変わってしまうためです。これらは各メンバーが、自分のパドック用の環境変数で設定します'],
  [/^"(.*)" isn't a variable's name \(letters, digits and _, not starting with a digit\)$/, '「$1」は変数の名前として使えません（英字・数字・_ で、数字以外で始まるもの）'],
  [/^(\w+) needs a value$/, '$1 に値を入れてください'],
  [/^(\w+): a value is one line$/, '$1: 値は 1 行で入れてください'],
  [/^(\w+): a value has at most (\d+) bytes$/, '$1: 値は $2 バイトまでです'],
  [/^a paddock has at most (\d+) secrets$/, 'パドックのシークレットは $1 個までです'],
  [/^at most (\d+) token connections each$/, 'トークンの接続は 1 人 $1 個までです'],
  [/^a paddock's name has at most (\d+) characters$/, 'パドックの名前は $1 文字までです'],
  [/^at most (\d+) paddocks each$/, 'パドックは 1 人（1 グループ）あたり $1 個までです'],
  [/^no paddock "(.*)"$/, 'パドック「$1」はありません'],
  [/^(\S+) can't be pinned: its source \((.+)\) can't be pinned: only plugins from git can$/, '$1 は固定できません。固定できるのは git から入るプラグインだけで、これは $2 から入ります'],
  [/^(\S+) can't be pinned: it depends on other plugins, which Claude Code would install unpinned$/, '$1 は固定できません。ほかのプラグインに依存していて、Claude Code がそれらを固定せずに入れてしまうためです'],
  [/^(\S+): its marketplace doesn't list it$/, '$1 はマーケットプレイスに載っていません'],
  [/^(\S+) can't be pinned: (.+)$/, '$1 は固定できません（$2）'],
  [/^it is in the epic "(.*)" with other projects: take it out of the epic first \(an epic stays within one paddock\)$/, 'ほかのプロジェクトと一緒に Epic「$1」に入っています。先に Epic から外してください（Epic は 1 つのパドックの中に収まります）'],
  [/^its issues wait for, or hold up, issues of other projects \((.*)\): remove those links first$/, 'このプロジェクトの Issue が、ほかのプロジェクトの Issue（$1）を待っているか、待たせています。先にそのつながりを外してください'],
  [/^the epic "(.*)" is in another paddock than this project: an epic stays within one paddock$/, 'Epic「$1」はこのプロジェクトとは別のパドックにあります。Epic は 1 つのパドックの中に収まります'],
  [/^the issue (.*) is in another paddock: an issue waits only for issues of its own paddock$/, 'Issue $1 は別のパドックにあります。Issue が待てるのは、同じパドックの Issue だけです'],
  [/^the project (.*) is in another paddock than the epic's issues: an epic stays within one paddock$/, 'プロジェクト $1 は、この Epic の Issue とは別のパドックにあります。Epic は 1 つのパドックの中に収まります'],
]
