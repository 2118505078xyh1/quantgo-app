// Command archive 把公开快照追加到每日归档，并检查持仓变化与回撤阈值，生成提醒。
//
// 用法：
//
//	go run ./cmd/archive -snapshot web-dist/snapshot.json -archive data/daily_snapshots.jsonl \
//	  -alerts data/alerts.jsonl -pending data/alerts_pending.txt
//
// 只读取脱敏后的公开快照，不接触策略参数与单只明细。
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type record struct {
	Date            string             `json:"date"`
	FetchedAt       string             `json:"fetched_at"`
	CAGR            float64            `json:"cagr"`
	MDD             float64            `json:"mdd"`
	Sharpe          float64            `json:"sharpe"`
	MonthWins       int                `json:"month_wins"`
	MonthTotal      int                `json:"month_total"`
	CurrentDrawdown float64            `json:"current_drawdown"`
	Holdings        map[string]float64 `json:"holdings"`
	PaperStatus     string             `json:"paper_status,omitempty"`
	PaperCAGR       float64            `json:"paper_cagr,omitempty"`
	PaperMDD        float64            `json:"paper_mdd,omitempty"`
}

type alertEntry struct {
	Time    string `json:"time"`
	Date    string `json:"date"`
	Type    string `json:"type"`
	Message string `json:"message"`
}

type snapshot struct {
	FetchedAt string `json:"fetched_at"`
	Portfolio struct {
		Start            string    `json:"start"`
		End              string    `json:"end"`
		MonthWins        int       `json:"month_wins"`
		MonthTotal       int       `json:"month_total"`
		DrawdownFromPeak float64   `json:"drawdown_from_peak"`
		LatestWeights    []float64 `json:"latest_weights"`
		Legs             []struct {
			Code string `json:"code"`
		} `json:"legs"`
		Metrics struct {
			CAGR   float64 `json:"cagr"`
			MDD    float64 `json:"mdd"`
			Sharpe float64 `json:"sharpe"`
		} `json:"metrics"`
	} `json:"portfolio"`
	Paper struct {
		Status  string `json:"status"`
		Metrics struct {
			CAGR float64 `json:"cagr"`
			MDD  float64 `json:"mdd"`
		} `json:"metrics"`
	} `json:"paper"`
}

type healthFile struct {
	Assets            int    `json:"assets"`
	SourceChecksTotal int    `json:"source_checks_total"`
	SourceChecksBad   int    `json:"source_checks_bad"`
	PremiumExpected   int    `json:"premium_expected"`
	PremiumOK         int    `json:"premium_ok"`
	LatestDate        string `json:"latest_date"`
}

type reconcileFile struct {
	OK     bool     `json:"ok"`
	Issues []string `json:"issues"`
}

func main() {
	snapPath := flag.String("snapshot", "web-dist/snapshot.json", "公开快照 JSON")
	archivePath := flag.String("archive", "data/daily_snapshots.jsonl", "每日归档 JSONL")
	alertsPath := flag.String("alerts", "data/alerts.jsonl", "告警历史 JSONL")
	pendingPath := flag.String("pending", "data/alerts_pending.txt", "本次新提醒文本（无提醒时为空）")
	healthPath := flag.String("health", "", "数据源校验状态 JSON（可选）")
	reconcilePath := flag.String("reconcile", "", "对账报告 JSON（可选）")
	flag.Parse()

	b, err := os.ReadFile(*snapPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取快照失败：", err)
		os.Exit(1)
	}
	var snap snapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		fmt.Fprintln(os.Stderr, "解析快照失败：", err)
		os.Exit(1)
	}
	rec := record{
		Date: snap.Portfolio.End, FetchedAt: snap.FetchedAt,
		CAGR: snap.Portfolio.Metrics.CAGR, MDD: snap.Portfolio.Metrics.MDD, Sharpe: snap.Portfolio.Metrics.Sharpe,
		MonthWins: snap.Portfolio.MonthWins, MonthTotal: snap.Portfolio.MonthTotal,
		CurrentDrawdown: snap.Portfolio.DrawdownFromPeak, Holdings: map[string]float64{},
	}
	for i, l := range snap.Portfolio.Legs {
		if i < len(snap.Portfolio.LatestWeights) && snap.Portfolio.LatestWeights[i] > 0.0001 {
			rec.Holdings[l.Code] = snap.Portfolio.LatestWeights[i]
		}
	}
	if snap.Paper.Status == "active" {
		rec.PaperStatus = "active"
		rec.PaperCAGR = snap.Paper.Metrics.CAGR
		rec.PaperMDD = snap.Paper.Metrics.MDD
	}
	if rec.Date == "" {
		fmt.Fprintln(os.Stderr, "快照缺少组合截止日期")
		os.Exit(1)
	}

	history, err := readRecords(*archivePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取归档失败：", err)
		os.Exit(1)
	}
	var prev *record
	if len(history) > 0 {
		prev = &history[len(history)-1]
	}
	// 已有同一交易日记录则幂等跳过，不重复追加/提醒。
	if prev != nil && prev.Date == rec.Date {
		fmt.Printf("归档已包含 %s，跳过。\n", rec.Date)
		writePending(*pendingPath, nil)
		return
	}

	var alerts []string
	if *healthPath != "" {
		if b, err := os.ReadFile(*healthPath); err == nil {
			var h healthFile
			if json.Unmarshal(b, &h) == nil {
				if h.SourceChecksBad > 0 {
					alerts = append(alerts, fmt.Sprintf("双源校验异常 %d/%d 只（新浪 vs 腾讯日线不一致）", h.SourceChecksBad, h.SourceChecksTotal))
				}
				if h.PremiumExpected > 0 && h.PremiumOK < h.PremiumExpected {
					alerts = append(alerts, fmt.Sprintf("溢价净值数据缺失：仅覆盖 %d/%d 只，溢价过滤可能失效", h.PremiumOK, h.PremiumExpected))
				}
			}
		}
	}
	if *reconcilePath != "" {
		if b, err := os.ReadFile(*reconcilePath); err == nil {
			var rc reconcileFile
			if json.Unmarshal(b, &rc) == nil && !rc.OK {
				msg := "对账异常"
				if len(rc.Issues) > 0 {
					msg += "：" + strings.Join(rc.Issues, "；")
				}
				alerts = append(alerts, msg)
			}
		}
	}
	if prev != nil {
		oldSet, newSet := codeSet(prev.Holdings), codeSet(rec.Holdings)
		if strings.Join(oldSet, ",") != strings.Join(newSet, ",") || weightsDiffer(prev.Holdings, rec.Holdings) {
			alerts = append(alerts, fmt.Sprintf("持仓变化：%s [%s] → %s [%s]", prev.Date, oldSet, rec.Date, newSet))
		}
		if a := drawdownAlert(prev.CurrentDrawdown, rec.CurrentDrawdown); a != "" {
			alerts = append(alerts, a)
		}
		if a := freshnessAlert(rec.Date); a != "" {
			alerts = append(alerts, a)
		}
	} else if a := freshnessAlert(rec.Date); a != "" {
		alerts = append(alerts, a)
	}

	if err := appendLine(*archivePath, rec); err != nil {
		fmt.Fprintln(os.Stderr, "写入归档失败：", err)
		os.Exit(1)
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	var entries []alertEntry
	for _, msg := range alerts {
		typ := "info"
		if strings.HasPrefix(msg, "持仓变化") {
			typ = "holdings"
		} else if strings.Contains(msg, "回撤") {
			typ = "drawdown"
		} else if strings.Contains(msg, "陈旧") {
			typ = "freshness"
		}
		entries = append(entries, alertEntry{Time: now, Date: rec.Date, Type: typ, Message: msg})
	}
	for _, e := range entries {
		_ = appendLine(*alertsPath, e)
	}
	writePending(*pendingPath, alerts)

	fmt.Printf("已归档 %s：年化 %.2f%%，回撤 %.2f%%，持仓 %s\n", rec.Date, rec.CAGR*100, rec.CurrentDrawdown*100, formatSet(codeSet(rec.Holdings)))
	if len(alerts) == 0 {
		fmt.Println("本次无提醒。")
	} else {
		for _, a := range alerts {
			fmt.Println("ALERT:", a)
		}
	}
}

func readRecords(path string) ([]record, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var r record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			continue
		}
		out = append(out, r)
	}
	return out, sc.Err()
}

func appendLine(path string, v any) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

func writePending(path string, alerts []string) {
	if path == "" {
		return
	}
	if dir := filepath.Dir(path); dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	if len(alerts) == 0 {
		_ = os.WriteFile(path, nil, 0o644)
		return
	}
	var sb strings.Builder
	for _, a := range alerts {
		sb.WriteString("- ")
		sb.WriteString(a)
		sb.WriteString("\n")
	}
	_ = os.WriteFile(path, []byte(sb.String()), 0o644)
}

func codeSet(h map[string]float64) []string {
	out := make([]string, 0, len(h))
	for k, v := range h {
		if v > 0.0001 {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func formatSet(ss []string) string {
	if len(ss) == 0 {
		return "空仓"
	}
	return strings.Join(ss, ",")
}

func weightsDiffer(a, b map[string]float64) bool {
	for k, va := range a {
		if vb, ok := b[k]; !ok || abs(va-vb) > 0.01 {
			return true
		}
	}
	for k, vb := range b {
		if _, ok := a[k]; !ok && vb > 0.0001 {
			return true
		}
	}
	return false
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func drawdownAlert(prevDD, curDD float64) string {
	if prevDD <= -0.15 && curDD <= -0.15 {
		return ""
	}
	if curDD <= -0.15 {
		return fmt.Sprintf("当前回撤 %.2f%%，已超过 15%% 严重警戒线", curDD*100)
	}
	if prevDD > -0.10 && curDD <= -0.10 {
		return fmt.Sprintf("当前回撤 %.2f%%，已超过 10%% 警戒线", curDD*100)
	}
	return ""
}

// freshnessAlert 数据截止日落后今天超过 7 个自然日时提醒（覆盖长假，避免误报）。
func freshnessAlert(date string) string {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return ""
	}
	if days := int(time.Since(d).Hours() / 24); days > 7 {
		return fmt.Sprintf("快照截止日 %s 已落后 %d 天，数据可能陈旧", date, days)
	}
	return ""
}
