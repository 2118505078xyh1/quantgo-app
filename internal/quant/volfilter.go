package quant

import (
	"fmt"
	"math"
)

// VolFilter 已实现波动率过滤：N 日年化波动率超过 MaxVol 时不持仓。
//
// 白酒 512690 长期处在高波动的下跌段，单纯 MACD 会在这些路段反复进场；
// 用「已实现波动率」做一道闸门，只在中低波动的趋势段持仓。
type VolFilter struct {
	N      int
	MaxVol float64
}

// DefaultVolFilter 默认 20 日年化波动率 < 32%。
var DefaultVolFilter = VolFilter{N: 20, MaxVol: 0.32}

// Validate 校验参数。
func (v VolFilter) Validate() error {
	if v.N < 2 {
		return fmt.Errorf("波动率窗口必须 >= 2：%d", v.N)
	}
	if !(v.MaxVol > 0 && v.MaxVol < 5) {
		return fmt.Errorf("波动率阈值非法：%v", v.MaxVol)
	}
	return nil
}

// RealizedVol 第 i 根收盘时的年化已实现波动率（N 日简单收益的样本标准差 × √244）。
// 数据不足时返回 NaN。
func RealizedVol(closes []float64, i, n int) float64 {
	if n < 2 || i < n || i >= len(closes) {
		return math.NaN()
	}
	mean := 0.0
	for j := i - n + 1; j <= i; j++ {
		if closes[j-1] <= 0 {
			return math.NaN()
		}
		mean += closes[j]/closes[j-1] - 1
	}
	mean /= float64(n)
	ss := 0.0
	for j := i - n + 1; j <= i; j++ {
		d := closes[j]/closes[j-1] - 1 - mean
		ss += d * d
	}
	return math.Sqrt(ss/float64(n-1)) * math.Sqrt(244)
}

// MACD0VolWeights MACD0 择时叠加波动率过滤。
//
// MACD0 状态机不变（金叉且 DIF>0 入场，死叉离场），只在「持仓」时多一道
// 闸门：当日已实现波动率高于阈值则空仓，回落到阈值以内自动恢复持仓。
// 波动率与 MACD 一样只用当日收盘及以前的数据，次日开盘执行。
func MACD0VolWeights(closes []float64, p Params, vf VolFilter) ([]float64, error) {
	if err := vf.Validate(); err != nil {
		return nil, err
	}
	base, err := MACD0Weights(closes, p)
	if err != nil {
		return nil, err
	}
	out := make([]float64, len(base))
	for i := range base {
		if base[i] <= 0 {
			continue
		}
		if v := RealizedVol(closes, i, vf.N); !math.IsNaN(v) && v > vf.MaxVol {
			continue
		}
		out[i] = 1
	}
	return out, nil
}
