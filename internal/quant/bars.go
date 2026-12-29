// Package quant 双 ETF 研究内核（纯 Go，不依赖 NSGo/UI，可单独测试）：
// 新浪日线/分钟线抓取解析、前复权、MACD0 信号、撮合回测、绩效与快照。
package quant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Action 公司行为（前复权）：日期 Before 之前的价格乘 Factor。
type Action struct {
	Before string
	Factor float64
}

// ResearchStart 统一回测起点：指标仍用更早的数据预热，净值只从这一天之后计算。
const ResearchStart = "2020-01-02"

// Asset 一只研究标的。
type Asset struct {
	Code         string
	Name         string
	Kind         string
	Index        string
	T1           bool
	Strategy     string // "tread" / "macd0vol" / "macd0" / "ma" / "dualma" / "hold"
	Actions      []Action
	MinuteScales []int
	// Sleeve 风险预算分组："core" 主攻腿 / "satellite" 分散腿。
	Sleeve string
	// 策略参数（nil = 用该策略默认值）；每只标的按网格搜索选定最强参数。
	Tread  *TREADParams
	MACD   *Params
	Vol    *VolFilter
	MA     *MAParams
	DualMA *DualMAParams
}

// effectiveTread 返回该标的的 TREAD 参数。
func (a Asset) effectiveTread() TREADParams {
	if a.Tread != nil {
		return *a.Tread
	}
	return DefaultTREAD
}

// effectiveMACD 返回该标的的 MACD 参数。
func (a Asset) effectiveMACD() Params {
	if a.MACD != nil {
		return *a.MACD
	}
	return DefaultParams
}

// effectiveVol 返回该标的的波动率闸门参数。
func (a Asset) effectiveVol() VolFilter {
	if a.Vol != nil {
		return *a.Vol
	}
	return DefaultVolFilter
}

// effectiveMA 返回该标的的单均线参数。
func (a Asset) effectiveMA() MAParams {
	if a.MA != nil {
		return *a.MA
	}
	return DefaultMA
}

// effectiveDualMA 返回该标的的双 EMA 参数。
func (a Asset) effectiveDualMA() DualMAParams {
	if a.DualMA != nil {
		return *a.DualMA
	}
	return DefaultDualMA
}

// 风险预算分组（Layer 3 资金分配用）。
const (
	SleeveCore      = "core"
	SleeveSatellite = "satellite"
)

// Assets 研究池：两条主攻腿（纳指、白酒）+ 十一条分散腿。
//
// 公司行为来自新浪 hfq.js（前复权 = 事件前价格乘以因子）：
//   - 513100：2022-01-14 份额 1→5（拆分），此前 × 0.2；
//   - 512690：2021-05-17 份额 1→2（拆分），此前 × 0.5；
//     2021-12-31 每份分红 0.35 元（除息日收盘 0.965），此前 × 0.965/(0.965+0.35)；
//   - 513500：2022-03-30 份额 1→2（拆分），此前 × 0.5；
//   - 512890：2021-10-25 份额 1→2（拆分），此前 × 0.5；
//   - 512910：2023-11-06/12-04/12-20 三次分红（累计 0.1398 元），
//     按除息日收盘 P 折算：此前 × P/(P+当次分红)（P = 1.018 / 0.912 / 0.833）。
//
// 「小麦」没有对应的 A 股期货 ETF：用豆粕 ETF（159985，农产品期货）作为农产品腿替代；
// 粮食 ETF（159587 等）是粮食产业股票指数，且 2024-08 才上市，不满足 2020 起算。
var Assets = []Asset{
	{
		Code: "513100", Name: "纳指ETF国泰", Kind: "跨境ETF · T+0", Index: "纳斯达克100",
		T1: false, Strategy: "tread", Sleeve: SleeveCore,
		Tread:   &TREADParams{EntryN: 15, TrailPct: 0.04, MaN: 50},
		Actions: []Action{{Before: "2022-01-14", Factor: 0.2}},
	},
	{
		Code: "512690", Name: "酒ETF鹏华", Kind: "股票型ETF · T+1", Index: "中证酒指数",
		T1: true, Strategy: "macd0vol", Sleeve: SleeveCore,
		MACD: &Params{Fast: 5, Slow: 20, Signal: 5},
		Vol:  &VolFilter{N: 20, MaxVol: 0.32},
		Actions: []Action{
			{Before: "2021-05-17", Factor: 0.5},
			{Before: "2021-12-31", Factor: 0.965 / (0.965 + 0.35)},
		},
		MinuteScales: []int{60, 30},
	},
	{
		Code: "518880", Name: "黄金ETF华安", Kind: "商品ETF · T+0", Index: "上海金",
		T1: false, Strategy: "tread", Sleeve: SleeveSatellite,
		Tread: &TREADParams{EntryN: 8, TrailPct: 0.05, MaN: 50},
	},
	{
		Code: "161226", Name: "国投白银LOF", Kind: "商品LOF · T+1", Index: "白银期货",
		T1: true, Strategy: "tread", Sleeve: SleeveSatellite,
		Tread: &TREADParams{EntryN: 5, TrailPct: 0.06, MaN: 50},
	},
	{
		Code: "501018", Name: "南方原油LOF", Kind: "商品LOF · T+1", Index: "国际原油",
		T1: true, Strategy: "dualma", Sleeve: SleeveSatellite,
		DualMA: &DualMAParams{Fast: 15, Slow: 18},
	},
	{
		Code: "159985", Name: "豆粕ETF华夏", Kind: "商品ETF · T+0", Index: "豆粕期货（农产品替代）",
		T1: false, Strategy: "hold", Sleeve: SleeveSatellite,
	},
	{
		Code: "513500", Name: "标普500ETF博时", Kind: "跨境ETF · T+0", Index: "标普500",
		T1: false, Strategy: "tread", Sleeve: SleeveSatellite,
		Tread:   &TREADParams{EntryN: 12, TrailPct: 0.04, MaN: 0},
		Actions: []Action{{Before: "2022-03-30", Factor: 0.5}},
	},
	{
		Code: "512550", Name: "富时A50ETF嘉实", Kind: "股票型ETF · T+1", Index: "富时中国A50",
		T1: true, Strategy: "tread", Sleeve: SleeveSatellite,
		Tread: &TREADParams{EntryN: 20, TrailPct: 0.03, MaN: 50},
	},
	{
		Code: "513030", Name: "德国ETF华安", Kind: "跨境ETF · T+0", Index: "德国DAX",
		T1: false, Strategy: "tread", Sleeve: SleeveSatellite,
		Tread: &TREADParams{EntryN: 5, TrailPct: 0.10, MaN: 0},
	},
	{
		Code: "513520", Name: "日经ETF华夏", Kind: "跨境ETF · T+0", Index: "日经225",
		T1: false, Strategy: "tread", Sleeve: SleeveSatellite,
		Tread: &TREADParams{EntryN: 6, TrailPct: 0.08, MaN: 0},
	},
	{
		Code: "159920", Name: "恒生ETF华夏", Kind: "跨境ETF · T+0", Index: "恒生指数",
		T1: false, Strategy: "ma", Sleeve: SleeveSatellite,
		MA: &MAParams{N: 180, Hyst: 0},
	},
	{
		Code: "512910", Name: "A100ETF广发", Kind: "股票型ETF · T+1", Index: "中证A100",
		T1: true, Strategy: "ma", Sleeve: SleeveSatellite,
		MA: &MAParams{N: 200, Hyst: 0.05},
		Actions: []Action{
			{Before: "2023-11-06", Factor: 1.018 / (1.018 + 0.0492)},
			{Before: "2023-12-04", Factor: 0.912 / (0.912 + 0.0478)},
			{Before: "2023-12-20", Factor: 0.833 / (0.833 + 0.0428)},
		},
	},
	{
		Code: "512890", Name: "红利低波ETF华泰柏瑞", Kind: "股票型ETF · T+1", Index: "中证红利低波动",
		T1: true, Strategy: "hold", Sleeve: SleeveSatellite,
		Actions: []Action{{Before: "2021-10-25", Factor: 0.5}},
	},
}

// Symbols 代码 -> 新浪符号。
var Symbols = map[string]string{
	"513100": "sh513100", "512690": "sh512690",
	"518880": "sh518880", "161226": "sz161226", "501018": "sh501018",
	"159985": "sz159985", "513500": "sh513500", "512550": "sh512550",
	"513030": "sh513030", "513520": "sh513520", "159920": "sz159920",
	"512910": "sh512910", "512890": "sh512890",
}

// Bar 一根 K 线。Date 日线为 YYYY-MM-DD，分钟线为 YYYY-MM-DD HH:MM:SS。
type Bar struct {
	Date   string  `json:"date"`
	Open   float64 `json:"open"`
	High   float64 `json:"high"`
	Low    float64 `json:"low"`
	Close  float64 `json:"close"`
	Volume float64 `json:"volume"`
	Amount float64 `json:"amount,omitempty"`
}

// RawData 一次刷新拿到的全部原始数据（可直接 JSON 缓存）。
type RawData struct {
	FetchedAt string                      `json:"fetched_at"`
	Daily     map[string][]Bar            `json:"daily"`
	Minute    map[string]map[string][]Bar `json:"minute"`
}

type rawRow struct {
	Day    string `json:"day"`
	Open   string `json:"open"`
	High   string `json:"high"`
	Low    string `json:"low"`
	Close  string `json:"close"`
	Volume string `json:"volume"`
	Amount string `json:"amount"`
}

func parseFloatField(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	return v, nil
}

// ParseBars 解析新浪 getKLineData 的 JSONP 响应（日线 scale=240 或分钟线）。
func ParseBars(body string) ([]Bar, error) {
	start := strings.Index(body, "[")
	end := strings.LastIndex(body, "]")
	if start < 0 || end < start {
		return nil, fmt.Errorf("行情响应格式异常（无 JSON 数组）")
	}
	var rows []rawRow
	if err := json.Unmarshal([]byte(body[start:end+1]), &rows); err != nil {
		return nil, fmt.Errorf("行情 JSON 解析失败：%w", err)
	}
	out := make([]Bar, 0, len(rows))
	for i, r := range rows {
		day := strings.TrimSpace(r.Day)
		if day == "" {
			continue
		}
		o, err := parseFloatField(r.Open)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条 open 非法：%w", i, err)
		}
		h, err := parseFloatField(r.High)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条 high 非法：%w", i, err)
		}
		l, err := parseFloatField(r.Low)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条 low 非法：%w", i, err)
		}
		c, err := parseFloatField(r.Close)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条 close 非法：%w", i, err)
		}
		v, err := parseFloatField(r.Volume)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条 volume 非法：%w", i, err)
		}
		a, err := parseFloatField(r.Amount)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条 amount 非法：%w", i, err)
		}
		out = append(out, Bar{Date: day, Open: o, High: h, Low: l, Close: c, Volume: v, Amount: a})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	dedup := out[:0]
	for _, b := range out {
		if n := len(dedup); n > 0 && dedup[n-1].Date == b.Date {
			dedup[n-1] = b
			continue
		}
		dedup = append(dedup, b)
	}
	return dedup, nil
}

// FetchBars 抓新浪 K 线：symbol 如 sh512690；scale 240=日线、60/30=分钟线。
func FetchBars(ctx context.Context, client *http.Client, symbol string, scale, datalen int) ([]Bar, error) {
	u := fmt.Sprintf("https://quotes.sina.cn/cn/api/jsonp_v2.php/=/CN_MarketDataService.getKLineData?symbol=%s&scale=%d&ma=no&datalen=%d",
		symbol, scale, datalen)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 0 && resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return ParseBars(string(body))
}

// fetchBarsRetry 抓取失败时重试 3 次（Actions 里 13 只标的逐个抓，避免单次抖动毁掉整份快照）。
func fetchBarsRetry(ctx context.Context, client *http.Client, sym string, scale, datalen int) ([]Bar, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * 400 * time.Millisecond):
			}
		}
		bars, err := FetchBars(ctx, client, sym, scale, datalen)
		if err == nil && len(bars) > 0 {
			return bars, nil
		}
		if err == nil {
			err = fmt.Errorf("返回为空")
		}
		lastErr = err
	}
	return nil, lastErr
}

// FetchRaw 抓研究池全部标的的日线（各 1970 根）与有分钟配置标的的 60/30 分钟线。
func FetchRaw(ctx context.Context) (RawData, error) {
	client := &http.Client{Timeout: 25 * time.Second}
	raw := RawData{
		FetchedAt: time.Now().Format("2006-01-02 15:04:05"),
		Daily:     map[string][]Bar{},
		Minute:    map[string]map[string][]Bar{},
	}
	for _, a := range Assets {
		sym := Symbols[a.Code]
		daily, err := fetchBarsRetry(ctx, client, sym, 240, 1970)
		if err != nil {
			return RawData{}, fmt.Errorf("%s 日线抓取失败：%w", a.Code, err)
		}
		raw.Daily[a.Code] = daily
		for _, scale := range a.MinuteScales {
			mb, err := fetchBarsRetry(ctx, client, sym, scale, 1970)
			if err != nil {
				return RawData{}, fmt.Errorf("%s %d 分钟抓取失败：%w", a.Code, scale, err)
			}
			if raw.Minute[a.Code] == nil {
				raw.Minute[a.Code] = map[string][]Bar{}
			}
			raw.Minute[a.Code][strconv.Itoa(scale)] = mb
		}
	}
	return raw, nil
}

// AdjustDaily 按公司行为做前复权（不改原始切片）。
func AdjustDaily(bars []Bar, actions []Action) []Bar {
	out := make([]Bar, len(bars))
	for i, b := range bars {
		f := 1.0
		for _, act := range actions {
			if b.Date < act.Before {
				f *= act.Factor
			}
		}
		b.Open *= f
		b.High *= f
		b.Low *= f
		b.Close *= f
		out[i] = b
	}
	return out
}

func dayOf(date string) string {
	if len(date) >= 10 {
		return date[:10]
	}
	return date
}

// CompleteDays 只保留完整交易日（bar 数 == 240/scale）。
func CompleteDays(bars []Bar, scale int) []Bar {
	expected := 240 / scale
	if expected <= 0 {
		return nil
	}
	counts := map[string]int{}
	for _, b := range bars {
		counts[dayOf(b.Date)]++
	}
	out := make([]Bar, 0, len(bars))
	for _, b := range bars {
		if counts[dayOf(b.Date)] == expected {
			out = append(out, b)
		}
	}
	return out
}
