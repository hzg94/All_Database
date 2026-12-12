import { useEffect, useRef, useState } from 'react';
import { Check, Globe } from 'lucide-react';
import { AnimatePresence, motion } from 'motion/react';
import { type AppLocale, LANGUAGE_OPTIONS, useI18n } from '../i18n/context';

interface LanguageSwitcherProps {
  onPersistLocale?: (nextLocale: AppLocale) => void;
  compact?: boolean;
}

export function LanguageSwitcher({
  onPersistLocale,
  compact = false,
}: LanguageSwitcherProps) {
  const { locale, setLocale, tr } = useI18n();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const handleOutside = (e: PointerEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const handleEsc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('pointerdown', handleOutside);
    document.addEventListener('keydown', handleEsc);
    return () => {
      document.removeEventListener('pointerdown', handleOutside);
      document.removeEventListener('keydown', handleEsc);
    };
  }, [open]);

  const currentOpt =
    LANGUAGE_OPTIONS.find((item) => item.value === locale) ??
    LANGUAGE_OPTIONS[0];

  const handleSelect = (next: AppLocale) => {
    setLocale(next);
    if (next !== locale) {
      onPersistLocale?.(next);
    }
    setOpen(false);
  };

  return (
    <div ref={rootRef} className="relative inline-flex">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        aria-label={tr('切换控制台界面语言', 'Switch console display language')}
        title={tr('切换控制台界面语言', 'Switch console display language')}
        className={`glass-control inline-flex items-center gap-1.5 rounded-full text-xs font-medium text-slate-700 hover:text-slate-900 transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-500 ${
          compact ? 'px-2.5 py-2' : 'px-2.5 py-2 sm:px-3'
        }`}
      >
        <Globe className="w-3.5 h-3.5 text-sky-600 shrink-0" />
        <span className="whitespace-nowrap">
          {compact ? currentOpt.badge : currentOpt.shortLabel}
        </span>
      </button>

      <AnimatePresence>
        {open && (
          <motion.div
            initial={{ opacity: 0, y: 6, scale: 0.97 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: 4, scale: 0.97 }}
            transition={{ duration: 0.16, ease: [0.22, 1, 0.36, 1] }}
            className="absolute right-0 top-full mt-2 w-48 rounded-2xl glass-popover p-2 z-50"
          >
            <div className="px-2 py-1 text-[11px] font-semibold text-slate-500">
              {tr('界面显示语言', 'Display Language')}
            </div>
            <div className="mt-0.5 space-y-0.5">
              {LANGUAGE_OPTIONS.map((opt) => {
                const active = opt.value === locale;
                return (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() => handleSelect(opt.value)}
                    className={`w-full flex items-center justify-between px-2.5 py-2 rounded-xl text-xs transition-colors cursor-pointer ${
                      active
                        ? 'glass-nav-active text-sky-700 font-semibold'
                        : 'text-slate-700 hover:bg-slate-900/[0.05] hover:text-slate-900'
                    }`}
                  >
                    <span className="flex items-center gap-2">
                      <span className="inline-flex items-center justify-center w-6 h-4 rounded bg-slate-900/[0.06] dark:bg-white/[0.08] font-mono text-[10px] font-semibold text-slate-600">
                        {opt.badge}
                      </span>
                      <span>{opt.label}</span>
                    </span>
                    {active && (
                      <Check className="w-3.5 h-3.5 text-sky-600 shrink-0" />
                    )}
                  </button>
                );
              })}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}
