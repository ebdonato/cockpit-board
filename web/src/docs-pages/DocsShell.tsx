import type { ReactNode } from 'react';

export function DocsShell({
  badge,
  title,
  children,
}: {
  badge: string;
  title: string;
  children: ReactNode;
}) {
  return (
    <div className="vb-bg min-h-screen p-6 text-slate-100">
      <main className="mx-auto max-w-3xl rounded-2xl border border-sky-500/30 bg-[#0d2233]/95 p-6 shadow-2xl">
        <span className="rounded bg-sky-500/20 px-2.5 py-0.5 text-xs font-bold text-sky-300">
          {badge}
        </span>
        <h1 className="mt-3 text-2xl font-black text-white">{title}</h1>
        <div className="mt-4 space-y-3 text-sm leading-relaxed text-slate-200">{children}</div>
        <nav className="mt-6 flex flex-wrap gap-4 border-t border-slate-700 pt-4 text-xs text-sky-300">
          <a href="/" className="hover:underline">
            Tabuleiro
          </a>
          <a href="/play" className="hover:underline">
            Painel de Controle
          </a>
          <a href="/about" className="hover:underline">
            Regras F-1
          </a>
          <a href="/guide" className="hover:underline">
            Guia da Sala
          </a>
          <a href="/create" className="hover:underline">
            Criar Pistas e Interfaces
          </a>
        </nav>
      </main>
    </div>
  );
}
