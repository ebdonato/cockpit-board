import { DocsShell } from './DocsShell';

const WEAR_TRACKS = [
  {
    name: 'Suspensão (0–10)',
    fast: '0 a 4 (reparo rápido)',
    slow: '5 a 7 (VL-1, reparo lento)',
    critical: '8 a 9 (VL-2 total, não reparável) · 10 = Abandono imediato',
  },
  {
    name: 'Pneus (0–7)',
    fast: '0 a 5 (reparo rápido)',
    slow: '6 (VL-1, reparo lento)',
    critical: '7 = Abandono imediato · Pneu inadequado ao clima aplica VL-1',
  },
  {
    name: 'Spoiler (0 a >3)',
    fast: '0 a 2 (rápido) · 3 (VL-1, rápido)',
    slow: '>3 (VL-1, reparo lento)',
    critical: 'Satura em >3 (não causa Abandono)',
  },
  {
    name: 'Freios (0 a >3)',
    fast: '0 a 2 (uso liberado, rápido) · 3 (uso bloqueado, rápido)',
    slow: '>3 (uso bloqueado, VL-1, reparo lento)',
    critical: 'Satura em >3 (não causa Abandono)',
  },
];

const EVENT_TABLE = [
  {
    event: 'Completar volta intermediária (1..N-1)',
    gear: 'Mantém',
    wear: '+1 Pneus (inclusive cruzando pelos Boxes; não aplica na largada nem na bandeirada final)',
  },
  {
    event: 'Uso deliberado dos freios (-1 Casa)',
    gear: 'Mantém faixa da marcha engatada',
    wear: '+1 Pneus, +1 Freios (exige Freios ≤ 2 e deslocamento ≥ 1 antes da redução)',
  },
  {
    event: 'Brita ou tentativa de cruzar Muro — Baixa (1ª–4ª)',
    gear: 'Vai para PM',
    wear: '+1 Suspensão, +1 Pneus, +1 Spoiler · Retorno no turno seguinte em 1ª',
  },
  {
    event: 'Brita ou tentativa de cruzar Muro — Alta (5ª–6ª ou 5ª + freios)',
    gear: 'Vai para PM',
    wear: '+2 Suspensão, +1 Pneus, +1 Spoiler · Retorno no turno seguinte em 1ª',
  },
  {
    event: 'Bater em adversário — Baixa (1ª–4ª)',
    gear: 'Para na Casa anterior em PM',
    wear: '+1 Suspensão, +1 Pneus, +1 Spoiler, +1 Freios',
  },
  {
    event: 'Bater em adversário — Alta (5ª–6ª ou 5ª + freios)',
    gear: 'Para na Casa anterior em PM',
    wear: '+2 Suspensão, +1 Pneus, +1 Spoiler, +1 Freios',
  },
  {
    event: 'Sofrer batida (conforme faixa do carro causador)',
    gear: 'Ajustado para 1ª',
    wear: 'Baixa: +1 Suspensão, +1 Spoiler · Alta: +1 Suspensão, +2 Spoiler',
  },
  {
    event: 'Derrapagem (terminar sobre Mancha de Óleo)',
    gear: 'Vai para PM',
    wear: 'Sem dano mecânico · 1 turno para endireitar e retoma em 1ª no turno seguinte',
  },
];

const GLOSSARY_ITEMS: { term: string; def: string }[] = [
  { term: 'Pista', def: 'Circuito de Casas hexagonais (asfalto, Boxes, Muros, Manchas de Óleo, grid, Linha de Chegada e Pontos Meteorológicos).' },
  { term: 'Tabuleiro', def: 'Tela compartilhada (TV, monitor ou projetor) em / que exibe a Pista, carros, clima e placar ao vivo.' },
  { term: 'Painel de Controle', def: 'Interface individual no celular de cada Piloto em /play com câmbio, desgaste e confirmação deslizante.' },
  { term: 'Diretor de Prova', def: 'Motor de regras automático que conduz turnos, calcula jogadas legais e aplica os eventos do modo F-1.' },
  { term: 'Casa', def: 'Hexágono individual jogável da Pista (asfalto ou Boxes).' },
  { term: 'Brita', def: 'Área fora dos limites da Pista (inclusive além dos Muros); sair da Pista atola o carro e exige retorno em 1ª.' },
  { term: 'Muro', def: 'Barreira entre duas Casas adjacentes que bloqueia passagem nos dois sentidos; tentar cruzá-lo envia o carro à Brita.' },
  { term: 'Linha de Chegada', def: 'Fronteira direcionada que corta integralmente a Pista (inclusive Boxes) demarcando voltas e bandeirada.' },
  { term: 'Mancha de Óleo', def: 'Casa de asfalto com óleo onde terminar o movimento causa Derrapagem.' },
  { term: 'Boxes', def: 'Área contígua separada da reta por Muro para reduzir até PM e realizar Pit-Stop.' },
  { term: 'Ponto Meteorológico', def: 'Grupo numerado (1 a 6) de Casas que dispara a Rotina Meteorológica ao ser atingido ou ultrapassado pelo líder.' },
  { term: 'Sala', def: 'Sessão local única aberta na rede doméstica para reunir de 1 a 6 Pilotos.' },
  { term: 'Anfitrião', def: 'Operador humano local em localhost que configura a Sala, pausa, usa Desfazer, transfere aparelhos e exporta partidas.' },
  { term: 'Arquivo de Partida', def: 'Arquivo portátil autocontido (*.save.json) com Pista embutida, estado canônico e log resumido.' },
  { term: 'Retomada de Assentos', def: 'Etapa ao carregar uma partida em andamento para cada Piloto reivindicar seu carro ativo antes de continuar.' },
  { term: 'Velocidade Limite (VL)', def: 'Maior marcha engatável (VL = max(1, 6 - soma das reduções)), marcada pelo Pino Limitador em VL + 1.' },
  { term: 'Rotina Meteorológica', def: 'Checagem climática (Sol ou Chuva) que atualiza a VL de todos os carros e sorteia o próximo Ponto Meteorológico.' },
  { term: 'Derrapagem', def: 'Acidente ao encerrar o movimento sobre Mancha de Óleo: vai a PM sem danos, usa 1 turno para endireitar e retoma em 1ª.' },
  { term: 'Nova Largada', def: 'Reinício no grid original após colisão inicial (todos ≤ 4ª e antes do ponto limite da Pista), até 2 vezes.' },
  { term: 'Carro Reserva', def: 'Direito único de permanecer após causar Nova Largada; reincidir sem Carro Reserva causa Abandono imediato.' },
  { term: 'Pit-Stop', def: 'Parada em PM nos Boxes para reparar desgaste, trocar o tipo de pneu e pedir o sinal do mecânico (2d6).' },
  { term: 'Abandono', def: 'Retirada definitiva da Pista (Suspensão = 10, Pneus = 7, 2ª Nova Largada ou declaração manual do Anfitrião).' },
];

export function AboutPage() {
  return (
    <DocsShell
      badge="REGRAS E GLOSSÁRIO"
      title="Cockpit Digital — Modo Fórmula 1"
      subtitle="Referência completa das regras oficiais do modo Fórmula 1, Quadro de Eventos e glossário canônico."
      activeRoute="/about"
    >
      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">Resumo das Regras (Modo Fórmula 1)</h2>
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          <article className="rounded-xl border border-slate-700 bg-[#091826]/85 p-4">
            <h3 className="font-bold text-white">1. Largada, Pneus e Nova Largada</h3>
            <ul className="mt-2 list-disc space-y-1.5 pl-4 text-xs text-slate-300">
              <li>
                De 1 a 6 <strong>Pilotos</strong> recebem posições compactas no grid (1..N) por sorteio uniforme.
              </li>
              <li>
                Do baralho climático de 12 cartas (padrão 6 Sol / 6 Chuva), 2 são descartadas em segredo e a proporção exata das 10 cartas em jogo é revelada.
              </li>
              <li>
                Na ordem do grid, cada <strong>Piloto</strong> escolhe <strong>Slick</strong> ou <strong>Biscoito</strong>. Em seguida ocorre a 1ª <strong>Rotina Meteorológica</strong>.
              </li>
              <li>
                Cada carro rola <strong>2d6</strong> para largar: soma <strong>&gt; 5</strong> avança 1 Casa em 1ª marcha; soma <strong>≤ 5</strong> permanece em <strong>PM</strong>.
              </li>
              <li>
                Colisão inicial com todos ≤ 4ª marcha e antes do ponto limite da <strong>Pista</strong> (ponto 5 em Interlagos) dispara <strong>Nova Largada</strong> (máx. 2), consumindo o <strong>Carro Reserva</strong> do causador.
              </li>
            </ul>
          </article>

          <article className="rounded-xl border border-slate-700 bg-[#091826]/85 p-4">
            <h3 className="font-bold text-white">2. Turno de Pilotagem e Direção</h3>
            <ul className="mt-2 list-disc space-y-1.5 pl-4 text-xs text-slate-300">
              <li>
                Em cada turno, escolha marcha adjacente (<strong>±1</strong>) respeitando a <strong>Velocidade Limite (VL)</strong>. Se a <strong>VL</strong> cair abaixo da marcha atual entre turnos, a maior marcha permitida reduz diretamente para a <strong>VL</strong>.
              </li>
              <li>
                O deslocamento ocorre em linha reta (número de <strong>Casas</strong> igual à marcha, ou <strong>-1 Casa</strong> com uso deliberado dos freios), podendo virar <strong>0° / ±60°</strong> (ou <strong>±120°</strong> se habilitado na <strong>Sala</strong>; <strong>180°</strong> é sempre proibido).
              </li>
              <li>
                A resolução é feita <strong>Casa a Casa</strong>: ocupada gera colisão (para na Casa anterior); sair da Pista ou tentar cruzar <strong>Muro</strong> leva à <strong>Brita</strong>; terminar sobre <strong>Mancha de Óleo</strong> causa <strong>Derrapagem</strong>.
              </li>
            </ul>
          </article>

          <article className="rounded-xl border border-slate-700 bg-[#091826]/85 p-4">
            <h3 className="font-bold text-white">3. Boxes e Pit-Stop</h3>
            <ul className="mt-2 list-disc space-y-1.5 pl-4 text-xs text-slate-300">
              <li>
                Ao entrar nos <strong>Boxes</strong>, reduza gradativamente até <strong>PM</strong> (é proibido subir marcha antes de parar; uso de freios é permitido).
              </li>
              <li>
                Em <strong>PM</strong>, execute 1 ação por turno: reparar uma trilha (área rápida zera em 1 turno; área lenta leva ao topo da área rápida no 1º turno e zera no 2º; Suspensão 8–9 não é reparável) ou trocar apenas o tipo de pneu (mesmo com desgaste 0).
              </li>
              <li>
                Para sair, solicite o <strong>sinal do mecânico (2d6)</strong>: números iguais mantêm o carro em <strong>PM</strong>; números diferentes liberam imediatamente em 1ª marcha.
              </li>
            </ul>
          </article>

          <article className="rounded-xl border border-slate-700 bg-[#091826]/85 p-4">
            <h3 className="font-bold text-white">4. Clima, Voltas e Classificação</h3>
            <ul className="mt-2 list-disc space-y-1.5 pl-4 text-xs text-slate-300">
              <li>
                Quando o líder atinge ou ultrapassa o <strong>Ponto Meteorológico</strong> ativo na volta vigente, o <strong>Diretor de Prova</strong> executa nova <strong>Rotina Meteorológica</strong> e recalcula a <strong>VL</strong> de todos os carros.
              </li>
              <li>
                A contagem de voltas usa 3 setores anti-ré para evitar contagem falsa ao oscilar sobre a <strong>Linha de Chegada</strong>.
              </li>
              <li>
                Classificação oficial: mais voltas completas → maior avanço na volta atual → posição original no grid. Carros em <strong>Abandono</strong> ocupam as últimas colocações em ordem inversa de <strong>Abandono</strong>.
              </li>
            </ul>
          </article>
        </div>
      </section>

      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">Trilhas de Desgaste e Velocidade Limite (VL)</h2>
        <p className="text-xs text-slate-300">
          A <strong>Velocidade Limite (VL)</strong> é calculada cumulativamente como{' '}
          <code className="font-mono-tabular rounded bg-slate-900 px-1.5 py-0.5 text-sky-200">
            VL = max(1, 6 - soma das reduções)
          </code>{' '}
          e sinalizada no câmbio pelo Pino Limitador em <strong className="text-white">VL + 1</strong>.
        </p>
        <div className="overflow-x-auto rounded-xl border border-slate-700">
          <table className="w-full border-collapse text-left text-xs">
            <thead className="bg-[#091826] text-sky-300">
              <tr>
                <th className="px-3 py-2 font-bold">Trilha</th>
                <th className="px-3 py-2 font-bold">Área Rápida</th>
                <th className="px-3 py-2 font-bold">Área Lenta</th>
                <th className="px-3 py-2 font-bold">Limite / Observações</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-700/70 bg-[#0d2233]">
              {WEAR_TRACKS.map((row) => (
                <tr key={row.name}>
                  <td className="px-3 py-2 font-bold text-white">{row.name}</td>
                  <td className="px-3 py-2 text-slate-200">{row.fast}</td>
                  <td className="px-3 py-2 text-amber-200">{row.slow}</td>
                  <td className="px-3 py-2 text-red-200">{row.critical}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">Quadro de Eventos</h2>
        <div className="overflow-x-auto rounded-xl border border-slate-700">
          <table className="w-full border-collapse text-left text-xs">
            <thead className="bg-[#091826] text-sky-300">
              <tr>
                <th className="px-3 py-2 font-bold">Evento</th>
                <th className="px-3 py-2 font-bold">Efeito na Marcha</th>
                <th className="px-3 py-2 font-bold">Desgaste e Consequência</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-700/70 bg-[#0d2233]">
              {EVENT_TABLE.map((row) => (
                <tr key={row.event}>
                  <td className="px-3 py-2 font-bold text-white">{row.event}</td>
                  <td className="px-3 py-2 text-sky-200">{row.gear}</td>
                  <td className="px-3 py-2 text-slate-200">{row.wear}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">Glossário Essencial</h2>
        <dl className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          {GLOSSARY_ITEMS.map((item) => (
            <div key={item.term} className="rounded-lg border border-slate-700/80 bg-[#091826]/80 p-3">
              <dt className="text-xs font-black text-sky-300">{item.term}</dt>
              <dd className="mt-1 text-xs text-slate-300">{item.def}</dd>
            </div>
          ))}
        </dl>
      </section>

      <section className="space-y-2 rounded-xl border border-amber-500/35 bg-amber-950/25 p-4">
        <h2 className="text-base font-black text-amber-200">
          Diferenças em relação ao manual físico (Grow)
        </h2>
        <ul className="list-disc space-y-1.5 pl-5 text-xs text-slate-200">
          <li>
            A v1 implementa exclusivamente o <strong>modo Fórmula 1</strong> (modo Fórmula 3000 e treinos classificatórios ficaram fora de escopo; o grid é sempre sorteado).
          </li>
          <li>
            O <strong>Diretor de Prova</strong> automatiza contagem de voltas, baralho climático, <strong>Velocidade Limite (VL)</strong>, colisões e penalidades — substituindo a intermediação manual do jogo físico.
          </li>
          <li>
            O <strong>Painel de Controle</strong> exibe o desfecho pré-calculado de cada direção, projeta a intenção ao vivo no <strong>Tabuleiro</strong> e usa confirmação deslizante contra toques acidentais.
          </li>
          <li>
            A mesa conta com recursos digitais de apoio: Pausa, <strong>Desfazer</strong> passo a passo na sessão (exceto rolagens 2d6 já reveladas da largada), transferência de aparelho por QR, <strong>Arquivo de Partida</strong> portátil e suporte a <strong>Pistas</strong> e pacotes de interface comunitários.
          </li>
        </ul>
      </section>
    </DocsShell>
  );
}
