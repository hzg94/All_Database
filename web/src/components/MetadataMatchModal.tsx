import { useEffect, useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  BookOpen,
  Check,
  Film,
  Globe,
  Link2,
  Loader2,
  RefreshCw,
  Search,
  Sparkles,
  Star,
  Tv,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import type { CatalogSeriesItem, MetadataSource, Series } from '@/types';
import { SeriesPoster } from './SeriesPoster';

interface MetadataMatchModalProps {
  series: Series;
  defaultSource?: MetadataSource;
  enableImageProxy?: boolean;
  onClose: () => void;
  onMatched: (
    item: CatalogSeriesItem,
    overwriteTitle: boolean
  ) => Promise<void>;
}

export function MetadataMatchModal({
  series,
  defaultSource = 'hybrid',
  enableImageProxy = true,
  onClose,
  onMatched,
}: MetadataMatchModalProps) {
  const initialMT = (
    series.mediaType === 'movie'
      ? 'movie'
      : series.mediaType === 'manga' || series.seriesType === 'manga'
        ? 'manga'
        : series.mediaType === 'tv'
          ? 'tv'
          : 'all'
  ) as 'all' | 'tv' | 'movie' | 'manga';

  const [query, setQuery] = useState(series.title);
  const [mediaType, setMediaType] = useState<'all' | 'tv' | 'movie' | 'manga'>(initialMT);
  const [source, setSource] = useState<MetadataSource>(
    initialMT === 'manga'
      ? 'hybrid'
      : defaultSource === 'local'
        ? 'hybrid'
        : defaultSource
  );
  const [results, setResults] = useState<CatalogSeriesItem[]>([]);
  const [warnings, setWarnings] = useState<string[]>([]);
  const [cacheHit, setCacheHit] = useState(false);
  const [loading, setLoading] = useState(false);
  const [selected, setSelected] = useState<CatalogSeriesItem | null>(null);
  const [overwriteTitle, setOverwriteTitle] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  const runSearch = async (
    q: string,
    src: string,
    mt: 'all' | 'tv' | 'movie' | 'manga' = mediaType,
    refresh = false
  ) => {
    const clean = q.trim();
    if (!clean) return;
    setLoading(true);
    setErrorMsg('');
    try {
      const res = await api.searchMetadata({
        q: clean,
        source: src,
        mediaType: mt,
        refresh,
      });
      const items = res.result.items ?? [];
      setResults(items);
      setCacheHit(Boolean(res.result.cacheHit));
      setWarnings(res.result.warnings ?? []);
      if (items.length > 0) {
        setSelected(items[0]);
      } else {
        setSelected(null);
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '检索元数据失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void runSearch(series.title, source, mediaType);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [source, mediaType]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected) {
      setErrorMsg('请先选择一个要绑定的元数据词条');
      return;
    }
    setSubmitting(true);
    setErrorMsg('');
    try {
      await onMatched(selected, overwriteTitle);
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '元数据绑定同步失败');
    } finally {
      setSubmitting(false);
    }
  };

  const sourceOptions =
    mediaType === 'manga'
      ? ([
          ['hybrid', '漫画三源融合', Sparkles],
          ['bangumi', 'Bangumi', BookOpen],
          ['anilist', 'AniList', Star],
          ['mangadex', 'MangaDex', Globe],
        ] as const)
      : ([
          ['hybrid', '智能双源融合', Sparkles],
          ['douban', '豆瓣', Globe],
          ['tmdb', 'TMDB', Tv],
          ['omdb', 'OMDb', Film],
        ] as const);

  return (
    <motion.div
      className="fixed inset-0 z-50 flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="match-metadata-title"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
    >
      <motion.button
        type="button"
        aria-label="关闭元数据匹配弹窗"
        onClick={onClose}
        className="glass-backdrop fixed inset-0"
      />

      <motion.div
        initial={{ opacity: 0, y: 24, scale: 0.96 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 16, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 400, damping: 32 }}
        className="glass-modal relative z-10 flex max-h-[86vh] w-full max-w-3xl flex-col overflow-hidden rounded-2xl"
      >
        <div className="flex items-center justify-between border-b border-slate-900/10 px-6 py-4">
          <div>
            <h2
              id="match-metadata-title"
              className="text-base font-semibold text-slate-900 flex items-center gap-2"
            >
              <Link2 className="h-4 w-4 text-sky-600" />
              匹配影视 / 漫画元数据
            </h2>
            <p className="mt-0.5 text-xs text-slate-600">
              为《{series.title}》绑定外部词条，自动同步高清海报、多平台评分、演职员/作者与精确分集/卷话目录（不会覆盖已入库文件状态）
            </p>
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
          <div className="p-5 space-y-4 overflow-y-auto flex-1">
            <div className="flex flex-col sm:flex-row gap-2.5">
              <div className="relative flex-1">
                <Search className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
                <input
                  type="search"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      void runSearch(query, source, mediaType);
                    }
                  }}
                  placeholder="输入名称，或 tmdb:95396 / douban:34894753 / tt11280740 / bgm:123 / anilist:123 / mangadex:uuid..."
                  className="glass-control w-full rounded-xl py-2 pl-10 pr-3 text-sm text-slate-900 placeholder:text-slate-400 focus:border-sky-500/70 focus:outline-none"
                />
              </div>
              <button
                type="button"
                disabled={loading}
                onClick={() => void runSearch(query, source, mediaType)}
                className="glass-control inline-flex items-center justify-center gap-1.5 rounded-xl px-4 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
              >
                {loading ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Search className="h-3.5 w-3.5" />
                )}
                在线检索
              </button>
              <button
                type="button"
                disabled={loading}
                onClick={() => void runSearch(query, source, mediaType, true)}
                title="绕过本地缓存强制实时检索最新数据"
                className={`glass-control inline-flex items-center justify-center gap-1 rounded-xl px-3 py-2 text-xs font-medium whitespace-nowrap ${
                  cacheHit
                    ? 'text-emerald-700 dark:text-emerald-300'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                <RefreshCw
                  className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`}
                />
                {cacheHit ? '缓存 · 刷新' : '实时刷新'}
              </button>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
              <div className="flex flex-wrap items-center gap-2">
                <div className="glass-control inline-flex items-center rounded-xl p-1 gap-0.5">
                  {(
                    [
                      ['all', '全部'],
                      ['tv', '剧集'],
                      ['movie', '电影'],
                      ['manga', '漫画'],
                    ] as const
                  ).map(([mt, label]) => (
                    <button
                      key={mt}
                      type="button"
                      onClick={() => {
                        setMediaType(mt);
                        if (mt === 'manga' && !['hybrid', 'bangumi', 'anilist', 'mangadex'].includes(source)) {
                          setSource('hybrid');
                        } else if (mt !== 'manga' && !['hybrid', 'douban', 'tmdb', 'omdb'].includes(source)) {
                          setSource('hybrid');
                        }
                      }}
                      className={`rounded-lg px-2 py-1 font-medium transition-colors ${
                        mediaType === mt
                          ? 'glass-active-pill text-slate-900 font-semibold'
                          : 'text-slate-600 hover:text-slate-900'
                      }`}
                    >
                      {label}
                    </button>
                  ))}
                </div>

                <div className="glass-control inline-flex items-center rounded-xl p-1 gap-0.5">
                  {sourceOptions.map(([id, label, Icon]) => (
                    <button
                      key={id}
                      type="button"
                      onClick={() => setSource(id)}
                      className={`inline-flex items-center gap-1 rounded-lg px-2.5 py-1 font-medium transition-colors ${
                        source === id
                          ? 'glass-active-pill text-sky-700 font-semibold'
                          : 'text-slate-600 hover:text-slate-900'
                      }`}
                    >
                      <Icon className="h-3 w-3" />
                      {label}
                    </button>
                  ))}
                </div>
              </div>

              <label className="inline-flex items-center gap-2 text-xs text-slate-600 cursor-pointer">
                <input
                  type="checkbox"
                  checked={overwriteTitle}
                  onChange={(e) => setOverwriteTitle(e.target.checked)}
                  className="h-3.5 w-3.5 rounded border-slate-300 accent-sky-600"
                />
                同时用词条标准译名覆盖当前标题
              </label>
            </div>

            {warnings.length > 0 && (
              <div className="rounded-xl border border-amber-200/80 bg-amber-50/80 dark:border-amber-500/25 dark:bg-amber-500/10 px-3.5 py-2 text-xs text-amber-800 dark:text-amber-200 flex items-start gap-2">
                <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5 text-amber-600" />
                <span>{warnings.join('；')}</span>
              </div>
            )}

            <div className="space-y-2 max-h-[340px] overflow-y-auto pr-1">
              {loading ? (
                <div className="py-12 flex items-center justify-center gap-2 text-xs text-slate-500">
                  <Loader2 className="h-4 w-4 animate-spin text-sky-600" />
                  正在检索在线元数据词条...
                </div>
              ) : results.length === 0 ? (
                <div className="py-12 text-center text-xs text-slate-500">
                  未检索到匹配词条，可尝试输入英文/日文原名，或粘贴 TMDB / 豆瓣 / Bangumi / AniList / MangaDex 链接与编号
                </div>
              ) : (
                results.map((item) => {
                  const isManga = item.mediaType === 'manga' || item.seriesType === 'manga';
                  const isSelected =
                    selected?.catalogId === item.catalogId &&
                    selected?.tmdbId === item.tmdbId &&
                    selected?.doubanId === item.doubanId &&
                    selected?.bangumiId === item.bangumiId &&
                    selected?.anilistId === item.anilistId &&
                    selected?.mangadexId === item.mangadexId;
                  return (
                    <button
                      key={`${item.catalogId}-${item.tmdbId ?? 0}-${item.doubanId ?? ''}-${item.bangumiId ?? 0}-${item.anilistId ?? 0}-${item.mangadexId ?? ''}`}
                      type="button"
                      onClick={() => setSelected(item)}
                      className={`w-full rounded-xl border p-3 text-left transition-all flex gap-3.5 ${
                        isSelected
                          ? 'glass-nav-active'
                          : 'border-slate-900/10 bg-white/60 hover:bg-white dark:bg-white/[0.03] dark:hover:bg-white/[0.07]'
                      }`}
                    >
                      <div className="w-12 aspect-[2/3] shrink-0 overflow-hidden rounded-lg border border-slate-900/10">
                        <SeriesPoster
                          posterKey={item.posterKey || item.catalogId}
                          posterUrl={item.posterUrl}
                          enableImageProxy={enableImageProxy}
                          title={item.title}
                          year={item.year}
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
                                <span className="font-mono">{item.year}</span>
                              )}
                              <span>·</span>
                              <span className="inline-flex items-center gap-0.5">
                                {isManga ? (
                                  <BookOpen className="h-3 w-3" />
                                ) : item.mediaType === 'movie' ? (
                                  <Film className="h-3 w-3" />
                                ) : (
                                  <Tv className="h-3 w-3" />
                                )}
                                {isManga
                                  ? '漫画'
                                  : item.mediaType === 'movie'
                                    ? '电影'
                                    : item.seriesType === 'anime'
                                      ? '动漫番剧'
                                      : '剧集'}
                              </span>
                              {item.doubanRating ? (
                                <span className="inline-flex items-center gap-0.5 rounded-md bg-emerald-500/12 px-1.5 py-0.5 font-mono font-semibold text-emerald-700 dark:text-emerald-300">
                                  豆瓣 {item.doubanRating.toFixed(1)}
                                </span>
                              ) : null}
                              {item.rating ? (
                                <span className="inline-flex items-center gap-0.5 rounded-md bg-sky-500/12 px-1.5 py-0.5 font-mono font-semibold text-sky-700 dark:text-sky-300">
                                  <Star className="h-2.5 w-2.5 fill-current" />
                                  {isManga ? item.rating.toFixed(1) : `TMDB ${item.rating.toFixed(1)}`}
                                </span>
                              ) : null}
                              {item.imdbRating ? (
                                <span className="rounded-md bg-amber-500/15 px-1.5 py-0.5 font-mono font-semibold text-amber-800 dark:text-amber-300">
                                  IMDb {item.imdbRating.toFixed(1)}
                                </span>
                              ) : null}
                              {item.rottenTomatoesRating ? (
                                <span className="rounded-md bg-rose-500/12 px-1.5 py-0.5 font-mono font-semibold text-rose-700 dark:text-rose-300">
                                  RT {item.rottenTomatoesRating}%
                                </span>
                              ) : null}
                              {item.metacriticScore ? (
                                <span className="rounded-md bg-lime-500/12 px-1.5 py-0.5 font-mono font-semibold text-lime-700 dark:text-lime-300">
                                  MC {item.metacriticScore}
                                </span>
                              ) : null}
                              {item.bangumiRating ? (
                                <span className="rounded-md bg-pink-500/12 px-1.5 py-0.5 font-mono font-semibold text-pink-700 dark:text-pink-300">
                                  BGM {item.bangumiRating.toFixed(1)}
                                </span>
                              ) : null}
                              {item.anilistRating ? (
                                <span className="rounded-md bg-indigo-500/12 px-1.5 py-0.5 font-mono font-semibold text-indigo-700 dark:text-indigo-300">
                                  AL {item.anilistRating.toFixed(1)}
                                </span>
                              ) : null}
                              {item.tmdbId ? (
                                <span className="font-mono text-slate-400">
                                  TMDB #{item.tmdbId}
                                </span>
                              ) : null}
                              {item.doubanId ? (
                                <span className="font-mono text-slate-400">
                                  豆瓣 #{item.doubanId}
                                </span>
                              ) : null}
                              {item.bangumiId ? (
                                <span className="font-mono text-slate-400">
                                  BGM #{item.bangumiId}
                                </span>
                              ) : null}
                              {item.anilistId ? (
                                <span className="font-mono text-slate-400">
                                  AL #{item.anilistId}
                                </span>
                              ) : null}
                              {item.mangadexId ? (
                                <span className="font-mono text-slate-400">
                                  MD {item.mangadexId.slice(0, 8)}
                                </span>
                              ) : null}
                            </div>
                            {isManga && ((item.authors?.length ?? 0) > 0 || item.volumesCount || item.chaptersCount) && (
                              <p className="mt-1 text-[11px] text-slate-500 truncate">
                                {(item.authors?.length ?? 0) > 0 ? `作者：${item.authors!.slice(0, 3).join(' / ')}` : ''}
                                {item.volumesCount ? ` · ${item.volumesCount} 卷` : ''}
                                {item.chaptersCount ? ` · ${item.chaptersCount} 话` : ''}
                              </p>
                            )}
                          </div>

                          {isSelected && (
                            <Check className="h-4 w-4 text-sky-600 shrink-0 mt-0.5" />
                          )}
                        </div>

                        {item.overview && (
                          <p className="mt-1.5 text-xs text-slate-600 line-clamp-2 leading-relaxed">
                            {item.overview}
                          </p>
                        )}
                      </div>
                    </button>
                  );
                })
              )}
            </div>

            {errorMsg && (
              <p className="rounded-xl border border-red-200 bg-red-50 text-red-700 dark:border-red-500/30 dark:bg-red-500/12 dark:text-red-300 px-3 py-2 text-xs">
                {errorMsg}
              </p>
            )}
          </div>

          <div className="flex items-center justify-between border-t border-slate-900/10 bg-slate-900/[0.02] px-6 py-3.5">
            <span className="text-xs text-slate-500 truncate pr-3">
              {selected
                ? `已选：${selected.title}${selected.tmdbId ? ` · TMDB #${selected.tmdbId}` : ''}${selected.doubanId ? ` · 豆瓣 #${selected.doubanId}` : ''}${selected.bangumiId ? ` · BGM #${selected.bangumiId}` : ''}${selected.anilistId ? ` · AL #${selected.anilistId}` : ''}${selected.mangadexId ? ` · MD ${selected.mangadexId.slice(0, 8)}` : ''}`
                : '请选择匹配条目'}
            </span>
            <div className="flex items-center gap-2.5 shrink-0">
              <button
                type="button"
                onClick={onClose}
                className="glass-control rounded-full px-4 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={!selected || submitting}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-1.5 text-xs font-semibold text-white disabled:opacity-50"
              >
                {submitting ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Link2 className="h-3.5 w-3.5" />
                )}
                {submitting ? '正在同步元数据...' : '绑定并同步'}
              </button>
            </div>
          </div>
        </form>
      </motion.div>
    </motion.div>
  );
}
