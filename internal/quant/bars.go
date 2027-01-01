// Package quant 双 ETF 研究内核（纯 Go，不依赖 NSGo/UI，可单独测试）：
// 新浪日线/分钟线抓取解析、前复权、MACD0 信号、撮合回测、绩效与快照。
package quant

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Action 公司行为（前复权）：日期 Before 之前的价格乘 Factor。
type Action struct {
	Before string
	Factor float64
}

// ResearchStart 统一回测起点：指标仍用更早的数据预热，净值只从这一天之后计算。
const ResearchStart = "2021-01-01"

// StrategySpec 一条具体策略参数（用于参数集成/滚动选型）。
type StrategySpec struct {
	Strategy string        `json:"strategy"`
	Tread    *TREADParams  `json:"tread,omitempty"`
	MACD     *Params       `json:"macd,omitempty"`
	Vol      *VolFilter    `json:"vol,omitempty"`
	MA       *MAParams     `json:"ma,omitempty"`
	DualMA   *DualMAParams `json:"dualma,omitempty"`
	Tech     *TechParams   `json:"tech,omitempty"`
}

// Asset 一只研究标的。
type Asset struct {
	Code  string
	Name  string
	Kind  string
	Index string
	T1    bool
	// LimitPct 涨跌停幅度（0 = 默认 10%；创业板/科创板 ETF 为 20%）。
	LimitPct float64
	// Category 资产类别：股票 / 跨境 / 商品（用于组合层类别上限）。
	Category string
	// Ensemble 是否启用参数邻域等权集成（默认关闭：实测会明显降低收益，仅保留研究能力）。
	Ensemble bool
	// EnsembleSpecs 参数集成策略列表（滚动 walk-forward 选出的 topK）；非空时信号为它们等权平均。
	EnsembleSpecs []StrategySpec
	Strategy      string // "tread" / "macd0vol" / "macd0" / "ma" / "dualma" / "tech" / "hold"
	Actions       []Action
	MinuteScales  []int
	// 策略参数（nil = 用该策略默认值）；每只标的按网格搜索选定最强参数。
	Tread  *TREADParams
	MACD   *Params
	Vol    *VolFilter
	MA     *MAParams
	DualMA *DualMAParams
	Tech   *TechParams
}

// Options 返回该标的的回测撮合参数（按 T1 与涨跌停幅度设置）。
func (a Asset) Options() Options {
	o := DefaultOptions(a.T1)
	if a.LimitPct > 0 {
		o.LimitPct = a.LimitPct
	}
	return o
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

// effectiveTech 返回该标的的技术指标策略参数。
func (a Asset) effectiveTech() TechParams {
	if a.Tech != nil {
		return *a.Tech
	}
	return TechParams{Rule: "ema", A: 20}
}

// Assets 研究池：13 只 ETF，不再分主攻/分散，统一按各自信号 + 动量选强、等权持有。
//
// 公司行为来自新浪 hfq.js（前复权 = 事件前价格乘以因子）：
//   - 513100：2022-01-14 份额 1→5（拆分），此前 × 0.2；
//   - 512690：2021-05-17 份额 1→2（拆分），此前 × 0.5；
//     2021-12-31 每份分红 0.35 元（除息日收盘 0.965），此前 × 0.965/(0.965+0.35)；
//   - 513500：2022-03-30 份额 1→2（拆分），此前 × 0.5；
//   - 512890：2021-10-25 份额 1→2（拆分），此前 × 0.5；
//   - 510300：历年分红按除息日收盘折算（2019-01-16 起共 8 次，因子约 0.9747~0.9871）。
var Assets = []Asset{
	{
		Code: "512690", Name: "酒ETF鹏华", Kind: "股票型ETF · T+1", Index: "中证酒指数",
		Category: "股票",
		T1:       true, Strategy: "macd0vol",
		MACD: &Params{Fast: 6, Slow: 20, Signal: 5},
		Vol:  &VolFilter{N: 20, MaxVol: 0.35},
		Actions: []Action{
			{Before: "2021-05-17", Factor: 0.5},
			{Before: "2021-12-31", Factor: 0.965 / (0.965 + 0.35)},
		},
		MinuteScales: []int{60, 30},
	},
	{
		Code: "510300", Name: "沪深300ETF华泰柏瑞", Kind: "股票型ETF · T+1", Index: "沪深300",
		Category: "股票",
		T1:       true, Strategy: "tech",
		Tech: &TechParams{Rule: "dmi", A: 20, C: 20},
		Actions: []Action{
			{Before: "2019-01-16", Factor: 0.981493},
			{Before: "2019-12-11", Factor: 0.984351},
			{Before: "2021-01-18", Factor: 0.987108},
			{Before: "2022-01-19", Factor: 0.984552},
			{Before: "2023-01-16", Factor: 0.984787},
			{Before: "2024-01-18", Factor: 0.979323},
			{Before: "2025-06-18", Factor: 0.977956},
			{Before: "2026-01-19", Factor: 0.974697},
		},
	},
	{
		Code: "512890", Name: "红利低波ETF华泰柏瑞", Kind: "股票型ETF · T+1", Index: "中证红利低波动",
		Category: "股票",
		T1:       true, Strategy: "tech",
		Tech:    &TechParams{Rule: "rsi", A: 21, C: 35, D: 65},
		Actions: []Action{{Before: "2021-10-25", Factor: 0.5}},
	},
	{
		// 创业板/科创板 ETF 涨跌停为 ±20%。
		Code: "159915", Name: "创业板ETF易方达", Kind: "股票型ETF · T+1", Index: "创业板指",
		Category: "股票",
		T1:       true, LimitPct: 0.20, Strategy: "dualma",
		DualMA: &DualMAParams{Fast: 8, Slow: 30},
	},
	{
		Code: "515880", Name: "通信ETF国泰", Kind: "股票型ETF · T+1", Index: "中证全指通信设备",
		Category: "股票",
		T1:       true, Strategy: "tech",
		Tech: &TechParams{Rule: "supertrend", A: 20, C: 3.5},
		// 2026-02-03 份额 1→3、2026-07-06 份额 3→6（静态兜底；正常走动态 hfq）。
		Actions: []Action{
			{Before: "2026-02-03", Factor: 1.0 / 3.0},
			{Before: "2026-07-06", Factor: 0.5},
		},
	},
	{
		// 新浪日线从 2020-03-02 开始，满足 2021-01-01 起算（此前预热 2020-03~12）。
		Code: "515220", Name: "煤炭ETF国泰", Kind: "股票型ETF · T+1", Index: "中证煤炭",
		Category: "股票",
		T1:       true, Strategy: "tech",
		Tech: &TechParams{Rule: "cci", A: 20, C: -150, D: 150},
		// 历年分红与 2024-04-12 份额 1→2（静态兜底；正常走动态 hfq）。
		Actions: []Action{
			{Before: "2021-12-27", Factor: 0.961594},
			{Before: "2022-12-27", Factor: 0.982063},
			{Before: "2023-12-28", Factor: 0.978696},
			{Before: "2024-04-12", Factor: 0.5},
			{Before: "2024-12-24", Factor: 0.961637},
			{Before: "2025-12-24", Factor: 0.962894},
			{Before: "2026-12-31", Factor: 0.980328},
		},
	},
	{
		Code: "513100", Name: "纳指ETF国泰", Kind: "跨境ETF · T+0", Index: "纳斯达克100",
		Category: "跨境",
		T1:       false, Strategy: "tread",
		Tread:   &TREADParams{EntryN: 15, TrailPct: 0.04, MaN: 50},
		Actions: []Action{{Before: "2022-01-14", Factor: 0.2}},
	},
	{
		Code: "513500", Name: "标普500ETF博时", Kind: "跨境ETF · T+0", Index: "标普500",
		Category: "跨境",
		T1:       false, Strategy: "tread",
		Tread:   &TREADParams{EntryN: 12, TrailPct: 0.04, MaN: 0},
		Actions: []Action{{Before: "2022-03-30", Factor: 0.5}},
	},
	{
		Code: "513030", Name: "德国ETF华安", Kind: "跨境ETF · T+0", Index: "德国DAX",
		Category: "跨境",
		T1:       false, Strategy: "tech",
		Tech: &TechParams{Rule: "wr", A: 30, C: -85, D: -15},
	},
	{
		Code: "513520", Name: "日经ETF华夏", Kind: "跨境ETF · T+0", Index: "日经225",
		Category: "跨境",
		T1:       false, Strategy: "tread",
		Tread: &TREADParams{EntryN: 6, TrailPct: 0.08, MaN: 200},
	},
	{
		Code: "518880", Name: "黄金ETF华安", Kind: "商品ETF · T+0", Index: "上海金",
		Category: "商品",
		T1:       false, Strategy: "tread",
		Tread: &TREADParams{EntryN: 8, TrailPct: 0.05, MaN: 50},
	},
	{
		Code: "161226", Name: "国投白银LOF", Kind: "商品LOF · T+1", Index: "白银期货",
		Category: "商品",
		T1:       true, Strategy: "tread",
		Tread: &TREADParams{EntryN: 5, TrailPct: 0.06, MaN: 50},
	},
	{
		Code: "501018", Name: "南方原油LOF", Kind: "商品LOF · T+1", Index: "国际原油",
		Category: "商品",
		T1:       true, Strategy: "dualma",
		DualMA: &DualMAParams{Fast: 15, Slow: 18},
	},
}

// Symbols 代码 -> 新浪符号。
var Symbols = map[string]string{
	"513100": "sh513100", "512690": "sh512690",
	"518880": "sh518880", "161226": "sz161226", "501018": "sh501018",
	"513500": "sh513500", "510300": "sh510300",
	"513030": "sh513030", "513520": "sh513520",
	"512890": "sh512890", "159915": "sz159915", "515880": "sh515880",
	"515220": "sh515220",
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
	// HFQ 新浪 hfq.js 动态公司行为（每次抓取更新，优先于静态 Actions）。
	HFQ map[string][]HFQEvent `json:"hfq,omitempty"`
	// Premium 各标的每日开盘前已知的溢价率序列（价格/IOPV 或价格/最新净值 - 1），
	// 与 Daily 对齐；仅用于溢价过滤研究与模拟盘，缺失时不做过滤。
	Premium map[string][]float64 `json:"premium,omitempty"`
	// Signals 滚动 walk-forward 预计算信号（日期 -> 0..1）；存在时覆盖策略实时算出的历史信号，
	// 未覆盖的日期（如最新选参日/未来新增行情）回退到当前 Assets 策略信号。
	Signals map[string]map[string]float64 `json:"signals,omitempty"`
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
