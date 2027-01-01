// Command slippage 对比纸面账本成交与真实券商成交，记录滑点与费用偏差。
//
// 用法：
//
//	go run ./cmd/slippage -ledger paper/ledger.json -exec executions.csv -out data/slippage.json
//
// executions.csv 表头：date,code,side,price,shares,fee（side 用 buy/sell 或 买入/卖出）
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

type ledger struct {
	History []struct {
		Date   string `json:"date"`
		Trades []struct {
			Code   string  `json:"code"`
			Side   string  `json:"side"`
			Price  float64 `json:"price"`
			Shares int     `json:"shares"`
			Fee    float64 `json:"fee"`
		} `json:"trades"`
	} `json:"history"`
}

type execution struct {
	Date   string  `json:"date"`
	Code   string  `json:"code"`
	Side   string  `json:"side"`
	Price  float64 `json:"price"`
	Shares int     `json:"shares"`
	Fee    float64 `json:"fee"`
}

type match struct {
	Date       string  `json:"date"`
	Code       string  `json:"code"`
	Side       string  `json:"side"`
	LedgerPx   float64 `json:"ledger_price"`
	ExecPx     float64 `json:"exec_price"`
	SlippageBP float64 `json:"slippage_bp"`
	LedgerSh   int     `json:"ledger_shares"`
	ExecSh     int     `json:"exec_shares"`
	FeeDiff    float64 `json:"fee_diff"`
}

type report struct {
	ExecCount    int      `json:"exec_count"`
	Matched      int      `json:"matched"`
	Unmatched    []string `json:"unmatched,omitempty"`
	AvgSlippage  float64  `json:"avg_slippage_bp"`
	TotalFeeDiff float64  `json:"total_fee_diff"`
	Rows         []match  `json:"rows"`
}

func main() {
	ledgerPath := flag.String("ledger", "paper/ledger.json", "模拟盘账本")
	execPath := flag.String("exec", "data/executions.csv", "真实成交 CSV")
	outPath := flag.String("out", "data/slippage.json", "输出报告")
	flag.Parse()
	var l ledger
	if b, err := os.ReadFile(*ledgerPath); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	rep := report{}
	lm := map[string][]execution{}
	for _, day := range l.History {
		for _, t := range day.Trades {
			if t.Side == "skip-premium" {
				continue
			}
			lm[day.Date+"|"+t.Code+"|"+t.Side] = append(lm[day.Date+"|"+t.Code+"|"+t.Side], execution{day.Date, t.Code, t.Side, t.Price, t.Shares, t.Fee})
		}
	}
	f, err := os.Open(*execPath)
	if err != nil {
		write(rep, *outPath)
		fmt.Println("未找到真实成交文件，已写出空报告：", *execPath)
		return
	}
	defer f.Close()
	rd := csv.NewReader(f)
	recs, _ := rd.ReadAll()
	for i, r := range recs {
		if i == 0 && strings.EqualFold(strings.TrimSpace(r[0]), "date") {
			continue
		}
		if len(r) < 5 {
			continue
		}
		var px, fee float64
		var sh int
		fmt.Sscanf(r[3], "%f", &px)
		fmt.Sscanf(r[4], "%d", &sh)
		if len(r) > 5 {
			fmt.Sscanf(r[5], "%f", &fee)
		}
		side := strings.ToLower(strings.TrimSpace(r[2]))
		switch side {
		case "买入", "buy", "b":
			side = "buy"
		case "卖出", "sell", "s":
			side = "sell"
		}
		e := execution{strings.TrimSpace(r[0]), strings.TrimSpace(r[1]), side, px, sh, fee}
		rep.ExecCount++
		key := e.Date + "|" + e.Code + "|" + e.Side
		cands := lm[key]
		if len(cands) == 0 {
			rep.Unmatched = append(rep.Unmatched, key+fmt.Sprintf(" %d股@%.3f", sh, px))
			continue
		}
		src := cands[0]
		bp := 0.0
		if src.Price > 0 {
			bp = (e.Price/src.Price - 1) * 10000
			if e.Side == "sell" {
				bp = -bp
			}
		}
		rep.Rows = append(rep.Rows, match{e.Date, e.Code, e.Side, src.Price, e.Price, bp, src.Shares, e.Shares, e.Fee - src.Fee})
		rep.Matched++
		rep.AvgSlippage += bp
		rep.TotalFeeDiff += e.Fee - src.Fee
	}
	if rep.Matched > 0 {
		rep.AvgSlippage /= float64(rep.Matched)
	}
	write(rep, *outPath)
	fmt.Printf("成交对比：真实 %d 笔，匹配 %d 笔，平均不利滑点 %.1f bp，费用差 %.2f\n", rep.ExecCount, rep.Matched, rep.AvgSlippage, rep.TotalFeeDiff)
	_ = math.Abs
}

func write(rep report, path string) {
	if path == "" {
		return
	}
	if dir := filepath.Dir(path); dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	b, _ := json.MarshalIndent(rep, "", "  ")
	_ = os.WriteFile(path, append(b, '\n'), 0o644)
}
