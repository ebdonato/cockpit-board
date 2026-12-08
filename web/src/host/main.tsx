import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '../shared/theme.css';

function HostPlaceholderApp() {
  return (
    <div className="vb-bg flex min-h-screen flex-col items-center justify-center p-6 text-slate-100">
      <div className="w-full max-w-xl rounded-2xl border border-sky-400/40 bg-[#0d2233] p-6 shadow-2xl">
        <span className="rounded bg-sky-500/20 px-2.5 py-0.5 text-xs font-bold text-sky-300">
          ANFITRIÃO (LOCALHOST)
        </span>
        <h1 className="mt-3 text-2xl font-black text-white">Painel do Anfitrião</h1>
        <p className="mt-2 text-sm text-slate-300">
          Os controles do Lobby já estão disponíveis diretamente na faixa recolhível do{' '}
          <strong>Tabuleiro</strong> em <code className="font-mono-tabular">localhost</code>. A
          tela dedicada completa de operação de corrida será expandida nas próximas etapas.
        </p>
        <div className="mt-5 flex gap-3">
          <a
            href="/"
            className="rounded-lg bg-sky-600 px-4 py-2 text-sm font-bold text-white hover:bg-sky-500"
          >
            Voltar ao Tabuleiro
          </a>
        </div>
      </div>
    </div>
  );
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <HostPlaceholderApp />
  </StrictMode>,
);
