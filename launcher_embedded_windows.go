//go:build windows && native_scheduler

package main

import _ "embed"

// Both the HD plugin and the standalone Windows release carry this helper.
//
//go:embed cmd/kube-token-refresh/launcher.exe
var nativeLauncher []byte
