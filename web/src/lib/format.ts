export function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

export function formatBytes(
  bytes?: number,
  options?: { zeroLabel?: string; mbDecimals?: number }
): string {
  const zeroLabel = options?.zeroLabel ?? '0 B';
  const mbDecimals = options?.mbDecimals ?? 1;
  if (bytes === undefined || bytes === null || !Number.isFinite(bytes) || bytes <= 0) {
    return zeroLabel;
  }
  const gb = 1024 * 1024 * 1024;
  const mb = 1024 * 1024;
  if (bytes >= gb) {
    return `${(bytes / gb).toFixed(2)} GB`;
  }
  if (bytes >= mb) {
    return `${(bytes / mb).toFixed(mbDecimals)} MB`;
  }
  if (bytes >= 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  return `${bytes} B`;
}

export function formatFileSize(bytes?: number): string {
  return formatBytes(bytes, { zeroLabel: '—', mbDecimals: 1 });
}

export function formatCapacityGB(gb: number): string {
  if (gb >= 1000) {
    return `${(gb / 1000).toFixed(2)} TB`;
  }
  return `${gb.toFixed(1)} GB`;
}
