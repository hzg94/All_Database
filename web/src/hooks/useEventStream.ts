import { useEffect } from 'react';
import { getStoredToken, normalizeAIScanJob } from '@/api/client';
import type { AIScanJob, QueueItem } from '@/types';

interface SSEHandlers {
  enabled: boolean;
  onQueueProgress: (queue: QueueItem[]) => void;
  onWorkspaceUpdated: () => void;
  onAIScanProgress?: (job: AIScanJob | null) => void;
  onConnectionChange?: (connected: boolean) => void;
}

export function useEventStream({
  enabled,
  onQueueProgress,
  onWorkspaceUpdated,
  onAIScanProgress,
  onConnectionChange,
}: SSEHandlers) {
  useEffect(() => {
    if (!enabled) {
      onConnectionChange?.(false);
      return;
    }

    let disposed = false;
    let openedWithCookie = false;
    let activeSource: EventSource | null = null;

    const connect = (useQueryTokenFallback: boolean) => {
      if (disposed) return;
      const token = useQueryTokenFallback ? getStoredToken() : '';
      const url = token
        ? `/api/v3/events?token=${encodeURIComponent(token)}`
        : '/api/v3/events';

      const es = new EventSource(url, { withCredentials: true });
      activeSource = es;

      es.onopen = () => {
        if (!useQueryTokenFallback) {
          openedWithCookie = true;
        }
        onConnectionChange?.(true);
      };

      es.onmessage = (evt) => {
        try {
          const parsed = JSON.parse(evt.data);
          if (parsed.type === 'connected') {
            onConnectionChange?.(true);
            return;
          }
          if (parsed.type === 'queue_progress' && Array.isArray(parsed.payload)) {
            onQueueProgress(parsed.payload as QueueItem[]);
          } else if (parsed.type === 'workspace_updated') {
            onWorkspaceUpdated();
          } else if (parsed.type === 'ai_scan_progress') {
            onAIScanProgress?.(
              normalizeAIScanJob(parsed.payload as AIScanJob | null | undefined)
            );
          }
        } catch {
          // ignore malformed heartbeat frames
        }
      };

      es.onerror = () => {
        onConnectionChange?.(false);
        // Fall back to query token only if cross-origin dev proxy dropped session cookie before opening
        if (!useQueryTokenFallback && !openedWithCookie && getStoredToken()) {
          es.close();
          connect(true);
        }
      };
    };

    connect(false);

    return () => {
      disposed = true;
      onConnectionChange?.(false);
      activeSource?.close();
    };
  }, [
    enabled,
    onQueueProgress,
    onWorkspaceUpdated,
    onAIScanProgress,
    onConnectionChange,
  ]);
}
