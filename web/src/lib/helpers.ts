import type {
  Episode,
  MediaNamingConfig,
  QualityProfile,
  QualityTier,
  Series,
  SeriesComputedStats,
  SeriesFilterOptions,
} from '@/types';
import { formatResolutionLabel, getTitleInitial } from './pinyin';

export const DEFAULT_SERIES_FOLDER_FORMAT = '{Title Initial}/{Series Title}({Year})';
export const DEFAULT_SEASON_FOLDER_FORMAT = 'Season {season:00}';
export const DEFAULT_EPISODE_FORMAT =
  '{Series Title}({Year}) - S{season:00}E{episode:00} - {Resolution}';

export const QUALITY_RANK: Record<QualityTier, number> = {
  SDTV: 1,
  'WEBDL-720p': 2,
  'Bluray-720p': 3,
  'WEBDL-1080p': 4,
  'Bluray-1080p': 5,
  'WEBDL-2160p': 6,
  'Remux-2160p': 7,
};

export function formatEpisodeCode(seasonNumber: number, episodeNumber: number): string {
  const s = String(seasonNumber).padStart(2, '0');
  const e = String(episodeNumber).padStart(2, '0');
  return `S${s}E${e}`;
}

export function computeSeriesStats(series: Series): SeriesComputedStats {
  let totalEpisodes = 0;
  let monitoredEpisodes = 0;
  let downloadedEpisodes = 0;
  let missingEpisodes = 0;
  let downloadingEpisodes = 0;
  let upcomingEpisodes = 0;
  let sizeGB = 0;
  let nextAirDate: string | null = null;

  for (const season of series.seasons ?? []) {
    for (const ep of season.episodes ?? []) {
      totalEpisodes += 1;
      if (ep.monitored) monitoredEpisodes += 1;
      if (ep.status === 'downloaded') {
        downloadedEpisodes += 1;
        sizeGB += ep.sizeGB ?? 0;
      } else if (ep.status === 'missing') {
        if (ep.monitored) missingEpisodes += 1;
      } else if (ep.status === 'downloading') {
        downloadingEpisodes += 1;
      } else if (ep.status === 'upcoming') {
        upcomingEpisodes += 1;
        if (!nextAirDate || ep.airDate < nextAirDate) {
          nextAirDate = ep.airDate;
        }
      }
    }
  }

  return {
    totalEpisodes,
    monitoredEpisodes,
    downloadedEpisodes,
    missingEpisodes,
    downloadingEpisodes,
    upcomingEpisodes,
    sizeGB: Number(sizeGB.toFixed(2)),
    nextAirDate,
  };
}

export function filterAndSortSeries(
  seriesList: Series[],
  options: SeriesFilterOptions
): Series[] {
  const q = options.query.trim().toLowerCase();
  const genreFilter = (options.genreFilter ?? 'all').trim();

  const filtered = seriesList.filter((item) => {
    if (q) {
      const haystack = `${item.title} ${item.originalTitle} ${item.network} ${item.year} ${(item.genres ?? []).join(' ')} ${(item.tags ?? []).join(' ')} ${(item.directors ?? []).join(' ')} ${(item.cast ?? []).join(' ')}`.toLowerCase();
      if (!haystack.includes(q)) return false;
    }

    if (genreFilter && genreFilter !== 'all') {
      if (genreFilter === '__movie__') {
        if (item.mediaType !== 'movie') return false;
      } else if (genreFilter === '__tv__') {
        if (item.mediaType === 'movie' || item.seriesType === 'anime') return false;
      } else if (genreFilter === '__anime__') {
        if (item.seriesType !== 'anime') return false;
      } else if (genreFilter === '__standard__') {
        if (item.seriesType !== 'standard') return false;
      } else if (!(item.genres ?? []).includes(genreFilter)) {
        return false;
      }
    }

    const stats = computeSeriesStats(item);
    switch (options.statusFilter) {
      case 'continuing':
        return item.status === 'continuing';
      case 'ended':
        return item.status === 'ended';
      case 'missing':
        return stats.missingEpisodes > 0;
      case 'unmonitored':
        return !item.monitored;
      case 'all':
      default:
        return true;
    }
  });

  return [...filtered].sort((a, b) => {
    const sa = computeSeriesStats(a);
    const sb = computeSeriesStats(b);
    const ra = a.doubanRating || a.rating || 0;
    const rb = b.doubanRating || b.rating || 0;
    switch (options.sortBy) {
      case 'year':
        return b.year - a.year || a.title.localeCompare(b.title, 'zh-CN');
      case 'rating':
        return rb - ra || a.title.localeCompare(b.title, 'zh-CN');
      case 'missing':
        return sb.missingEpisodes - sa.missingEpisodes || a.title.localeCompare(b.title, 'zh-CN');
      case 'size':
        return sb.sizeGB - sa.sizeGB;
      case 'addedAt':
        return b.addedAt.localeCompare(a.addedAt);
      case 'title':
      default:
        return a.title.localeCompare(b.title, 'zh-CN');
    }
  });
}

export interface EpisodeWithSeries {
  series: Series;
  episode: Episode;
}

export function getMissingEpisodes(seriesList: Series[]): EpisodeWithSeries[] {
  const result: EpisodeWithSeries[] = [];
  for (const series of seriesList ?? []) {
    if (!series.monitored) continue;
    for (const season of series.seasons ?? []) {
      for (const episode of season.episodes ?? []) {
        if (episode.monitored && episode.status === 'missing') {
          result.push({ series, episode });
        }
      }
    }
  }
  return result.sort((a, b) => b.episode.airDate.localeCompare(a.episode.airDate));
}

export interface CutoffUnmetItem extends EpisodeWithSeries {
  currentQuality: QualityTier;
  cutoffQuality: QualityTier;
  profileName: string;
}

export function getCutoffUnmetEpisodes(
  seriesList: Series[],
  profiles: QualityProfile[]
): CutoffUnmetItem[] {
  const profileMap = new Map((profiles ?? []).map((p) => [p.id, p]));
  const result: CutoffUnmetItem[] = [];

  for (const series of seriesList ?? []) {
    if (!series.monitored) continue;
    const profile = profileMap.get(series.qualityProfileId);
    if (!profile || !profile.upgradeAllowed) continue;
    const cutoffRank = QUALITY_RANK[profile.cutoff];

    for (const season of series.seasons ?? []) {
      for (const episode of season.episodes ?? []) {
        if (
          episode.monitored &&
          episode.status === 'downloaded' &&
          episode.quality &&
          QUALITY_RANK[episode.quality] < cutoffRank
        ) {
          result.push({
            series,
            episode,
            currentQuality: episode.quality,
            cutoffQuality: profile.cutoff,
            profileName: profile.name,
          });
        }
      }
    }
  }
  return result;
}

const RECOGNIZED_VIDEO_EXTS = new Set([
  '.mkv',
  '.mp4',
  '.avi',
  '.ts',
  '.m2ts',
  '.m4v',
  '.mov',
  '.webm',
  '.flv',
  '.wmv',
  '.rmvb',
  '.mpg',
  '.mpeg',
  '.iso',
]);

export function extractVideoExtension(pathOrName?: string): string {
  const clean = (pathOrName ?? '').trim();
  if (!clean) return '.mkv';
  const dotIdx = clean.lastIndexOf('.');
  if (dotIdx !== -1) {
    const ext = clean.slice(dotIdx).toLowerCase();
    if (RECOGNIZED_VIDEO_EXTS.has(ext)) return ext;
  }
  return '.mkv';
}

function sanitizePathTokenValue(
  val: string | undefined,
  replaceIllegalCharacters: boolean
): string {
  let clean = (val ?? '').trim();
  if (replaceIllegalCharacters) {
    clean = clean.replace(/[<>:"/\\|?*]/g, ' ');
  } else {
    clean = clean.replace(/[/\\]/g, ' ');
  }
  return clean.replace(/\s+/g, ' ').trim();
}

function sanitizeSinglePathSegment(
  raw: string,
  replaceIllegalCharacters: boolean
): string {
  let seg = raw.replaceAll('()', '').replaceAll('[]', '');
  if (replaceIllegalCharacters) {
    seg = seg.replace(/[<>:"/\\|?*]/g, ' ');
  } else {
    seg = seg.replace(/[/\\]/g, ' ');
  }
  return seg.replace(/\s+/g, ' ').trim();
}

export function formatSeriesFolder(
  template: string | undefined,
  series: Pick<
    Series,
    'title' | 'originalTitle' | 'year' | 'tmdbId' | 'imdbId'
  >,
  replaceIllegalCharacters = true
): string {
  const tmpl = (template ?? '').trim() || DEFAULT_SERIES_FOLDER_FORMAT;
  const cleanTitle = sanitizePathTokenValue(series.title, replaceIllegalCharacters);
  const cleanOrig =
    sanitizePathTokenValue(series.originalTitle, replaceIllegalCharacters) ||
    cleanTitle;
  const initialSource = (series.title ?? '').trim() || series.originalTitle;
  const initial = getTitleInitial(initialSource);
  const yearStr = series.year > 0 ? String(series.year) : '';
  const tmdbStr =
    series.tmdbId && series.tmdbId > 0 ? String(series.tmdbId) : '';
  const replaced = tmpl
    .replaceAll('{Title Initial}', initial)
    .replaceAll('{Initial}', initial)
    .replaceAll('{Series Title}', cleanTitle)
    .replaceAll('{Original Title}', cleanOrig)
    .replaceAll('{Series Year}', yearStr)
    .replaceAll('{Year}', yearStr)
    .replaceAll('{TmdbId}', tmdbStr)
    .replaceAll(
      '{ImdbId}',
      sanitizePathTokenValue(series.imdbId, replaceIllegalCharacters)
    );

  const segments = replaced
    .split('/')
    .map((part) => sanitizeSinglePathSegment(part, replaceIllegalCharacters))
    .filter((seg) => seg !== '' && seg !== '.' && seg !== '..');

  return segments.length > 0 ? segments.join('/') : 'Unknown Series';
}

export function formatSeasonFolder(
  template: string | undefined,
  seasonNumber: number,
  replaceIllegalCharacters = true
): string {
  const tmpl = (template ?? '').trim() || DEFAULT_SEASON_FOLDER_FORMAT;
  const replaced = tmpl
    .replaceAll('{season:00}', String(seasonNumber).padStart(2, '0'))
    .replaceAll('{season}', String(seasonNumber));
  const seg = sanitizeSinglePathSegment(replaced, replaceIllegalCharacters);
  if (!seg || seg === '.' || seg === '..') {
    return `Season ${String(seasonNumber).padStart(2, '0')}`;
  }
  return seg;
}

export function formatEpisodeFilename(
  template: string,
  sample: {
    seriesTitle: string;
    originalTitle?: string;
    year?: number;
    tmdbId?: number;
    imdbId?: string;
    seasonNumber: number;
    episodeNumber: number;
    episodeTitle: string;
    airDate?: string;
    quality: QualityTier;
    releaseGroup: string;
  },
  replaceIllegalCharacters = true,
  ext = '.mkv'
): string {
  const cleanTitle = sanitizePathTokenValue(
    sample.seriesTitle,
    replaceIllegalCharacters
  );
  const cleanOrig =
    sanitizePathTokenValue(sample.originalTitle, replaceIllegalCharacters) ||
    cleanTitle;
  const initialSource =
    (sample.seriesTitle ?? '').trim() || sample.originalTitle;
  const initial = getTitleInitial(initialSource);
  const yearStr = sample.year && sample.year > 0 ? String(sample.year) : '';
  const tmdbStr =
    sample.tmdbId && sample.tmdbId > 0 ? String(sample.tmdbId) : '';
  const cleanExt = ext.startsWith('.') ? ext : `.${ext}`;
  const quality = sample.quality || 'WEBDL-1080p';
  const resolution = formatResolutionLabel(quality);
  const grp =
    sanitizePathTokenValue(sample.releaseGroup, replaceIllegalCharacters) ||
    'WEB';

  const replaced = template
    .replaceAll('{Title Initial}', initial)
    .replaceAll('{Initial}', initial)
    .replaceAll('{Series Title}', cleanTitle)
    .replaceAll('{Original Title}', cleanOrig)
    .replaceAll('{Series Year}', yearStr)
    .replaceAll('{Year}', yearStr)
    .replaceAll('{TmdbId}', tmdbStr)
    .replaceAll(
      '{ImdbId}',
      sanitizePathTokenValue(sample.imdbId, replaceIllegalCharacters)
    )
    .replaceAll('{season:00}', String(sample.seasonNumber).padStart(2, '0'))
    .replaceAll('{season}', String(sample.seasonNumber))
    .replaceAll('{episode:00}', String(sample.episodeNumber).padStart(2, '0'))
    .replaceAll('{episode}', String(sample.episodeNumber))
    .replaceAll(
      '{Episode Title}',
      sanitizePathTokenValue(sample.episodeTitle, replaceIllegalCharacters)
    )
    .replaceAll('{Air-Date}', sample.airDate || '2026-12-08')
    .replaceAll('{Quality Full}', quality)
    .replaceAll('{Resolution}', resolution)
    .replaceAll('{Quality}', resolution)
    .replaceAll('{Release Group}', grp);

  const raw =
    sanitizeSinglePathSegment(replaced, replaceIllegalCharacters) || 'episode';
  return `${raw}${cleanExt}`;
}

export function buildExpectedEpisodePath(
  series: Series,
  episode: Episode,
  naming: MediaNamingConfig
): string {
  const root = series.rootFolder.replace(/\/+$/, '');
  const seriesDir = formatSeriesFolder(
    naming.seriesFolderFormat,
    series,
    naming.replaceIllegalCharacters
  );
  const seasonDir = formatSeasonFolder(
    naming.seasonFolderFormat,
    episode.seasonNumber,
    naming.replaceIllegalCharacters
  );
  const ext = extractVideoExtension(episode.filePath);
  if (!naming.renameEpisodes && episode.filePath) {
    const base = episode.filePath.split('/').pop() || '';
    return `${root}/${seriesDir}/${seasonDir}/${base}`;
  }
  let tmpl = naming.standardEpisodeFormat || DEFAULT_EPISODE_FORMAT;
  if (series.seriesType === 'anime' && naming.animeEpisodeFormat?.trim()) {
    tmpl = naming.animeEpisodeFormat;
  } else if (
    series.seriesType === 'daily' &&
    naming.dailyEpisodeFormat?.trim()
  ) {
    tmpl = naming.dailyEpisodeFormat;
  }
  const fileName = formatEpisodeFilename(
    tmpl,
    {
      seriesTitle: series.title,
      originalTitle: series.originalTitle,
      year: series.year,
      tmdbId: series.tmdbId,
      imdbId: series.imdbId,
      seasonNumber: episode.seasonNumber,
      episodeNumber: episode.episodeNumber,
      episodeTitle: episode.title,
      airDate: episode.airDate,
      quality: episode.quality ?? 'WEBDL-1080p',
      releaseGroup: episode.releaseGroup || 'WEB',
    },
    naming.replaceIllegalCharacters,
    ext
  );
  return `${root}/${seriesDir}/${seasonDir}/${fileName}`;
}
