import type {
  AIConfig,
  AIScanApplyRequest,
  AIScanApplyResult,
  AIScanJob,
  AIScanPreviewResult,
  AIScanRequest,
  AIScanStreamEvent,
  AutomationConfig,
  BootstrapPayload,
  CatalogSeriesItem,
  DigestFlushOutcome,
  DownloadClient,
  FileSystemBrowsePayload,
  FolderCleanupRequest,
  FolderCleanupResult,
  HealthCheckReport,
  Indexer,
  IndexerQueryDiag,
  ManualBindCandidate,
  ManualBindItemInput,
  ManualBindMode,
  ManualBindResponse,
  MediaNamingConfig,
  MetadataCacheClearResult,
  MetadataCachePruneResult,
  MetadataCacheStats,
  MetadataCacheWarmResult,
  MetadataConfig,
  MetadataSearchResponse,
  MonitorStrategy,
  NotificationItem,
  PublicIndexerPreset,
  PublicIndexerProbeOutcome,
  PublicIndexerProxyScope,
  QualityProfile,
  QualityTier,
  ReleaseCandidate,
  RenameExecutionResult,
  RenamePreviewItem,
  RootFolder,
  RssSyncReport,
  ScheduledTaskInfo,
  Series,
  SeriesStatus,
  SeriesType,
  SetupOwnerPayload,
  SystemStatus,
  TOTPSetupPayload,
  UserProfile,
  UserRole,
  WebhookTestOutcome,
  WorkspaceSnapshot,
} from '@/types';

const TOKEN_KEY = 'jumai-session-token';

export function resolveMediaImageUrl(
  rawUrl?: string,
  enableProxy = true
): string | undefined {
  const clean = (rawUrl ?? '').trim();
  if (!clean) return undefined;
  if (
    clean.startsWith('/') ||
    clean.startsWith('data:') ||
    clean.startsWith('blob:')
  ) {
    return clean;
  }
  if (clean.startsWith('http://') || clean.startsWith('https://')) {
    const lower = clean.toLowerCase();
    const isDouban =
      lower.includes('doubanio.com') || lower.includes('douban.com');
    if (enableProxy || isDouban) {
      return `/api/v3/metadata/image?url=${encodeURIComponent(clean)}`;
    }
    return clean;
  }
  return undefined;
}

export function getStoredToken(): string {
  try {
    return (
      window.localStorage.getItem(TOKEN_KEY) ||
      window.sessionStorage.getItem(TOKEN_KEY) ||
      ''
    );
  } catch {
    return '';
  }
}

export function setStoredToken(token: string, rememberMe = true) {
  try {
    window.localStorage.removeItem(TOKEN_KEY);
    window.sessionStorage.removeItem(TOKEN_KEY);
    if (!token) return;
    if (rememberMe) {
      window.localStorage.setItem(TOKEN_KEY, token);
    } else {
      window.sessionStorage.setItem(TOKEN_KEY, token);
    }
  } catch {
    // ignore restricted storage
  }
}

export class ApiError extends Error {
  code?: string;
  totpRequired?: boolean;
  status: number;

  constructor(message: string, status: number, code?: string, totpRequired?: boolean) {
    super(message);
    this.status = status;
    this.code = code;
    this.totpRequired = totpRequired;
  }
}

function normalizeSeries(s: Series): Series {
  return {
    ...s,
    genres: Array.isArray(s.genres) ? s.genres : [],
    tags: Array.isArray(s.tags) ? s.tags : [],
    cast: Array.isArray(s.cast) ? s.cast : [],
    directors: Array.isArray(s.directors) ? s.directors : [],
    seasons: Array.isArray(s.seasons)
      ? s.seasons.map((sea) => ({
          ...sea,
          episodes: Array.isArray(sea.episodes) ? sea.episodes : [],
        }))
      : [],
  };
}

function normalizeAIScanPreview(p?: AIScanPreviewResult): AIScanPreviewResult | undefined {
  if (!p) return undefined;
  return {
    ...p,
    scannedPaths: Array.isArray(p.scannedPaths) ? p.scannedPaths : [],
    groups: Array.isArray(p.groups)
      ? p.groups.map((g) => ({
          ...g,
          files: Array.isArray(g.files) ? g.files : [],
        }))
      : [],
    ignoredItems: Array.isArray(p.ignoredItems) ? p.ignoredItems : [],
    warnings: Array.isArray(p.warnings) ? p.warnings : [],
    unidentifiedFiles: Array.isArray(p.unidentifiedFiles)
      ? p.unidentifiedFiles
      : [],
  };
}

export function normalizeAIScanJob(
  job: AIScanJob | null | undefined
): AIScanJob | null {
  if (!job) return null;
  return {
    ...job,
    feed: Array.isArray(job.feed) ? job.feed : [],
    preview: normalizeAIScanPreview(job.preview),
    applyResult: job.applyResult
      ? {
          ...job.applyResult,
          groups: Array.isArray(job.applyResult.groups)
            ? job.applyResult.groups
            : [],
          errors: Array.isArray(job.applyResult.errors)
            ? job.applyResult.errors
            : [],
        }
      : undefined,
  };
}

function normalizeUserProfile(u: UserProfile): UserProfile {
  return {
    ...u,
    sessions: Array.isArray(u.sessions) ? u.sessions : [],
  };
}

function normalizeWorkspaceSnapshot(ws: WorkspaceSnapshot): WorkspaceSnapshot {
  return {
    ...ws,
    series: Array.isArray(ws.series) ? ws.series.map(normalizeSeries) : [],
    qualityProfiles: Array.isArray(ws.qualityProfiles)
      ? ws.qualityProfiles.map((p) => ({
          ...p,
          allowedQualities: Array.isArray(p.allowedQualities)
            ? p.allowedQualities
            : [],
        }))
      : [],
    indexers: Array.isArray(ws.indexers)
      ? ws.indexers.map((idx) => ({
          ...idx,
          categories: Array.isArray(idx.categories) ? idx.categories : [],
          animeCategories: Array.isArray(idx.animeCategories)
            ? idx.animeCategories
            : [],
          requiredFlags: Array.isArray(idx.requiredFlags)
            ? idx.requiredFlags
            : [],
          tags: Array.isArray(idx.tags) ? idx.tags : [],
        }))
      : [],
    downloadClients: Array.isArray(ws.downloadClients)
      ? ws.downloadClients.map((dc) => ({
          ...dc,
          tags: Array.isArray(dc.tags) ? dc.tags : [],
        }))
      : [],
    rootFolders: Array.isArray(ws.rootFolders) ? ws.rootFolders : [],
    queue: Array.isArray(ws.queue) ? ws.queue : [],
    history: Array.isArray(ws.history) ? ws.history : [],
    blocklist: Array.isArray(ws.blocklist) ? ws.blocklist : [],
    catalog: Array.isArray(ws.catalog)
      ? ws.catalog.map((c) => ({
          ...c,
          genres: Array.isArray(c.genres) ? c.genres : [],
          cast: Array.isArray(c.cast) ? c.cast : [],
          directors: Array.isArray(c.directors) ? c.directors : [],
        }))
      : [],
    notifications: Array.isArray(ws.notifications) ? ws.notifications : [],
    scheduledTasks: Array.isArray(ws.scheduledTasks) ? ws.scheduledTasks : [],
  };
}

function normalizeSystemStatus(sys: SystemStatus): SystemStatus {
  return {
    ...sys,
    healthChecks: Array.isArray(sys.healthChecks) ? sys.healthChecks : [],
    scheduledTasks: Array.isArray(sys.scheduledTasks) ? sys.scheduledTasks : [],
    metadataCache: sys.metadataCache
      ? {
          ...sys.metadataCache,
          recentEntries: Array.isArray(sys.metadataCache.recentEntries)
            ? sys.metadataCache.recentEntries
            : [],
        }
      : undefined,
  };
}

export function normalizeBootstrapPayload(
  payload: BootstrapPayload
): BootstrapPayload {
  return {
    workspace: normalizeWorkspaceSnapshot(
      payload.workspace ?? ({} as WorkspaceSnapshot)
    ),
    systemStatus: normalizeSystemStatus(
      payload.systemStatus ?? ({} as SystemStatus)
    ),
  };
}

function normalizeApiResponse(raw: unknown): unknown {
  if (!raw || typeof raw !== 'object') return raw;
  const obj = raw as Record<string, unknown>;
  const out: Record<string, unknown> = { ...obj };

  if (obj.workspace && obj.systemStatus) {
    return normalizeBootstrapPayload(obj as unknown as BootstrapPayload);
  }
  if (
    'qualityProfiles' in obj &&
    'series' in obj &&
    'queue' in obj &&
    !('workspace' in obj)
  ) {
    return normalizeWorkspaceSnapshot(obj as unknown as WorkspaceSnapshot);
  }
  if (obj.bootstrap && typeof obj.bootstrap === 'object') {
    out.bootstrap = normalizeBootstrapPayload(obj.bootstrap as BootstrapPayload);
  }
  if (obj.user && typeof obj.user === 'object') {
    out.user = normalizeUserProfile(obj.user as UserProfile);
  }
  if (obj.currentUser && typeof obj.currentUser === 'object') {
    out.currentUser = normalizeUserProfile(obj.currentUser as UserProfile);
  }
  if (obj.member && typeof obj.member === 'object') {
    out.member = normalizeUserProfile(obj.member as UserProfile);
  }
  if (Array.isArray(obj.members)) {
    out.members = (obj.members as UserProfile[]).map(normalizeUserProfile);
  }
  if (obj.series && typeof obj.series === 'object' && !Array.isArray(obj.series)) {
    out.series = normalizeSeries(obj.series as Series);
  }
  if (obj.createdSeries && typeof obj.createdSeries === 'object') {
    out.createdSeries = normalizeSeries(obj.createdSeries as Series);
  }
  if ('job' in obj) {
    out.job = normalizeAIScanJob(obj.job as AIScanJob | null | undefined);
  }
  return out;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const token = getStoredToken();
  const headers = new Headers(init?.headers || {});
  if (!headers.has('Content-Type') && init?.body) {
    headers.set('Content-Type', 'application/json');
  }
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }

  const res = await fetch(path, {
    ...init,
    headers,
    credentials: 'include',
  });

  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new ApiError(
      data.error || `请求失败 (${res.status})`,
      res.status,
      data.code,
      data.totpRequired
    );
  }
  return normalizeApiResponse(data) as T;
}

export const api = {
  getAuthStatus: () =>
    request<{ initialized: boolean; user?: UserProfile }>('/api/v3/auth/status'),

  setupOwner: (payload: SetupOwnerPayload & { rememberMe: boolean }) =>
    request<{ ok: boolean; user: UserProfile; token: string }>(
      '/api/v3/auth/setup',
      { method: 'POST', body: JSON.stringify(payload) }
    ),

  login: (payload: {
    identifier: string;
    password: string;
    totpCode?: string;
    rememberMe: boolean;
  }) =>
    request<{ ok: boolean; user: UserProfile; token: string }>(
      '/api/v3/auth/login',
      { method: 'POST', body: JSON.stringify(payload) }
    ),

  logout: () =>
    request<{ ok: boolean }>('/api/v3/auth/logout', { method: 'POST' }),

  updateProfile: (updates: Partial<UserProfile>) =>
    request<{ ok: boolean; user: UserProfile }>('/api/v3/auth/profile', {
      method: 'PATCH',
      body: JSON.stringify(updates),
    }),

  changePassword: (payload: {
    currentPassword: string;
    newPassword: string;
    confirmPassword: string;
  }) =>
    request<{ ok: boolean }>('/api/v3/auth/password', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  beginTotpSetup: () =>
    request<{ ok: boolean; setup: TOTPSetupPayload }>(
      '/api/v3/auth/totp/setup',
      { method: 'POST' }
    ),

  verifyTotp: (code: string) =>
    request<{ ok: boolean; user: UserProfile }>('/api/v3/auth/totp/verify', {
      method: 'POST',
      body: JSON.stringify({ code }),
    }),

  disableTotp: (payload: { password?: string; code?: string }) =>
    request<{ ok: boolean; user: UserProfile }>('/api/v3/auth/totp/disable', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  rotateApiKey: () =>
    request<{ ok: boolean; user: UserProfile }>('/api/v3/auth/apikey/rotate', {
      method: 'POST',
    }),

  revokeSession: (sessionId: string) =>
    request<{ ok: boolean; user: UserProfile }>(
      `/api/v3/auth/sessions/${encodeURIComponent(sessionId)}`,
      { method: 'DELETE' }
    ),

  resetInstance: () =>
    request<{ ok: boolean }>('/api/v3/auth/reset-instance', { method: 'POST' }),

  listMembers: () =>
    request<{ ok: boolean; members: UserProfile[] }>('/api/v3/members'),

  createMember: (payload: {
    username: string;
    displayName: string;
    email: string;
    password: string;
    role: UserRole;
  }) =>
    request<{ ok: boolean; member: UserProfile; members: UserProfile[] }>(
      '/api/v3/members',
      { method: 'POST', body: JSON.stringify(payload) }
    ),

  updateMember: (
    id: string,
    payload: {
      role?: UserRole;
      displayName?: string;
      email?: string;
    }
  ) =>
    request<{
      ok: boolean;
      member: UserProfile;
      members: UserProfile[];
      currentUser?: UserProfile;
    }>(`/api/v3/members/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  resetMemberPassword: (
    id: string,
    payload: {
      newPassword: string;
      confirmPassword: string;
      revokeSessions?: boolean;
      resetTotp?: boolean;
    }
  ) =>
    request<{
      ok: boolean;
      member: UserProfile;
      members: UserProfile[];
      currentUser?: UserProfile;
    }>(`/api/v3/members/${encodeURIComponent(id)}/password`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  deleteMember: (id: string) =>
    request<{ ok: boolean; members: UserProfile[] }>(
      `/api/v3/members/${encodeURIComponent(id)}`,
      { method: 'DELETE' }
    ),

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
    refresh?: boolean;
  }) => {
    const qs = new URLSearchParams();
    if (params.source) qs.set('source', params.source);
    if (params.mediaType) qs.set('mediaType', params.mediaType);
    if (params.tmdbId) qs.set('tmdbId', String(params.tmdbId));
    if (params.doubanId) qs.set('doubanId', params.doubanId);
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
    target: 'tmdb' | 'douban' | 'all';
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
    }
  ) =>
    request<{ ok: boolean; series: Series; bootstrap: BootstrapPayload }>(
      `/api/v3/series/${encodeURIComponent(id)}`,
      { method: 'PATCH', body: JSON.stringify(updates) }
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

  saveQualityProfile: (profile: Partial<QualityProfile> & { name: string }) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      '/api/v3/settings/quality-profiles',
      { method: 'POST', body: JSON.stringify(profile) }
    ),

  deleteQualityProfile: (id: string) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/settings/quality-profiles/${encodeURIComponent(id)}`,
      { method: 'DELETE' }
    ),

  saveIndexer: (indexer: Partial<Indexer> & { name: string; url: string }) =>
    request<{ ok: boolean; indexer: Indexer; bootstrap: BootstrapPayload }>(
      '/api/v3/settings/indexers',
      { method: 'POST', body: JSON.stringify(indexer) }
    ),

  deleteIndexer: (id: string) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/settings/indexers/${encodeURIComponent(id)}`,
      { method: 'DELETE' }
    ),

  testIndexer: (id: string) =>
    request<{
      ok: boolean;
      latencyMs: number;
      detail: string;
      resolvedUrl?: string;
      capabilities?: string[];
      bootstrap: BootstrapPayload;
    }>(`/api/v3/settings/indexers/${encodeURIComponent(id)}/test`, {
      method: 'POST',
    }),

  testIndexerConfig: (indexer: Partial<Indexer>) =>
    request<{
      ok: boolean;
      latencyMs: number;
      detail: string;
      resolvedUrl?: string;
      capabilities?: string[];
    }>('/api/v3/settings/indexers/test', {
      method: 'POST',
      body: JSON.stringify(indexer),
    }),

  testAllIndexers: () =>
    request<{
      ok: boolean;
      onlineCount: number;
      totalCount: number;
      bootstrap: BootstrapPayload;
    }>('/api/v3/settings/indexers/test-all', {
      method: 'POST',
    }),

  listPublicIndexerPresets: () =>
    request<{
      ok: boolean;
      presets: PublicIndexerPreset[];
    }>('/api/v3/settings/indexers/public-presets'),

  probePublicIndexerPresets: (payload: {
    presetIds: string[];
    httpProxy?: string;
    proxyScope?: PublicIndexerProxyScope;
  }) =>
    request<{
      ok: boolean;
      onlineCount: number;
      totalCount: number;
      outcomes: PublicIndexerProbeOutcome[];
    }>('/api/v3/settings/indexers/public-presets/probe', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  loadPublicIndexerPresets: (payload: {
    presetIds: string[];
    httpProxy?: string;
    proxyScope?: PublicIndexerProxyScope;
    probeLive?: boolean;
  }) =>
    request<{
      ok: boolean;
      addedCount: number;
      updatedCount: number;
      onlineCount: number;
      totalCount: number;
      outcomes: PublicIndexerProbeOutcome[];
      bootstrap: BootstrapPayload;
    }>('/api/v3/settings/indexers/public-presets/load', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  previewIndexer: (id: string, q?: string) => {
    const qs = new URLSearchParams();
    if (q && q.trim() !== '') {
      qs.set('q', q.trim());
    }
    const query = qs.toString();
    return request<{
      ok: boolean;
      releases: ReleaseCandidate[];
      diagnostic: IndexerQueryDiag;
      bootstrap?: BootstrapPayload;
    }>(
      `/api/v3/settings/indexers/${encodeURIComponent(id)}/preview${query ? `?${query}` : ''}`
    );
  },

  saveDownloadClient: (
    client: Partial<DownloadClient> & { name: string; host: string; port: number }
  ) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      '/api/v3/settings/download-clients',
      { method: 'POST', body: JSON.stringify(client) }
    ),

  deleteDownloadClient: (id: string) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/settings/download-clients/${encodeURIComponent(id)}`,
      { method: 'DELETE' }
    ),

  testDownloadClient: (id: string) =>
    request<{
      ok: boolean;
      latencyMs: number;
      serverVersion?: string;
      detail: string;
      bootstrap: BootstrapPayload;
    }>(`/api/v3/settings/download-clients/${encodeURIComponent(id)}/test`, {
      method: 'POST',
    }),

  testDownloadClientConfig: (
    client: Partial<DownloadClient> & { host: string; port: number }
  ) =>
    request<{
      ok: boolean;
      latencyMs: number;
      serverVersion?: string;
      detail: string;
    }>('/api/v3/settings/download-clients/test-config', {
      method: 'POST',
      body: JSON.stringify(client),
    }),

  browseFileSystem: (params?: {
    path?: string;
    includeFiles?: boolean;
    showHidden?: boolean;
  }) => {
    const qs = new URLSearchParams();
    if (params?.path) qs.set('path', params.path);
    if (params?.includeFiles) qs.set('includeFiles', 'true');
    if (params?.showHidden) qs.set('showHidden', 'true');
    const query = qs.toString();
    return request<{ ok: boolean; browse: FileSystemBrowsePayload }>(
      `/api/v3/filesystem${query ? `?${query}` : ''}`
    );
  },

  createFileSystemDirectory: (payload: {
    parentPath?: string;
    name?: string;
    path?: string;
    includeFiles?: boolean;
    showHidden?: boolean;
    stayInParent?: boolean;
  }) =>
    request<{
      ok: boolean;
      createdPath: string;
      browse: FileSystemBrowsePayload;
    }>('/api/v3/filesystem/mkdir', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  renameFileSystemEntry: (payload: {
    path: string;
    newName: string;
    browsePath?: string;
    includeFiles?: boolean;
    showHidden?: boolean;
  }) =>
    request<{
      ok: boolean;
      renamedPath: string;
      browse: FileSystemBrowsePayload;
      bootstrap?: BootstrapPayload;
    }>('/api/v3/filesystem/rename', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  transferFileSystemEntries: (payload: {
    mode: 'copy' | 'move';
    sourcePaths: string[];
    destDir: string;
    overwrite?: boolean;
    includeFiles?: boolean;
    showHidden?: boolean;
  }) =>
    request<{
      ok: boolean;
      transferredCount: number;
      browse: FileSystemBrowsePayload;
      bootstrap?: BootstrapPayload;
    }>('/api/v3/filesystem/transfer', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  deleteFileSystemEntries: (payload: {
    paths: string[];
    browsePath?: string;
    includeFiles?: boolean;
    showHidden?: boolean;
  }) =>
    request<{
      ok: boolean;
      deletedCount: number;
      browse: FileSystemBrowsePayload;
      bootstrap?: BootstrapPayload;
    }>('/api/v3/filesystem/delete', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  cleanRedundantFolders: (
    payload: FolderCleanupRequest & {
      browsePath?: string;
      includeFiles?: boolean;
      showHidden?: boolean;
    }
  ) =>
    request<{
      ok: boolean;
      result: FolderCleanupResult;
      summary: string;
      browse?: FileSystemBrowsePayload;
      bootstrap?: BootstrapPayload;
    }>('/api/v3/filesystem/clean-folders', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  previewManualBind: (payload: {
    dirPath?: string;
    filePaths?: string[];
    seriesId?: string;
    episodeId?: string;
    recursive?: boolean;
    mediaOnly?: boolean;
    mode?: ManualBindMode;
  }) =>
    request<{
      ok: boolean;
      candidates: ManualBindCandidate[];
    }>('/api/v3/manual-bind/preview', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  manualBindFiles: (payload: {
    mode: ManualBindMode;
    items: ManualBindItemInput[];
  }) =>
    request<{
      ok: boolean;
      result: ManualBindResponse;
      bootstrap: BootstrapPayload;
    }>('/api/v3/manual-bind', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  addRootFolder: (payload: {
    path: string;
    totalSpaceGB?: number;
    freeSpaceGB?: number;
    createIfMissing?: boolean;
  }) =>
    request<{
      ok: boolean;
      rootFolder: RootFolder;
      bootstrap: BootstrapPayload;
    }>('/api/v3/settings/root-folders', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  deleteRootFolder: (id: string) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      `/api/v3/settings/root-folders/${encodeURIComponent(id)}`,
      { method: 'DELETE' }
    ),

  updateNaming: (naming: MediaNamingConfig) =>
    request<{
      ok: boolean;
      naming?: MediaNamingConfig;
      renameResult?: RenameExecutionResult;
      bootstrap: BootstrapPayload;
    }>('/api/v3/settings/naming', {
      method: 'PUT',
      body: JSON.stringify(naming),
    }),

  previewRename: (params?: {
    seriesIds?: string[];
    seasonNumber?: number;
    scanDisk?: boolean;
  }) => {
    const qs = new URLSearchParams();
    if (params?.seriesIds && params.seriesIds.length > 0) {
      qs.set('seriesIds', params.seriesIds.join(','));
    }
    if (typeof params?.seasonNumber === 'number') {
      qs.set('seasonNumber', String(params.seasonNumber));
    }
    if (typeof params?.scanDisk === 'boolean') {
      qs.set('scanDisk', params.scanDisk ? 'true' : 'false');
    }
    const query = qs.toString();
    return request<{
      ok: boolean;
      count: number;
      items: RenamePreviewItem[];
    }>(`/api/v3/rename${query ? `?${query}` : ''}`);
  },

  executeRename: (payload: {
    seriesIds?: string[];
    seasonNumber?: number;
    itemIds?: string[];
    scanDisk?: boolean;
  }) =>
    request<{
      ok: boolean;
      result: RenameExecutionResult;
      bootstrap: BootstrapPayload;
    }>('/api/v3/rename', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateAutomation: (automation: AutomationConfig) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      '/api/v3/settings/automation',
      { method: 'PUT', body: JSON.stringify(automation) }
    ),

  updateAIConfig: (config: AIConfig) =>
    request<{ ok: boolean; ai: AIConfig; bootstrap: BootstrapPayload }>(
      '/api/v3/settings/ai',
      { method: 'PUT', body: JSON.stringify(config) }
    ),

  testAIProvider: (config?: AIConfig) =>
    request<{ ok: boolean; latencyMs: number; detail: string }>(
      '/api/v3/settings/ai/test',
      {
        method: 'POST',
        body: JSON.stringify(config ? { config } : {}),
      }
    ),

  scanPathsWithAI: (payload: AIScanRequest) =>
    request<{
      ok: boolean;
      preview: AIScanPreviewResult;
      applyResult?: AIScanApplyResult;
      bootstrap?: BootstrapPayload;
    }>('/api/v3/ai/scan', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  streamScanPathsWithAI: async (
    payload: AIScanRequest,
    onEvent: (event: AIScanStreamEvent) => void,
    signal?: AbortSignal
  ): Promise<void> => {
    const token = getStoredToken();
    const headers = new Headers({
      'Content-Type': 'application/json',
      Accept: 'application/x-ndjson',
    });
    if (token) {
      headers.set('Authorization', `Bearer ${token}`);
    }

    const res = await fetch('/api/v3/ai/scan/stream', {
      method: 'POST',
      headers,
      body: JSON.stringify({ ...payload, oneByOne: true }),
      credentials: 'include',
      signal,
    });

    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(
        data.error || `AI 扫描请求失败 (${res.status})`,
        res.status,
        data.code,
        data.totpRequired
      );
    }

    if (!res.body) {
      throw new Error('当前浏览器环境不支持流式响应读取');
    }

    const reader = res.body.getReader();
    const decoder = new TextDecoder('utf-8');
    let buffer = '';

    const flushLine = (rawLine: string) => {
      const trimmed = rawLine.trim();
      if (!trimmed) return;
      const parsed = normalizeApiResponse(
        JSON.parse(trimmed)
      ) as AIScanStreamEvent;
      onEvent(parsed);
    };

    try {
      while (true) {
        const { value, done } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        let nlIdx = buffer.indexOf('\n');
        while (nlIdx !== -1) {
          const line = buffer.slice(0, nlIdx);
          buffer = buffer.slice(nlIdx + 1);
          flushLine(line);
          nlIdx = buffer.indexOf('\n');
        }
      }
      buffer += decoder.decode();
      if (buffer.trim()) {
        flushLine(buffer);
      }
    } finally {
      reader.releaseLock();
    }
  },

  applyAIScan: (payload: AIScanApplyRequest) =>
    request<{
      ok: boolean;
      result: AIScanApplyResult;
      bootstrap: BootstrapPayload;
    }>('/api/v3/ai/scan/apply', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  getBackgroundAIScan: () =>
    request<{
      ok: boolean;
      job: AIScanJob | null;
    }>('/api/v3/ai/scan/background'),

  startBackgroundAIScan: (payload: AIScanRequest) =>
    request<{
      ok: boolean;
      job: AIScanJob;
    }>('/api/v3/ai/scan/background', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  stopBackgroundAIScan: (jobId?: string) =>
    request<{
      ok: boolean;
      job: AIScanJob | null;
    }>('/api/v3/ai/scan/background/stop', {
      method: 'POST',
      body: JSON.stringify(jobId ? { jobId } : {}),
    }),

  clearBackgroundAIScan: (jobId?: string) =>
    request<{ ok: boolean }>(
      `/api/v3/ai/scan/background${jobId ? `?jobId=${encodeURIComponent(jobId)}` : ''}`,
      {
        method: 'DELETE',
      }
    ),

  runScheduledTask: (id: string, opts?: { full?: boolean }) =>
    request<{
      ok: boolean;
      result: string;
      report?: HealthCheckReport;
      rssReport?: RssSyncReport;
      bootstrap: BootstrapPayload;
    }>(
      `/api/v3/system/tasks/${encodeURIComponent(id)}/run${opts?.full ? '?full=true' : ''}`,
      {
        method: 'POST',
      }
    ),

  resetRssSync: (runNow = true) =>
    request<{
      ok: boolean;
      result: string;
      rssReport?: RssSyncReport;
      bootstrap: BootstrapPayload;
    }>('/api/v3/system/rss-sync/reset', {
      method: 'POST',
      body: JSON.stringify({ runNow }),
    }),

  updateScheduledTaskInterval: (id: string, intervalMinutes: number) =>
    request<{
      ok: boolean;
      task: ScheduledTaskInfo;
      bootstrap: BootstrapPayload;
    }>(`/api/v3/system/tasks/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ intervalMinutes }),
    }),

  runHealthCheck: () =>
    request<{
      ok: boolean;
      result: string;
      report: HealthCheckReport;
      bootstrap: BootstrapPayload;
    }>('/api/v3/system/health/check', {
      method: 'POST',
    }),

  markAllNotificationsRead: () =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      '/api/v3/notifications/read-all',
      { method: 'POST' }
    ),

  clearNotifications: () =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      '/api/v3/notifications',
      { method: 'DELETE' }
    ),

  sendTestNotification: () =>
    request<{
      ok: boolean;
      item?: NotificationItem;
      webhook?: WebhookTestOutcome;
      user?: UserProfile;
      bootstrap: BootstrapPayload;
    }>('/api/v3/notifications/test', { method: 'POST' }),

  testWebhook: (webhookUrl?: string) =>
    request<{
      ok: boolean;
      webhook: WebhookTestOutcome;
      user?: UserProfile;
    }>('/api/v3/notifications/webhook/test', {
      method: 'POST',
      body: JSON.stringify({ webhookUrl: webhookUrl ?? '' }),
    }),

  flushNotificationDigest: () =>
    request<{
      ok: boolean;
      digest: DigestFlushOutcome;
      user: UserProfile;
      bootstrap: BootstrapPayload;
    }>('/api/v3/notifications/digest/flush', {
      method: 'POST',
    }),

  exportBackup: () => request<WorkspaceSnapshot>('/api/v3/system/backup'),

  restoreBackup: (snapshot: WorkspaceSnapshot) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      '/api/v3/system/restore',
      { method: 'POST', body: JSON.stringify(snapshot) }
    ),
};
