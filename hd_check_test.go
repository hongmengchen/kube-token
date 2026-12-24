package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestHD2NativeManifest(t *testing.T) {
	data, err := os.ReadFile("v2/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		ID, Name, Version string
		Protocol          int
		Engines           struct{ HarnessDesk string }
		Platforms         []string
		Entries           struct {
			GUI     string
			Service struct {
				Runtime, File string
				Args          []string
			}
			CLI, TUI struct{ Runtime, File string }
		}
		Methods, Permissions []string
		Contributes          struct {
			Label      string
			Background bool
		}
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != toolID || m.Name == "" || m.Protocol != 2 || !regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`).MatchString(m.Version) || m.Engines.HarnessDesk != "^2.0.0" ||
		len(m.Platforms) != 1 || m.Platforms[0] != "win32-x64" || m.Entries.GUI != "ui/index.html" ||
		len(m.Methods) == 0 || m.Permissions == nil || len(m.Permissions) != 0 ||
		m.Contributes.Label == "" || !m.Contributes.Background {
		t.Fatal("invalid HD 2 manifest")
	}
	for key, entry := range map[string]struct{ Runtime, File string }{"cli": m.Entries.CLI, "tui": m.Entries.TUI} {
		if entry.Runtime != "native" || entry.File != toolID+".exe" {
			t.Fatalf("invalid %s", key)
		}
	}
	if service := m.Entries.Service; service.Runtime != "native" || service.File != toolID+".exe" || len(service.Args) != 1 || service.Args[0] != "hd-service" {
		t.Fatal("invalid service")
	}
}

func TestHD2RedactedOutput(t *testing.T) {
	for _, status := range []hdStatus{hdOK, hdExpiring, hdInvalid, hdUnknown, "private-details"} {
		var out bytes.Buffer
		if err := writeHDCheck(&out, status); err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if status == "private-details" {
			status = hdUnknown
		}
		msg, ok := result["message"].(string)
		if len(result) != 3 || result["protocol"] != float64(2) || result["status"] != string(status) || !ok || msg == "" ||
			bytes.Count(out.Bytes(), []byte("\n")) != 1 || bytes.Contains(out.Bytes(), []byte("private")) {
			t.Fatal("unexpected HD output")
		}
	}
}

// Exercise the real command dispatch with isolated I/O. No process or TTY is needed.
func TestHD2CLI(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME", "PATH"} {
		t.Setenv(key, home)
	}
	t.Setenv("KUBECONFIG", "")
	check := func(want hdStatus) {
		t.Helper()
		in, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		out, err := os.CreateTemp(t.TempDir(), "stdout")
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		errOut, err := os.CreateTemp(t.TempDir(), "stderr")
		if err != nil {
			t.Fatal(err)
		}
		defer errOut.Close()
		args, stdin, stdout, stderr := os.Args, os.Stdin, os.Stdout, os.Stderr
		defer func() { os.Args, os.Stdin, os.Stdout, os.Stderr = args, stdin, stdout, stderr }()
		os.Args, os.Stdin, os.Stdout, os.Stderr = []string{toolID, "--hd-check-v2"}, in, out, errOut
		main()
		if pos, err := errOut.Seek(0, io.SeekCurrent); err != nil || pos != 0 {
			t.Fatal("unexpected stderr")
		}
		if _, err := out.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(out)
		var expected bytes.Buffer
		if err != nil || writeHDCheck(&expected, want) != nil || !bytes.Equal(got, expected.Bytes()) {
			t.Fatal("unexpected stdout")
		}
	}
	check(hdUnknown)
	dir := filepath.Join(home, ".kube")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(dir, "config")
	config := `current-context: private
contexts: [{name: private, context: {user: user, cluster: cluster}}]
clusters: [{name: cluster, cluster: {server: https://private.example.invalid}}]
users: [{name: user, user: {token: a.eyJleHAiOjF9.b}}]
`
	if err := os.WriteFile(fixture, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	check(hdInvalid)
	if after, err := os.ReadFile(fixture); err != nil || !bytes.Equal(before, after) {
		t.Fatal("fixture modified")
	}
}
