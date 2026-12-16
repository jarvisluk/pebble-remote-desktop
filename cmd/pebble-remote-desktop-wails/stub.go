//go:build !wails

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "pebble-remote-desktop-wails requires building with '-tags wails' and github.com/wailsapp/wails/v3 in go.mod (make desktop-wails).")
	os.Exit(1)
}
