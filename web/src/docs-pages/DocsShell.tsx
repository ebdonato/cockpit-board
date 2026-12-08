import type { ReactNode } from 'react';

export type DocsRoute = '/about' | '/guide' | '/create';

export function DocsShell({
  badge,
  title,
  subtitle,
  activeRoute,
  children,
}: {
  badge: string;
  title: string;
  subtitle?: string;
  activeRoute: DocsRoute;
  children: ReactNode;
}) {
  const navLinks: { href: string; label: string; active?: boolean }[] = [
    { href: '/', label: 'Tabuleiro' },
    { href: '/play', label: 'Painel de Controle' },
    { href: '/about', label: 'Regras F-1', active: activeRoute === '/about' },
    { href: '/guide', label: 'Guia da Sala', active: activeRoute === '/guide' },
    { href: '/create', label: 'Criar Pistas e Interfaces', active: activeRoute === '/create' },
  ];

  return (
    <div className="vb-bg min-h-screen px-4 py-6 text-slate-100 sm:px-6">
      <div className="mx-auto max-w-4xl">
        <header className="mb-5 flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-sky-500/35 bg-[#0a1926]/95 px-5 py-3 shadow-xl">
          <div className="flex items-center gap-3">
            <a
              href="/"
              className="rounded border border-slate-400 bg-gradient-to-b from-indigo-900 to-indigo-950 px-2.5 py-0.5 text-sm font-black tracking-wider italic text-white"
            >
              COCKPIT
            </a>
            <span className="rounded bg-sky-500/20 px-2.5 py-0.5 text-[11px] font-bold text-sky-300">
              {badge}
            </span>
          </div>

          <nav aria-label="Navegação oficial" className="flex flex-wrap items-center gap-2 text-xs">
            {navLinks.map((link) => (
              <a
                key={link.href}
                href={link.href}
                className={`rounded-lg px-2.5 py-1 font-semibold transition ${
                  link.active
                    ? 'bg-sky-600 text-white'
                    : 'text-sky-200 hover:bg-sky-950 hover:text-white'
                }`}
              >
                {link.label}
              </a>
            ))}
          </nav>
        </header>

        <main className="rounded-2xl border border-sky-500/30 bg-[#0d2233]/95 p-6 shadow-2xl">
          <h1 className="text-2xl font-black tracking-tight text-white sm:text-3xl">{title}</h1>
          {subtitle && <p className="mt-1.5 text-sm text-sky-200/90">{subtitle}</p>}
          <div className="mt-6 space-y-8 text-sm leading-relaxed text-slate-200">{children}</div>
        </main>

        <footer className="mt-5 flex flex-wrap items-center justify-between gap-2 px-2 text-xs text-slate-400">
          <span>Documentação oficial embutida — 100% offline na rede local.</span>
          <a href="/host" className="text-sky-300 hover:underline">
            Painel do Anfitrião (localhost)
          </a>
        </footer>
      </div>
    </div>
  );
}
