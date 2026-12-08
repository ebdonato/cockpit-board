import { useMemo, useRef, useState } from 'react';
import { ApiError, CockpitClient } from '../shared/client';
import type { TrackValidateResponse } from '../shared/protocol';
import { DocsShell } from './DocsShell';

export interface CreatePageProps {
  client?: CockpitClient;
  onDownloadTemplate?: (filename: string, content: string) => void;
}

const CANONICAL_SCHEMAS = [
  {
    href: '/schemas/v1/track.schema.json',
    name: 'track.schema.json',
    desc: 'Formato aberto de Pista (*.track.json, schemaVersion: 1) com grade axial (q, r), Muros, Linha de Chegada, grid, Pontos Meteorológicos e bloco visual opcional.',
  },
  {
    href: '/schemas/v1/protocol.schema.json',
    name: 'protocol.schema.json',
    desc: 'Contrato modular ($defs) do protocolo HTTP /api/v1 e WebSocket /ws/v1 (protocolVersion: 1), incluindo envelope único de erro e frame ui_changed.',
  },
  {
    href: '/schemas/v1/ui.schema.json',
    name: 'ui.schema.json',
    desc: 'Manifesto de pacote local de interface (uis/<slug>/ui.json, schemaVersion: 1) declarando slots opcionais board e/ou controller.',
  },
  {
    href: '/schemas/v1/save.schema.json',
    name: 'save.schema.json',
    desc: 'Formato portátil de Arquivo de Partida (*.save.json, schemaVersion: 1) com estado canônico, log de eventos, Pista embutida e checksum SHA-256 informativo.',
  },
];

const SAMPLE_UI_MANIFEST = `{
  "schemaVersion": 1,
  "id": "meu-tema-f1",
  "name": "Meu Tema F-1",
  "version": "1.0.0",
  "protocolVersion": 1,
  "author": "Seu Nome",
  "description": "Substitui Tabuleiro e Painel de Controle via protocolo aberto.",
  "slots": {
    "board": { "entry": "board/index.html" },
    "controller": { "entry": "controller/play.html" }
  }
}`;

function triggerBrowserDownload(filename: string, content: string) {
  const blob = new Blob([content], { type: 'application/json;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

export function CreatePage({ client: providedClient, onDownloadTemplate }: CreatePageProps) {
  const client = useMemo(() => providedClient ?? new CockpitClient(), [providedClient]);

  const [draftJson, setDraftJson] = useState('');
  const [validating, setValidating] = useState(false);
  const [downloading, setDownloading] = useState(false);
  const [validationResult, setValidationResult] = useState<TrackValidateResponse | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  async function handleDownloadInterlagos() {
    setDownloading(true);
    setActionError(null);
    try {
      const resp = await client.fetchTrackById('interlagos-f1');
      const pretty = JSON.stringify(resp.track, null, 2) + '\n';
      if (onDownloadTemplate) {
        onDownloadTemplate('interlagos.track.json', pretty);
      } else {
        triggerBrowserDownload('interlagos.track.json', pretty);
      }
    } catch (err) {
      setActionError(
        err instanceof ApiError
          ? err.message
          : 'Não foi possível baixar o modelo de Interlagos deste servidor.',
      );
    } finally {
      setDownloading(false);
    }
  }

  async function handleValidateTrack(raw: string) {
    const trimmed = raw.trim();
    if (!trimmed) {
      setValidationResult(null);
      setActionError('Cole o JSON da Pista ou carregue um arquivo *.track.json para validar.');
      return;
    }
    setValidating(true);
    setActionError(null);
    setValidationResult(null);
    try {
      const res = await client.validateTrackDraft(trimmed);
      setValidationResult(res);
    } catch (err) {
      setActionError(
        err instanceof ApiError ? err.message : 'Falha ao validar a Pista no servidor local.',
      );
    } finally {
      setValidating(false);
    }
  }

  return (
    <DocsShell
      badge="ECOSSISTEMA ABERTO"
      title="Criar Pistas, Clientes na LAN e Pacotes de Interface"
      subtitle="Referência técnica offline dos contratos JSON Schema Draft 2020-12, API HTTP/WebSocket e pasta uis/."
      activeRoute="/create"
    >
      {/* 1. Schemas offline */}
      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">
          Contratos JSON Schema Draft 2020-12 (Offline com CORS aberto)
        </h2>
        <p className="text-xs text-slate-300">
          Todos os 4 contratos canônicos são embutidos no executável e servidos com{' '}
          <code className="font-mono-tabular text-sky-300">Access-Control-Allow-Origin: *</code> para validadores, editores e clientes externos:
        </p>
        <ul className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          {CANONICAL_SCHEMAS.map((s) => (
            <li key={s.href} className="rounded-xl border border-slate-700 bg-[#091826]/85 p-3.5 text-xs">
              <a
                href={s.href}
                className="font-mono-tabular font-bold text-sky-300 underline hover:text-sky-200"
              >
                {s.href}
              </a>
              <p className="mt-1 text-slate-300">{s.desc}</p>
            </li>
          ))}
        </ul>
      </section>

      {/* 2. Formato de Pista + Download Interlagos + Validador interativo */}
      <section className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-lg font-black text-sky-300">Formato de Pista (*.track.json)</h2>
          <button
            type="button"
            disabled={downloading}
            onClick={() => void handleDownloadInterlagos()}
            className="rounded-lg bg-sky-700 px-3.5 py-1.5 text-xs font-bold text-white hover:bg-sky-600 disabled:opacity-50"
          >
            {downloading ? 'Baixando modelo...' : '⬇ Baixar modelo Interlagos (interlagos.track.json)'}
          </button>
        </div>

        <div className="grid grid-cols-1 gap-3 md:grid-cols-2 text-xs">
          <div className="rounded-xl border border-slate-700 bg-[#091826]/85 p-4 space-y-1.5">
            <h3 className="font-bold text-white">Grade Axial (q, r) e Direções 0..5</h3>
            <p className="text-slate-300">
              Cada <strong>Pista</strong> declara <code className="font-mono-tabular">orientation</code>{' '}
              (<code className="font-mono-tabular">&quot;flat-top&quot;</code> ou{' '}
              <code className="font-mono-tabular">&quot;pointy-top&quot;</code>) e usa direções horárias canônicas:
            </p>
            <p className="font-mono-tabular rounded bg-slate-950 p-2 text-[11px] text-sky-200">
              0:(+1,0) · 1:(0,+1) · 2:(-1,+1) · 3:(-1,0) · 4:(0,-1) · 5:(+1,-1)
            </p>
            <p className="text-slate-300">
              Apenas <strong>Casas</strong> jogáveis (<code className="font-mono-tabular">surface: &quot;track&quot; | &quot;pit&quot;</code>) são listadas; a <strong>Brita</strong> é implícita. Limite de 2.000 Casas e 1 MB por arquivo.
            </p>
          </div>
          <div className="rounded-xl border border-slate-700 bg-[#091826]/85 p-4 space-y-1.5">
            <h3 className="font-bold text-white">Topologia e Bloco visual Opcional</h3>
            <ul className="list-disc space-y-1 pl-4 text-slate-300">
              <li>
                <code className="font-mono-tabular">barriers</code>: <strong>Muros</strong> não-direcionados entre Casas vizinhas.
              </li>
              <li>
                <code className="font-mono-tabular">finishEdges</code>: corte completo direcionado da <strong>Linha de Chegada</strong> (inclusive <strong>Boxes</strong>).
              </li>
              <li>
                <code className="font-mono-tabular">grid</code> (6 posições) e <code className="font-mono-tabular">weatherPoints</code> (6 <strong>Pontos Meteorológicos</strong> em asfalto).
              </li>
              <li>
                <code className="font-mono-tabular">visual</code>: opcional (<code className="font-mono-tabular">displayRotationDeg</code>, <code className="font-mono-tabular">palette</code>, <code className="font-mono-tabular">labels</code>, <code className="font-mono-tabular">weatherPointBadges</code>), sem bitmaps/SVGs.
              </li>
            </ul>
          </div>
        </div>

        {/* Validador interativo via POST /api/v1/tracks/validate */}
        <div className="rounded-xl border border-sky-500/40 bg-[#091826]/90 p-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-black text-white">Validador Interativo de Pista</h3>
            <label className="text-xs text-sky-300 cursor-pointer hover:underline">
              <span>Carregar arquivo *.track.json</span>
              <input
                ref={fileInputRef}
                type="file"
                accept=".json,.track.json,application/json"
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  if (!file) return;
                  void file.text().then((text) => {
                    setDraftJson(text);
                    void handleValidateTrack(text);
                  });
                  if (fileInputRef.current) fileInputRef.current.value = '';
                }}
                className="sr-only"
              />
            </label>
          </div>
          <label className="block text-xs text-slate-300">
            <span className="sr-only">JSON da Pista para validação</span>
            <textarea
              aria-label="JSON da Pista para validação"
              rows={6}
              value={draftJson}
              onChange={(e) => setDraftJson(e.target.value)}
              placeholder='Cole aqui o conteúdo de um arquivo *.track.json e clique em "Validar Pista"...'
              className="font-mono-tabular w-full rounded-lg border border-slate-700 bg-slate-950 p-3 text-xs text-slate-100 placeholder:text-slate-500 focus:border-sky-400 focus:outline-none"
            />
          </label>
          <div className="flex flex-wrap items-center gap-3">
            <button
              type="button"
              disabled={validating}
              onClick={() => void handleValidateTrack(draftJson)}
              className="rounded-lg bg-emerald-600 px-4 py-1.5 text-xs font-black text-white hover:bg-emerald-500 disabled:opacity-50"
            >
              {validating ? 'Validando...' : 'Validar Pista'}
            </button>
            <span className="text-[11px] text-slate-400">
              Executa validação de JSON Schema + topologia BFS no servidor local sem alterar a Sala ativa.
            </span>
          </div>

          {actionError && (
            <div role="alert" className="rounded-lg border border-red-500/60 bg-red-950/60 px-3 py-2 text-xs text-red-200">
              {actionError}
            </div>
          )}

          {validationResult && validationResult.valid && validationResult.track && (
            <div role="status" className="rounded-lg border border-emerald-500/60 bg-emerald-950/50 px-3 py-2.5 text-xs text-emerald-100">
              <p className="font-bold text-emerald-300">
                Pista válida: {validationResult.track.name} ({validationResult.track.id})
              </p>
              <p className="font-mono-tabular mt-1 text-[11px]">
                Orientação: {validationResult.track.orientation} · Casas: {validationResult.track.cellCount} · Boxes:{' '}
                {validationResult.track.pitCount} · Manchas de Óleo: {validationResult.track.oilCount} · Voltas padrão:{' '}
                {validationResult.track.defaultLaps}
              </p>
            </div>
          )}

          {validationResult && !validationResult.valid && (
            <div role="alert" className="rounded-lg border border-amber-500/60 bg-amber-950/50 px-3 py-2.5 text-xs text-amber-100">
              <p className="font-bold text-amber-300">
                Foram encontrados {(validationResult.errors ?? []).length} erro(s) de validação:
              </p>
              <ul className="mt-1 list-disc space-y-1 pl-4">
                {(validationResult.errors ?? []).map((ve, idx) => (
                  <li key={`${ve.code}-${idx}`}>
                    <span className="font-mono-tabular font-bold">[{ve.code}]</span>{' '}
                    {ve.coord ? `(${ve.coord.q}, ${ve.coord.r}) ` : ''}
                    {ve.element ? `${ve.element}: ` : ''}
                    {ve.message}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      </section>

      {/* 3. Protocolo Aberto HTTP + WS */}
      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">Protocolo Aberto (/api/v1 e /ws/v1)</h2>
        <p className="text-xs text-slate-300">
          Qualquer cliente externo na LAN (overlay OBS, painel alternativo ou hardware DIY) pode conectar diretamente sem reimplementar regras do modo F-1. Todas as rotas públicas e de <strong>Piloto</strong> têm CORS aberto e usam{' '}
          <code className="font-mono-tabular text-sky-300">Authorization: Bearer &lt;token&gt;</code> (sem cookies).
        </p>
        <div className="overflow-x-auto rounded-xl border border-slate-700">
          <table className="w-full border-collapse text-left text-xs">
            <thead className="bg-[#091826] text-sky-300">
              <tr>
                <th className="px-3 py-2 font-bold">Rota</th>
                <th className="px-3 py-2 font-bold">Acesso</th>
                <th className="px-3 py-2 font-bold">Finalidade</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-700/70 bg-[#0d2233]">
              <tr>
                <td className="font-mono-tabular px-3 py-2 text-sky-200">GET /api/v1/info, /room, /track, /events?sinceSeq=</td>
                <td className="px-3 py-2 text-emerald-300">LAN · CORS *</td>
                <td className="px-3 py-2 text-slate-200">Identidade do servidor, snapshot completo, geometria da Pista e buffer de 100 transições.</td>
              </tr>
              <tr>
                <td className="font-mono-tabular px-3 py-2 text-sky-200">POST /api/v1/session/join, /transfer · DELETE /session</td>
                <td className="px-3 py-2 text-emerald-300">LAN · CORS *</td>
                <td className="px-3 py-2 text-slate-200">Entrada no Lobby, transferência por QR de uso único e desvinculação.</td>
              </tr>
              <tr>
                <td className="font-mono-tabular px-3 py-2 text-sky-200">PATCH /pilot/profile · PUT /pilot/intent · POST /pilot/action</td>
                <td className="px-3 py-2 text-emerald-300">LAN · Bearer</td>
                <td className="px-3 py-2 text-slate-200">Intenção ao vivo (fora de seq) e jogadas com controle otimista expectedSeq (409 STALE_STATE).</td>
              </tr>
              <tr>
                <td className="font-mono-tabular px-3 py-2 text-sky-200">WS /ws/v1</td>
                <td className="px-3 py-2 text-emerald-300">LAN</td>
                <td className="px-3 py-2 text-slate-200">
                  Streaming de <code className="font-mono-tabular">snapshot</code>, <code className="font-mono-tabular">state_update</code>,{' '}
                  <code className="font-mono-tabular">intent</code>, <code className="font-mono-tabular">presence</code>,{' '}
                  <code className="font-mono-tabular">ui_changed</code> e <code className="font-mono-tabular">shutdown</code>. Upgrade via frame{' '}
                  <code className="font-mono-tabular">{`{"type":"auth","token":"..."}`}</code> (nunca na query string).
                </td>
              </tr>
              <tr>
                <td className="font-mono-tabular px-3 py-2 text-amber-200">/api/v1/host/*</td>
                <td className="px-3 py-2 text-amber-300">Apenas localhost</td>
                <td className="px-3 py-2 text-slate-200">Controles do Anfitrião (sem CORS permissivo, com guarda estrita de Host e Origin).</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      {/* 4. Pacotes Locais de Interface (uis/) */}
      <section className="space-y-3">
        <h2 className="text-lg font-black text-sky-300">Pacotes Locais de Interface (uis/&lt;slug&gt;/ui.json)</h2>
        <p className="text-xs text-slate-300">
          Para distribuir um tema estático alternativo de <strong>Tabuleiro</strong> (<code className="font-mono-tabular">/</code>) e/ou{' '}
          <strong>Painel de Controle</strong> (<code className="font-mono-tabular">/play</code>), crie uma subpasta{' '}
          <code className="font-mono-tabular text-sky-300">uis/&lt;slug&gt;/</code> ao lado do executável contendo o manifesto{' '}
          <code className="font-mono-tabular text-sky-300">ui.json</code> validado por{' '}
          <code className="font-mono-tabular">ui.schema.json</code>:
        </p>
        <pre className="font-mono-tabular overflow-x-auto rounded-xl border border-slate-700 bg-slate-950 p-4 text-xs text-sky-200">
          {SAMPLE_UI_MANIFEST}
        </pre>
        <ul className="list-disc space-y-1.5 pl-5 text-xs text-slate-300">
          <li>
            O <strong>Anfitrião</strong> alterna independentemente <code className="font-mono-tabular">board</code> e{' '}
            <code className="font-mono-tabular">controller</code> em <code className="font-mono-tabular">/host</code> sem encerrar a <strong>Sala</strong>. Ao trocar, o servidor emite{' '}
            <code className="font-mono-tabular">{`{"type":"ui_changed","slots":{...}}`}</code> no WebSocket para os clientes recarregarem.
          </li>
          <li>
            Todos os arquivos do pacote são confinados estritamente à sua própria pasta (caminhos <code className="font-mono-tabular">..</code> e symlinks externos são bloqueados) e podem ser referenciados relativamente ou via{' '}
            <code className="font-mono-tabular">/uis/&lt;id&gt;/&lt;arquivo&gt;</code>.
          </li>
          <li>
            As rotas <code className="font-mono-tabular">/host</code>, <code className="font-mono-tabular">/about</code>,{' '}
            <code className="font-mono-tabular">/guide</code>, <code className="font-mono-tabular">/create</code>,{' '}
            <code className="font-mono-tabular">/api/*</code>, <code className="font-mono-tabular">/ws/*</code> e{' '}
            <code className="font-mono-tabular">/schemas/*</code> permanecem sempre na versão oficial embutida. Se um pacote falhar, o servidor retorna automaticamente à interface oficial.
          </li>
        </ul>
      </section>
    </DocsShell>
  );
}
