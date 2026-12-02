# Cloudflare Tunnel と Access の後ろで動かす

[English](cloudflare.md) | **日本語** · [← セットアップ](setup.ja.md)

サーバのポートをインターネットに 1 つも開けずに、Cloudflare Tunnel（cloudflared）で Collie を公開し、その手前に Cloudflare Access を置く構成の手順です。Access（メールのワンタイム PIN など）を通った人だけが Collie のページに届き、その内側で Collie がいつもどおりパスキーでのログインを求めます。Tailscale を使えない組織のサーバなどに向いています。

## 守られること

- Collie は、Access を通ってきたリクエストにしか応えません。Access がリクエストに付けるトークン（`Cf-Access-Jwt-Assertion`）を、チームの公開鍵・Access アプリケーションの AUD タグ・有効期限で毎回確かめます。Access の設定を誤ってホスト名が素通しになっていても、トークンのないリクエストは Collie が断ります。ページ・API・WebSocket・アップロード・プレビューのどれも同じです。
- 開いたままの接続（画面の更新、ターミナル、プレビューのホットリロード）も、トークンの有効期限が来たところで切れます。
- Access を通っただけでは、Collie にはログインできません。Collie に入るには、これまでどおりパスキー（最初の 1 つができるまでは初期設定用のトークン）が要ります。Access のメールアドレスと Collie のユーザーは結び付けていません。
- cloudflared は、root でも `collie` ユーザーでもない専用のユーザーで動きます。トンネルのトークンは root しか読めないファイルに置きます。cloudflared は、プライベートアドレス（VPC の IPv4 アドレスなど）とリンクローカルアドレス（メタデータサービスの 169.254.169.254 など）には届きません。グローバルな IPv6 アドレスを持つ VPC では、その IPv6 アドレスには届きます。

## 1. Cloudflare 側の準備

ドメインが Cloudflare で管理されている（ネームサーバが Cloudflare になっている）ことが前提です。Access は Cloudflare One（旧 Zero Trust）の機能で、Free プランでも 50 ユーザーまで使えます。ダッシュボードのメニュー名は変わることがあるので、見当たらないときは近い名前を探してください。

### チームドメイン

Cloudflare One を初めて開くとチーム名を決めます。`<チーム名>.cloudflareaccess.com` がチームドメインで、あとで Collie に渡します。Settings で確認できます。

### ログイン方法: メールのワンタイム PIN

Integrations → Identity providers → **Add new identity provider** → **One-time PIN** を追加します。PIN はポリシーで許可したアドレスにしか送られず、10 分で切れます。

### Access アプリケーション

トンネルの公開より先に作ります。こうしておけば、ホスト名が Access なしで公開される時間がありません（その間も、トークンのないリクエストは Collie が断ります）。

Access controls → Applications → **Create new application** → **Self-hosted**:

1. 名前は `Collie` など。**Public hostname** に Collie を開くアドレス（例: `collie.example.com`）を入れます。[プレビュー](#プレビュー)を使うなら、そのホスト名も同じアプリケーションに追加します。
2. **Access policies** でポリシーを作ります。Action は **Allow**、Include に **Emails**（1 人ずつ）か **Emails ending in**（例: `@example.co.jp`）を入れます。会社のドメイン全体を許可すると、そのドメインのメールを受け取れる人（共有アドレスやメーリングリストの宛先も含む）は誰でも Access を通れます。Collie のパスキーはその内側で別に必要ですが、Access は外側の鍵なので、使う人のアドレスだけに絞れるならそのほうが堅くなります。
3. ログイン方法は **One-time PIN** だけにします。**Apply instant authentication** をオンにすると、ログイン方法を選ぶ画面を飛ばせます。
4. **Session Duration** を決めます（下記）。
5. 作成したら、アプリケーションの **Edit** → **Additional settings** にある **Application Audience (AUD) Tag** を控えます。

**セッションの有効期間**: PIN を聞かれる間隔は、Settings の **Global session timeout**（既定 24 時間）で決まります。アプリケーションの **Session Duration**（既定 24 時間）は、Collie に届くトークンの有効期間です。どちらかが切れると、開いている Collie の画面は自動で読み込み直され、Access の確認を通り直します（グローバルのセッションが残っていれば PIN は聞かれません）。WebSocket もそこで切れて、つなぎ直します。スマホのホーム画面から使うなら、24 時間から 1 週間ほどが使いやすい範囲です。短くするほど、人を外したときにすぐ効きます。

### トンネル

Networks → Tunnels → **Create a tunnel** → **Cloudflared** を選び、名前（`collie` など）を付けます。

- インストール用のコマンドが表示されます。**このコマンドはサーバで実行しないでください**。cloudflared を root で常駐させるからです。必要なのは、コマンドの中の `eyJ` で始まる長い文字列（トンネルのトークン）だけです。Collie のインストーラが、専用ユーザーの cloudflared に渡します。
- トンネルのトークンを持っていれば、誰でもこのトンネルにつなげます。パスワードと同じように扱ってください。

トンネルの **Published application**（Public hostname）を追加します:

| | |
|---|---|
| Subdomain / Domain | Collie を開くアドレス（例: `collie` / `example.com`）。Path は空 |
| Service | `HTTP`、URL は `127.0.0.1:7878` |

**HTTP Host Header** などの追加設定は変えないでください。Collie は、ブラウザが開いたホスト名を見てプレビューの行き先を決めます。

## 2. サーバ（EC2）の準備

- AMI は Ubuntu 26.04（x86_64 か arm64）です。メモリは 2GB 以上（t3.small 以上。エージェントを何人かで動かすなら 4GB 以上）、ディスクは 30GB 以上にします。エージェント用イメージだけで約 5GB あります。
- セキュリティグループのインバウンドは、すべて閉じます。cloudflared は外向きの接続でトンネルを張ります。アウトバウンドは既定（すべて許可）のままにします。絞る場合も、443/TCP（パッケージ、GitHub、Claude・Codex）と、Cloudflare Tunnel の 7844/TCP・UDP は通してください。
- セットアップ中の SSH には、EC2 Instance Connect Endpoint を使う（インターネットからのインバウンドは不要）か、自分の IP からの 22 番を一時的に許可して、終わったら外します。
- インスタンスメタデータは **IMDSv2 必須**（Metadata version: V2 only）にし、ホップ数の上限は 1 にします。
- IAM ロールは付けません。Session Manager を使うなどで必要なら、そのためのポリシー（`AmazonSSMManagedInstanceCore` など）だけにします。エージェントと cloudflared はメタデータサービスに届きませんが、サーバ上で root や `ubuntu` として動くものは、ロールの認証情報を取り出せます。

## 3. インストール

サーバで、sudo できるユーザー（`ubuntu`）として:

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

**Cloudflare Tunnel** を選ぶと、次のことを聞かれます:

1. Collie を開くアドレス（例: `https://collie.example.com`）
2. チームドメイン（例: `myteam.cloudflareaccess.com`）
3. Access アプリケーションの AUD タグ
4. トンネルのトークン。貼り付けても画面には出ません。インストールコマンドをまるごと貼っても使えます。2 回目からは Enter で今のトークンを使い続けます。
5. プレビューのホスト名（例: `https://*.preview.example.com`）。Enter で、今はプレビューなしにします。

インストーラは Cloudflare のパッケージリポジトリから cloudflared を入れ、トンネルを `collie-tunnel` というサービスとして専用のユーザーで動かします。トークンは `/etc/cloudflared/collie-tunnel.token` に root だけが読める形で置きます。最後にログイン用のリンクを表示します。

- 状態の確認: `systemctl status collie-tunnel`、ログは `journalctl -u collie-tunnel -f`。Cloudflare のダッシュボードでも、トンネルが **Healthy** になります。
- 以前に Cloudflare の手順どおり `cloudflared service install` を実行していたら、root で動くそちらは `sudo cloudflared service uninstall` で外してください。
- 質問なしで入れる場合は、トークンを root だけが読めるファイルに置いて `--cloudflare https://collie.example.com --cf-access-team-domain myteam.cloudflareaccess.com --cf-access-aud <AUDタグ> --tunnel-token-file <ファイル> --yes` を渡します（`--help` も参照）。
- 手順を分けて行う場合は、[セットアップ](setup.ja.md)の 1 で `sudo ./deploy/setup-host.sh --cloudflared`（トークンを聞かれます）、2 で `mise run install --cloudflare https://collie.example.com --cf-access-team-domain myteam.cloudflareaccess.com --cf-access-aud <AUDタグ>` を実行します。

## 4. 最初の管理者になる

1. インストーラが表示したリンク（`https://collie.example.com/?token=…`）を開きます。まず Access の画面になるので、メールアドレスを入れ、届いた PIN を入れます。Access を通ると、トークン付きのまま Collie に戻ります。
2. **Create passkey** を押します。あなたが最初の管理者になり、以後のログインはパスキーだけになります。初期設定用のトークンは使えなくなります。
3. Account → **Agent accounts** で Claude Code / Codex をつなぎます。
4. ほかの人を招待するときは、先にその人のアドレスが Access のポリシーで許可されていることを確かめ、それから Admin → Users → **Invite** で招待リンクを渡します。Access を通れない人は、招待リンクのページにも届きません。

パスキーは、作ったときのアドレス（ここでは `https://collie.example.com`）でしか使えません。あとでアドレスを変えるときは、[別のアドレスに移す](setup.ja.md#別のアドレスに移す)を見てください。

「This Collie only answers requests that come through Cloudflare Access」と出たら、そのホスト名を Access アプリケーションが守っていないか、Collie に渡した AUD タグかチームドメインが違います。

## プレビュー

トンネルはポートを区別できないので、Collie のアドレスの別ポートで開く既定のプレビューは使えません。プロジェクトごとのホスト名を使います（[セットアップのプレビュー](setup.ja.md#プレビュー)）。インストーラで `https://*.preview.example.com` のように答えるか、`--preview-url` で渡します。

Cloudflare 側では、次の 3 つを設定します:

- **トンネル**: Published application をもう 1 つ追加し、Subdomain を `*.preview`、Service を `HTTP` の `127.0.0.1:7879` にします。ダッシュボードがワイルドカードの DNS レコードを作らなかったときは、DNS に CNAME `*.preview` → `<トンネルの ID>.cfargotunnel.com`（プロキシ有効）を自分で追加します。
- **証明書**: Cloudflare の無料の証明書（Universal SSL）が対象にするのは、ドメインの 1 段下（`*.example.com`）までです。`*.preview.example.com` のような 2 段下の名前には、そのドメインに Advanced Certificate Manager（有料）が必要です。かわりに、別のドメインを Cloudflare に追加して、その 1 段下（`*.example-preview.com`）を使う方法もあります。プレビューのページから Collie のドメインに Cookie を設定されることもなくなるので、こちらをおすすめします。
- **Access**: プレビューのホスト名（`*.preview.example.com`）を、Collie と同じ Access アプリケーションの Public hostname に追加します。別のアプリケーションにした場合は、Collie に両方の AUD タグをカンマ区切りで渡します（`--cf-access-aud <Collieの>,<プレビューの>`）。Collie はどちらのトークンも Collie とプレビューの両方で受け付けるので、2 つのアプリケーションのポリシーは同じにしてください。

プロジェクトのプレビューを初めて開くときは、Access の画面を一度経由します（Access にログイン中なら PIN は聞かれません）。

## Cloudflare を通すことで変わること

- **アップロードの上限**: Cloudflare は 1 回のリクエストを Free・Pro プランで 100MB まで（Business は 200MB、Enterprise は 500MB）しか受け付けません。Collie の **Files** タブは 1 ファイル 2GB までアップロードできますが、プランの上限を超えるものは失敗し、Collie はその理由を表示します。チャットに添付するファイル（25MB まで）と画像は上限の内側です。大きなファイルは git で渡すか、エージェントにダウンロードさせてください。
- **応答までの時間**: Cloudflare は、応答が 100 秒ほど始まらないリクエストを打ち切ります（エラー 524）。Collie 自身は時間のかかる処理（エージェント、イメージのビルド）の結果を WebSocket で送るので、これには当たりません。プレビューで、開発サーバの応答が始まるまでに 100 秒以上かかると 524 になります。
- **WebSocket**: どのプランでも使えます。Cloudflare は、しばらくデータが流れない WebSocket を閉じます（およそ 100 秒）。Collie は自分の WebSocket には定期的に、プレビューの WebSocket には 30 秒ほど静かになったら ping を送るので、静かなだけでは切れません。Cloudflare がサーバを入れ替えるときにも切れることがあり、そのとき Collie の画面は自分でつなぎ直します。プレビューのページは開発サーバ次第です（Vite はページを読み込み直します）。
- **キャッシュ**: Collie は、API の応答とプレビューの応答を共有キャッシュに残さないよう指定しています。これらのホスト名に「すべてキャッシュする」ようなキャッシュルールを追加しないでください。

## やめるとき

```bash
sudo systemctl disable --now collie-tunnel
sudo rm /etc/systemd/system/collie-tunnel.service /etc/cloudflared/collie-tunnel.token
```

あわせて、Cloudflare のダッシュボードでトンネルと Access アプリケーションを削除します。
