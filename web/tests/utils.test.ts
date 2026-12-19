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
import {
  DEFAULT_MANGA_CHAPTER_FORMAT,
  DEFAULT_MANGA_FOLDER_FORMAT,
  DEFAULT_MOVIE_FILE_FORMAT,
  DEFAULT_MOVIE_FOLDER_FORMAT,
  buildExpectedEpisodePath,
  filterAndSortSeries,
  formatItemEpisodeCode,
} from '../src/lib/helpers';
import type { AIScanWorkGroup, BootstrapPayload, Series } from '../src/types';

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

describe('movie and manga helpers', () => {
  const baseNaming = {
    renameEpisodes: true,
    replaceIllegalCharacters: true,
    renameSidecars: true,
    deleteEmptyFolders: false,
    seriesFolderFormat: '{Title Initial}/{Series Title}({Year})',
    movieFolderFormat: DEFAULT_MOVIE_FOLDER_FORMAT,
    movieFileFormat: DEFAULT_MOVIE_FILE_FORMAT,
    mangaFolderFormat: DEFAULT_MANGA_FOLDER_FORMAT,
    mangaChapterFormat: DEFAULT_MANGA_CHAPTER_FORMAT,
    seasonFolderFormat: 'Season {season:00}',
    standardEpisodeFormat: '{Series Title}({Year}) - S{season:00}E{episode:00} - {Resolution}',
    animeEpisodeFormat: '{Series Title}({Year}) - S{season:00}E{episode:00} - {Resolution}',
    dailyEpisodeFormat: '{Series Title} - {Air-Date} - {Resolution}',
    cleanArchiveDir: 'archive',
    cleanMaxDepth: 3,
    autoWriteMetadataFiles: false,
  };

  const makeSeries = (overrides: Partial<Series>): Series => ({
    id: 'ser-1',
    title: '测试作品',
    originalTitle: 'Test Work',
    year: 2024,
    mediaType: 'tv',
    seriesType: 'standard',
    status: 'continuing',
    monitored: true,
    qualityProfileId: 'qp-1080-web',
    rootFolder: '/media/tv',
    network: 'Test',
    genres: [],
    tags: [],
    directors: [],
    writers: [],
    cast: [],
    authors: [],
    runtimeMinutes: 45,
    rating: 0,
    doubanRating: 0,
    imdbRating: 0,
    bangumiRating: 0,
    anilistRating: 0,
    addedAt: '2026-01-01T00:00:00Z',
    overview: '',
    posterUrl: '',
    seasons: [],
    ...overrides,
  });

  test('buildExpectedEpisodePath matches Go BuildEpisodeFilePathWithExt for movie and manga', () => {
    const movie = makeSeries({
      title: '沙丘2',
      originalTitle: 'Dune: Part Two',
      year: 2024,
      mediaType: 'movie',
      seriesType: 'standard',
      rootFolder: '/media/movies',
    });
    const moviePath = buildExpectedEpisodePath(
      movie,
      {
        id: 'ep-m1',
        seasonNumber: 1,
        episodeNumber: 1,
        title: '沙丘2 (正片)',
        airDate: '2024-02-27',
        monitored: true,
        status: 'downloaded',
        quality: 'WEBDL-2160p',
        releaseGroup: 'WEB',
        filePath: '/media/movies/dune.mkv',
      },
      baseNaming
    );
    expect(moviePath).toBe('/media/movies/S/沙丘2(2024)/沙丘2(2024) - 2160P.mkv');

    const manga = makeSeries({
      title: '迷宫饭',
      originalTitle: 'ダンジョン飯',
      year: 2014,
      mediaType: 'manga',
      seriesType: 'manga',
      authors: ['九井谅子'],
      rootFolder: '/media/manga',
    });
    const mangaDefaultPath = buildExpectedEpisodePath(
      manga,
      {
        id: 'ep-c1',
        seasonNumber: 2,
        episodeNumber: 15,
        title: '第 15 话',
        airDate: '2014-02-15',
        monitored: true,
        status: 'missing',
      },
      baseNaming
    );
    expect(mangaDefaultPath).toBe('/media/manga/M/迷宫饭(2014)/迷宫饭 - Vol.02 Ch.015.cbz');

    const mangaEpubPath = buildExpectedEpisodePath(
      manga,
      {
        id: 'ep-c2',
        seasonNumber: 2,
        episodeNumber: 15,
        title: '第 15 话',
        airDate: '2014-02-15',
        monitored: true,
        status: 'downloaded',
        filePath: '/media/manga/raw.epub',
      },
      {
        ...baseNaming,
        mangaFolderFormat: '{Author}/{Series Title}',
      }
    );
    expect(mangaEpubPath).toBe('/media/manga/九井谅子/迷宫饭/迷宫饭 - Vol.02 Ch.015.epub');
  });

  test('formatItemEpisodeCode formats movie, manga, and tv codes', () => {
    expect(formatItemEpisodeCode({ mediaType: 'movie', seriesType: 'standard' }, 1, 1)).toBe('正片');
    expect(formatItemEpisodeCode({ mediaType: 'manga', seriesType: 'manga' }, 2, 15)).toBe('V02C015');
    expect(formatItemEpisodeCode({ mediaType: 'tv', seriesType: 'standard' }, 1, 3)).toBe('S01E03');
  });

  test('filterAndSortSeries supports __manga__ filtering, extended search fields, and multi-source ratings', () => {
    const movie = makeSeries({
      id: 'm1',
      title: '沙丘2',
      mediaType: 'movie',
      collectionName: 'Dune Collection',
      imdbRating: 8.5,
      rating: 0,
    });
    const manga = makeSeries({
      id: 'c1',
      title: '迷宫饭',
      mediaType: 'manga',
      seriesType: 'manga',
      authors: ['九井谅子'],
      publisher: 'KADOKAWA',
      bangumiRating: 8.9,
      rating: 0,
    });
    const anime = makeSeries({
      id: 'a1',
      title: '芙莉莲',
      mediaType: 'tv',
      seriesType: 'anime',
      rating: 8.2,
    });
    const tv = makeSeries({
      id: 't1',
      title: '辐射',
      mediaType: 'tv',
      seriesType: 'standard',
      rating: 7.9,
    });
    const list = [movie, manga, anime, tv];
    const baseOpts = { query: '', statusFilter: 'all' as const, sortBy: 'title' as const };

    expect(filterAndSortSeries(list, { ...baseOpts, genreFilter: '__manga__' }).map((s) => s.id)).toEqual(['c1']);
    expect(filterAndSortSeries(list, { ...baseOpts, genreFilter: '__tv__' }).map((s) => s.id)).toEqual(['t1']);
    expect(filterAndSortSeries(list, { ...baseOpts, genreFilter: '__anime__' }).map((s) => s.id)).toEqual(['a1']);
    expect(filterAndSortSeries(list, { ...baseOpts, genreFilter: '__standard__' }).map((s) => s.id)).toEqual(['t1', 'm1']);

    expect(filterAndSortSeries(list, { ...baseOpts, query: '九井谅子' }).map((s) => s.id)).toEqual(['c1']);
    expect(filterAndSortSeries(list, { ...baseOpts, query: 'kadokawa' }).map((s) => s.id)).toEqual(['c1']);
    expect(filterAndSortSeries(list, { ...baseOpts, query: 'dune collection' }).map((s) => s.id)).toEqual(['m1']);

    expect(filterAndSortSeries(list, { ...baseOpts, sortBy: 'rating' }).map((s) => s.id)).toEqual([
      'c1',
      'm1',
      'a1',
      't1',
    ]);
  });

  test('normalizeBootstrapPayload defaults nullable writers and authors arrays', () => {
    const raw = {
      workspace: {
        series: [{ id: 's1', title: 'Test', writers: null, authors: undefined }],
        catalog: [{ catalogId: 'c1', title: 'Cat', writers: undefined, authors: null }],
      },
    } as unknown as BootstrapPayload;

    const normalized = normalizeBootstrapPayload(raw);
    expect(normalized.workspace.series[0].writers).toEqual([]);
    expect(normalized.workspace.series[0].authors).toEqual([]);
    expect(normalized.workspace.catalog[0].writers).toEqual([]);
    expect(normalized.workspace.catalog[0].authors).toEqual([]);
  });
});
