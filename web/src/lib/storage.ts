export function readStoredChoice<T extends string>(
  key: string,
  allowed: readonly T[],
  fallback: T
): T {
  try {
    if (typeof window === 'undefined') return fallback;
    const raw = window.localStorage.getItem(key) as T | null;
    if (raw && allowed.includes(raw)) return raw;
  } catch {
    // ignore storage errors
  }
  return fallback;
}

export function writeStoredValue(key: string, value: string): void {
  try {
    if (typeof window === 'undefined') return;
    window.localStorage.setItem(key, value);
  } catch {
    // ignore storage errors
  }
}
