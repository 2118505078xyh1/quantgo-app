package quant

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// HFQEvent 新浪 hfq.js 的一条公司行为（累计份额倍数 s、累计每股分红 u）。
type HFQEvent struct {
	Date string  `json:"d"`
	S    float64 `json:"s"`
	U    float64 `json:"u"`
}

type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	s = strings.Trim(s, "\"")
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = flexFloat(v)
	return nil
}

// ParseHFQText 解析新浪 hfq.js 文本（var shXXXXXXhfq={...};）。
func ParseHFQText(body string) ([]HFQEvent, error) {
	i := strings.Index(body, "{")
	j := strings.LastIndex(body, "}")
	if i < 0 || j <= i {
		return nil, fmt.Errorf("hfq 响应格式异常")
	}
	var parsed struct {
		Data []struct {
			D string    `json:"d"`
			S flexFloat `json:"s"`
			U flexFloat `json:"u"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body[i:j+1]), &parsed); err != nil {
		return nil, fmt.Errorf("hfq JSON 解析失败：%w", err)
	}
	out := make([]HFQEvent, 0, len(parsed.Data))
	for _, e := range parsed.Data {
		d := strings.TrimSpace(e.D)
		if d == "" || d == "1900-01-01" {
			continue
		}
		out = append(out, HFQEvent{Date: d, S: float64(e.S), U: float64(e.U)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

// ActionsFromHFQ 把 hfq 事件序列（累计 s / 累计 u）转成前复权因子：
//
//	对事件日之前的 K 线乘以 (1/m) × P/(P+D)：
//	m = 本次份额倍数变化；D = 本次每股分红（累计 u 差分）；P = 除权除息日收盘价。
//
// 与新浪 hfq 口径一致，可自动覆盖新发生的分红/拆分。
func ActionsFromHFQ(bars []Bar, events []HFQEvent) []Action {
	if len(bars) == 0 || len(events) == 0 {
		return nil
	}
	evs := append([]HFQEvent(nil), events...)
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].Date < evs[j].Date })
	closeOn := func(date string) float64 {
		for i := range bars {
			if bars[i].Date == date {
				return bars[i].Close
			}
		}
		for i := range bars {
			if bars[i].Date >= date {
				return bars[i].Close
			}
		}
		return 0
	}
	prevS, prevU := 1.0, 0.0
	out := make([]Action, 0, len(evs))
	for _, ev := range evs {
		sNew := ev.S
		if sNew <= 0 {
			sNew = prevS
		}
		m := sNew / prevS
		div := ev.U - prevU
		if div < 0 {
			div = 0
		}
		prevS = sNew
		if ev.U > prevU {
			prevU = ev.U
		}
		if absF(m-1) < 1e-12 && div < 1e-12 {
			continue
		}
		f := 1 / m
		if div > 0 {
			p := closeOn(ev.Date)
			if p <= 0 {
				continue
			}
			f *= p / (p + div)
		}
		if absF(f-1) < 1e-12 {
			continue
		}
		out = append(out, Action{Before: ev.Date, Factor: f})
	}
	return out
}

func absF(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// AssetActions 返回某只标的当前应使用的前复权动作：
// RawData.HFQ 有动态事件时优先用动态计算，否则回退到静态 Actions（离线/抓取失败时兜底）。
func AssetActions(a Asset, raw RawData) []Action {
	if evs := raw.HFQ[a.Code]; len(evs) > 0 {
		if acts := ActionsFromHFQ(raw.Daily[a.Code], evs); len(acts) > 0 {
			return acts
		}
	}
	return a.Actions
}
