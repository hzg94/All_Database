import { normalizeApiResponse } from './normalizers';

const TOKEN_KEY = 'jumai-session-token';

export function resolveMediaImageUrl(
  rawUrl?: string,
  enableProxy = true
): string | undefined {
  const clean = (rawUrl ?? '').trim();
  if (!clean) return undefined;
  if (
    clean.startsWith('/') ||
    clean.startsWith('data:') ||
    clean.startsWith('blob:')
  ) {
    return clean;
  }
  if (clean.startsWith('http://') || clean.startsWith('https://')) {
    const lower = clean.toLowerCase();
    const isDouban =
      lower.includes('doubanio.com') || lower.includes('douban.com');
    if (enableProxy || isDouban) {
      return `/api/v3/metadata/image?url=${encodeURIComponent(clean)}`;
    }
    return clean;
  }
  return undefined;
}

export function getStoredToken(): string {
  try {
    return (
      window.localStorage.getItem(TOKEN_KEY) ||
      window.sessionStorage.getItem(TOKEN_KEY) ||
      ''
    );
  } catch {
    return '';
  }
}

export function setStoredToken(token: string, rememberMe = true) {
  try {
    window.localStorage.removeItem(TOKEN_KEY);
    window.sessionStorage.removeItem(TOKEN_KEY);
    if (!token) return;
    if (rememberMe) {
      window.localStorage.setItem(TOKEN_KEY, token);
    } else {
      window.sessionStorage.setItem(TOKEN_KEY, token);
    }
  } catch {
    // ignore restricted storage
  }
}

export class ApiError extends Error {
  code?: string;
  totpRequired?: boolean;
  status: number;

  constructor(message: string, status: number, code?: string, totpRequired?: boolean) {
    super(message);
    this.status = status;
    this.code = code;
    this.totpRequired = totpRequired;
  }
}


export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const token = getStoredToken();
  const headers = new Headers(init?.headers || {});
  if (!headers.has('Content-Type') && init?.body) {
    headers.set('Content-Type', 'application/json');
  }
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }

  const res = await fetch(path, {
    ...init,
    headers,
    credentials: 'include',
  });

  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new ApiError(
      data.error || `请求失败 (${res.status})`,
      res.status,
      data.code,
      data.totpRequired
    );
  }
  return normalizeApiResponse(data) as T;
}

