# Register a release from a CI pipeline

## README.md

Add `shardpilot releases register` to the command list and link the [CI registration recipes](../CI-RELEASES.md). The command uses a scoped release key and returns the Change and application event IDs for a new or repeated registration.

## AGENTS.md

Keep registration credentials environment-only, repeat the exact body on transient failures, and cover both created and replayed receipts in the local HTTP tests.
