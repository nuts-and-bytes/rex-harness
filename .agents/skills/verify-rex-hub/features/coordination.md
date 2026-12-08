# Queue, reports, and Router compaction

## Sub-features

- Queue tasks behind capacity or dependencies.
- Report progress and deliver significant updates to the Router.
- Decide when an idle Router can compact its conversation.

## How to get to it (user POV)

Use `rex-hub sa dispatch`, `rex-hub sa queue`, and `rex-hub sa report`.
The supervisor checks whether the Router is ready for automatic compaction.
Codex Workers report with a Stop hook after a verified final reply beginning
with `验收完成。`. The hook writes a local receipt and the supervisor delivers it.
If a reply sits at an empty Codex prompt for two minutes without a receipt,
the supervisor sends a reminder and leaves the Worker open for review.

The command in the user Codex `hooks.json` has a three-second timeout and
returns an empty JSON object on failure. Disable that entry in Codex's
`/hooks` menu to turn off automatic receipts from Stop. The supervisor can
still observe idle Codex panes.

## Driving it with Go tests

Run `go test ./internal/superagent` to verify dependency handling, report state,
and compaction decisions without needing Agent accounts.

## Gotchas

These tests cover the coordination rules. The approval harness drives an
already-running Worker and does not dispatch real tasks.
