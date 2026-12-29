//go:build !js || !wasm

// Command wasm 只在 GOOS=js GOARCH=wasm 下编译为 quant.wasm（网页实时计算用）。
package main

import "fmt"

func main() {
	fmt.Println("cmd/wasm builds only for GOOS=js GOARCH=wasm")
}
