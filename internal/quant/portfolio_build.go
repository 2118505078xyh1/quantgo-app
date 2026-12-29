package quant

import (
	"context"
	"fmt"
)

// DefaultPortfolioConfig 组合层的默认配置（研究结论固定下来的参数）。
//
//	Layer 1 状态层：MA200 ±2% 滞回 + 20 日斜率 + 20 日市场波动 > 35% 防御；
//	                风险预算 进攻 100% / 中性 100% / 防御 70%
//	                —— 闸门只作用在组合层，不作用在单资产上。
//	Layer 3 组合层：逆波动分配 + 组合波动目标 25% + 核心底仓 0%（纯卫星）。
//
// 选型依据（2020-01-02 ~ 2026-12-28，47→38 只可交易日的实测）：
//
//	逆波动 + 波动目标 25%：+279.17% vs 混合持有 +137.27%，超额 +141.90%，
//	最大回撤 -8.78%，夏普 1.76，年度胜率 5/7。
//	核心底仓 >0 会压低超额（0.3 → +96.69%，0.7 → +34.46%），但胜年不变；
//	固定 70/30 权重的超额更高（+112.70%）但回撤更大（-10.35%）。
func DefaultPortfolioConfig() PortfolioConfig {
	return PortfolioConfig{
		Regime: RegimeConfig{
			MaN: 200, SlopeN: 20, SlopeMin: 0.002, Hyst: 0.02, VolN: 20, VolMax: 0.35,
			AttackBudget: 1.0, NeutralBudget: 1.0, DefenseBudget: 0.70,
		},
		UseRegime:    true,
		VolTarget:    0.25,
		StaticWeight: false,
		CoreFraction: 0,
		Cash:         DefaultOptions(false).Cash,
	}
}

// PortfolioNames 组合里两条腿的中文名（展示用）。
var PortfolioNames = map[string]string{
	"513100": "纳指ETF国泰",
	"512690": "酒ETF鹏华",
}

// BuildPortfolio 从原始行情构建组合（用每只 ETF 自己的既有策略作为卫星信号）。
func BuildPortfolio(raw RawData) (*PortfolioResult, error) {
	cfg := DefaultPortfolioConfig()
	var legs []PortfolioLeg
	for _, a := range Assets {
		dailyRaw := raw.Daily[a.Code]
		if len(dailyRaw) < 120 {
			return nil, fmt.Errorf("%s 日线不足（%d 根）", a.Code, len(dailyRaw))
		}
		bars := AdjustDaily(dailyRaw, a.Actions)
		closes := make([]float64, len(bars))
		for i, b := range bars {
			closes[i] = b.Close
		}
		_, _, _, sig, err := strategyOf(a, bars, closes)
		if err != nil {
			return nil, err
		}
		opt := DefaultOptions(a.T1)
		legs = append(legs, PortfolioLeg{
			Code: a.Code, Name: a.Name, Bars: bars, Closes: closes, Signal: sig,
			Opt: opt, BaseWeight: 0.7,
		})
	}
	cfg.Legs = legs
	return RunPortfolio(cfg)
}

// BuildPortfolioResult 构建组合研究结果（错误信息放到 Error 字段而不是 panic）。
func BuildPortfolioResult(raw RawData) PortfolioResult {
	res, err := BuildPortfolio(raw)
	if err != nil {
		return PortfolioResult{Error: err.Error()}
	}
	return *res
}

// FetchPortfolio 抓行情并构建组合结果。
func FetchPortfolio(ctx context.Context) (PortfolioResult, error) {
	raw, err := FetchRaw(ctx)
	if err != nil {
		return PortfolioResult{}, err
	}
	return BuildPortfolioResult(raw), nil
}
