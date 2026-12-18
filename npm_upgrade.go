package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var npmRegistry = "https://registry.npmjs.org"
var npmClient = &http.Client{Timeout: 5 * time.Minute}
var npmStableVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func fetchNpmRelease() (*releaseInfo, error) {
	address := strings.TrimRight(npmRegistry, "/") + "/" + url.PathEscape("@"+repoSlug) + "/latest"
	resp, err := npmClient.Get(address)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("npm registry: %s", resp.Status)
	}
	var meta struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Dist    struct {
			Tarball   string `json:"tarball"`
			Integrity string `json:"integrity"`
		} `json:"dist"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&meta); err != nil {
		return nil, err
	}
	if meta.Name != "@"+repoSlug || !npmStableVersion.MatchString(meta.Version) {
		return nil, fmt.Errorf("npm 返回了无效的包或版本")
	}
	if _, err := npmIntegrity(meta.Dist.Tarball, meta.Dist.Integrity); err != nil {
		return nil, err
	}
	return &releaseInfo{TagName: "v" + meta.Version, HTMLURL: "https://www.npmjs.com/package/@" + repoSlug,
		Assets: []releaseAsset{{Name: assetName(runtime.GOOS, runtime.GOARCH), URL: meta.Dist.Tarball}}, NpmIntegrity: meta.Dist.Integrity}, nil
}

func npmIntegrity(address, integrity string) ([]byte, error) {
	u, err := url.Parse(address)
	registry, registryErr := url.Parse(npmRegistry)
	if err != nil || registryErr != nil || u.Scheme != "https" || u.Host != registry.Host || u.User != nil {
		return nil, fmt.Errorf("npm 下载地址无效")
	}
	if !strings.HasPrefix(integrity, "sha512-") {
		return nil, fmt.Errorf("npm 摘要无效")
	}
	want, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(integrity, "sha512-"))
	if err != nil || len(want) != sha512.Size {
		return nil, fmt.Errorf("npm 摘要无效")
	}
	return want, nil
}

func downloadNpmBinary(address, integrity, dir string, progress func(int64, int64)) (string, error) {
	want, err := npmIntegrity(address, integrity)
	if err != nil {
		return "", err
	}
	resp, err := npmClient.Get(address)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("npm 下载失败: %s", resp.Status)
	}
	archive, err := os.CreateTemp(dir, ".npm-release-*")
	if err != nil {
		return "", err
	}
	archivePath := archive.Name()
	defer os.Remove(archivePath)
	hash := sha512.New()
	reader := io.Reader(io.LimitReader(resp.Body, 150_000_001))
	if progress != nil {
		reader = &npmProgressReader{reader: reader, total: resp.ContentLength, progress: progress}
	}
	n, copyErr := io.Copy(io.MultiWriter(archive, hash), reader)
	closeErr := archive.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n > 150_000_000 || subtle.ConstantTimeCompare(hash.Sum(nil), want) != 1 {
		return "", fmt.Errorf("npm 包摘要不匹配")
	}
	file, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer file.Close()
	z, err := gzip.NewReader(file)
	if err != nil {
		return "", err
	}
	defer z.Close()
	readerTar := tar.NewReader(z)
	for {
		header, err := readerTar.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if header.Name != "package/bin/"+assetName(runtime.GOOS, runtime.GOARCH) {
			continue
		}
		if header.Typeflag != tar.TypeReg || header.Size < 100000 || header.Size > 100_000_000 {
			return "", fmt.Errorf("npm 程序无效")
		}
		out, err := os.CreateTemp(dir, ".npm-binary-*")
		if err != nil {
			return "", err
		}
		name := out.Name()
		_, err = io.Copy(out, readerTar)
		closeErr := out.Close()
		if err != nil || closeErr != nil {
			os.Remove(name)
			if err == nil {
				err = closeErr
			}
			return "", err
		}
		if err = os.Chmod(name, 0755); err != nil {
			os.Remove(name)
			return "", err
		}
		return filepath.Clean(name), nil
	}
	return "", fmt.Errorf("npm 包缺少本平台程序")
}

type npmProgressReader struct {
	reader      io.Reader
	done, total int64
	progress    func(int64, int64)
}

func (r *npmProgressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.done += int64(n)
	r.progress(r.done, r.total)
	return n, err
}
