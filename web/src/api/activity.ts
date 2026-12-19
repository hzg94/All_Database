import type {
  BootstrapPayload,
  IndexerQueryDiag,
  QualityTier,
  ReleaseCandidate,
} from '@/types';
import { request } from './http';

export const activityApi = {
  listReleases: (seriesId: string, episodeId: string, q?: string) => {
    const qs = new URLSearchParams();
    qs.set('seriesId', seriesId);
    qs.set('episodeId', episodeId);
    if (q !== undefined && q.trim() !== '') {
      qs.set('q', q.trim());
    }
    return request<{
      ok: boolean;
      query?: string;
      releases: ReleaseCandidate[];
      diagnostics?: IndexerQueryDiag[];
    }>(`/api/v3/releases?${qs.toString()}`);
  },

  grabRelease: (seriesId: string, episodeId: string, release: ReleaseCandidate) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      '/api/v3/releases/grab',
      {
        method: 'POST',
        body: JSON.stringify({ seriesId, episodeId, release }),
      }
    ),

  autoSearchEpisode: (seriesId: string, episodeId: string) =>
    request<{
      ok: boolean;
      grabbed: boolean;
      releaseTitle?: string;
      bootstrap: BootstrapPayload;
    }>('/api/v3/search/episode', {
      method: 'POST',
      body: JSON.stringify({ seriesId, episodeId }),
    }),

  searchSeriesMissing: (seriesId: string) =>
    request<{ ok: boolean; queuedCount: number; bootstrap: BootstrapPayload }>(
      `/api/v3/search/series/${encodeURIComponent(seriesId)}/missing`,
      { method: 'POST' }
    ),

  searchAllMissing: () =>
    request<{ ok: boolean; queuedCount: number; bootstrap: BootstrapPayload }>(
      '/api/v3/search/missing',
      { method: 'POST' }
    ),

  searchAllCutoff: () =>
    request<{ ok: boolean; queuedCount: number; bootstrap: BootstrapPayload }>(
      '/api/v3/search/cutoff',
      { method: 'POST' }
    ),

  toggleQueuePause: (id: string) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/queue/${encodeURIComponent(id)}/pause`,
      { method: 'POST' }
    ),

  syncQueue: () =>
    request<{
      ok: boolean;
      syncedCount: number;
      importedCount: number;
      bootstrap: BootstrapPayload;
    }>('/api/v3/queue/sync', { method: 'POST' }),

  completeQueueImport: (id: string, removeSource?: boolean) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/queue/${encodeURIComponent(id)}/import${
        removeSource !== undefined ? `?removeSource=${removeSource}` : ''
      }`,
      { method: 'POST' }
    ),

  removeQueue: (id: string, blocklist: boolean, deleteFiles?: boolean) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/queue/${encodeURIComponent(id)}?blocklist=${blocklist}${
        deleteFiles !== undefined ? `&deleteFiles=${deleteFiles}` : ''
      }`,
      { method: 'DELETE' }
    ),

  clearHistory: () =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>('/api/v3/history', {
      method: 'DELETE',
    }),

  addBlocklistItem: (payload: {
    sourceTitle: string;
    indexer: string;
    reason: string;
    quality: QualityTier;
  }) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>('/api/v3/blocklist', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  removeBlocklistItem: (id: string) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/blocklist/${encodeURIComponent(id)}`,
      { method: 'DELETE' }
    ),

  clearBlocklist: () =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>('/api/v3/blocklist', {
      method: 'DELETE',
    }),

};
