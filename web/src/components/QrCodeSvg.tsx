import { useMemo } from 'react';
import { encodeQrMatrix } from '../lib/qr';

interface QrCodeSvgProps {
  value: string;
}

export function QrCodeSvg({ value }: QrCodeSvgProps) {
  const pathData = useMemo(() => {
    try {
      const matrix = encodeQrMatrix(value);
      const size = matrix.length;
      const quiet = 2;
      const total = size + quiet * 2;
      const parts: string[] = [];
      for (let r = 0; r < size; r++) {
        for (let c = 0; c < size; c++) {
          if (matrix[r][c]) {
            parts.push(`M${c + quiet},${r + quiet}h1v1h-1z`);
          }
        }
      }
      return { total, d: parts.join('') };
    } catch {
      return null;
    }
  }, [value]);

  if (!pathData) {
    return null;
  }

  return (
    <svg
      viewBox={`0 0 ${pathData.total} ${pathData.total}`}
      shapeRendering="crispEdges"
      role="img"
      aria-label="Pairing QR Code"
    >
      <rect width={pathData.total} height={pathData.total} fill="var(--qr-bg)" />
      <path d={pathData.d} fill="var(--qr-fg)" />
    </svg>
  );
}
