import type {
  AIScanJob,
  AIScanPreviewResult,
  BootstrapPayload,
  Series,
  SystemStatus,
  UserProfile,
  WorkspaceSnapshot,
} from '@/types';

function normalizeSeries(s: Series): Series {
  return {
    ...s,
    genres: Array.isArray(s.genres) ? s.genres : [],
    tags: Array.isArray(s.tags) ? s.tags : [],
    cast: Array.isArray(s.cast) ? s.cast : [],
    directors: Array.isArray(s.directors) ? s.directors : [],
    writers: Array.isArray(s.writers) ? s.writers : [],
    authors: Array.isArray(s.authors) ? s.authors : [],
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
          writers: Array.isArray(c.writers) ? c.writers : [],
          authors: Array.isArray(c.authors) ? c.authors : [],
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


export { normalizeApiResponse };
