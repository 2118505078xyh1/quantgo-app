package quant

import (
	"fmt"
)

// DefaultPortfolioConfig 组合层的默认配置（无主攻/分散滑块，自由分配）。
//
// 规则（简化成两层：标的与信号 → 组合）：
//   - 13 只 ETF 各自用自己的策略信号（0/1；2027 起为滚动年度 walk-forward 选出的策略）；
//   - 组合层：信号为 1 的腿里，按过去 20 日「风险调整动量」（20 日收益 / 20 日波动）
//     从强到弱取前 5 条，等权持有（每条 1/K）；不足 5 条就只持这些，全无信号则空仓；
//   - 组合年化波动目标 25%：用截至前一日的组合收益波动计算缩放，波动超过 25% 时按比例降仓；
//   - 再平衡容忍带 1%：已持有腿的权重漂移不超过 1 个百分点时不调仓，新进/退出立即执行；
//   - 集中度：单腿 ≤25%，股票 ≤85%、跨境 ≤85%、商品 ≤67%；
//   - 溢价过滤：QDII/LOF 开盘前已知溢价 >3% 时跳过买入（skip 模式，不强制卖出）；
//   - 状态层 UseRegime 仍关闭。
func DefaultPortfolioConfig() PortfolioConfig {
	return PortfolioConfig{
		Regime: RegimeConfig{
			MaN: 200, SlopeN: 20, SlopeMin: 0.002, Hyst: 0.02, VolN: 20, VolMax: 0.35,
			AttackBudget: 1.0, NeutralBudget: 1.0, DefenseBudget: 0.70,
		},
		UseRegime:      false,
		VolTarget:      0.25,
		WeightMode:     "equal",
		RankMode:       "riskadj",
		MaxHoldings:    5,
		RankN:          20,
		RenormHoldings: true,
		RebalanceBand:  0.01, // 持仓权重漂移 ≤1 个百分点不调仓，降低碎单与最低佣金消耗
		MaxLegWeight:   0.25, // 单腿上限 25%，避免信号不足时仓位过度集中
		CategoryLimits: map[string]float64{"股票": 0.85, "跨境": 0.85, "商品": 0.67},
		MaxPremium:     0.03, // QDII/LOF 已知溢价 >3% 时跳过买入（已有持仓不强制卖出）
		PremiumMode:    "skip",
		CashYield:      0.015,    // 现金年化 1.5% 计入（货币基金/逆回购近似）
		BenchmarkCode:  "513100", // 基准：纳指 ETF 513100 买入持有
		Cash:           DefaultOptions(false).Cash,
	}
}

// BuildPortfolio 从原始行情构建组合（13 只 ETF 各自策略信号，统一选强、等权持有）。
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
		// 滚动 walk-forward 预计算信号按日期覆盖（未覆盖日期保留当前策略信号）。
		if ov := raw.Signals[a.Code]; len(ov) > 0 {
			for i, b := range bars {
				if v, ok := ov[b.Date]; ok {
					sig[i] = v
				}
			}
		}
		opt := a.Options()
		prem := raw.Premium[a.Code]
		if len(prem) != len(bars) {
			prem = nil
		}
		legs = append(legs, PortfolioLeg{
			Code: a.Code, Name: a.Name, Bars: bars, Closes: closes, Signal: sig,
			Opt: opt, Premium: prem, Category: a.Category,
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
