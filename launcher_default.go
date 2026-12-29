//go:build !windows || !native_scheduler

package main

// Unbundled builds from source use the Windows Script Host adapter.
var nativeLauncher []byte
