# AWS SSO で Amazon Bedrock を使う

[English](aws-sso.md) | **日本語** · [← README](../README.ja.md)

AWS に IAM Identity Center でサインインしている（`aws sso login` を使っている）なら、Collie の Bedrock アカウントも同じ方法で、ブラウザからサインインできます。サインイン情報は Collie がサーバに保管し、エージェントには 1 つの AWS アカウントとロールの短期間の認証情報だけを渡します。何をどこに保管するかは [セキュリティ](security.ja.md#aws-sso-のサインイン) にあります。

## AWS の管理者がすること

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
2. どのくらいの間隔でサインインし直してもらうかを決めます。これを決めるのは IAM Identity Center のユーザーインタラクティブセッションの期間です（設定 → 認証 → セッション期間。既定は 8 時間で、最長 90 日）。そのセッションが続くあいだ、Collie はエージェントが認証情報を必要とするたびにサインインを自動で更新します。
3. 許可セット自体のセッション期間（1〜12 時間）は、ロールの認証情報 1 回分の有効期間です。期限の前に Collie が新しいものを取得するので、使う人が意識することはありません。ただし、IAM Identity Center でアクセス権を外したりセッションを終わらせたりしたあとも、エージェントはこの期間までは動き続けます。短く（既定の 1 時間に）しておいてください。

## Collie ですること

1. アカウント → **エージェントのアカウント** → **アカウントを追加** → **Bedrock** → **AWS SSO** を選びます。
2. SSO のスタート URL、SSO のリージョン、AWS アカウント ID、ロール（許可セット）の名前と、Claude Code が Bedrock を呼び出す AWS のリージョンを入力します。`~/.aws/config` にこのためのプロファイルがあれば、`[sso-session]` のブロックと一緒に **~/.aws/config から入力** に貼り付けると埋まります。
3. **AWS でサインイン** を押して AWS のサインインページを開き、Collie と同じコードが表示されていることを確かめてから、アクセスを許可します。そのあと Collie がアカウントとロールを確認し、AWS が拒否した場合はそう表示します。
4. あとはほかのアカウントと同じように、既定にするか、プロジェクト → 設定 → **Claude アカウント** でプロジェクトごとに選びます。
5. 動いているか確かめます: そのアカウントを使うプロジェクトのセッションでメッセージを送ると、エージェントが Bedrock 経由で答えます。

## サインインが切れたとき

IAM Identity Center のセッションが終わると、Collie はそのアカウントを **要サインイン** にし、通知をオンにしている端末に通知を送ります。Bedrock を使うセッションは、サインインし直すよう伝えるメッセージを出して止まります。アカウント → **エージェントのアカウント** でそのアカウントの **再サインイン** を押してください。次のメッセージから会話を続けられます。

## 補足

- 許可リスト方式のプロジェクトでも、アカウントのリージョンの Bedrock には、Claude 自身のサービスと同じくリストに加えなくても接続できます。IAM Identity Center へのサインインは Collie がサーバから行うので、`oidc.<SSO のリージョン>.amazonaws.com` と `portal.sso.<SSO のリージョン>.amazonaws.com` に接続できる必要があるのはサーバで、コンテナではありません。
- 認証情報を受け取るのは Collie のエージェントだけです。プロジェクトの Terminal で自分で `claude` や AWS CLI を動かしても、このアカウントの AWS のサインインは使われません。
