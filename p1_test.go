package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHDListReturnsExpiryTimestamp(t *testing.T) {
	path := isolateKubeconfig(t)
	expiry := time.Now().Truncate(time.Second).Add(5 * time.Minute)
	writeExpiryKubeconfig(t, path, expiry)
	v, err := handleHDMethod("list", nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(map[string]any)["entries"].([]map[string]any)
	if len(rows) != 1 || rows[0]["expiresAt"] != expiry.UnixMilli() || rows[0]["soon"] != true {
		t.Fatal("expected an expiry timestamp and a warning for the five-minute token")
	}
}

func isolateKubeconfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "PATH"} {
		t.Setenv(key, home)
	}
	path := filepath.Join(home, "config")
	t.Setenv("KUBECONFIG", path)
	return path
}

func writeExpiryKubeconfig(t *testing.T, path string, expiry time.Time) {
	t.Helper()
	fixture := fmt.Sprintf(`current-context: test
contexts: [{name: test, context: {user: test-user, cluster: test-cluster}}]
clusters: [{name: test-cluster, cluster: {server: https://cluster.example.invalid}}]
users: [{name: test-user, user: {token: %s}}]
`, makeJWT(t, expiry.Unix()))
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestScheduledRefreshHonorsOptInAndFailureThrottle(t *testing.T) {
	path := isolateKubeconfig(t)
	isolateVaultConfig(t)
	oldLookup := findVaultCLI
	findVaultCLI = func() string { return "" }
	t.Cleanup(func() { findVaultCLI = oldLookup })
	writeExpiryKubeconfig(t, path, time.Now().Add(-time.Minute))
	var requests atomic.Int32
	vault := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"errors":["server-provided-private-detail"]}`)
	}))
	defer vault.Close()
	cfg := testVaultConfig(vault.URL)
	if _, err := saveVaultSession(cfg, vaultSession{Token: "vault-client"}); err != nil {
		t.Fatal(err)
	}
	if _, err := saveVaultConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if code := runRefresh([]string{"--if-expiring"}); code != 0 || requests.Load() != 0 {
		t.Fatal("disabled automatic refresh must skip the Vault request")
	}
	cfg.AutoUpdate = true
	if _, err := saveVaultConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if code := runRefresh([]string{"--if-expiring"}); code != 1 || requests.Load() != 1 {
		t.Fatal("first automatic attempt must report failure")
	}
	if code := runRefresh([]string{"--if-expiring"}); code != 0 || requests.Load() != 1 {
		t.Fatal("failure throttle must apply to a subsequent invocation")
	}
	v, err := handleHDMethod("autoRefreshStatus", nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(v)
	if err != nil || !strings.Contains(string(data), `"lastStatus":"failed"`) || strings.Contains(string(data), "server-provided-private-detail") {
		t.Fatal("the GUI must receive failure status without the Vault response")
	}
}

func TestVaultPresetMigrationAndDeleteLast(t *testing.T) {
	isolateVaultConfig(t)
	path, err := vaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	legacy := "addr: https://vault.example.com\nsecret:\n  path: demo/creds/read\n  params:\n    kubernetes_namespace: default\n    password: fixture-password\n"
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	status, err := handleHDMethod("vaultPresets", nil)
	if err != nil {
		t.Fatal(err)
	}
	view, _ := json.Marshal(status)
	if !strings.Contains(string(view), `"active":"默认"`) || strings.Contains(string(view), "fixture-password") {
		t.Fatal("legacy migration must display a default preset without credential parameters")
	}
	if _, err := handleHDMethod("vaultPresets", []json.RawMessage{json.RawMessage(`{"action":"delete","name":"默认"}`)}); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadVaultConfig()
	if err != nil || cfg == nil || len(cfg.Presets) != 0 || cfg.ActivePreset != "" {
		t.Fatal("deleting the last preset must persist across reloads")
	}
}
