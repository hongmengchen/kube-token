package main

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestBackgroundProbeRejectsIncompleteAndCancels(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stall/version":
			close(started)
			<-r.Context().Done()
			close(stopped)
		case "/short/version":
			w.Header().Set("Content-Length", "1024")
			fmt.Fprint(w, "{\"major\":\"1\"}")
		case "/huge/version":
			fmt.Fprint(w, "{\"major\":\"1\"}"+strings.Repeat(" ", 1<<20))
		default:
			t.Error("unexpected endpoint")
		}
	}))
	defer srv.Close()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	for _, mode := range []string{"short", "huge", "stall"} {
		t.Run(mode, func(t *testing.T) {
			var kc kubeConfig
			data := fmt.Sprintf("current-context: a\ncontexts: [{name: a, context: {user: u, cluster: c}}]\nusers: [{name: u, user: {token: fixture}}]\nclusters: [{name: c, cluster: {server: %s/%s, certificate-authority-data: %s}}]", srv.URL, mode, ca)
			if err := yaml.Unmarshal([]byte(data), &kc); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			if mode == "stall" {
				go func() {
					select {
					case <-started:
						cancel()
					case <-ctx.Done():
					}
				}()
			}
			issue, status := checkCurrentContext(ctx, "fixture", &kc)
			if issue != "offline" || status != hdUnknown {
				t.Fatalf("got %s %s", issue, status)
			}
			if mode == "stall" {
				if ctx.Err() != context.Canceled {
					t.Fatal("probe missed cancellation")
				}
				select {
				case <-stopped:
				case <-time.After(2 * time.Second):
					t.Fatal("server request still running")
				}
			}
		})
	}
}
