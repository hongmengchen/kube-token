package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
)

//go:embed v2/plugin.json
var harnessDeskManifest []byte

func handleV2(args []string, out io.Writer) bool {
	if len(args) != 1 {
		return false
	}
	switch args[0] {
	case "--hd-manifest-v2":
		_, _ = out.Write(harnessDeskManifest)
		return true
	case "--plugin-manifest":
		var manifest map[string]any
		if err := json.Unmarshal(harnessDeskManifest, &manifest); err != nil {
			fmt.Fprintln(out, err)
			return true
		}
		manifest["engines"] = map[string]any{"harnessTerminal": 1}
		encoded, err := json.Marshal(manifest)
		if err != nil {
			fmt.Fprintln(out, err)
			return true
		}
		_, _ = out.Write(encoded)
		return true
	case "--hd-check-v2":
		_, _ = fmt.Fprintln(out, `{"protocol":2,"status":"unknown","message":"暂时无法确认凭据状态"}`)
		return true
	default:
		return false
	}
}
