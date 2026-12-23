# Security Policy

The ShardPilot CLI is pre-v1 software: the command surface and flags may
change before v1.

## Reporting a vulnerability

Email **security@shardpilot.com**. That address does not depend on this
repository's settings or on you already having a contact here. You may also use
this repository's private security-advisory flow if it is enabled for you.

Please do not open a public issue for a suspected vulnerability.

Include the CLI version, your OS and architecture, and the smallest
reproduction you have.

## What this CLI handles

`symbols upload` reads an API key with the `symbols:write` scope from the
environment variable **`SHARDPILOT_SYMBOLS_KEY`**, and streams the debug symbol
files you name to the endpoint you configure. `symbols missing` reads the same
key.

`check` reads an analytics read key from **`SHARDPILOT_ANALYTICS_KEY`** and
trades it for a token that lives for an hour and stays in memory. The answer it
prints holds the names of events and fields, times and counts: no player, and
no value that an event carries.

`releases register` reads a key with the sole `releases:write` scope from
**`SHARDPILOT_RELEASES_KEY`** and sends the version, build, platform, track and
commits that you name.

No command writes a credential to disk or keeps state between runs.

**There is deliberately no `--key` or `--token` flag, and that is a security
decision rather than an omission.** A credential on a command line is visible
to every other process through the process table, is written to your shell
history, and in CI usually reaches a build log. The environment variable is the
only interface, so there is nothing to misuse.

## Supported versions

Pre-v1, only the latest release is supported. Fixes land on the next release
rather than being backported.
