import { useEffect } from 'react';

const GLASS_SURFACE_SELECTOR = [
  '.glass-cta',
  'button.glass-control',
  'a.glass-control',
  '.glass-nav-active',
  '.glass-popover',
  '.glass-modal',
  '.glass-panel',
].join(', ');

/**
 * Attaches a single passive, rAF-throttled pointer listener to update
 * element-local `--glass-x` and `--glass-y` CSS custom properties for
 * Apple Liquid Glass specular surface & bevel refraction without React re-renders.
 */
export function useLiquidGlassHighlight() {
  useEffect(() => {
    if (typeof window === 'undefined') return;

    const reducedMotionQuery = window.matchMedia?.(
      '(prefers-reduced-motion: reduce)'
    );
    const coarsePointerQuery = window.matchMedia?.('(pointer: coarse)');
    if (reducedMotionQuery?.matches || coarsePointerQuery?.matches) {
      return;
    }

    let activeEl: HTMLElement | null = null;
    let rafId = 0;
    let lastClientX = 0;
    let lastClientY = 0;
    let pendingTarget: EventTarget | null = null;

    const clearElement = (el: HTMLElement | null) => {
      if (!el) return;
      el.style.removeProperty('--glass-x');
      el.style.removeProperty('--glass-y');
      el.style.removeProperty('--glass-hover');
    };

    const flush = () => {
      rafId = 0;
      const node = pendingTarget instanceof Element ? pendingTarget : null;
      const matched = node?.closest<HTMLElement>(GLASS_SURFACE_SELECTOR) ?? null;

      if (activeEl && activeEl !== matched) {
        clearElement(activeEl);
      }
      activeEl = matched;

      if (!matched) return;

      const rect = matched.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return;

      const x = Math.round(lastClientX - rect.left);
      const y = Math.round(lastClientY - rect.top);
      matched.style.setProperty('--glass-x', `${x}px`);
      matched.style.setProperty('--glass-y', `${y}px`);
      matched.style.setProperty('--glass-hover', '1');
    };

    const handlePointerMove = (e: PointerEvent) => {
      lastClientX = e.clientX;
      lastClientY = e.clientY;
      pendingTarget = e.target;
      if (!rafId) {
        rafId = window.requestAnimationFrame(flush);
      }
    };

    const handlePointerLeaveWindow = () => {
      if (rafId) {
        window.cancelAnimationFrame(rafId);
        rafId = 0;
      }
      clearElement(activeEl);
      activeEl = null;
    };

    window.addEventListener('pointermove', handlePointerMove, { passive: true });
    document.addEventListener('mouseleave', handlePointerLeaveWindow, {
      passive: true,
    });

    return () => {
      if (rafId) {
        window.cancelAnimationFrame(rafId);
      }
      clearElement(activeEl);
      window.removeEventListener('pointermove', handlePointerMove);
      document.removeEventListener('mouseleave', handlePointerLeaveWindow);
    };
  }, []);
}
