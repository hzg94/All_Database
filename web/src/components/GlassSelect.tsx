import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion } from 'motion/react';
import { Check, ChevronDown } from 'lucide-react';

export interface GlassSelectOption {
  value: string;
  label: string;
}

interface GlassSelectProps {
  value: string;
  onChange: (value: string) => void;
  options: GlassSelectOption[];
  ariaLabel?: string;
  className?: string;
  menuClassName?: string;
  size?: 'sm' | 'md';
  mono?: boolean;
  align?: 'left' | 'right';
}

interface MenuPosition {
  top: number;
  left: number;
  width: number;
  openUpward: boolean;
}

export function GlassSelect({
  value,
  onChange,
  options,
  ariaLabel,
  className = '',
  menuClassName = '',
  size = 'md',
  mono = false,
  align = 'left',
}: GlassSelectProps) {
  const [open, setOpen] = useState(false);
  const [highlightedIndex, setHighlightedIndex] = useState(() =>
    Math.max(
      0,
      options.findIndex((o) => o.value === value)
    )
  );
  const [pos, setPos] = useState<MenuPosition | null>(null);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const listboxId = useId();

  const selectedOption =
    options.find((o) => o.value === value) ?? options[0] ?? null;

  const updatePosition = useCallback(() => {
    const trigger = triggerRef.current;
    if (!trigger) return;
    const rect = trigger.getBoundingClientRect();
    const minMenuWidth = Math.max(rect.width, 156);
    const estimatedHeight = Math.min(options.length * 36 + 14, 280);
    const spaceBelow = window.innerHeight - rect.bottom;
    const openUpward = spaceBelow < estimatedHeight + 16 && rect.top > estimatedHeight;

    let left = align === 'right' ? rect.right - minMenuWidth : rect.left;
    const maxLeft = window.innerWidth - minMenuWidth - 12;
    left = Math.max(12, Math.min(left, maxLeft));

    const top = openUpward
      ? Math.max(12, rect.top - estimatedHeight - 8)
      : rect.bottom + 8;

    setPos({
      top,
      left,
      width: minMenuWidth,
      openUpward,
    });
  }, [align, options.length]);

  useLayoutEffect(() => {
    if (!open) return;
    updatePosition();
  }, [open, updatePosition]);

  useEffect(() => {
    if (!open) return;

    const handlePointerDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (
        triggerRef.current?.contains(target) ||
        menuRef.current?.contains(target)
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
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        setHighlightedIndex((prev) => (prev + 1) % options.length);
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setHighlightedIndex(
          (prev) => (prev - 1 + options.length) % options.length
        );
      } else if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        const opt = options[highlightedIndex];
        if (opt) {
          onChange(opt.value);
          setOpen(false);
          triggerRef.current?.focus();
        }
      } else if (e.key === 'Tab') {
        setOpen(false);
      }
    };

    const handleReposition = () => updatePosition();

    window.addEventListener('mousedown', handlePointerDown, true);
    window.addEventListener('keydown', handleKeyDown, true);
    window.addEventListener('resize', handleReposition);
    window.addEventListener('scroll', handleReposition, true);

    return () => {
      window.removeEventListener('mousedown', handlePointerDown, true);
      window.removeEventListener('keydown', handleKeyDown, true);
      window.removeEventListener('resize', handleReposition);
      window.removeEventListener('scroll', handleReposition, true);
    };
  }, [open, options, highlightedIndex, onChange, updatePosition]);

  const handleToggle = () => {
    setOpen((prev) => {
      const next = !prev;
      if (next) {
        const idx = options.findIndex((o) => o.value === value);
        setHighlightedIndex(idx >= 0 ? idx : 0);
      }
      return next;
    });
  };

  const sizeClasses =
    size === 'sm'
      ? 'rounded-lg px-2.5 py-1.5 text-xs gap-2'
      : 'rounded-xl px-3 py-2 text-sm gap-2.5';

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        role="combobox"
        aria-label={ariaLabel}
        aria-expanded={open}
        aria-haspopup="listbox"
        aria-controls={open ? listboxId : undefined}
        onClick={handleToggle}
        className={`glass-control inline-flex items-center justify-between text-left text-slate-900 transition-all hover:bg-white dark:hover:bg-white/[0.08] focus:border-sky-500/70 focus:outline-none focus:ring-2 focus:ring-sky-500/20 ${sizeClasses} ${
          mono ? 'font-mono' : ''
        } ${open ? 'border-sky-500/50 ring-2 ring-sky-500/15' : ''} ${className}`}
      >
        <span className="truncate">{selectedOption?.label ?? ''}</span>
        <ChevronDown
          className={`h-3.5 w-3.5 shrink-0 text-slate-500 transition-transform duration-200 ${
            open ? 'rotate-180 text-sky-600' : ''
          }`}
          aria-hidden="true"
        />
      </button>

      {typeof document !== 'undefined' &&
        createPortal(
          <AnimatePresence>
            {open && pos && (
              <motion.div
                ref={menuRef}
                id={listboxId}
                role="listbox"
                aria-label={ariaLabel}
                initial={{
                  opacity: 0,
                  y: pos.openUpward ? 10 : -10,
                  scale: 0.96,
                }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{
                  opacity: 0,
                  y: pos.openUpward ? 8 : -8,
                  scale: 0.96,
                }}
                transition={{
                  type: 'spring',
                  stiffness: 440,
                  damping: 32,
                  mass: 0.75,
                }}
                style={{
                  position: 'fixed',
                  top: pos.top,
                  left: pos.left,
                  width: pos.width,
                  transformOrigin: pos.openUpward ? 'bottom center' : 'top center',
                }}
                className={`glass-popover z-[80] max-h-[280px] overflow-y-auto rounded-2xl p-1.5 ${menuClassName}`}
              >
                {options.map((opt, index) => {
                  const isSelected = opt.value === value;
                  const isHighlighted = index === highlightedIndex;
                  return (
                    <button
                      key={opt.value}
                      type="button"
                      role="option"
                      aria-selected={isSelected}
                      onMouseEnter={() => setHighlightedIndex(index)}
                      onClick={() => {
                        onChange(opt.value);
                        setOpen(false);
                        triggerRef.current?.focus();
                      }}
                      className={`w-full flex items-center justify-between gap-2.5 rounded-xl px-3 py-2 text-left text-xs transition-colors ${
                        mono ? 'font-mono' : ''
                      } ${
                        isSelected
                          ? 'glass-nav-active text-sky-700 font-semibold'
                          : isHighlighted
                            ? 'bg-slate-900/[0.06] text-slate-900 font-medium'
                            : 'text-slate-700 hover:bg-slate-900/[0.05] hover:text-slate-900'
                      }`}
                    >
                      <span className="truncate">{opt.label}</span>
                      {isSelected && (
                        <Check
                          className="h-3.5 w-3.5 shrink-0 text-sky-600"
                          aria-hidden="true"
                        />
                      )}
                    </button>
                  );
                })}
              </motion.div>
            )}
          </AnimatePresence>,
          document.body
        )}
    </>
  );
}
