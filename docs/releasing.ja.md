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

## 最初に 1 回: 署名鍵

先に environment を作ってから、次を実行します。

```bash
mise run release-key
git add internal/update/release.pub && git commit -m "Add the release signing key"
```

公開鍵がソースに入り、秘密鍵が `release` environment の secret `COLLIE_RELEASE_KEY` に入ります。`gh` に、その environment の secret を書き込める権限が必要です。手元に残る秘密鍵のファイルは、オフラインの場所に保管するか削除してください。コミットはしないでください。

鍵をリポジトリの secret にはしないでください。リポジトリの secret は、どのブランチやタグのどのワークフローのどのジョブからでも読めます。承認を待たない古い版の Release ワークフローからもです。

公開鍵の入っていないビルドはリリースを検証できません。このコミットより後のビルドを、一度だけ手動で導入してください。

## リリースのたびに

1. main 上のコミットにタグを打って push します。エージェントに頼んでも構いません。**Test** ワークフローが通ったコミットを選んでください（Actions → Test）。リリースと同じテストが走ります。

   ```bash
   git tag v0.4.0 origin/main && git push origin v0.4.0
   ```

2. main から、タグ `v0.4.0` でワークフローを開始します。Actions → **Release** → **Run workflow** か、`gh workflow run release.yml -f tag=v0.4.0` です。エージェントが開始しても構いません。
3. ビルドが通ると、実行はレビュアーの承認待ちになり、GitHub がレビュアーに通知します。何をリリースするのかを確かめてから（下記）、実行を開いて **Review deployments** → `release` にチェック → **Approve and deploy** を押します。スマホのブラウザからでもできます。

ワークフローは、タグが main 上にあるかを確かめてから、amd64 と arm64 のビルド、テスト、署名、リリースの公開まで行います。`internal/sandbox/image/base/Containerfile` が変わっていれば、エージェント用イメージの土台を GHCR（`ghcr.io/<owner>/collie-agent-base`）に公開し、リリースに固定します。このファイルを変えずに Ubuntu の更新を取り込みたいときは、実行時に **Rebuild the agent base image** にチェックを入れます。`v0.4.0-rc.1` のような接尾辞つきのタグはプレリリースになり、サーバはそこへは更新しません。

承認する前に、前回のリリースからの変更（`https://github.com/<owner>/<repo>/compare/<前回のタグ>...<タグ>`）を見てください。特に `.github/workflows/`、`tools/release/`、`mise.toml` です。署名のジョブは、これらを鍵と一緒に実行します。main に push できる人なら、エージェントも含めて誰でも、そこに変更を入れられます。これが前提にしているトークンの権限については、[セキュリティ](security.ja.md#アップデート)を見てください。

ワークフローがビルドして署名するのは、開始した時点でタグが指していたコミットだけです。途中でタグが付け替えられると、そこで止まります。

## 鍵の差し替え

サーバが信頼するのは、動いている版の `release.pub` にある鍵です。新しい鍵は、まず古い鍵で署名したリリースで配ります。

1. 自分のマシンで新しい鍵ペアを作ります。`go run ./tools/release keygen -out collie-release.key` を実行すると、公開鍵が `internal/update/release.pub` の古い鍵の後ろに追加されます。`deploy/get.sh` の `keys=` の行にも足してください（`mise run test` が確かめます）。
2. 2 つのファイルをコミットし、リリースを 1 回出します。このリリースは、サーバが信頼している古い鍵で署名され、新しい鍵を含みます。
3. サーバがそのリリースに更新したら、`gh secret set COLLIE_RELEASE_KEY --env release < collie-release.key` で新しい秘密鍵を入れ、ファイルはオフラインの場所に保管するか削除してください。古い公開鍵を `release.pub` と `get.sh` から消して、次のリリースを出します。このリリースは新しい鍵だけで署名されます。secret が `release.pub` と合わなければ、ワークフローは公開の前に止まります。

v0.7.10 までは、鍵はリポジトリの secret `COLLIE_SIGNING_KEY` でした。ワークフローはもう読みませんが、どのワークフローからでも読めるので削除してください。

## 注意点

- GHCR は、`collie-agent-base` パッケージを初回に非公開で作ることがあります。その状態ではサーバが pull できないので、パッケージの設定で公開に変えてください。
- 承認は 7 日以内にしてください。ビルドしたファイルはその間だけ残り、それを過ぎると署名のジョブが失敗します。そのときは新しく実行し直してください。
- サーバが信頼するのは、動いている版の `release.pub` にある鍵です。手順 2 のリリースを飛ばしたサーバは、手順 3 より後のリリースを検証できません。新しいビルドを手動で入れてください。
- インストーラは main の `get.sh` を使い、最新のリリースを入れます。古い鍵を消す変更は、手順 3 のリリースを開始する直前にマージしてください。そのリリースが出るまでは、新しくインストールしても最新のリリースを検証できません。出たあとは、古い鍵で署名されたリリースは `--version` で指定してもインストールできません。
