import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { AboutPage } from '../docs-pages/AboutPage';
import { CreatePage } from '../docs-pages/CreatePage';
import { GuidePage } from '../docs-pages/GuidePage';
import { CockpitClient } from '../shared/client';

describe('Páginas oficiais offline (/about, /guide, /create)', () => {
  it('renders /about with F-1 rules, Quadro de Eventos, canonical glossary, and physical manual differences (without scans)', () => {
    const { container } = render(<AboutPage />);

    expect(screen.getByRole('heading', { level: 1, name: /Modo Fórmula 1/i })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: /Quadro de Eventos/i })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: /Trilhas de Desgaste/i })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: /Glossário/i })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: /Diferenças em relação ao manual físico/i })).toBeInTheDocument();

    // Key canonical domain terms & rules present
    expect(screen.getAllByText(/Diretor de Prova/i).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/Velocidade Limite/i).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/Rotina Meteorológica/i).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/Nova Largada/i).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/Retomada de Assentos/i).length).toBeGreaterThan(0);

    // No historical manual scans embedded
    expect(container.innerHTML).not.toMatch(/pagina-\d+\.jpg|f1-fig|f3-fig/i);
  });

  it('renders /guide with LAN setup, Board/Controller, device transfer, tracks/, Arquivo de Partida, and Retomada de Assentos', () => {
    render(<GuidePage />);

    expect(screen.getByRole('heading', { level: 1, name: /Guia da Sala/i })).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 2, name: /Setup na Rede Local/i })).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 2, name: /Troca de Aparelho/i })).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 2, name: /Pasta tracks\//i })).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 2, name: /Arquivo de Partida e Retomada de Assentos/i })).toBeInTheDocument();
  });

  it('renders /create with all 4 schema links, guides, and Interlagos JSON download via /api/v1/track (without validator widget)', async () => {
    const calls: string[] = [];
    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      calls.push(`${init?.method ?? 'GET'} ${url}`);
      if (url.endsWith('/api/v1/track')) {
        return new Response(
          JSON.stringify({
            trackHash: 'a'.repeat(64),
            track: { schemaVersion: 1, id: 'interlagos-f1', name: 'Interlagos (Grow F-1)' },
          }),
          { status: 200 },
        );
      }
      return new Response('{}', { status: 404 });
    });

    const onDownloadTemplate = vi.fn();
    render(
      <CreatePage
        client={new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch })}
        onDownloadTemplate={onDownloadTemplate}
      />,
    );

    // All 4 offline schema links
    const links = screen.getAllByRole('link');
    const hrefs = links.map((l) => l.getAttribute('href'));
    expect(hrefs).toContain('/schemas/v1/track.schema.json');
    expect(hrefs).toContain('/schemas/v1/protocol.schema.json');
    expect(hrefs).toContain('/schemas/v1/ui.schema.json');
    expect(hrefs).toContain('/schemas/v1/save.schema.json');

    // Sections for track format, open LAN protocol, and local UI packs
    expect(screen.getByRole('heading', { name: /Formato de Pista/i })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: /Protocolo Aberto/i })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: /Pacotes Locais de Interface/i })).toBeInTheDocument();

    // Download track template via GET /api/v1/track
    fireEvent.click(screen.getByRole('button', { name: /Baixar JSON da Pista/i }));
    await waitFor(() => expect(onDownloadTemplate).toHaveBeenCalledTimes(1));
    expect(calls).toContain('GET /api/v1/track');

    // Interactive validator widget removed (scope creep cleanup)
    expect(screen.queryByRole('button', { name: /Validar Pista/i })).not.toBeInTheDocument();
  });
});
