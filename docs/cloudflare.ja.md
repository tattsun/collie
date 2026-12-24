# Cloudflare Tunnel と Access の後ろで動かす

[English](cloudflare.md) | **日本語** · [← セットアップ](setup.ja.md)

サーバのポートを 1 つも開けずに、Cloudflare Tunnel（cloudflared）で Collie を公開し、その手前に Cloudflare Access を置く手順です。Access（メールで届くワンタイム PIN）を通った人だけが Collie に届き、その内側でもパスキーでのログインが必要です。Tailscale を使えない組織のサーバなどに向いています。この構成で Collie が何を守るかは[セキュリティ](security.ja.md#cloudflare-access-の後ろで)にあります。

![図: Cloudflare Tunnel と Access の後ろの Collie。スマホや PC で collie.example.com を開くと、1: Cloudflare Access がメールアドレスとワンタイム PIN を求めます。リクエストはそのあとトンネルを通って、サーバの cloudflared に届きます。cloudflared は専用のユーザーで動き、サーバから Cloudflare に接続するので、ポートは開けません。cloudflared は Collie の 7878 番ポートに、プレビューは 7879 番ポートに渡します。2: Collie は Access のトークンをリクエストごとに確かめます。3: パスキーでログインします。](manual/images/cloudflare-tunnel.ja.svg)

例では、Collie を `collie.example.com` で開き、エージェントの開発サーバのプレビューは 2 つ目のドメインの名前（`*.example-preview.com`）で開きます。

Cloudflare のダッシュボードのメニューは、ときどき変わります。ここに書いた名前は 2026 年末時点の英語表示のもので、† を付けたものは今のダッシュボードで確かめられていません。日本語表示では名前が違います。見当たらないときは、近い名前を探してください。

## 必要なもの

- Collie のアドレスに使う、Cloudflare で管理しているドメイン（`example.com`）。
- プレビューを使うなら、2 つ目のドメイン（`example-preview.com`）。こちらのほうがよい理由は[プレビュー](setup.ja.md#プレビュー)にあり、Cloudflare の無料の証明書でまかなえます。プレビューを使わないなら、以下で「プレビュー」と書いたところは飛ばしてください。
- Linux サーバ（[サーバに必要なもの](setup.ja.md#サーバに必要なもの)）。AWS EC2 なら、先に [AWS EC2 で動かす](setup.ja.md#aws-ec2-で動かす) で用意します。
- Collie を使う人のメールアドレス。Cloudflare One の Free プランで 50 ユーザーまで使えます。

## 1. プレビュー用のドメインを Cloudflare に追加する（プレビュー）

`example-preview.com` がすでに Cloudflare にある（Cloudflare で登録したなど）なら、飛ばしてください。

1. Cloudflare のダッシュボードで **Add a domain**† を選び、`example-preview.com` を入れて Free プランを選びます。
2. ネームサーバが 2 つ表示されます。`example-preview.com` を登録したレジストラで、ネームサーバをその 2 つに置き換えます。
3. Cloudflare でそのドメインが **Active** になるまで待ちます。数分から数時間かかり、なったときはメールが届きます。
4. 確認だけで、オンにするものはありません: そのドメインの **SSL/TLS** → **Edge Certificates**† に、`*.example-preview.com` を含む Universal の証明書があり、Active になっていること。ドメインが Active になってから、少し遅れて出てくることがあります。

Cloudflare の無料の証明書が対象にするのは、ドメインの 1 段下の名前だけです。Collie と同じドメインの下の名前（`*.preview.example.com`）にすると、Advanced Certificate Manager（有料）が必要になり、プレビューのページから Collie 向けの Cookie を設定できてしまいます。インストーラは、そうした名前を答えるとそう伝え、それでも使うかを確かめます。

## 2. チームドメインとメールでのログイン

1. **Cloudflare One**（旧 Zero Trust）を開きます。初めてのときはチーム名を聞かれます。チームドメインは `<チーム名>.cloudflareaccess.com`（例: `myteam.cloudflareaccess.com`）で、手順 5 のインストーラで使うので控えておきます。あとからは **Settings** で確認できます。
2. **Integrations** → **Identity providers**† で、**Add new identity provider** → **One-time PIN** を追加します。PIN はポリシーで許可したアドレスにしか送られず、10 分で切れます。

## 3. Access アプリケーション

トンネルより先に作ります。こうすれば、どちらの名前も Access なしで公開される時間がありません。

**Access controls** → **Applications** → **Create new application** → **Self-hosted**（または **Self-hosted and private**）:

1. 名前は `Collie` にします。
2. **Public hostname** に Collie のアドレスを入れます: サブドメイン `collie`、ドメイン `example.com`。プレビューを使うなら、**Add public hostname** でサブドメイン `*`、ドメイン `example-preview.com` も追加します。2 つの名前を 1 つのアプリケーションに入れておけば、Collie に渡す AUD タグは 1 つで済みます。
3. **Access policies** でポリシーを作ります。Action は **Allow**、Include は **Emails** に一人ひとりのアドレスを入れるか、**Emails ending in** に `@example.com` を入れます。会社のドメイン全体を許可すると、そのドメインのメールを受け取れる人（共有アドレスやメーリングリストの宛先も含む）は誰でも Access を通れるので、できれば一人ずつ入れてください。
4. ログイン方法は **One-time PIN** だけにし、**Apply instant authentication** をオンにします。
5. **Session Duration** は、まず 24 時間で十分です（[セッションの有効期間](#セッションの有効期間)）。
6. 保存します。それからアプリケーションの **Edit** → **Additional settings** を開き、**Application Audience (AUD) Tag** を、手順 5 のインストーラで使うので控えます。

## 4. トンネル

1. **Networks** → **Tunnels**†（**Networking** → **Tunnels** や **Networks** → **Connectors** → **Cloudflare Tunnels** と表示されることもあります）→ **Create a tunnel** → **Cloudflared**† を選び、名前を `collie` にします。
2. 次の画面に、cloudflared を入れて動かすコマンドが表示されます。**このコマンドはサーバで実行しないでください**。cloudflared を root で動かすことになります。控えるのはトンネルのトークン、つまりコマンドの中の `eyJ` で始まる長い部分だけです（コマンドをまるごとコピーしてもかまいません）。トークンがあれば誰でもこのトンネルにつなげるので、パスワードと同じように扱ってください。
3. トンネルの **Routes** タブで **Add route** → **Published application** を選び、Collie の分を追加します:

   | | |
   |---|---|
   | Subdomain / Domain | `collie` / `example.com`。Path は空 |
   | Service | `http://127.0.0.1:7878`（種類と URL を分けて聞かれる場合は、HTTP と `127.0.0.1:7878`） |

   **HTTP Host Header** などの追加設定は変えないでください。Collie は、ブラウザが開いたホスト名を見てプレビューの行き先を決めます。
4. プレビューを使うなら、Published application をもう 1 つ追加します: サブドメイン `*`、ドメイン `example-preview.com`、サービス `http://127.0.0.1:7879`。
5. プレビューを使うなら、DNS のレコードを確かめます。上の 3（Collie の Published application）で、`example.com` の **DNS** → **Records**† に CNAME レコード `collie` → `<トンネルの ID>.cfargotunnel.com` ができています。`example-preview.com` のレコードに `*` があるか見て、なければ（たいていありません）自分で追加します: 種類は **CNAME**、名前は `*`、ターゲットは同じ `<トンネルの ID>.cfargotunnel.com`、**Proxied** はオン。

## 5. インストーラを実行する

サーバで、sudo を使えるユーザー（EC2 なら `ubuntu`）として:

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

質問にはこう答えます:

| 質問 | 答え |
|---|---|
| How will you open Collie? | `5`（Cloudflare Tunnel） |
| The address your tunnel serves Collie at | `https://collie.example.com` |
| Your Zero Trust team domain | `myteam.cloudflareaccess.com`（手順 2） |
| The Access application's Application Audience (AUD) tag | 手順 3 で控えたタグ |
| Tunnel token | 手順 4 で控えたトークン。貼り付けても画面には出ません |
| Previews | `https://*.example-preview.com`。プレビューなしなら Enter |
| Add a 2 GB swap file (/swapfile)? | メモリが 1GB ほどのサーバでだけ聞かれます。Enter |
| Continue? | Enter |

インストーラは Cloudflare のパッケージリポジトリから cloudflared を入れ（apt か dnf の場合。ほかのシステムでは、先に cloudflared 2025.4 以降を自分で入れておきます）、トンネルを `collie-tunnel` というサービスとして専用のユーザーで動かします。トークンは、root だけが読める `/etc/cloudflared/collie-tunnel.token` に置きます。数分後、最後に `https://collie.example.com/?token=…` のようなリンクが表示されます。

## 6. ログインする

1. そのリンクをスマホか PC で開きます。まず Access がメールアドレスを聞き、届いた PIN を入れると Collie に戻ります。
2. **パスキーを作成** を押します。これであなたが最初の管理者です。
3. [インストールのあと](setup.ja.md#インストールのあと)に進みます。人を招待する前に、その人のアドレスが Access のポリシーで許可されているか確かめてください。Access を通れない人は、招待のページにも届きません。

## 7. 動いているか確かめる

- サーバで `systemctl status collie-tunnel` が active になっていて、ダッシュボードでトンネルが **Healthy** になっていること。
- `https://collie.example.com` で、Access のあとに Collie が開き、画面上部にファイアウォールについての警告が出ていないこと。
- エージェントが開発サーバを起動したら（[インストールのあと](setup.ja.md#インストールのあと)の手順 5）、`example-preview.com` の下の名前で開けること。プロジェクトごとに最初の 1 回は Access を通ります（Access にログイン中なら PIN は聞かれません）。

## うまくいかないとき

- **設定した直後、スマホや Mac で名前が引けない**: [新しい名前がまだ引けない](setup.ja.md#新しい名前がまだ引けない)を見てください。Cloudflare のゾーンでは、リゾルバが「その名前はない」という答えを最大 30 分覚えています。
- **「This Collie only answers requests that come through Cloudflare Access」と出る**: その名前を守る Access アプリケーションがない（手順 3）か、Collie に渡した AUD タグかチームドメインが違います。正しい値でインストーラをもう一度実行してください（[セットアップをやり直す](setup.ja.md#セットアップをやり直す)）。
- **Collie ではなく Cloudflare のエラーページ（1033）が出る**: トンネルがつながっていません。`journalctl -u collie-tunnel -n 50` を見てください。トークンが違っていたら、インストーラをもう一度実行して正しいものを貼ります。外向きの通信を絞っているなら、TCP・UDP の 7844 番を開けてください。
- **Collie は開くのに、プレビューが開かない**: 2 つ目の Published application（手順 4 の 4）、`*` のレコード（手順 4 の 5）、Access アプリケーションのプレビューの名前（手順 3 の 2）、証明書（手順 1 の 4）を確かめます。
- **`cloudflared.service` も動いている**（Cloudflare の手順どおりに入れた場合）: root で動くそちらは `sudo cloudflared service uninstall` で外してください。

## セッションの有効期間

PIN を聞かれる間隔は、**Settings** の **Global session timeout**†（既定 24 時間）で決まります。アプリケーションの **Session Duration**（既定 24 時間）は、Collie に届くトークンの有効期間です。どちらかが切れると、開いている Collie の画面は自動で読み込み直されて Access を通り直し（グローバルのセッションが残っていれば PIN は聞かれません）、WebSocket もつなぎ直します。スマホのホーム画面から使うなら、24 時間から 1 週間ほどが使いやすい範囲です。短くするほど、人を外したときにすぐ効きます。

## プレビュー

トンネルはポートを区別できないので、プレビューにはプロジェクトごとの名前が必要です。設定するのは、手順 1、手順 3 の 2、手順 4 の 4 と 5、それに手順 5 のインストーラの質問です。動いている Collie にあとから足すときは、これらの手順を済ませてから[インストーラをもう一度実行し](setup.ja.md#セットアップをやり直す)、ほかの質問は Enter で前回の答えのままにして、プレビューの質問に名前を答えます。

プレビューの名前を別の Access アプリケーションで守る場合は、Collie に両方の AUD タグをカンマ区切りで渡します（`<Collie の>,<プレビューの>`）。Collie はどちらのトークンも両方の名前で受け付けるので、2 つのアプリケーションのポリシーは同じにしてください。

## Cloudflare を通すことで変わること

- **アップロードの上限**: Cloudflare は 1 回のリクエストを Free・Pro プランで 100MB まで（Business は 200MB、Enterprise は 500MB）しか受け付けません。Collie の **ファイル** タブは 1 ファイル 2GB までアップロードできますが、プランの上限を超えるものは失敗し、Collie はその理由を表示します。チャットに添付するファイル（25MB まで）と画像は上限の内側です。大きなファイルは git で渡すか、エージェントにダウンロードさせてください。
- **応答までの時間**: Cloudflare は、応答が 100 秒ほど始まらないリクエストを打ち切ります（エラー 524）。Collie 自身は時間のかかる処理（エージェント、イメージのビルド）の結果を WebSocket で送るので、これには当たりません。プレビューで、開発サーバの応答が始まるまでに 100 秒以上かかると 524 になります。
- **WebSocket**: どのプランでも使えます。Cloudflare は、しばらくデータが流れない WebSocket を閉じます（およそ 100 秒）。Collie は自分の WebSocket には定期的に、プレビューの WebSocket には 30 秒ほど静かになったら ping を送るので、静かなだけでは切れません。Cloudflare がサーバを入れ替えるときにも切れることがあり、そのとき Collie の画面は自分でつなぎ直します。プレビューのページは開発サーバ次第です（Vite はページを読み込み直します）。
- **キャッシュ**: Collie は、API の応答とプレビューの応答を共有キャッシュに残さないよう指定しています。これらの名前に「すべてキャッシュする」ようなキャッシュルールを追加しないでください。

## 質問なしで、または手作業で入れる

- 質問なしで入れる（cloud-init からなど）ときは、トークンを root だけが読めるファイルに置き、`--cloudflare https://collie.example.com --cf-access-team-domain myteam.cloudflareaccess.com --cf-access-aud <AUD タグ> --tunnel-token-file <ファイル> --yes`（と `--preview-url 'https://*.example-preview.com'`）を付けます。`--help` も見てください（[かんたんインストール](setup.ja.md#かんたんインストール)）。
- [手作業で入れる](setup.ja.md#手作業で入れる)ときは、`sudo ./deploy/setup-host.sh --cloudflared` がトークンを聞き、`mise run install --cloudflare https://collie.example.com --cf-access-team-domain myteam.cloudflareaccess.com --cf-access-aud <AUD タグ>` で Collie を入れます。

## やめるとき

```bash
sudo systemctl disable --now collie-tunnel
sudo rm /etc/systemd/system/collie-tunnel.service /etc/cloudflared/collie-tunnel.token
sudo systemctl daemon-reload
```

あわせて、Cloudflare のダッシュボードでトンネルと Access アプリケーションを削除します。
