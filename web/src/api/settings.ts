import type {
  AutomationConfig,
  BootstrapPayload,
  DigestFlushOutcome,
  DownloadClient,
  HealthCheckReport,
  Indexer,
  IndexerQueryDiag,
  MediaNamingConfig,
  NotificationItem,
  PublicIndexerPreset,
  PublicIndexerProbeOutcome,
  PublicIndexerProxyScope,
  QualityProfile,
  ReleaseCandidate,
  RenameExecutionResult,
  RootFolder,
  RssSyncReport,
  ScheduledTaskInfo,
  UserProfile,
  WebhookTestOutcome,
  WorkspaceSnapshot,
} from '@/types';
import { request } from './http';

export const settingsApi = {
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

  updateAutomation: (automation: AutomationConfig) =>
    request<{ ok: boolean; bootstrap: BootstrapPayload }>(
      '/api/v3/settings/automation',
      { method: 'PUT', body: JSON.stringify(automation) }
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
