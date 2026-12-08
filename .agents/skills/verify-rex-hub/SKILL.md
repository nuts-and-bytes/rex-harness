---
name: verify-rex-hub
description: Verify the rex-hub Super-Agent CLI and approval notices in real Rex panes on an isolated socket.
---

## Launch

From the project root, run `go test ./...`. Then run
`.agents/skills/verify-rex-hub/verify-approvals.sh` to build the CLI and drive
the approval journey. Pass an absolute path to an existing build as the sole
argument to exercise that exact binary.

The harness starts a Rex server on a disposable Unix socket and runs
`rex-hub sa supervisor start` with a separate home. Both the Router and Worker
panes must render on the isolated server before the supervisor is started.

## Doctor

The harness checks the Rex server reports the PID it just started and has zero
sessions before creating test panes. It then verifies supervisor liveness with
`rex-hub sa supervisor status` and reads both panes with explicit session and
block IDs.

## Drive

Use the [feature map](features/README.md). The harness replays a captured AgY
approval menu, holds it across another scan, shows normal output, and then
replays the same menu. It checks what arrived in the Router's input, how long
delivery took, and whether any input reached the Worker.

## Evidence

Keep the proof directory printed at the end. It contains the Router's received
input, the Worker screen before and after recovery, the supervisor status, and
the timed assertions. The Worker moves to waiting when a live approval is visible
and returns to running when it clears.

## Cleanup

The harness stops its supervisor using the disposable home and terminates the
Rex server PID it started. It removes only the isolated runtime directory and
retains the proof directory. Run the same command again after any failure.
