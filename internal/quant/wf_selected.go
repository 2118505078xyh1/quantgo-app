package quant

// Code generated from data/wf_selection.json by cmd/wfselect -apply (2026-12-31 选参，用于 2027)。
// DO NOT EDIT MANUALLY：重新选参请运行 go run ./cmd/wfselect -period annual -apply 并重新生成。
import "fmt"

var wfSpecs2027 = map[string][]StrategySpec{
	"159915": {
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 30, TrailPct: 0.08, MaN: 0},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 30, TrailPct: 0.08, MaN: 20},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 30, TrailPct: 0.08, MaN: 50},
		},
	},
	"161226": {
		{
			Strategy: "macd0vol", MACD: &Params{Fast: 8, Slow: 20, Signal: 5}, Vol: &VolFilter{N: 20, MaxVol: 0.5},
		},
		{
			Strategy: "macd0vol", MACD: &Params{Fast: 8, Slow: 21, Signal: 5}, Vol: &VolFilter{N: 20, MaxVol: 0.5},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 12, TrailPct: 0.06, MaN: 50},
		},
	},
	"501018": {
		{
			Strategy: "macd0", MACD: &Params{Fast: 6, Slow: 12, Signal: 4},
		},
		{
			Strategy: "tech", Tech: &TechParams{Rule: "supertrend", A: 20, B: 0, C: 3, D: 0},
		},
		{
			Strategy: "macd0vol", MACD: &Params{Fast: 6, Slow: 12, Signal: 4}, Vol: &VolFilter{N: 30, MaxVol: 0.45},
		},
	},
	"510300": {
		{
			Strategy: "tech", Tech: &TechParams{Rule: "vol", A: 20, B: 20, C: 1.2, D: 0},
		},
		{
			Strategy: "ma", MA: &MAParams{N: 180, Hyst: 0.05},
		},
		{
			Strategy: "ma", MA: &MAParams{N: 200, Hyst: 0.05},
		},
	},
	"512690": {
		{
			Strategy: "macd0vol", MACD: &Params{Fast: 5, Slow: 20, Signal: 5}, Vol: &VolFilter{N: 20, MaxVol: 0.32},
		},
		{
			Strategy: "macd0vol", MACD: &Params{Fast: 6, Slow: 20, Signal: 5}, Vol: &VolFilter{N: 20, MaxVol: 0.32},
		},
		{
			Strategy: "macd0vol", MACD: &Params{Fast: 8, Slow: 21, Signal: 5}, Vol: &VolFilter{N: 20, MaxVol: 0.32},
		},
	},
	"512890": {
		{
			Strategy: "tech", Tech: &TechParams{Rule: "rsi", A: 21, B: 0, C: 35, D: 65},
		},
		{
			Strategy: "tech", Tech: &TechParams{Rule: "rsi", A: 21, B: 0, C: 40, D: 60},
		},
		{
			Strategy: "tech", Tech: &TechParams{Rule: "rsi", A: 9, B: 0, C: 30, D: 70},
		},
	},
	"513030": {
		{
			Strategy: "tech", Tech: &TechParams{Rule: "rsi", A: 14, B: 0, C: 20, D: 80},
		},
		{
			Strategy: "tech", Tech: &TechParams{Rule: "rsi", A: 21, B: 0, C: 20, D: 80},
		},
		{
			Strategy: "tech", Tech: &TechParams{Rule: "kdj", A: 30, B: 3, C: 3, D: 0},
		},
	},
	"513100": {
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 15, TrailPct: 0.04, MaN: 50},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 15, TrailPct: 0.03, MaN: 50},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 12, TrailPct: 0.04, MaN: 50},
		},
	},
	"513500": {
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 12, TrailPct: 0.04, MaN: 0},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 12, TrailPct: 0.04, MaN: 20},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 20, TrailPct: 0.04, MaN: 0},
		},
	},
	"513520": {
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 20, TrailPct: 0.05, MaN: 50},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 20, TrailPct: 0.05, MaN: 0},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 20, TrailPct: 0.05, MaN: 20},
		},
	},
	"515220": {
		{
			Strategy: "tech", Tech: &TechParams{Rule: "cci", A: 20, B: 0, C: -150, D: 150},
		},
		{
			Strategy: "tech", Tech: &TechParams{Rule: "rsi", A: 6, B: 0, C: 25, D: 75},
		},
		{
			Strategy: "tech", Tech: &TechParams{Rule: "rsi", A: 9, B: 0, C: 30, D: 70},
		},
	},
	"515880": {
		{
			Strategy: "tech", Tech: &TechParams{Rule: "supertrend", A: 20, B: 0, C: 3.5, D: 0},
		},
		{
			Strategy: "dualma", DualMA: &DualMAParams{Fast: 8, Slow: 40},
		},
		{
			Strategy: "tech", Tech: &TechParams{Rule: "rsi", A: 14, B: 0, C: 20, D: 80},
		},
	},
	"518880": {
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 30, TrailPct: 0.05, MaN: 100},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 15, TrailPct: 0.05, MaN: 50},
		},
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 25, TrailPct: 0.05, MaN: 100},
		},
	},
}

func init() {
	for i := range Assets {
		if specs, ok := wfSpecs2027[Assets[i].Code]; ok && len(specs) > 0 {
			Assets[i].EnsembleSpecs = specs
		}
	}
	_ = fmt.Sprintf
}
