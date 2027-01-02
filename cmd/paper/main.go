// Command paper 纸面/模拟盘跟踪，不连接券商：
//   - 初始化或恢复本地 ledger JSON（初始资金、持仓、待执行目标权重、净值历史）；
//   - 每个新交易日按上一交易日收盘确定的目标权重，在当日开盘模拟成交（整手、佣金、滑点、±10% 涨跌停、量限 10%）；
//   - 收盘按收盘价盯市，记录净值、回撤，并按当日收盘重新生成下一交易日目标权重；
//   - 不自动下单，只输出模拟盘状态与下一交易日的目标权重/预估委托。
//
// 用法：
//
//	go run ./cmd/paper -cash 10000 -ledger paper/ledger.json           # 每日收盘后运行
//	go run ./cmd/paper -cash 10000 -ledger paper/ledger.json -reset    # 重新初始化
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"quantgoapp/internal/quant"
)

type TradeLog struct {
	Code    string  `json:"code"`
	Side    string  `json:"side"`
	Price   float64 `json:"price"`
	Shares  int     `json:"shares"`
	Fee     float64 `json:"fee,omitempty"`
	Premium float64 `json:"premium,omitempty"`
}

// CorpLog 记录模拟盘持仓在除权除息日的公司行为入账（分红现金 / 份额折算）。
type CorpLog struct {
	Code         string  `json:"code"`
	Date         string  `json:"date"`
	DivPerShare  float64 `json:"div_per_share,omitempty"`
	ShareMult    float64 `json:"share_mult,omitempty"`
	Cash         float64 `json:"cash,omitempty"`
	SharesBefore int     `json:"shares_before,omitempty"`
	SharesAfter  int     `json:"shares_after,omitempty"`
}

type DayRecord struct {
	Date      string             `json:"date"`
	Equity    float64            `json:"equity"`
	Cash      float64            `json:"cash"`
	Drawdown  float64            `json:"drawdown"`
	Targets   map[string]float64 `json:"targets"`
	Trades    []TradeLog         `json:"trades,omitempty"`
	Corporate []CorpLog          `json:"corporate,omitempty"`
}

type Ledger struct {
	InitialCash    float64            `json:"initial_cash"`
	Cash           float64            `json:"cash"`
	Positions      map[string]int     `json:"positions"`
	PendingTargets map[string]float64 `json:"pending_targets"`
	LastDate       string             `json:"last_date"`
	PeakEquity     float64            `json:"peak_equity"`
	History        []DayRecord        `json:"history"`
	UpdatedAt      string             `json:"updated_at"`
}

type market struct {
	codes []string
	dates []string
	bars  map[string][]quant.Bar
	idx   map[string]map[string]int
}

func buildMarket(raw quant.RawData) *market {
	m := &market{bars: raw.Daily, idx: map[string]map[string]int{}}
	common := map[string]bool{}
	sets := make([]map[string]bool, 0, len(quant.Assets))
	for _, a := range quant.Assets {
		s := map[string]bool{}
		im := map[string]int{}
		for i, b := range raw.Daily[a.Code] {
			s[b.Date] = true
			im[b.Date] = i
		}
		sets = append(sets, s)
		m.idx[a.Code] = im
		m.codes = append(m.codes, a.Code)
	}
	for d := range sets[0] {
		ok := true
		for _, s := range sets[1:] {
			if !s[d] {
				ok = false
				break
			}
		}
		if ok {
			common[d] = true
		}
	}
	for d := range common {
		m.dates = append(m.dates, d)
	}
	sort.Strings(m.dates)
	return m
}

func (m *market) bar(code, date string) (quant.Bar, int, bool) {
	im := m.idx[code]
	i, ok := im[date]
	if !ok {
		return quant.Bar{}, 0, false
	}
	return m.bars[code][i], i, true
}

// targetWeights 用截至 date 的行情重算组合，返回下一交易日目标权重（code -> weight > 0）。
// 传入 date 及之前的动态 hfq 事件，让新发生的分红/拆分也能自动进入信号计算。
func targetWeights(raw quant.RawData, date string) (map[string]float64, error) {
	tr := quant.RawData{
		FetchedAt: raw.FetchedAt,
		Daily:     map[string][]quant.Bar{},
		Minute:    map[string]map[string][]quant.Bar{},
		HFQ:       map[string][]quant.HFQEvent{},
	}
	for code, bars := range raw.Daily {
		k := sort.Search(len(bars), func(i int) bool { return bars[i].Date > date })
		if k > 0 {
			tr.Daily[code] = bars[:k]
		}
	}
	for code, evs := range raw.HFQ {
		for _, e := range evs {
			if e.Date <= date {
				tr.HFQ[code] = append(tr.HFQ[code], e)
			}
		}
	}
	res, err := quant.BuildPortfolioWith(tr, quant.DefaultPortfolioConfig())
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for i, l := range res.Legs {
		if i < len(res.LatestWeights) && res.LatestWeights[i] > 0 {
			out[l.Code] = res.LatestWeights[i]
		}
	}
	return out, nil
}

// 与回测一致的 ETF 成本/规则（整手、佣金万1最低 0.1 元免印花税、滑点 0.025%、冲击 0.1、量限 10%、±10% 涨跌停）
const (
	lot         = 100
	commission  = 0.0001
	minComm     = 0.1
	slippage    = 0.00025
	impactCoeff = 0.1
	volLimitPct = 0.10
)

// limitPctOf 返回某只标的的涨跌停幅度（创业板/科创板等按 Asset.LimitPct，默认 10%）。
func limitPctOf(code string) float64 {
	for _, a := range quant.Assets {
		if a.Code == code {
			if a.LimitPct > 0 {
				return a.LimitPct
			}
			break
		}
	}
	return 0.10
}

func premiumFilterCode(code string) bool {
	switch code {
	case "513100", "513500", "513030", "513520", "161226", "501018":
		return true
	}
	return false
}

// applyCorporateActions 把 (afterDate, uptoDate] 内的 hfq 事件落到账本：
// 现金分红按持有份额入账，份额折算按倍数调整股数（四舍五入到整数股）。
// 这样十大持仓里新发生的分红/拆分不会造成模拟盘净值出现假性缺口。
func applyCorporateActions(l *Ledger, raw quant.RawData, afterDate, uptoDate string) []CorpLog {
	if len(l.Positions) == 0 || len(raw.HFQ) == 0 {
		return nil
	}
	var logs []CorpLog
	codes := make([]string, 0, len(l.Positions))
	for c := range l.Positions {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, code := range codes {
		shares := l.Positions[code]
		if shares <= 0 {
			continue
		}
		evs := raw.HFQ[code]
		if len(evs) == 0 {
			continue
		}
		prevS, prevU := 1.0, 0.0
		for _, e := range evs {
			sNew := e.S
			if sNew <= 0 {
				sNew = prevS
			}
			m := sNew / prevS
			div := e.U - prevU
			if div < 0 {
				div = 0
			}
			prevS = sNew
			if e.U > prevU {
				prevU = e.U
			}
			if e.Date <= afterDate || e.Date > uptoDate {
				continue
			}
			if div <= 1e-12 && (m-1 < 1e-12 && m-1 > -1e-12) {
				continue
			}
			cl := CorpLog{Code: code, Date: e.Date, SharesBefore: shares}
			if div > 0 {
				cl.DivPerShare = div
				cl.Cash = div * float64(shares)
				l.Cash += cl.Cash
			}
			if m > 0 && (m-1 > 1e-12 || m-1 < -1e-12) {
				cl.ShareMult = m
				newShares := int(float64(shares)*m + 0.5)
				if newShares < 0 {
					newShares = 0
				}
				l.Positions[code] = newShares
				shares = newShares
			}
			cl.SharesAfter = shares
			logs = append(logs, cl)
		}
	}
	return logs
}

func executeTargets(l *Ledger, m *market, date string, quotes map[string]quant.PriceQuote, maxPremium float64) []TradeLog {
	band := quant.DefaultPortfolioConfig().RebalanceBand
	// 开盘总权益
	equityOpen := l.Cash
	for code, sh := range l.Positions {
		if sh <= 0 {
			continue
		}
		if b, _, ok := m.bar(code, date); ok {
			equityOpen += float64(sh) * b.Open
		}
	}
	type order struct {
		code    string
		cur     int
		target  int
		open    float64
		prevCl  float64
		prevVol float64
		prevAmt float64
		limit   float64
	}
	orders := make([]order, 0, len(m.codes))
	for _, code := range m.codes {
		b, i, ok := m.bar(code, date)
		if !ok || b.Open <= 0 {
			continue
		}
		w := l.PendingTargets[code]
		target := int(w*equityOpen/(b.Open*float64(lot))) * lot
		if target < 0 {
			target = 0
		}
		// 与组合回测一致的再平衡容忍带：已持有的腿权重漂移不超过 1 个百分点时不调仓。
		if w > 0 && l.Positions[code] > 0 && equityOpen > 0 {
			curW := float64(l.Positions[code]) * b.Open / equityOpen
			if math.Abs(w-curW) <= band {
				continue
			}
		}
		o := order{code: code, cur: l.Positions[code], target: target, open: b.Open, limit: limitPctOf(code)}
		if i > 0 {
			pb := m.bars[code][i-1]
			o.prevCl = pb.Close
			o.prevVol = pb.Volume
			o.prevAmt = pb.Amount
			if !(o.prevAmt > 0) && o.prevVol > 0 {
				px := pb.Close
				if !(px > 0) {
					px = b.Open
				}
				o.prevAmt = o.prevVol * px
			}
		}
		orders = append(orders, o)
	}
	logs := make([]TradeLog, 0)
	// 先卖
	for _, o := range orders {
		if o.cur <= o.target {
			continue
		}
		if o.prevCl > 0 && o.open <= o.prevCl*(1-o.limit)+1e-9 {
			continue // 跌停卖不掉
		}
		sh := o.cur - o.target
		if o.prevVol > 0 {
			capSh := int(o.prevVol*volLimitPct/float64(lot)) * lot
			if capSh < sh {
				sh = capSh
			}
		}
		sh = (sh / lot) * lot
		if sh <= 0 {
			continue
		}
		imp := 0.0
		if impactCoeff > 0 && o.prevAmt > 0 {
			p := float64(sh) * o.open / o.prevAmt
			imp = impactCoeff * p * p
		}
		px := o.open * (1 - slippage - imp)
		if px < 1e-6 {
			px = 1e-6
		}
		if o.prevCl > 0 {
			if lim := o.prevCl * (1 - o.limit); px < lim {
				px = lim
			}
		}
		amt := float64(sh) * px
		fee := maxF(amt*commission, minComm)
		l.Cash += amt - fee
		l.Positions[o.code] -= sh
		if l.Positions[o.code] == 0 {
			delete(l.Positions, o.code)
		}
		logs = append(logs, TradeLog{Code: o.code, Side: "sell", Price: px, Shares: sh, Fee: fee})
	}
	// 再买
	for _, o := range orders {
		cur := l.Positions[o.code]
		if cur >= o.target {
			continue
		}
		if o.prevCl > 0 && o.open >= o.prevCl*(1+o.limit)-1e-9 {
			continue // 涨停买不到
		}
		if maxPremium > 0 && premiumFilterCode(o.code) {
			if q, ok := quotes[o.code]; ok && q.HasIOPV && q.Premium > maxPremium {
				logs = append(logs, TradeLog{Code: o.code, Side: "skip-premium", Price: o.open, Premium: q.Premium})
				continue
			}
		}
		sh := o.target - cur
		if o.prevVol > 0 {
			capSh := int(o.prevVol*volLimitPct/float64(lot)) * lot
			if capSh < sh {
				sh = capSh
			}
		}
		sh = (sh / lot) * lot
		for sh > 0 {
			imp := 0.0
			if impactCoeff > 0 && o.prevAmt > 0 {
				p := float64(sh) * o.open / o.prevAmt
				imp = impactCoeff * p * p
			}
			px := o.open * (1 + slippage + imp)
			if o.prevCl > 0 {
				if lim := o.prevCl * (1 + o.limit); px > lim {
					px = lim
				}
			}
			amt := float64(sh) * px
			fee := maxF(amt*commission, minComm)
			if amt+fee <= l.Cash {
				l.Cash -= amt + fee
				l.Positions[o.code] = cur + sh
				logs = append(logs, TradeLog{Code: o.code, Side: "buy", Price: px, Shares: sh, Fee: fee})
				break
			}
			sh -= lot
		}
	}
	return logs
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func markToClose(l *Ledger, m *market, date string) float64 {
	eq := l.Cash
	for code, sh := range l.Positions {
		if b, _, ok := m.bar(code, date); ok {
			eq += float64(sh) * b.Close
		}
	}
	return eq
}

func loadLedger(path string, cash float64, reset bool) (*Ledger, error) {
	l := &Ledger{Cash: cash, InitialCash: cash, PeakEquity: cash, Positions: map[string]int{}, PendingTargets: map[string]float64{}}
	if reset {
		return l, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return l, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, l); err != nil {
		return nil, err
	}
	if l.Positions == nil {
		l.Positions = map[string]int{}
	}
	if l.PendingTargets == nil {
		l.PendingTargets = map[string]float64{}
	}
	if l.InitialCash <= 0 {
		l.InitialCash = l.Cash
	}
	return l, nil
}

func saveLedger(path string, l *Ledger) error {
	l.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func sameWeights(a, b map[string]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w-v > 1e-9 || v-w > 1e-9 {
			return false
		}
	}
	return true
}

func main() {
	cash := flag.Float64("cash", 10000, "初始模拟资金（仅在新建或 -reset 时生效）")
	ledgerPath := flag.String("ledger", "paper/ledger.json", "模拟盘账本 JSON 路径")
	reset := flag.Bool("reset", false, "清空账本、用最新收盘重新初始化")
	maxPremium := flag.Float64("max-premium", quant.DefaultPortfolioConfig().MaxPremium, "QDII/LOF 买入溢价率上限（默认 0.05=5%；0 关闭；回测已包含 skip 5% 过滤）")
	ordersPath := flag.String("orders", "data/orders.csv", "次日参考委托清单 CSV 输出路径（空字符串关闭）")
	cashYield := flag.Float64("cash-yield", quant.DefaultPortfolioConfig().CashYield, "现金年化收益率（默认 1.5%，按 244 日计入）")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	raw, err := quant.FetchRaw(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "抓取行情失败：", err)
		os.Exit(1)
	}
	m := buildMarket(raw)
	quotes := map[string]quant.PriceQuote{}
	if qs, qerr := quant.FetchTencentQuotes(ctx, &http.Client{Timeout: 20 * time.Second}); qerr == nil {
		for _, q := range qs {
			quotes[q.Code] = q
		}
	}
	if len(m.dates) == 0 {
		fmt.Fprintln(os.Stderr, "无共同交易日")
		os.Exit(1)
	}
	l, err := loadLedger(*ledgerPath, *cash, *reset)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取账本失败：", err)
		os.Exit(1)
	}

	var processDates []string
	changed := false
	if l.LastDate == "" {
		// 初始化：从最新收盘开始，等下一个交易日开盘建仓
		latest := m.dates[len(m.dates)-1]
		tw, err := targetWeights(raw, latest)
		if err != nil {
			fmt.Fprintln(os.Stderr, "生成目标权重失败：", err)
			os.Exit(1)
		}
		l.LastDate = latest
		l.PendingTargets = tw
		l.PeakEquity = l.Cash
		l.History = append(l.History, DayRecord{Date: latest, Equity: l.Cash, Cash: l.Cash, Drawdown: 0, Targets: tw})
		changed = true
		fmt.Printf("已初始化模拟盘：基准日 %s（%s 收盘生成目标权重，下一交易日开盘执行）\n", latest, latest)
	} else {
		// 每次运行都按最新收盘重算「下一交易日目标权重」并覆盖账本里的 pending_targets：
		// 这样即使策略或复权口径修正过，旧账本里的次日委托也不会停留在旧口径。
		if tw, terr := targetWeights(raw, l.LastDate); terr == nil {
			if !sameWeights(tw, l.PendingTargets) {
				l.PendingTargets = tw
				if n := len(l.History); n > 0 && l.History[n-1].Date == l.LastDate {
					l.History[n-1].Targets = tw
				}
				changed = true
				fmt.Printf("已按 %s 收盘重算下一交易日目标权重。\n", l.LastDate)
			}
		}
		start := sort.SearchStrings(m.dates, l.LastDate)
		if start < len(m.dates) && m.dates[start] == l.LastDate {
			start++
		}
		processDates = m.dates[start:]
		if len(processDates) == 0 {
			fmt.Printf("账本已是最新（%s），无新交易日需要处理。\n", l.LastDate)
		} else {
			changed = true
		}
	}
	for _, d := range processDates {
		if *cashYield > 0 {
			l.Cash *= 1 + *cashYield/244.0
		}
		corp := applyCorporateActions(l, raw, l.LastDate, d)
		trades := executeTargets(l, m, d, quotes, *maxPremium)
		eq := markToClose(l, m, d)
		if eq > l.PeakEquity {
			l.PeakEquity = eq
		}
		dd := 0.0
		if l.PeakEquity > 0 {
			dd = eq/l.PeakEquity - 1
		}
		tw, err := targetWeights(raw, d)
		if err != nil {
			fmt.Fprintln(os.Stderr, "生成目标权重失败：", err)
			os.Exit(1)
		}
		l.LastDate = d
		l.PendingTargets = tw
		l.History = append(l.History, DayRecord{Date: d, Equity: eq, Cash: l.Cash, Drawdown: dd, Targets: tw, Trades: trades, Corporate: corp})
		for _, c := range corp {
			fmt.Printf("%s 公司行为 %s：分红 %.4f/股 入账 %.2f 元，份额 ×%.4f（%d → %d 股）\n", d, c.Code, c.DivPerShare, c.Cash, c.ShareMult, c.SharesBefore, c.SharesAfter)
		}
		if len(trades) > 0 {
			fmt.Printf("%s 成交/提示 %d 条，收盘总资产 %.2f（回撤 %.2f%%）\n", d, len(trades), eq, dd*100)
		}
	}
	if changed {
		if err := saveLedger(*ledgerPath, l); err != nil {
			fmt.Fprintln(os.Stderr, "保存账本失败：", err)
			os.Exit(1)
		}
	}
	if *ordersPath != "" {
		if err := writeOrders(*ordersPath, l, m, quotes, *maxPremium); err != nil {
			fmt.Fprintln(os.Stderr, "写委托清单失败：", err)
		}
	}
	printStatus(l, m, quotes, *maxPremium)
}

func printStatus(l *Ledger, m *market, quotes map[string]quant.PriceQuote, maxPremium float64) {
	eq := l.History[len(l.History)-1].Equity
	dd := 0.0
	if l.PeakEquity > 0 {
		dd = eq/l.PeakEquity - 1
	}
	fmt.Printf("\n=== 模拟盘状态（%s 收盘） ===\n", l.LastDate)
	fmt.Printf("初始资金 %.2f | 现金 %.2f | 总资产 %.2f | 累计收益 %+.2f%% | 峰值 %.2f | 当前回撤 %.2f%%\n",
		l.InitialCash, l.Cash, eq, (eq/l.InitialCash-1)*100, l.PeakEquity, dd*100)
	if len(l.Positions) > 0 {
		fmt.Println("持仓：")
		codes := make([]string, 0, len(l.Positions))
		for c := range l.Positions {
			codes = append(codes, c)
		}
		sort.Strings(codes)
		for _, c := range codes {
			sh := l.Positions[c]
			px := 0.0
			if b, _, ok := m.bar(c, l.LastDate); ok {
				px = b.Close
			}
			val := float64(sh) * px
			extra := ""
			if q, ok := quotes[c]; ok && q.HasIOPV {
				extra = fmt.Sprintf(" 溢价 %+.1f%%", q.Premium*100)
			}
			fmt.Printf("  %s %6d 股 × %.3f = %.2f（占比 %.1f%%）%s\n", c, sh, px, val, val/eq*100, extra)
		}
	} else {
		fmt.Println("持仓：空仓（全部现金）")
	}
	fmt.Println("下一交易日目标权重（今日收盘生成）：")
	if len(l.PendingTargets) == 0 {
		fmt.Println("  空仓（全部现金）")
	} else {
		codes := make([]string, 0, len(l.PendingTargets))
		for c := range l.PendingTargets {
			codes = append(codes, c)
		}
		sort.Strings(codes)
		for _, c := range codes {
			fmt.Printf("  %s %.2f%%\n", c, l.PendingTargets[c]*100)
		}
		fmt.Printf("  现金 %.2f%%\n", (1-sumWeights(l.PendingTargets))*100)
	}
	if dd <= -0.15 {
		fmt.Println("⚠ 风控提示：当前回撤超过 15%，建议暂停开新仓并复盘。")
	} else if dd <= -0.10 {
		fmt.Println("⚠ 风控提示：当前回撤超过 10%，注意降仓/复核。")
	}
	if len(quotes) > 0 {
		if maxPremium > 0 {
			fmt.Printf("腾讯 IOPV 溢价（QDII/LOF，买入超过 %.1f%% 会跳过）：\n", maxPremium*100)
		} else {
			fmt.Println("腾讯 IOPV 溢价（QDII/LOF，仅展示；未启用买入过滤）：")
		}
		codes := make([]string, 0, len(quotes))
		for c := range quotes {
			if premiumFilterCode(c) {
				codes = append(codes, c)
			}
		}
		sort.Strings(codes)
		for _, c := range codes {
			q := quotes[c]
			if q.HasIOPV {
				fmt.Printf("  %s %.3f / IOPV %.3f = %+.2f%%\n", c, q.Price, q.IOPV, q.Premium*100)
			}
		}
	}
	for _, r := range l.History[len(l.History)-1].Trades {
		if r.Side == "skip-premium" {
			fmt.Printf("  跳过买入 %s：溢价 %.2f%% 超过上限 %.1f%%\n", r.Code, r.Premium*100, maxPremium*100)
		}
	}
	fmt.Println("说明：纸面模拟成交，不连接券商；实际开盘价、滑点与成交可能与模拟不同。")
}

func sumWeights(m map[string]float64) float64 {
	s := 0.0
	for _, v := range m {
		s += v
	}
	return s
}

// writeOrders 输出下一交易日的参考委托清单 CSV（按最新收盘价估算股数，供实盘前人工核对）。
// 仅作参考，不构成自动下单指令。已按 1% 再平衡容忍带过滤微小调仓，并标注高溢价跳过。
func writeOrders(path string, l *Ledger, m *market, quotes map[string]quant.PriceQuote, maxPremium float64) error {
	date := l.LastDate
	if len(l.History) > 0 {
		date = l.History[len(l.History)-1].Date
	}
	eq := l.Cash
	prices := map[string]float64{}
	for _, code := range m.codes {
		if b, _, ok := m.bar(code, date); ok {
			prices[code] = b.Close
			if sh := l.Positions[code]; sh > 0 {
				eq += float64(sh) * b.Close
			}
		}
	}
	band := quant.DefaultPortfolioConfig().RebalanceBand
	type row struct{ code, side, shares, price, weight, reason string }
	var out []row
	for _, code := range m.codes {
		px := prices[code]
		if px <= 0 || eq <= 0 {
			continue
		}
		w := l.PendingTargets[code]
		target := int(w*eq/(px*float64(lot))) * lot
		cur := l.Positions[code]
		if w > 0 && cur > 0 {
			curW := float64(cur) * px / eq
			if math.Abs(w-curW) <= band {
				continue
			}
		}
		delta := target - cur
		if delta == 0 {
			continue
		}
		side := "买入"
		reason := "目标权重"
		if delta < 0 {
			side = "卖出"
			delta = -delta
		} else if maxPremium > 0 && premiumFilterCode(code) {
			if q, ok := quotes[code]; ok && q.HasIOPV && q.Premium > maxPremium {
				side = "跳过买入"
				reason = fmt.Sprintf("溢价 %.1f%% > %.1f%%", q.Premium*100, maxPremium*100)
			}
		}
		out = append(out, row{code, side, fmt.Sprintf("%d", delta), fmt.Sprintf("%.3f", px), fmt.Sprintf("%.2f%%", w*100), reason})
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return err
	}
	cw := csv.NewWriter(f)
	_ = cw.Write([]string{"date", "code", "side", "shares", "ref_price", "target_weight", "reason"})
	for _, r := range out {
		_ = cw.Write([]string{date, r.code, r.side, r.shares, r.price, r.weight, r.reason})
	}
	cw.Flush()
	return cw.Error()
}
