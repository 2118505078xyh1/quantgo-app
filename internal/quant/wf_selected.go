package quant

// Code generated from data/wf_selection.json by cmd/wfselect -apply (2026-12-31 选参，用于 2027)。
// DO NOT EDIT MANUALLY：重新选参请运行 go run ./cmd/wfselect -period annual -rule single -apply 并重新生成。
var wfSpecs2027 = map[string][]StrategySpec{
	"159915": {
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 30, TrailPct: 0.08, MaN: 0},
		},
	},
	"161226": {
		{
			Strategy: "macd0vol", MACD: &Params{Fast: 8, Slow: 20, Signal: 5}, Vol: &VolFilter{N: 20, MaxVol: 0.5},
		},
	},
	"501018": {
		{
			Strategy: "macd0", MACD: &Params{Fast: 6, Slow: 12, Signal: 4},
		},
	},
	"510300": {
		{
			Strategy: "tech", Tech: &TechParams{Rule: "vol", A: 20, B: 20, C: 1.2, D: 0},
		},
	},
	"512690": {
		{
			Strategy: "macd0vol", MACD: &Params{Fast: 5, Slow: 20, Signal: 5}, Vol: &VolFilter{N: 20, MaxVol: 0.32},
		},
	},
	"512890": {
		{
			Strategy: "tech", Tech: &TechParams{Rule: "rsi", A: 21, B: 0, C: 35, D: 65},
		},
	},
	"513030": {
		{
			Strategy: "tech", Tech: &TechParams{Rule: "rsi", A: 14, B: 0, C: 20, D: 80},
		},
	},
	"513100": {
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 15, TrailPct: 0.04, MaN: 50},
		},
	},
	"513500": {
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 12, TrailPct: 0.04, MaN: 0},
		},
	},
	"513520": {
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 20, TrailPct: 0.05, MaN: 50},
		},
	},
	"515220": {
		{
			Strategy: "tech", Tech: &TechParams{Rule: "cci", A: 20, B: 0, C: -150, D: 150},
		},
	},
	"515880": {
		{
			Strategy: "tech", Tech: &TechParams{Rule: "supertrend", A: 20, B: 0, C: 3.5, D: 0},
		},
	},
	"518880": {
		{
			Strategy: "tread", Tread: &TREADParams{EntryN: 30, TrailPct: 0.05, MaN: 100},
		},
	},
}

func init() {
	for i := range Assets {
		if specs, ok := wfSpecs2027[Assets[i].Code]; ok && len(specs) > 0 {
			Assets[i].EnsembleSpecs = specs
		}
	}
}
