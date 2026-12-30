package main

import (
	"context"
	"testing"
	"time"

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
		Portfolio: quant.PortfolioResult{
			Start: "2024-01-01", End: "2026-12-28", Days: 3,
			State: quant.RegimeAttack, StateText: "进攻", Budget: 1, Exposure: 1,
			VolTarget: 0, UseRegime: false, WeightMode: "equal", RankMode: "riskadj", RankN: 20,
			Correlation: 0.07, YearWins: 2, YearTotal: 3,
			Metrics: quant.Metrics{
				Start: "2024-01-01", End: "2026-12-28", Days: 3,
				Total: 0.3, BenchTotal: 0.1, Excess: 0.2, CAGR: 0.08, BenchCAGR: 0.03,
				MDD: -0.09, BenchMDD: -0.28, Sharpe: 1.7, BenchSharpe: 0.6,
			},
			Yearly: []quant.YearRow{{Year: 2025, Strategy: 0.2, Bench: 0.05, Excess: 0.15}, {Year: 2026, Strategy: 0.1, Bench: 0.12, Excess: -0.02}},
			Legs: []quant.PortfolioLegResult{
				{Code: "513100", Name: "纳指ETF国泰", Weight: 0.52, Signal: 1, State: quant.RegimeAttack, StateText: "进攻", Vol: 0.12, Total: 0.3, BenchTotal: 0.25},
				{Code: "512690", Name: "酒ETF鹏华", Weight: 0.48, Signal: 0, State: quant.RegimeNeutral, StateText: "中性", Vol: 0.2, Total: 0.1, BenchTotal: 0.02},
			},
			IS:     quant.Metrics{Total: 0.15, BenchTotal: 0.05, Excess: 0.1},
			OOS:    quant.Metrics{Total: 0.14, BenchTotal: 0.05, Excess: 0.09},
			Stress: quant.Metrics{Total: 0.28, BenchTotal: 0.1, Excess: 0.18},
			Curve: quant.Curve{
				Dates: []string{"2024-01-01", "2025-01-01", "2026-12-28"},
				Price: []float64{1, 0.9, 0.8}, Strategy: []float64{1, 1.1, 1.3}, Bench: []float64{1, 0.9, 1.1},
			},
			Weights:     []quant.PortfolioWeightPoint{{Date: "2026-12-01", Weights: []float64{0.52, 0}}},
			StateSeries: []quant.Regime{quant.RegimeAttack, quant.RegimeNeutral, quant.RegimeDefense},
		},
	}
}

func TestRefreshRendersSnapshot(t *testing.T) {
	loader := func(ctx context.Context) (quant.Snapshot, error) { return testSnapshot(), nil }
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { return rootWithLoader(cx, loader) })
	// 刷新是异步的（goroutine 取数 → cx.Post 回主线程），等它落地。
	app.WaitFor("id:card-512690", 5*time.Second)
	app.Find("id:refresh")
	app.WaitFor("text:已更新 test", 5*time.Second)
	app.Find("id:card-512690")
	app.Find("text:/策略总收益/")
	app.Find("text:/TREAD 择时更强/")
}

func TestPortfolioCardRenders(t *testing.T) {
	loader := func(ctx context.Context) (quant.Snapshot, error) { return testSnapshot(), nil }
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { return rootWithLoader(cx, loader) })
	app.WaitFor("id:card-portfolio", 5*time.Second)
	app.Find("id:card-portfolio")
	app.Find("text:/年度胜率 2/3/")
	app.Find("text:/组合总收益/")
	app.Find("text:/Layer 1 · 13 只 ETF/")
}
