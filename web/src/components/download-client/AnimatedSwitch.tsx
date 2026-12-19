import { motion } from 'motion/react';

interface AnimatedSwitchProps {
  checked: boolean;
  onChange: (next: boolean) => void;
  tone?: 'sky' | 'amber';
  ariaLabel?: string;
}

export function AnimatedSwitch({
  checked,
  onChange,
  tone = 'sky',
  ariaLabel,
}: AnimatedSwitchProps) {
  const activeBg =
    tone === 'amber'
      ? 'bg-amber-500 border-amber-500/40'
      : 'bg-sky-500 border-sky-500/40';
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={ariaLabel}
      onClick={() => onChange(!checked)}
      className={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full border p-0.5 transition-colors duration-200 focus:outline-none focus:ring-2 focus:ring-sky-500/30 ${
        checked
          ? activeBg
          : 'border-slate-900/15 bg-slate-900/12 dark:border-white/15 dark:bg-white/12'
      }`}
    >
      <motion.span
        layout
        transition={{ type: 'spring', stiffness: 540, damping: 32, mass: 0.7 }}
        className={`h-3.5 w-3.5 rounded-full bg-white shadow-sm ${
          checked ? 'ml-auto' : 'ml-0'
        }`}
      />
    </button>
  );
}
