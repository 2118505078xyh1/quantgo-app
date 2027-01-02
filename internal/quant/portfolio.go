package quant

import (
	"fmt"
	"math"
	"sort"
)

// 组合框架（简化为两层）：
//
//	Layer 1 标的与信号：13 只 ETF 各自用自己的策略输出 0/1 信号；
//	Layer 2 组合：信号为 1 的腿按风险调整动量选前 MaxHoldings 只，等权持有（可空仓）；
//	              可选叠加状态层风险预算与组合波动目标（默认关闭）。
//
// 关键设计：
//   - 状态层作用在**组合层**，不作用在单资产上（给单资产再加闸门等于双重削减收益）；
//   - 全部在**组合层面**撮合：一个现金账户 + 每条腿的持仓，换手成本按腿的费率计；
//   - 目标仓位在第 i 日收盘确定、第 i+1 日开盘执行（lag=1），与单资产口径一致；
//   - T+1 按腿的规则（跨境 ETF T+0、股票型 ETF T+1）逐腿锁定当日买入。
//
// 组合基准是「同样资金分配的混合持有」（每条腿一直拿着自己的 ETF，按同一比例出资），
// 而不是单一资产持有 —— 同风险口径的比较才有意义。

// Regime 状态灯。
type Regime string

const (
	// RegimeAttack 进攻：趋势向上且波动正常。
	RegimeAttack Regime = "attack"
	// RegimeNeutral 中性：均线附近或趋势走平。
	RegimeNeutral Regime = "neutral"
	// RegimeDefense 防御：跌破均线或波动率超限。
	RegimeDefense Regime = "defense"
)

// Text 中文名。
func (r Regime) Text() string {
	switch r {
	case RegimeAttack:
		return "进攻"
	case RegimeNeutral:
		return "中性"
	case RegimeDefense:
		return "防御"
	}
	return "未知"
}

// RegimeConfig 状态层参数（可选，默认关闭）。
type RegimeConfig struct {
	MaN           int     // 趋势均线窗口（组合净值）
	SlopeN        int     // 均线斜率回看（0 = 不看斜率）
	SlopeMin      float64 // 斜率下限：ma/ma[SlopeN 之前] - 1
	Hyst          float64 // 均线滞回带，避免临界反复切换
	VolN          int     // 组合波动率窗口
	VolMax        float64 // 组合年化波动率上限，超过即防御
	AttackBudget  float64 // 进攻状态的风险预算（总敞口上限）
	NeutralBudget float64 // 中性状态的风险预算
	DefenseBudget float64 // 防御状态的风险预算
}

// DefaultRegimeConfig 默认：MA200 ±2% 滞回 + 20 日斜率 + 20 日组合波动 > 35% 防御；
// 风险预算 100% / 60% / 25%。
func DefaultRegimeConfig() RegimeConfig {
	return RegimeConfig{
		MaN: 200, SlopeN: 20, SlopeMin: 0.002, Hyst: 0.02, VolN: 20, VolMax: 0.35,
		AttackBudget: 1.0, NeutralBudget: 0.6, DefenseBudget: 0.25,
	}
}

// Validate 校验状态层参数。
func (c RegimeConfig) Validate() error {
	if c.MaN < 10 || c.VolN < 5 {
		return fmt.Errorf("状态层参数过小：%+v", c)
	}
	if c.Hyst < 0 || c.Hyst > 0.2 {
		return fmt.Errorf("滞回带应在 [0,0.2]：%v", c.Hyst)
	}
	if c.AttackBudget <= 0 || c.NeutralBudget < 0 || c.DefenseBudget < 0 {
		return fmt.Errorf("风险预算非法：%+v", c)
	}
	if c.AttackBudget < c.NeutralBudget || c.NeutralBudget < c.DefenseBudget {
		return fmt.Errorf("风险预算应递减：进攻 %.2f ≥ 中性 %.2f ≥ 防御 %.2f",
			c.AttackBudget, c.NeutralBudget, c.DefenseBudget)
	}
	return nil
}

// Budget 状态对应的风险预算。
func (c RegimeConfig) Budget(r Regime) float64 {
	switch r {
	case RegimeAttack:
		return c.AttackBudget
	case RegimeNeutral:
		return c.NeutralBudget
	case RegimeDefense:
		return c.DefenseBudget
	}
	return 0
}

// PortfolioLeg 组合里的一条腿（ETF + 自己的策略信号）。
type PortfolioLeg struct {
	// Code / Name 展示用。
	Code string
	Name string
	// Bars 日线（前复权）。
	Bars []Bar
	// Closes 与 Bars 等长的收盘价。
	Closes []float64
	// Signal 策略信号（0..1），与 Bars 等长：第 i 根由第 i 根收盘决定。
	Signal []float64
	// Opt 该腿的成本与规则（佣金、滑点、冲击、整手、涨跌停、量限、T+1）。
	Opt Options
	// Premium 与 Bars 等长的溢价率序列（第 i 根为第 i 日开盘前已知的溢价率；nil=无数据）。
	Premium []float64
	// Category 资产类别（股票 / 跨境 / 商品），用于类别上限。
	Category string
}

// PortfolioConfig 组合参数。
type PortfolioConfig struct {
	// Legs 至少两条腿。
	Legs []PortfolioLeg
	// Regime 状态层参数（UseRegime=false 时不参与）。
	Regime RegimeConfig
	// UseRegime 是否启用状态层风险预算（默认关闭：实测会降低收益与夏普）。
	UseRegime bool
	// VolTarget 组合年化波动目标；0 = 关闭（默认关闭）。
	VolTarget float64
	// MaxHoldings 同时持有的腿数上限（0 = 不限）。信号为 1 的腿超过上限时，
	// 按 RankMode 排序取前 MaxHoldings 条，其余空仓（现金）。
	MaxHoldings int
	// RankN 选腿动量的回看窗口（默认 20 日）。
	RankN int
	// RenormHoldings true = 选中腿的权重重新归一到 1（吃满预算）；
	// false = 未命中的预算留现金。
	RenormHoldings bool
	// WeightMode 选中腿之间的权重分配：
	// "equal"（默认，等权）| "invvol"（全样本逆波动）| "rvol"（近 20 日逆波动）| "mom" | "momvol" | "rank"。
	WeightMode string
	// RankMode 选腿排序方式："riskadj"（默认，动量 / 近 20 日波动）| "mom"（纯动量）。
	RankMode string
	// MaxLegWeight 单腿权重上限（0 = 不限）；超出部分按比例分给未达上限的腿，分不出去留现金。
	MaxLegWeight float64
	// DDStart / DDFull / DDFloor 账户回撤动态缩仓：回撤超过 DDStart 开始线性压降，
	// 到 DDFull 时压到 DDFloor 倍；DDStart<=0 关闭。
	DDStart float64
	DDFull  float64
	DDFloor float64
	// Cash 组合初始资金。
	Cash float64
	// Start 回测起点 YYYY-MM-DD；空 = ResearchStart。
	Start string
	// CostMult 成本倍数（压力测试用；1 = 正常）。
	CostMult float64
	// RebalanceBand 权重漂移容忍带（0 = 每天精确再平衡）；>0 时已持有腿仅在
	// |目标权重 - 当前权重| > RebalanceBand 时才调仓；新进/退出仍立即执行。
	RebalanceBand float64
	// RebalanceEvery 每隔 N 个交易日再平衡一次已持有腿（<=1 = 每天）；期间只处理新进/退出。
	RebalanceEvery int
	// MaxPremium >0 时启用溢价过滤（QDII/LOF 高溢价不买/剔除）；0 = 关闭。
	MaxPremium float64
	// PremiumMode 溢价过滤方式："skip"（仅跳过买入，已有持仓保留）、"exclude"（高溢价直接从选择池剔除）。
	PremiumMode string
	// CategoryLimits 各类别权重上限（如 {"跨境":0.5,"商品":0.34}）；超过时该类持仓按比例缩减，剩余留现金。
	CategoryLimits map[string]float64
	// CashYield 现金年化收益率（默认 1.5%，按 244 日每日复利计入现金）。
	CashYield float64
	// BenchmarkCode 基准标的代码（默认 513100 纳指ETF买入持有）；找不到时回退等权持有全部标的。
	BenchmarkCode string
}

// PortfolioLegResult 单腿在组合里的状态与绩效。
type PortfolioLegResult struct {
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	Weight     float64   `json:"weight"`
	Exposure   float64   `json:"exposure"`
	Signal     float64   `json:"signal"`
	State      Regime    `json:"state"`
	StateText  string    `json:"state_text"`
	Vol        float64   `json:"vol"`
	Close      float64   `json:"close"`
	ChangePct  float64   `json:"change_pct"`
	Date       string    `json:"date"`
	Total      float64   `json:"total"`
	BenchTotal float64   `json:"bench_total"`
	CAGR       float64   `json:"cagr"`
	BenchCAGR  float64   `json:"bench_cagr"`
	Yearly     []YearRow `json:"yearly"`
	PnL        float64   `json:"pnl"`
	Category   string    `json:"category,omitempty"`
}

// PortfolioWeightPoint 一次再平衡后的腿权重。
type PortfolioWeightPoint struct {
	Date    string    `json:"date"`
	Weights []float64 `json:"weights"`
}

// PortfolioResult 组合研究结果。
type PortfolioResult struct {
	Start            string                 `json:"start"`
	End              string                 `json:"end"`
	Days             int                    `json:"days"`
	Metrics          Metrics                `json:"metrics"`
	Yearly           []YearRow              `json:"yearly"`
	YearlyMDD        map[int]float64        `json:"yearly_mdd,omitempty"`
	Monthly          []MonthRow             `json:"monthly"`
	MonthWins        int                    `json:"month_wins"`
	MonthTotal       int                    `json:"month_total"`
	MonthPositive    int                    `json:"month_positive"`
	Legs             []PortfolioLegResult   `json:"legs"`
	State            Regime                 `json:"state"`
	StateText        string                 `json:"state_text"`
	Budget           float64                `json:"budget"`
	Exposure         float64                `json:"exposure"`
	DrawdownFromPeak float64                `json:"drawdown_from_peak"`
	VolTarget        float64                `json:"vol_target"`
	UseRegime        bool                   `json:"use_regime"`
	WeightMode       string                 `json:"weight_mode"`
	RankMode         string                 `json:"rank_mode"`
	RankN            int                    `json:"rank_n"`
	Correlation      float64                `json:"correlation"`
	MaxHoldings      int                    `json:"max_holdings"`
	Holdings         int                    `json:"holdings"`
	IS               Metrics                `json:"is"`
	OOS              Metrics                `json:"oos"`
	Stress           Metrics                `json:"stress"`
	Curve            Curve                  `json:"curve"`
	Weights          []PortfolioWeightPoint `json:"weights"`
	// LatestWeights 最新交易日收盘后、下一交易日开盘执行的目标权重（与 Legs 同序）。
	LatestWeights []float64 `json:"latest_weights"`
	StateSeries   []Regime  `json:"state_series"`
	// Trades 换仓次数；Turnover 年化换手率（成交额 / 平均净值 / 年）。
	Trades   int     `json:"trades"`
	Turnover float64 `json:"turnover"`
	// CategoryPnL 各资产类别累计盈亏（元，基于初始资金 1 的净值口径）。
	CategoryPnL map[string]float64 `json:"category_pnl,omitempty"`
	// Error 构建失败时的说明（正常为空）。
	Error string `json:"error,omitempty"`
}

// smaSeries 简单均线；不足窗口的位置为 NaN。
func smaSeries(v []float64, n int) []float64 {
	out := make([]float64, len(v))
	for i := range out {
		out[i] = math.NaN()
	}
	if n < 1 || len(v) < n {
		return out
	}
	s := 0.0
	for i, x := range v {
		s += x
		if i >= n {
			s -= v[i-n]
		}
		if i >= n-1 {
			out[i] = s / float64(n)
		}
	}
	return out
}

// volSeries 年化已实现波动率序列（n 日简单收益样本标准差 × √244）。
func volSeries(v []float64, n int) []float64 {
	out := make([]float64, len(v))
	for i := range out {
		out[i] = math.NaN()
	}
	if n < 2 {
		return out
	}
	for i := n; i < len(v); i++ {
		mean := 0.0
		bad := false
		for j := i - n + 1; j <= i; j++ {
			if v[j-1] <= 0 {
				bad = true
				break
			}
			mean += v[j]/v[j-1] - 1
		}
		if bad {
			continue
		}
		mean /= float64(n)
		ss := 0.0
		for j := i - n + 1; j <= i; j++ {
			d := v[j]/v[j-1] - 1 - mean
			ss += d * d
		}
		out[i] = math.Sqrt(ss/float64(n-1)) * math.Sqrt(244)
	}
	return out
}

// regimeAt 用第 i 个及之前的数据判断状态。
func regimeAt(series []float64, i int, cfg RegimeConfig, vols []float64) Regime {
	if i < 0 || i >= len(series) || i >= len(vols) {
		return RegimeNeutral
	}
	if math.IsNaN(vols[i]) {
		return RegimeNeutral
	}
	ma := smaSeries(series, cfg.MaN)
	if i >= len(ma) || math.IsNaN(ma[i]) || ma[i] <= 0 {
		return RegimeNeutral
	}
	m := ma[i]
	if series[i] < m*(1-cfg.Hyst) {
		return RegimeDefense
	}
	if vols[i] > cfg.VolMax {
		return RegimeDefense
	}
	if cfg.SlopeN > 0 {
		if i < cfg.SlopeN || math.IsNaN(ma[i-cfg.SlopeN]) || ma[i-cfg.SlopeN] <= 0 {
			return RegimeNeutral
		}
		if ma[i]/ma[i-cfg.SlopeN]-1 <= cfg.SlopeMin {
			return RegimeNeutral
		}
	}
	if series[i] > m*(1+cfg.Hyst) {
		return RegimeAttack
	}
	return RegimeNeutral
}

// pfLegData 内部：一条腿对齐到公共日期轴后的数据。
type pfLegData struct {
	code, name, category string
	bars                 []Bar
	cl                   []float64
	sig                  []float64
	prem                 []float64
	opt                  Options
}

func premAt(p *pfLegData, i int) float64 {
	if p == nil || i < 0 || i >= len(p.prem) || len(p.prem) != len(p.bars) {
		return 0
	}
	return p.prem[i]
}

// pfPrep 把各腿裁到公共交易日轴（缺腿的日期整体剔除）。
func pfPrepare(cfg PortfolioConfig) ([]*pfLegData, []string, error) {
	if len(cfg.Legs) < 2 {
		return nil, nil, fmt.Errorf("组合至少需要 2 条腿，收到 %d", len(cfg.Legs))
	}
	start := cfg.Start
	if start == "" {
		start = ResearchStart
	}
	legs := make([]*pfLegData, len(cfg.Legs))
	common := map[string]bool{}
	for i, l := range cfg.Legs {
		if len(l.Bars) == 0 {
			return nil, nil, fmt.Errorf("%s: 没有日线", l.Code)
		}
		if len(l.Signal) != len(l.Bars) {
			return nil, nil, fmt.Errorf("%s: 信号长度 %d 与日线 %d 不一致", l.Code, len(l.Signal), len(l.Bars))
		}
		if len(l.Closes) != len(l.Bars) {
			return nil, nil, fmt.Errorf("%s: 收盘价长度 %d 与日线 %d 不一致", l.Code, len(l.Closes), len(l.Bars))
		}
		si := indexFromDate(l.Bars, start)
		if si >= len(l.Bars)-1 {
			return nil, nil, fmt.Errorf("%s: 起始日 %s 之后数据不足", l.Code, start)
		}
		var prem []float64
		if len(l.Premium) == len(l.Bars) {
			prem = l.Premium[si:]
		}
		p := &pfLegData{
			code: l.Code, name: l.Name, category: l.Category,
			bars: l.Bars[si:], cl: l.Closes[si:], sig: l.Signal[si:], prem: prem,
			opt: l.Opt,
		}
		if p.opt.Cash <= 0 {
			p.opt.Cash = 100000
		}
		if p.opt.Lot <= 0 {
			p.opt.Lot = 100
		}
		legs[i] = p
		for _, b := range p.bars {
			common[b.Date] = true
		}
	}
	for _, p := range legs {
		own := map[string]bool{}
		for _, b := range p.bars {
			own[b.Date] = true
		}
		for d := range common {
			if !own[d] {
				delete(common, d)
			}
		}
	}
	dates := make([]string, 0, len(common))
	for d := range common {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	if len(dates) < 120 {
		return nil, nil, fmt.Errorf("共同交易日不足（%d 天），无法做组合回测", len(dates))
	}
	for _, p := range legs {
		keep := make([]Bar, 0, len(p.bars))
		kc := make([]float64, 0, len(p.bars))
		ks := make([]float64, 0, len(p.bars))
		kp := make([]float64, 0, len(p.bars))
		hasPrem := len(p.prem) == len(p.bars)
		for i, b := range p.bars {
			if common[b.Date] {
				keep = append(keep, b)
				kc = append(kc, p.cl[i])
				ks = append(ks, p.sig[i])
				if hasPrem {
					kp = append(kp, p.prem[i])
				}
			}
		}
		p.bars, p.cl, p.sig = keep, kc, ks
		if hasPrem {
			p.prem = kp
		}
	}
	return legs, dates, nil
}

// pfSimulate 组合层面的撮合回测：一个现金账户 + 每腿持仓。
func pfSimulate(cfg PortfolioConfig, legs []*pfLegData, dates []string) (nav, bench []float64, weights [][]float64, states []Regime, trades int, turnover float64, baseW, next, legPnL []float64) {
	cash := cfg.Cash
	if cash <= 0 {
		cash = DefaultOptions(false).Cash
	}
	n := len(dates)
	shares := make([]int, len(legs))
	locked := make([]int, len(legs))
	nav = make([]float64, n)
	bench = make([]float64, n)
	weights = make([][]float64, n)
	states = make([]Regime, n)

	// 腿的日收益序列（用于基准与逆波动）
	legRet := make([][]float64, len(legs))
	legClose := make([][]float64, len(legs))
	for li, p := range legs {
		r := make([]float64, n)
		c := make([]float64, n)
		for i := range dates {
			c[i] = p.bars[i].Close
			if i > 0 && p.bars[i-1].Close > 0 {
				r[i] = p.bars[i].Close/p.bars[i-1].Close - 1
			}
		}
		legRet[li], legClose[li] = r, c
	}

	// 基准权重（等权模式 1/N，其余全样本逆波动；属于静态基准配置，不构成前视）
	baseW = pfBaseWeights(cfg, legs, legRet)

	// 混合持有基准：起始按 baseW 出资，每腿一直拿着自己的 ETF。
	benchUnits := make([]float64, len(legs))
	for li := range legs {
		benchUnits[li] = baseW[li] * cash / legClose[li][0]
	}

	// 市场指数：各腿价格等权指数（与策略无关，用它判断状态，避免自我循环）。
	mktIdx := make([]float64, n)
	prevSum := 0.0
	for i := range dates {
		s := 0.0
		for _, p := range legs {
			s += p.bars[i].Close
		}
		if i == 0 {
			mktIdx[i] = 1
			prevSum = s
			continue
		}
		mktIdx[i] = mktIdx[i-1] * s / prevSum
		prevSum = s
	}
	mktVols := volSeries(mktIdx, cfg.Regime.VolN)

	curDate := ""
	regimeCfg := cfg.Regime
	peakNAV := cash
	legPnL = make([]float64, len(legs))

	// computeTarget 计算第 i 个交易日开盘执行的目标权重：信号/动量/波动/状态都取第 i-1 根收盘，
	// 组合波动目标与回撤缩放只用第 i-1 日及之前的净值（无前视）。
	// i == n 表示最新交易日收盘后、下一交易日开盘的目标权重（页面“当前持仓”与模拟盘次日委托）。
	computeTarget := func(i int) ([]float64, Regime) {
		// 状态层：用市场指数（截至 i-1）判断状态 → 第 i 日开盘执行
		regime := RegimeAttack
		budget := 1.0
		if cfg.UseRegime {
			if i > 0 {
				regime = regimeAt(mktIdx, i-1, regimeCfg, mktVols)
			} else {
				regime = RegimeNeutral
			}
			budget = regimeCfg.Budget(regime)
		}

		// 组合波动目标：用截至 i-1 的组合收益波动
		scale := 1.0
		if cfg.VolTarget > 0 && i >= regimeCfg.VolN {
			rets := make([]float64, 0, regimeCfg.VolN)
			for j := i - regimeCfg.VolN; j < i; j++ {
				if j > 0 && nav[j] > 0 && nav[j-1] > 0 {
					rets = append(rets, nav[j]/nav[j-1]-1)
				}
			}
			if len(rets) >= 5 {
				v := volOf(rets)
				if v > 0 {
					scale = cfg.VolTarget / v
					if scale > 1 {
						scale = 1
					}
				}
			}
		}

		// 目标权重：用第 i-1 根的卫星信号（lag=1），最多同时持有 MaxHoldings 条腿。
		// 有信号的腿超过上限时，按过去 RankN 日动量取最强的前 K 条；其余空仓（现金）。
		rankN := cfg.RankN
		if rankN <= 0 {
			rankN = 20
		}
		mom := make([]float64, len(legs))
		rvol := make([]float64, len(legs))
		for li, p := range legs {
			if i == 0 {
				rvol[li] = 0.2
				continue
			}
			if j := i - 1 - rankN; j >= 0 && p.bars[j].Close > 0 {
				mom[li] = p.bars[i-1].Close/p.bars[j].Close - 1
			} else if p.bars[0].Close > 0 {
				mom[li] = p.bars[i-1].Close/p.bars[0].Close - 1
			}
			v := 0.2
			if i >= 21 {
				mean, cnt := 0.0, 0
				for j := i - 20; j < i; j++ {
					if j > 0 {
						mean += legRet[li][j]
						cnt++
					}
				}
				if cnt >= 10 {
					mean /= float64(cnt)
					ss := 0.0
					for j := i - 20; j < i; j++ {
						if j > 0 {
							d := legRet[li][j] - mean
							ss += d * d
						}
					}
					if ss > 0 {
						v = math.Sqrt(ss/float64(cnt-1)) * math.Sqrt(244)
					}
				}
			}
			if v <= 0 {
				v = 0.2
			}
			rvol[li] = v
		}
		active := make([]bool, len(legs))
		activeCount := 0
		for li := range legs {
			if i > 0 && legs[li].sig[i-1] > 0 {
				if cfg.MaxPremium > 0 && cfg.PremiumMode == "exclude" && premAt(legs[li], i) > cfg.MaxPremium {
					continue
				}
				active[li] = true
				activeCount++
			}
		}
		scoreOf := func(li int) float64 {
			if cfg.RankMode == "riskadj" {
				return mom[li] / rvol[li]
			}
			return mom[li]
		}
		if cfg.MaxHoldings > 0 && activeCount > cfg.MaxHoldings {
			cands := make([]int, 0, activeCount)
			for li := range legs {
				if active[li] {
					cands = append(cands, li)
				}
			}
			sort.SliceStable(cands, func(a, b int) bool {
				sa, sb := scoreOf(cands[a]), scoreOf(cands[b])
				if sa != sb {
					return sa > sb
				}
				return legs[cands[a]].code < legs[cands[b]].code
			})
			for k := cfg.MaxHoldings; k < len(cands); k++ {
				active[cands[k]] = false
			}
		}
		sel := make([]int, 0, len(legs))
		for li := range legs {
			if active[li] {
				sel = append(sel, li)
			}
		}
		wSel := make([]float64, len(legs))
		if len(sel) > 0 {
			mode := cfg.WeightMode
			if mode == "" {
				mode = "equal"
			}
			switch mode {
			case "invvol":
				for _, li := range sel {
					wSel[li] = baseW[li]
				}
			case "mom":
				sum := 0.0
				for _, li := range sel {
					if mom[li] > 0 {
						wSel[li] = mom[li]
						sum += wSel[li]
					}
				}
				if sum <= 0 {
					for _, li := range sel {
						wSel[li] = 1
					}
				}
			case "momvol":
				sum := 0.0
				for _, li := range sel {
					if mom[li] > 0 {
						wSel[li] = mom[li] / rvol[li]
						sum += wSel[li]
					}
				}
				if sum <= 0 {
					for _, li := range sel {
						wSel[li] = 1 / rvol[li]
					}
				}
			case "rvol":
				for _, li := range sel {
					wSel[li] = 1 / rvol[li]
				}
			case "rank":
				order := append([]int(nil), sel...)
				sort.SliceStable(order, func(a, b int) bool {
					sa, sb := scoreOf(order[a]), scoreOf(order[b])
					if sa != sb {
						return sa > sb
					}
					return legs[order[a]].code < legs[order[b]].code
				})
				for k, li := range order {
					wSel[li] = float64(len(order) - k)
				}
			default: // equal
				for _, li := range sel {
					wSel[li] = 1
				}
			}
			if cfg.RenormHoldings {
				sum := 0.0
				for _, li := range sel {
					sum += wSel[li]
				}
				if sum > 0 {
					for _, li := range sel {
						wSel[li] /= sum
					}
				}
			}
		}
		if capW := cfg.MaxLegWeight; capW > 0 && capW < 1 {
			for iter := 0; iter < len(sel); iter++ {
				over := 0.0
				for _, li := range sel {
					if wSel[li] > capW {
						over += wSel[li] - capW
						wSel[li] = capW
					}
				}
				if over <= 1e-12 {
					break
				}
				sumFree := 0.0
				for _, li := range sel {
					if wSel[li] < capW-1e-12 {
						sumFree += wSel[li]
					}
				}
				if sumFree <= 0 {
					break
				}
				for _, li := range sel {
					if wSel[li] < capW-1e-12 {
						wSel[li] += over * wSel[li] / sumFree
					}
				}
			}
		}
		if len(cfg.CategoryLimits) > 0 {
			for cat, lim := range cfg.CategoryLimits {
				if lim <= 0 {
					continue
				}
				sum := 0.0
				for li, p := range legs {
					if active[li] && p.category == cat {
						sum += wSel[li]
					}
				}
				if sum > lim+1e-12 {
					f := lim / sum
					for li, p := range legs {
						if active[li] && p.category == cat {
							wSel[li] *= f
						}
					}
				}
			}
		}
		ddScale := 1.0
		if cfg.DDStart > 0 && i > 0 && peakNAV > 0 {
			dd := nav[i-1]/peakNAV - 1
			if dd < -cfg.DDStart {
				full := cfg.DDFull
				if full <= cfg.DDStart {
					full = cfg.DDStart * 2
				}
				floor := cfg.DDFloor
				if floor <= 0 {
					floor = 0.2
				}
				if floor > 1 {
					floor = 1
				}
				if dd >= -full {
					ddScale = 1 - (1-floor)*((-dd-cfg.DDStart)/(full-cfg.DDStart))
				} else {
					ddScale = floor
				}
			}
		}
		tgt := make([]float64, len(legs))
		for li, p := range legs {
			if !active[li] {
				continue
			}
			s := p.sig[i-1]
			tgt[li] = wSel[li] * s * budget * scale * ddScale
		}
		return tgt, regime
	}

	for i := 0; i < n; i++ {
		d := dates[i]
		if d != curDate {
			curDate = d
			for li := range locked {
				locked[li] = 0
			}
		}
		if cfg.CashYield > 0 && i > 0 {
			cash *= 1 + cfg.CashYield/244.0
		}
		tgt, regime := computeTarget(i)
		states[i] = regime
		weights[i] = tgt

		// 开盘撮合：先卖后买（同一开盘内卖出回笼的现金可用于买入），
		// 避免腿顺序靠前的买单因现金不足被推迟到下一交易日。
		eqOpen := cash
		for li, p := range legs {
			eqOpen += float64(shares[li]) * p.bars[i].Open
		}
		type order struct {
			li, delta, volCap       int
			op, prevClose, turnover float64
		}
		orders := make([]order, len(legs))
		for li, p := range legs {
			op := p.bars[i].Open
			o := order{li: li, op: op}
			if op > 0 {
				lot := p.opt.Lot
				prevClose := 0.0
				prevVol, turnover := 0.0, 0.0
				if i > 0 {
					prevClose = p.bars[i-1].Close
					// 量限与冲击成本用前一根的成交量/额（开盘时已知），不用当天全天量。
					pb := p.bars[i-1]
					prevVol = pb.Volume
					turnover = pb.Amount
					if !(turnover > 0) && prevVol > 0 {
						px := pb.Close
						if !(px > 0) {
							px = op
						}
						turnover = prevVol * px
					}
				}
				volCap := 0
				if p.opt.VolumeLimitPct > 0 && prevVol > 0 {
					volCap = int(math.Floor(prevVol*p.opt.VolumeLimitPct/float64(lot))) * lot
				}
				targetValue := tgt[li] * eqOpen
				targetShares := int(math.Floor(targetValue/(op*float64(lot)))) * lot
				if targetShares < 0 {
					targetShares = 0
				}
				// 溢价过滤（skip 模式）：高溢价时只跳过买入，已有持仓/卖出不受影响。
				if cfg.MaxPremium > 0 && cfg.PremiumMode != "exclude" && targetShares > shares[li] && premAt(p, i) > cfg.MaxPremium {
					targetShares = shares[li]
				}
				// 换手控制：新进/退出立即执行；已持有的腿仅在再平衡日且漂移超过容忍带时调仓。
				if shares[li] > 0 && tgt[li] > 0 && targetShares != shares[li] {
					skip := false
					if cfg.RebalanceEvery > 1 && i%cfg.RebalanceEvery != 0 {
						skip = true
					}
					if cfg.RebalanceBand > 0 && eqOpen > 0 {
						curW := float64(shares[li]) * op / eqOpen
						if math.Abs(tgt[li]-curW) <= cfg.RebalanceBand {
							skip = true
						}
					}
					if skip {
						targetShares = shares[li]
					}
				}
				o.delta = targetShares - shares[li]
				o.prevClose, o.turnover, o.volCap = prevClose, turnover, volCap
			}
			orders[li] = o
		}
		// 执行顺序按代码固定，保证回测结果不随 Assets 排列顺序变化（撮合细节只受标的本身影响）。
		exec := append([]order(nil), orders...)
		sort.SliceStable(exec, func(i, j int) bool { return legs[exec[i].li].code < legs[exec[j].li].code })
		// 先卖
		for _, o := range exec {
			if o.op <= 0 || o.delta >= 0 {
				continue
			}
			p := legs[o.li]
			if p.opt.LimitPct > 0 && o.prevClose > 0 && o.op <= o.prevClose*(1-p.opt.LimitPct)+1e-9 {
				continue // 跌停卖不掉
			}
			sellable := shares[o.li] - locked[o.li]
			if sellable <= 0 {
				continue
			}
			sh := -o.delta
			if sh > sellable {
				sh = sellable
			}
			if o.volCap > 0 && sh > o.volCap {
				sh = o.volCap
			}
			sh = (sh / p.opt.Lot) * p.opt.Lot
			if sh <= 0 {
				continue
			}
			px, fee, ok := pfSellPrice(p, o.op, sh, o.turnover, o.prevClose)
			if !ok {
				continue
			}
			cash += float64(sh)*px - fee
			turnover += float64(sh) * px
			legPnL[o.li] += float64(sh)*px - fee
			shares[o.li] -= sh
			trades++
		}
		// 再买
		for _, o := range exec {
			if o.op <= 0 || o.delta <= 0 {
				continue
			}
			p := legs[o.li]
			if p.opt.LimitPct > 0 && o.prevClose > 0 && o.op >= o.prevClose*(1+p.opt.LimitPct)-1e-9 {
				continue // 涨停买不到
			}
			sh := o.delta
			if o.volCap > 0 && sh > o.volCap {
				sh = o.volCap
			}
			for sh > 0 {
				px, fee, ok := pfBuyPrice(p, o.op, sh, o.turnover, o.prevClose)
				if !ok {
					break
				}
				need := float64(sh)*px + fee
				if need > cash {
					sh -= p.opt.Lot
					continue
				}
				cash -= need
				turnover += float64(sh) * px
				legPnL[o.li] -= need
				shares[o.li] += sh
				locked[o.li] += sh
				trades++
				break
			}
		}

		// 收盘盯市
		eq := cash
		for li, p := range legs {
			eq += float64(shares[li]) * p.bars[i].Close
		}
		nav[i] = eq
		if nav[i] > peakNAV {
			peakNAV = nav[i]
		}
		beq := 0.0
		for li := range legs {
			beq += benchUnits[li] * legClose[li][i]
		}
		bench[i] = beq
	}

	if n > 0 {
		for li, p := range legs {
			legPnL[li] += float64(shares[li]) * p.bars[n-1].Close
		}
	}
	// 外部基准（默认纳指 ETF 513100 买入持有）；缺失时保留等权持有基准。
	if cfg.BenchmarkCode != "" {
		for _, p := range legs {
			if p.code == cfg.BenchmarkCode && len(p.bars) == n && n > 0 && p.bars[0].Close > 0 {
				for i := 0; i < n; i++ {
					bench[i] = cash * p.bars[i].Close / p.bars[0].Close
				}
				break
			}
		}
	}
	// 最新收盘后的下一交易日目标权重（不参与回测撮合，只用于展示与模拟盘次日委托）。
	nextTgt, _ := computeTarget(n)
	next = nextTgt
	return nav, bench, weights, states, trades, turnover, baseW, next, legPnL
}

// pfBaseWeights 计算基准权重（Layer 4 的基准混合持有）：等权模式用 1/N，其余用全样本逆波动。
func pfBaseWeights(cfg PortfolioConfig, legs []*pfLegData, legRet [][]float64) []float64 {
	n := len(legs)
	baseW := make([]float64, n)
	if cfg.WeightMode == "equal" {
		for i := range baseW {
			baseW[i] = 1 / float64(n)
		}
		return baseW
	}
	vols := make([]float64, n)
	for li := range legs {
		ss, cnt := 0.0, 0
		for i := 1; i < len(legRet[li]); i++ {
			ss += legRet[li][i] * legRet[li][i]
			cnt++
		}
		v := 0.2
		if cnt > 0 {
			v = math.Sqrt(ss/float64(cnt)) * math.Sqrt(244)
		}
		if v <= 0 {
			v = 0.2
		}
		vols[li] = v
	}
	sum := 0.0
	for li := range legs {
		baseW[li] = 1 / vols[li]
		sum += baseW[li]
	}
	for li := range baseW {
		baseW[li] /= sum
	}
	return baseW
}

// pfBuyPrice 买入成交价（含滑点与冲击）与佣金。
func pfBuyPrice(p *pfLegData, op float64, sh int, turnover, prevClose float64) (float64, float64, bool) {
	amt := float64(sh) * op
	imp := 0.0
	if p.opt.ImpactCoeff > 0 && turnover > 0 {
		imp = p.opt.ImpactCoeff * math.Pow(amt/turnover, 2)
	}
	px := op * (1 + p.opt.Slippage + imp)
	if p.opt.LimitPct > 0 && prevClose > 0 {
		if lim := prevClose * (1 + p.opt.LimitPct); px > lim {
			px = lim
		}
	}
	fee := math.Max(amt*p.opt.Commission, p.opt.MinCommission)
	return px, fee, px > 0
}

// pfSellPrice 卖出成交价（含滑点与冲击）与佣金。
func pfSellPrice(p *pfLegData, op float64, sh int, turnover, prevClose float64) (float64, float64, bool) {
	amt := float64(sh) * op
	imp := 0.0
	if p.opt.ImpactCoeff > 0 && turnover > 0 {
		imp = p.opt.ImpactCoeff * math.Pow(amt/turnover, 2)
	}
	px := op * (1 - p.opt.Slippage - imp)
	if px < 1e-6 {
		px = 1e-6
	}
	if p.opt.LimitPct > 0 && prevClose > 0 {
		if lim := prevClose * (1 - p.opt.LimitPct); px < lim {
			px = lim
		}
	}
	fee := math.Max(amt*p.opt.Commission, p.opt.MinCommission)
	return px, fee, true
}

// volOf 序列的年化波动率。
func volOf(rets []float64) float64 {
	if len(rets) < 2 {
		return 0
	}
	m := 0.0
	for _, r := range rets {
		m += r
	}
	m /= float64(len(rets))
	ss := 0.0
	for _, r := range rets {
		ss += (r - m) * (r - m)
	}
	return math.Sqrt(ss/float64(len(rets)-1)) * math.Sqrt(244)
}

// RunPortfolio 运行组合回测。
func RunPortfolio(cfg PortfolioConfig) (*PortfolioResult, error) {
	if err := cfg.Regime.Validate(); err != nil {
		return nil, err
	}
	legs, dates, err := pfPrepare(cfg)
	if err != nil {
		return nil, err
	}
	if cfg.Cash <= 0 {
		cfg.Cash = DefaultOptions(false).Cash
	}
	// 成本倍数（压力测试）
	if cfg.CostMult != 0 && cfg.CostMult != 1 {
		for _, p := range legs {
			p.opt.Commission *= cfg.CostMult
			p.opt.Slippage *= cfg.CostMult
			p.opt.ImpactCoeff *= cfg.CostMult
			p.opt.MinCommission *= cfg.CostMult
		}
	}
	nav, bench, weights, states, trades, turnover, _, next, legPnL := pfSimulate(cfg, legs, dates)

	res := &Result{Dates: dates, NAV: nav, BenchNAV: bench}
	m := ComputeMetrics(res, cfg.Cash)
	ys := YearlyReturns(res)
	months := MonthlyReturns(res)
	// 分年度最大回撤（年内峰值起算）。
	ymdd := map[int]float64{}
	curY, peakY := 0, 0.0
	for i, d := range dates {
		y := 0
		if len(d) >= 4 {
			for _, ch := range d[:4] {
				y = y*10 + int(ch-'0')
			}
		}
		if y != curY {
			curY = y
			peakY = nav[i]
		}
		if nav[i] > peakY {
			peakY = nav[i]
		}
		if peakY > 0 {
			if dd := nav[i]/peakY - 1; dd < ymdd[y] {
				ymdd[y] = dd
			}
		}
	}

	out := &PortfolioResult{
		Start: dates[0], End: dates[len(dates)-1], Days: len(dates),
		Metrics: m, Yearly: ys, YearlyMDD: ymdd, Monthly: months, StateSeries: states,
		VolTarget: cfg.VolTarget, UseRegime: cfg.UseRegime,
		WeightMode: cfg.WeightMode, RankMode: cfg.RankMode, RankN: cfg.RankN,
	}
	out.State = states[len(states)-1]
	out.StateText = out.State.Text()
	out.Budget = cfg.Regime.Budget(out.State)
	out.MaxHoldings = cfg.MaxHoldings
	out.Trades = trades
	avgNAV := 0.0
	for _, v := range nav {
		avgNAV += v
	}
	if len(nav) > 0 {
		avgNAV /= float64(len(nav))
	}
	if years := float64(len(nav)-1) / 244.0; avgNAV > 0 && years > 0 {
		out.Turnover = turnover / avgNAV / years
	}
	{
		peak := 0.0
		for _, v := range nav {
			if v > peak {
				peak = v
			}
		}
		if peak > 0 && len(nav) > 0 {
			out.DrawdownFromPeak = nav[len(nav)-1]/peak - 1
		}
	}
	// 当前目标权重 = 最新收盘后、下一交易日开盘要执行的权重（与 Legs 的 Signal 同为最新收盘口径）。
	if len(next) > 0 {
		out.LatestWeights = append([]float64(nil), next...)
		for _, w := range next {
			if w > 0 {
				out.Holdings++
			}
		}
	}
	out.MonthWins, out.MonthTotal, out.MonthPositive = MonthStats(months)

	// 敞口（最新目标权重之和）
	exposure := 0.0
	for _, w := range next {
		exposure += w
	}
	out.Exposure = exposure

	// 单腿结果
	for li, p := range legs {
		lg := PortfolioLegResult{
			Code: p.code, Name: p.name, Category: p.category,
			Signal: p.sig[len(p.sig)-1],
			Close:  p.bars[len(p.bars)-1].Close, Date: dates[len(dates)-1],
		}
		if li < len(next) {
			lg.Weight = next[li]
		}
		// 腿的独立绩效（自己的策略信号，1 倍资金）
		legRes := RunBars(p.bars, p.sig, p.opt)
		lm := ComputeMetrics(legRes, p.opt.Cash)
		lg.Total, lg.BenchTotal = lm.Total, lm.BenchTotal
		lg.CAGR, lg.BenchCAGR = lm.CAGR, lm.BenchCAGR
		lg.Yearly = YearlyReturns(legRes)
		lg.State = regimeAt(legRes.NAV, len(legRes.NAV)-1, cfg.Regime, volSeries(legRes.NAV, cfg.Regime.VolN))
		lg.StateText = lg.State.Text()
		lv := volSeries(legRes.NAV, cfg.Regime.VolN)
		lg.Vol = lv[len(lv)-1]
		if len(p.bars) > 1 && p.bars[len(p.bars)-2].Close > 0 {
			lg.ChangePct = p.bars[len(p.bars)-1].Close/p.bars[len(p.bars)-2].Close - 1
		}
		if li < len(legPnL) {
			lg.PnL = legPnL[li]
		}
		out.Legs = append(out.Legs, lg)
	}
	out.CategoryPnL = map[string]float64{}
	for li, p := range legs {
		cat := p.category
		if cat == "" {
			cat = "其他"
		}
		if li < len(legPnL) {
			out.CategoryPnL[cat] += legPnL[li]
		}
	}

	// 相关度：全部腿两两（按各自卫星信号近似的策略日收益）相关性的平均值。
	if len(legs) >= 2 {
		series := make([][]float64, len(legs))
		for li, p := range legs {
			s := make([]float64, 0, len(dates)-1)
			for i := 1; i < len(dates); i++ {
				s = append(s, legRetOf(p, dates, i))
			}
			series[li] = s
		}
		sum, cnt := 0.0, 0
		for a := 0; a < len(legs); a++ {
			for b := a + 1; b < len(legs); b++ {
				sum += correlation(series[a], series[b])
				cnt++
			}
		}
		if cnt > 0 {
			out.Correlation = sum / float64(cnt)
		}
	}

	// IS / OOS
	out.IS = sliceMetrics(res, cfg.Cash, "2021-01-01", "2024-01-01")
	out.OOS = sliceMetrics(res, cfg.Cash, "2024-01-01", "2100-01-01")

	// 成本压力（3 倍）
	stressCfg := cfg
	stressCfg.CostMult = 3
	sLegs, sDates, err := pfPrepare(stressCfg)
	if err != nil {
		return nil, err
	}
	for _, p := range sLegs {
		p.opt.Commission *= 3
		p.opt.Slippage *= 3
		p.opt.ImpactCoeff *= 3
		p.opt.MinCommission *= 3
	}
	sNav, sBench, _, _, _, _, _, _, _ := pfSimulate(stressCfg, sLegs, sDates)
	out.Stress = ComputeMetrics(&Result{Dates: sDates, NAV: sNav, BenchNAV: sBench}, cfg.Cash)

	// 权重历史：每月一条
	curMonth := ""
	for i, d := range dates {
		mon := d[:7]
		if mon != curMonth {
			curMonth = mon
			out.Weights = append(out.Weights, PortfolioWeightPoint{Date: d, Weights: append([]float64(nil), weights[i]...)})
		}
	}

	// 曲线：组合净值 vs 混合持有（价格用等权价格指数）
	priceIdx := make([]float64, len(dates))
	prevSum := 0.0
	for i := range dates {
		s := 0.0
		for _, p := range legs {
			s += p.bars[i].Close
		}
		if i == 0 {
			prevSum = s
			priceIdx[i] = 1
			continue
		}
		priceIdx[i] = priceIdx[i-1] * s / prevSum
		prevSum = s
	}
	step := 1
	if len(dates) > 330 {
		step = len(dates)/320 + 1
	}
	cv := Curve{}
	for i := 0; i < len(dates); i += step {
		cv.Dates = append(cv.Dates, dates[i])
		cv.Price = append(cv.Price, finite(priceIdx[i]))
		cv.Strategy = append(cv.Strategy, finite(nav[i]/cfg.Cash))
		cv.Bench = append(cv.Bench, finite(bench[i]/cfg.Cash))
	}
	out.Curve = cv
	return out, nil
}

func legSeries(p *pfLegData, dates []string, i int) float64 {
	return 0
}

// legRetOf 第 i 日该腿按自身卫星信号的收益（用于相关性）。
func legRetOf(p *pfLegData, dates []string, i int) float64 {
	if i <= 0 || i >= len(p.bars) {
		return 0
	}
	// 用卫星信号近似：信号为 1 时吃当日涨跌，否则 0（近似持仓收益）
	r := p.bars[i].Close/p.bars[i-1].Close - 1
	if p.sig[i-1] > 0 {
		return r
	}
	return 0
}

// sliceMetrics 取 [from, to) 区间的绩效（策略与基准一起）。
func sliceMetrics(res *Result, cash float64, from, to string) Metrics {
	var ds []string
	var nav, bn []float64
	for i, d := range res.Dates {
		if d >= from && d < to {
			ds = append(ds, d)
			nav = append(nav, res.NAV[i])
			bn = append(bn, res.BenchNAV[i])
		}
	}
	if len(ds) < 2 {
		return Metrics{}
	}
	return ComputeMetrics(&Result{Dates: ds, NAV: nav, BenchNAV: bn}, cash)
}

// correlation 两条序列的皮尔逊相关系数。
func correlation(x, y []float64) float64 {
	n := min(len(x), len(y))
	if n < 3 {
		return 0
	}
	x = x[:n]
	y = y[:n]
	mx, my := 0.0, 0.0
	for i := 0; i < n; i++ {
		mx += x[i]
		my += y[i]
	}
	mx /= float64(n)
	my /= float64(n)
	sxy, sxx, syy := 0.0, 0.0, 0.0
	for i := 0; i < n; i++ {
		dx, dy := x[i]-mx, y[i]-my
		sxy += dx * dy
		sxx += dx * dx
		syy += dy * dy
	}
	if sxx <= 0 || syy <= 0 {
		return 0
	}
	return sxy / math.Sqrt(sxx*syy)
}
