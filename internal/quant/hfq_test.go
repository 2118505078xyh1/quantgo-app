package quant

import (
	"math"
	"testing"
)

func TestParseHFQText(t *testing.T) {
	body := `/*hfq*/var sh510300hfq={"total":3,"data":[` +
		`{"d":"2026-01-19", "f":"1", "s":"1.0000000000000000", "u":"0.8800000000"},` +
		`{"d":"1900-01-01", "f":"1", "s":"1", "u":"0"},` +
		`{"d":"2024-01-18", "f":"1", "s":"1", "u":"0.669"}]};`
	evs, err := ParseHFQText(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("len=%d, want 2", len(evs))
	}
	if evs[0].Date != "2024-01-18" || evs[1].Date != "2026-01-19" {
		t.Errorf("未按日期升序或未过滤 1900：%+v", evs)
	}
	if math.Abs(evs[1].U-0.88) > 1e-9 || evs[1].S != 1 {
		t.Errorf("字符串数值解析错误：%+v", evs[1])
	}
	if _, err := ParseHFQText("not json"); err == nil {
		t.Error("非法响应应报错")
	}
	if _, err := ParseHFQText(""); err == nil {
		t.Error("空响应应报错")
	}
}

func TestActionsFromHFQ(t *testing.T) {
	bars := []Bar{
		{Date: "2021-05-17", Close: 2.0},
		{Date: "2021-12-30", Close: 1.40},
		{Date: "2021-12-31", Close: 0.965},
	}
	events := []HFQEvent{
		{Date: "2021-05-17", S: 2, U: 0},
		{Date: "2021-12-31", S: 2, U: 0.35},
	}
	acts := ActionsFromHFQ(bars, events)
	if len(acts) != 2 {
		t.Fatalf("len=%d, want 2", len(acts))
	}
	if acts[0].Before != "2021-05-17" || math.Abs(acts[0].Factor-0.5) > 1e-9 {
		t.Errorf("拆分因子错误：%+v", acts[0])
	}
	wantDiv := 0.965 / (0.965 + 0.35)
	if acts[1].Before != "2021-12-31" || math.Abs(acts[1].Factor-wantDiv) > 1e-9 {
		t.Errorf("分红因子错误：%+v want %v", acts[1], wantDiv)
	}
	adj := AdjustDaily(bars, acts)
	// 除权除息日当日不调整；之前的 bar 依次乘以之后各次事件因子。
	if math.Abs(adj[0].Close-2.0*wantDiv) > 1e-9 {
		t.Errorf("前复权价格错误：%+v", adj[0])
	}
	if math.Abs(adj[1].Close-1.40*wantDiv) > 1e-9 {
		t.Errorf("除息日前一日应乘分红因子：%+v", adj[1])
	}
	if math.Abs(adj[2].Close-0.965) > 1e-9 {
		t.Errorf("最新 bar 不应被复权：%+v", adj[2])
	}
}

func TestAssetActionsPrefersDynamicHFQ(t *testing.T) {
	a := Asset{Code: "X", Actions: []Action{{Before: "2020-01-02", Factor: 0.5}}}
	bars := []Bar{{Date: "2020-01-02", Close: 10}, {Date: "2026-01-19", Close: 4}}
	raw := RawData{
		Daily: map[string][]Bar{"X": bars},
		HFQ:   map[string][]HFQEvent{"X": {{Date: "2026-01-19", S: 1, U: 1.0}}},
	}
	acts := AssetActions(a, raw)
	if len(acts) != 1 || acts[0].Before != "2026-01-19" {
		t.Fatalf("应优先使用动态 hfq：%+v", acts)
	}
	want := 4.0 / 5.0
	if math.Abs(acts[0].Factor-want) > 1e-9 {
		t.Errorf("动态因子错误：%v want %v", acts[0].Factor, want)
	}
	// 无动态数据时回退到静态 Actions
	raw.HFQ = nil
	if got := AssetActions(a, raw); len(got) != 1 || got[0].Factor != 0.5 {
		t.Errorf("回退静态 Actions 失败：%+v", got)
	}
}
