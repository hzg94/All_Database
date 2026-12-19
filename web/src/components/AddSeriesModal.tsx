import { useEffect, useMemo, useRef, useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  BookOpen,
  Check,
  Film,
  Flame,
  FolderOpen,
  Globe,
  Library,
  Loader2,
  PenLine,
  Plus,
  RefreshCw,
  Search,
  Settings2,
  Sparkles,
  Star,
  Tv,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import type {
  CatalogSeriesItem,
  MetadataConfig,
  MetadataSource,
  MonitorStrategy,
  QualityProfile,
  RootFolder,
  Series,
  SeriesStatus,
  SeriesType,
} from '@/types';
import { GlassSelect } from './GlassSelect';
import { SeriesPoster } from './SeriesPoster';

interface AddSeriesModalProps {
  catalog: CatalogSeriesItem[];
  existingSeries: Series[];
  qualityProfiles: QualityProfile[];
  rootFolders: RootFolder[];
  metadataConfig?: MetadataConfig;
  defaultQualityProfileId?: string;
  onOpenFileManager?: (
    currentPath: string,
    onSelect: (path: string) => void
  ) => void;
  onOpenMetadataSettings?: () => void;
  onClose: () => void;
  onAddSeries: (payload: {
    catalogItem: CatalogSeriesItem;
    qualityProfileId: string;
    rootFolder: string;
    monitorStrategy: MonitorStrategy;
    searchMissingNow: boolean;
    saveToCatalog?: boolean;
  }) => Promise<void>;
}

const TRENDING_TAGS: Array<{
  id: string;
  label: string;
  source: MetadataSource;
  mediaType: 'tv' | 'movie' | 'manga' | 'all';
  tag: string;
}> = [
  { id: 'db-hot-tv', label: '豆瓣热门剧集', source: 'douban', mediaType: 'tv', tag: '热门' },
  { id: 'db-anime', label: '日本动画新番', source: 'douban', mediaType: 'tv', tag: '日本动画' },
  { id: 'db-us', label: '美剧精选', source: 'douban', mediaType: 'tv', tag: '美剧' },
  { id: 'db-movie', label: '电影热门', source: 'douban', mediaType: 'movie', tag: '热门' },
  { id: 'db-movie-top', label: '高分电影', source: 'douban', mediaType: 'movie', tag: '豆瓣高分' },
  { id: 'tmdb-week', label: 'TMDB 趋势', source: 'tmdb', mediaType: 'all', tag: '' },
  { id: 'manga-hot', label: '热门漫画', source: 'hybrid', mediaType: 'manga', tag: '热门' },
  { id: 'manga-top', label: '高分漫画', source: 'anilist', mediaType: 'manga', tag: 'score' },
  { id: 'manga-pop', label: '人气漫画', source: 'mangadex', mediaType: 'manga', tag: 'popular' },
];

export function AddSeriesModal({
  catalog,
  existingSeries,
  qualityProfiles,
  rootFolders,
  metadataConfig,
  defaultQualityProfileId,
  onOpenFileManager,
  onOpenMetadataSettings,
  onClose,
  onAddSeries,
}: AddSeriesModalProps) {
  const [mode, setMode] = useState<'online' | 'catalog' | 'custom'>('online');

  // Online metadata search state
  const initialOnlineSource: MetadataSource =
    metadataConfig?.preferSource && metadataConfig.preferSource !== 'local'
      ? metadataConfig.preferSource
      : 'hybrid';
  const [onlineQuery, setOnlineQuery] = useState('');
  const [onlineSource, setOnlineSource] = useState<MetadataSource>(
    initialOnlineSource
  );
  const [onlineMediaType, setOnlineMediaType] = useState<'all' | 'tv' | 'movie' | 'manga'>('all');
  const [activeTrendingId, setActiveTrendingId] = useState('db-hot-tv');
  const [onlineItems, setOnlineItems] = useState<CatalogSeriesItem[]>([]);
  const [onlineWarnings, setOnlineWarnings] = useState<string[]>([]);
  const [onlineCacheHit, setOnlineCacheHit] = useState(false);
  const [onlineLoading, setOnlineLoading] = useState(false);
  const [selectedOnlineKey, setSelectedOnlineKey] = useState<string>('');
  const searchSeqRef = useRef(0);

  // Local catalog state
  const [searchTerm, setSearchTerm] = useState('');
  const [selectedCatalogId, setSelectedCatalogId] = useState<string>(
    catalog[0]?.catalogId ?? ''
  );

  // Custom entry state
  const [customMediaType, setCustomMediaType] = useState<'tv' | 'movie' | 'manga'>('tv');
  const [customTitle, setCustomTitle] = useState('');
  const [customOriginal, setCustomOriginal] = useState('');
  const [customYear, setCustomYear] = useState(2026);
  const [customNetwork, setCustomNetwork] = useState('Apple TV+');
  const [customStatus, setCustomStatus] = useState<SeriesStatus>('continuing');
  const [customType, setCustomType] = useState<SeriesType>('standard');
  const [customSeasons, setCustomSeasons] = useState(1);
  const [customEpisodes, setCustomEpisodes] = useState(6);
  const [customGenres, setCustomGenres] = useState('科幻 / 剧情');
  const [customOverview, setCustomOverview] = useState('');
  const [saveToCatalog, setSaveToCatalog] = useState(true);

  const [qualityProfileId, setQualityProfileId] = useState(
    defaultQualityProfileId || qualityProfiles[0]?.id || ''
  );
  const [rootFolder, setRootFolder] = useState(rootFolders[0]?.path ?? '');

  useEffect(() => {
    if (!rootFolder && rootFolders.length > 0) {
      setRootFolder(rootFolders[0].path);
    }
  }, [rootFolder, rootFolders]);

  const [monitorStrategy, setMonitorStrategy] =
    useState<MonitorStrategy>('all');
  const [searchMissingNow, setSearchMissingNow] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  const enableImageProxy = metadataConfig?.enableImageProxy ?? true;

  const getItemKey = (item: CatalogSeriesItem) =>
    `${item.catalogId || 'item'}-${item.tmdbId ?? 0}-${item.doubanId ?? ''}-${item.bangumiId ?? 0}-${item.anilistId ?? 0}-${item.mangadexId ?? ''}`;

  const isAlreadyInLibrary = useMemo(() => {
    const titleSet = new Set(
      existingSeries.map((s) => `${s.mediaType || 'tv'}:${s.title.toLowerCase()}`)
    );
    const tmdbSet = new Set(
      existingSeries.filter((s) => (s.tmdbId ?? 0) > 0).map((s) => `${s.mediaType || 'tv'}:${s.tmdbId}`)
    );
    const doubanSet = new Set(
      existingSeries.filter((s) => Boolean(s.doubanId)).map((s) => s.doubanId!)
    );
    const bgmSet = new Set(
      existingSeries.filter((s) => (s.bangumiId ?? 0) > 0).map((s) => s.bangumiId!)
    );
    const alSet = new Set(
      existingSeries.filter((s) => (s.anilistId ?? 0) > 0).map((s) => s.anilistId!)
    );
    const mdSet = new Set(
      existingSeries.filter((s) => Boolean(s.mangadexId)).map((s) => s.mangadexId!.toLowerCase())
    );
    return (item: CatalogSeriesItem) => {
      if (item.tmdbId && tmdbSet.has(`${item.mediaType || 'tv'}:${item.tmdbId}`)) {
        return true;
      }
      if (item.doubanId && doubanSet.has(item.doubanId)) {
        return true;
      }
      if (item.bangumiId && bgmSet.has(item.bangumiId)) {
        return true;
      }
      if (item.anilistId && alSet.has(item.anilistId)) {
        return true;
      }
      if (item.mangadexId && mdSet.has(item.mangadexId.toLowerCase())) {
        return true;
      }
      return titleSet.has(`${item.mediaType || 'tv'}:${item.title.toLowerCase()}`);
    };
  }, [existingSeries]);

  const applySmartDefaultsForItem = (item: CatalogSeriesItem) => {
    const isManga = item.mediaType === 'manga' || item.seriesType === 'manga';
    const isMovie = item.mediaType === 'movie';
    if (isManga) {
      const mangaRf = rootFolders.find((r) => {
        const lower = r.path.toLowerCase();
        return lower.includes('manga') || lower.includes('comic') || r.path.includes('漫画');
      });
      if (mangaRf) setRootFolder(mangaRf.path);
      return;
    }
    if (isMovie) {
      const movieRf = rootFolders.find((r) => {
        const lower = r.path.toLowerCase();
        return lower.includes('movie') || lower.includes('film') || r.path.includes('电影');
      });
      if (movieRf) setRootFolder(movieRf.path);
      return;
    }
    if (item.seriesType === 'anime') {
      const animeRf = rootFolders.find((r) => {
        const lower = r.path.toLowerCase();
        return lower.includes('anime') || r.path.includes('动漫');
      });
      if (animeRf) setRootFolder(animeRf.path);
      const animeQp = qualityProfiles.find((p) =>
        p.id.toLowerCase().includes('anime')
      );
      if (animeQp) setQualityProfileId(animeQp.id);
    }
  };

  const loadTrendingPreset = async (presetId: string, refresh = false) => {
    const preset =
      TRENDING_TAGS.find((t) => t.id === presetId) ?? TRENDING_TAGS[0];
    setActiveTrendingId(preset.id);
    const seq = ++searchSeqRef.current;
    setOnlineLoading(true);
    setErrorMsg('');
    try {
      const res = await api.trendingMetadata({
        source: preset.source,
        mediaType: preset.mediaType,
        tag: preset.tag,
        refresh,
      });
      if (seq !== searchSeqRef.current) return;
      const items = res.result.items ?? [];
      setOnlineItems(items);
      setOnlineCacheHit(Boolean(res.result.cacheHit));
      setOnlineWarnings(res.result.warnings ?? []);
      const firstAvailable = items.find((it) => !isAlreadyInLibrary(it)) ?? items[0];
      if (firstAvailable) {
        setSelectedOnlineKey(getItemKey(firstAvailable));
        applySmartDefaultsForItem(firstAvailable);
      } else {
        setSelectedOnlineKey('');
      }
    } catch (err) {
      if (seq !== searchSeqRef.current) return;
      setOnlineWarnings([
        err instanceof Error ? err.message : '加载在线热门榜单失败',
      ]);
    } finally {
      if (seq === searchSeqRef.current) {
        setOnlineLoading(false);
      }
    }
  };

  const runOnlineSearch = async (
    q: string,
    src: MetadataSource,
    mt: 'all' | 'tv' | 'movie' | 'manga',
    refresh = false
  ) => {
    const clean = q.trim();
    if (!clean) {
      void loadTrendingPreset(activeTrendingId, refresh);
      return;
    }
    const seq = ++searchSeqRef.current;
    setOnlineLoading(true);
    setErrorMsg('');
    try {
      const res = await api.searchMetadata({
        q: clean,
        source: src,
        mediaType: mt,
        refresh,
      });
      if (seq !== searchSeqRef.current) return;
      const items = res.result.items ?? [];
      setOnlineItems(items);
      setOnlineCacheHit(Boolean(res.result.cacheHit));
      setOnlineWarnings(res.result.warnings ?? []);
      const firstAvailable = items.find((it) => !isAlreadyInLibrary(it)) ?? items[0];
      if (firstAvailable) {
        setSelectedOnlineKey(getItemKey(firstAvailable));
        applySmartDefaultsForItem(firstAvailable);
      } else {
        setSelectedOnlineKey('');
      }
    } catch (err) {
      if (seq !== searchSeqRef.current) return;
      setOnlineWarnings([
        err instanceof Error ? err.message : '在线检索影视元数据失败',
      ]);
    } finally {
      if (seq === searchSeqRef.current) {
        setOnlineLoading(false);
      }
    }
  };

  useEffect(() => {
    if (mode !== 'online') return;
    const clean = onlineQuery.trim();
    if (!clean) {
      void loadTrendingPreset(activeTrendingId);
      return;
    }
    const timer = window.setTimeout(() => {
      void runOnlineSearch(clean, onlineSource, onlineMediaType);
    }, 360);
    return () => window.clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, onlineQuery, onlineSource, onlineMediaType]);

  const filteredCatalog = useMemo(() => {
    const q = searchTerm.trim().toLowerCase();
    if (!q) return catalog;
    return catalog.filter(
      (item) =>
        item.title.toLowerCase().includes(q) ||
        item.originalTitle.toLowerCase().includes(q) ||
        item.network.toLowerCase().includes(q) ||
        (item.genres ?? []).some((g) => g.toLowerCase().includes(q))
    );
  }, [catalog, searchTerm]);

  const selectedCatalogItem =
    catalog.find((c) => c.catalogId === selectedCatalogId) ?? null;

  const selectedOnlineItem =
    onlineItems.find((it) => getItemKey(it) === selectedOnlineKey) ?? null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    let targetItem: CatalogSeriesItem | null = null;

    if (mode === 'online') {
      if (!selectedOnlineItem) {
        setErrorMsg('请先从 TMDB / 豆瓣检索结果中选择一部作品。');
        return;
      }
      targetItem = selectedOnlineItem;
    } else if (mode === 'catalog') {
      if (!selectedCatalogItem) {
        setErrorMsg('请先从本地发现目录中选择一部剧集。');
        return;
      }
      targetItem = selectedCatalogItem;
    } else {
      const cleanTitle = customTitle.trim();
      if (!cleanTitle) {
        setErrorMsg('请输入自定义剧集标题。');
        return;
      }
      const genres = customGenres
        .split(/[/,，\s]+/)
        .map((s) => s.trim())
        .filter(Boolean);
      const isCustomManga = customMediaType === 'manga';
      const isCustomMovie = customMediaType === 'movie';
      targetItem = {
        catalogId: '',
        title: cleanTitle,
        originalTitle: customOriginal.trim() || cleanTitle,
        year: Number(customYear) || 2026,
        mediaType: customMediaType,
        network:
          customNetwork.trim() ||
          (isCustomManga ? '漫画连载' : isCustomMovie ? '院线电影' : 'Streaming'),
        status: customStatus,
        seriesType: isCustomManga ? 'manga' : customType,
        runtimeMinutes: isCustomManga
          ? 0
          : isCustomMovie
            ? 115
            : customType === 'anime'
              ? 24
              : 50,
        genres:
          genres.length > 0
            ? genres
            : [isCustomManga ? '漫画' : isCustomMovie ? '电影' : '剧情'],
        overview:
          customOverview.trim() ||
          (isCustomManga
            ? '自定义录入漫画作品。'
            : isCustomMovie
              ? '自定义录入电影作品。'
              : '自定义录入剧集，已接入自动化索引与重命名监控。'),
        accentHue: isCustomManga
          ? '#F97316'
          : customType === 'anime'
            ? '#6366F1'
            : '#0EA5E9',
        seasonsCount: isCustomMovie
          ? 1
          : Math.max(1, Math.min(12, Number(customSeasons) || 1)),
        episodesPerSeason: isCustomMovie
          ? 1
          : Math.max(
              1,
              Math.min(isCustomManga ? 200 : 36, Number(customEpisodes) || 6)
            ),
      };
    }

    if (isAlreadyInLibrary(targetItem)) {
      setErrorMsg(`《${targetItem.title}》已在剧集库中，无需重复添加。`);
      return;
    }
    if (!qualityProfileId || !rootFolder) {
      setErrorMsg('请选择有效的画质配置和存储根目录。');
      return;
    }

    setErrorMsg('');
    setSubmitting(true);
    try {
      await onAddSeries({
        catalogItem: targetItem,
        qualityProfileId,
        rootFolder,
        monitorStrategy,
        searchMissingNow,
        saveToCatalog: (mode === 'custom' || mode === 'online') && saveToCatalog,
      });
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '添加失败');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <motion.div
      className="fixed inset-0 z-50 flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="add-series-title"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.2 }}
    >
      <motion.button
        type="button"
        aria-label="关闭添加剧集弹窗"
        onClick={onClose}
        className="glass-backdrop fixed inset-0"
      />

      <motion.div
        initial={{ opacity: 0, y: 28, scale: 0.96 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 18, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 400, damping: 32, mass: 0.85 }}
        className="glass-modal relative z-10 flex max-h-[90vh] w-full max-w-5xl flex-col overflow-hidden rounded-2xl"
      >
        <div className="flex items-center justify-between border-b border-slate-900/10 px-6 py-4">
          <div className="flex flex-wrap items-center gap-4">
            <div>
              <h2
                id="add-series-title"
                className="text-lg font-semibold text-slate-900"
              >
                添加影视剧集
              </h2>
              <p className="mt-0.5 text-xs text-slate-600">
                实时接入 TMDB 与豆瓣影视库，支持中英剧名、IMDb 编号与智能双源水合
              </p>
            </div>

            <div className="glass-control inline-flex flex-wrap items-center rounded-xl p-1 text-xs gap-0.5">
              <button
                type="button"
                onClick={() => {
                  setMode('online');
                  setErrorMsg('');
                }}
                className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium transition-colors ${
                  mode === 'online'
                    ? 'glass-active-pill text-sky-700 font-semibold'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                <Sparkles className="h-3.5 w-3.5" />
                在线检索 (TMDB · 豆瓣)
              </button>
              <button
                type="button"
                onClick={() => {
                  setMode('catalog');
                  setErrorMsg('');
                }}
                className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium transition-colors ${
                  mode === 'catalog'
                    ? 'glass-active-pill text-sky-700 font-semibold'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                <Library className="h-3.5 w-3.5" />
                本地目录 ({catalog.length})
              </button>
              <button
                type="button"
                onClick={() => {
                  setMode('custom');
                  setErrorMsg('');
                }}
                className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium transition-colors ${
                  mode === 'custom'
                    ? 'glass-active-pill text-sky-700 font-semibold'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                <PenLine className="h-3.5 w-3.5" />
                自定义录入
              </button>
            </div>
          </div>

          <button
            type="button"
            onClick={onClose}
            aria-label="关闭弹窗"
            className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="flex flex-1 flex-col overflow-hidden">
          <div className="grid grid-cols-1 lg:grid-cols-12 flex-1 overflow-auto divide-y lg:divide-y-0 lg:divide-x divide-slate-900/10">
            <div className="lg:col-span-7 p-6 space-y-3.5">
              {mode === 'online' ? (
                <>
                  <div className="flex gap-2">
                    <div className="relative flex-1">
                      <Search
                        className="pointer-events-none absolute left-3.5 top-1/2 z-10 h-4 w-4 -translate-y-1/2 text-slate-400"
                        aria-hidden="true"
                      />
                      <input
                        type="search"
                        value={onlineQuery}
                        onChange={(e) => setOnlineQuery(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            e.preventDefault();
                            void runOnlineSearch(
                              onlineQuery,
                              onlineSource,
                              onlineMediaType
                            );
                          }
                        }}
                        placeholder="搜索剧名/电影/漫画，或输入 tmdb:95396 / douban:34894753 / tt11280740 / bgm:123 / anilist:123 / mangadex:uuid..."
                        aria-label="搜索 TMDB、豆瓣、Bangumi、AniList、MangaDex 元数据"
                        className="glass-control w-full rounded-xl py-2.5 pl-10 pr-3 text-sm text-slate-900 placeholder:text-slate-400 focus:border-sky-500/70 focus:outline-none focus:ring-2 focus:ring-sky-500/20"
                      />
                    </div>
                    <button
                      type="button"
                      disabled={onlineLoading}
                      onClick={() =>
                        void runOnlineSearch(
                          onlineQuery,
                          onlineSource,
                          onlineMediaType
                        )
                      }
                      className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
                    >
                      {onlineLoading ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                      ) : (
                        <Search className="h-3.5 w-3.5" />
                      )}
                      搜索
                    </button>
                    <button
                      type="button"
                      disabled={onlineLoading}
                      onClick={() =>
                        void runOnlineSearch(
                          onlineQuery,
                          onlineSource,
                          onlineMediaType,
                          true
                        )
                      }
                      title={
                        onlineCacheHit
                          ? '当前展示本地缓存结果，点击强制实时拉取最新元数据'
                          : '强制绕过缓存实时刷新'
                      }
                      className={`glass-control inline-flex items-center gap-1 rounded-xl px-3 py-2 text-xs font-medium whitespace-nowrap ${
                        onlineCacheHit
                          ? 'text-emerald-700 dark:text-emerald-300'
                          : 'text-slate-600 hover:text-slate-900'
                      }`}
                    >
                      <RefreshCw
                        className={`h-3.5 w-3.5 ${onlineLoading ? 'animate-spin' : ''}`}
                      />
                      {onlineCacheHit ? '缓存命中 · 刷新' : '实时刷新'}
                    </button>
                  </div>

                  <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                    <div className="glass-control inline-flex items-center rounded-xl p-1 gap-0.5">
                      {(onlineMediaType === 'manga'
                        ? ([
                            ['hybrid', '三源融合', Sparkles],
                            ['bangumi', 'Bangumi', BookOpen],
                            ['anilist', 'AniList', Star],
                            ['mangadex', 'MangaDex', Globe],
                          ] as const)
                        : ([
                            ['hybrid', '双源融合', Sparkles],
                            ['douban', '豆瓣', Globe],
                            ['tmdb', 'TMDB', Tv],
                            ['omdb', 'OMDb', Film],
                          ] as const)
                      ).map(([src, label, Icon]) => (
                        <button
                          key={src}
                          type="button"
                          onClick={() => setOnlineSource(src)}
                          className={`inline-flex items-center gap-1 rounded-lg px-2.5 py-1 font-medium transition-colors ${
                            onlineSource === src
                              ? 'glass-active-pill text-sky-700 font-semibold'
                              : 'text-slate-600 hover:text-slate-900'
                          }`}
                        >
                          <Icon className="h-3 w-3" />
                          {label}
                        </button>
                      ))}
                    </div>

                    <div className="glass-control inline-flex items-center rounded-xl p-1 gap-0.5">
                      {(
                        [
                          ['all', '全部'],
                          ['tv', '剧集·番剧'],
                          ['movie', '电影'],
                          ['manga', '漫画'],
                        ] as const
                      ).map(([mt, label]) => (
                        <button
                          key={mt}
                          type="button"
                          onClick={() => {
                            setOnlineMediaType(mt);
                            if (
                              mt === 'manga' &&
                              !['hybrid', 'bangumi', 'anilist', 'mangadex'].includes(onlineSource)
                            ) {
                              setOnlineSource('hybrid');
                            } else if (
                              mt !== 'manga' &&
                              !['hybrid', 'douban', 'tmdb', 'omdb'].includes(onlineSource)
                            ) {
                              setOnlineSource('hybrid');
                            }
                            if (!onlineQuery.trim()) {
                              if (mt === 'manga') void loadTrendingPreset('manga-hot');
                              else if (mt === 'movie') void loadTrendingPreset('db-movie');
                              else if (mt === 'tv') void loadTrendingPreset('db-hot-tv');
                            }
                          }}
                          className={`rounded-lg px-2.5 py-1 font-medium transition-colors ${
                            onlineMediaType === mt
                              ? 'glass-active-pill text-slate-900 font-semibold'
                              : 'text-slate-600 hover:text-slate-900'
                          }`}
                        >
                          {label}
                        </button>
                      ))}
                    </div>
                  </div>

                  {!onlineQuery.trim() && (
                    <div className="flex items-center gap-1.5 overflow-x-auto pb-1">
                      <span className="inline-flex items-center gap-1 text-[11px] text-slate-500 shrink-0 mr-1">
                        <Flame className="h-3 w-3 text-amber-500" />
                        热门榜单
                      </span>
                      {TRENDING_TAGS.map((tag) => (
                        <button
                          key={tag.id}
                          type="button"
                          onClick={() => void loadTrendingPreset(tag.id)}
                          className={`rounded-full px-2.5 py-1 text-[11px] font-medium whitespace-nowrap transition-colors ${
                            activeTrendingId === tag.id
                              ? 'bg-sky-500/15 text-sky-700 dark:text-sky-300 border border-sky-500/30 font-semibold'
                              : 'glass-control text-slate-600 hover:text-slate-900'
                          }`}
                        >
                          {tag.label}
                        </button>
                      ))}
                    </div>
                  )}

                  {onlineWarnings.length > 0 && (
                    <div className="rounded-xl border border-amber-200/80 bg-amber-50/85 dark:border-amber-500/25 dark:bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200 flex items-center justify-between gap-2">
                      <div className="flex items-start gap-2 min-w-0">
                        <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5 text-amber-600" />
                        <span className="line-clamp-2">
                          {onlineWarnings.join('；')}
                        </span>
                      </div>
                      {onOpenMetadataSettings &&
                        !metadataConfig?.tmdbApiKey && (
                          <button
                            type="button"
                            onClick={() => {
                              onClose();
                              onOpenMetadataSettings();
                            }}
                            className="inline-flex items-center gap-1 shrink-0 rounded-lg bg-amber-500/15 px-2 py-1 text-[11px] font-semibold text-amber-800 dark:text-amber-200 hover:bg-amber-500/25"
                          >
                            <Settings2 className="h-3 w-3" />
                            配置 TMDB Key
                          </button>
                        )}
                    </div>
                  )}

                  <div
                    className="space-y-2 max-h-[360px] overflow-y-auto pr-1"
                    role="radiogroup"
                    aria-label="在线影视检索结果"
                  >
                    {onlineLoading ? (
                      <div className="py-14 flex flex-col items-center justify-center gap-2 text-xs text-slate-500">
                        <Loader2 className="h-5 w-5 animate-spin text-sky-600" />
                        <span>正在实时拉取 TMDB 与豆瓣影视数据...</span>
                      </div>
                    ) : onlineItems.length === 0 ? (
                      <div className="py-12 text-center space-y-2">
                        <p className="text-sm text-slate-500">
                          {onlineQuery.trim()
                            ? `未检索到与「${onlineQuery}」匹配的影视条目`
                            : '暂无榜单数据，可直接在上方输入剧名搜索'}
                        </p>
                        {onlineQuery.trim() && (
                          <button
                            type="button"
                            onClick={() => {
                              setCustomTitle(onlineQuery.trim());
                              setMode('custom');
                            }}
                            className="text-xs font-semibold text-sky-600 hover:text-sky-700"
                          >
                            切换至「自定义录入」直接创建《{onlineQuery.trim()}》 →
                          </button>
                        )}
                      </div>
                    ) : (
                      onlineItems.map((item) => {
                        const key = getItemKey(item);
                        const alreadyAdded = isAlreadyInLibrary(item);
                        const isSelected = selectedOnlineKey === key;
                        const isMangaItem =
                          item.mediaType === 'manga' || item.seriesType === 'manga';
                        const sourceBadge =
                          item.tmdbId && item.doubanId
                            ? 'TMDB + 豆瓣'
                            : item.tmdbId
                              ? `TMDB #${item.tmdbId}`
                              : item.doubanId
                                ? `豆瓣 #${item.doubanId}`
                                : item.bangumiId && item.anilistId
                                  ? 'BGM + AL'
                                  : item.bangumiId
                                    ? `BGM #${item.bangumiId}`
                                    : item.anilistId
                                      ? `AL #${item.anilistId}`
                                      : item.mangadexId
                                        ? `MD ${item.mangadexId.slice(0, 8)}`
                                        : '在线源';

                        return (
                          <button
                            key={key}
                            type="button"
                            role="radio"
                            aria-checked={isSelected}
                            disabled={alreadyAdded}
                            onClick={() => {
                              setSelectedOnlineKey(key);
                              applySmartDefaultsForItem(item);
                              setErrorMsg('');
                            }}
                            className={`w-full rounded-xl p-3 text-left transition-all flex gap-3.5 ${
                              alreadyAdded
                                ? 'border border-slate-900/5 bg-slate-900/[0.02] opacity-55 cursor-not-allowed'
                                : isSelected
                                  ? 'glass-nav-active'
                                  : 'glass-subcard'
                            }`}
                          >
                            <div className="w-14 aspect-[2/3] shrink-0 overflow-hidden rounded-lg border border-slate-900/10 shadow-sm">
                              <SeriesPoster
                                posterKey={item.posterKey || item.catalogId}
                                posterUrl={item.posterUrl}
                                enableImageProxy={enableImageProxy}
                                title={item.title}
                                year={item.year}
                                network={item.network}
                                mediaType={item.mediaType}
                                accentHue={item.accentHue}
                                className="h-full w-full"
                              />
                            </div>

                            <div className="flex-1 min-w-0">
                              <div className="flex items-start justify-between gap-2">
                                <div className="min-w-0">
                                  <p className="text-sm font-semibold text-slate-900 truncate">
                                    {item.title}
                                    {item.originalTitle &&
                                      item.originalTitle !== item.title && (
                                        <span className="ml-2 text-xs font-normal text-slate-500">
                                          {item.originalTitle}
                                        </span>
                                      )}
                                  </p>
                                  <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-slate-500">
                                    {item.year > 0 && (
                                      <span className="font-mono tabular-nums">
                                        {item.year}
                                      </span>
                                    )}
                                    <span className="inline-flex items-center gap-0.5 rounded bg-slate-900/[0.05] dark:bg-white/[0.08] px-1.5 py-0.5 text-slate-700 dark:text-slate-300">
                                      {isMangaItem ? (
                                        <BookOpen className="h-2.5 w-2.5" />
                                      ) : item.mediaType === 'movie' ? (
                                        <Film className="h-2.5 w-2.5" />
                                      ) : (
                                        <Tv className="h-2.5 w-2.5" />
                                      )}
                                      {isMangaItem
                                        ? '漫画'
                                        : item.mediaType === 'movie'
                                          ? '电影'
                                          : item.seriesType === 'anime'
                                            ? '动漫番剧'
                                            : '剧集'}
                                    </span>
                                    {item.doubanRating ? (
                                      <span className="inline-flex items-center gap-0.5 rounded bg-emerald-500/12 px-1.5 py-0.5 font-mono font-semibold text-emerald-700 dark:text-emerald-300">
                                        豆瓣 {item.doubanRating.toFixed(1)}
                                      </span>
                                    ) : null}
                                    {item.rating && !isMangaItem ? (
                                      <span className="inline-flex items-center gap-0.5 rounded bg-sky-500/12 px-1.5 py-0.5 font-mono font-semibold text-sky-700 dark:text-sky-300">
                                        <Star className="h-2.5 w-2.5 fill-current" />
                                        TMDB {item.rating.toFixed(1)}
                                      </span>
                                    ) : null}
                                    {item.imdbRating ? (
                                      <span className="rounded bg-amber-500/15 px-1.5 py-0.5 font-mono font-semibold text-amber-800 dark:text-amber-300">
                                        IMDb {item.imdbRating.toFixed(1)}
                                      </span>
                                    ) : null}
                                    {item.rottenTomatoesRating ? (
                                      <span className="rounded bg-rose-500/12 px-1.5 py-0.5 font-mono font-semibold text-rose-700 dark:text-rose-300">
                                        RT {item.rottenTomatoesRating}%
                                      </span>
                                    ) : null}
                                    {item.metacriticScore ? (
                                      <span className="rounded bg-lime-500/12 px-1.5 py-0.5 font-mono font-semibold text-lime-700 dark:text-lime-300">
                                        MC {item.metacriticScore}
                                      </span>
                                    ) : null}
                                    {item.bangumiRating ? (
                                      <span className="rounded bg-pink-500/12 px-1.5 py-0.5 font-mono font-semibold text-pink-700 dark:text-pink-300">
                                        BGM {item.bangumiRating.toFixed(1)}
                                      </span>
                                    ) : null}
                                    {item.anilistRating ? (
                                      <span className="rounded bg-indigo-500/12 px-1.5 py-0.5 font-mono font-semibold text-indigo-700 dark:text-indigo-300">
                                        AL {item.anilistRating.toFixed(1)}
                                      </span>
                                    ) : null}
                                    <span className="font-mono text-[10px] text-slate-400">
                                      {sourceBadge}
                                    </span>
                                  </div>
                                </div>

                                {alreadyAdded ? (
                                  <span className="text-xs text-emerald-600 font-medium whitespace-nowrap">
                                    已在库中
                                  </span>
                                ) : isSelected ? (
                                  <Check
                                    className="h-4 w-4 text-sky-600 shrink-0 mt-0.5"
                                    aria-hidden="true"
                                  />
                                ) : null}
                              </div>

                              {(item.genres?.length > 0 ||
                                (item.authors && item.authors.length > 0) ||
                                item.publisher ||
                                item.volumesCount ||
                                item.chaptersCount ||
                                (item.cast && item.cast.length > 0)) && (
                                <p className="mt-1 text-[11px] text-slate-500 truncate">
                                  {isMangaItem
                                    ? [
                                        item.authors?.length
                                          ? `作者：${item.authors.slice(0, 3).join(' / ')}`
                                          : '',
                                        item.publisher || '',
                                        item.volumesCount ? `${item.volumesCount} 卷` : '',
                                        item.chaptersCount ? `${item.chaptersCount} 话` : '',
                                        item.genres?.slice(0, 2).join(' / ') || '',
                                      ]
                                        .filter(Boolean)
                                        .join(' · ')
                                    : `${item.genres?.slice(0, 3).join(' / ')}${
                                        item.cast && item.cast.length > 0
                                          ? ` · 主演：${item.cast.slice(0, 3).join(' / ')}`
                                          : ''
                                      }`}
                                </p>
                              )}

                              {item.overview && (
                                <p className="mt-1 text-xs text-slate-600 line-clamp-2 leading-relaxed">
                                  {item.overview}
                                </p>
                              )}
                            </div>
                          </button>
                        );
                      })
                    )}
                  </div>
                </>
              ) : mode === 'catalog' ? (
                <>
                  <div className="relative">
                    <Search
                      className="pointer-events-none absolute left-3.5 top-1/2 z-10 h-4 w-4 -translate-y-1/2 text-slate-400"
                      aria-hidden="true"
                    />
                    <input
                      type="search"
                      value={searchTerm}
                      onChange={(e) => setSearchTerm(e.target.value)}
                      placeholder="输入中文剧名、英文原名或电视网..."
                      aria-label="搜索本地发现目录剧集"
                      className="glass-control w-full rounded-xl py-2.5 pl-10 pr-3 text-sm text-slate-900 placeholder:text-slate-400 focus:border-sky-500/70 focus:outline-none focus:ring-2 focus:ring-sky-500/20"
                    />
                  </div>

                  <div
                    className="space-y-2 max-h-[380px] overflow-y-auto pr-1"
                    role="radiogroup"
                    aria-label="本地目录检索结果"
                  >
                    {filteredCatalog.length === 0 ? (
                      <div className="py-10 text-center space-y-2">
                        <p className="text-sm text-slate-500">
                          {catalog.length === 0
                            ? '本地发现目录暂无已保存剧集'
                            : `未在本地目录中找到匹配「${searchTerm}」的条目`}
                        </p>
                        <button
                          type="button"
                          onClick={() => {
                            if (searchTerm.trim()) {
                              setOnlineQuery(searchTerm);
                            }
                            setMode('online');
                          }}
                          className="text-xs font-semibold text-sky-600 hover:text-sky-700"
                        >
                          切换至「在线检索」查询 TMDB 与豆瓣 →
                        </button>
                      </div>
                    ) : (
                      filteredCatalog.map((item) => {
                        const alreadyAdded = isAlreadyInLibrary(item);
                        const isSelected = selectedCatalogId === item.catalogId;
                        return (
                          <button
                            key={item.catalogId}
                            type="button"
                            role="radio"
                            aria-checked={isSelected}
                            disabled={alreadyAdded}
                            onClick={() => {
                              setSelectedCatalogId(item.catalogId);
                              applySmartDefaultsForItem(item);
                              setErrorMsg('');
                            }}
                            className={`w-full rounded-xl p-3.5 text-left transition-all ${
                              alreadyAdded
                                ? 'border border-slate-900/5 bg-slate-900/[0.02] opacity-55 cursor-not-allowed'
                                : isSelected
                                  ? 'glass-nav-active'
                                  : 'glass-subcard'
                            }`}
                          >
                            <div className="flex items-start justify-between gap-3">
                              <div>
                                <p className="text-sm font-semibold text-slate-900">
                                  {item.title}
                                  <span className="ml-2 text-xs font-normal text-slate-500">
                                    {item.originalTitle}
                                  </span>
                                </p>
                                <p className="mt-1 text-xs text-slate-500">
                                  {item.network} ·{' '}
                                  <span className="font-mono tabular-nums">
                                    {item.year}
                                  </span>{' '}
                                  · {item.seriesType === 'anime' ? '动漫' : '标准剧集'} ·{' '}
                                  {(item.genres ?? []).join(' / ')} · 共 {item.seasonsCount} 季
                                </p>
                              </div>
                              {alreadyAdded ? (
                                <span className="text-xs text-emerald-600 font-medium whitespace-nowrap">
                                  已在库中
                                </span>
                              ) : isSelected ? (
                                <Check
                                  className="h-4 w-4 text-sky-600 shrink-0 mt-0.5"
                                  aria-hidden="true"
                                />
                              ) : null}
                            </div>
                            <p className="mt-2 text-xs text-slate-600 line-clamp-2 leading-relaxed">
                              {item.overview}
                            </p>
                          </button>
                        );
                      })
                    )}
                  </div>
                </>
              ) : (
                <div className="space-y-3.5">
                  <div className="flex items-center gap-2 text-xs">
                    <span className="text-slate-600">作品类型：</span>
                    <div className="glass-control inline-flex items-center rounded-xl p-1 gap-0.5">
                      {(
                        [
                          ['tv', '剧集 / 番剧'],
                          ['movie', '电影'],
                          ['manga', '漫画'],
                        ] as const
                      ).map(([mt, label]) => (
                        <button
                          key={mt}
                          type="button"
                          onClick={() => {
                            setCustomMediaType(mt);
                            if (mt === 'manga') {
                              setCustomType('manga');
                              setCustomNetwork('漫画连载');
                              setCustomGenres('漫画');
                              const rf = rootFolders.find((r) => {
                                const lower = r.path.toLowerCase();
                                return lower.includes('manga') || lower.includes('comic') || r.path.includes('漫画');
                              });
                              if (rf) setRootFolder(rf.path);
                            } else if (mt === 'movie') {
                              setCustomType('standard');
                              setCustomNetwork('院线电影');
                              setCustomGenres('电影');
                              setCustomSeasons(1);
                              setCustomEpisodes(1);
                              const rf = rootFolders.find((r) => {
                                const lower = r.path.toLowerCase();
                                return lower.includes('movie') || lower.includes('film') || r.path.includes('电影');
                              });
                              if (rf) setRootFolder(rf.path);
                            } else {
                              if (customType === 'manga') setCustomType('standard');
                            }
                          }}
                          className={`rounded-lg px-2.5 py-1 font-medium transition-colors ${
                            customMediaType === mt
                              ? 'glass-active-pill text-slate-900 font-semibold'
                              : 'text-slate-600 hover:text-slate-900'
                          }`}
                        >
                          {label}
                        </button>
                      ))}
                    </div>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                    <label className="block text-xs">
                      <span className="text-slate-600">中文剧名 *</span>
                      <input
                        type="text"
                        value={customTitle}
                        onChange={(e) => setCustomTitle(e.target.value)}
                        placeholder="如：辐射 / 葬送的芙莉莲"
                        className="glass-control mt-1 w-full rounded-xl px-3 py-2 text-sm text-slate-900"
                      />
                    </label>
                    <label className="block text-xs">
                      <span className="text-slate-600">英文/原名（用于生成检索词）</span>
                      <input
                        type="text"
                        value={customOriginal}
                        onChange={(e) => setCustomOriginal(e.target.value)}
                        placeholder="如：Fallout / Sousou no Frieren"
                        className="glass-control mt-1 w-full rounded-xl px-3 py-2 text-sm text-slate-900"
                      />
                    </label>
                  </div>

                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
                    <label className="block text-xs">
                      <span className="text-slate-600">首播年份</span>
                      <input
                        type="number"
                        value={customYear}
                        onChange={(e) => setCustomYear(Number(e.target.value))}
                        className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-sm text-slate-900"
                      />
                    </label>
                    <label className="block text-xs">
                      <span className="text-slate-600">播出平台</span>
                      <input
                        type="text"
                        value={customNetwork}
                        onChange={(e) => setCustomNetwork(e.target.value)}
                        className="glass-control mt-1 w-full rounded-xl px-3 py-2 text-sm text-slate-900"
                      />
                    </label>
                    <label className="block text-xs">
                      <span className="text-slate-600">总季数</span>
                      <input
                        type="number"
                        min={1}
                        max={12}
                        value={customSeasons}
                        onChange={(e) => setCustomSeasons(Number(e.target.value))}
                        className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-sm text-slate-900"
                      />
                    </label>
                    <label className="block text-xs">
                      <span className="text-slate-600">每季集数</span>
                      <input
                        type="number"
                        min={1}
                        max={36}
                        value={customEpisodes}
                        onChange={(e) => setCustomEpisodes(Number(e.target.value))}
                        className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-sm text-slate-900"
                      />
                    </label>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                    <div className="block text-xs">
                      <span className="text-slate-600">剧集类型（决定命名模板）</span>
                      <div className="mt-1">
                        <GlassSelect
                          value={customType}
                          onChange={(v) => {
                            const t = v as SeriesType;
                            setCustomType(t);
                            if (t === 'anime') {
                              const animeRf = rootFolders.find((r) =>
                                r.path.includes('anime')
                              );
                              if (animeRf) setRootFolder(animeRf.path);
                              const animeQp = qualityProfiles.find((p) =>
                                p.id.includes('anime')
                              );
                              if (animeQp) setQualityProfileId(animeQp.id);
                            }
                          }}
                          className="w-full"
                          options={[
                            { value: 'standard', label: '标准剧集 (S01E01)' },
                            { value: 'anime', label: '动漫番剧 (绝对集号)' },
                            { value: 'daily', label: '日播节目 (按日期)' },
                          ]}
                        />
                      </div>
                    </div>

                    <div className="block text-xs">
                      <span className="text-slate-600">连载状态</span>
                      <div className="mt-1">
                        <GlassSelect
                          value={customStatus}
                          onChange={(v) => setCustomStatus(v as SeriesStatus)}
                          className="w-full"
                          options={[
                            { value: 'continuing', label: '连载中' },
                            { value: 'ended', label: '已完结' },
                          ]}
                        />
                      </div>
                    </div>

                    <label className="block text-xs">
                      <span className="text-slate-600">题材标签</span>
                      <input
                        type="text"
                        value={customGenres}
                        onChange={(e) => setCustomGenres(e.target.value)}
                        placeholder="科幻 / 悬疑"
                        className="glass-control mt-1 w-full rounded-xl px-3 py-2 text-sm text-slate-900"
                      />
                    </label>
                  </div>

                  <label className="block text-xs">
                    <span className="text-slate-600">剧情简介</span>
                    <textarea
                      rows={2}
                      value={customOverview}
                      onChange={(e) => setCustomOverview(e.target.value)}
                      placeholder="选填剧集简介..."
                      className="glass-control mt-1 w-full rounded-xl px-3 py-2 text-xs text-slate-900 resize-none"
                    />
                  </label>

                  <label className="inline-flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={saveToCatalog}
                      onChange={(e) => setSaveToCatalog(e.target.checked)}
                      className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                    />
                    同时保存到本地发现目录
                  </label>
                </div>
              )}
            </div>

            <div className="lg:col-span-5 p-6 space-y-4 bg-slate-900/[0.02]">
              <h3 className="text-sm font-semibold text-slate-900">
                入库与监控选项
              </h3>

              {mode === 'online' && selectedOnlineItem && (
                <div className="glass-panel rounded-xl p-3 flex items-center gap-3">
                  <div className="w-10 aspect-[2/3] shrink-0 overflow-hidden rounded-lg border border-slate-900/10">
                    <SeriesPoster
                      posterKey={
                        selectedOnlineItem.posterKey ||
                        selectedOnlineItem.catalogId
                      }
                      posterUrl={selectedOnlineItem.posterUrl}
                      enableImageProxy={enableImageProxy}
                      title={selectedOnlineItem.title}
                      year={selectedOnlineItem.year}
                      accentHue={selectedOnlineItem.accentHue}
                      className="h-full w-full"
                    />
                  </div>
                  <div className="min-w-0 text-xs">
                    <p className="font-semibold text-slate-900 truncate">
                      {selectedOnlineItem.title}
                    </p>
                    <p className="text-slate-500 truncate mt-0.5">
                      入库时将自动拉取完整分季标题、首播排期与演职员表
                    </p>
                  </div>
                </div>
              )}

              <div className="block text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-slate-600">存储根目录</span>
                  {onOpenFileManager && (
                    <motion.button
                      type="button"
                      whileTap={{ scale: 0.95 }}
                      onClick={() =>
                        onOpenFileManager(rootFolder, (nextPath) =>
                          setRootFolder(nextPath)
                        )
                      }
                      className="inline-flex items-center gap-1 text-[11px] font-semibold text-sky-600 hover:text-sky-700 transition-colors"
                    >
                      <FolderOpen className="h-3 w-3" />
                      文件管理选择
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
                          onOpenFileManager('', (nextPath) =>
                            setRootFolder(nextPath)
                          )
                        }
                        className="glass-control w-full flex items-center justify-center gap-1.5 rounded-xl px-3 py-2.5 text-xs font-medium text-sky-700 hover:text-sky-800 transition-colors"
                      >
                        <FolderOpen className="h-3.5 w-3.5" />
                        尚未配置存储路径，打开独立文件管理弹窗挂载
                      </motion.button>
                    ) : (
                      <p className="rounded-xl border border-dashed border-slate-900/15 px-3 py-2 text-xs text-slate-500">
                        暂无可用存储路径，请管理员先在系统设置中添加
                      </p>
                    )
                  ) : (
                    <GlassSelect
                      ariaLabel="存储根目录"
                      value={rootFolder}
                      onChange={setRootFolder}
                      mono
                      className="w-full"
                      options={rootFolders.map((rf) => ({
                        value: rf.path,
                        label: `${rf.path}（剩余 ${rf.freeSpaceGB} GB）`,
                      }))}
                    />
                  )}
                </div>
              </div>

              <div className="block text-xs">
                <span className="text-slate-600">画质配置</span>
                <div className="mt-1.5">
                  <GlassSelect
                    ariaLabel="画质配置"
                    value={qualityProfileId}
                    onChange={setQualityProfileId}
                    className="w-full"
                    options={qualityProfiles.map((p) => ({
                      value: p.id,
                      label: `${p.name}（目标 ${p.cutoff}）`,
                    }))}
                  />
                </div>
              </div>

              <div className="block text-xs">
                <span className="text-slate-600">监控策略</span>
                <div className="mt-1.5">
                  <GlassSelect
                    ariaLabel="监控策略"
                    value={monitorStrategy}
                    onChange={(val) =>
                      setMonitorStrategy(val as MonitorStrategy)
                    }
                    className="w-full"
                    options={[
                      { value: 'all', label: '监控全部剧集（含历史与未来）' },
                      { value: 'future', label: '仅监控未来播出剧集' },
                      { value: 'missing', label: '仅监控已播出缺失剧集' },
                      { value: 'none', label: '暂不开启自动监控' },
                    ]}
                  />
                </div>
              </div>

              <label className="flex items-start gap-2.5 pt-1 text-xs text-slate-700 cursor-pointer">
                <input
                  type="checkbox"
                  checked={searchMissingNow}
                  onChange={(e) => setSearchMissingNow(e.target.checked)}
                  className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                />
                <span>
                  添加后立即触发 Go 后端自动检索缺失分集，并将匹配源推送至下载队列
                </span>
              </label>

              {errorMsg && (
                <p
                  role="alert"
                  className="rounded-xl border border-red-200 bg-red-50 text-red-700 dark:border-red-500/30 dark:bg-red-500/12 dark:text-red-300 px-3 py-2 text-xs"
                >
                  {errorMsg}
                </p>
              )}
            </div>
          </div>

          <div className="flex items-center justify-between border-t border-slate-900/10 px-6 py-4 bg-slate-900/[0.02]">
            <p className="text-xs text-slate-600 truncate pr-4">
              {mode === 'online'
                ? selectedOnlineItem
                  ? `已选择：${selectedOnlineItem.title}（${selectedOnlineItem.year || '待定'}）`
                  : '请从左侧在线检索或热门榜单选择一部作品'
                : mode === 'catalog'
                  ? selectedCatalogItem
                    ? `已选择：${selectedCatalogItem.title}（${selectedCatalogItem.year}）`
                    : '请选择一部剧集'
                  : customTitle.trim()
                    ? `准备录入：《${customTitle.trim()}》`
                    : '请填写自定义剧集信息'}
            </p>
            <div className="flex items-center gap-3 shrink-0">
              <button
                type="button"
                onClick={onClose}
                className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={submitting}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white transition-all whitespace-nowrap disabled:opacity-50"
              >
                {submitting ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Plus className="h-3.5 w-3.5" />
                )}
                {submitting
                  ? '正在拉取元数据并入库...'
                  : searchMissingNow
                    ? '添加并检索缺失'
                    : '添加到剧集库'}
              </button>
            </div>
          </div>
        </form>
      </motion.div>
    </motion.div>
  );
}
