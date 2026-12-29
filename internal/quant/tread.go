package quant

import (
	"fmt"
	"math"
)

// TREADParams 突破 + 趋势过滤 + 移动止损策略参数。
//
// 规则（日线收盘计算，次日开盘执行）：
//   - 入场：收盘 > 过去 EntryN 日最高价，且收盘 > MaN 日均线；
//   - 离场：收盘 < 持仓期最高收盘 × (1 - TrailPct)；
//   - 离场后重新满足入场条件可再买回；其余时间空仓。
//
// 该策略用于趋势型标的（纳指 513100）：在确认的上升趋势里参与突破，
// 用移动止损砍掉回撤，避免在下跌趋势里反复抄底。
type TREADParams struct {
	EntryN   int
	TrailPct float64
	MaN      int
}

// DefaultTREAD 默认参数：15 日新高突破 + 收盘 > 50 日均线 + 4% 移动止损。
var DefaultTREAD = TREADParams{EntryN: 15, TrailPct: 0.04, MaN: 50}

// Validate 校验参数。
func (p TREADParams) Validate() error {
	if p.EntryN < 2 || p.MaN < 0 {
		return fmt.Errorf("TREAD 参数非法：%+v", p)
	}
	if !(p.TrailPct > 0 && p.TrailPct < 1) {
		return fmt.Errorf("TREAD TrailPct 必须在 (0,1)：%v", p.TrailPct)
	}
	return nil
}

// TREADWeights 计算目标仓位 0/1，长度与 bars 相同。
func TREADWeights(bars []Bar, p TREADParams) ([]float64, error) {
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
	ma := make([]float64, n)
	if p.MaN > 0 {
		sum := 0.0
		for i, b := range bars {
			sum += b.Close
			if i >= p.MaN {
				sum -= bars[i-p.MaN].Close
			}
			if i >= p.MaN-1 {
				ma[i] = sum / float64(p.MaN)
			}
		}
	}
	w := make([]float64, n)
	start := p.EntryN
	if p.MaN > start {
		start = p.MaN
	}
	state := 0.0
	peak := 0.0
	for i := 0; i < n; i++ {
		if i >= start {
			if state == 0 {
				hh := bars[i-p.EntryN].High
				for j := i - p.EntryN + 1; j < i; j++ {
					if bars[j].High > hh {
						hh = bars[j].High
					}
				}
				if bars[i].Close > hh && (p.MaN == 0 || bars[i].Close > ma[i]) {
					state = 1
					peak = bars[i].Close
				}
			} else {
				if bars[i].Close > peak {
					peak = bars[i].Close
				}
				if bars[i].Close < peak*(1-p.TrailPct) {
					state = 0
					peak = 0
				}
			}
		}
		w[i] = state
	}
	return w, nil
}
