package quant

import (
	"fmt"
)

// DefaultPortfolioConfig 组合层的默认配置（无主攻/分散滑块，自由分配）。
//
// 规则（简化成两层：标的与信号 → 组合）：
//   - 12 只 ETF 各自用自己的策略信号（0/1）；
//   - 组合层：信号为 1 的腿里，按过去 20 日「风险调整动量」（20 日收益 / 20 日波动）
//     从强到弱取前 5 条，等权持有（每条 1/K）；不足 5 条就只持这些，全无信号则空仓；
//   - 不设固定主攻/分散预算、不叠加状态层与组合波动目标（实测这两者对这套
//     选强规则会同时降低收益与夏普；需要时可用 UseRegime / VolTarget 打开）。
func DefaultPortfolioConfig() PortfolioConfig {
	return PortfolioConfig{
		Regime: RegimeConfig{
			MaN: 200, SlopeN: 20, SlopeMin: 0.002, Hyst: 0.02, VolN: 20, VolMax: 0.35,
			AttackBudget: 1.0, NeutralBudget: 1.0, DefenseBudget: 0.70,
		},
		UseRegime:      false,
		VolTarget:      0,
		WeightMode:     "equal",
		RankMode:       "riskadj",
		MaxHoldings:    5,
		RankN:          20,
		RenormHoldings: true,
		Cash:           DefaultOptions(false).Cash,
	}
}

// BuildPortfolio 从原始行情构建组合（12 只 ETF 各自策略信号，统一选强、等权持有）。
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
		bars := AdjustDaily(dailyRaw, AssetActions(a, raw))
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
			Opt: opt,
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

// buildPaperTrack 计算 2027-01-01 起的纸面表现；数据未到 2027 时返回 pending。
func buildPaperTrack(raw RawData) PaperTrack {
	out := PaperTrack{Start: PaperStart, Status: "pending"}
	minLast := ""
	for _, a := range Assets {
		bars := raw.Daily[a.Code]
		if len(bars) == 0 {
			out.Message = "2027-01-01 起自动记录纸面表现（等待数据）"
			return out
		}
		last := bars[len(bars)-1].Date
		if minLast == "" || last < minLast {
			minLast = last
		}
	}
	if minLast < PaperStart {
		out.Message = "2027-01-01 起自动记录纸面表现（等待数据）"
		return out
	}
	cfg := DefaultPortfolioConfig()
	cfg.Start = PaperStart
	res, err := BuildPortfolioWith(raw, cfg)
	if err != nil || res.Days < 2 {
		out.Message = "2027-01-01 起自动记录纸面表现（数据不足）"
		return out
	}
	out.Status = "active"
	out.StartDate, out.EndDate, out.Days = res.Start, res.End, res.Days
	out.Metrics = res.Metrics
	out.Monthly = res.Monthly
	out.MonthWins, out.MonthTotal, out.MonthPositive = res.MonthWins, res.MonthTotal, res.MonthPositive
	out.Curve = res.Curve
	return out
}
