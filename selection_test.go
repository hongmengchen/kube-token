package main

import (
	"encoding/base64"
	"encoding/pem"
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

func testCA(s *httptest.Server) string {
	return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))
}

func TestVerifySelectedUserAndCluster(t *testing.T) {
	kubectl, _ := findKubectl()
	t.Setenv("PATH", t.TempDir())
	current := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("contacted current-context")
	}))
	defer current.Close()
	var calls atomic.Int32
	selected := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/selected/version" || r.Method != "GET" {
			t.Error("unexpected request")
		}
		if r.Header.Get("Authorization") != "Bearer k8s-token" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{"major":"1","minor":"32"}`)
	}))
	defer selected.Close()
	config := fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: default
contexts:
- name: default
  context: {user: alice, cluster: current}
- name: other
  context: {user: bob, cluster: target}
clusters:
- name: current
  cluster: {server: %s, certificate-authority-data: %s}
- name: target
  cluster: {server: %s/selected, certificate-authority-data: %s}
users:
- name: alice
  user: {token: original}
- name: bob
  user: {token: previous}
`, current.URL, testCA(current), selected.URL, testCA(selected))
	for _, mode := range []string{"cli", "tui", "kubectl", "refresh", "rejected", "changed", "duplicate", "missing", "wrong-token"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config")
			write := func(data string) {
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(config)
			es, err := loadEntries(path)
			if err != nil || len(es) != 2 {
				t.Fatal(err)
			}
			e := es[1]
			before := calls.Load()
			switch mode {
			case "cli":
				if code := runSet("k8s-token", "bob", path, es, false, false); code != 0 {
					t.Fatal(code)
				}
			case "tui", "kubectl":
				writer := ""
				if mode == "kubectl" {
					if kubectl == "" {
						t.Skip("kubectl not installed")
					}
					writer = kubectl
				}
				msg := applyCmd(e, "k8s-token", writer)().(applyDoneMsg)
				if msg.err != nil || !strings.Contains(msg.verify, "1.32") {
					t.Fatal(msg.err)
				}
			case "refresh":
				home := isolateVaultConfig(t)
				t.Setenv("USERPROFILE", home)
				t.Setenv("HOME", home)
				t.Setenv("KUBECONFIG", path)
				t.Setenv("VAULT_TOKEN", "vault-client")
				srv, _ := fakeVaultSession(t)
				cfg := testVaultConfig(srv.URL)
				cfg.Target = vaultTarget{File: path, User: "bob"}
				if _, err := saveVaultConfig(cfg); err != nil {
					t.Fatal(err)
				}
				if code := runRefresh([]string{"--force"}); code != 0 {
					t.Fatal(code)
				}
			case "rejected":
				if code := runSet("invalid", "bob", path, es, false, false); code != 2 {
					t.Fatal(code)
				}
			default:
				switch mode {
				case "changed":
					write(strings.Replace(config, selected.URL+"/selected", current.URL, 1))
				case "duplicate":
					write(config + "- name: bob\n  user: {token: previous}\n")
				case "missing":
					write(strings.Replace(config, "cluster: target", "cluster: absent", 1))
				case "wrong-token":
					write(strings.Replace(config, "previous", "different", 1))
				}
				if _, err := applyTokenWith(e, "k8s-token", ""); err == nil {
					t.Fatal("stale entry written")
				}
				if _, err := verifyEntry(e, "previous"); err == nil || calls.Load() != before {
					t.Fatal("stale selection probed")
				}
				return
			}
			if calls.Load() != before+1 {
				t.Fatal("selected cluster not probed once")
			}
			after, err := loadEntries(path)
			if err != nil || !after[0].IsCurrent || after[0].Token != "original" {
				t.Fatal("current credential changed")
			}
		})
	}
}

func TestKubeHDCheck(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".kube")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if hdCheck() != hdUnknown {
		t.Fatal("missing")
	}
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/ok/version":
			fmt.Fprint(w, `{"major":"1","minor":"30"}`)
		case "/bad/version":
			http.Error(w, "private", 401)
		case "/deny/version":
			w.WriteHeader(403)
		case "/down/version":
			w.WriteHeader(500)
		default:
			fmt.Fprint(w, "login page")
		}
	}))
	defer srv.Close()
	jwt := func(delta int64) string {
		return "a." + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, time.Now().Unix()+delta))) + ".b"
	}
	for _, tc := range []struct {
		endpoint, auth string
		want           hdStatus
		probe          bool
	}{
		{"ok", "token: secret", hdOK, true},
		{"ok", "token: " + jwt(300), hdExpiring, true},
		{"ok", "token: " + jwt(-1), hdInvalid, false},
		{"ok", "token: secret, exec: {command: never}", hdUnknown, false},
		{"ok", "token: secret, tokenFile: missing", hdUnknown, false},
		{"deny", "token: secret", hdUnknown, true},
		{"bad", "token: secret", hdInvalid, true},
		{"down", "token: secret", hdUnknown, true},
		{"html", "token: secret", hdUnknown, true},
	} {
		body := fmt.Sprintf(`current-context: a
contexts: [{name: a, context: {cluster: c, user: selected}}]
clusters: [{name: c, cluster: {server: %s/%s, certificate-authority-data: %s}}]
users:
- {name: unused, user: {token: a.eyJleHAiOjF9.b}}
- {name: selected, user: {%s}}
`, srv.URL, tc.endpoint, testCA(srv), tc.auth)
		path := filepath.Join(dir, "config")
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		before := calls.Load()
		if got := hdCheck(); got != tc.want || (calls.Load() != before) != tc.probe {
			t.Fatalf("%s: %s want %s", tc.endpoint, got, tc.want)
		}
		if b, _ := os.ReadFile(path); string(b) != body {
			t.Fatal("config modified")
		}
	}
}
