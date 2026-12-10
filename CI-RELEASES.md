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
