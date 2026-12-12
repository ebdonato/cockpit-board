<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo/kit/master/cockpit-horizontal-reversed.svg">
    <img src="docs/logo/kit/master/cockpit-horizontal.svg" alt="Cockpit" width="360">
  </picture>
</p>

# Cockpit Digital (Modo Fórmula 1)

Adaptação digital local, autocontida e aberta do clássico jogo de tabuleiro *Cockpit* (Grow, modo Fórmula 1), projetada para partidas presenciais na mesa com **Tabuleiro** compartilhado na TV/monitor e **Painel de Controle** no navegador do celular de cada **Piloto** (1 a 6 carros), sem depender de internet, contas online ou aplicativos instalados.

## Visão geral

- **Executável nativo único (`CGO_ENABLED=0`):** servidor HTTP/WebSocket em Go com a interface React/Vite embutida via `go:embed`, **Pista** oficial de Interlagos e todos os 4 **JSON Schemas** disponíveis offline.
- **Diretor de Prova determinístico:** conduz todo o ciclo da corrida de Fórmula 1 — sorteio do grid, escolha pública de pneus, **Rotina Meteorológica**, largada `2d6`, **Nova Largada** e **Carro Reserva**, movimento em trecho reto com prévia ao vivo, uso deliberado dos freios, desgaste cumulativo, **Velocidade Limite (VL)**, colisões, **Brita**, **Mancha de Óleo** (**Derrapagem**), **Boxes**/**Pit-Stop**, **Abandono** e classificação final.
- **Operação presencial na rede local (LAN):**
  - `/` — **Tabuleiro** em 16:9 (*Mesa Grow Clássico*), com QR code da rede local e faixa recolhível do **Anfitrião** visível apenas em `localhost`.
  - `/play` — **Painel de Controle** móvel (*Painel Grow Clássico*) com prévia ao vivo da jogada no **Tabuleiro** e confirmação deslizante contra toques acidentais.
  - `/host` — Console dedicado do **Anfitrião** (estritamente restrito a `localhost`): Pausa, Desfazer passo a passo, transferência de carro por QR code de uso único, seleção/upload de **Pistas**, exportação/carga de **Arquivo de Partida** (`*.save.json`), **Retomada de Assentos**, pacotes de interface (`uis/`), seleção de IPv4 da LAN e encerramento limpo.
  - `/about`, `/guide`, `/create` — Páginas oficiais offline com regras, guia de mesa e referência para criação de **Pistas**, clientes externos e pacotes de interface.
  - `/schemas/v1/{track,protocol,ui,save}.schema.json` — Contratos JSON Schema Draft 2020-12 servidos offline com CORS aberto.

---

## Pré-requisitos para rodar localmente

- **Go** `1.27+` (veja `go.mod`)
- **Bun** `1.4+` (usado para instalar dependências, testar e compilar o frontend em `web/` e a suíte E2E em `e2e/`)

> **Importante:** O executável Go embute os arquivos gerados em `web/dist/`. Em um clone limpo, `web/dist/` contém apenas `placeholder.txt`, então é necessário rodar o build do frontend antes de compilar ou executar o binário.

---

## Como compilar e rodar localmente

### 1. Compilar o frontend (`web/`)

```bash
cd web
bun install --frozen-lockfile
bun run build
cd ..
```

### 2. Compilar e iniciar o binário único

**Windows (PowerShell):**

```powershell
$env:CGO_ENABLED = "0"
go build -o .\cockpit.exe .\cmd\cockpit
.\cockpit.exe
```

**macOS / Linux:**

```bash
CGO_ENABLED=0 go build -o ./cockpit ./cmd/cockpit
./cockpit
```

Ao iniciar, o programa:
1. Abre automaticamente o **Tabuleiro** em `http://localhost:8080/` (se a porta `8080` estiver ocupada por outro programa, escolhe automaticamente a próxima porta livre; se já houver outro Cockpit Digital em `8080`, foca a instância existente).
2. Exibe no terminal o endereço local (`http://localhost:<porta>/`), o endereço da rede local (`http://<ip-lan>:<porta>/`), o diretório de dados ativo e eventuais avisos de rede/VPN.

### Opções de linha de comando e variáveis de ambiente

Precedência: `flag CLI > variável de ambiente COCKPIT_* > valor padrão`.

| Flag CLI | Variável de ambiente | Padrão | Descrição |
| --- | --- | --- | --- |
| `--port <n>` | `COCKPIT_PORT` | `8080` | Porta TCP do servidor local (`1..65535`) |
| `--bind <end>` | `COCKPIT_BIND` | `""` (todas) | Endereço de escuta TCP |
| `--advertise-ip <ipv4>` | `COCKPIT_ADVERTISE_IP` | automático | IPv4 anunciado no QR code da LAN |
| `--no-open` | `COCKPIT_NO_OPEN` | `false` | Não abre o navegador automaticamente |
| `--data-dir <dir>` | `COCKPIT_DATA_DIR` | pasta do executável | Diretório base para `tracks/`, `uis/` e `autosave.save.json` |
| `--verbose` | `COCKPIT_VERBOSE` | `false` | Logs detalhados no terminal |
| `--version` | — | — | Exibe a versão e encerra |
| `--help`, `-h` | — | — | Exibe a ajuda completa em PT-BR |

Exemplo para testes manuais sem abrir abas automaticamente e com diretório de dados isolado:

```powershell
.\cockpit.exe --no-open --port 8080 --data-dir .\tmp-test-data --verbose
```

---

## Roteiro para testes manuais (humanos)

Você pode testar a experiência completa tanto **sozinho em um único computador** (usando janelas/perfis anônimos para simular múltiplos celulares) quanto **com celulares reais na mesma rede Wi-Fi**.

### Cenário A — Teste rápido em um único computador (múltiplas abas/janelas)

1. Inicie o binário (`.\cockpit.exe` ou `./cockpit`) e abra o **Tabuleiro** em `http://localhost:8080/`.
   - Confira que a faixa do **Anfitrião** (`Anfitrião ▾`) aparece no topo e que a **Pista** oficial de Interlagos é renderizada em SVG 16:9 com o QR code da LAN.
2. Abra o console dedicado do **Anfitrião** em outra aba: `http://localhost:8080/host`.
3. Simule **2 ou mais Pilotos** abrindo **janelas anônimas/privadas distintas** (ou navegadores diferentes, pois o mesmo navegador compartilha `localStorage` para sincronizar abas do mesmo **Piloto**):
   - Janela anônima 1: `http://localhost:8080/play` (ative o modo responsivo móvel no DevTools, ex. `390×844`) — informe nome e escolha uma Equipe.
   - Janela anônima 2: `http://localhost:8080/play` — informe outro nome e observe que a Equipe já escolhida aparece indisponível.
4. No **Tabuleiro** (`localhost`) ou em `/host`, configure o número de voltas (ex.: `1` ou `2` voltas para um teste rápido) e clique em **Iniciar Corrida**.
5. **Largada:**
   - Na ordem do grid sorteado, cada **Piloto** escolhe o tipo de pneu (**Normal / Slick** ou **Chuva / Biscoito**).
   - Observe a primeira **Rotina Meteorológica** aplicada automaticamente no **Tabuleiro** e nos **Painéis de Controle**.
   - Cada **Piloto** aciona a rolagem `2d6` da largada.
6. **Turnos com prévia ao vivo e confirmação deslizante:**
   - No **Painel de Controle** do **Piloto** da vez, selecione marcha, direção e (quando disponível) o pedal de freio deliberado.
   - Verifique no **Tabuleiro** o trajeto fantasma atualizado em tempo real (`PUT /api/v1/pilot/intent`) antes de confirmar.
   - Arraste o controle deslizante para confirmar a jogada e observe a atualização imediata do carro, desgastes, **Velocidade Limite (VL)** e log de eventos.
7. **Gestão do Anfitrião (`/host` e faixa recolhível em `/`):**
   - Teste **Pausar** / **Retomar** (ações dos **Pilotos** ficam bloqueadas durante a pausa).
   - Teste **Desfazer** após um turno de movimento e confirme que posição, desgaste e log revertem passo a passo.
   - Teste **Transferir carro**: gere um QR code de uso único em `/host`, abra o link `/play?transfer=...` em uma nova janela anônima e verifique que a sessão anterior é invalidada imediatamente.
8. **Arquivo de Partida (`*.save.json`) e Retomada de Assentos:**
   - Em `/host` (ou na faixa do **Anfitrião**), clique em **Exportar partida** para baixar o arquivo `*.save.json`.
   - Clique em **Carregar partida** e envie o arquivo baixado.
   - Verifique que a **Sala** entra em **Retomada de Assentos**: cada janela `/play` reivindica seu carro ativo e, após os assentos ativos serem reivindicados, o **Anfitrião** libera a continuação da corrida exatamente do turno salvo.
9. **Auto-save após reinício:**
   - Com uma corrida em andamento, encerre o programa (`Ctrl+C` ou botão **Encerrar aplicativo** em `/host`), inicie novamente e verifique o aviso de recuperação do auto-save no Lobby em `localhost`.

### Cenário B — Teste real na rede local (TV/PC + celulares no Wi-Fi)

1. Conecte o computador do **Anfitrião** e os celulares na mesma rede Wi-Fi doméstica.
2. Inicie o binário no computador do **Anfitrião** e abra `http://localhost:8080/` na tela principal.
   - Se o computador tiver VPN ativa ou múltiplos adaptadores, abra `/host` para conferir/alternar o IPv4 anunciado no QR code (ou inicie com `--advertise-ip <seu-ipv4>`).
   - No Windows, autorize o acesso à rede privada no Firewall do Windows caso solicitado na primeira execução.
3. Escaneie o QR code no **Tabuleiro** com a câmera de cada celular para abrir `http://<ip-lan>:<porta>/play`.
4. (Opcional) Abra `http://<ip-lan>:<porta>/` em um segundo notebook ou tablet na rede para validar o modo espectador na LAN: o **Tabuleiro** acompanha a corrida ao vivo, a faixa do **Anfitrião** não é exibida e tentar acessar `http://<ip-lan>:<porta>/host` retorna `403`.

### Cenário C — Pistas customizadas, pacotes de UI e documentação offline

- **Pistas extras:** crie uma pasta `tracks/` ao lado do executável (ou no `--data-dir`), coloque arquivos `*.track.json` válidos (há exemplos em `testdata/contracts/track/valid/`) e selecione no **Anfitrião** — ou envie diretamente pelo botão de upload de **Pista**.
- **Pacotes de UI alternativos:** crie `uis/<nome>/ui.json` (seguindo `schemas/v1/ui.schema.json`) para substituir independentemente `/` (`board`) e/ou `/play` (`controller`) a partir de `/host`.
- **Páginas informativas offline:** visite `/about`, `/guide`, `/create` e `/schemas/v1/track.schema.json`.

---

## Como rodar as suítes automatizadas

### Backend Go e contratos JSON Schema

```bash
go vet ./...
go test -count=1 ./...
# No Linux/macOS (ou Windows com gcc/CGo):
go test -race -count=1 ./...
```

### Frontend React/TypeScript (Vitest + Typecheck + Build MPA)

```bash
cd web
bun install --frozen-lockfile
bun run typecheck
bun run test
bun run build
```

### Smoke test contra o binário compilado

```bash
# Após `bun run build` em web/ e `go build` do executável:
go run ./tools/smoketest --binary ./cockpit.exe
# (ou ./cockpit no macOS/Linux)
```

### E2E Playwright contra o binário Go compilado real

```bash
cd e2e
bun install --frozen-lockfile
bunx playwright install chromium
# Windows PowerShell:
$env:COCKPIT_BINARY = (Resolve-Path ..\cockpit.exe).Path
bunx playwright test
# macOS / Linux:
# COCKPIT_BINARY="$(pwd)/../cockpit" bunx playwright test
```

A mesma execução inclui `tests/landing-page.spec.ts`, que não precisa do binário: sobe um servidor HTTP estático efêmero com `site/` em `/` e em `/cockpit-board/` (subcaminho do GitHub Pages) e valida a landing page e o manual de regras em navegador real. A única fronteira externa, a API pública do GitHub Releases, é interceptada com `page.route` para cobrir release estável, somente pré-lançamento e falha/rate limit/lista vazia (com detecção de SO emulada). Para rodar só ela: `bunx playwright test tests/landing-page.spec.ts`.

### Landing page estática (`site/`)

Site zero-build em PT-BR publicado no GitHub Pages: `site/index.html` (landing page, com `css/` e `js/` próprios) e `site/regras.html` (transcrição do manual físico da Grow, com as figuras em `site/img/`). Todos os caminhos são relativos. Para visualizar localmente, sirva a pasta com qualquer servidor estático:

```bash
cd site
python -m http.server 8000   # ou: bunx serve .
# abra http://localhost:8000/
```

`site/js/releases.js` consulta no navegador a API pública de Releases de `ebdonato/cockpit-board`: escolhe a release estável mais recente (ignorando rascunhos e pré-lançamentos — tanto os marcados com a flag `prerelease` quanto tags com sufixo SemVer como `-rc.1`) ou, sem nenhuma estável, o pré-lançamento mais recente com o selo `pré-lançamento`; liga os 5 pacotes, o `SHA256SUMS.txt` e as notas da release e aponta o botão principal para o pacote do SO detectado. Se a API falhar, todos os links continuam levando à página pública de Releases.

O workflow `.github/workflows/pages.yml` publica `site/` no GitHub Pages a cada push na `main` que altere `site/**` (ou o próprio workflow) e por disparo manual, sem compilar nada nem rodar testes.

### Capturas da landing page (sob demanda)

Regera as 5 capturas PNG reais usadas pelo site estático em `site/img/capturas/` executando o binário compilado (diretório de dados temporário, sem abrir navegador). Não faz parte de `bunx playwright test` nem do CI — rode sempre que a interface mudar e versione os PNGs resultantes.

```bash
# Após `bun run build` em web/ e `go build` do executável (o binário na raiz do repositório
# é usado por padrão; COCKPIT_BINARY também é aceito):
cd e2e
bun run screenshots
```

- Estados determinísticos: os **Pilotos** entram no Lobby pelo celular e a corrida é encenada a partir de **Arquivos de Partida** escritos à mão em `e2e/screenshots/fixtures/*.save.json` (a **Pista** Interlagos oficial de `tracks/` é embutida na hora do carregamento).
- O QR Code anuncia sempre `http://192.168.0.42:8080/play` (`--advertise-ip` + porta fixa). Se a porta `8080` estiver ocupada, defina `COCKPIT_SCREENSHOT_PORT`.
- O diretório de dados temporário real (que contém o nome do usuário do sistema) é substituído por um caminho neutro nas telas do **Anfitrião**.

---

## Como publicar uma nova versão

A versão vem **só da tag Git**. Não há número de versão para editar em arquivos: `web/package.json` e `e2e/package.json` ficam em `0.1.0` e não entram na release. O workflow [`release.yml`](.github/workflows/release.yml) lê a tag e injeta a versão no binário (`-X main.version`, mostrada por `--version`) e no recurso Windows (`go run ./tools/genicon --syso-only --version …`, que também grava o ícone do `.exe`).

Para publicar, com o `main` atualizado e o CI verde:

```powershell
git switch main
git pull --ff-only
git tag -a v0.1.0-rc.3 -m "Release candidate v0.1.0-rc.3"
git push origin v0.1.0-rc.3
```

- **Formato da tag:** `v` + SemVer, como `v0.1.0`, `v0.1.0-rc.3` ou `v1.2.0`. Use tag anotada (`-a`), com a mensagem `Release candidate vX.Y.Z-rc.N` para candidatas.
- **Pré-lançamento ou estável:** uma tag com sufixo (`-rc.N`, `-beta`…) vira **pré-lançamento** e nunca a "latest". Uma tag sem sufixo vira **release estável** e passa a ser a "latest". A landing page segue essa mesma regra para escolher o pacote oferecido.
- **O que o push da tag dispara:**
  1. verificação completa: `go vet`, testes Go com `-race`, typecheck, Vitest, build e E2E Playwright contra o binário;
  2. compilação cruzada dos 5 alvos com `CGO_ENABLED=0`, mais o `SHA256SUMS.txt`;
  3. smoke test dos pacotes reais em Windows, macOS e Linux;
  4. publicação da GitHub Release com os pacotes e as notas.
- **Acompanhar:** `gh run watch` ou a aba Actions. Se a verificação falhar, nada é publicado. Corrija no `main`, apague a tag (`git push origin :refs/tags/vX.Y.Z` e `git tag -d vX.Y.Z`) e crie a tag de novo.
- **Ensaio sem publicar:** a aba Actions tem *Run workflow* em `Release`, com o campo `version`. Ele roda verificação, empacotamento e smoke test, mas pula a publicação, que só acontece com tags `v*`.

---

## Use com IA (`llms.txt`)

Para tirar dúvidas de regras ou criar **Pistas**, **Pacotes de Interface** e **Clientes Externos** com um assistente de IA, cole um destes links no chat:

- [`llms.txt`](https://ebdonato.github.io/cockpit-board/llms.txt): índice curto com instruções e links, para assistentes que conseguem abrir URLs.
- [`llms-full.txt`](https://ebdonato.github.io/cockpit-board/llms-full.txt): todo o conteúdo num único arquivo (regras, guias e JSON Schemas).

O `site/llms.txt` é escrito à mão. O `site/llms-full.txt` é gerado a partir de [`docs/regras-digitais.md`](docs/regras-digitais.md), [`docs/criar-pistas-e-interfaces.md`](docs/criar-pistas-e-interfaces.md), do glossário, do manual e dos schemas. Depois de mudar qualquer um deles, rode na raiz do repositório:

```bash
go run ./tools/llmsgen
```

O `go test ./...` falha se o arquivo commitado estiver desatualizado.

---

## Documentação do repositório

- [GLOSSARY.md](GLOSSARY.md) — Vocabulário oficial de domínio em PT-BR
- [docs/adr/](docs/adr/) — Architecture Decision Records (`0001`–`0004`: stack Go/React, formato aberto de **Pista**, protocolo HTTP/WS + pacotes de UI e **Arquivo de Partida**)
- [schemas/v1/](schemas/v1/) — Contratos canônicos JSON Schema Draft 2020-12 (`track`, `protocol`, `ui`, `save`)
- [packaging/LEIA-ME.txt](packaging/LEIA-ME.txt) — Guia ultracurto distribuído nos pacotes de release (para publicar uma versão, veja [Como publicar uma nova versão](#como-publicar-uma-nova-versão))
- [site/](site/) — Landing page do Cockpit Digital e transcrição do manual da Grow (`site/regras.html`), publicadas no GitHub Pages


## Licença e avisos

O código-fonte e os materiais originais deste repositório são licenciados sob a [Licença MIT](LICENSE).

> **Projeto não oficial.** *Cockpit* e *Grow* são marcas de seus respectivos titulares. Este projeto é uma adaptação feita por fãs, sem afiliação, patrocínio ou endosso da Grow. O manual físico, suas figuras, a arte do jogo e as marcas **pertencem à Grow** e **não** são cobertos pela licença MIT. Veja [NOTICE](NOTICE).
