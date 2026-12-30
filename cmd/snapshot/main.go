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
	"os"
	"path/filepath"
	"time"

	"quantgoapp/internal/quant"
)

func main() {
	out := flag.String("out", "snapshot.json", "输出 snapshot.json 路径")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	raw, err := quant.FetchRaw(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "抓取行情失败：", err)
		os.Exit(1)
	}
	snap := quant.BuildSnapshot(raw)
	quant.EnrichMarketData(ctx, &snap, raw)
	badChecks := 0
	for _, c := range snap.SourceChecks {
		if !c.OK {
			badChecks++
			fmt.Fprintf(os.Stderr, "数据源校验异常 %s: %+v\n", c.Code, c)
		}
	}
	if len(snap.SourceChecks) > 0 {
		fmt.Printf("双源校验：%d/%d 通过（新浪日线 vs 腾讯前复权日线）\n", len(snap.SourceChecks)-badChecks, len(snap.SourceChecks))
	}
	for _, q := range snap.Quotes {
		if q.HasIOPV && q.Premium > 0.03 {
			fmt.Printf("溢价提示 %s: 价格 %.3f / IOPV %.3f = %+.1f%%\n", q.Code, q.Price, q.IOPV, q.Premium*100)
		}
	}
	data, err := json.MarshalIndent(snap, "", "  ")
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
	for _, a := range snap.Assets {
		fmt.Printf("%s %s 策略=%s 收益=%.2f%% 基准=%.2f%% 当前=%s 截止=%s\n",
			a.Code, a.Name, a.StrategyName, a.Metrics.Total*100, a.Metrics.BenchTotal*100, a.TargetText, a.Date)
	}
	fmt.Printf("已写入 %s（%d 字节，快照时间 %s）\n", *out, len(data), snap.FetchedAt)
}
