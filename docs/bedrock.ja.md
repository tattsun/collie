# Amazon Bedrock: AWS へのサインイン

[English](bedrock.md) | **日本語** · [← README](../README.ja.md)

Collie の Bedrock アカウントは、Bedrock の API キーやアクセスキーのほか、AWS CLI と同じようにブラウザから AWS にサインインして使えます。サインインする場合、サインイン情報は Collie がサーバに保管し、エージェントには 1 つのロールの短期間の認証情報だけを渡します。何をどこに保管するかは [セキュリティ](security.ja.md#aws-のサインイン) にあります。

![図: セッションが Bedrock 用の AWS 認証情報を得るしくみ。1: ブラウザで「AWS でサインイン」を押し、AWS のページでサインインします（AWS SSO か aws login）。2: サーバの Collie がサインインを保管し、AWS で更新します。3: コンテナの Claude Code が、ツールソケットで Collie に頼みます。4: Collie は 1 つのロールの短期間の認証情報だけを返します。5: Claude Code はそれで Amazon Bedrock を呼びます。](manual/images/bedrock-signin.ja.svg)

どれを使うか:

- 会社で IAM Identity Center を使って AWS にサインインしている（`aws sso login`）: [AWS SSO](#iam-identity-centeraws-ssoで使う)。サインインが続く期間は管理者が決め、最長 90 日です。
- AWS のコンソールに IAM ユーザーかロールでサインインし、CLI では `aws login` を使っている: [aws login](#aws-login-で使う)。管理者が延ばさない限り、サインインは 12 時間で切れます。
- どちらでもない、または更新の手間をなくしたい: Bedrock の API キー。パスワードと同じように扱ってください。持っている人は、期限が切れるか削除されるまで Bedrock を使えます。

## IAM Identity Center（AWS SSO）で使う

### AWS の管理者がすること

1. Claude Code 用に、Bedrock だけを許可する許可セットを作り、Bedrock の費用を払う AWS アカウントで、使う人（またはグループ）に割り当てます。AdministratorAccess のような広い許可セットは使い回さないでください。ここで選んだロールの認証情報が、エージェントのすべてのセッションに渡ります。Claude Code に必要なのは次の権限です。

   ```json
   {
     "Version": "2012-10-17",
     "Statement": [
       {
         "Effect": "Allow",
         "Action": [
           "bedrock:InvokeModel",
           "bedrock:InvokeModelWithResponseStream",
           "bedrock:ListInferenceProfiles",
           "bedrock:GetInferenceProfile"
         ],
         "Resource": [
           "arn:aws:bedrock:*:*:inference-profile/*",
           "arn:aws:bedrock:*:*:application-inference-profile/*",
           "arn:aws:bedrock:*:*:foundation-model/*"
         ]
       }
     ]
   }
   ```

   そのアカウントで Bedrock の Anthropic のモデルをまだ使ったことがなければ、[Claude Code の IAM の設定](https://code.claude.com/docs/en/amazon-bedrock#iam-configuration) にある Marketplace の権限も確認してください。
2. どのくらいの間隔でサインインし直してもらうかを決めます。これを決めるのは IAM Identity Center のユーザーインタラクティブセッションの期間です（設定 → 認証 → セッション期間。既定は 8 時間で、最長 90 日）。そのセッションが続くあいだ、Collie はサインインを自動で更新します。
3. 許可セット自体のセッション期間（1〜12 時間）は、ロールの認証情報 1 回分の有効期間です。期限の前に Collie が新しいものを取得するので、使う人が意識することはありません。ただし、IAM Identity Center でアクセス権を外したりセッションを終わらせたりしたあとも、エージェントはこの期間までは動き続けます。短く（既定の 1 時間に）しておいてください。

### Collie ですること

1. **設定** → **エージェントのアカウント** → **Claude Code** → **別のアカウントを追加**（まだ 1 つもなければ **Claude アカウントを追加**）→ **Amazon Bedrock を使う** → **AWS SSO** を選びます。
2. SSO のスタート URL、SSO のリージョン、AWS アカウント ID、ロール（許可セット）の名前と、Claude Code が Bedrock を呼び出す AWS のリージョンを入力します。`~/.aws/config` にこのためのプロファイルがあれば、`[sso-session]` のブロックと一緒に **~/.aws/config から入力** に貼り付けると埋まります。
3. **AWS でサインイン** を押します。アカウントが保存され、その行に続きの手順が出ます。AWS のサインインページを開き、Collie と同じコードが表示されていることを確かめてから、アクセスを許可します。そのあと Collie がアカウントとロールを確認し、AWS が拒否した場合はそう表示します。
4. あとはほかのアカウントと同じように、**Claude のどのアカウントを使うか** の **ふだん** で選ぶか、プロジェクト → 設定 → **Claude アカウント** でプロジェクトごとに選びます。パドックのページで、パドック全体に選ぶこともできます。
5. 動いているか確かめます: そのアカウントを使うプロジェクトのセッションでメッセージを送ると、エージェントが Bedrock 経由で答えます。

## aws login で使う

Collie は `aws login --remote` と同じ方法でサインインし、`role_arn` と `source_profile` を書いたプロファイルと同じように、Bedrock 用のロールを引き受けます。そのために、AWS が自社の開発者ツール向けに用意したクライアント ID（`arn:aws:signin:::devtools/cross-device`）を使います。AWS はこのサインインをほかのツール向けには公開していません。AWS が Collie からのサインインを受け付けなくなった場合は、サインインがそう伝えるメッセージとともに失敗します。AWS SSO や API キーのアカウントはそのまま使えます。

### AWS の管理者がすること

1. Claude Code 用に、Bedrock だけを許可するロールを作ります（権限は [上の手順 1](#aws-の管理者がすること) と同じです）。信頼ポリシーでは、使う人の IAM ユーザー、またはその人がコンソールにサインインするときのロールが、このロールを引き受けられるようにします。信頼ポリシーで MFA を必須にしているロールは、Collie からは引き受けられません。たとえば IAM ユーザー `alice` なら次のとおりです。

   ```json
   {
     "Version": "2012-10-17",
     "Statement": [
       {
         "Effect": "Allow",
         "Principal": { "AWS": "arn:aws:iam::123456789012:user/alice" },
         "Action": "sts:AssumeRole"
       }
     ]
   }
   ```

2. 使う人が開発者ツールにサインインできるようにします。AWS 管理ポリシー `SignInLocalDevelopmentAccess` をアタッチするか、`signin:AuthorizeOAuth2Access` と `signin:CreateOAuth2Token` を許可します。すでに `aws login` を使っている人には付いています。
3. どのくらいの間隔でサインインし直してもらうかを決めます。IAM ユーザーのサインインは既定で 12 時間、ロールのサインインはそのロールの最大セッション期間（多くは 1 時間）で切れます。ユーザーごと、またはコンソールにサインインするときのロールごとに、1 時間〜90 日に設定できます。値は秒で、設定したあとのサインインから効きます。7 日にするなら次のとおりです。

   ```sh
   aws iam update-login-profile --user-name alice --max-signin-session-duration 604800
   aws iam update-role --role-name ConsoleRole --max-signin-session-duration 604800
   ```

   この設定が効くのは、`aws login` や Collie のような開発者ツールのサインインだけです。ブラウザでのコンソールのセッションの長さは変わりません。長くする代わりに、サインインを手に入れた人（Collie のサーバから、または誰かが `aws login` を実行したパソコンから）は、それを長く使えます。使えるのは Bedrock だけでなく、そのユーザーやロールが AWS でできることすべてです。7 日程度（週に 1 回サインインし直す）がほどよいところです。
4. ロールの認証情報は 1 時間有効です。Collie は AWS CLI と同じく期間を指定せず、AWS の既定が 1 時間です（サインイン自体がロールのとき、AWS が出す最長の期間でもあります）。ある人を止めるには、そのロールへのアクセス権を外します。Collie はそのあと新しい認証情報を取得できず、すでに渡したものは最長 1 時間で切れます。

### Collie ですること

1. **設定** → **エージェントのアカウント** → **Claude Code** → **別のアカウントを追加**（まだ 1 つもなければ **Claude アカウントを追加**）→ **Amazon Bedrock を使う** → **aws login** を選びます。
2. ロールの ARN、サインインのリージョン（`aws login` を実行するプロファイルの region）と、Claude Code が Bedrock を呼び出す AWS のリージョンを入力します。ロールが外部 ID やロールのセッション名を求めるなら、それも入力します。セッション名を入れなければ、Collie はサインインした IAM ユーザーの名前（信頼ポリシーの `${aws:username}` と同じ値）を使います。ロールでサインインした場合は、`collie-` に Collie のログイン名を付けた名前です。`~/.aws/config` のプロファイルを **~/.aws/config から入力** に貼り付けても埋まります。ロールのプロファイルから `login_session` のあるプロファイルまで、間にあるものも含めて貼り付けてください（`source_profile` でも、`aws configure export-credentials --profile …` を実行する `credential_process` でもたどります）。
3. **AWS でサインイン** を押します。アカウントが保存され、その行に続きの手順が出ます。AWS のサインインページを開き、いつもどおりサインインします。AWS が長いコードを表示するので、全体をコピーして Collie に戻って貼り付け、**サインインを完了** を押します。そのあと Collie がロールを確認し、AWS が拒否した場合は AWS のメッセージを表示します（[下](#aws-がロールを拒否したとき) を参照）。
4. アカウントの選び方と動作の確認は、[AWS SSO](#collie-ですること) の手順 4 と 5 と同じです。

### AWS がロールを拒否したとき

Collie は AWS のエラーをそのまま、アカウントの行に表示します。ロールが使えるようになるまで、アカウントには **ロール拒否** と出ます。`AccessDenied` には、引き受けようとした ID とロールが書かれています。

- 「explicit deny」とあれば、ポリシーが明示的に拒否しています。たとえば MFA なしのリクエストを拒否するポリシーです。Collie はロールを引き受けるときに MFA のコードを送れません。
- それ以外なら、ロールの信頼ポリシーを確認してください: プリンシパル、外部 ID、`sts:RoleSessionName` などの条件。Collie は送ったセッション名を表示します。ポリシーが別の名前を求めるなら、**ロールのその他の設定** で設定します。

サーバのログには、拒否の内容が変わるたびに、ID、サインインのリージョン、STS のエンドポイント、ロール、セッション名を書いた行が残ります。認証情報は書きません。

## サインインが切れたとき

サインインが続くあいだ、Collie はそれを自動で更新します。サインインがいつ切れるかを AWS は Collie に知らせないので、Collie は前回のサインインと同じ長さだけ続くと見込みます。アカウントの行にはそのおおよその時刻が表示され、その 1 時間前に通知が届くので、エージェントが止まる前にサインインし直せます。最初のサインインには見込みがないので、切れる前の通知もありません。見込みの時刻を過ぎても続いているサインインも同じです。

サインインが切れると、Collie はそのアカウントを **要サインイン** にし、通知をオンにしている端末に通知を送ります。Bedrock を使うセッションは、サインインし直すよう伝えるメッセージを出して止まり、そのアカウントを使うスケジュール実行は、サインインし直すまでスキップされます（失敗には数えません）。**設定** → **エージェントのアカウント** でそのアカウントの **再サインイン** を押してください。次のメッセージから会話を続けられます。

## モデルと推論プロファイル

サインインの方法によらず、Bedrock のアカウントすべてに当てはまります。

Claude Code は、`global.anthropic.claude-opus-5-5` のようなクロスリージョン推論プロファイルを通してモデルを呼び出します。指定しなければ、プロファイルの接頭辞はアカウントの AWS のリージョンから決まります: `us-*` なら `us.`、`eu-*` なら `eu.`、`ap-*` なら `apac.`、それ以外は `global.` です。ロールや API キーが、そのプロファイルの呼び出しを許可されている必要があります。AWS が拒否した場合は、失敗したターンにどのプロファイルだったかが表示されます。

- 別の接頭辞を使うには、アカウントの **推論プロファイル** で選びます。すべてのモデルにすべての接頭辞があるわけではありません。現在のモデルには `apac.` のプロファイルがなく、`jp.` がないモデルもあります。ロールが推論プロファイルの一覧を取得できる（`bedrock:ListInferenceProfiles`）なら、Claude Code は同じモデルの別のプロファイルを使います。できなければ、リクエストは失敗します。
- セッションはモデルを名前（Opus、Sonnet、Haiku、Fable）で選びます。名前ごとに特定の推論プロファイルの ID や ARN を使うなら、**モデル** で設定します（たとえば `ANTHROPIC_DEFAULT_OPUS_MODEL`）。`ANTHROPIC_MODEL` が効くのは、モデルが「デフォルト」のセッションだけです。
- Collie のモデルの一覧は、どのアカウントで動いたかによらず、最後に動いた Claude のセッションが報告したものです。Bedrock では、モデルが推論プロファイルの ID（`global.anthropic.claude-sonnet-5-5` など）で並ぶことがあります。Bedrock 以外のアカウントを使うプロジェクトで、セッションや定期実行、新しいセッションの既定がこの形のモデルを指している場合、Collie は同じモデルを Anthropic の名前（`claude-sonnet-5-5`）で動かします。**ベース URL** を設定したアカウントには、書かれたとおりの ID を渡します。
- `aws login` では、AWS のリージョンを入れなければサインインのリージョンになります。`~/.aws/config` を貼り付けると、ロールのプロファイルの `region` が入ります。

## 補足

- 許可リスト方式のプロジェクトでも、アカウントのリージョンの Bedrock には、Claude 自身のサービスと同じくリストに加えなくても接続できます。サインインは Collie がサーバから行うので、AWS に接続できる必要があるのはサーバで、コンテナではありません。AWS SSO なら `oidc.<SSO のリージョン>.amazonaws.com` と `portal.sso.<SSO のリージョン>.amazonaws.com`、`aws login` なら `<サインインのリージョン>.signin.aws.amazon.com` と `sts.<AWS のリージョン>.amazonaws.com`（Claude Code が Bedrock を呼び出すリージョン。AWS CLI もプロファイルのリージョンで STS を呼び出します）です。
- 認証情報を受け取るのは Collie のエージェントだけです。プロジェクトの Terminal で自分で `claude` や AWS CLI を動かしても、このアカウントの AWS のサインインは使われません。
