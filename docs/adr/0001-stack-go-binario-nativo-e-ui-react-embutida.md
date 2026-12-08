# Stack em Go com binário nativo e interfaces web oficiais em React embutidas

Adotamos **Go** (`CGO_ENABLED=0`, `-trimpath -ldflags "-s -w"`) com `net/http`, `github.com/coder/websocket` e `//go:embed` para compilar o **Diretor de Prova** e o servidor LAN em um executável único nativo por plataforma, embutindo a **Pista** padrão e as interfaces web oficiais (**Tabuleiro**, **Painel de Controle** e tela do **Anfitrião**) construídas em **React + TypeScript + Tailwind CSS v4 + SVG** com build via **Vite sobre Bun**. Escolhemos Go em vez de um runtime JavaScript compilado para distribuir código nativo (dificultando o acesso ao código-fonte do motor principal na distribuição), manter binários pequenos (~7–15 MB) com cross-compilation trivial para 5 alvos (`windows-x64`, `macos-arm64`, `macos-x64`, `linux-x64`, `linux-arm64`) e reforçar a fronteira aberta de protocolo via **JSON Schema**.

## Considered Options

- **Bun (`bun build --compile` + `Bun.serve` em TypeScript ponta a ponta):** Melhor ergonomia de linguagem única e TDD ultrarrápido, mas produz binários maiores (~50–60+ MB) embutindo o runtime JS/TS, facilitando mais a extração/inspeção do código do motor principal na distribuição em comparação a um binário nativo compilado em Go.
- **Deno (`deno compile`):** Mesma limitação de embutir runtime JS/TS (~50–130 MB) e sem bundler full-stack nativo de `.html`.
- **Rust (Axum + `rust-embed`):** Binários nativos ainda menores (~3–10 MB), mas impõe ciclo de compilação/TDD mais lento e maior atrito de cross-compilation entre Windows, macOS e Linux.
- **Node.js SEA:** Descartado por status experimental (`Stability: 1.1`), ausência de servidor WebSocket na stdlib e cross-compilation frágil.
- **Tauri v2:** Descartado por exigir WebViews do sistema operacional, impor matriz nativa de compilação (Xcode/WiX) e não eliminar a necessidade do servidor LAN para os celulares dos **Pilotos**.
- **Interfaces em Vanilla TypeScript ou Canvas 2D:** Descartadas na v1 porque React + TypeScript + Tailwind CSS v4 acelera o estado reativo denso do **Painel de Controle** e da tela do **Anfitrião**, enquanto SVG puro oferece nitidez vetorial em qualquer TV/monitor/projetor sem a complexidade de hit-testing/DPI de Canvas para centenas de **Casas** hexagonais.

## Consequences

- **Duas toolchains no repositório:** O build completo executa primeiro o frontend (`bun install` + `bun run build` via Vite, sem exigir Node.js) para gerar `dist/` e em seguida compila o executável Go embutindo `dist/` e a **Pista** padrão via `//go:embed`. Em desenvolvimento local, o Vite oferece HMR com proxy para o servidor Go.
- **Contratos compartilhados por JSON Schema:** Para evitar drift entre Go e TypeScript — e já entregar contratos formais à comunidade — o formato de **Pista**, o protocolo aberto e o arquivo portátil de salvamento serão especificados em **JSON Schema** e validados por fixtures compartilhadas nas suítes de teste de Go e TypeScript.
- **Restrição `CGO_ENABLED=0`:** O servidor Go deve evitar dependências CGo para preservar a cross-compilation pura de qualquer máquina/CI para os 5 alvos.
- **Distribuição sem assinatura digital na v1:** Os executáveis serão publicados via GitHub Releases com checksums SHA-256 e validados por smoke test em runners Windows, macOS e Linux no CI; o README documentará o passo simples para autorizar a primeira execução no Windows SmartScreen e no macOS Gatekeeper até uma eventual assinatura pós-v1.
