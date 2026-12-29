package quant

import (
	"fmt"
	"math"
)

// Params MACD 参数。
type Params struct {
	Fast   int
	Slow   int
	Signal int
}

// DefaultParams A 股常用短线 MACD(5,20,5)。
var DefaultParams = Params{Fast: 5, Slow: 20, Signal: 5}

// Validate 校验参数。
func (p Params) Validate() error {
	if p.Fast < 1 || p.Slow < 1 || p.Signal < 1 {
		return fmt.Errorf("MACD 参数必须为正：%+v", p)
	}
	if p.Fast >= p.Slow {
		return fmt.Errorf("MACD fast(%d) 必须小于 slow(%d)", p.Fast, p.Slow)
	}
	return nil
}

func ema(vals []float64, n int) []float64 {
	out := make([]float64, len(vals))
	k := 2.0 / float64(n+1)
	e := vals[0]
	for i, v := range vals {
		if i == 0 {
			e = v
		} else {
			e = v*k + e*(1-k)
		}
		out[i] = e
	}
	return out
}

// MACD0Weights 零轴过滤 MACD 趋势信号（0=空仓，1=满仓做多）。
//
// 前 slow+signal 根为预热期输出 0；之后从空仓开始：DIF 上穿 DEA 且 DIF>0 → 1，
// DIF 下穿 DEA → 0，其余保持。
func MACD0Weights(closes []float64, p Params) ([]float64, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	n := len(closes)
	if n == 0 {
		return nil, fmt.Errorf("closes 为空")
	}
	for i, c := range closes {
		if math.IsNaN(c) || math.IsInf(c, 0) || c <= 0 {
			return nil, fmt.Errorf("closes[%d]=%v 非法", i, c)
		}
	}
	ef := ema(closes, p.Fast)
	es := ema(closes, p.Slow)
	dif := make([]float64, n)
	for i := range closes {
		dif[i] = ef[i] - es[i]
	}
	dea := ema(dif, p.Signal)
	w := make([]float64, n)
	warmup := p.Slow + p.Signal
	if warmup >= n {
		return w, nil
	}
	state := 0.0
	for i := warmup; i < n; i++ {
		if i > warmup {
			up := dif[i] > dea[i] && dif[i-1] <= dea[i-1]
			dn := dif[i] < dea[i] && dif[i-1] >= dea[i-1]
			if up && dif[i] > 0 {
				state = 1
			} else if dn {
				state = 0
			}
		}
		w[i] = state
	}
	return w, nil
}
