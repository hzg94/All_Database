import type {
  AIConfig,
  AIScanApplyRequest,
  AIScanApplyResult,
  AIScanJob,
  AIScanPreviewResult,
  AIScanRequest,
  AIScanStreamEvent,
  BootstrapPayload,
  FileSystemBrowsePayload,
  FolderCleanupRequest,
  FolderCleanupResult,
  ManualBindCandidate,
  ManualBindItemInput,
  ManualBindMode,
  ManualBindResponse,
  RenameExecutionResult,
  RenamePreviewItem,
} from '@/types';
import { ApiError, getStoredToken, request } from './http';
import { normalizeAIScanJob, normalizeApiResponse } from './normalizers';

export const filesApi = {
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

};
