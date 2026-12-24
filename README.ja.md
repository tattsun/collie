# Collie 🐕

[English](README.md) | **日本語**

[![Latest release](https://img.shields.io/github/v/release/tattsun/collie?color=blue)](https://github.com/tattsun/collie/releases/latest) [![License: MIT](https://img.shields.io/github/license/tattsun/collie?color=blue)](LICENSE)

Claude Code、Codex、Antigravity、OpenCode を、自分の Linux サーバで複数同時に動かすためのセルフホスト型 Web UI です。エージェントはプロジェクトごとのサンドボックスで動き、LAN には出られません。動かしたまま席を離れても、スマホから承認したり差分を確認したりできます。独自ドメインで公開しても、Tailscale の中だけで使ってもかまいません。MIT ライセンスのオープンソースです。

[Web サイト](https://bettalab.me/collie/ja/) · [ユーザーマニュアル](docs/manual/README.ja.md) · [セットアップ](docs/setup.ja.md) · [セキュリティ](docs/security.ja.md)

Linux サーバには、次のコマンド 1 つでインストールできます。

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

<p align="center">
  <img src="docs/images/demo-dark.gif" width="320" alt="スマホからタスクを頼み、エージェントの作業を見て、コマンドの実行を承認し、見せてくれたスクショと差分を確認する">
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/desktop-dark.png">
  <img src="docs/images/desktop-light.png" alt="PC での表示。左に承認待ち・実行中・完了したセッションの一覧、右に会話とコマンド実行の承認">
</picture>

- **プロジェクトごとのサンドボックス**: rootless Podman コンテナで動き、見えるのはそのプロジェクトだけ。LAN には出られない。接続先を許可したホストだけに絞ることもできる
- **並列セッション**: セッションごとに git worktree を切るので、同じリポジトリでも衝突しない
- **スマホで承認**: 権限の確認・質問・計画の承認は *Needs you* に集まり、通知も届く
- **エージェントが見せてくれる**: スクショ・操作の録画・HTML のページが、チャットの中にそのまま出る
- **作ったものをそのまま触れる**: エージェントが起動した開発サーバを、Collie とは別のアドレスでブラウザから開ける（[セットアップ](docs/setup.ja.md#プレビュー)）
- **マルチユーザー**: パスキーでログイン、招待リンク、グループで共有するプロジェクト。エージェントは各自のアカウントで動く
- **Home**: 自分の全プロジェクトを把握していて、代わりにセッションを立てたり指示したりできるエージェント
- **Issue と Epic**: 人とエージェントが同じように使う、プロジェクトごとの作業のボード。Issue からセッションを始められ、複数のプロジェクト（サーバとクライアントなど）にまたがる機能は Epic にまとめられる
- **単一バイナリ**（約 30MB、UI 込み）。Let's Encrypt の証明書取得も内蔵

> [!IMPORTANT]
> Collie にログインした人は、サーバ上でコマンドを実行できます。ログインはパスキーだけなのでインターネットに公開できますが、[セットアップ](docs/setup.ja.md)のとおり HTTPS で公開し、招待リンクやログイン中の端末はサーバの鍵と同じように扱ってください。詳しくは[セキュリティ](docs/security.ja.md)を参照してください。

## 試す

Linux サーバなら:

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

どうやって Collie を開くか（Tailscale 経由、独自ドメインなど）を聞いてサーバをセットアップし、ログイン用のリンクを表示します。方法ごとの手順は [セットアップ](docs/setup.ja.md) にあります。

ソースから動かす場合（Mac でも）は、[mise](https://mise.jdx.dev/) と `git` が必要です。Go と Node.js はプロジェクトで固定したバージョンを mise が入れます。

```bash
mise trust && mise install
mise run build
./bin/collie
```

表示された URL（ログイン用トークン付き）を開きます。Podman が入っていなければ、エージェントはこのマシン上で、あなたの `claude` / `codex` のログインのまま動きます。

## もっと知る

- **[ユーザーマニュアル](docs/manual/README.ja.md)**: サインインからチームでの使い方まで、Collie を順を追って説明します。なぜそう動くのかも書いています。[ドキュメントのサイト](https://tattsun.github.io/collie/docs/manual/index.ja.html)と、Collie の**ヘルプ**でも読めます
- **[セットアップ](docs/setup.ja.md)**: Collie を開く方法ごとのガイド（Tailscale・独自ドメイン・リバースプロキシ・AWS EC2・Windows の WSL・Mac）と、アップデート・移転・アンインストール
- **[デスクトップアプリ](docs/desktop.ja.md)**: 自分の Mac や Windows の PC で自分だけが使う Collie を、ほかのアプリと同じように開く
- **[Cloudflare Tunnel と Access](docs/cloudflare.ja.md)**: ポートを開けずに、Cloudflare Access を手前に置いて公開する（会社のサーバなど）
- **[GitHub をつなぐ](docs/github.ja.md)**: エージェントが各自の GitHub アカウントでリポジトリを扱えるようにする
- **[しくみ](docs/how-it-works.ja.md)**: プロジェクトとセッション、隔離、ユーザーとグループ、skill・MCP、Home、Issue と Epic
- **[セキュリティ](docs/security.ja.md)**: インターネットからのログイン、何から何が隔離されているか、されていないか
- **[チームで運用する](docs/operations.ja.md)**: バックアップ、ディスクの空き、メモリ、監視、メンバーが抜けるとき
- **[リリースの作り方](docs/releasing.ja.md)**: 署名付きリリースを出す（メンテナ向け）
- `collie --help`: フラグと管理用コマンド

## 開発

```bash
mise run dev            # API（127.0.0.1:7878、認証なし）
cd web && npm run dev   # UI（http://localhost:5173、/api をプロキシ）
mise tasks              # その他のタスク: test・cross・install など
```

プルリクエストを送る前に [CONTRIBUTING.md](CONTRIBUTING.md#日本語) を読んでください。

## ライセンス

[MIT](LICENSE)
