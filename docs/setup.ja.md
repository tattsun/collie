# セットアップ

[English](setup.md) | **日本語** · [← README](../README.ja.md)

Linux サーバで、Collie を専用ユーザーの常駐サービスとして HTTPS で動かす手順です。パスキー・通知・PWA はどれも HTTPS が必要です。Mac で動かす場合は [Mac で動かす](#mac-で動かす) を見てください。

サーバには systemd、Podman 5 以降、2GB 以上のメモリが必要です。メモリが足りないと、スワップがない限り、エージェント用イメージのビルドがメモリ不足で失敗します。`setup-host.sh` は apt・dnf・zypper・pacman でパッケージを入れるので、Debian 13 以降、Ubuntu 26.04 以降、Fedora、RHEL 9/10 とその互換ディストリ（AlmaLinux、Rocky）、openSUSE、Arch で使えます。それ以外では、自分で入れるものの一覧を表示します。

まず、どうやってアクセスしてもらうかを決めます:

| | 開くアドレス | 必要なもの |
|---|---|---|
| **独自ドメイン** | `https://collie.example.com`（どこからでも） | ドメインと、80・443 番ポートをインターネットに開けたサーバ。証明書は Collie が Let's Encrypt から自分で取ります |
| **手持ちのリバースプロキシ** | Caddy・nginx などで公開しているアドレス | 同じマシン上で、すでに HTTPS を出しているプロキシ |
| **Cloudflare Tunnel** | `https://collie.example.com`（どこからでも。手前に Cloudflare Access） | Cloudflare で管理しているドメイン。サーバのポートは開けません（[Cloudflare Tunnel と Access](cloudflare.ja.md)） |
| **Tailscale** | tailnet 内なら `https://<マシン名>.<tailnet>.ts.net`。Funnel を使えばどこからでも | サーバと、使うすべての端末に Tailscale（Funnel なしの場合） |

最初のパスキーを作る前に決めてください。パスキーは作ったときのアドレスでしか使えません（[別のアドレスに移す](#別のアドレスに移す)）。

## かんたんインストール

サーバで、sudo を使えるユーザーで実行します:

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

上のどの方法にするか（または、手元のネットワークで試すだけの HTTP）を聞いてから、手順 1 と 2 を代わりに行い、[手順 3](#3-最初の管理者になる) で開くリンクを表示します。数分かかり、そのほとんどはエージェント用イメージの準備です。

- 最新のリリースを入れるので、Collie 自体はサーバでビルドしません。エージェント用イメージはサーバでビルドします。土台はできあがったものを取ってきて、その上に最新の Claude Code・Codex・Playwright を入れます。何かを入れる前に、Admin → Updates と同じく、リリースの署名を Collie の鍵で確かめます。手順 1 と 2 のために実行するスクリプトも、同じリリースのものです。
- Tailscale を選んだときは、まだなら Tailscale のインストール（Tailscale 公式のスクリプトで）とサーバのログインもするか聞きます。
- メモリが 1GB 程度でスワップのないサーバでは、2GB のスワップファイル（`/swapfile`）を追加するか聞きます。
- アクセス方法を変えるときは、もう一度実行します。手順 1・2 のオプション（`--allow` など）や、質問なしでのインストールについては `--help` を付けて確認できます（`curl … | sudo bash -s -- --help`）。

手作業でセットアップするときや、自分でビルドしたものを動かすときは、以下の手順に沿ってください。

## 1. ホストの準備（初回のみ、sudo で）

```bash
sudo ./deploy/setup-host.sh            # 独自ドメインなら --public を付ける
```

Podman を入れ、Collie と全エージェントを動かす専用ユーザー `collie` を作ります。エージェントからあなた自身の `~/.ssh` や個人ファイルには触れなくなります。あわせてファイアウォールのルールも入ります。このユーザーのプロセスはインターネットには出られますが、LAN・tailnet・このサーバ自身には接続できません。サーバが直接つながっているネットワークは、グローバルアドレスのもの（IPv6 の家庭内ネットワークなど）でも接続できません。その先の LAN はプライベートアドレスだという前提です。NAS などに接続させたいときは `--allow 192.168.1.20/32` のように指定します。`--allow` でも、このサーバ自身のアドレスには接続できません。オプションの一覧は `--help` で確認できます。以前の `setup-host.sh` でセットアップしたサーバでは、もう一度実行するとこのルールになります。

あわせて、`collie` ユーザーが動かすもの全体（Collie とすべてのコンテナ）のメモリを、サーバのメモリから 2GB を引いた量までに制限します（小さいサーバではメモリの半分。`--memory-max 12G` で量を指定、`--memory-max off` で制限なし）。暴走したビルドが SSH・Tailscale・システムの分まで使い切ることはなくなり、メモリが足りなくなったときは、Collie 本体より先にコンテナの中のプロセスが終了させられます。各プロジェクトのコンテナにも個別の上限があり、初期値はサーバのメモリのうち 2GB を超える分の半分で、2〜6GB の範囲です（`--container-memory`、またはプロジェクトごとに Project → Settings で変更）。

`--public` を付けると、root ではない Collie が 80・443 番ポートで待ち受けられるようになります。このマシンのどのユーザーも 80 番以上のポートで待ち受けられるようになるので、Collie 用のサーバで使ってください。ufw か firewalld が有効なら 80・443・8443〜8446 番（8443〜8446 は[プレビュー](#プレビュー)用）も開けます。クラウドのファイアウォール（セキュリティグループなど）は自分で開けてください。

## 2. Collie の導入（`collie` ユーザーで）

```bash
sudo machinectl shell collie@        # systemd --user が使えるログインセッション
curl https://mise.run | sh           # そのあと ~/.bashrc で mise を有効化
git clone <this repo> && cd collie
mise trust && mise install
mise run install --domain collie.example.com     # または下の表のどれか
```

| | |
|---|---|
| `--domain collie.example.com` | 独自ドメイン |
| `--proxy https://collie.example.com` | 手持ちのリバースプロキシの後ろ（そのアドレスで公開） |
| `--serve` | Tailscale、tailnet 内だけ |
| `--funnel` | Tailscale、tailnet とインターネット |
| `--cloudflare https://collie.example.com …` | Cloudflare Tunnel と Access の後ろ（[手順](cloudflare.ja.md)） |

Collie とエージェント用のコンテナイメージをビルドし、systemd ユーザーサービスとして登録します。イメージの土台（Ubuntu のパッケージ・Podman・mise）は、手元のソースに対応するものが GHCR に公開されていればそれをダウンロードし、なければサーバでビルドします。どちらの場合も初回は数分かかります。

ログ: `journalctl --user -u collie -f`

### 独自ドメイン

最初に Collie を開く前に、ドメインの DNS をこのサーバに向け、80・443 番ポート（[プレビュー](#プレビュー)を使うなら 8443〜8446 番も）を開けておいてください。証明書は最初のアクセスで取得します。Let's Encrypt は何度か失敗するとしばらく発行してくれなくなります。80 番は HTTPS へのリダイレクトと Let's Encrypt への応答にだけ使います。

### 手持ちのリバースプロキシ

同じマシンで動かし、WebSocket も含めて `http://127.0.0.1:7878` に転送します。接続元のアドレスは `X-Forwarded-For` で渡してください。Collie はログインの試行回数をアドレスごとに制限するので、渡さないと全員が 1 つの枠を分け合うことになります。また Collie には、ページが HTTPS だと分かっている必要があります。`--proxy` を付けるとアドレスが伝わります。付けない場合は、プロキシが `X-Forwarded-Proto: https` を送ってください（Caddy は自動で送ります）。Caddy ならこれだけです:

```
collie.example.com {
	reverse_proxy 127.0.0.1:7878
}
```

nginx の場合:

```nginx
location / {
    proxy_pass http://127.0.0.1:7878;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto https;
}
```

Cloudflare Tunnel は、手前に Cloudflare Access を置く専用の手順があります: [Cloudflare Tunnel と Access](cloudflare.ja.md)。

### Tailscale Funnel

初回は `--funnel` が、tailnet で Funnel を許可するためのリンクを表示します。インターネットから外すときは、かんたんインストールをもう一度実行して Tailscale を選び（または `mise run install --serve`）、`tailscale funnel status` に出てこないことを確認してください。

## 3. 最初の管理者になる

1. インストーラが表示したリンクを開きます。リンクには初期設定用のトークンが入っています。もう一度見たいときは `collie` ユーザーで `collie --print-token` を実行します。パスキーができるまでは、このトークンが唯一の入口です。tailnet や LAN の中にいるだけではログインできません。
2. **Create passkey** を押します。あなたが最初の管理者になり、以後のログインはパスキーだけになります。トークンは使えなくなります。
3. Account → **Agent accounts** で自分の Claude Code / Codex をつなぎます。手順は画面に表示されます。Claude のアカウントは複数登録でき（サブスク・Amazon Bedrock（キーまたは [AWS SSO](aws-sso.ja.md)）・API キー・カスタム設定）、Project → Settings → **Claude account** でプロジェクトごとに選べます。サブスクは有料プラン（Pro・Max・Ultra・Team・Enterprise）のことで、無料プランでは Claude Code を使えません。コンテナのエージェントが Claude につながる手段（本人のアカウント、グローバルか本人の環境変数のキー、コンテナの中でのログイン）が Collie から見つからない人には、メッセージを送って失敗させる代わりに、送信欄にこの画面へのリンクを出します。別の方法で設定してある場合のために「そのまま送信」もあります。
4. ほかの人は Admin → Users → **Invite** から招待します。招待を受けたときに入るグループ（メンバーかオーナーか）も選べます。エージェントは各自のアカウントで動くので、利用料もそれぞれの負担です。リンクは Safari か Chrome で開くよう伝えてください。LINE や Slack などのアプリ内ブラウザでは、パスキーを作れないことがよくあります。
5. トークンを配る代わりに各自が GitHub にサインインできるように、Collie の GitHub App を作ります。[GitHub](#github) を見てください。

## プレビュー

セッションの **プレビュー** タブには、そのエージェントがプロジェクトのコンテナ（ホスト実行のプロジェクトならサーバ）で起動したサーバ（`npm run dev` など）が並びます。タップすると Collie 経由で新しいタブに開きます。ホットリロードもそのまま動きます。

- どのセッションのサーバかは、サーバが動いているフォルダ（わからなければ、それを起動したシェルのフォルダ）で判定します。このセッションのサーバを先頭に、同じコンテナのほかの自分のセッションのもの、判定できなかったものの順に並びます。worktree を使わないセッションはプロジェクトのフォルダを共有するので、そこのサーバも共有します。
- ホスト実行のプロジェクトでは、ホスト実行のエージェントがみなサーバ上の同じユーザーで動きます。そのため、セッションごとに自分のフォルダで動いているサーバだけを表示し、開けるようにしています。

プレビューは Collie とは別のオリジンで配信するので、エージェントが書いたページから Collie のログイン情報を読んだり使ったりはできません。既定では、Collie と同じアドレスの別ポートを 4 つ（`--preview-ports`）使い、ポートごとに別のオリジンになります:

| | プレビューのアドレス | 必要な設定 |
|---|---|---|
| **独自ドメイン** | `https://collie.example.com:8443`〜`:8446` | 8443〜8446 番ポートも開けます。`setup-host.sh --public` が ufw・firewalld では開けます。クラウドのファイアウォールは自分で開けてください |
| **手持ちのリバースプロキシ** | そのアドレスの別ポート | `http://127.0.0.1:7879`〜`:7882` を同じ数の連続したポートで（WebSocket も含めて）公開し、インストーラのオプションに `--preview-url :8443`（その最初のポート）を足します |
| **Tailscale** | `https://<マシン名>.<tailnet>.ts.net:8443`〜`:8446` | 不要（`--serve`・`--funnel` が設定します）。Funnel で使えるのは 443 番のほか 8443 番と 10000 番だけなので、Funnel では 2 つです |
| **Cloudflare Tunnel** | ポートでは使えません（トンネルはポートを区別できません） | 下のプロジェクトごとの名前を使います（[Cloudflare での設定](cloudflare.ja.md#プレビュー)） |
| 試しに動かす | `http://<サーバ>:7879`〜`:7882` | 不要 |

既定を別ポートにしているのは、独自ドメインでも Tailscale でも LAN でも同じように動き、Collie がすでに持っている証明書がそのまま使えて、DNS に何も足さなくてよいからです。Tailscale の証明書はマシン自身の名前にしか出ないので、Tailscale では別ポートしか選べません。ただし、ポートでは Cookie が分かれず、各ポートは使い回されます:

- 1 つのブラウザで、ポートごとに 1 つずつプレビューを開けます。新しく開くと空いているポートを使い、空きがなければいちばん長く使っていないポートを置き換えます。HTTPS なら、前のプロジェクトのページがそのポートでブラウザに保存したもの（Cookie 以外）は先に消えます。ただし、そのポートで開いたままのページからは、次にそこで開いたものを読めてしまいます。
- ブラウザは、Collie のホスト名の Cookie をすべて（同じ名前の別ポートで動く別の Web アプリのものも）プレビューに送ります。Collie が取り除くのは自分の Cookie だけです。
- そこのページは、Collie のホスト名の Cookie を上書きしたり大量に設定したりできます。Collie からログアウトさせたり、サイトデータを消すまでそのブラウザで Collie を開けなくしたりできてしまいます。

**プロジェクトごとの名前**にすれば、ほとんど起きなくなります。独自ドメインなら、こちらがおすすめです。プロジェクトのコンテナごとに専用のホスト名、つまり専用のオリジンを持ちます。あるプロジェクトのページから、ほかのプロジェクトのプレビューや Collie の Cookie は読めません。ただし、プレビューの名前はどれも同じサイトなので、Cookie を設定することはできます。ワイルドカードの DNS レコード（`*.preview.example.com`）をサーバに向け、`--preview-url 'https://*.preview.example.com'` を付けてください:

- `--domain` の場合は 443 番で配信し、プロジェクトの名前ごとの証明書を最初に開いたときに取得します（数秒かかります）。Let's Encrypt が新しい名前に発行するのは、ドメインごとに週 50 件までです。
- 手持ちのリバースプロキシの後ろでは、ワイルドカード証明書（Caddy なら DNS プロバイダのプラグインで取得）を用意し、その名前を `http://127.0.0.1:7879` に転送します（このとき使うのはこのポート 1 つだけです）。
- 名前は Collie とは別のドメインから取ってください（この例のように `example.com` の下だと、プレビューから `collie.example.com` の Collie 向けの Cookie を設定できてしまいます）。`collie-preview.net` などにすれば、Cookie も完全に切り離せます。

補足:

- `localhost` かすべてのアドレスで待ち受けているサーバが見つかります。プロジェクトのコンテナは、エージェント・ターミナル・プレビューのどれも使われないまま 30 分たつと止まり、その中のサーバも止まります。
- サーバには `localhost:<ポート>` へのリクエストとして届くので、Vite や webpack などの開発サーバのホスト名チェックはそのまま通ります。
- プレビューでは Service Worker は動きません。
- `--preview-addr off` でプレビューを止められます。

## GitHub

エージェントは、各自の GitHub アカウントとして GitHub のリポジトリを扱えます（clone、push、プルリクエストの作成）。管理者がこの Collie 用の GitHub App を一度作り、各自が自分のアカウントを接続して、使わせるリポジトリを選びます。自分の環境変数やプロジェクトのシークレットの `GH_TOKEN` もこれまでどおり使え、設定されていればそちらが使われます（グループのプロジェクトでは、シークレットのものがメンバー全員に）。全体共通の環境変数の `GH_TOKEN` は、接続した人には使われません。

アプリを作るには、みんなが Collie を開くアドレスで Admin → **GitHub** を開き、**GitHub App を作成**、続けて **GitHub で続ける** を押します。GitHub のフォームが入力済みで開くので、名前（GitHub 全体で重複できません）を確認して、GitHub の **Create GitHub App** を押します。自分のアカウントではなく Organization の持ち物にするときは、先にその Organization を入力してください。その Organization のオーナーである必要があります。

- アプリは、作ったときのアドレス（Collie に `--public-url` があればそのアドレス）に戻ってきます。[別のアドレスに移した](#別のアドレスに移す)ら、GitHub のアプリの設定で **Callback URL** と **Setup URL** を新しいアドレスに変えてください（パスはそのままです）。
- 各自が自分のアカウントにインストールできるように、公開アプリとして作ります。誰が何をできるかは[セキュリティ](security.ja.md#github)にあります。
- ワークフローの実行や変更はできません。`.github/workflows/` を変更する push は拒否されます。権限は GitHub のアプリの設定で追加でき、インストール先のアカウントごとに承認が必要です。追加する前に[セキュリティ](security.ja.md#github)を読んでください。
- Collie から外すと、Collie での全員の接続が解除されます。GitHub 上のアプリも、その設定画面から削除してください。

そのあと各自が Account → **エージェントのアカウント** → **GitHub** で **GitHub に接続**、**GitHub で続ける** を押し、アプリを承認します。**リポジトリを選ぶ** で、自分のアカウント（または自分がオーナーの Organization）に、全リポジトリか一部のリポジトリを選んでインストールします。Organization のオーナーが Organization 全体に一度インストールすれば、メンバーは接続するだけで済みます。

- iPhone のホーム画面のアプリからだと、GitHub は Safari で開き、Safari では Collie にログインしていないか、別のログインになっています。そのときは GitHub から戻ったページにコードが出るので、コピーして Collie に戻り、始めてから 15 分以内に貼り付けてください。アプリの作成も同じです。
- コンテナでもホスト実行のプロジェクトでも、`gh` と `https://` の git はこの接続を使います。トークンが必要なほかのツールには、そのつど `gh auth token` で渡してください。トークンは数時間ごとに変わり、Collie が新しくするのは Collie が動いている間だけです。
- 接続したときにすでに動いていたエージェントとターミナルは、次に起動したときから接続を使います。
- 接続している間は、コンテナの中で `gh auth login` と `gh config set` は使えません。そこでの gh の設定は Collie が管理しているためです。

## アップデート

Collie は GitHub の新しいリリースを確認します。リリースが出ると、管理者の画面のサイドバー下部に `vX → vY` と表示され、Admin → **Updates** から更新できます。新しいバージョンのダウンロードと準備が済んだあと、いつ再起動するかを選びます:

- **5 分後**: 全員の画面に時刻つきのバナーが出て、通知も届きます。
- **何も使われていないとき**: エージェントが動いておらず、ターミナル・プレビュー・バックグラウンドの処理（開発サーバやビルド）も使われていない状態が 10 分続いたとき。
- **今すぐ**

同じ画面で **アップデートを自動でインストール** をオンにすると、2 つ目と同じタイミングで自動的に更新します。

- サービスが再起動します。実行中のエージェントは止まり、次のメッセージで会話の続きから再開します。開いているブラウザは自動でリロードされます。
- 新しいバージョンが起動しなかったときは、元のバージョンとデータに戻し、何が起きたかを Updates の画面に表示します。失敗したバージョンを自動でもう一度試すことはありません。
- 自分で更新できるのは Linux で、かんたんインストールか `mise run install` で入れた systemd のユーザーサービスとして動いている場合だけです。この機能より前のビルドで動いているサーバは、一度だけ下の手順で手動で更新してください。

ソースから更新する場合:

```bash
cd collie && git pull
mise install
mise run install --domain collie.example.com    # 初回と同じオプションで
```

イメージの中の Claude Code / Codex だけを更新したいときは、Admin → Containers → **Collie standard** → **Details** → **Rebuild** か、`collie --build-image` を実行します。入れ直すのはエージェントだけで、土台はそのまま残り、Collie の更新と一緒に新しくなります。管理者が追加したエージェント用イメージも、その上に作り直されます。各プロジェクトのコンテナは、中で何も使われていないときに次に再起動したタイミングで、新しいイメージに切り替わります。新しいイメージでの最初の起動には数分かかることがあり（Podman がコンテナのユーザー ID 用にイメージのファイルをコピーするため）、その間セッションにお知らせが表示されます。

### アップデートを戻す

新しいバージョンが起動したあとで不具合が見つかったら、1 つ前のバージョンに戻せます。サーバで `collie` ユーザーとして:

```bash
collie update --rollback          # 何をするかを表示
collie update --rollback --yes
```

Collie を止め、直前のアップデートで置き換えたバイナリを元に戻して起動します。戻したバージョンは自動アップデートでは入れ直しません（Admin → Updates からは入れられます）。戻せないものもあります:

- 新しいバージョンが書いたデータはそのまま残ります。古いバージョンは読めるものだけを使い、知らない設定は次に保存するときに消えます。
- 新しいバージョンがファイルやフォルダに加えた変更（新しい配置への移動など）は残ります。
- 古いバージョンのエージェント用イメージを作り直すことがあり、数分かかります。各コンテナはそのイメージで再起動します。
- `--restore-data` を付けると、`state.json` と `auth.json` もそのアップデートの前の状態に戻します。それ以降のもの（新しいセッション・プロジェクト・ユーザー・パスキー・設定）はすべて失われます。新しいバージョンがこれらを壊したときだけ使ってください。

## パスキーをなくしたら

- ほかのユーザー: Admin → Users → **Passkey recovery link**
- 自分（管理者）: サーバで `collie` ユーザーとして `collie link` を実行します。`--user NAME` を付ければ、ほかの人のリンクも発行できます。

## 別のアドレスに移す

パスキーは作ったときのアドレスでしか使えません。Tailscale から独自ドメインに移すときなどは:

1. かんたんインストールをもう一度実行して新しいアドレスを選びます（または、新しいオプションで手順 2）。
2. `collie` ユーザーで `collie reset-passkeys --yes` を実行します。全員のパスキーが消え、全員ログアウトされます。
3. 新しいアドレスを開き、初期設定用のトークン（`collie --print-token`）でログインして、すぐにパスキーを作ってください。作るまでは、トークンが唯一の鍵です。
4. ほかの人には、パスキーを追加するリンクを渡します: Admin → Users → **Passkey recovery link**。

`--serve` から `--funnel` に変える場合はアドレスが変わらないので、パスキーはそのまま使えます。

## ホスト実行のプロジェクト（任意）

管理者は、プロジェクトをコンテナではなくホスト上で動かす設定にできます（Project → Settings）。このときエージェントは `collie` ユーザーの CLI を使うので、`collie` ユーザーで CLI を入れておきます。ホスト実行のプロジェクトの Collie のターミナルはそのユーザーのシェルなので、そこで実行できます:

```bash
mise use -g node@lts npm:@openai/codex 'npm:@anthropic-ai/claude-code[allow_builds=true]'
codex login --device-auth
```

`allow_builds=true` は外さないでください。付けないと mise が Claude Code のインストールスクリプトを実行せず、`claude` が `native binary not installed` で起動しません。付けずに入れてしまった場合は、`~/.config/mise/config.toml` の該当行に `allow_builds = true` を足して `mise install -f npm:@anthropic-ai/claude-code` を実行します。

コンテナと同じく、そこでのエージェント・ターミナル・clone には、Collie から起動した人の Claude のアカウントと環境変数が渡ります。Account → **エージェントのアカウント**（または Project → Settings）で選んだアカウント、グローバルの環境変数、自分の環境変数、プロジェクトのシークレットです。エージェントのアカウントがなければ、Claude Code は `collie` ユーザー自身のログインを使います（`claude` を一度起動してログイン）。そこに `GH_TOKEN` があれば（なければその人の [GitHub の接続](#github)が）、`https://github.com` への git の認証にも使われます（`collie` ユーザーが credential helper を設定していれば、そちらが先です）。ほかのホストや SSH の URL は、`collie` ユーザーで git を設定してください。

Collie は `~/.bashrc` を読みません。そこで export したトークンは、ターミナルでは使えてもエージェントには渡りません。Collie の側に入れてください。サービスはインストール時の `PATH` を使います（mise の shims が先頭）。`PATH` を変えたら、もう一度インストールしてください（かんたんインストールか `mise run install`）。

## AWS EC2 で動かす

数人のチームで 1 台のインスタンスを使う場合:

- **イメージ**: Ubuntu 26.04 LTS。Ubuntu 24.04 の Podman は 4.9 で、Collie のコンテナには Podman 5 が必要です。
- **サイズ**: CPU よりメモリが効きます。同時に作業する人 1 人あたり 4〜6GB、それにシステム用の 2GB が目安です。3 人が同時に使うなら 16〜20GB ほどです。m7i.xlarge が 16GB、r7i.xlarge が 32GB で、どちらも vCPU は 4 つあり、それで足ります。
- **ディスク**: `/home/collie` を 100GB 以上の専用の gp3 ボリュームにします。プロジェクト、ワークツリー、エージェント用イメージ、コンテナはすべてここに入ります。Amazon Data Lifecycle Manager で定期的にスナップショットを取ってください（ボリュームのタグを対象に、毎日、2 週間ほど保持）。[バックアップ](operations.ja.md#バックアップ)も参照してください。インストールの前にマウントしておきます:

  ```bash
  sudo mkfs.ext4 -L collie /dev/nvme1n1          # 新しいボリューム（lsblk で確認）
  echo 'LABEL=collie /home/collie ext4 defaults,nofail 0 2' | sudo tee -a /etc/fstab
  sudo mkdir -p /home/collie && sudo mount /home/collie
  ```

  空のフォルダは `setup-host.sh` が `collie` ユーザーのものにします。
- **IAM ロールは付けない**か、インスタンスメタデータサービスを止めます（`aws ec2 modify-instance-metadata-options --instance-id … --http-endpoint disabled`）。エージェントはこのインスタンスでコードを実行します。Collie のファイアウォールで `collie` ユーザーは `169.254.169.254` に接続できませんが、ロールの認証情報があると、ホスト実行のプロジェクトや、あとから足したサービスなど、1 つの設定ミスでエージェントの手に渡ります。ロールが必要な Systems Manager を使うなら、そのロールにはほかの権限を付けないでください。
- **セキュリティグループのインバウンドは空**にします。Collie には Tailscale（かんたんインストールの Tailscale、または `--serve`）か [Cloudflare Tunnel と Access](cloudflare.ja.md) でつなぎます。どちらも外向きの接続しか使いません。22 番ポートを開ける代わりに、Tailscale SSH か Session Manager を使ってください。
- **Collie はループバックで待ち受け**: Tailscale やトンネルの場合、Collie は `127.0.0.1:7878` でだけ待ち受けます。`ss -ltn` で確認できます。すべてのアドレスで待ち受ける、プレーンな HTTP の選択肢は使わないでください。
- **タイムゾーン**: サーバのタイムゾーンを設定します（`sudo timedatectl set-timezone Asia/Tokyo`）。ログや、タイムゾーンを持たないものが自分の時刻になります。定期実行は、各ユーザーのブラウザのタイムゾーンを使います。
- **メモリの上限**: `setup-host.sh` が、`collie` ユーザーの使えるメモリをインスタンスのメモリから 2GB を引いた量に制限します（[1. ホストの準備](#1-ホストの準備初回のみsudo-で)）。`systemctl show user@$(id -u collie).service -p MemoryMax` で確認できます。インスタンスのサイズを変えたら、`setup-host.sh` をもう一度実行してください。
- **データベースと VPC エンドポイント**: ファイアウォールは、VPC も含めてプライベートアドレスへの接続を止めます。RDS のデータベースやインターフェイス型のエンドポイントにエージェントから接続させるには、アドレスごとに `--allow 10.0.12.34/32` を付けて `setup-host.sh` をもう一度実行します（IPv4 のみ）。DNS はそのまま使え、ゲートウェイ型のエンドポイント（S3・DynamoDB）は設定不要です。

## Mac で動かす

Mac では、Collie はあなた自身のユーザーの LaunchAgent として動き、エージェントは Mac の上で直接、あなたの `claude` / `codex` のログインのまま動きます。Mac ではまだ隔離コンテナが使えません。コンテナの外でエージェントを動かせるのは管理者だけなので、Mac の Collie はあなた専用です（招待した人はログインはできても、何も始められません）。

```bash
xcode-select --install               # git（入っていなければ）
curl https://mise.run | sh           # そのあと ~/.zshrc で mise を有効化
git clone <this repo> && cd collie
mise trust && mise install
mise run install --serve             # または --domain / --proxy / --funnel（上と同じ）
```

CLI のインストールとログインは [ホスト実行のプロジェクト](#ホスト実行のプロジェクト任意) と同じです。そのあと手順 3 のとおり最初の管理者になります。

- Collie は Mac にログインすると起動し、ログインしている間だけ動きます。置きっぱなしで使う Mac なら、自動ログインをオンにして、スリープしないようにしてください（システム設定 → エネルギー: 自動スリープを防ぐ）。
- プロジェクトはデスクトップ・書類・ダウンロードの外に置いてください。macOS は、フルディスクアクセスを与えない限り、バックグラウンドのプロセスからこれらのフォルダを読ませません。
- `--domain` の場合は、ルータの 80・443 番を Mac に転送します。macOS のファイアウォールがオンなら、聞かれたときに `collie` への接続を許可してください。
- ログ: `tail -f ~/Library/Logs/collie.log`。再起動: `launchctl kickstart -k gui/$(id -u)/io.github.tattsun.collie`
- Mac では Collie は自分で更新できません。上のとおりソースから更新してください。
- セキュリティ上どういうことになるかは[セキュリティ](security.ja.md#守られていないもの)を見てください。
