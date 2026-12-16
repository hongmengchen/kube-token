package main

import (
	"strings"
	"testing"
)

func TestVaultKeepsUserList(t *testing.T) {
	m := model{entries: []Entry{{User: "fixture-user", File: "fixture.yml"}}, state: viewWorking, width: 110, height: 28, workText: "获取测试凭据"}
	if s := m.View(); !strings.Contains(s, "fixture-user") || !strings.Contains(s, m.workText) {
		t.Fatal(s)
	}
}
