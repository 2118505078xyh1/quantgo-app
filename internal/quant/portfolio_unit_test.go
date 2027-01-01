package quant

import (
	"math"
	"testing"
	"time"
)

// flatBars 造一段可控的日线：每根 close = base * (1+step)^i。
func flatBars(n int, base, step float64, start string) []Bar {
	t0, _ := time.Parse("2006-01-02", start)
	out := make([]Bar, n)
	for i := 0; i < n; i++ {
		c := base * math.Pow(1+step, float64(i))
		out[i] = Bar{
			Date: t0.AddDate(0, 0, i).Format("2006-01-02"),
			Open: c, High: c * 1.01, Low: c * 0.99, Close: c, Volume: 1e7, Amount: 1e7 * c,
		}
	}
	return out
}

// TestRegimeAt 验证状态灯的三态判定。
func TestRegimeAt(t *testing.T) {
	cfg := RegimeConfig{MaN: 50, SlopeN: 10, SlopeMin: 0.001, Hyst: 0.02, VolN: 20, VolMax: 9,
		AttackBudget: 1, NeutralBudget: 1, DefenseBudget: 0.5}
	// 稳定上涨 → 进攻
	up := make([]float64, 200)
	for i := range up {
		up[i] = 100 * math.Pow(1.005, float64(i))
	}
	vols := make([]float64, len(up))
	for i := range vols {
		vols[i] = 0.1
	}
	if got := regimeAt(up, 199, cfg, vols); got != RegimeAttack {
		t.Errorf("稳定上涨应为进攻，得到 %v", got)
	}
	// 稳定下跌 → 防御
	down := make([]float64, 200)
	for i := range down {
		down[i] = 100 * math.Pow(0.995, float64(i))
	}
	if got := regimeAt(down, 199, cfg, vols); got != RegimeDefense {
		t.Errorf("稳定下跌应为防御，得到 %v", got)
	}
	// 横盘 → 中性
	flat := make([]float64, 200)
	for i := range flat {
		flat[i] = 100
	}
	if got := regimeAt(flat, 199, cfg, vols); got != RegimeNeutral {
		t.Errorf("横盘应为中性，得到 %v", got)
	}
	// 波动率超限 → 防御（即使在上涨趋势里）
	hiVol := make([]float64, len(vols))
	for i := range hiVol {
		hiVol[i] = 0.9
	}
	volCfg := cfg
	volCfg.VolMax = 0.5
	if got := regimeAt(up, 199, volCfg, hiVol); got != RegimeDefense {
		t.Errorf("波动率超限应为防御，得到 %v", got)
	}
	// 数据不足 → 中性
	if got := regimeAt(up, 10, cfg, vols); got != RegimeNeutral {
		t.Errorf("数据不足应为中性，得到 %v", got)
	}
}

func TestRegimeConfigValidate(t *testing.T) {
	if err := DefaultRegimeConfig().Validate(); err != nil {
		t.Fatalf("默认配置应合法：%v", err)
	}
	bad := []RegimeConfig{
		{MaN: 5, VolN: 2, AttackBudget: 1, NeutralBudget: 0.5, DefenseBudget: 0.2},
		{MaN: 200, VolN: 20, Hyst: 0.5, AttackBudget: 1, NeutralBudget: 0.5, DefenseBudget: 0.2},
		{MaN: 200, VolN: 20, AttackBudget: 0.5, NeutralBudget: 0.8, DefenseBudget: 0.2},
		{MaN: 200, VolN: 20, AttackBudget: 0, NeutralBudget: 0.5, DefenseBudget: 0.2},
	}
	for i, c := range bad {
		if err := c.Validate(); err == nil {
			t.Errorf("配置 %d 应报错：%+v", i, c)
		}
	}
	c := DefaultRegimeConfig()
	if c.Budget(RegimeAttack) != c.AttackBudget || c.Budget(RegimeDefense) != c.DefenseBudget {
		t.Error("Budget 映射错误")
	}
}

func TestRegimeText(t *testing.T) {
	if RegimeAttack.Text() != "进攻" || RegimeNeutral.Text() != "中性" || RegimeDefense.Text() != "防御" {
		t.Error("状态中文名错误")
	}
}

// TestPortfolioRunBasic 两条腿的组合回测：恒定上涨的两条腿 → 组合应上涨，且基准也是上涨。
func TestPortfolioRunBasic(t *testing.T) {
	b1 := flatBars(300, 1.0, 0.002, "2024-01-01")
	b2 := flatBars(300, 10.0, 0.001, "2024-01-01")
	c1 := make([]float64, len(b1))
	for i, b := range b1 {
		c1[i] = b.Close
	}
	c2 := make([]float64, len(b2))
	for i, b := range b2 {
		c2[i] = b.Close
	}
	sig1 := make([]float64, len(b1))
	sig2 := make([]float64, len(b2))
	for i := range sig1 {
		sig1[i] = 1
		sig2[i] = 1
	}
	opt := DefaultOptions(false)
	opt.Cash = 1_000_000
	cfg := PortfolioConfig{
		Legs: []PortfolioLeg{
			{Code: "AAA", Name: "A", Bars: b1, Closes: c1, Signal: sig1, Opt: opt},
			{Code: "BBB", Name: "B", Bars: b2, Closes: c2, Signal: sig2, Opt: opt},
		},
		Regime:         DefaultRegimeConfig(),
		UseRegime:      false,
		VolTarget:      0,
		WeightMode:     "equal",
		RenormHoldings: true,
		Cash:           1_000_000,
		Start:          "2024-01-01",
	}
	res, err := RunPortfolio(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Days != 300 {
		t.Errorf("days=%d, want 300", res.Days)
	}
	if res.Metrics.Total <= 0 {
		t.Errorf("上涨行情下组合应盈利，得到 %v", res.Metrics.Total)
	}
	if res.Metrics.BenchTotal <= 0 {
		t.Errorf("基准也应盈利，得到 %v", res.Metrics.BenchTotal)
	}
	if len(res.Legs) != 2 {
		t.Fatalf("legs=%d, want 2", len(res.Legs))
	}
	if res.Legs[0].Weight <= 0 || res.Legs[1].Weight <= 0 {
		t.Errorf("腿权重应都为正：%v", res.Legs)
	}
	if len(res.Yearly) == 0 {
		t.Error("应有年度统计")
	}
	if len(res.Weights) == 0 {
		t.Error("应有权重历史")
	}
	if len(res.Curve.Dates) == 0 {
		t.Error("应有净值曲线")
	}
	if len(res.StateSeries) != res.Days {
		t.Errorf("状态序列长度 %d != days %d", len(res.StateSeries), res.Days)
	}
}

// TestPortfolioT1Blocking T+1 的腿当日买入不能当日卖出。
func TestPortfolioT1Blocking(t *testing.T) {
	bars := flatBars(10, 10, 0.0, "2024-01-01")
	cl := make([]float64, len(bars))
	for i, b := range bars {
		cl[i] = b.Close
	}
	sig := []float64{0, 1, 0, 0, 0, 0, 0, 0, 0, 0}
	opt := DefaultOptions(true)
	opt.Cash = 1_000_000
	opt.Commission = 0
	opt.Slippage = 0
	opt.ImpactCoeff = 0
	opt.MinCommission = 0
	legA := PortfolioLeg{Code: "A", Name: "A", Bars: bars, Closes: cl, Signal: sig, Opt: opt}
	// 第二条腿完全空仓，制造两腿日期轴差异
	bars2 := flatBars(10, 20, 0.0, "2024-01-02")
	cl2 := make([]float64, len(bars2))
	for i, b := range bars2 {
		cl2[i] = b.Close
	}
	sig2 := make([]float64, len(bars2))
	legB := PortfolioLeg{Code: "B", Name: "B", Bars: bars2, Closes: cl2, Signal: sig2, Opt: opt}
	cfg := PortfolioConfig{
		Legs: []PortfolioLeg{legA, legB}, Regime: DefaultRegimeConfig(),
		WeightMode: "equal", Cash: 1_000_000, Start: "2024-01-01",
	}
	// 共同交易日不足 → 应报错
	if _, err := RunPortfolio(cfg); err == nil {
		t.Error("共同交易日不足应报错")
	}
}

// TestPortfolioSingleLeg 少于两条腿应报错。
func TestPortfolioSingleLeg(t *testing.T) {
	bars := flatBars(200, 10, 0.001, "2024-01-01")
	cl := make([]float64, len(bars))
	for i, b := range bars {
		cl[i] = b.Close
	}
	sig := make([]float64, len(bars))
	opt := DefaultOptions(false)
	cfg := PortfolioConfig{
		Legs:   []PortfolioLeg{{Code: "A", Name: "A", Bars: bars, Closes: cl, Signal: sig, Opt: opt}},
		Regime: DefaultRegimeConfig(), Cash: 1_000_000,
	}
	if _, err := RunPortfolio(cfg); err == nil {
		t.Error("单腿应报错")
	}
}

// TestSmaVolSeries 均线与波动率序列的基本性质。
func TestSmaVolSeries(t *testing.T) {
	v := []float64{1, 2, 3, 4, 5, 6}
	ma := smaSeries(v, 3)
	if !math.IsNaN(ma[0]) || !math.IsNaN(ma[1]) {
		t.Error("预热期应为 NaN")
	}
	if math.Abs(ma[2]-2) > 1e-12 || math.Abs(ma[5]-5) > 1e-12 {
		t.Errorf("均线值错误：%v", ma)
	}
	flat := make([]float64, 50)
	for i := range flat {
		flat[i] = 100
	}
	vs := volSeries(flat, 20)
	if !math.IsNaN(vs[19]) || math.Abs(vs[49]) > 1e-12 {
		t.Errorf("常量序列波动率应为 0：%v", vs[49])
	}
}

// TestPortfolioMaxHoldings 最多同时持有 MaxHoldings 条腿（按动量选强）；无信号则空仓。
func TestPortfolioMaxHoldings(t *testing.T) {
	mk := func(code string, step float64) PortfolioLeg {
		b := flatBars(300, 1.0, step, "2024-01-01")
		cl := make([]float64, len(b))
		sig := make([]float64, len(b))
		for j := range b {
			cl[j] = b[j].Close
			sig[j] = 1
		}
		opt := DefaultOptions(false)
		opt.Cash = 1_000_000
		return PortfolioLeg{Code: code, Name: code, Bars: b, Closes: cl, Signal: sig, Opt: opt}
	}
	mkLegs := func() []PortfolioLeg {
		return []PortfolioLeg{
			mk("L0", 0.003), mk("L1", 0.002), mk("L2", 0.001), mk("L3", 0.0005),
		}
	}
	cfg := PortfolioConfig{
		Legs: mkLegs(), Regime: DefaultRegimeConfig(), UseRegime: false, VolTarget: 0,
		MaxHoldings: 2, RankN: 20, RenormHoldings: true,
		Cash: 1_000_000, Start: "2024-01-01",
	}
	legs, dates, err := pfPrepare(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, _, weights, _, _, _, _, _, _ := pfSimulate(cfg, legs, dates)
	for i, w := range weights {
		cnt, sum := 0, 0.0
		for _, x := range w {
			if x > 0 {
				cnt++
				sum += x
			}
		}
		if cnt > cfg.MaxHoldings {
			t.Fatalf("第 %d 日持有 %d 条腿，超过上限 %d：%v", i, cnt, cfg.MaxHoldings, w)
		}
		if i > 20 && math.Abs(sum-1) > 1e-9 {
			t.Fatalf("第 %d 日命中腿归一后权重和=%.6f，期望 1：%v", i, sum, w)
		}
	}
	// 全部信号为 0 → 空仓（现金）
	for li := range cfg.Legs {
		cfg.Legs[li].Signal = make([]float64, len(cfg.Legs[li].Bars))
	}
	legs, dates, err = pfPrepare(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, _, weights, _, _, _, _, _, _ = pfSimulate(cfg, legs, dates)
	for i, w := range weights {
		for _, x := range w {
			if x != 0 {
				t.Fatalf("无信号时应空仓，第 %d 日权重=%v", i, w)
			}
		}
	}
}

// TestPortfolioNextWeightsUsesLatestClose 验证“当前目标权重”用最新收盘信号，而不是前一日信号。
func TestPortfolioNextWeightsUsesLatestClose(t *testing.T) {
	mk := func(code string, step float64) PortfolioLeg {
		b := flatBars(200, 1.0, step, "2024-01-01")
		cl := make([]float64, len(b))
		sig := make([]float64, len(b))
		for j := range b {
			cl[j] = b[j].Close
			sig[j] = 1
		}
		opt := DefaultOptions(false)
		opt.Cash = 1_000_000
		return PortfolioLeg{Code: code, Name: code, Bars: b, Closes: cl, Signal: sig, Opt: opt}
	}
	legsIn := []PortfolioLeg{mk("A", 0.003), mk("B", 0.002)}
	// 最后一根收盘 B 的信号翻为 0
	legsIn[1].Signal[len(legsIn[1].Signal)-1] = 0
	cfg := PortfolioConfig{
		Legs: legsIn, Regime: DefaultRegimeConfig(), VolTarget: 0,
		MaxHoldings: 5, RankN: 20, RenormHoldings: true,
		Cash: 1_000_000, Start: "2024-01-01",
	}
	legs, dates, err := pfPrepare(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, _, weights, _, _, _, _, next, _ := pfSimulate(cfg, legs, dates)
	lastExec := weights[len(weights)-1]
	if math.Abs(lastExec[0]-0.5) > 1e-9 || math.Abs(lastExec[1]-0.5) > 1e-9 {
		t.Fatalf("最后一日开盘执行权重应基于前一日信号（各 0.5），得到 %v", lastExec)
	}
	if len(next) != 2 || math.Abs(next[0]-1) > 1e-9 || math.Abs(next[1]) > 1e-9 {
		t.Fatalf("下一交易日目标权重应基于最新收盘信号（A=1,B=0），得到 %v", next)
	}
}

// TestStrategyHold 长期持有策略：信号恒为 1。
func TestStrategyHold(t *testing.T) {
	bars := flatBars(30, 1, 0.001, "2024-01-01")
	cl := make([]float64, len(bars))
	for i, b := range bars {
		cl[i] = b.Close
	}
	_, _, _, w, err := strategyOf(Asset{Code: "TEST", Strategy: "hold"}, bars, cl)
	if err != nil {
		t.Fatal(err)
	}
	if len(w) != len(bars) {
		t.Fatalf("信号长度 %d != %d", len(w), len(bars))
	}
	for i, v := range w {
		if v != 1 {
			t.Fatalf("hold 信号[%d]=%v，期望 1", i, v)
		}
	}
}

// TestCorrelation 两条序列的皮尔逊相关系数。
func TestCorrelation(t *testing.T) {
	x := []float64{1, 2, 3, 4, 5}
	if got := correlation(x, x); math.Abs(got-1) > 1e-9 {
		t.Errorf("自相关应为 1，得到 %v", got)
	}
	y := []float64{5, 4, 3, 2, 1}
	if got := correlation(x, y); math.Abs(got+1) > 1e-9 {
		t.Errorf("反相关应为 -1，得到 %v", got)
	}
	if got := correlation([]float64{1}, []float64{1}); got != 0 {
		t.Errorf("样本不足应为 0，得到 %v", got)
	}
}

// TestPortfolioRebalanceBand 再平衡容忍带：权重漂移未超阈值时不调仓，但新进/退出仍执行。
func TestPortfolioRebalanceBand(t *testing.T) {
	mk := func(code string, step float64) PortfolioLeg {
		b := flatBars(150, 1.0, step, "2024-01-01")
		cl := make([]float64, len(b))
		sig := make([]float64, len(b))
		for j := range b {
			cl[j] = b[j].Close
			sig[j] = 1
		}
		opt := DefaultOptions(false)
		opt.Cash = 1_000_000
		return PortfolioLeg{Code: code, Name: code, Bars: b, Closes: cl, Signal: sig, Opt: opt}
	}
	legsIn := []PortfolioLeg{mk("A", 0.003), mk("B", 0.001)}
	baseCfg := PortfolioConfig{
		Legs: legsIn, Regime: DefaultRegimeConfig(), MaxHoldings: 2, RankN: 10, RenormHoldings: true,
		Cash: 1_000_000, Start: "2024-01-01",
	}
	prep := func(band float64) (int, int) {
		cfg := baseCfg
		cfg.RebalanceBand = band
		legs, dates, err := pfPrepare(cfg)
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, _, trades, _, _, _, _ := pfSimulate(cfg, legs, dates)
		return trades, len(dates)
	}
	tExact, _ := prep(0)
	tBand, _ := prep(0.10)
	if tExact == 0 {
		t.Fatal("精确再平衡应有成交")
	}
	if tBand >= tExact {
		t.Fatalf("容忍带应减少调仓次数：exact=%d band=%d", tExact, tBand)
	}
}

// TestPortfolioCategoryLimits 类别上限生效：同一类别多腿总权重不超过上限。
func TestPortfolioCategoryLimits(t *testing.T) {
	mk := func(code string) PortfolioLeg {
		b := flatBars(150, 1, 0.001, "2024-01-01")
		cl := make([]float64, len(b))
		sig := make([]float64, len(b))
		for j := range b {
			cl[j] = b[j].Close
			sig[j] = 1
		}
		opt := DefaultOptions(false)
		opt.Cash = 1_000_000
		return PortfolioLeg{Code: code, Name: code, Bars: b, Closes: cl, Signal: sig, Opt: opt, Category: "股票"}
	}
	cfg := PortfolioConfig{
		Legs: []PortfolioLeg{mk("A"), mk("B")}, Regime: DefaultRegimeConfig(), MaxHoldings: 2, RankN: 10,
		RenormHoldings: true, CategoryLimits: map[string]float64{"股票": 0.4}, Cash: 1_000_000, Start: "2024-01-01",
	}
	r, err := RunPortfolio(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sum := 0.0
	for _, w := range r.LatestWeights {
		sum += w
	}
	if sum > 0.4+1e-9 {
		t.Fatalf("类别上限未生效：权重和=%.4f", sum)
	}
}

// TestPortfolioPremiumSkip 高溢价腿被跳过买入（skip 模式），不产生该腿盈亏。
func TestPortfolioPremiumSkip(t *testing.T) {
	mk := func(code string, premium float64) PortfolioLeg {
		b := flatBars(150, 1, 0.002, "2024-01-01")
		cl := make([]float64, len(b))
		sig := make([]float64, len(b))
		prem := make([]float64, len(b))
		for j := range b {
			cl[j] = b[j].Close
			sig[j] = 1
			prem[j] = premium
		}
		opt := DefaultOptions(false)
		opt.Cash = 1_000_000
		return PortfolioLeg{Code: code, Name: code, Bars: b, Closes: cl, Signal: sig, Premium: prem, Opt: opt}
	}
	run := func(maxPrem float64) float64 {
		cfg := PortfolioConfig{
			Legs: []PortfolioLeg{mk("CHEAP", 0.0), mk("RICH", 0.20)}, Regime: DefaultRegimeConfig(),
			MaxHoldings: 2, RankN: 10, RenormHoldings: true, MaxPremium: maxPrem, PremiumMode: "skip",
			Cash: 1_000_000, Start: "2024-01-01",
		}
		r, err := RunPortfolio(cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range r.Legs {
			if l.Code == "RICH" {
				return l.PnL
			}
		}
		return 0
	}
	if pnl := run(0.05); pnl != 0 {
		t.Fatalf("高溢价腿不应有成交/盈亏，得到 %.2f", pnl)
	}
	if pnl := run(0); pnl <= 0 {
		t.Fatalf("关闭过滤后 RICH 应产生正盈亏，得到 %.2f", pnl)
	}
}

// TestPortfolioCashYield 空仓时现金按年化收益率复利增长。
func TestPortfolioCashYield(t *testing.T) {
	mk := func(code string) PortfolioLeg {
		b := flatBars(250, 1, 0.001, "2024-01-01")
		cl := make([]float64, len(b))
		sig := make([]float64, len(b)) // 信号恒 0
		for j := range b {
			cl[j] = b[j].Close
		}
		opt := DefaultOptions(false)
		opt.Cash = 1_000_000
		return PortfolioLeg{Code: code, Name: code, Bars: b, Closes: cl, Signal: sig, Opt: opt}
	}
	cfg := PortfolioConfig{
		Legs: []PortfolioLeg{mk("A"), mk("B")}, Regime: DefaultRegimeConfig(), MaxHoldings: 2, RankN: 10,
		RenormHoldings: true, CashYield: 0.05, Cash: 1_000_000, Start: "2024-01-01",
	}
	r, err := RunPortfolio(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if r.Metrics.Total < 0.04 {
		t.Fatalf("现金收益未计入：total=%.4f", r.Metrics.Total)
	}
}
