import { useCallback, useLayoutEffect, useState } from 'react';

export interface IndicatorRect {
  left: number;
  top: number;
  width: number;
  height: number;
  ready: boolean;
}

interface IndicatorState {
  rect: IndicatorRect;
  shouldAnimate: boolean;
}

const INITIAL_STATE: IndicatorState = {
  rect: { left: 0, top: 0, width: 0, height: 0, ready: false },
  shouldAnimate: false,
};

export function useSlidingIndicator(activeKey: string) {
  const [container, setContainer] = useState<HTMLDivElement | null>(null);
  const [state, setState] = useState<IndicatorState>(INITIAL_STATE);

  const bindContainer = useCallback((node: HTMLDivElement | null) => {
    setContainer(node);
  }, []);

  useLayoutEffect(() => {
    if (!container) return;

    const measure = () => {
      const target = Array.from(
        container.querySelectorAll<HTMLElement>('[data-indicator-key]')
      ).find((el) => el.dataset.indicatorKey === activeKey);

      if (!target) return;

      const next: IndicatorRect = {
        left: target.offsetLeft,
        top: target.offsetTop,
        width: target.offsetWidth,
        height: target.offsetHeight,
        ready: true,
      };

      setState((prev) => {
        const unchanged =
          prev.rect.ready &&
          prev.rect.left === next.left &&
          prev.rect.top === next.top &&
          prev.rect.width === next.width &&
          prev.rect.height === next.height;
        if (unchanged) return prev;
        return {
          rect: next,
          shouldAnimate: prev.rect.ready,
        };
      });
    };

    const rafId = window.requestAnimationFrame(measure);
    const observer =
      typeof ResizeObserver !== 'undefined'
        ? new ResizeObserver(measure)
        : null;
    observer?.observe(container);

    return () => {
      window.cancelAnimationFrame(rafId);
      observer?.disconnect();
    };
  }, [container, activeKey]);

  return [bindContainer, state.rect, state.shouldAnimate] as const;
}
