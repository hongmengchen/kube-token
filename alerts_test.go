package main

import (
	"encoding/base64"
	"encoding/json"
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

func TestKubeAlertScopeAndAuth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer private-token" || r.Method != "GET" {
			t.Error("wrong identity")
		}
		switch r.URL.Path {
		case "/ok/version":
			fmt.Fprint(w, `{"major":"1","minor":"30"}`)
		case "/denied/version":
			w.WriteHeader(403)
		case "/redirect/version":
			http.Redirect(w, r, "/ok/version", 302)
		case "/bad/version":
			http.Error(w, "private details", 401)
		case "/down/version":
			http.Error(w, "offline", 500)
		default:
			t.Error("unexpected endpoint")
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	base := `current-context: alpha
contexts:
- name: alpha
  context: {user: selected, cluster: local}
clusters:
- name: local
  cluster:
    certificate-authority-data: ` + ca + `
    server: ` + srv.URL + `/ok
users:
- name: ignored
  user: {exec: {command: not-an-executable}}
- name: selected
  user: {token: private-token}
`
	check := func(data, want string) credentialAlert {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		got := kubeAlert([]string{path}, path)
		encoded, _ := json.Marshal(got)
		if got.Problem != want || strings.Contains(string(encoded), "private") {
			t.Fatalf("got %+v want %q", got, want)
		}
		if b, _ := os.ReadFile(path); string(b) != data {
			t.Fatal("rewrote config")
		}
		return got
	}
	for endpoint, want := range map[string]string{"ok": "", "redirect": "offline", "bad": "invalid", "denied": "", "down": "offline"} {
		check(strings.Replace(base, "/ok", "/"+endpoint, 1), want)
	}
	if calls.Load() != 5 {
		t.Fatal("extra network call")
	}
	check(strings.Replace(base, "current-context: alpha", "current-context: missing", 1), "unreadable")
	check(strings.Replace(base, "selected, cluster", "ignored, cluster", 1), "")
	check(strings.Replace(base, "server:", "insecure-skip-tls-verify: true\n    server:", 1), "offline")
	check(strings.Replace(base, "https:", "http:", 1), "offline")
	check("users: [", "unreadable")
	for _, delta := range []int64{-5, 300} {
		exp := time.Now().Unix() + delta
		token := "a." + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d,"iat":1}`, exp))) + ".b"
		data := strings.Replace(base, "private-token", token, 1)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		got := kubeAlert([]string{path}, "other")
		if got.Other == nil || got.Other.ExpiresAt != exp || got.Other.IssuedAt != 1 {
			t.Fatal(got)
		}
		if delta < 0 {
			check(data, "")
		} else {
			// An expired secondary user cannot mask a current, expiring credential.
			other := data + "- name: old\n  user: {token: a.eyJleHAiOjF9.b}\n"
			got := check(strings.Replace(other, "https:", "http:", 1), "offline")
			if got.ExpiresAt != exp || got.Other == nil || got.Other.ExpiresAt != 1 {
				t.Fatal("current and secondary deadlines were not separated")
			}
		}
	}
	if calls.Load() != 5 {
		t.Fatal("probed unsafe or expired credential")
	}
	if got := kubeAlert(nil, path); got != (credentialAlert{}) {
		t.Fatal(got)
	}
}
