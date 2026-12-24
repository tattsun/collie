# Contributing

**English** | [日本語](#日本語)

Bug reports, ideas and pull requests are welcome. For anything bigger than a small fix, open an issue first so we can agree on the approach. Security problems go in a private report, not an issue: see [SECURITY.md](SECURITY.md).

## Running it

You need [mise](https://mise.jdx.dev/) and git. mise installs the Go and Node versions the project pins.

```bash
mise trust && mise install
mise run dev            # API on 127.0.0.1:7878, no auth
cd web && npm run dev   # UI on http://localhost:5173
```

Isolated projects need Podman on the machine. Without it, agents run on the host with your own `claude` / `codex` logins.

`mise run test` runs the Go tests (which also check the docs' links), the frontend type check and the translation check. Run it before you send a pull request. GitHub runs it on every pull request too, along with the Go tests under the race detector (the **Test** workflow) and on a Mac (**Test on macOS**). The Mac's can come much later than the rest: GitHub doesn't always have one free, and the workflow is then started again by itself.

## Pull requests

- One change per pull request. Say what it fixes and how you tested it. For UI changes, a screenshot or a short recording helps.
- UI text is English in the code (`t('…')`) with its Japanese in `web/src/locales/ja/`. If you can't write the Japanese, say so in the pull request and it will be added.
- A change to what users see or do updates the matching docs in the same pull request, `docs/<topic>.md` and `docs/<topic>.ja.md` together. The docs only say what the UI and `--help` can't: steps, gotchas and guarantees. If the [user manual](docs/manual/README.md) walks through it, update that chapter too.
- Code written with coding agents is fine. You're responsible for it like for any other code: read it, run it and test it.

## 日本語

バグ報告、アイデア、プルリクエストを歓迎します。小さな修正より大きい変更は、進め方をすり合わせるために先に Issue を立ててください。セキュリティの問題は Issue ではなく非公開で報告してください（[SECURITY.md](SECURITY.md)）。

### 動かし方

[mise](https://mise.jdx.dev/) と git が必要です。Go と Node.js はプロジェクトで固定したバージョンを mise が入れます。

```bash
mise trust && mise install
mise run dev            # API が 127.0.0.1:7878 で起動（認証なし）
cd web && npm run dev   # UI が http://localhost:5173 で起動
```

隔離されたプロジェクトには、そのマシンに Podman が必要です。Podman がなければ、エージェントは自分の `claude` / `codex` のログインでホスト上で動きます。

`mise run test` で Go のテスト（ドキュメントのリンクの確認も含む）、フロントエンドの型チェック、翻訳のチェックが走ります。プルリクエストを送る前に実行してください。プルリクエストごとに GitHub でも、これと、レースディテクタを有効にした Go のテスト（**Test** ワークフロー）、Mac での Go のテスト（**Test on macOS**）が走ります。Mac の結果は、ほかよりずっと遅れることがあります。GitHub の Mac に空きがないことがあり、そのときは自動でやり直します。

### プルリクエスト

- 1 つのプルリクエストには 1 つの変更だけを入れてください。何を直すのか、どう確かめたのかを書いてください。UI の変更なら、スクリーンショットや短い録画があると助かります。
- UI の文言は、コードに英語で書き（`t('…')`）、日本語訳を `web/src/locales/ja/` に入れます。日本語が書けなければ、プルリクエストにそう書いてもらえれば追加します。
- ユーザーから見える動きを変えるときは、同じプルリクエストで対応するドキュメントも直してください。`docs/<topic>.md` と `docs/<topic>.ja.md` は一緒に変えます。ドキュメントには、UI や `--help` ではわからないこと（手順、注意点、保証）だけを書きます。[ユーザーマニュアル](docs/manual/README.ja.md)に手順が載っていれば、その章も直してください。
- コーディングエージェントで書いたコードでもかまいません。ほかのコードと同じく、読んで、動かして、テストしたうえで送ってください。
