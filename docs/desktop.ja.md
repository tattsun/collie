# デスクトップアプリ

[English](desktop.md) | **日本語** · [← README](../README.ja.md)

デスクトップアプリは、あなたの Mac や Windows の PC で、あなただけが使う Collie です。ほかのアプリと同じように開くと、開いている間 Collie が動きます。チームではサーバの Collie を使いつつ、自分のプロジェクトはノートパソコンで進めたい、といったときに向いています。ほかの人もログインする Collie や、PC を閉じている間も動き続ける Collie なら、サーバに入れてください（[セットアップ](setup.ja.md)）。

## Mac に入れる

1. ツールとエージェントを入れ、エージェントにログインします: [Mac で動かす](setup.ja.md#mac-で動かす)の手順 1・2 です。
2. [最新のリリース](https://github.com/tattsun/collie/releases/latest)から `Collie.dmg` をダウンロードして開き、Collie をアプリケーションフォルダにドラッグします。macOS 12 以降の、Apple シリコンと Intel の Mac で動きます。`Collie.dmg` は、リリースのほかのファイルより少し遅れて加わります。最新のリリースにまだなければ、[それより前のリリース](https://github.com/tattsun/collie/releases)のものを入れ、動き始めてから設定 → **アップデート** で Collie を更新してください。
3. アプリケーションフォルダから Collie を開きます。

## Windows に入れる

Collie は Linux のプログラムなので、Windows ではアプリが WSL 2 の中で動かします。動かす先は、あなたがもう持っている Linux のディストリビューションか、アプリが Collie 用に新しく作るものです。Windows 11 と、WSL 2 を使える Windows 10 の、Intel か AMD のプロセッサの PC（x64）で動きます。

1. WSL がまだなければ、PowerShell を開いて `wsl --install --no-distribution` を実行し、求められたら Windows を再起動します。WSL がもうあるなら、`wsl --update` で最新にします。
2. [最新のリリース](https://github.com/tattsun/collie/releases/latest)から `Collie-Setup.exe` をダウンロードして開きます。インストーラには署名がないため、Windows が「Windows によって PC が保護されました」と警告します。**詳細情報** を押してから **実行** を選んでください。`Collie-Setup.exe` は、リリースのほかのファイルより少し遅れて加わります。最新のリリースにまだなければ、[それより前のリリース](https://github.com/tattsun/collie/releases)のものを入れ、動き始めてから設定 → **アップデート** で Collie を更新してください。
3. スタート メニューから Collie を開き、動かす先を選びます:
   - もう持っているディストリビューション（WSL 2 で、root ではない自分のユーザーがあるもの。Claude Code は root では動きません）。そこにあるツールと、エージェントのログインをそのまま使います。
   - **新しく作る**: 名前をつけて、Ubuntu から新しいディストリビューションを作ります。ウィンドウが開き、WSL が Linux のユーザー名とパスワードを尋ねます。プロンプトが出たら、そのウィンドウを閉じます。
4. そのディストリビューションにエージェントを入れ、ログインします（済んでいれば不要です）。スタート メニューからディストリビューションを開くか、PowerShell で `wsl -d <名前>` を実行してから:

   ```bash
   curl https://mise.run | sh
   echo 'eval "$(~/.local/bin/mise activate bash)"' >> ~/.bashrc && exec bash -l
   mise use -g node@lts npm:@openai/codex 'npm:@anthropic-ai/claude-code[allow_builds=true]'
   claude          # ログインしたら /exit
   codex login
   ```

   Antigravity と OpenCode は、Google と OpenCode の案内のとおりに `agy` と `opencode` を入れ（npm なら、OpenCode は以前の `opencode-ai` ではなく `@opencode/cli` です）、`agy acp --login` と `opencode auth login` でログインします。終わったら、タスクバーの通知領域にある Collie のアイコンを右クリックし、**Collie を再起動** を選びます。

## サーバの Collie との違い

- あなた 1 人用なので、パスキー・招待・ログインリンクはありません。アプリがあなたを自動でログインさせます（[セキュリティ](security.ja.md#守られていないもの)）。
- Collie はこの PC の中でだけ待ち受けます。エージェントのサーバのプレビューと、新しいタブで開く Collie 自身のページ（画像の **新しいタブで開く** など）はアプリのウィンドウで開き、ほかのサイトへのリンクはブラウザで開きます。
- エージェントは、[Mac で動かす](setup.ja.md#mac-で動かす)ときと同じく、Mac の上で直接（Windows では WSL のディストリビューションの中で）、あなたの `claude` / `codex` のログインのまま、あなたのアカウントが届くものすべてに届く状態で動きます。コンテナはなく、そのためパドックもありません。WSL では、そのディストリビューションで WSL の automount と interop を止めていない限り、Windows のドライブ（`/mnt/c`）や、Windows のあなたのユーザーとして動く Windows のプログラムにも届きます。
- skill・MCP サーバ・プラグインは、ターミナルで動かすときと同じく、そこにある Claude Code と Codex 自身の設定（`~/.claude`、`~/.codex`）から読まれます。Collie のもの（**設定** → **skill・MCP・プラグイン**）はコンテナの中のエージェント向けなので、アプリにはありません。自分の環境変数（**設定** → **環境変数とシークレット**）と **全セッション共通の指示** はエージェントに届きます。
- ウィンドウを閉じても、Collie とエージェントは動き続けます。Collie のアイコンが、Mac ではメニューバーに、Windows ではタスクバーの通知領域に残ります（Windows ではクリックで Collie が開き、メニューは右クリックで出ます）。アプリを終了すると（⌘Q か、そのアイコンのメニューの **Collie を終了**）、どちらも止まります。
- 通知は、アプリが動いている間、アプリから macOS の通知センターや Windows の通知に届きます。セッションが承認や回答を待っているとき、完了したときやエラーで止まったとき、自分あてのコメントです。最初からオンで、Mac では最初の通知のときに Collie に通知を許可するか macOS が尋ねます（[通知](manual/notifications.ja.md#デスクトップアプリでは)）。Collie の更新や問題はウィンドウの中に出ます（アプリが知らせるのはアプリ自身の更新だけです。下を参照）。スケジュール・AWS のサインイン・アカウントのセキュリティについては、アプリからは通知しません。
- 管理には、PC で 1 人が使うのに要るものだけがあります: **GitHub**・**ストレージ**・**アップデート**です。ほかの人・グループ・コンテナはなく、自分の設定も **設定** に一緒にあります。PC の CPU やメモリは、アクティビティモニタやタスク マネージャーで見てください。
- Collie は Linux サーバと同じく自分で更新します（設定 → **アップデート**）。それを包むアプリも同じです。アプリは起動の数分後と、その後 6 時間ごとに、最新のリリースのアプリが新しければダウンロードし、設定 → **アップデート** の **アップデートを自動でインストール** に従います。オンなら、10 分間何も使われていない状態になってからインストールし、開き直します。オフなら通知で知らせ、Collie のアイコンのメニューの **アップデートして再起動** でインストールします。どちらでも、アプリを終了したときと同じく、Collie とエージェントはいったん止まります。そのメニューの **アップデートを確認…** で、すぐに確かめられます。v0.7.62 より前のアプリは自分では更新しません。一度だけ、新しい `Collie.dmg` や `Collie-Setup.exe` を入れてください。

## 自分でビルドする

Collie やアプリへの変更を Mac で試すには:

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

自分でビルドしたアプリには、リリースのものと違って開発者の署名がありません。ビルドした Mac では開けますが、ほかの Mac にダウンロードしたものは macOS が止めます。自分で更新するのは、リリースのタグのコミットからビルドしたものだけで、それより後のリリースに更新します。ほかのコミットからのビルドはそのままです。

Windows では、`tools/desktop-windows.sh` が、Rust と Node.js のある Git Bash でインストーラをビルドします。中に入れる Linux（amd64）向けの Collie は、WSL で `mise run cross amd64` を実行してビルドします。アプリを変えるプルリクエストでもビルドされ、その **Desktop app** の実行に `Collie-Setup.exe` が 1 週間残ります。

## 知っておくこと

- アプリは、Collie・エージェント・ターミナルに、ターミナルと同じくログインシェルの `PATH` を渡すので、Homebrew や mise で入れたものが見つかります。`PATH` を変えたら、Collie のアイコンのメニューから **Collie を再起動** を選んでください。
- Claude Code を更新すると（Claude Code が自分で更新したときも）、Claude のセッションを始めなくても、5 分以内に新しいセッションの画面の **モデル** に新しいモデルが出ます。Collie がその間隔で `claude --version` を確かめています。
- プロジェクトはサーバの Collie と同じく `~/projects` にできます。Windows ではディストリビューションの中で、エクスプローラーからは `\\wsl.localhost\<名前>\home\<ユーザー名>\projects` で開けます。Mac では、デスクトップ・書類・ダウンロードの中だと、macOS が最初に、Collie がそのフォルダを使ってよいか尋ねます。WSL では、プロジェクトを `/mnt/c` の下ではなくディストリビューションの中に置いてください。Linux から `/mnt/c` を使うと、ずっと遅くなります。
- エージェントが作業している間、PC は自分からはスリープしません。ディスプレイはいつもどおり消えます。あなたの返事を待っているエージェントや、エージェントが動かしたままのサーバでは、スリープは止まりません。ノートパソコンの蓋を閉じればスリープし、起きるまでエージェントは止まります。
- Mac では、Collie のデータは `~/.collie-desktop` にあり、この Mac に `mise run install` で入れた Collie とは別です。両方を同時に動かせます。ログは `~/Library/Logs/Collie/collie.log` です（Collie のアイコンのメニューの **ログを表示**）。
- Windows では、Collie のデータはディストリビューションの中の `~/.collie-desktop` にあるので、ディストリビューションごとに別の Collie になります。別のディストリビューションに移るには、Collie のアイコンのメニューの **WSL のディストリビューションを変更…** を選びます。同じディストリビューションにサーバとして入れた Collie とは別で、両方を同時に動かせます。ログは `%LOCALAPPDATA%\Collie\logs\collie.log` です。
- Collie が起動できないときは、ウィンドウに理由とログの末尾が出ます。**Collie を再起動** でもう一度試せます。

## アンインストール

Mac では、アプリを終了し、アプリケーションフォルダからゴミ箱に移します。Collie のデータ（セッション・設定・ログイン。プロジェクトは消えません）も消すなら:

```bash
rm -rf ~/.collie-desktop ~/Library/Logs/Collie ~/Library/WebKit/io.github.tattsun.collie.desktop ~/Library/Caches/io.github.tattsun.collie.desktop
```

Windows では、アプリを終了し、設定 → **アプリ** から Collie をアンインストールします。データはディストリビューションの中に残ります。消すなら、そこで `~/.collie-desktop` を消すか、`wsl --unregister <名前>` でディストリビューションごと消します（中のものはプロジェクトも含めてすべて消えます）。アプリ自身のファイルは `%LOCALAPPDATA%\Collie` と `%LOCALAPPDATA%\io.github.tattsun.collie.desktop` にあります。
