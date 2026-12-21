package main

import (
	"net/http"
	"runtime"
	"time"

	"github.com/hongmengchen/harness-core/npmrelease"
)

var npmRegistry = "https://registry.npmjs.org"
var npmClient = &http.Client{Timeout: 5 * time.Minute}

func registryClient() npmrelease.Client {
	return npmrelease.Client{Registry: npmRegistry, HTTP: npmClient}
}

func fetchNpmRelease() (*releaseInfo, error) {
	meta, err := registryClient().Latest(repoSlug)
	if err != nil {
		return nil, err
	}
	return &releaseInfo{TagName: "v" + meta.Version, HTMLURL: "https://www.npmjs.com/package/@" + repoSlug,
		Assets: []releaseAsset{{Name: assetName(runtime.GOOS, runtime.GOARCH), URL: meta.URL}}, NpmIntegrity: meta.Integrity}, nil
}
func downloadNpmBinary(address, integrity, dir string, progress func(int64, int64)) (string, error) {
	return registryClient().Download(assetName(runtime.GOOS, runtime.GOARCH), address, integrity, dir, progress)
}
