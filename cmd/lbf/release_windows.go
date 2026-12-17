package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Defender for Endpoint blocks a downloaded unsigned lbf.exe but not one built on the computer.
var newRelease = buildRelease

// buildRelease builds version with the Go that scripts/install.ps1 put on this computer.
func buildRelease(ctx context.Context, _, version string) ([]byte, error) {
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return nil, err
	}
	goExe := filepath.Join(local, "go", "bin", "go.exe")
	if _, err := os.Stat(goExe); err != nil {
		return nil, fmt.Errorf("lbf is built on this computer with Go, and %s is missing; run the install command in the README, which fetches it", goExe)
	}
	dir, err := os.MkdirTemp("", "lbf-build-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	logf("Building lbf %s (a minute or two)...\n", version)
	build := exec.CommandContext(ctx, goExe, "install", "-ldflags=-X main.version="+version, "github.com/ImperialCollegeLondon/lbf-cli/cmd/lbf@"+version)
	build.Dir = dir
	build.Env = append(os.Environ(), "GOENV=off", "GOROOT=", "GOOS=", "GOARCH=", "GOBIN="+dir,
		"GOPROXY=https://proxy.golang.org", "GOTOOLCHAIN=auto", "GOFLAGS=", "CGO_ENABLED=0")
	build.Stdout, build.Stderr = os.Stderr, os.Stderr
	if err := build.Run(); err != nil {
		return nil, fmt.Errorf("Go could not build lbf %s, so nothing was changed: %w", version, err)
	}
	exe := filepath.Join(dir, "lbf.exe")
	if out, err := exec.CommandContext(ctx, exe, "version").CombinedOutput(); err != nil {
		return nil, errors.Join(fmt.Errorf("Windows did not let the newly built lbf %s run, so nothing was changed: %w", version, err), errors.New(string(out)))
	}
	return os.ReadFile(exe)
}
