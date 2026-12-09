# Mac アプリ

[English](desktop.md) | **日本語** · [← README](../README.ja.md)

Mac アプリは、あなたの Mac で、あなただけが使う Collie です。ほかのアプリと同じように開くと、開いている間 Collie が動きます。チームではサーバの Collie を使いつつ、自分のプロジェクトはノートパソコンで進めたい、といったときに向いています。ほかの人もログインする Collie や、Mac を閉じている間も動き続ける Collie なら、サーバに入れてください（[セットアップ](setup.ja.md)）。

## インストール

1. ツールとエージェントを入れ、エージェントにログインします: [Mac で動かす](setup.ja.md#mac-で動かす)の手順 1・2 です。
2. [最新のリリース](https://github.com/tattsun/collie/releases/latest)から `Collie.dmg` をダウンロードして開き、Collie をアプリケーションフォルダにドラッグします。macOS 12 以降の、Apple シリコンと Intel の Mac で動きます。`Collie.dmg` は、リリースのほかのファイルより少し遅れて加わります。最新のリリースにまだなければ、[それより前のリリース](https://github.com/tattsun/collie/releases)のものを入れ、動き始めてから管理 → **アップデート** で Collie を更新してください。
3. アプリケーションフォルダから Collie を開きます。

## サーバの Collie との違い

- あなた 1 人用なので、パスキー・招待・ログインリンクはありません。アプリがあなたを自動でログインさせます（[セキュリティ](security.ja.md#守られていないもの)）。
- Collie はこの Mac の中でだけ待ち受けます。エージェントのサーバのプレビューはアプリのウィンドウで開き、それ以外のリンクはブラウザで開きます。
- エージェントは、[Mac で動かす](setup.ja.md#mac-で動かす)ときと同じく、Mac の上で直接、あなたの `claude` / `codex` のログインのまま、あなたのアカウントが届くものすべてに届く状態で動きます。コンテナはありません。
- skill・MCP サーバ・プラグインは、ターミナルで動かすときと同じく、Mac にある Claude Code と Codex 自身の設定（`~/.claude`、`~/.codex`）から読まれます。Collie の **自分の skill・MCP** と **自分のプラグイン** はコンテナの中のエージェント向けなので、アプリにはありません。**自分の環境変数** と **全セッション共通の指示** はエージェントに届きます。
- ウィンドウを閉じても、Collie とエージェントは動き続け、メニューバーに Collie のアイコンが残ります。アプリを終了すると（⌘Q か、そのアイコンのメニューの **Collie を終了**）、どちらも止まります。
- 通知は、アプリが動いている間、アプリから macOS の通知センターに届きます。セッションが承認や回答を待っているとき、完了したときやエラーで止まったとき、自分あてのコメントです。最初からオンで、最初の通知のときに Collie に通知を許可するか macOS が尋ねます（[通知](manual/notifications.ja.md#mac-アプリでは)）。Collie の更新や問題はウィンドウの中に出ます。スケジュール・AWS のサインイン・アカウントのセキュリティについては、アプリからは通知しません。
- 管理には、Mac で 1 人が使うのに要るものだけがあります: **GitHub**・**ストレージ**・**アップデート**です。ほかの人・グループ・コンテナはなく、自分の設定は **アカウント** にあります。Mac の CPU やメモリは、アクティビティモニタで見てください。
- Collie は Linux サーバと同じく自分で更新します（管理 → **アップデート**）。それを包むアプリは、新しい `Collie.dmg` を入れるまでそのままです。

## 自分でビルドする

Collie やアプリへの変更を試すには:

1. ツールとエージェントを入れ、エージェントにログインします: [Mac で動かす](setup.ja.md#mac-で動かす)の手順 1・2 です。
2. Rust を入れます:

   ```bash
   curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh
   ```

3. ソースを取ってきて、アプリをビルドします:

   ```bash
   git clone https://github.com/tattsun/collie.git && cd collie
   mise trust && mise install
   mise run desktop
   ```

4. `desktop/src-tauri/target/release/bundle/macos/Collie.app` をアプリケーションフォルダに移して、開きます。

自分でビルドしたアプリには、リリースのものと違って開発者の署名がありません。ビルドした Mac では開けますが、ほかの Mac にダウンロードしたものは macOS が止めます。

## 知っておくこと

- アプリは、Collie・エージェント・ターミナルに、ターミナル.app と同じくログインシェルの `PATH` を渡すので、Homebrew や mise で入れたものが見つかります。`PATH` を変えたら、メニューバーのアイコンのメニューから **Collie を再起動** を選んでください。
- プロジェクトはサーバの Collie と同じく `~/projects` にできます。デスクトップ・書類・ダウンロードの中だと、macOS が最初に、Collie がそのフォルダを使ってよいか尋ねます。
- エージェントが作業している間、Mac は自分からはスリープしません。ディスプレイはいつもどおり消えます。あなたの返事を待っているエージェントや、エージェントが動かしたままのサーバでは、スリープは止まりません。ノートパソコンの蓋を閉じればスリープし、起きるまでエージェントは止まります。
- Collie のデータは `~/.collie-desktop` にあり、この Mac に `mise run install` で入れた Collie とは別です。両方を同時に動かせます。ログは `~/Library/Logs/Collie/collie.log` です（メニューバーのアイコンのメニューの **ログを表示**）。
- Collie が起動できないときは、ウィンドウに理由とログの末尾が出ます。**Collie を再起動** でもう一度試せます。

## アンインストール

アプリを終了し、アプリケーションフォルダからゴミ箱に移します。Collie のデータ（セッション・設定・ログイン。プロジェクトは消えません）も消すなら:

```bash
rm -rf ~/.collie-desktop ~/Library/Logs/Collie ~/Library/WebKit/io.github.tattsun.collie.desktop ~/Library/Caches/io.github.tattsun.collie.desktop
```
