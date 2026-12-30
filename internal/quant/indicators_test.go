package quant

import (
	"math"
	"testing"
)

func TestTechWeightsBasic(t *testing.T) {
	// 合成一段有涨跌起伏的日线（300 根）
	bars := make([]Bar, 300)
	closes := make([]float64, 300)
	price := 10.0
	for i := 0; i < len(bars); i++ {
		price *= 1 + 0.012*math.Sin(float64(i)/9) + 0.0008
		o := price * (1 + 0.01*math.Sin(float64(i)/5))
		h := math.Max(o, price) * 1.01
		l := math.Min(o, price) * 0.99
		d := "2024-01-01"
		bars[i] = Bar{Date: d, Open: o, High: h, Low: l, Close: price, Volume: 1e6 * (1 + 0.5*math.Abs(math.Sin(float64(i)/7)))}
		closes[i] = price
	}
	cases := []TechParams{
		{Rule: "boll_break", A: 20, C: 2},
		{Rule: "boll_mr", A: 20, C: 2},
		{Rule: "ema", A: 20},
		{Rule: "sar", A: 2, C: 0.02, D: 0.2},
		{Rule: "supertrend", A: 10, C: 3},
		{Rule: "vwap", A: 20},
		{Rule: "vol", A: 20, B: 20, C: 1.0},
		{Rule: "avl", A: 20},
		{Rule: "macd", A: 5, B: 20, C: 5},
		{Rule: "rsi", A: 14, C: 30, D: 70},
		{Rule: "rsi_trend", A: 14, C: 50},
		{Rule: "kdj", A: 9, B: 3, C: 3},
		{Rule: "obv", A: 20},
		{Rule: "wr", A: 14, C: -80, D: -20},
		{Rule: "stochrsi", A: 14, B: 14, C: 3},
		{Rule: "dmi", A: 14, C: 20},
		{Rule: "mtm", A: 12},
		{Rule: "atr", A: 20, B: 14, C: 3},
		{Rule: "cci", A: 20, C: -100, D: 100},
		{Rule: "cci_trend", A: 20, C: 0},
	}
	for _, p := range cases {
		w, err := TechWeights(bars, closes, p)
		if err != nil {
			t.Fatalf("%s: %v", p.Rule, err)
		}
		if len(w) != len(bars) {
			t.Fatalf("%s 长度=%d", p.Rule, len(w))
		}
		for i, v := range w {
			if v != 0 && v != 1 {
				t.Fatalf("%s w[%d]=%v", p.Rule, i, v)
			}
		}
		name, short, label := TechLabel(p)
		if name == "" || short == "" || label == "" {
			t.Errorf("%s 标签为空", p.Rule)
		}
	}
}
