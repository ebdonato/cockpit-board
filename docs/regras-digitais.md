# Regras do Cockpit Digital (modo Fórmula 1)

Este documento descreve como o **Diretor de Prova** do Cockpit Digital conduz a corrida e onde ele diverge do manual físico da Grow ([`cockpit_regras.md`](cockpit_regras.md)). Quando os dois discordam, **vale este documento**: é o comportamento que o jogo realmente executa. As referências `R-xxx` e `A-xx` apontam para regras e ambiguidades numeradas no manual.

## Escopo

- O jogo digital implementa **apenas o modo Fórmula 1**. O modo Fórmula 3000 (manual §7) e os treinos classificatórios (manual §10) não existem no jogo digital; o grid é sempre sorteado.
- De 1 a 6 **Pilotos**, cada um controlando exatamente um carro pelo seu **Painel de Controle**. A regra de equipes de 2 carros por jogador (R-603) não existe.
- Cada **Piloto** escolhe uma **Equipe** exclusiva entre as 11 oficiais.

## Configurações da Sala

O **Anfitrião** ajusta, antes da largada, as cinco configurações oficiais. Elas resolvem ambiguidades que o manual deixa em aberto.

| Configuração | Valores | Padrão | Ambiguidade do manual |
|---|---|---|---|
| Total de voltas | 1 a 15 | 7 | — |
| Baralho climático | Sol + Chuva = 12 cartas | 6 Sol / 6 Chuva | A-01 |
| Ângulo máximo de curva por turno | 60° ou 120° (180° sempre proibido) | 60° | A-02 |
| Ordem dos turnos | fixa (ordem do grid) ou dinâmica (pela classificação, recalculada no início de cada rodada) | fixa | A-04 |
| Fim da corrida | todos terminam, ou encerra quando o primeiro recebe a bandeirada | todos terminam | — |

## Largada, pneus e Nova Largada

- O grid (1..N) é sorteado de forma uniforme.
- Do baralho de 12 cartas, 2 são descartadas em segredo e a proporção Sol/Chuva das 10 cartas em jogo é revelada a todos (A-01).
- Na ordem do grid, cada **Piloto** escolhe pneu **Slick** ou **Biscoito** (chuva) publicamente. Em seguida ocorre a 1ª **Rotina Meteorológica**.
- Cada carro rola **2d6** para largar: soma maior que 5 avança 1 **Casa** em 1ª marcha; soma até 5 permanece em Ponto Morto (PM).
- **Nova Largada** (R-851 a R-854, A-06): uma colisão com todos os carros em até 4ª marcha e antes do **Ponto Meteorológico** de corte da **Pista** (o 5 em Interlagos; cada **Pista** declara o seu) reinicia a prova. Todos voltam ao grid original em PM com as trilhas de desgaste zeradas; clima e pneus são mantidos. O causador consome seu **Carro Reserva**; se já não o tiver, sofre **Abandono**. No máximo 2 **Novas Largadas**; a partir daí a colisão é tratada como comum.

## Turno de pilotagem

- A marcha sobe ou desce no máximo uma posição por turno, sem passar da **Velocidade Limite (VL)**. Se a **VL** cair abaixo da marcha atual entre turnos, a marcha é reduzida direto para a **VL** (A-07).
- O carro anda em linha reta exatamente o número de **Casas** da marcha (ou 1 a menos com uso deliberado dos freios).
- A direção é relativa à frente do carro: 0° ou ±60° por padrão, ou ±120° se a **Sala** permitir. Ré (180°) é sempre proibida. Isso substitui a sugestão de A-02 (proibir apenas direções contra o sentido da **Pista**).
- A resolução é **Casa a Casa** (A-03): uma **Casa** ocupada causa colisão e o carro para na **Casa** anterior; sair da **Pista** ou tentar cruzar um **Muro** leva à **Brita**; terminar o movimento sobre uma **Mancha de Óleo** causa **Derrapagem**.
- A faixa de velocidade (baixa 1ª–4ª, alta 5ª–6ª) é dada pela marcha engatada, não pelo número de **Casas** percorridas (A-13).
- **Derrapagem** (A-11): o carro vai a PM sem dano mecânico, gasta 1 turno para endireitar e retoma em 1ª no turno seguinte.
- **Brita** (A-14): ao sair pela borda da **Pista**, o carro ocupa a posição hexagonal virtual adjacente na **Brita** (`gravelHex`) e, no turno seguinte, retorna em 1ª marcha para a última **Casa** percorrida (`exitHex`) ou para uma **Casa** vizinha livre contígua tanto a `gravelHex` quanto a `exitHex` (sem cruzar **Muro** e já alinhado no sentido da **Pista**). Em batida contra **Muro** interno entre duas **Casas**, o carro permanece encostado no **Muro** em `exitHex` e retorna para `exitHex` ou qualquer **Casa** vizinha livre sem cruzar **Muro**. Múltiplos carros podem coexistir na mesma posição de **Brita** sem colisão.
- Se todas as **Casas** de retorno (da **Brita**, do óleo ou dos **Boxes**) estiverem ocupadas, o carro permanece parado em PM naquele turno (A-16).
- Carros em **Abandono** ou que já receberam a bandeirada saem da **Pista** e não bloqueiam ninguém (A-18).

## Trilhas de desgaste e Velocidade Limite

`VL = max(1, 6 − soma das reduções)`.

| Trilha | Área rápida | Área lenta | Limite |
|---|---|---|---|
| Suspensão (0–10) | 0 a 4 | 5 a 7 (VL −1) | 8 a 9: VL −2, não reparável · 10: **Abandono** |
| Pneus (0–7) | 0 a 5 | 6 (VL −1) | 7: **Abandono** · pneu inadequado ao clima: VL −1 |
| Spoiler (0 a >3) | 0 a 2 · 3 (VL −1) | >3 (VL −1) | satura em >3, sem **Abandono** |
| Freios (0 a >3) | 0 a 2 (uso liberado) · 3 (uso bloqueado) | >3 (uso bloqueado, VL −1) | satura em >3, sem **Abandono** |

## Quadro de eventos

| Evento | Marcha | Desgaste e consequência |
|---|---|---|
| Completar volta intermediária (1..N−1) | mantém | +1 Pneus (também cruzando pelos **Boxes**; não se aplica à largada nem à bandeirada final, A-08) |
| Uso deliberado dos freios (−1 **Casa**) | mantém | +1 Pneus, +1 Freios (exige Freios ≤ 2 e deslocamento ≥ 1 antes da redução) |
| **Brita** ou tentar cruzar **Muro**, velocidade baixa | PM | +1 Suspensão, +1 Pneus, +1 Spoiler; retorno no turno seguinte em 1ª |
| **Brita** ou tentar cruzar **Muro**, velocidade alta | PM | +2 Suspensão, +1 Pneus, +1 Spoiler; retorno no turno seguinte em 1ª |
| Bater em adversário, velocidade baixa | PM na **Casa** anterior | +1 Suspensão, +1 Pneus, +1 Spoiler, +1 Freios |
| Bater em adversário, velocidade alta | PM na **Casa** anterior | +2 Suspensão, +1 Pneus, +1 Spoiler, +1 Freios |
| Sofrer batida (pela faixa do causador) | 1ª | baixa: +1 Suspensão, +1 Spoiler · alta: +1 Suspensão, +2 Spoiler |
| **Derrapagem** | PM | sem dano; 1 turno para endireitar, retoma em 1ª |

## Boxes e Pit-Stop

- Ao entrar nos **Boxes**, o carro reduz gradualmente até PM; é proibido subir marcha antes de parar (freios são permitidos).
- Em PM, uma ação por turno (A-09, A-10):
  - reparar uma trilha: área rápida zera em 1 turno; área lenta vai ao topo da área rápida no 1º turno e zera no 2º; Suspensão 8–9 não é reparável;
  - trocar apenas o tipo de pneu, mesmo com desgaste 0;
  - pedir o sinal do mecânico (2d6), a qualquer momento, com ou sem reparos: números iguais mantêm o carro em PM; números diferentes liberam imediatamente em 1ª marcha.

## Clima, voltas e classificação

- Quando o líder atinge ou ultrapassa o **Ponto Meteorológico** ativo, o **Diretor de Prova** executa uma nova **Rotina Meteorológica**, recalcula a **VL** de todos e sorteia o próximo ponto. Se o ponto sorteado já foi ultrapassado pelo líder na volta atual, ele dispara na próxima passagem (A-05).
- O líder é quem tem mais voltas completas; no empate, o mais adiantado na volta (A-15).
- A contagem de voltas usa setores anti-ré: oscilar sobre a **Linha de Chegada** não conta volta falsa.
- Classificação final: mais voltas completas → maior avanço na volta atual → posição original no grid. Carros em **Abandono** ficam nas últimas posições, em ordem inversa de **Abandono**.

## Recursos exclusivos do jogo digital

- O **Diretor de Prova** substitui o Supervisor humano: conta voltas, embaralha e sorteia o clima, calcula a **VL**, resolve colisões e aplica penalidades.
- O **Painel de Controle** mostra, antes de confirmar, o desfecho pré-calculado de cada jogada possível (trajeto, destino, desgaste, **Abandono**, **Nova Largada**) e projeta a intenção ao vivo no **Tabuleiro**. A confirmação é deslizante, contra toques acidentais.
- O **Anfitrião** pode pausar, **Desfazer** passo a passo (exceto rolagens 2d6 da largada já reveladas), transferir o carro de um **Piloto** para outro aparelho por QR de uso único, declarar o **Abandono** manual de um carro, encerrar a prova antes do fim e salvar ou carregar um **Arquivo de Partida**.
- Ao carregar uma partida em andamento, cada **Piloto** reivindica seu carro na **Retomada de Assentos** antes de a corrida continuar.
- **Pistas** criadas pela comunidade, **Pacotes de Interface** e **Clientes Externos** são suportados (veja [`criar-pistas-e-interfaces.md`](criar-pistas-e-interfaces.md)).
