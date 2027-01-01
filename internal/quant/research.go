package quant

import (
	"fmt"
	"math"
	"strconv"
)

// TradeView 最近成交（展示用）。
type TradeView struct {
	Date   string  `json:"date"`
	Side   string  `json:"side"`
	Price  float64 `json:"price"`
	Shares int     `json:"shares"`
	PnL    float64 `json:"pnl"`
	HasPnL bool    `json:"has_pnl"`
}

// NeighborRow 参数稳健性一行。
type NeighborRow struct {
	Params  string  `json:"params"`
	Current bool    `json:"current"`
	Total   float64 `json:"total"`
	CAGR    float64 `json:"cagr"`
	MDD     float64 `json:"mdd"`
	Sharpe  float64 `json:"sharpe"`
	OOS     float64 `json:"oos"`
}

// MinuteRow 分钟执行校验一行。
type MinuteRow struct {
	Scale           int     `json:"scale"`
	Start           string  `json:"start"`
	End             string  `json:"end"`
	Days            int     `json:"days"`
	DailyTotal      float64 `json:"daily_total"`
	MinuteTotal     float64 `json:"minute_total"`
	DailyMDD        float64 `json:"daily_mdd"`
	MinuteMDD       float64 `json:"minute_mdd"`
	DailySharpe     float64 `json:"daily_sharpe"`
	MinuteSharpe    float64 `json:"minute_sharpe"`
	DailyTrades     int     `json:"daily_trades"`
	MinuteTrades    int     `json:"minute_trades"`
	MinuteT1Blocked int     `json:"minute_t1_blocked"`
}

// AssetResult 一只 ETF 的完整研究结果。
type AssetResult struct {
	Code          string        `json:"code"`
	Name          string        `json:"name"`
	Kind          string        `json:"kind"`
	Index         string        `json:"index"`
	Date          string        `json:"date"`
	Close         float64       `json:"close"`
	ChangePct     float64       `json:"change_pct"`
	Target        float64       `json:"target"`
	TargetText    string        `json:"target_text"`
	Better        string        `json:"better"`
	Strategy      string        `json:"strategy"`
	StrategyName  string        `json:"strategy_name"`
	StrategyShort string        `json:"strategy_short"`
	Params        string        `json:"params"`
	Metrics       Metrics       `json:"metrics"`
	Yearly        []YearRow     `json:"yearly"`
	Monthly       []MonthRow    `json:"monthly"`
	MonthWins     int           `json:"month_wins"`
	MonthTotal    int           `json:"month_total"`
	MonthPositive int           `json:"month_positive"`
	Neighbors     []NeighborRow `json:"neighbors"`
	Minute        []MinuteRow   `json:"minute"`
	Curve         Curve         `json:"curve"`
	Trades        []TradeView   `json:"trades"`
	Error         string        `json:"error,omitempty"`
}

// PaperStart 网页自动记录纸面表现的起点（2027 年上半年观察期）。
const PaperStart = "2027-01-01"

// PaperTrack 2027 起从固定起点自动记录的纸面表现（策略与参数保持不变，不重新选型）。
type PaperTrack struct {
	Start         string     `json:"start"`
	Status        string     `json:"status"` // pending / active
	StartDate     string     `json:"start_date,omitempty"`
	EndDate       string     `json:"end_date,omitempty"`
	Days          int        `json:"days,omitempty"`
	Metrics       Metrics    `json:"metrics,omitempty"`
	Monthly       []MonthRow `json:"monthly,omitempty"`
	MonthWins     int        `json:"month_wins,omitempty"`
	MonthTotal    int        `json:"month_total,omitempty"`
	MonthPositive int        `json:"month_positive,omitempty"`
	Curve         Curve      `json:"curve,omitempty"`
	Message       string     `json:"message,omitempty"`
}

// Snapshot 一次完整研究快照（可 JSON 缓存到设备存储）。
type Snapshot struct {
	FetchedAt    string          `json:"fetched_at"`
	Assets       []AssetResult   `json:"assets"`
	Portfolio    PortfolioResult `json:"portfolio"`
	Paper        PaperTrack      `json:"paper"`
	Quotes       []PriceQuote    `json:"quotes,omitempty"`
	SourceChecks []SourceCheck   `json:"source_checks,omitempty"`
}

// BuildSnapshot 从原始行情构建研究池全部 ETF 的研究快照。
func BuildSnapshot(raw RawData) Snapshot {
	snap := Snapshot{FetchedAt: raw.FetchedAt}
	for _, a := range Assets {
		snap.Assets = append(snap.Assets, buildAsset(raw, a))
	}
	snap.Portfolio = BuildPortfolioResult(raw)
	snap.Paper = buildPaperTrack(raw)
	return snap
}

func strategyOf(a Asset, bars []Bar, closes []float64) (params, name, short string, w []float64, err error) {
	if len(a.EnsembleSpecs) > 0 {
		sum := make([]float64, len(bars))
		cnt := 0
		firstParams, firstName, firstShort := "", "", ""
		for _, sp := range a.EnsembleSpecs {
			v := a
			v.Strategy = sp.Strategy
			v.Tread, v.MACD, v.Vol, v.MA, v.DualMA, v.Tech = sp.Tread, sp.MACD, sp.Vol, sp.MA, sp.DualMA, sp.Tech
			v.EnsembleSpecs = nil
			v.Ensemble = false
			pp, nn, ss, vw, verr := strategyOfSingle(v, bars, closes)
			if verr != nil || len(vw) != len(sum) {
				continue
			}
			if cnt == 0 {
				firstParams, firstName, firstShort = pp, nn, ss
			}
			for i := range sum {
				sum[i] += vw[i]
			}
			cnt++
		}
		if cnt > 0 {
			for i := range sum {
				sum[i] /= float64(cnt)
			}
			return fmt.Sprintf("%d参数集成(top%d)", cnt, cnt), firstName, firstShort, sum, nil
		}
		_ = firstParams
	}
	params, name, short, w, err = strategyOfSingle(a, bars, closes)
	if err != nil || !a.Ensemble || a.Strategy == "hold" || a.Strategy == "macd0" || a.Strategy == "" {
		return
	}
	variants := strategyVariants(a)
	if len(variants) <= 1 || len(w) == 0 {
		return
	}
	sum := append([]float64(nil), w...)
	cnt := 1
	for _, v := range variants[1:] {
		_, _, _, vw, verr := strategyOfSingle(v, bars, closes)
		if verr != nil || len(vw) != len(sum) {
			continue
		}
		for i := range sum {
			sum[i] += vw[i]
		}
		cnt++
	}
	if cnt > 1 {
		for i := range sum {
			sum[i] /= float64(cnt)
		}
		params += fmt.Sprintf(" · %d参数等权集成", cnt)
		w = sum
	}
	return
}

// strategyVariants 返回当前策略参数及其邻域参数（用于参数等权集成）。
func strategyVariants(a Asset) []Asset {
	out := []Asset{a}
	switch a.Strategy {
	case "tread":
		base := a.effectiveTread()
		for _, p := range []TREADParams{
			{EntryN: max(2, base.EntryN-5), TrailPct: base.TrailPct, MaN: base.MaN},
			{EntryN: base.EntryN + 5, TrailPct: base.TrailPct, MaN: base.MaN},
			{EntryN: base.EntryN, TrailPct: math.Max(0.01, base.TrailPct-0.01), MaN: base.MaN},
			{EntryN: base.EntryN, TrailPct: math.Min(0.60, base.TrailPct+0.02), MaN: base.MaN},
		} {
			if p != base && p.Validate() == nil {
				pp := p
				out = append(out, Asset{Strategy: "tread", Tread: &pp})
			}
		}
	case "macd0vol":
		base, vf := a.effectiveMACD(), a.effectiveVol()
		fastAlt := base.Fast + 1
		if fastAlt >= base.Slow {
			fastAlt = max(1, base.Fast-1)
		}
		type combo struct {
			p  Params
			vf VolFilter
		}
		for _, c := range []combo{
			{Params{Fast: fastAlt, Slow: base.Slow, Signal: base.Signal}, vf},
			{Params{Fast: base.Fast, Slow: base.Slow + 5, Signal: base.Signal}, vf},
			{base, VolFilter{N: vf.N, MaxVol: math.Max(0.05, vf.MaxVol-0.05)}},
			{base, VolFilter{N: vf.N, MaxVol: vf.MaxVol + 0.05}},
		} {
			if c.p == base && c.vf == vf {
				continue
			}
			pp, vv := c.p, c.vf
			out = append(out, Asset{Strategy: "macd0vol", MACD: &pp, Vol: &vv})
		}
	case "ma":
		base := a.effectiveMA()
		for _, p := range []MAParams{
			{N: max(2, base.N/2), Hyst: base.Hyst},
			{N: base.N * 2, Hyst: base.Hyst},
			{N: base.N, Hyst: math.Min(0.2, base.Hyst+0.01)},
			{N: base.N, Hyst: math.Max(0, base.Hyst-0.01)},
		} {
			if p != base && p.Validate() == nil {
				pp := p
				out = append(out, Asset{Strategy: "ma", MA: &pp})
			}
		}
	case "dualma":
		base := a.effectiveDualMA()
		for _, p := range []DualMAParams{
			{Fast: base.Fast + 2, Slow: base.Slow},
			{Fast: max(1, base.Fast/2), Slow: base.Slow},
			{Fast: base.Fast, Slow: base.Slow + 20},
			{Fast: base.Fast, Slow: max(base.Fast+1, base.Slow-10)},
		} {
			if p != base && p.Validate() == nil {
				pp := p
				out = append(out, Asset{Strategy: "dualma", DualMA: &pp})
			}
		}
	case "tech":
		base := a.effectiveTech()
		for _, p := range TechNeighbors(base) {
			if p != base {
				pp := p
				out = append(out, Asset{Strategy: "tech", Tech: &pp})
			}
		}
	}
	return out
}

func strategyOfSingle(a Asset, bars []Bar, closes []float64) (params, name, short string, w []float64, err error) {
	switch a.Strategy {
	case "tread":
		p := a.effectiveTread()
		w, err = TREADWeights(bars, p)
		ma := "无MA"
		if p.MaN > 0 {
			ma = fmt.Sprintf("MA%d", p.MaN)
		}
		return fmt.Sprintf("%d日/%.1f%%/%s", p.EntryN, p.TrailPct*100, ma),
			"TREAD 突破+移动止损", "TREAD 择时", w, err
	case "macd0vol":
		p := a.effectiveMACD()
		vf := a.effectiveVol()
		w, err = MACD0VolWeights(closes, p, vf)
		return fmt.Sprintf("%d/%d/%d·%d日波动<%.0f%%", p.Fast, p.Slow, p.Signal, vf.N, vf.MaxVol*100),
			"MACD0 + 波动率闸门", "MACD0+波动率", w, err
	case "hold":
		// 长期持有：该标的的择时在 2020 起全样本里都跑输持有，
		// 不做择时，只作为长期持有腿（组合层按信号参与选强）。
		w = make([]float64, len(bars))
		for i := range w {
			w[i] = 1
		}
		return "不做择时", "长期持有（择时无效）", "长期持有", w, nil
	case "ma":
		p := a.effectiveMA()
		w, err = MATrendWeights(bars, p)
		label := fmt.Sprintf("SMA%d", p.N)
		if p.Hyst > 0 {
			label = fmt.Sprintf("SMA%d±%.1f%%", p.N, p.Hyst*100)
		}
		return label, "均线趋势（SMA）", "均线趋势", w, err
	case "dualma":
		p := a.effectiveDualMA()
		w, err = DualMAWeights(closes, p)
		return fmt.Sprintf("EMA%d/EMA%d", p.Fast, p.Slow),
			"双均线趋势（EMA）", "双均线", w, err
	case "tech":
		p := a.effectiveTech()
		w, err = TechWeights(bars, closes, p)
		name, short, params := TechLabel(p)
		return params, name, short, w, err
	case "", "macd0":
		p := a.effectiveMACD()
		w, err = MACD0Weights(closes, p)
		return fmt.Sprintf("%d/%d/%d", p.Fast, p.Slow, p.Signal),
			"MACD0 零轴趋势", "MACD0 择时", w, err
	default:
		return "", "", "", nil, fmt.Errorf("未知策略 %q", a.Strategy)
	}
}

func buildAsset(raw RawData, a Asset) AssetResult {
	out := AssetResult{Code: a.Code, Name: a.Name, Kind: a.Kind, Index: a.Index}
	dailyRaw := raw.Daily[a.Code]
	if len(dailyRaw) < 120 {
		out.Error = fmt.Sprintf("日线只有 %d 根，数据不足", len(dailyRaw))
		return out
	}
	bars := AdjustDaily(dailyRaw, AssetActions(a, raw))
	closes := make([]float64, len(bars))
	for i, b := range bars {
		closes[i] = b.Close
	}
	params, stratName, stratShort, weights, err := strategyOf(a, bars, closes)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	fullBars := bars
	si := indexFromDate(fullBars, ResearchStart)
	if si > len(fullBars)-2 {
		si = 0
	}
	bars = fullBars[si:]
	weights = weights[si:]
	opt := a.Options()
	res := RunBars(bars, weights, opt)
	metrics := ComputeMetrics(res, opt.Cash)
	n := len(bars)
	last := bars[n-1]
	prev := bars[n-2].Close
	target := weights[n-1]
	targetText := "空仓"
	if target >= 0.5 {
		targetText = "持有"
	}
	better := "strategy"
	if metrics.BenchTotal > metrics.Total {
		better = "hold"
	}
	out.Date = last.Date
	out.Close = finite(last.Close)
	if prev > 0 {
		out.ChangePct = finite(last.Close/prev - 1)
	}
	out.Target = target
	out.TargetText = targetText
	out.Better = better
	out.Strategy = a.Strategy
	out.StrategyName = stratName
	out.StrategyShort = stratShort
	out.Params = params
	out.Metrics = metrics
	out.Yearly = YearlyReturns(res)
	out.Monthly = MonthlyReturns(res)
	out.MonthWins, out.MonthTotal, out.MonthPositive = MonthStats(out.Monthly)
	out.Curve = BuildCurve(res, bars, opt.Cash)
	out.Minute = buildMinuteRows(raw, a, bars, weights, opt)
	out.Neighbors = buildNeighbors(a, fullBars, closes, opt, si)
	trs := res.Trades
	if len(trs) > 12 {
		trs = trs[len(trs)-12:]
	}
	out.Trades = make([]TradeView, 0, len(trs))
	for _, t := range trs {
		out.Trades = append(out.Trades, TradeView{
			Date: t.Date, Side: t.Side, Price: finite(t.Price), Shares: t.Shares,
			PnL: finite(t.PnL), HasPnL: t.HasPnL,
		})
	}
	return out
}

// buildNeighbors 用该标的当前选定的策略参数生成邻域稳健性表（不是默认参数）。
func buildNeighbors(a Asset, bars []Bar, closes []float64, opt Options, si int) []NeighborRow {
	if a.Strategy == "hold" {
		return nil
	}
	out := make([]NeighborRow, 0, 5)
	add := func(label string, current bool, w []float64, err error) {
		if err != nil {
			return
		}
		r := RunBars(bars[si:], w[si:], opt)
		m := ComputeMetrics(r, opt.Cash)
		out = append(out, NeighborRow{
			Params: label, Current: current, Total: m.Total, CAGR: m.CAGR, MDD: m.MDD,
			Sharpe: m.Sharpe, OOS: PeriodReturn(r, "2024-01-01"),
		})
	}
	switch a.Strategy {
	case "tread":
		base := a.effectiveTread()
		label := func(p TREADParams) string {
			ma := fmt.Sprintf("MA%d", p.MaN)
			if p.MaN == 0 {
				ma = "无MA"
			}
			return fmt.Sprintf("%d/%.1f%%/%s", p.EntryN, p.TrailPct*100, ma)
		}
		seen := map[TREADParams]bool{}
		list := []TREADParams{
			base,
			{EntryN: max(2, base.EntryN-5), TrailPct: base.TrailPct, MaN: base.MaN},
			{EntryN: base.EntryN + 5, TrailPct: base.TrailPct, MaN: base.MaN},
			{EntryN: base.EntryN, TrailPct: math.Max(0.01, base.TrailPct-0.01), MaN: base.MaN},
			{EntryN: base.EntryN, TrailPct: math.Min(0.60, base.TrailPct+0.02), MaN: base.MaN},
		}
		for _, p := range list {
			if seen[p] || p.Validate() != nil {
				continue
			}
			seen[p] = true
			w, err := TREADWeights(bars, p)
			add(label(p), p == base, w, err)
		}
	case "macd0vol":
		base := a.effectiveMACD()
		vf := a.effectiveVol()
		type combo struct {
			p  Params
			vf VolFilter
		}
		seen := map[combo]bool{}
		fastAlt := base.Fast + 1
		if fastAlt >= base.Slow {
			fastAlt = max(1, base.Fast-1)
		}
		list := []combo{
			{base, vf},
			{Params{Fast: fastAlt, Slow: base.Slow, Signal: base.Signal}, vf},
			{Params{Fast: base.Fast, Slow: base.Slow + 5, Signal: base.Signal}, vf},
			{base, VolFilter{N: vf.N, MaxVol: math.Max(0.05, vf.MaxVol-0.05)}},
			{base, VolFilter{N: vf.N, MaxVol: vf.MaxVol + 0.05}},
		}
		for _, c := range list {
			if seen[c] {
				continue
			}
			seen[c] = true
			w, err := MACD0VolWeights(closes, c.p, c.vf)
			add(fmt.Sprintf("%d/%d/%d v%d<%.0f%%", c.p.Fast, c.p.Slow, c.p.Signal, c.vf.N, c.vf.MaxVol*100),
				c.p == base && c.vf == vf, w, err)
		}
	case "ma":
		base := a.effectiveMA()
		seen := map[MAParams]bool{}
		list := []MAParams{
			base,
			{N: max(2, base.N/2), Hyst: base.Hyst},
			{N: base.N * 2, Hyst: base.Hyst},
			{N: base.N, Hyst: math.Min(0.2, base.Hyst+0.01)},
			{N: base.N, Hyst: math.Max(0, base.Hyst-0.01)},
		}
		for _, p := range list {
			if seen[p] || p.Validate() != nil {
				continue
			}
			seen[p] = true
			w, err := MATrendWeights(bars, p)
			add(fmt.Sprintf("SMA%d±%.1f%%", p.N, p.Hyst*100), p == base, w, err)
		}
	case "dualma":
		base := a.effectiveDualMA()
		seen := map[DualMAParams]bool{}
		list := []DualMAParams{
			base,
			{Fast: base.Fast + 2, Slow: base.Slow},
			{Fast: max(1, base.Fast/2), Slow: base.Slow},
			{Fast: base.Fast, Slow: base.Slow + 20},
			{Fast: base.Fast, Slow: max(base.Fast+1, base.Slow-10)},
		}
		for _, p := range list {
			if seen[p] || p.Validate() != nil {
				continue
			}
			seen[p] = true
			w, err := DualMAWeights(closes, p)
			add(fmt.Sprintf("EMA%d/EMA%d", p.Fast, p.Slow), p == base, w, err)
		}
	case "tech":
		base := a.effectiveTech()
		seen := map[TechParams]bool{}
		for _, p := range TechNeighbors(base) {
			if seen[p] {
				continue
			}
			seen[p] = true
			w, err := TechWeights(bars, closes, p)
			_, _, label := TechLabel(p)
			add(label, p == base, w, err)
		}
	default:
		// macd0（不带波动率闸门）
		base := a.effectiveMACD()
		seen := map[Params]bool{}
		list := []Params{
			base,
			{Fast: max(1, base.Fast-1), Slow: base.Slow, Signal: base.Signal},
			{Fast: base.Fast + 1, Slow: base.Slow, Signal: base.Signal},
			{Fast: base.Fast, Slow: base.Slow + 5, Signal: base.Signal},
			{Fast: base.Fast, Slow: base.Slow, Signal: base.Signal + 2},
		}
		for _, p := range list {
			if seen[p] || p.Validate() != nil {
				continue
			}
			seen[p] = true
			w, err := MACD0Weights(closes, p)
			add(fmt.Sprintf("%d/%d/%d", p.Fast, p.Slow, p.Signal), p == base, w, err)
		}
	}
	return out
}

func buildMinuteRows(raw RawData, a Asset, bars []Bar, weights []float64, opt Options) []MinuteRow {
	idx := make(map[string]int, len(bars))
	for i, b := range bars {
		idx[b.Date] = i
	}
	var out []MinuteRow
	for _, scale := range a.MinuteScales {
		mb := raw.Minute[a.Code][strconv.Itoa(scale)]
		mb = CompleteDays(mb, scale)
		if len(mb) == 0 {
			continue
		}
		wm := make([]float64, len(mb))
		start := 0
		ok := true
		for start < len(mb) {
			d := dayOf(mb[start].Date)
			end := start + 1
			for end < len(mb) && dayOf(mb[end].Date) == d {
				end++
			}
			di, found := idx[d]
			if !found {
				ok = false
				break
			}
			prev := 0.0
			if di > 0 {
				prev = weights[di-1]
			}
			nxt := weights[di]
			for i := start; i < end; i++ {
				if i == end-1 {
					wm[i] = nxt
				} else {
					wm[i] = prev
				}
			}
			start = end
		}
		if !ok {
			continue
		}
		mres := RunBars(mb, wm, opt)
		first := dayOf(mb[0].Date)
		last := dayOf(mb[len(mb)-1].Date)
		di0, di1 := -1, -1
		for i, b := range bars {
			if b.Date == first {
				di0 = i
			}
			if b.Date == last {
				di1 = i
			}
		}
		if di0 < 0 || di1 < di0 {
			continue
		}
		dres := RunBars(bars[di0:di1+1], weights[di0:di1+1], opt)
		dm := ComputeMetrics(dres, opt.Cash)
		mm := ComputeMetrics(mres, opt.Cash)
		out = append(out, MinuteRow{
			Scale: scale, Start: first, End: last, Days: di1 - di0 + 1,
			DailyTotal: dm.Total, MinuteTotal: mm.Total,
			DailyMDD: dm.MDD, MinuteMDD: mm.MDD,
			DailySharpe: dm.Sharpe, MinuteSharpe: mm.Sharpe,
			DailyTrades: dm.Trades, MinuteTrades: mm.Trades,
			MinuteT1Blocked: mm.T1Blocked,
		})
	}
	return out
}

// indexFromDate 返回第一个日期 >= date 的下标；没有则返回 len(bars)。
func indexFromDate(bars []Bar, date string) int {
	for i, b := range bars {
		if b.Date >= date {
			return i
		}
	}
	return len(bars)
}
