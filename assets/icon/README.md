# Fontes do ícone

Estas são as fontes versionadas de todos os ícones gerados do app. Não edite os
arquivos gerados: altere a fonte e rode `go run ./tools/genicon`.

| Fonte | O que é | Gera |
| --- | --- | --- |
| `cockpit-icon.svg` | Ícone principal: cópia byte a byte de `docs/logo/kit/master/cockpit-symbol-small.svg` (hexágono Azul Box, fendas abertas, bola Amarelo Marcha). | `web/public/favicon.svg`, `web/public/favicon.ico`, `cmd/cockpit/rsrc_windows_amd64.syso` |
| `cockpit-icon-plate.svg` | Ícone em placa: placa Azul Box arredondada com o símbolo pequeno invertido (`cockpit-symbol-small-reversed.svg`) a 62,5 %, como em `docs/logo/kit/symbol/cockpit-symbol-app-icon.svg`, mas com as coordenadas já transformadas (o renderizador Go não aceita `transform`). | `web/public/apple-touch-icon.png` (180 px) |

O modo `--syso-only`, usado pelo workflow de release, lê só o ícone principal.

O gerador grava os três favicons também na landing page (`site/`), com os mesmos bytes
de `web/public`; um teste em `internal/iconres` garante a igualdade. O símbolo do
cabeçalho e do rodapé da landing page (`site/img/cockpit-symbol-reversed.svg`) é cópia
byte a byte de `docs/logo/kit/master/cockpit-symbol-small-reversed.svg` (o negativo, porque
o fundo da página é escuro).

O kit completo do logo e o guia de uso (cores, área de proteção, tamanhos mínimos)
ficam em [`docs/logo/`](../../docs/logo/README.md).
