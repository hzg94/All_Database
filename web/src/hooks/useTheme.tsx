import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import type { AccentTheme, ThemeMode, UserProfile } from '@/types';

const STORAGE_MODE_KEY = 'jumai-theme-mode';
const STORAGE_ACCENT_KEY = 'jumai-theme-accent';

export interface AccentThemeMeta {
  id: AccentTheme;
  name: string;
  description: string;
  primaryHex: string;
  secondaryHex: string;
}

export const ACCENT_THEMES: AccentThemeMeta[] = [
  {
    id: 'sky',
    name: '晴空青蓝',
    description: '剧脉经典高透光青蓝液态玻璃',
    primaryHex: '#0ea5e9',
    secondaryHex: '#38bdf8',
  },
  {
    id: 'indigo',
    name: '深空靛蓝',
    description: '沉稳冷冽的深空轨道光学靛蓝',
    primaryHex: '#6366f1',
    secondaryHex: '#818cf8',
  },
  {
    id: 'violet',
    name: '极光紫晶',
    description: '富有层次感的霓虹极光紫罗兰',
    primaryHex: '#8b5cf6',
    secondaryHex: '#c084fc',
  },
  {
    id: 'emerald',
    name: '翡翠流光',
    description: '清爽通透的森林翡翠绿意配色',
    primaryHex: '#10b981',
    secondaryHex: '#34d399',
  },
  {
    id: 'amber',
    name: '琥珀暖金',
    description: '胶片放映室质感的暖金琥珀光效',
    primaryHex: '#d97706',
    secondaryHex: '#fbbf24',
  },
  {
    id: 'rose',
    name: '霓虹绯红',
    description: '鲜明灵动的剧院绯红视觉焦点',
    primaryHex: '#f43f5e',
    secondaryHex: '#fb7185',
  },
];

const VALID_MODES = new Set<ThemeMode>(['light', 'dark', 'system']);
const VALID_ACCENTS = new Set<AccentTheme>([
  'sky',
  'indigo',
  'violet',
  'emerald',
  'amber',
  'rose',
]);

function isValidMode(val: unknown): val is ThemeMode {
  return typeof val === 'string' && VALID_MODES.has(val as ThemeMode);
}

function isValidAccent(val: unknown): val is AccentTheme {
  return typeof val === 'string' && VALID_ACCENTS.has(val as AccentTheme);
}

function readStoredMode(): ThemeMode {
  try {
    const raw = window.localStorage.getItem(STORAGE_MODE_KEY);
    if (isValidMode(raw)) return raw;
  } catch {
    // ignore restricted storage
  }
  return 'system';
}

function readStoredAccent(): AccentTheme {
  try {
    const raw = window.localStorage.getItem(STORAGE_ACCENT_KEY);
    if (isValidAccent(raw)) return raw;
  } catch {
    // ignore restricted storage
  }
  return 'sky';
}

function getSystemPrefersDark(): boolean {
  if (typeof window === 'undefined' || !window.matchMedia) return false;
  return window.matchMedia('(prefers-color-scheme: dark)').matches;
}

function applyThemeToDocument(resolvedMode: 'light' | 'dark', accent: AccentTheme) {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  const isDark = resolvedMode === 'dark';
  root.classList.toggle('dark', isDark);
  root.dataset.theme = resolvedMode;
  root.dataset.accent = accent;
  root.style.colorScheme = resolvedMode;
}

interface ThemeContextValue {
  mode: ThemeMode;
  resolvedMode: 'light' | 'dark';
  isDark: boolean;
  accent: AccentTheme;
  setMode: (next: ThemeMode) => void;
  setAccent: (next: AccentTheme) => void;
  toggleNightMode: () => void;
  resetTheme: () => void;
  syncFromUser: (user: UserProfile | null) => void;
}

const ThemeContext = createContext<ThemeContextValue | null>(null);

interface ThemeProviderProps {
  children: ReactNode;
  onPersist?: (prefs: {
    themeMode?: ThemeMode;
    accentTheme?: AccentTheme;
  }) => void;
}

export function ThemeProvider({ children, onPersist }: ThemeProviderProps) {
  const [mode, setModeState] = useState<ThemeMode>(() =>
    typeof window !== 'undefined' ? readStoredMode() : 'system'
  );
  const [accent, setAccentState] = useState<AccentTheme>(() =>
    typeof window !== 'undefined' ? readStoredAccent() : 'sky'
  );
  const [systemDark, setSystemDark] = useState<boolean>(() =>
    getSystemPrefersDark()
  );
  const syncedUserIdRef = useRef<string | null>(null);

  useEffect(() => {
    if (typeof window === 'undefined' || !window.matchMedia) return;
    const mql = window.matchMedia('(prefers-color-scheme: dark)');
    const handleChange = (e: MediaQueryListEvent) => {
      setSystemDark(e.matches);
    };
    setSystemDark(mql.matches);
    if (typeof mql.addEventListener === 'function') {
      mql.addEventListener('change', handleChange);
      return () => mql.removeEventListener('change', handleChange);
    }
    mql.addListener?.(handleChange);
    return () => mql.removeListener?.(handleChange);
  }, []);

  const resolvedMode: 'light' | 'dark' =
    mode === 'system' ? (systemDark ? 'dark' : 'light') : mode;

  useEffect(() => {
    applyThemeToDocument(resolvedMode, accent);
  }, [resolvedMode, accent]);

  const persistLocal = (nextMode: ThemeMode, nextAccent: AccentTheme) => {
    try {
      window.localStorage.setItem(STORAGE_MODE_KEY, nextMode);
      window.localStorage.setItem(STORAGE_ACCENT_KEY, nextAccent);
    } catch {
      // ignore storage errors
    }
  };

  const setMode = useCallback(
    (next: ThemeMode) => {
      setModeState(next);
      persistLocal(next, accent);
      onPersist?.({ themeMode: next });
    },
    [accent, onPersist]
  );

  const setAccent = useCallback(
    (next: AccentTheme) => {
      setAccentState(next);
      persistLocal(mode, next);
      onPersist?.({ accentTheme: next });
    },
    [mode, onPersist]
  );

  const toggleNightMode = useCallback(() => {
    const next: ThemeMode = resolvedMode === 'dark' ? 'light' : 'dark';
    setModeState(next);
    persistLocal(next, accent);
    onPersist?.({ themeMode: next });
  }, [accent, onPersist, resolvedMode]);

  const resetTheme = useCallback(() => {
    setModeState('system');
    setAccentState('sky');
    persistLocal('system', 'sky');
    onPersist?.({ themeMode: 'system', accentTheme: 'sky' });
  }, [onPersist]);

  const syncFromUser = useCallback((user: UserProfile | null) => {
    if (!user) {
      syncedUserIdRef.current = null;
      return;
    }
    if (syncedUserIdRef.current === user.id) return;
    syncedUserIdRef.current = user.id;

    // Only adopt user profile theme on initial login if local storage wasn't explicitly customized,
    // or if the profile carries an explicit non-default preference saved on the account.
    let hasLocalMode = false;
    let hasLocalAccent = false;
    try {
      hasLocalMode = Boolean(window.localStorage.getItem(STORAGE_MODE_KEY));
      hasLocalAccent = Boolean(window.localStorage.getItem(STORAGE_ACCENT_KEY));
    } catch {
      // ignore
    }

    const nextMode =
      isValidMode(user.themeMode) && (!hasLocalMode || user.themeMode !== 'system')
        ? user.themeMode
        : readStoredMode();
    const nextAccent =
      isValidAccent(user.accentTheme) && (!hasLocalAccent || user.accentTheme !== 'sky')
        ? user.accentTheme
        : readStoredAccent();

    setModeState(nextMode);
    setAccentState(nextAccent);
    persistLocal(nextMode, nextAccent);
  }, []);

  const value = useMemo<ThemeContextValue>(
    () => ({
      mode,
      resolvedMode,
      isDark: resolvedMode === 'dark',
      accent,
      setMode,
      setAccent,
      toggleNightMode,
      resetTheme,
      syncFromUser,
    }),
    [
      accent,
      mode,
      resetTheme,
      resolvedMode,
      setAccent,
      setMode,
      syncFromUser,
      toggleNightMode,
    ]
  );

  return (
    <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
  );
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) {
    throw new Error('useTheme must be used within a ThemeProvider');
  }
  return ctx;
}
