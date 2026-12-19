import { describe, expect, test } from 'bun:test';
import {
  formatBytes,
  formatCapacityGB,
  formatFileSize,
  pad2,
} from '../src/lib/format';
import { readStoredChoice, writeStoredValue } from '../src/lib/storage';
import {
  normalizeAIScanJob,
  normalizeBootstrapPayload,
} from '../src/api/normalizers';
import {
  formatDurationHint,
  resolveIndexerDisplayUrl,
} from '../src/components/indexer/presets';
import { mergeStreamGroups } from '../src/components/ai-scan/streamMerge';
import type { AIScanWorkGroup, BootstrapPayload } from '../src/types';

describe('format helpers', () => {
  test('pad2 pads single digits with leading zero', () => {
    expect(pad2(0)).toBe('00');
    expect(pad2(7)).toBe('07');
    expect(pad2(12)).toBe('12');
  });

  test('formatBytes and formatFileSize format zero and byte scales', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(undefined)).toBe('0 B');
    expect(formatFileSize(0)).toBe('—');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(2048)).toBe('2.0 KB');
    expect(formatBytes(5 * 1024 * 1024)).toBe('5.0 MB');
    expect(formatBytes(5 * 1024 * 1024, { mbDecimals: 2 })).toBe('5.00 MB');
    expect(formatBytes(2.5 * 1024 * 1024 * 1024)).toBe('2.50 GB');
  });

  test('formatCapacityGB switches to TB at 1000 GB', () => {
    expect(formatCapacityGB(512.34)).toBe('512.3 GB');
    expect(formatCapacityGB(2500)).toBe('2.50 TB');
  });
});

describe('storage helpers', () => {
  test('readStoredChoice returns fallback safely when window is unavailable', () => {
    expect(readStoredChoice('k', ['a', 'b'] as const, 'a')).toBe('a');
    expect(() => writeStoredValue('k', 'b')).not.toThrow();
  });
});

describe('api normalizers', () => {
  test('normalizeAIScanJob fills missing arrays', () => {
    expect(normalizeAIScanJob(null)).toBeNull();
    const job = normalizeAIScanJob({
      id: 'job-1',
      status: 'running',
      phase: 'identifying',
      scannedPaths: ['/media'],
      totalFiles: 1,
      processedFiles: 0,
      autoImport: false,
      startedAt: '2026-12-19',
      updatedAt: '2026-12-19',
    } as never);
    expect(job?.id).toBe('job-1');
    expect(Array.isArray(job?.scannedPaths)).toBe(true);
    expect(Array.isArray(job?.feed)).toBe(true);
  });

  test('normalizeBootstrapPayload normalizes nullable workspace slices', () => {
    const boot = normalizeBootstrapPayload({
      workspace: {
        series: null,
        indexers: null,
        downloadClients: null,
        qualityProfiles: null,
        rootFolders: null,
        queue: null,
        history: null,
        blocklist: null,
        catalog: null,
        notifications: null,
        scheduledTasks: null,
      },
      systemStatus: {
        healthChecks: null,
        scheduledTasks: null,
      },
    } as unknown as BootstrapPayload);
    expect(boot.workspace.series).toEqual([]);
    expect(boot.workspace.indexers).toEqual([]);
    expect(boot.systemStatus.healthChecks).toEqual([]);
  });
});

describe('indexer preset helpers', () => {
  test('formatDurationHint formats unset, days, and hours', () => {
    expect(formatDurationHint(0)).toContain('不限制');
    expect(formatDurationHint(2880)).toContain('2 天');
    expect(formatDurationHint(90)).toContain('1.5 小时');
  });

  test('resolveIndexerDisplayUrl keeps direct feed URLs and appends apiPath for Torznab', () => {
    expect(
      resolveIndexerDisplayUrl('https://nyaa.si/?page=rss', '/api', 'Nyaa')
    ).toBe('https://nyaa.si/?page=rss');
    expect(
      resolveIndexerDisplayUrl('https://pt.example.com/', 'api', 'Torznab')
    ).toBe('https://pt.example.com/api');
    expect(
      resolveIndexerDisplayUrl('https://pt.example.com/api', '/api', 'Torznab')
    ).toBe('https://pt.example.com/api');
  });
});

describe('AI scan streamMerge', () => {
  test('preserves user-edited group and file fields during incremental stream updates', () => {
    const prev: AIScanWorkGroup[] = [
      {
        groupKey: 'g1',
        selected: false,
        title: 'User Custom Title',
        originalTitle: 'Orig',
        year: 2025,
        mediaType: 'tv',
        seriesType: 'anime',
        targetRootFolder: '/media/anime',
        qualityProfileId: 'qp-1',
        monitorStrategy: 'all',
        files: [
          {
            filePath: '/media/ep1.mkv',
            fileName: 'ep1.mkv',
            relPath: 'ep1.mkv',
            sizeGB: 1.5,
            selected: false,
            seasonNumber: 2,
            episodeNumber: 5,
            quality: 'Bluray-1080p',
            releaseGroup: 'Sub',
            confidence: 'high',
          },
        ],
      },
    ];
    const incoming: AIScanWorkGroup[] = [
      {
        ...prev[0],
        selected: true,
        title: 'AI Title',
        seriesType: 'standard',
        files: [
          {
            ...prev[0].files[0],
            selected: true,
            seasonNumber: 1,
            episodeNumber: 1,
            quality: 'WEBDL-1080p',
          },
        ],
      },
    ];

    const merged = mergeStreamGroups(
      prev,
      incoming,
      new Set(['g1']),
      new Set(['/media/ep1.mkv'])
    );
    expect(merged[0].selected).toBe(false);
    expect(merged[0].title).toBe('User Custom Title');
    expect(merged[0].seriesType).toBe('anime');
    expect(merged[0].files[0].selected).toBe(false);
    expect(merged[0].files[0].seasonNumber).toBe(2);
    expect(merged[0].files[0].episodeNumber).toBe(5);
    expect(merged[0].files[0].quality).toBe('Bluray-1080p');
  });
});
