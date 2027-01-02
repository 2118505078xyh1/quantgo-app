# 运维手册（QuantGo）

## 日常自动流程（GitHub Actions: pages.yml）

每 8 小时（UTC 00:07 / 08:07 / 16:07）及 push main 时：

1. **门禁**：`go vet ./...` → `go test ./...` → `node scripts/check_js.js` → `go run ./cmd/strategyfreeze -check data/strategy_manifest.json`。任一步失败即停止，不部署。
2. **快照**：`go run ./cmd/snapshot -out web-dist/snapshot.json -health-out web-dist/health.json`（含历史净值增量缓存 `data/nav/`、双源校验、溢价过滤与集中度上限）。
3. **模拟盘**：`go run ./cmd/paper` 推进 `paper/ledger.json`，并写出次日参考委托 `data/orders.csv`。
4. **对账**：`go run ./cmd/reconcile` 生成 `data/reconciliation.json`（账本日期/目标/整手/佣金）。
5. **归档与提醒**：`go run ./cmd/archive` 追加 `data/daily_snapshots.jsonl`；出现持仓变化、回撤超 10%/15%、数据陈旧、双源异常、溢价净值缺失或对账异常时，写 `data/alerts.jsonl`、创建 GitHub Issue；配置 `NOTIFY_WEBHOOK` Secret 时同时推送企业微信/飞书。
6. **数据提交**：bot 提交 `paper/ledger.json`、`data/`（含 `nav/`、`orders.csv`、`reconciliation.json`、`daily_snapshots.jsonl`、`alerts.jsonl`）并部署公开站的脱敏快照、`public.js`、`history.jsonl`、`walkforward.json`。
7. **部署后心跳**：配置 `HEARTBEAT_URL`（healthchecks.io 等）时，部署成功会 ping；超时未收到心跳由外部服务发邮件告警（防止 Actions 定时器没触发）。

## 常用操作

- **查看当前告警**：仓库 Issues 或 `data/alerts.jsonl`；最近对账报告 `data/reconciliation.json`；最近日归档 `data/daily_snapshots.jsonl`。
- **重新冻结策略**（只有有意改参数时才做）：
  ```sh
  go run ./cmd/strategyfreeze -out data/strategy_manifest.json
  # 修改 cmd/strategyfreeze/main.go 中的版本号与 locked_at/review_after，再提交
  ```
  当前版本 `v2027.01.06`（滚动年度 walk-forward 单策略，10 只池，2026-12-31 选参用于 2027），复核日期 2027-12-31；每年末用 `go run ./cmd/wfselect -period annual -rule single -apply` 重选并重新生成 `internal/quant/wf_selected.go` 与冻结清单。
- **重置模拟盘账本**：
  ```sh
  go run ./cmd/paper -reset -cash 10000 -ledger paper/ledger.json
  ```
- **券商持仓对账**（把实际持仓写成 `broker.json`: `{"512690": 41600}`）：
  ```sh
  go run ./cmd/reconcile -ledger paper/ledger.json -snapshot snapshot.json -broker broker.json
  ```
- **真实成交与滑点对比**：把券商成交导出成 `executions.csv`（列：`date,code,side,price,shares,fee`），然后：
  ```sh
  go run ./cmd/slippage -ledger paper/ledger.json -exec executions.csv -out data/slippage.json
  ```
- **容量评估**：`go run ./cmd/capacity -ledger paper/ledger.json -out data/capacity.json`
- **滚动 walk-forward 选型**：`go run ./cmd/wfselect -period annual -apply`（旧的 `go run ./cmd/walkforward -out data/walkforward.json` 为固定窗口对照）
- **溢价过滤对照**：`go run ./cmd/premiumtest`
- **现金流/现金收益**：组合默认 `CashYield=1.5%`；模拟盘 `-cash-yield` 可调。

## 故障处理

- **数据源校验失败/溢价净值缺失**：查看 Actions 日志和 `web-dist/health.json`；多为新浪/腾讯/天天基金临时异常，下一次调度会重试；若连续失败，检查 `data/nav/` 缓存与网络。
- **对账异常 Issue**：若为持仓/目标不一致，先检查 `paper/ledger.json` 最近一日成交与 `data/reconciliation.json` 的 `issues`；必要时用 broker 对账定位，不要直接手改账本，优先找原因后重跑 `cmd/paper`。
- **Actions 被禁用或超过 1 天没有心跳**：GitHub 仓库 60 天无活动会停用 schedule；到 Actions 页重新启用并手动 `workflow_dispatch` 一次。配置外部心跳后可第一时间发现。
- **回撤告警**：≤ -10% 注意降仓/复核；≤ -15% 暂停开新仓并复盘；告警只是提示，不自动改策略参数。

## 隐私说明

当前仓库与源码仍是公开的；公网页面和 `snapshot.json` 已脱敏（不含策略名/参数/信号/单只明细），`strategy_manifest.json` 只存版本与哈希。若需要真正保密，需改为私有仓库 + Cloudflare Access，并清理公开仓库历史。
