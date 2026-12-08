import { useMemo } from 'react';
import { encodeQrMatrix } from '@/utils/qrcode';

interface QrCodeSvgProps {
  value: string;
  size?: number;
  quietZone?: number;
  className?: string;
  ariaLabel?: string;
}

export function QrCodeSvg({
  value,
  size = 152,
  quietZone = 4,
  className = '',
  ariaLabel = 'TOTP 两步验证配对二维码',
}: QrCodeSvgProps) {
  const { viewBoxSize, pathData } = useMemo(() => {
    const matrix = encodeQrMatrix(value);
    const moduleCount = matrix.length;
    const total = moduleCount + quietZone * 2;
    const segments: string[] = [];

    for (let r = 0; r < moduleCount; r++) {
      for (let c = 0; c < moduleCount; c++) {
        if (matrix[r][c]) {
          segments.push(`M${c + quietZone},${r + quietZone}h1v1h-1z`);
        }
      }
    }

    return {
      viewBoxSize: total,
      pathData: segments.join(''),
    };
  }, [value, quietZone]);

  return (
    <svg
      role="img"
      aria-label={ariaLabel}
      width={size}
      height={size}
      viewBox={`0 0 ${viewBoxSize} ${viewBoxSize}`}
      shapeRendering="crispEdges"
      className={`block select-none ${className}`}
    >
      <rect width={viewBoxSize} height={viewBoxSize} fill="#ffffff" />
      <path d={pathData} fill="#0f172a" />
    </svg>
  );
}
