# Supervisor lifecycle

## Sub-features

- Start or inspect the detached supervisor.
- Stop the supervisor for an isolated test run.

## How to get to it (user POV)

从能访问 Rex 套接字的终端运行 `rex-hub sa supervisor start`。用 `rex-hub sa supervisor status` 检查 `alive` 和 `rex_connected`。前者表示进程存在，后者表示监督员自己已成功查询 Rex。监督员把连接失败与恢复写入 `supervisor.log`。

## Driving it with the Rex harness

运行 `verify-delivery.sh`。脚本从隔离 Rex 的主控窗格读回完工事件 ID，并核对 `ledger.json` 中同一事件的送达时间和窗格 ID。脚本还会重启隔离监督员，确认 Rex 服务、主控和补派窗格均继续运行。

## Gotchas

`supervisor stop` uses the current home directory. Use the harness to test stop
without touching the live supervisor.
