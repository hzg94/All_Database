import { useEffect } from 'react';
import { getStoredToken, normalizeAIScanJob } from '@/api/client';
import type { AIScanJob, QueueItem } from '@/types';

interface SSEHandlers {
  enabled: boolean;
  onQueueProgress: (queue: QueueItem[]) => void;
  onWorkspaceUpdated: () => void;
  onAIScanProgress?: (job: AIScanJob | null) => void;
}

export function useEventStream({
  enabled,
  onQueueProgress,
  onWorkspaceUpdated,
  onAIScanProgress,
}: SSEHandlers) {
  useEffect(() => {
    if (!enabled) return;
    const token = getStoredToken();
    const url = token
      ? `/api/v3/events?token=${encodeURIComponent(token)}`
      : '/api/v3/events';

    const es = new EventSource(url, { withCredentials: true });
    es.onmessage = (evt) => {
      try {
        const parsed = JSON.parse(evt.data);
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

    return () => {
      es.close();
    };
  }, [enabled, onQueueProgress, onWorkspaceUpdated, onAIScanProgress]);
}
