# QuantGo（网页为主 · 多资产 ETF 量化看板）

> **当前主线：网页版（GitHub Pages）**。APK / Windows 安装包自 v0.2.0 起暂停发版（Releases 仅作存档），仓库现在是一个**浏览器直连行情、实时计算的 14 只 ETF 量化看板**。

## 入口

- **网页版**：<https://2118505078xyh1.github.io/quantgo-app/> —— 手机/电脑浏览器直接打开，无需安装。
- 页面顶部可输入密码解锁详细策略信息；默认只展示年化、回撤、夏普、月度胜率与当前持仓。
- APK / Windows 旧版：暂停更新，最后版本 **v0.2.0** 见 [Releases](https://github.com/2118505078xyh1/quantgo-app/releases)（仅存档）。

## 网页如何更新

- **主路径（不依赖 Actions 定时任务）**：页面每次打开以及每 5 分钟，用 JSONP 直连新浪日线（14 只 ETF 各 1970 根 + 512690 的 60/30 分钟线）与 `hfq.js` 动态复权事件，在浏览器里调用同一套 Go 内核编译的 `quant.wasm`（`cmd/wasm` → `internal/quant/wasm.go`）实时重算并渲染。页面顶部显示「直连新浪行情 · 更新于 …」。
- **兜底路径**：`.github/workflows/pages.yml` 在 push main、手动触发以及 `schedule`（UTC 每小时 :07 / :37）时，在 GitHub Actions 上运行 `go run ./cmd/snapshot -out web-dist/snapshot.json`，并构建 `quant.wasm` / `wasm_exec.js` 发布到 GitHub Pages。直连失败（离线/脚本被拦）时自动退回读取同源 `snapshot.json`。
- 两种路径共用 `internal/quant.BuildSnapshot`，口径一致；浏览器读 JSONP 与同源文件没有 CORS 问题。
- **双数据源校验**：Actions 生成 `snapshot.json` 时，会用腾讯前复权日线与新浪日线逐只比对最新收盘价/日期（`source_checks`，不一致会打印告警）；页面实时拉取腾讯行情计算 QDII/LOF 的 IOPV 溢价率。
- **2027 纸面表现自动记录**：`snapshot.paper` 从 `2027-01-01` 起用固定策略自动计算纸面净值/年化/回撤/夏普/月度胜率（数据未到 2027 时显示等待），网页每次打开自动更新，不需要手动记账。
- **动态前复权**：每次抓取/打开都读取新浪 `hfq.js` 的分红、拆分事件并自动生成前复权因子（`internal/quant/hfq.go`），新发生的除权除息无需改代码；抓取失败时回退到内置静态因子。
- **持久化模拟盘账本**：Actions 每次运行都会执行 `cmd/paper` 推进 `paper/ledger.json`，有新交易日时自动提交回仓库，并复制为同源 `paper_ledger.json` 供网页展示；账本中的持仓遇到新分红/拆分时自动入账（现金分红计入现金、份额折算调整股数）。
- GitHub Actions 的 `schedule` 在高峰期可能延迟或丢触发；页面自带直连实时计算，不受其影响。

## 页面功能

- **研究池 ETF**：纳指 513100、白酒 512690、黄金 518880、白银 161226、原油 501018、豆粕 159985、标普500 513500、沪深300 510300、德国DAX 513030、日经225 513520、红利低波 512890、创业板 159915、通信 515880、煤炭 515220。
  - A 股暂无小麦期货 ETF，以豆粕 ETF 作农产品腿替代。
- **每只标的卡片**：可见区域只显示策略年化、基准年化、年化超额、最大回撤、夏普、月度胜率、当前持有/空仓与最新价；详细策略名称、参数、曲线、年度/月度明细、参数稳健性、分钟校验和最近成交在输入密码后展开。
- **组合卡片**：14 只 ETF 各自出信号；组合最多同时持有 6 只、等权、可空仓；展示策略年化、基准年化、年化超额、最大回撤、夏普、月度胜率、当前持仓权重与现金、组合净值曲线；规则说明与历史明细同样需要密码解锁。
- **月度胜率**：组合与每只标的都统计自然月收益，区分「月度跑赢基准比例」与「月度正收益比例」。
- **口径**：统一从 2021-01-01 起算至 2026-12-31（指标用更早数据预热）；前复权（动态读取新浪 hfq.js）；ETF 成本（佣金 0.025%、最低 5 元、免印花税、滑点 0.025%、冲击 0.1）、100 股/手、±10% 涨跌停、量限 10%、T+1/T+0 按标的；量限与冲击成本用前一根 bar 的成交量/额（开盘已知）。
- **详细策略信息保护**：页面上方输入密码解锁；代码只存密码的 SHA-256，每天最多尝试 5 次，记录在浏览器 localStorage（次日重置）。这是**前端软遮挡**，不是真正加密——`snapshot.json`、`quant.wasm` 与页面脚本仍公开可读，需要真正保护必须上服务端鉴权或 Cloudflare Access 等。
- 页面默认不展示策略细节、参数与总收益；口径与样本外提示收起在受保护的页脚说明里。

## 模拟盘与实盘前检查

- **纸面模拟盘工具**：`go run ./cmd/paper -cash 100000 -ledger paper/ledger.json`（初始化加 `-reset`）。每个交易日收盘后运行一次：按上一交易日收盘确定的目标权重，在当日开盘模拟成交（整手 100 股、佣金 0.025% 最低 5 元、滑点 0.025%、±10% 涨跌停、前一日成交量 10% 限），收盘盯市并记录净值/回撤，输出下一交易日目标权重与当前持仓。不连接券商、不自动下单。
- **`paper/ledger.json`**：已初始化的模拟盘账本（基准日 2026-12-29，初始资金 10 万）。Actions 每次运行会自动推进并提交（仅在出现新交易日时写入）；本地运行 `go run ./cmd/paper` 也会用同一份账本累积真实时间的前向记录。
- **回撤提示**：组合卡片显示当前回撤；模拟盘工具在回撤超过 10% / 15% 时给出降仓/暂停开新仓提示。
- **QDII/LOF 溢价提示/可选过滤**：页面持仓列表与标的卡片显示实时溢价（>3% 标黄提示）。回测用的是包含溢价的市场价格，并没有单独溢价因子/过滤；因此模拟盘工具默认 `-max-premium 0`（只展示、不过滤），手动传 `-max-premium 0.03` 才会在溢价超过 3% 时跳过买入（该过滤未经过历史回测验证，开启后会偏离回测结果）。
- **实盘前仍需**：至少 3~6 个月纸面跟踪；独立数据源复核复权；QDII/LOF 溢价与流动性过滤；券商下单、持仓对账、异常告警与操作日志。当前仓库不构成自动交易系统。

> ⚠️ 仅用于量化研究，不构成任何投资建议。历史回测不代表未来收益。

## 开发与测试

需要 Go 1.27.5+（`go.mod` 已固定 `tool github.com/nsgo-dev/nsgo/cmd/nsgo`，无需单独安装 nsgo）。

```sh
# 生成图标（assets/logo.svg → assets/Icon.png）
go generate .

# 纯逻辑测试（抓取解析、前复权、策略计算、回测、快照、组合）
go test ./internal/...

# 全部测试（含 NSGo 界面测试）
go test ./...

# 桌面开发运行旧 App
go tool nsgo dev

# 打包旧 App（需要 keys/ 下的签名与更新密钥，见 scripts/release.sh）
go tool nsgo build
```

研究辅助命令（不暴露策略细节）：

```sh
# 对研究池做策略网格搜索（读新浪行情，输出本地 JSON 供研究）
go run ./cmd/strategysearch -top 8 -out search.json

# 滚动样本外检验（2020-2023 选策略锁定，跑 2024-2026）
go run ./cmd/walkforward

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
app.go                 NSGo 旧版界面（已暂停发版）
internal/quant/        纯 Go 内核：行情解析、前复权、策略计算、撮合回测、组合、快照、wasm 入口
cmd/snapshot/          Actions 用：抓行情 → 计算快照 → 写 snapshot.json
cmd/wasm/              编译 quant.wasm：网页在浏览器里用同一套 Go 内核实时计算
cmd/strategysearch/    研究用：策略网格搜索
cmd/walkforward/       研究用：滚动样本外检验
cmd/paper/             纸面模拟盘：按目标权重次日开盘模拟成交、盯市与回撤记录
paper/ledger.json      模拟盘账本（初始资金 10 万，基准日 2026-12-29）
docs/index.html        网页看板（直连新浪 + quant.wasm 实时计算，snapshot.json 兜底）
assets/                logo.svg 与生成的 Icon.png
cmd/genicon/           SVG → PNG 图标生成器
scripts/release.sh     一键构建并发布 GitHub Release
nsgo.yaml              旧 App 配置（图标、目标平台、签名、更新）
```

## 许可证

GPL-3.0，与 [quantgo](https://github.com/2118505078xyh1/quantgo) 一致。
