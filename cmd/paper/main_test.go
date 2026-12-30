package main

import (
	"math"
	"testing"

	"quantgoapp/internal/quant"
)

func TestApplyCorporateActions(t *testing.T) {
	l := &Ledger{
		Cash:      1000,
		Positions: map[string]int{"512690": 2000},
	}
	raw := quant.RawData{HFQ: map[string][]quant.HFQEvent{
		// 旧事件不应重复入账
		"512690": {
			{Date: "2021-05-17", S: 2, U: 0},
			{Date: "2021-12-31", S: 2, U: 0.35},
			{Date: "2022-06-10", S: 2, U: 0.45}, // 新分红 0.10/股
			{Date: "2022-07-01", S: 4, U: 0.45}, // 1→2 拆分
			{Date: "2022-08-01", S: 4, U: 0.45}, // 无变化
		},
	}}
	logs := applyCorporateActions(l, raw, "2022-01-01", "2022-07-15")
	if len(logs) != 2 {
		t.Fatalf("logs=%d want 2: %+v", len(logs), logs)
	}
	// 2022-06-10：2000 股 × 0.10 = 200 元
	if logs[0].Date != "2022-06-10" || math.Abs(logs[0].Cash-200) > 1e-9 || logs[0].SharesAfter != 2000 {
		t.Errorf("分红入账错误：%+v", logs[0])
	}
	// 2022-07-01：1→2 拆分，2000 → 4000 股，无现金
	if logs[1].Date != "2022-07-01" || logs[1].SharesAfter != 4000 || logs[1].Cash != 0 {
		t.Errorf("份额折算错误：%+v", logs[1])
	}
	if math.Abs(l.Cash-1200) > 1e-9 {
		t.Errorf("cash=%v want 1200", l.Cash)
	}
	if l.Positions["512690"] != 4000 {
		t.Errorf("shares=%d want 4000", l.Positions["512690"])
	}
	// 再跑一次区间不重叠，不应重复入账
	if got := applyCorporateActions(l, raw, "2022-07-15", "2022-09-01"); len(got) != 0 {
		t.Errorf("不应重复入账：%+v", got)
	}
}
