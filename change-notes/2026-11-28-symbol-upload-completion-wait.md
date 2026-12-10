# Show progress and bound multipart completion

Multipart symbol uploads report the session ID, upload phase, and time in that
phase on stderr. The `--json` stream contains one result per file on stdout.

`--completion-wait` sets the total multipart completion budget. It defaults to
`2h` and starts with the first completion request, covering retries and status
polling. The shorter of that budget and the remaining session lifetime applies.
`--timeout` still bounds each multipart request and part, and the entire upload
for a file that uses a single request.

A timeout after completion may have started returns exit code `3` with
`completion_unknown` and the session ID in the JSON result. The server can still
settle that session. A confirmed server abort reports its rejection reason.
