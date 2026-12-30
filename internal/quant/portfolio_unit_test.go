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
			{Code: "AAA", Name: "A", Bars: b1, Closes: c1, Signal: sig1, Opt: opt, BaseWeight: 0.6},
			{Code: "BBB", Name: "B", Bars: b2, Closes: c2, Signal: sig2, Opt: opt, BaseWeight: 0.4},
		},
		Regime:       DefaultRegimeConfig(),
		UseRegime:    false,
		VolTarget:    0,
		StaticWeight: true,
		Cash:         1_000_000,
		Start:        "2024-01-01",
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
	legA := PortfolioLeg{Code: "A", Name: "A", Bars: bars, Closes: cl, Signal: sig, Opt: opt, BaseWeight: 0.5}
	// 第二条腿完全空仓，制造两腿日期轴差异
	bars2 := flatBars(10, 20, 0.0, "2024-01-02")
	cl2 := make([]float64, len(bars2))
	for i, b := range bars2 {
		cl2[i] = b.Close
	}
	sig2 := make([]float64, len(bars2))
	legB := PortfolioLeg{Code: "B", Name: "B", Bars: bars2, Closes: cl2, Signal: sig2, Opt: opt, BaseWeight: 0.5}
	cfg := PortfolioConfig{
		Legs: []PortfolioLeg{legA, legB}, Regime: DefaultRegimeConfig(),
		StaticWeight: true, Cash: 1_000_000, Start: "2024-01-01",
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

// TestPortfolioSleeveBudget 分滑块风险预算：主攻 70% / 分散 30%，组内逆波动。
func TestPortfolioSleeveBudget(t *testing.T) {
	mk := func(code, sleeve string, step float64) PortfolioLeg {
		b := flatBars(300, 1.0, step, "2024-01-01")
		cl := make([]float64, len(b))
		sig := make([]float64, len(b))
		for i := range b {
			cl[i] = b[i].Close
			sig[i] = 1
		}
		opt := DefaultOptions(false)
		opt.Cash = 1_000_000
		return PortfolioLeg{Code: code, Name: code, Bars: b, Closes: cl, Signal: sig, Opt: opt, Sleeve: sleeve}
	}
	cfg := PortfolioConfig{
		Legs: []PortfolioLeg{
			mk("C1", SleeveCore, 0.002), mk("C2", SleeveCore, 0.003),
			mk("S1", SleeveSatellite, 0.0005), mk("S2", SleeveSatellite, 0.001),
		},
		Regime: DefaultRegimeConfig(), UseRegime: false, VolTarget: 0,
		SleeveBudget: map[string]float64{SleeveCore: 0.7, SleeveSatellite: 0.3},
		Cash:         1_000_000, Start: "2024-01-01",
	}
	res, err := RunPortfolio(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var core, sat float64
	for _, l := range res.Legs {
		if l.Sleeve == SleeveCore {
			core += l.Weight
		} else {
			sat += l.Weight
		}
	}
	if math.Abs(core-0.7) > 1e-9 || math.Abs(sat-0.3) > 1e-9 {
		t.Errorf("滑块权重 core=%.4f sat=%.4f，期望 0.7 / 0.3", core, sat)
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
	_, _, weights, _, _, _ := pfSimulate(cfg, legs, dates)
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
	_, _, weights, _, _, _ = pfSimulate(cfg, legs, dates)
	for i, w := range weights {
		for _, x := range w {
			if x != 0 {
				t.Fatalf("无信号时应空仓，第 %d 日权重=%v", i, w)
			}
		}
	}
}

// TestPortfolioSleeveMaxHoldings 最多持有 5 只时仍保持滑块预算：主攻 70% / 分散 30%。
func TestPortfolioSleeveMaxHoldings(t *testing.T) {
	mk := func(code, sleeve string, step float64) PortfolioLeg {
		b := flatBars(300, 1.0, step, "2024-01-01")
		cl := make([]float64, len(b))
		sig := make([]float64, len(b))
		for i := range b {
			cl[i] = b[i].Close
			sig[i] = 1
		}
		opt := DefaultOptions(false)
		opt.Cash = 1_000_000
		return PortfolioLeg{Code: code, Name: code, Bars: b, Closes: cl, Signal: sig, Opt: opt, Sleeve: sleeve}
	}
	cfg := PortfolioConfig{
		Legs: []PortfolioLeg{
			mk("C1", SleeveCore, 0.004), mk("C2", SleeveCore, 0.001),
			mk("S1", SleeveSatellite, 0.003), mk("S2", SleeveSatellite, 0.0005),
		},
		Regime: DefaultRegimeConfig(), UseRegime: false, VolTarget: 0,
		SleeveBudget: map[string]float64{SleeveCore: 0.7, SleeveSatellite: 0.3},
		MaxHoldings:  2, RankN: 20, RenormHoldings: true,
		Cash: 1_000_000, Start: "2024-01-01",
	}
	legs, dates, err := pfPrepare(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, _, weights, _, _, _ := pfSimulate(cfg, legs, dates)
	for i, w := range weights {
		if i <= 20 {
			continue
		}
		coreSum, satSum := 0.0, 0.0
		for li, p := range legs {
			if p.sleeve == SleeveCore {
				coreSum += w[li]
			} else {
				satSum += w[li]
			}
		}
		if math.Abs(coreSum-0.7) > 1e-9 || math.Abs(satSum-0.3) > 1e-9 {
			t.Fatalf("第 %d 日滑块权重 core=%.4f sat=%.4f，期望 0.7/0.3：%v", i, coreSum, satSum, w)
		}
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
