package quant

import (
	"fmt"
	"math"
)

// MAParams 单均线趋势过滤参数。
//
// 规则（日线收盘计算，次日开盘执行）：收盘 > SMA(N)×(1+Hyst) → 持有；
// 收盘 < SMA(N)×(1-Hyst) → 空仓；中间保持原状态。初始状态为持有。
type MAParams struct {
	N    int
	Hyst float64
}

// DefaultMA 默认 20 日均线、±1% 滞回。
var DefaultMA = MAParams{N: 20, Hyst: 0.01}

// Validate 校验参数。
func (p MAParams) Validate() error {
	if p.N < 2 {
		return fmt.Errorf("MA 窗口必须 >= 2：%d", p.N)
	}
	if p.Hyst < 0 || p.Hyst > 0.2 {
		return fmt.Errorf("MA 滞回带应在 [0,0.2]：%v", p.Hyst)
	}
	return nil
}

// MATrendWeights 收盘对 SMA(N) 的趋势过滤，输出 0/1 目标仓位。
func MATrendWeights(bars []Bar, p MAParams) ([]float64, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	n := len(bars)
	if n == 0 {
		return nil, fmt.Errorf("bars 为空")
	}
	for i, b := range bars {
		if b.Close <= 0 || math.IsNaN(b.Close) || math.IsInf(b.Close, 0) {
			return nil, fmt.Errorf("bars[%d].Close=%v 非法", i, b.Close)
		}
	}
	ma := smaSeriesClose(bars, p.N)
	w := make([]float64, n)
	state := 1.0
	for i := 0; i < n; i++ {
		if !math.IsNaN(ma[i]) {
			if bars[i].Close < ma[i]*(1-p.Hyst) {
				state = 0
			} else if bars[i].Close > ma[i]*(1+p.Hyst) {
				state = 1
			}
		}
		w[i] = state
	}
	return w, nil
}

// DualMAParams 双 EMA 趋势参数：EMA(Fast) > EMA(Slow) 持有，否则空仓。
type DualMAParams struct {
	Fast int
	Slow int
}

// DefaultDualMA 默认 EMA10 / EMA30。
var DefaultDualMA = DualMAParams{Fast: 10, Slow: 30}

// Validate 校验参数。
func (p DualMAParams) Validate() error {
	if p.Fast < 1 || p.Slow < 1 {
		return fmt.Errorf("双均线参数必须为正：%+v", p)
	}
	if p.Fast >= p.Slow {
		return fmt.Errorf("双均线 fast(%d) 必须小于 slow(%d)", p.Fast, p.Slow)
	}
	return nil
}

// DualMAWeights 双 EMA 趋势信号，输出 0/1 目标仓位（初始持有）。
func DualMAWeights(closes []float64, p DualMAParams) ([]float64, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if len(closes) == 0 {
		return nil, fmt.Errorf("closes 为空")
	}
	for i, c := range closes {
		if math.IsNaN(c) || math.IsInf(c, 0) || c <= 0 {
			return nil, fmt.Errorf("closes[%d]=%v 非法", i, c)
		}
	}
	f := ema(closes, p.Fast)
	s := ema(closes, p.Slow)
	w := make([]float64, len(closes))
	state := 1.0
	for i := range closes {
		if f[i] > s[i] {
			state = 1
		} else if f[i] < s[i] {
			state = 0
		}
		w[i] = state
	}
	return w, nil
}

// smaSeriesClose 收盘价的简单均线；不足窗口为 NaN。
func smaSeriesClose(bars []Bar, n int) []float64 {
	out := make([]float64, len(bars))
	for i := range out {
		out[i] = math.NaN()
	}
	if n < 1 || len(bars) < n {
		return out
	}
	s := 0.0
	for i, b := range bars {
		s += b.Close
		if i >= n {
			s -= bars[i-n].Close
		}
		if i >= n-1 {
			out[i] = s / float64(n)
		}
	}
	return out
}
