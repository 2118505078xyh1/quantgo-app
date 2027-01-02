// Command snapshot 在 CI（GitHub Actions）里抓取最新行情并生成网页用的 snapshot.json。
//
// 用法：
//
//	go run ./cmd/snapshot -out snapshot.json
//
// 网页只读取同源的 snapshot.json，避免浏览器直连新浪的跨域限制；快照由定时任务生成。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"quantgoapp/internal/quant"
)

func main() {
	out := flag.String("out", "snapshot.json", "输出 snapshot.json 路径")
	healthOut := flag.String("health-out", "", "写出数据源校验/新鲜度状态 JSON（可选）")
	navCache := flag.String("nav-cache", "data/nav", "基金净值增量缓存目录（空字符串关闭）")
	wfSignals := flag.String("wf-signals", "data/wf_signals.json", "滚动 walk-forward 预计算信号 JSON（空字符串关闭）")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	raw, err := quant.FetchRaw(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "抓取行情失败：", err)
		os.Exit(1)
	}
	// 溢价过滤需要历史净值序列（QDII/LOF），在服务端抓取后填入 raw.Premium。
	premiumOK := quant.FetchPremiumsCached(ctx, &http.Client{Timeout: 25 * time.Second}, &raw, *navCache)
	if *wfSignals != "" {
		if b, rerr := os.ReadFile(*wfSignals); rerr == nil {
			var sig map[string]map[string]float64
			if json.Unmarshal(b, &sig) == nil {
				raw.Signals = sig
			}
		}
	}
	snap := quant.BuildSnapshot(raw)
	quant.EnrichMarketData(ctx, &snap, raw)
	badChecks, failedChecks := 0, 0
	for _, c := range snap.SourceChecks {
		if c.OK {
			continue
		}
		if c.Error != "" {
			failedChecks++
			fmt.Fprintf(os.Stderr, "第二数据源暂不可用 %s: %s\n", c.Code, c.Error)
			continue
		}
		badChecks++
		fmt.Fprintf(os.Stderr, "数据源校验异常 %s: %+v\n", c.Code, c)
	}
	if len(snap.SourceChecks) > 0 {
		fmt.Printf("双源校验：%d/%d 通过，%d 只第二数据源暂不可用，%d 只不一致\n", len(snap.SourceChecks)-badChecks-failedChecks, len(snap.SourceChecks), failedChecks, badChecks)
	}
	if *healthOut != "" {
		health := map[string]any{
			"assets": len(snap.Assets), "source_checks_total": len(snap.SourceChecks), "source_checks_bad": badChecks, "source_checks_failed": failedChecks,
			"premium_expected": quant.ExpectedPremiumAssets(raw), "premium_ok": premiumOK,
			"latest_date": snap.Portfolio.End, "generated_at": time.Now().Format("2006-01-02 15:04:05"),
		}
		if hb, herr := json.MarshalIndent(health, "", "  "); herr == nil {
			_ = os.MkdirAll(filepath.Dir(*healthOut), 0o755)
			_ = os.WriteFile(*healthOut, hb, 0o644)
		}
	}
	for _, q := range snap.Quotes {
		if q.HasIOPV && q.Premium > 0.03 {
			fmt.Printf("溢价提示 %s: 价格 %.3f / IOPV %.3f = %+.1f%%\n", q.Code, q.Price, q.IOPV, q.Premium*100)
		}
	}
	// 公开快照脱敏：不输出每只标的的策略名/参数/信号/明细，只保留组合汇总与当前持仓。
	pub := publicSnapshot(snap)
	data, err := json.MarshalIndent(pub, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "JSON 编码失败：", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "创建输出目录失败：", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "写入失败：", err)
		os.Exit(1)
	}
	fmt.Printf("资产 %d 只，组合年化 %.2f%%，最大回撤 %.2f%%\n", len(snap.Assets), snap.Portfolio.Metrics.CAGR*100, snap.Portfolio.Metrics.MDD*100)
	fmt.Printf("已写入 %s（%d 字节，快照时间 %s）\n", *out, len(data), snap.FetchedAt)
}

// publicSnapshot 生成可公开的脱敏快照：删除单标的策略细节、历史权重与规则参数。
func publicSnapshot(snap quant.Snapshot) map[string]any {
	raw, _ := json.Marshal(snap)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	delete(m, "assets")
	delete(m, "source_checks")
	if p, ok := m["portfolio"].(map[string]any); ok {
		for _, k := range []string{"weights", "state", "state_text", "budget", "vol_target", "use_regime", "weight_mode", "rank_mode", "rank_n", "max_holdings", "holdings", "state_series", "trades", "turnover"} {
			delete(p, k)
		}
		if legs, ok := p["legs"].([]any); ok {
			for _, lv := range legs {
				if lm, ok := lv.(map[string]any); ok {
					for k := range lm {
						if k != "code" && k != "name" && k != "weight" && k != "category" {
							delete(lm, k)
						}
					}
				}
			}
		}
	}
	return m
}
