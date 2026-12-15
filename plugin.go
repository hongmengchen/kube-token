package main

import (
	_ "embed"
	"fmt"
	"io"
	"os"
)

//go:embed plugin.json
var pluginManifest []byte

// Handle metadata before any configuration, authentication or UI initialization.
func pluginInfo(args []string, out io.Writer) bool {
	if len(args) != 1 || args[0] != "--plugin-manifest" {
		return false
	}
	_, err := out.Write(pluginManifest)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	return true
}

func exitHint() string {
	if os.Getenv("HMCK_PLUGIN_PROTOCOL") == "1" {
		return "返回 Harness Terminal"
	}
	return "退出"
}
