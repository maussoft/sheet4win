//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "sheet4win is a Windows application; build it with GOOS=windows (or use sheet4win-cli)")
	os.Exit(1)
}
