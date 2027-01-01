// Command premiumtest 对比 QDII/LOF 溢价过滤对组合回测的影响。
//
// 数据来源：新浪日线（quant.FetchRaw）+ 天天基金历史单位净值（quant.FetchPremiums），
// 溢价率 = 前一交易日收盘价 / 最新已公布净值 - 1（开盘前已知，无前视）。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"time"

	"quantgoapp/internal/quant"
)

func main() {
	thresholds := flag.String("thresholds", "0.03,0.04,0.05,0.08,0.10", "溢价阈值列表（逗号分隔）")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	raw, err := quant.FetchRaw(ctx)
	if err != nil {
		fmt.Println("抓取行情失败：", err)
		return
	}
	quant.FetchPremiumsCached(ctx, &http.Client{Timeout: 25 * time.Second}, &raw, "")

	run := func(name string, mod func(c *quant.PortfolioConfig)) {
		cfg := quant.DefaultPortfolioConfig()
		if mod != nil {
			mod(&cfg)
		}
		r, err := quant.BuildPortfolioWith(raw, cfg)
		if err != nil {
			fmt.Println("ERR", name, err)
			return
		}
		m := r.Metrics
		fmt.Printf("%-26s 年化%6.2f%% 回撤%6.2f%% 夏普%.2f 月胜%2d/%d IS%5.2f%% OOS%5.2f%% 3x%5.2f%% 交易%4d\n",
			name, m.CAGR*100, m.MDD*100, m.Sharpe, r.MonthWins, r.MonthTotal, r.IS.CAGR*100, r.OOS.CAGR*100, r.Stress.CAGR*100, r.Trades)
	}
	run("无溢价过滤（默认）", nil)
	var ts []float64
	fmt.Sscanf("", "%f", new(float64))
	for _, part := range splitComma(*thresholds) {
		var f float64
		if _, err := fmt.Sscanf(part, "%f", &f); err == nil && f > 0 {
			ts = append(ts, f)
		}
	}
	for _, mode := range []string{"skip", "exclude"} {
		fmt.Printf("=== 模式 %s ===\n", mode)
		for _, th := range ts {
			th, mode := th, mode
			run(fmt.Sprintf("%s 阈值%.0f%%", mode, th*100), func(c *quant.PortfolioConfig) {
				c.MaxPremium = th
				c.PremiumMode = mode
			})
		}
	}
	fmt.Println("最新溢价（前一交易日收盘 / 最新净值 - 1）：")
	for _, a := range quant.Assets {
		pr := raw.Premium[a.Code]
		if len(pr) > 0 {
			fmt.Printf("  %s %s %.1f%%\n", a.Code, a.Name, pr[len(pr)-1]*100)
		}
	}
}

func splitComma(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ',' {
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
