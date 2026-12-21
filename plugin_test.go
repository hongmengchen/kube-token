package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestPluginContract(t *testing.T) {
	var out bytes.Buffer
	if !pluginInfo([]string{"--plugin-manifest"}, &out) {
		t.Fatal("missing manifest")
	}
	var m struct {
		Schema                           int
		ID, Version, Runtime, Repository string
		Engines                          struct{ HarnessTerminal int }
		Contributes                      struct {
			Launch string
			Skill  bool
		}
		Platforms []string
	}
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.Schema != 1 || m.ID != "kube-token" || m.Repository != "hongmengchen/"+m.ID || m.Version != version ||
		m.Runtime != "tui" || m.Engines.HarnessTerminal != 1 || m.Contributes.Launch != "foreground" ||
		!m.Contributes.Skill || len(m.Platforms) != 6 {
		t.Fatal("incompatible plugin.json")
	}
	if pluginInfo([]string{"version"}, &out) || pluginInfo(nil, &out) {
		t.Fatal("legacy entry point intercepted")
	}
	t.Setenv("HMCK_PLUGIN_PROTOCOL", "1")
	if exitHint() != "返回 Harness Terminal" {
		t.Fatal("missing return hint")
	}
	t.Setenv("HMCK_PLUGIN_PROTOCOL", "")
	if exitHint() != "退出" {
		t.Fatal("standalone exit")
	}
}

func TestDeskIntegration(t *testing.T) {
	t.Setenv("HARNESS_DESK_PLUGIN", "kube-token")
	if exitHint() != "返回 Harness Desk" {
		t.Fatal("wrong host hint")
	}
	t.Setenv("HARNESS_DESK_PLUGIN", "other")
	if inDesk() {
		t.Fatal("unrelated plugin marker")
	}
}
