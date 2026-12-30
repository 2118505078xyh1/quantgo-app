package quant

import (
	"fmt"
	"math"
	"sort"
)

// 四层组合框架（Layer 1-4）：
//
//	Layer 1 资产层：若干条腿（不同 ETF / 不同市场），要求低相关；
//	Layer 2 状态层：把组合环境判为 进攻 / 中性 / 防御，给出风险预算上限；
//	Layer 3 卫星层：每条腿用各自的择时信号决定「这条腿买多少」（0..1）；
//	Layer 4 组合层：腿间资金分配（固定 / 逆波动）+ 组合波动目标 + 目标仓位再平衡。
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

// RegimeConfig 状态层参数（Layer 2）。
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

// PortfolioLeg 组合里的一条腿（Layer 1 + Layer 3）。
type PortfolioLeg struct {
	// Code / Name 展示用。
	Code string
	Name string
	// Bars 日线（前复权）。
	Bars []Bar
	// Closes 与 Bars 等长的收盘价。
	Closes []float64
	// Signal 卫星信号（0..1），与 Bars 等长：第 i 根由第 i 根收盘决定。
	Signal []float64
	// Opt 该腿的成本与规则（佣金、滑点、冲击、整手、涨跌停、量限、T+1）。
	Opt Options
	// BaseWeight 固定资金分配比例（0..1）；StaticWeight=true 时使用。
	BaseWeight float64
	// Sleeve 风险预算分组（如 "core" / "satellite"）；配合 SleeveBudget 使用。
	Sleeve string
}

// PortfolioConfig 组合参数。
type PortfolioConfig struct {
	// Legs 至少两条腿。
	Legs []PortfolioLeg
	// Regime 状态层参数。
	Regime RegimeConfig
	// UseRegime 是否启用状态层风险预算。
	UseRegime bool
	// VolTarget 组合年化波动目标；0 = 关闭。
	VolTarget float64
	// StaticWeight true = 用每条腿的 BaseWeight 固定分配；false = 逆波动分配。
	StaticWeight bool
	// SleeveBudget 风险预算分组（Layer 4）：给定时按组分配总预算，
	// 组内仍用逆波动（1/σ 归一）。例如 core 0.7 / satellite 0.3：
	// 主攻腿合计拿 70% 风险预算，分散腿合计拿 30%，避免新增低波资产稀释主攻腿超额。
	// 每条腿的 Sleeve 都必须在 map 里，否则退回全池逆波动。
	SleeveBudget map[string]float64
	// MaxHoldings 同时持有的腿数上限（0 = 不限）。信号为 1 的腿超过上限时，
	// 按过去 RankN 日动量从强到弱取前 MaxHoldings 条，其余空仓（现金）。
	MaxHoldings int
	// RankN 选腿动量的回看窗口（默认 20 日）。
	RankN int
	// RenormHoldings true = 把命中腿的基准权重重新归一到 1，让命中的腿吃满风险预算；
	// false = 未命中的预算留现金。
	RenormHoldings bool
	// CoreFraction 每条腿的「核心底仓」比例（0..1）：
	//   目标仓位 = baseW × (Core + (1-Core) × 卫星信号)。
	//   Core=0 = 纯卫星（信号 0/1，满仓或空仓）；Core=0.5 = 一半底仓 + 一半卫星。
	//   提高 Core 会缩小相对基准的偏离（胜年更多、超额更少），降低 Core 反之。
	CoreFraction float64
	// Cash 组合初始资金。
	Cash float64
	// Start 回测起点 YYYY-MM-DD；空 = ResearchStart。
	Start string
	// CostMult 成本倍数（压力测试用；1 = 正常）。
	CostMult float64
}

// PortfolioLegResult 单腿在组合里的状态与绩效。
type PortfolioLegResult struct {
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	Sleeve     string    `json:"sleeve"`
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
	Yearly     []YearRow `json:"yearly"`
}

// PortfolioWeightPoint 一次再平衡后的腿权重。
type PortfolioWeightPoint struct {
	Date    string    `json:"date"`
	Weights []float64 `json:"weights"`
}

// PortfolioResult 组合研究结果。
type PortfolioResult struct {
	Start       string                 `json:"start"`
	End         string                 `json:"end"`
	Days        int                    `json:"days"`
	Metrics     Metrics                `json:"metrics"`
	Yearly      []YearRow              `json:"yearly"`
	Legs        []PortfolioLegResult   `json:"legs"`
	State       Regime                 `json:"state"`
	StateText   string                 `json:"state_text"`
	Budget      float64                `json:"budget"`
	Exposure    float64                `json:"exposure"`
	VolTarget   float64                `json:"vol_target"`
	Correlation float64                `json:"correlation"`
	YearWins    int                    `json:"year_wins"`
	YearTotal   int                    `json:"year_total"`
	MaxHoldings int                    `json:"max_holdings"`
	Holdings    int                    `json:"holdings"`
	IS          Metrics                `json:"is"`
	OOS         Metrics                `json:"oos"`
	Stress      Metrics                `json:"stress"`
	Curve       Curve                  `json:"curve"`
	Weights     []PortfolioWeightPoint `json:"weights"`
	// LatestWeights 最新交易日收盘确定的各腿目标权重（与 Legs 同序）。
	LatestWeights []float64 `json:"latest_weights"`
	StateSeries   []Regime  `json:"state_series"`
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
	code, name, sleeve string
	bars               []Bar
	cl                 []float64
	sig                []float64
	opt                Options
	base               float64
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
		if si >= len(l.Bars)-2 {
			si = 0
		}
		p := &pfLegData{
			code: l.Code, name: l.Name, sleeve: l.Sleeve,
			bars: l.Bars[si:], cl: l.Closes[si:], sig: l.Signal[si:],
			opt: l.Opt, base: l.BaseWeight,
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
		for i, b := range p.bars {
			if common[b.Date] {
				keep = append(keep, b)
				kc = append(kc, p.cl[i])
				ks = append(ks, p.sig[i])
			}
		}
		p.bars, p.cl, p.sig = keep, kc, ks
	}
	return legs, dates, nil
}

// pfSimulate 组合层面的撮合回测：一个现金账户 + 每腿持仓。
func pfSimulate(cfg PortfolioConfig, legs []*pfLegData, dates []string) (nav, bench []float64, weights [][]float64, states []Regime, trades int, baseW []float64) {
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

	// 固定 / 分滑块逆波动 / 全池逆波动权重（逆波动用全样本波动率，属于静态配置，不构成前视）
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

	for i := 0; i < n; i++ {
		d := dates[i]
		if d != curDate {
			curDate = d
			for li := range locked {
				locked[li] = 0
			}
		}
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
		states[i] = regime

		// 组合波动目标：用截至 i-1 的组合收益波动
		scale := 1.0
		if cfg.VolTarget > 0 && i >= regimeCfg.VolN {
			rets := make([]float64, 0, i)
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
		core := cfg.CoreFraction
		if core < 0 {
			core = 0
		}
		if core > 1 {
			core = 1
		}
		active := make([]bool, len(legs))
		activeCount := 0
		for li := range legs {
			if i > 0 && legs[li].sig[i-1] > 0 {
				active[li] = true
				activeCount++
			}
		}
		if cfg.MaxHoldings > 0 && activeCount > cfg.MaxHoldings {
			rankN := cfg.RankN
			if rankN <= 0 {
				rankN = 20
			}
			type cand struct {
				li    int
				score float64
			}
			cands := make([]cand, 0, activeCount)
			for li, p := range legs {
				if !active[li] {
					continue
				}
				score := 0.0
				if j := i - 1 - rankN; j >= 0 && p.bars[j].Close > 0 {
					score = p.bars[i-1].Close/p.bars[j].Close - 1
				} else if p.bars[0].Close > 0 {
					score = p.bars[i-1].Close/p.bars[0].Close - 1
				}
				cands = append(cands, cand{li: li, score: score})
			}
			sort.SliceStable(cands, func(a, b int) bool {
				if cands[a].score != cands[b].score {
					return cands[a].score > cands[b].score
				}
				return legs[cands[a].li].code < legs[cands[b].li].code
			})
			for k := cfg.MaxHoldings; k < len(cands); k++ {
				active[cands[k].li] = false
			}
		}
		selBaseSum := 0.0
		selSleeve := map[string]float64{}
		for li, p := range legs {
			if active[li] {
				selBaseSum += baseW[li]
				selSleeve[p.sleeve] += baseW[li]
			}
		}
		tgt := make([]float64, len(legs))
		for li, p := range legs {
			if !active[li] {
				continue
			}
			w := baseW[li]
			if cfg.RenormHoldings {
				if len(cfg.SleeveBudget) > 0 && p.sleeve != "" {
					// 滑块内归一：选中腿仍按滑块预算（主攻 70% / 分散 30%）分配；
					// 某个滑块当天没有命中的腿，则该滑块预算留现金，不挪给另一个滑块。
					if sb := cfg.SleeveBudget[p.sleeve]; sb > 0 && selSleeve[p.sleeve] > 0 {
						w = sb * baseW[li] / selSleeve[p.sleeve]
					} else {
						w = 0
					}
				} else if selBaseSum > 0 {
					w /= selBaseSum
				}
			}
			s := p.sig[i-1]
			tgt[li] = w * (core + (1-core)*s) * budget * scale
		}
		weights[i] = append([]float64(nil), tgt...)

		// 开盘撮合
		eqOpen := cash
		for li, p := range legs {
			eqOpen += float64(shares[li]) * p.bars[i].Open
		}
		for li, p := range legs {
			op := p.bars[i].Open
			if !(op > 0) {
				continue
			}
			prevClose := 0.0
			if i > 0 {
				prevClose = p.bars[i-1].Close
			}
			lot := p.opt.Lot
			targetValue := tgt[li] * eqOpen
			targetShares := int(math.Floor(targetValue/(op*float64(lot)))) * lot
			if targetShares < 0 {
				targetShares = 0
			}
			delta := targetShares - shares[li]
			if delta == 0 {
				continue
			}
			turnover := p.bars[i].Amount
			if !(turnover > 0) {
				turnover = p.bars[i].Volume * op
			}
			volCap := 0
			if p.opt.VolumeLimitPct > 0 && p.bars[i].Volume > 0 {
				volCap = int(math.Floor(p.bars[i].Volume*p.opt.VolumeLimitPct/float64(lot))) * lot
			}
			if delta > 0 {
				// 买入
				if p.opt.LimitPct > 0 && prevClose > 0 && op >= prevClose*(1+p.opt.LimitPct)-1e-9 {
					continue // 涨停买不到
				}
				sh := delta
				if volCap > 0 && sh > volCap {
					sh = volCap
				}
				for sh > 0 {
					px, fee, ok := pfBuyPrice(p, op, sh, turnover, prevClose)
					if !ok {
						break
					}
					need := float64(sh)*px + fee
					if need > cash {
						sh -= lot
						continue
					}
					cash -= need
					shares[li] += sh
					locked[li] += sh
					trades++
					break
				}
			} else {
				// 卖出
				if p.opt.LimitPct > 0 && prevClose > 0 && op <= prevClose*(1-p.opt.LimitPct)+1e-9 {
					continue // 跌停卖不掉
				}
				sellable := shares[li] - locked[li]
				if sellable <= 0 {
					continue
				}
				sh := -delta
				if sh > sellable {
					sh = sellable
				}
				if volCap > 0 && sh > volCap {
					sh = volCap
				}
				sh = (sh / lot) * lot
				if sh <= 0 {
					continue
				}
				px, fee, ok := pfSellPrice(p, op, sh, turnover, prevClose)
				if !ok {
					continue
				}
				cash += float64(sh)*px - fee
				shares[li] -= sh
				trades++
			}
		}

		// 收盘盯市
		eq := cash
		for li, p := range legs {
			eq += float64(shares[li]) * p.bars[i].Close
		}
		nav[i] = eq
		beq := 0.0
		for li := range legs {
			beq += benchUnits[li] * legClose[li][i]
		}
		bench[i] = beq
	}
	return nav, bench, weights, states, trades, baseW
}

// pfBaseWeights 计算每条腿的基准资金权重（Layer 4 的风险预算分配）。
//
// 优先级：StaticWeight（固定 BaseWeight）> SleeveBudget（分滑块逆波动）> 全池逆波动。
func pfBaseWeights(cfg PortfolioConfig, legs []*pfLegData, legRet [][]float64) []float64 {
	n := len(legs)
	baseW := make([]float64, n)
	if cfg.StaticWeight {
		sum := 0.0
		for i, p := range legs {
			w := p.base
			if w <= 0 {
				w = 1 / float64(n)
			}
			baseW[i] = w
			sum += w
		}
		for i := range baseW {
			baseW[i] /= sum
		}
		return baseW
	}
	// 每条腿的年化波动率（全样本，静态配置）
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
	// 分滑块：组间按 SleeveBudget 切分，组内按 1/σ 归一
	if len(cfg.SleeveBudget) > 0 {
		ok := true
		for _, p := range legs {
			if _, found := cfg.SleeveBudget[p.sleeve]; !found {
				ok = false
				break
			}
		}
		if ok {
			sumInv := map[string]float64{}
			for li, p := range legs {
				sumInv[p.sleeve] += 1 / vols[li]
			}
			for li, p := range legs {
				if s := sumInv[p.sleeve]; s > 0 {
					baseW[li] = cfg.SleeveBudget[p.sleeve] * (1 / vols[li]) / s
				}
			}
			return baseW
		}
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

// RunPortfolio 运行四层框架的组合回测。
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
	nav, bench, weights, states, _, baseW := pfSimulate(cfg, legs, dates)

	res := &Result{Dates: dates, NAV: nav, BenchNAV: bench}
	m := ComputeMetrics(res, cfg.Cash)
	ys := YearlyReturns(res)

	out := &PortfolioResult{
		Start: dates[0], End: dates[len(dates)-1], Days: len(dates),
		Metrics: m, Yearly: ys, StateSeries: states,
		VolTarget: cfg.VolTarget,
	}
	out.State = states[len(states)-1]
	out.StateText = out.State.Text()
	out.Budget = cfg.Regime.Budget(out.State)
	out.MaxHoldings = cfg.MaxHoldings
	if len(weights) > 0 {
		out.LatestWeights = append([]float64(nil), weights[len(weights)-1]...)
		for _, w := range weights[len(weights)-1] {
			if w > 0 {
				out.Holdings++
			}
		}
	}
	for _, y := range ys {
		out.YearTotal++
		if y.Strategy > y.Bench {
			out.YearWins++
		}
	}

	// 敞口（最新目标权重之和）
	exposure := 0.0
	for _, w := range weights[len(weights)-1] {
		exposure += w
	}
	out.Exposure = exposure

	// 单腿结果
	for li, p := range legs {
		lg := PortfolioLegResult{
			Code: p.code, Name: p.name, Sleeve: p.sleeve, Weight: baseW[li],
			Signal: p.sig[len(p.sig)-1],
			Close:  p.bars[len(p.bars)-1].Close, Date: dates[len(dates)-1],
		}
		// 腿的独立绩效（自己的卫星信号，1 倍资金）
		legRes := RunBars(p.bars, p.sig, p.opt)
		lg.Total = ComputeMetrics(legRes, p.opt.Cash).Total
		lg.BenchTotal = ComputeMetrics(legRes, p.opt.Cash).BenchTotal
		lg.Yearly = YearlyReturns(legRes)
		lg.State = regimeAt(legRes.NAV, len(legRes.NAV)-1, cfg.Regime, volSeries(legRes.NAV, cfg.Regime.VolN))
		lg.StateText = lg.State.Text()
		lv := volSeries(legRes.NAV, cfg.Regime.VolN)
		lg.Vol = lv[len(lv)-1]
		if len(p.bars) > 1 && p.bars[len(p.bars)-2].Close > 0 {
			lg.ChangePct = p.bars[len(p.bars)-1].Close/p.bars[len(p.bars)-2].Close - 1
		}
		out.Legs = append(out.Legs, lg)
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
	out.IS = sliceMetrics(res, cfg.Cash, "2020-01-01", "2024-01-01")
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
	sNav, sBench, _, _, _, _ := pfSimulate(stressCfg, sLegs, sDates)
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
