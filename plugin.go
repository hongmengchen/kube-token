package main

import (
	_ "embed"
	"fmt"
	"io"
	"os"

	"github.com/hongmengchen/harness-core/terminal"
)

//go:embed plugin.json
var pluginManifest []byte

const toolID = "kube-token"

func pluginInfo(args []string, out io.Writer) bool {
	handled, err := terminal.WriteManifest(args, out, pluginManifest)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	return handled
}
func inDesk() bool     { return terminal.InDesk(toolID) }
func exitHint() string { return terminal.ExitHint(toolID) }
