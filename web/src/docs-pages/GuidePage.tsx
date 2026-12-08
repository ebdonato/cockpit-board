import { DocsShell } from './DocsShell';

export function GuidePage() {
  return (
    <DocsShell
      badge="GUIA DA SALA"
      title="Guia da Sala — Operação na Rede Local"
      subtitle="Passo a passo para montar a mesa presencial, conectar celulares, gerenciar Pistas e retomar partidas salvas."
      activeRoute="/guide"
    >
      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">1. Setup na Rede Local (LAN)</h2>
        <ol className="list-decimal space-y-2 pl-5 text-xs text-slate-200">
          <li>
            Conecte o computador do <strong>Anfitrião</strong> e os celulares dos{' '}
            <strong>Pilotos</strong> na mesma rede Wi-Fi doméstica (não é necessário acesso à internet).
          </li>
          <li>
            Abra o executável único do <strong>Cockpit Digital</strong>. O navegador local abrirá automaticamente o{' '}
            <strong>Tabuleiro</strong> em <code className="font-mono-tabular text-sky-300">http://localhost:8080/</code>.
          </li>
          <li>
            Espelhe ou posicione o <strong>Tabuleiro</strong> na TV ou monitor compartilhado. Cada{' '}
            <strong>Piloto</strong> (1 a 6) escaneia o QR code exibido no Lobby para abrir o{' '}
            <strong>Painel de Controle</strong> direto no navegador do celular, sem instalar aplicativo.
          </li>
        </ol>
        <div className="rounded-xl border border-amber-500/40 bg-amber-950/30 p-3.5 text-xs text-amber-100">
          <p className="font-bold text-amber-300">Celulares não conseguem conectar?</p>
          <ul className="mt-1.5 list-disc space-y-1 pl-4">
            <li>Confirme que computador e celulares estão no mesmo Wi-Fi (evite redes &ldquo;Convidados&rdquo; com isolamento de clientes).</li>
            <li>Desative temporariamente VPNs ou selecione outro IPv4 local no painel do <strong>Anfitrião</strong>.</li>
            <li>Permita conexões de entrada na rede privada no firewall do sistema operacional para o executável do <strong>Cockpit Digital</strong>.</li>
            <li>Sem Wi-Fi disponível, o app funciona em modo offline usando <code className="font-mono-tabular">http://localhost:8080/play</code>.</li>
          </ul>
        </div>
      </section>

      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">2. Tabuleiro, Painel de Controle e Anfitrião</h2>
        <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
          <div className="rounded-xl border border-slate-700 bg-[#091826]/85 p-4 text-xs">
            <h3 className="font-bold text-white">Tabuleiro (/)</h3>
            <p className="mt-1.5 text-slate-300">
              Tela compartilhada em 16:9 com a <strong>Pista</strong>, contador de voltas, janela climática e cartões dos carros. Na LAN é somente leitura; em <code className="font-mono-tabular">localhost</code> exibe a barra recolhível <strong>Anfitrião ▾</strong>.
            </p>
          </div>
          <div className="rounded-xl border border-slate-700 bg-[#091826]/85 p-4 text-xs">
            <h3 className="font-bold text-white">Painel de Controle (/play)</h3>
            <p className="mt-1.5 text-slate-300">
              Tela individual do <strong>Piloto</strong> no celular. Se a tela bloquear ou o Wi-Fi oscilar, basta reabrir a página para reconectar automaticamente ao mesmo carro. Múltiplas abas no mesmo navegador ficam sincronizadas.
            </p>
          </div>
          <div className="rounded-xl border border-slate-700 bg-[#091826]/85 p-4 text-xs">
            <h3 className="font-bold text-white">Anfitrião (/host)</h3>
            <p className="mt-1.5 text-slate-300">
              Console dedicado exclusivo em <code className="font-mono-tabular">localhost</code> para configurar a <strong>Sala</strong>, pausar, usar <strong>Desfazer</strong>, transferir aparelhos, trocar <strong>Pistas</strong> e alternar pacotes em <code className="font-mono-tabular">uis/</code>.
            </p>
          </div>
        </div>
      </section>

      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">3. Troca de Aparelho (Transferência por QR)</h2>
        <p className="text-xs text-slate-200">
          Se a bateria de um celular acabar ou um <strong>Piloto</strong> precisar trocar de aparelho durante a prova:
        </p>
        <ol className="list-decimal space-y-1.5 pl-5 text-xs text-slate-300">
          <li>
            No <strong>Painel do Anfitrião</strong> (<code className="font-mono-tabular">/host</code>) ou na barra do <strong>Anfitrião</strong> no <strong>Tabuleiro</strong>, clique em <strong>Transferir</strong> ao lado do nome do <strong>Piloto</strong>.
          </li>
          <li>
            O aparelho antigo tem o token imediatamente invalidado e um QR code/link de uso único (<code className="font-mono-tabular">/play?transfer=&lt;token&gt;</code>) é exibido.
          </li>
          <li>
            O novo celular escaneia o QR code e assume o carro com todo o estado mecânico e posição preservados.
          </li>
        </ol>
      </section>

      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">4. Pasta tracks/ e Pistas Customizadas</h2>
        <p className="text-xs text-slate-200">
          A <strong>Pista</strong> padrão (Interlagos) já vem embutida no executável. Para adicionar <strong>Pistas</strong> da comunidade sem substituir o executável:
        </p>
        <ul className="list-disc space-y-1.5 pl-5 text-xs text-slate-300">
          <li>
            Crie opcionalmente uma pasta <code className="font-mono-tabular text-sky-300">tracks/</code> ao lado do executável e coloque arquivos <code className="font-mono-tabular">*.track.json</code> (até 1 MB cada). O programa nunca cria pastas vazias automaticamente.
          </li>
          <li>
            Também é possível enviar um arquivo <code className="font-mono-tabular">*.track.json</code> diretamente pelo navegador em <code className="font-mono-tabular">/host</code> ou na barra do <strong>Anfitrião</strong> durante o Lobby.
          </li>
          <li>
            Arquivos com erros estruturais ou topológicos não impedem o app de abrir: o <strong>Anfitrião</strong> recebe um relatório em português detalhando o que corrigir.
          </li>
        </ul>
      </section>

      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">5. Arquivo de Partida e Retomada de Assentos</h2>
        <ul className="list-disc space-y-1.5 pl-5 text-xs text-slate-300">
          <li>
            <strong>Exportação portátil (*.save.json):</strong> o <strong>Anfitrião</strong> pode baixar um <strong>Arquivo de Partida</strong> a qualquer momento a partir da Largada sem interromper a <strong>Sala</strong>. Cada arquivo embute a <strong>Pista</strong> completa, permitindo continuar em outro computador.
          </li>
          <li>
            <strong>Auto-save automático:</strong> o servidor salva atomicamente o progresso local a cada turno concluído para recuperação imediata caso o programa feche por acidente.
          </li>
          <li>
            <strong>Retomada de Assentos:</strong> ao carregar um <strong>Arquivo de Partida</strong> em andamento, os celulares já conectados entram automaticamente na tela de <strong>Retomada de Assentos</strong>. Cada <strong>Piloto</strong> reivindica seu carro ativo em um toque; o <strong>Anfitrião</strong> pode desvincular assentos tomados por engano ou declarar <strong>Abandono</strong> manual antes de liberar a continuação da prova.
          </li>
        </ul>
      </section>
    </DocsShell>
  );
}
