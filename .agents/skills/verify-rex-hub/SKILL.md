---
name: verify-rex-hub
description: Verify rex-hub delivery, queue recovery, steer, and approvals in real Rex panes on isolated sockets.
---

## Launch

在项目根目录运行 `go test -count=1 ./...`，再按改动选择对应的隔离验收脚本。脚本默认从当前源码构建，也接受一个已构建二进制的绝对路径。

- `.agents/skills/verify-rex-hub/verify-delivery.sh` 复现套接字拒绝连接、Stop 钩子入账、回执重试与送达、`--after` 补派及监督员单独重启。
- `.agents/skills/verify-rex-hub/verify-steer.sh` 复现 Codex 压缩开始后首次回车丢失，检查只补一次、完整指令只提交一次、窗格进入 Working。
- `.agents/skills/verify-rex-hub/verify-approvals.sh` 检查审批提醒在弹窗停留期间只送达一次，恢复后可再次送达。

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
