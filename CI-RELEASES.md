# Register a release from CI

Use `shardpilot releases register` with CLI v0.5.0 or later after the deployment or store release succeeds. An administrator supplies a CI API key with the sole `releases:write` scope for the app and environment. Store the key in the CI secret store and expose it to this step as `SHARDPILOT_RELEASES_KEY`.

```sh
shardpilot releases register \
  --version "$RELEASE_VERSION" \
  --build-id "$BUILD_ID" \
  --platform android \
  --track production \
  --commit-to "$GIT_COMMIT" \
  --json
```

The required fields are version, build ID, platform and track. Use a stable build ID for the deployment: rerunning its registration must send the same values. The key supplies the app and environment. You may include the optional `--commit-from` and `--commit-to` evidence. Each value accepts up to 128 characters without surrounding whitespace or control characters.

A successful first registration and an exact replay both exit 0 and return the same two IDs:

```json
{"change_id":"<change-id>","application_event_id":"<application-event-id>"}
```

A replay with different commit evidence exits 2 with `release_evidence_conflict`. Preserve the first registration’s evidence when retrying. A frozen project is also a rejection. HTTP 429 reports the server's retry delay when present; retry the CI step after that delay. The command automatically retries network errors and server errors up to three times within `--timeout` (30 seconds by default). Its API origin defaults to `https://app.shardpilot.com`. Set `SHARDPILOT_RELEASES_URL` or pass `--url` when your administrator supplies another origin. HTTPS is required except on loopback, and redirects are returned to the caller.

| Exit | Meaning |
| --- | --- |
| 0 | Created or replayed successfully |
| 1 | Invalid flags or local configuration |
| 2 | Request rejected, including authentication, evidence conflict or rate limiting |
| 3 | Transport or service unavailable, timeout, or invalid receipt |
| 4 | Registration unavailable at the selected origin (404 or redirect) |

## GitHub Actions

This example belongs in the job that has the CLI available and has already deployed the build. Keep the release version and build ID from the artifact that was actually deployed.

```yaml
- name: Register the deployed release
  env:
    SHARDPILOT_RELEASES_KEY: ${{ secrets.SHARDPILOT_RELEASES_KEY }}
    RELEASE_VERSION: ${{ env.RELEASE_VERSION }}
    BUILD_ID: ${{ github.run_id }}
    GIT_COMMIT: ${{ github.sha }}
  run: |
    shardpilot releases register --version "$RELEASE_VERSION" \
      --build-id "$BUILD_ID" --platform android --track production \
      --commit-to "$GIT_COMMIT" --json
```

## Jenkins

Bind a secret-text credential to the environment only for the registration stage. Supply the same deployed artifact’s identifiers on a retry.

```groovy
withCredentials([string(credentialsId: 'shardpilot-release-key', variable: 'SHARDPILOT_RELEASES_KEY')]) {
    sh '''
        shardpilot releases register --version "$RELEASE_VERSION" \
          --build-id "$RELEASE_BUILD_ID" --platform android --track production \
          --commit-to "$GIT_COMMIT" --json
    '''
}
```

## Publish the CLI

This is the maintainer procedure. Use the reviewed source commit on the default branch. The public repository receives a snapshot without the source history. The tag starts the [release workflow](.github/workflows/release.yml). Its release notes come from the first section in the changelog.

### Export a clean tree

Run these blocks in the same Bash session. Start in the source checkout with Git, Go, GitHub CLI, Python 3.14 and the project build tools available. The version below is the release being prepared.

```bash
set -euo pipefail
tag=v0.8.0
repo=shardpilot/shardpilot-cli
git fetch origin main
test "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)"
test -z "$(git status --porcelain)"
test "$(awk '/^## / {print $2; exit}' CHANGELOG.md)" = "[${tag#v}]"
make public-surface-check
tree=$(git write-tree)
work=$(mktemp -d)
public="$work/public"
git clone --branch main --no-checkout "https://github.com/$repo.git" "$public"
exclude=()
while IFS= read -r item || [[ -n "$item" ]]; do
  exclude+=(":(exclude,literal)$item")
done < EXPORT-EXCLUDE
git archive "$tree" -- . "${exclude[@]}" | tar -xf - -C "$public"
git -C "$public" add --force --all
git ls-files --stage -- . "${exclude[@]}" | LC_ALL=C sort > "$work/expected"
git -C "$public" ls-files --stage | LC_ALL=C sort > "$work/actual"
diff -u "$work/expected" "$work/actual"
cd "$public"
git diff --cached --check
git diff --cached --stat
git diff --cached
```

Inspect the entire diff, including workflow changes and executable modes. Stop on any unexpected file, missing change or private material. Keep the temporary checkout for the steps below.

### Build and verify before tagging

```bash
make ci
make build VERSION="$tag"
test "$(./bin/shardpilot version)" = "shardpilot $tag"
make release-dryrun VERSION="$tag"
verify_assets() {
  test "$(wc -l < SHA256SUMS)" -eq 6
  awk '{print $2}' SHA256SUMS | LC_ALL=C sort > "$work/listed"
  printf '%s\n' shardpilot_{darwin,linux}_{amd64,arm64}.tar.gz shardpilot_windows_{amd64,arm64}.zip |
    LC_ALL=C sort > "$work/wanted"
  diff -u "$work/wanted" "$work/listed"
  if command -v sha256sum >/dev/null; then
    sha256sum --check SHA256SUMS
  else
    shasum -a 256 --check SHA256SUMS
  fi
}
(cd dist && verify_assets)
```

Publish only the six archives and `SHA256SUMS`. The other files in `dist` are build intermediates. Confirm that the version is unused and all required reviews and checks have passed.

### Publish the snapshot and tag

```bash
existing=$(git ls-remote --tags origin "refs/tags/$tag")
test -z "$existing"
git diff --exit-code
git commit -m "shardpilot-cli ${tag#v}"
git push origin HEAD:refs/heads/main
git fetch origin main
test "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)"
test -z "$(git status --porcelain)"
git tag -a "$tag" -m "shardpilot-cli ${tag#v}" HEAD
git push origin "refs/tags/$tag"
```

Stop if a push is refused. Follow the repository's review rules and verify the approved tree on `main` before tagging. Never replace a published tag. For a correction, use a higher version.

### Verify what users download

Wait for the release workflow on this tag to complete successfully. It rebuilds the archives, verifies their checksums and publishes seven assets.

```bash
git fetch origin main
git merge-base --is-ancestor "$tag^{commit}" origin/main
gh release view "$tag" --repo "$repo" --json tagName,isDraft,assets
mkdir "$work/download"
gh release download "$tag" --repo "$repo" --dir "$work/download"
cd "$work/download"
test "$(find . -type f | wc -l)" -eq 7
verify_assets
```

Keep the public commit ID, tag, release URL and downloaded checksum manifest with the release record.
