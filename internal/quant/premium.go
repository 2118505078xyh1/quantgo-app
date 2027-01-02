//go:build !js || !wasm

package quant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// premiumFundCodes 需要计算溢价的 QDII/LOF 标的（与 cmd/paper 的溢价过滤范围一致）。
var premiumFundCodes = []string{"513100", "513500", "513030", "513520", "161226", "501018"}

type emNAVResp struct {
	TotalCount int `json:"TotalCount"`
	Data       *struct {
		LSJZList []struct {
			FSRQ string `json:"FSRQ"`
			DWJZ string `json:"DWJZ"`
		} `json:"LSJZList"`
	} `json:"Data"`
}

// fetchFundNAV 从天天基金历史净值接口抓某只基金 [start,end] 的单位净值（DWJZ）。
// 接口每页固定最多 20 条，需要翻页；失败时重试。
func fetchFundNAV(ctx context.Context, client *http.Client, code, start, end string) (map[string]float64, error) {
	out := map[string]float64{}
	for page := 1; page <= 200; page++ {
		u := fmt.Sprintf("https://api.fund.eastmoney.com/f10/lsjz?fundCode=%s&pageIndex=%d&pageSize=20&startDate=%s&endDate=%s",
			url.QueryEscape(code), page, url.QueryEscape(start), url.QueryEscape(end))
		var body []byte
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if rerr != nil {
				return out, rerr
			}
			req.Header.Set("User-Agent", "Mozilla/5.0")
			req.Header.Set("Referer", "https://fundf10.eastmoney.com/")
			resp, derr := client.Do(req)
			if derr != nil {
				err = derr
				time.Sleep(300 * time.Millisecond)
				continue
			}
			body, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			if err == nil {
				break
			}
			time.Sleep(300 * time.Millisecond)
		}
		if err != nil {
			return out, err
		}
		var parsed emNAVResp
		if err := json.Unmarshal(body, &parsed); err != nil {
			return out, fmt.Errorf("净值 JSON 解析失败：%w", err)
		}
		if parsed.Data == nil || len(parsed.Data.LSJZList) == 0 {
			break
		}
		for _, r := range parsed.Data.LSJZList {
			var v float64
			if _, err := fmt.Sscanf(r.DWJZ, "%f", &v); err == nil && r.FSRQ != "" && v > 0 {
				out[r.FSRQ] = v
			}
		}
		if page*20 >= parsed.TotalCount {
			break
		}
	}
	if len(out) == 0 {
		return out, fmt.Errorf("净值返回为空")
	}
	return out, nil
}

// premiumSeriesFromNAV 把单位净值序列转成与 bars 对齐的“开盘前已知溢价率”序列：
// 第 i 根用第 i-1 根收盘价 / 最近一个日期 ≤ 第 i-1 根的已公布净值 - 1（无前视）。
func premiumSeriesFromNAV(bars []Bar, nav map[string]float64) []float64 {
	prem := make([]float64, len(bars))
	if len(bars) == 0 || len(nav) == 0 {
		return prem
	}
	dates := make([]string, 0, len(nav))
	for d := range nav {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	for i := 1; i < len(bars); i++ {
		k := sort.SearchStrings(dates, bars[i-1].Date+"~")
		if k <= 0 {
			continue
		}
		nv := nav[dates[k-1]]
		if nv > 0 && bars[i-1].Close > 0 {
			prem[i] = bars[i-1].Close/nv - 1
		}
	}
	return prem
}

// FetchPremiums 为 QDII/LOF 标的抓取历史净值并填充 raw.Premium（供应价过滤回测/模拟盘使用）。
// 返回成功覆盖的标的数量；抓取失败时跳过该标的（对应 Premium 为空，不做溢价过滤）。
func FetchPremiums(ctx context.Context, client *http.Client, raw *RawData) int {
	return FetchPremiumsCached(ctx, client, raw, "")
}

// FetchPremiumsCached 带磁盘增量缓存（cacheDir/<code>.json）：已有缓存时只抓取最近变更部分并合并。
func FetchPremiumsCached(ctx context.Context, client *http.Client, raw *RawData, cacheDir string) int {
	if raw.Premium == nil {
		raw.Premium = map[string][]float64{}
	}
	type result struct {
		code string
		nav  map[string]float64
	}
	ch := make(chan result, len(premiumFundCodes))
	var wg sync.WaitGroup
	for _, code := range premiumFundCodes {
		code := code
		wg.Add(1)
		go func() {
			defer wg.Done()
			known := map[string]float64{}
			cachePath := ""
			if cacheDir != "" {
				cachePath = filepath.Join(cacheDir, code+".json")
				if b, err := os.ReadFile(cachePath); err == nil {
					_ = json.Unmarshal(b, &known)
				}
			}
			start := "2019-12-01"
			if len(known) > 0 {
				var maxD string
				for d := range known {
					if d > maxD {
						maxD = d
					}
				}
				if t, err := time.Parse("2006-01-02", maxD); err == nil {
					start = t.AddDate(0, 0, -7).Format("2006-01-02")
				}
			}
			nav, err := fetchFundNAV(ctx, client, code, start, time.Now().Format("2006-01-02"))
			if err == nil && len(nav) > 0 {
				for d, v := range nav {
					known[d] = v
				}
				if cachePath != "" {
					_ = os.MkdirAll(filepath.Dir(cachePath), 0o755)
					if b, jerr := json.Marshal(known); jerr == nil {
						_ = os.WriteFile(cachePath, b, 0o644)
					}
				}
			}
			if len(known) > 0 {
				ch <- result{code: code, nav: known}
			}
		}()
	}
	wg.Wait()
	close(ch)
	covered := 0
	for r := range ch {
		bars := raw.Daily[r.code]
		if len(bars) == 0 {
			continue
		}
		raw.Premium[r.code] = premiumSeriesFromNAV(bars, r.nav)
		covered++
	}
	return covered
}

// ExpectedPremiumAssets 返回当前研究池中需要溢价数据（QDII/LOF）的标的数量。
func ExpectedPremiumAssets(raw RawData) int {
	n := 0
	for _, code := range premiumFundCodes {
		if len(raw.Daily[code]) > 0 {
			n++
		}
	}
	return n
}
