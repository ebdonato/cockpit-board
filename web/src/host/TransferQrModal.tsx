import { useState } from 'react';
import { getCarColorSpec } from '../shared/colors';
import type { HostTransferResponse } from '../shared/protocol';
import { QrCodeSvg } from '../shared/QrCodeSvg';

export interface TransferQrModalProps {
  transfer: HostTransferResponse;
  onClose: () => void;
}

export function TransferQrModal({ transfer, onClose }: TransferQrModalProps) {
  const [copied, setCopied] = useState(false);
  const spec = getCarColorSpec(transfer.pilotColor);

  async function handleCopy() {
    try {
      await navigator.clipboard.writeText(transfer.url);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Transferir aparelho"
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/75 p-4 backdrop-blur-sm"
    >
      <div className="w-full max-w-md rounded-2xl border-2 border-sky-400/70 bg-[#0d2233] p-5 text-slate-100 shadow-2xl">
        <div className="flex items-start justify-between gap-3 border-b border-slate-700 pb-3">
          <div>
            <span className="rounded-full bg-sky-500/20 px-2.5 py-0.5 text-[10px] font-black tracking-wider text-sky-300 uppercase">
              Link de Uso Único
            </span>
            <h2 className="mt-1 text-lg font-black text-white">Transferir aparelho</h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg border border-slate-600 bg-slate-800 px-2.5 py-1 text-xs font-bold text-slate-200 hover:bg-slate-700"
          >
            Fechar
          </button>
        </div>

        <div className="mt-4 flex flex-col items-center gap-3 text-center">
          <div className="flex items-center gap-2 rounded-full border border-slate-700 bg-[#091826] px-3 py-1 text-xs font-bold">
            <span
              className="h-3.5 w-3.5 rounded-full border border-white/80"
              style={{ backgroundColor: spec.hex }}
            />
            <span className="text-white">{transfer.pilotName}</span>
            <span className="text-slate-400">({spec.name})</span>
          </div>

          <QrCodeSvg value={transfer.url} className="h-48 w-48 rounded-xl bg-white p-2.5 shadow-lg" />

          <p className="text-xs text-slate-300">
            O aparelho anterior foi desconectado imediatamente. Escaneie o QR code no novo celular
            para assumir o <strong>Painel de Controle</strong> sem perder o estado do carro.
          </p>

          <div className="w-full rounded-lg border border-sky-400/40 bg-slate-900/90 p-2.5 text-left">
            <div className="font-mono-tabular break-all text-[11px] font-semibold text-sky-300">
              {transfer.url}
            </div>
          </div>

          <div className="flex w-full items-center justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={() => void handleCopy()}
              className="rounded-lg border border-sky-400/60 bg-sky-900/70 px-3 py-1.5 text-xs font-bold text-sky-100 hover:bg-sky-800"
            >
              {copied ? 'Link copiado!' : 'Copiar link'}
            </button>
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg bg-emerald-600 px-4 py-1.5 text-xs font-bold text-white hover:bg-emerald-500"
            >
              Concluir
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
