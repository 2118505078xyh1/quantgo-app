package quant

import (
	"math"
	"testing"
	"time"
)

func TestParseBars(t *testing.T) {
	body := `/*x*/
=([{"day":"2026-12-28","open":"2.245","high":"2.249","low":"2.204","close":"2.208","volume":"133007116"},{"day":"2026-12-25","open":"2.2","high":"2.3","low":"2.1","close":"2.25","volume":"1000","amount":"2250"}]);`
	bars, err := ParseBars(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 2 {
		t.Fatalf("len=%d, want 2", len(bars))
	}
	if bars[0].Date != "2026-12-25" || bars[0].Close != 2.25 || bars[0].Amount != 2250 {
		t.Errorf("排序或解析错误：%+v", bars[0])
	}
	if bars[1].Date != "2026-12-28" || bars[1].Volume != 133007116 {
		t.Errorf("第二根解析错误：%+v", bars[1])
	}
	if _, err := ParseBars("<html>oops</html>"); err == nil {
		t.Error("非法响应应报错")
	}
	if _, err := ParseBars(`=([{"day":"2026-12-28","open":"x","high":"1","low":"1","close":"1","volume":"1"}]);`); err == nil {
		t.Error("非法数值应报错")
	}
}

func TestAdjustDaily(t *testing.T) {
	bars := []Bar{
		{Date: "2021-05-14", Open: 2.644, High: 2.644, Low: 2.644, Close: 2.644},
		{Date: "2021-05-17", Open: 1.346, High: 1.346, Low: 1.346, Close: 1.375},
		{Date: "2021-12-30", Open: 1.323, High: 1.323, Low: 1.323, Close: 1.323},
		{Date: "2021-12-31", Open: 0.976, High: 0.976, Low: 0.965, Close: 0.965},
		{Date: "2022-01-04", Open: 0.953, High: 0.953, Low: 0.953, Close: 0.953},
	}
	find := func(code string) Asset {
		for _, a := range Assets {
			if a.Code == code {
				return a
			}
		}
		return Asset{}
	}
	adj := AdjustDaily(bars, find("512690").Actions)
	// 拆分：2021-05-14 调整后 = 2.644*0.5*divFactor；2021-05-17 = 1.375*divFactor → 约 +4.0%
	rSplit := adj[1].Close/adj[0].Close - 1
	if math.Abs(rSplit-0.0401) > 0.002 {
		t.Errorf("拆分日收益=%.4f，应约 +4.0%%", rSplit)
	}
	// 分红：2021-12-30 → 2021-12-31 调整后收益 = (0.965+0.35)/1.323 - 1
	want := (0.965+0.35)/1.323 - 1
	if r := adj[3].Close/adj[2].Close - 1; math.Abs(r-want) > 1e-9 {
		t.Errorf("除息日收益=%.6f, want %.6f", r, want)
	}
	if adj[4].Close != 0.953 {
		t.Errorf("2022 后价格不应调整：%v", adj[4].Close)
	}
	// 513100 拆分：2022-01-14 前 ×0.2
	b2 := []Bar{{Date: "2022-01-13", Open: 5.1, High: 5.1, Low: 5.1, Close: 5.1}, {Date: "2022-01-14", Open: 1.01, High: 1.01, Low: 1.01, Close: 1.015}}
	a2 := AdjustDaily(b2, find("513100").Actions)
	if r := a2[1].Close/a2[0].Close - 1; math.Abs(r-(-0.0049)) > 0.002 {
		t.Errorf("513100 拆分日调整后收益=%.4f", r)
	}
}

func TestMACD0Weights(t *testing.T) {
	if _, err := MACD0Weights(nil, DefaultParams); err == nil {
		t.Error("空序列应报错")
	}
	if _, err := MACD0Weights([]float64{1, math.NaN()}, DefaultParams); err == nil {
		t.Error("NaN 应报错")
	}
	if _, err := MACD0Weights(make([]float64, 30), Params{Fast: 20, Slow: 10, Signal: 5}); err == nil {
		t.Error("fast>=slow 应报错")
	}
	w, err := MACD0Weights([]float64{1, 2, 3}, DefaultParams)
	if err != nil || len(w) != 3 {
		t.Fatalf("短序列应返回全 0：%v %v", w, err)
	}
	for _, v := range w {
		if v != 0 {
			t.Errorf("短序列权重应为 0，got %v", v)
		}
	}
	// 构造下跌→上涨→回调→上涨→下跌，应在零轴之上金叉后持仓、死叉后空仓
	var closes []float64
	for i := 0; i < 60; i++ {
		closes = append(closes, 30-float64(i)*0.25)
	}
	for i := 0; i < 70; i++ {
		closes = append(closes, 15.25+float64(i)*0.25)
	}
	for i := 0; i < 6; i++ {
		closes = append(closes, 32.5-float64(i+1)*0.15)
	}
	last := closes[len(closes)-1]
	for i := 0; i < 50; i++ {
		closes = append(closes, last+float64(i+1)*0.30)
	}
	last = closes[len(closes)-1]
	for i := 0; i < 80; i++ {
		closes = append(closes, last-float64(i+1)*0.35)
	}
	w, err = MACD0Weights(closes, DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	sawUp, sawDown := false, false
	for i := 1; i < len(w); i++ {
		if w[i] != 0 && w[i] != 1 {
			t.Fatalf("w[%d]=%v 非 0/1", i, w[i])
		}
		if w[i-1] == 0 && w[i] == 1 {
			sawUp = true
		}
		if sawUp && w[i-1] == 1 && w[i] == 0 {
			sawDown = true
		}
	}
	if !sawUp || !sawDown {
		t.Errorf("应出现金叉买入与死叉卖出：sawUp=%v sawDown=%v", sawUp, sawDown)
	}
	if w[len(w)-1] != 0 {
		t.Errorf("下跌末端应为空仓，got %v", w[len(w)-1])
	}
}

func TestRunBarsDailyAndMetrics(t *testing.T) {
	opt := Options{Cash: 10000, Lot: 100}
	bars := []Bar{
		{Date: "2026-12-28", Open: 10, High: 10, Low: 10, Close: 10, Volume: 1e6},
		{Date: "2026-12-29", Open: 10, High: 11, Low: 10, Close: 11, Volume: 1e6},
		{Date: "2026-12-30", Open: 12, High: 12, Low: 12, Close: 12, Volume: 1e6},
	}
	w := []float64{1, 0, 0} // day0 收盘满仓 → day1 开盘买；day1 收盘空仓 → day2 开盘卖
	res := RunBars(bars, w, opt)
	if len(res.Trades) != 2 {
		t.Fatalf("成交=%d, want 2: %+v", len(res.Trades), res.Trades)
	}
	if res.Trades[0].Side != "buy" || res.Trades[0].Price != 10 || res.Trades[0].Shares != 1000 {
		t.Errorf("买入错误：%+v", res.Trades[0])
	}
	if res.Trades[1].Side != "sell" || res.Trades[1].Price != 12 || res.Trades[1].Shares != 1000 || !res.Trades[1].HasPnL || math.Abs(res.Trades[1].PnL-2000) > 1e-9 {
		t.Errorf("卖出错误：%+v", res.Trades[1])
	}
	if len(res.Dates) != 3 || math.Abs(res.NAV[2]-12000) > 1e-9 {
		t.Errorf("净值错误：%v", res.NAV)
	}
	m := ComputeMetrics(res, 10000)
	if math.Abs(m.Total-0.2) > 1e-9 || math.Abs(m.BenchTotal-0.2) > 1e-9 || m.Trades != 2 || m.Sells != 1 {
		t.Errorf("metrics 错误：%+v", m)
	}
	if math.Abs(PeriodReturn(res, "2026-12-29")-0.2) > 1e-9 {
		t.Errorf("PeriodReturn=%v, want 0.2", PeriodReturn(res, "2026-12-29"))
	}
	yr := YearlyReturns(res)
	if len(yr) != 1 || yr[0].Year != 2026 || math.Abs(yr[0].Strategy-0.2) > 1e-9 {
		t.Errorf("YearlyReturns 错误：%+v", yr)
	}
}

func TestRunBarsT1Minute(t *testing.T) {
	opt := Options{Cash: 10000, Lot: 100, T1: true}
	bars := []Bar{
		{Date: "2026-12-28 10:00:00", Open: 10, Close: 10, Volume: 1e6},
		{Date: "2026-12-28 10:30:00", Open: 10, Close: 10.5, Volume: 1e6},
		{Date: "2026-12-28 11:00:00", Open: 10.5, Close: 10.6, Volume: 1e6},
	}
	// bar0 收盘满仓 → bar1 开盘买；bar1 收盘空仓 → bar2 开盘想卖，但 T+1 锁定
	res := RunBars(bars, []float64{1, 0, 0}, opt)
	if len(res.Trades) != 1 || res.Trades[0].Side != "buy" {
		t.Fatalf("T+1 应阻止当日卖出：%+v", res.Trades)
	}
	if res.T1Blocked != 1 {
		t.Errorf("T1Blocked=%d, want 1", res.T1Blocked)
	}
	// T+0 则应卖出
	opt.T1 = false
	res = RunBars(bars, []float64{1, 0, 0}, opt)
	if len(res.Trades) != 2 || res.Trades[1].Side != "sell" || res.T1Blocked != 0 {
		t.Errorf("T+0 应能当日卖出：%+v blocked=%d", res.Trades, res.T1Blocked)
	}
}

func TestBuildSnapshot(t *testing.T) {
	// 构造 200 天缓涨序列（研究池全部标的），检查快照结构完整、无错误。
	raw := RawData{FetchedAt: "2026-12-28 15:00:00", Daily: map[string][]Bar{}, Minute: map[string]map[string][]Bar{}}
	for _, a := range Assets {
		code := a.Code
		var bars []Bar
		price := 1.0
		for i := 0; i < 200; i++ {
			price *= 1.002
			if i%30 == 0 {
				price *= 0.97
			}
			d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format("2006-01-02")
			bars = append(bars, Bar{Date: d, Open: price * 0.999, High: price * 1.01, Low: price * 0.99, Close: price, Volume: 1e7})
		}
		raw.Daily[code] = bars
	}
	snap := BuildSnapshot(raw)
	if len(snap.Assets) != len(Assets) {
		t.Fatalf("assets=%d, want %d", len(snap.Assets), len(Assets))
	}
	for _, a := range snap.Assets {
		if a.Error != "" {
			t.Errorf("%s 快照错误：%s", a.Code, a.Error)
		}
		noNeighbors := a.Strategy == "hold"
		if a.Metrics.Days != 200 || len(a.Yearly) == 0 || len(a.Curve.Dates) == 0 || (!noNeighbors && len(a.Neighbors) == 0) {
			t.Errorf("%s 快照不完整：%+v", a.Code, a.Metrics)
		}
		if a.MonthTotal == 0 || len(a.Monthly) != a.MonthTotal {
			t.Errorf("%s 月度统计缺失：total=%d len=%d", a.Code, a.MonthTotal, len(a.Monthly))
		}
		if a.TargetText != "持有" && a.TargetText != "空仓" {
			t.Errorf("%s TargetText=%q", a.Code, a.TargetText)
		}
	}
	if snap.Portfolio.Error != "" {
		t.Errorf("组合快照错误：%s", snap.Portfolio.Error)
	}
	if len(snap.Portfolio.Legs) != len(Assets) {
		t.Errorf("组合腿数=%d, want %d", len(snap.Portfolio.Legs), len(Assets))
	}
	if snap.Portfolio.MonthTotal == 0 || len(snap.Portfolio.Monthly) != snap.Portfolio.MonthTotal {
		t.Errorf("组合月度统计缺失：total=%d len=%d", snap.Portfolio.MonthTotal, len(snap.Portfolio.Monthly))
	}
}

func TestTREADWeights(t *testing.T) {
	if _, err := TREADWeights(nil, DefaultTREAD); err == nil {
		t.Error("空序列应报错")
	}
	if _, err := TREADWeights(make([]Bar, 10), TREADParams{EntryN: 1, TrailPct: 0.04, MaN: 50}); err == nil {
		t.Error("EntryN<2 应报错")
	}
	if _, err := TREADWeights(make([]Bar, 10), TREADParams{EntryN: 15, TrailPct: 0, MaN: 50}); err == nil {
		t.Error("TrailPct<=0 应报错")
	}
	// 60 天横盘（10 元）→ 突破到 10.5 入场 → 涨到 12 → 回落到 11.4（>4%）止损离场
	var bars []Bar
	for i := 0; i < 140; i++ {
		c := 10.0
		if i < 60 {
			c = 10.0
		} else if i < 80 {
			c = 10.5 + float64(i-60)*0.075 // 10.5 → 11.925
		} else if i < 90 {
			c = 11.9 - float64(i-80)*0.12 // 11.9 → 10.82（回撤 > 4%）
		} else {
			c = 10.8
		}
		h := c
		if i < 60 {
			h = 10.1
		}
		d := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format("2006-01-02")
		bars = append(bars, Bar{Date: d, Open: c, High: h, Low: c, Close: c, Volume: 1e6})
	}
	w, err := TREADWeights(bars, DefaultTREAD)
	if err != nil {
		t.Fatal(err)
	}
	if len(w) != len(bars) {
		t.Fatalf("len=%d want %d", len(w), len(bars))
	}
	if w[0] != 0 || w[59] != 0 {
		t.Errorf("起涨前应为空仓：w0=%v w59=%v", w[0], w[59])
	}
	if w[60] != 1 {
		t.Errorf("突破 + 站上 MA50 应入场：w[60]=%v", w[60])
	}
	if w[75] != 1 {
		t.Errorf("上升段应持仓：w[75]=%v", w[75])
	}
	// 80 之后回落：峰值 11.9，4% 止损价约 11.42，约在 i=84 触发
	exited := -1
	for i := 60; i < 100; i++ {
		if i > 60 && w[i-1] == 1 && w[i] == 0 {
			exited = i
			break
		}
	}
	if exited < 0 {
		t.Error("应出现移动止损离场")
	}
	if w[len(w)-1] != 0 {
		t.Errorf("离场后横盘不应再入场：最后 w=%v", w[len(w)-1])
	}
	for i, v := range w {
		if v != 0 && v != 1 {
			t.Fatalf("w[%d]=%v 非 0/1", i, v)
		}
	}
}
