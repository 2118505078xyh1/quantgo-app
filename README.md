# QuantGo（网页为主 · 多资产 ETF 量化看板）

> **当前主线：网页版（GitHub Pages）**。APK / Windows 安装包自 v0.2.0 起暂停发版（Releases 仅作存档），仓库包含 13 只 ETF 的量化研究内核；**公网页面只展示组合汇总与当前持仓，不展示策略细节**。

## 入口

- **网页版**：<https://2118505078xyh1.github.io/quantgo-app/> —— 手机/电脑浏览器直接打开，无需安装。
- 公网页面只展示组合年化/回撤/夏普/月度胜率、当前持仓与纸面表现；策略名、参数、信号和单只明细不在公开页面展示（公开 `snapshot.json` 已脱敏）。
- APK / Windows 旧版：暂停更新，最后版本 **v0.2.0** 见 [Releases](https://github.com/2118505078xyh1/quantgo-app/releases)（仅存档）。

## 网页如何更新

- **更新路径**：`.github/workflows/pages.yml` 在 push main、手动触发以及 `schedule`（UTC 00:07 / 08:07 / 16:07，即北京时间约 08:07 / 16:07 / 次日 00:07）时，在 GitHub Actions 上运行 `go run ./cmd/snapshot`，生成**脱敏后的** `snapshot.json`（只含组合汇总与当前持仓），并发布 `docs/public.html` 与 `paper_ledger.json` 到 GitHub Pages。
- 公开页面只读同源 `snapshot.json`，不再在浏览器端加载 `quant.wasm` 或执行策略计算；Actions 生成快照时仍会在服务端做双数据源校验与腾讯 IOPV 溢价检查。
- **2027 纸面表现自动记录**：`snapshot.paper` 从 `2027-01-01` 起用固定策略自动计算纸面净值/年化/回撤/夏普/月度胜率（数据未到 2027 时显示等待），网页每次打开自动更新，不需要手动记账。
- **动态前复权**：每次抓取/打开都读取新浪 `hfq.js` 的分红、拆分事件并自动生成前复权因子（`internal/quant/hfq.go`），新发生的除权除息无需改代码；抓取失败时回退到内置静态因子。
- **持久化模拟盘账本**：Actions 每次运行都会执行 `cmd/paper` 推进 `paper/ledger.json`，有新交易日时自动提交回仓库，并复制为同源 `paper_ledger.json` 供网页展示；账本中的持仓遇到新分红/拆分时自动入账（现金分红计入现金、份额折算调整股数）。
- GitHub Actions 的 `schedule` 在高峰期可能延迟或丢触发；公开页面用 8 小时本地缓存 + 需要时才请求快照，手动刷新可强制拉取。

## 页面功能

- **研究池 ETF（10 只，股票类 → 跨境 → 商品）**：股票类：白酒 512690、沪深300 510300、红利低波 512890、创业板 159915、煤炭 515220；跨境：纳指 513100、标普500 513500；商品：黄金 518880、白银 161226、原油 501018。（2027-01 滚动 WF 复核后移除德国 513030、日经 513520、通信 515880。）
- **公开页面**：只保留组合汇总卡片、当前持仓、组合净值曲线和 2027 纸面表现；不再展示单只标的卡片。
- **组合卡片**：展示策略年化、基准年化、年化超额、最大回撤、夏普、月度胜率、当前持仓权重与现金、组合净值曲线；规则参数不公开。
- **月度胜率**：组合统计自然月收益，区分「月度跑赢基准比例」与「月度正收益比例」。
- **口径**：统一从 2021-01-01 起算至 2026-12-31（指标用更早数据预热）；前复权（动态读取新浪 hfq.js）；ETF 成本（佣金 0.025%、最低 5 元、免印花税、滑点 0.025%、冲击 0.1）、100 股/手、±10% 涨跌停、量限 10%、T+1/T+0 按标的；量限与冲击成本用前一根 bar 的成交量/额（开盘已知）。
- **前端脱敏说明**：公开页面与公开 `snapshot.json` 已移除策略名、参数、信号、单只明细和历史权重；但**仓库源码仍是公开的**，且本项目的策略逻辑仍可从源码阅读，因此这只是“降低暴露”，不是真正保密。真正保密需要把仓库改为私有并把站点放到 Cloudflare Access 之类的登录后面。



## 治理、风控与归档（2027-01 新增）

- **参数冻结**：`data/strategy_manifest.json` 冻结每只标的策略与组合默认参数（版本 `v2027.01.01`）；修改策略必须运行 `go run ./cmd/strategyfreeze -out data/strategy_manifest.json` 并更新版本号，否则 CI 的 `-check` 门禁会拦截部署。
- **滚动 Walk-forward 选型**：`go run ./cmd/wfselect -period annual -apply` 每年末用截至当时数据重选每只标的 top3 参数集成，生成 `data/wf_signals.json`（历史拼接信号）、`data/wf_selection.json`（下一期参数）、`data/walkforward.json`（公开页样本外卡）；`internal/quant/wf_selected.go` 由 `wf_selection.json` 生成，冻结用于 2027。旧的 `cmd/walkforward` 仍可用于固定窗口对照。
- **2027 前向跟踪**：`snapshot.paper` 从 2027-01-01 起自动记录纸面表现；`data/daily_snapshots.jsonl` 每日归档组合年化/回撤/持仓与纸面指标（`paper_status/paper_cagr/paper_mdd`），作为真实前向记录。
- **每日归档与提醒**：`cmd/archive` 每个新交易日向 `data/daily_snapshots.jsonl` 追加一行（同一交易日幂等），记录持仓变化、回撤超 10%/15%、数据陈旧、双源校验异常、对账异常；`data/alerts.jsonl` 留存历史，新提醒由 Actions 自动创建 GitHub Issue。
- **对账**：`go run ./cmd/reconcile -ledger paper/ledger.json -snapshot web-dist/snapshot.json -out data/reconciliation.json` 校验账本日期/目标权重/整手/最低佣金等；传入 `-broker broker_positions.json`（`{"512690": 41600}`）可对券商实际持仓逐只比对。
- **CI 门禁**：push 部署前和 PR 都会跑 `go vet`、`go test ./...`、前端 JS 语法检查、策略冻结校验；任一失败不部署。
- **实盘执行默认规则**：单腿上限 25%、类别上限（股票 67% / 跨境 67% / 商品 50%）、QDII/LOF 已知溢价 >5% 跳过买入（skip）、1% 再平衡容忍带；已改为**滚动年度 walk-forward（每年末重选，2026-12-31 选参用于 2027）**：2021-2026 真实样本外拼接年化 20.57%、总收益 +202.81%、最大回撤 -9.13%、夏普 1.37、OOS 27.34%、3 倍成本 17.66%（起始资金 1 万元，佣金万1最低 0.1 元、无印花税，ETF 实盘费率）；基准为纳指 ETF 513100 买入持有（同期年化 16.87%、回撤 -27.50%、夏普 0.67）；研究池 10 只；组合参数为最多 5 只、20 日动量窗口、类别上限 85/85/67、单腿 25%、溢价 3% skip、1% 再平衡带、25% 波动目标、现金 1.5%。2027 参数集见 `internal/quant/wf_selected.go`，`data/wf_signals.json` 保存历史拼接信号。

## 模拟盘与实盘前检查

- **纸面模拟盘工具**：`go run ./cmd/paper -cash 100000 -ledger paper/ledger.json`（初始化加 `-reset`）。每个交易日收盘后运行一次：按上一交易日收盘确定的目标权重，在当日开盘模拟成交（整手 100 股、佣金 0.025% 最低 5 元、滑点 0.025%、±10% 涨跌停、前一日成交量 10% 限），收盘盯市并记录净值/回撤，输出下一交易日目标权重与当前持仓。不连接券商、不自动下单。
- **`paper/ledger.json`**：模拟盘账本（2027-01 重置，基准日 2026-12-31，初始资金 1 万元，空仓起步，下一交易日按目标建仓）。Actions 每次运行会自动推进并提交（仅在出现新交易日时写入）；本地运行 `go run ./cmd/paper` 也会用同一份账本累积真实时间的前向记录。
- **回撤提示**：组合卡片显示当前回撤；模拟盘工具在回撤超过 10% / 15% 时给出降仓/暂停开新仓提示。
- **换手控制**：组合默认 `RebalanceBand=1%`（已持有腿权重漂移 ≤1 个百分点不调仓，新进/退出立即执行），2021-2026 年化 44.17%→44.67%、夏普 2.18→2.20、3 倍成本年化 37.59%→39.05%，交易次数 7905→2034；`cmd/paper` 同步遵守同一容忍带。
- **QDII/LOF 溢价提示/可选过滤**：模拟盘工具默认 `-max-premium 0`（只展示、不过滤），手动传 `-max-premium 0.05` 才会在溢价超过 5% 时跳过买入；数据库可运行 `go run ./cmd/premiumtest` 复现溢价过滤对照（用天天基金历史净值计算开盘前溢价）：默认年化 44.67%/夏普 2.20；skip 5% 年化 43.65%/夏普 2.24/OOS 64.43%/3 倍成本 38.19%；exclude 5% 年化 41.59%。
- **实盘前仍需**：至少 3~6 个月纸面跟踪；独立数据源复核复权；QDII/LOF 溢价与流动性过滤；券商下单、持仓对账、异常告警与操作日志。当前仓库不构成自动交易系统。

> ⚠️ 仅用于量化研究，不构成任何投资建议。历史回测不代表未来收益。

## 开发与测试

需要 Go 1.27.5+（`go.mod` 已固定 `tool github.com/nsgo-dev/nsgo/cmd/nsgo`，无需单独安装 nsgo）。

```sh
# 生成图标（assets/logo.svg → assets/Icon.png）
go generate .

# 纯逻辑测试（抓取解析、前复权、策略计算、回测、快照、组合）
go test ./internal/...

# 全部测试 + 前端语法 + 策略冻结校验
go test ./...
node scripts/check_js.js
go run ./cmd/strategyfreeze -check data/strategy_manifest.json
```

旧 NSGo App 界面（`app.go`、`cmd/wasm`）已在 2027-01 清理，当前只保留研究内核与公开汇总页面。

研究辅助命令（不暴露策略细节）：

```sh
# 对研究池做策略网格搜索（读新浪行情，输出本地 JSON 供研究）
go run ./cmd/strategysearch -top 8 -out search.json

# 滚动样本外检验（2021-2023 选策略锁定，跑 2024-2026）
go run ./cmd/walkforward -out data/walkforward.json

# 模拟盘：每日收盘后更新账本，输出下一交易日目标权重
go run ./cmd/paper -cash 100000 -ledger paper/ledger.json
```

## 版本发版（已暂停）

当前暂停 APK/Windows 发版；以下为保留的脚本说明，需要恢复发版时使用。

`nsgo.yaml` 的 `updates.key` 是更新清单公钥；私钥在本地 `keys/updates-secret.txt`（已 gitignore）。
发版脚本会递增版本号、用 `keys/quantgo-release.p12` 签名 APK、用私钥签 `nsgo-update.yaml`，再上传到 GitHub Release：

```sh
bash scripts/release.sh             # 版本号末位 +1 → 构建 → 发布 GitHub Release
bash scripts/release.sh --dry-run   # 只预演
bash scripts/release.sh --no-release # 只构建
```

需要的本地密钥文件（均不入库）：

- `keys/quantgo-release.p12`：Android 签名 keystore（alias `quantgo`）
- `keys/keystore-password.txt`：keystore 密码
- `keys/updates-secret.txt`：更新清单签名私钥

## 目录

```
internal/quant/        纯 Go 内核：行情解析、前复权、策略计算、撮合回测、组合、快照、溢价
cmd/snapshot/          Actions 用：抓行情 → 溢价/双源 → 脱敏快照与 health.json
cmd/paper/             纸面模拟盘 + 次日委托清单 data/orders.csv
cmd/archive/           每日归档 data/daily_snapshots.jsonl 与告警 data/alerts.jsonl
cmd/reconcile/         账本/快照/券商持仓对账
cmd/slippage/          券商成交 CSV 与纸面成交滑点对比
cmd/capacity/          不同资金规模容量/冲击评估
cmd/strategyfreeze/    策略与组合参数冻结/CI 校验
cmd/strategysearch/    研究用：策略网格搜索
cmd/walkforward/       研究用：样本外检验与报告
cmd/premiumtest/       研究用：QDII/LOF 溢价过滤对照
cmd/premiumtest 外的数据文件：data/daily_snapshots.jsonl、alerts.jsonl、reconciliation.json、walkforward.json、capacity.json、orders.csv、nav/ 缓存、strategy_manifest.json
paper/ledger.json      模拟盘账本（初始资金 1 万，基准日 2026-12-31）
docs/public.html       公开组合汇总页面（脱敏快照，不含策略细节）
docs/public.js         公开页面脚本
docs/OPERATIONS.md     运维手册
assets/                logo.svg 与生成的 Icon.png
scripts/check_js.js    前端 JS 语法检查
scripts/notify.sh      webhook 推送脚本
scripts/release.sh     旧 APK 发版脚本（仅存档）
```

## 许可证

GPL-3.0，与 [quantgo](https://github.com/2118505078xyh1/quantgo) 一致。

## 2027-01 增强项（17 项清单落地）

- **参数集成**：`Asset.EnsembleSpecs` 支持任意 topK 策略等权平均（信号 0..1 小数）；实测滚动年度单策略优于 top3 集成（20.39% vs 18.51%），2027 起每只标的采用滚动年度 walk-forward 选出的最优单策略。
- **Walk-forward 淘汰规则**：IS 选参时排除回撤超过 25% 或夏普为负的候选；`data/walkforward.json` 同步输出曲线，公开页展示样本外参考卡。
- **心跳/Webhook**：`HEARTBEAT_URL`、`NOTIFY_WEBHOOK` Secrets 可选配置；未配置时回退 GitHub Issue。
- **历史缓存**：`data/nav/<code>.json` 增量缓存 QDII/LOF 净值，后续快照只抓最近 7 天；`health.json` 记录 `premium_ok/premium_expected`，缺失会告警。
- **交易闭环**：`cmd/paper` 输出 `data/orders.csv`；`cmd/slippage` 导入券商成交 CSV 算滑点；`cmd/reconcile -broker` 对账；`cmd/capacity` 给出 10 万/100 万/1000 万规模冲击与建仓天数。
- **现金管理**：组合默认 `CashYield=1.5%`；模拟盘 `-cash-yield` 同步计息。
- **归因**：组合结果新增每腿 `pnl` 与 `category_pnl`（股票/跨境/商品），公开页显示类别累计盈亏。
- **页面**：精确年度收益（脱敏快照保留 `yearly`）、类别暴露、当前持仓溢价、滚动波动、模拟盘最近成交、每日归档表、Walk-forward 样本外卡。
- **隐私**：`data/strategy_manifest.json` 只保留版本/冻结时间/复核日期/哈希，不再写策略参数；`data/walkforward.json` 不再包含每只入选参数；源码仍公开。
- **清理**：移除旧 `app.go`、`cmd/wasm`、`docs/index.html`、`internal/quant/wasm.go`。
- 运维手册见 [docs/OPERATIONS.md](docs/OPERATIONS.md)。
