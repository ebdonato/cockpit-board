# Cockpit Digital

Adaptação digital local do jogo de tabuleiro *Cockpit* (Grow, modo Fórmula 1), jogada presencialmente com tela compartilhada e celulares na rede local.

## Language

### Componentes e Interfaces

**Pista**:
O circuito de **Casas** hexagonais (com **Brita**, **Muros**, **Manchas de Óleo**, **Boxes**, grid de largada, **Linha de Chegada** e **Pontos Meteorológicos**), definido em um arquivo independente e carregável antes da corrida.
_Avoid_: Mapa, circuito (como termo técnico), fase

**Tabuleiro**:
A tela compartilhada (TV, monitor ou projetor) que exibe a **Pista**, a posição dos carros, o clima e o andamento geral da corrida.
_Avoid_: Tela principal, tela da TV, visão geral

**Painel de Controle**:
A interface individual no navegador do celular de cada **Piloto**, exibindo o estado mecânico do carro (câmbio, desgaste e **Velocidade Limite**) e os comandos do turno.
_Avoid_: Controle, joystick, cockpit

**Diretor de Prova**:
O motor de regras automático do sistema que conduz os turnos, valida movimentos, aplica eventos do modo F-1 e substitui o papel humano de "Supervisor" do manual físico.
_Avoid_: Supervisor, juiz, backend

**Pacote de Interface**:
Interface alternativa criada pela comunidade e instalada localmente na **Sala**, que substitui o **Tabuleiro** e/ou o **Painel de Controle** oficiais sem alterar as regras conduzidas pelo **Diretor de Prova**.
_Avoid_: Tema, skin, mod, plugin

**Cliente Externo**:
Programa independente na rede local (overlay de transmissão, hardware caseiro, app próprio) que acompanha ou participa da corrida conversando diretamente com a **Sala**, sem ser servido por ela.
_Avoid_: Integração, bot, app de terceiros

### Pista e Traçado

**Casa**:
Um hexágono individual da **Pista**, podendo ser de asfalto ou da área dos **Boxes**.
_Avoid_: Célula, tile, quadrado, espaço

**Brita**:
Área fora dos limites da **Pista** (incluindo o lado além dos **Muros**); ultrapassá-la causa atolamento e retorno obrigatório em 1ª marcha.
_Avoid_: Fora de pista, grama, área de escape

**Muro**:
Barreira entre duas **Casas** adjacentes que bloqueia a passagem nos dois sentidos; tentar atravessá-lo envia o carro à **Brita**.
_Avoid_: Parede, divisória, obstáculo

**Linha de Chegada**:
Fronteira direcionada entre **Casas** adjacentes que corta integralmente a **Pista** (incluindo a travessia virtual nos **Boxes**), demarcando o início da corrida e a contagem de voltas.
_Avoid_: Reta de largada, faixa de chegada, meta

**Mancha de Óleo**:
**Casa** de asfalto marcada com óleo onde terminar o movimento causa **Derrapagem**.
_Avoid_: Óleo, poça, obstáculo

**Boxes**:
Área contígua de **Casas** separada da reta principal por **Muro** onde o **Piloto** reduz até Ponto Morto para realizar um **Pit-Stop**.
_Avoid_: Pit lane, garagem, oficina

**Ponto Meteorológico**:
Grupo de **Casas** numerado (1 a 6) ao longo da **Pista** que dispara uma nova **Rotina Meteorológica** quando atingido ou ultrapassado pelo líder.
_Avoid_: Checkpoint de clima, zona climática, marcador do tempo

### Sala e Operação

**Sala**:
Sessão local única aberta na rede doméstica pelo programa, responsável por reunir os **Pilotos** no lobby, conduzir a corrida (ou retomar uma partida salva) e encerrar a classificação final.
_Avoid_: Room, servidor, partida (quando se refere ao ambiente de conexão)

**Anfitrião**:
Operador humano no computador local que gerencia a **Sala** (configurações, escolha de **Pista**, salvamento, pausa, desfazer, transferência de aparelho e encerramento), sem confundir-se com o **Diretor de Prova**.
_Avoid_: Host, admin, moderador, supervisor

**Arquivo de Partida**:
Registro portátil e autocontido de uma corrida — reunindo sua **Pista**, configurações, estado atual e histórico resumido — que permite pausar, transportar para outro computador ou arquivar o resultado final de uma prova.
_Avoid_: Save, backup, snapshot, arquivo salvo

**Retomada de Assentos**:
Etapa intermediária da **Sala** ao carregar um **Arquivo de Partida** em andamento (ou recuperar uma prova interrompida), na qual cada **Piloto** reivindica seu carro ativo antes de o **Anfitrião** liberar a continuação da corrida.
_Avoid_: Rebind, reconexão de save, tela de seleção de carro

### Corrida e Regras

**Piloto**:
Participante humano que controla um único carro durante a prova por meio do seu **Painel de Controle**.
_Avoid_: Jogador, usuário, competidor

**Equipe**:
Identidade exclusiva do carro de um **Piloto** na **Sala**, formada por um nome e uma cor, escolhida entre as 11 oficiais (na ordem: Ferraro/Vermelho, Willano/Azul, Renoude/Amarelo, Mequiloren/Laranja, Lutus/Preto, Raza/Branco, Purple Cow/Roxo, Maria Chave/Rosa, Alpino/Marrom, Jaguatirica/Verde, Merelles/Cinza); dois **Pilotos** nunca dividem a mesma **Equipe**.
_Avoid_: Cor do carro, escuderia, time, carro (quando se refere à identidade)

**Velocidade Limite (VL)**:
A maior marcha que um carro pode engatar, reduzida cumulativamente por desgastes mecânicos ou pneus inadequados ao clima vigente.
_Avoid_: Limite de marcha, marcha máxima, cap de velocidade

**Rotina Meteorológica**:
Checagem climática executada antes da largada e a cada disparo de **Ponto Meteorológico**, definindo o clima vigente (`Sol` ou `Chuva`), atualizando a **Velocidade Limite** e sorteando o próximo ponto.
_Avoid_: Evento de clima, virada de tempo

**Derrapagem**:
Acidente causado ao terminar o movimento sobre uma **Mancha de Óleo**, levando o câmbio a Ponto Morto e exigindo um turno para endireitar o carro antes de retomar em 1ª marcha.
_Avoid_: Rodada, patinada, spin

**Nova Largada**:
Reinício da corrida no grid original após colisão inicial dentro da janela de largada (todos até 4ª marcha e antes do ponto limite da **Pista**), consumindo o **Carro Reserva** do causador.
_Avoid_: Relargada, bandeira vermelha, restart

**Carro Reserva**:
Direito único de cada **Piloto** de permanecer na prova após causar uma **Nova Largada**; causar uma segunda resulta em **Abandono**.
_Avoid_: Vida extra, carro substituto

**Pit-Stop**:
Parada completa (Ponto Morto) nos **Boxes** para reparar trilhas de desgaste, trocar o tipo de pneu e solicitar o sinal do mecânico para sair.
_Avoid_: Parada, manutenção, box

**Abandono**:
Retirada definitiva de um carro da **Pista** por esgotar Suspensão (10), Pneus (7), causar segunda **Nova Largada** sem **Carro Reserva** ou por retirada manual declarada pelo **Anfitrião**.
_Avoid_: DNF, eliminação, quebra

**Prévia de Jogada**:
Visualização ao vivo no **Tabuleiro** do trajeto, destino e resultado da ação selecionada pelo **Piloto** no **Painel de Controle** antes da confirmação do turno.
_Avoid_: Forecast, preview, ghost, projeção
