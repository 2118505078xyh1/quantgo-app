// Command QuantGo 是一个 13 只 ETF 研究池（各自策略信号 + 组合层选强等权）的 NSGo 原生 App：
// 自动更新行情、MACD0 趋势策略 vs 持有、分年度/参数稳健性/分钟执行校验。
//
//go:generate go run ./cmd/genicon
package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/updater"

	"quantgoapp/internal/quant"
)

var (
	cBg    = core.RGB(0x0b1020)
	cCard  = core.RGB(0x121a2e)
	cLine  = core.RGB(0x1f2b46)
	cTile  = core.RGB(0x0e1628)
	cText  = core.RGB(0xe6edf7)
	cMuted = core.RGB(0x8b9bb5)
	cGold  = core.RGB(0xf0b85c)
	cBlue  = core.RGB(0x5aa7ff)
	cRed   = core.RGB(0xef5353)
	cGreen = core.RGB(0x23b26b)
)

// Root 是 App 入口：每 30 分钟自动更新行情，也支持下拉/按钮手动刷新与版本更新检查。
func Root(cx *core.Scope) core.Node {
	return rootWithLoader(cx, quant.FetchSnapshot)
}

func rootWithLoader(cx *core.Scope, loader func(context.Context) (quant.Snapshot, error)) core.Node {
	cx.SetAppearance(core.AppearanceDark)
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto})

	snap := core.NewPersisted[quant.Snapshot](cx, "snapshot_v1", quant.Snapshot{}, core.PersistOptions{Version: 1})
	busy := core.NewSignal(cx, false)
	status := core.NewSignal(cx, "首次加载，正在获取行情…")
	if s := snap.GetUntracked(); s.FetchedAt != "" {
		status.Set("本地缓存：" + s.FetchedAt)
	}

	ctx := cx.Context()
	var refresh func()
	refresh = func() {
		if busy.Get() {
			return
		}
		busy.Set(true)
		status.Set("正在更新行情（新浪日线 + 白酒分钟线）…")
		go func() {
			s, err := loader(ctx)
			cx.Post(func() {
				if err != nil {
					status.Set("更新失败：" + err.Error() + "（保留上次缓存）")
					busy.Set(false)
					return
				}
				if e := snap.Set(s); e != nil {
					status.Set("已更新 " + s.FetchedAt + "（缓存写入失败：" + e.Error() + "）")
				} else {
					status.Set("已更新 " + s.FetchedAt)
				}
				busy.Set(false)
			})
		}()
	}

	// 启动后刷新一次，并每 30 分钟自动更新。
	cx.AfterFunc(150*time.Millisecond, refresh)
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cx.Post(refresh)
			}
		}
	}()

	header := core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8,
			Padding: core.Symmetric(10, 14), Background: cBg,
			BorderColor: cLine, Borders: core.Edges{Bottom: 1},
		},
		Children: []core.Node{
			core.View{Style: core.Style{FlexGrow: 1, Gap: 2}, Children: []core.Node{
				core.Text{Content: "QuantGo", Style: core.Style{FontSize: 20, FontWeight: core.FontWeightBold, Color: cText}},
				core.Text{Content: "13 只 ETF 研究池 · 各自信号 · 组合最多持有 5 只等权", Style: core.Style{FontSize: 11, Color: cMuted}},
			}},
			ui.Button{
				TextFunc: func() string {
					if busy.Get() {
						return "更新中…"
					}
					return "刷新数据"
				},
				OnPress:  refresh,
				Disabled: func() bool { return busy.Get() },
				TestID:   "refresh",
			},
			ui.Button{Text: "检查更新", Variant: ui.ButtonGhost, OnPress: func() { updater.Check(cx) }, TestID: "check-update"},
		},
	}

	statusLine := core.View{
		Style: core.Style{Direction: core.Row, Gap: 6, Padding: core.Symmetric(5, 14), Background: cBg, AlignItems: core.AlignCenter},
		Children: []core.Node{
			core.Text{TestID: "status", ContentFunc: func() string { return status.Get() }, Style: core.Style{FontSize: 11, Color: cMuted, FlexGrow: 1}},
			core.Text{Content: "自动更新：每 30 分钟", Style: core.Style{FontSize: 11, Color: cMuted}},
		},
	}

	body := core.Dynamic(func(cx *core.Scope) core.Node {
		return bodyFor(snap.Get(), refresh)
	})

	return core.View{
		TestID: "root",
		Style:  core.Style{FlexGrow: 1, Background: cBg, PaddingEnv: core.EnvAll(core.EnvSafeArea)},
		Children: []core.Node{
			header,
			statusLine,
			core.Scroll{Style: core.Style{FlexGrow: 1, Padding: core.Symmetric(8, 12)}, Children: []core.Node{body}},
		},
	}
}

func bodyFor(snap quant.Snapshot, refresh func()) core.Node {
	if len(snap.Assets) == 0 {
		return core.View{
			Style: core.Style{Gap: 12, Padding: core.All(24), AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: "正在获取研究池 ETF 的行情数据…", Style: core.Style{FontSize: 14, Color: cMuted}},
				ui.Button{Text: "立即刷新", OnPress: refresh, TestID: "refresh-empty"},
			},
		}
	}
	children := make([]core.Node, 0, len(snap.Assets)+3)
	if snap.FetchedAt != "" {
		children = append(children, core.Text{Content: "数据快照：" + snap.FetchedAt, Style: core.Style{FontSize: 11, Color: cMuted}})
	}
	children = append(children, portfolioCard(snap.Portfolio))
	for _, a := range snap.Assets {
		children = append(children, assetCard(a))
	}
	children = append(children, core.Text{
		Content: "策略：纳指 513100 用 TREAD 突破+移动止损（15 日新高且收盘>MA50 入场；自持仓最高收盘回撤 4% 离场；再满足条件买回）；白酒 512690 用 MACD0 + 波动率闸门（5/20/5：DIF 上穿 DEA 且 DIF>0 满仓，下穿 DEA 或 20 日年化波动>32% 空仓）。统一从 2020-01-02 起算；ETF 成本、±10% 涨跌停、量限 10%、T+1/T+0、前复权日线。仅用于量化研究，不构成投资建议。",
		Style:   core.Style{FontSize: 11, Color: cMuted},
	})
	return core.View{Style: core.Style{Gap: 12}, Children: children}
}

func pct(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "-"
	}
	return fmt.Sprintf("%+.2f%%", v*100)
}

func num(v float64, d int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "-"
	}
	return fmt.Sprintf("%.*f", d, v)
}

func pctColor(v float64) core.Color {
	if v >= 0 {
		return cRed
	}
	return cGreen
}

// regimeColor 状态灯配色：进攻=绿、中性=金、防御=红。
func regimeColor(r quant.Regime) (bg, border, fg core.Color) {
	switch r {
	case quant.RegimeAttack:
		return core.RGB(0x12291c), core.RGB(0x23b26b), core.RGB(0x6ee7a8)
	case quant.RegimeDefense:
		return core.RGB(0x33161b), cRed, core.RGB(0xff9c9c)
	default:
		return core.RGB(0x2b2712), cGold, core.RGB(0xf5cd8e)
	}
}

// portfolioCard 组合卡片：13 只 ETF 各自信号、最多 5 只等权、指标与年度胜率表。
func portfolioCard(p quant.PortfolioResult) core.Node {
	if p.Error != "" {
		return core.View{
			TestID: "card-portfolio",
			Style:  core.Style{Background: cCard, BorderWidth: 1, BorderColor: cLine, CornerRadius: 12, Padding: core.All(12), Gap: 6},
			Children: []core.Node{
				core.Text{Content: "组合 · 13 只 ETF 各自信号", Style: core.Style{FontSize: 17, FontWeight: core.FontWeightBold, Color: cText}},
				core.Text{Content: "组合数据错误：" + p.Error, Style: core.Style{FontSize: 12, Color: cRed}},
			},
		}
	}
	m := p.Metrics
	bg, border, fg := regimeColor(p.State)
	headKids := []core.Node{
		core.Text{Content: "组合 · 13 只 ETF 各自信号", Style: core.Style{FontSize: 17, FontWeight: core.FontWeightBold, Color: cText}},
	}
	if p.UseRegime {
		headKids = append(headKids, pill("状态灯："+p.StateText, bg, border, fg))
	}
	headKids = append(headKids,
		pill("敞口 "+pct(p.Exposure), cTile, cLine, cMuted),
		pill("平均两两相关 "+num(p.Correlation, 3), cTile, cLine, cMuted),
		pill(fmt.Sprintf("年度胜率 %d/%d", p.YearWins, p.YearTotal), core.RGB(0x332713), cGold, core.RGB(0xf5cd8e)),
	)
	if p.MaxHoldings > 0 {
		headKids = append(headKids, pill(fmt.Sprintf("持仓 %d / %d", p.Holdings, p.MaxHoldings), cTile, cLine, cMuted))
	}
	if p.MonthTotal > 0 {
		headKids = append(headKids, pill(fmt.Sprintf("月度胜率 %.1f%%", 100*float64(p.MonthWins)/float64(p.MonthTotal)), core.RGB(0x122a44), cBlue, core.RGB(0x9cc9ff)))
	}
	head := core.View{
		Style:    core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter, Wrap: core.Wrap},
		Children: headKids,
	}
	benchText := "等权持有全部 13 只 ETF"
	if p.WeightMode != "equal" {
		benchText = "按基准权重持有全部 ETF"
	}
	meta := core.Text{
		Content: fmt.Sprintf("区间 %s ~ %s（%d 日）· 基准 = %s · 最多同时持有 5 只，等权，可空仓", p.Start, p.End, p.Days, benchText),
		Style:   core.Style{FontSize: 11, Color: cMuted},
	}
	metricRows := []core.Node{
		tileRow(
			tile("组合总收益", pct(m.Total), pctColor(m.Total), 14),
			tile("混合持有", pct(m.BenchTotal), pctColor(m.BenchTotal), 14),
		),
		tileRow(
			tile("超额", pct(m.Excess), pctColor(m.Excess), 14),
			tile("年化（组合/基准）", pct(m.CAGR)+" / "+pct(m.BenchCAGR), cText, 11),
		),
		tileRow(
			tile("最大回撤（组合/基准）", pct(m.MDD)+" / "+pct(m.BenchMDD), cText, 11),
			tile("夏普（组合/基准）", num(m.Sharpe, 2)+" / "+num(m.BenchSharpe, 2), cText, 12),
		),
		tileRow(
			tile("IS 2020-2023", pct(p.IS.Total)+" / "+pct(p.IS.BenchTotal), pctColor(p.IS.Excess), 11),
			tile("OOS 2024-2026", pct(p.OOS.Total)+" / "+pct(p.OOS.BenchTotal), pctColor(p.OOS.Excess), 11),
		),
		tileRow(
			tile("3 倍成本（压力）", pct(p.Stress.Total)+" / "+pct(p.Stress.BenchTotal), pctColor(p.Stress.Excess), 11),
			tile("选强规则", "等权 · 风险调整动量", cText, 11),
		),
	}

	// 两条腿
	var legNodes []core.Node
	for _, l := range p.Legs {
		lbg, lb, lfg := regimeColor(l.State)
		legNodes = append(legNodes,
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter}, Children: []core.Node{
				core.Text{Content: l.Code + " " + l.Name, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold, Color: cText}},
				pill(l.StateText, lbg, lb, lfg),
			}},
			core.Text{Content: fmt.Sprintf("当前权重 %s · 信号 %s · 年化波动 %s", pct(l.Weight), pct(l.Signal), pct(l.Vol)),
				Style: core.Style{FontSize: 11, Color: cMuted}},
			core.Text{Content: fmt.Sprintf("单腿策略 %s vs 自身持有 %s", pct(l.Total), pct(l.BenchTotal)),
				Style: core.Style{FontSize: 11, Color: pctColor(l.Total - l.BenchTotal)}},
		)
	}

	// 状态灯历史（最近 30 日）
	var stateDots []core.Node
	ss := p.StateSeries
	if len(ss) > 30 {
		ss = ss[len(ss)-30:]
	}
	for _, r := range ss {
		c := cGold
		if r == quant.RegimeAttack {
			c = core.RGB(0x23b26b)
		} else if r == quant.RegimeDefense {
			c = cRed
		}
		stateDots = append(stateDots, core.View{Style: core.Style{Width: core.Pt(4), Height: core.Pt(12), Background: c}})
	}

	// 年度胜率表
	yearNodes := []core.Node{tableRow([]cell{{"结果", 0}, {"组合", 0}, {"混合持有", 0}, {"超额", 0}}, []float32{0.7, 1.2, 1.2, 1.2}, true, 11)}
	for _, y := range p.Yearly {
		mark := "输"
		color := cGreen
		if y.Strategy > y.Bench {
			mark = "赢"
			color = cRed
		}
		yearNodes = append(yearNodes, tableRow([]cell{
			{mark, color},
			{pct(y.Strategy), pctColor(y.Strategy)},
			{pct(y.Bench), pctColor(y.Bench)},
			{pct(y.Excess), pctColor(y.Excess)},
		}, []float32{0.7, 1.2, 1.2, 1.2}, false, 11))
	}

	cardChildren := []core.Node{
		head, meta,
		core.View{Style: core.Style{Gap: 6, Margin: core.Edges{Top: 4}}, Children: metricRows},
		section("Layer 1 · 13 只 ETF 与各自信号", legNodes...),
	}
	if p.UseRegime {
		cardChildren = append(cardChildren, section("状态灯历史（最近 30 日）", stateDots...))
	}
	cardChildren = append(cardChildren, section("Layer 2 · 等权 + 最多 5 只（下面是年度胜率表）", yearNodes...))
	return core.View{
		TestID: "card-portfolio",
		Style: core.Style{
			Background: cCard, BorderWidth: 1, BorderColor: cLine, CornerRadius: 12,
			Padding: core.All(12), Gap: 6,
		},
		Children: cardChildren,
	}
}

func pill(text string, bg, border, fg core.Color) core.Node {
	return core.View{
		Style: core.Style{
			Padding: core.Symmetric(2, 8), CornerRadius: 8, Background: bg,
			BorderWidth: 1, BorderColor: border,
		},
		Children: []core.Node{core.Text{Content: text, Style: core.Style{FontSize: 11, Color: fg}}},
	}
}

func tile(label, value string, color core.Color, size core.Points) core.Node {
	return core.View{
		Style: core.Style{
			FlexGrow: 1, Background: cTile, BorderWidth: 1, BorderColor: cLine,
			CornerRadius: 8, Padding: core.Symmetric(6, 8), Gap: 2,
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{FontSize: 10, Color: cMuted}},
			core.Text{Content: value, Style: core.Style{FontSize: size, FontWeight: core.FontWeightBold, Color: color}},
		},
	}
}

func tileRow(left, right core.Node) core.Node {
	return core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: []core.Node{left, right}}
}

type chartLine struct {
	Name  string
	Color core.Color
	Data  []float64
}

type chartMarker struct {
	Date  string
	Value float64
	Color core.Color
}

func drawChart(d *core.Drawing, size core.Size, lines []chartLine, dates []string, markers []chartMarker, digits int) {
	W, H := float32(size.Width), float32(size.Height)
	if W <= 0 || H <= 0 || len(lines) == 0 || len(lines[0].Data) == 0 {
		return
	}
	n := len(lines[0].Data)
	for _, ln := range lines {
		if len(ln.Data) < n {
			n = len(ln.Data)
		}
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, ln := range lines {
		for _, v := range ln.Data[:n] {
			if v < lo {
				lo = v
			}
			if v > hi {
				hi = v
			}
		}
	}
	if !(hi > lo) {
		hi = lo + 1
	}
	pad := (hi - lo) * 0.08
	hi += pad
	lo -= pad
	const L, R, T, B = float32(50), float32(8), float32(16), float32(22)
	font := core.Font{Size: 11}
	for g := 0; g <= 4; g++ {
		gy := T + (H-T-B)*float32(g)/4
		gv := hi - (hi-lo)*float64(g)/4
		d.SetStrokeColor(cLine).SetLineWidth(1).BeginPath().MoveTo(L, gy).LineTo(W-R, gy).Stroke()
		d.SetFillColor(cMuted).SetTextAlign(core.TextAlignRight).FillText(fmt.Sprintf("%.*f", digits, gv), L-5, gy+3, font)
	}
	if len(dates) >= n {
		d.SetFillColor(cMuted).SetTextAlign(core.TextAlignCenter)
		for _, idx := range []int{0, (n - 1) / 2, n - 1} {
			x := L + (W-L-R)*(float32(idx)/float32(maxInt(n-1, 1)))
			d.FillText(dates[idx], x, H-6, font)
		}
	}
	for _, ln := range lines {
		d.SetStrokeColor(ln.Color).SetLineWidth(1.8).BeginPath()
		for i := 0; i < n; i++ {
			x := L + (W-L-R)*(float32(i)/float32(maxInt(n-1, 1)))
			y := T + (H-T-B)*float32((hi-ln.Data[i])/(hi-lo))
			if i == 0 {
				d.MoveTo(x, y)
			} else {
				d.LineTo(x, y)
			}
		}
		d.Stroke()
	}
	if len(markers) > 0 && len(dates) >= n {
		for _, m := range markers {
			idx := n - 1
			for i := 0; i < n && i < len(dates); i++ {
				if dates[i] >= m.Date {
					idx = i
					break
				}
			}
			x := L + (W-L-R)*(float32(idx)/float32(maxInt(n-1, 1)))
			y := T + (H-T-B)*float32((hi-m.Value)/(hi-lo))
			d.SetFillColor(m.Color).BeginPath().Arc(x, y, 3.5, 0, float32(2*math.Pi), false).Fill()
		}
	}
	lx := L + 2
	d.SetTextAlign(core.TextAlignLeft)
	for _, ln := range lines {
		d.SetFillColor(ln.Color).FillText("■ "+ln.Name, lx, 12, font)
		lx += 16 + float32(len(ln.Name))*11
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type cell struct {
	Text  string
	Color core.Color
}

func tableRow(cells []cell, weights []float32, header bool, fontSize core.Points) core.Node {
	children := make([]core.Node, 0, len(cells))
	for i, c := range cells {
		w := float32(1)
		if i < len(weights) && weights[i] > 0 {
			w = weights[i]
		}
		align := core.TextAlignRight
		if i == 0 {
			align = core.TextAlignLeft
		}
		col := c.Color
		if col == 0 {
			if header {
				col = cMuted
			} else {
				col = cText
			}
		}
		children = append(children, core.View{
			Style: core.Style{FlexGrow: w},
			Children: []core.Node{core.Text{
				Content: c.Text,
				Style:   core.Style{FontSize: fontSize, Color: col, TextAlign: align},
			}},
		})
	}
	return core.View{
		Style: core.Style{
			Direction: core.Row, Gap: 4, Padding: core.Symmetric(4, 2),
			BorderColor: cLine, Borders: core.Edges{Bottom: 1},
		},
		Children: children,
	}
}

func section(title string, children ...core.Node) core.Node {
	kids := make([]core.Node, 0, len(children)+1)
	kids = append(kids, core.Text{Content: title, Style: core.Style{FontSize: 12, FontWeight: core.FontWeightSemibold, Color: core.RGB(0x9fb3d6)}})
	kids = append(kids, children...)
	return core.View{Style: core.Style{Gap: 3, Margin: core.Edges{Top: 6}}, Children: kids}
}

func assetCard(a quant.AssetResult) core.Node {
	if a.Error != "" {
		return core.View{
			Style: core.Style{Background: cCard, BorderWidth: 1, BorderColor: cLine, CornerRadius: 12, Padding: core.All(12)},
			Children: []core.Node{
				core.Text{Content: a.Name + " " + a.Code, Style: core.Style{FontSize: 16, FontWeight: core.FontWeightBold, Color: cText}},
				core.Text{Content: "研究数据错误：" + a.Error, Style: core.Style{FontSize: 12, Color: cRed}},
			},
		}
	}
	m := a.Metrics
	chgColor := pctColor(a.ChangePct)
	targetBg, targetBorder, targetFg := core.RGB(0x17263a), core.RGB(0x2f5a7a), core.RGB(0x9fc6e8)
	if a.Target >= 0.5 {
		targetBg, targetBorder, targetFg = core.RGB(0x3a1f22), cRed, core.RGB(0xff8a8a)
	}
	betterText := "长期对比：持有更强"
	betterBg, betterBorder, betterFg := core.RGB(0x122a44), cBlue, core.RGB(0x9cc9ff)
	if a.Strategy == "hold" {
		betterText = "长期持有 · 不做择时"
	} else if a.Better != "hold" {
		short := a.StrategyShort
		if short == "" {
			short = "策略"
		}
		betterText = "长期对比：" + short + "更强"
		betterBg, betterBorder, betterFg = core.RGB(0x332713), cGold, core.RGB(0xf5cd8e)
	}

	head := core.View{
		Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter},
		Children: []core.Node{
			core.View{Style: core.Style{FlexGrow: 1, Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter, Wrap: core.Wrap}, Children: []core.Node{
				core.Text{Content: a.Name, Style: core.Style{FontSize: 17, FontWeight: core.FontWeightBold, Color: cText}},
				core.Text{Content: a.Code, Style: core.Style{FontSize: 12, Color: cMuted}},
			}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 4, AlignItems: core.AlignCenter}, Children: []core.Node{
				core.Text{Content: num(a.Close, 3), Style: core.Style{FontSize: 16, FontWeight: core.FontWeightBold, Color: cText}},
				core.Text{Content: pct(a.ChangePct), Style: core.Style{FontSize: 12, Color: chgColor}},
			}},
		},
	}

	pills := core.View{
		Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap},
		Children: []core.Node{
			pill(a.Kind, cTile, cLine, cMuted),
			pill("跟踪 "+a.Index, cTile, cLine, cMuted),
			pill("当前："+a.TargetText, targetBg, targetBorder, targetFg),
			pill(betterText, betterBg, betterBorder, betterFg),
		},
	}
	meta := core.Text{
		Content: fmt.Sprintf("最新 %s · 策略 %s（%s） · 数据 %s ~ %s（%d 日）", a.Date, a.StrategyName, a.Params, m.Start, m.End, m.Days),
		Style:   core.Style{FontSize: 11, Color: cMuted},
	}

	metricRows := []core.Node{
		tileRow(
			tile("策略总收益", pct(m.Total), pctColor(m.Total), 14),
			tile("持有总收益", pct(m.BenchTotal), pctColor(m.BenchTotal), 14),
		),
		tileRow(
			tile("超额（策略−持有）", pct(m.Excess), pctColor(m.Excess), 14),
			tile("年化（策略 / 持有）", pct(m.CAGR)+" / "+pct(m.BenchCAGR), cText, 11),
		),
		tileRow(
			tile("最大回撤（策略 / 持有）", pct(m.MDD)+" / "+pct(m.BenchMDD), cText, 11),
			tile("夏普（策略 / 持有）", num(m.Sharpe, 2)+" / "+num(m.BenchSharpe, 2), cText, 12),
		),
		tileRow(
			tile("Alpha / Beta", pct(m.Alpha)+" / "+num(m.Beta, 2), cText, 11),
			tile("成交笔数（卖出）", fmt.Sprintf("%d（%d）", m.Trades, m.Sells), cText, 13),
		),
	}

	// 曲线与买卖点
	c := a.Curve
	eqCanvas := core.Canvas{
		TestID: "chart-eq-" + a.Code,
		Style:  core.Style{Height: core.Pt(190), Background: cTile, CornerRadius: 10},
		Draw: func(d *core.Drawing, size core.Size) {
			drawChart(d, size, []chartLine{
				{Name: "策略", Color: cGold, Data: c.Strategy},
				{Name: "持有", Color: cBlue, Data: c.Bench},
			}, c.Dates, nil, 2)
		},
	}
	var markers []chartMarker
	for _, t := range a.Trades {
		if len(c.Dates) == 0 || len(c.Price) == 0 {
			break
		}
		idx := len(c.Dates) - 1
		for i, dt := range c.Dates {
			if dt >= t.Date {
				idx = i
				break
			}
		}
		if idx >= len(c.Price) {
			idx = len(c.Price) - 1
		}
		col := cRed
		if t.Side == "sell" {
			col = cGreen
		}
		markers = append(markers, chartMarker{Date: t.Date, Value: c.Price[idx], Color: col})
	}
	prCanvas := core.Canvas{
		TestID: "chart-pr-" + a.Code,
		Style:  core.Style{Height: core.Pt(165), Background: cTile, CornerRadius: 10},
		Draw: func(d *core.Drawing, size core.Size) {
			drawChart(d, size, []chartLine{{Name: "价格", Color: cBlue, Data: c.Price}}, c.Dates, markers, 2)
		},
	}

	// 分年度
	var yearNodes []core.Node
	yearNodes = append(yearNodes, tableRow([]cell{{"年份", 0}, {"策略", 0}, {"持有", 0}, {"超额", 0}}, []float32{0.8, 1, 1, 1}, true, 11))
	for _, r := range a.Yearly {
		yearNodes = append(yearNodes, tableRow([]cell{
			{fmt.Sprintf("%d", r.Year), cMuted},
			{pct(r.Strategy), pctColor(r.Strategy)},
			{pct(r.Bench), pctColor(r.Bench)},
			{pct(r.Excess), pctColor(r.Excess)},
		}, []float32{0.8, 1, 1, 1}, false, 11))
	}

	// 参数稳健性
	var nbNodes []core.Node
	nbNodes = append(nbNodes, tableRow([]cell{{"参数", 0}, {"总收益", 0}, {"年化", 0}, {"回撤", 0}, {"夏普", 0}, {"24-26", 0}}, []float32{1.5, 1.1, 1.0, 1.0, 0.8, 1.0}, true, 10))
	for _, r := range a.Neighbors {
		name := r.Params
		if r.Current {
			name += " ★"
		}
		nbNodes = append(nbNodes, tableRow([]cell{
			{name, cText},
			{pct(r.Total), pctColor(r.Total)},
			{pct(r.CAGR), pctColor(r.CAGR)},
			{pct(r.MDD), cText},
			{num(r.Sharpe, 2), cText},
			{pct(r.OOS), pctColor(r.OOS)},
		}, []float32{1.5, 1.1, 1.0, 1.0, 0.8, 1.0}, false, 10))
	}

	// 分钟执行校验
	var minNodes []core.Node
	if len(a.Minute) > 0 {
		minNodes = append(minNodes, tableRow([]cell{{"周期", 0}, {"总收益 日/分钟", 0}, {"回撤 日/分钟", 0}, {"夏普 日/分钟", 0}, {"成交 日/分钟", 0}}, []float32{0.8, 1.7, 1.5, 1.3, 1.2}, true, 10))
		for _, r := range a.Minute {
			minNodes = append(minNodes, tableRow([]cell{
				{fmt.Sprintf("%d分", r.Scale), cText},
				{pct(r.DailyTotal) + " / " + pct(r.MinuteTotal), cText},
				{pct(r.DailyMDD) + " / " + pct(r.MinuteMDD), cText},
				{num(r.DailySharpe, 2) + " / " + num(r.MinuteSharpe, 2), cText},
				{fmt.Sprintf("%d / %d", r.DailyTrades, r.MinuteTrades), cText},
			}, []float32{0.8, 1.7, 1.5, 1.3, 1.2}, false, 10))
		}
	} else {
		minNodes = append(minNodes, core.Text{Content: "该标的分钟线源端不完整（或未同步），只做日线研究。", Style: core.Style{FontSize: 11, Color: cMuted}})
	}

	// 最近成交
	var trNodes []core.Node
	if len(a.Trades) > 0 {
		trNodes = append(trNodes, tableRow([]cell{{"日期", 0}, {"方向", 0}, {"价格", 0}, {"股数", 0}, {"已实现盈亏", 0}}, []float32{1.3, 0.7, 0.9, 1.1, 1.1}, true, 10))
		for i := len(a.Trades) - 1; i >= 0; i-- {
			t := a.Trades[i]
			side := "买入"
			sideColor := cRed
			if t.Side == "sell" {
				side = "卖出"
				sideColor = cGreen
			}
			pnl := "-"
			pnlColor := cMuted
			if t.HasPnL {
				pnl = fmt.Sprintf("%+.0f", t.PnL)
				pnlColor = pctColor(t.PnL)
			}
			trNodes = append(trNodes, tableRow([]cell{
				{t.Date, cText}, {side, sideColor}, {num(t.Price, 4), cText},
				{fmt.Sprintf("%d", t.Shares), cText}, {pnl, pnlColor},
			}, []float32{1.3, 0.7, 0.9, 1.1, 1.1}, false, 10))
		}
	}

	cardChildren := []core.Node{
		head, pills, meta,
		core.View{Style: core.Style{Gap: 6, Margin: core.Edges{Top: 4}}, Children: metricRows},
		core.Text{Content: "策略净值 vs 持有（起点=1，含成本）", Style: core.Style{FontSize: 11, Color: cMuted, Margin: core.Edges{Top: 6}}},
		eqCanvas,
		core.Text{Content: "价格（复权，起点=1）与最近成交（红=买 绿=卖）", Style: core.Style{FontSize: 11, Color: cMuted, Margin: core.Edges{Top: 4}}},
		prCanvas,
		section("分年度收益（策略 vs 持有）", yearNodes...),
		section("参数稳健性（同一规则；24-26 = 2024-01-01 起）", nbNodes...),
		section("分钟执行校验（日线信号 + 分钟 bar 成交）", minNodes...),
	}
	if len(trNodes) > 0 {
		cardChildren = append(cardChildren, section("最近成交", trNodes...))
	}
	return core.View{
		TestID: "card-" + a.Code,
		Style: core.Style{
			Background: cCard, BorderWidth: 1, BorderColor: cLine, CornerRadius: 12,
			Padding: core.All(12), Gap: 6,
		},
		Children: cardChildren,
	}
}

func main() { nsgo.Run(Root) }
