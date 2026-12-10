# Cockpit — guia de uso do logo

## 1. O logo

**Ideia:** a grelha de 6 marchas (duplo H) gravada numa **Casa** hexagonal, com a **6ª marcha engatada**. O
**Tabuleiro** (a Casa) e o **Painel de Controle** (o câmbio) viram uma forma só, e o logo conta a regra central do
jogo: a marcha engatada decide quantas Casas o carro anda.

| Versão | Arquivo-mestre (`kit/master/`) | Quando usar |
|---|---|---|
| Horizontal (principal) | `cockpit-horizontal.svg` | Cabeçalhos, site, README, telas largas |
| Empilhada | `cockpit-stacked.svg` | Tela de abertura, caixa, cartazes, espaços quadrados |
| Símbolo | `cockpit-symbol.svg` | Ícone, avatar, carimbo, quando o nome já aparece por perto |
| Símbolo pequeno | `cockpit-symbol-small.svg` | **16–48 px**: favicon, aba, ícone da bandeja (fendas mais largas) |
| Letreiro | `cockpit-wordmark.svg` | Raramente: quando o símbolo já aparece em outro lugar da tela |
| Negativo | `*-reversed.svg` | Sobre Azul Box ou fundos escuros (fendas um pouco mais largas, para compensar o branco que "engorda") |
| Uma cor | `*-mono.svg`, `cockpit-symbol-navy.svg` | Gravação, carimbo, impressão em uma cor (a bola vira furo) |

O letreiro "COCKPIT" é desenhado à mão: as letras têm pontas a 60°, como a Casa. **Não existe fonte para ele.**
Nunca digite o nome para imitá-lo; use sempre o arquivo.

## 2. Área de proteção

Deixe livre em volta do logo, em todos os lados, **1 × a bola da alavanca** (o diâmetro do círculo amarelo, cerca de
18 % da altura do símbolo). A área cresce junto com o logo.

## 3. Tamanho mínimo

| Versão | Tela | Impressão |
|---|---|---|
| Horizontal | 120 px de largura | 30 mm |
| Empilhada | 64 px de largura | 18 mm |
| Símbolo | 48 px | 10 mm |
| Símbolo pequeno | 16 px | 5 mm |

Abaixo de 48 px, use sempre `cockpit-symbol-small.svg` (ou `favicon.svg`/`favicon.ico`).

## 4. Cor

| Nome | HEX | RGB | CMYK | Pantone (aprox.) |
|---|---|---|---|---|
| **Azul Box** (principal) | `#0F1F3A` | 15 · 31 · 58 | 74 · 47 · 0 · 77 | 2767 C |
| **Amarelo Marcha** (destaque) | `#EAB308` | 234 · 179 · 8 | 0 · 24 · 97 · 8 | 7408 C |
| Branco | `#FFFFFF` | 255 · 255 · 255 | 0 · 0 · 0 · 0 | — |

As duas cores vêm do ícone atual e da **Mesa Grow Clássico**. Os valores Pantone são aproximações: confirme na
escala impressa antes de produzir peças físicas.

- O **amarelo aparece só na bola da alavanca**: é a marcha engatada. Todo o resto do logo é de uma cor só.
- Contraste: Azul Box sobre branco ≈ 16:1; amarelo sobre Azul Box ≈ 9:1. **Nunca** use amarelo sobre branco (≈ 1,9:1).

**Pares de logo e fundo aprovados:** colorido sobre branco ou claro · negativo (branco + amarelo) sobre Azul Box ou
escuro · uma cor azul ou preto sobre claro · uma cor branco sobre escuro. Sobre foto ou sobre a Pista, use o negativo
numa área calma, ou o símbolo na placa azul (`symbol/cockpit-symbol-app-icon.svg`).

## 5. Tipografia

O letreiro é desenho próprio, sem licença de fonte envolvida. A tipografia da interface continua a mesma e não
compete com o letreiro: use no máximo uma família de texto ao lado do logo.

## 6. Não faça

Não estique nem achate · não gire (a grelha de marchas tem um lado certo) · não mude a marcha engatada nem ponha a bola
em outra fenda · não pinte a Casa de amarelo · não acrescente sombra, contorno, degradê ou brilho · não reorganize nem
redimensione as partes de uma assinatura · não use o símbolo grande abaixo de 48 px (troque pelo pequeno) · não
redigite o letreiro com uma fonte.

## 7. Arquivos

```
docs/logo/
├── concepts.png             rodada de conceitos (A, B, C)
├── gen.py / gen_kit.py      geradores das artes (python docs/logo/gen_kit.py)
└── kit/
    ├── master/              SVGs-mestre (fonte da verdade)
    ├── master-png/          PNGs 1200 px dos mestres
    ├── symbol/              variantes do símbolo + favicon.ico/svg, apple-touch, icon-192/512,
    │                        maskable, site.webmanifest, head-snippet.html
    ├── lockups/             horizontal/empilhada/letreiro em preto, branco e azul (SVG + PNG 1200)
    ├── presentation.html    prancha de apresentação (abre offline)
    └── slides/              a prancha em PNG
```

Ícones da web: copie `symbol/favicon.ico`, `favicon.svg`, `apple-touch-icon.png`, `icon-192.png`, `icon-512.png`,
`maskable-512.png` e `site.webmanifest` para a raiz pública, e cole `head-snippet.html` no `<head>`.

## 8. Observações finais

- **Marca registrada:** nenhuma busca de anterioridade foi feita. Antes de uso comercial, consulte o INPI e faça uma
  busca reversa de imagem.
- **Testes feitos:** auditoria de SVG (98–100/100), renderização em 16/24/32/64 px, versões em uma cor e em negativo, e
  mockups. Não houve teste de impressão física nem de bordado.
- **Ainda em aberto:** aplicar os ícones no projeto (`assets/icon/`, `web/public/`, `site/`, o ícone do executável via
  `tools/genicon`) e ajustar o tema da interface às duas cores.
