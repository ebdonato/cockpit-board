package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitHubActionsCIAndReleaseWorkflows(t *testing.T) {
	root := repoRoot(t)

	ciBytes, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}
	ci := string(ciBytes)

	ciRequired := []string{
		"pull_request:",
		"push:",
		"main",
		"go vet ./...",
		"go test -race",
		"bun run typecheck",
		"bun run test",
		"bun run build",
		"CGO_ENABLED=0",
		"playwright test",
		"tools/smoketest",
		"windows-latest",
		"macos-latest",
		"ubuntu-latest",
	}
	for _, want := range ciRequired {
		if !strings.Contains(ci, want) {
			t.Errorf("ci.yml missing required directive %q", want)
		}
	}

	relBytes, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatalf("read .github/workflows/release.yml: %v", err)
	}
	rel := string(relBytes)

	relRequired := []string{
		"tags:",
		"v*",
		"workflow_dispatch:",
		"CGO_ENABLED=0",
		"-X main.version=",
		"tools/genicon",
		"windows-x64",
		"macos-arm64",
		"macos-x64",
		"linux-x64",
		"linux-arm64",
		".zip",
		".tar.gz",
		"LEIA-ME.txt",
		"SHA256SUMS.txt",
		"windows-latest",
		"macos-latest",
		"ubuntu-latest",
		"tools/smoketest",
		"gh release",
	}
	for _, want := range relRequired {
		if !strings.Contains(rel, want) {
			t.Errorf("release.yml missing required directive %q", want)
		}
	}
}
