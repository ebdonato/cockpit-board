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

	// O modo --syso-only (workflow de release) lê só o ícone principal.
	if !*onlySyso {
		platePath := filepath.Join(*rootDir, "assets", "icon", "cockpit-icon-plate.svg")
		plateBytes, err := os.ReadFile(platePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "erro ao ler %s: %v\n", platePath, err)
			os.Exit(1)
		}

		icons, err := iconres.BuildWebIcons(svgBytes, plateBytes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "erro ao gerar ícones web: %v\n", err)
			os.Exit(1)
		}

		// O app web (web/public) e a landing page (site) recebem os mesmos bytes.
		for _, dir := range []string{
			filepath.Join(*rootDir, "web", "public"),
			filepath.Join(*rootDir, "site"),
		} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				fmt.Fprintf(os.Stderr, "erro ao criar %s: %v\n", dir, err)
				os.Exit(1)
			}
			for _, f := range []struct {
				name string
				data []byte
			}{
				{"favicon.svg", icons.FaviconSVG},
				{"favicon.ico", icons.FaviconICO},
				{"apple-touch-icon.png", icons.AppleTouchPNG},
			} {
				p := filepath.Join(dir, f.name)
				if err := os.WriteFile(p, f.data, 0o644); err != nil {
					fmt.Fprintf(os.Stderr, "erro ao gravar %s: %v\n", p, err)
					os.Exit(1)
				}
			}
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
