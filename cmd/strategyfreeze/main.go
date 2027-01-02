// Command strategyfreeze 生成/校验当前策略与组合默认参数的冻结清单。
//
// 用法：
//
//	go run ./cmd/strategyfreeze -out data/strategy_manifest.json   # 变更策略后重新冻结
//	go run ./cmd/strategyfreeze -check data/strategy_manifest.json # CI 校验（不一致则失败）
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"quantgoapp/internal/quant"
)

type assetSpec struct {
	Code          string               `json:"code"`
	Strategy      string               `json:"strategy"`
	T1            bool                 `json:"t1"`
	LimitPct      float64              `json:"limit_pct,omitempty"`
	Category      string               `json:"category"`
	Tread         *quant.TREADParams   `json:"tread,omitempty"`
	MACD          *quant.Params        `json:"macd,omitempty"`
	Vol           *quant.VolFilter     `json:"vol,omitempty"`
	MA            *quant.MAParams      `json:"ma,omitempty"`
	DualMA        *quant.DualMAParams  `json:"dualma,omitempty"`
	Tech          *quant.TechParams    `json:"tech,omitempty"`
	EnsembleSpecs []quant.StrategySpec `json:"ensemble_specs,omitempty"`
}

type portfolioSpec struct {
	MaxHoldings    int                `json:"max_holdings"`
	RankN          int                `json:"rank_n"`
	WeightMode     string             `json:"weight_mode"`
	RankMode       string             `json:"rank_mode"`
	RenormHoldings bool               `json:"renorm_holdings"`
	VolTarget      float64            `json:"vol_target"`
	RebalanceBand  float64            `json:"rebalance_band"`
	MaxLegWeight   float64            `json:"max_leg_weight"`
	CategoryLimits map[string]float64 `json:"category_limits"`
	MaxPremium     float64            `json:"max_premium"`
	PremiumMode    string             `json:"premium_mode"`
	CashYield      float64            `json:"cash_yield"`
	BenchmarkCode  string             `json:"benchmark_code"`
	UseRegime      bool               `json:"use_regime"`
}

type frozen struct {
	Version     string        `json:"version"`
	LockedAt    string        `json:"locked_at"`
	ReviewAfter string        `json:"review_after"`
	Hash        string        `json:"hash"`
	Note        string        `json:"note"`
	Assets      []assetSpec   `json:"assets,omitempty"`
	Portfolio   portfolioSpec `json:"portfolio,omitempty"`
}

// manifest 是落盘的公开清单：只保留版本、冻结时间、复核日期与哈希，不写策略参数。
type manifest struct {
	Version     string `json:"version"`
	LockedAt    string `json:"locked_at"`
	ReviewAfter string `json:"review_after"`
	Hash        string `json:"hash"`
	Note        string `json:"note"`
}

func current() frozen {
	cfg := quant.DefaultPortfolioConfig()
	var assets []assetSpec
	for _, a := range quant.Assets {
		assets = append(assets, assetSpec{
			Code: a.Code, Strategy: a.Strategy, T1: a.T1, LimitPct: a.LimitPct, Category: a.Category,
			Tread: a.Tread, MACD: a.MACD, Vol: a.Vol, MA: a.MA, DualMA: a.DualMA, Tech: a.Tech,
			EnsembleSpecs: a.EnsembleSpecs,
		})
	}
	return frozen{
		Version:     "v2027.01.06",
		LockedAt:    "2027-01-01",
		ReviewAfter: "2027-12-31",
		Note:        "滚动年度 walk-forward 单策略（2026-12-31 选参，用于 2027；10 只池、MH5/RN20/类别85-85-67/溢价3%）；2027-12-31 下一次重选。修改任何策略/组合参数后必须重新运行 -out 并更新版本号，CI 会校验一致性。",
		Assets:      assets,
		Portfolio: portfolioSpec{
			MaxHoldings: cfg.MaxHoldings, RankN: cfg.RankN, WeightMode: cfg.WeightMode, RankMode: cfg.RankMode,
			RenormHoldings: cfg.RenormHoldings, VolTarget: cfg.VolTarget, RebalanceBand: cfg.RebalanceBand,
			MaxLegWeight: cfg.MaxLegWeight, CategoryLimits: cfg.CategoryLimits, MaxPremium: cfg.MaxPremium,
			PremiumMode: cfg.PremiumMode, CashYield: cfg.CashYield, BenchmarkCode: cfg.BenchmarkCode, UseRegime: cfg.UseRegime,
		},
	}
}

func hashOf(f frozen) string {
	f.Hash = ""
	b, _ := json.Marshal(f)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func main() {
	out := flag.String("out", "", "写入冻结清单路径")
	check := flag.String("check", "", "校验冻结清单路径")
	flag.Parse()
	cur := current()
	cur.Hash = hashOf(cur)

	if *out != "" {
		if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "创建目录失败：", err)
			os.Exit(1)
		}
		m := manifest{Version: cur.Version, LockedAt: cur.LockedAt, ReviewAfter: cur.ReviewAfter, Hash: cur.Hash, Note: cur.Note}
		b, _ := json.MarshalIndent(m, "", "  ")
		if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "写入失败：", err)
			os.Exit(1)
		}
		fmt.Printf("已冻结 %s（%s，%d 只标的，hash %s）\n", *out, cur.Version, len(cur.Assets), cur.Hash[:12])
		return
	}
	if *check != "" {
		b, err := os.ReadFile(*check)
		if err != nil {
			fmt.Fprintln(os.Stderr, "读取冻结清单失败：", err)
			os.Exit(1)
		}
		var want frozen
		if err := json.Unmarshal(b, &want); err != nil {
			fmt.Fprintln(os.Stderr, "解析冻结清单失败：", err)
			os.Exit(1)
		}
		if want.Hash != cur.Hash {
			fmt.Fprintf(os.Stderr, "策略/组合参数与冻结清单 %s（%s）不一致：当前 %s，清单 %s。若是有意变更，请运行 go run ./cmd/strategyfreeze -out %s 并更新版本号。\n",
				want.Version, *check, cur.Hash[:12], want.Hash[:12], *check)
			os.Exit(1)
		}
		fmt.Printf("冻结校验通过：%s（%s，hash %s）\n", *check, want.Version, cur.Hash[:12])
		return
	}
	fmt.Printf("当前版本 %s，hash %s，标的 %d 只（用 -out 写入或 -check 校验）\n", cur.Version, cur.Hash[:12], len(cur.Assets))
	_ = time.Now
}
