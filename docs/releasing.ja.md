# リリースの作り方

[English](releasing.md) | **日本語** · [← README](../README.ja.md)

メンテナ向けです。サーバが更新に使うのは、プロジェクトの鍵で署名されたリリースだけです。署名するのは Release ワークフローだけです。ワークフローを実行できる人なら、エージェントも含めて誰でも開始できますが、署名と公開はレビュアーが承認してからです。

## 最初に 1 回: release environment

署名鍵と、それを使うジョブは、リポジトリの `release` environment に置きます。GitHub でリポジトリの Settings → **Environments** → **New environment** を開きます。

1. 名前を `release` にして **Configure environment** を選びます。
2. **Required reviewers** にチェックを入れ、リリースを公開してよい人を追加します。
3. レビュアー自身のアカウントで実行が始まる場合（たとえば、あなたのトークンを使うエージェントが開始する場合）は、**Prevent self-review** のチェックを外します。外さないと、その実行は誰も承認できません。
4. **Allow administrators to bypass configured protection rules** のチェックを外します。管理者を含め、どのリリースもレビュアーの承認を待つようになります。
5. **Save protection rules** を押します。
6. **Deployment branches and tags** で **Selected branches and tags** を選び、**Add deployment branch or tag rule** で Ref type を **Branch**、名前を `main` にします。

## 最初に 1 回: バージョンタグの保護

[かんたんインストール](setup.ja.md#かんたんインストール)は、リリースのタグにあるセットアップ用のスクリプトを root で実行します。署名を確かめるのはバイナリだけです（[セキュリティ](security.ja.md#アップデート)）。リリースのあとでタグが別のコミットに動かされると、新しいインストールに別のスクリプトが渡ります。リポジトリの Settings → **Rules** → **Rulesets** → **New ruleset** → **New tag ruleset** を開きます。

1. 名前を `v*` にして、**Enforcement status** を **Active** にします。
2. **Target tags** で **Add target** → **Include by pattern** を選び、`v*` と入れます。対象のないルールセットは、どのタグも守りません。
3. **Restrict updates**、**Restrict deletions**、**Block force pushes** にチェックを入れて、**Create** を押します。

## 最初に 1 回: 署名鍵

先に environment を作ってから、次を実行します。

```bash
mise run release-key
git add internal/update/release.pub desktop/src-tauri/tauri.conf.json && git commit -m "Add the release signing key"
```

公開鍵が、Collie 用とデスクトップアプリの更新用（`tauri.conf.json`）にソースに入り、秘密鍵が `release` environment の secret `COLLIE_RELEASE_KEY` に入ります。`gh` に、その environment の secret を書き込める権限が必要です。手元に残る秘密鍵のファイルは、オフラインの場所に保管するか削除してください。コミットはしないでください。

鍵をリポジトリの secret にはしないでください。リポジトリの secret は、どのブランチやタグのどのワークフローのどのジョブからでも読めます。承認を待たない古い版の Release ワークフローからもです。

公開鍵の入っていないビルドはリリースを検証できません。このコミットより後のビルドを、一度だけ手動で導入してください。

## 最初に 1 回: Mac アプリの署名

`release` environment に次のものを入れると、リリースに [Mac アプリ](desktop.ja.md)が `Collie.dmg` として入ります。あなたの Developer ID で署名し、Apple の公証を受けたものです。入れていなければ、ワークフローは警告を出し、リリースはアプリなしで出ます。Apple Developer Program のメンバーシップと Mac が必要です。

1. チームのアカウント保持者（Account Holder）として、Mac で **Developer ID Application** 証明書を作ります。Xcode → Settings → **Accounts** → チーム → **Manage Certificates** → **+** → **Developer ID Application** です。
2. キーチェーンアクセスの **ログイン** → **自分の証明書** で、証明書 `Developer ID Application: <名前> (<チーム ID>)` を右クリック → **書き出す** で、パスワードを付けて `DeveloperID.p12` に書き出します。そのチーム ID を手順 4 で使います。
3. [App Store Connect](https://appstoreconnect.apple.com) の **ユーザとアクセス** → **統合** → **App Store Connect API** → **チームキー** を開き（初回は、アカウント保持者がそこでアクセスをリクエストします）、アクセスが **Developer** のキーを生成します。それをダウンロードし（`AuthKey_<キー ID>.p8`。ダウンロードできるのは 1 回だけです）、一覧の上にある **Issuer ID** を控えます。
4. これらを environment の secret に入れます。`.p12` のパスワードを尋ね、何かを入れる前にファイルを確かめます。

   ```bash
   mise run release-apple --team <チーム ID> --issuer <Issuer ID> DeveloperID.p12 AuthKey_<キー ID>.p8
   ```

5. 2 つのファイルはオフラインの場所に保管するか削除してください。コミットはしないでください。

これらの secret を読むのは署名のジョブだけです。アプリは、secret のない別のジョブで、リリースの Mac 向けの Collie を入れてビルドされます。署名のジョブは、署名する前に、アプリの中身がまさにそれであることを確かめます。

## リリースノート

版ごとに、Collie を使う人向けのノートを付けます。何ができるようになったかを、平易な言葉で書いたものです。ノートは Collie に組み込まれ、**ヘルプ** → **リリースノート** で読めるほか、アップデートのあと最初に開いたときに、何が新しくなったかを各ユーザーに知らせます。Home にも渡るので、「何が新しくなった？」に Home が答えられます。GitHub のリリースの本文も、管理者がアップデートの前に **管理** → **アップデート** で読む内容も、このノートから始まります。

ノートは、利用者が気づく変更をした人が、同じプルリクエストで書きます。エージェントも同じです。置き場所は `docs/releases/next/` で、変更ごとに、その変更の名前で 2 つのファイルを作ります。英語の `<変更>.md` と日本語の `<変更>.ja.md` です。変更ごとに別のファイルなので、並んで作業しているセッションどうしが同じファイルを編集することはありません。テスト、CI、リファクタリングのように、利用者が気づかない変更には要りません。

書き方:

- Markdown の箇条書きで、利用者が気づくことごとに 1 項目にします。最初に何についてかを太字で書き、そのあとに何ができるようになったかを、画面とボタンを Collie での名前のまま使って書きます。`- **おやすみモード**：アカウントのページの …` のようにします。細かいことは、2 文字下げた下の項目に書きます。
- リンク、画像、HTML は使いません。ノートは Collie でも GitHub でも Home でも読まれ、どれかで使えるリンクも、ほかではどこにもつながりません。代わりに Collie の中の場所の名前を書きます。
- 管理者だけに要ることは最後に、見出し `## 管理者向け`（英語のファイルでは `## For admins`）の下に書きます。Collie では管理者にだけ見せます。ヘルプのページと Home には、全員に入ります。
- 2 つのファイルには同じことを書きます。形は `mise run test` が確かめます。

タグを打つ前に、タグを打つ人が、その版のノートにまとめます:

```bash
mise run release-notes v0.4.0
```

`next/` から `docs/releases/v0.4.0.md` と `v0.4.0.ja.md` を書き、取り込んだファイルを消します。1 つの版のノートとして読み通して直し、main にマージしてください。タグを打つ前にほかの変更が入ったら、もう一度実行します。そのノートが下に足されます。ノートのない版は、Collie では知らせません。

## エージェント用イメージに版を固定して入れているもの

エージェント用イメージには、GitHub が配布している `gh` と、それぞれの公式の Node.js と npm を、版を固定して入れています。Ubuntu のものは何年も古いままだからです。版がひとりでに変わることはありません。タグを打つ前に実行する `mise run release-notes` が、新しい版が出ているものを知らせます。そのためにリリースを止めることはありません。次の手順で、専用のプルリクエストで取り込みます。

1. `mise run update-base gh`（または `… node`、`… npm`。3 つともなら `mise run update-base`）を実行します。最新の版（Node.js は最新の LTS）と、その amd64 と arm64 のパッケージのチェックサムが固定されます。Node.js と npm は、その前に署名も確かめます。Node.js の署名には、GnuPG に付いてくる `gpgv` が必要です。
2. 今までの版からのリリースノートを読みます。
   - [gh](https://github.com/cli/cli/releases): Collie が頼っているところが変わっていないかを見ます。`gh auth login` と `gh auth token`（**GitHub CLI でサインイン**）、コンテナの中では読み取り専用になる gh の設定ファイル、gh がひとりでに送ったり取りに行ったりするものです。
   - [Node.js](https://github.com/nodejs/node/blob/main/CHANGELOG.md) と [npm](https://github.com/npm/cli/releases): 利用者のプロジェクトで何が変わるかを見ます。Node.js のメジャーバージョンが上がると、ネイティブコードを含むパッケージの作り直しが要り、npm のメジャーバージョンが上がると、許されることが変わります。これはリリースノートに書きます。npm が、固定した Node.js に対応しているか（`package.json` の `engines`）も確かめます。
3. `podman build -t base internal/sandbox/image/base` で土台をビルドします。
   - gh なら、新しい `gh` を `PATH` の先頭に置いてテストを実行します。テストは、GitHub の代わりのサーバを相手に、その `gh` でサインインします。
   - Node.js と npm なら、その上のエージェントもビルドします: `podman build --build-arg BASE=localhost/base internal/sandbox/image`。ビルドの中で各エージェントを一度ずつ起動し、起動しないものがあれば失敗します。
4. マージすると、次のリリースがそれを入れた土台をビルドして固定します。サーバには、アップデートしたときに届きます。

## リリースのたびに

1. [リリースノート](#リリースノート)をまとめて main にマージします。そのあと、main 上のコミットにタグを打って push します。エージェントに頼んでも構いません。**Test** と **Test on macOS** の両方のワークフローが通ったコミットを選んでください（Actions で見られます）。Test ではリリースと同じテストが走ります。リリースでは、Mac でのテストは走りません。**Test on macOS** が cancelled のときは、自前の Mac がテストを引き受けたのかもしれません。そのときは **Our own Mac** が通っている必要があります。どちらも通っていなければ、そのコミットはどの Mac でも通っていません。**Test on macOS** をもう一度実行してください。

   ```bash
   git tag v0.4.0 origin/main && git push origin v0.4.0
   ```

2. main から、タグ `v0.4.0` でワークフローを開始します。Actions → **Release** → **Run workflow** か、`gh workflow run release.yml -f tag=v0.4.0` です。エージェントが開始しても構いません。
3. ビルドとテストの両方が通ると、実行はレビュアーの承認待ちになり、GitHub がレビュアーに通知します。何をリリースするのかを確かめてから（下記）、実行を開いて **Review deployments** → `release` にチェック → **Approve and deploy** を押します。スマホのブラウザからでもできます。

ワークフローは、タグが main 上にあるかを確かめてから、amd64 と arm64 のビルドとテストを同時に進めます。両方が通り、レビュアーが承認すると、署名してリリースを公開します。リリースの本文は、`docs/releases/<タグ>.md` のあとに GitHub の変更の一覧が続きます（ノートがなければ警告を出します）。サーバはその時点から更新できます。Mac と Windows のアプリはその間にビルドされ、できあがると、リリースと一緒に承認されたジョブがリリースに加えます。Mac アプリは署名して、Windows アプリはそのまま加えます。それぞれ、インストール済みのアプリが取り込む更新（`latest-darwin.json`、`latest-windows.json`）もリリースの鍵で署名して加えます。プレリリースには加えません。実行が終わるのはそのときです。`internal/sandbox/image/base/Containerfile` が変わっていれば、エージェント用イメージの土台を GHCR（`ghcr.io/<owner>/collie-agent-base`）に公開し、リリースに固定します。このファイルを変えずに Ubuntu の更新を取り込みたいときは、実行時に **Rebuild the agent base image** にチェックを入れます。`v0.4.0-rc.1` のような接尾辞つきのタグはプレリリースになり、サーバはそこへは更新しません。

承認する前に、前回のリリースからの変更（`https://github.com/<owner>/<repo>/compare/<前回のタグ>...<タグ>`）を見てください。特に `.github/workflows/`、`tools/release/`、`tools/desktop-sign/`、`mise.toml` です。署名のジョブは、これらを鍵と一緒に実行します。main に push できる人なら、エージェントも含めて誰でも、そこに変更を入れられます。これが前提にしているトークンの権限については、[セキュリティ](security.ja.md#アップデート)を見てください。

ワークフローがビルドして署名するのは、開始した時点でタグが指していたコミットだけです。途中でタグが付け替えられると、そこで止まります。

## 鍵の差し替え

サーバが信頼するのは、動いている版の `release.pub` にある鍵です。新しい鍵は、まず古い鍵で署名したリリースで配ります。

1. 自分のマシンで新しい鍵ペアを作ります。`go run ./tools/release keygen -out collie-release.key` を実行すると、公開鍵が `internal/update/release.pub` の古い鍵の後ろに追加され、`desktop/src-tauri/tauri.conf.json` にも入ります。デスクトップアプリが信頼する鍵は 1 つで、次のリリースのアプリからは新しい鍵を信頼させるためです。`deploy/get.sh` の `keys=` の行にも足してください（`mise run test` が確かめます）。
2. 3 つのファイルをコミットし、リリースを 1 回出します。このリリースは、サーバとアプリが信頼している古い鍵で署名され、新しい鍵を含みます。
3. サーバがそのリリースに更新したら、`gh secret set COLLIE_RELEASE_KEY --env release < collie-release.key` で新しい秘密鍵を入れ、ファイルはオフラインの場所に保管するか削除してください。古い公開鍵を `release.pub` と `get.sh` から消して、次のリリースを出します。このリリースは新しい鍵だけで署名されます。secret が `release.pub` と合わなければ、ワークフローは公開の前に止まります。

v0.7.10 までは、鍵はリポジトリの secret `COLLIE_SIGNING_KEY` でした。ワークフローはもう読みませんが、どのワークフローからでも読めるので削除してください。

## 注意点

- テストがたまたま失敗したときは、失敗したジョブを実行し直してください。ビルドが済んだものはそのまま使われます。実行し直せるのは、実行全体が終わってからです。アプリのビルドがまだ続いていたり、Mac アプリのジョブが Mac の割り当てを待っていたりすれば、終わるのを待つか、実行を取り消してください（取り消すと、アプリはビルドし直しになります）。テストが通るまでは、承認を求められることも、署名されることもありません。
- GHCR は、`collie-agent-base` パッケージを初回に非公開で作ることがあります。その状態ではサーバが pull できないので、パッケージの設定で公開に変えてください。
- GitHub が Mac を割り当てられず、15〜40 分でジョブを打ち切ることがあります。そのときは、同じ実行の中で Mac アプリのジョブが、合わせて 3 回まで Mac を頼みます（`mac-app`、`mac-app-2`、`mac-app-3`）。承認は増えません。あとのジョブが Mac を取れた場合も、GitHub の表示では実行全体が失敗になります。`mac-sign` が成功していれば、アプリはリリースに入っています。
- Mac や Windows のアプリが失敗しても、リリースはアプリなしですでに出ていて、実行は失敗になります。加えるまでは、インストール済みのアプリは更新しません。実行が終わってから、次のようにアプリを加えてください（もう一度承認します）。
  - アプリのビルドが済んでいるとき（3 つの `mac-app` のどれか、または `windows-app` が成功）は、`mac-sign` か `windows-add` だけを、ジョブの横のボタンで実行し直してください。**Re-run failed jobs** でも加えられますが、Mac を取れなかった `mac-app` のジョブがあると、Mac をもう一度頼むところからになります。
  - 済んでいないときは、**Re-run failed jobs** を選んでください。アプリをビルドし、署名して加えます。`mac-app` だけを実行し直さないでください。`mac-sign` は一緒に動きません。
  - アプリ自体がビルドできないときは、main で直して、次のリリースを出してください。
- Apple Developer Program の規約が更新され、アカウント保持者が [developer.apple.com](https://developer.apple.com/account) で同意するまでの間は、公証が失敗します。同意してから、`mac-sign` を実行し直してください。
- Developer ID の証明書の有効期間は 5 年です。切れる前に新しく作り、`mise run release-apple` をもう一度実行してください。古い証明書で署名したアプリは、そのまま開けます。
- 承認は 7 日以内にしてください。ビルドしたファイルはその間だけ残り、それを過ぎると署名のジョブが失敗します。そのときは新しく実行し直してください。
- サーバが信頼するのは、動いている版の `release.pub` にある鍵です。手順 2 のリリースを飛ばしたサーバは、手順 3 より後のリリースを検証できません。新しいビルドを手動で入れてください。デスクトップアプリも同じで、新しい `Collie.dmg` や `Collie-Setup.exe` を入れてください。
- インストーラは main の `get.sh` を使い、最新のリリースを入れます。古い鍵を消す変更は、手順 3 のリリースを開始する直前にマージしてください。そのリリースが出るまでは、新しくインストールしても最新のリリースを検証できません。出たあとは、古い鍵で署名されたリリースは `--version` で指定してもインストールできません。
