//go:build js && wasm

package main

import (
	"syscall/js"

	"quantgoapp/internal/quant"
)

func main() {
	js.Global().Set("quantBuildSnapshot", js.FuncOf(quant.BuildSnapshotJSON))
	select {}
}
