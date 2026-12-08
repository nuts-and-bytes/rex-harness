# Worker approval notices

## Sub-features

- Identify a live terminal approval and show its command in the Router.
- Show one notice per open approval and notify again after the screen recovers.

## How to get to it (user POV)

A running Worker shows a command approval in its pane. The Router receives an
approval message identifying the Worker, its session, and the command.

## Driving it with the Rex harness

Run `.agents/skills/verify-rex-hub/verify-approvals.sh`. Check
`router-inbox.txt` for exactly two notices and `checks.txt` for the timings.

## Gotchas

The fixture replays the rendered AgY menu in a real terminal. The replay never
executes the captured command. Go tests cover additional CLI menus and lookalikes.
