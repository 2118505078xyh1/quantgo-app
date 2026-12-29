//go:build js && wasm

package quant

import (
	"encoding/json"
	"syscall/js"
)

// BuildSnapshotJSON 是网页 WebAssembly 的入口：输入 RawData JSON 字符串，返回 Snapshot JSON 字符串。
// 这样网页可以直连新浪行情、在浏览器里用同一套 Go 内核实时重算整个看板，不再依赖 Actions 定时任务。
func BuildSnapshotJSON(this js.Value, args []js.Value) any {
	fail := func(err error) any {
		b, _ := json.Marshal(map[string]string{"error": err.Error()})
		return string(b)
	}
	if len(args) < 1 {
		return string(`{"error":"missing raw data"}`)
	}
	var raw RawData
	if err := json.Unmarshal([]byte(args[0].String()), &raw); err != nil {
		return fail(err)
	}
	snap := BuildSnapshot(raw)
	data, err := json.Marshal(snap)
	if err != nil {
		return fail(err)
	}
	return string(data)
}
