// Command capacity 估算不同资金规模下当前持仓的冲击成本与建仓天数。
//
// 用法：
//
//	go run ./cmd/capacity -ledger paper/ledger.json -capital 100000,1000000,10000000 -out data/capacity.json
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"quantgoapp/internal/quant"
)

type row struct {
	Code     string  `json:"code"`
	Weight   float64 `json:"weight"`
	ADV20    float64 `json:"adv20"`
	Notional float64 `json:"notional"`
	Days10   float64 `json:"days_at_10pct_adv"`
	ImpactBP float64 `json:"impact_bp"`
}

type report struct {
	Date      string           `json:"date"`
	Capital   float64          `json:"capital"`
	Rows      []row            `json:"rows"`
	MaxDays   float64          `json:"max_days"`
	AvgImpact float64          `json:"avg_impact_bp"`
	ByCapital map[string][]row `json:"by_capital,omitempty"`
}

func main() {
	ledgerPath := flag.String("ledger", "paper/ledger.json", "模拟盘账本（读 pending_targets）")
	capitalArg := flag.String("capital", "100000,1000000,10000000", "资金规模列表（逗号分隔）")
	outPath := flag.String("out", "data/capacity.json", "输出 JSON")
	flag.Parse()
	var led struct {
		PendingTargets map[string]float64 `json:"pending_targets"`
	}
	b, err := os.ReadFile(*ledgerPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取账本失败：", err)
		os.Exit(1)
	}
	_ = json.Unmarshal(b, &led)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	raw, err := quant.FetchRaw(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "抓取行情失败：", err)
		os.Exit(1)
	}
	adv := map[string]float64{}
	date := ""
	for code, bars := range raw.Daily {
		if len(bars) == 0 {
			continue
		}
		if bars[len(bars)-1].Date > date {
			date = bars[len(bars)-1].Date
		}
		n := 20
		if len(bars) < n {
			n = len(bars)
		}
		sum := 0.0
		for _, x := range bars[len(bars)-n:] {
			t := x.Amount
			if t <= 0 {
				t = x.Volume * x.Close
			}
			sum += t
		}
		adv[code] = sum / float64(n)
	}
	var caps []float64
	cur := 0.0
	hasCur := false
	for _, ch := range *capitalArg {
		if ch == ',' {
			if hasCur {
				caps = append(caps, cur)
			}
			cur, hasCur = 0, false
			continue
		}
		if ch >= '0' && ch <= '9' {
			cur = cur*10 + float64(ch-'0')
			hasCur = true
		}
	}
	if hasCur {
		caps = append(caps, cur)
	}
	rep := report{Date: date, ByCapital: map[string][]row{}}
	for _, cap := range caps {
		var rows []row
		maxDays, sumImp, cnt := 0.0, 0.0, 0
		var codes []string
		for c := range led.PendingTargets {
			codes = append(codes, c)
		}
		sort.Strings(codes)
		for _, c := range codes {
			w := led.PendingTargets[c]
			if w <= 0 {
				continue
			}
			a := adv[c]
			notional := w * cap
			r := row{Code: c, Weight: w, ADV20: a, Notional: notional}
			if a > 0 {
				r.Days10 = notional / (0.10 * a)
				r.ImpactBP = 0.1 * math.Pow(notional/a, 2) * 10000
			} else {
				r.Days10 = math.Inf(1)
			}
			if r.Days10 > maxDays {
				maxDays = r.Days10
			}
			sumImp += r.ImpactBP
			cnt++
			rows = append(rows, r)
		}
		rep.ByCapital[fmt.Sprintf("%.0f", cap)] = rows
		if rep.Capital == 0 {
			rep.Capital = cap
			rep.Rows, rep.MaxDays, rep.AvgImpact = rows, maxDays, sumImp/float64(max(1, cnt))
		}
		fmt.Printf("资金 %.0f 万：", cap/10000)
		for _, r := range rows {
			fmt.Printf(" %s %.0f万(占ADV %.2f%%,%d日,冲击%.1fbp)", r.Code, r.Notional/10000, r.Notional/adv[r.Code]*100, int(math.Ceil(r.Days10)), r.ImpactBP)
		}
		fmt.Println()
	}
	if dir := filepath.Dir(*outPath); dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	ob, _ := json.MarshalIndent(rep, "", "  ")
	_ = os.WriteFile(*outPath, append(ob, '\n'), 0o644)
}
