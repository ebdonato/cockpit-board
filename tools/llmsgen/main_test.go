package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod não encontrado acima do diretório do teste")
		}
		dir = parent
	}
}

// TestLlmsFullIsUpToDate garante que site/llms-full.txt corresponde às fontes.
func TestLlmsFullIsUpToDate(t *testing.T) {
	root := repoRoot(t)
	want, err := Build(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := readText(root, OutputPath)
	if err != nil {
		t.Fatalf("%s não encontrado; rode `go run ./tools/llmsgen` na raiz do repositório: %v", OutputPath, err)
	}
	if got != string(want) {
		t.Fatalf("%s está desatualizado em relação às fontes; rode `go run ./tools/llmsgen` na raiz do repositório e commite o resultado", OutputPath)
	}
}

func TestIndexHeaderDropsSelfLinkAndSections(t *testing.T) {
	index := "# T\n\n> Resumo\n\nVeja [llms-full.txt](x)\n\n## Regras\n\n- [a](b)\n"
	got, err := indexHeader(index)
	if err != nil {
		t.Fatal(err)
	}
	if got != "# T\n\n> Resumo" {
		t.Fatalf("cabeçalho inesperado: %q", got)
	}
}

func TestDemoteHeadingsSkipsCodeFences(t *testing.T) {
	in := "# A\ntexto\n```sh\n# comentário\n```\n## B"
	want := "### A\ntexto\n```sh\n# comentário\n```\n#### B"
	if got := demoteHeadings(in, 2); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBuildIncludesEverySource(t *testing.T) {
	out, err := Build(repoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sources {
		if !strings.Contains(string(out), "Fonte: `"+s.path+"`") {
			t.Errorf("fonte %s ausente do resultado", s.path)
		}
	}
}
