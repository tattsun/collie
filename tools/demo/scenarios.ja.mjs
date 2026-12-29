// The Japanese of the texts in scenarios.mjs, for the user manual's
// Japanese screenshots: fake-claude answers in Japanese when it is asked in
// Japanese. Keys are the English texts, as in the UI's translations;
// what has no entry stays in English (code, commands, file names).
export function japanese(devPort) {
  return {
    // ---- recipe-box: a request with a masked part ----
    'The build is ready. A call to the deploy hook publishes it.': 'ビルドできました。デプロイ用の URL を呼ぶと公開されます。',
    'Publish the recipe site': 'レシピのサイトを公開',

    // ---- recipe-box: the search box ----
    'The list is drawn by renderList in src/app.js, and ingredients are an array in recipes.js. If the filter is a pure function outside the DOM code it is easy to test.':
      '一覧は src/app.js の renderList が描いていて、材料は recipes.js の配列。絞り込みを DOM の外の純粋な関数にすればテストしやすい。',
    'Let me look at how the list is rendered and what a recipe looks like.': '一覧の描き方と、レシピのデータの形を確かめます。',
    "I'll put the filter in `src/filter.js` (matching titles and ingredients) and re-render the list on every keystroke.":
      '絞り込みは `src/filter.js` に置き (料理名と材料に一致)、入力のたびに一覧を描き直します。',
    'Added tests — running them now.': 'テストを足しました。実行します。',
    'Run the test suite': 'テストを実行',
    'All 4 pass. Starting the dev server to check it on a phone-sized screen.': '4 件とも通りました。スマホの幅で確かめるため、開発サーバーを起動します。',
    'Start the dev server': '開発サーバーを起動',
    'The recipe list with the new search box (390px wide)': '検索ボックスを付けたレシピ一覧 (幅 390px)',
    'A: before typing': 'A: 入力する前',
    'B: "tomato" (matches ingredients too)': 'B: 「tomato」(材料にも一致)',
    [[
      'The recipe list now has a search box.',
      '',
      '- Matches recipe titles **and ingredients**; several words narrow it down (AND)',
      '- Filters as you type, and says "No recipes found" when nothing matches',
      '- The filter is a pure function in `src/filter.js`, with 4 tests in `test/filter.test.js`',
      '',
      `The dev server is still running on port ${devPort} (**Preview** tab), and the diff is in **Changes**.`,
    ].join('\n')]: [
      'レシピ一覧に検索ボックスを付けました。',
      '',
      '- 料理名と**材料**の両方から探します。語を複数入れると絞り込みます (AND)',
      '- 入力に合わせて絞り込み、一致しないときは「No recipes found」と出します',
      '- 絞り込みは `src/filter.js` の純粋な関数で、`test/filter.test.js` にテストが 4 件あります',
      '',
      `開発サーバーはポート ${devPort} で動いたままです (**プレビュー** タブ)。差分は **変更** タブで見られます。`,
    ].join('\n'),

    // ---- recipe-box: dark mode ----
    'Two quick questions before I start.': '始める前に 2 つ確認させてください。',
    'How should dark mode be switched on?': 'ダークモードはどうやって切り替えますか?',
    Switching: '切り替え',
    'Follow the OS': 'OS に合わせる',
    'prefers-color-scheme only, no button': 'prefers-color-scheme だけで、ボタンは置かない',
    'Toggle button': '切り替えボタン',
    'A button in the header; the choice is remembered': 'ヘッダーにボタンを置き、選んだほうを覚えておく',
    Both: '両方',
    'Follow the OS by default, the button overrides it': 'ふだんは OS に合わせ、ボタンで上書きできる',
    'Which palette for the cards?': 'カードの配色はどうしますか?',
    Palette: '配色',
    'Warm, just darker': '暖かみを残して暗く',
    'Keep the beige tones, darkened': 'ベージュ系の色合いのまま暗くする',
    'Neutral grays': '落ち着いたグレー',
    'Quieter, gray-based cards': 'グレーを基調にした控えめなカード',
    'Got it — going with that.': 'わかりました。それで進めます。',

    // ---- shop-api: idempotent webhooks ----
    'Stripe resends the same event.id after a timeout or a 5xx. Record processed ids and reject duplicates in the same transaction as the order update.':
      'Stripe はタイムアウトや 5xx のあと、同じ event.id を送り直してくる。処理した id を記録して、注文の更新と同じトランザクションで重複をはじけばいい。',
    'Let me find the webhook handler.': 'Webhook のハンドラを探します。',
    'Stripe redelivers an event with the same `event.id` when we answer slowly, so I will record handled ids in `processed_events` and skip duplicates inside the same transaction as the order update.':
      '応答が遅いと、Stripe は同じ `event.id` のイベントを送り直します。処理した id を `processed_events` に記録し、注文の更新と同じトランザクションの中で重複を読み飛ばすようにします。',
    'Run the webhook tests': 'Webhook のテストを実行',

    // ---- blog: pagination ----
    'Looking for why page 2 onwards comes out empty.': '2 ページ目から空になる原因を調べます。',
    "`slice`'s second argument is an end index, not a count, so page 2 is `slice(10, 10)` — always empty.":
      '`slice` の 2 つ目の引数は件数ではなく終わりの位置なので、2 ページ目は `slice(10, 10)` になり、いつも空でした。',
    'Fixed: every page now shows its 10 posts.': '直しました。どのページにも 10 件ずつ出ます。',

    // ---- the manual's extras ----
    'Commit the changes': '変更をコミット',
    'Committed to this session’s branch. The **Changes** tab shows the commit and the diff.': 'このセッションのブランチにコミットしました。**変更** タブでコミットと差分を見られます。',
    [[
      'Two sessions in **recipe-box** are waiting for you:',
      '',
      '- **Add a search box** asks to run `npm test`. Approve it in the session and it carries on.',
      '- **Dark mode** has two questions: how to switch it on, and which colors to use.',
      '',
      '**Make Stripe webhooks idempotent** (shop-api) is still running its tests, and **Fix empty pages after page 1** (blog) is done.',
    ].join('\n')]: [
      '**recipe-box** の 2 つのセッションがあなたを待っています。',
      '',
      '- **検索ボックスを付ける**: `npm test` を実行してよいか聞いています。セッションで許可すると先へ進みます。',
      '- **ダークモード**: 切り替え方と配色について、質問が 2 つあります。',
      '',
      'shop-api の **Stripe の Webhook を冪等にする** はテストを実行中で、blog の **2 ページ目から空になるのを直す** は終わっています。',
    ].join('\n'),
    'Add an RSS feed': 'RSS フィードを追加',
    'Add an RSS feed at /rss.xml with the 20 latest posts (title, link, date and summary), and link it from the <head> of every page. Build the site to check it.':
      '/rss.xml に、新しい記事 20 件 (タイトル、リンク、日付、要約) の RSS フィードを追加し、すべてのページの <head> からリンクしてください。最後にサイトをビルドして確かめてください。',
    'I started **Add an RSS feed** in blog. It works on a branch of its own, and if it needs an approval, the request comes to you.':
      'blog で **RSS フィードを追加** を始めました。専用のブランチで作業し、承認が必要になったときは、その依頼があなたに届きます。',
    'I’ll generate the feed with `@astrojs/rss`, from the same posts the list pages load.': '一覧ページと同じ記事から、`@astrojs/rss` でフィードを作ります。',
    'Build the site': 'サイトをビルド',
    '(demo) Sure.': '(デモ) わかりました。',

    // ---- the landing page's extras (lp.mjs) ----
    'Staging runs Postgres 16.4 (db.tf). A major upgrade needs the engine version, a parameter group of the new family, and allow_major_version_upgrade.':
      'ステージングは Postgres 16.4 (db.tf)。メジャーアップグレードには、エンジンのバージョン、新しいファミリーのパラメータグループ、allow_major_version_upgrade が要る。',
    'Staging’s database is defined in `db.tf`.': 'ステージングのデータベースは `db.tf` にあります。',
    'Bumped the engine to 17.2 with a parameter group for it. Now a plan, to see what would change in staging. It applies nothing.':
      'エンジンを 17.2 に上げ、それ用のパラメータグループにしました。ステージングで何が変わるか、プランで確かめます。適用はしません。',
    'Plan the upgrade of staging (applies nothing)': 'ステージングのアップグレードをプラン (適用しない)',
    'The plan adds the new parameter group and upgrades the instance in place. Say the word and I’ll apply it.':
      'プランでは、新しいパラメータグループを追加し、インスタンスをその場でアップグレードします。よければ適用します。',
    'The public routes are registered in main.go. A token bucket per API key, as middleware; 429 with Retry-After when it is empty.':
      '公開ルートは main.go で登録している。API キーごとのトークンバケットをミドルウェアにして、空なら Retry-After 付きの 429。',
    'I’ll put a token bucket per API key in front of the public routes, answering 429 with `Retry-After` when it runs dry.':
      '公開ルートの手前に API キーごとのトークンバケットを置き、使い切ったら `Retry-After` 付きの 429 を返します。',
    'Run the rate limiter tests': 'レート制限のテストを実行',
    'I drew three directions for the recipe card, with the same recipes in each so they are easy to compare.':
      'レシピカードのデザインを 3 案作りました。比べやすいよう、どれも同じレシピで描いています。',
    'Three directions for the recipe card': 'レシピカードのデザイン 3 案',
    'A, B and C with the same recipes': '同じレシピで描いた A・B・C',
    [[
      '- **A: Photo first** puts a big picture on top; best when every recipe has a photo.',
      '- **B: Compact list** fits about twice as many recipes on a phone screen.',
      '- **C: Ingredients up front** shows the ingredients as chips, which goes well with the new search.',
      '',
      'Which one should I build? I can also mix them, say B’s size with C’s chips.',
    ].join('\n')]: [
      '- **A: 写真が主役**: 上に大きな写真。どのレシピにも写真があるなら一番映えます。',
      '- **B: コンパクトな一覧**: スマホの画面におよそ 2 倍のレシピが並びます。',
      '- **C: 材料が先**: 材料をチップで見せます。新しい検索と相性がよいです。',
      '',
      'どれで作りましょうか? B の大きさに C のチップ、のように組み合わせることもできます。',
    ].join('\n'),
    'Checking the modules for updates.': 'モジュールの更新を確かめます。',
    'List modules with updates': '更新のあるモジュールを一覧',
    'Update stripe-go and run the tests': 'stripe-go を更新してテストを実行',
    'One update: **stripe-go v82.1.0 → v82.3.0** (bug fixes only). Updated it and all tests pass; it is on this run’s branch, ready for review in **Changes**.':
      '更新は 1 つ: **stripe-go v82.1.0 → v82.3.0** (バグ修正のみ)。更新してテストはすべて通りました。この実行のブランチにあり、**変更** タブで確認できます。',
    'I will. After each run you’ll find here what it did, and whether you need to do anything.':
      'わかりました。実行のたびに、何をしたかと、あなたの対応が要るかをここでお伝えします。',
    [[
      'The weekly dependency check is done:',
      '',
      '- **stripe-go** went from v82.1.0 to v82.3.0, with bug fixes only.',
      '- All tests pass. The update is on the run’s own branch.',
      '',
      'Shall I have it open a pull request?',
    ].join('\n')]: [
      '依存パッケージの週次チェックが終わりました。',
      '',
      '- **stripe-go** を v82.1.0 から v82.3.0 に更新しました。バグ修正だけの版です。',
      '- テストはすべて通りました。更新はこの実行のブランチにあります。',
      '',
      'プルリクエストを出してもらいましょうか？',
    ].join('\n'),
    [[
      'Three sessions are waiting for you:',
      '',
      '- **Add a search box** (recipe-box) asks to run `npm test`.',
      '- **Dark mode** (recipe-box) has two questions about how it should switch and look.',
      '- **Upgrade staging to Postgres 17** (infra) wants to run `terraform plan`. It only previews the change.',
      '',
      'In shop-api, **Make Stripe webhooks idempotent** and **Rate-limit the public API** are running their tests. **Fix empty pages after page 1** (blog) is done.',
    ].join('\n')]: [
      '3 つのセッションがあなたを待っています。',
      '',
      '- **検索ボックスを付ける** (recipe-box): `npm test` を実行してよいか聞いています。',
      '- **ダークモード** (recipe-box): 切り替え方と見た目について、質問が 2 つあります。',
      '- **ステージングを Postgres 17 に上げる** (infra): `terraform plan` を実行したがっています。変更を確かめるだけです。',
      '',
      'shop-api では **Stripe の Webhook を冪等にする** と **公開 API にレート制限を付ける** がテストを実行中です。blog の **2 ページ目から空になるのを直す** は終わっています。',
    ].join('\n'),
    'I started **Add an RSS feed** in blog, on a branch of its own. If it needs an approval, the request comes to you.':
      'blog で **RSS フィードを追加** を始めました。専用のブランチで作業し、承認が必要になったときは、その依頼があなたに届きます。',
  }
}
