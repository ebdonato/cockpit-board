package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ebdonato/cockpit-board/internal/iconres"
)

func main() {
	var (
		version = flag.String("version", "0.1.0", "Version string embedded in Windows VS_VERSION_INFO")
		rootDir = flag.String("root", ".", "Repository root directory")
		onlySyso = flag.Bool("syso-only", false, "Only regenerate cmd/cockpit/rsrc_windows_amd64.syso")
	)
	flag.Parse()

	svgPath := filepath.Join(*rootDir, "assets", "icon", "cockpit-icon.svg")
	svgBytes, err := os.ReadFile(svgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "erro ao ler %s: %v\n", svgPath, err)
		os.Exit(1)
	}

	if !*onlySyso {
		pubDir := filepath.Join(*rootDir, "web", "public")
		if err := os.MkdirAll(pubDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "erro ao criar %s: %v\n", pubDir, err)
			os.Exit(1)
		}

		if err := os.WriteFile(filepath.Join(pubDir, "favicon.svg"), svgBytes, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "erro ao gravar favicon.svg: %v\n", err)
			os.Exit(1)
		}

		icoBytes, err := iconres.BuildICOFromSVG(svgBytes, iconres.DefaultIconSizes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "erro ao gerar favicon.ico: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(pubDir, "favicon.ico"), icoBytes, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "erro ao gravar favicon.ico: %v\n", err)
			os.Exit(1)
		}

		applePNG, err := iconres.BuildPNGFromSVG(svgBytes, 180)
		if err != nil {
			fmt.Fprintf(os.Stderr, "erro ao gerar apple-touch-icon.png: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(pubDir, "apple-touch-icon.png"), applePNG, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "erro ao gravar apple-touch-icon.png: %v\n", err)
			os.Exit(1)
		}
	}

	sysoBytes, err := iconres.BuildWindowsAMD64Syso(svgBytes, iconres.VersionMetadata{
		Version:          *version,
		ProductName:      "Cockpit Digital",
		FileDescription:  "Cockpit Digital — Modo Fórmula 1",
		CompanyName:      "Cockpit Digital",
		OriginalFilename: "cockpit.exe",
		InternalName:     "cockpit",
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "erro ao gerar rsrc_windows_amd64.syso: %v\n", err)
		os.Exit(1)
	}
	sysoPath := filepath.Join(*rootDir, "cmd", "cockpit", "rsrc_windows_amd64.syso")
	if err := os.WriteFile(sysoPath, sysoBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "erro ao gravar %s: %v\n", sysoPath, err)
		os.Exit(1)
	}

	fmt.Printf("Ícones e recurso Windows .syso gerados com sucesso (versão %s).\n", *version)
}
