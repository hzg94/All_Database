import type {
  BootstrapPayload,
  CatalogSeriesItem,
  MetadataCacheClearResult,
  MetadataCachePruneResult,
  MetadataCacheStats,
  MetadataCacheWarmResult,
  MetadataConfig,
  MetadataExportResult,
  MetadataSearchResponse,
  MonitorStrategy,
  Series,
  SeriesStatus,
  SeriesType,
} from '@/types';
import { ApiError, getStoredToken, request } from './http';
import { normalizeApiResponse } from './normalizers';

export const seriesApi = {
  getBootstrap: () => request<BootstrapPayload>('/api/v3/bootstrap'),

  searchMetadata: (params: {
    q: string;
    source?: string;
    mediaType?: string;
    refresh?: boolean;
  }) => {
    const qs = new URLSearchParams();
    qs.set('q', params.q);
    if (params.source) qs.set('source', params.source);
    if (params.mediaType) qs.set('mediaType', params.mediaType);
    if (params.refresh) qs.set('refresh', 'true');
    return request<{ ok: boolean; result: MetadataSearchResponse }>(
      `/api/v3/metadata/search?${qs.toString()}`
    );
  },

  trendingMetadata: (params?: {
    source?: string;
    mediaType?: string;
    tag?: string;
    refresh?: boolean;
  }) => {
    const qs = new URLSearchParams();
    if (params?.source) qs.set('source', params.source);
    if (params?.mediaType) qs.set('mediaType', params.mediaType);
    if (params?.tag) qs.set('tag', params.tag);
    if (params?.refresh) qs.set('refresh', 'true');
    const query = qs.toString();
    return request<{ ok: boolean; result: MetadataSearchResponse }>(
      `/api/v3/metadata/trending${query ? `?${query}` : ''}`
    );
  },

  getMetadataDetail: (params: {
    source?: string;
    mediaType?: string;
    tmdbId?: number;
    doubanId?: string;
    bangumiId?: number;
    anilistId?: number;
    mangadexId?: string;
    imdbId?: string;
    refresh?: boolean;
  }) => {
    const qs = new URLSearchParams();
    if (params.source) qs.set('source', params.source);
    if (params.mediaType) qs.set('mediaType', params.mediaType);
    if (params.tmdbId) qs.set('tmdbId', String(params.tmdbId));
    if (params.doubanId) qs.set('doubanId', params.doubanId);
    if (params.bangumiId) qs.set('bangumiId', String(params.bangumiId));
    if (params.anilistId) qs.set('anilistId', String(params.anilistId));
    if (params.mangadexId) qs.set('mangadexId', params.mangadexId);
    if (params.imdbId) qs.set('imdbId', params.imdbId);
    if (params.refresh) qs.set('refresh', 'true');
    return request<{ ok: boolean; item: CatalogSeriesItem }>(
      `/api/v3/metadata/detail?${qs.toString()}`
    );
  },

  getMetadataCacheStats: (entries = true) =>
    request<{ ok: boolean; stats: MetadataCacheStats }>(
      `/api/v3/metadata/cache?entries=${entries ? 'true' : 'false'}`
    ),

  clearMetadataCache: (scope: 'all' | 'data' | 'images' = 'all') =>
    request<{
      ok: boolean;
      result: MetadataCacheClearResult;
      bootstrap: BootstrapPayload;
    }>('/api/v3/metadata/cache/clear', {
      method: 'POST',
      body: JSON.stringify({ scope }),
    }),

  pruneMetadataCache: () =>
    request<{
      ok: boolean;
      result: MetadataCachePruneResult;
      bootstrap: BootstrapPayload;
    }>('/api/v3/metadata/cache/prune', {
      method: 'POST',
    }),

  warmMetadataCache: (includeStills = false) =>
    request<{
      ok: boolean;
      result: MetadataCacheWarmResult;
      bootstrap: BootstrapPayload;
    }>('/api/v3/metadata/cache/warm', {
      method: 'POST',
      body: JSON.stringify({ includeStills }),
    }),

  matchSeriesMetadata: (
    seriesId: string,
    payload: {
      catalogItem: Partial<CatalogSeriesItem>;
      overwriteTitle?: boolean;
    }
  ) =>
    request<{
      ok: boolean;
      series: Series;
      updatedEpisodes: number;
      bootstrap: BootstrapPayload;
    }>(`/api/v3/series/${encodeURIComponent(seriesId)}/match-metadata`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateMetadataConfig: (config: MetadataConfig) =>
    request<{
      ok: boolean;
      metadata: MetadataConfig;
      bootstrap: BootstrapPayload;
    }>('/api/v3/settings/metadata', {
      method: 'PUT',
      body: JSON.stringify(config),
    }),

  testMetadataProvider: (payload: {
    target: 'tmdb' | 'douban' | 'omdb' | 'bangumi' | 'anilist' | 'mangadex' | 'all';
    config?: MetadataConfig;
  }) =>
    request<{ ok: boolean; latencyMs: number; detail: string }>(
      '/api/v3/settings/metadata/test',
      {
        method: 'POST',
        body: JSON.stringify(payload),
      }
    ),

  addSeries: (payload: {
    catalogItem: CatalogSeriesItem;
    qualityProfileId: string;
    rootFolder: string;
    monitorStrategy: MonitorStrategy;
    searchMissingNow: boolean;
    saveToCatalog?: boolean;
  }) =>
    request<{
      ok: boolean;
      createdSeries: Series;
      queuedCount: number;
      warning?: string;
      bootstrap: BootstrapPayload;
    }>('/api/v3/series', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  massEditSeries: (payload: {
    seriesIds: string[];
    monitored?: boolean;
    qualityProfileId?: string;
    rootFolder?: string;
    delete?: boolean;
    deleteFiles?: boolean;
  }) =>
    request<{
      ok: boolean;
      affected: number;
      deletedFiles?: number;
      deletedSidecars?: number;
      deletedDirs?: number;
      bootstrap: BootstrapPayload;
    }>('/api/v3/series/mass-edit', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateSeries: (
    id: string,
    updates: {
      title?: string;
      originalTitle?: string;
      network?: string;
      status?: SeriesStatus;
      seriesType?: SeriesType;
      qualityProfileId?: string;
      rootFolder?: string;
      monitored?: boolean;
      overview?: string;
      tags?: string[];
      posterUrl?: string;
      posterKey?: string;
      backdropUrl?: string;
      accentHue?: string;
      rating?: number;
      doubanRating?: number;
      tmdbId?: number;
      doubanId?: string;
      imdbId?: string;
      bangumiId?: number;
      anilistId?: number;
      mangadexId?: string;
      malId?: number;
      authors?: string[];
      publisher?: string;
      demographic?: string;
      isbn?: string;
      volumesCount?: number;
      chaptersCount?: number;
      releaseDate?: string;
      tagline?: string;
      certification?: string;
      collectionName?: string;
    }
  ) =>
    request<{ ok: boolean; series: Series; bootstrap: BootstrapPayload }>(
      `/api/v3/series/${encodeURIComponent(id)}`,
      { method: 'PATCH', body: JSON.stringify(updates) }
    ),

  exportSeriesMetadata: (seriesId: string) =>
    request<{ ok: boolean; result: MetadataExportResult }>(
      `/api/v3/series/${encodeURIComponent(seriesId)}/export-metadata`,
      { method: 'POST' }
    ),

  uploadPoster: async (file: File, seriesId?: string) => {
    const token = getStoredToken();
    const formData = new FormData();
    formData.append('file', file);
    if (seriesId) {
      formData.append('seriesId', seriesId);
    }
    const headers = new Headers();
    if (token) {
      headers.set('Authorization', `Bearer ${token}`);
    }
    const res = await fetch('/api/v3/posters/upload', {
      method: 'POST',
      headers,
      body: formData,
      credentials: 'include',
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new ApiError(
        data.error || `上传海报失败 (${res.status})`,
        res.status,
        data.code
      );
    }
    return normalizeApiResponse(data) as {
      ok: boolean;
      posterUrl: string;
      series?: Series;
      bootstrap?: BootstrapPayload;
    };
  },

  fetchRemotePoster: (url: string, seriesId?: string) =>
    request<{
      ok: boolean;
      posterUrl: string;
      series?: Series;
      bootstrap?: BootstrapPayload;
    }>('/api/v3/posters/fetch-url', {
      method: 'POST',
      body: JSON.stringify({ url, seriesId }),
    }),

  deleteSeries: (id: string, deleteFiles = true) =>
    request<{
      ok: boolean;
      deleteFiles?: boolean;
      deletedFiles?: number;
      deletedSidecars?: number;
      deletedDirs?: number;
      bootstrap: BootstrapPayload;
    }>(
      `/api/v3/series/${encodeURIComponent(id)}?deleteFiles=${deleteFiles}`,
      { method: 'DELETE' }
    ),

  toggleSeriesMonitor: (id: string) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/series/${encodeURIComponent(id)}/monitor`,
      { method: 'POST' }
    ),

  toggleSeasonMonitor: (id: string, season: number) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/series/${encodeURIComponent(id)}/seasons/${season}/monitor`,
      { method: 'POST' }
    ),

  searchSeasonMissing: (id: string, season: number) =>
    request<{ ok: boolean; queuedCount: number; bootstrap: BootstrapPayload }>(
      `/api/v3/series/${encodeURIComponent(id)}/seasons/${season}/search`,
      { method: 'POST' }
    ),

  toggleEpisodeMonitor: (id: string, episodeId: string) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/series/${encodeURIComponent(id)}/episodes/${encodeURIComponent(episodeId)}/monitor`,
      { method: 'POST' }
    ),

  deleteEpisodeFile: (id: string, episodeId: string) =>
    request<{
      ok: boolean;
      deletedFiles?: number;
      deletedSidecars?: number;
      deletedDirs?: number;
      bootstrap: BootstrapPayload;
    }>(
      `/api/v3/series/${encodeURIComponent(id)}/episodes/${encodeURIComponent(episodeId)}/file`,
      { method: 'DELETE' }
    ),

  refreshSeries: (id: string) =>
    request<{
      ok: boolean;
      updatedEpisodes: number;
      bootstrap: BootstrapPayload;
    }>(`/api/v3/series/${encodeURIComponent(id)}/refresh`, { method: 'POST' }),

};
