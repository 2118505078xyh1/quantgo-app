# QuantGo（网页为主 · 原 App 仓库）

> **当前主线：网页版（GitHub Pages）**。自 v0.2.0 起暂停 APK / Windows 发版（Releases 仅作存档），专注网页；行情快照由 GitHub Actions 定时生成并随网页发布。

只研究两只 ETF 的量化工具：**纳指 ETF 国泰（513100）** 与 **酒 ETF 鹏华（512690）**。
同一套 Go 代码打包 **Android arm64 APK** 与 **Windows 安装包**，自动更新行情数据，也支持 App 内检查新版本（NSGo updater）。

## 入口

- **网页版（主线）**：<https://2118505078xyh1.github.io/quantgo-app/> —— 免安装，手机/电脑浏览器直接打开；页面每 60 秒检查新快照。
- APK / Windows 安装包：已暂停发版，最后版本 **v0.2.0** 见 [Releases](https://github.com/2118505078xyh1/quantgo-app/releases)（仅存档，不再更新）。

## 网页数据如何更新（GitHub Actions 定时快照）

- `.github/workflows/pages.yml` 每 30 分钟（以及 push main、手动触发）在 GitHub Actions 上运行 `go run ./cmd/snapshot -out web-dist/snapshot.json`：
  - 抓新浪日线（两只 ETF 各 1970 根）与 512690 的 60/30 分钟线；
  - 用与 App 相同的 `internal/quant` 内核计算两只 ETF 各自策略（TREAD / MACD0+波动率闸门）的快照并写 JSON；
  - 静态页与 `snapshot.json` 一起通过 `actions/deploy-pages` 发布到 GitHub Pages（同源读取，**浏览器无 CORS 问题**）。
- 网页页面上显示「行情快照生成于」时间；网络失败时旧快照继续保留，下一轮任务再覆盖。

## 功能（网页与 App 共用内核）

- **只看两只 ETF**：纳指 513100（跨境 ETF · T+0，跟踪纳斯达克 100）与白酒 512690（股票型 ETF · T+1，跟踪中证酒指数）。
- **行情自动更新**：启动即抓取新浪日线（各 1970 根）与 512690 的 60/30 分钟线，每 30 分钟自动刷新一次；也可点「刷新数据」。数据缓存到本机存储，断网时展示上次快照。
- **研究内容**（与 [quantgo](https://github.com/2118505078xyh1/quantgo) 的回测引擎口径一致）：
  - **统一从 2020-01-02 起算**（指标用更早的数据预热，净值只从这一天之后计算），策略预设（各自经过参数邻域与 IS/OOS 检验，均跑赢买入持有）：
    - **纳指 513100：TREAD 突破 + 移动止损** —— 收盘 > 过去 15 日最高价且收盘 > MA50 时次日开盘买入；收盘 < 持仓期最高收盘 × (1 − 4%) 时次日开盘离场；离场后重新满足入场条件再买回。2020 起：+318.36% vs 持有 +240.74%，最大回撤 -15.43% vs -28.57%，夏普 1.35 vs 0.72；
    - **白酒 512690：MACD0 + 波动率闸门（5/20/5，20 日年化波动 < 32%）** —— DIF 上穿 DEA 且 DIF>0 时次日开盘满仓；DIF 下穿 DEA 或已实现波动率超阈值时次日开盘空仓。2020 起：+211.81% vs 持有 +7.59%，最大回撤 -10.06% vs -66.44%，夏普 1.20 vs 0.09；
  - 与「买入持有」对照：总收益、年化、最大回撤、夏普、超额、Alpha/Beta、成交笔数；
  - 策略净值 vs 持有曲线、价格曲线与最近买卖点（Canvas 绘制）；
  - 分年度收益、参数稳健性（513100：TREAD 12/3.5%/50、12/4%/50、20/4%/50、15/4.5%/50；512690：MACD0 6/20/5、8/20/5 与 20 日波动门槛 30%/35%）、分钟执行校验（512690 的 60/30 分钟 bar 撮合 vs 日线成交）；
  - 前复权：513100 在 2022-01-14 前 ×0.2（份额 1→5）；512690 在 2021-05-17 前 ×0.5（份额 1→2）、2021-12-31 前 ×0.965/(0.965+0.35)（每份分红 0.35 元）。
- **组合层（四层框架）**：两只 ETF 不再是「二选一」，而是一条组合的两条腿：
  - **Layer 0 资产层**：513100 与 512690 策略日收益相关系数约 **0.07**（近零相关，是组合能稳定的前提）；
  - **Layer 1 状态层**：用两腿等权价格指数判 进攻 / 中性 / 防御 三态（MA200 ±2% 滞回 + MA200 20 日斜率 + 20 日年化波动 > 35%），风险预算 100% / 100% / 70%；**闸门只作用在组合层，不叠加到单资产**；
  - **Layer 2 卫星层**：每腿用自己的既有策略（TREAD / MACD0+波动率）决定这条腿买多少，输出 0..1；
  - **Layer 3 组合层**：逆波动分配（1/σ 归一）+ 组合年化波动目标 25% + 目标仓位再平衡；不设核心底仓（CoreFraction=0）。
  - 组合口径在**一个现金账户**里逐日撮合（lag=1、整手、涨跌停、量限、T+1 按腿），基准 = **同样资金分配的混合持有**（各腿一直拿着自己的 ETF）。2020-01-02 ~ 2026-12-28：组合 +267.50% vs 混合持有 +137.27%（超额 +130.22%），最大回撤 -8.78% vs -30.60%，夏普 1.75 vs 0.54，年度胜率 5/7；IS（2020-2023）+81.73% vs +72.89%、OOS（2024-2026）+61.79% vs +30.51%，3 倍成本后仍 +252%。
- **成本与规则**：ETF 佣金 0.025%（最低 5 元、免印花税）、滑点 0.025%、冲击 0.1、100 股/手、±10% 涨跌停、量限 10%、T+1/T+0 按标的区分。
- **版本自动更新**：NSGo updater 校验 GitHub Release 的 `nsgo-update.yaml`（Ed25519 签名）并下载安装新包；App 顶部有「检查更新」。
- **纳指分钟线说明**：新浪 513100 的分钟线源端早盘 bar 不完整，因此 App 对纳指只做日线研究；512690 的分钟线完整，附 60/30 分钟执行校验。

> ⚠️ 仅用于量化研究，不构成任何投资建议。历史回测不代表未来收益。

## 开发与测试

需要 Go 1.27.5+（`go.mod` 已固定 `tool github.com/nsgo-dev/nsgo/cmd/nsgo`，无需单独安装 nsgo）。

```sh
# 生成图标（assets/logo.svg → assets/Icon.png）
go generate .

# 纯逻辑测试（抓取解析、前复权、MACD0、回测、快照）
go test ./internal/...

# 全部测试（含 NSGo 界面测试）
go test ./...

# 桌面开发运行
go tool nsgo dev

# 打包（需要 keys/ 下的签名与更新密钥，见 scripts/release.sh）
go tool nsgo build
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

App 内「检查更新」读取 GitHub Release 的最新 `nsgo-update.yaml`；Android 首次安装需要允许「安装未知应用」。

## 目录

```
app.go                 NSGo 界面（两只 ETF 卡片、Canvas 图表、自动刷新/版本更新）
internal/quant/        纯 Go 内核：新浪 JSONP 解析、前复权、TREAD / MACD0+波动率、撮合回测、快照
cmd/snapshot/          Actions 用：抓行情 → 计算快照 → 写 snapshot.json
assets/                logo.svg 与生成的 Icon.png
cmd/genicon/           SVG → PNG 图标生成器
docs/index.html        网页看板（GitHub Pages，读取同源 snapshot.json）
scripts/release.sh     一键构建并发布 GitHub Release
nsgo.yaml              应用配置（图标、目标平台、签名、更新）
```

## 许可证

GPL-3.0，与 [quantgo](https://github.com/2118505078xyh1/quantgo) 一致。
