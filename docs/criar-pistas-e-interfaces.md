# Criar Pistas, Pacotes de Interface e Clientes Externos

Guia para quem quer estender o Cockpit Digital sem mexer no código do jogo. Os contratos formais são os JSON Schemas em [`schemas/v1/`](../schemas/v1/), que valem mais que este texto. O porquê das decisões está nas ADRs [0002](adr/0002-formato-aberto-de-pista-e-grade-hexagonal.md) (formato de **Pista**) e [0003](adr/0003-protocolo-aberto-http-websocket-e-pacotes-de-interface.md) (protocolo e pacotes).

Nomes de campos, rotas e eventos ficam em inglês, como no código. Mensagens de erro do servidor vêm em português.

## Criar uma Pista (`*.track.json`)

Contrato: [`track.schema.json`](../schemas/v1/track.schema.json). Exemplo completo: [`tracks/interlagos.track.json`](../tracks/interlagos.track.json).

### Estrutura

Campos obrigatórios: `schemaVersion` (sempre `1`), `id`, `name`, `version`, `orientation`, `defaultLaps`, `restartCutoffWeatherPoint`, `cells`, `barriers`, `finishEdges`, `grid` e `weatherPoints`. Opcionais: `author`, `description` e `visual`.

- **Grade axial** `(q, r)` com inteiros. `orientation` é `"flat-top"` ou `"pointy-top"`.
- **Direções** `0..5`, em sentido horário: `0:(+1,0)`, `1:(0,+1)`, `2:(-1,+1)`, `3:(-1,0)`, `4:(0,-1)`, `5:(+1,-1)`.
- **`cells`**: só as **Casas** jogáveis, cada uma `{ "q", "r", "surface": "track" | "pit", "oil"? }`. Tudo que não está listado é **Brita**. `oil: true` marca uma **Mancha de Óleo** e só vale em asfalto (`track`).
- **`barriers`**: **Muros** como arestas não direcionadas `{ "a": {q,r}, "b": {q,r} }` entre **Casas** vizinhas.
- **`finishEdges`**: a **Linha de Chegada** como arestas direcionadas `{ "from": {q,r}, "to": {q,r} }`, no sentido da corrida.
- **`grid`**: 6 posições `{ "position": 1..6, "q", "r", "direction": 0..5 }`.
- **`weatherPoints`**: 6 **Pontos Meteorológicos** `{ "number": 1..6, "hexes": [...] }`, todos em asfalto.
- **`restartCutoffWeatherPoint`**: o **Ponto Meteorológico** a partir do qual uma colisão não causa mais **Nova Largada**.
- **`visual`** (opcional): `displayRotationDeg`, `palette`, `labels` e `weatherPointBadges`. Não aceita imagens; o **Tabuleiro** desenha a **Pista** sozinho.

Limites: até 2.000 **Casas** e 1 MB por arquivo.

### Validação topológica

Além do schema, o **Diretor de Prova** recusa a **Pista** quando:

- `finishEdges` não corta o circuito por completo (incluindo os **Boxes**, quando correm paralelos à linha);
- o grid não fica na zona de aproximação da **Linha de Chegada**, ou uma posição sai direto na **Brita**;
- não há 6 **Pontos Meteorológicos** em asfalto;
- os **Boxes** não são contíguos ou têm menos de 2 arestas abertas para o asfalto;
- a volta mínima tem menos de 6 **Casas**.

A progressão na volta, a proteção contra ré e a ordem dos **Pontos Meteorológicos** são calculadas automaticamente: não anote progresso nas **Casas**.

### Testar

Coloque o arquivo na pasta `tracks/` ao lado do executável, ou envie pela tela do **Anfitrião** em `http://localhost:8080/host`. A tela lista em português todos os erros de schema e de topologia. A página `/create` do executável baixa o JSON da **Pista** ativa para usar como modelo.

## Protocolo aberto

Contrato: [`protocol.schema.json`](../schemas/v1/protocol.schema.json) (`protocolVersion: 1`). O servidor escuta na porta `8080` por padrão.

### Princípios

- **HTTP** (`/api/v1/...`) para comandos, consultas, sessão e arquivos; **WebSocket** (`/ws/v1`) só para receber estado em tempo real e presença.
- O servidor manda **snapshots completos** do estado dinâmico mais **eventos tipados** de cada transição. A geometria da **Pista** fica separada, em `GET /api/v1/track`.
- O **Diretor de Prova** entrega, para o **Piloto** da vez, a lista `availableActions` com cada jogada legal já resolvida: trajeto (`path`), destino, desfecho (`outcome`), desgaste (`wearDelta`), se completa volta, se causa **Abandono** ou **Nova Largada**. Uma interface nunca precisa reimplementar regras nem geometria hexagonal.
- Erros usam um envelope único com código e mensagem em português.

### Rotas

| Rota | Acesso | Uso |
|---|---|---|
| `GET /api/v1/info` | LAN, CORS aberto | identidade e versão do servidor |
| `GET /api/v1/room` | LAN, CORS aberto | snapshot completo da **Sala** |
| `GET /api/v1/track` | LAN, CORS aberto | geometria da **Pista** ativa e seu hash |
| `GET /api/v1/events?sinceSeq=<n>` | LAN, CORS aberto | últimas 100 transições após `seq` |
| `POST /api/v1/session/join` | LAN, CORS aberto | entrar no lobby com `{ name, color }`; devolve `pilotId` e `token` |
| `POST /api/v1/session/claim` | LAN, CORS aberto | reivindicar um carro na **Retomada de Assentos** |
| `POST /api/v1/session/transfer` | LAN, CORS aberto | assumir um carro por QR de transferência |
| `DELETE /api/v1/session` | Bearer | sair da **Sala** |
| `PATCH /api/v1/pilot/profile` | Bearer | mudar nome ou **Equipe** no lobby |
| `PUT /api/v1/pilot/intent` | Bearer | destacar uma jogada (`{ actionId }` ou `null`) no **Tabuleiro** antes de confirmar |
| `POST /api/v1/pilot/action` | Bearer | confirmar uma jogada com `{ expectedSeq, action }` |
| `/api/v1/host/*` | só `localhost` | controles do **Anfitrião** |
| `GET /schemas/v1/{nome}.schema.json` | LAN, CORS aberto | os contratos, offline |

Autenticação de **Piloto**: cabeçalho `Authorization: Bearer <token>`, sem cookies.

### Ações do Piloto

`action.type` é um destes: `choose_tire`, `roll_launch`, `move`, `oil_straighten`, `gravel_return`, `pit_repair`, `pit_change_tire`, `pit_request_release` e `stay_stopped`. O caminho mais simples é escolher um item de `availableActions` e enviar seu `actionId` junto com o `type`.

### Concorrência otimista

Cada transição real do jogo incrementa `seq`. Uma jogada leva `expectedSeq`; se o estado mudou, a resposta é `409 STALE_STATE` e a interface deve se atualizar. Intenção e presença não alteram `seq`, então nunca invalidam uma confirmação.

### WebSocket `/ws/v1`

1. Conecte e envie `{ "type": "auth", "token": "<token>" }`. Sem token, a conexão recebe só o estado público (útil para um **Tabuleiro** ou overlay). Nunca envie o token na query string.
2. O servidor manda frames `snapshot` e `state_update` (com `room`, `events`, `self` e `availableActions`), além de `intent`, `presence`, `ui_changed` e `shutdown`.
3. Para recuperar transições perdidas, envie `{ "type": "resync", "sinceSeq": <n> }`. Use `ping` para manter a conexão viva.

### Segurança

As rotas públicas e de **Piloto** aceitam qualquer origem (CORS aberto), para permitir **Clientes Externos** na LAN. As rotas e o WebSocket do **Anfitrião** só aceitam conexões de `localhost` e validam `Host` e `Origin`.

## Criar um Pacote de Interface (`uis/<slug>/ui.json`)

Contrato: [`ui.schema.json`](../schemas/v1/ui.schema.json).

Um **Pacote de Interface** é um site estático numa subpasta `uis/<slug>/` ao lado do executável. Ele substitui o **Tabuleiro** (`/`, slot `board`) e/ou o **Painel de Controle** (`/play`, slot `controller`) e conversa com o jogo pelo protocolo acima.

```json
{
  "schemaVersion": 1,
  "id": "meu-tema-f1",
  "name": "Meu Tema F-1",
  "version": "1.0.0",
  "protocolVersion": 1,
  "author": "Seu Nome",
  "description": "Substitui Tabuleiro e Painel de Controle via protocolo aberto.",
  "slots": {
    "board": { "entry": "board/index.html" },
    "controller": { "entry": "controller/play.html" }
  }
}
```

- `id` usa letras minúsculas, números e hífen, e não pode ser `official`.
- O **Anfitrião** escolhe em `/host`, de forma independente, qual pacote ocupa cada slot, sem fechar a **Sala**. O servidor avisa os clientes com o frame `ui_changed` para recarregarem.
- Os arquivos ficam confinados à pasta do pacote (`..` e links simbólicos externos são bloqueados) e podem ser referenciados por caminho relativo ou por `/uis/<id>/<arquivo>`.
- `/host`, `/about`, `/guide`, `/create`, `/api/*`, `/ws/*` e `/schemas/*` sempre usam a versão oficial. Se o pacote falhar, o servidor volta à interface oficial.

## Criar um Cliente Externo

Um **Cliente Externo** é qualquer programa na mesma rede (overlay de transmissão, hardware caseiro, app próprio) que fala direto com o protocolo, sem ser servido pelo executável. Para só acompanhar a corrida, basta `GET /api/v1/track` mais o WebSocket sem token. Para pilotar, entre com `POST /api/v1/session/join`, autentique o WebSocket com o token e confirme jogadas com `POST /api/v1/pilot/action`.
