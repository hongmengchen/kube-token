package main

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// vaultPreset 是一份命名的 Vault 连接预设：地址、认证方式/路径、密钥路径、请求参数、目标文件/user。
// 只保存这些非敏感的连接信息，不含密码或 token。
type vaultPreset struct {
	Name      string      `yaml:"name"`
	Addr      string      `yaml:"addr,omitempty"`
	Namespace string      `yaml:"namespace,omitempty"`
	Auth      vaultAuth   `yaml:"auth"`
	Secret    vaultSecret `yaml:"secret"`
	Target    vaultTarget `yaml:"target,omitempty"`
}

const (
	defaultPresetName = "默认"
	maxPresetNameLen  = 40
	maxPresets        = 50
)

// presetFromConfig 把当前生效的配置抽成一个预设
func presetFromConfig(name string, cfg *vaultConfig) vaultPreset {
	p := vaultPreset{
		Name:      name,
		Addr:      cfg.Addr,
		Namespace: cfg.Namespace,
		Auth:      cfg.Auth,
		Secret:    vaultSecret{Path: cfg.Secret.Path},
		Target:    cfg.Target,
	}
	p.Secret.Params = presetParams(cfg.Secret.Params)
	return p
}

// applyTo 把预设写进配置的生效字段；TLS、自动刷新开关、登录超时是全局设置，不受预设影响
func (p vaultPreset) applyTo(cfg *vaultConfig) {
	cfg.Addr = p.Addr
	cfg.Namespace = p.Namespace
	cfg.Auth = p.Auth
	cfg.Secret = vaultSecret{Path: p.Secret.Path}
	if len(p.Secret.Params) > 0 {
		cfg.Secret.Params = make(map[string]string, len(p.Secret.Params))
		for k, v := range p.Secret.Params {
			cfg.Secret.Params[k] = v
		}
	}
	cfg.Target = p.Target
	cfg.ActivePreset = p.Name
	normalizeVaultConfig(cfg)
}

func presetParams(params map[string]string) map[string]string {
	out := make(map[string]string, len(params))
	for key, value := range params {
		switch strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key)) {
		case "password", "passwd", "passphrase", "token", "vaulttoken", "accesstoken", "authtoken", "clienttoken", "refreshtoken", "bearertoken", "serviceaccounttoken", "secretid", "clientsecret", "apikey", "privatekey":
			continue
		}
		out[key] = value
	}
	return out
}

func normalizePreset(p *vaultPreset) {
	p.Name = strings.TrimSpace(p.Name)
	p.Addr = strings.TrimRight(strings.TrimSpace(p.Addr), "/")
	p.Namespace = strings.TrimSpace(p.Namespace)
	p.Auth.Method = strings.TrimSpace(p.Auth.Method)
	p.Auth.Path = strings.TrimSpace(p.Auth.Path)
	p.Auth.Username = strings.TrimSpace(p.Auth.Username)
	// 留空就跟随默认：方式默认 ldap（与 TUI 一致），路径默认等于方式
	if p.Auth.Method == "" {
		p.Auth.Method = "ldap"
	}
	if p.Auth.Path == "" {
		p.Auth.Path = p.Auth.Method
	}
	p.Secret.Path = strings.Trim(strings.TrimSpace(p.Secret.Path), "/")
	if len(p.Secret.Params) == 0 {
		p.Secret.Params = nil
	}
	p.Target.File = strings.TrimSpace(p.Target.File)
	p.Target.User = strings.TrimSpace(p.Target.User)
}

// ensurePresets 把旧的单份配置迁移成名为“默认”的预设；已经有预设的配置不动
func ensurePresets(cfg *vaultConfig) {
	if cfg.Presets != nil {
		if cfg.ActivePreset != "" && findPreset(cfg, cfg.ActivePreset) < 0 {
			cfg.ActivePreset = ""
		}
		return
	}
	if cfg.Addr == "" && cfg.Secret.Path == "" && cfg.Auth.Username == "" {
		cfg.Presets = []vaultPreset{}
		return
	}
	p := presetFromConfig(defaultPresetName, cfg)
	normalizePreset(&p)
	cfg.Presets = []vaultPreset{p}
	cfg.ActivePreset = p.Name
}

func findPreset(cfg *vaultConfig, name string) int {
	for i, p := range cfg.Presets {
		if p.Name == name {
			return i
		}
	}
	return -1
}

// syncActivePreset 保存配置时同步到当前预设，保证“当前配置”与“当前预设”一致
func syncActivePreset(cfg *vaultConfig) {
	if cfg.ActivePreset == "" {
		return
	}
	if i := findPreset(cfg, cfg.ActivePreset); i >= 0 {
		p := presetFromConfig(cfg.ActivePreset, cfg)
		normalizePreset(&p)
		cfg.Presets[i] = p
	}
}

// inheritPresets 让 TUI 等重新构造配置的地方保留已有预设
func inheritPresets(cfg, old *vaultConfig) {
	if old == nil {
		return
	}
	cfg.Presets = old.Presets
	cfg.ActivePreset = old.ActivePreset
	syncActivePreset(cfg)
}

func validatePresetName(name string) error {
	if name == "" {
		return errors.New("预设名称不能为空")
	}
	if utf8.RuneCountInString(name) > maxPresetNameLen {
		return errors.New("预设名称最长 40 个字符")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errors.New("预设名称不能包含控制字符")
		}
	}
	return nil
}

// presetView 是给 GUI 的扁平结构（与 vaultConfig 的字段命名一致）
func presetView(p vaultPreset) map[string]any {
	return map[string]any{
		"name":         p.Name,
		"addr":         p.Addr,
		"namespace":    p.Namespace,
		"method":       p.Auth.Method,
		"path":         p.Auth.Path,
		"username":     p.Auth.Username,
		"secretPath":   p.Secret.Path,
		"secretParams": encodeParams(presetParams(p.Secret.Params)),
		"targetFile":   p.Target.File,
		"targetUser":   p.Target.User,
	}
}

func presetsView(cfg *vaultConfig) map[string]any {
	list := make([]map[string]any, 0, len(cfg.Presets))
	for _, p := range cfg.Presets {
		list = append(list, presetView(p))
	}
	return map[string]any{"presets": list, "active": cfg.ActivePreset}
}

type presetInput struct {
	Addr         string `json:"addr"`
	Namespace    string `json:"namespace"`
	Method       string `json:"method"`
	Path         string `json:"path"`
	Username     string `json:"username"`
	SecretPath   string `json:"secretPath"`
	SecretParams string `json:"secretParams"`
	TargetFile   string `json:"targetFile"`
	TargetUser   string `json:"targetUser"`
}

func (in presetInput) preset(name string) vaultPreset {
	p := vaultPreset{
		Name:      name,
		Addr:      in.Addr,
		Namespace: in.Namespace,
		Auth:      vaultAuth{Method: in.Method, Path: in.Path, Username: in.Username},
		Secret:    vaultSecret{Path: in.SecretPath, Params: parseParams(in.SecretParams)},
		Target:    vaultTarget{File: in.TargetFile, User: in.TargetUser},
	}
	normalizePreset(&p)
	return p
}

// handleVaultPresets 实现 HD 的 vaultPresets 方法：list / save / apply / rename / delete
func handleVaultPresets(raw json.RawMessage) (any, error) {
	var in struct {
		Action  string      `json:"action"`
		Name    string      `json:"name"`
		NewName string      `json:"newName"`
		Preset  presetInput `json:"preset"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, errors.New("参数格式无效")
		}
	}
	cfg := currentVaultConfig()
	name := strings.TrimSpace(in.Name)

	var changed bool
	switch in.Action {
	case "", "list":
	case "save":
		if err := validatePresetName(name); err != nil {
			return nil, err
		}
		p := in.Preset.preset(name)
		if len(p.Secret.Params) != len(presetParams(p.Secret.Params)) {
			return nil, errors.New("预设请求参数不能包含密码、令牌或密钥")
		}
		if p.Addr != "" {
			if err := (&vaultConfig{Addr: p.Addr}).checkAddress(); err != nil {
				return nil, err
			}
		}
		if i := findPreset(cfg, name); i >= 0 {
			cfg.Presets[i] = p
		} else {
			if len(cfg.Presets) >= maxPresets {
				return nil, errors.New("预设数量已达上限（50）")
			}
			cfg.Presets = append(cfg.Presets, p)
		}
		p.applyTo(cfg)
		changed = true
	case "apply":
		i := findPreset(cfg, name)
		if i < 0 {
			return nil, errors.New("没有这个预设")
		}
		cfg.Presets[i].applyTo(cfg)
		changed = true
	case "rename":
		newName := strings.TrimSpace(in.NewName)
		if err := validatePresetName(newName); err != nil {
			return nil, err
		}
		i := findPreset(cfg, name)
		if i < 0 {
			return nil, errors.New("没有这个预设")
		}
		if newName != name && findPreset(cfg, newName) >= 0 {
			return nil, errors.New("已经有同名预设")
		}
		cfg.Presets[i].Name = newName
		if cfg.ActivePreset == name {
			cfg.ActivePreset = newName
		}
		changed = true
	case "delete":
		i := findPreset(cfg, name)
		if i < 0 {
			return nil, errors.New("没有这个预设")
		}
		cfg.Presets = append(cfg.Presets[:i:i], cfg.Presets[i+1:]...)
		if cfg.ActivePreset == name {
			cfg.ActivePreset = ""
		}
		changed = true
	default:
		return nil, errors.New("不支持的预设操作")
	}

	if changed {
		if _, err := saveVaultConfig(cfg); err != nil {
			return nil, err
		}
	}
	out := presetsView(cfg)
	out["config"] = vaultConfigView(cfg)
	return out, nil
}
