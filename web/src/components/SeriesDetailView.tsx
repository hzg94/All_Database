import { useEffect, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  ArrowLeft,
  Bookmark,
  BookmarkCheck,
  ChevronDown,
  ChevronRight,
  ExternalLink,
  FileVideo,
  FileX,
  FolderOpen,
  FolderSync,
  ImagePlus,
  Link2,
  Loader2,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Star,
  Trash2,
  UserSearch,
  Users,
} from 'lucide-react';
import { resolveMediaImageUrl } from '@/api/client';
import type {
  CatalogSeriesItem,
  Episode,
  MediaNamingConfig,
  MetadataConfig,
  QualityProfile,
  RootFolder,
  Series,
  SeriesStatus,
  SeriesType,
} from '@/types';
import {
  buildExpectedEpisodePath,
  computeSeriesStats,
  formatEpisodeCode,
  formatSeriesFolder,
} from '@/lib/helpers';
import { convertEpisodeAirSlot, normalizeTimezone } from '@/lib/timezone';
import { useI18n } from '@/i18n/context';
import { BUILTIN_POSTERS, SeriesPoster } from './SeriesPoster';
import { GlassSelect } from './GlassSelect';
import { MetadataMatchModal } from './MetadataMatchModal';

interface SeriesDetailViewProps {
  series: Series;
  qualityProfiles: QualityProfile[];
  rootFolders: RootFolder[];
  naming?: MediaNamingConfig;
  metadataConfig?: MetadataConfig;
  timezone?: string;
  canEdit: boolean;
  onOpenFileManager?: (
    currentPath: string,
    onSelect: (path: string) => void
  ) => void;
  onOpenManageFiles?: (initialPath?: string) => void;
  onOpenPosterPicker?: (series: Series) => void;
  onBack: () => void;
  onToggleSeriesMonitor: (seriesId: string) => void;
  onToggleSeasonMonitor: (seriesId: string, seasonNumber: number) => void;
  onSearchSeasonMissing: (seriesId: string, seasonNumber: number) => void;
  onToggleEpisodeMonitor: (seriesId: string, episodeId: string) => void;
  onDeleteEpisodeFile: (
    seriesId: string,
    episodeId: string
  ) => void | Promise<void>;
  onAutoSearchEpisode: (seriesId: string, episodeId: string) => void;
  onOpenInteractiveSearch: (series: Series, episode: Episode) => void;
  onOpenManualBind?: (series: Series, episode?: Episode) => void;
  onOpenRenamePreview?: (seriesId: string, seasonNumber?: number) => void;
  onQuickRenameEpisode?: (seriesId: string, episodeId: string) => Promise<void>;
  onSearchAllMissing: (seriesId: string) => void;
  onRefreshMetadata: (seriesId: string) => void;
  onMatchMetadata?: (
    seriesId: string,
    item: CatalogSeriesItem,
    overwriteTitle: boolean
  ) => Promise<void>;
  onUpdateSettings: (
    seriesId: string,
    updates: {
      qualityProfileId: string;
      rootFolder: string;
      seriesType: SeriesType;
      status: SeriesStatus;
      monitored: boolean;
      overview: string;
      posterUrl?: string;
      tags?: string[];
    }
  ) => void;
  onDeleteSeries: (
    seriesId: string,
    deleteFiles?: boolean
  ) => void | Promise<void>;
}

export function SeriesDetailView({
  series,
  qualityProfiles,
  rootFolders,
  naming,
  metadataConfig,
  timezone,
  canEdit,
  onOpenFileManager,
  onOpenManageFiles,
  onOpenPosterPicker,
  onBack,
  onToggleSeriesMonitor,
  onToggleSeasonMonitor,
  onSearchSeasonMissing,
  onToggleEpisodeMonitor,
  onDeleteEpisodeFile,
  onAutoSearchEpisode,
  onOpenInteractiveSearch,
  onOpenManualBind,
  onOpenRenamePreview,
  onQuickRenameEpisode,
  onSearchAllMissing,
  onRefreshMetadata,
  onMatchMetadata,
  onUpdateSettings,
  onDeleteSeries,
}: SeriesDetailViewProps) {
  const { locale, tr, localizeText } = useI18n();
  const effectiveTimezone = normalizeTimezone(timezone);

  const [expandedSeasons, setExpandedSeasons] = useState<number[]>(() =>
    series.seasons.map((s) => s.seasonNumber)
  );
  const [editing, setEditing] = useState(false);
  const [matchOpen, setMatchOpen] = useState(false);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const [deleteFilesOnRemove, setDeleteFilesOnRemove] = useState(true);
  const [deletingSeries, setDeletingSeries] = useState(false);
  const [deletingEpId, setDeletingEpId] = useState<string | null>(null);
  const [renamingEpId, setRenamingEpId] = useState<string | null>(null);
  const [editProfileId, setEditProfileId] = useState(series.qualityProfileId);
  const [editRootFolder, setEditRootFolder] = useState(series.rootFolder);
  const [editSeriesType, setEditSeriesType] = useState<SeriesType>(
    series.seriesType
  );
  const [editStatus, setEditStatus] = useState<SeriesStatus>(series.status);
  const [editOverview, setEditOverview] = useState(series.overview);
  const [editPosterUrl, setEditPosterUrl] = useState(series.posterUrl ?? '');
  const [editTagsInput, setEditTagsInput] = useState(
    (series.tags ?? []).join(', ')
  );
  const [editMonitored, setEditMonitored] = useState(series.monitored);

  const enableImageProxy = metadataConfig?.enableImageProxy ?? true;
  const [backdropFailed, setBackdropFailed] = useState(false);
  const [posterAmbientFailed, setPosterAmbientFailed] = useState(false);
  const backdropUrl = resolveMediaImageUrl(series.backdropUrl, enableImageProxy);
  const builtinFallbackUrl = BUILTIN_POSTERS.find(
    (p) => p.key === series.posterKey
  )?.url;
  const posterFallbackUrl =
    resolveMediaImageUrl(series.posterUrl, enableImageProxy) ||
    builtinFallbackUrl;
  const hasRealBackdrop = Boolean(backdropUrl && !backdropFailed);
  const heroAmbientUrl = hasRealBackdrop
    ? backdropUrl
    : !posterAmbientFailed
      ? posterFallbackUrl
      : undefined;

  useEffect(() => {
    setBackdropFailed(false);
    setPosterAmbientFailed(false);
  }, [series.id, backdropUrl, posterFallbackUrl]);

  const stats = computeSeriesStats(series);
  const activeProfile = qualityProfiles.find(
    (p) => p.id === series.qualityProfileId
  );
  const renameMismatchCount = naming
    ? series.seasons.reduce(
        (sum, s) =>
          sum +
          s.episodes.filter(
            (ep) =>
              ep.status === 'downloaded' &&
              Boolean(ep.filePath) &&
              ep.filePath !== buildExpectedEpisodePath(series, ep, naming)
          ).length,
        0
      )
    : 0;

  const toggleExpand = (seasonNumber: number) => {
    setExpandedSeasons((prev) =>
      prev.includes(seasonNumber)
        ? prev.filter((n) => n !== seasonNumber)
        : [...prev, seasonNumber]
    );
  };

  const handleSaveEdit = (e: React.FormEvent) => {
    e.preventDefault();
    const parsedTags = editTagsInput
      .split(/[,，]/)
      .map((t) => t.trim())
      .filter(Boolean);
    onUpdateSettings(series.id, {
      qualityProfileId: editProfileId,
      rootFolder: editRootFolder,
      seriesType: editSeriesType,
      status: editStatus,
      monitored: editMonitored,
      overview: editOverview,
      posterUrl: editPosterUrl,
      tags: Array.from(new Set(parsedTags)),
    });
    setEditing(false);
  };

  const displayTitle =
    locale === 'en-US' && series.originalTitle
      ? series.originalTitle
      : series.title;

  const typeLabel =
    series.mediaType === 'movie'
      ? tr('院线电影', 'Feature Film')
      : series.seriesType === 'anime'
        ? tr('动漫番剧', 'Anime')
        : series.seriesType === 'daily'
          ? tr('日播节目', 'Daily Show')
          : tr('标准剧集', 'Standard Series');

  const tmdbLink = series.tmdbId
    ? `https://www.themoviedb.org/${series.mediaType === 'movie' ? 'movie' : 'tv'}/${series.tmdbId}`
    : null;
  const doubanLink = series.doubanId
    ? `https://movie.douban.com/subject/${series.doubanId}/`
    : null;
  const imdbLink = series.imdbId
    ? `https://www.imdb.com/title/${series.imdbId}/`
    : null;

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between gap-4">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex items-center gap-2 text-sm text-slate-600 hover:text-slate-900 transition-colors whitespace-nowrap"
        >
          <ArrowLeft className="h-4 w-4" />
          {tr('返回剧集库', 'Back to Library')}
        </button>

        {canEdit && (
          <div className="flex flex-wrap items-center gap-2">
            {onOpenManageFiles && (
              <motion.button
                type="button"
                whileHover={{ scale: 1.02 }}
                whileTap={{ scale: 0.96 }}
                onClick={() =>
                  onOpenManageFiles(
                    series.rootFolder
                      ? `${series.rootFolder.replace(/\/+$/, '')}/${
                          naming
                            ? formatSeriesFolder(
                                naming.seriesFolderFormat,
                                series,
                                naming.replaceIllegalCharacters
                              )
                            : series.title
                        }`
                      : undefined
                  )
                }
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] transition-colors whitespace-nowrap"
              >
                <FolderOpen className="h-3.5 w-3.5" />
                {tr('文件管理', 'Files')}
              </motion.button>
            )}
            {onOpenRenamePreview && (
              <button
                type="button"
                onClick={() => onOpenRenamePreview(series.id)}
                className={`inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium transition-colors whitespace-nowrap ${
                  renameMismatchCount > 0
                    ? 'glass-nav-active text-teal-700 dark:text-teal-300 font-semibold'
                    : 'glass-control text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]'
                }`}
              >
                <FolderSync className="h-3.5 w-3.5" />
                {tr('自动重命名', 'Auto Rename')}
                {renameMismatchCount > 0 && (
                  <span className="rounded-full bg-teal-500/15 px-1.5 py-0.5 font-mono text-[10px] font-bold text-teal-700 dark:text-teal-300">
                    {renameMismatchCount}
                  </span>
                )}
              </button>
            )}
            {onOpenManualBind && (
              <button
                type="button"
                onClick={() => onOpenManualBind(series)}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] transition-colors whitespace-nowrap"
              >
                <FileVideo className="h-3.5 w-3.5" />
                {tr('手动绑定文件', 'Bind Local Files')}
              </button>
            )}
            {onMatchMetadata && (
              <button
                type="button"
                onClick={() => setMatchOpen(true)}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] transition-colors whitespace-nowrap"
              >
                <Link2 className="h-3.5 w-3.5" />
                {series.tmdbId || series.doubanId
                  ? tr('重新匹配 TMDB·豆瓣', 'Re-match Metadata')
                  : tr('匹配 TMDB·豆瓣', 'Match Metadata')}
              </button>
            )}
            <button
              type="button"
              onClick={() => onRefreshMetadata(series.id)}
              className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] hover:text-slate-900 transition-colors whitespace-nowrap"
            >
              <RefreshCw className="h-3.5 w-3.5" />
              {tr('刷新元数据与排期', 'Refresh & Scan')}
            </button>
            <button
              type="button"
              onClick={() => onSearchAllMissing(series.id)}
              disabled={stats.missingEpisodes === 0}
              className="glass-nav-active inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-medium text-sky-700 hover:bg-sky-500/20 disabled:opacity-40 disabled:cursor-not-allowed transition-colors whitespace-nowrap"
            >
              <Search className="h-3.5 w-3.5" />
              {tr(
                `检索全部缺失 (${stats.missingEpisodes})`,
                `Search Missing (${stats.missingEpisodes})`
              )}
            </button>
            <button
              type="button"
              onClick={() => {
                setEditProfileId(series.qualityProfileId);
                setEditRootFolder(series.rootFolder);
                setEditSeriesType(series.seriesType);
                setEditStatus(series.status);
                setEditOverview(series.overview);
                setEditPosterUrl(series.posterUrl ?? '');
                setEditTagsInput((series.tags ?? []).join(', '));
                setEditMonitored(series.monitored);
                setEditing((prev) => !prev);
              }}
              className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] hover:text-slate-900 transition-colors whitespace-nowrap"
            >
              <SlidersHorizontal className="h-3.5 w-3.5" />
              {tr('编辑配置', 'Edit')}
            </button>
            <button
              type="button"
              onClick={() => {
                setDeleteFilesOnRemove(true);
                setConfirmingDelete(true);
              }}
              aria-label={tr(`删除剧集 ${displayTitle}`, `Delete ${displayTitle}`)}
              className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-red-600 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-500/15 hover:border-red-300 dark:hover:border-red-500/35 transition-colors whitespace-nowrap"
            >
              <Trash2 className="h-3.5 w-3.5" />
              {tr('删除', 'Delete')}
            </button>
          </div>
        )}
      </div>

      <AnimatePresence>
        {confirmingDelete && (
          <motion.div
            key="delete-confirm"
            role="alertdialog"
            aria-label={tr('确认删除剧集', 'Confirm series removal')}
            initial={{ opacity: 0, y: -12, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -10, scale: 0.98 }}
            className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 rounded-2xl border border-red-200 bg-red-50/90 dark:border-red-500/30 dark:bg-red-500/12 backdrop-blur-md px-5 py-4"
          >
            <div className="space-y-2">
              <div>
                <p className="text-sm font-semibold text-red-900 dark:text-red-200">
                  {tr(
                    `确定从剧集库移除《${displayTitle}》？`,
                    `Remove "${displayTitle}" from library?`
                  )}
                </p>
                <p className="mt-0.5 text-xs text-red-700 dark:text-red-300/90">
                  {deleteFilesOnRemove
                    ? tr(
                        '将停止该剧集所有分季监控、清理队列记录，并永久删除磁盘上的剧集目录与已入库物理视频文件。',
                        'Stops monitoring, clears queue tasks, and permanently deletes the series folder and downloaded video files on disk.'
                      )
                    : tr(
                        '仅从 SQLite 剧集库移除记录并停止监控，保留磁盘上已有的物理视频文件。',
                        'Removes database records and stops monitoring while keeping physical video files on disk.'
                      )}
                </p>
              </div>
              <label className="inline-flex items-center gap-2 text-xs font-medium text-red-900 dark:text-red-200 cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={deleteFilesOnRemove}
                  onChange={(e) => setDeleteFilesOnRemove(e.target.checked)}
                  className="h-4 w-4 rounded border-red-300 accent-red-600"
                />
                <span>
                  {tr(
                    '同时删除磁盘上的物理视频文件与剧集目录',
                    'Also delete physical video files and series folder on disk'
                  )}
                  {stats.downloadedEpisodes > 0
                    ? tr(
                        `（已入库 ${stats.downloadedEpisodes} 集 · ${stats.sizeGB.toFixed(2)} GB）`,
                        ` (${stats.downloadedEpisodes} eps · ${stats.sizeGB.toFixed(2)} GB)`
                      )
                    : ''}
                </span>
              </label>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              <button
                type="button"
                disabled={deletingSeries}
                onClick={() => setConfirmingDelete(false)}
                className="glass-control rounded-xl px-3 py-1.5 text-xs text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {tr('取消', 'Cancel')}
              </button>
              <button
                type="button"
                disabled={deletingSeries}
                onClick={async () => {
                  setDeletingSeries(true);
                  try {
                    await onDeleteSeries(series.id, deleteFilesOnRemove);
                  } finally {
                    setDeletingSeries(false);
                  }
                }}
                className="inline-flex items-center gap-1.5 rounded-xl bg-red-600 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-60"
              >
                {deletingSeries && (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                )}
                {deleteFilesOnRemove
                  ? tr('确认移除并删文件', 'Delete + Files')
                  : tr('仅移除记录', 'Remove Record')}
              </button>
            </div>
          </motion.div>
        )}
      </AnimatePresence>

      <section className="glass-panel relative overflow-hidden rounded-2xl">
        {heroAmbientUrl && (
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-0 overflow-hidden"
          >
            <img
              src={heroAmbientUrl}
              alt=""
              referrerPolicy="no-referrer"
              onError={() => {
                if (hasRealBackdrop) {
                  setBackdropFailed(true);
                } else {
                  setPosterAmbientFailed(true);
                }
              }}
              className={
                hasRealBackdrop
                  ? 'h-full w-full object-cover object-center opacity-20 dark:opacity-28'
                  : 'h-full w-full object-cover object-center opacity-15 dark:opacity-22 blur-2xl scale-125'
              }
            />
            <div className="absolute inset-0 bg-gradient-to-r from-white/76 via-white/54 to-white/16 dark:from-slate-950/78 dark:via-slate-950/54 dark:to-slate-950/18" />
          </div>
        )}
        <div className="relative z-10 flex flex-col md:flex-row gap-6 p-6">
          <div className="group relative w-36 sm:w-44 aspect-[2/3] shrink-0 overflow-hidden rounded-xl sm:rounded-2xl ring-1 ring-slate-900/12 dark:ring-white/15 shadow-[0_16px_36px_-12px_rgba(15,23,42,0.35)]">
            <SeriesPoster
              posterKey={series.posterKey}
              posterUrl={series.posterUrl}
              enableImageProxy={enableImageProxy}
              title={displayTitle}
              originalTitle={series.originalTitle}
              year={series.year}
              network={series.network}
              mediaType={series.mediaType}
              accentHue={series.accentHue}
              priority
              className="h-full w-full"
            />
            {canEdit && onOpenPosterPicker && (
              <button
                type="button"
                onClick={() => onOpenPosterPicker(series)}
                className="glass-poster-btn opacity-0 group-hover:opacity-100 focus:opacity-100 absolute inset-x-2 bottom-2 inline-flex items-center justify-center gap-1 rounded-lg px-2.5 py-1.5 text-[11px] font-medium text-white transition-opacity"
              >
                <ImagePlus className="h-3.5 w-3.5" />
                {tr('更换海报', 'Change Poster')}
              </button>
            )}
          </div>

          <div className="flex flex-1 flex-col justify-between min-w-0">
            <div>
              <div className="flex items-start justify-between gap-4">
                <div>
                  <h1 className="text-2xl sm:text-3xl font-bold tracking-tight text-slate-900 text-balance">
                    {displayTitle}
                  </h1>
                  <p className="mt-1 text-sm text-slate-500">
                    {locale === 'en-US' &&
                    series.originalTitle &&
                    series.originalTitle !== series.title
                      ? series.title
                      : series.originalTitle}
                  </p>
                </div>

                {canEdit && (
                  <button
                    type="button"
                    onClick={() => onToggleSeriesMonitor(series.id)}
                    aria-pressed={series.monitored}
                    className={`inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-medium transition-all whitespace-nowrap shrink-0 ${
                      series.monitored
                        ? 'glass-nav-active text-sky-700 hover:bg-sky-500/20'
                        : 'glass-control text-slate-600 hover:text-slate-900'
                    }`}
                  >
                    {series.monitored ? (
                      <BookmarkCheck className="h-3.5 w-3.5" />
                    ) : (
                      <Bookmark className="h-3.5 w-3.5" />
                    )}
                    {series.monitored
                      ? tr('监控中', 'Monitored')
                      : tr('未监控', 'Unmonitored')}
                  </button>
                )}
              </div>

              {(Boolean(series.doubanRating) ||
                Boolean(series.rating) ||
                Boolean(doubanLink) ||
                Boolean(tmdbLink) ||
                Boolean(imdbLink)) && (
                <div className="mt-3 flex flex-wrap items-center gap-2 text-xs">
                  {series.doubanRating ? (
                    <span className="inline-flex items-center gap-1 rounded-lg border border-emerald-500/25 bg-emerald-500/12 px-2.5 py-1 font-mono font-semibold text-emerald-700 dark:text-emerald-300">
                      <Star className="h-3 w-3 fill-current" />
                      {tr('豆瓣', 'Douban')} {series.doubanRating.toFixed(1)}
                    </span>
                  ) : null}
                  {series.rating ? (
                    <span className="inline-flex items-center gap-1 rounded-lg border border-sky-500/25 bg-sky-500/12 px-2.5 py-1 font-mono font-semibold text-sky-700 dark:text-sky-300">
                      <Star className="h-3 w-3 fill-current" />
                      TMDB {series.rating.toFixed(1)}
                    </span>
                  ) : null}
                  {doubanLink && (
                    <a
                      href={doubanLink}
                      target="_blank"
                      rel="noreferrer"
                      className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-slate-700 hover:text-emerald-700 transition-colors"
                    >
                      {tr('豆瓣主页', 'Douban')}
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  )}
                  {tmdbLink && (
                    <a
                      href={tmdbLink}
                      target="_blank"
                      rel="noreferrer"
                      className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-slate-700 hover:text-sky-700 transition-colors"
                    >
                      TMDB #{series.tmdbId}
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  )}
                  {imdbLink && (
                    <a
                      href={imdbLink}
                      target="_blank"
                      rel="noreferrer"
                      className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 font-mono text-slate-700 hover:text-amber-700 transition-colors"
                    >
                      {series.imdbId}
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  )}
                </div>
              )}

              <div className="mt-3 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-600">
                <span className="text-slate-900 font-medium">
                  {series.status === 'continuing'
                    ? tr('连载中', 'Continuing')
                    : tr('已完结', 'Ended')}
                </span>
                <span aria-hidden="true">·</span>
                <span className="text-sky-700 font-medium">{typeLabel}</span>
                <span aria-hidden="true">·</span>
                <span>{series.network}</span>
                {series.originCountry && (
                  <>
                    <span aria-hidden="true">·</span>
                    <span>{series.originCountry}</span>
                  </>
                )}
                <span aria-hidden="true">·</span>
                <span className="font-mono tabular-nums">{series.year}</span>
                <span aria-hidden="true">·</span>
                <span className="font-mono tabular-nums">
                  {series.runtimeMinutes} {tr('分钟', 'min')}
                </span>
                <span aria-hidden="true">·</span>
                <span>
                  {series.genres.map((g) => localizeText(g)).join(' / ')}
                </span>
                {series.lastRefreshedAt && (
                  <>
                    <span aria-hidden="true">·</span>
                    <span className="text-slate-400 font-mono">
                      {tr('同步于', 'Synced')} {series.lastRefreshedAt}
                    </span>
                  </>
                )}
              </div>

              {((series.directors && series.directors.length > 0) ||
                (series.cast && series.cast.length > 0)) && (
                <div className="mt-2.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-slate-600">
                  {series.directors && series.directors.length > 0 && (
                    <span className="inline-flex items-center gap-1">
                      <span className="text-slate-400">
                        {tr('导演 / 主创：', 'Creators: ')}
                      </span>
                      <span className="text-slate-800">
                        {series.directors.slice(0, 4).join(' / ')}
                      </span>
                    </span>
                  )}
                  {series.cast && series.cast.length > 0 && (
                    <span className="inline-flex items-center gap-1">
                      <Users className="h-3 w-3 text-slate-400" />
                      <span className="text-slate-400">
                        {tr('主演：', 'Cast: ')}
                      </span>
                      <span className="text-slate-800">
                        {series.cast.slice(0, 6).join(' / ')}
                      </span>
                    </span>
                  )}
                </div>
              )}

              {series.tags && series.tags.length > 0 && (
                <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
                  {series.tags.map((tag) => (
                    <span
                      key={tag}
                      className="inline-flex items-center rounded-lg border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 font-mono text-[11px] font-medium text-sky-700 dark:text-sky-300"
                    >
                      #{tag}
                    </span>
                  ))}
                </div>
              )}

              <p className="mt-3.5 text-sm leading-relaxed text-slate-700 max-w-3xl">
                {localizeText(series.overview)}
              </p>
            </div>

            <dl className="mt-6 grid grid-cols-2 sm:grid-cols-4 gap-4 border-t border-slate-900/10 pt-4 text-xs">
              <div>
                <dt className="text-slate-500">
                  {tr('画质配置', 'Quality Profile')}
                </dt>
                <dd className="mt-1 font-medium text-slate-900">
                  {localizeText(activeProfile?.name ?? tr('默认配置', 'Default'))}
                </dd>
              </div>
              <div>
                <dt className="text-slate-500">
                  {tr('根目录路径', 'Root Folder')}
                </dt>
                <dd className="mt-1 font-mono text-slate-700 truncate">
                  {series.rootFolder}/{series.title}
                </dd>
              </div>
              <div>
                <dt className="text-slate-500">
                  {tr('已入库 / 总集数', 'Downloaded / Total')}
                </dt>
                <dd className="mt-1 font-mono tabular-nums text-slate-900">
                  {stats.downloadedEpisodes} / {stats.totalEpisodes}
                </dd>
              </div>
              <div>
                <dt className="text-slate-500">{tr('磁盘占用', 'Disk Size')}</dt>
                <dd className="mt-1 font-mono tabular-nums text-slate-900">
                  {stats.sizeGB.toFixed(2)} GB
                </dd>
              </div>
            </dl>
          </div>
        </div>

        <AnimatePresence>
          {editing && (
            <motion.form
              key="edit-series-form"
              onSubmit={handleSaveEdit}
              initial={{ opacity: 0, y: -12 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0, y: -10 }}
              className="border-t border-slate-900/10 bg-slate-900/[0.02] px-6 py-4 space-y-4"
            >
              <div className="grid grid-cols-1 sm:grid-cols-4 gap-4">
                <div className="block text-xs">
                  <span className="text-slate-600">
                    {tr('画质配置', 'Quality Profile')}
                  </span>
                  <div className="mt-1.5">
                    <GlassSelect
                      ariaLabel={tr('画质配置', 'Quality Profile')}
                      value={editProfileId}
                      onChange={setEditProfileId}
                      className="w-full"
                      options={qualityProfiles.map((p) => ({
                        value: p.id,
                        label: `${localizeText(p.name)} (${tr('目标', 'Cutoff')} ${p.cutoff})`,
                      }))}
                    />
                  </div>
                </div>

                <div className="block text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-slate-600">
                      {tr('根目录', 'Root Folder')}
                    </span>
                    {onOpenFileManager && (
                      <motion.button
                        type="button"
                        whileTap={{ scale: 0.95 }}
                        onClick={() =>
                          onOpenFileManager(editRootFolder, (nextPath) =>
                            setEditRootFolder(nextPath)
                          )
                        }
                        className="inline-flex items-center gap-1 text-[11px] font-semibold text-sky-600 hover:text-sky-700 transition-colors"
                      >
                        <FolderOpen className="h-3 w-3" />
                        {tr('文件管理选择', 'Browse')}
                      </motion.button>
                    )}
                  </div>
                  <div className="mt-1.5">
                    {rootFolders.length === 0 ? (
                      onOpenFileManager ? (
                        <motion.button
                          type="button"
                          whileHover={{ scale: 1.01 }}
                          whileTap={{ scale: 0.98 }}
                          onClick={() =>
                            onOpenFileManager(editRootFolder, (nextPath) =>
                              setEditRootFolder(nextPath)
                            )
                          }
                          className="glass-control w-full flex items-center justify-center gap-1.5 rounded-xl px-3 py-2 text-xs font-medium text-sky-700 transition-colors"
                        >
                          <FolderOpen className="h-3.5 w-3.5" />
                          {tr(
                            '打开独立文件管理弹窗选择或挂载路径',
                            'Open File Manager to select or mount path'
                          )}
                        </motion.button>
                      ) : (
                        <p className="rounded-xl border border-dashed border-slate-900/15 px-3 py-2 text-xs text-slate-500">
                          {tr('暂无已配置的存储路径', 'No storage root folders configured')}
                        </p>
                      )
                    ) : (
                      <GlassSelect
                        ariaLabel={tr('根目录', 'Root Folder')}
                        value={editRootFolder}
                        onChange={setEditRootFolder}
                        mono
                        className="w-full"
                        options={[
                          ...(editRootFolder &&
                          !rootFolders.some((rf) => rf.path === editRootFolder)
                            ? [
                                {
                                  value: editRootFolder,
                                  label: `${editRootFolder} (${tr('未挂载旧路径', 'Unmounted')})`,
                                },
                              ]
                            : []),
                          ...rootFolders.map((rf) => ({
                            value: rf.path,
                            label: `${rf.path} (${tr('可用', 'Free')} ${rf.freeSpaceGB} GB)`,
                          })),
                        ]}
                      />
                    )}
                  </div>
                </div>

                <div className="block text-xs">
                  <span className="text-slate-600">
                    {tr('剧集类型', 'Series Type')}
                  </span>
                  <div className="mt-1.5">
                    <GlassSelect
                      ariaLabel={tr('剧集类型', 'Series Type')}
                      value={editSeriesType}
                      onChange={(v) => setEditSeriesType(v as SeriesType)}
                      className="w-full"
                      options={[
                        {
                          value: 'standard',
                          label: tr('标准剧集', 'Standard Series'),
                        },
                        { value: 'anime', label: tr('动漫番剧', 'Anime') },
                        { value: 'daily', label: tr('日播节目', 'Daily Show') },
                      ]}
                    />
                  </div>
                </div>

                <div className="block text-xs">
                  <span className="text-slate-600">
                    {tr('连载状态', 'Status')}
                  </span>
                  <div className="mt-1.5">
                    <GlassSelect
                      ariaLabel={tr('连载状态', 'Status')}
                      value={editStatus}
                      onChange={(v) => setEditStatus(v as SeriesStatus)}
                      className="w-full"
                      options={[
                        {
                          value: 'continuing',
                          label: tr('连载中', 'Continuing'),
                        },
                        { value: 'ended', label: tr('已完结', 'Ended') },
                      ]}
                    />
                  </div>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
                <label className="block text-xs">
                  <span className="text-slate-600">
                    {tr('剧情简介', 'Overview')}
                  </span>
                  <input
                    type="text"
                    value={editOverview}
                    onChange={(e) => setEditOverview(e.target.value)}
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 text-xs text-slate-900"
                  />
                </label>

                <label className="block text-xs">
                  <span className="text-slate-600">
                    {tr(
                      '分流标签（逗号分隔，自动匹配对应下载客户端）',
                      'Routing Tags (comma-separated, matches download client)'
                    )}
                  </span>
                  <input
                    type="text"
                    value={editTagsInput}
                    onChange={(e) => setEditTagsInput(e.target.value)}
                    placeholder={tr(
                      '例如：PT保种, 4K收藏, 新番追更',
                      'e.g. pt-seed, 4k-uhd, anime'
                    )}
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                  />
                </label>

                <label className="block text-xs">
                  <span className="text-slate-600">
                    {tr(
                      '自定义海报 URL（TMDB / 豆瓣 / 本地路径）',
                      'Custom Poster URL (TMDB / Douban / Local)'
                    )}
                  </span>
                  <input
                    type="text"
                    value={editPosterUrl}
                    onChange={(e) => setEditPosterUrl(e.target.value)}
                    placeholder={tr(
                      '留空则使用默认或已绑定海报',
                      'Leave blank to use default poster'
                    )}
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                  />
                </label>
              </div>

              <div className="flex items-center justify-end gap-3">
                <label className="inline-flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={editMonitored}
                    onChange={(e) => setEditMonitored(e.target.checked)}
                    className="h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                  />
                  {tr('启用剧集监控', 'Monitor Series')}
                </label>
                <button
                  type="button"
                  onClick={() => setEditing(false)}
                  className="glass-control rounded-xl px-3 py-2 text-xs text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
                >
                  {tr('取消', 'Cancel')}
                </button>
                <button
                  type="submit"
                  className="glass-cta rounded-xl px-4 py-2 text-xs font-semibold text-white"
                >
                  {tr('保存配置', 'Save Changes')}
                </button>
              </div>
            </motion.form>
          )}
        </AnimatePresence>
      </section>

      <section
        aria-label={tr('分季与分集列表', 'Seasons and episodes')}
        className="space-y-4"
      >
        {[...series.seasons]
          .sort((a, b) => b.seasonNumber - a.seasonNumber)
          .map((season) => {
            const expanded = expandedSeasons.includes(season.seasonNumber);
            const downloadedCount = season.episodes.filter(
              (ep) => ep.status === 'downloaded'
            ).length;
            const missingInSeason = season.episodes.filter(
              (ep) => ep.monitored && ep.status === 'missing'
            ).length;
            const seasonMismatchCount = naming
              ? season.episodes.filter(
                  (ep) =>
                    ep.status === 'downloaded' &&
                    Boolean(ep.filePath) &&
                    ep.filePath !== buildExpectedEpisodePath(series, ep, naming)
                ).length
              : 0;
            const totalCount = season.episodes.length;

            return (
              <div
                key={season.seasonNumber}
                className="glass-panel overflow-hidden rounded-2xl"
              >
                <div className="flex flex-wrap items-center justify-between gap-4 px-5 py-3.5 border-b border-slate-900/10">
                  <div className="flex items-center gap-3">
                    {canEdit && (
                      <button
                        type="button"
                        onClick={() =>
                          onToggleSeasonMonitor(series.id, season.seasonNumber)
                        }
                        aria-label={
                          season.monitored
                            ? tr(
                                `取消监控第 ${season.seasonNumber} 季`,
                                `Unmonitor Season ${season.seasonNumber}`
                              )
                            : tr(
                                `开启监控第 ${season.seasonNumber} 季`,
                                `Monitor Season ${season.seasonNumber}`
                              )
                        }
                        className={`p-1 rounded-lg transition-colors ${
                          season.monitored
                            ? 'text-sky-600 hover:bg-slate-900/[0.06]'
                            : 'text-slate-400 hover:text-slate-700 hover:bg-slate-900/[0.06]'
                        }`}
                      >
                        {season.monitored ? (
                          <BookmarkCheck className="h-4 w-4" />
                        ) : (
                          <Bookmark className="h-4 w-4" />
                        )}
                      </button>
                    )}

                    <button
                      type="button"
                      onClick={() => toggleExpand(season.seasonNumber)}
                      aria-expanded={expanded}
                      className="flex items-center gap-2 text-left text-base font-semibold text-slate-900 hover:text-sky-600 transition-colors"
                    >
                      {expanded ? (
                        <ChevronDown className="h-4 w-4 text-slate-500" />
                      ) : (
                        <ChevronRight className="h-4 w-4 text-slate-500" />
                      )}
                      <span>
                        {season.title
                          ? localizeText(season.title)
                          : tr(
                              `第 ${season.seasonNumber} 季`,
                              `Season ${season.seasonNumber}`
                            )}
                      </span>
                    </button>
                  </div>

                  <div className="flex flex-wrap items-center gap-2.5 text-xs">
                    {canEdit && onOpenRenamePreview && downloadedCount > 0 && (
                      <button
                        type="button"
                        onClick={() =>
                          onOpenRenamePreview(series.id, season.seasonNumber)
                        }
                        className={`glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium hover:bg-white dark:hover:bg-white/[0.08] ${
                          seasonMismatchCount > 0
                            ? 'text-teal-700 dark:text-teal-300 font-semibold'
                            : 'text-slate-600'
                        }`}
                      >
                        <FolderSync className="h-3 w-3" />
                        {tr('重命名本季', 'Rename Season')}
                        {seasonMismatchCount > 0
                          ? ` (${seasonMismatchCount})`
                          : ''}
                      </button>
                    )}
                    {canEdit && missingInSeason > 0 && (
                      <button
                        type="button"
                        onClick={() =>
                          onSearchSeasonMissing(series.id, season.seasonNumber)
                        }
                        className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
                      >
                        <Search className="h-3 w-3" />
                        {tr(
                          `检索本季缺失 (${missingInSeason})`,
                          `Search Season Missing (${missingInSeason})`
                        )}
                      </button>
                    )}
                    <span className="font-mono tabular-nums text-slate-500">
                      {tr('已入库', 'Downloaded')} {downloadedCount} /{' '}
                      {totalCount}
                    </span>
                  </div>
                </div>

                {expanded && (
                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-sm">
                      <thead>
                        <tr className="border-b border-slate-900/10 bg-slate-900/[0.02] text-xs text-slate-500">
                          <th className="py-2.5 pl-5 pr-2 font-medium w-10">
                            {tr('监控', 'Mon')}
                          </th>
                          <th className="px-3 py-2.5 font-medium w-24">
                            {tr('集号', 'Episode')}
                          </th>
                          <th className="px-3 py-2.5 font-medium">
                            {tr('分集标题与入库路径', 'Title & Library Path')}
                          </th>
                          <th className="px-3 py-2.5 font-medium">
                            {tr('播出时间', 'Air Date')} ({effectiveTimezone})
                          </th>
                          <th className="px-3 py-2.5 font-medium">
                            {tr('状态与画质', 'Status & Quality')}
                          </th>
                          <th className="px-3 py-2.5 font-medium text-right">
                            {tr('文件大小', 'Size')}
                          </th>
                          <th className="py-2.5 pl-3 pr-5 font-medium text-right">
                            {tr('操作', 'Actions')}
                          </th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-900/[0.07]">
                        {season.episodes.map((ep) => {
                          const code = formatEpisodeCode(
                            ep.seasonNumber,
                            ep.episodeNumber
                          );
                          const expectedPath =
                            naming && ep.status === 'downloaded' && ep.filePath
                              ? buildExpectedEpisodePath(series, ep, naming)
                              : null;
                          const needsRename = Boolean(
                            expectedPath && ep.filePath !== expectedPath
                          );
                          const slot = convertEpisodeAirSlot(
                            series,
                            ep.airDate,
                            effectiveTimezone
                          );

                          return (
                            <tr
                              key={ep.id}
                              className="hover:bg-slate-900/[0.03] transition-colors"
                            >
                              <td className="py-3 pl-5 pr-2">
                                <button
                                  type="button"
                                  disabled={!canEdit}
                                  onClick={() =>
                                    onToggleEpisodeMonitor(series.id, ep.id)
                                  }
                                  className={`p-1 rounded-lg transition-colors ${
                                    ep.monitored
                                      ? 'text-sky-600 hover:bg-slate-900/[0.06]'
                                      : 'text-slate-400 hover:text-slate-700'
                                  }`}
                                >
                                  {ep.monitored ? (
                                    <BookmarkCheck className="h-4 w-4" />
                                  ) : (
                                    <Bookmark className="h-4 w-4" />
                                  )}
                                </button>
                              </td>
                              <td className="px-3 py-3 font-mono text-xs tabular-nums text-slate-700">
                                {code}
                              </td>
                              <td className="px-3 py-3 max-w-md">
                                <div className="flex items-center gap-2">
                                  <p className="text-sm text-slate-900">
                                    {localizeText(ep.title)}
                                  </p>
                                  {ep.rating ? (
                                    <span className="inline-flex items-center gap-0.5 rounded bg-sky-500/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-sky-700 dark:text-sky-300">
                                      ★ {ep.rating.toFixed(1)}
                                    </span>
                                  ) : null}
                                </div>
                                {ep.overview && (
                                  <p className="mt-0.5 text-xs text-slate-500 line-clamp-1">
                                    {localizeText(ep.overview)}
                                  </p>
                                )}
                                {ep.filePath && (
                                  <div className="mt-0.5 flex items-center gap-1.5 font-mono text-[11px] text-slate-400 min-w-0">
                                    <FolderOpen className="h-3 w-3 shrink-0" />
                                    <span
                                      title={ep.filePath}
                                      className="truncate"
                                    >
                                      {ep.filePath}
                                    </span>
                                    {ep.manualInPlace && (
                                      <span className="rounded bg-emerald-500/10 px-1 py-0.5 font-sans text-[10px] font-medium text-emerald-700 shrink-0">
                                        {tr('手动绑定', 'Manual Bind')}
                                      </span>
                                    )}
                                    {needsRename && canEdit && (
                                      <button
                                        type="button"
                                        disabled={renamingEpId === ep.id}
                                        title={tr(
                                          `点击一键按当前模板自动重命名 -> ${expectedPath}`,
                                          `Click to auto-rename -> ${expectedPath}`
                                        )}
                                        onClick={async () => {
                                          if (onQuickRenameEpisode) {
                                            setRenamingEpId(ep.id);
                                            try {
                                              await onQuickRenameEpisode(
                                                series.id,
                                                ep.id
                                              );
                                            } finally {
                                              setRenamingEpId(null);
                                            }
                                          } else if (onOpenRenamePreview) {
                                            onOpenRenamePreview(
                                              series.id,
                                              ep.seasonNumber
                                            );
                                          }
                                        }}
                                        className="inline-flex items-center gap-0.5 rounded bg-teal-500/12 border border-teal-500/25 px-1.5 py-0.5 font-sans text-[10px] font-semibold text-teal-700 dark:text-teal-300 hover:bg-teal-500/20 shrink-0 transition-colors"
                                      >
                                        {renamingEpId === ep.id ? (
                                          <Loader2 className="h-2.5 w-2.5 animate-spin" />
                                        ) : (
                                          <Sparkles className="h-2.5 w-2.5" />
                                        )}
                                        {tr('待重命名', 'Rename')}
                                      </button>
                                    )}
                                  </div>
                                )}
                              </td>
                              <td
                                title={
                                  slot
                                    ? `${slot.originDateIso} ${slot.originTime} (${slot.originTimezone})`
                                    : undefined
                                }
                                className="px-3 py-3 font-mono text-xs tabular-nums text-slate-500 whitespace-nowrap"
                              >
                                {slot
                                  ? `${slot.localDateIso} ${slot.localTime}`
                                  : ep.airDate}
                              </td>
                              <td className="px-3 py-3 text-xs whitespace-nowrap">
                                {ep.status === 'downloaded' && (
                                  <span className="text-emerald-600 font-medium">
                                    {tr('已入库', 'Downloaded')} ·{' '}
                                    <span className="font-mono text-slate-800">
                                      {ep.quality}
                                    </span>
                                    {ep.releaseGroup && (
                                      <span className="text-slate-500">
                                        {' '}
                                        / {ep.releaseGroup}
                                      </span>
                                    )}
                                  </span>
                                )}
                                {ep.status === 'missing' && (
                                  <span
                                    className={
                                      ep.monitored
                                        ? 'text-amber-600 font-medium'
                                        : 'text-slate-500'
                                    }
                                  >
                                    {ep.monitored
                                      ? tr('缺失（待补全）', 'Missing')
                                      : tr('缺失（未监控）', 'Missing (Paused)')}
                                  </span>
                                )}
                                {ep.status === 'downloading' && (
                                  <span className="text-sky-600 font-medium">
                                    {tr('下载队列中', 'Downloading')}
                                  </span>
                                )}
                                {ep.status === 'upcoming' && (
                                  <span className="text-slate-500">
                                    {tr('即将播出', 'Upcoming')}
                                  </span>
                                )}
                              </td>
                              <td className="px-3 py-3 text-right font-mono text-xs tabular-nums text-slate-600 whitespace-nowrap">
                                {ep.sizeGB ? `${ep.sizeGB.toFixed(2)} GB` : '—'}
                              </td>
                              <td className="py-3 pl-3 pr-5 text-right whitespace-nowrap">
                                {canEdit && (
                                  <div className="inline-flex items-center gap-1.5">
                                    <button
                                      type="button"
                                      disabled={ep.status === 'upcoming'}
                                      onClick={() =>
                                        onAutoSearchEpisode(series.id, ep.id)
                                      }
                                      title={tr(
                                        '自动检索并抓取最佳资源',
                                        'Auto-search and grab best release'
                                      )}
                                      className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-900/[0.06] hover:text-sky-700 disabled:opacity-35 disabled:cursor-not-allowed transition-colors"
                                    >
                                      <Search className="h-3.5 w-3.5" />
                                      {tr('自动检索', 'Auto')}
                                    </button>
                                    <button
                                      type="button"
                                      disabled={ep.status === 'upcoming'}
                                      onClick={() =>
                                        onOpenInteractiveSearch(series, ep)
                                      }
                                      title={tr(
                                        '列出全部索引资源并手动挑选',
                                        'List all releases and choose manually'
                                      )}
                                      className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-900/[0.06] hover:text-sky-700 disabled:opacity-35 disabled:cursor-not-allowed transition-colors"
                                    >
                                      <UserSearch className="h-3.5 w-3.5" />
                                      {tr('交互检索', 'Manual')}
                                    </button>
                                    {onOpenManualBind && (
                                      <button
                                        type="button"
                                        onClick={() =>
                                          onOpenManualBind(series, ep)
                                        }
                                        title={tr(
                                          '从服务端本地磁盘手动选择视频文件绑定为此分集',
                                          'Bind an existing local video file to this episode'
                                        )}
                                        className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-900/[0.06] hover:text-sky-700 transition-colors"
                                      >
                                        <Link2 className="h-3.5 w-3.5" />
                                        {ep.status === 'downloaded'
                                          ? tr('重绑文件', 'Rebind')
                                          : tr('绑定文件', 'Bind')}
                                      </button>
                                    )}
                                    {ep.status === 'downloaded' && (
                                      <button
                                        type="button"
                                        disabled={deletingEpId === ep.id}
                                        onClick={async () => {
                                          setDeletingEpId(ep.id);
                                          try {
                                            await onDeleteEpisodeFile(
                                              series.id,
                                              ep.id
                                            );
                                          } finally {
                                            setDeletingEpId(null);
                                          }
                                        }}
                                        title={tr(
                                          '从磁盘删除已入库分集物理文件（含外挂字幕）并重置为缺失',
                                          'Delete physical episode video & sidecars from disk'
                                        )}
                                        aria-label={tr(
                                          `删除分集 ${code} 物理文件`,
                                          `Delete ${code} file`
                                        )}
                                        className="rounded-lg p-1 text-slate-400 hover:bg-rose-50 dark:hover:bg-rose-500/15 hover:text-rose-600 disabled:opacity-50 transition-colors"
                                      >
                                        {deletingEpId === ep.id ? (
                                          <Loader2 className="h-3.5 w-3.5 animate-spin text-rose-500" />
                                        ) : (
                                          <FileX className="h-3.5 w-3.5" />
                                        )}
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
              </div>
            );
          })}
      </section>

      <AnimatePresence>
        {matchOpen && onMatchMetadata && (
          <MetadataMatchModal
            key="match-metadata-modal"
            series={series}
            defaultSource={metadataConfig?.preferSource}
            enableImageProxy={enableImageProxy}
            onClose={() => setMatchOpen(false)}
            onMatched={(item, overwriteTitle) =>
              onMatchMetadata(series.id, item, overwriteTitle)
            }
          />
        )}
      </AnimatePresence>
    </div>
  );
}
