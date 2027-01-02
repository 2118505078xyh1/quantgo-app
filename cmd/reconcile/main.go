// Command reconcile 做账本/快照/券商持仓的日终对账。
//
// 用法：
//
//	go run ./cmd/reconcile -ledger paper/ledger.json -snapshot web-dist/snapshot.json \
//	  -out data/reconciliation.json [-broker broker_positions.json]
//
// broker_positions.json 格式：{"512690": 41600, "512890": 15600}（可选，自行从券商导出持仓数量）。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type ledger struct {
	Cash           float64            `json:"cash"`
	Positions      map[string]int     `json:"positions"`
	PendingTargets map[string]float64 `json:"pending_targets"`
	LastDate       string             `json:"last_date"`
	History        []struct {
		Date     string             `json:"date"`
		Equity   float64            `json:"equity"`
		Cash     float64            `json:"cash"`
		Drawdown float64            `json:"drawdown"`
		Targets  map[string]float64 `json:"targets"`
		Trades   []struct {
			Code    string  `json:"code"`
			Side    string  `json:"side"`
			Price   float64 `json:"price"`
			Shares  int     `json:"shares"`
			Fee     float64 `json:"fee"`
			Premium float64 `json:"premium"`
		} `json:"trades"`
	} `json:"history"`
}

type snapshot struct {
	Portfolio struct {
		End           string    `json:"end"`
		LatestWeights []float64 `json:"latest_weights"`
		Legs          []struct {
			Code string `json:"code"`
		} `json:"legs"`
	} `json:"portfolio"`
}

type report struct {
	CheckedAt     string             `json:"checked_at"`
	LedgerDate    string             `json:"ledger_date"`
	SnapshotDate  string             `json:"snapshot_date"`
	OK            bool               `json:"ok"`
	Issues        []string           `json:"issues"`
	Positions     map[string]int     `json:"positions"`
	PendingTarget map[string]float64 `json:"pending_targets"`
	BrokerChecked bool               `json:"broker_checked"`
}

func main() {
	ledgerPath := flag.String("ledger", "paper/ledger.json", "模拟盘账本")
	snapPath := flag.String("snapshot", "web-dist/snapshot.json", "公开快照 JSON")
	brokerPath := flag.String("broker", "", "券商持仓 JSON（可选，code -> 股数）")
	outPath := flag.String("out", "data/reconciliation.json", "对账报告输出")
	flag.Parse()

	rep := report{CheckedAt: time.Now().Format("2006-01-02 15:04:05"), Positions: map[string]int{}, PendingTarget: map[string]float64{}}
	l, err := readLedger(*ledgerPath)
	if err != nil {
		rep.Issues = append(rep.Issues, "读取账本失败："+err.Error())
		finish(rep, *outPath)
		return
	}
	var s snapshot
	if b, err := os.ReadFile(*snapPath); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			rep.Issues = append(rep.Issues, "解析快照失败："+err.Error())
		}
	} else {
		rep.Issues = append(rep.Issues, "读取快照失败："+err.Error())
	}
	rep.LedgerDate = l.LastDate
	rep.SnapshotDate = s.Portfolio.End
	rep.Positions = l.Positions
	rep.PendingTarget = l.PendingTargets

	if l.LastDate == "" {
		rep.Issues = append(rep.Issues, "账本 last_date 为空")
	}
	if s.Portfolio.End != "" && l.LastDate != s.Portfolio.End {
		rep.Issues = append(rep.Issues, fmt.Sprintf("账本日期 %s 与快照截止日 %s 不一致", l.LastDate, s.Portfolio.End))
	}
	if l.Cash < -0.01 {
		rep.Issues = append(rep.Issues, fmt.Sprintf("账本现金为负：%.2f", l.Cash))
	}
	// 账本次日目标 vs 快照最新目标
	snapW := map[string]float64{}
	for i, leg := range s.Portfolio.Legs {
		if i < len(s.Portfolio.LatestWeights) && s.Portfolio.LatestWeights[i] > 0.0001 {
			snapW[leg.Code] = s.Portfolio.LatestWeights[i]
		}
	}
	for code, w := range snapW {
		if pw, ok := l.PendingTargets[code]; !ok || math.Abs(pw-w) > 0.002 {
			rep.Issues = append(rep.Issues, fmt.Sprintf("目标权重不一致 %s：账本 %.2f%% vs 快照 %.2f%%", code, l.PendingTargets[code]*100, w*100))
		}
	}
	for code, w := range l.PendingTargets {
		if w > 0.0001 {
			if _, ok := snapW[code]; !ok {
				rep.Issues = append(rep.Issues, fmt.Sprintf("账本多出目标 %s %.2f%%", code, w*100))
			}
		}
	}
	// 持仓股数应为 100 的整数倍
	for code, sh := range l.Positions {
		if sh < 0 || sh%100 != 0 {
			rep.Issues = append(rep.Issues, fmt.Sprintf("持仓股数异常 %s：%d", code, sh))
		}
	}
	// 最近一日成交检查
	if len(l.History) > 0 {
		day := l.History[len(l.History)-1]
		for _, tr := range day.Trades {
			if tr.Side == "skip-premium" {
				continue
			}
			if tr.Shares <= 0 || tr.Shares%100 != 0 || tr.Price <= 0 {
				rep.Issues = append(rep.Issues, fmt.Sprintf("成交记录异常 %s %s %d股 @ %.4f", day.Date, tr.Code, tr.Shares, tr.Price))
			}
			if tr.Fee < 0.1-1e-6 {
				rep.Issues = append(rep.Issues, fmt.Sprintf("佣金低于最低 0.1 元 %s %s：%.3f", day.Date, tr.Code, tr.Fee))
			}
		}
	}
	// 券商持仓对账（可选）
	if *brokerPath != "" {
		if b, err := os.ReadFile(*brokerPath); err != nil {
			rep.Issues = append(rep.Issues, "读取券商持仓失败："+err.Error())
		} else {
			var bp map[string]int
			if err := json.Unmarshal(b, &bp); err != nil {
				rep.Issues = append(rep.Issues, "解析券商持仓失败："+err.Error())
			} else {
				rep.BrokerChecked = true
				keys := map[string]bool{}
				for k := range bp {
					keys[k] = true
				}
				for k := range l.Positions {
					keys[k] = true
				}
				var sorted []string
				for k := range keys {
					sorted = append(sorted, k)
				}
				sort.Strings(sorted)
				for _, k := range sorted {
					if bp[k] != l.Positions[k] {
						rep.Issues = append(rep.Issues, fmt.Sprintf("券商持仓不一致 %s：券商 %d 股 vs 账本 %d 股", k, bp[k], l.Positions[k]))
					}
				}
			}
		}
	}
	rep.OK = len(rep.Issues) == 0
	finish(rep, *outPath)
}

func readLedger(path string) (ledger, error) {
	var l ledger
	b, err := os.ReadFile(path)
	if err != nil {
		return l, err
	}
	err = json.Unmarshal(b, &l)
	if l.Positions == nil {
		l.Positions = map[string]int{}
	}
	if l.PendingTargets == nil {
		l.PendingTargets = map[string]float64{}
	}
	return l, err
}

func finish(rep report, outPath string) {
	if outPath != "" {
		if dir := filepath.Dir(outPath); dir != "." {
			_ = os.MkdirAll(dir, 0o755)
		}
		b, _ := json.MarshalIndent(rep, "", "  ")
		_ = os.WriteFile(outPath, append(b, '\n'), 0o644)
	}
	if rep.OK {
		fmt.Printf("对账通过：账本 %s，持仓 %d 只，目标 %d 只\n", rep.LedgerDate, len(rep.Positions), len(rep.PendingTarget))
		return
	}
	fmt.Printf("对账发现 %d 个问题：\n", len(rep.Issues))
	for _, s := range rep.Issues {
		fmt.Println(" -", s)
	}
}
