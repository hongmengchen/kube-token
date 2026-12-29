package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScheduleXMLAndSilentAction(t *testing.T) {
	path := filepath.Join("scheduler 中文 & a b", schedulerGUI)
	at := time.Date(2026, 12, 28, 9, 30, 0, 0, time.FixedZone("UTC+8", 8*3600))
	action := taskAction{Command: path}
	text := refreshTaskXML("S-1-5-21-1000", action, at)
	for _, s := range []string{
		"<LogonType>InteractiveToken</LogonType>", "<RunLevel>LeastPrivilege</RunLevel>",
		"<MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>",
		"<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>",
		"<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>",
		"<StartWhenAvailable>true</StartWhenAvailable>", "<ExecutionTimeLimit>PT2M</ExecutionTimeLimit>",
		"<Interval>PT1M</Interval>", "<StartBoundary>2026-12-28T01:30:00Z</StartBoundary>", "&amp;",
	} {
		if !strings.Contains(text, s) {
			t.Errorf("missing %s", s)
		}
	}
	def, err := parseTask(text)
	if err != nil || len(def.Actions) != 1 || def.Actions[0] != action || def.info().NextRunAt != at.UnixMilli() || def.info().Legacy {
		t.Fatalf("incorrect registration: %#v %v", def, err)
	}
	if strings.Contains(text, "<Arguments>") || strings.Contains(text, "<Hidden>") {
		t.Fatal("GUI launcher takes no arguments and task remains visible")
	}
	if strings.Contains(refreshTaskXML("example", action, time.Time{}), "<TimeTrigger>") {
		t.Fatal("dormant schedule must have no timer")
	}
	script := taskAction{"wscript.exe", `//B //NoLogo "C:\测试 & local\refresh.vbs"`}
	def, err = parseTask(refreshTaskXML("sample", script, at))
	if err != nil || def.Actions[0] != script {
		t.Fatal("launcher quotes changed")
	}
	if !strings.Contains(schedulerVBS, `Chr(34) & runner & Chr(34) & " refresh --if-expiring", 0, True`) || !strings.Contains(schedulerVBS, "WScript.Quit rc") {
		t.Fatal("source launcher must wait and return the exit code")
	}
}

func TestNextRefreshTracksExpiry(t *testing.T) {
	now := time.Unix(1700000000, 0)
	future := Entry{HasExp: true, Expiry: now.Add(3 * time.Hour)}
	for _, tc := range []struct {
		name    string
		entry   Entry
		enabled bool
		state   autoRefreshState
		wait    time.Duration
	}{
		{"long lived", future, true, autoRefreshState{}, 170 * time.Minute},
		{"disabled", future, false, autoRefreshState{}, 0},
		{"no expiry", Entry{}, true, autoRefreshState{}, 0},
		{"provider", Entry{HasExp: true, HasExec: true, Expiry: now}, true, autoRefreshState{}, 0},
		{"expired", Entry{HasExp: true, Expiry: now}, true, autoRefreshState{}, time.Minute},
		{"few seconds", Entry{HasExp: true, Expiry: now.Add(30 * time.Second)}, true, autoRefreshState{}, 15 * time.Second},
		{"renewed short lifetime", Entry{HasExp: true, Expiry: now.Add(8 * time.Minute)}, true, autoRefreshState{LastSuccessAt: now.UnixMilli()}, 4 * time.Minute},
		{"failure", Entry{HasExp: true, Expiry: now}, true, autoRefreshState{LastStatus: "failed", LastRunAt: now.UnixMilli()}, autoRefreshFailureThrottle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var want time.Time
			if tc.wait != 0 {
				want = now.Add(tc.wait)
			}
			got := nextRefresh(now, tc.entry, tc.enabled, tc.state)
			if !got.Equal(want) {
				t.Errorf("got %v want %v", got, want)
			}
		})
	}
}

type fakeRegistry struct {
	xml              string
	fail             bool
	creates, updates int
}

func (r *fakeRegistry) lookup() (string, error) { return r.xml, nil }
func (r *fakeRegistry) register(doc string, create bool) error {
	if r.fail {
		return errors.New("registration rejected")
	}
	if create {
		r.creates++
	} else {
		if r.xml == "" {
			return errors.New("must not recreate")
		}
		r.updates++
	}
	r.xml = doc
	return nil
}
func (r *fakeRegistry) remove() error {
	if r.fail {
		return errors.New("removal rejected")
	}
	r.xml = ""
	return nil
}
func TestRefreshScheduleMigrationAndRemoval(t *testing.T) {
	old := nativeLauncher
	nativeLauncher = []byte("test helper")
	t.Cleanup(func() { nativeLauncher = old })
	home := t.TempDir()
	dir := filepath.Join(home, "test 空格", "scheduler")
	source := filepath.Join(home, "source.exe")
	if err := os.WriteFile(source, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join(dir, schedulerCLI)
	if err := writeLocalState(runner, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, schedulerScript), []byte("old helper"), 0600); err != nil {
		t.Fatal(err)
	}
	r := &fakeRegistry{xml: refreshTaskXML("example", taskAction{runner, "refresh --if-expiring"}, time.Now())}
	s := scheduler{r, "example", dir, source}
	if info, err := s.manage("status", nil); err != nil || !info.Installed || !info.Legacy {
		t.Fatal("missing old task")
	}
	at := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	next := func() time.Time { return at }
	r.fail = true
	if _, err := s.manage("install", next); err == nil {
		t.Fatal("register should have failed")
	}
	if b, _ := os.ReadFile(runner); string(b) != "old" {
		t.Fatal("old task lost runner")
	}
	r.fail = false
	for i := 0; i < 2; i++ {
		info, err := s.manage("install", next)
		if err != nil || !info.Installed || info.Legacy || info.NextRunAt != at.UnixMilli() {
			t.Fatalf("install failed %+v %v", info, err)
		}
	}
	if !strings.Contains(r.xml, schedulerGUI) || strings.Contains(r.xml, "<Command>"+runner+"</Command>") {
		t.Fatal("direct console action")
	}
	at = at.Add(3 * time.Hour)
	if _, err := s.manage("rearm", next); err != nil || r.creates != 2 || r.updates != 1 {
		t.Fatal("rearm must update only")
	}
	if _, err := s.manage("rearm", next); err != nil || r.updates != 1 {
		t.Fatal("identical timer should not be rewritten")
	}
	r.fail = true
	if _, err := s.manage("remove", nil); err == nil {
		t.Fatal("deletion should have failed")
	}
	if _, err := os.Stat(runner); err != nil {
		t.Fatal("failed task deletion must leave runner in place")
	}
	r.fail = false
	for _, action := range []string{"remove", "remove", "rearm", "status"} {
		if info, err := s.manage(action, nil); err != nil || info.Installed {
			t.Fatalf("%s: %v", action, err)
		}
	}
	for _, name := range []string{schedulerScript, schedulerGUI, schedulerCLI} {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("helper was left on disk")
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "keep")); string(b) != "untouched" {
		t.Fatal("unrelated file was removed")
	}
}
