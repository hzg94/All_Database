import { useEffect, useMemo, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Bookmark,
  BookmarkCheck,
  CheckSquare,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  Film,
  FolderSearch,
  FolderSync,
  Frame,
  ImagePlus,
  LayoutGrid,
  List,
  Plus,
  Search,
  Sparkles,
  Square,
  Star,
  Trash2,
  Tv,
} from 'lucide-react';
import type {
  QualityProfile,
  RootFolder,
  Series,
  SeriesFilterOptions,
} from '@/types';
import { resolveMediaImageUrl } from '@/api/client';
import { computeSeriesStats, filterAndSortSeries } from '@/lib/helpers';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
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
  onMassEdit: (payload: {
    seriesIds: string[];
    monitored?: boolean;
    qualityProfileId?: string;
    rootFolder?: string;
    delete?: boolean;
  }) => Promise<void>;
}

type LibraryViewMode = 'posters' | 'immersive' | 'table';
type PosterSize = 'large' | 'medium' | 'compact';

const VIEW_MODES: readonly LibraryViewMode[] = ['posters', 'immersive', 'table'];
const POSTER_SIZES: readonly PosterSize[] = ['large', 'medium', 'compact'];

const STORAGE_VIEW_KEY = 'jumai-library-view';
const STORAGE_SIZE_KEY = 'jumai-library-poster-size';
const STORAGE_SPOTLIGHT_KEY = 'jumai-library-spotlight';

const STATUS_TABS: Array<{
  id: SeriesFilterOptions['statusFilter'];
  label: string;
}> = [
  { id: 'all', label: '全部' },
  { id: 'continuing', label: '连载中' },
  { id: 'ended', label: '已完结' },
  { id: 'missing', label: '缺失剧集' },
  { id: 'unmonitored', label: '未监控' },
];

const POSTER_SIZE_LABELS: Record<PosterSize, string> = {
  large: '大',
  medium: '中',
  compact: '小',
};

const GENERIC_NETWORKS = new Set([
  '豆瓣剧集',
  '豆瓣电影',
  'Streaming',
  'TMDB',
  '未知',
  'Unknown',
  '',
]);

const BUILTIN_POSTER_URL_MAP: Record<string, string> = Object.fromEntries(
  BUILTIN_POSTERS.map((p) => [p.key, p.url])
);

function readStoredChoice<T extends string>(
  key: string,
  allowed: readonly T[],
  fallback: T
): T {
  try {
    const raw = window.localStorage.getItem(key) as T | null;
    if (raw && allowed.includes(raw)) return raw;
  } catch {
    // ignore storage errors
  }
  return fallback;
}

function readStoredBool(key: string, fallback: boolean): boolean {
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === 'true') return true;
    if (raw === 'false') return false;
  } catch {
    // ignore storage errors
  }
  return fallback;
}

function writeStoredValue(key: string, value: string) {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    // ignore storage errors
  }
}

function getShortMediaTypeLabel(item: Series): string {
  if (item.mediaType === 'movie') return '电影';
  if (item.seriesType === 'anime') return '动漫';
  if (item.seriesType === 'daily') return '日播';
  return '剧集';
}

function getFullMediaTypeLabel(item: Series): string {
  if (item.mediaType === 'movie') return '院线电影';
  if (item.seriesType === 'anime') return '动漫番剧';
  if (item.seriesType === 'daily') return '日播节目';
  return '剧集';
}

function getCleanPosterTag(item: Series): string {
  const net = (item.network ?? '').trim();
  if (net && !GENERIC_NETWORKS.has(net)) {
    return net;
  }
  if (item.genres.length > 0) {
    return item.genres[0];
  }
  return getShortMediaTypeLabel(item);
}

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

function computePosterVisualState(item: Series) {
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
  if (!item.monitored) {
    badgeLabel = '未监控';
    badgeClass = 'border-white/15 bg-slate-950/65 text-white/75';
  } else if (stats.downloadingEpisodes > 0) {
    badgeLabel = `下载中 ${stats.downloadingEpisodes}`;
    badgeClass = 'border-sky-400/35 bg-sky-950/75 text-sky-300';
  } else if (stats.missingEpisodes > 0) {
    badgeLabel = `缺 ${stats.missingEpisodes}`;
    badgeClass = 'border-amber-400/35 bg-slate-950/70 text-amber-300';
  } else if (isComplete) {
    badgeLabel = item.mediaType === 'movie' ? '已入库' : '全集';
    badgeClass = 'border-emerald-400/35 bg-slate-950/70 text-emerald-300';
  }

  const compactStatusText = !item.monitored
    ? '已暂停'
    : stats.missingEpisodes > 0
      ? `缺 ${stats.missingEpisodes} 集`
      : stats.downloadingEpisodes > 0
        ? `下载中`
        : isComplete
          ? item.mediaType === 'movie'
            ? '已入库'
            : `全 ${stats.totalEpisodes} 集`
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

  const displayRating = item.doubanRating || item.rating || 0;
  const isDoubanScore = Boolean(item.doubanRating);

  return {
    stats,
    pct,
    barColor,
    badgeLabel,
    badgeClass,
    compactStatusText,
    statusTextColor,
    displayRating,
    isDoubanScore,
  };
}

interface SpotlightBannerProps {
  items: Series[];
  index: number;
  onChangeIndex: (next: number) => void;
  onCollapse: () => void;
  enableImageProxy: boolean;
  canEdit: boolean;
  totalMonitored: number;
  totalCount: number;
  totalDownloadedEps: number;
  totalMissingEps: number;
  totalStorageGB: number;
  onSelectSeries: (id: string) => void;
  onTriggerMissingSearch: (id: string) => void;
  onOpenPosterPicker?: (series: Series) => void;
}

function SpotlightBanner({
  items,
  index,
  onChangeIndex,
  onCollapse,
  enableImageProxy,
  canEdit,
  totalMonitored,
  totalCount,
  totalDownloadedEps,
  totalMissingEps,
  totalStorageGB,
  onSelectSeries,
  onTriggerMissingSearch,
  onOpenPosterPicker,
}: SpotlightBannerProps) {
  const safeIdx = items.length > 0 ? index % items.length : 0;
  const spotlight = items[safeIdx];
  const [backdropFailed, setBackdropFailed] = useState(false);
  const [posterBgFailed, setPosterBgFailed] = useState(false);

  const backdropSrc = spotlight
    ? resolveMediaImageUrl(spotlight.backdropUrl, enableImageProxy)
    : undefined;
  const posterBgSrc = spotlight
    ? resolveMediaImageUrl(spotlight.posterUrl, enableImageProxy) ||
      (spotlight.posterKey !== 'typography'
        ? BUILTIN_POSTER_URL_MAP[spotlight.posterKey]
        : undefined)
    : undefined;

  useEffect(() => {
    setBackdropFailed(false);
    setPosterBgFailed(false);
  }, [spotlight?.id, backdropSrc, posterBgSrc]);

  if (!spotlight) return null;

  const stats = computeSeriesStats(spotlight);
  const displayRating = spotlight.doubanRating || spotlight.rating || 0;
  const ratingSource = spotlight.doubanRating ? '豆瓣' : 'TMDB';
  const hasRealBackdrop = Boolean(backdropSrc && !backdropFailed);
  const ambientSrc = hasRealBackdrop
    ? backdropSrc
    : !posterBgFailed
      ? posterBgSrc
      : undefined;

  return (
    <section
      aria-label="影库焦点推荐与统计概览"
      className="relative overflow-hidden rounded-2xl sm:rounded-3xl border border-slate-900/12 dark:border-white/12 bg-[#0b1120] shadow-[0_22px_52px_-20px_rgba(15,23,42,0.48)]"
    >
      {/* Cinema Backdrop Layer */}
      <AnimatePresence mode="wait">
        <motion.div
          key={spotlight.id}
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.45, ease: 'easeOut' }}
          aria-hidden="true"
          className="pointer-events-none absolute inset-0 overflow-hidden"
        >
          {ambientSrc && (
            <img
              src={ambientSrc}
              alt=""
              referrerPolicy="no-referrer"
              onError={() => {
                if (hasRealBackdrop) {
                  setBackdropFailed(true);
                } else {
                  setPosterBgFailed(true);
                }
              }}
              className={
                hasRealBackdrop
                  ? 'h-full w-full object-cover object-center opacity-70 scale-[1.02]'
                  : 'h-full w-full object-cover object-center opacity-50 blur-2xl scale-125'
              }
            />
          )}
          <div
            className="absolute inset-0"
            style={{
              backgroundImage: `radial-gradient(circle at 82% 20%, ${spotlight.accentHue || '#0EA5E9'}40 0%, transparent 58%)`,
            }}
          />
          <div className="absolute inset-0 bg-gradient-to-r from-slate-950/95 via-slate-950/78 to-slate-950/40" />
          <div className="absolute inset-0 bg-gradient-to-t from-slate-950/92 via-slate-950/20 to-slate-950/45" />
        </motion.div>
      </AnimatePresence>

      {/* Foreground Content */}
      <div className="relative z-10 flex flex-col lg:flex-row lg:items-end justify-between gap-5 p-4 sm:p-6">
        <div className="flex items-start sm:items-end gap-4 sm:gap-5 min-w-0 flex-1">
          <button
            type="button"
            onClick={() => onSelectSeries(spotlight.id)}
            aria-label={`打开焦点影视 ${spotlight.title}`}
            className="group relative w-20 sm:w-24 md:w-28 aspect-[2/3] shrink-0 overflow-hidden rounded-xl shadow-[0_16px_34px_-10px_rgba(0,0,0,0.8)] ring-1 ring-white/25 transition-transform duration-300 hover:scale-[1.03] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-400"
          >
            <SeriesPoster
              posterKey={spotlight.posterKey}
              posterUrl={spotlight.posterUrl}
              enableImageProxy={enableImageProxy}
              title={spotlight.title}
              originalTitle={spotlight.originalTitle}
              year={spotlight.year}
              network={spotlight.network}
              mediaType={spotlight.mediaType}
              accentHue={spotlight.accentHue}
              priority
              className="h-full w-full"
            />
          </button>

          <div className="min-w-0 flex-1 space-y-2">
            <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
              <span className="inline-flex items-center gap-1 rounded-full border border-white/20 bg-white/12 px-2.5 py-0.5 font-medium text-white backdrop-blur-md">
                <Sparkles className="h-3 w-3 text-sky-300" />
                焦点影墙
              </span>
              <span className="inline-flex items-center gap-1 rounded-full border border-white/15 bg-slate-950/50 px-2 py-0.5 text-white/85 backdrop-blur-md">
                {spotlight.mediaType === 'movie' ? (
                  <Film className="h-3 w-3 text-white/70" />
                ) : (
                  <Tv className="h-3 w-3 text-white/70" />
                )}
                {getFullMediaTypeLabel(spotlight)}
              </span>
              {displayRating > 0 && (
                <span className="inline-flex items-center gap-1 rounded-full border border-amber-400/30 bg-slate-950/55 px-2 py-0.5 font-mono font-semibold text-amber-300 backdrop-blur-md">
                  <Star className="h-3 w-3 fill-amber-400 text-amber-400" />
                  {ratingSource} {displayRating.toFixed(1)}
                </span>
              )}
              <span className="text-white/65 font-mono tabular-nums pl-0.5">
                {spotlight.year}
              </span>
              {spotlight.genres.length > 0 && (
                <span className="hidden sm:inline text-white/60 truncate">
                  · {spotlight.genres.slice(0, 3).join(' / ')}
                </span>
              )}
            </div>

            <div>
              <h2 className="text-xl sm:text-2xl font-bold tracking-tight text-white truncate">
                {spotlight.title}
              </h2>
              {spotlight.originalTitle &&
                spotlight.originalTitle !== spotlight.title && (
                  <p className="text-xs text-white/60 truncate">
                    {spotlight.originalTitle}
                  </p>
                )}
            </div>

            {spotlight.overview && (
              <p className="hidden sm:line-clamp-2 max-w-2xl text-xs sm:text-[13px] leading-relaxed text-white/75">
                {spotlight.overview}
              </p>
            )}

            <div className="flex flex-wrap items-center gap-2 pt-0.5">
              <button
                type="button"
                onClick={() => onSelectSeries(spotlight.id)}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-1.5 text-xs font-semibold text-white transition-all"
              >
                进入详情
                <ChevronRight className="h-3.5 w-3.5" />
              </button>

              {canEdit &&
                spotlight.monitored &&
                stats.missingEpisodes > 0 && (
                  <button
                    type="button"
                    onClick={() => onTriggerMissingSearch(spotlight.id)}
                    className="inline-flex items-center gap-1.5 rounded-full border border-white/20 bg-white/12 px-3.5 py-1.5 text-xs font-medium text-white backdrop-blur-md hover:bg-white/20 transition-colors"
                  >
                    <Search className="h-3.5 w-3.5 text-amber-300" />
                    补全缺失 ({stats.missingEpisodes})
                  </button>
                )}

              {canEdit && onOpenPosterPicker && (
                <button
                  type="button"
                  onClick={() => onOpenPosterPicker(spotlight)}
                  className="inline-flex items-center gap-1.5 rounded-full border border-white/15 bg-slate-950/45 px-3 py-1.5 text-xs font-medium text-white/85 backdrop-blur-md hover:bg-white/15 hover:text-white transition-colors"
                >
                  <ImagePlus className="h-3.5 w-3.5" />
                  换海报
                </button>
              )}
            </div>
          </div>
        </div>

        {/* Right HUD Stats & Controls */}
        <div className="flex flex-row lg:flex-col items-center lg:items-end justify-between gap-3 shrink-0 lg:self-stretch">
          <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
            <span className="rounded-full border border-white/12 bg-slate-950/55 px-2.5 py-1 font-mono tabular-nums text-white/85 backdrop-blur-md">
              监控 {totalMonitored}/{totalCount}
            </span>
            <span className="rounded-full border border-white/12 bg-slate-950/55 px-2.5 py-1 font-mono tabular-nums text-emerald-300 backdrop-blur-md">
              已入库 {totalDownloadedEps}
            </span>
            {totalMissingEps > 0 && (
              <span className="rounded-full border border-amber-400/25 bg-slate-950/55 px-2.5 py-1 font-mono tabular-nums text-amber-300 backdrop-blur-md">
                待补全 {totalMissingEps}
              </span>
            )}
            <span className="hidden sm:inline-flex rounded-full border border-white/12 bg-slate-950/55 px-2.5 py-1 font-mono tabular-nums text-white/75 backdrop-blur-md">
              {totalStorageGB.toFixed(1)} GB
            </span>
            <button
              type="button"
              onClick={onCollapse}
              title="收起焦点横幅"
              aria-label="收起焦点横幅"
              className="inline-flex items-center gap-1 rounded-full border border-white/15 bg-slate-950/55 px-2.5 py-1 text-white/70 hover:text-white hover:bg-white/15 backdrop-blur-md transition-colors"
            >
              <ChevronUp className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">收起</span>
            </button>
          </div>

          {items.length > 1 && (
            <div className="flex items-center gap-2">
              <div className="flex items-center gap-1">
                {items.map((it, i) => (
                  <button
                    key={it.id}
                    type="button"
                    aria-label={`切换焦点至 ${it.title}`}
                    onClick={() => onChangeIndex(i)}
                    className={`h-1.5 rounded-full transition-all ${
                      i === safeIdx
                        ? 'w-5 bg-white'
                        : 'w-1.5 bg-white/35 hover:bg-white/60'
                    }`}
                  />
                ))}
              </div>
              <div className="flex items-center gap-1">
                <button
                  type="button"
                  aria-label="上一部焦点影视"
                  onClick={() =>
                    onChangeIndex((safeIdx - 1 + items.length) % items.length)
                  }
                  className="flex h-7 w-7 items-center justify-center rounded-full border border-white/15 bg-slate-950/55 text-white/80 hover:bg-white/15 hover:text-white backdrop-blur-md transition-colors"
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  aria-label="下一部焦点影视"
                  onClick={() => onChangeIndex((safeIdx + 1) % items.length)}
                  className="flex h-7 w-7 items-center justify-center rounded-full border border-white/15 bg-slate-950/55 text-white/80 hover:bg-white/15 hover:text-white backdrop-blur-md transition-colors"
                >
                  <ChevronRight className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    </section>
  );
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
  const {
    stats,
    pct,
    barColor,
    badgeLabel,
    badgeClass,
    compactStatusText,
    statusTextColor,
    displayRating,
    isDoubanScore,
  } = computePosterVisualState(item);

  const cleanMeta = getCleanPosterTag(item);
  const shortType = getShortMediaTypeLabel(item);
  const handlePrimaryClick = massMode ? onToggleChecked : onSelect;

  return (
    <article className="group relative flex flex-col">
      <div className="relative">
        {/* Ambient Accent Aura on Hover */}
        <div
          aria-hidden="true"
          className="pointer-events-none absolute -inset-1 rounded-2xl opacity-0 blur-xl transition-opacity duration-300 group-hover:opacity-30 dark:group-hover:opacity-45"
          style={{ backgroundColor: item.accentHue || '#0EA5E9' }}
        />

        {/* Pure 2:3 Borderless Cinema Poster Frame */}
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
            aria-label={`查看 ${item.title} 详情`}
            className="block h-full w-full text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-500"
          >
            <SeriesPoster
              posterKey={item.posterKey}
              posterUrl={item.posterUrl}
              enableImageProxy={enableImageProxy}
              title={item.title}
              originalTitle={item.originalTitle}
              year={item.year}
              network={item.network}
              mediaType={item.mediaType}
              accentHue={item.accentHue}
              priority={priority}
              className="h-full w-full"
            />

            {/* Subtle top glass rim & bottom gradient scrim */}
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

          {/* Top-Left: Mass Checkbox or Compact Rating Pill */}
          {massMode ? (
            <button
              type="button"
              onClick={onToggleChecked}
              aria-label={isChecked ? `取消选择 ${item.title}` : `选择 ${item.title}`}
              className={`absolute left-2 top-2 flex h-7 w-7 items-center justify-center rounded-lg border backdrop-blur-md shadow-sm transition-colors ${
                isChecked
                  ? 'border-sky-400 bg-sky-500 text-white'
                  : 'border-white/25 bg-slate-950/65 text-white/85 hover:bg-slate-950/85'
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
                    ? `豆瓣评分 ${displayRating.toFixed(1)}`
                    : `TMDB 评分 ${displayRating.toFixed(1)}`
                }
                className="pointer-events-none absolute left-2 top-2 inline-flex items-center gap-1 rounded-lg border border-white/15 bg-slate-950/65 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-amber-300 backdrop-blur-md shadow-sm"
              >
                <Star className="h-2.5 w-2.5 fill-amber-400 text-amber-400" />
                <span className="tabular-nums">{displayRating.toFixed(1)}</span>
              </div>
            )
          )}

          {/* Top-Right: Status Pill (Idle) + Quick Action Dock (Hover/Focus) */}
          {!massMode && (
            <>
              {badgeLabel && (
                <div
                  className={`pointer-events-none absolute right-2 top-2 rounded-lg border px-1.5 py-0.5 font-mono text-[10px] font-semibold backdrop-blur-md shadow-sm transition-opacity duration-200 ${badgeClass} ${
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
                      aria-label={`检索 ${item.title} 缺失资源`}
                      title={`检索缺失 (${stats.missingEpisodes} 集)`}
                      className="flex h-7 w-7 items-center justify-center rounded-lg border border-white/20 bg-slate-950/75 text-amber-300 hover:bg-slate-950 hover:text-amber-200 backdrop-blur-md shadow-md transition-colors"
                    >
                      <Search className="h-3.5 w-3.5" />
                    </button>
                  )}
                  {onOpenPosterPicker && (
                    <button
                      type="button"
                      onClick={onOpenPosterPicker}
                      aria-label={`更换 ${item.title} 海报`}
                      title="更换海报"
                      className="flex h-7 w-7 items-center justify-center rounded-lg border border-white/20 bg-slate-950/75 text-white/90 hover:bg-slate-950 hover:text-sky-300 backdrop-blur-md shadow-md transition-colors"
                    >
                      <ImagePlus className="h-3.5 w-3.5" />
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={onToggleMonitor}
                    aria-label={
                      item.monitored
                        ? `取消监控 ${item.title}`
                        : `开启监控 ${item.title}`
                    }
                    title={item.monitored ? '监控中（点击暂停）' : '未监控（点击开启）'}
                    className={`flex h-7 w-7 items-center justify-center rounded-lg border border-white/20 bg-slate-950/75 backdrop-blur-md shadow-md transition-colors ${
                      item.monitored
                        ? 'text-sky-400 hover:bg-slate-950'
                        : 'text-white/70 hover:bg-slate-950 hover:text-white'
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

          {/* Bottom Inside Overlay */}
          {immersive ? (
            <div className="pointer-events-none absolute inset-x-0 bottom-0 p-3">
              <p className="text-sm font-bold text-white line-clamp-1 drop-shadow-sm">
                {item.title}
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
              <span className="rounded bg-white/15 px-1.5 py-0.5 text-[10px] font-medium text-white/90 backdrop-blur-md opacity-0 group-hover:opacity-100 transition-opacity duration-200 truncate">
                {shortType}
                {item.genres[0] ? ` · ${item.genres[0]}` : ''}
              </span>
              {stats.totalEpisodes > 0 && (
                <span className="ml-auto font-mono text-[10px] font-medium text-white/85 tabular-nums drop-shadow-sm">
                  {stats.downloadedEpisodes}/{stats.totalEpisodes}
                </span>
              )}
            </div>
          )}

          {/* Ultra-thin Edge Progress Bar (only when progress > 0) */}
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

      {/* Floating Borderless Caption Below Poster (Standard Poster Wall Mode) */}
      {!immersive && (
        <div className="pt-2.5 px-0.5">
          <button
            type="button"
            onClick={handlePrimaryClick}
            className="block w-full text-left text-[13px] sm:text-sm font-semibold text-slate-900 group-hover:text-sky-600 transition-colors line-clamp-1"
          >
            {item.title}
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
  onMassEdit,
}: SeriesLibraryViewProps) {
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
  const [showSpotlight, setShowSpotlight] = useState<boolean>(() =>
    typeof window !== 'undefined'
      ? readStoredBool(STORAGE_SPOTLIGHT_KEY, true)
      : true
  );
  const [spotlightIndex, setSpotlightIndex] = useState(0);

  // Mass Editor State
  const [massMode, setMassMode] = useState(false);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [batchProfileId, setBatchProfileId] = useState('');
  const [batchRootFolder, setBatchRootFolder] = useState('');
  const [confirmBatchDelete, setConfirmBatchDelete] = useState(false);

  const [bindStatusTabs, statusRect, statusAnimate] =
    useSlidingIndicator(statusFilter);
  const [bindViewTabs, viewRect, viewAnimate] = useSlidingIndicator(viewMode);

  const handleStatusTabChange = (next: SeriesFilterOptions['statusFilter']) => {
    const prevIdx = STATUS_TABS.findIndex((t) => t.id === statusFilter);
    const nextIdx = STATUS_TABS.findIndex((t) => t.id === next);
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

  const handleToggleSpotlight = (next: boolean) => {
    setShowSpotlight(next);
    writeStoredValue(STORAGE_SPOTLIGHT_KEY, String(next));
  };

  const profileMap = useMemo(
    () => new Map(qualityProfiles.map((p) => [p.id, p.name])),
    [qualityProfiles]
  );

  const categorySummary = useMemo(() => {
    let tvCount = 0;
    let movieCount = 0;
    let animeCount = 0;
    const genreCounts = new Map<string, number>();

    for (const item of series) {
      if (item.mediaType === 'movie') {
        movieCount += 1;
      } else if (item.seriesType === 'anime') {
        animeCount += 1;
      } else {
        tvCount += 1;
      }
      for (const g of item.genres) {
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

    return { tvCount, movieCount, animeCount, topGenres };
  }, [series]);

  const spotlightItems = useMemo(() => {
    return [...series]
      .sort((a, b) => {
        const aBack = a.backdropUrl ? 1 : 0;
        const bBack = b.backdropUrl ? 1 : 0;
        if (bBack !== aBack) return bBack - aBack;
        const aRating = a.doubanRating || a.rating || 0;
        const bRating = b.doubanRating || b.rating || 0;
        if (bRating !== aRating) return bRating - aRating;
        return b.addedAt.localeCompare(a.addedAt);
      })
      .slice(0, 6);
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
      {/* Cinema Spotlight Banner or Collapsed Slim Stats Bar */}
      {series.length > 0 &&
        (showSpotlight ? (
          <SpotlightBanner
            items={spotlightItems}
            index={spotlightIndex}
            onChangeIndex={setSpotlightIndex}
            onCollapse={() => handleToggleSpotlight(false)}
            enableImageProxy={enableImageProxy}
            canEdit={canEdit}
            totalMonitored={totalMonitored}
            totalCount={series.length}
            totalDownloadedEps={totalDownloadedEps}
            totalMissingEps={totalMissingEps}
            totalStorageGB={totalStorageGB}
            onSelectSeries={onSelectSeries}
            onTriggerMissingSearch={onTriggerMissingSearch}
            onOpenPosterPicker={onOpenPosterPicker}
          />
        ) : (
          <section
            aria-label="媒体库概览统计"
            className="glass-panel flex flex-wrap items-center justify-between gap-3 rounded-2xl px-4 py-2.5 text-xs"
          >
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
              <span className="text-slate-600">
                监控影视{' '}
                <strong className="font-mono tabular-nums text-slate-900">
                  {totalMonitored}/{series.length}
                </strong>
              </span>
              <span className="text-slate-600">
                已入库{' '}
                <strong className="font-mono tabular-nums text-emerald-600">
                  {totalDownloadedEps}
                </strong>{' '}
                集
              </span>
              <span className="text-slate-600">
                待补全{' '}
                <strong className="font-mono tabular-nums text-amber-600">
                  {totalMissingEps}
                </strong>{' '}
                集
              </span>
              <span className="text-slate-600">
                媒体空间{' '}
                <strong className="font-mono tabular-nums text-slate-900">
                  {totalStorageGB.toFixed(1)} GB
                </strong>
              </span>
            </div>

            <button
              type="button"
              onClick={() => handleToggleSpotlight(true)}
              className="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-medium text-sky-700 hover:bg-sky-500/10 transition-colors"
            >
              <Sparkles className="h-3.5 w-3.5" />
              展开焦点横幅
              <ChevronDown className="h-3.5 w-3.5" />
            </button>
          </section>
        ))}

      {/* Poster Wall Filter & Control Toolbar */}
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
                placeholder="筛选剧名、演员、导演或标签..."
                aria-label="筛选影视库"
                className="glass-control w-full rounded-xl py-2 pl-10 pr-3 text-sm text-slate-900 placeholder:text-slate-400 focus:border-sky-500/70 focus:outline-none focus:ring-2 focus:ring-sky-500/20"
              />
            </div>

            <div
              ref={bindStatusTabs}
              role="tablist"
              aria-label="影视状态筛选"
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
              {STATUS_TABS.map((tab) => {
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
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] transition-colors whitespace-nowrap"
              >
                <FolderSearch className="h-3.5 w-3.5 text-sky-600" />
                AI 扫描入库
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
                {massMode ? '退出批量编辑' : '批量管理'}
              </button>
            )}

            <div className="flex items-center gap-1.5 text-xs text-slate-600 whitespace-nowrap shrink-0">
              <GlassSelect
                value={sortBy}
                onChange={(val) =>
                  setSortBy(val as SeriesFilterOptions['sortBy'])
                }
                ariaLabel="排序方式"
                size="sm"
                align="right"
                className="min-w-[112px] py-2 rounded-xl"
                options={[
                  { value: 'title', label: '按标题' },
                  { value: 'rating', label: '按评分' },
                  { value: 'year', label: '按年份' },
                  { value: 'missing', label: '按缺失数' },
                  { value: 'size', label: '按占用空间' },
                  { value: 'addedAt', label: '按添加时间' },
                ]}
              />
            </div>

            {/* Poster Size / Density Control */}
            {viewMode !== 'table' && (
              <div
                role="group"
                aria-label="海报尺寸"
                className="glass-control flex items-center gap-0.5 rounded-xl p-1"
              >
                {POSTER_SIZES.map((sz) => {
                  const active = posterSize === sz;
                  return (
                    <button
                      key={sz}
                      type="button"
                      onClick={() => handlePosterSizeChange(sz)}
                      aria-pressed={active}
                      title={`${POSTER_SIZE_LABELS[sz]}尺寸海报`}
                      className={`rounded-lg px-2 py-1 text-[11px] font-medium transition-colors ${
                        active
                          ? 'glass-active-pill text-sky-700 font-semibold'
                          : 'text-slate-500 hover:text-slate-900'
                      }`}
                    >
                      {POSTER_SIZE_LABELS[sz]}
                    </button>
                  );
                })}
              </div>
            )}

            {/* 3-Way View Switcher: Standard Poster Wall / Immersive Poster Wall / Table */}
            <div
              ref={bindViewTabs}
              className="glass-control relative flex items-center gap-1 rounded-xl p-1"
              role="group"
              aria-label="视图切换"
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
                aria-label="标准海报墙视图"
                title="标准海报墙"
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
                aria-label="沉浸纯海报墙视图"
                title="沉浸纯海报墙"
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
                aria-label="紧凑列表视图"
                title="紧凑列表"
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

        {/* Media Type & Genre Category Filter Strip */}
        {series.length > 0 && (
          <div
            role="group"
            aria-label="影视分类与题材筛选"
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
              全部影视 ({series.length})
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
                剧集 ({categorySummary.tvCount})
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
                电影 ({categorySummary.movieCount})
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
                动漫番剧 ({categorySummary.animeCount})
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
                  {genre}
                </button>
              );
            })}
          </div>
        )}
      </div>

      {/* Mass Editor Toolbar */}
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
                全选当前 ({selectedIds.length} / {filteredSeries.length})
              </button>
              <span className="text-slate-500">
                点击海报或行勾选剧集后，可一键修改监控、画质、根目录或移除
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
                批量开启监控
              </button>
              <button
                type="button"
                disabled={selectedIds.length === 0}
                onClick={() =>
                  onMassEdit({ seriesIds: selectedIds, monitored: false })
                }
                className="glass-control rounded-lg px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-40"
              >
                批量暂停监控
              </button>

              {onOpenBatchRename && (
                <button
                  type="button"
                  disabled={selectedIds.length === 0}
                  onClick={() => onOpenBatchRename(selectedIds)}
                  className="glass-control inline-flex items-center gap-1 rounded-lg px-3 py-1.5 text-xs font-medium text-teal-700 dark:text-teal-300 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-40"
                >
                  <FolderSync className="h-3.5 w-3.5" />
                  批量自动重命名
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
                  { value: '', label: '批量设画质...' },
                  ...qualityProfiles.map((p) => ({
                    value: p.id,
                    label: p.name,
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
                  { value: '', label: '批量改目录...' },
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
                  onClick={() => setConfirmBatchDelete(true)}
                  className="glass-control inline-flex items-center gap-1 rounded-lg px-3 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-500/15 disabled:opacity-40"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  移除所选
                </button>
              ) : (
                <button
                  type="button"
                  onClick={async () => {
                    await onMassEdit({ seriesIds: selectedIds, delete: true });
                    setSelectedIds([]);
                    setConfirmBatchDelete(false);
                  }}
                  className="rounded-lg bg-rose-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-rose-500"
                >
                  确认移除 ({selectedIds.length})
                </button>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>

      {/* Main Content Area: Poster Wall / Immersive Wall / Table */}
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
                  ? '影视海报墙等待点亮'
                  : '当前筛选条件下没有匹配的影视'}
              </p>
              <p className="mt-1.5 max-w-md text-sm text-slate-600">
                {series.length === 0
                  ? '通过 TMDB / 豆瓣在线检索添加影视，或使用 AI 一键扫描本地视频目录自动识别入库。'
                  : '可以清空关键词或切换分类/状态筛选，也可以直接添加新影视到海报墙。'}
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
                    重置筛选
                  </button>
                )}
                {canEdit && onOpenAIScan && (
                  <button
                    type="button"
                    onClick={onOpenAIScan}
                    className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] transition-all whitespace-nowrap"
                  >
                    <FolderSearch className="h-3.5 w-3.5 text-sky-600" />
                    AI 自动扫描路径导入
                  </button>
                )}
                {canEdit && (
                  <button
                    type="button"
                    onClick={onOpenAddSeries}
                    className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white transition-all whitespace-nowrap"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    添加剧集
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
                    <th className="py-3.5 pl-5 pr-3 font-medium">影视标题</th>
                    <th className="px-3 py-3.5 font-medium">评分</th>
                    <th className="px-3 py-3.5 font-medium">类型 / 题材</th>
                    <th className="px-3 py-3.5 font-medium">画质配置</th>
                    <th className="px-3 py-3.5 font-medium">状态</th>
                    <th className="px-3 py-3.5 font-medium text-right">
                      分集进度
                    </th>
                    <th className="px-3 py-3.5 font-medium text-right">
                      占用空间
                    </th>
                    <th className="py-3.5 pl-3 pr-5 font-medium text-right">
                      操作
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-900/[0.07]">
                  {filteredSeries.map((item) => {
                    const stats = computeSeriesStats(item);
                    const isChecked = selectedIds.includes(item.id);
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
                              aria-label={`查看 ${item.title} 详情`}
                              className="w-9 aspect-[2/3] shrink-0 overflow-hidden rounded-md ring-1 ring-slate-900/10 dark:ring-white/15 shadow-sm"
                            >
                              <SeriesPoster
                                posterKey={item.posterKey}
                                posterUrl={item.posterUrl}
                                enableImageProxy={enableImageProxy}
                                title={item.title}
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
                                {item.title}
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
                              豆瓣 {item.doubanRating.toFixed(1)}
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
                          {getShortMediaTypeLabel(item)} ·{' '}
                          <span className="text-slate-500">
                            {getCleanPosterTag(item)}
                          </span>
                        </td>
                        <td className="px-3 py-3.5 text-xs text-slate-700 whitespace-nowrap">
                          {profileMap.get(item.qualityProfileId) ?? '默认配置'}
                        </td>
                        <td className="px-3 py-3.5 text-xs whitespace-nowrap">
                          {!item.monitored ? (
                            <span className="text-slate-500">未监控</span>
                          ) : stats.missingEpisodes > 0 ? (
                            <span className="text-amber-600 font-medium">
                              缺失 {stats.missingEpisodes} 集
                            </span>
                          ) : stats.downloadingEpisodes > 0 ? (
                            <span className="text-sky-600 font-medium">
                              下载中 {stats.downloadingEpisodes} 集
                            </span>
                          ) : (
                            <span className="text-emerald-600 font-medium">
                              已完备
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
                                {item.monitored ? '暂停监控' : '开启监控'}
                              </button>
                              {stats.missingEpisodes > 0 && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    onTriggerMissingSearch(item.id)
                                  }
                                  className="text-xs text-sky-600 hover:text-sky-700 font-medium px-2.5 py-1 rounded-lg hover:bg-sky-500/10 transition-colors"
                                >
                                  检索缺失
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
