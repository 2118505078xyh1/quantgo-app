package quant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// PriceQuote 第二数据源（腾讯行情）的实时价格与 IOPV/溢价率。
type PriceQuote struct {
	Code    string  `json:"code"`
	Symbol  string  `json:"symbol"`
	Price   float64 `json:"price"`
	IOPV    float64 `json:"iopv,omitempty"`
	Premium float64 `json:"premium,omitempty"` // 价格/IOPV - 1，0.03 = 溢价 3%
	HasIOPV bool    `json:"has_iopv"`
	Time    string  `json:"time,omitempty"`
}

// SourceCheck 新浪日线与腾讯前复权日线的一致性校验。
type SourceCheck struct {
	Code         string  `json:"code"`
	Symbol       string  `json:"symbol"`
	SinaDate     string  `json:"sina_date"`
	SinaClose    float64 `json:"sina_close"`
	TencentDate  string  `json:"tencent_date"`
	TencentClose float64 `json:"tencent_close"`
	DiffPct      float64 `json:"diff_pct"`
	OK           bool    `json:"ok"`
	Error        string  `json:"error,omitempty"`
}

// FetchTencentQuotes 抓腾讯实时行情（价格 + IOPV），计算 QDII/LOF 溢价率。
func FetchTencentQuotes(ctx context.Context, client *http.Client) ([]PriceQuote, error) {
	syms := make([]string, 0, len(Assets))
	codeBySym := map[string]string{}
	for _, a := range Assets {
		sym := Symbols[a.Code]
		syms = append(syms, sym)
		codeBySym[sym] = a.Code
	}
	u := "https://qt.gtimg.cn/q=" + strings.Join(syms, ",")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", "https://finance.sina.com.cn")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	text := string(body) // 名称是 GBK 字节，只取数字字段，忽略名称即可
	out := make([]PriceQuote, 0, len(syms))
	for _, line := range strings.Split(text, ";") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "v_") {
			continue
		}
		eq := strings.Index(line, "=")
		if eq < 0 {
			continue
		}
		sym := strings.TrimSpace(line[2:eq])
		val := strings.Trim(line[eq+1:], "\"\r\n ")
		f := strings.Split(val, "~")
		if len(f) < 4 {
			continue
		}
		code := codeBySym[sym]
		if code == "" {
			continue
		}
		price, _ := strconv.ParseFloat(f[3], 64)
		if !(price > 0) {
			continue
		}
		iopv := 0.0
		if len(f) > 78 && strings.TrimSpace(f[78]) != "" {
			iopv, _ = strconv.ParseFloat(f[78], 64)
		}
		if !(iopv > 0) && len(f) > 81 && strings.TrimSpace(f[81]) != "" {
			iopv, _ = strconv.ParseFloat(f[81], 64)
		}
		q := PriceQuote{Code: code, Symbol: sym, Price: price}
		if len(f) > 30 {
			q.Time = f[30]
		}
		if iopv > 0 {
			q.IOPV = iopv
			q.Premium = price/iopv - 1
			q.HasIOPV = true
		}
		out = append(out, q)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("腾讯行情返回为空")
	}
	return out, nil
}

// FetchTencentDaily 抓腾讯前复权日线（用于独立数据源校验）。
func FetchTencentDaily(ctx context.Context, client *http.Client, symbol string, n int) ([]Bar, error) {
	if n < 1 {
		n = 10
	}
	u := fmt.Sprintf("https://web.ifzq.gtimg.cn/appstock/app/fqkline/get?param=%s,day,,,%d,qfq", symbol, n)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", "https://finance.sina.com.cn")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Code int `json:"code"`
		Data map[string]struct {
			QfqDay [][]any `json:"qfqday"`
			Day    [][]any `json:"day"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("腾讯日线解析失败：%w", err)
	}
	d, ok := parsed.Data[symbol]
	if !ok {
		return nil, fmt.Errorf("腾讯日线无 %s", symbol)
	}
	rows := d.QfqDay
	if len(rows) == 0 {
		rows = d.Day
	}
	out := make([]Bar, 0, len(rows))
	for _, r := range rows {
		if len(r) < 6 {
			continue
		}
		date := toStrAny(r[0])
		o, _ := toFloatAny(r[1])
		c, _ := toFloatAny(r[2])
		h, _ := toFloatAny(r[3])
		l, _ := toFloatAny(r[4])
		v, _ := toFloatAny(r[5])
		if len(date) < 10 || c <= 0 {
			continue
		}
		out = append(out, Bar{Date: date[:10], Open: o, High: h, Low: l, Close: c, Volume: v})
	}
	return out, nil
}

func toStrAny(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func toFloatAny(v any) (float64, error) {
	switch x := v.(type) {
	case string:
		return strconv.ParseFloat(strings.TrimSpace(x), 64)
	case float64:
		return x, nil
	}
	return 0, fmt.Errorf("非数字")
}

// EnrichMarketData 给快照补充第二数据源信息（仅非 wasm 的 Actions 快照使用）：
//   - 腾讯实时行情与 IOPV/溢价；
//   - 每只标的最新收盘价与腾讯前复权日线的一致性校验。
func EnrichMarketData(ctx context.Context, snap *Snapshot, raw RawData) {
	client := &http.Client{Timeout: 20 * time.Second}
	if qs, err := FetchTencentQuotes(ctx, client); err == nil {
		snap.Quotes = qs
	}
	for _, a := range Assets {
		sym := Symbols[a.Code]
		chk := SourceCheck{Code: a.Code, Symbol: sym}
		sina := raw.Daily[a.Code]
		if len(sina) == 0 {
			chk.Error = "新浪无数据"
			snap.SourceChecks = append(snap.SourceChecks, chk)
			continue
		}
		last := sina[len(sina)-1]
		chk.SinaDate, chk.SinaClose = last.Date, last.Close
		tb, err := FetchTencentDaily(ctx, client, sym, 5)
		if err != nil || len(tb) == 0 {
			chk.Error = "腾讯日线抓取失败"
			if err != nil {
				chk.Error = "腾讯：" + err.Error()
			}
			snap.SourceChecks = append(snap.SourceChecks, chk)
			continue
		}
		var tl *Bar
		for i := len(tb) - 1; i >= 0; i-- {
			if tb[i].Date == last.Date {
				tl = &tb[i]
				break
			}
		}
		if tl == nil {
			chk.Error = "腾讯日线无同日数据"
			snap.SourceChecks = append(snap.SourceChecks, chk)
			continue
		}
		chk.TencentDate, chk.TencentClose = tl.Date, tl.Close
		if last.Close > 0 {
			chk.DiffPct = tl.Close/last.Close - 1
		}
		chk.OK = chk.SinaDate == chk.TencentDate && math.Abs(chk.DiffPct) <= 0.02
		snap.SourceChecks = append(snap.SourceChecks, chk)
	}
}
