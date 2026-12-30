package quant

import (
	"fmt"
	"math"
)

// TechParams 通用技术指标策略参数：Rule 选指标/规则，A/B 为窗口，C/D 为阈值或倍数。
// 所有信号均用截至当日收盘的数据计算，次日开盘执行（与 TREAD / MACD0 一致）。
type TechParams struct {
	Rule string
	A    int
	B    int
	C    float64
	D    float64
}

// TechWeights 通用技术指标策略：MA/EMA/BOLL/SAR/SUPER/VWAP/VOL/AVL/MACD/RSI/KDJ/OBV/WR/StochRSI/DMI/MTM/ATR/CCI。
func TechWeights(bars []Bar, closes []float64, p TechParams) ([]float64, error) {
	n := len(bars)
	if len(closes) != n || n == 0 {
		return nil, fmt.Errorf("bars/closes 长度不一致或为空")
	}
	if p.A < 2 {
		return nil, fmt.Errorf("TechParams A 必须 >=2：%+v", p)
	}
	w := make([]float64, n)
	switch p.Rule {
	case "boll_break", "boll_mr":
		a := p.A
		k := p.C
		if k <= 0 {
			k = 2
		}
		mid, upper, lower := bollSeries(closes, a, k)
		state := 0.0
		for i := 0; i < n; i++ {
			if math.IsNaN(mid[i]) {
				w[i] = state
				continue
			}
			if p.Rule == "boll_break" {
				if closes[i] > upper[i] {
					state = 1
				} else if closes[i] < mid[i] {
					state = 0
				}
			} else {
				if closes[i] < lower[i] {
					state = 1
				} else if closes[i] > mid[i] {
					state = 0
				}
			}
			w[i] = state
		}
	case "ema":
		e := ema(closes, p.A)
		for i := 0; i < n; i++ {
			if closes[i] > e[i] {
				w[i] = 1
			}
		}
	case "sar":
		step, maxStep := p.C, p.D
		if step <= 0 {
			step = 0.02
		}
		if maxStep <= 0 {
			maxStep = 0.2
		}
		sar := psarSeries(bars, step, maxStep)
		for i := range w {
			if !math.IsNaN(sar[i]) && closes[i] > sar[i] {
				w[i] = 1
			}
		}
	case "supertrend":
		mult := p.C
		if mult <= 0 {
			mult = 3
		}
		st := supertrendSeries(bars, p.A, mult)
		copy(w, st)
	case "vwap":
		vw := vwapSeries(bars, p.A)
		for i := range w {
			if !math.IsNaN(vw[i]) && closes[i] > vw[i] {
				w[i] = 1
			}
		}
	case "vol":
		if p.B < 2 {
			return nil, fmt.Errorf("vol 规则需要 B>=2")
		}
		ma := smaVals(closes, p.A)
		vma := smaVolume(bars, p.B)
		fac := p.C
		if fac <= 0 {
			fac = 1
		}
		for i := range w {
			if !math.IsNaN(ma[i]) && !math.IsNaN(vma[i]) && closes[i] > ma[i] && bars[i].Volume > fac*vma[i] {
				w[i] = 1
			}
		}
	case "avl":
		ad := adSeries(bars)
		adma := smaVals(ad, p.A)
		for i := range w {
			if !math.IsNaN(adma[i]) && ad[i] > adma[i] {
				w[i] = 1
			}
		}
	case "macd":
		fast, slow, sig := p.A, p.B, int(p.C)
		if slow <= fast || sig < 1 {
			return nil, fmt.Errorf("macd 参数非法：%+v", p)
		}
		w = macdCrossState(closes, fast, slow, sig)
	case "rsi":
		r := rsiSeries(closes, p.A)
		buy, sell := p.C, p.D
		if buy <= 0 {
			buy = 30
		}
		if sell <= 0 {
			sell = 70
		}
		state := 0.0
		for i := range w {
			if !math.IsNaN(r[i]) {
				if r[i] < buy {
					state = 1
				} else if r[i] > sell {
					state = 0
				}
			}
			w[i] = state
		}
	case "rsi_trend":
		r := rsiSeries(closes, p.A)
		th := p.C
		if th <= 0 {
			th = 50
		}
		for i := range w {
			if !math.IsNaN(r[i]) && r[i] > th {
				w[i] = 1
			}
		}
	case "kdj":
		if p.B < 2 {
			p.B = 3
		}
		if p.C < 1 {
			p.C = 3
		}
		k, d := kdjSeries(bars, p.A, p.B, int(p.C))
		state := 0.0
		for i := range w {
			if !math.IsNaN(k[i]) && !math.IsNaN(d[i]) {
				if i > 0 && !math.IsNaN(k[i-1]) && !math.IsNaN(d[i-1]) {
					if k[i] > d[i] && k[i-1] <= d[i-1] {
						state = 1
					} else if k[i] < d[i] && k[i-1] >= d[i-1] {
						state = 0
					}
				}
			}
			w[i] = state
		}
	case "obv":
		obv := obvSeries(bars)
		obvma := smaVals(obv, p.A)
		for i := range w {
			if !math.IsNaN(obvma[i]) && obv[i] > obvma[i] {
				w[i] = 1
			}
		}
	case "wr":
		wr := wrSeries(bars, p.A)
		buy, sell := p.C, p.D
		if buy == 0 {
			buy = -80
		}
		if sell == 0 {
			sell = -20
		}
		state := 0.0
		for i := range w {
			if !math.IsNaN(wr[i]) {
				if wr[i] < buy {
					state = 1
				} else if wr[i] > sell {
					state = 0
				}
			}
			w[i] = state
		}
	case "stochrsi":
		if p.B < 2 {
			p.B = 14
		}
		if p.C < 1 {
			p.C = 3
		}
		k, d := stochRSISeries(closes, p.A, p.B, int(p.C))
		for i := range w {
			if !math.IsNaN(k[i]) && !math.IsNaN(d[i]) && k[i] > d[i] {
				w[i] = 1
			}
		}
	case "dmi":
		pdi, mdi, adx := dmiSeries(bars, p.A)
		th := p.C
		if th <= 0 {
			th = 20
		}
		for i := range w {
			if !math.IsNaN(adx[i]) && pdi[i] > mdi[i] && adx[i] > th {
				w[i] = 1
			}
		}
	case "mtm":
		for i := p.A; i < n; i++ {
			if closes[i] > closes[i-p.A] {
				w[i] = 1
			}
		}
	case "atr":
		if p.B < 2 {
			p.B = 14
		}
		ma := smaVals(closes, p.A)
		atr := atrSeries(bars, p.B)
		trail := p.C
		if trail <= 0 {
			trail = 3
		}
		state, peak := 0.0, 0.0
		for i := 0; i < n; i++ {
			if !math.IsNaN(ma[i]) && !math.IsNaN(atr[i]) {
				if state == 0 {
					if closes[i] > ma[i] {
						state, peak = 1, closes[i]
					}
				} else {
					if closes[i] > peak {
						peak = closes[i]
					}
					if closes[i] < peak-trail*atr[i] {
						state, peak = 0, 0
					}
				}
			}
			w[i] = state
		}
	case "cci":
		cci := cciSeries(bars, p.A)
		buy, sell := p.C, p.D
		if buy == 0 {
			buy = -100
		}
		if sell == 0 {
			sell = 100
		}
		state := 0.0
		for i := range w {
			if !math.IsNaN(cci[i]) {
				if cci[i] < buy {
					state = 1
				} else if cci[i] > sell {
					state = 0
				}
			}
			w[i] = state
		}
	case "cci_trend":
		cci := cciSeries(bars, p.A)
		th := p.C
		for i := range w {
			if !math.IsNaN(cci[i]) && cci[i] > th {
				w[i] = 1
			}
		}
	default:
		return nil, fmt.Errorf("未知技术指标规则 %q", p.Rule)
	}
	return w, nil
}

// TechLabel 返回技术指标策略的中文名、短名与参数文本。
func TechLabel(p TechParams) (name, short, params string) {
	switch p.Rule {
	case "boll_break":
		return "BOLL 突破", "BOLL突破", fmt.Sprintf("BOLL%d×%.1f", p.A, p.C)
	case "boll_mr":
		return "BOLL 均值回归", "BOLL回归", fmt.Sprintf("BOLL%d×%.1f", p.A, p.C)
	case "ema":
		return "EMA 趋势", "EMA", fmt.Sprintf("EMA%d", p.A)
	case "sar":
		return "SAR 趋势", "SAR", fmt.Sprintf("SAR %.2f/%.2f", p.C, p.D)
	case "supertrend":
		return "SuperTrend", "SuperTrend", fmt.Sprintf("ST%d×%.1f", p.A, p.C)
	case "vwap":
		return "VWAP 趋势", "VWAP", fmt.Sprintf("VWAP%d", p.A)
	case "vol":
		return "量价趋势（VOL）", "VOL量价", fmt.Sprintf("MA%d/量%d×%.1f", p.A, p.B, p.C)
	case "avl":
		return "累积/派发（AVL）", "AVL", fmt.Sprintf("AVL%d", p.A)
	case "macd":
		return "MACD 金叉", "MACD金叉", fmt.Sprintf("%d/%d/%d", p.A, p.B, int(p.C))
	case "rsi":
		return "RSI 超卖回归", "RSI回归", fmt.Sprintf("RSI%d %.0f/%.0f", p.A, p.C, p.D)
	case "rsi_trend":
		return "RSI 趋势", "RSI趋势", fmt.Sprintf("RSI%d>%.0f", p.A, p.C)
	case "kdj":
		return "KDJ 金叉", "KDJ", fmt.Sprintf("KDJ%d/%d/%d", p.A, p.B, int(p.C))
	case "obv":
		return "OBV 趋势", "OBV", fmt.Sprintf("OBV%d", p.A)
	case "wr":
		return "WR 超卖回归", "WR", fmt.Sprintf("WR%d %.0f/%.0f", p.A, p.C, p.D)
	case "stochrsi":
		return "StochRSI 趋势", "StochRSI", fmt.Sprintf("StochRSI%d/%d/%d", p.A, p.B, int(p.C))
	case "dmi":
		return "DMI 趋势", "DMI", fmt.Sprintf("DMI%d ADX>%.0f", p.A, p.C)
	case "mtm":
		return "MTM 动量", "MTM", fmt.Sprintf("MTM%d", p.A)
	case "atr":
		return "ATR 移动止损", "ATR止损", fmt.Sprintf("MA%d/ATR%d×%.1f", p.A, p.B, p.C)
	case "cci":
		return "CCI 超卖回归", "CCI回归", fmt.Sprintf("CCI%d %.0f/%.0f", p.A, p.C, p.D)
	case "cci_trend":
		return "CCI 趋势", "CCI趋势", fmt.Sprintf("CCI%d>%.0f", p.A, p.C)
	}
	return "技术指标", "指标", p.Rule
}

// ---- 指标计算辅助 ----

func smaVals(v []float64, n int) []float64 {
	out := make([]float64, len(v))
	for i := range out {
		out[i] = math.NaN()
	}
	if n < 1 || len(v) < n {
		return out
	}
	s, bad := 0.0, 0
	for i, x := range v {
		if math.IsNaN(x) {
			bad++
		} else {
			s += x
		}
		if i >= n {
			old := v[i-n]
			if math.IsNaN(old) {
				bad--
			} else {
				s -= old
			}
		}
		if i >= n-1 && bad == 0 {
			out[i] = s / float64(n)
		}
	}
	return out
}

func smaVolume(bars []Bar, n int) []float64 {
	v := make([]float64, len(bars))
	for i, b := range bars {
		v[i] = b.Volume
	}
	return smaVals(v, n)
}

func bollSeries(closes []float64, n int, k float64) (mid, upper, lower []float64) {
	mid = smaVals(closes, n)
	upper = make([]float64, len(closes))
	lower = make([]float64, len(closes))
	for i := range closes {
		upper[i], lower[i] = math.NaN(), math.NaN()
		if math.IsNaN(mid[i]) {
			continue
		}
		ss := 0.0
		for j := i - n + 1; j <= i; j++ {
			d := closes[j] - mid[i]
			ss += d * d
		}
		sd := math.Sqrt(ss / float64(n))
		upper[i] = mid[i] + k*sd
		lower[i] = mid[i] - k*sd
	}
	return
}

func psarSeries(bars []Bar, step, maxStep float64) []float64 {
	n := len(bars)
	sar := make([]float64, n)
	for i := range sar {
		sar[i] = math.NaN()
	}
	if n < 2 {
		return sar
	}
	up := bars[1].Close >= bars[0].Close
	af := step
	if up {
		sar[0] = bars[0].Low
		sar[1] = bars[0].Low
	} else {
		sar[0] = bars[0].High
		sar[1] = bars[0].High
	}
	ep := bars[0].High
	if up {
		ep = bars[0].High
	} else {
		ep = bars[0].Low
	}
	for i := 1; i < n; i++ {
		prev := sar[i-1]
		cur := prev
		if i == 1 {
			cur = sar[1]
		} else {
			cur = prev + af*(ep-prev)
		}
		if up {
			if bars[i].Low < cur {
				up = false
				cur = ep
				ep = bars[i].Low
				af = step
			} else {
				if bars[i].High > ep {
					ep = bars[i].High
					af = math.Min(maxStep, af+step)
				}
				cur = math.Min(cur, bars[i-1].Low)
				if i >= 2 {
					cur = math.Min(cur, bars[i-2].Low)
				}
			}
		} else {
			if bars[i].High > cur {
				up = true
				cur = ep
				ep = bars[i].High
				af = step
			} else {
				if bars[i].Low < ep {
					ep = bars[i].Low
					af = math.Min(maxStep, af+step)
				}
				cur = math.Max(cur, bars[i-1].High)
				if i >= 2 {
					cur = math.Max(cur, bars[i-2].High)
				}
			}
		}
		sar[i] = cur
	}
	return sar
}

func atrSeries(bars []Bar, n int) []float64 {
	out := make([]float64, len(bars))
	for i := range out {
		out[i] = math.NaN()
	}
	if n < 1 || len(bars) < n+1 {
		return out
	}
	tr := make([]float64, len(bars))
	for i := range bars {
		if i == 0 {
			tr[i] = bars[i].High - bars[i].Low
			continue
		}
		pc := bars[i-1].Close
		tr[i] = math.Max(bars[i].High-bars[i].Low, math.Max(math.Abs(bars[i].High-pc), math.Abs(bars[i].Low-pc)))
	}
	s := 0.0
	for i := 1; i <= n; i++ {
		s += tr[i]
	}
	out[n] = s / float64(n)
	for i := n + 1; i < len(bars); i++ {
		out[i] = (out[i-1]*float64(n-1) + tr[i]) / float64(n)
	}
	return out
}

func supertrendSeries(bars []Bar, n int, mult float64) []float64 {
	out := make([]float64, len(bars))
	atr := atrSeries(bars, n)
	nb := len(bars)
	up := make([]float64, nb)
	dn := make([]float64, nb)
	fu := make([]float64, nb)
	fd := make([]float64, nb)
	trend := make([]float64, nb) // 1 up, 0 down
	for i := range bars {
		up[i], dn[i], fu[i], fd[i] = math.NaN(), math.NaN(), math.NaN(), math.NaN()
		if math.IsNaN(atr[i]) || i == 0 {
			continue
		}
		hl2 := (bars[i].High + bars[i].Low) / 2
		up[i] = hl2 + mult*atr[i]
		dn[i] = hl2 - mult*atr[i]
		if i == 1 || math.IsNaN(fd[i-1]) {
			trend[i] = 1
			fu[i], fd[i] = up[i], dn[i]
			out[i] = 0
			continue
		}
		if up[i] < fu[i-1] || bars[i-1].Close > fu[i-1] {
			fu[i] = up[i]
		} else {
			fu[i] = fu[i-1]
		}
		if dn[i] > fd[i-1] || bars[i-1].Close < fd[i-1] {
			fd[i] = dn[i]
		} else {
			fd[i] = fd[i-1]
		}
		if bars[i].Close > fu[i] {
			trend[i] = 1
		} else if bars[i].Close < fd[i] {
			trend[i] = 0
		} else {
			trend[i] = trend[i-1]
		}
		out[i] = trend[i]
	}
	return out
}

func vwapSeries(bars []Bar, n int) []float64 {
	out := make([]float64, len(bars))
	for i := range out {
		out[i] = math.NaN()
	}
	var pv, v float64
	for i, b := range bars {
		pv += b.Close * b.Volume
		v += b.Volume
		if i >= n {
			pv -= bars[i-n].Close * bars[i-n].Volume
			v -= bars[i-n].Volume
		}
		if i >= n-1 && v > 0 {
			out[i] = pv / v
		}
	}
	return out
}

func adSeries(bars []Bar) []float64 {
	out := make([]float64, len(bars))
	acc := 0.0
	for i, b := range bars {
		rng := b.High - b.Low
		if rng > 0 && b.Volume > 0 {
			acc += ((b.Close - b.Low) - (b.High - b.Close)) / rng * b.Volume
		}
		out[i] = acc
	}
	return out
}

func obvSeries(bars []Bar) []float64 {
	out := make([]float64, len(bars))
	acc := 0.0
	for i, b := range bars {
		if i > 0 {
			if b.Close > bars[i-1].Close {
				acc += b.Volume
			} else if b.Close < bars[i-1].Close {
				acc -= b.Volume
			}
		}
		out[i] = acc
	}
	return out
}

func macdCrossState(closes []float64, fast, slow, sig int) []float64 {
	ef := ema(closes, fast)
	es := ema(closes, slow)
	n := len(closes)
	dif := make([]float64, n)
	for i := range closes {
		dif[i] = ef[i] - es[i]
	}
	dea := ema(dif, sig)
	w := make([]float64, n)
	state := 0.0
	warm := slow + sig
	for i := warm; i < n; i++ {
		if i > warm {
			up := dif[i] > dea[i] && dif[i-1] <= dea[i-1]
			dn := dif[i] < dea[i] && dif[i-1] >= dea[i-1]
			if up {
				state = 1
			} else if dn {
				state = 0
			}
		}
		w[i] = state
	}
	return w
}

func rsiSeries(closes []float64, n int) []float64 {
	out := make([]float64, len(closes))
	for i := range out {
		out[i] = math.NaN()
	}
	if n < 1 || len(closes) <= n {
		return out
	}
	gain, loss := 0.0, 0.0
	for i := 1; i <= n; i++ {
		d := closes[i] - closes[i-1]
		if d > 0 {
			gain += d
		} else {
			loss -= d
		}
	}
	gain /= float64(n)
	loss /= float64(n)
	calc := func() float64 {
		if loss == 0 {
			if gain == 0 {
				return 50
			}
			return 100
		}
		rs := gain / loss
		return 100 - 100/(1+rs)
	}
	out[n] = calc()
	for i := n + 1; i < len(closes); i++ {
		d := closes[i] - closes[i-1]
		if d > 0 {
			gain = (gain*float64(n-1) + d) / float64(n)
			loss = loss * float64(n-1) / float64(n)
		} else {
			gain = gain * float64(n-1) / float64(n)
			loss = (loss*float64(n-1) - d) / float64(n)
		}
		out[i] = calc()
	}
	return out
}

func kdjSeries(bars []Bar, n, m1, m2 int) (k, d []float64) {
	k = make([]float64, len(bars))
	d = make([]float64, len(bars))
	for i := range k {
		k[i], d[i] = math.NaN(), math.NaN()
	}
	if n < 2 || len(bars) < n {
		return
	}
	pk, pd := 50.0, 50.0
	for i := 0; i < len(bars); i++ {
		if i < n-1 {
			continue
		}
		hh, ll := bars[i].High, bars[i].Low
		for j := i - n + 1; j < i; j++ {
			if bars[j].High > hh {
				hh = bars[j].High
			}
			if bars[j].Low < ll {
				ll = bars[j].Low
			}
		}
		rsv := 50.0
		if hh > ll {
			rsv = (bars[i].Close - ll) / (hh - ll) * 100
		}
		pk = (float64(m1-1)*pk + rsv) / float64(m1)
		pd = (float64(m2-1)*pd + pk) / float64(m2)
		k[i], d[i] = pk, pd
	}
	return
}

func wrSeries(bars []Bar, n int) []float64 {
	out := make([]float64, len(bars))
	for i := range out {
		out[i] = math.NaN()
	}
	for i := n - 1; i < len(bars); i++ {
		hh, ll := bars[i].High, bars[i].Low
		for j := i - n + 1; j < i; j++ {
			if bars[j].High > hh {
				hh = bars[j].High
			}
			if bars[j].Low < ll {
				ll = bars[j].Low
			}
		}
		if hh > ll {
			out[i] = (hh - bars[i].Close) / (hh - ll) * -100
		}
	}
	return out
}

func stochRSISeries(closes []float64, rsiN, stochN, smooth int) (k, d []float64) {
	r := rsiSeries(closes, rsiN)
	st := make([]float64, len(closes))
	for i := range st {
		st[i] = math.NaN()
	}
	for i := rsiN + stochN; i < len(closes); i++ {
		mn, mx := math.Inf(1), math.Inf(-1)
		ok := true
		for j := i - stochN + 1; j <= i; j++ {
			if math.IsNaN(r[j]) {
				ok = false
				break
			}
			if r[j] < mn {
				mn = r[j]
			}
			if r[j] > mx {
				mx = r[j]
			}
		}
		if ok {
			if mx > mn {
				st[i] = (r[i] - mn) / (mx - mn) * 100
			} else {
				st[i] = 50
			}
		}
	}
	k = smaVals(st, smooth)
	d = smaVals(k, smooth)
	return
}

func dmiSeries(bars []Bar, n int) (pdi, mdi, adx []float64) {
	ln := len(bars)
	pdi = make([]float64, ln)
	mdi = make([]float64, ln)
	adx = make([]float64, ln)
	for i := range pdi {
		pdi[i], mdi[i], adx[i] = math.NaN(), math.NaN(), math.NaN()
	}
	if ln <= n+1 {
		return
	}
	tr := make([]float64, ln)
	pdm := make([]float64, ln)
	mdm := make([]float64, ln)
	for i := 1; i < ln; i++ {
		up := bars[i].High - bars[i-1].High
		dn := bars[i-1].Low - bars[i].Low
		if up > dn && up > 0 {
			pdm[i] = up
		}
		if dn > up && dn > 0 {
			mdm[i] = dn
		}
		pc := bars[i-1].Close
		tr[i] = math.Max(bars[i].High-bars[i].Low, math.Max(math.Abs(bars[i].High-pc), math.Abs(bars[i].Low-pc)))
	}
	str, spdm, smdm := 0.0, 0.0, 0.0
	for i := 1; i <= n; i++ {
		str += tr[i]
		spdm += pdm[i]
		smdm += mdm[i]
	}
	dx := make([]float64, ln)
	for i := range dx {
		dx[i] = math.NaN()
	}
	calc := func(i int) {
		if str <= 0 {
			return
		}
		pdi[i] = 100 * spdm / str
		mdi[i] = 100 * smdm / str
		sum := pdi[i] + mdi[i]
		if sum > 0 {
			dx[i] = 100 * math.Abs(pdi[i]-mdi[i]) / sum
		}
	}
	calc(n)
	for i := n + 1; i < ln; i++ {
		str = str - str/float64(n) + tr[i]
		spdm = spdm - spdm/float64(n) + pdm[i]
		smdm = smdm - smdm/float64(n) + mdm[i]
		calc(i)
	}
	sum := 0.0
	cnt := 0
	for i := n + 1; i < ln; i++ {
		if !math.IsNaN(dx[i]) {
			if cnt < n {
				sum += dx[i]
				cnt++
				if cnt == n {
					adx[i] = sum / float64(n)
				}
			} else {
				adx[i] = (adx[i-1]*float64(n-1) + dx[i]) / float64(n)
			}
		}
	}
	return
}

func cciSeries(bars []Bar, n int) []float64 {
	out := make([]float64, len(bars))
	for i := range out {
		out[i] = math.NaN()
	}
	tp := make([]float64, len(bars))
	for i, b := range bars {
		tp[i] = (b.High + b.Low + b.Close) / 3
	}
	ma := smaVals(tp, n)
	for i := n - 1; i < len(bars); i++ {
		if math.IsNaN(ma[i]) {
			continue
		}
		md := 0.0
		for j := i - n + 1; j <= i; j++ {
			md += math.Abs(tp[j] - ma[i])
		}
		md /= float64(n)
		if md > 0 {
			out[i] = (tp[i] - ma[i]) / (0.015 * md)
		} else {
			out[i] = 0
		}
	}
	return out
}

// TechNeighbors 返回同规则、只改动一个参数的最邻近候选（下一档/上一档），
// 与 TechGrid 的网格严格对齐；用于页面参数稳健性与 walk-forward 邻域门槛。
func TechNeighbors(p TechParams) []TechParams {
	all := TechGrid()
	out := []TechParams{p}
	// 每个维度找最近的下档与上档（其余维度必须相等）
	best := func(getCur func(q TechParams) float64, sameOthers func(q TechParams) bool) (lo, hi *TechParams) {
		cur := getCur(p)
		for i := range all {
			q := all[i]
			if q.Rule != p.Rule || !sameOthers(q) {
				continue
			}
			v := getCur(q)
			if v == cur {
				continue
			}
			if v < cur {
				if lo == nil || v > getCur(*lo) {
					qq := q
					lo = &qq
				}
			} else {
				if hi == nil || v < getCur(*hi) {
					qq := q
					hi = &qq
				}
			}
		}
		return
	}
	addBest := func(lo, hi *TechParams) {
		if lo != nil {
			out = append(out, *lo)
		}
		if hi != nil {
			out = append(out, *hi)
		}
	}
	getA := func(q TechParams) float64 { return float64(q.A) }
	getB := func(q TechParams) float64 { return float64(q.B) }
	getC := func(q TechParams) float64 { return q.C }
	getD := func(q TechParams) float64 { return q.D }
	eqB := func(q TechParams) bool { return q.B == p.B }
	eqA := func(q TechParams) bool { return q.A == p.A }
	eqC := func(q TechParams) bool { return math.Abs(q.C-p.C) < 1e-9 }
	eqD := func(q TechParams) bool { return math.Abs(q.D-p.D) < 1e-9 }
	// A：B/C/D 相同
	lo, hi := best(getA, func(q TechParams) bool { return eqB(q) && eqC(q) && eqD(q) })
	addBest(lo, hi)
	// B：A/C/D 相同
	if p.B != 0 {
		lo, hi = best(getB, func(q TechParams) bool { return eqA(q) && eqC(q) && eqD(q) })
		addBest(lo, hi)
	}
	// C：A/B/D 相同
	if p.C != 0 {
		lo, hi = best(getC, func(q TechParams) bool { return eqA(q) && eqB(q) && eqD(q) })
		addBest(lo, hi)
	}
	// D：A/B/C 相同
	if p.D != 0 {
		lo, hi = best(getD, func(q TechParams) bool { return eqA(q) && eqB(q) && eqC(q) })
		addBest(lo, hi)
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// TechGrid 技术指标策略的搜索网格（供 cmd/strategysearch 与 cmd/walkforward 共用）。
func TechGrid() []TechParams {
	var out []TechParams
	add := func(p TechParams) { out = append(out, p) }
	for _, a := range []int{10, 15, 20, 30, 40} {
		for _, c := range []float64{1.5, 2.0, 2.5} {
			add(TechParams{Rule: "boll_break", A: a, C: c})
			add(TechParams{Rule: "boll_mr", A: a, C: c})
		}
	}
	for _, a := range []int{5, 10, 20, 30, 50, 60, 100, 120, 200} {
		add(TechParams{Rule: "ema", A: a})
	}
	for _, c := range []float64{0.01, 0.02, 0.03} {
		for _, d := range []float64{0.1, 0.2, 0.3} {
			add(TechParams{Rule: "sar", A: 2, C: c, D: d})
		}
	}
	for _, a := range []int{7, 10, 14, 20} {
		for _, c := range []float64{2, 2.5, 3, 3.5} {
			add(TechParams{Rule: "supertrend", A: a, C: c})
		}
	}
	for _, a := range []int{5, 10, 20, 30, 60} {
		add(TechParams{Rule: "vwap", A: a})
		add(TechParams{Rule: "avl", A: a})
		add(TechParams{Rule: "obv", A: a})
	}
	for _, a := range []int{10, 20, 30, 50} {
		for _, b := range []int{5, 10, 20, 30} {
			for _, c := range []float64{0.8, 1.0, 1.2, 1.5, 2.0} {
				add(TechParams{Rule: "vol", A: a, B: b, C: c})
			}
		}
	}
	for _, m := range [][3]int{{5, 20, 5}, {6, 20, 5}, {8, 20, 5}, {10, 20, 5}, {5, 10, 3}, {6, 12, 4}, {8, 21, 5}, {12, 26, 9}, {10, 30, 5}, {6, 20, 8}, {5, 15, 3}, {4, 12, 4}, {7, 21, 5}} {
		add(TechParams{Rule: "macd", A: m[0], B: m[1], C: float64(m[2])})
	}
	for _, a := range []int{2, 3, 6, 9, 14, 21} {
		for _, cd := range [][2]float64{{20, 80}, {30, 70}, {35, 65}, {40, 60}, {25, 75}} {
			add(TechParams{Rule: "rsi", A: a, C: cd[0], D: cd[1]})
		}
	}
	for _, a := range []int{6, 9, 14, 21} {
		for _, c := range []float64{45, 50, 55} {
			add(TechParams{Rule: "rsi_trend", A: a, C: c})
		}
	}
	for _, a := range []int{9, 14, 19, 30} {
		add(TechParams{Rule: "kdj", A: a, B: 3, C: 3})
	}
	for _, a := range []int{6, 10, 14, 20, 30} {
		for _, cd := range [][2]float64{{-80, -20}, {-85, -15}, {-90, -10}, {-75, -25}} {
			add(TechParams{Rule: "wr", A: a, C: cd[0], D: cd[1]})
		}
	}
	for _, a := range []int{6, 14, 21} {
		for _, b := range []int{6, 14, 21} {
			for _, c := range []float64{3, 5} {
				add(TechParams{Rule: "stochrsi", A: a, B: b, C: c})
			}
		}
	}
	for _, a := range []int{10, 14, 20, 30} {
		for _, c := range []float64{15, 20, 25, 30} {
			add(TechParams{Rule: "dmi", A: a, C: c})
		}
	}
	for _, a := range []int{5, 10, 12, 20, 30, 60} {
		add(TechParams{Rule: "mtm", A: a})
	}
	for _, a := range []int{10, 20, 30, 50} {
		for _, b := range []int{10, 14, 20} {
			for _, c := range []float64{2, 2.5, 3, 4} {
				add(TechParams{Rule: "atr", A: a, B: b, C: c})
			}
		}
	}
	for _, a := range []int{10, 14, 20, 30} {
		for _, cd := range [][2]float64{{-100, 100}, {-150, 150}, {-200, 200}, {-80, 80}} {
			add(TechParams{Rule: "cci", A: a, C: cd[0], D: cd[1]})
		}
		for _, c := range []float64{0, 100} {
			add(TechParams{Rule: "cci_trend", A: a, C: c})
		}
	}
	return out
}
