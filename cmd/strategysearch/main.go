// Command strategysearch 对研究池每只 ETF 做策略网格搜索，找出全样本最强的策略与参数。
//
// 用法：
//
//	go run ./cmd/strategysearch -top 10 -out search.json
//
// 搜索范围（全部在 quant 内核里用同一套撮合口径回测，2020-01-02 起）：
//   - 长期持有
//   - TREAD：EntryN(5~60) / TrailPct / MA 过滤
//   - MACD0 + 波动率闸门（及纯 MACD0）
//   - 单均线趋势（SMA + 滞回）
//   - 双 EMA 趋势
//
// 选型规则（见 README）：全样本总收益最高，且参数邻域中位数 ≥ max(持有收益, 70%×自身收益)；
// 不满足的孤立尖峰（例如豆粕 SMA8±1%）回退到次优或长期持有。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"quantgoapp/internal/quant"
)

type candidate struct {
	Kind  string              `json:"kind"`
	Label string              `json:"label"`
	Tread *quant.TREADParams  `json:"tread,omitempty"`
	MACD  *quant.Params       `json:"macd,omitempty"`
	Vol   *quant.VolFilter    `json:"vol,omitempty"`
	MA    *quant.MAParams     `json:"ma,omitempty"`
	Dual  *quant.DualMAParams `json:"dualma,omitempty"`
	Tech  *quant.TechParams   `json:"tech,omitempty"`
}

type row struct {
	Kind     string  `json:"kind"`
	Label    string  `json:"label"`
	Total    float64 `json:"total"`
	Excess   float64 `json:"excess"`
	MDD      float64 `json:"mdd"`
	Sharpe   float64 `json:"sharpe"`
	OOS      float64 `json:"oos"`
	OOSBench float64 `json:"oos_bench"`
	Params   string  `json:"params"`
}

func main() {
	top := flag.Int("top", 8, "每只标的打印前 N 名")
	outPath := flag.String("out", "", "保存全部搜索结果的 JSON 路径（可选）")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	raw, err := quant.FetchRaw(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "抓取行情失败：", err)
		os.Exit(1)
	}

	all := map[string][]row{}
	for _, a := range quant.Assets {
		daily := raw.Daily[a.Code]
		if len(daily) < 200 {
			fmt.Printf("%s %s 数据不足（%d 根）\n", a.Code, a.Name, len(daily))
			continue
		}
		bars := quant.AdjustDaily(daily, quant.AssetActions(a, raw))
		closes := make([]float64, len(bars))
		for i, b := range bars {
			closes[i] = b.Close
		}
		si := 0
		for i, b := range bars {
			if b.Date >= quant.ResearchStart {
				si = i
				break
			}
		}
		if si > 0 && si < len(bars)-2 {
			bars, closes = bars[si:], closes[si:]
		}
		opt := quant.DefaultOptions(a.T1)
		// 预热仍需完整历史：信号在完整序列上计算，回测只取 ResearchStart 之后。
		fullBars := quant.AdjustDaily(daily, quant.AssetActions(a, raw))
		fullCloses := make([]float64, len(fullBars))
		for i, b := range fullBars {
			fullCloses[i] = b.Close
		}
		oosStart := 0
		for i, b := range bars {
			if b.Date >= "2024-01-01" {
				oosStart = i
				break
			}
		}
		oosBench := 0.0
		if oosStart > 0 && oosStart < len(bars) {
			oosBench = bars[len(bars)-1].Close/bars[oosStart-1].Close - 1
		}

		rows := make([]row, 0, 1200)
		eval := func(c candidate, w []float64, err error) {
			if err != nil || len(w) != len(fullBars) {
				return
			}
			r := quant.RunBars(bars, w[si:], opt)
			m := quant.ComputeMetrics(r, opt.Cash)
			rows = append(rows, row{
				Kind: c.Kind, Label: c.Label, Params: c.Label,
				Total: m.Total, Excess: m.Excess, MDD: m.MDD, Sharpe: m.Sharpe,
				OOS: quant.PeriodReturn(r, "2024-01-01"), OOSBench: oosBench,
			})
		}

		// 1) 长期持有
		holdW := make([]float64, len(fullBars))
		for i := range holdW {
			holdW[i] = 1
		}
		eval(candidate{Kind: "hold", Label: "长期持有"}, holdW, nil)

		// 2) TREAD
		for _, en := range []int{5, 6, 7, 8, 10, 12, 15, 20, 25, 30, 40, 50, 60} {
			for _, tr := range []float64{0.02, 0.03, 0.04, 0.05, 0.06, 0.07, 0.08, 0.10, 0.12, 0.15, 0.18, 0.20, 0.25, 0.30} {
				for _, mn := range []int{0, 20, 50, 100, 200} {
					p := quant.TREADParams{EntryN: en, TrailPct: tr, MaN: mn}
					ma := fmt.Sprintf("MA%d", mn)
					if mn == 0 {
						ma = "无MA"
					}
					w, err := quant.TREADWeights(fullBars, p)
					eval(candidate{Kind: "tread", Label: fmt.Sprintf("%d/%.0f%%/%s", en, tr*100, ma), Tread: &p}, w, err)
				}
			}
		}

		// 3) MACD0 + 波动率闸门（以及纯 MACD0）
		type mg struct{ f, s, g int }
		for _, p3 := range []mg{{5, 20, 5}, {6, 20, 5}, {8, 20, 5}, {10, 20, 5}, {5, 10, 3}, {6, 12, 4}, {8, 21, 5}, {12, 26, 9}, {10, 30, 5}, {6, 20, 8}, {5, 15, 3}, {4, 12, 4}, {7, 21, 5}} {
			p := quant.Params{Fast: p3.f, Slow: p3.s, Signal: p3.g}
			w, err := quant.MACD0Weights(fullCloses, p)
			eval(candidate{Kind: "macd0", Label: fmt.Sprintf("%d/%d/%d", p.Fast, p.Slow, p.Signal), MACD: &p}, w, err)
			for _, vv := range [][2]float64{{20, 0.25}, {20, 0.30}, {20, 0.32}, {20, 0.35}, {20, 0.40}, {20, 0.45}, {20, 0.50}, {10, 0.35}, {10, 0.45}, {30, 0.35}, {30, 0.45}} {
				vf := quant.VolFilter{N: int(vv[0]), MaxVol: vv[1]}
				w2, err2 := quant.MACD0VolWeights(fullCloses, p, vf)
				eval(candidate{Kind: "macd0vol", Label: fmt.Sprintf("%d/%d/%d v%d<%.0f%%", p.Fast, p.Slow, p.Signal, vf.N, vf.MaxVol*100), MACD: &p, Vol: &vf}, w2, err2)
			}
		}

		// 4) 单均线趋势
		for _, n := range []int{5, 8, 10, 12, 15, 20, 25, 30, 40, 50, 60, 80, 100, 120, 150, 160, 170, 180, 190, 200, 210, 220, 230, 240, 250} {
			for _, hy := range []float64{0, 0.01, 0.02, 0.03, 0.05} {
				p := quant.MAParams{N: n, Hyst: hy}
				w, err := quant.MATrendWeights(fullBars, p)
				eval(candidate{Kind: "ma", Label: fmt.Sprintf("SMA%d±%.0f%%", n, hy*100), MA: &p}, w, err)
			}
		}

		// 5) 双 EMA 趋势
		for _, f := range []int{2, 3, 4, 5, 6, 8, 10, 12, 15, 20, 25} {
			for _, s := range []int{10, 12, 15, 18, 20, 25, 30, 40, 60, 80, 100, 120, 150, 200} {
				if s <= f {
					continue
				}
				p := quant.DualMAParams{Fast: f, Slow: s}
				w, err := quant.DualMAWeights(fullCloses, p)
				eval(candidate{Kind: "dualma", Label: fmt.Sprintf("EMA%d/EMA%d", f, s), Dual: &p}, w, err)
			}
		}

		// 6) 技术指标策略（MA/EMA/BOLL/SAR/SuperTrend/VWAP/VOL/AVL/MACD/RSI/KDJ/OBV/WR/StochRSI/DMI/MTM/ATR/CCI）
		for _, tp := range quant.TechGrid() {
			p := tp
			w, err := quant.TechWeights(fullBars, fullCloses, p)
			_, _, label := quant.TechLabel(p)
			eval(candidate{Kind: "tech:" + p.Rule, Label: label, Tech: &p}, w, err)
		}

		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Total > rows[j].Total })
		all[a.Code] = rows
		fmt.Printf("\n=== %s %s | 持有 %.1f%% ===\n", a.Code, a.Name, benchTotal(bars))
		n := *top
		if n > len(rows) {
			n = len(rows)
		}
		for i := 0; i < n; i++ {
			r := rows[i]
			fmt.Printf("  %-30s 总%+8.1f%% 超额%+8.1f%% 回撤%6.1f%% 夏普%5.2f | 24起%+7.1f%% vs %+6.1f%%\n",
				r.Kind+" "+r.Label, r.Total*100, r.Excess*100, r.MDD*100, r.Sharpe, r.OOS*100, r.OOSBench*100)
		}
		// 各家族最强
		seen := map[string]bool{}
		for _, r := range rows {
			if seen[r.Kind] {
				continue
			}
			seen[r.Kind] = true
			fmt.Printf("  [%s 最强] %-22s 总%+8.1f%% 回撤%6.1f%% 夏普%5.2f | 24起%+7.1f%%\n",
				r.Kind, r.Label, r.Total*100, r.MDD*100, r.Sharpe, r.OOS*100)
		}
	}

	if *outPath != "" {
		data, err := json.MarshalIndent(all, "", " ")
		if err != nil {
			fmt.Fprintln(os.Stderr, "JSON 编码失败：", err)
			os.Exit(1)
		}
		if err := os.WriteFile(*outPath, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "写入失败：", err)
			os.Exit(1)
		}
		fmt.Printf("\n全部结果已写入 %s\n", *outPath)
	}
}

// benchTotal 用该标的区间收盘价算持有收益。
func benchTotal(bars []quant.Bar) float64 {
	if len(bars) < 2 {
		return 0
	}
	return bars[len(bars)-1].Close/bars[0].Close - 1
}
