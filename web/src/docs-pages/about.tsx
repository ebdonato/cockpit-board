import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '../shared/theme.css';
import { DocsShell } from './DocsShell';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <DocsShell badge="REGRAS E GLOSSÁRIO" title="Cockpit Digital — Modo Fórmula 1">
      <p>
        Adaptação digital local do clássico jogo de tabuleiro <em>Cockpit</em> (Grow, modo Fórmula
        1), conduzida automaticamente pelo <strong>Diretor de Prova</strong>.
      </p>
      <p>
        De 1 a 6 <strong>Pilotos</strong> controlam seus carros pelo{' '}
        <strong>Painel de Controle</strong> no celular enquanto acompanham a <strong>Pista</strong>{' '}
        no <strong>Tabuleiro</strong> compartilhado.
      </p>
    </DocsShell>
  </StrictMode>,
);
