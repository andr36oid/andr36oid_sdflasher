package main

import (
	"fmt"
	"github.com/andr36oid/andr36oid-sdflasher/internal/cli"
	"github.com/andr36oid/andr36oid-sdflasher/internal/platform"
	"github.com/andr36oid/andr36oid-sdflasher/internal/ui"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "identify" {
		if err := cli.Identify(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	// Windows: ask for administrator rights once, here, instead of for every card job
	if platform.ElevateAtStart() {
		return
	}
	ui.Run()
}
