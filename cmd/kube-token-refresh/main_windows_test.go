package main

import (
	"debug/pe"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// The child is this test binary, never an installed CLI. TestMain runs before
// the test flag parser so we can inspect the exact production command line.
func TestMain(m *testing.M) {
	if os.Getenv("KUBE_LAUNCHER_TEST_CHILD") == "yes" {
		if len(os.Args) != 3 || os.Args[1] != "refresh" || os.Args[2] != "--if-expiring" {
			os.Exit(11)
		}
		hwnd, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		if hwnd != 0 {
			os.Exit(12)
		}
		if os.Getenv("KUBE_LAUNCHER_FORCE_FAILURE") == "yes" {
			os.Exit(7)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestLauncherPreservesExitAndHasNoConsole(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "测试 & directory with spaces")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(dir, "kube-token-refresh.exe")
	build := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -H=windowsgui", "-o", launcher, ".")
	build.SysProcAttr = &windows.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build launcher: %s: %v", b, err)
	}
	image, err := pe.Open(launcher)
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	switch header := image.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		if header.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI {
			t.Fatal("not GUI")
		}
	case *pe.OptionalHeader32:
		if header.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI {
			t.Fatal("not GUI")
		}
	default:
		t.Fatal("missing PE header")
	}
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(testExe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kube-token.exe"), data, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		fail string
		args []string
		want int
	}{
		{"no", nil, 0}, {"yes", nil, 7}, {"no", []string{"arbitrary"}, 2},
	} {
		cmd := exec.Command(launcher, tt.args...)
		cmd.Env = append(os.Environ(), "KUBE_LAUNCHER_TEST_CHILD=yes", "KUBE_LAUNCHER_FORCE_FAILURE="+tt.fail)
		err := cmd.Run()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		if got := cmd.ProcessState.ExitCode(); got != tt.want {
			t.Fatalf("got %d want %d", got, tt.want)
		}
	}
}
