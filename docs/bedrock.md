# Amazon Bedrock: signing in to AWS

**English** | [日本語](bedrock.ja.md) · [← README](../README.md)

A Bedrock account in Collie can use a Bedrock API key or access keys, or sign in to AWS from the browser the way the AWS CLI does. With a sign-in, Collie keeps it on the server and gives your agents only short-lived credentials for one role. [Security](security.md#aws-sign-ins) says what is stored where.

![Diagram: how sessions get AWS credentials for Bedrock. 1: in your browser, you press Sign in with AWS and sign in on AWS's page (AWS SSO or aws login). 2: Collie, on the server, keeps the sign-in and renews it with AWS. 3: Claude Code, in your container, asks Collie through its tool socket. 4: it gets short-lived credentials for one role only. 5: Claude Code calls Amazon Bedrock with them.](manual/images/bedrock-signin.svg)

Which way to use:

- Your company signs you in to AWS with IAM Identity Center (`aws sso login`): [AWS SSO](#with-iam-identity-center-aws-sso). The administrator sets how long a sign-in lasts, up to 90 days.
- You sign in to the AWS console as an IAM user or a role, and use `aws login` for the CLI: [aws login](#with-aws-login). A sign-in lasts 12 hours unless an administrator raises it.
- Neither, or you want nothing to renew: a Bedrock API key. Keep it like a password; whoever has it can use Bedrock until it expires or is deleted.

## With IAM Identity Center (AWS SSO)

### For the AWS administrator

1. Create a permission set for Claude Code that allows Bedrock and nothing else, and assign it to the people (or a group) in the AWS account that pays for Bedrock. Don't reuse a broader permission set such as AdministratorAccess: every agent session gets credentials for the role you choose here. Claude Code needs:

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

   If the account hasn't used Anthropic models on Bedrock before, also see the Marketplace permissions in [Claude Code's IAM configuration](https://code.claude.com/docs/en/amazon-bedrock#iam-configuration).
2. Decide how often people sign in again. That is IAM Identity Center's session duration for user interactive sessions (Settings → Authentication → Session duration; 8 hours by default, up to 90 days). Until that session ends, Collie renews the sign-in by itself.
3. The permission set's own session duration (1 to 12 hours) is how long each set of role credentials lasts. Collie fetches new ones before they expire, so people don't notice it. It does set how long agents keep working after someone's access is removed or their session is ended in IAM Identity Center, so keep it short (1 hour, the default).

### In Collie

1. **Settings** → **Agent accounts** → **Claude Code** → **Add another account** (**Add a Claude account**, if you have none) → **Use Amazon Bedrock** → **AWS SSO**.
2. Fill in the SSO start URL, the SSO region, the AWS account ID and the role (permission set) name, and the AWS region Claude Code calls Bedrock in. If you have a profile for this in `~/.aws/config`, paste it (with its `[sso-session]` block) under **Fill in from ~/.aws/config**.
3. Press **Sign in with AWS**. The account is saved, and its row has the rest: open the AWS sign-in page, check that it shows the same code as Collie, and allow access. Collie checks the account and role right after, and says so if AWS refuses them.
4. Pick the account for your projects as usual: choose it under **Which Claude account is used** → **By default**, or in Project → Settings → **Claude account**, or for a whole paddock on the paddock's page.
5. Check it works: send a message in a session of a project that uses the account. The agent answers through Bedrock.

## With aws login

Collie signs in the way `aws login --remote` does, then assumes a role for Bedrock, like a profile with `role_arn` and `source_profile`. For this it uses the client ID AWS made for its own developer tools (`arn:aws:signin:::devtools/cross-device`); AWS hasn't documented this sign-in for other tools. If AWS stops accepting it from Collie, signing in fails with a message that says so. Accounts that use AWS SSO or an API key keep working.

### For the AWS administrator

1. Create a role for Claude Code that allows Bedrock and nothing else (the permissions in [step 1 above](#for-the-aws-administrator)). Its trust policy must let the people's IAM users, or the role they sign in to the console as, assume it. Collie can't assume a role whose trust policy requires MFA. For example, for the IAM user `alice`:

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

2. Let the people sign in to developer tools: attach the AWS managed policy `SignInLocalDevelopmentAccess` to them, or allow `signin:AuthorizeOAuth2Access` and `signin:CreateOAuth2Token`. Anyone who already uses `aws login` has this.
3. Decide how often people sign in again. An IAM user's sign-in lasts 12 hours by default; a role's lasts as long as the role's maximum session duration, often 1 hour. You can set 1 hour to 90 days per user, or per role people sign in to the console as. The value is in seconds and applies to sign-ins from then on. For 7 days:

   ```sh
   aws iam update-login-profile --user-name alice --max-signin-session-duration 604800
   aws iam update-role --role-name ConsoleRole --max-signin-session-duration 604800
   ```

   This covers only sign-ins of developer tools such as `aws login` and Collie. Console sessions in the browser keep their own length. What a longer one costs: whoever gets hold of a sign-in (from the Collie server, or from a computer where someone ran `aws login`) can use it for longer, for everything that user or role can do in AWS, not only Bedrock. About 7 days is a reasonable middle: people sign in once a week.
4. Role credentials last 1 hour: like the AWS CLI, Collie doesn't ask for a length, and AWS's default is an hour (also the most it gives when the sign-in is itself a role). To cut someone off, take away their access to the role: Collie gets no new credentials after that, and the ones already handed out last up to an hour.

### In Collie

1. **Settings** → **Agent accounts** → **Claude Code** → **Add another account** (**Add a Claude account**, if you have none) → **Use Amazon Bedrock** → **aws login**.
2. Fill in the role ARN, the sign-in region (the region of the profile you run `aws login` with) and the AWS region Claude Code calls Bedrock in. Add an external ID or a role session name if the role needs them. Without a session name, Collie names the role session after the IAM user you sign in as (what `${aws:username}` is in a trust policy), or `collie-` and your Collie login name when you sign in as a role. Or paste the profiles from `~/.aws/config` under **Fill in from ~/.aws/config**: the role's profile and each one on the way to the profile with `login_session`, whether through `source_profile` or a `credential_process` that runs `aws configure export-credentials --profile …`.
3. Press **Sign in with AWS**. The account is saved, and its row has the rest: open the AWS sign-in page and sign in as usual. AWS then shows a long code: copy all of it, go back to Collie, paste it and press **Finish sign-in**. Collie checks the role right after, and shows what AWS said if it refuses it (see [below](#when-aws-refuses-the-role)).
4. Pick the account and check it works as in steps 4 and 5 [for AWS SSO](#in-collie).

### When AWS refuses the role

Collie shows AWS's error as it came, in the account's row, and marks the account **Role refused** until the role works. An `AccessDenied` names the identity that asked and the role:

- With "explicit deny", a policy refuses it, for example one that denies requests made without MFA. Collie can't send an MFA code when it assumes the role.
- Otherwise, check the role's trust policy: the principal, the external ID and conditions such as `sts:RoleSessionName`. Collie shows the session name it sent; set another under **More role settings** if the policy expects one.

The server log gets a line for each new refusal with the identity, the sign-in region, the STS endpoint, the role and the session name. It never has credentials.

## When the sign-in ends

While a sign-in lasts, Collie renews it by itself. AWS doesn't tell Collie when a sign-in will end, so Collie expects it to last as long as the account's previous sign-in did. The account's row then shows about when it ends, and you get a notification an hour before, so you can sign in again before agents stop. A first sign-in has no expected end, so there's no notification before it ends. The same goes for a sign-in that is still going after its expected end.

When the sign-in ends, Collie marks the account **Sign-in needed**, and you get a notification on the devices where you turned notifications on. Sessions that need Bedrock then stop with a message saying to sign in again, and scheduled runs that use the account are skipped (not counted as failures) until you do. Press **Sign in again** on the account under **Settings** → **Agent accounts**. Your next message continues the conversation.

## Models and inference profiles

This applies to every Bedrock account, whichever way it signs in.

Claude Code calls each model through a cross-region inference profile, such as `global.anthropic.claude-opus-5-5`. Unless told otherwise, it takes the profile's prefix from the account's AWS region: `us.` for `us-*`, `eu.` for `eu-*`, `apac.` for `ap-*`, and `global.` elsewhere. The role or the API key must be allowed to call that profile. If AWS refuses it, the failed turn says which profile it was.

- To use another prefix, choose it under the account's **Inference profile**. Not every model has every prefix: current models have no `apac.` profiles, and some have no `jp.` ones. If the role may list inference profiles (`bedrock:ListInferenceProfiles`), Claude Code then uses another profile of the same model; if not, the request fails.
- Sessions choose a model by name (Opus, Sonnet, Haiku, Fable). To run a particular inference profile ID or ARN for a name, set it under **Models**, for example `ANTHROPIC_DEFAULT_OPUS_MODEL`. `ANTHROPIC_MODEL` only applies to sessions whose model is Default.
- Collie's list of Claude models is the one your latest Claude session reported, whichever account it used, and on Bedrock it can name models by profile ID (such as `global.anthropic.claude-sonnet-5-5`). When a session, a schedule or your default for new sessions names a model that way in a project whose account isn't Bedrock, Collie runs the same model by Anthropic's name (`claude-sonnet-5-5`). An account with a **Base URL** gets the ID as written.
- With `aws login`, the AWS region is the sign-in region unless you set one. Pasting `~/.aws/config` sets it to the role profile's `region`.

## Notes

- Projects on a network allowlist reach Bedrock in your account's region without adding it to the list, as they do Claude's own services. Collie signs in from the server, so the server needs to reach AWS; containers don't. With AWS SSO that is `oidc.<SSO region>.amazonaws.com` and `portal.sso.<SSO region>.amazonaws.com`; with `aws login`, `<sign-in region>.signin.aws.amazon.com` and `sts.<AWS region>.amazonaws.com` (the region Claude Code calls Bedrock in, as the AWS CLI calls STS in the profile's region).
- Only Collie's agents get the credentials. Running `claude` or the AWS CLI yourself in a project's Terminal doesn't use this account's AWS sign-in.
