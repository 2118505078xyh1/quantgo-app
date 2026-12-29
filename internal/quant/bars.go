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
	Strategy     string // "tread" 或 "macd0"
	Actions      []Action
	MinuteScales []int
}

// Assets 只研究纳指与白酒两只 ETF。
//
// 公司行为来自新浪 hfq.js：
//   - 513100：2022-01-14 份额 1→5（拆分），此前价格 × 0.2；
//   - 512690：2021-05-17 份额 1→2（拆分），此前价格 × 0.5；
//     2021-12-31 每份分红 0.35 元（除息日收盘 0.965），此前价格 × 0.965/(0.965+0.35)。
var Assets = []Asset{
	{
		Code: "513100", Name: "纳指ETF国泰", Kind: "跨境ETF · T+0", Index: "纳斯达克100",
		T1: false, Strategy: "tread", Actions: []Action{{Before: "2022-01-14", Factor: 0.2}},
	},
	{
		Code: "512690", Name: "酒ETF鹏华", Kind: "股票型ETF · T+1", Index: "中证酒指数",
		T1: true, Strategy: "macd0vol",
		Actions: []Action{
			{Before: "2021-05-17", Factor: 0.5},
			{Before: "2021-12-31", Factor: 0.965 / (0.965 + 0.35)},
		},
		MinuteScales: []int{60, 30},
	},
}

// Symbols 代码 -> 新浪符号。
var Symbols = map[string]string{"513100": "sh513100", "512690": "sh512690"}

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

// FetchRaw 抓两只 ETF 的日线（各 1970 根）与 512690 的 60/30 分钟线。
func FetchRaw(ctx context.Context) (RawData, error) {
	client := &http.Client{Timeout: 25 * time.Second}
	raw := RawData{
		FetchedAt: time.Now().Format("2006-01-02 15:04:05"),
		Daily:     map[string][]Bar{},
		Minute:    map[string]map[string][]Bar{},
	}
	for _, a := range Assets {
		sym := Symbols[a.Code]
		daily, err := FetchBars(ctx, client, sym, 240, 1970)
		if err != nil {
			return RawData{}, fmt.Errorf("%s 日线抓取失败：%w", a.Code, err)
		}
		if len(daily) == 0 {
			return RawData{}, fmt.Errorf("%s 日线为空", a.Code)
		}
		raw.Daily[a.Code] = daily
		for _, scale := range a.MinuteScales {
			mb, err := FetchBars(ctx, client, sym, scale, 1970)
			if err != nil {
				return RawData{}, fmt.Errorf("%s %d 分钟抓取失败：%w", a.Code, scale, err)
			}
			if len(mb) == 0 {
				continue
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
