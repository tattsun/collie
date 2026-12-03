# Amazon Bedrock with AWS SSO

**English** | [日本語](aws-sso.ja.md) · [← README](../README.md)

If you sign in to AWS with IAM Identity Center (`aws sso login`), a Bedrock account in Collie can sign in the same way, from the browser. Collie keeps the sign-in on the server and gives your agents only short-lived credentials for one AWS account and role. [Security](security.md#aws-sso-sign-ins) says what is stored where.

## For the AWS administrator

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
2. Decide how often people sign in again. That is IAM Identity Center's session duration for user interactive sessions (Settings → Authentication → Session duration; 8 hours by default, up to 90 days). Until that session ends, Collie renews the sign-in by itself whenever agents need credentials.
3. The permission set's own session duration (1 to 12 hours) is how long each set of role credentials lasts. Collie fetches new ones before they expire, so people don't notice it. It does set how long agents keep working after someone's access is removed or their session is ended in IAM Identity Center, so keep it short (1 hour, the default).

## In Collie

1. Account → **Agent accounts** → **Add account** → **Bedrock** → **AWS SSO**.
2. Fill in the SSO start URL, the SSO region, the AWS account ID and the role (permission set) name, and the AWS region Claude Code calls Bedrock in. If you have a profile for this in `~/.aws/config`, paste it (with its `[sso-session]` block) under **Fill in from ~/.aws/config**.
3. Press **Sign in with AWS**, open the AWS sign-in page, check that it shows the same code as Collie, and allow access. Collie checks the account and role right after, and says so if AWS refuses them.
4. Pick the account for your projects as usual: make it the default, or choose it in Project → Settings → **Claude account**.
5. Check it works: send a message in a session of a project that uses the account. The agent answers through Bedrock.

## When the sign-in ends

When the IAM Identity Center session ends, Collie marks the account **Sign-in needed**, and you get a notification on the devices where you turned notifications on. Sessions that need Bedrock then stop with a message saying to sign in again. Press **Sign in again** on the account under Account → **Agent accounts**. Your next message continues the conversation.

## Notes

- Projects on a network allowlist reach Bedrock in your account's region without adding it to the list, as they do Claude's own services. Collie signs in to IAM Identity Center from the server, so the server needs to reach `oidc.<SSO region>.amazonaws.com` and `portal.sso.<SSO region>.amazonaws.com`; containers don't.
- Only Collie's agents get the credentials. Running `claude` or the AWS CLI yourself in a project's Terminal doesn't use this account's AWS sign-in.
