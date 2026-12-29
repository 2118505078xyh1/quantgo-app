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
//	Layer 3 组合层：分滑块逆波动（主攻腿 70% / 分散腿 30%）
//	                + 最多同时持有 5 只（信号为 1 的腿按 20 日动量取前 5，命中腿吃满预算）
//	                + 组合波动目标 25%。
//
// 主攻腿（core）：513100 TREAD、512690 MACD0+波动率；
// 分散腿（satellite）：黄金、白银、原油、豆粕、标普、富时A50、德国、日经、恒生、中证A100、红利低波，
// 每只标的的 Strategy 与参数由 cmd/strategysearch 的网格搜索 + 邻域稳健门槛选出。
// 滑块把大部分风险预算留给已验证的两条主攻腿，新增资产只拿小比例预算做低相关分散。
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
		SleeveBudget: map[string]float64{
			SleeveCore:      0.70,
			SleeveSatellite: 0.30,
		},
		MaxHoldings:    5,
		RankN:          20,
		RenormHoldings: true,
		Cash:           DefaultOptions(false).Cash,
	}
}

// BuildPortfolio 从原始行情构建组合（每只 ETF 用自己的策略作为卫星信号，按滑块分配风险预算）。
func BuildPortfolio(raw RawData) (*PortfolioResult, error) {
	return BuildPortfolioWith(raw, DefaultPortfolioConfig())
}

// BuildPortfolioWith 用指定配置构建组合（腿来自研究池 Assets；用于参数对比与压力测试）。
func BuildPortfolioWith(raw RawData, cfg PortfolioConfig) (*PortfolioResult, error) {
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
			Opt: opt, Sleeve: a.Sleeve,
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
