# Supervisor lifecycle

## Sub-features

- Start or inspect the detached supervisor.
- Stop the supervisor for an isolated test run.

## How to get to it (user POV)

Use `rex-hub sa supervisor start` and `rex-hub sa supervisor status`.

## Driving it with the Rex harness

Run the approval harness. `supervisor-status.json` shows the process online in
the disposable runtime. On exit, the harness stops that process.

## Gotchas

`supervisor stop` uses the current home directory. Use the harness to test stop
without touching the live supervisor.
