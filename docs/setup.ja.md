# セットアップ

[English](setup.md) | **日本語** · [← README](../README.ja.md)

Collie を Linux サーバ（または Windows の WSL、Mac）に入れる手順と、そのあとのアップデート・移転・アンインストールをまとめたページです。下の表から方法を 1 つ選び、そのガイドを上から順に進めてください。

## 方法を選ぶ

| 方法 | Collie を開くアドレス | 必要なもの | ガイド |
|---|---|---|---|
| **Tailscale** | `https://<マシン名>.<tailnet>.ts.net`（tailnet の端末から。Funnel ならどこからでも） | サーバと各端末の Tailscale | [Tailscale](#tailscale) |
| **独自ドメイン** | `https://collie.example.com`（どこからでも） | ドメインと、インターネットに開けたサーバの 80・443 番ポート | [独自ドメイン](#独自ドメイン) |
| **Cloudflare Tunnel** | `https://collie.example.com`（どこからでも。手前に Cloudflare Access） | Cloudflare で管理しているドメイン。ポートは開けません | [Cloudflare Tunnel と Access の後ろで動かす](cloudflare.ja.md) |
| **手持ちのリバースプロキシ** | Caddy や nginx で公開しているアドレス | 同じサーバで HTTPS を配信しているプロキシ | [リバースプロキシの後ろで](#リバースプロキシの後ろで) |
| **試すだけ** | `http://<サーバ>:7878`（信頼できるネットワークの中から） | なし | [試すだけ](#試すだけ) |

![図: サーバの Collie に届く 5 つの方法。Tailscale: tailnet の端末（Funnel ならどこからでも）から、サーバの Tailscale を通して HTTPS で届きます。ポートは開けません。独自ドメイン: どこからでも、80・443 番ポートで Collie 自身に HTTPS で届きます。Cloudflare Tunnel: Cloudflare Access を通った人が、サーバの cloudflared を通して届きます。ポートは開けません。リバースプロキシ: サーバのプロキシが自分のポートで HTTPS を配信し、Collie に渡します。試すだけ: 信頼できるネットワークの端末から、7878 番ポートに HTTP のまま届きます。パスキーは作ったアドレスでしか使えないので、最初のパスキーを作る前に決めてください。](manual/images/setup-access.ja.svg)

- AWS EC2 では、先にインスタンスを用意します: [AWS EC2 で動かす](#aws-ec2-で動かす)
- ソースや自分でビルドしたものから入れる: [手作業で入れる](#手作業で入れる)
- Windows で動かす: [Windows（WSL）で動かす](#windowswslで動かす)。自分だけで使うなら [Windows のデスクトップアプリ](desktop.ja.md#windows-に入れる) もあります
- Mac で動かす: [Mac で動かす](#mac-で動かす)。自分だけで使うなら [Mac のデスクトップアプリ](desktop.ja.md#mac-に入れる) もあります

方法は最初のパスキーを作る前に決めてください。パスキーは作ったときのアドレスでしか使えないので、あとでアドレスを変えると全員がパスキーを作り直すことになります（[別のアドレスに移す](#別のアドレスに移す)）。パスキー・通知・ホーム画面のアプリには HTTPS が必要です。HTTP は、試すためか、同じマシンから `http://localhost` で使うためのものです（`localhost` ではパスキーも使えます）。

### サーバに必要なもの

- systemd で動く Linux（x86-64 か arm64）。パッケージは apt・dnf・zypper・pacman で入れるので、Debian 13 以降、Ubuntu 26.04 以降、Fedora、RHEL 9/10 とその互換ディストリビューション（AlmaLinux・Rocky）、openSUSE、Arch で使えます。それ以外では、自分で入れるものの一覧が表示されます。Podman は 5 以降が必要です（Ubuntu 24.04 は 4.9）。
- 2GB 以上のメモリ。1GB ほどでスワップのないサーバでは、インストーラが 2GB のスワップファイルを足すか聞きます。
- `/home` に 10GB 以上の空き。エージェント用イメージだけで 5GB ほど使います。
- sudo を使えるユーザー。

## Tailscale

1. Collie を使うスマホと PC に Tailscale を入れてログインします。サーバも、あとで同じ Tailscale アカウントでログインします。
2. サーバの Tailscale のマシン名が Collie のアドレスの一部になります（`https://<マシン名>.<tailnet>.ts.net`）。最初はサーバのホスト名です。`collie` など別の名前にしたいときは、次の手順の前に `sudo hostnamectl set-hostname collie` を実行してください。サーバがすでに tailnet に入っているなら、Tailscale の管理画面でマシン名を変えます。
3. サーバで次を実行します:

   ```bash
   sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
   ```

4. 「How will you open Collie?」には `1`（Tailscale）と答えます。Tailscale のない端末も含めてどこからでも同じアドレスで開きたいなら、`2`（Tailscale Funnel）にします。
5. サーバに Tailscale が入っていなければ、「Install it with Tailscale's script (tailscale.com/install.sh)?」で Enter を押します。内容の一覧が出たら「Continue?」で Enter を押します。サーバがまだ Tailscale にログインしていなければ、このあとリンクが表示されるので、開いてログインします。
6. インストールには数分かかり、そのほとんどはエージェント用イメージの準備です。tailnet で HTTPS（Funnel なら Funnel）を有効にするリンクが表示されたら、開いて許可してください。最後に `https://collie.tail1234.ts.net/?token=…` のようなリンクが表示されます。
7. Tailscale をつないだスマホか PC でそのリンクを開き、**パスキーを作成** を押します。これであなたが最初の管理者です。
8. [インストールのあと](#インストールのあと)に進みます。
9. 動いているか確かめます:
   - Collie の画面上部に、ファイアウォールについての警告が出ていないこと。
   - エージェントが開発サーバを起動したら（インストールのあとの手順 5）、`https://<マシン名>.<tailnet>.ts.net:8443` で開けること（8443〜8446 番。Funnel では 8443 番と 10000 番）。プレビューのための設定は要りません。

うまくいかないとき:

- **ページが開かない**: その端末で Tailscale がオンになり、つながっている必要があります。サーバで `sudo tailscale serve status` を実行すると、Collie が表示されるはずです。
- **Funnel をやめてインターネットから外したい**: インストーラをもう一度実行して `1` を選び、`tailscale funnel status` に出てこなくなったことを確かめます。アドレスは変わらないので、パスキーはそのまま使えます。

## 独自ドメイン

例では、Collie を `collie.example.com` で開き、プレビューには 2 つ目のドメイン `example-preview.com` を使います。

1. DNS の設定画面で、`collie.example.com` をサーバのグローバルアドレスに向けます（A レコード。サーバに IPv6 があれば AAAA レコードも）。
2. クラウドのファイアウォールやセキュリティグループ（またはルータ）で、TCP の 80 番と 443 番をインターネットに開けます。7878〜7882 番は開けないでください。サーバ自身の ufw や firewalld は、インストーラが開けます。
3. エージェントの開発サーバのプレビューをどこで開くかを決めます（違いは[プレビュー](#プレビュー)にあります）:
   - **Collie のアドレスの別ポート**（`https://collie.example.com:8443`〜`:8446`）: 手順 2 で TCP の 8443〜8446 番も開けます。
   - **別ドメインのプロジェクトごとの名前**（こちらがおすすめ）: `*.example-preview.com` をサーバに向けます（ワイルドカードの A レコード。IPv6 なら AAAA も）。8443〜8446 番は閉じたままでかまいません。
   - **いまは使わない**: 何もしません。あとでポートを開ければ、別ポートのプレビューがそのまま使えます。
4. サーバでインストーラを実行します:

   ```bash
   sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
   ```

5. 「How will you open Collie?」には `3`、「Domain name」には `collie.example.com` と答えます。その名前がどのアドレスを指しているかが表示されるので、サーバのグローバルアドレスになっているか確かめます。まだ名前が引けないと表示されたら、Collie を開く前（手順 7 の前）に DNS を直してください。
   「Previews」では、別ポートなら Enter を押し、プロジェクトごとの名前なら `https://*.example-preview.com` と答えます。
6. 内容の一覧が出たら「Continue?」で Enter を押します。数分かかり（ほとんどはエージェント用イメージの準備）、最後に `https://collie.example.com/?token=…` のようなリンクが表示されます。
7. そのリンクを開き、**パスキーを作成** を押します。最初に開いたときに Let's Encrypt から証明書を取るので、数秒かかります。Let's Encrypt は何度か失敗するとしばらく発行してくれないので、開く前に手順 1 と 2 を見直してください。
8. [インストールのあと](#インストールのあと)に進みます。
9. 動いているか確かめます:
   - ブラウザで安全な接続になっていて、Collie の画面上部にファイアウォールについての警告が出ていないこと。
   - エージェントが開発サーバを起動したら（インストールのあとの手順 5）、`https://collie.example.com:8443` か、`example-preview.com` の下の名前で開けること。新しい名前は、最初に開いたときに証明書を取るので数秒かかります。

うまくいかないとき:

- **証明書のエラーが出る、ページが開かない**: 名前がこのサーバを指しているか、途中のすべてのファイアウォールで 80 番と 443 番が開いているかを確かめます。何度か失敗すると Let's Encrypt は 1 時間ほど発行を断るので、原因を直してから少し待ち、もう一度開いてください。
- **ほかの場所では引けるのに、手元のスマホや PC で名前が引けない**: [新しい名前がまだ引けない](#新しい名前がまだ引けない)を見てください。
- **プロジェクトが増えたら、プロジェクトごとの名前のプレビューが開かなくなった**: Let's Encrypt が新しい名前に発行するのは、ドメインごとに週 50 件までです。

## リバースプロキシの後ろで

同じサーバで HTTPS を配信しているプロキシの後ろに置きます。例では、Collie を `collie.example.com` で開きます。

1. プロキシで `https://collie.example.com` を `http://127.0.0.1:7878` に転送します。WebSocket も通し、クライアントのアドレスを `X-Forwarded-For` に残してください（Collie はログインの試行回数をアドレスごとに制限します）。Caddy ならこれだけです:

   ```
   collie.example.com {
   	reverse_proxy 127.0.0.1:7878
   }
   ```

   nginx なら、`collie.example.com` 用の証明書を設定した `server` ブロックの中に:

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

2. エージェントの開発サーバのプレビューをどこで開くかを決め（違いは[プレビュー](#プレビュー)にあります）、同じようにプロキシで公開します:
   - **Collie のアドレスの別ポート**: `https://collie.example.com:8443`〜`:8446` を、順に `http://127.0.0.1:7879`〜`:7882` に転送し、ファイアウォールでそのポートを開けます。Caddy なら:

     ```
     collie.example.com:8443 {
     	reverse_proxy 127.0.0.1:7879
     }
     collie.example.com:8444 {
     	reverse_proxy 127.0.0.1:7880
     }
     collie.example.com:8445 {
     	reverse_proxy 127.0.0.1:7881
     }
     collie.example.com:8446 {
     	reverse_proxy 127.0.0.1:7882
     }
     ```

   - **別ドメインのプロジェクトごとの名前**（こちらがおすすめ）: `*.example-preview.com` をサーバに向け、その名前をワイルドカード証明書付きで `http://127.0.0.1:7879`（このポート 1 つだけ）に転送します。Caddy は、使っている DNS プロバイダのプラグインでワイルドカード証明書を取れます。
   - **いまは使わない**: 何もしません。
3. サーバでインストーラを実行します:

   ```bash
   sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
   ```

4. 「How will you open Collie?」には `4`、プロキシで公開しているアドレスには `https://collie.example.com` と答えます。「Previews」には、別ポートなら `:8443`、プロジェクトごとの名前なら `https://*.example-preview.com` と答え、使わないなら Enter を押します。
5. 内容の一覧が出たら「Continue?」で Enter を押します。数分かかり、最後に `https://collie.example.com/?token=…` のようなリンクが表示されます。
6. そのリンクを開き、**パスキーを作成** を押します。これであなたが最初の管理者です。
7. [インストールのあと](#インストールのあと)に進みます。
8. 動いているか確かめます:
   - Collie の画面上部にファイアウォールについての警告が出ていないこと。サーバで `ss -ltn` を実行し、Collie が `127.0.0.1` でだけ待ち受けていること。
   - エージェントが開発サーバを起動したら（インストールのあとの手順 5）、`https://collie.example.com:8443` か、`example-preview.com` の下の名前で開けること。

うまくいかないとき:

- **Collie の接続が切れては、つなぎ直す**: プロキシが WebSocket を通していません（nginx なら `Upgrade` と `Connection` のヘッダ）。
- **全員まとめてログインの試行回数の上限に引っかかる**: プロキシが `X-Forwarded-For` を送っていないので、全員が 1 つの上限を共有しています。

## 試すだけ

信頼できるネットワークの中で、HTTP で動かします。インストーラが表示するリンクがそのままログインの手段になるので、人に見せないでください。

ブラウザが HTTP でパスキーを使わせるのは `localhost` だけです。サーバ自身（WSL なら Windows）で `http://localhost:7878` として開いたときは、上部のバナーの **パスキーを作成** を押してください。それ以降はリンクが使えなくなり、そのアドレスでパスキーでしかログインできなくなります。ブラウザは Collie の Cookie を `localhost` のどのサーバにも送るので、Collie には専用のブラウザのプロファイルを使ってください（[セキュリティ](security.ja.md#守られていないもの)）。

1. サーバでインストーラを実行し、「How will you open Collie?」に `6` と答えます:

   ```bash
   sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
   ```

2. ufw や firewalld がオンだと表示されたら、表示されたコマンド（`sudo ufw allow 7878:7882/tcp` など）を実行します。
3. 表示されたリンク（`http://<サーバのアドレス>:7878/?token=…`）を、同じネットワークの端末で開きます。
4. [インストールのあと](#インストールのあと)の手順 1 と 5 に進みます。プレビューは `http://<サーバのアドレス>:7879`〜`:7882` で開きます。

このとき Collie はサーバのすべてのアドレスで待ち受けるので、インターネットに面したサーバでは使わないでください。あとで HTTPS にするときは、インストーラをもう一度実行してほかの方法を選びます。

## AWS EC2 で動かす

数人のチームで使うインスタンスを用意します。そのあと、受信ポートを開けずに済む [Tailscale](#tailscale) か [Cloudflare Tunnel と Access の後ろで動かす](cloudflare.ja.md) に進みます。

1. インスタンスを起動します:
   - **イメージ**: Ubuntu Server 26.04 LTS（x86-64 か arm64）。
   - **サイズ**: CPU よりメモリが効きます。同時に作業する人 1 人あたり 4〜6GB、それにシステム用の 2GB が目安です。3 人が同時に使うなら 16〜20GB ほどで、m7i.xlarge が 16GB、r7i.xlarge が 32GB です。
   - **セキュリティグループ**: インバウンドのルールはなし。アウトバウンドは既定のままにします。絞る場合も TCP の 443 番は開け、Cloudflare Tunnel を使うなら TCP・UDP の 7844 番も開けます。セットアップ中の SSH には EC2 Instance Connect Endpoint を使うか、自分のアドレスからの 22 番を一時的に許可して、終わったらそのルールを消します。
   - **ストレージ**: `/home/collie` 用に、100GB 以上の gp3 ボリュームをもう 1 つ追加します。プロジェクト、worktree、エージェント用イメージ、コンテナはすべてここに入ります。
   - **IAM インスタンスプロファイル**: なし。Session Manager などのために必要なら、そのロールには `AmazonSSMManagedInstanceCore` だけを付けます。ロールなしなら、インスタンスメタデータサービスを止めてもかまいません（`aws ec2 modify-instance-metadata-options --instance-id … --http-endpoint disabled`）。理由は[セキュリティ](security.ja.md#ファイアウォールの確認)にあります。
2. `ubuntu` ユーザーでインスタンスに接続し、インストールの前に 2 つ目のボリュームを `/home/collie` にマウントします:

   ```bash
   lsblk                                          # 新しい空のディスク（例: nvme1n1）
   sudo mkfs.ext4 -L collie /dev/nvme1n1
   echo 'LABEL=collie /home/collie ext4 defaults,nofail 0 2' | sudo tee -a /etc/fstab
   sudo mkdir -p /home/collie && sudo mount /home/collie
   ```

   空のフォルダは、インストーラが `collie` ユーザーのものにします。
3. ログが自分の時刻になるよう、サーバのタイムゾーンを設定します: `sudo timedatectl set-timezone Asia/Tokyo`。定期実行は、各ユーザーのブラウザのタイムゾーンを使います。
4. Amazon Data Lifecycle Manager で、ボリュームのスナップショットを定期的に取るようにします（[バックアップ](operations.ja.md#バックアップ)）。
5. [Tailscale](#tailscale) か [Cloudflare Tunnel と Access の後ろで動かす](cloudflare.ja.md) に進みます。すべてのアドレスで待ち受ける「試すだけ」は、ここでは選ばないでください。
6. 動いているか確かめます: `ss -ltn` で Collie が `127.0.0.1` でだけ待ち受けていること、`systemctl show user@$(id -u collie).service -p MemoryMax` でメモリの上限（インスタンスのメモリから 2GB を引いた量）が出ること。

あとで必要になること:

- **インスタンスのサイズを変えたら**、メモリの上限が追いつくように、`--setup-host` を付けて[セットアップをやり直し](#セットアップをやり直す)ます。
- **RDS のデータベースやインターフェイス型の VPC エンドポイント**: ファイアウォールは、VPC のプライベートアドレスへの接続も止めます。前に許可したものも含め、アドレスごとに `--allow 10.0.12.34/32` を付けてセットアップをやり直します（IPv4 のみ）。DNS はそのまま使え、ゲートウェイ型のエンドポイント（S3・DynamoDB）は設定不要です。
- **Route 53 のプライベートゾーン**: VPC のリゾルバがその名前にも答えるので、エージェントからも引けます。見せたくなければ、`--dns 1.1.1.1`（など公開リゾルバ）を付けてセットアップをやり直します。

## 手作業で入れる

このリポジトリを clone して入れます。自分でビルドしたものを動かしたいときや、手順を 1 つずつ確かめたいとき向けです。先に、選んだ方法のガイドにある準備を済ませておいてください（独自ドメインなら DNS とポート、リバースプロキシならその設定、Cloudflare なら [Cloudflare Tunnel と Access の後ろで動かす](cloudflare.ja.md) の手順 1〜4、Tailscale ならサーバへのインストールとログイン（`sudo tailscale up`））。

1. sudo を使えるユーザーでソースを取ってきて、サーバを準備します:

   ```bash
   git clone https://github.com/tattsun/collie.git && cd collie
   sudo ./deploy/setup-host.sh            # 独自ドメインなら --public、Cloudflare Tunnel なら --cloudflared を付ける
   ```

   Podman を入れ、Collie と全エージェントを動かす `collie` ユーザーと、そのファイアウォール、メモリの上限を用意します。`--cloudflared` を付けると、トンネルのトークンを聞かれます。`--allow` などのオプションは[セットアップをやり直す](#セットアップをやり直す)と `--help` にあります。
2. `collie` ユーザーのシェルを開き、mise を入れて Collie をビルドします:

   ```bash
   sudo machinectl shell collie@
   curl https://mise.run | sh
   echo 'eval "$(~/.local/bin/mise activate bash)"' >> ~/.bashrc && exec bash -l
   git clone https://github.com/tattsun/collie.git && cd collie
   mise trust && mise install
   ```

3. 選んだ方法のオプションを付けて、Collie をサービスとして入れます:

   ```bash
   mise run install --domain collie.example.com
   ```

   | 方法 | オプション |
   |---|---|
   | 独自ドメイン | `--domain collie.example.com` |
   | 手持ちのリバースプロキシ | `--proxy https://collie.example.com` |
   | Tailscale | `--serve`（Funnel なら `--funnel`） |
   | Cloudflare Tunnel | `--cloudflare https://collie.example.com --cf-access-team-domain myteam.cloudflareaccess.com --cf-access-aud <AUD タグ>` |

   `--preview-url` は、選んだ方法のガイドのとおりに付けます。Collie とエージェント用イメージをビルドし（数分かかります）、サービスを起動します。
4. 表示されたリンクを開き、**パスキーを作成** を押します。そのあと[インストールのあと](#インストールのあと)に進み、選んだ方法のガイドのとおりに動作を確かめます。

ログ: `journalctl --user -u collie -f`

## Windows（WSL）で動かす

Collie は専用の WSL 2 のディストリビューションの中で、Linux サーバと同じようにコンテナとファイアウォールつきで動きます。ただし WSL は Windows と連携するように作られていて、新しいディストリビューションからは Windows のドライブが `/mnt/c` に見え、Windows のプログラムも起動できます。起動したプログラムは、あなたの Windows ユーザーとして動きます。このガイドでは、インストールの前にこの 2 つをオフにして、Collie からもエージェントからも Windows に届かないようにします。ディストリビューションのディスクは Windows のドライブに置かれ、Collie が使うにつれて大きくなります。そこに 10GB 以上の空きを用意してください。

1. PowerShell で WSL を更新し、入れられるディストリビューションを一覧します:

   ```powershell
   wsl --update
   wsl --list --online
   ```

2. Ubuntu 26.04 以降か Fedora（Collie には Podman 5 が必要です）を、Collie 専用のディストリビューションとして入れます。名前は一覧に出たものを使います:

   ```powershell
   wsl --install Ubuntu-26.04 --name Collie
   ```

   ユーザー名とパスワードを聞かれます。これはセットアップに使う、sudo のできるあなたのユーザーです。普段使っているディストリビューションには Collie を入れないでください。次の設定で Windows から切り離すためです。
3. 新しいディストリビューションで `/etc/wsl.conf` を編集します（`sudo nano /etc/wsl.conf`）。`[user]` など、すでにある行は残したまま、次の行があるようにします:

   ```ini
   [boot]
   systemd=true

   [automount]
   enabled=false
   mountFsTab=false

   [interop]
   enabled=false
   appendWindowsPath=false
   ```

   `[automount]` で Windows のドライブが見えなくなります。`[interop]` で、ディストリビューションから Windows のプログラムを起動できなくなります。ドライブを外すだけでは足りません。プログラムは、自分で書き出した Windows のプログラムを起動できるからです。

   [Tailscale](#tailscale) では、マシン名はディストリビューションのホスト名から決まります。WSL は起動のたびにホスト名を設定し直すので、`hostnamectl` で変えても残りません。`collie` などの名前にするなら、ここに書きます:

   ```ini
   [network]
   hostname=collie
   ```

4. PowerShell で、WSL 全体の設定を `notepad $env:USERPROFILE\.wslconfig` で開き、次の行を足します（同じ名前のセクションがすでにあれば、その中に）:

   ```ini
   [wsl2]
   memory=8GB

   [general]
   instanceIdleTimeout=-1
   ```

   - `instanceIdleTimeout=-1`: これがないと、WSL は最後のウィンドウが閉じてから 15 秒でディストリビューションを止め、Collie も止まります。
   - `memory`: WSL は既定で Windows のメモリの半分を使います。サーバと同じく、同時に作業する人 1 人あたり 4〜6GB に 2GB を足した量を目安にしてください。Collie は自身とコンテナを、これより 2GB 少ない量に抑えます。
   - `networkingMode` は既定（NAT）のままにしてください。ほかのモードでは Collie のファイアウォールを確かめていません。
   - このファイルはすべてのディストリビューションに効きます。Linux の GUI アプリを使わないなら、`[wsl2]` に `guiApplications=false` を足すと WSLg もオフになります。WSLg は Windows とクリップボードを共有します。
5. 両方のファイルを反映させるために WSL を再起動し、ディストリビューションを開き直します。`wsl --shutdown` は、動いているディストリビューションをすべて止めます。

   ```powershell
   wsl --shutdown
   wsl -d Collie
   ```

6. Windows に届かないことを確かめます:
   1. ディストリビューションで `ls /mnt` を実行し、`c` が出ないことを確かめます。
   2. PowerShell で、Windows のプログラムをディストリビューションにコピーします:

      ```powershell
      copy C:\Windows\System32\whoami.exe \\wsl.localhost\Collie\tmp\
      ```

   3. ディストリビューションで、それを実行してみます。失敗するはずです（「cannot execute binary file」など）。あなたの Windows のユーザー名が表示されたら、Windows のプログラムを起動できてしまっています:

      ```bash
      sudo chmod +x /tmp/whoami.exe && /tmp/whoami.exe
      ```

   ほかのディストリビューションが動いているときにも、上の 3 をいつかもう一度確かめてください。どのディストリビューションも 1 つのカーネルを共有しているためです。
7. 選んだ方法のガイドに沿って、ディストリビューションに Collie を入れます:
   - **この PC からだけ使う**: [試すだけ](#試すだけ)。WSL はディストリビューションのポートを Windows の `localhost` に渡し、ネットワークには出しません。インストーラが表示するリンクにはディストリビューション自身のアドレスが入っていて、WSL を再起動すると変わります。そこを `localhost` に置き換えて開いてください: `http://localhost:7878/?token=…`。開いたら、上部のバナーの **パスキーを作成** を押します。`localhost` なら HTTP でもパスキーを使えます。リンクは使えなくなり、それ以降は Windows Hello などのパスキーでログインします。そのガイドのとおり、Collie には専用のブラウザのプロファイルを使ってください。プレビューは `http://localhost:7879`〜`:7882` で開きます。
   - **スマホからも使う**: [Tailscale](#tailscale)。Tailscale はディストリビューションの中に入れます（インストーラが入れるか聞きます）。ガイドの `hostnamectl` の手順は飛ばしてください。名前は `/etc/wsl.conf` で決まります。
8. Windows にサインインしたときに Collie を起動するには、Win+R で `shell:startup` を開き、そこに `wsl.exe -d Collie --exec /bin/true` へのショートカットを作ります。WSL は、何かに求められたときにしかディストリビューションを起動しません。一度起動すれば、`.wslconfig` の `instanceIdleTimeout` の設定で動き続けます。

知っておくこと:

- Collie が動くのは、Windows にサインインしていて、Windows が起きている間だけです。置きっぱなしで使う PC なら、Windows の電源の設定でスリープをオフにしてください。
- Collie もエージェントも、Windows のファイルを読んだり、Windows のプログラムを起動したりできません。エージェントは Windows 自身にも LAN にも届きません。Collie のファイアウォールは、Windows がいる WSL のネットワークをほかの LAN と同じように扱うためです。Collie 自身が Windows に届くのは、LAN のほかのマシンと同じく、そのネットワーク越しだけです。Windows からは、ディストリビューションの中をすべて読めます（`\\wsl.localhost\Collie`）。
- `/etc/wsl.conf` はディストリビューションの中にあるので、そこで root になれれば、これらの設定を（次の起動から）元に戻せます。Collie は sudo のない `collie` ユーザーで動き、エージェントはコンテナの中で動きます。この状態を保ってください。
- WSL のディストリビューションは、どれも 1 つの VM の 1 つのカーネルで動くので、別々の VM ほどは分かれていません。ほかのディストリビューションに鍵などの秘密があるなら、専用の VM（Hyper-V、VirtualBox）のほうが Collie をそれらから遠ざけられます。その VM には、Linux サーバと同じ手順で入れます。
- [サーバでのコマンド](#サーバでのコマンド)は、先に `wsl -d Collie` でディストリビューションを開いてから実行します。アップデートは Linux と同じです。`wsl --unregister Collie` で、Collie とそのデータごとディストリビューションを削除できます。

## Mac で動かす

Mac では、Collie はあなた自身のユーザーの LaunchAgent として動き、エージェントは Mac の上で直接、あなたの `claude` / `codex` のログインのまま動きます。コンテナもファイアウォールもありません（[セキュリティ](security.ja.md#守られていないもの)）。そのためパドックも使えません。コンテナの外でエージェントを動かせるのは管理者だけなので、Mac の Collie はあなた専用です。招待した人はログインはできても、何も始められません。

1. 必要なツールを入れます（入っているものは飛ばしてください）:

   ```bash
   xcode-select --install
   curl https://mise.run | sh
   echo 'eval "$(~/.local/bin/mise activate zsh)"' >> ~/.zshrc && exec zsh -l
   ```

2. Claude Code と Codex を入れてログインします（入っているものは飛ばしてください）:

   ```bash
   mise use -g node@lts npm:@openai/codex 'npm:@anthropic-ai/claude-code[allow_builds=true]'
   claude          # ログインしたら /exit
   codex login
   ```

   Antigravity と OpenCode を使うときは、Google と OpenCode の案内に従って `agy` と `opencode` を入れ、`agy acp --login` と `opencode auth login` でサインインします（OpenCode の npm のパッケージは `@opencode/cli` です。以前の `opencode-ai` はバージョン 1 のままなので、先にアンインストールしてください）。

3. ソースを取ってきて、選んだ方法のオプションを付けて Collie を入れます:

   ```bash
   git clone https://github.com/tattsun/collie.git && cd collie
   mise trust && mise install
   mise run install --serve
   ```

   `--serve` と `--funnel` には、Mac の Tailscale アプリ（ログイン済み）が必要です。`--domain` なら、ルータの 80・443 番を Mac に転送し、名前をルータのグローバルアドレスに向けます。`--proxy` は Linux と同じです。
4. 表示されたリンクを開き、**パスキーを作成** を押します。そのあと[インストールのあと](#インストールのあと)に進みます。
5. 動いているか確かめます: `tail -f ~/Library/Logs/collie.log` にエラーが出ていないこと。macOS のファイアウォールがオンなら、聞かれたときに `collie` への接続を許可してください。

知っておくこと:

- Collie は Mac にログインすると起動し、ログインしている間だけ動きます。置きっぱなしで使う Mac なら、自動ログインをオンにして、スリープしないようにしてください（システム設定 → エネルギー: 自動スリープを防ぐ）。
- プロジェクトはデスクトップ・書類・ダウンロードの外に置いてください。macOS は、フルディスクアクセスを与えない限り、バックグラウンドのプロセスからこれらのフォルダを読ませません。
- 再起動: `launchctl kickstart -k gui/$(id -u)/io.github.tattsun.collie`
- Mac の Collie は自分で更新できません。ソースから更新してください（[アップデート](#アップデート)）。

## インストールのあと

1. **Claude のアカウントをつなぐ**: **設定** → **エージェントのアカウント**。Claude のサブスクリプションは有料プラン（Pro・Max・Ultra・Team・Enterprise）のことで、無料プランでは Claude Code を使えません。Amazon Bedrock はキーか [AWS へのサインイン](bedrock.ja.md)（AWS SSO か `aws login`）で使え、Anthropic の API キーも使えます。Codex、Antigravity（Google のアカウントか Gemini の API キー）、OpenCode（モデルのプロバイダの API キー）も、使うなら同じ画面でつなぎます（[アカウントをつなぐ](manual/accounts.ja.md#antigravity-にサインインする)）。Claude のアカウントが複数あるときは、プロジェクト → 設定 → **Claude アカウント** でプロジェクトごとに選びます。
2. **GitHub**（エージェントに GitHub を使わせないなら不要）: [GitHub をつなぐ](github.ja.md)
3. **通知**: 各端末で **設定** → **通知** → **この端末への通知** をオンにし、**テスト通知** の横の **送信** で確かめます。iPhone では、先に Collie をホーム画面に追加して（共有 → ホーム画面に追加）、そこから開いてください（[通知](how-it-works.ja.md#通知)）。
4. **人を招待する**（Mac と HTTP では不要）: 設定 → ユーザー → **メンバーを招待**。入るグループも選べます。リンクを送り、Safari か Chrome で開くよう伝えてください。LINE や Slack などのアプリ内ブラウザでは、パスキーを作れないことがよくあります。エージェントは各自のアカウント（Claude、Codex、Google、各自が選んだ OpenCode のプロバイダ）で動くので、利用料もそれぞれの負担です。手順 1〜3 は各自で行います。Cloudflare Access の後ろなら、先にその人のアドレスが Access のポリシーで許可されているか確かめてください。
5. **使ってみる**: 新しいプロジェクトでセッションを始め、エージェントに小さな Web アプリを起動して動かしたままにするよう頼みます。セッションの **プレビュー** タブにそのサーバが出るので、タップして開きます。どこで開くかは方法ごとに違い、それぞれのガイドに書いてあります。

## プレビュー

セッションの **プレビュー** タブから、エージェントが起動した開発サーバを開けます（[開発サーバ](how-it-works.ja.md#開発サーバ)）。プレビューは Collie とは別のオリジンで開くので、エージェントが書いたページから Collie のログインは使えません。設定は各方法のガイドに含まれています:

| 方法 | プレビューのアドレス | 必要なこと |
|---|---|---|
| Tailscale | `https://<マシン名>.<tailnet>.ts.net:8443`〜`:8446`（Funnel では `:8443` と `:10000`） | なし |
| 独自ドメイン | `https://collie.example.com:8443`〜`:8446`、またはプロジェクトごとの名前 | 8443〜8446 番を開ける。またはワイルドカードの DNS レコードと `--preview-url` |
| 手持ちのリバースプロキシ | そのアドレスの別ポート、またはプロジェクトごとの名前 | プロキシでの公開と `--preview-url` |
| Cloudflare Tunnel | プロジェクトごとの名前だけ（トンネルはポートを区別できません） | プレビュー用のドメイン（[そちらの「プレビュー」](cloudflare.ja.md#プレビュー)のとおりに設定） |
| 試すだけ | `http://<サーバ>:7879`〜`:7882` | なし |

**別ポートか、プロジェクトごとの名前か。** 既定が別ポートなのは、どの方法でも同じように動き、Collie がすでに持っている証明書が使えて、DNS に何も足さなくてよいからです。Tailscale の証明書はマシン自身の名前にしか出ないので、Tailscale では別ポートしか選べません。ただし、ポートは使い回されます。ブラウザはポートごとに 1 つずつプレビューを開き、ほかのものを開くと、いちばん長く使っていないポートを使い直します。そのポートのページからは、Collie のホスト名の Cookie を読んだり設定したりもできます。**プロジェクトごとの名前**なら、プロジェクトのコンテナごとに専用のホスト名、つまり専用のオリジンを持つので、ほとんど起きなくなります。名前は Collie とは別のドメインから取ってください。`example.com` の下の名前だと、`collie.example.com` 向けの Cookie を設定できてしまいます。インストーラは、Collie と同じドメインの下の名前を答えるとそう伝え、それでも使うかを確かめます。詳しくは[セキュリティ](security.ja.md#守られていないもの)にあります。

- `--preview-url :8443` は、Collie と同じアドレスの 8443 番からのポートを使う指定です。`--preview-url 'https://*.example-preview.com'` は、プロジェクトごとの名前を使う指定です。
- `--domain` では、プロジェクトごとの名前も 443 番で配信し、名前ごとの証明書は最初に開いたときに取ります。
- `--preview-addr off`（`collie` を自分で起動するとき）でプレビューをオフにできます。

## かんたんインストール

各ガイドのコマンドは、Collie のかんたんインストーラ（`deploy/get.sh`）をダウンロードして sudo で実行します。どうやって Collie を開くかを聞いてから、[手作業で入れる](#手作業で入れる)と同じことを、何もビルドせずに行います:

- 最新のリリースを入れます。何かを入れる前に、設定 → アップデート と同じくリリースの署名を Collie の鍵で確かめます。実行するセットアップ用のスクリプトも、同じリリースのものです（[セキュリティ](security.ja.md#アップデート)）。
- エージェント用イメージはサーバでビルドします。土台はできあがったものを取ってきて、その上に最新の Claude Code・Codex・Antigravity・OpenCode・Playwright を入れます。数分かかります。
- Tailscale を選んだときは、Tailscale 公式のスクリプトでのインストールと、サーバのログインもするか聞きます。

オプションは `sudo bash -c "$(curl -fsSL …/get.sh)" get.sh --allow 192.168.1.20/32` のように、コマンドの後ろに付けます。一覧は `curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh | bash -s -- --help` で見られます。質問なしで入れる方法（cloud-init からなど）もそこにあります。質問に答えながら入れるときは、`sudo bash` にパイプしないでください。答えを読み取れなくなります。

## セットアップをやり直す

Collie を開く方法を変えるとき、サーバのサイズを変えたとき、下のオプションを変えるとき、Collie のファイアウォールの警告でそう言われたときは、セットアップをやり直します。データ・プロジェクト・ユーザー・パスキーは残ります。

- **かんたんインストール**: 同じコマンドをもう一度実行します。Collie も最新のリリースに更新されます。
- **かんたんインストールで、サーバの準備だけ**: `sudo bash -c "$(curl -fsSL …/get.sh)" get.sh --setup-host` のように、コマンドに `--setup-host` を付けます。前回のオプションでサーバの準備（パッケージ・ファイアウォール・メモリの上限）だけをやり直し、Collie はそのままにします。サーバのサイズを変えたとき、`--allow`・`--dns`・`--memory-max` を変えるとき、ファイアウォールの警告が出たときは、これで足ります。
- **手作業**: clone したフォルダで（`git pull` してから）同じオプションで `sudo ./deploy/setup-host.sh` を実行し、`collie` ユーザーで同じオプションで `mise run install` を実行します。どちらもオプションを覚えていません。

かんたんインストールは、前回の答えとオプションを `/etc/collie/install.conf` に残します。このファイルは root しか書き換えられず、トンネルのトークンは入りません。やり直すとこうなります:

| | やり直したとき |
|---|---|
| 方法と、そのアドレス・チームドメイン・AUD タグ・プレビュー | 前回の答えが出て、Enter でそのまま使う。プレビューの質問で `-` と答えるとプレビューなし |
| Cloudflare のトンネルのトークン | Enter で今のものを使い続ける |
| `--allow`（エージェントが届いてよい手元のネットワークの範囲）・`--dns`（エージェントが使うリゾルバ）・`--memory-max`（`collie` ユーザーが使えるメモリの上限） | 引き継がれる。付け直すと前回の値と入れ替わるので、`--allow` は残したい範囲をすべて付ける。`--allow -` のように `-` を付けると既定に戻る |

- `--yes` を付けると何も聞かず、付けたオプションのほかは前回と同じにします。
- `--fresh` を付けると、前回の答えとオプションを使わずに最初からやり直します。
- かんたんインストールが答えを残すようになる前に入れたサーバでは、最初のやり直しで答えをもう一度聞かれます。`--allow` と `--dns` は、そのとき用意したファイアウォールから引き継がれます。

別の方法を選ぶと、インストーラは前の方法で用意したものを片付けるか聞きます。`collie-tunnel` を止め（トークンは残します）、1024 番未満のポートを root だけに戻し、独自ドメイン用に自分が ufw や firewalld へ足したルールを消します。前からあったルールや、古いインストーラが記録せずに足したルールは残し、消すためのコマンドを表示します。ほかにすることは[別のアドレスに移す](#別のアドレスに移す)にあります。

## サーバでのコマンド

Collie は `collie` ユーザーで動いています。`collie --print-token` や `systemctl --user restart collie` などのコマンドは、そのユーザーのシェルを開いて実行します:

```bash
sudo machinectl shell collie@
```

`sudo -u collie` や `su` では、`systemctl --user` や `journalctl --user` に必要なセッションができません。管理用のコマンドは `collie --help` で一覧できます。

## アップデート

Collie は GitHub の新しいリリースを確認します。リリースが出ると、管理者の画面のサイドバー下部（スマホでは **その他** のいちばん下）に `vX → vY` と表示され、設定 → **アップデート** から更新できます。新しいバージョンのダウンロードと準備が済んだあと、いつ再起動するかを選びます:

- **5 分後（全員に予告）**: 全員の画面に時刻つきのバナーが出て、通知も届きます。
- **何も使われていないとき**: エージェントが動いても回答を待ってもおらず、ターミナル・プレビュー・クリーンチェック・バックグラウンドの処理（開発サーバやビルド）も使われていない状態が 10 分続いたとき。ターミナルはブラウザで開いている間と最後の入出力から 30 分、プレビューは最後に使ってから 10 分は、使われていると数えます。答えないまま 1 日たった質問があっても、それ以上は待ちません。
- **今すぐ**

同じ画面で **アップデートを自動でインストール** をオンにすると、2 つ目と同じタイミングで自動的に更新します。

- サービスが再起動します。実行中のエージェントは止まり、次のメッセージで会話の続きから再開します。開いているブラウザは自動でリロードされます。
- 新しいバージョンが起動しなかったときは、元のバージョンとデータに戻し、何が起きたかをアップデートの画面に表示します。起動しなかったバージョンを自動でもう一度試すことはありません。
- 再起動の前に失敗したときは、Collie はそのまま動き続けます。ダウンロードだけが通らなかったとき（GitHub につながらない、時間がかかりすぎた、エラーが返った）は、6 時間後の次の確認のときに自動でもう一度試します。そのあと（チェックサムと署名の確認、エージェント用イメージのビルド、インストール）で失敗したときは、管理者に理由を知らせ、Collie が再起動するまで、そのバージョンを自動でもう一度試すことはありません。**vY に更新** で試し直せます。
- 自分で更新できるのは Linux で、かんたんインストールか `mise run install` で入れたサービスとして動いている場合だけです。この機能より前のビルドで動いているサーバは、一度だけ手動で更新してください。

[手作業で入れた](#手作業で入れる)場合（と Mac）は、Collie を動かしているユーザーで:

```bash
cd collie && git pull
mise install
mise run install --domain collie.example.com    # 初回と同じオプションで
```

イメージの中のエージェント（Claude Code・Codex・Antigravity・OpenCode）だけを更新したいときは、設定 → コンテナと容量 → エージェント用イメージ → **Collie 標準** → **再ビルド（エージェントを更新）** か、`collie --build-image` を実行します。入れ直すのはエージェントだけで、土台はそのまま残り、Collie の更新と一緒に新しくなります。管理者が追加したエージェント用イメージも、その上に作り直されます。各プロジェクトのコンテナは、中で何も使われていないときに次に再起動したタイミングで、新しいイメージに切り替わります。新しいイメージでの最初の起動には数分かかることがあり（Podman がコンテナのユーザー ID 用にイメージのファイルをコピーするため）、その間セッションにお知らせが表示されます。

### アップデートを戻す

新しいバージョンが起動したあとで不具合が見つかったら、1 つ前のバージョンに戻せます。`collie` ユーザーで（[サーバでのコマンド](#サーバでのコマンド)）:

```bash
collie update --rollback          # 何をするかを表示
collie update --rollback --yes
```

Collie を止め、直前のアップデートで置き換えたバイナリを元に戻して起動します。戻したバージョンは自動アップデートでは入れ直しません（設定 → アップデート からは入れられます）。戻せないものもあります:

- 新しいバージョンが書いたデータはそのまま残ります。古いバージョンは読めるものだけを使い、知らない設定は次に保存するときに消えます。
- 新しいバージョンがファイルやフォルダに加えた変更（新しい配置への移動など）は残ります。
- 古いバージョンのエージェント用イメージを作り直すことがあり、数分かかります。各コンテナはそのイメージで再起動します。
- `--restore-data` を付けると、`state.json` と `auth.json` もそのアップデートの前の状態に戻します。それ以降のもの（新しいセッション・プロジェクト・ユーザー・パスキー・設定）はすべて失われます。新しいバージョンがこれらを壊したときだけ使ってください。

## 別のアドレスに移す

パスキーは作ったときのアドレスでしか使えません。Tailscale から独自ドメインに移すときなどは:

1. 新しい方法のガイドにある準備を済ませ、[セットアップをやり直して](#セットアップをやり直す)新しい方法を選びます。
2. `collie` ユーザーで `collie reset-passkeys --yes` を実行します。全員のパスキーが消え、全員ログアウトされます。
3. 初期設定用のトークンで新しいアドレスを開き（`https://<新しいアドレス>/?token=<collie --print-token の出力>`）、すぐにパスキーを作ってください。作るまでは、トークンが唯一の鍵です。
4. ほかの人には、パスキーを追加するリンクを渡します: 設定 → ユーザー でその人の行を開き、**復旧リンクを作る** を押します。ほかの管理者の分は、サーバで `collie link --user NAME` を実行して作ります。
5. GitHub App を作っていたら、GitHub のアプリの設定で **Callback URL** と **Setup URL** を、パスはそのままで新しいアドレスに変えます。
6. 通知とホーム画面のアプリは、各自が新しいアドレスで設定し直します。
7. 前の方法で用意したものを片付けます:
   - **Tailscale**: `sudo tailscale serve reset`
   - **独自ドメイン**: クラウドのファイアウォールで 80・443・8443〜8446 番を閉じます。サーバの中の片付けは、手順 1 でインストーラが聞きます。
   - **Cloudflare Tunnel**: `collie-tunnel` を止めるかは、手順 1 でインストーラが聞きます。トークンごと消すときは[やめるとき](cloudflare.ja.md#やめるとき)を見てください。

Tailscale と Tailscale Funnel の間の切り替えではアドレスが変わらないので、パスキーはそのまま使えます。

## パスキーをなくしたら

- ほかのユーザー: 設定 → ユーザー でその人の行を開き、**復旧リンクを作る** を押します。あなたとその人のほかに管理者がいるサーバでは、その管理者が 設定 → ユーザー → **承認待ちの復旧リンク** で承認し、リンクを受け取ります（[セキュリティ](security.ja.md#パスキーの復旧リンク)）。
- 自分、または承認できる 3 人目の管理者がいないときのほかの管理者: サーバで `collie` ユーザーとして `collie link --user NAME` を実行します。`--user` を付けないと、アカウントがいちばん古い管理者のリンクになります。

## うまくいかないとき

### 新しい名前がまだ引けない

DNS レコードを足した直後は、それより前にその名前を問い合わせたリゾルバが、しばらく「その名前はない」と答え続けます。長さはそのゾーンのネガティブキャッシュの時間（SOA レコードの minimum。Cloudflare では 30 分）までです。携帯キャリアやプロバイダのリゾルバでよく起き、スマホのテザリングでつないだ Mac も、キャリアのリゾルバに問い合わせるので同じことが起きます。次のどれかで解消します:

- Mac では、そのネットワークサービスに別のリゾルバを設定してから、キャッシュを消します:

  ```bash
  networksetup -listallnetworkservices                  # 例: Wi-Fi、iPhone USB
  sudo networksetup -setdnsservers Wi-Fi 1.1.1.1        # 戻すときは … -setdnsservers Wi-Fi empty
  sudo dscacheutil -flushcache; sudo killall -HUP mDNSResponder
  ```

- iPhone では、機内モードをオンにしてからオフにします。
- その時間が過ぎるのを待ちます。

### ファイアウォールの警告

エージェントを手元のネットワークから遠ざけるファイアウォールを確かめられないと、管理者の画面上部に警告が出ます。[セットアップをやり直し](#セットアップをやり直す)（かんたんインストールならそのコマンドに `--setup-host` を付けて、手作業なら前回と同じオプションで `setup-host.sh` を）、警告の **再確認** を押してください。何を確かめているかは[セキュリティ](security.ja.md#ファイアウォールの確認)にあります。

## アンインストール

Collie のデータと、サーバ上のすべてのプロジェクトが消えます。残したいものは先に[バックアップ](operations.ja.md#バックアップ)してください。

1. `collie` ユーザーで Collie を止めます: `systemctl --user disable --now collie`
2. sudo を使えるユーザーで、`collie` ユーザーの残りのプロセスとコンテナを止め、そのあとファイアウォールを止めます:

   ```bash
   sudo loginctl disable-linger collie
   sudo loginctl terminate-user collie
   sudo systemctl disable --now collie-firewall.service collie-firewall-onlink.timer
   ```

3. セットアップが足したファイルと、ユーザーをホームフォルダごと消します:

   ```bash
   sudo rm -rf /etc/collie
   sudo rm -f /etc/systemd/system/collie-firewall.service /etc/systemd/system/collie-firewall-onlink.service \
     /etc/systemd/system/collie-firewall-onlink.timer /etc/systemd/system/user@.service.d/60-collie-delegate.conf \
     "/etc/systemd/system/user@$(id -u collie).service.d/50-collie-memory.conf" /etc/sysctl.d/60-collie.conf
   sudo systemctl daemon-reload
   sudo userdel -r collie
   ```

4. [別のアドレスに移す](#別のアドレスに移す)の手順 7 のとおり、使っていた方法の分を片付けます。独自ドメインなら、インストーラがサーバの ufw や firewalld に足したルール（80 番、443 番、8443〜8446 番）も消し、`sudo sysctl -w net.ipv4.ip_unprivileged_port_start=1024` で 1024 番より下のポートを root だけが使えるように戻します（手順 3 でその設定ファイルを消しても、効くのは次の起動からです）。Cloudflare なら、ダッシュボードでトンネルと Access アプリケーションも消します。
5. インストーラがスワップファイルを足していたら: `sudo swapoff /swapfile && sudo rm /swapfile` を実行し、`/etc/fstab` からその行を消します。

Podman や nftables などのパッケージは入ったまま残ります。

## GPU

プロジェクトのコンテナと、管理者自身の Home で、サーバーの GPU を使えます。Collie は Podman の CDI の仕組みで GPU を渡すので、サーバーには GPU のドライバと、その GPU を書いた CDI の spec が要ります。NVIDIA の場合:

1. NVIDIA のドライバ（Ubuntu なら `sudo ubuntu-drivers install --gpgpu` のあと再起動）と [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html) をインストールします。`nvidia-smi` に GPU が出れば大丈夫です。
2. `nvidia-ctk cdi list` に `nvidia.com/gpu=all` が出ることを確かめます。Toolkit 1.18 以降は、インストールしたときとドライバが変わったときに spec を書きます（`nvidia-cdi-refresh` サービス）。それより古い Toolkit では `sudo nvidia-ctk cdi generate --output=/etc/cdi/nvidia.yaml` を実行し、ドライバを更新するたびにもう一度実行します。
3. 管理者がプロジェクト → 設定 → **GPU** で GPU を選んで保存します（パスキーの確認があります）。プロジェクトのコンテナは、次に再起動したときに GPU を受け取ります。プロジェクトの **ターミナル** で `nvidia-smi` を実行すると GPU が出ます。
4. 自分の Home の分は、管理者が設定 → **動き方** → **Home の GPU** で選びます。パドックの中の自分の Home の分は、そのパドックのページ（設定 → **パドック**）で選びます。Home との会話の **ターミナル** で `nvidia-smi` を実行すると GPU が出ます。先に、[それで何に手が届くようになるか](security.ja.md#守られていないもの)を読んでください。

- Collie が読む spec は、Podman が標準で使う `/etc/cdi` と `/var/run/cdi` のものです。
- 同じ GPU を選んだプロジェクトと Home は、その GPU を共有します。コンテナのメモリの上限に GPU のメモリは含まれないので、Home のプログラムが GPU のメモリを使い切ると、プロジェクトの分がなくなります。
- ドライバのライブラリと `nvidia-smi` は spec がコンテナに入れます。CUDA のライブラリはプロジェクト側で用意します（たとえば PyTorch の wheel には含まれています）。
- プロジェクトの[クリーンチェック](how-it-works.ja.md#クリーンチェック)にも GPU が渡ります。プロジェクトのコンテナの中で起動したコンテナには渡りません。
- spec に GPU が書かれていない状態（ドライバを外したときなど）では、spec が戻るか GPU を「なし」にするまで、プロジェクトのコンテナや Home は起動しません。プロジェクトの GPU は管理者が、Home の GPU は本人が「なし」にします。どの GPU がなく、どこで「なし」にするかは、セッションに出ます。

## ホスト実行のプロジェクト（任意）

管理者は、プロジェクトをコンテナではなくホスト上で動かす設定にできます（プロジェクト → 設定）。このときエージェントは `collie` ユーザーの CLI を使うので、`collie` ユーザーで CLI を入れておきます。ホスト実行のプロジェクトの Collie のターミナルはそのユーザーのシェルなので、そこで実行できます:

```bash
mise use -g node@lts npm:@openai/codex 'npm:@anthropic-ai/claude-code[allow_builds=true]'
codex login --device-auth
```

`allow_builds=true` は外さないでください。付けないと mise が Claude Code のインストールスクリプトを実行せず、`claude` が `native binary not installed` で起動しません。付けずに入れてしまった場合は、`~/.config/mise/config.toml` の該当行に `allow_builds = true` を足して `mise install -f npm:@anthropic-ai/claude-code` を実行します。

Antigravity と OpenCode を使うときは、Google と OpenCode の案内に従って `collie` ユーザーで `agy` と `opencode` を入れ（npm なら、OpenCode は以前の `opencode-ai` ではなく `@opencode/cli` です）、そこで `agy acp --login` と `opencode auth login` でサインインします。Collie はサービスの `PATH` からこれらを起動します。別の実行ファイルを使うときは `--agy` と `--opencode`（または `COLLIE_AGY`、`COLLIE_OPENCODE`）で指定します。

コンテナと同じく、そこでのエージェント・ターミナル・clone には、Collie から起動した人の Claude のアカウントと環境変数が渡ります。**設定** → **エージェントのアカウント**（またはプロジェクト → 設定）で選んだアカウント、全体共通の環境変数、自分の環境変数、プロジェクトのシークレットです。エージェントのアカウントがなければ、Claude Code は `collie` ユーザー自身のログインを使います（`claude` を一度起動してログイン）。そこに `GH_TOKEN` があれば（なければその人の [GitHub の接続](github.ja.md)が）、`https://github.com` への git の認証にも使われます（`collie` ユーザーが credential helper を設定していれば、そちらが先です）。ほかのホストや SSH の URL は、`collie` ユーザーで git を設定してください。

Collie は `~/.bashrc` を読みません。そこで export したトークンは、ターミナルでは使えてもエージェントには渡りません。Collie の側に入れてください。サービスはインストール時の `PATH` を使います（mise の shims が先頭）。`PATH` を変えたら、[セットアップをやり直して](#セットアップをやり直す)ください。
