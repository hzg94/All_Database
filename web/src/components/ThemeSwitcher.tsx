import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion } from 'motion/react';
import { Check, Monitor, Moon, RotateCcw, Sun } from 'lucide-react';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { ACCENT_THEMES, useTheme } from '@/hooks/useTheme';
import { useI18n } from '@/i18n/context';
import type { AccentTheme, ThemeMode } from '@/types';

const ACCENT_EN_NAMES: Record<AccentTheme, string> = {
  sky: 'Sky Cyan',
  indigo: 'Indigo Glass',
  violet: 'Nebula Violet',
  emerald: 'Jade Emerald',
  amber: 'Warm Amber',
  rose: 'Coral Rose',
};

interface ThemeSwitcherProps {
  compact?: boolean;
}

export function ThemeSwitcher({ compact = false }: ThemeSwitcherProps) {
  const {
    mode,
    isDark,
    accent,
    setMode,
    setAccent,
    toggleNightMode,
    resetTheme,
  } = useTheme();
  const { locale, tr } = useI18n();
  const [open, setOpen] = useState(false);
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const popoverRef = useRef<HTMLDivElement | null>(null);
  const [bindModeTabs, modeRect, modeAnimate] = useSlidingIndicator(mode);

  const modeItems: Array<{
    id: ThemeMode;
    label: string;
    icon: typeof Sun;
  }> = [
    { id: 'light', label: tr('浅色', 'Light'), icon: Sun },
    { id: 'dark', label: tr('夜间', 'Dark'), icon: Moon },
    { id: 'system', label: tr('系统', 'Auto'), icon: Monitor },
  ];

  const getAccentLabel = (id: AccentTheme, zhName: string) =>
    locale === 'en-US' ? ACCENT_EN_NAMES[id] ?? zhName : tr(zhName, zhName);

  const activeAccentMeta =
    ACCENT_THEMES.find((t) => t.id === accent) ?? ACCENT_THEMES[0];
  const activeAccentLabel = getAccentLabel(
    activeAccentMeta.id,
    activeAccentMeta.name
  );

  const updatePosition = useCallback(() => {
    const trigger = triggerRef.current;
    if (!trigger) return;
    const rect = trigger.getBoundingClientRect();
    const width = 276;
    let left = rect.right - width;
    left = Math.max(12, Math.min(left, window.innerWidth - width - 12));
    const top = rect.bottom + 10;
    setPos({ top, left });
  }, []);

  useLayoutEffect(() => {
    if (!open) return;
    updatePosition();
  }, [open, updatePosition]);

  useEffect(() => {
    if (!open) return;

    const handlePointerDown = (e: PointerEvent) => {
      const target = e.target as Node;
      if (
        triggerRef.current?.contains(target) ||
        popoverRef.current?.contains(target)
      ) {
        return;
      }
      setOpen(false);
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false);
        triggerRef.current?.focus();
      }
    };

    window.addEventListener('pointerdown', handlePointerDown, true);
    window.addEventListener('keydown', handleKeyDown, true);
    window.addEventListener('resize', updatePosition);
    window.addEventListener('scroll', updatePosition, true);

    return () => {
      window.removeEventListener('pointerdown', handlePointerDown, true);
      window.removeEventListener('keydown', handleKeyDown, true);
      window.removeEventListener('resize', updatePosition);
      window.removeEventListener('scroll', updatePosition, true);
    };
  }, [open, updatePosition]);

  return (
    <div className="inline-flex items-center gap-1.5">
      <button
        type="button"
        onClick={toggleNightMode}
        aria-label={
          isDark
            ? tr('切换至浅色模式', 'Switch to light mode')
            : tr('切换至夜间模式', 'Switch to dark mode')
        }
        title={
          isDark
            ? tr('当前：夜间模式（点击切换浅色）', 'Dark mode active (click for light)')
            : tr('当前：浅色模式（点击开启夜间模式）', 'Light mode active (click for dark)')
        }
        className="glass-control relative rounded-full p-2 text-slate-600 hover:text-slate-900 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-500"
      >
        <AnimatePresence mode="wait" initial={false}>
          {isDark ? (
            <motion.span
              key="moon-icon"
              initial={{ rotate: -45, opacity: 0, scale: 0.75 }}
              animate={{ rotate: 0, opacity: 1, scale: 1 }}
              exit={{ rotate: 45, opacity: 0, scale: 0.75 }}
              transition={{ duration: 0.16, ease: 'easeOut' }}
              className="block text-sky-500"
            >
              <Moon className="h-4 w-4" aria-hidden="true" />
            </motion.span>
          ) : (
            <motion.span
              key="sun-icon"
              initial={{ rotate: 45, opacity: 0, scale: 0.75 }}
              animate={{ rotate: 0, opacity: 1, scale: 1 }}
              exit={{ rotate: -45, opacity: 0, scale: 0.75 }}
              transition={{ duration: 0.16, ease: 'easeOut' }}
              className="block text-amber-500"
            >
              <Sun className="h-4 w-4" aria-hidden="true" />
            </motion.span>
          )}
        </AnimatePresence>
      </button>

      <button
        ref={triggerRef}
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        aria-haspopup="dialog"
        aria-label={tr('打开主题与外观面板', 'Open theme studio')}
        title={`${tr('主题配色', 'Accent')}: ${activeAccentLabel}`}
        className={`glass-control inline-flex items-center gap-1.5 rounded-full ${
          compact ? 'p-2' : 'px-2.5 py-2 sm:px-3'
        } text-xs font-medium text-slate-700 hover:text-slate-900 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-500`}
      >
        <span
          aria-hidden="true"
          className="h-3.5 w-3.5 rounded-full shrink-0 shadow-xs ring-1 ring-black/10 dark:ring-white/20"
          style={{
            background: `linear-gradient(135deg, ${activeAccentMeta.secondaryHex} 0%, ${activeAccentMeta.primaryHex} 100%)`,
          }}
        />
        {!compact && (
          <span className="hidden sm:inline whitespace-nowrap">
            {tr('主题', 'Theme')}
          </span>
        )}
      </button>

      {typeof document !== 'undefined' &&
        createPortal(
          <AnimatePresence>
            {open && pos && (
              <motion.div
                ref={popoverRef}
                role="dialog"
                aria-label={tr('外观模式与主题配色', 'Appearance & Accent Theme')}
                initial={{ opacity: 0, y: -8, scale: 0.96 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: -6, scale: 0.96 }}
                transition={{
                  type: 'spring',
                  stiffness: 430,
                  damping: 32,
                  mass: 0.78,
                }}
                style={{
                  position: 'fixed',
                  top: pos.top,
                  left: pos.left,
                  width: 276,
                }}
                className="glass-popover z-[90] rounded-2xl p-3.5 space-y-3.5"
              >
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold text-slate-900">
                    {tr('外观与主题', 'Appearance & Theme')}
                  </span>
                  {(mode !== 'system' || accent !== 'sky') && (
                    <button
                      type="button"
                      onClick={resetTheme}
                      className="inline-flex items-center gap-1 text-[11px] text-slate-500 hover:text-slate-900 transition-colors"
                    >
                      <RotateCcw className="h-3 w-3" />
                      {tr('默认', 'Reset')}
                    </button>
                  )}
                </div>

                <div className="space-y-1.5">
                  <p className="text-[11px] font-medium text-slate-500">
                    {tr('外观模式', 'Color Mode')}
                  </p>
                  <div
                    ref={bindModeTabs}
                    role="radiogroup"
                    aria-label={tr('外观模式', 'Color Mode')}
                    className="glass-control relative grid grid-cols-3 gap-1 rounded-xl p-1"
                  >
                    {modeRect.ready && (
                      <motion.div
                        aria-hidden="true"
                        initial={false}
                        animate={{ x: modeRect.left, width: modeRect.width }}
                        transition={
                          modeAnimate
                            ? {
                                type: 'spring',
                                stiffness: 420,
                                damping: 32,
                                mass: 0.78,
                              }
                            : { duration: 0 }
                        }
                        className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-lg"
                      />
                    )}
                    {modeItems.map((item) => {
                      const Icon = item.icon;
                      const active = mode === item.id;
                      return (
                        <button
                          key={item.id}
                          data-indicator-key={item.id}
                          type="button"
                          role="radio"
                          aria-checked={active}
                          onClick={() => setMode(item.id)}
                          className={`relative z-10 inline-flex items-center justify-center gap-1.5 rounded-lg py-1.5 text-xs transition-colors ${
                            active
                              ? 'text-sky-700 font-semibold'
                              : 'text-slate-600 hover:text-slate-900'
                          }`}
                        >
                          <Icon className="h-3.5 w-3.5" aria-hidden="true" />
                          <span>{item.label}</span>
                        </button>
                      );
                    })}
                  </div>
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-center justify-between">
                    <p className="text-[11px] font-medium text-slate-500">
                      {tr('液态玻璃主题色', 'Liquid Glass Accent')}
                    </p>
                    <span className="text-[11px] font-medium text-sky-700">
                      {activeAccentLabel}
                    </span>
                  </div>
                  <div
                    role="radiogroup"
                    aria-label={tr('液态玻璃主题色', 'Liquid Glass Accent')}
                    className="grid grid-cols-2 gap-1.5"
                  >
                    {ACCENT_THEMES.map((item) => {
                      const selected = accent === item.id;
                      return (
                        <button
                          key={item.id}
                          type="button"
                          role="radio"
                          aria-checked={selected}
                          onClick={() => setAccent(item.id)}
                          className={`flex items-center justify-between gap-2 rounded-xl px-2.5 py-2 text-left text-xs transition-all ${
                            selected
                              ? 'glass-nav-active text-sky-700 font-semibold'
                              : 'text-slate-700 hover:bg-slate-900/[0.05] hover:text-slate-900'
                          }`}
                        >
                          <span className="flex items-center gap-2 min-w-0">
                            <span
                              aria-hidden="true"
                              className="h-3.5 w-3.5 rounded-full shrink-0 ring-1 ring-black/10 dark:ring-white/20"
                              style={{
                                background: `linear-gradient(135deg, ${item.secondaryHex} 0%, ${item.primaryHex} 100%)`,
                              }}
                            />
                            <span className="truncate">
                              {getAccentLabel(item.id, item.name)}
                            </span>
                          </span>
                          {selected && (
                            <Check
                              className="h-3.5 w-3.5 shrink-0 text-sky-600"
                              aria-hidden="true"
                            />
                          )}
                        </button>
                      );
                    })}
                  </div>
                </div>
              </motion.div>
            )}
          </AnimatePresence>,
          document.body
        )}
    </div>
  );
}
