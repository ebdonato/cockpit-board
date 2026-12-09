# Cockpit — Especificação de Regras (Fórmula 3000 e Fórmula 1)

> **Propósito deste documento.** Especificação textual completa das regras do jogo de tabuleiro *Cockpit* (Grow), escrita para ser lida por pessoas **e** usada como fonte de verdade por agentes de IA/LLMs que irão implementar uma versão digital do jogo.
>
> **Fonte:** manual original escaneado (`docs/cockpit_regras.pdf`, 10 páginas + foto do painel). O site ilustrado com as figuras está em `site/regras.html`.
>
> **Convenções usadas aqui:**
> - **[MANUAL]** — regra explicitamente escrita no manual.
> - **[PAINEL]** — informação lida no painel de controle impresso (foto/figuras), não no texto.
> - **[INFERIDO]** — dedução forte a partir do texto/figuras, não dita literalmente.
> - **[AMBÍGUO → padrão sugerido]** — o manual não define ou se contradiz; é dado um comportamento padrão recomendado para a implementação, que deve ser configurável.
> - Palavras **DEVE / NÃO PODE / PODE** têm sentido normativo.
> - IDs de regra (`R-xxx`) permitem referência cruzada em código, testes e prompts.

---

## Índice

1. [Visão geral](#1-visão-geral)
2. [Glossário](#2-glossário)
3. [Componentes](#3-componentes)
4. [Tabuleiro (pista)](#4-tabuleiro-pista)
5. [Painel de controle](#5-painel-de-controle)
6. [Regras núcleo de movimento (comuns a F-3 e F-1)](#6-regras-núcleo-de-movimento-comuns-a-f-3-e-f-1)
7. [Modo Fórmula 3000 (F-3)](#7-modo-fórmula-3000-f-3)
8. [Modo Fórmula 1 (F-1)](#8-modo-fórmula-1-f-1)
9. [Quadro de eventos (tabela de penalidades)](#9-quadro-de-eventos-tabela-de-penalidades)
10. [Treinos classificatórios](#10-treinos-classificatórios)
11. [Modelo de estado sugerido](#11-modelo-de-estado-sugerido)
12. [Algoritmos de turno (pseudocódigo)](#12-algoritmos-de-turno-pseudocódigo)
13. [Ambiguidades e decisões de design](#13-ambiguidades-e-decisões-de-design)
14. [Casos de teste de referência](#14-casos-de-teste-de-referência)

---

## 1. Visão geral

*Cockpit* é um jogo de corrida de carros em tabuleiro hexagonal para **1 a 6 pilotos** (carros). Cada piloto controla um carro na pista e um **painel de controle** pessoal, onde marca a marcha engatada e (no modo F-1) o estado mecânico do carro.

O princípio central: **a marcha engatada determina exatamente quantas casas o carro anda em linha reta no turno**. O desafio é dosar a velocidade para fazer as curvas sem sair da pista (brita), sem parar sobre manchas de óleo e sem bater em outros carros.

Há dois modos:

| Modo | Complexidade | Usa do painel | Usa cartas do tempo | Penalidades mecânicas |
|---|---|---|---|---|
| **Fórmula 3000 (F-3)** | Simplificado | Só o câmbio (1 pino) | Não | Não (acidentes só atrasam) |
| **Fórmula 1 (F-1)** | Completo | Painel inteiro (6 pinos + limitador) | Sim | Sim (suspensão, pneus, spoiler, freios, velocidade limite, boxes) |

O F-1 é uma **extensão** do F-3: todas as regras de F-3 valem no F-1, salvo quando o F-1 as altera ou acrescenta.

**Condição de vitória (ambos os modos):** a corrida tem **7 voltas**. O primeiro carro a cruzar (ou ultrapassar) a linha de chegada ao completar a 7ª volta vence. A corrida continua até todos os carros em pista cruzarem a linha, para definir a classificação final.

---

## 2. Glossário

| Termo | Significado |
|---|---|
| **Casa** | Um hexágono do tabuleiro. |
| **Pista** | Casas hexagonais claras por onde os carros podem andar. |
| **Brita** | Área fora dos limites da pista (caixa de brita). Sair da pista = "atolar na brita". |
| **Óleo / mancha de óleo** | Casas de pista marcadas com mancha de óleo. Parar sobre uma = derrapagem. |
| **PM** | Ponto Morto (marcha 0). Carro parado. |
| **Marcha** | 1ª a 6ª. Determina quantas casas o carro anda. |
| **Velocidade baixa** | 1ª, 2ª, 3ª ou 4ª marcha. |
| **Velocidade alta** | 5ª ou 6ª marcha. |
| **VL (velocidade limite)** | Maior marcha que o carro pode engatar. Normal = 6ª (300 km/h). |
| **VL-1** | Redução de uma marcha na velocidade limite. Reduções são cumulativas. |
| **Pino limitador** | Pino de cor diferente colocado no câmbio sobre a **menor marcha proibida**, indicando a VL atual. |
| **Grid de largada** | 6 casas numeradas de largada (posições 1 a 6). |
| **Pole-position** | 1ª posição do grid. |
| **Supervisor** | Jogador designado que faz checagens gerais (voltas, clima, pinos). Também é piloto. |
| **Contador de voltas** | Trilha no tabuleiro com posições 0–7 e uma ficha. |
| **Pontos meteorológicos** | 6 círculos vermelhos numerados de 1 a 6 ao longo do circuito (F-1). |
| **Peão transparente** | Marcador colocado sobre o ponto meteorológico sorteado (F-1). |
| **Cartas do tempo** | Cartas de "sol" e "chuva" (F-1). |
| **Pneus slick** | Adequados para tempo bom (sol). |
| **Pneus biscoito** | Adequados para chuva. |
| **Boxes** | Área de hexágonos mais escuros ao lado da linha de chegada, para reparos (F-1). |
| **Pit-stop** | Parada nos boxes para reparos. |
| **Reparo rápido / lento** | Faixas do painel: reparo rápido leva o pino a 0 em 1 jogada; lento exige 2 jogadas. |
| **Não reparável** | Faixa da suspensão que não pode ser consertada. |
| **Abandono** | Posição final de uma trilha do painel: o carro abandona a prova. |
| **Jogada / vez / turno** | A ação de um piloto quando chega a sua vez. |
| **Dobradinha** | Dois dados com o mesmo número. |

---

## 3. Componentes

- **Tabuleiro** com o circuito em hexágonos (ver §4).
- **Até 6 carros** de cores diferentes.
- **Painéis de controle**, um por piloto (montados dobrando as abas dos cantos).
- **Pinos coloridos**: por piloto, 6 pinos da cor do seu carro + 1 pino limitador de outra cor (a cor que sobrar). No F-3 usa-se apenas 1 pino (câmbio).
- **2 dados de 6 faces** (d6).
- **12 cartas do tempo** (sol/chuva). [AMBÍGUO → ver A-01 sobre a composição]
- **Peão transparente** (marcador meteorológico).
- **Ficha do contador de voltas**.

---

## 4. Tabuleiro (pista)

Elementos do tabuleiro relevantes para as regras:

- **R-401** Grade de casas hexagonais formando um circuito fechado. [MANUAL/figuras]
- **R-402** Casas de **pista** (claras) e área de **brita** fora dos limites. [MANUAL]
- **R-403** Várias casas de pista contêm **mancha de óleo**. [MANUAL]
- **R-404** **Grid de largada** com 6 posições numeradas 1–6. [MANUAL]
- **R-405** **Linha de chegada/largada** ("reta de largada"). [MANUAL]
- **R-406** **Área dos boxes**: hexágonos mais escuros, ao lado da linha de chegada. [MANUAL]
- **R-407** **Contador de voltas** com posições 0 a 7. [MANUAL/figura 11]
- **R-408** **6 pontos meteorológicos** (círculos vermelhos numerados 1–6) espalhados ao longo do circuito. [MANUAL]
- **R-409** **Linha tracejada amarela** perto do ponto meteorológico 2 (usada nos treinos classificatórios). [MANUAL]
- **R-410** Local para o monte de **cartas do tempo** e **dois quadros de eventos** impressos. [MANUAL]

> Para a versão digital, o tabuleiro deve ser modelado como um grafo de hexágonos com atributos por casa: `tipo ∈ {pista, brita, boxes}`, `oleo: bool`, `grid_pos: 1..6 | null`, `linha_chegada: bool`, `ponto_meteo: 1..6 | null`, `linha_tracejada_treino: bool`. O mapa exato do tabuleiro (coordenadas) não consta no manual textual; deve ser digitalizado a partir do tabuleiro físico (a figura 11 do manual mostra o circuito completo).

---

## 5. Painel de controle

O painel tem 5 áreas: **Suspensão, Pneus, Spoiler, Freios** (trilhas de desgaste) e **Câmbio** (marchas), mais o encaixe do **Limitador**.

### 5.1 Câmbio [PAINEL]

| Posição | Marcha | Velocidade | Casas por turno | Faixa |
|---|---|---|---|---|
| 0 | PM | 0 km/h | 0 | — |
| 1 | 1ª | 50 km/h | 1 | Baixa |
| 2 | 2ª | 100 km/h | 2 | Baixa |
| 3 | 3ª | 150 km/h | 3 | Baixa |
| 4 | 4ª | 200 km/h | 4 | Baixa |
| 5 | 5ª | 250 km/h | 5 | Alta |
| 6 | 6ª | 300 km/h | 6 | Alta |

- **R-501** A marcha `n` faz o carro avançar exatamente `n` casas. [INFERIDO de "engate a 1ª marcha e movimente seu carro, avançando uma casa" e "anunciar a marcha utilizada e avançar o número de casas correspondente"]

### 5.2 Trilhas de desgaste [PAINEL]

Cada trilha tem um pino que começa em **0** e avança conforme eventos. As faixas abaixo foram lidas no painel impresso.

**Suspensão (posições 0–10)**

| Posições | Efeito na VL | Reparo |
|---|---|---|
| 0–4 | nenhum | rápido |
| 5–7 | VL-1 | lento |
| 8–9 | VL-1 adicional (total **VL-2**, ver nota) | **não reparável** |
| 10 | **ABANDONO** | — |

> Nota: o painel imprime "VL-1" sob 5–7 e outro "VL-1" sob 8–9; o texto diz que, na área não reparável, a velocidade fica "reduzida em pelo menos duas marchas (duas vezes VL-1)". Logo, 8–9 ⇒ VL-2 da suspensão.

**Pneus (posições 0–7) + tipo**

| Posições | Efeito na VL | Reparo |
|---|---|---|
| 0–5 | nenhum | rápido |
| 6 | VL-1 | lento |
| 7 | **ABANDONO** | — |

Campo extra **TIPO**: `SLICK` (sol) ou `BISCOITO` (chuva) — marcado com um dos pinos do piloto.

**Spoiler (posições 0, 1, 2, 3, >3)**

| Posições | Efeito na VL | Reparo |
|---|---|---|
| 0–2 | nenhum | rápido |
| 3 | VL-1 | rápido |
| >3 (índice 4) | VL-1 | lento |

Não há abandono por spoiler; o pino permanece em ">3" se receber mais danos. [INFERIDO]

**Freios (posições 0, 1, 2, 3, >3)**

| Posições | Uso deliberado permitido? | Efeito na VL | Reparo |
|---|---|---|---|
| 0–2 | **sim** | nenhum | rápido |
| 3 | não | nenhum | rápido |
| >3 (índice 4) | não | VL-1 | lento |

Não há abandono por freios; o pino permanece em ">3". [INFERIDO]

### 5.3 Velocidade limite e pino limitador

- **R-510** VL base = 6ª marcha. [MANUAL]
- **R-511** Cada fonte de "VL-1" reduz a VL em uma marcha. As reduções são **cumulativas**. [MANUAL]
- **R-512** Fontes de redução:
  - Suspensão 5–7: −1; Suspensão 8–9: −2.
  - Pneus em 6: −1.
  - Spoiler em 3 ou >3: −1.
  - Freios em >3: −1.
  - **Pneus inadequados** ao clima atual (slick com chuva, biscoito com sol): −1. [MANUAL]
- **R-513** `VL = max(1, 6 − soma_das_reduções)`. A VL mínima é a 1ª marcha (50 km/h). [MANUAL: "possível acumular problemas a ponto de ... 50 km/h (1ª marcha)"]
- **R-514** O pino limitador fica sobre a marcha `VL + 1` (a menor proibida). Sem reduções, o limitador fica fora do câmbio (no encaixe "LIMITADOR"). [MANUAL]
- **R-515** O piloto **NÃO PODE** engatar marcha acima da VL. [MANUAL]
- **R-516** Quando a VL cair abaixo da marcha atual (ex.: dano recebido em alta velocidade), o piloto deve reduzir até a VL. [AMBÍGUO → ver A-07]

Exemplos [MANUAL]:
- Suspensão em 5, 6 ou 7 ⇒ limitador na 6ª ⇒ VL = 5ª (250 km/h).
- Suspensão em VL-1 **e** spoiler em 3 ⇒ limitador na 5ª ⇒ VL = 4ª (200 km/h).

### 5.4 Configuração inicial do painel

- F-3: apenas o pino do câmbio, em **PM**. [MANUAL]
- F-1: pinos de Suspensão, Pneus, Spoiler, Freios em **0**; câmbio em **PM**; limitador no encaixe próprio; o 6º pino marca o **tipo de pneu** após a escolha. [MANUAL, Fig. 1]

---

## 6. Regras núcleo de movimento (comuns a F-3 e F-1)

### 6.1 Ordem de jogo

- **R-601** A ordem de jogo é definida pela posição no grid: o pole-position joga primeiro, depois o 2º, e assim por diante. Fisicamente, os jogadores sentam-se em ordem, cada um jogando após o piloto à sua direita. [MANUAL]
- **R-602** A ordem é **fixa** durante toda a corrida (ordem de largada), não muda conforme a posição na pista. [AMBÍGUO → ver A-04]
- **R-603** Com 2 ou 3 jogadores humanos, cada um pode controlar uma equipe de 2 carros. [MANUAL]

### 6.2 Troca de marcha

- **R-610** No início da sua vez, o piloto escolhe a marcha do turno e move o pino do câmbio.
- **R-611** A marcha pode **subir ou descer no máximo uma posição por turno**, ou permanecer igual. [INFERIDO de: "reduziu de 6ª para 5ª, como é o correto"; "continuar assim, reduzindo para 4ª, ou aumentando para 6ª"; "imprimindo-lhe gradativamente maior velocidade"; "vá reduzindo a velocidade até ficar em PM"]
- **R-612** A marcha escolhida NÃO PODE exceder a VL (F-1).
- **R-613** Regras especiais de acidentes forçam a marcha para PM ou 1ª, ignorando R-611 (ver §6.5–6.7).

### 6.3 Movimento

- **R-620** O carro avança **exatamente** o número de casas da marcha engatada, **em linha reta** (um "trecho reto"). [MANUAL: "trecho reto exigido pela sua marcha"; Fig. 11 mostra cada movimento como um segmento reto]
- **R-621** Em F-1, o uso deliberado dos freios reduz esse total em 1 casa (§8.8.4).
- **R-622** Direção: o carro anda em uma das 6 direções hexagonais. [AMBÍGUO → ver A-02 sobre restrições de direção/orientação do carro]
- **R-623** Dois carros **NÃO PODEM** ocupar a mesma casa. Um carro **não pode atravessar** uma casa ocupada. [MANUAL]
- **R-624** Em PM o carro não se move (0 casas), mas a jogada é consumida.

### 6.4 Resolução do movimento (ordem de checagem)

Ao traçar o trecho reto casa a casa, a partir da casa de origem:

1. Se a próxima casa está **ocupada por outro carro** → **colisão** (§6.7): o carro para na casa imediatamente anterior.
2. Se a próxima casa está **fora da pista** (brita) → **atolamento na brita** (§6.6).
3. Caso contrário, avança para essa casa.
4. Ao terminar o total exigido, se a casa final tem **óleo** → **derrapagem** (§6.5).

Passar por cima de óleo sem terminar o movimento nele **não** causa derrapagem. [MANUAL: "você parar sobre uma delas"]

> [AMBÍGUO → A-03] A ordem entre colisão e brita quando ambas ocorreriam no mesmo trecho não é definida; o padrão sugerido é processar casa a casa, na ordem acima, e o primeiro evento encerra o movimento.

### 6.5 Derrapagem (óleo)

- **R-650** Ocorre quando o carro **termina** o movimento sobre uma casa com óleo. [MANUAL]
- **R-651** Ao término do movimento, o carro é **virado para trás** (indicador "derrapou") e o câmbio vai para **PM**. [MANUAL]
- **R-652** Na próxima vez, o piloto **endireita o carro**, virando-o para o lado por onde irá sair, **permanecendo na mesma casa** de óleo. Isso consome a jogada inteira. [MANUAL]
- **R-653** Na vez seguinte, engata a **1ª marcha** e continua normalmente. [MANUAL]
- Custo total: o turno do evento + 1 turno parado (endireitar) + retomada em 1ª.

### 6.6 Atolamento na brita

- **R-660** Ocorre quando o movimento ultrapassa os limites da pista. [MANUAL]
- **R-661** O carro é posicionado **na brita, junto à casa de pista por onde saiu**, e o câmbio vai para **PM**. [MANUAL]
- **R-662** Na próxima vez, engata a **1ª marcha** e volta à pista por **uma casa vizinha** daquela por onde saiu. [MANUAL]
- **R-663** F-1: aplicar penalidades do quadro de eventos conforme a velocidade (baixa/alta) no momento do acidente (§9).

### 6.7 Colisão

- **R-670** Ocorre quando o carro não consegue completar o trecho reto por haver outro carro no caminho. [MANUAL]
- **R-671** O carro que bateu avança até a casa **imediatamente anterior** ao carro atingido. [MANUAL]
- **R-672** O carro que bateu vai para **PM**; na próxima vez engata **1ª** e continua. [MANUAL]
- **R-673** O carro que **sofreu** a batida tem sua marcha posicionada em **1ª** imediatamente. [MANUAL]
- **R-674** F-1: o carro que bateu sofre penalidade "Bater em carro adversário"; o atingido sofre "Sofrer batida". **Para ambos, a faixa de velocidade (baixa/alta) considerada é a do carro que bateu.** [MANUAL, quadro "Atenção" pág. 7]
- **R-675** F-1: a colisão pode ser evitada com uso deliberado dos freios, se permitido (§8.8.4).

---

## 7. Modo Fórmula 3000 (F-3)

### 7.1 Preparação

- **R-701** Cada piloto escolhe um carro, pega um painel e **um pino** da cor do carro, colocado em **PM**. Demais pinos e as cartas não são usados. [MANUAL]
- **R-702** Define-se, por qualquer critério, a ordem em que os pilotos vão sortear o grid. [MANUAL]
- **R-703** Sorteio do grid: na ordem definida, cada piloto lança **1 dado** e coloca seu carro na posição do grid igual ao número sorteado. Se a posição já estiver ocupada, lança novamente até obter uma posição livre. Posições podem ficar vazias com menos de 6 jogadores. [MANUAL]
- **R-704** A ordem de jogo segue o grid (R-601).
- **R-705** Escolhe-se (ou sorteia-se) um **supervisor**, que verifica na largada se todos os pinos estão em PM e a ficha do contador de voltas está em **0**. [MANUAL]

### 7.2 Largada

- **R-710** Na **primeira vez de jogar** de cada piloto (e somente nela), ele lança **2 dados**. [MANUAL]
  - Soma **> 5** (6 a 12): "viu a luz verde" → engata **1ª** e avança **1 casa** nesta mesma jogada.
  - Soma **≤ 5** (2 a 5): "atrasou-se" → permanece em **PM**, sem mover. Na próxima vez engata a 1ª e começa a se mover.
- Probabilidade de atraso: 10/36 ≈ 27,8%.

### 7.3 Durante a corrida

- **R-720** Cada turno: escolher marcha (R-611), mover em linha reta (R-620), resolver eventos (§6.4–6.7).
- **R-721** No F-3, acidentes **não** geram penalidades mecânicas; apenas fazem o carro perder tempo (PM, 1ª etc.).

### 7.4 Contador de voltas

- **R-730** Sempre que o **líder** da prova ultrapassar ou se posicionar sobre a reta de largada, o supervisor move a ficha do contador de voltas para a posição seguinte e anota em que volta estão os demais pilotos. [MANUAL]
- **R-731** A versão digital deve rastrear a volta de **cada** carro individualmente (contagem de cruzamentos da linha de chegada no sentido correto). [INFERIDO]

### 7.5 Bandeirada final

- **R-740** Ao completar a **7ª volta**, o líder recebe a bandeirada e é o **vencedor**. [MANUAL]
- **R-741** A corrida continua até todos os pilotos na pista cruzarem a linha de chegada, para formar a classificação final. [MANUAL]
- **R-742** Para completar a prova é necessário **cruzar ou ultrapassar** a linha de chegada; parar antes dela não conta. [MANUAL, Fig. 8]
- **R-743** Classificação: ordem em que os carros completam a 7ª volta. Carros que abandonaram ficam atrás. [INFERIDO]

---

## 8. Modo Fórmula 1 (F-1)

O F-1 adiciona: estado mecânico do carro, clima e pneus, velocidade limite, uso de freios, boxes, nova largada após batida e treinos classificatórios.

### 8.1 Sequência de uma prova

1. Ajuste do painel de controle.
2. Definição do grid de largada.
3. Posicionamento dos pilotos.
4. Determinação das condições do tempo.
5. Escolha do tipo de pneus.
6. Rotina meteorológica (inicial).
7. Largada.
8. Desenvolvimento da prova.
9. Bandeirada final.

### 8.2 Ajuste do painel

- **R-801** Cada piloto pega 6 pinos da cor do seu carro + 1 pino limitador (de uma cor que sobrar) e os coloca no painel conforme §5.4. Um dos pinos será usado para marcar o tipo de pneu. [MANUAL]
- **R-802** A posição dos pinos DEVE ser atualizada a cada evento (de uma colisão a uma simples troca de marcha). [MANUAL]

### 8.3 Grid de largada

- **R-810** Definido por sorteio com dado (como F-3, R-703) **ou** por treinos classificatórios (§10), à escolha dos jogadores. [MANUAL]

### 8.4 Posicionamento dos pilotos

- **R-815** Igual ao F-3 (R-601). [MANUAL]

### 8.5 Condições do tempo (probabilidade)

- **R-820** O supervisor embaralha as cartas do tempo, sorteia **2** e as deixa **fora do jogo** (viradas para baixo / não reveladas). [MANUAL]
- **R-821** Todos os jogadores devem saber quais são as **10 cartas restantes**. Cada carta representa 10% de probabilidade. Ex.: 4 de sol + 6 de chuva = 40% sol / 60% chuva. [MANUAL]
- Na versão digital: revelar a todos a composição (nº de sol/chuva) das 10 cartas em jogo.

### 8.6 Escolha dos pneus

- **R-830** Com base na probabilidade, cada piloto escolhe o tipo de pneu: **slick** (tempo bom) ou **biscoito** (chuva). [MANUAL]
- **R-831** Ordem de escolha: pole-position primeiro, depois os demais na ordem do grid. A escolha é pública. [MANUAL]
- **R-832** O tipo só pode ser trocado nos **boxes** (§8.9). [MANUAL]

### 8.7 Rotina meteorológica

- **R-840** Após a escolha dos pneus e antes da largada, executa-se a **primeira rotina**: [MANUAL]
  1. O supervisor embaralha as **10 cartas** em jogo e **vira a primeira**, deixando-a sobre o monte. Ela indica o clima atual (sol ou chuva) até a próxima rotina.
  2. Cada piloto verifica se seu pneu é adequado ao clima atual. Se **inadequado**, aplica **VL-1** (pino limitador na 6ª se não houver outras reduções).
  3. O supervisor confere pneus/limitadores de todos.
  4. O supervisor lança **1 dado** e coloca o **peão transparente** sobre o ponto meteorológico com esse número (1–6).
- **R-841** Quando o **líder** da prova **atingir ou ultrapassar** o ponto meteorológico marcado, faz-se uma pausa e executa-se nova rotina (passos 1–4: embaralhar as 10 cartas, virar a primeira, checar pneus/limitadores, sortear novo ponto). [MANUAL]
- **R-842** O clima pode mudar várias vezes durante a prova. [MANUAL]
- **R-843** A cada nova rotina, os pilotos reajustam o limitador conforme a adequação dos pneus ao novo clima (a penalidade de pneu inadequado pode surgir ou desaparecer). [MANUAL]

> [AMBÍGUO → A-05] Se o dado sortear um ponto que o líder já ultrapassou nesta volta, o padrão sugerido é que o gatilho ocorra quando o líder alcançar esse ponto na volta seguinte.

### 8.8 Largada (F-1)

- **R-850** Procedimento igual ao F-3 (R-710). [MANUAL]
- **R-851** **Nova largada**: se houver batida entre dois carros logo no início, a largada é refeita **se e somente se**: [MANUAL]
  - (a) todos os carros, envolvidos ou não, estiverem em velocidade baixa (no máximo 4ª marcha); **e**
  - (b) nenhum carro tiver atingido ou ultrapassado o **ponto meteorológico 5**.
- **R-852** O piloto **causador** da batida larga com seu "**carro reserva**" (conceito abstrato: é o mesmo carro). Cada piloto tem **um único** carro reserva. [MANUAL]
- **R-853** Se o mesmo piloto causar outra batida em uma nova largada, ele **abandona a prova** por falta de carro. [MANUAL]
- **R-854** Admitem-se no máximo **duas novas largadas**. Na terceira, uma nova colisão é considerada comum e a prova continua normalmente. [MANUAL]
- Nova largada = carros voltam ao grid original, painéis resetados? [AMBÍGUO → ver A-06]

### 8.9 Desenvolvimento da prova

#### 8.9.1 Acidentes de percurso

- **R-860** Atolamento na brita, colisões e derrapagens funcionam como no F-3 (§6.5–6.7), **mais** penalidades no painel segundo o quadro de eventos (§9). [MANUAL]
- **R-861** Penalidades são maiores em velocidade alta (5ª/6ª). [MANUAL]
- Exemplo [MANUAL]: atolar na brita em alta → marcha em PM; pneus +1; suspensão +2; spoiler +1.

#### 8.9.2 Desgaste de pneus

- **R-865** A cada vez que o carro **passa pela linha de chegada**, o pino de pneus avança **+1** ("completar volta na pista"). [MANUAL]
- É possível terminar a prova sem ir aos boxes, se o piloto administrar bem o carro. [MANUAL] (ver A-08)

#### 8.9.3 Velocidade limite

Ver §5.3. Atenção [MANUAL]: pneus inadequados ao clima em vigor reduzem a VL em uma marcha.

#### 8.9.4 Uso deliberado dos freios

- **R-870** O piloto pode usar os freios para **reduzir em 1 casa** o trecho a percorrer no turno. [MANUAL]
- **R-871** O uso é anunciado junto com a marcha (ex.: "5ª marcha e freios"). A troca de marcha segue a regra normal (±1); os freios são um ajuste adicional de −1 casa. [MANUAL]
- **R-872** Exemplo: em 6ª, reduz para 5ª e usa freios ⇒ anda **4** casas; no turno seguinte o carro está em 5ª, podendo manter, reduzir para 4ª ou subir para 6ª. [MANUAL]
- **R-873** Custo: a cada freada, **pneus +1** e **freios +1**. [MANUAL + quadro de eventos]
- **R-874** Só é permitido com o pino dos freios na área de **uso deliberado (posições 0–2)**. Em 3 ou >3, os freios **não podem** mais ser usados. [MANUAL]
- **R-875** Uso de freios no máximo 1 vez por turno (redução de 1 casa). [INFERIDO]
- **R-876** Freios em PM ou com 0 casas não fazem sentido; a implementação deve exigir movimento ≥ 1 casa antes da redução. [INFERIDO]

#### 8.9.5 Abandono

- **R-880** Se o pino de **Suspensão** chegar a **10** ou o de **Pneus** chegar a **7**, o carro **abandona** a prova e é retirado do tabuleiro. [PAINEL; INFERIDO quanto à remoção]
- **R-881** Causar segunda batida na largada também resulta em abandono (R-853).

### 8.10 Ida aos boxes (pit-stop)

O piloto decide quando ir aos boxes. Três fases:

**(a) Entrada nos boxes**

- **R-890** A área dos boxes fica ao lado da linha de chegada (hexágonos mais escuros). [MANUAL]
- **R-891** Ao entrar na área, o piloto vai reduzindo a velocidade até **PM**. Reparos só ocorrem com o carro **parado (PM)**. [MANUAL]
- **R-892** É **proibido aumentar a marcha** dentro dos boxes antes de ter parado totalmente. [MANUAL]
- **R-893** Passar de 1ª para PM gasta uma jogada: move-se o pino para PM sem mover o carro. [MANUAL]
- **R-894** Se o carro não conseguir chegar a PM **dentro** da área dos boxes (ex.: entrou rápido demais), não pode fazer o pit-stop; deve continuar e tentar na próxima volta. [MANUAL]

**(b) Pit-stop (reparos)**

- **R-895** Na vez **seguinte** àquela em que ficou em PM, o piloto começa os reparos (suspensão, pneus, spoiler, freios). [MANUAL]
- **R-896** Reparar = levar o pino da trilha até **0**. [MANUAL]
- **R-897** **Um pino por jogada**: cada movimento de pino consome uma jogada inteira. [MANUAL]
- **R-898** Pino em área de **reparo rápido** → vai direto para 0 em 1 jogada. [MANUAL]
- **R-899** Pino em área de **reparo lento** → obrigatoriamente 2 jogadas: 1ª jogada leva o pino para a área de reparo rápido; 2ª jogada leva a 0. [MANUAL, Fig. 10]
  - [AMBÍGUO → A-09] Para qual posição exata da área rápida o pino vai na 1ª jogada? Fig. 10 mostra suspensão saindo de 7 para 4 (última posição da área rápida). Padrão sugerido: a maior posição da área de reparo rápido daquela trilha.
- **R-900** Suspensão na área **não reparável** (8–9): não pode ser consertada; a VL fica reduzida em pelo menos 2 marchas até o fim da prova, mesmo com outros reparos. [MANUAL]
- **R-901** Ao reparar os pneus, **na mesma jogada** em que zerar o pino de pneus, o piloto pode trocar o **tipo** (slick ↔ biscoito). [MANUAL]
- **R-902** Trocar o tipo de pneu sem zerar o pino de pneus não é permitido (o tipo só muda junto com o reparo de pneus). [INFERIDO]

**(c) Sinal do mecânico (saída)**

- **R-905** Após os reparos, o piloto ajusta o pino limitador às novas condições. [MANUAL]
- **R-906** Lança **2 dados**: [MANUAL]
  - **Dobradinha** (números iguais): sem sinal; permanece em PM e repete na próxima vez.
  - **Números diferentes**: sinal OK; engata **1ª** e começa a sair dos boxes (nesta mesma jogada).
- Probabilidade de liberação: 30/36 ≈ 83,3%.
- [AMBÍGUO → A-10] O piloto decide quando parar de reparar e lançar os dados; padrão: na sua vez, ele escolhe entre "reparar um pino" ou "pedir sinal do mecânico".

### 8.11 Bandeirada final (F-1)

- **R-910** Igual ao F-3 (§7.5). [MANUAL]

---

## 9. Quadro de eventos (tabela de penalidades)

Válido apenas no **F-1**. Indica para cada evento: a faixa de velocidade, onde a marcha deve ser posicionada, quantas posições avançar em cada trilha do painel e o efeito direto na VL. [MANUAL, Fig. 2/Fig. 9]

| Evento / infração | Velocidade | Marcha vai para | Suspensão | Pneus | Spoiler | Freios | VL |
|---|---|---|---|---|---|---|---|
| Pneus inadequados | Baixa/Alta | (mantém) | – | – | – | – | **VL-1** |
| Completar volta na pista | Baixa/Alta | (mantém) | – | +1 | – | – | – |
| Óleo na pista / derrapagem | Baixa/Alta | (ver nota) | – | – | – | – | – |
| Uso deliberado dos freios | Baixa/Alta | (mantém) | – | +1 | – | +1 | – |
| Atolar na brita | Baixa | PM | +1 | +1 | +1 | – | – |
| Atolar na brita | Alta | PM | +2 | +1 | +1 | – | – |
| Bater em carro adversário | Baixa | PM | +1 | +1 | +1 | +1 | – |
| Bater em carro adversário | Alta | PM | +2 | +1 | +1 | +1 | – |
| Sofrer batida | Baixa* | 1ª | +1 | – | +1 | – | – |
| Sofrer batida | Alta* | 1ª | +1 | – | +2 | – | – |

\* Para "Sofrer batida", a faixa de velocidade é a **do carro que bateu** (R-674).

Notas:
- "Baixa/Alta → Baixa/Alta" na coluna de marcha significa que o evento não altera a marcha por si.
- **Derrapagem**: o quadro não prevê penalidade no painel nem altera a marcha, mas o texto do F-3 (que vale no F-1) manda pôr a marcha em PM e virar o carro. Padrão: aplicar o procedimento do F-3 (R-650–R-653) sem penalidade no painel. [AMBÍGUO → A-11]
- Pinos não ultrapassam a última posição da trilha (">3" no spoiler/freios). Suspensão ≥10 ou pneus ≥7 ⇒ abandono.
- Após qualquer penalidade, recalcular a VL e reposicionar o limitador (§5.3).

---

## 10. Treinos classificatórios

Modo opcional (F-1) para definir o grid pelo desempenho. [MANUAL]

- **R-1001** Os treinos são **individuais**. Enquanto um piloto treina, outro atua como **anotador**, registrando os movimentos. (Na versão digital, o sistema registra automaticamente.)
- **R-1002** O piloto coloca o carro em **qualquer casa** entre a **linha tracejada amarela** (perto do ponto meteorológico 2) e a **linha de chegada**. A escolha é definitiva.
- **R-1003** O piloto movimenta o carro aumentando gradativamente a velocidade rumo à linha de chegada. **Não precisa mover o pino de marchas**: basta anunciar a marcha e avançar o número de casas correspondente.
- **R-1004** A contagem de movimentos começa no movimento em que o carro **cruza a linha de chegada** e termina quando a cruza novamente, após uma volta completa. Objetivo: completar a volta no **menor número de movimentos**.
  - Exemplo: cruzou a linha em 6ª, reduziu para 5ª, reduziu para 4ª, aumentou para 5ª ⇒ anotado "6ª, 5ª, 4ª, 5ª" = 4 movimentos.
  - A Fig. 11 do manual mostra uma volta completa em **26 movimentos**.
- **R-1005** **Atolar na brita** ou **derrapar no óleo**: engatar PM (conta **1** movimento); reposicionar o carro (desvirar, ou posicionar para voltar à pista) (conta **1** movimento); depois aumentar a velocidade gradativamente (a partir da 1ª).
- **R-1006** Cada uso dos freios conta **1 movimento**. É proibido usar os freios **mais de 3 vezes** no treino.
  - [AMBÍGUO → A-12] Se "conta um movimento" é adicional ao movimento de deslocamento daquele turno. Padrão sugerido: sim, +1 extra.
- **R-1007** Não há dano mecânico nem clima nos treinos. [INFERIDO]
- **R-1008** Grid: menor número de movimentos = pole-position; os demais em ordem crescente de movimentos.
- **R-1009** Desempate (na ordem), favorecendo o piloto que:
  1. menos vezes atolou na brita;
  2. menos vezes derrapou;
  3. menos vezes usou os freios;
  4. mais vezes usou a 6ª marcha;
  5. mais vezes usou a 5ª marcha;
  6. persistindo o empate: sorteio com dados.
- **R-1010** Os participantes decidem antes se haverá **1 ou 2 sessões** de treino; com 2, vale o melhor resultado de cada piloto.

> Para a implementação, cada treino deve gerar um log de movimentos: `[{marcha, freio: bool, evento: null|'brita'|'oleo'}]`, do qual se derivam contagem e critérios de desempate.

---

## 11. Modelo de estado sugerido

```ts
type Marcha = 0 | 1 | 2 | 3 | 4 | 5 | 6;           // 0 = PM
type Clima = 'SOL' | 'CHUVA';
type TipoPneu = 'SLICK' | 'BISCOITO';
type Modo = 'F3' | 'F1';

interface Hex {
  id: string;                 // coordenada axial "q,r"
  tipo: 'PISTA' | 'BRITA' | 'BOXES';
  oleo: boolean;
  gridPos?: 1|2|3|4|5|6;
  linhaChegada?: boolean;
  pontoMeteo?: 1|2|3|4|5|6;
  linhaTreino?: boolean;      // linha tracejada amarela
}

interface Painel {
  marcha: Marcha;
  suspensao: number;          // 0..10  (10 = abandono)
  pneus: number;              // 0..7   (7 = abandono)
  spoiler: number;            // 0..4   (4 = ">3")
  freios: number;             // 0..4   (4 = ">3")
  tipoPneu?: TipoPneu;
  limitador: Marcha | null;   // marcha bloqueada (VL+1) ou null
}

type StatusCarro =
  | 'NORMAL'
  | 'DERRAPOU_VIRADO'         // aguardando turno de endireitar
  | 'NA_BRITA'                // aguardando turno para voltar à pista
  | 'BOXES_PARADO'            // em PM dentro dos boxes, pode reparar
  | 'BOXES_AGUARDANDO_SINAL'
  | 'ABANDONOU'
  | 'TERMINOU';

interface Carro {
  id: string;
  piloto: string;
  pos: string;                // Hex id
  direcao: 0|1|2|3|4|5;       // orientação hexagonal
  painel: Painel;
  status: StatusCarro;
  primeiraJogada: boolean;    // para a largada
  voltas: number;
  carroReservaUsado: boolean; // F-1
  reparoLentoEmAndamento?: 'suspensao'|'pneus'|'spoiler'|'freios';
}

interface EstadoJogo {
  modo: Modo;
  totalVoltas: 7;
  carros: Carro[];
  ordemTurno: string[];       // ids na ordem do grid
  turnoAtual: number;
  supervisor: string;
  contadorVoltasLider: number;           // 0..7
  // F-1
  cartasEmJogo?: Clima[];                // 10 cartas
  cartasForaDoJogo?: Clima[];            // 2 cartas ocultas
  climaAtual?: Clima;
  pontoMeteoAtivo?: 1|2|3|4|5|6;
  novasLargadas?: number;                // 0..2
  vencedor?: string;
  classificacao: string[];
}
```

Funções puras recomendadas:

```ts
reducoesVL(p: Painel, clima?: Clima): number
  // suspensao 5..7 → 1; 8..9 → 2
  // pneus == 6 → 1
  // spoiler >= 3 → 1
  // freios == 4 (">3") → 1
  // tipoPneu inadequado ao clima → 1
velocidadeLimite(p, clima) = max(1, 6 - reducoesVL(p, clima))
podeUsarFreios(p) = p.freios <= 2
faixaVelocidade(m: Marcha) = m >= 5 ? 'ALTA' : 'BAIXA'
abandonou(p) = p.suspensao >= 10 || p.pneus >= 7
areaReparo(trilha, pos): 'RAPIDO' | 'LENTO' | 'NAO_REPARAVEL'
```

---

## 12. Algoritmos de turno (pseudocódigo)

### 12.1 Turno de um carro (F-3 e F-1)

```
função jogarTurno(carro):
  se carro.status ∈ {ABANDONOU, TERMINOU}: pular

  # Largada
  se carro.primeiraJogada:
    carro.primeiraJogada = falso
    soma = d6() + d6()
    se soma > 5: carro.marcha = 1; mover(carro, 1, direçãoEscolhida)
    senão:       carro.marcha = 0      # atrasou
    retornar

  # Estados de recuperação
  se carro.status == DERRAPOU_VIRADO:
    escolher nova direção; carro.status = NORMAL; carro.marcha = 0
    retornar                            # turno consumido
  se carro.status == NA_BRITA:
    carro.marcha = 1
    mover 1 casa para uma casa de pista vizinha da casa de saída
    carro.status = NORMAL; retornar

  # Boxes (F-1)
  se carro.status == BOXES_PARADO: ação = escolher(reparar um pino | pedir sinal)
     ... (ver 12.3); retornar

  # Turno normal
  novaMarcha ∈ {marcha-1, marcha, marcha+1} ∩ [0, VL]
  # (se a marcha atual já excede a VL, ver A-07)
  usarFreios = escolha do jogador, se F-1 e podeUsarFreios e novaMarcha ≥ 1
  casas = novaMarcha - (usarFreios ? 1 : 0)
  se usarFreios: aplicarEvento(carro, USO_FREIOS)
  direção = escolha do jogador
  resolverMovimento(carro, casas, direção)
```

### 12.2 Resolução de movimento

```
função resolverMovimento(carro, casas, dir):
  marchaNoMomento = carro.marcha
  para i em 1..casas:
    prox = vizinho(carro.pos, dir)
    se ocupada(prox):
      alvo = carroEm(prox)
      # carro permanece na casa atual (a anterior ao alvo)
      carro.marcha = 0
      alvo.marcha = 1
      se F-1:
        aplicarEvento(carro, BATER, faixaVelocidade(marchaNoMomento))
        aplicarEvento(alvo, SOFRER_BATIDA, faixaVelocidade(marchaNoMomento))
      checarNovaLargada(...)          # F-1, R-851
      retornar
    se não éPista(prox):
      carro.pos = casa de brita adjacente à casa de saída
      carro.marcha = 0; carro.status = NA_BRITA
      se F-1: aplicarEvento(carro, ATOLAR, faixaVelocidade(marchaNoMomento))
      retornar
    carro.pos = prox
    se cruzouLinhaDeChegada: registrarVolta(carro)   # F-1: pneus +1
  se éOleo(carro.pos):
    carro.marcha = 0; carro.status = DERRAPOU_VIRADO
  checarGatilhoMeteorologico()        # F-1, se carro é o líder
```

### 12.3 Pit-stop (F-1)

```
entrada: carro dentro da área de boxes; deve reduzir ±1/turno; proibido subir
quando marcha == 0 dentro dos boxes → status = BOXES_PARADO (reparos a partir da próxima vez)

em cada vez com status BOXES_PARADO, uma ação:
  - reparar(trilha):
      área RÁPIDO → pino = 0   (se trilha == pneus: pode trocar tipoPneu)
      área LENTO  → pino = maior posição da área rápida (1ª jogada)
      NÃO_REPARÁVEL → proibido
  - pedirSinal():
      ajustar limitador
      a, b = d6(), d6()
      se a != b: marcha = 1; status = NORMAL; mover 1 casa para sair
      senão: permanece em PM
```

### 12.4 Rotina meteorológica (F-1)

```
função rotinaMeteorologica():
  embaralhar(cartasEmJogo)
  climaAtual = cartasEmJogo[0]
  para cada carro: recalcular VL e limitador (pneu adequado?)
  pontoMeteoAtivo = d6()
```

Disparo: quando o carro líder atinge ou passa pelo hexágono do `pontoMeteoAtivo`.

---

## 13. Ambiguidades e decisões de design

Itens não definidos (ou conflitantes) no manual. Cada um tem um **padrão sugerido**; a implementação deve, idealmente, expô-los como opções de regra da casa.

| ID | Questão | Padrão sugerido |
|---|---|---|
| **A-01** | Composição das 12 cartas do tempo (quantas de sol e de chuva) não está no manual. | 6 sol + 6 chuva; deixar configurável. |
| **A-02** | Restrições de direção do movimento. O manual fala em "trecho reto" e que o carro tem frente (é virado ao derrapar), mas não limita a mudança de direção entre turnos. | Cada turno o carro escolhe qualquer uma das direções hexagonais que **não** aponte para trás em relação ao sentido de corrida da pista; o trajeto inteiro do turno é reto. Opção avançada: permitir giro de no máximo 60° por turno. |
| **A-03** | Ordem de checagem entre colisão, brita e óleo no mesmo trecho. | Casa a casa: primeiro carro bloqueando → colisão; casa fora da pista → brita; óleo só na casa final. |
| **A-04** | A ordem de turnos acompanha a posição na corrida ou é fixa? | Fixa (ordem do grid), conforme a disposição dos jogadores à mesa. |
| **A-05** | Ponto meteorológico sorteado já ultrapassado pelo líder na volta atual. | Dispara quando o líder alcançá-lo na próxima passagem. |
| **A-06** | Na nova largada, os carros voltam ao grid original e os painéis são zerados? | Sim: todos voltam às posições do grid, câmbio em PM, trilhas de dano zeradas; clima/pneus mantidos; largada (R-710) repetida. |
| **A-07** | Se uma penalidade reduzir a VL abaixo da marcha atual. | Na próxima vez, a marcha é rebaixada direto para a VL (exceção a R-611). Na prática, a maioria dos acidentes já põe a marcha em PM/1ª. |
| **A-08** | Pneus +1 a cada passagem pela linha e abandono em 7: com 7 voltas, um carro sem pit chegaria a 7. | A primeira passagem pela linha logo após a largada (saindo do grid) **não** conta como volta completada; só contam voltas completas (máx. 6 incrementos antes da bandeirada; a 7ª passagem é a bandeirada e não aplica desgaste). |
| **A-09** | Posição de destino do pino na 1ª jogada de reparo lento. | A maior posição da área de reparo rápido (suspensão→4, pneus→5, spoiler→3, freios→3). |
| **A-10** | Pode-se pedir o sinal do mecânico sem fazer reparos, ou com reparos pendentes? | Sim; o piloto escolhe quando sair. |
| **A-11** | Derrapagem no F-1: o quadro diz "marcha Baixa/Alta" (não muda), mas o procedimento F-3 manda PM. | Seguir o F-3: PM, carro virado, 1 turno para endireitar, depois 1ª. Sem penalidade no painel. |
| **A-12** | Nos treinos, freio/PM/reposicionamento contam movimento extra ou substituem o movimento do turno? | PM e reposicionamento são movimentos próprios (sem deslocamento); freio conta +1 extra no turno em que é usado. |
| **A-13** | Faixa de velocidade quando se usa freios (ex.: 5ª com freios anda 4 casas). | A faixa é dada pela marcha engatada (5ª = alta), não pelo número de casas. |
| **A-14** | Em que casa da brita o carro fica e qual casa conta como "por onde saiu". | Casa de saída = última casa de pista percorrida; o carro é exibido na brita adjacente; ao voltar, vai a uma casa de pista vizinha da casa de saída (inclusive a própria casa de saída, se livre). |
| **A-15** | O "líder" para fins de contador de voltas/clima. | Carro com mais voltas completas; empate → o mais adiantado no traçado (distância percorrida na volta). |
| **A-16** | Retornar da brita/óleo para uma casa ocupada. | Não permitido; escolher outra casa vizinha livre; se nenhuma, permanece parado em PM nesse turno. |
| **A-17** | Uso de freios no F-3. | Não existe no F-3 (painel só com câmbio). |
| **A-18** | Carro que abandona: fica no tabuleiro como obstáculo? | É removido do tabuleiro. |

---

## 14. Casos de teste de referência

Cenários derivados diretamente do manual, úteis como testes automatizados.

1. **Largada, luz verde** — 1ª jogada, dados 3+4=7 → marcha 1ª, carro anda 1 casa.
2. **Largada, atraso** — 1ª jogada, dados 2+3=5 → marcha PM, carro parado; próxima vez pode engatar 1ª.
3. **Derrapagem** — carro em 3ª termina em casa de óleo → virado, PM. Turno seguinte: só endireita (não move). Turno seguinte: 1ª, move 1.
4. **Passar sobre óleo** — carro em 4ª atravessa óleo na 2ª casa e termina na 4ª (sem óleo) → nada acontece.
5. **Brita** — carro em 5ª sai da pista na 3ª casa → para na brita junto à casa de saída, PM. F-1: suspensão +2, pneus +1, spoiler +1. Próxima vez: 1ª, volta a casa vizinha da de saída.
6. **Colisão** — carro A em 4ª, carro B a 3 casas em linha reta → A para a 2 casas (adjacente a B), A em PM; B passa para 1ª. F-1 (A em baixa): A susp+1, pneus+1, spoiler+1, freios+1; B susp+1, spoiler+1.
7. **Sofrer batida de carro rápido** — B em 2ª é atingido por A em 6ª → B: susp+1, spoiler+2 (faixa do carro A), marcha 1ª.
8. **Freios evitando batida** — A em 6ª, B a 5 casas à frente: A anuncia "5ª e freios" → anda 4 casas, sem colisão; pneus+1, freios+1; marcha 5ª.
9. **Freios bloqueados** — freios em 3 → uso deliberado negado.
10. **VL por suspensão** — suspensão vai a 5 → limitador na 6ª, VL=5ª.
11. **VL cumulativa** — suspensão 6 + spoiler 3 → limitador na 5ª, VL=4ª.
12. **Pneus inadequados** — slick e clima vira CHUVA → VL-1; se também suspensão 6 → VL=4ª.
13. **Reparo rápido** — nos boxes, suspensão 3 → 0 em 1 jogada.
14. **Reparo lento** — suspensão 7 → 4 (jogada 1) → 0 (jogada 2).
15. **Não reparável** — suspensão 8 → reparo negado; VL permanente −2 por suspensão.
16. **Troca de pneus** — pneus 4, slick → na jogada que zera os pneus, troca para biscoito.
17. **Sinal do mecânico** — dados 5+5 → fica em PM; próxima vez 2+6 → 1ª, sai.
18. **Pit-stop impossível** — carro entra nos boxes em 5ª e não chega a PM antes de sair da área → sem reparos, segue.
19. **Abandono** — suspensão 9 + batida em alta (+2) → 10 (limitado) → abandono.
20. **Nova largada** — no início, batida com todos ≤4ª e ninguém no ponto meteo 5 → nova largada; causador marca `carroReservaUsado`. Se o mesmo causar outra → abandona.
21. **Terceira colisão de largada** — após 2 novas largadas, colisão → tratada como colisão comum.
22. **Bandeirada** — líder cruza a linha completando a 7ª volta → vencedor; os demais seguem até cruzarem.
23. **Treino** — sequência 6ª, 5ª, 4ª, 5ª = 4 movimentos; brita = +2 movimentos (PM + reposicionar); 4º uso de freios → proibido.
24. **Desempate de treino** — mesmos movimentos; piloto X atolou 0×, Y atolou 1× → X à frente.
