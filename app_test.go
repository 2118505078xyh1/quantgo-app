package main

import (
	"context"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"quantgoapp/internal/quant"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func testSnapshot() quant.Snapshot {
	return quant.Snapshot{
		FetchedAt: "test",
		Assets: []quant.AssetResult{{
			Code: "512690", Name: "酒ETF鹏华", Kind: "股票型ETF · T+1", Index: "中证酒指数",
			Date: "2026-12-28", Close: 0.467, ChangePct: -0.01,
			TargetText: "空仓", Better: "strategy", Strategy: "tread",
			StrategyName: "TREAD 突破+移动止损", StrategyShort: "TREAD 择时", Params: "15日/4.0%/MA50",
			Metrics: quant.Metrics{
				Start: "2024-01-01", End: "2026-12-28", Days: 3,
				Total: 0.1, BenchTotal: -0.2, Excess: 0.3, CAGR: 0.05, BenchCAGR: -0.1,
				MDD: -0.05, BenchMDD: -0.3, Sharpe: 0.5, BenchSharpe: -0.2,
				Alpha: 0.04, Beta: 0.3, Trades: 2, Sells: 1,
			},
			Yearly:    []quant.YearRow{{Year: 2026, Strategy: 0.1, Bench: -0.2, Excess: 0.3}},
			Neighbors: []quant.NeighborRow{{Params: "5/20/5", Current: true, Total: 0.1, CAGR: 0.05, MDD: -0.05, Sharpe: 0.5, OOS: 0.02}},
			Minute: []quant.MinuteRow{{Scale: 60, Start: "2024-01-01", End: "2026-12-28", Days: 3,
				DailyTotal: 0.1, MinuteTotal: 0.1, DailyMDD: -0.05, MinuteMDD: -0.05, DailySharpe: 0.5, MinuteSharpe: 0.5, DailyTrades: 2, MinuteTrades: 2}},
			Curve: quant.Curve{
				Dates: []string{"2024-01-01", "2025-01-01", "2026-12-28"},
				Price: []float64{1, 0.9, 0.8}, Strategy: []float64{1, 1.05, 1.1}, Bench: []float64{1, 0.9, 0.8},
			},
			Trades: []quant.TradeView{{Date: "2026-12-01", Side: "buy", Price: 0.45, Shares: 1000}, {Date: "2026-12-15", Side: "sell", Price: 0.47, Shares: 1000, PnL: 20, HasPnL: true}},
		}},
	}
}

func TestRefreshRendersSnapshot(t *testing.T) {
	loader := func(ctx context.Context) (quant.Snapshot, error) { return testSnapshot(), nil }
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { return rootWithLoader(cx, loader) })
	app.Press("id:refresh")
	app.Find("id:card-512690")
	app.Find("text:已更新 test")
	app.Find("text:/策略总收益/")
	app.Find("text:/TREAD 择时更强/")
}
