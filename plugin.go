package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/hongmengchen/harness-core/terminal"
)

//go:embed plugin.json
var pluginManifest []byte

//go:embed v2/plugin.json
var desktopManifest []byte

const toolID = "kube-token"

func pluginInfo(args []string, out io.Writer) bool {
	if len(args) != 1 {
		return false
	}
	if args[0] == "--hd-tui-v2" {
		_ = os.Setenv("HARNESS_DESK_PLUGIN", toolID)
		os.Args = os.Args[:1]
		return false
	}
	if args[0] != "--plugin-manifest" && args[0] != "--hd-manifest-v2" {
		return false
	}
	raw := pluginManifest
	if args[0] == "--hd-manifest-v2" {
		raw = desktopManifest
	}
	// The terminal and the HD ZIP can be built from the same revision at different versions.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if args[0] == "--hd-manifest-v2" && string(fields["version"]) != fmt.Sprintf("%q", version) {
		fmt.Fprintln(os.Stderr, "当前构建未绑定 HD 2 插件版本")
		os.Exit(1)
	}
	if string(fields["version"]) != fmt.Sprintf("%q", version) {
		fields["version"], _ = json.Marshal(version)
		raw, _ = json.Marshal(fields)
	}
	handled, err := terminal.WriteManifest([]string{"--plugin-manifest"}, out, raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	return handled
}
func inDesk() bool     { return terminal.InDesk(toolID) }
func exitHint() string { return terminal.ExitHint(toolID) }
