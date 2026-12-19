import { useMemo, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Bookmark,
  BookmarkCheck,
  CheckSquare,
  FolderSearch,
  FolderSync,
  Frame,
  ImagePlus,
  LayoutGrid,
  List,
  Loader2,
  Plus,
  Search,
  Square,
  Star,
  Trash2,
} from 'lucide-react';
import type {
  AIScanJob,
  QualityProfile,
  RootFolder,
  Series,
  SeriesFilterOptions,
} from '@/types';
import { computeSeriesStats, filterAndSortSeries } from '@/lib/helpers';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { useI18n } from '@/i18n/context';
import { BUILTIN_POSTERS, SeriesPoster } from './SeriesPoster';
import { GlassSelect } from './GlassSelect';

interface SeriesLibraryViewProps {
  series: Series[];
  qualityProfiles: QualityProfile[];
  rootFolders: RootFolder[];
  enableImageProxy?: boolean;
  canEdit: boolean;
  onSelectSeries: (seriesId: string) => void;
  onToggleMonitor: (seriesId: string) => void;
  onOpenAddSeries: () => void;
  onTriggerMissingSearch: (seriesId: string) => void;
  onOpenPosterPicker?: (series: Series) => void;
  onOpenBatchRename?: (seriesIds: string[]) => void;
  onOpenAIScan?: () => void;
  backgroundScanJob?: AIScanJob | null;
  onMassEdit: (payload: {
    seriesIds: string[];
    monitored?: boolean;
    qualityProfileId?: string;
    rootFolder?: string;
    delete?: boolean;
    deleteFiles?: boolean;
  }) => Promise<void>;
}

type LibraryViewMode = 'posters' | 'immersive' | 'table';
type PosterSize = 'large' | 'medium' | 'compact';

const VIEW_MODES: readonly LibraryViewMode[] = ['posters', 'immersive', 'table'];
const POSTER_SIZES: readonly PosterSize[] = ['large', 'medium', 'compact'];

const STORAGE_VIEW_KEY = 'jumai-library-view';
const STORAGE_SIZE_KEY = 'jumai-library-poster-size';

const STATUS_TAB_ORDER: Array<SeriesFilterOptions['statusFilter']> = [
  'all',
  'continuing',
  'ended',
  'missing',
  'unmonitored',
];

const GENERIC_NETWORKS = new Set([
  '豆瓣剧集',
  '豆瓣电影',
  'Streaming',
  'TMDB',
  '未知',
  'Unknown',
  '',
]);

import { readStoredChoice, writeStoredValue } from '@/lib/storage';

function getPosterGridClasses(size: PosterSize, immersive: boolean): string {
  if (size === 'large') {
    return immersive
      ? 'grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-4 xl:grid-cols-5 gap-4 sm:gap-5'
      : 'grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-4 xl:grid-cols-5 gap-5 sm:gap-6';
  }
  if (size === 'compact') {
    return immersive
      ? 'grid grid-cols-3 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-6 xl:grid-cols-7 2xl:grid-cols-8 gap-2.5 sm:gap-3'
      : 'grid grid-cols-3 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-6 xl:grid-cols-7 2xl:grid-cols-8 gap-3 sm:gap-4';
  }
  return immersive
    ? 'grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7 gap-3.5 sm:gap-4'
    : 'grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7 gap-4 sm:gap-5';
}

interface PosterWallTileProps {
  item: Series;
  priority: boolean;
  immersive: boolean;
  enableImageProxy: boolean;
  canEdit: boolean;
  massMode: boolean;
  isChecked: boolean;
  onSelect: () => void;
  onToggleChecked: () => void;
  onToggleMonitor: () => void;
  onTriggerMissingSearch: () => void;
  onOpenPosterPicker?: () => void;
}

function PosterWallTile({
  item,
  priority,
  immersive,
  enableImageProxy,
  canEdit,
  massMode,
  isChecked,
  onSelect,
  onToggleChecked,
  onToggleMonitor,
  onTriggerMissingSearch,
  onOpenPosterPicker,
}: PosterWallTileProps) {
  const { locale, tr, localizeText } = useI18n();

  const stats = computeSeriesStats(item);
  const denominator = Math.max(1, stats.monitoredEpisodes || stats.totalEpisodes);
  const pct = Math.min(
    100,
    Math.round((stats.downloadedEpisodes / denominator) * 100)
  );

  const barColor = !item.monitored
    ? 'bg-slate-400'
    : stats.missingEpisodes > 0
      ? 'bg-amber-400'
      : stats.downloadingEpisodes > 0
        ? 'bg-sky-400'
        : 'bg-emerald-400';

  const isComplete =
    stats.totalEpisodes > 0 && stats.downloadedEpisodes >= stats.totalEpisodes;

  let badgeLabel = '';
  let badgeClass = '';
  const isManga = item.mediaType === 'manga' || item.seriesType === 'manga';
  const isMovie = item.mediaType === 'movie';
  if (!item.monitored) {
    badgeLabel = tr('未监控', 'Paused');
    badgeClass = 'glass-poster-pill text-white/80';
  } else if (stats.downloadingEpisodes > 0) {
    badgeLabel = tr(
      `下载中 ${stats.downloadingEpisodes}`,
      `DL ${stats.downloadingEpisodes}`
    );
    badgeClass = 'glass-poster-pill !border-sky-300/45 text-sky-200';
  } else if (stats.missingEpisodes > 0) {
    badgeLabel = tr(`缺 ${stats.missingEpisodes}`, `Miss ${stats.missingEpisodes}`);
    badgeClass = 'glass-poster-pill !border-amber-300/45 text-amber-200';
  } else if (isComplete) {
    badgeLabel = isMovie
      ? tr('已入库', 'Ready')
      : isManga
        ? tr('全话', 'Complete')
        : tr('全集', 'Complete');
    badgeClass = 'glass-poster-pill !border-emerald-300/45 text-emerald-200';
  }

  const compactStatusText = !item.monitored
    ? tr('已暂停', 'Paused')
    : stats.missingEpisodes > 0
      ? isManga
        ? tr(`缺 ${stats.missingEpisodes} 话`, `${stats.missingEpisodes} missing`)
        : tr(`缺 ${stats.missingEpisodes} 集`, `${stats.missingEpisodes} missing`)
      : stats.downloadingEpisodes > 0
        ? tr('下载中', 'Downloading')
        : isComplete
          ? isMovie
            ? tr('已入库', 'Downloaded')
            : isManga
              ? tr(`全 ${stats.totalEpisodes} 话`, `All ${stats.totalEpisodes}`)
              : tr(`全 ${stats.totalEpisodes} 集`, `All ${stats.totalEpisodes}`)
          : isManga
            ? item.volumesCount && item.chaptersCount
              ? `${item.volumesCount}卷/${item.chaptersCount}话`
              : `${stats.downloadedEpisodes}/${stats.totalEpisodes}`
            : `${stats.downloadedEpisodes}/${stats.totalEpisodes}`;

  const statusTextColor = !item.monitored
    ? 'text-slate-400'
    : stats.missingEpisodes > 0
      ? 'text-amber-600'
      : stats.downloadingEpisodes > 0
        ? 'text-sky-600'
        : isComplete
          ? 'text-emerald-600'
          : 'text-slate-500';

  const displayRating =
    item.doubanRating ||
    item.bangumiRating ||
    item.anilistRating ||
    item.imdbRating ||
    item.rating ||
    0;
  const ratingSourceLabel = item.doubanRating
    ? '豆瓣'
    : item.bangumiRating
      ? 'BGM'
      : item.anilistRating
        ? 'AL'
        : item.imdbRating
          ? 'IMDb'
          : '';
  const isDoubanScore = Boolean(ratingSourceLabel);

  const shortType = isMovie
    ? tr('电影', 'Movie')
    : isManga
      ? tr('漫画', 'Manga')
      : item.seriesType === 'anime'
        ? tr('动漫', 'Anime')
        : item.seriesType === 'daily'
          ? tr('日播', 'Daily')
          : tr('剧集', 'Series');

  const net = (item.network ?? '').trim();
  const cleanMeta =
    net && !GENERIC_NETWORKS.has(net)
      ? net
      : (item.genres ?? []).length > 0
        ? localizeText(item.genres[0])
        : shortType;

  const displayTitle =
    locale === 'en-US' && item.originalTitle ? item.originalTitle : item.title;
  const handlePrimaryClick = massMode ? onToggleChecked : onSelect;

  return (
    <article className="group relative flex flex-col">
      <div className="relative">
        <div
          aria-hidden="true"
          className="pointer-events-none absolute -inset-1 rounded-2xl opacity-0 blur-xl transition-opacity duration-300 group-hover:opacity-30 dark:group-hover:opacity-45"
          style={{ backgroundColor: item.accentHue || '#0EA5E9' }}
        />

        <div
          className={`relative aspect-[2/3] w-full overflow-hidden rounded-xl sm:rounded-2xl transition-all duration-300 ease-out will-change-transform ${
            isChecked
              ? 'ring-2 ring-sky-500 -translate-y-1 shadow-[0_18px_36px_-10px_rgba(14,165,233,0.40)]'
              : 'ring-1 ring-slate-900/12 dark:ring-white/12 shadow-[0_12px_28px_-10px_rgba(15,23,42,0.34)] dark:shadow-[0_18px_38px_-12px_rgba(0,0,0,0.82)] group-hover:-translate-y-1.5 group-hover:ring-sky-400/55 dark:group-hover:ring-sky-400/45 group-hover:shadow-[0_24px_46px_-12px_rgba(15,23,42,0.46)]'
          }`}
        >
          <button
            type="button"
            onClick={handlePrimaryClick}
            aria-label={tr(`查看 ${displayTitle} 详情`, `View ${displayTitle}`)}
            className="block h-full w-full text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-500"
          >
            <SeriesPoster
              posterKey={item.posterKey}
              posterUrl={item.posterUrl}
              enableImageProxy={enableImageProxy}
              title={displayTitle}
              originalTitle={item.originalTitle}
              year={item.year}
              network={item.network}
              mediaType={item.mediaType}
              accentHue={item.accentHue}
              priority={priority}
              className="h-full w-full"
            />

            <div
              aria-hidden="true"
              className="pointer-events-none absolute inset-0 rounded-[inherit] ring-1 ring-inset ring-white/15"
            />
            <div
              aria-hidden="true"
              className={`pointer-events-none absolute inset-x-0 bottom-0 transition-opacity duration-300 ${
                immersive
                  ? 'h-32 bg-gradient-to-t from-slate-950/95 via-slate-950/55 to-transparent opacity-95'
                  : 'h-24 bg-gradient-to-t from-slate-950/85 via-slate-950/25 to-transparent opacity-65 group-hover:opacity-95'
              }`}
            />
          </button>

          {massMode ? (
            <button
              type="button"
              onClick={onToggleChecked}
              aria-label={
                isChecked
                  ? tr(`取消选择 ${displayTitle}`, `Unselect ${displayTitle}`)
                  : tr(`选择 ${displayTitle}`, `Select ${displayTitle}`)
              }
              className={`absolute left-2 top-2 flex h-7 w-7 items-center justify-center rounded-lg transition-all ${
                isChecked
                  ? 'glass-cta text-white'
                  : 'glass-poster-btn text-white/90'
              }`}
            >
              {isChecked ? (
                <CheckSquare className="h-4 w-4" />
              ) : (
                <Square className="h-4 w-4" />
              )}
            </button>
          ) : (
            displayRating > 0 && (
              <div
                title={
                  isDoubanScore
                    ? `${ratingSourceLabel} ${displayRating.toFixed(1)}`
                    : `TMDB ${displayRating.toFixed(1)}`
                }
                className="glass-poster-pill pointer-events-none absolute left-2 top-2 inline-flex items-center gap-1 rounded-lg px-1.5 py-0.5 font-mono text-[11px] font-semibold text-amber-300"
              >
                <Star className="h-2.5 w-2.5 fill-amber-400 text-amber-400" />
                <span className="tabular-nums">{displayRating.toFixed(1)}</span>
              </div>
            )
          )}

          {!massMode && (
            <>
              {badgeLabel && (
                <div
                  className={`pointer-events-none absolute right-2 top-2 rounded-lg px-1.5 py-0.5 font-mono text-[10px] font-semibold transition-opacity duration-200 ${badgeClass} ${
                    canEdit
                      ? 'group-hover:opacity-0 group-focus-within:opacity-0'
                      : ''
                  }`}
                >
                  {badgeLabel}
                </div>
              )}

              {canEdit && (
                <div className="absolute right-2 top-2 flex items-center gap-1 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity duration-200">
                  {item.monitored && stats.missingEpisodes > 0 && (
                    <button
                      type="button"
                      onClick={onTriggerMissingSearch}
                      aria-label={tr(
                        `检索 ${displayTitle} 缺失资源`,
                        `Search missing for ${displayTitle}`
                      )}
                      title={tr(
                        `检索缺失 (${stats.missingEpisodes} 集)`,
                        `Search missing (${stats.missingEpisodes})`
                      )}
                      className="glass-poster-btn flex h-7 w-7 items-center justify-center rounded-lg text-amber-300 hover:text-amber-200"
                    >
                      <Search className="h-3.5 w-3.5" />
                    </button>
                  )}
                  {onOpenPosterPicker && (
                    <button
                      type="button"
                      onClick={onOpenPosterPicker}
                      aria-label={tr(`更换 ${displayTitle} 海报`, `Change poster`)}
                      title={tr('更换海报', 'Change poster')}
                      className="glass-poster-btn flex h-7 w-7 items-center justify-center rounded-lg text-white/90 hover:text-sky-300"
                    >
                      <ImagePlus className="h-3.5 w-3.5" />
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={onToggleMonitor}
                    aria-label={
                      item.monitored
                        ? tr(`取消监控 ${displayTitle}`, `Unmonitor ${displayTitle}`)
                        : tr(`开启监控 ${displayTitle}`, `Monitor ${displayTitle}`)
                    }
                    title={
                      item.monitored
                        ? tr('监控中（点击暂停）', 'Monitored (click to pause)')
                        : tr('未监控（点击开启）', 'Unmonitored (click to enable)')
                    }
                    className={`glass-poster-btn flex h-7 w-7 items-center justify-center rounded-lg ${
                      item.monitored
                        ? 'text-sky-300 hover:text-sky-200'
                        : 'text-white/75 hover:text-white'
                    }`}
                  >
                    {item.monitored ? (
                      <BookmarkCheck className="h-3.5 w-3.5" />
                    ) : (
                      <Bookmark className="h-3.5 w-3.5" />
                    )}
                  </button>
                </div>
              )}
            </>
          )}

          {immersive ? (
            <div className="pointer-events-none absolute inset-x-0 bottom-0 p-3">
              <p className="text-sm font-bold text-white line-clamp-1 drop-shadow-sm">
                {displayTitle}
              </p>
              <div className="mt-0.5 flex items-center justify-between gap-2 text-[11px] text-white/75">
                <span className="truncate">
                  {item.year} · {cleanMeta}
                </span>
                <span className="shrink-0 font-mono tabular-nums text-white/85">
                  {stats.totalEpisodes > 0
                    ? `${stats.downloadedEpisodes}/${stats.totalEpisodes}`
                    : shortType}
                </span>
              </div>
            </div>
          ) : (
            <div className="pointer-events-none absolute inset-x-2.5 bottom-2 flex items-center justify-between gap-2">
              <span className="glass-poster-pill rounded-md px-1.5 py-0.5 text-[10px] font-medium text-white/95 opacity-0 group-hover:opacity-100 transition-opacity duration-200 truncate">
                {shortType}
                {item.genres?.[0] ? ` · ${localizeText(item.genres[0])}` : ''}
              </span>
              {stats.totalEpisodes > 0 && (
                <span className="ml-auto font-mono text-[10px] font-medium text-white/85 tabular-nums drop-shadow-sm">
                  {stats.downloadedEpisodes}/{stats.totalEpisodes}
                </span>
              )}
            </div>
          )}

          {pct > 0 && (
            <div className="pointer-events-none absolute inset-x-0 bottom-0 h-[3px] bg-black/30">
              <div
                className={`h-full transition-all duration-300 ${barColor}`}
                style={{ width: `${pct}%` }}
              />
            </div>
          )}
        </div>
      </div>

      {!immersive && (
        <div className="pt-2.5 px-0.5">
          <button
            type="button"
            onClick={handlePrimaryClick}
            className="block w-full text-left text-[13px] sm:text-sm font-semibold text-slate-900 group-hover:text-sky-600 transition-colors line-clamp-1"
          >
            {displayTitle}
          </button>
          <div className="mt-0.5 flex items-center justify-between gap-2 text-[11px] text-slate-500">
            <span className="truncate">
              {item.year} · {cleanMeta}
            </span>
            <span
              className={`shrink-0 font-mono tabular-nums font-medium ${statusTextColor}`}
            >
              {compactStatusText}
            </span>
          </div>
        </div>
      )}
    </article>
  );
}

export function SeriesLibraryView({
  series,
  qualityProfiles,
  rootFolders,
  enableImageProxy = true,
  canEdit,
  onSelectSeries,
  onToggleMonitor,
  onOpenAddSeries,
  onTriggerMissingSearch,
  onOpenPosterPicker,
  onOpenBatchRename,
  onOpenAIScan,
  backgroundScanJob,
  onMassEdit,
}: SeriesLibraryViewProps) {
  const { locale, tr, localizeText } = useI18n();
  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] =
    useState<SeriesFilterOptions['statusFilter']>('all');
  const [genreFilter, setGenreFilter] = useState<string>('all');
  const [tabDirection, setTabDirection] = useState<1 | -1>(1);
  const [hasSwitched, setHasSwitched] = useState(false);
  const [sortBy, setSortBy] = useState<SeriesFilterOptions['sortBy']>('title');

  const [viewMode, setViewMode] = useState<LibraryViewMode>(() =>
    typeof window !== 'undefined'
      ? readStoredChoice(STORAGE_VIEW_KEY, VIEW_MODES, 'posters')
      : 'posters'
  );
  const [posterSize, setPosterSize] = useState<PosterSize>(() =>
    typeof window !== 'undefined'
      ? readStoredChoice(STORAGE_SIZE_KEY, POSTER_SIZES, 'medium')
      : 'medium'
  );

  const [massMode, setMassMode] = useState(false);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [batchProfileId, setBatchProfileId] = useState('');
  const [batchRootFolder, setBatchRootFolder] = useState('');
  const [confirmBatchDelete, setConfirmBatchDelete] = useState(false);
  const [batchDeleteFiles, setBatchDeleteFiles] = useState(true);

  const statusTabs: Array<{
    id: SeriesFilterOptions['statusFilter'];
    label: string;
  }> = [
    { id: 'all', label: tr('全部', 'All') },
    { id: 'continuing', label: tr('连载中', 'Continuing') },
    { id: 'ended', label: tr('已完结', 'Ended') },
    { id: 'missing', label: tr('缺失剧集', 'Missing') },
    { id: 'unmonitored', label: tr('未监控', 'Unmonitored') },
  ];

  const posterSizeLabels: Record<PosterSize, string> = {
    large: tr('大', 'L'),
    medium: tr('中', 'M'),
    compact: tr('小', 'S'),
  };

  const [bindStatusTabs, statusRect, statusAnimate] =
    useSlidingIndicator(statusFilter);
  const [bindSizeTabs, sizeRect, sizeAnimate] =
    useSlidingIndicator(posterSize);
  const [bindViewTabs, viewRect, viewAnimate] = useSlidingIndicator(viewMode);

  const handleStatusTabChange = (next: SeriesFilterOptions['statusFilter']) => {
    const prevIdx = STATUS_TAB_ORDER.indexOf(statusFilter);
    const nextIdx = STATUS_TAB_ORDER.indexOf(next);
    setTabDirection(nextIdx >= prevIdx ? 1 : -1);
    setHasSwitched(true);
    setStatusFilter(next);
  };

  const handleViewModeChange = (next: LibraryViewMode) => {
    const prevIdx = VIEW_MODES.indexOf(viewMode);
    const nextIdx = VIEW_MODES.indexOf(next);
    setTabDirection(nextIdx >= prevIdx ? 1 : -1);
    setHasSwitched(true);
    setViewMode(next);
    writeStoredValue(STORAGE_VIEW_KEY, next);
  };

  const handlePosterSizeChange = (next: PosterSize) => {
    setPosterSize(next);
    writeStoredValue(STORAGE_SIZE_KEY, next);
  };

  const profileMap = useMemo(
    () => new Map(qualityProfiles.map((p) => [p.id, p.name])),
    [qualityProfiles]
  );

  const categorySummary = useMemo(() => {
    let tvCount = 0;
    let movieCount = 0;
    let animeCount = 0;
    let mangaCount = 0;
    const genreCounts = new Map<string, number>();

    for (const item of series) {
      if (item.mediaType === 'movie') {
        movieCount += 1;
      } else if (item.mediaType === 'manga' || item.seriesType === 'manga') {
        mangaCount += 1;
      } else if (item.seriesType === 'anime') {
        animeCount += 1;
      } else {
        tvCount += 1;
      }
      for (const g of item.genres ?? []) {
        const clean = g.trim();
        if (clean) {
          genreCounts.set(clean, (genreCounts.get(clean) ?? 0) + 1);
        }
      }
    }

    const topGenres = [...genreCounts.entries()]
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-CN'))
      .slice(0, 8)
      .map(([name]) => name);

    return { tvCount, movieCount, animeCount, mangaCount, topGenres };
  }, [series]);

  const filteredSeries = useMemo(
    () =>
      filterAndSortSeries(series, {
        query,
        statusFilter,
        genreFilter,
        sortBy,
      }),
    [series, query, statusFilter, genreFilter, sortBy]
  );

  const toggleSelected = (id: string) => {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]
    );
  };

  const selectAllFiltered = () => {
    if (selectedIds.length === filteredSeries.length) {
      setSelectedIds([]);
    } else {
      setSelectedIds(filteredSeries.map((s) => s.id));
    }
  };

  let totalMonitored = 0;
  let totalDownloadedEps = 0;
  let totalMissingEps = 0;
  let totalStorageGB = 0;

  for (const item of series) {
    if (item.monitored) totalMonitored += 1;
    const st = computeSeriesStats(item);
    totalDownloadedEps += st.downloadedEpisodes;
    totalMissingEps += st.missingEpisodes;
    totalStorageGB += st.sizeGB;
  }

  return (
    <div className="space-y-5">
      {series.length > 0 && (
        <section
          aria-label={tr('媒体库概览统计', 'Library overview statistics')}
          className="glass-panel flex flex-wrap items-center justify-between gap-3 rounded-2xl px-4 py-2.5 text-xs"
        >
          <div className="flex flex-wrap items-center gap-x-5 gap-y-1">
            <span className="text-slate-600">
              {tr('监控影视', 'Monitored')}{' '}
              <strong className="font-mono tabular-nums text-slate-900">
                {totalMonitored}/{series.length}
              </strong>
            </span>
            <span className="text-slate-600">
              {tr('已入库', 'Downloaded')}{' '}
              <strong className="font-mono tabular-nums text-emerald-600">
                {totalDownloadedEps}
              </strong>{' '}
              {tr('集', 'eps')}
            </span>
            <span className="text-slate-600">
              {tr('待补全', 'Missing')}{' '}
              <strong className="font-mono tabular-nums text-amber-600">
                {totalMissingEps}
              </strong>{' '}
              {tr('集', 'eps')}
            </span>
            <span className="text-slate-600">
              {tr('媒体空间', 'Storage')}{' '}
              <strong className="font-mono tabular-nums text-slate-900">
                {totalStorageGB.toFixed(1)} GB
              </strong>
            </span>
          </div>

          <span className="font-mono tabular-nums text-slate-500">
            {filteredSeries.length === series.length
              ? tr(`共 ${series.length} 部影视`, `${series.length} titles`)
              : tr(
                  `已筛选 ${filteredSeries.length} / ${series.length} 部`,
                  `Showing ${filteredSeries.length} / ${series.length}`
                )}
          </span>
        </section>
      )}

      <div className="space-y-3">
        <div className="flex flex-col gap-3 xl:flex-row xl:items-center xl:justify-between">
          <div className="flex flex-wrap items-center gap-2.5">
            <div className="relative w-full sm:w-64">
              <Search
                className="pointer-events-none absolute left-3.5 top-1/2 z-10 h-4 w-4 -translate-y-1/2 text-slate-400"
                aria-hidden="true"
              />
              <input
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={tr(
                  '筛选剧名、演员、导演或标签...',
                  'Filter by title, cast, director, or tag...'
                )}
                aria-label={tr('筛选影视库', 'Filter library')}
                className="glass-control w-full rounded-xl py-2 pl-10 pr-3 text-sm text-slate-900 placeholder:text-slate-400 focus:border-sky-500/70 focus:outline-none focus:ring-2 focus:ring-sky-500/20"
              />
            </div>

            <div
              ref={bindStatusTabs}
              role="tablist"
              aria-label={tr('影视状态筛选', 'Status filter')}
              className="glass-control relative flex items-center gap-1 rounded-xl p-1 overflow-x-auto"
            >
              {statusRect.ready && (
                <motion.div
                  aria-hidden="true"
                  initial={false}
                  animate={{
                    x: statusRect.left,
                    width: statusRect.width,
                  }}
                  transition={
                    statusAnimate
                      ? { type: 'spring', stiffness: 400, damping: 32, mass: 0.8 }
                      : { duration: 0 }
                  }
                  className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-lg"
                />
              )}
              {statusTabs.map((tab) => {
                const active = statusFilter === tab.id;
                return (
                  <button
                    key={tab.id}
                    data-indicator-key={tab.id}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    onClick={() => handleStatusTabChange(tab.id)}
                    className={`relative z-10 px-3 py-1.5 text-xs font-medium rounded-lg transition-colors whitespace-nowrap shrink-0 ${
                      active
                        ? 'text-slate-900 font-semibold'
                        : 'text-slate-600 hover:text-slate-900'
                    }`}
                  >
                    {tab.label}
                  </button>
                );
              })}
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            {canEdit && onOpenAIScan && (
              <button
                type="button"
                onClick={onOpenAIScan}
                className={`inline-flex items-center gap-1.5 rounded-xl px-3 py-2 text-xs font-semibold transition-colors whitespace-nowrap ${
                  backgroundScanJob?.status === 'running'
                    ? 'glass-nav-active text-sky-700'
                    : 'glass-control text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]'
                }`}
              >
                {backgroundScanJob?.status === 'running' ? (
                  <>
                    <Loader2 className="h-3.5 w-3.5 animate-spin text-sky-600" />
                    {backgroundScanJob.totalCandidates > 0
                      ? tr(
                          `后台扫描中 (${backgroundScanJob.currentIndex}/${backgroundScanJob.totalCandidates})`,
                          `Scanning (${backgroundScanJob.currentIndex}/${backgroundScanJob.totalCandidates})`
                        )
                      : tr('后台扫描中...', 'Scanning...')}
                  </>
                ) : backgroundScanJob &&
                  !backgroundScanJob.applyResult &&
                  (backgroundScanJob.preview?.groups?.length ?? 0) > 0 ? (
                  <>
                    <FolderSearch className="h-3.5 w-3.5 text-emerald-600" />
                    {tr(
                      `扫描待确认 (${backgroundScanJob.preview?.groups?.length ?? 0})`,
                      `Review Scan (${backgroundScanJob.preview?.groups?.length ?? 0})`
                    )}
                  </>
                ) : (
                  <>
                    <FolderSearch className="h-3.5 w-3.5 text-sky-600" />
                    {tr('AI 扫描入库', 'AI Path Scan')}
                  </>
                )}
              </button>
            )}

            {canEdit && (
              <button
                type="button"
                onClick={() => {
                  setMassMode((v) => !v);
                  setSelectedIds([]);
                  setConfirmBatchDelete(false);
                }}
                className={`inline-flex items-center gap-1.5 rounded-xl px-3 py-2 text-xs font-medium transition-colors whitespace-nowrap ${
                  massMode
                    ? 'glass-nav-active text-sky-700 font-semibold'
                    : 'glass-control text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]'
                }`}
              >
                <CheckSquare className="h-3.5 w-3.5" />
                {massMode
                  ? tr('退出批量编辑', 'Exit Mass Edit')
                  : tr('批量管理', 'Mass Edit')}
              </button>
            )}

            <div className="flex items-center gap-1.5 text-xs text-slate-600 whitespace-nowrap shrink-0">
              <GlassSelect
                value={sortBy}
                onChange={(val) =>
                  setSortBy(val as SeriesFilterOptions['sortBy'])
                }
                ariaLabel={tr('排序方式', 'Sort by')}
                size="sm"
                align="right"
                className="min-w-[116px] py-2 rounded-xl"
                options={[
                  { value: 'title', label: tr('按标题', 'By Title') },
                  { value: 'rating', label: tr('按评分', 'By Rating') },
                  { value: 'year', label: tr('按年份', 'By Year') },
                  { value: 'missing', label: tr('按缺失数', 'By Missing') },
                  { value: 'size', label: tr('按占用空间', 'By Size') },
                  { value: 'addedAt', label: tr('按添加时间', 'By Added Date') },
                ]}
              />
            </div>

            {viewMode !== 'table' && (
              <div
                ref={bindSizeTabs}
                role="group"
                aria-label={tr('海报尺寸', 'Poster size')}
                className="glass-control relative flex items-center gap-0.5 rounded-xl p-1"
              >
                {sizeRect.ready && (
                  <motion.div
                    aria-hidden="true"
                    initial={false}
                    animate={{ x: sizeRect.left, width: sizeRect.width }}
                    transition={
                      sizeAnimate
                        ? {
                            type: 'spring',
                            stiffness: 420,
                            damping: 32,
                            mass: 0.78,
                          }
                        : { duration: 0 }
                    }
                    className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-lg"
                  />
                )}
                {POSTER_SIZES.map((sz) => {
                  const active = posterSize === sz;
                  return (
                    <button
                      key={sz}
                      data-indicator-key={sz}
                      type="button"
                      onClick={() => handlePosterSizeChange(sz)}
                      aria-pressed={active}
                      title={`${posterSizeLabels[sz]}`}
                      className={`relative z-10 rounded-lg px-2 py-1 text-[11px] font-medium transition-colors ${
                        active
                          ? 'text-sky-700 font-semibold'
                          : 'text-slate-500 hover:text-slate-900'
                      }`}
                    >
                      {posterSizeLabels[sz]}
                    </button>
                  );
                })}
              </div>
            )}

            <div
              ref={bindViewTabs}
              className="glass-control relative flex items-center gap-1 rounded-xl p-1"
              role="group"
              aria-label={tr('视图切换', 'View mode')}
            >
              {viewRect.ready && (
                <motion.div
                  aria-hidden="true"
                  initial={false}
                  animate={{
                    x: viewRect.left,
                    width: viewRect.width,
                  }}
                  transition={
                    viewAnimate
                      ? { type: 'spring', stiffness: 420, damping: 32, mass: 0.8 }
                      : { duration: 0 }
                  }
                  className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-lg"
                />
              )}
              <button
                data-indicator-key="posters"
                type="button"
                onClick={() => handleViewModeChange('posters')}
                aria-label={tr('标准海报墙视图', 'Poster wall')}
                title={tr('标准海报墙', 'Poster wall')}
                aria-pressed={viewMode === 'posters'}
                className={`relative z-10 p-1.5 rounded-lg transition-colors ${
                  viewMode === 'posters'
                    ? 'text-sky-600'
                    : 'text-slate-500 hover:text-slate-900'
                }`}
              >
                <LayoutGrid className="h-4 w-4" />
              </button>
              <button
                data-indicator-key="immersive"
                type="button"
                onClick={() => handleViewModeChange('immersive')}
                aria-label={tr('沉浸纯海报墙视图', 'Immersive poster wall')}
                title={tr('沉浸纯海报墙', 'Immersive poster wall')}
                aria-pressed={viewMode === 'immersive'}
                className={`relative z-10 p-1.5 rounded-lg transition-colors ${
                  viewMode === 'immersive'
                    ? 'text-sky-600'
                    : 'text-slate-500 hover:text-slate-900'
                }`}
              >
                <Frame className="h-4 w-4" />
              </button>
              <button
                data-indicator-key="table"
                type="button"
                onClick={() => handleViewModeChange('table')}
                aria-label={tr('紧凑列表视图', 'Table list')}
                title={tr('紧凑列表', 'Table list')}
                aria-pressed={viewMode === 'table'}
                className={`relative z-10 p-1.5 rounded-lg transition-colors ${
                  viewMode === 'table'
                    ? 'text-sky-600'
                    : 'text-slate-500 hover:text-slate-900'
                }`}
              >
                <List className="h-4 w-4" />
              </button>
            </div>
          </div>
        </div>

        {series.length > 0 && (
          <div
            role="group"
            aria-label={tr('影视分类与题材筛选', 'Media type & genre filter')}
            className="flex items-center gap-1.5 overflow-x-auto pb-1"
          >
            <button
              type="button"
              onClick={() => setGenreFilter('all')}
              className={`rounded-full px-3 py-1 text-xs transition-colors whitespace-nowrap shrink-0 ${
                genreFilter === 'all'
                  ? 'glass-nav-active text-sky-700 font-semibold'
                  : 'glass-control text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr(`全部影视 (${series.length})`, `All (${series.length})`)}
            </button>
            {categorySummary.tvCount > 0 && (
              <button
                type="button"
                onClick={() => setGenreFilter('__tv__')}
                className={`rounded-full px-3 py-1 text-xs transition-colors whitespace-nowrap shrink-0 ${
                  genreFilter === '__tv__'
                    ? 'glass-nav-active text-sky-700 font-semibold'
                    : 'glass-control text-slate-600 hover:text-slate-900'
                }`}
              >
                {tr(
                  `剧集 (${categorySummary.tvCount})`,
                  `TV (${categorySummary.tvCount})`
                )}
              </button>
            )}
            {categorySummary.movieCount > 0 && (
              <button
                type="button"
                onClick={() => setGenreFilter('__movie__')}
                className={`rounded-full px-3 py-1 text-xs transition-colors whitespace-nowrap shrink-0 ${
                  genreFilter === '__movie__'
                    ? 'glass-nav-active text-sky-700 font-semibold'
                    : 'glass-control text-slate-600 hover:text-slate-900'
                }`}
              >
                {tr(
                  `电影 (${categorySummary.movieCount})`,
                  `Movies (${categorySummary.movieCount})`
                )}
              </button>
            )}
            {categorySummary.mangaCount > 0 && (
              <button
                type="button"
                onClick={() => setGenreFilter('__manga__')}
                className={`rounded-full px-3 py-1 text-xs transition-colors whitespace-nowrap shrink-0 ${
                  genreFilter === '__manga__'
                    ? 'glass-nav-active text-orange-700 font-semibold'
                    : 'glass-control text-slate-600 hover:text-slate-900'
                }`}
              >
                {tr(
                  `漫画 (${categorySummary.mangaCount})`,
                  `Manga (${categorySummary.mangaCount})`
                )}
              </button>
            )}
            {categorySummary.animeCount > 0 && (
              <button
                type="button"
                onClick={() => setGenreFilter('__anime__')}
                className={`rounded-full px-3 py-1 text-xs transition-colors whitespace-nowrap shrink-0 ${
                  genreFilter === '__anime__'
                    ? 'glass-nav-active text-sky-700 font-semibold'
                    : 'glass-control text-slate-600 hover:text-slate-900'
                }`}
              >
                {tr(
                  `动漫番剧 (${categorySummary.animeCount})`,
                  `Anime (${categorySummary.animeCount})`
                )}
              </button>
            )}

            {categorySummary.topGenres.length > 0 && (
              <span
                aria-hidden="true"
                className="mx-1 h-3.5 w-px bg-slate-900/12 shrink-0"
              />
            )}

            {categorySummary.topGenres.map((genre) => {
              const active = genreFilter === genre;
              return (
                <button
                  key={genre}
                  type="button"
                  onClick={() => setGenreFilter(active ? 'all' : genre)}
                  className={`rounded-full px-3 py-1 text-xs transition-colors whitespace-nowrap shrink-0 ${
                    active
                      ? 'glass-nav-active text-sky-700 font-semibold'
                      : 'glass-control text-slate-600 hover:text-slate-900'
                  }`}
                >
                  {localizeText(genre)}
                </button>
              );
            })}
          </div>
        )}
      </div>

      <AnimatePresence>
        {massMode && (
          <motion.div
            initial={{ opacity: 0, y: -10 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: -8 }}
            className="glass-panel rounded-2xl p-4 flex flex-col lg:flex-row lg:items-center justify-between gap-4"
          >
            <div className="flex items-center gap-3 text-xs">
              <button
                type="button"
                onClick={selectAllFiltered}
                className="glass-control inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
              >
                {selectedIds.length === filteredSeries.length &&
                filteredSeries.length > 0 ? (
                  <CheckSquare className="h-3.5 w-3.5 text-sky-600" />
                ) : (
                  <Square className="h-3.5 w-3.5 text-slate-400" />
                )}
                {tr(
                  `全选当前 (${selectedIds.length} / ${filteredSeries.length})`,
                  `Select All (${selectedIds.length} / ${filteredSeries.length})`
                )}
              </button>
              <span className="text-slate-500">
                {tr(
                  '点击海报或行勾选剧集后，可一键修改监控、画质、根目录或移除',
                  'Select titles to batch-toggle monitoring, quality profile, root folder, or remove'
                )}
              </span>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={selectedIds.length === 0}
                onClick={() =>
                  onMassEdit({ seriesIds: selectedIds, monitored: true })
                }
                className="glass-control rounded-lg px-3 py-1.5 text-xs font-medium text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-40"
              >
                {tr('批量开启监控', 'Monitor Selected')}
              </button>
              <button
                type="button"
                disabled={selectedIds.length === 0}
                onClick={() =>
                  onMassEdit({ seriesIds: selectedIds, monitored: false })
                }
                className="glass-control rounded-lg px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-40"
              >
                {tr('批量暂停监控', 'Unmonitor Selected')}
              </button>

              {onOpenBatchRename && (
                <button
                  type="button"
                  disabled={selectedIds.length === 0}
                  onClick={() => onOpenBatchRename(selectedIds)}
                  className="glass-control inline-flex items-center gap-1 rounded-lg px-3 py-1.5 text-xs font-medium text-teal-700 dark:text-teal-300 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-40"
                >
                  <FolderSync className="h-3.5 w-3.5" />
                  {tr('批量自动重命名', 'Batch Rename')}
                </button>
              )}

              <GlassSelect
                size="sm"
                value={batchProfileId}
                onChange={async (val) => {
                  setBatchProfileId(val);
                  if (val && selectedIds.length > 0) {
                    await onMassEdit({
                      seriesIds: selectedIds,
                      qualityProfileId: val,
                    });
                    setBatchProfileId('');
                  }
                }}
                options={[
                  { value: '', label: tr('批量设画质...', 'Set Quality...') },
                  ...qualityProfiles.map((p) => ({
                    value: p.id,
                    label: localizeText(p.name),
                  })),
                ]}
              />

              <GlassSelect
                size="sm"
                mono
                value={batchRootFolder}
                onChange={async (val) => {
                  setBatchRootFolder(val);
                  if (val && selectedIds.length > 0) {
                    await onMassEdit({
                      seriesIds: selectedIds,
                      rootFolder: val,
                    });
                    setBatchRootFolder('');
                  }
                }}
                options={[
                  { value: '', label: tr('批量改目录...', 'Set Root Folder...') },
                  ...rootFolders.map((r) => ({
                    value: r.path,
                    label: r.path,
                  })),
                ]}
              />

              {!confirmBatchDelete ? (
                <button
                  type="button"
                  disabled={selectedIds.length === 0}
                  onClick={() => {
                    setBatchDeleteFiles(true);
                    setConfirmBatchDelete(true);
                  }}
                  className="glass-control inline-flex items-center gap-1 rounded-lg px-3 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-500/15 disabled:opacity-40"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  {tr('移除所选', 'Remove Selected')}
                </button>
              ) : (
                <div className="inline-flex flex-wrap items-center gap-2 rounded-xl border border-rose-200 dark:border-rose-500/30 bg-rose-50/80 dark:bg-rose-500/10 px-2.5 py-1">
                  <label className="inline-flex items-center gap-1.5 text-xs font-medium text-rose-800 dark:text-rose-200 cursor-pointer select-none">
                    <input
                      type="checkbox"
                      checked={batchDeleteFiles}
                      onChange={(e) => setBatchDeleteFiles(e.target.checked)}
                      className="h-3.5 w-3.5 rounded border-rose-300 accent-rose-600"
                    />
                    {tr('同步删磁盘文件', 'Also delete disk files')}
                  </label>
                  <button
                    type="button"
                    onClick={() => setConfirmBatchDelete(false)}
                    className="rounded-md px-2 py-1 text-xs text-slate-600 hover:bg-white/70 dark:hover:bg-white/10"
                  >
                    {tr('取消', 'Cancel')}
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      await onMassEdit({
                        seriesIds: selectedIds,
                        delete: true,
                        deleteFiles: batchDeleteFiles,
                      });
                      setSelectedIds([]);
                      setConfirmBatchDelete(false);
                    }}
                    className="rounded-lg bg-rose-600 px-3 py-1 text-xs font-semibold text-white hover:bg-rose-500"
                  >
                    {batchDeleteFiles
                      ? tr(
                          `确认移除并删文件 (${selectedIds.length})`,
                          `Delete + Files (${selectedIds.length})`
                        )
                      : tr(
                          `仅移除记录 (${selectedIds.length})`,
                          `Remove Records (${selectedIds.length})`
                        )}
                  </button>
                </div>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>

      <div className="overflow-x-clip">
        <motion.div
          key={`${statusFilter}-${viewMode}`}
          initial={hasSwitched ? { x: tabDirection * 64 } : false}
          animate={{ x: 0 }}
          transition={{ type: 'spring', stiffness: 360, damping: 34, mass: 0.85 }}
        >
          {filteredSeries.length === 0 ? (
            <div className="glass-panel relative overflow-hidden flex flex-col items-center justify-center rounded-2xl px-6 py-14 text-center">
              {series.length === 0 && (
                <div
                  aria-hidden="true"
                  className="mb-6 flex items-end justify-center gap-3 opacity-75"
                >
                  {BUILTIN_POSTERS.slice(0, 5).map((p, i) => {
                    const rotateClass =
                      i === 0
                        ? '-rotate-6 translate-y-2 hidden sm:block'
                        : i === 1
                          ? '-rotate-3 translate-y-0.5'
                          : i === 2
                            ? 'scale-105 z-10'
                            : i === 3
                              ? 'rotate-3 translate-y-0.5'
                              : 'rotate-6 translate-y-2 hidden sm:block';
                    return (
                      <div
                        key={p.key}
                        className={`w-16 sm:w-20 aspect-[2/3] overflow-hidden rounded-xl border border-white/30 dark:border-white/15 shadow-lg ${rotateClass}`}
                      >
                        <img
                          src={p.url}
                          alt=""
                          className="h-full w-full object-cover opacity-80"
                        />
                      </div>
                    );
                  })}
                </div>
              )}

              <p className="text-base font-semibold text-slate-900">
                {series.length === 0
                  ? tr('影视海报墙等待点亮', 'Your Poster Wall Awaits')
                  : tr(
                      '当前筛选条件下没有匹配的影视',
                      'No titles match current filters'
                    )}
              </p>
              <p className="mt-1.5 max-w-md text-sm text-slate-600">
                {series.length === 0
                  ? tr(
                      '通过 TMDB / 豆瓣在线检索添加影视，或使用 AI 一键扫描本地视频目录自动识别入库。',
                      'Search TMDB / Douban online to add series, or run an AI path scan to import existing local video folders.'
                    )
                  : tr(
                      '可以清空关键词或切换分类/状态筛选，也可以直接添加新影视到海报墙。',
                      'Clear search keywords or switch filters, or add a new series to your library.'
                    )}
              </p>
              <div className="mt-5 flex flex-wrap items-center justify-center gap-3">
                {(query || statusFilter !== 'all' || genreFilter !== 'all') && (
                  <button
                    type="button"
                    onClick={() => {
                      setQuery('');
                      setStatusFilter('all');
                      setGenreFilter('all');
                    }}
                    className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] transition-colors whitespace-nowrap"
                  >
                    {tr('重置筛选', 'Reset Filters')}
                  </button>
                )}
                {canEdit && onOpenAIScan && (
                  <button
                    type="button"
                    onClick={onOpenAIScan}
                    className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] transition-all whitespace-nowrap"
                  >
                    <FolderSearch className="h-3.5 w-3.5 text-sky-600" />
                    {tr('AI 自动扫描路径导入', 'AI Auto Path Scan')}
                  </button>
                )}
                {canEdit && (
                  <button
                    type="button"
                    onClick={onOpenAddSeries}
                    className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white transition-all whitespace-nowrap"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    {tr('添加剧集', 'Add Series')}
                  </button>
                )}
              </div>
            </div>
          ) : viewMode !== 'table' ? (
            <div
              className={getPosterGridClasses(
                posterSize,
                viewMode === 'immersive'
              )}
            >
              {filteredSeries.map((item, idx) => (
                <PosterWallTile
                  key={item.id}
                  item={item}
                  priority={idx < 8}
                  immersive={viewMode === 'immersive'}
                  enableImageProxy={enableImageProxy}
                  canEdit={canEdit}
                  massMode={massMode}
                  isChecked={selectedIds.includes(item.id)}
                  onSelect={() => onSelectSeries(item.id)}
                  onToggleChecked={() => toggleSelected(item.id)}
                  onToggleMonitor={() => onToggleMonitor(item.id)}
                  onTriggerMissingSearch={() => onTriggerMissingSearch(item.id)}
                  onOpenPosterPicker={
                    onOpenPosterPicker
                      ? () => onOpenPosterPicker(item)
                      : undefined
                  }
                />
              ))}
            </div>
          ) : (
            <div className="glass-panel overflow-x-auto rounded-2xl">
              <table className="w-full text-left text-sm">
                <thead>
                  <tr className="border-b border-slate-900/10 bg-slate-900/[0.02] text-xs text-slate-500">
                    {massMode && <th className="py-3.5 pl-5 pr-2 w-10" />}
                    <th className="py-3.5 pl-5 pr-3 font-medium">
                      {tr('影视标题', 'Title')}
                    </th>
                    <th className="px-3 py-3.5 font-medium">
                      {tr('评分', 'Rating')}
                    </th>
                    <th className="px-3 py-3.5 font-medium">
                      {tr('类型 / 题材', 'Type / Genre')}
                    </th>
                    <th className="px-3 py-3.5 font-medium">
                      {tr('画质配置', 'Quality Profile')}
                    </th>
                    <th className="px-3 py-3.5 font-medium">
                      {tr('状态', 'Status')}
                    </th>
                    <th className="px-3 py-3.5 font-medium text-right">
                      {tr('分集进度', 'Episodes')}
                    </th>
                    <th className="px-3 py-3.5 font-medium text-right">
                      {tr('占用空间', 'Size')}
                    </th>
                    <th className="py-3.5 pl-3 pr-5 font-medium text-right">
                      {tr('操作', 'Actions')}
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-900/[0.07]">
                  {filteredSeries.map((item) => {
                    const stats = computeSeriesStats(item);
                    const isChecked = selectedIds.includes(item.id);
                    const displayTitle =
                      locale === 'en-US' && item.originalTitle
                        ? item.originalTitle
                        : item.title;
                    const shortType =
                      item.mediaType === 'movie'
                        ? tr('电影', 'Movie')
                        : item.seriesType === 'anime'
                          ? tr('动漫', 'Anime')
                          : item.seriesType === 'daily'
                            ? tr('日播', 'Daily')
                            : tr('剧集', 'Series');
                    const net = (item.network ?? '').trim();
                    const cleanTag =
                      net && !GENERIC_NETWORKS.has(net)
                        ? net
                        : item.genres.length > 0
                          ? localizeText(item.genres[0])
                          : shortType;

                    return (
                      <tr
                        key={item.id}
                        className="hover:bg-slate-900/[0.03] transition-colors"
                      >
                        {massMode && (
                          <td className="py-3.5 pl-5 pr-2">
                            <input
                              type="checkbox"
                              checked={isChecked}
                              onChange={() => toggleSelected(item.id)}
                              className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                            />
                          </td>
                        )}
                        <td className="py-3 pl-5 pr-3">
                          <div className="flex items-center gap-3">
                            <button
                              type="button"
                              onClick={() => onSelectSeries(item.id)}
                              aria-label={tr(
                                `查看 ${displayTitle} 详情`,
                                `View ${displayTitle}`
                              )}
                              className="w-9 aspect-[2/3] shrink-0 overflow-hidden rounded-md ring-1 ring-slate-900/10 dark:ring-white/15 shadow-sm"
                            >
                              <SeriesPoster
                                posterKey={item.posterKey}
                                posterUrl={item.posterUrl}
                                enableImageProxy={enableImageProxy}
                                title={displayTitle}
                                year={item.year}
                                mediaType={item.mediaType}
                                accentHue={item.accentHue}
                                showFallbackCaption={false}
                                hoverZoom={false}
                                className="h-full w-full"
                              />
                            </button>
                            <div className="min-w-0">
                              <button
                                type="button"
                                onClick={() => onSelectSeries(item.id)}
                                className="text-left font-medium text-slate-900 hover:text-sky-600 transition-colors"
                              >
                                {displayTitle}
                              </button>
                              <p className="text-xs text-slate-500 truncate">
                                {item.originalTitle} · {item.year}
                              </p>
                            </div>
                          </div>
                        </td>
                        <td className="px-3 py-3.5 text-xs font-mono whitespace-nowrap">
                          {item.doubanRating ? (
                            <span className="text-emerald-600 font-semibold">
                              {tr('豆瓣', 'Douban')} {item.doubanRating.toFixed(1)}
                            </span>
                          ) : item.bangumiRating ? (
                            <span className="text-pink-600 font-semibold">
                              BGM {item.bangumiRating.toFixed(1)}
                            </span>
                          ) : item.anilistRating ? (
                            <span className="text-indigo-600 font-semibold">
                              AL {item.anilistRating.toFixed(1)}
                            </span>
                          ) : item.imdbRating ? (
                            <span className="text-amber-600 font-semibold">
                              IMDb {item.imdbRating.toFixed(1)}
                            </span>
                          ) : item.rating ? (
                            <span className="text-sky-600 font-semibold">
                              TMDB {item.rating.toFixed(1)}
                            </span>
                          ) : (
                            <span className="text-slate-400">—</span>
                          )}
                        </td>
                        <td className="px-3 py-3.5 text-xs text-slate-700 whitespace-nowrap">
                          {shortType} ·{' '}
                          <span className="text-slate-500">{cleanTag}</span>
                        </td>
                        <td className="px-3 py-3.5 text-xs text-slate-700 whitespace-nowrap">
                          {localizeText(
                            profileMap.get(item.qualityProfileId) ??
                              tr('默认配置', 'Default')
                          )}
                        </td>
                        <td className="px-3 py-3.5 text-xs whitespace-nowrap">
                          {!item.monitored ? (
                            <span className="text-slate-500">
                              {tr('未监控', 'Unmonitored')}
                            </span>
                          ) : stats.missingEpisodes > 0 ? (
                            <span className="text-amber-600 font-medium">
                              {tr(
                                `缺失 ${stats.missingEpisodes} 集`,
                                `${stats.missingEpisodes} missing`
                              )}
                            </span>
                          ) : stats.downloadingEpisodes > 0 ? (
                            <span className="text-sky-600 font-medium">
                              {tr(
                                `下载中 ${stats.downloadingEpisodes} 集`,
                                `${stats.downloadingEpisodes} downloading`
                              )}
                            </span>
                          ) : (
                            <span className="text-emerald-600 font-medium">
                              {tr('已完备', 'Complete')}
                            </span>
                          )}
                        </td>
                        <td className="px-3 py-3.5 text-right font-mono text-xs tabular-nums text-slate-700">
                          {stats.downloadedEpisodes} / {stats.totalEpisodes}
                        </td>
                        <td className="px-3 py-3.5 text-right font-mono text-xs tabular-nums text-slate-700">
                          {stats.sizeGB.toFixed(1)} GB
                        </td>
                        <td className="py-3.5 pl-3 pr-5 text-right whitespace-nowrap">
                          {canEdit && (
                            <div className="inline-flex items-center gap-2">
                              <button
                                type="button"
                                onClick={() => onToggleMonitor(item.id)}
                                className="text-xs text-slate-600 hover:text-slate-900 px-2.5 py-1 rounded-lg hover:bg-slate-900/[0.06] transition-colors"
                              >
                                {item.monitored
                                  ? tr('暂停监控', 'Unmonitor')
                                  : tr('开启监控', 'Monitor')}
                              </button>
                              {stats.missingEpisodes > 0 && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    onTriggerMissingSearch(item.id)
                                  }
                                  className="text-xs text-sky-600 hover:text-sky-700 font-medium px-2.5 py-1 rounded-lg hover:bg-sky-500/10 transition-colors"
                                >
                                  {tr('检索缺失', 'Search Missing')}
                                </button>
                              )}
                            </div>
                          )}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </motion.div>
      </div>
    </div>
  );
}
