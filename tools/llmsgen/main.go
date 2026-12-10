// Command llmsgen gera site/llms-full.txt: o conteúdo completo para assistentes
// de IA, reunido num único arquivo a partir das fontes do repositório.
//
// O cabeçalho (resumo e instruções à IA) vem de site/llms.txt, que é escrito à mão;
// o resto vem dos documentos e JSON Schemas listados em sources. Rode a partir da
// raiz do repositório:
//
//	go run ./tools/llmsgen
//
// O teste deste pacote falha se o arquivo commitado estiver desatualizado.
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// OutputPath é o arquivo gerado, relativo à raiz do repositório.
const OutputPath = "site/llms-full.txt"

const indexPath = "site/llms.txt"

type source struct {
	path  string
	title string
}

// sources são incluídos nesta ordem. Markdown tem os títulos rebaixados um nível;
// JSON entra num bloco de código.
var sources = []source{
	{"docs/regras-digitais.md", "Regras do Cockpit Digital"},
	{"docs/criar-pistas-e-interfaces.md", "Guia de criação de Pistas, Pacotes de Interface e Clientes Externos"},
	{"GLOSSARY.md", "Glossário"},
	{"docs/cockpit_regras.md", "Manual físico (especificação das regras originais)"},
	{"schemas/v1/track.schema.json", "track.schema.json"},
	{"schemas/v1/ui.schema.json", "ui.schema.json"},
	{"schemas/v1/protocol.schema.json", "protocol.schema.json"},
}

func main() {
	root, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	out, err := Build(root)
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(root, OutputPath), out, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("%s gerado (%d bytes)\n", OutputPath, len(out))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "llmsgen:", err)
	os.Exit(1)
}

// Build monta o conteúdo de llms-full.txt a partir da raiz do repositório.
func Build(root string) ([]byte, error) {
	index, err := readText(root, indexPath)
	if err != nil {
		return nil, err
	}
	header, err := indexHeader(index)
	if err != nil {
		return nil, err
	}

	var b bytes.Buffer
	b.WriteString(header)
	b.WriteString("\n\nEste arquivo é gerado por `go run ./tools/llmsgen`; não edite à mão. Fontes: ")
	for i, s := range sources {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("`" + s.path + "`")
	}
	b.WriteString(".\n")

	for _, s := range sources {
		text, err := readText(root, s.path)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "\n---\n\n## %s\n\nFonte: `%s`\n\n", s.title, s.path)
		if strings.HasSuffix(s.path, ".json") {
			b.WriteString("```json\n")
			b.WriteString(strings.TrimRight(text, "\n"))
			b.WriteString("\n```\n")
		} else {
			b.WriteString(strings.TrimRight(demoteHeadings(text, 2), "\n"))
			b.WriteString("\n")
		}
	}
	return b.Bytes(), nil
}

// readText lê um arquivo como texto com quebras de linha LF, para que o resultado
// não dependa do core.autocrlf do checkout.
func readText(root, rel string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n"), nil
}

// indexHeader devolve o trecho de llms.txt antes da primeira seção H2 (título,
// resumo e instruções à IA), sem a linha que aponta para o próprio llms-full.txt.
func indexHeader(index string) (string, error) {
	end := strings.Index(index, "\n## ")
	if end < 0 {
		return "", fmt.Errorf("%s não tem nenhuma seção \"## \"", indexPath)
	}
	var kept []string
	for _, line := range strings.Split(index[:end], "\n") {
		if strings.Contains(line, "llms-full.txt") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimRight(strings.Join(kept, "\n"), "\n"), nil
}

// demoteHeadings acrescenta levels "#" a cada título Markdown fora de blocos de
// código, para que cada fonte caiba sob o seu "##" no arquivo gerado.
func demoteHeadings(text string, levels int) string {
	prefix := strings.Repeat("#", levels)
	lines := strings.Split(text, "\n")
	inFence := false
	for i, line := range lines {
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
			continue
		}
		if !inFence && strings.HasPrefix(line, "#") {
			lines[i] = prefix + line
		}
	}
	return strings.Join(lines, "\n")
}
