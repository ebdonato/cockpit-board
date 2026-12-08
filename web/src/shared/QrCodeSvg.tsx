import { useMemo } from 'react';
import { generateQrMatrix } from './qrcode';

export interface QrCodeSvgProps {
  value: string;
  className?: string;
}

export function QrCodeSvg({ value, className = 'h-40 w-40 rounded-lg bg-white p-2 shadow-md' }: QrCodeSvgProps) {
  const qr = useMemo(() => generateQrMatrix(value), [value]);
  const margin = 2;
  const viewSize = qr.size + margin * 2;
  return (
    <svg
      role="img"
      aria-label={`QR code para ${value}`}
      viewBox={`0 0 ${viewSize} ${viewSize}`}
      className={className}
      shapeRendering="crispEdges"
    >
      <rect width={viewSize} height={viewSize} fill="#ffffff" />
      {qr.modules.map((row, r) =>
        row.map((dark, c) =>
          dark ? (
            <rect
              key={`${r}-${c}`}
              x={c + margin}
              y={r + margin}
              width={1}
              height={1}
              fill="#0f172a"
            />
          ) : null,
        ),
      )}
    </svg>
  );
}
