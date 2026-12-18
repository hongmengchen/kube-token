package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestNpmReleaseAndVerifiedBinary(t *testing.T) {
	binary := make([]byte, 150000)
	if _, err := rand.Read(binary); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	z := gzip.NewWriter(&archive)
	tw := tar.NewWriter(z)
	if err := tw.WriteHeader(&tar.Header{Name: "package/bin/" + assetName(runtime.GOOS, runtime.GOARCH), Mode: 0755, Size: int64(len(binary))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binary); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	hash := sha512.Sum512(archive.Bytes())
	integrity := "sha512-" + base64.StdEncoding.EncodeToString(hash[:])
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".tgz") {
			_, _ = w.Write(archive.Bytes())
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "@" + repoSlug, "version": "1.2.3", "dist": map[string]string{"tarball": server.URL + "/package.tgz", "integrity": integrity}})
	}))
	defer server.Close()
	oldRegistry, oldClient := npmRegistry, npmClient
	npmRegistry, npmClient = server.URL, server.Client()
	defer func() { npmRegistry, npmClient = oldRegistry, oldClient }()
	rel, err := fetchLatestRelease()
	if err != nil || rel.TagName != "v1.2.3" {
		t.Fatalf("release=%v err=%v", rel, err)
	}
	file, err := downloadNpmBinary(rel.Assets[0].URL, rel.NpmIntegrity, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(got, binary) {
		t.Fatalf("binary mismatch: %v", err)
	}
	bad := "sha512-" + base64.StdEncoding.EncodeToString(make([]byte, sha512.Size))
	if _, err = downloadNpmBinary(rel.Assets[0].URL, bad, t.TempDir(), nil); err == nil {
		t.Fatal("invalid integrity accepted")
	}
}

func TestNpmManagedUpgradeDoesNotReplacePackageBinary(t *testing.T) {
	t.Setenv("HMCK_NPM_MANAGED_TOOL", strings.TrimPrefix(repoSlug, "hongmengchen/"))
	if got := runUpgrade(nil); got == 0 {
		t.Fatal("npm-managed binary should require npm update")
	}
	if _, err := applyRelease(&releaseInfo{}); err == nil || !strings.Contains(err.Error(), "npm update -g") {
		t.Fatalf("npm-managed TUI update should be delegated: %v", err)
	}
}
