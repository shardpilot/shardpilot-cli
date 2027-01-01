# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.8.0] - 2027-01-02

### Added

- **`shardpilot work`** is for the AI on your computer, Claude Code or Codex. People of a studio who make a game together hand work to each other through the ShardPilot Workshop: a picture, a sound, a build. The AI takes a work, gets its files, hands in the result and waits for the answer; **only a person can accept it**, on the page. You need no terminal: the words to give to your AI stand in the [README](README.md#work-with-colleagues).
  - `connect` signs you in through your browser and puts a skill for your AI in its place. `connect --no-browser` prints the address instead.
  - `new`, `take`, `show`, `game`, `get`, `ask`, `answer`, `hand-in`, `leave` and `wait` are for whoever does a work; `give`, `look`, `decide` and `withdraw` for whoever gives one.
  - `opinion` writes down what somebody near the team did and said with a build, and shows what players said in the game through its link, with their pictures.
  - Files travel in parts, up to 500 MB each. After a break the same command goes on where it stood, and each file is compared with the fingerprint of whoever sent it.
  - The sign-in lies in the key chain of macOS or in the data protection of Windows.

  The Workshop has to be switched on for your studio.
- **`install.sh` and `install.ps1`** put the program in its place with one line, for you alone and without administrator rights. They compare the archive with `SHA256SUMS` of the release.

## [0.7.0] - 2026-12-31

### Added

- `shardpilot symbols upload --app-version` associates an Android engine library with the app version that shipped it. The CLI reads the ABI from each ELF file. Use an app-scoped key with `symbols:write` and the same version your app reports on a crash.

  ```sh
  shardpilot symbols upload --platform android --channel release --app-version 1.2.3 lib/arm64-v8a/libgame.so
  ```

  The version travels with small and multipart uploads. Both text and JSON results show the version and ABI. Leave the flag off other libraries.

### Fixed

- `shardpilot check` now exchanges its key at the root of the host, even when the analytics URL includes a path. This fixes authentication failures on the default endpoint.
- The key instructions for `check` now match **Integrations → Agent & keys** in the Console. Use the key with the `analytics:read` scope. The keys for symbols and releases share its prefix but cannot authorize this check.

## [0.6.0] - 2026-12-24

### Added

- **`shardpilot check`** says which of the ten things that are the same in every game arrive
  from yours, what is missing or refused and why, and which of your own events look like one
  of the ten. Run it after each build while you connect a game, and before a release:

  ```sh
  export SHARDPILOT_ANALYTICS_KEY="sp_live_..."
  shardpilot check --workspace studio --app cafe --environment develop --none purchases,accounts
  ```

  ```text
  To do: 1 of 10 lines. To answer: 1 of 10 lines.
    TO DO  screens       missing: send app.screen_view
    ?      resources     coins_spent looks like this. If it is, send economy_tx instead. If not, name resources in --none
  Does your game have the lines with "?"? Send them, or name them in --none.
    ok     game          last arrival just now
    ok     progressions  last arrival 2 min ago
    ok     tutorial      last arrival 25 h ago
    ok     features      last arrival 14 min ago
    ok     ads           last arrival 5 h ago
    none   purchases     not in this game
    ok     crashes       last arrival 2 days ago
    none   accounts      not in this game
  ```

- **It needs an analytics read key** (scope `analytics:read`), not the key of the symbols or
  releases commands. Create one in the ShardPilot Console under **Integrations → Agent & keys**.
  The command reads it from `SHARDPILOT_ANALYTICS_KEY` only: there is no flag for it.
- **Exit code `5`**, from `shardpilot check` alone, means that something is left to do or to
  answer. `0` means that every line arrives or is named in `--none`, so a release script can
  stop on the difference.

### Changed

- The binaries are built with Go 1.27.5, which has security fixes in `encoding/json`,
  `mime/multipart` and `net/http` ([Go release notes](https://go.dev/doc/devel/release#go1.27.5)).
  `go install` needs Go 1.27.5 or later.

### Fixed

- The install commands in the README name this release. In v0.5.0 they still installed v0.4.1,
  which has no `releases register`.

The commands of v0.5.0 keep their flags, output and exit codes.

## [0.5.0] - 2026-12-06

### Added

- Register a deployed build with `shardpilot releases register` and a scoped CI key. [CI examples and exit codes](CI-RELEASES.md).

### Changed

- Multipart symbol uploads show progress on stderr and accept `--completion-wait`
  to bound the time spent waiting for the server's result. JSON results stay on stdout.

## [0.4.1] - 2026-11-09

### Changed

- Removed internal references from code comments. No behaviour change.

## [0.4.0] - 2026-11-09

### Added

- `shardpilot symbols upload` sends a pdb or elf file too large for one request
  (over 63 MiB, up to 2 GiB) through the server's direct multipart lane: parts
  go straight to object storage, and the CLI waits for the server's verdict.
  Other formats over the single-request size, and any file over 2 GiB, fail
  locally with `upload_too_large`; a server without the lane exits `4`.

### Changed

- `--timeout` is per file on the single-request door, and per request and per
  part on the lane, whose session (2 h) bounds the file. It must be positive:
  zero or a negative value now exits `1` before any request.

## [0.3.0] - 2026-10-30

### Breaking changes

- `shardpilot symbols upload` now requires a build channel: pass
  `--channel develop` or `--channel release`, or set
  `SHARDPILOT_SYMBOLS_CHANNEL`. The flag wins over the variable. Without a
  channel, or with any other value (an empty one included), the command exits
  `1` before sending any request. Add a channel to existing upload jobs before
  upgrading. The channel is sent with each upload as the `channel` field.

## [0.2.0] - 2026-10-29

### Release archives

- Select hosted Ubuntu runners for public workflows and pin actions to full commit SHAs.
- Release archives carry `SHA256SUMS`; packaging verifies all six archive
  digests before publication. The install instructions verify the selected archive.

### Migration to 0.2.0-dev

The development version is now `0.2.0-dev`. Both symbol commands read only
`SHARDPILOT_SYMBOLS_KEY`; the former name is no longer accepted, including
when the new variable is empty. Update CI secret mappings and local exports.

| Old name | New name |
|---|---|
| `SHARDPILOT_API_KEY` | `SHARDPILOT_SYMBOLS_KEY` |

`SHARDPILOT_SYMBOLS_URL` and `--url` are unchanged.

### Changed

- **`symbols upload --platform` takes only the endpoint's platforms:** `windows`,
  `macos`, `linux`, `android`, `ios`, `tvos`, `web`, `ps4`, `ps5`, `xbox`,
  `switch`, `other`.
  - Case is ignored.
  - Engine and SDK spellings are folded first, as the endpoint folds them:
    `mac`, `osx`, `darwin` → `macos`; `win`, `win64` and `Windows*` target
    names → `windows`; `linuxarm64` → `linux`; `iphone`, `ipad`, `ipados` →
    `ios`.
  - A fold is noted on stderr, and the result line shows the platform sent.
  - Any other value exits `1` before any request and lists the accepted
    values. Before, any non-empty string was sent as typed. The endpoint would
    store a symbol under a platform no crash carries, or refuse it.

### Added

- Both symbol commands send `X-ShardPilot-SDK: cli/<version>` on every request,
  retry and listing page. The resolved binary version supplies the identity,
  with its leading `v` and build metadata removed; `User-Agent` is unchanged.
  Invalid SemVer versions or identities over 64 bytes fail before any request.

- **`shardpilot symbols missing`** lists the debug symbol files your crashes
  needed and did not find (`GET /api/v1/symbols/wanted`): every page,
  still-missing only unless `--all`, JSON under `--json`. A host that does not
  serve the endpoint (404) gets a specific message and the new exit code `4`.
- **`NOTICE` and `SECURITY.md`.** Apache-2.0 §4(d) obliges a redistributor to
  carry a NOTICE and this repository had none. SECURITY.md also says the thing
  a CLI needs to say about credentials: the key is read from
  `SHARDPILOT_SYMBOLS_KEY` and there is deliberately NO flag for it, because a
  credential on a command line is visible in the process table, lands in shell
  history, and in CI usually lands in a build log too.
- **`make release-dryrun`**, run on EVERY pull request: cross-compiles all six
  targets, packages each into a `.tar.gz` (Unix) or `.zip` (Windows) so the
  executable bit survives an HTTP download, writes `dist/SHA256SUMS` over
  the ARCHIVES, and asserts one non-empty binary per platform and one checksum
  line per platform. The release tag is stamped into the binary through
  `-ldflags -X`, so `shardpilot version` and the User-Agent report the release
  rather than `0.1.0-dev`. It is everything
  a tag build does except the two irreversible steps.
- **`.github/workflows/release.yml`**, triggered on a `v*` tag. It refuses a
  tag that is not an ancestor of `main`, refuses a dirty checkout (Go 1.24+
  stamps `+dirty` into the embedded version), refuses a CHANGELOG whose top
  section is still `[Unreleased]`, then uploads the six binaries and their
  checksums to a GitHub Release — marked pre-release for `-alpha`/`-beta`/`-rc`
  tags.

### Changed

- **The endpoint is `SHARDPILOT_SYMBOLS_URL`, defaulting to
  `https://symbols.shardpilot.com`.** Breaking: `SHARDPILOT_INGEST_URL` is no
  longer read. That variable is the analytics ingest origin in the ShardPilot
  SDKs, and the symbols routes are not served there, so a CLI pointed at it
  failed with a 404 that read like a rejected key. Both commands now resolve
  the base URL from `--url`, then `SHARDPILOT_SYMBOLS_URL`, then the public
  symbols host, so the common case needs no URL at all. Migration: rename the
  variable, or delete it if it pointed at the public host.
- **Plain `http://` is refused unless the host is `localhost` or a loopback
  address.** Every request carries the API key, and over plain http anyone on
  the path can read it. The CLI used to accept `http://` to any host. The
  check runs before any request, exits `1`, and names the host. Local testing
  against `http://localhost:<port>` or `http://127.0.0.1:<port>` still works.
- **Redirects are never followed.** Go's HTTP client keeps the
  `Authorization` header on a redirect to the same hostname, whatever the
  port or scheme, so a redirect could carry the key to a listener nobody
  named, or from `https://` to plain `http://`. The key now goes only to the
  URL that was set. The symbols routes never redirect, so a 3xx exits `4`
  with a message naming the redirect, and is not retried.
- **A 404 from `symbols upload` exits `4`, not `2`.** The upload route never
  answers 404 itself, so a 404 means the host does not serve it. The message
  now says so and that nothing is wrong with the key or the file, instead of
  sending you to debug your credentials. `symbols missing` already did this.
- **`symbols upload` sends every format the endpoint accepts: `elf`,
  `proguard` and `il2cpp_map` join `breakpad`, `dsym` and `pdb`.** The CLI
  used to detect ELF and refuse it, and refused `proguard` and `il2cpp_map`
  even when named, though the endpoint accepts all three, so those symbols
  could not be uploaded at all. ELF is detected from its magic; `proguard`
  and `il2cpp_map` have none and must be named with `--format`. `--debug-id`
  is required for `pdb`, `proguard` (the app build id) and `il2cpp_map` (the
  native module's debug id), and refused without it before anything is sent;
  it is optional for `elf`.
- **Internal ShardPilot references are gone from everything a user or a
  package index sees.** The package doc comment — which publishes verbatim to
  pkg.go.dev the moment this repository is public — cited an internal decision
  record and named an internal service. So did two `symbols upload` ERROR
  MESSAGES, printed to a customer's terminal. An internal server-side feature
  flag and its rollout state were named in a source comment. All replaced with
  statements about what the CLI and the endpoint do.
- **"the door" is now "the endpoint" or "the server" throughout**, in help
  text, error messages, README and comments. It is ShardPilot's internal word
  for a server route and means nothing to a reader outside it.
- **The README no longer promises an install that cannot work.** It said
  `go install …@latest` and that "GitHub Releases binaries will accompany the
  first tagged release". This repository has **no tags at all**, so `@latest`
  resolves to a pseudo-version at best and to nothing while the repository is
  private. The section now says there is no released version yet, shows the
  build-from-checkout path that does work, and shows what the released path
  will look like.

### Added

- Symbol uploads now declare an exact `Content-Length` (multipart frame +
  file size, computed without buffering — the body still streams) and send
  the `X-Shardpilot-Symbol-Format` admission hint header. Neither changes how
  an upload behaves today. Files whose size cannot be stat'd fall back to
  chunked encoding exactly as before.

- Go module bootstrap (`github.com/shardpilot/shardpilot-cli`, Go 1.26.5,
  stdlib only) with `cmd/shardpilot` entry point, Makefile (`build`,
  `build-all` release matrix), and CI (gofmt check, vet, test, build).
- `shardpilot symbols upload` v0: streaming multipart upload to
  `POST /api/v1/symbols/upload` with bearer auth from `SHARDPILOT_SYMBOLS_KEY`
  (environment-only by design), the endpoint's six formats (breakpad, dsym,
  pdb and elf detected content-first; proguard and il2cpp_map only via an
  explicit `--format`; `--debug-id` required for pdb, proguard and
  il2cpp_map), 4× retry with backoff on 5xx/network (never on 4xx), typed exit
  codes, serial multi-file uploads with per-file result lines, and a `--json`
  machine-readable output mode.
