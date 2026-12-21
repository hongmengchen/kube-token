package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/hongmengchen/harness-core/terminal"
)

// Report only timing and a fixed status code. No paths, identities, tokens or server messages.
type credentialAlert = terminal.CredentialAlert

func printCredentialAlert() {
	home, err := os.UserHomeDir()
	if err != nil {
		_ = json.NewEncoder(os.Stdout).Encode(credentialAlert{Problem: "unreadable"})
		return
	}
	_ = json.NewEncoder(os.Stdout).Encode(kubeAlert(kubeconfigPaths(), filepath.Join(home, ".kube", "config")))
}

func kubeAlert(paths []string, primary string) (result credentialAlert) {
	for _, file := range paths {
		data, err := os.ReadFile(file)
		var kc kubeConfig
		if err != nil || yaml.Unmarshal(data, &kc) != nil {
			if result.Problem == "" {
				result.Problem = "unreadable"
			}
			continue
		}
		var current string
		if file == primary && kc.CurrentContext != "" {
			for _, c := range kc.Contexts {
				if c.Name == kc.CurrentContext {
					current = c.Context.User
					break
				}
			}
		}
		for _, u := range kc.Users {
			if len(u.User.Exec) > 0 {
				continue
			}
			exp, iat := tokenTimes(u.User.Token)
			if exp <= 0 {
				continue
			}
			// A forgotten expired token must not suppress the active user's next reminder.
			target := &result
			if current == "" || u.Name != current {
				if result.Other == nil {
					result.Other = &credentialAlert{}
				}
				target = result.Other
			}
			if target.ExpiresAt == 0 || exp < target.ExpiresAt {
				target.ExpiresAt, target.IssuedAt = exp, iat
			}
		}
		// Other files discovered by glob may not be trusted for network use.
		if file == primary {
			if issue, _ := checkCurrent(file, &kc); issue != "" {
				result.Problem = issue
			}
		}
	}
	return result
}

// Only probe a single unambiguous user/cluster pair. Never run exec plugins,
// resolve tokenFile paths, guess a context, skip TLS verification or contact Vault.
func checkCurrent(file string, kc *kubeConfig) (string, hdStatus) {
	// Background checks have a shorter budget than interactive write verification.
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return checkCurrentContext(ctx, file, kc)
}

func checkCurrentContext(ctx context.Context, file string, kc *kubeConfig) (string, hdStatus) {
	if kc.CurrentContext == "" {
		return "", hdUnknown
	}
	var user, cluster string
	for _, c := range kc.Contexts {
		if c.Name != kc.CurrentContext {
			continue
		}
		if user != "" || c.Context.User == "" || c.Context.Cluster == "" {
			return "unreadable", hdUnknown
		}
		user, cluster = c.Context.User, c.Context.Cluster
	}
	if user == "" {
		return "unreadable", hdUnknown
	}
	var token string
	for _, u := range kc.Users {
		if u.Name != user {
			continue
		}
		if token != "" {
			return "unreadable", hdUnknown
		}
		if len(u.User.Exec) > 0 || u.User.Token == "" || u.User.TokenFile != "" {
			return "", hdUnknown
		}
		token = u.User.Token
	}
	if token == "" {
		return "", hdUnknown
	}
	var server string
	for _, c := range kc.Clusters {
		if c.Name != cluster {
			continue
		}
		if server != "" {
			return "unreadable", hdUnknown
		}
		server = c.Cluster.Server
		u, err := url.Parse(c.Cluster.Server)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || c.Cluster.InsecureSkipTLSVerify {
			return "offline", hdUnknown
		}
	}
	if server == "" {
		return "unreadable", hdUnknown
	}
	exp, hasExp := tokenExpiry(token)
	if hasExp && !exp.After(time.Now()) {
		return "", hdInvalid
	}
	_, err := probeCluster(ctx, file, kc, user, cluster, token, server)
	switch {
	case errors.Is(err, errRejected):
		return "invalid", hdInvalid
	case errors.Is(err, errRestricted):
		return "", hdUnknown
	case err != nil:
		return "offline", hdUnknown
	case hasExp && time.Until(exp) <= autoRefreshWindow:
		return "", hdExpiring
	default:
		return "", hdOK
	}
}

// One status belongs to one identity. Secondary files cannot override it.
func hdCheck() hdStatus {
	home, err := os.UserHomeDir()
	if err != nil {
		return hdUnknown
	}
	path := filepath.Join(home, ".kube", "config")
	data, err := os.ReadFile(path)
	var kc kubeConfig
	if err != nil || yaml.Unmarshal(data, &kc) != nil {
		return hdUnknown
	}
	_, status := checkCurrent(path, &kc)
	return status
}
