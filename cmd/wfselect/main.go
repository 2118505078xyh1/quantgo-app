// Command wfselect 做真正的滚动 walk-forward + 参数集成选型研究。
//
// 每秒/每年末用截至当日的全部历史数据对每只标的的候选策略打分，选出：
//   - single：最优 1 个策略
//   - top3 / top5：参数集成，前 N 个策略信号等权平均（信号可取 0..1 小数）
//
// 然后在下一期（样本外）应用；拼接 2021-2026 曲线并用组合引擎评估。
//
// 用法：
//
//	go run ./cmd/wfselect -period annual   # 或 semiannual
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sort"
	"time"

	"quantgoapp/internal/quant"
)

type candidate struct {
	kind  string
	label string
	spec  quant.StrategySpec
	w     []float64
}

type pick struct {
	Code   string
	Period string
	Rule   string
	Label  string
	Score  float64
}

func main() {
	period := flag.String("period", "annual", "调仓选参周期：annual 或 semiannual")
	out := flag.String("out", "", "输出报告 JSON 路径（可选）")
	apply := flag.Bool("apply", false, "写出 data/wf_signals.json、data/wf_selection.json、data/walkforward.json")
	scoreMode := flag.String("score", "risk", "选参打分：risk=Sharpe+0.5CAGR+0.5MDD；return=CAGR+0.5Sharpe+0.5MDD；sharpe=Sharpe+0.25CAGR+0.25MDD")
	ruleApply := flag.String("rule", "top3", "apply 时采用的信号规则")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Second)
	defer cancel()
	raw, err := quant.FetchRaw(ctx)
	if err != nil {
		panic(err)
	}
	quant.FetchPremiumsCached(ctx, &http.Client{Timeout: 25 * time.Second}, &raw, "data/nav")
	cfg := quant.DefaultPortfolioConfig()
	cfg.Start = "2021-01-01"

	// 基准：当前冻结策略
	baseRes, err := quant.BuildPortfolioWith(raw, cfg)
	if err != nil {
		panic(err)
	}
	printRes("当前冻结策略（全样本挑参，仅作对照）", baseRes)

	// 选参日期
	var selDates []string
	if *period == "semiannual" {
		for y := 2020; y <= 2026; y++ {
			if y >= 2021 {
				selDates = append(selDates, fmt.Sprintf("%d-06-30", y))
			}
			selDates = append(selDates, fmt.Sprintf("%d-12-31", y))
		}
	} else {
		for y := 2020; y <= 2026; y++ {
			selDates = append(selDates, fmt.Sprintf("%d-12-31", y))
		}
	}
	rules := []string{"single", "top3", "top3maj", "top3any", "top5", "top5maj"}
	type legStore struct {
		a    quant.Asset
		bars []quant.Bar
		cl   []float64
		sig  map[string][]float64
	}
	stores := make([]legStore, len(quant.Assets))
	var picks []pick
	latestSel := map[string][]quant.StrategySpec{}
	latestLabels := map[string][]string{}

	for ai, a := range quant.Assets {
		fullBars := quant.AdjustDaily(raw.Daily[a.Code], quant.AssetActions(a, raw))
		fullCloses := make([]float64, len(fullBars))
		for i, b := range fullBars {
			fullCloses[i] = b.Close
		}
		// 选参日下标
		idx := make([]int, len(selDates))
		for k, d := range selDates {
			j := -1
			for i, b := range fullBars {
				if b.Date <= d {
					j = i
				} else {
					break
				}
			}
			idx[k] = j
		}
		// 生成全部候选及权重
		var cands []candidate
		add := func(kind, label string, sp quant.StrategySpec, w []float64, err error) {
			if err != nil || len(w) != len(fullBars) {
				return
			}
			cands = append(cands, candidate{kind, label, sp, w})
		}
		holdW := make([]float64, len(fullBars))
		for i := range holdW {
			holdW[i] = 1
		}
		add("hold", "长期持有", quant.StrategySpec{Strategy: "hold"}, holdW, nil)
		entryNs := []int{5, 8, 10, 12, 15, 20, 25, 30, 40, 50}
		trails := []float64{0.03, 0.04, 0.05, 0.06, 0.08, 0.10, 0.12, 0.15, 0.20}
		maNs := []int{0, 20, 50, 100, 200}
		for _, en := range entryNs {
			for _, tr := range trails {
				for _, mn := range maNs {
					p := quant.TREADParams{EntryN: en, TrailPct: tr, MaN: mn}
					w, e := quant.TREADWeights(fullBars, p)
					pp := p
					add("tread", fmt.Sprintf("%d/%.0f%%/MA%d", en, tr*100, mn), quant.StrategySpec{Strategy: "tread", Tread: &pp}, w, e)
				}
			}
		}
		for _, p3 := range [][3]int{{5, 20, 5}, {6, 20, 5}, {8, 20, 5}, {5, 10, 3}, {6, 12, 4}, {8, 21, 5}, {12, 26, 9}, {10, 30, 5}} {
			p := quant.Params{Fast: p3[0], Slow: p3[1], Signal: p3[2]}
			w, e := quant.MACD0Weights(fullCloses, p)
			pp := p
			add("macd0", fmt.Sprintf("%d/%d/%d", p.Fast, p.Slow, p.Signal), quant.StrategySpec{Strategy: "macd0", MACD: &pp}, w, e)
			for _, vv := range [][2]float64{{20, 0.32}, {20, 0.40}, {20, 0.50}, {30, 0.45}} {
				vf := quant.VolFilter{N: int(vv[0]), MaxVol: vv[1]}
				w2, e2 := quant.MACD0VolWeights(fullCloses, p, vf)
				vvv := vf
				add("macd0vol", fmt.Sprintf("%d/%d/%d v%d<%.0f%%", p.Fast, p.Slow, p.Signal, vf.N, vf.MaxVol*100), quant.StrategySpec{Strategy: "macd0vol", MACD: &pp, Vol: &vvv}, w2, e2)
			}
		}
		for _, n := range []int{10, 20, 30, 50, 60, 80, 100, 120, 150, 180, 200, 250} {
			for _, hy := range []float64{0, 0.01, 0.02, 0.03, 0.05} {
				p := quant.MAParams{N: n, Hyst: hy}
				w, e := quant.MATrendWeights(fullBars, p)
				pp := p
				add("ma", fmt.Sprintf("SMA%d±%.1f%%", n, hy*100), quant.StrategySpec{Strategy: "ma", MA: &pp}, w, e)
			}
		}
		for _, f := range []int{2, 5, 8, 10, 12, 15, 20} {
			for _, s := range []int{10, 15, 20, 30, 40, 60, 80, 120, 150} {
				if s <= f {
					continue
				}
				p := quant.DualMAParams{Fast: f, Slow: s}
				w, e := quant.DualMAWeights(fullCloses, p)
				pp := p
				add("dualma", fmt.Sprintf("EMA%d/%d", f, s), quant.StrategySpec{Strategy: "dualma", DualMA: &pp}, w, e)
			}
		}
		for _, tp := range quant.TechGrid() {
			w, e := quant.TechWeights(fullBars, fullCloses, tp)
			_, _, lb := quant.TechLabel(tp)
			pp := tp
			add("tech:"+tp.Rule, lb, quant.StrategySpec{Strategy: "tech", Tech: &pp}, w, e)
		}

		opt := a.Options()
		sigs := map[string][]float64{}
		for _, r := range rules {
			sigs[r] = make([]float64, len(fullBars))
		}
		// 逐个选参日打分并写入下一期信号
		for k, j := range idx {
			if j < 60 {
				continue
			}
			type scored struct {
				i     int
				score float64
			}
			rank := make([]scored, 0, len(cands))
			for ci, c := range cands {
				r := quant.RunBars(fullBars[:j+1], c.w[:j+1], opt)
				m := quant.ComputeMetrics(r, opt.Cash)
				if m.Sharpe < 0 || m.MDD < -0.35 {
					continue
				}
				// 选参打分（按 -score 指定）
				sc := m.Sharpe + 0.5*m.CAGR + 0.5*m.MDD
				switch *scoreMode {
				case "return":
					sc = m.CAGR + 0.5*m.Sharpe + 0.5*m.MDD
				case "sharpe":
					sc = m.Sharpe + 0.25*m.CAGR + 0.25*m.MDD
				}
				rank = append(rank, scored{ci, sc})
			}
			sort.SliceStable(rank, func(x, y int) bool { return rank[x].score > rank[y].score })
			if len(rank) == 0 {
				continue
			}
			start := j + 1
			end := len(fullBars) - 1
			if k+1 < len(idx) && idx[k+1] >= start {
				end = idx[k+1] - 1
			}
			if end > len(fullBars)-1 {
				end = len(fullBars) - 1
			}
			if selDates[k] == "2026-12-31" {
				keep := 3
				if *ruleApply == "single" {
					keep = 1
				}
				for q := 0; q < keep && q < len(rank); q++ {
					latestSel[a.Code] = append(latestSel[a.Code], cands[rank[q].i].spec)
					latestLabels[a.Code] = append(latestLabels[a.Code], cands[rank[q].i].label)
				}
			}
			setN := map[string]int{"single": 1, "top3": 3, "top3maj": 3, "top3any": 3, "top5": 5, "top5maj": 5}
			for _, rule := range rules {
				n := setN[rule]
				if n > len(rank) {
					n = len(rank)
				}
				for i := start; i <= end; i++ {
					sum := 0.0
					for q := 0; q < n; q++ {
						sum += cands[rank[q].i].w[i]
					}
					switch rule {
					case "top3maj":
						if sum >= 1.5 {
							sigs[rule][i] = 1
						}
					case "top3any":
						if sum > 0.5 {
							sigs[rule][i] = 1
						}
					case "top5maj":
						if sum >= 2.5 {
							sigs[rule][i] = 1
						}
					default:
						sigs[rule][i] = sum / float64(n)
					}
				}
				top := cands[rank[0].i]
				picks = append(picks, pick{a.Code, selDates[k], rule, top.kind + " " + top.label, rank[0].score})
			}
		}
		stores[ai] = legStore{a: a, bars: fullBars, cl: fullCloses, sig: sigs}
	}

	// 逐规则构建组合并评估
	var top3Res *quant.PortfolioResult
	for _, rule := range rules {
		var legs []quant.PortfolioLeg
		for _, ls := range stores {
			opt := ls.a.Options()
			prem := raw.Premium[ls.a.Code]
			if len(prem) != len(ls.bars) {
				prem = nil
			}
			legs = append(legs, quant.PortfolioLeg{
				Code: ls.a.Code, Name: ls.a.Name, Bars: ls.bars, Closes: ls.cl, Signal: ls.sig[rule],
				Opt: opt, Premium: prem, Category: ls.a.Category,
			})
		}
		c := cfg
		c.Legs = legs
		res, err := quant.RunPortfolio(c)
		if err != nil {
			fmt.Println("ERR", rule, err)
			continue
		}
		printRes("滚动walk-forward "+*period+" / "+rule, res)
		if rule == *ruleApply {
			top3Res = res
		}
		if rule == "top3" || rule == "single" {
			fmt.Printf("  最新一期（%s 选参，用于 2027）选择：\n", selDates[len(selDates)-1])
			for _, p := range picks {
				if p.Rule == rule && p.Period == selDates[len(selDates)-1] {
					fmt.Printf("    %s %s\n", p.Code, p.Label)
				}
			}
		}
	}
	if *apply && top3Res != nil {
		sigOut := map[string]map[string]float64{}
		for _, ls := range stores {
			m := map[string]float64{}
			for i, b := range ls.bars {
				if b.Date >= "2021-01-04" && b.Date < "2026-12-31" {
					m[b.Date] = ls.sig[*ruleApply][i]
				}
			}
			sigOut[ls.a.Code] = m
		}
		writeJSON("data/wf_signals.json", sigOut)
		writeJSON("data/wf_selection.json", latestSel)
		wf := map[string]any{
			"generated_at": time.Now().Format("2006-01-02 15:04:05"),
			"note":         fmt.Sprintf("滚动年度 walk-forward（规则 %s，score=%s）：每年末用截至当时数据重选，下一期应用；2021-2026 为真实样本外拼接。", *ruleApply, *scoreMode),
			"locked_oos":   metricsMap(top3Res),
			"current_oos":  map[string]any{"cagr": baseRes.Metrics.CAGR, "mdd": baseRes.Metrics.MDD, "sharpe": baseRes.Metrics.Sharpe, "total": baseRes.Metrics.Total},
		}
		writeJSON("data/walkforward.json", wf)
		fmt.Println("已写出 data/wf_signals.json / data/wf_selection.json / data/walkforward.json")
	}
	if *out != "" {
		b, _ := json.MarshalIndent(map[string]any{"period": *period, "dates": selDates, "picks": picks}, "", "  ")
		_ = os.WriteFile(*out, b, 0o644)
	}
}

func writeJSON(path string, v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	_ = os.WriteFile(path, append(b, byte(10)), 0o644)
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

func printRes(title string, r *quant.PortfolioResult) {
	m := r.Metrics
	fmt.Printf("\n=== %s ===\n区间 %s ~ %s（%d 日）\n年化 %.2f%% 总 %+.2f%% 回撤 %.2f%% 夏普 %.2f 月胜 %d/%d IS年化 %.2f%% OOS年化 %.2f%% 3x %.2f%% 交易 %d\n",
		title, r.Start, r.End, r.Days, m.CAGR*100, m.Total*100, m.MDD*100, m.Sharpe, r.MonthWins, r.MonthTotal, r.IS.CAGR*100, r.OOS.CAGR*100, r.Stress.CAGR*100, r.Trades)
}
