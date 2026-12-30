// The contents of Settings (components/Settings.tsx): every setting there
// is, by topic, with what else people call it, whom or what it is for, and
// where it is: on its topic's page in Settings (#/settings/<topic>), or on
// a screen of its own, which Settings then leads to (a project's Settings).
// A paddock's own page is in the topic of the paddocks, and a group's in
// that of the groups.
//
// `to` is the address, with ?at= and the mark of its place on the screen,
// the data-at of an element there (jump.ts goes to it). A setting that moves
// gets a new one, and its old address goes into settingsMoved.ts.
//
// scripts/settings-check.mjs fails when a card or a heading of those screens
// is not in here, or when what is in here leads nowhere. So this file
// imports nothing it would need at run time.

/** Marks a text for translation (i18n-check.mjs); it is translated when shown. */
const tr = (s: string) => s

export type Scope = 'device' | 'me' | 'usual' | 'group' | 'paddock' | 'project' | 'server'

/** Whom or what a setting is for, as shown next to it. */
export const SCOPES: Record<Scope, string> = {
  device: tr('This device only'),
  me: tr('Just for you'),
  usual: tr('By default'),
  group: tr('This group only'),
  paddock: tr('This paddock only'),
  project: tr('This project only'),
  server: tr('The whole server'),
}

/** What there is on this server, and what of it is mine to use. */
export interface Can {
  admin: boolean
  /** Collie runs for the desktop app: one person, no containers. */
  desktop: boolean
  /** Agents can run in containers here. */
  isolation: boolean
  createGroups: boolean
  /** I see a paddock. */
  paddocks: boolean
  /** There is a way to connect to GitHub. */
  github: boolean
  /** There is a GPU to give my Home (the one outside paddocks), or it has one. */
  homeGpu: boolean
}

/** What a project has, and whether it is mine to change. */
export interface ProjectCan {
  isolated: boolean
  manager: boolean
  /** A group's. */
  group: boolean
  git: boolean
  issues: boolean
  /** There is an image to choose besides Collie's. */
  images: boolean
  gpu: boolean
  /** It is in a paddock, or could be put into one. */
  paddock: boolean
}
export interface PaddockCan {
  mine: boolean
  group: boolean
  /** As Can.homeGpu, for my Home there. */
  homeGpu: boolean
}
export interface GroupCan {
  /** Its owner's, and an admin's. */
  manage: boolean
  /** I am in it: an admin need not be. */
  member: boolean
}

export interface Setting {
  id: string
  topic: string
  name: string
  /** One line under its name. */
  hint: string
  /** What else people call it and what it deals with, in English and in
   *  Japanese: searched, never shown. */
  words: string
  scope: Scope
  /** Its address. {project}, {paddock} and {group} are the one it is opened
   *  for. ?at=a,b goes to b where a isn't there (something that shows only
   *  while there is one). */
  to: string
  when?: (c: Can) => boolean
  /** Of the projects (paddocks, groups) I see, those that have it. */
  project?: (p: ProjectCan, c: Can) => boolean
  paddock?: (p: PaddockCan, c: Can) => boolean
  group?: (g: GroupCan, c: Can) => boolean
}

export interface Topic {
  id: string
  name: string
  /** What it is about, at the top of its page. */
  lead: string
}

export const GROUPS: { id: string; name: string; topics: Topic[] }[] = [
  {
    id: 'me',
    name: tr('You'),
    topics: [
      { id: 'devices', name: tr('Devices and sign-in'), lead: tr('How you get into Collie, from this device and others.') },
      { id: 'notifications', name: tr('Notifications'), lead: tr('What reaches you, and when nothing should.') },
      { id: 'look', name: tr('Look and language'), lead: tr('How Collie looks to you.') },
      { id: 'log', name: tr('Activity'), lead: tr('What was done and changed, when, and from where.') },
    ],
  },
  {
    id: 'agents',
    name: tr('Agents'),
    topics: [
      { id: 'accounts', name: tr('Agent accounts'), lead: tr('Your own plans and keys, which your agents use.') },
      { id: 'github', name: 'GitHub', lead: tr('What agents get code, push it and open pull requests with.') },
      { id: 'behavior', name: tr('How agents work'), lead: tr('How new sessions start, and what you leave to Home.') },
      { id: 'tools', name: tr('Skills, MCP and plugins'), lead: tr('The tools you give your agents. What is for more comes first.') },
      { id: 'env', name: tr('Environment and secrets'), lead: tr('Where tokens and keys go.') },
    ],
  },
  {
    id: 'places',
    name: tr('Places'),
    topics: [
      { id: 'projects', name: tr('Projects'), lead: tr('What each project has for itself.') },
      { id: 'paddocks', name: tr('Paddocks'), lead: tr('Keep a customer’s Home, accounts and variables apart.') },
      { id: 'groups', name: tr('Groups'), lead: tr('The people you share projects with.') },
    ],
  },
  {
    id: 'server',
    name: tr('Server (admins)'),
    topics: [
      { id: 'users', name: tr('Users'), lead: tr('Who can get into this server.') },
      { id: 'resources', name: tr('Containers and storage'), lead: tr('What runs on the server, and the room it has.') },
      { id: 'updates', name: tr('Updates'), lead: tr('Collie’s version, and new ones.') },
    ],
  },
]

/** What the screens are called, for where a setting is: the first one its address starts with. */
export const SCREENS: [string, string[]][] = [
  ['#/settings/paddocks/{paddock}', [tr('Paddocks'), '{paddock}']],
  ['#/settings/groups/{group}', [tr('Groups'), '{group}']],
  ['#/p/{project}/settings', ['{project}', tr('Settings')]],
]

const admin = (c: Can) => c.admin
/** The people, the containers and what is for everyone: not in the desktop app. */
const server = (c: Can) => c.admin && !c.desktop
const serverIsolated = (c: Can) => server(c) && c.isolation
const people = (c: Can) => !c.desktop
const isolated = (c: Can) => c.isolation

export const SETTINGS: Setting[] = [
  // ---- Devices and sign-in (SettingsDevices.tsx)
  {
    id: 'passkeys',
    topic: 'devices',
    name: tr('Passkeys'),
    hint: tr('Signing in with your fingerprint, your face or a security key'),
    words: 'login log in sign in add another passkey password fingerprint face touch id key security ログイン サインイン パスワード 指紋 顔 認証 鍵 セキュリティ 登録 パスキーを追加 別のパスキーを追加',
    scope: 'me',
    to: '#/settings/devices?at=passkeys',
    when: people,
  },
  {
    id: 'devices',
    topic: 'devices',
    name: tr('Signed-in devices'),
    hint: tr('Where you are signed in, and signing out there'),
    words: 'sign out log out browser phone sessions lost stolen サインアウト ログアウト 端末 デバイス セッション スマホ なくした 紛失',
    scope: 'me',
    to: '#/settings/devices?at=devices',
    when: people,
  },
  {
    id: 'add-device',
    topic: 'devices',
    name: tr('Add another device'),
    hint: tr('A link that works once, for your phone or another computer'),
    words: 'phone tablet computer new link qr sign in スマホ タブレット パソコン PC リンク ログイン 新しい端末',
    scope: 'me',
    to: '#/settings/devices?at=add-device',
    when: people,
  },
  {
    id: 'recent-changes',
    topic: 'devices',
    name: tr('Recent changes to your account'),
    hint: tr('The last 7 days: check that they were all yours'),
    words: 'history security suspicious audit 履歴 セキュリティ 不審 確認',
    scope: 'me',
    to: '#/settings/devices?at=recent-changes',
  },
  {
    id: 'sign-out',
    topic: 'devices',
    name: tr('Sign out'),
    hint: tr('On this device'),
    words: 'log out logout leave サインアウト 終了',
    scope: 'device',
    to: '#/settings/devices?at=sign-out',
    when: people,
  },

  // ---- Notifications (SettingsNotifications.tsx)
  {
    id: 'notifications',
    topic: 'notifications',
    name: tr('Notifications on this device'),
    hint: tr('When a session needs you, finishes or fails'),
    words: 'push alerts sound test iphone android プッシュ お知らせ 音 テスト 届かない スマホ',
    scope: 'device',
    to: '#/settings/notifications?at=notifications',
  },
  {
    id: 'comment-notifications',
    topic: 'notifications',
    name: tr('Notifications about comments'),
    hint: tr('Comments in your sessions, replies and mentions'),
    words: 'push alerts what you hear about mention reply group プッシュ 知らせるもの メンション 返信 グループ お知らせ',
    scope: 'me',
    to: '#/settings/notifications?at=comment-notifications',
  },
  {
    id: 'bedtime',
    topic: 'notifications',
    name: tr('Bedtime mode'),
    hint: tr('No notifications between two times, and a question whether to go on'),
    words: 'night sleep quiet hours do not disturb dnd mute silence schedule 夜 寝る 睡眠 静か 通知を止める マナーモード 時間 夜間 深夜 every night 毎晩',
    scope: 'me',
    to: '#/settings/notifications?at=bedtime',
  },

  // ---- Look and language (SettingsLook.tsx)
  {
    id: 'theme',
    topic: 'look',
    name: tr('Theme'),
    hint: tr('Light, dark or as the device'),
    words: 'appearance look dark mode light night color colour contrast ダークモード ライトモード 画面 暗く 暗い 明るく 明るい 黒 白 色 配色 夜 外観 見た目',
    scope: 'me',
    to: '#/settings/look?at=theme',
  },
  {
    id: 'language',
    topic: 'look',
    name: tr('Language'),
    hint: tr('English or Japanese'),
    words: 'english japanese translation locale 英語 日本語 翻訳 表示言語 外観',
    scope: 'device',
    to: '#/settings/look?at=language',
  },
  {
    id: 'display-name',
    topic: 'look',
    name: tr('Display name'),
    hint: tr('What the others see you as'),
    words: 'profile user name nickname rename プロフィール ユーザー名 名前 ニックネーム 変更 役割',
    scope: 'me',
    to: '#/settings/look?at=display-name',
  },
  {
    id: 'room',
    topic: 'look',
    name: tr('Show the Room'),
    hint: tr('Your agents at work, drawn in an office'),
    words: 'pixel art office music hide 部屋 ドット絵 オフィス 音楽 BGM 隠す 表示 外観',
    scope: 'me',
    to: '#/settings/look?at=room',
  },
  {
    id: 'room-for-all',
    topic: 'look',
    name: tr('Show the Room to everyone'),
    hint: tr('Unless they turn it off for themselves'),
    words: 'room default hide 部屋 ルーム 既定 隠す',
    scope: 'server',
    to: '#/settings/look?at=room-for-all',
    when: server,
  },
  {
    id: 'server-name',
    topic: 'look',
    name: tr('Server name'),
    hint: tr('Shown in place of “Collie”'),
    words: 'names title rename app home screen icon 名前 タイトル 変更 アプリ ホーム画面',
    scope: 'server',
    to: '#/settings/look?at=server-name',
    when: server,
  },

  // ---- Accounts
  {
    id: 'claude',
    topic: 'accounts',
    name: 'Claude Code',
    hint: tr('Your Claude accounts: a plan, an API key, Bedrock…'),
    words: 'agent accounts anthropic claude api key subscription plan pro max setup-token bedrock aws vertex sso login エージェントのアカウント サブスク サブスクリプション プラン 契約 APIキー 鍵 ログイン サインイン add another account add a claude account token gateway アカウントを追加 別のアカウントを追加 トークン',
    scope: 'usual',
    to: '#/settings/accounts?at=claude',
    when: people,
  },
  {
    id: 'codex',
    topic: 'accounts',
    name: 'Codex',
    hint: tr('With ChatGPT, or an OpenAI API key'),
    words: 'agent accounts openai chatgpt gpt api key login sign in エージェントのアカウント APIキー 鍵 ログイン サインイン 契約 your sign-in 自分のサインイン',
    scope: 'usual',
    to: '#/settings/accounts?at=codex',
    when: people,
  },
  {
    id: 'antigravity',
    topic: 'accounts',
    name: 'Antigravity',
    hint: tr('With Google, or a Gemini API key'),
    words: 'agent accounts google gemini agy api key login sign in エージェントのアカウント グーグル APIキー 鍵 ログイン サインイン 契約 your sign-in 自分のサインイン',
    scope: 'usual',
    to: '#/settings/accounts?at=antigravity',
    when: people,
  },
  {
    id: 'opencode',
    topic: 'accounts',
    name: 'OpenCode',
    hint: tr('The providers whose models it uses, and their API keys'),
    words: 'agent accounts provider model openrouter deepinfra api key エージェントのアカウント プロバイダー モデル APIキー 鍵 add another provider 別のプロバイダを追加 プロバイダ',
    scope: 'usual',
    to: '#/settings/accounts?at=opencode',
    when: people,
  },
  {
    id: 'desktop-sign-ins',
    topic: 'accounts',
    name: tr('Agents’ sign-ins'),
    hint: tr('Claude Code, Codex, Antigravity and OpenCode, on this computer'),
    words: 'agent accounts login api key anthropic openai google エージェントのアカウント ログイン サインイン APIキー 鍵 契約',
    scope: 'usual',
    to: '#/settings/accounts?at=desktop-sign-ins',
    when: (c) => c.desktop,
  },
  {
    id: 'claude-default',
    topic: 'accounts',
    name: tr('Which Claude account is used'),
    hint: tr('By default, in each project and in each paddock'),
    words: 'claude code default account choose switch make default anthropic デフォルト ふだん 既定 アカウント 使い分け 切り替え どれを使うか by default',
    scope: 'usual',
    to: '#/settings/accounts?at=claude-default',
    when: people,
  },
  {
    id: 'project-claude',
    topic: 'accounts',
    name: tr('Claude account'),
    hint: tr('Another one of yours, for one project'),
    words: 'claude code anthropic subscription plan api key bedrock work サブスク プラン 契約 APIキー 鍵 仕事用 使い分け',
    scope: 'project',
    to: '#/p/{project}/settings?at=claude',
    project: () => true,
  },
  {
    id: 'paddock-claude',
    topic: 'accounts',
    name: tr('Claude account'),
    hint: tr('Another one of yours, for one paddock'),
    words: 'claude code anthropic subscription plan api key bedrock work customer サブスク プラン 契約 APIキー 鍵 仕事用 使い分け 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=claude',
    paddock: (_, c) => c.isolation && !c.desktop,
  },
  {
    id: 'paddock-codex',
    topic: 'accounts',
    name: 'Codex',
    hint: tr('A sign-in of its own for one paddock'),
    words: 'openai chatgpt api key login customer APIキー 鍵 ログイン サインイン 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=codex',
    paddock: (_, c) => c.isolation && !c.desktop,
  },
  {
    id: 'paddock-antigravity',
    topic: 'accounts',
    name: 'Antigravity',
    hint: tr('A sign-in of its own for one paddock'),
    words: 'google gemini api key login customer APIキー 鍵 ログイン サインイン 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=antigravity',
    paddock: (_, c) => c.isolation && !c.desktop,
  },
  {
    id: 'paddock-opencode',
    topic: 'accounts',
    name: 'OpenCode',
    hint: tr('Providers and API keys of its own for one paddock'),
    words: 'add a provider add another provider model api key customer プロバイダー プロバイダを追加 別のプロバイダを追加 モデル APIキー 鍵 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=opencode',
    paddock: (_, c) => c.isolation && !c.desktop,
  },
  {
    id: 'auto-continue',
    topic: 'accounts',
    name: tr('Continue automatically once the limit resets'),
    hint: tr('When your plan’s usage limit stops a session'),
    words: 'usage limits rate limit quota resume 使用量 使用制限 プランの上限 リミット 再開 自動再開',
    scope: 'usual',
    to: '#/settings/accounts?at=auto-continue',
  },

  // ---- GitHub
  {
    id: 'github',
    topic: 'github',
    name: tr('GitHub connections'),
    hint: tr('Your GitHub accounts, for cloning, pushing and pull requests'),
    words: 'github token pat gh cli connect repository push pull request pr clone agent accounts トークン 鍵 連携 つなぐ 接続 リポジトリ プルリクエスト クローン エージェントのアカウント connected another account 接続しているアカウント 別のアカウント',
    scope: 'usual',
    to: '#/settings/github?at=github',
  },
  {
    id: 'github-default',
    topic: 'github',
    name: tr('Which GitHub connection is used'),
    hint: tr('By default, in each project and in each paddock'),
    words: 'github default account choose switch token gh_token github_token デフォルト ふだん 既定 アカウント 使い分け 切り替え どれを使うか トークン which one is used',
    scope: 'usual',
    to: '#/settings/github?at=github-default',
  },
  {
    id: 'github-commits',
    topic: 'github',
    name: tr('Name and email of commits'),
    hint: tr('Another one for each GitHub connection, say per customer'),
    words: 'git commit commits author committer identity user.name user.email gitconfig git config commit name commit email mail address noreply no-reply customer コミット 作者 作成者 コミッター コミットの名前 コミットのメールアドレス メール アドレス ノーリプライ 顧客 使い分け',
    scope: 'me',
    to: '#/settings/github?at=github-commits,github',
    when: isolated,
  },
  {
    id: 'project-github',
    topic: 'github',
    name: tr('GitHub connection'),
    hint: tr('Another one of yours, or none, for one project'),
    words: 'github token pat repository push pull request pr clone account トークン 鍵 連携 接続 リポジトリ プルリクエスト クローン アカウント 使い分け',
    scope: 'project',
    to: '#/p/{project}/settings?at=github',
    project: (_, c) => c.github,
  },
  {
    id: 'paddock-github',
    topic: 'github',
    name: tr('GitHub connection'),
    hint: tr('The one your agents get in a paddock: none until you choose'),
    words: 'github token pat repository push pull request pr clone account customer トークン 鍵 連携 接続 リポジトリ プルリクエスト クローン アカウント 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=github',
    paddock: () => true,
  },
  {
    id: 'paddock-github-rule',
    topic: 'github',
    name: tr('GitHub connections allowed'),
    hint: tr('Whether a paddock takes ones that reach other repositories too'),
    words: 'used here rule restrict token members’ connections customer only connections that reach just this paddock’s repositories このパドックのリポジトリにだけ届く接続に限る ここで使う接続 ルール 制限 トークン メンバーの接続 顧客 リポジトリ',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=github-rule',
    paddock: () => true,
  },
  {
    id: 'paddock-github-owners',
    topic: 'github',
    name: tr('Owners of its repositories'),
    hint: tr('Whose repositories a paddock’s connections should reach'),
    words: 'remote organization org customer noted look again リモート 組織 顧客 記録 見直す',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=github-owners',
    paddock: () => true,
  },
  {
    id: 'github-app',
    topic: 'github',
    name: tr('GitHub App'),
    hint: tr('So that everyone connects by signing in, without a token'),
    words: 'organization install permissions oauth admin 組織 インストール 権限 連携 管理 the whole server this collie サーバー全体 この Collie',
    scope: 'server',
    to: '#/settings/github?at=github-app',
    when: admin,
  },

  // ---- How agents work
  {
    id: 'new-sessions',
    topic: 'behavior',
    name: tr('Model and effort of new sessions'),
    hint: tr('What each agent starts with unless you choose otherwise'),
    words: 'new sessions default opus sonnet haiku gpt gemini reasoning thinking 新しいセッション 既定 デフォルト 初期値 考える深さ 思考',
    scope: 'usual',
    to: '#/settings/behavior?at=new-sessions',
  },
  {
    id: 'instructions',
    topic: 'behavior',
    name: tr('Instructions for all sessions'),
    hint: tr('Given to every agent you start, in every project'),
    words: 'system prompt custom rules tone claude.md agents.md システムプロンプト プロンプト カスタム指示 ルール 口調 共通の指示 you 自分',
    scope: 'me',
    to: '#/settings/behavior?at=instructions',
  },
  {
    id: 'home-answers',
    topic: 'behavior',
    name: tr('Questions Home may answer for you'),
    hint: tr('Rules for your Home agent; the rest comes to you'),
    words: 'rules approve automatic delegate ルール 代理 回答 自動 任せる 承認 質問 add a rule ルールを追加',
    scope: 'usual',
    to: '#/settings/behavior?at=home-answers',
  },
  {
    id: 'project-home-answers',
    topic: 'behavior',
    name: tr('Questions Home may answer for you'),
    hint: tr('Rules that cover one project'),
    words: 'rules add a rule approve automatic delegate ルールを追加 代理 回答 自動 任せる 承認 質問',
    scope: 'project',
    to: '#/p/{project}/settings?at=home-answers',
    project: () => true,
  },
  {
    id: 'paddock-home-answers',
    topic: 'behavior',
    name: tr('Questions Home may answer for you'),
    hint: tr('Rules for a paddock’s Home'),
    words: 'add a rule ルールを追加 rules approve automatic delegate customer ルール 代理 回答 自動 任せる 承認 質問 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=home-answers',
    paddock: () => true,
  },
  {
    id: 'home-gpu',
    topic: 'behavior',
    name: tr('GPU for Home'),
    hint: tr('Give your Home agent one of the server’s'),
    words: 'home’s container cuda nvidia graphics machine learning Home のコンテナ 機械学習 グラフィック',
    scope: 'me',
    to: '#/settings/behavior?at=home-gpu',
    when: (c) => c.homeGpu,
  },
  {
    id: 'paddock-home-gpu',
    topic: 'behavior',
    name: tr('GPU for Home'),
    hint: tr('For your Home in a paddock'),
    words: 'home’s container cuda nvidia graphics machine learning customer Home のコンテナ 機械学習 グラフィック 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=home-gpu',
    paddock: (p) => p.homeGpu,
  },

  // ---- Skills, MCP and plugins (SettingsTools.tsx)
  {
    id: 'global-skills',
    topic: 'tools',
    name: tr('Global skills & MCP'),
    hint: tr('For everyone’s agents in isolated projects'),
    words: 'the whole server skill mcp server claude.md agents.md settings.json config.toml hooks gitconfig スキル サーバー 全員 共通 指示 フック サーバー全体',
    scope: 'server',
    to: '#/settings/tools?at=global-skills',
    when: serverIsolated,
  },
  {
    id: 'my-skills',
    topic: 'tools',
    name: tr('My skills & MCP'),
    hint: tr('For your agents in all of your isolated projects'),
    words: 'skill mcp server claude.md agents.md settings.json config.toml hooks gitconfig スキル サーバー 指示 フック 自分のskill',
    scope: 'me',
    to: '#/settings/tools?at=my-skills',
    when: isolated,
  },
  {
    id: 'paddock-allow',
    topic: 'tools',
    name: tr('Members’ own MCP servers and plugins'),
    hint: tr('Whether they may come into a paddock'),
    words: 'inside a paddock what members may bring in your own mcp servers and plugins what may come in here allow メンバーに許すこと このパドックで許すこと 許可 持ち込み 自分のMCPサーバーとプラグイン 顧客 パドックの中',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=allow',
    paddock: (_, c) => c.isolation,
  },
  {
    id: 'paddock-allow-connectors',
    topic: 'tools',
    name: tr('Connectors and Codex apps'),
    hint: tr('Whether they may be used in a paddock'),
    words: 'claude.ai gmail drive linear slack allow mcp 許可 アプリ 連携 コネクタ 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=allow-connectors',
    paddock: (_, c) => c.isolation,
  },
  {
    id: 'paddock-group-plugins',
    topic: 'tools',
    name: tr('The group’s plugins'),
    hint: tr('Which of them a paddock’s projects get'),
    words: 'claude code plugin pin version update marketplace プラグイン 固定 バージョン 更新 マーケットプレイス 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=group-plugins',
    paddock: (p, c) => c.isolation && p.group,
  },
  {
    id: 'paddock-bring',
    topic: 'tools',
    name: tr('MCP servers and plugins'),
    hint: tr('Which of your own come into a paddock'),
    words: 'skill mcp plugin allow スキル プラグイン 持ち込み 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=bring',
    paddock: (_, c) => c.isolation,
  },
  {
    id: 'paddock-connectors',
    topic: 'tools',
    name: tr('claude.ai connectors and Codex apps'),
    hint: tr('Whether yours are used in a paddock'),
    words: 'use my connectors and codex apps in this paddock このパドックで自分のコネクタと Codex のアプリを使う gmail drive linear slack codex apps mcp アプリ 連携 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=connectors',
    paddock: (_, c) => c.isolation,
  },
  {
    id: 'project-skills',
    topic: 'tools',
    name: tr('Skills & MCP'),
    hint: tr('What agents get in one project, and where it is from'),
    words: 'skill mcp server repository agents.md スキル サーバー リポジトリ',
    scope: 'project',
    to: '#/p/{project}/settings?at=skills',
    project: (p) => p.isolated,
  },
  {
    id: 'global-plugins',
    topic: 'tools',
    name: tr('Global plugins'),
    hint: tr('For everyone’s Claude Code in isolated projects'),
    words: 'the whole server plugin claude code marketplace プラグイン マーケットプレイス 全員 共通 サーバー全体',
    scope: 'server',
    to: '#/settings/tools?at=global-plugins',
    when: serverIsolated,
  },
  {
    id: 'group-plugins',
    topic: 'tools',
    name: tr('Plugins'),
    hint: tr('For every member in a group’s projects'),
    words: 'plugin claude code marketplace プラグイン マーケットプレイス チーム',
    scope: 'group',
    to: '#/settings/groups/{group}?at=plugins',
    group: (_, c) => c.isolation && !c.desktop,
  },
  {
    id: 'my-plugins',
    topic: 'tools',
    name: tr('My plugins'),
    hint: tr('For your Claude Code in all of your isolated projects'),
    words: 'plugin claude code marketplace プラグイン マーケットプレイス',
    scope: 'me',
    to: '#/settings/tools?at=my-plugins',
    when: (c) => c.isolation && !c.desktop,
  },
  {
    id: 'project-plugins',
    topic: 'tools',
    name: tr('Plugins'),
    hint: tr('For one project, and what your agents get there in all'),
    words: 'plugin claude code marketplace プラグイン マーケットプレイス',
    scope: 'project',
    to: '#/p/{project}/settings?at=plugins',
    project: (p) => p.isolated,
  },

  // ---- Environment and secrets (SettingsTools.tsx)
  {
    id: 'global-env',
    topic: 'env',
    name: tr('Global environment'),
    hint: tr('Variables for everyone’s agents and shells'),
    words: 'the whole server environment variables env secret token api key 環境変数 シークレット 秘密 トークン 鍵 APIキー 全員 共通 サーバー全体',
    scope: 'server',
    to: '#/settings/env?at=global-env',
    when: server,
  },
  {
    id: 'my-env',
    topic: 'env',
    name: tr('My environment'),
    hint: tr('Variables for all of your agents and shells'),
    words: 'environment variables env secret token gh_token api key 環境変数 シークレット 秘密 トークン 鍵 APIキー',
    scope: 'usual',
    to: '#/settings/env?at=my-env',
  },
  {
    id: 'project-secrets',
    topic: 'env',
    name: tr('Project secrets'),
    hint: tr('Variables for the agents and shells of one project'),
    words: 'environment variables env token gh_token api key password 環境変数 秘密 トークン 鍵 APIキー パスワード',
    scope: 'project',
    to: '#/p/{project}/settings?at=secrets',
    project: () => true,
  },
  {
    id: 'paddock-secrets',
    topic: 'env',
    name: tr('Paddock secrets (shared)'),
    hint: tr('Variables for every member of a paddock'),
    words: 'environment variables env token api key password customer 環境変数 秘密 トークン 鍵 APIキー パスワード 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=secrets',
    paddock: (_, c) => c.isolation,
  },
  {
    id: 'paddock-env',
    topic: 'env',
    name: tr('Environment variables (this paddock)'),
    hint: tr('Your own, instead of My environment'),
    words: 'inside a paddock env secret token api key customer シークレット 秘密 トークン 鍵 APIキー 顧客 パドックの中',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=env',
    paddock: () => true,
  },

  // ---- Projects
  {
    id: 'projects',
    topic: 'projects',
    name: tr('Your projects'),
    hint: tr('What each is set to, and a new one'),
    words: 'project list new add create clone folder repository プロジェクト 一覧 新しい 追加 作る 作成 クローン フォルダ リポジトリ',
    scope: 'project',
    to: '#/settings/projects?at=projects',
  },
  {
    id: 'runtime',
    topic: 'projects',
    name: tr('Where agents run'),
    hint: tr('In a container of their own, or directly on the server'),
    words: 'isolated isolation container sandbox host runtime 隔離 コンテナ サンドボックス ホスト 実行環境',
    scope: 'project',
    to: '#/p/{project}/settings?at=runtime',
    project: () => true,
  },
  {
    id: 'limits',
    topic: 'projects',
    name: tr('Memory, CPUs and processes'),
    hint: tr('The most a project’s containers may take'),
    words: 'limits out of memory oom killed ram resources slow メモリ不足 上限 制限 リソース 重い 遅い 落ちる 強制終了',
    scope: 'project',
    to: '#/p/{project}/settings?at=limits',
    project: (p) => p.isolated,
  },
  {
    id: 'nested',
    topic: 'projects',
    name: tr('Allow containers inside (Podman)'),
    hint: tr('For projects that run docker compose, say'),
    words: 'docker compose nested container ドッカー 入れ子 コンテナ',
    scope: 'project',
    to: '#/p/{project}/settings?at=nested',
    project: (p, c) => p.isolated && c.admin,
  },
  {
    id: 'gpu',
    topic: 'projects',
    name: tr('GPU'),
    hint: tr('Give a project’s containers one of the server’s'),
    words: 'cuda nvidia graphics machine learning 機械学習 グラフィック',
    scope: 'project',
    to: '#/p/{project}/settings?at=gpu',
    project: (p, c) => p.isolated && c.admin && p.gpu,
  },
  {
    id: 'network',
    topic: 'projects',
    name: tr('Network'),
    hint: tr('Which hosts agents may reach'),
    words: 'internet allowlist whitelist firewall domain host blocked recent connections access 最近の接続 インターネット 許可リスト 接続先 つながらない 通信 ドメイン ホスト ブロック 外部 ファイアウォール',
    scope: 'project',
    to: '#/p/{project}/settings?at=network',
    project: (p) => p.isolated,
  },
  {
    id: 'project-image',
    topic: 'projects',
    name: tr('Agent image'),
    hint: tr('What is installed in a project’s containers'),
    words: 'container docker containerfile packages tools コンテナ パッケージ ツール インストール',
    scope: 'project',
    to: '#/p/{project}/settings?at=image',
    project: (p) => p.isolated && p.images,
  },
  {
    id: 'clean-check',
    topic: 'projects',
    name: tr('Clean check'),
    hint: tr('The command that checks a session’s committed work'),
    words: 'test ci lint build command テスト コマンド 検証 確認 ビルド',
    scope: 'project',
    to: '#/p/{project}/settings?at=clean-check',
    project: (p, c) => p.git && c.isolation,
  },
  {
    id: 'project-containers',
    topic: 'projects',
    name: tr('A project’s containers'),
    hint: tr('What runs now, and stopping it'),
    words: 'containers stop kill restart running stuck コンテナ 止める 停止 再起動 動作中 固まった',
    scope: 'project',
    to: '#/p/{project}/settings?at=containers',
    project: (p) => p.isolated,
  },
  {
    id: 'issue-key',
    topic: 'projects',
    name: tr('Issue key'),
    hint: tr('The letters before the numbers of a project’s issues'),
    words: 'code and issues prefix rename コードと イシュー 番号 接頭辞 変更',
    scope: 'project',
    to: '#/p/{project}/settings?at=issue-key',
    project: (p) => p.issues,
  },
  {
    id: 'old-memory',
    topic: 'projects',
    name: tr('Old shared auto memory'),
    hint: tr('Notes that Claude used to keep for a whole group'),
    words: 'claude memory notes メモリ 記憶 メモ',
    scope: 'project',
    to: '#/p/{project}/settings?at=old-memory',
    project: (p) => p.manager && p.group,
  },
  {
    id: 'remove-project',
    topic: 'projects',
    name: tr('Remove project'),
    hint: tr('With its sessions, issues and schedules; its files stay'),
    words: 'delete 消す 片付ける',
    scope: 'project',
    to: '#/p/{project}/settings?at=remove-project',
    project: (p) => p.manager,
  },

  // ---- Paddocks
  {
    id: 'paddocks',
    topic: 'paddocks',
    name: tr('Your paddocks'),
    hint: tr('Yours and your groups’, each with a page of its own'),
    words: 'paddock customer client separate wall 顧客 分離 分ける 壁 一覧',
    scope: 'paddock',
    to: '#/settings/paddocks?at=paddocks',
    when: (c) => c.isolation || c.paddocks,
  },
  {
    id: 'new-paddock',
    topic: 'paddocks',
    name: tr('New paddock'),
    hint: tr('For a customer’s projects, say'),
    words: 'create add make customer client 作る 作成 追加 顧客',
    scope: 'paddock',
    to: '#/settings/paddocks?at=new-paddock',
    when: isolated,
  },
  {
    id: 'project-paddock',
    topic: 'paddocks',
    name: tr('A project’s paddock'),
    hint: tr('Which paddock a project is in'),
    words: 'paddock move customer separate home 移す 移動 顧客 分離',
    scope: 'project',
    to: '#/p/{project}/settings?at=paddock',
    project: (p) => p.paddock,
  },
  {
    id: 'paddock-name',
    topic: 'paddocks',
    name: tr('A paddock’s name'),
    hint: tr('Rename it'),
    words: 'name rename 名前 変更',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=name',
    paddock: (p) => p.mine,
  },
  {
    id: 'paddock-projects',
    topic: 'paddocks',
    name: tr('A paddock’s projects'),
    hint: tr('What is in it, and how each reaches the network'),
    words: 'projects list network プロジェクト 一覧 ネットワーク',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=projects',
    paddock: () => true,
  },
  {
    id: 'paddock-network',
    topic: 'paddocks',
    name: tr('Home’s network'),
    hint: tr('Only the allowed hosts, or the whole internet'),
    words: 'internet allowlist domain host web search network インターネット 許可リスト 接続先 ドメイン 通信 Web検索',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=network',
    paddock: () => true,
  },
  {
    id: 'paddock-new-network',
    topic: 'paddocks',
    name: tr('Allowed hosts'),
    hint: tr('For a paddock’s Home, and what new projects there start with'),
    words: 'new projects’ network internet allowlist domain host 新しいプロジェクトのネットワーク インターネット 許可リスト 接続先 ドメイン 通信',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=new-network',
    paddock: () => true,
  },
  {
    id: 'paddock-delete',
    topic: 'paddocks',
    name: tr('Delete the paddock'),
    hint: tr('With its Homes and their conversations, once it has no projects'),
    words: 'remove only when empty 消す 空のときだけ',
    scope: 'paddock',
    to: '#/settings/paddocks/{paddock}?at=delete',
    paddock: (p) => p.mine,
  },

  // ---- Groups (SettingsGroups.tsx)
  {
    id: 'groups',
    topic: 'groups',
    name: tr('Your groups'),
    hint: tr('Those you are in, each with a page of its own'),
    words: 'groups team share members チーム 共有 メンバー 一覧',
    scope: 'group',
    to: '#/settings/groups?at=groups',
    when: people,
  },
  {
    id: 'new-group',
    topic: 'groups',
    name: tr('New group'),
    hint: tr('To share projects and sessions with others'),
    words: 'create add team share 作る 作成 追加 チーム 共有',
    scope: 'group',
    to: '#/settings/groups?at=new-group',
    when: (c) => people(c) && c.createGroups,
  },
  {
    id: 'group-members',
    topic: 'groups',
    name: tr('A group’s members'),
    hint: tr('Who is in it, and who owns it'),
    words: 'members owner add remove role invite メンバー オーナー 追加 外す 役割 招待 チーム',
    scope: 'group',
    to: '#/settings/groups/{group}?at=members',
    group: (_, c) => people(c),
  },
  {
    id: 'group-projects',
    topic: 'groups',
    name: tr('A group’s projects'),
    hint: tr('Those its members share'),
    words: 'projects share プロジェクト 共有',
    scope: 'group',
    to: '#/settings/groups/{group}?at=projects',
    group: (_, c) => people(c),
  },
  {
    id: 'group-leave',
    topic: 'groups',
    name: tr('Leave the group'),
    hint: tr('You no longer see its projects and sessions'),
    words: 'leave quit out 抜ける 脱退 やめる 退会',
    scope: 'group',
    to: '#/settings/groups/{group}?at=leave',
    group: (g, c) => people(c) && g.member,
  },
  {
    id: 'group-delete',
    topic: 'groups',
    name: tr('Delete the group'),
    hint: tr('Once it has no projects'),
    words: 'remove 消す 解散',
    scope: 'group',
    to: '#/settings/groups/{group}?at=delete',
    group: (g, c) => people(c) && g.manage,
  },
  {
    id: 'admin-groups',
    topic: 'groups',
    name: tr('Only admins can create groups'),
    hint: tr('Or everyone can'),
    words: 'groups restrict permission the whole server 権限 制限 作成 作る サーバー全体',
    scope: 'server',
    to: '#/settings/groups?at=admin-groups',
    when: server,
  },

  // ---- Users (SettingsUsers.tsx)
  {
    id: 'users',
    topic: 'users',
    name: tr('Users'),
    hint: tr('Make admins, disable, delete, hand projects over'),
    words: 'people members accounts admin role disable delete transfer passkey recovery locked out メンバー 管理者 権限 役割 無効 削除 退職 引き継ぎ 移す 復旧 ログインできない',
    scope: 'server',
    to: '#/settings/users?at=users',
    when: server,
  },
  {
    id: 'invite',
    topic: 'users',
    name: tr('Invite someone'),
    hint: tr('A link to join this server, and maybe a group'),
    words: 'add user member link new 招待 追加 ユーザー 新しい人 リンク',
    scope: 'server',
    to: '#/settings/users?at=invite',
    when: server,
  },
  {
    id: 'open-invites',
    topic: 'users',
    name: tr('Open invitations & links'),
    hint: tr('Not used yet: revoke them here'),
    words: 'invite cancel revoke expire 招待 取り消し 取り消す 期限',
    scope: 'server',
    to: '#/settings/users?at=open-invites,users',
    when: server,
  },
  {
    id: 'recoveries',
    topic: 'users',
    name: tr('Recovery links waiting for approval'),
    hint: tr('Another admin asked to let someone back in'),
    words: 'passkey lost approve パスキー なくした 承認 復旧',
    scope: 'server',
    to: '#/settings/users?at=recoveries,users',
    when: server,
  },
  {
    id: 'held-homes',
    topic: 'users',
    name: tr('Homes kept after leaving a group'),
    hint: tr('Download them, give them back or delete them'),
    words: 'left offboarding paddock 退職 脱退 抜けた 保管 返す パドック',
    scope: 'server',
    to: '#/settings/users?at=held-homes,users',
    when: server,
  },

  // ---- Containers and storage
  {
    id: 'containers',
    topic: 'resources',
    name: tr('Everyone’s containers'),
    hint: tr('What runs now, and stopping it'),
    words: 'containers kill stop podman running コンテナ 止める 停止 動作中',
    scope: 'server',
    to: '#/settings/resources?at=containers',
    when: serverIsolated,
  },
  {
    id: 'agent-images',
    topic: 'resources',
    name: tr('Agent images'),
    hint: tr('What is installed in containers: rebuild it, or add your own'),
    words: 'container docker containerfile default image new image collie standard rebuild packages certificates コンテナ 既定のイメージ デフォルトのイメージ 新しいイメージ collie 標準 作り直す ビルド パッケージ 証明書',
    scope: 'server',
    to: '#/settings/resources?at=agent-images',
    when: serverIsolated,
  },
  {
    id: 'container-limit',
    topic: 'resources',
    name: tr('Running containers per person'),
    hint: tr('How many one person may have at once'),
    words: 'limit max container 上限 制限 同時 コンテナ',
    scope: 'server',
    to: '#/settings/resources?at=container-limit',
    when: serverIsolated,
  },
  {
    id: 'default-limits',
    topic: 'resources',
    name: tr('Default limits per container'),
    hint: tr('Memory, CPUs and processes, for projects without their own'),
    words: 'out of memory oom ram cpu resources メモリ不足 上限 制限 リソース',
    scope: 'server',
    to: '#/settings/resources?at=default-limits',
    when: serverIsolated,
  },
  {
    id: 'disks',
    topic: 'resources',
    name: tr('Disks'),
    hint: tr('How full they are'),
    words: 'storage disk space full free ストレージ 容量 空き いっぱい',
    scope: 'server',
    to: '#/settings/resources?at=disks',
    when: admin,
  },
  {
    id: 'clean-up',
    topic: 'resources',
    name: tr('Clean-up'),
    hint: tr('When old runs and archived sessions are deleted'),
    words: 'storage delete archive sessions kept per schedule retention automatic 定期実行ごとに残すセッション ストレージ 削除 掃除 アーカイブ 定期実行 保存期間 片付け 容量',
    scope: 'server',
    to: '#/settings/resources?at=clean-up',
    when: admin,
  },
  {
    id: 'disk-usage',
    topic: 'resources',
    name: tr('What takes the space'),
    hint: tr('By project, person and session, and what is left over'),
    words: 'usage scan storage disk size worktree leftover ストレージ 容量 使用量 スキャン 大きい 残り 掃除 ディスク',
    scope: 'server',
    to: '#/settings/resources?at=disk-usage',
    when: admin,
  },
  {
    id: 'metrics',
    topic: 'resources',
    name: tr('Metrics'),
    hint: tr('How busy the server is, now and over time'),
    words: 'cpu memory load gpu network processes performance slow メモリ 負荷 重い 遅い プロセス 性能 グラフ',
    scope: 'server',
    to: '#/settings/resources?at=metrics',
    when: server,
  },
  {
    id: 'metrics-public',
    topic: 'resources',
    name: tr('Let everyone see the server’s metrics'),
    hint: tr('Who sees these: admins, or everyone'),
    words: 'metrics public share 公開 見られる人 全員 負荷',
    scope: 'server',
    to: '#/settings/resources?at=metrics-public',
    when: server,
  },

  // ---- Updates
  {
    id: 'version',
    topic: 'updates',
    name: tr('Version'),
    hint: tr('What runs here, and whether a newer one is out'),
    words: 'update upgrade release notes check 更新 最新 アップデート 確認 リリースノート',
    scope: 'server',
    to: '#/settings/updates?at=version',
    when: admin,
  },
  {
    id: 'update-now',
    topic: 'updates',
    name: tr('Update Collie'),
    hint: tr('Install a new release, now or later'),
    words: 'upgrade install restart new version release 更新 最新 インストール 再起動 新しいバージョン',
    scope: 'server',
    to: '#/settings/updates?at=update-now,version',
    when: admin,
  },
  {
    id: 'auto-update',
    topic: 'updates',
    name: tr('Install updates automatically'),
    hint: tr('Once nothing is in use'),
    words: 'update upgrade automatic settings 更新 自動更新 最新',
    scope: 'server',
    to: '#/settings/updates?at=auto-update',
    when: admin,
  },

  // ---- Activity (Activity.tsx)
  {
    id: 'my-activity',
    topic: 'log',
    name: tr('Your activity'),
    hint: tr('What you did, and what admins did to your account'),
    words: 'activity history log audit アクティビティ 履歴 ログ 記録 監査',
    scope: 'me',
    to: '#/settings/log?at=my-activity',
  },
  {
    id: 'activity',
    topic: 'log',
    name: tr('Everyone’s activity'),
    hint: tr('Sign-ins, users, groups and server settings'),
    words: 'activity audit log history アクティビティ 監査 ログ 履歴 記録',
    scope: 'server',
    to: '#/settings/log?at=activity',
    when: server,
  },
]

// ---- what another build adds (modules.ts) ----

type Described = { words?: string; hint?: () => string }
/** (Of what modules.ts has of them.) */
export interface Added {
  tabs: (Described & { id: string; label: () => string; topic?: string })[]
  sections: (Described & { id: string; label?: () => string })[]
  screens: (Described & { path: string; label: () => string })[]
}

/** The topic of what another build adds for admins: the one it says, or one of its own. */
export const addedTopic = (x: { id: string; topic?: string }) => (x.topic && topics.has(x.topic) ? x.topic : x.id)
/** The mark (data-at) around what another build adds. */
export const addedMark = (id: string) => 'added-' + id
/** The group of its screens, after the others. */
export const SCREENS_GROUP = { id: 'screens', name: tr('Other screens') }

const topics = new Set(GROUPS.flatMap((g) => g.topics.map((x) => x.id)))

/** What is typed on a tab another build adds, and not saved yet, is a draft
 *  (settingsDrafts.ts) under this. */
export const addedDrafts = (id: string) => 'added/' + id
/** Under what the drafts of a topic are: any of them marks it in the list. */
export const draftsOf = (topic: string, tabs: { id: string; topic?: string }[]) => [topic, ...tabs.filter((x) => addedTopic(x) === topic).map((x) => addedDrafts(x.id))]

/** What another build adds, as settings: what it has for admins is a topic of
 *  its own unless it says which one it goes with, a card is with the updates
 *  it is shown above, and a screen is with the other screens. name and hint
 *  are in the UI's language already. */
export function addedSettings({ tabs, sections, screens }: Added): Setting[] {
  // (A card that doesn't say what it is called has only its id: "update-token".)
  const byId = (id: string) => id.replace(/[-_]+/g, ' ').replace(/^./, (c) => c.toUpperCase())
  return [
    ...tabs.map(
      (x): Setting => ({
        id: 'tab:' + x.id,
        topic: addedTopic(x),
        name: x.label(),
        hint: x.hint?.() || '',
        words: x.words || '',
        scope: 'server',
        to: `#/settings/${addedTopic(x)}?at=${addedMark(x.id)}`,
        when: admin,
      }),
    ),
    ...sections.map(
      (x): Setting => ({
        id: 'section:' + x.id,
        topic: 'updates',
        name: x.label?.() || byId(x.id),
        hint: x.hint?.() || '',
        words: x.words || '',
        scope: 'server',
        to: `#/settings/updates?at=${addedMark(x.id)}`,
        when: admin,
      }),
    ),
    ...screens.map((x): Setting => ({ id: 'screen:' + x.path, topic: 'screen:' + x.path, name: x.label(), hint: x.hint?.() || '', words: x.words || '', scope: 'me', to: '#/' + x.path })),
  ]
}
