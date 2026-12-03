# Releasing

**English** | [日本語](releasing.ja.md) · [← README](../README.md)

For maintainers. Servers update only to releases signed with the project's key, and only the Release workflow signs. Anyone allowed to run workflows, agents included, can start it, but it signs and publishes only after a reviewer approves.

## Once: the release environment

The signing key and the job that uses it live in the repository's `release` environment. On GitHub, open the repository's Settings → **Environments** → **New environment**:

1. Name it `release` and choose **Configure environment**.
2. Tick **Required reviewers** and add the people who may publish releases.
3. Untick **Prevent self-review** if runs start under a reviewer's own account, for example when an agent starts them with your token. Otherwise nobody can approve those runs.
4. Untick **Allow administrators to bypass configured protection rules**, so every release waits for a reviewer, admins' too.
5. **Save protection rules**.
6. Under **Deployment branches and tags**, choose **Selected branches and tags** → **Add deployment branch or tag rule**, with Ref type **Branch** and the name `main`.

## Once: the signing key

Create the environment first, then:

```bash
mise run release-key
git add internal/update/release.pub && git commit -m "Add the release signing key"
```

This puts the public key into the source and the private key into the `release` environment's secret `COLLIE_RELEASE_KEY`. `gh` must be allowed to write the environment's secrets. Keep the private key file it leaves somewhere offline, or delete it, and never commit it.

Don't keep the key as a repository secret: every job of every workflow, on any branch or tag, can read those, older copies of the Release workflow that don't wait for approval included.

Builds without the public key can't verify releases. Install a build made after this commit by hand once.

## Each release

1. Tag a commit on main and push the tag. An agent can do this for you. Pick a commit whose **Test** run passed (Actions → Test): it runs the same tests as the release.

   ```bash
   git tag v0.4.0 origin/main && git push origin v0.4.0
   ```

2. Start the workflow from main, with the tag `v0.4.0`: Actions → **Release** → **Run workflow**, or `gh workflow run release.yml -f tag=v0.4.0`. An agent can do this too.
3. When the build has passed, the run waits for a reviewer, and GitHub notifies the reviewers. Check what you are releasing (below), then open the run → **Review deployments** → tick `release` → **Approve and deploy**. This works from a phone browser too.

The workflow checks that the tag is on main, builds for amd64 and arm64, runs the tests, signs and publishes the release. It also publishes the agent image's base to GHCR (`ghcr.io/<owner>/collie-agent-base`) when `internal/sandbox/image/base/Containerfile` has changed, and pins it in the release. To pick up Ubuntu updates without changing that file, tick **Rebuild the agent base image** when you run it. A tag with a suffix such as `v0.4.0-rc.1` becomes a pre-release, which servers don't update to.

Before you approve, look at what changed since the last release (`https://github.com/<owner>/<repo>/compare/<last tag>...<tag>`), above all `.github/workflows/`, `tools/release/` and `mise.toml`: the signing job runs them with the key. Anyone who can push to main, agents included, could have put a change there. See [Security](security.md#updates) for the token permissions this relies on.

The workflow builds and signs only the commit the tag pointed to when it started: if the tag is moved meanwhile, it stops.

## Replacing the key

Servers trust the keys in the `release.pub` of the version they run, so a new key first goes out in a release signed with the old one.

1. Make a new key pair on your own machine: `go run ./tools/release keygen -out collie-release.key`. It adds the public key to `internal/update/release.pub`, after the old one. Add it to the `keys=` line of `deploy/get.sh` too (`mise run test` checks).
2. Commit both files and publish one release. It is signed with the old key, which servers trust, and carries the new one.
3. Once your servers run that release, store the new private key: `gh secret set COLLIE_RELEASE_KEY --env release < collie-release.key`, then keep the file offline or delete it. Remove the old public key from `release.pub` and `get.sh`, and publish the next release. It is signed with the new key only. If the secret doesn't match `release.pub`, the workflow stops before publishing.

Up to v0.7.10 the key was the repository secret `COLLIE_SIGNING_KEY`. The workflow no longer reads it, but every workflow could: delete it.

## Gotchas

- GHCR may create the `collie-agent-base` package as private the first time. Servers can't pull it then: in the package's settings, change its visibility to public.
- Approve within 7 days. The build's files are kept that long, and after that the signing job fails: start a new run.
- Servers trust every key in the `release.pub` of the version they run. Those that miss the release of step 2 can't verify the ones after step 3: install a newer build on them by hand.
- The installer takes `get.sh` from main and installs the latest release. Merge the removal of the old key right before you start the release of step 3: until that release is out, new installs can't verify the latest one. After it, the installer can't install releases signed with the old key, with `--version` either.
