// Checks what "Fill in from ~/.aws/config" reads out of real-looking AWS
// CLI configs (src/awsConfig.ts; Vite strips its types, as not every Node
// can).
//   node scripts/aws-config-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/awsConfig.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { parseAWSConfig, parseAWSLoginConfig, regionPrefix, deniedProfile } = await import('data:text/javascript,' + encodeURIComponent(code))

const fixture = (name) => fs.readFileSync(path.resolve(import.meta.dirname, 'testdata', name), 'utf8')
const cases = []
const check = (name, fn) => cases.push([name, fn])

check('aws login behind credential_process = aws configure export-credentials', () => {
  assert.deepEqual(parseAWSLoginConfig(fixture('aws-config-credential-process.ini')), {
    roleArn: 'arn:aws:iam::840978215953:role/bedrock-user-global',
    sessionName: 'bedrock-user-<name>',
    signInRegion: 'ap-northeast-1',
    awsRegion: 'ap-northeast-1',
  })
})

check('role straight on the aws login profile', () => {
  const c = parseAWSLoginConfig(`
[profile other]
role_arn = arn:aws:iam::111111111111:role/NotThisOne
source_profile = keys

[profile keys]
aws_access_key_id = AKIA0000000000000000

[profile me]
login_session = arn:aws:iam::123456789012:user/me
region = eu-west-1

[profile bedrock]
role_arn = arn:aws:iam::123456789012:role/BedrockUser
source_profile = me
external_id = ext-1
mfa_serial = arn:aws:iam::123456789012:mfa/me
region = us-west-2
`)
  assert.deepEqual(c, {
    roleArn: 'arn:aws:iam::123456789012:role/BedrockUser',
    externalId: 'ext-1',
    signInRegion: 'eu-west-1',
    awsRegion: 'us-west-2',
    mfa: true,
  })
})

check('a chain through another role is not followed (Collie assumes one role)', () => {
  const c = parseAWSLoginConfig(`
[profile me]
login_session = arn:aws:iam::123456789012:user/me
region = us-east-1

[profile hop]
role_arn = arn:aws:iam::123456789012:role/Hop
source_profile = me

[profile second]
role_arn = arn:aws:iam::123456789012:role/Second
source_profile = hop
`)
  assert.equal(c.roleArn, 'arn:aws:iam::123456789012:role/Hop')
})

check('export-credentials spellings, and loops end', () => {
  for (const cmd of ['aws configure export-credentials --profile=me', 'aws --profile "me" configure export-credentials --format process']) {
    const c = parseAWSLoginConfig(`
[profile me]
login_session = arn:aws:iam::123456789012:user/me
region = ap-south-1
[profile p]
credential_process = ${cmd}
[profile r]
role_arn = arn:aws:iam::123456789012:role/R
source_profile = p
`)
    assert.equal(c.signInRegion, 'ap-south-1', cmd)
  }
  const c = parseAWSLoginConfig(`
[profile a]
source_profile = b
[profile b]
credential_process = aws configure export-credentials --profile a
[profile r]
role_arn = arn:aws:iam::123456789012:role/R
source_profile = a
`)
  assert.equal(c.roleArn, 'arn:aws:iam::123456789012:role/R')
  assert.equal(c.signInRegion, undefined)
})

check('IAM Identity Center profile', () => {
  assert.deepEqual(
    parseAWSConfig(`
[profile bedrock]
sso_session = my-sso
sso_account_id = 123456789012
sso_role_name = BedrockUser
region = us-east-1

[sso-session my-sso]
sso_start_url = https://example.awsapps.com/start/#
sso_region = us-east-2
`),
    { startUrl: 'https://example.awsapps.com/start/#', region: 'us-east-2', accountId: '123456789012', roleName: 'BedrockUser', awsRegion: 'us-east-1' },
  )
})

check('inference profile prefix Claude Code derives from the region', () => {
  for (const [region, want] of [['us-east-1', 'us'], ['eu-central-1', 'eu'], ['ap-northeast-1', 'apac'], ['ca-central-1', 'global'], ['us-gov-west-1', 'us-gov']]) {
    assert.equal(regionPrefix(region), want, region)
  }
})

check('a Bedrock AccessDenied names the inference profile', () => {
  // Shaped after the error of the first real test.
  const text =
    'API Error: 403 {"message":"User: arn:aws:sts::840978215953:assumed-role/bedrock-user-global/bedrock-user-tjt is not authorized to perform: bedrock:InvokeModelWithResponseStream on resource: arn:aws:bedrock:us-east-1:840978215953:inference-profile/us.anthropic.claude-opus-5-5 because no identity-based policy allows the bedrock:InvokeModelWithResponseStream action"}'
  assert.equal(deniedProfile(text), 'us.anthropic.claude-opus-5-5')
  assert.equal(deniedProfile('is not authorized to perform: bedrock:InvokeModel on resource: arn:aws:bedrock:ap-northeast-1::foundation-model/anthropic.claude-opus-5-5'), undefined)
  assert.equal(deniedProfile('API Error: 500 Internal error'), undefined)
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    failed++
    console.error(`FAIL ${name}\n${e.message}\n`)
  }
}
if (failed) process.exit(1)
console.log(`aws-config-check: ${cases.length} cases ok`)
