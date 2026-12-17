package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

// Report only timing and a fixed status code. No paths, identities, tokens or server messages.
type credentialAlert struct {
	ExpiresAt int64            `json:"expiresAt,omitempty"`
	IssuedAt  int64            `json:"issuedAt,omitempty"`
	Problem   string           `json:"problem,omitempty"`
	Other     *credentialAlert `json:"other,omitempty"`
}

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
			if issue := checkCurrent(file, &kc); issue != "" {
				result.Problem = issue
			}
		}
	}
	return result
}

// Only probe a single unambiguous user/cluster pair. Never run exec plugins,
// resolve tokenFile paths, guess a context, skip TLS verification or contact Vault.
func checkCurrent(file string, kc *kubeConfig) string {
	if kc.CurrentContext == "" {
		return ""
	}
	var user, cluster string
	for _, c := range kc.Contexts {
		if c.Name != kc.CurrentContext {
			continue
		}
		if user != "" || c.Context.User == "" || c.Context.Cluster == "" {
			return "unreadable"
		}
		user, cluster = c.Context.User, c.Context.Cluster
	}
	if user == "" {
		return "unreadable"
	}
	var token string
	for _, u := range kc.Users {
		if u.Name != user {
			continue
		}
		if token != "" {
			return "unreadable"
		}
		if len(u.User.Exec) > 0 || u.User.Token == "" || u.User.TokenFile != "" {
			return ""
		}
		token = u.User.Token
	}
	if token == "" {
		return ""
	}
	if exp, ok := tokenExpiry(token); ok && !exp.After(time.Now()) {
		return ""
	}
	found := false
	for _, c := range kc.Clusters {
		if c.Name != cluster {
			continue
		}
		if found {
			return "unreadable"
		}
		found = true
		u, err := url.Parse(c.Cluster.Server)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || c.Cluster.InsecureSkipTLSVerify {
			return "offline"
		}
	}
	if !found {
		return "unreadable"
	}
	_, err := probeCluster(file, kc)
	if errors.Is(err, errRejected) {
		return "invalid"
	}
	if err != nil {
		return "offline"
	}
	return ""
}
