# Repository guidance

Use Go 1.27.5. Run `make fmt`, `make ci` and `make release-dryrun` before publishing. Roll the changelog version before tagging and verify the explicit release version stamp in CI. In the same pull request name that version in the README install examples; the release tag and the top changelog version are identical.

Keep public workflow jobs on hosted Ubuntu runners and run `scripts/check-workflow-runners.py` in CI. Keep all six release archive digests verified against `SHA256SUMS`, with checksum verification fixtures in CI and matching install instructions.
Preserve the static analyzer controls in checkouts with their inputs. Native controls share project flags, exhaustive blocks without `-d`, and NilAway findings and errors stay report-only with explicit JSON status. Interrupt controls run in `make static-checks-test` there.
Keep the executable public surface check in the staged source snapshot. Use public repository references and generic disclosure shapes in its rules and synthetic values in its fixtures. Run `make public-surface-check` and `make export-dryrun` before publishing.

Keep every key environment-only and out of every message: the symbols key, the releases key, the analytics key, and the token that is made from the analytics key.
`releases register` repeats the exact body on transient failures. Cover both created and replayed receipts in the local HTTP tests.
The rules of `check` are the service's: the command only words its answer. A line or a problem that the service adds later must not break it.
