package quant

import (
	"math"
	"sort"
)

// Options 回测参数（默认与 quantgo 的 ETF 档一致）。
type Options struct {
	Cash           float64
	Commission     float64
	MinCommission  float64
	Slippage       float64
	ImpactCoeff    float64
	Lot            int
	LimitPct       float64
	VolumeLimitPct float64
	T1             bool
}

// DefaultOptions 默认 ETF 成本与规则；t1 对股票型 ETF 为 true，对跨境 ETF 为 false。
func DefaultOptions(t1 bool) Options {
	return Options{
		Cash: 1_000_000, Commission: 0.00025, MinCommission: 5, Slippage: 0.00025,
		ImpactCoeff: 0.1, Lot: 100, LimitPct: 0.10, VolumeLimitPct: 0.10, T1: t1,
	}
}

// Trade 一笔成交。
type Trade struct {
	Date   string  `json:"date"`
	Side   string  `json:"side"`
	Price  float64 `json:"price"`
	Shares int     `json:"shares"`
	PnL    float64 `json:"pnl"`
	HasPnL bool    `json:"has_pnl"`
}

// Result 回测结果（日聚合）。
type Result struct {
	Dates         []string
	NAV           []float64
	BenchNAV      []float64
	PositionValue []float64
	Close         []float64
	Trades        []Trade
	T1Blocked     int
}

func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// prevLiquidity 返回第 i 根之前一根的成交量与成交额（开盘时已经知道），
// 用于量限与冲击成本，避免用当天全天成交量做前视。
func prevLiquidity(bars []Bar, i int, fallbackPrice float64) (vol, turnover float64) {
	if i <= 0 {
		return 0, 0
	}
	pb := bars[i-1]
	vol = pb.Volume
	turnover = pb.Amount
	if !(turnover > 0) && vol > 0 {
		px := pb.Close
		if !(px > 0) {
			px = fallbackPrice
		}
		turnover = vol * px
	}
	return vol, turnover
}

// RunBars 目标仓位回测：weights[i] 在第 i 根收盘确定、第 i+1 根开盘执行。
// bars 可以是日线（每根一个交易日）或分钟线（按日聚合成日净值）。
func RunBars(bars []Bar, weights []float64, opt Options) *Result {
	n := len(bars)
	if n == 0 {
		return &Result{}
	}
	cash := opt.Cash
	shares := 0
	boughtToday := 0
	avgCost := 0.0
	curDate := ""
	prevDayClose := 0.0
	hasPrevDay := false
	prevBarClose := 0.0
	hasPrevBar := false
	lot := opt.Lot
	if lot <= 0 {
		lot = 100
	}
	trades := make([]Trade, 0)
	t1blocked := 0
	var dayDates []string
	var dayNAV, dayPos, dayClose []float64

	for i := 0; i < n; i++ {
		b := bars[i]
		d := dayOf(b.Date)
		if d != curDate {
			curDate = d
			boughtToday = 0
			if hasPrevBar {
				prevDayClose = prevBarClose
				hasPrevDay = true
			} else {
				hasPrevDay = false
			}
		}
		w := 0.0
		if i > 0 && i-1 < len(weights) {
			w = weights[i-1]
		}
		op := b.Open
		if op > 0 && b.Close > 0 {
			equity := cash + float64(shares)*op
			diff := w*equity - float64(shares)*op
			prevVol, turnover := prevLiquidity(bars, i, op)
			if diff >= op*float64(lot) && cash > 0 {
				limitUp := false
				if opt.LimitPct > 0 && hasPrevDay && prevDayClose > 0 && op >= prevDayClose*(1+opt.LimitPct)-1e-9 {
					limitUp = true
				}
				if !limitUp {
					budget := math.Min(diff, cash)
					imp := 0.0
					if opt.ImpactCoeff > 0 && turnover > 0 && budget > 0 {
						p := budget / turnover
						imp = opt.ImpactCoeff * p * p
					}
					px := op * (1 + opt.Slippage + imp)
					if opt.LimitPct > 0 && hasPrevDay && prevDayClose > 0 {
						lim := prevDayClose * (1 + opt.LimitPct)
						if px > lim {
							px = lim
						}
					}
					sh := int(math.Floor(budget/(px*float64(lot)))) * lot
					if opt.VolumeLimitPct > 0 && prevVol > 0 {
						capSh := int(math.Floor(prevVol*opt.VolumeLimitPct/float64(lot))) * lot
						if sh > capSh {
							sh = capSh
						}
					}
					for sh > 0 {
						amt := float64(sh) * op
						ip := 0.0
						if opt.ImpactCoeff > 0 && turnover > 0 {
							p := amt / turnover
							ip = opt.ImpactCoeff * p * p
						}
						px2 := op * (1 + opt.Slippage + ip)
						if opt.LimitPct > 0 && hasPrevDay && prevDayClose > 0 {
							lim := prevDayClose * (1 + opt.LimitPct)
							if px2 > lim {
								px2 = lim
							}
						}
						fee := math.Max(float64(sh)*px2*opt.Commission, opt.MinCommission)
						if float64(sh)*px2+fee <= cash+1e-9 {
							px = px2
							break
						}
						sh -= lot
					}
					if sh > 0 {
						amt := float64(sh) * px
						fee := math.Max(amt*opt.Commission, opt.MinCommission)
						if amt+fee <= cash+1e-9 {
							oldShares := shares
							cash -= amt + fee
							shares += sh
							boughtToday += sh
							avgCost = (avgCost*float64(oldShares) + amt + fee) / float64(shares)
							trades = append(trades, Trade{Date: d, Side: "buy", Price: px, Shares: sh})
						}
					}
				}
			} else if diff <= -op*float64(lot) && shares > 0 {
				limitDown := false
				if opt.LimitPct > 0 && hasPrevDay && prevDayClose > 0 && op <= prevDayClose*(1-opt.LimitPct)+1e-9 {
					limitDown = true
				}
				if !limitDown {
					want := shares
					if w > 0 {
						want = int(math.Floor((-diff)/op/float64(lot))) * lot
						if want > shares {
							want = shares
						}
						if want < 0 {
							want = 0
						}
					}
					sellable := shares
					if opt.T1 {
						sellable = shares - boughtToday
						if sellable < 0 {
							sellable = 0
						}
					}
					if sellable < want {
						t1blocked++
					}
					sh := want
					if sellable < sh {
						sh = sellable
					}
					sh = (sh / lot) * lot
					if opt.VolumeLimitPct > 0 && prevVol > 0 {
						capSh := int(math.Floor(prevVol*opt.VolumeLimitPct/float64(lot))) * lot
						if sh > capSh {
							sh = capSh
						}
					}
					if sh > 0 {
						amt := float64(sh) * op
						ip := 0.0
						if opt.ImpactCoeff > 0 && turnover > 0 {
							p := amt / turnover
							ip = opt.ImpactCoeff * p * p
						}
						px := op * (1 - opt.Slippage - ip)
						if px < 1e-6 {
							px = 1e-6
						}
						if opt.LimitPct > 0 && hasPrevDay && prevDayClose > 0 {
							lim := prevDayClose * (1 - opt.LimitPct)
							if px < lim {
								px = lim
							}
						}
						amt = float64(sh) * px
						fee := math.Max(amt*opt.Commission, opt.MinCommission)
						pnl := amt - fee - avgCost*float64(sh)
						cash += amt - fee
						shares -= sh
						if shares == 0 {
							avgCost = 0
						}
						trades = append(trades, Trade{Date: d, Side: "sell", Price: px, Shares: sh, PnL: pnl, HasPnL: true})
					}
				}
			}
		}
		isLast := i == n-1 || dayOf(bars[i+1].Date) != d
		if isLast {
			dayDates = append(dayDates, d)
			dayNAV = append(dayNAV, cash+float64(shares)*b.Close)
			dayPos = append(dayPos, float64(shares)*b.Close)
			dayClose = append(dayClose, b.Close)
		}
		prevBarClose = b.Close
		hasPrevBar = true
	}
	bench := make([]float64, len(dayClose))
	if len(dayClose) > 0 && dayClose[0] > 0 {
		c0 := dayClose[0]
		for i, c := range dayClose {
			bench[i] = opt.Cash * c / c0
		}
	}
	return &Result{
		Dates: dayDates, NAV: dayNAV, BenchNAV: bench, PositionValue: dayPos, Close: dayClose,
		Trades: trades, T1Blocked: t1blocked,
	}
}

// Metrics 绩效指标（日频口径，rf=3%，年化 244 日）。
type Metrics struct {
	Start       string  `json:"start"`
	End         string  `json:"end"`
	Days        int     `json:"days"`
	Total       float64 `json:"total"`
	CAGR        float64 `json:"cagr"`
	MDD         float64 `json:"mdd"`
	Sharpe      float64 `json:"sharpe"`
	BenchTotal  float64 `json:"bench_total"`
	BenchCAGR   float64 `json:"bench_cagr"`
	BenchMDD    float64 `json:"bench_mdd"`
	BenchSharpe float64 `json:"bench_sharpe"`
	Excess      float64 `json:"excess"`
	Alpha       float64 `json:"alpha"`
	Beta        float64 `json:"beta"`
	Trades      int     `json:"trades"`
	Sells       int     `json:"sells"`
	T1Blocked   int     `json:"t1_blocked"`
}

func totalRet(rets []float64) float64 {
	nav := 1.0
	for _, r := range rets {
		nav *= 1 + r
	}
	return nav - 1
}

func maxDDOf(rets []float64) float64 {
	nav, peak, mdd := 1.0, 1.0, 0.0
	for _, r := range rets {
		nav *= 1 + r
		if nav > peak {
			peak = nav
		}
		if d := nav/peak - 1; d < mdd {
			mdd = d
		}
	}
	return mdd
}

func meanOf(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	s := 0.0
	for _, v := range x {
		s += v
	}
	return s / float64(len(x))
}

func sampleStd(x []float64) float64 {
	n := len(x)
	if n < 2 {
		return 0
	}
	m := meanOf(x)
	s := 0.0
	for _, v := range x {
		d := v - m
		s += d * d
	}
	return math.Sqrt(s / float64(n-1))
}

func sharpeOf(rets []float64) float64 {
	sd := sampleStd(rets)
	if sd == 0 {
		return 0
	}
	return (meanOf(rets)*244 - 0.03) / (sd * math.Sqrt(244))
}

func dailyRets(nav []float64) []float64 {
	if len(nav) < 2 {
		return nil
	}
	out := make([]float64, 0, len(nav)-1)
	for i := 1; i < len(nav); i++ {
		if nav[i-1] > 0 {
			out = append(out, nav[i]/nav[i-1]-1)
		} else {
			out = append(out, 0)
		}
	}
	return out
}

func cagrOf(total float64, nRets int) float64 {
	if nRets <= 0 {
		return 0
	}
	years := float64(nRets) / 244.0
	if 1+total <= 0 || years <= 0 {
		return 0
	}
	return math.Pow(1+total, 1/years) - 1
}

// ComputeMetrics 从回测结果计算绩效。
func ComputeMetrics(res *Result, cash float64) Metrics {
	m := Metrics{}
	if res == nil || len(res.NAV) < 2 {
		return m
	}
	m.Start = res.Dates[0]
	m.End = res.Dates[len(res.Dates)-1]
	m.Days = len(res.Dates)
	rs := dailyRets(res.NAV)
	rb := dailyRets(res.BenchNAV)
	m.Total = totalRet(rs)
	m.CAGR = cagrOf(m.Total, len(rs))
	m.MDD = maxDDOf(rs)
	m.Sharpe = sharpeOf(rs)
	m.BenchTotal = totalRet(rb)
	m.BenchCAGR = cagrOf(m.BenchTotal, len(rb))
	m.BenchMDD = maxDDOf(rb)
	m.BenchSharpe = sharpeOf(rb)
	m.Excess = m.Total - m.BenchTotal
	// Alpha / Beta vs 持有
	n := len(rs)
	if len(rb) < n {
		n = len(rb)
	}
	if n >= 2 {
		ms, mb := meanOf(rs[:n]), meanOf(rb[:n])
		cov, varb := 0.0, 0.0
		for i := 0; i < n; i++ {
			ds, db := rs[i]-ms, rb[i]-mb
			cov += ds * db
			varb += db * db
		}
		if varb > 0 {
			m.Beta = cov / varb
			m.Alpha = (ms - m.Beta*mb) * 244
		}
	}
	m.Trades = len(res.Trades)
	for _, t := range res.Trades {
		if t.Side == "sell" {
			m.Sells++
		}
	}
	m.T1Blocked = res.T1Blocked
	m.Total, m.CAGR, m.MDD, m.Sharpe = finite(m.Total), finite(m.CAGR), finite(m.MDD), finite(m.Sharpe)
	m.BenchTotal, m.BenchCAGR, m.BenchMDD, m.BenchSharpe = finite(m.BenchTotal), finite(m.BenchCAGR), finite(m.BenchMDD), finite(m.BenchSharpe)
	m.Excess, m.Alpha, m.Beta = finite(m.Excess), finite(m.Alpha), finite(m.Beta)
	return m
}

// PeriodReturn 从 from（YYYY-MM-DD）起算的区间收益（基期为前一日净值）。
func PeriodReturn(res *Result, from string) float64 {
	if res == nil {
		return 0
	}
	for i, d := range res.Dates {
		if d >= from {
			base := res.NAV[0]
			if i > 0 {
				base = res.NAV[i-1]
			}
			if base <= 0 {
				return 0
			}
			return finite(res.NAV[len(res.NAV)-1]/base - 1)
		}
	}
	return 0
}

// YearRow 分年度收益。
type YearRow struct {
	Year     int     `json:"year"`
	Strategy float64 `json:"strategy"`
	Bench    float64 `json:"bench"`
	Excess   float64 `json:"excess"`
}

// YearlyReturns 按自然年汇总策略与持有收益。
func YearlyReturns(res *Result) []YearRow {
	if res == nil || len(res.Dates) == 0 {
		return nil
	}
	bases := map[int][2]float64{}
	ends := map[int][2]float64{}
	var years []int
	for i, d := range res.Dates {
		y := 0
		if len(d) >= 4 {
			for _, ch := range d[:4] {
				if ch < '0' || ch > '9' {
					y = -1
					break
				}
				y = y*10 + int(ch-'0')
			}
		}
		if y <= 0 {
			continue
		}
		if _, ok := bases[y]; !ok {
			years = append(years, y)
			if i > 0 {
				bases[y] = [2]float64{res.NAV[i-1], res.BenchNAV[i-1]}
			} else {
				bases[y] = [2]float64{res.NAV[i], res.BenchNAV[i]}
			}
		}
		ends[y] = [2]float64{res.NAV[i], res.BenchNAV[i]}
	}
	sortInts(years)
	out := make([]YearRow, 0, len(years))
	for _, y := range years {
		base := bases[y]
		end := ends[y]
		if base[0] <= 0 || base[1] <= 0 {
			continue
		}
		sr := end[0]/base[0] - 1
		br := end[1]/base[1] - 1
		out = append(out, YearRow{Year: y, Strategy: finite(sr), Bench: finite(br), Excess: finite(sr - br)})
	}
	return out
}

// MonthRow 自然月收益（策略 vs 基准）。
type MonthRow struct {
	Month    string  `json:"month"` // YYYY-MM
	Strategy float64 `json:"strategy"`
	Bench    float64 `json:"bench"`
	Excess   float64 `json:"excess"`
}

// MonthlyReturns 按自然月汇总策略与基准收益（第一个月用前一日净值作基数，与 YearlyReturns 同口径）。
func MonthlyReturns(res *Result) []MonthRow {
	if res == nil || len(res.Dates) == 0 {
		return nil
	}
	bases := map[string][2]float64{}
	ends := map[string][2]float64{}
	var months []string
	for i, d := range res.Dates {
		if len(d) < 7 {
			continue
		}
		m := d[:7]
		if _, ok := bases[m]; !ok {
			months = append(months, m)
			if i > 0 {
				bases[m] = [2]float64{res.NAV[i-1], res.BenchNAV[i-1]}
			} else {
				bases[m] = [2]float64{res.NAV[i], res.BenchNAV[i]}
			}
		}
		ends[m] = [2]float64{res.NAV[i], res.BenchNAV[i]}
	}
	sort.Strings(months)
	out := make([]MonthRow, 0, len(months))
	for _, m := range months {
		base := bases[m]
		end := ends[m]
		if base[0] <= 0 || base[1] <= 0 {
			continue
		}
		sr := end[0]/base[0] - 1
		br := end[1]/base[1] - 1
		out = append(out, MonthRow{Month: m, Strategy: finite(sr), Bench: finite(br), Excess: finite(sr - br)})
	}
	return out
}

// MonthStats 月度统计：跑赢基准月数 / 总月数 / 正收益月数。
func MonthStats(rows []MonthRow) (wins, total, positive int) {
	for _, r := range rows {
		total++
		if r.Strategy > r.Bench {
			wins++
		}
		if r.Strategy > 0 {
			positive++
		}
	}
	return
}

func sortInts(xs []int) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}

// Curve 图表曲线（归一化到起点=1）。
type Curve struct {
	Dates    []string  `json:"dates"`
	Price    []float64 `json:"price"`
	Strategy []float64 `json:"strategy"`
	Bench    []float64 `json:"bench"`
}

// BuildCurve 生成下采样后的净值/价格曲线（最多约 330 点）。
func BuildCurve(res *Result, bars []Bar, cash float64) Curve {
	if res == nil || len(res.NAV) == 0 || len(bars) == 0 {
		return Curve{}
	}
	n := len(res.NAV)
	if len(bars) < n {
		n = len(bars)
	}
	step := 1
	if n > 330 {
		step = n/320 + 1
	}
	c0 := bars[0].Close
	if c0 <= 0 {
		c0 = 1
	}
	out := Curve{}
	add := func(i int) {
		out.Dates = append(out.Dates, res.Dates[i])
		out.Price = append(out.Price, finite(bars[i].Close/c0))
		out.Strategy = append(out.Strategy, finite(res.NAV[i]/cash))
		out.Bench = append(out.Bench, finite(res.BenchNAV[i]/cash))
	}
	for i := 0; i < n; i += step {
		add(i)
	}
	if (n-1)%step != 0 {
		add(n - 1)
	}
	return out
}
