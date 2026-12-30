//go:build !js || !wasm

package quant

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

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

// FetchSnapshot 抓最新行情并计算快照（仅非 wasm 构建；wasm 用 BuildSnapshot + 浏览器直连数据）。
func FetchSnapshot(ctx context.Context) (Snapshot, error) {
	raw, err := FetchRaw(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	return BuildSnapshot(raw), nil
}

// FetchPortfolio 抓行情并构建组合结果。
func FetchPortfolio(ctx context.Context) (PortfolioResult, error) {
	raw, err := FetchRaw(ctx)
	if err != nil {
		return PortfolioResult{}, err
	}
	return BuildPortfolioResult(raw), nil
}

// fetchHFQRetry 抓新浪 hfq.js（动态分红/拆分），失败重试 2 次；失败时由静态 Actions 兜底。
func fetchHFQRetry(ctx context.Context, client *http.Client, sym string) ([]HFQEvent, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * 300 * time.Millisecond):
			}
		}
		u := fmt.Sprintf("https://finance.sina.com.cn/realstock/company/%s/hfq.js", sym)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0")
		req.Header.Set("Referer", "https://finance.sina.com.cn")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		evs, err := ParseHFQText(string(body))
		if err == nil && len(evs) > 0 {
			return evs, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("hfq 无公司行为")
		}
	}
	return nil, lastErr
}

// FetchRaw 抓研究池全部标的的日线（各 1970 根）、hfq 动态公司行为与分钟配置标的的 60/30 分钟线。
func FetchRaw(ctx context.Context) (RawData, error) {
	client := &http.Client{Timeout: 25 * time.Second}
	raw := RawData{
		FetchedAt: time.Now().Format("2006-01-02 15:04:05"),
		Daily:     map[string][]Bar{},
		Minute:    map[string]map[string][]Bar{},
		HFQ:       map[string][]HFQEvent{},
	}
	for _, a := range Assets {
		sym := Symbols[a.Code]
		daily, err := fetchBarsRetry(ctx, client, sym, 240, 1970)
		if err != nil {
			return RawData{}, fmt.Errorf("%s 日线抓取失败：%w", a.Code, err)
		}
		raw.Daily[a.Code] = daily
		if evs, herr := fetchHFQRetry(ctx, client, sym); herr == nil && len(evs) > 0 {
			raw.HFQ[a.Code] = evs
		}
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
