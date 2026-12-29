# Releasing

**English** | [日本語](releasing.ja.md) · [← README](../README.md)

For maintainers. Servers update only to releases signed with the project's key, and only the Release workflow signs. Anyone allowed to run workflows, agents included, can start it, but it signs and publishes only after a reviewer approves.

## Once: the release environment

The signing key and the jobs that use it live in the repository's `release` environment. On GitHub, open the repository's Settings → **Environments** → **New environment**:

1. Name it `release` and choose **Configure environment**.
2. Tick **Required reviewers** and add the people who may publish releases.
3. Untick **Prevent self-review** if runs start under a reviewer's own account, for example when an agent starts them with your token. Otherwise nobody can approve those runs.
4. Untick **Allow administrators to bypass configured protection rules**, so every release waits for a reviewer, admins' too.
5. **Save protection rules**.
6. Under **Deployment branches and tags**, choose **Selected branches and tags** → **Add deployment branch or tag rule**, with Ref type **Branch** and the name `main`.

## Once: protect the version tags

The [quick install](setup.md#quick-install) runs the setup scripts of a release's tag as root, and checks the signature of the binary only ([Security](security.md#updates)). A tag moved to another commit after the release would hand new installs other scripts. Open the repository's Settings → **Rules** → **Rulesets** → **New ruleset** → **New tag ruleset**:

1. Name it `v*` and set **Enforcement status** to **Active**.
2. Under **Target tags**, choose **Add target** → **Include by pattern** and enter `v*`. A ruleset without a target protects no tag.
3. Tick **Restrict updates**, **Restrict deletions** and **Block force pushes**, then **Create**.

## Once: the signing key

Create the environment first, then:

```bash
mise run release-key
git add internal/update/release.pub desktop/src-tauri/tauri.conf.json && git commit -m "Add the release signing key"
```

This puts the public key into the source, for Collie and for the desktop apps' updates (`tauri.conf.json`), and the private key into the `release` environment's secret `COLLIE_RELEASE_KEY`. `gh` must be allowed to write the environment's secrets. Keep the private key file it leaves somewhere offline, or delete it, and never commit it.

Don't keep the key as a repository secret: every job of every workflow, on any branch or tag, can read those, older copies of the Release workflow that don't wait for approval included.

Builds without the public key can't verify releases. Install a build made after this commit by hand once.

## Once: the Mac app's signature

Releases carry the [Mac app](desktop.md) as `Collie.dmg`, signed with your Developer ID and notarized by Apple, once the `release` environment has what this takes. Without it, the workflow warns, and the release goes out without the app. You need a membership of the Apple Developer Program and a Mac.

1. Create a **Developer ID Application** certificate, on the Mac, as the team's Account Holder: Xcode → Settings → **Accounts** → your team → **Manage Certificates** → **+** → **Developer ID Application**.
2. In Keychain Access, under **login** → **My Certificates**, right-click the certificate `Developer ID Application: <your name> (<team ID>)` → **Export**, as `DeveloperID.p12` with a password. Its team ID is the one for step 4.
3. In [App Store Connect](https://appstoreconnect.apple.com), open **Users and Access** → **Integrations** → **App Store Connect API** → **Team Keys** (the first time, the Account Holder requests access there), and generate a key with **Developer** access. Download it (`AuthKey_<key ID>.p8`; Apple lets you do this only once) and note the **Issuer ID** above the list.
4. Store them in the environment's secrets. It asks for the `.p12`'s password and checks the file before storing anything:

   ```bash
   mise run release-apple --team <team ID> --issuer <issuer ID> DeveloperID.p12 AuthKey_<key ID>.p8
   ```

5. Keep both files somewhere offline, or delete them, and never commit them.

Only the signing job reads these secrets. The app is built in a job of its own, without any secret, around the release's Collie for the Mac; the signing job checks it carries exactly that before it signs.

## Release notes

Each version comes with notes for the people who use Collie: what they can do now, in plain words. Collie has them built in. It shows them under **Help** → **Release notes**, tells each user what's new the first time they open Collie after an update, and gives them to Home, which can then answer "what's new?". The release on GitHub starts with them, and so does what admins read under **Settings** → **Updates** before they update.

Whoever makes a change that users notice writes its notes, in the same pull request; agents too. They go in `docs/releases/next/`, two files for each change, named after it: `<change>.md` in English and `<change>.ja.md` in Japanese. Each change has files of its own, so sessions working side by side don't edit the same file. Changes users don't notice, such as tests, CI or refactoring, need none.

How to write them:

- A Markdown list, an item for each thing users notice. Start with what it is, in bold, then say what they can do now, with the screens and buttons named as Collie names them: `- **Bedtime mode**: in Settings → Notifications, …`. Details go in sub-items, indented by two spaces.
- No links, images or HTML. The notes are read in Collie, on GitHub and by Home, and a link that works in one of them leads nowhere in another. Name the place in Collie instead.
- What only admins need goes last, under the heading `## For admins` (in the Japanese file, `## 管理者向け`). Collie shows it only to admins; the page under Help and Home have it for everyone.
- Both files say the same things. `mise run test` checks their form.

Before tagging, whoever tags collects them into the version's notes:

```bash
mise run release-notes v0.4.0
```

This writes `docs/releases/v0.4.0.md` and `v0.4.0.ja.md` from `next/` and removes the files it took. Read them through as one version's notes, edit them, and merge them into main. If more changes come in before the tag, run it again: their notes are added below. A version without notes is never announced in Collie.

## What the agent image takes from others

The agent image has GitHub's own build of `gh`, and Node.js and npm from their own releases, each pinned to a version, because Ubuntu's stay years behind. Nothing changes a version by itself: `mise run release-notes`, which you run before each tag, says which have a newer one. Don't hold a release up for it. Take it in with a pull request of its own:

1. Run `mise run update-base gh`, `… node` or `… npm` (or `mise run update-base` for all three). It pins the latest version, for Node.js the latest LTS, with the checksums of its amd64 and arm64 packages. For Node.js and npm it first checks who signed them; for Node.js that takes `gpgv`, which comes with GnuPG.
2. Read the release notes, from the version you had:
   - [gh](https://github.com/cli/cli/releases), for what Collie relies on: `gh auth login` and `gh auth token` (**Sign in with GitHub CLI**), gh's configuration files, which are read-only in containers, and anything new that gh sends or fetches by itself.
   - [Node.js](https://github.com/nodejs/node/blob/main/CHANGELOG.md) and [npm](https://github.com/npm/cli/releases), for what changes for users' projects. A new major version of Node.js makes them rebuild packages with native code, and one of npm changes what it allows: that goes in the release notes. Check that npm supports the pinned Node.js (`engines` in its `package.json`).
3. Build the base with `podman build -t base internal/sandbox/image/base`.
   - For gh, run the tests with the new `gh` first on your `PATH`: they sign in with it, against a stand-in for GitHub.
   - For Node.js and npm, build the agents on top too: `podman build --build-arg BASE=localhost/base internal/sandbox/image`. The build starts each agent once, and fails if one doesn't start.
4. Build [a new base](#a-new-base) on the pull request's branch and record it there.

## A new base

Collie uses only the base recorded in `internal/sandbox/base.pin`: one line with the hash of its definition (`internal/sandbox/image/base/Containerfile`) and the digest of the image. A release pins that digest, and so do builds from source. What a tag in the registry points to doesn't matter. Make a new base when the definition changes (`mise run test` fails until the line is for the new one), and now and then to pick up Ubuntu's updates. An agent can do steps 1 to 3.

1. Push a branch with the changed definition. For Ubuntu's updates alone, push one that is the same as main.
2. Run the workflow on that branch: Actions → **Agent base** → **Run workflow**, or `gh workflow run base.yml --ref <branch>`. It builds the base for amd64 and arm64, publishes it to GHCR (`ghcr.io/<owner>/collie-agent-base`) and prints the line in the run's summary.
3. Put that line into `internal/sandbox/base.pin`, in place of the one there, and open a pull request with a link to the run. Its changes show the old and the new digest.
4. Before you merge it, open the run. The digest must be the one it printed, and between the commit it ran and the pull request, only `base.pin` may differ (`https://github.com/<owner>/<repo>/compare/<the run's commit>..<the pull request's newest commit>`).

The next release pins the new base, and its run's summary names the old and the new digest. Servers get it when they update. Don't delete the package's older versions on GHCR: servers on older releases still pull them.

## Each release

1. Collect the [release notes](#release-notes) and merge them into main. Then release main's newest commit, once its **Test** and **Test on macOS** runs have passed (under Actions): the first runs the same tests as the release, and the release runs none on a Mac. When **Test on macOS** says cancelled, our own Mac may have taken the tests over: then **Our own Mac** must have passed. If neither passed, no Mac has passed the commit: run **Test on macOS** again.
2. Tag that commit and start the workflow, in one go. An agent can do this for you.

   ```bash
   git fetch origin && git tag v0.4.0 origin/main && git push origin v0.4.0 && gh workflow run release.yml -f tag=v0.4.0
   ```

   Merge nothing in between: the run must be of the commit the tag is on. If main has moved on, the run stops at once, before it builds anything. Version tags can't be moved, so release the next version then, and rename the notes (`docs/releases/<tag>.md` and `.ja.md`) to it. Running a run's jobs again is always of the same commit.
3. When the build and the tests have passed, the run waits for a reviewer, and GitHub notifies the reviewers. Check what you are releasing (below), then open the run → **Review deployments** → tick `release` → **Approve and deploy**. This works from a phone browser too.

The workflow checks that the tag is on main, builds for amd64 and arm64 while it runs the tests, and, once both have passed and a reviewer has approved, signs and publishes the release, with `docs/releases/<tag>.md` above GitHub's list of what changed (it warns when there is none). Servers can update to it from then on. The Mac and Windows apps are built meanwhile, and once they are, jobs approved with the release add them: the Mac app signed, the Windows app as it is. Each also adds the update the installed apps take (`latest-darwin.json`, `latest-windows.json`), signed with the release key; pre-releases get none. The run ends then. The release pins the agent image's base recorded in `internal/sandbox/base.pin` ([A new base](#a-new-base)). A tag with a suffix such as `v0.4.0-rc.1` becomes a pre-release, which servers don't update to.

Before you approve, open the run: it is the one place to look.

1. At the top, beside `main`, GitHub shows the commit that runs. The jobs that sign are the ones this commit has in `.github/workflows/release.yml`.
2. Look at everything that changed since the last release, up to that commit. The run's summary links to it, lists what changed in the files that build, sign or publish the release, and says whether the agent image's base did. The link must end in the commit GitHub shows, since the workflow writes the summary itself. By hand it is `https://github.com/<owner>/<repo>/compare/refs/tags/<last tag>...<the commit>`.

Look above all at `.github/workflows/`, `tools/release/`, `tools/desktop-sign/`, `mise.toml` and `internal/sandbox/base.pin`: the signing jobs run the first four with the keys, and the last says what every server's agent image is built on. Anyone who can push to main, agents included, could have put a change there. See [Security](security.md#updates) for the token permissions this relies on.

The workflow builds and signs only the commit the tag pointed to when it started: if the tag is moved meanwhile, it stops.

## Replacing the key

Servers trust the keys in the `release.pub` of the version they run, so a new key first goes out in a release signed with the old one.

1. Make a new key pair on your own machine: `go run ./tools/release keygen -out collie-release.key`. It adds the public key to `internal/update/release.pub`, after the old one, and puts it into `desktop/src-tauri/tauri.conf.json`: the desktop apps trust one key, and the apps of the next release are to trust the new one. Add it to the `keys=` line of `deploy/get.sh` too (`mise run test` checks).
2. Commit the three files and publish one release. It is signed with the old key, which servers and apps trust, and carries the new one.
3. Once your servers run that release, store the new private key: `gh secret set COLLIE_RELEASE_KEY --env release < collie-release.key`, then keep the file offline or delete it. Remove the old public key from `release.pub` and `get.sh`, and publish the next release. It is signed with the new key only. If the secret doesn't match `release.pub`, the workflow stops before publishing.

Up to v0.7.10 the key was the repository secret `COLLIE_SIGNING_KEY`. The workflow no longer reads it, but every workflow could: delete it.

## Gotchas

- If a test fails by chance, re-run the failed jobs: what has been built is kept. GitHub lets you do that once the run has ended, so if the apps are still being built, or the Mac app still waits for a Mac, wait for them, or cancel the run and build them again. Until the tests pass, nobody is asked to approve and nothing is signed.
- GHCR may create the `collie-agent-base` package as private the first time. Servers can't pull it then, and releases stop at `check`: in the package's settings, change its visibility to public.
- GitHub sometimes finds no Mac for a job and gives up on it, after 15 to 40 minutes. The run then asks again for the Mac app, three times in all (`mac-app`, `mac-app-2`, `mac-app-3`), without another approval. GitHub shows such a run as failed even when a later one of them got its Mac: if `mac-sign` succeeded, the app is in the release.
- If the Mac or Windows app fails, the release is already out without it, and the run fails. Until it is added, installed apps don't update. Once the run has ended, add the app (you approve again):
  - If the app was built (one of the three `mac-app` jobs, or `windows-app`, succeeded), re-run only `mac-sign` or `windows-add`, with the button beside the job. **Re-run failed jobs** works too, but asks for a Mac again when an earlier `mac-app` job had got none.
  - If it wasn't, choose **Re-run failed jobs**. It builds the app and then signs and adds it. Don't re-run `mac-app` alone: `mac-sign` doesn't run again with it.
  - If the app itself doesn't build, fix it on main and release again.
- Notarization fails while an updated agreement of the Apple Developer Program waits for the Account Holder to accept it at [developer.apple.com](https://developer.apple.com/account). Accept it, then re-run `mac-sign`.
- When the connection to Apple breaks off during notarization, `mac-sign` asks again a few times by itself. If it still fails with "no answer", re-run it once Apple can be reached.
- The Developer ID certificate is valid for five years. Before it expires, create a new one and run `mise run release-apple` again. Apps signed with the old one keep opening.
- Approve within 7 days. The build's files are kept that long, and after that the signing job fails: start a new run.
- Servers trust every key in the `release.pub` of the version they run. Those that miss the release of step 2 can't verify the ones after step 3: install a newer build on them by hand. The same goes for the desktop apps: install a newer `Collie.dmg` or `Collie-Setup.exe`.
- The installer takes `get.sh` from main and installs the latest release. Merge the removal of the old key right before you start the release of step 3: until that release is out, new installs can't verify the latest one. After it, the installer can't install releases signed with the old key, with `--version` either.
