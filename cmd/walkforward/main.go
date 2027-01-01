// Command walkforward 做真正的样本外检验：
//   - 只用 2020-01-02 ~ 2023-12-31 的数据，对研究池全部 ETF 做策略网格搜索并锁定各自最强策略/参数
//     （同样的稳健门槛：参数邻域中位数 ≥ max(持有, 70%×自身)）；
//   - 锁定后不再改参数，用 2024-01-01 ~ 2026-12-29 的数据跑组合，得到干净的样本外结果；
//   - 同时输出「全样本挑出来的当前策略」在同一段 2024-2026 上的表现作为对照。
//
// 用法：
//
//	go run ./cmd/walkforward
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"time"

	"quantgoapp/internal/quant"
)

var (
	entryNs = []int{5, 6, 7, 8, 10, 12, 15, 20, 25, 30, 40, 50, 60}
	trails  = []float64{0.02, 0.03, 0.04, 0.05, 0.06, 0.07, 0.08, 0.10, 0.12, 0.15, 0.18, 0.20, 0.25, 0.30}
	maNs    = []int{0, 20, 50, 100, 200}
	macdPs  = [][3]int{{5, 20, 5}, {6, 20, 5}, {8, 20, 5}, {10, 20, 5}, {5, 10, 3}, {6, 12, 4}, {8, 21, 5}, {12, 26, 9}, {10, 30, 5}, {6, 20, 8}, {5, 15, 3}, {4, 12, 4}, {7, 21, 5}}
	vols    = [][2]float64{{20, 0.25}, {20, 0.30}, {20, 0.32}, {20, 0.35}, {20, 0.40}, {20, 0.45}, {20, 0.50}, {10, 0.35}, {10, 0.45}, {30, 0.35}, {30, 0.45}}
	maGrid  = []int{5, 8, 10, 12, 15, 20, 25, 30, 40, 50, 60, 80, 100, 120, 150, 160, 170, 180, 190, 200, 210, 220, 230, 240, 250}
	maHysts = []float64{0, 0.01, 0.02, 0.03, 0.05}
	dfGrid  = []int{2, 3, 4, 5, 6, 8, 10, 12, 15, 20, 25}
	dsGrid  = []int{10, 12, 15, 18, 20, 25, 30, 40, 60, 80, 100, 120, 150, 200}
)

type cand struct {
	key    string
	kind   string
	label  string
	i1, i2 int
	i3     int
	tread  quant.TREADParams
	macd   quant.Params
	vol    quant.VolFilter
	ma     quant.MAParams
	dual   quant.DualMAParams
	tech   quant.TechParams
	total  float64
	mdd    float64
	sharpe float64
	hold   bool
}

func main() {
	outPath := flag.String("out", "", "输出 walk-forward 报告 JSON 路径（可选）")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	raw, err := quant.FetchRaw(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "抓取行情失败：", err)
		os.Exit(1)
	}
	quant.FetchPremiumsCached(ctx, &http.Client{Timeout: 25 * time.Second}, &raw, "")
	origAssets := append([]quant.Asset(nil), quant.Assets...)

	chosen := make([]quant.Asset, len(origAssets))
	type picked struct {
		Code, Name, Strategy, Label string
		ISTotal, HoldTotal          float64
	}
	var picks []picked
	for ai, a := range origAssets {
		c, holdTotal, isInfo := selectIS(raw, a)
		na := a
		na.Tread, na.MACD, na.Vol, na.MA, na.DualMA = nil, nil, nil, nil, nil
		switch c.kind {
		case "tread":
			na.Strategy = "tread"
			p := c.tread
			na.Tread = &p
		case "macd0vol":
			na.Strategy = "macd0vol"
			p := c.macd
			vf := c.vol
			na.MACD, na.Vol = &p, &vf
		case "macd0":
			na.Strategy = "macd0"
			p := c.macd
			na.MACD = &p
		case "ma":
			na.Strategy = "ma"
			p := c.ma
			na.MA = &p
		case "dualma":
			na.Strategy = "dualma"
			p := c.dual
			na.DualMA = &p
		case "tech":
			na.Strategy = "tech"
			p := c.tech
			na.Tech = &p
		default:
			na.Strategy = "hold"
		}
		chosen[ai] = na
		picks = append(picks, picked{a.Code, a.Name, na.Strategy, c.label, c.total, holdTotal})
		fmt.Printf("%-7s %-14s 选中 %-12s %-24s IS %+8.2f%% vs 持有 %+8.2f%% (IS回撤 %.1f%%, 夏普 %.2f)\n",
			a.Code, a.Name, na.Strategy, c.label, c.total*100, holdTotal*100, c.mdd*100, c.sharpe)
		_ = isInfo
	}

	// 1) 样本外：锁定 2020-2023 选出的策略，跑 2024-2026
	quant.Assets = chosen
	cfg := quant.DefaultPortfolioConfig()
	cfg.Start = "2024-01-01"
	oosLocked, err := quant.BuildPortfolioWith(raw, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "walk-forward 组合失败：", err)
		os.Exit(1)
	}
	printResult("Walk-forward 样本外（2020-2023 选策略，锁定后跑 2024-2026）", oosLocked)

	// 2) 对照：当前全样本挑出来的策略，在同一段 2024-2026 上
	quant.Assets = origAssets
	oosCurrent, err := quant.BuildPortfolioWith(raw, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "对照组合失败：", err)
		os.Exit(1)
	}
	printResult("对照：全样本挑策略（看过 2024-2026），跑 2024-2026", oosCurrent)

	// 3) 参考：当前全样本策略 2021-2026 全段
	cfgAll := quant.DefaultPortfolioConfig()
	allCurrent, err := quant.BuildPortfolioWith(raw, cfgAll)
	if err != nil {
		fmt.Fprintln(os.Stderr, "全段组合失败：", err)
		os.Exit(1)
	}
	printResult("参考：全样本挑策略，2021-2026 全段", allCurrent)
	if *outPath != "" {
		report := map[string]any{
			"generated_at": time.Now().Format("2006-01-02 15:04:05"),
			"note":         "IS 选参窗口 2021-01-01~2023-12-31，锁定后仅跑 2024-01-01~2026-12-31 样本外；对照为当前全样本策略。",
			"locked_oos":   metricsMap(oosLocked),
			"current_oos":  metricsMap(oosCurrent),
			"current_all":  metricsMap(allCurrent),
		}
		if b, jerr := json.MarshalIndent(report, "", "  "); jerr == nil {
			_ = os.WriteFile(*outPath, append(b, byte(10)), 0o644)
			fmt.Println("报告已写入", *outPath)
		}
	}
}

func metricsMap(r *quant.PortfolioResult) map[string]any {
	m := r.Metrics
	return map[string]any{
		"start": r.Start, "end": r.End, "days": r.Days,
		"cagr": m.CAGR, "total": m.Total, "mdd": m.MDD, "sharpe": m.Sharpe, "bench_cagr": m.BenchCAGR,
		"month_wins": r.MonthWins, "month_total": r.MonthTotal, "trades": r.Trades, "turnover": r.Turnover,
		"curve": r.Curve,
	}
}

func printResult(title string, res *quant.PortfolioResult) {
	m := res.Metrics
	fmt.Printf("\n=== %s ===\n", title)
	fmt.Printf("区间 %s ~ %s（%d 日）\n", res.Start, res.End, res.Days)
	fmt.Printf("组合 %+8.2f%% vs 等权持有 %+8.2f%%  超额 %+8.2f%%  最大回撤 %.2f%% vs %.2f%%  夏普 %.2f vs %.2f  月度胜率 %d/%d\n",
		m.Total*100, m.BenchTotal*100, m.Excess*100, m.MDD*100, m.BenchMDD*100, m.Sharpe, m.BenchSharpe, res.MonthWins, res.MonthTotal)
	for _, y := range res.Yearly {
		fmt.Printf("  %d: %+8.2f%% vs %+8.2f%%\n", y.Year, y.Strategy*100, y.Bench*100)
	}
}

func techKey(p quant.TechParams) string {
	return fmt.Sprintf("tech|%s|%d|%d|%.4f|%.4f", p.Rule, p.A, p.B, p.C, p.D)
}

func selectIS(raw quant.RawData, a quant.Asset) (cand, float64, string) {
	daily := raw.Daily[a.Code]
	fullBars := quant.AdjustDaily(daily, quant.AssetActions(a, raw))
	fullCloses := make([]float64, len(fullBars))
	for i, b := range fullBars {
		fullCloses[i] = b.Close
	}
	si, ei := 0, len(fullBars)-1
	for i, b := range fullBars {
		if b.Date >= quant.ResearchStart {
			si = i
			break
		}
	}
	for i := len(fullBars) - 1; i >= 0; i-- {
		if fullBars[i].Date <= "2023-12-31" {
			ei = i
			break
		}
	}
	opt := a.Options()
	rows := make([]cand, 0, 1200)
	eval := func(c cand, w []float64, err error) {
		if err != nil || len(w) != len(fullBars) {
			return
		}
		r := quant.RunBars(fullBars[si:ei+1], w[si:ei+1], opt)
		m := quant.ComputeMetrics(r, opt.Cash)
		c.total, c.mdd, c.sharpe = m.Total, m.MDD, m.Sharpe
		rows = append(rows, c)
	}
	// hold
	holdW := make([]float64, len(fullBars))
	for i := range holdW {
		holdW[i] = 1
	}
	hold := cand{key: "hold", kind: "hold", label: "长期持有", hold: true}
	eval(hold, holdW, nil)
	holdTotal := 0.0
	best := hold
	for _, r := range rows {
		if r.hold {
			holdTotal = r.total
			best = r
		}
	}
	// tread
	for i1, en := range entryNs {
		for i2, tr := range trails {
			for i3, mn := range maNs {
				p := quant.TREADParams{EntryN: en, TrailPct: tr, MaN: mn}
				ma := fmt.Sprintf("MA%d", mn)
				if mn == 0 {
					ma = "无MA"
				}
				w, err := quant.TREADWeights(fullBars, p)
				eval(cand{key: fmt.Sprintf("tread|%d|%d|%d", i1, i2, i3), kind: "tread", label: fmt.Sprintf("%d/%.0f%%/%s", en, tr*100, ma), i1: i1, i2: i2, i3: i3, tread: p}, w, err)
			}
		}
	}
	// macd0 / macd0vol
	for ip, p3 := range macdPs {
		p := quant.Params{Fast: p3[0], Slow: p3[1], Signal: p3[2]}
		w, err := quant.MACD0Weights(fullCloses, p)
		eval(cand{key: fmt.Sprintf("macd0|%d", ip), kind: "macd0", label: fmt.Sprintf("%d/%d/%d", p.Fast, p.Slow, p.Signal), i1: ip, macd: p}, w, err)
		for iv, vv := range vols {
			vf := quant.VolFilter{N: int(vv[0]), MaxVol: vv[1]}
			w2, err2 := quant.MACD0VolWeights(fullCloses, p, vf)
			eval(cand{key: fmt.Sprintf("macd0vol|%d|%d", ip, iv), kind: "macd0vol", label: fmt.Sprintf("%d/%d/%d v%d<%.0f%%", p.Fast, p.Slow, p.Signal, vf.N, vf.MaxVol*100), i1: ip, i2: iv, macd: p, vol: vf}, w2, err2)
		}
	}
	// ma
	for i1, n := range maGrid {
		for i2, hy := range maHysts {
			p := quant.MAParams{N: n, Hyst: hy}
			w, err := quant.MATrendWeights(fullBars, p)
			label := fmt.Sprintf("SMA%d", n)
			if hy > 0 {
				label = fmt.Sprintf("SMA%d±%.0f%%", n, hy*100)
			}
			eval(cand{key: fmt.Sprintf("ma|%d|%d", i1, i2), kind: "ma", label: label, i1: i1, i2: i2, ma: p}, w, err)
		}
	}
	// dualma
	for i1, f := range dfGrid {
		for i2, s := range dsGrid {
			if s <= f {
				continue
			}
			p := quant.DualMAParams{Fast: f, Slow: s}
			w, err := quant.DualMAWeights(fullCloses, p)
			eval(cand{key: fmt.Sprintf("dualma|%d|%d", i1, i2), kind: "dualma", label: fmt.Sprintf("EMA%d/EMA%d", f, s), i1: i1, i2: i2, dual: p}, w, err)
		}
	}

	// tech indicators
	for _, tp := range quant.TechGrid() {
		p := tp
		w, err := quant.TechWeights(fullBars, fullCloses, p)
		_, _, label := quant.TechLabel(p)
		eval(cand{key: techKey(p), kind: "tech", label: label, tech: p}, w, err)
	}

	byKey := make(map[string]cand, len(rows))
	for _, r := range rows {
		byKey[r.key] = r
	}
	neighbors := func(c cand) []cand {
		var keys []string
		switch c.kind {
		case "tread":
			for _, d := range []int{-1, 1} {
				if c.i1+d >= 0 && c.i1+d < len(entryNs) {
					keys = append(keys, fmt.Sprintf("tread|%d|%d|%d", c.i1+d, c.i2, c.i3))
				}
				if c.i2+d >= 0 && c.i2+d < len(trails) {
					keys = append(keys, fmt.Sprintf("tread|%d|%d|%d", c.i1, c.i2+d, c.i3))
				}
				if c.i3+d >= 0 && c.i3+d < len(maNs) {
					keys = append(keys, fmt.Sprintf("tread|%d|%d|%d", c.i1, c.i2, c.i3+d))
				}
			}
		case "macd0vol":
			for _, d := range []int{-1, 1} {
				if c.i1+d >= 0 && c.i1+d < len(macdPs) {
					keys = append(keys, fmt.Sprintf("macd0vol|%d|%d", c.i1+d, c.i2))
				}
				if c.i2+d >= 0 && c.i2+d < len(vols) {
					keys = append(keys, fmt.Sprintf("macd0vol|%d|%d", c.i1, c.i2+d))
				}
			}
		case "macd0":
			for _, d := range []int{-1, 1} {
				if c.i1+d >= 0 && c.i1+d < len(macdPs) {
					keys = append(keys, fmt.Sprintf("macd0|%d", c.i1+d))
				}
			}
		case "ma":
			for _, d := range []int{-1, 1} {
				if c.i1+d >= 0 && c.i1+d < len(maGrid) {
					keys = append(keys, fmt.Sprintf("ma|%d|%d", c.i1+d, c.i2))
				}
				if c.i2+d >= 0 && c.i2+d < len(maHysts) {
					keys = append(keys, fmt.Sprintf("ma|%d|%d", c.i1, c.i2+d))
				}
			}
		case "dualma":
			for _, d := range []int{-1, 1} {
				if c.i1+d >= 0 && c.i1+d < len(dfGrid) && dfGrid[c.i1+d] < c.dual.Slow {
					keys = append(keys, fmt.Sprintf("dualma|%d|%d", c.i1+d, c.i2))
				}
				if c.i2+d >= 0 && c.i2+d < len(dsGrid) && dsGrid[c.i2+d] > c.dual.Fast {
					keys = append(keys, fmt.Sprintf("dualma|%d|%d", c.i1, c.i2+d))
				}
			}
		case "tech":
			for _, q := range quant.TechNeighbors(c.tech) {
				if q != c.tech {
					keys = append(keys, techKey(q))
				}
			}
		}
		var out []cand
		for _, k := range keys {
			if v, ok := byKey[k]; ok {
				out = append(out, v)
			}
		}
		return out
	}

	for _, c := range rows {
		if c.hold {
			continue
		}
		nb := neighbors(c)
		if len(nb) == 0 {
			continue
		}
		vals := make([]float64, len(nb))
		for i, x := range nb {
			vals[i] = x.total
		}
		sort.Float64s(vals)
		med := vals[len(vals)/2]
		if med < math.Max(holdTotal, 0.7*c.total) {
			continue
		}
		// 退化淘汰门槛：IS 最大回撤超过 25% 或夏普为负的候选直接排除。
		if c.mdd < -0.25 || c.sharpe < 0 {
			continue
		}
		if c.total > best.total {
			best = c
		}
	}
	return best, holdTotal, ""
}
