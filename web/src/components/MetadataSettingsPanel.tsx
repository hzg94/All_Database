import { useCallback, useEffect, useState } from 'react';
import {
  AlertTriangle,
  BookOpen,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Database,
  Eye,
  EyeOff,
  Film,
  Flame,
  Globe,
  HardDrive,
  Image as ImageIcon,
  KeyRound,
  Loader2,
  Network,
  PlugZap,
  RefreshCw,
  Save,
  Sparkles,
  Trash2,
  Tv,
  Zap,
} from 'lucide-react';
import { api } from '@/api/client';
import { useI18n } from '@/i18n/context';
import type {
  BootstrapPayload,
  MetadataCacheStats,
  MetadataConfig,
  MetadataSource,
} from '@/types';
import { GlassSelect } from './GlassSelect';

type MetadataTestTarget =
  | 'tmdb'
  | 'douban'
  | 'omdb'
  | 'bangumi'
  | 'anilist'
  | 'mangadex'
  | 'all';

interface MetadataTestOutcome {
  ok: boolean;
  latencyMs: number;
  detail: string;
}

interface MetadataSettingsPanelProps {
  metadata?: MetadataConfig;
  initialCacheStats?: MetadataCacheStats;
  isAdmin: boolean;
  canEdit: boolean;
  onSave: (config: MetadataConfig) => Promise<void>;
  onTest: (
    target: MetadataTestTarget,
    config: MetadataConfig
  ) => Promise<MetadataTestOutcome>;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onNotify?: (message: string) => void;
}

const DEFAULT_METADATA_CONFIG: MetadataConfig = {
  tmdbEnabled: true,
  tmdbApiKey: '',
  tmdbBaseUrl: 'https://api.themoviedb.org/3',
  tmdbImageBaseUrl: 'https://image.tmdb.org/t/p',
  tmdbLanguage: 'zh-CN',
  doubanEnabled: true,
  doubanBaseUrl: 'https://movie.douban.com',
  doubanMobileUrl: '',
  doubanCookie: '',
  omdbEnabled: false,
  omdbApiKey: '',
  omdbBaseUrl: 'https://www.omdbapi.com',
  bangumiEnabled: true,
  bangumiAccessToken: '',
  bangumiBaseUrl: 'https://api.bgm.tv',
  anilistEnabled: true,
  anilistBaseUrl: 'https://graphql.anilist.co',
  mangadexEnabled: true,
  mangadexBaseUrl: 'https://api.mangadex.org',
  mangadexCoverBaseUrl: 'https://uploads.mangadex.org',
  preferSource: 'hybrid',
  preferMangaSource: 'hybrid',
  enableImageProxy: true,
  httpProxy: '',
  cacheEnabled: true,
  cacheTtlHours: 24,
  imageCacheTtlDays: 7,
  cacheMaxSizeMb: 512,
};

import { formatBytes as _formatBytes } from '@/lib/format';

function formatBytes(bytes: number | undefined): string {
  return _formatBytes(bytes, { zeroLabel: '0 B', mbDecimals: 2 });
}

export function MetadataSettingsPanel({
  metadata,
  initialCacheStats,
  isAdmin,
  canEdit,
  onSave,
  onTest,
  onBootstrapUpdated,
  onNotify,
}: MetadataSettingsPanelProps) {
  const { tr } = useI18n();
  const [draft, setDraft] = useState<MetadataConfig>(() => ({
    ...DEFAULT_METADATA_CONFIG,
    ...metadata,
    cacheEnabled: metadata?.cacheEnabled ?? true,
    cacheTtlHours: metadata?.cacheTtlHours ?? 24,
    imageCacheTtlDays: metadata?.imageCacheTtlDays ?? 7,
    cacheMaxSizeMb: metadata?.cacheMaxSizeMb ?? 512,
  }));
  const [showTmdbKey, setShowTmdbKey] = useState(false);
  const [showDoubanToken, setShowDoubanToken] = useState(false);
  const [showOmdbKey, setShowOmdbKey] = useState(false);
  const [showBgmToken, setShowBgmToken] = useState(false);
  const [saving, setSaving] = useState(false);
  const [testingTarget, setTestingTarget] = useState<MetadataTestTarget | null>(
    null
  );
  const [testResults, setTestResults] = useState<
    Partial<Record<MetadataTestTarget, MetadataTestOutcome>>
  >({});
  const [cacheStats, setCacheStats] = useState<MetadataCacheStats | undefined>(
    initialCacheStats
  );
  const [cacheBusy, setCacheBusy] = useState<
    'refresh' | 'warm' | 'prune' | 'clear-all' | 'clear-data' | 'clear-images' | null
  >(null);
  const [warmIncludeStills, setWarmIncludeStills] = useState(false);
  const [cacheNotice, setCacheNotice] = useState<{
    ok: boolean;
    message: string;
  } | null>(null);
  const [showRecentEntries, setShowRecentEntries] = useState(false);

  const loadCacheStats = useCallback(async () => {
    try {
      const res = await api.getMetadataCacheStats(true);
      if (res.ok && res.stats) {
        setCacheStats(res.stats);
      }
    } catch {
      // ignore initial telemetry error when offline
    }
  }, []);

  useEffect(() => {
    if (metadata) {
      setDraft({
        ...DEFAULT_METADATA_CONFIG,
        ...metadata,
        cacheEnabled: metadata.cacheEnabled ?? true,
        cacheTtlHours: metadata.cacheTtlHours ?? 24,
        imageCacheTtlDays: metadata.imageCacheTtlDays ?? 7,
        cacheMaxSizeMb: metadata.cacheMaxSizeMb ?? 512,
      });
    }
  }, [metadata]);

  useEffect(() => {
    if (initialCacheStats) {
      setCacheStats((prev) => ({
        ...initialCacheStats,
        recentEntries: prev?.recentEntries ?? initialCacheStats.recentEntries,
      }));
    }
  }, [initialCacheStats]);

  useEffect(() => {
    void loadCacheStats();
  }, [loadCacheStats, metadata]);

  const handleTest = async (target: MetadataTestTarget) => {
    setTestingTarget(target);
    try {
      const res = await onTest(target, draft);
      setTestResults((prev) => ({ ...prev, [target]: res }));
    } catch (err) {
      setTestResults((prev) => ({
        ...prev,
        [target]: {
          ok: false,
          latencyMs: 0,
          detail: err instanceof Error ? err.message : '连通性检测异常',
        },
      }));
    } finally {
      setTestingTarget(null);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!isAdmin) return;
    setSaving(true);
    try {
      await onSave(draft);
      await loadCacheStats();
    } finally {
      setSaving(false);
    }
  };

  const handleRefreshCacheStats = async () => {
    setCacheBusy('refresh');
    try {
      await loadCacheStats();
    } finally {
      setCacheBusy(null);
    }
  };

  const handleClearCache = async (scope: 'all' | 'data' | 'images') => {
    const busyKey =
      scope === 'data'
        ? 'clear-data'
        : scope === 'images'
          ? 'clear-images'
          : 'clear-all';
    setCacheBusy(busyKey);
    try {
      const res = await api.clearMetadataCache(scope);
      setCacheStats(res.result.stats);
      setCacheNotice({ ok: true, message: res.result.message });
      onNotify?.(res.result.message);
      if (res.bootstrap) {
        onBootstrapUpdated?.(res.bootstrap);
      }
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : tr('清理缓存失败', 'Failed to clear cache');
      setCacheNotice({ ok: false, message: msg });
      onNotify?.(msg);
    } finally {
      setCacheBusy(null);
    }
  };

  const handlePruneCache = async () => {
    setCacheBusy('prune');
    try {
      const res = await api.pruneMetadataCache();
      setCacheStats(res.result.stats);
      setCacheNotice({ ok: true, message: res.result.message });
      onNotify?.(res.result.message);
      if (res.bootstrap) {
        onBootstrapUpdated?.(res.bootstrap);
      }
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : tr('清理过期缓存失败', 'Failed to prune expired cache');
      setCacheNotice({ ok: false, message: msg });
      onNotify?.(msg);
    } finally {
      setCacheBusy(null);
    }
  };

  const handleWarmCache = async () => {
    setCacheBusy('warm');
    try {
      const res = await api.warmMetadataCache(warmIncludeStills);
      setCacheStats(res.result.stats);
      setCacheNotice({ ok: true, message: res.result.message });
      onNotify?.(res.result.message);
      if (res.bootstrap) {
        onBootstrapUpdated?.(res.bootstrap);
      }
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : tr('缓存预热失败', 'Cache warm-up failed');
      setCacheNotice({ ok: false, message: msg });
      onNotify?.(msg);
    } finally {
      setCacheBusy(null);
    }
  };

  const renderTestBadge = (target: MetadataTestTarget) => {
    const res = testResults[target];
    if (!res) return null;
    return (
      <div
        className={`mt-3 flex items-start gap-2 rounded-xl border px-3.5 py-2.5 text-xs ${
          res.ok
            ? 'border-emerald-200 bg-emerald-50/80 dark:border-emerald-500/30 dark:bg-emerald-500/12 text-emerald-900 dark:text-emerald-200'
            : 'border-amber-200 bg-amber-50/85 dark:border-amber-500/30 dark:bg-amber-500/12 text-amber-900 dark:text-amber-200'
        }`}
      >
        {res.ok ? (
          <CheckCircle2 className="h-4 w-4 shrink-0 mt-0.5 text-emerald-600" />
        ) : (
          <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5 text-amber-600" />
        )}
        <div className="min-w-0 flex-1">
          <p className="font-medium leading-relaxed break-words">{res.detail}</p>
          {res.latencyMs > 0 && (
            <p className="mt-0.5 font-mono text-[11px] opacity-75">
              响应耗时 {res.latencyMs} ms
            </p>
          )}
        </div>
      </div>
    );
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-6">
      <section className="glass-panel rounded-2xl p-6 space-y-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex items-start gap-3">
            <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-sky-500/12 border border-sky-500/20 text-sky-600">
              <Sparkles className="h-5 w-5" />
            </div>
            <div>
              <h3 className="text-base font-semibold text-slate-900">
                影视 × 漫画多源元数据融合引擎
              </h3>
              <p className="mt-0.5 text-xs text-slate-500 leading-relaxed max-w-3xl">
                剧集/电影支持 TMDB × 豆瓣 × OMDb（IMDb/烂番茄/Metacritic/票房/奖项/分级）三源增强融合；漫画支持 Bangumi × AniList × MangaDex 三源自动聚合与卷话目录。
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2.5">
            {canEdit && (
              <button
                type="button"
                disabled={testingTarget !== null}
                onClick={() => void handleTest('all')}
                className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50 whitespace-nowrap"
              >
                {testingTarget === 'all' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <PlugZap className="h-3.5 w-3.5" />
                )}
                一键检测全部元数据源
              </button>
            )}
            {isAdmin && (
              <button
                type="submit"
                disabled={saving}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white disabled:opacity-50 whitespace-nowrap"
              >
                {saving ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Save className="h-3.5 w-3.5" />
                )}
                {saving ? '保存中...' : '保存元数据配置'}
              </button>
            )}
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-4 pt-2 border-t border-slate-900/10">
          <div className="block text-xs">
            <span className="text-slate-600 font-medium">默认检索与水合策略</span>
            <div className="mt-1.5">
              <GlassSelect
                ariaLabel="默认检索与水合策略"
                value={draft.preferSource}
                onChange={(val) => {
                  if (!isAdmin) return;
                  setDraft({ ...draft, preferSource: val as MetadataSource });
                }}
                className="w-full"
                options={[
                  {
                    value: 'hybrid',
                    label: '双源智能融合（推荐：豆瓣译名评分 + TMDB 分集排期）',
                  },
                  {
                    value: 'douban',
                    label: '豆瓣优先（免密钥直连，侧重华语译名与豆瓣热榜）',
                  },
                  {
                    value: 'tmdb',
                    label: 'TMDB 优先（侧重国际标准分季与分集剧照）',
                  },
                ]}
              />
            </div>
          </div>

          <label className="block text-xs">
            <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
              <Network className="h-3.5 w-3.5 text-slate-400" />
              网络转发网关（可选）
            </span>
            <input
              type="text"
              disabled={!isAdmin}
              value={draft.httpProxy ?? ''}
              onChange={(e) =>
                setDraft({ ...draft, httpProxy: e.target.value })
              }
              placeholder="选填网关地址（也可通过环境变量 JUMAI_METADATA_PROXY 配置）"
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 placeholder:text-slate-400"
            />
          </label>

          <div className="flex items-end pb-1">
            <label className="flex items-start gap-2.5 rounded-xl border border-slate-900/10 bg-white/55 dark:bg-white/[0.03] px-3.5 py-2 text-xs text-slate-700 cursor-pointer w-full">
              <input
                type="checkbox"
                disabled={!isAdmin}
                checked={draft.enableImageProxy}
                onChange={(e) =>
                  setDraft({ ...draft, enableImageProxy: e.target.checked })
                }
                className="mt-0.5 h-4 w-4 rounded border-slate-300 accent-sky-600"
              />
              <span className="min-w-0">
                <span className="inline-flex items-center gap-1 font-semibold text-slate-900">
                  <ImageIcon className="h-3.5 w-3.5 text-sky-600" />
                  启用服务端海报图片缓存转发
                </span>
                <span className="block text-[11px] text-slate-500 mt-0.5">
                  通过服务端统一拉取并走内存 TTL 缓存，保障海报墙高速稳定加载
                </span>
              </span>
            </label>
          </div>
        </div>

        {renderTestBadge('all')}
      </section>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <section className="glass-panel rounded-2xl p-6 flex flex-col justify-between space-y-5">
          <div className="space-y-4">
            <div className="flex items-start justify-between gap-3">
              <div className="flex items-center gap-3">
                <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-sky-500/12 border border-sky-500/20 text-sky-600">
                  <Tv className="h-4 w-4" />
                </div>
                <div>
                  <div className="flex items-center gap-2">
                    <h4 className="text-sm font-semibold text-slate-900">
                      TMDB (The Movie Database)
                    </h4>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-medium border ${
                        draft.tmdbEnabled
                          ? draft.tmdbApiKey.trim()
                            ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                            : 'border-amber-500/25 bg-amber-500/10 text-amber-700'
                          : 'border-slate-900/10 bg-slate-900/[0.04] text-slate-500'
                      }`}
                    >
                      {!draft.tmdbEnabled
                        ? '已停用'
                        : draft.tmdbApiKey.trim()
                          ? '密钥已配置'
                          : '待填 API Key'}
                    </span>
                  </div>
                  <p className="mt-0.5 text-xs text-slate-500">
                    提供精确分季/分集列表、首播日期、IMDb 映射与高清剧照海报
                  </p>
                </div>
              </div>

              <label className="inline-flex items-center gap-2 text-xs font-medium text-slate-700 cursor-pointer shrink-0">
                <input
                  type="checkbox"
                  disabled={!isAdmin}
                  checked={draft.tmdbEnabled}
                  onChange={(e) =>
                    setDraft({ ...draft, tmdbEnabled: e.target.checked })
                  }
                  className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                />
                启用 TMDB
              </label>
            </div>

            <div className="space-y-3.5">
              <label className="block text-xs">
                <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
                  <KeyRound className="h-3.5 w-3.5 text-sky-600" />
                  TMDB v3 API Key 或 v4 Read Access Token
                </span>
                <div className="relative mt-1.5">
                  <input
                    type={showTmdbKey ? 'text' : 'password'}
                    disabled={!isAdmin}
                    value={draft.tmdbApiKey}
                    onChange={(e) =>
                      setDraft({ ...draft, tmdbApiKey: e.target.value })
                    }
                    placeholder="填写 v3 API Key 或 v4 Read Access Token（或环境变量 TMDB_API_KEY）"
                    className="glass-control w-full rounded-xl py-2 pl-3 pr-9 font-mono text-xs text-slate-900 placeholder:text-slate-400"
                  />
                  <button
                    type="button"
                    onClick={() => setShowTmdbKey((v) => !v)}
                    aria-label={showTmdbKey ? '隐藏密钥' : '显示密钥'}
                    className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700"
                  >
                    {showTmdbKey ? (
                      <EyeOff className="h-3.5 w-3.5" />
                    ) : (
                      <Eye className="h-3.5 w-3.5" />
                    )}
                  </button>
                </div>
              </label>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                <div className="block text-xs">
                  <span className="text-slate-600">元数据语言偏好</span>
                  <div className="mt-1.5">
                    <GlassSelect
                      ariaLabel="TMDB 元数据语言"
                      value={draft.tmdbLanguage}
                      onChange={(val) => {
                        if (!isAdmin) return;
                        setDraft({ ...draft, tmdbLanguage: val });
                      }}
                      mono
                      className="w-full"
                      options={[
                        { value: 'zh-CN', label: 'zh-CN (简体中文)' },
                        { value: 'zh-TW', label: 'zh-TW (繁體中文)' },
                        { value: 'en-US', label: 'en-US (English)' },
                        { value: 'ja-JP', label: 'ja-JP (日本語)' },
                      ]}
                    />
                  </div>
                </div>

                <label className="block text-xs">
                  <span className="text-slate-600">API 服务地址</span>
                  <input
                    type="text"
                    disabled={!isAdmin}
                    value={draft.tmdbBaseUrl}
                    onChange={(e) =>
                      setDraft({ ...draft, tmdbBaseUrl: e.target.value })
                    }
                    placeholder="https://api.themoviedb.org/3"
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                  />
                </label>
              </div>

              <label className="block text-xs">
                <span className="text-slate-600">海报与剧照图片服务地址</span>
                <input
                  type="text"
                  disabled={!isAdmin}
                  value={draft.tmdbImageBaseUrl}
                  onChange={(e) =>
                    setDraft({ ...draft, tmdbImageBaseUrl: e.target.value })
                  }
                  placeholder="https://image.tmdb.org/t/p"
                  className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                />
              </label>
            </div>

            {renderTestBadge('tmdb')}
          </div>

          <div className="border-t border-slate-900/10 pt-3.5 flex items-center justify-between gap-3 text-xs">
            <span className="text-slate-500">
              支持 `tmdb:95396` 或 `tt11280740` 快捷检索
            </span>
            {canEdit && (
              <button
                type="button"
                disabled={testingTarget !== null}
                onClick={() => void handleTest('tmdb')}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {testingTarget === 'tmdb' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <PlugZap className="h-3.5 w-3.5" />
                )}
                测试 TMDB 连接
              </button>
            )}
          </div>
        </section>

        <section className="glass-panel rounded-2xl p-6 flex flex-col justify-between space-y-5">
          <div className="space-y-4">
            <div className="flex items-start justify-between gap-3">
              <div className="flex items-center gap-3">
                <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-emerald-500/12 border border-emerald-500/20 text-emerald-600">
                  <Globe className="h-4 w-4" />
                </div>
                <div>
                  <div className="flex items-center gap-2">
                    <h4 className="text-sm font-semibold text-slate-900">
                      豆瓣电影 / 剧集 (Douban)
                    </h4>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-medium border ${
                        draft.doubanEnabled
                          ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                          : 'border-slate-900/10 bg-slate-900/[0.04] text-slate-500'
                      }`}
                    >
                      {draft.doubanEnabled ? '免密钥就绪' : '已停用'}
                    </span>
                  </div>
                  <p className="mt-0.5 text-xs text-slate-500">
                    开箱即用获取华语译名、豆瓣评分、热门剧集/番剧榜单、导演与主演阵容
                  </p>
                </div>
              </div>

              <label className="inline-flex items-center gap-2 text-xs font-medium text-slate-700 cursor-pointer shrink-0">
                <input
                  type="checkbox"
                  disabled={!isAdmin}
                  checked={draft.doubanEnabled}
                  onChange={(e) =>
                    setDraft({ ...draft, doubanEnabled: e.target.checked })
                  }
                  className="h-4 w-4 rounded border-slate-300 accent-emerald-600"
                />
                启用豆瓣
              </label>
            </div>

            <div className="space-y-3.5">
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                <label className="block text-xs">
                  <span className="text-slate-600">豆瓣主站地址</span>
                  <input
                    type="text"
                    disabled={!isAdmin}
                    value={draft.doubanBaseUrl}
                    onChange={(e) =>
                      setDraft({ ...draft, doubanBaseUrl: e.target.value })
                    }
                    placeholder="默认使用官方站点地址"
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                  />
                </label>

                <label className="block text-xs">
                  <span className="text-slate-600">移动端元数据地址</span>
                  <input
                    type="text"
                    disabled={!isAdmin}
                    value={draft.doubanMobileUrl}
                    onChange={(e) =>
                      setDraft({ ...draft, doubanMobileUrl: e.target.value })
                    }
                    placeholder="留空自动使用默认移动端地址"
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                  />
                </label>
              </div>

              <label className="block text-xs">
                <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
                  <Film className="h-3.5 w-3.5 text-emerald-600" />
                  可选会话标识（用于批量同步场景）
                </span>
                <div className="relative mt-1.5">
                  <input
                    type={showDoubanToken ? 'text' : 'password'}
                    disabled={!isAdmin}
                    value={draft.doubanCookie ?? ''}
                    onChange={(e) =>
                      setDraft({ ...draft, doubanCookie: e.target.value })
                    }
                    placeholder="默认留空即可免密钥运行（也可通过环境变量 DOUBAN_COOKIE 配置）"
                    className="glass-control w-full rounded-xl py-2 pl-3 pr-9 font-mono text-xs text-slate-900 placeholder:text-slate-400"
                  />
                  <button
                    type="button"
                    onClick={() => setShowDoubanToken((v) => !v)}
                    aria-label={showDoubanToken ? '隐藏内容' : '显示内容'}
                    className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700"
                  >
                    {showDoubanToken ? (
                      <EyeOff className="h-3.5 w-3.5" />
                    ) : (
                      <Eye className="h-3.5 w-3.5" />
                    )}
                  </button>
                </div>
              </label>

              <div className="rounded-xl border border-slate-900/8 bg-white/50 dark:bg-white/[0.03] px-3.5 py-2.5 text-[11px] text-slate-600 leading-relaxed">
                多通道容灾机制：豆瓣检索与详情支持多端点自动回退与内存结果缓存，无需依赖第三方中转服务即可稳定获取华语影视资料。
              </div>
            </div>

            {renderTestBadge('douban')}
          </div>

          <div className="border-t border-slate-900/10 pt-3.5 flex items-center justify-between gap-3 text-xs">
            <span className="text-slate-500">
              支持 `douban:34894753` 编号快捷定位词条
            </span>
            {canEdit && (
              <button
                type="button"
                disabled={testingTarget !== null}
                onClick={() => void handleTest('douban')}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {testingTarget === 'douban' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <PlugZap className="h-3.5 w-3.5" />
                )}
                测试豆瓣连接
              </button>
            )}
          </div>
        </section>
      </div>

      {/* OMDb Movie Ratings & Details Provider */}
      <section className="glass-panel rounded-2xl p-6 space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex items-center gap-3">
            <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-amber-500/12 border border-amber-500/20 text-amber-600">
              <Film className="h-4 w-4" />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <h4 className="text-sm font-semibold text-slate-900">
                  OMDb 电影增强评分 (IMDb / 烂番茄 / Metacritic)
                </h4>
                <span
                  className={`rounded-full px-2 py-0.5 text-[10px] font-medium border ${
                    draft.omdbEnabled
                      ? (draft.omdbApiKey ?? '').trim()
                        ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                        : 'border-amber-500/25 bg-amber-500/10 text-amber-700'
                      : 'border-slate-900/10 bg-slate-900/[0.04] text-slate-500'
                  }`}
                >
                  {!draft.omdbEnabled
                    ? '已停用'
                    : (draft.omdbApiKey ?? '').trim()
                      ? '密钥已配置'
                      : '待填 API Key'}
                </span>
              </div>
              <p className="mt-0.5 text-xs text-slate-500">
                为电影补充 IMDb、烂番茄、Metacritic 评分、MPAA 分级、北美票房、奖项与编剧信息
              </p>
            </div>
          </div>

          <div className="flex items-center gap-3">
            <label className="inline-flex items-center gap-2 text-xs font-medium text-slate-700 cursor-pointer shrink-0">
              <input
                type="checkbox"
                disabled={!isAdmin}
                checked={Boolean(draft.omdbEnabled)}
                onChange={(e) =>
                  setDraft({ ...draft, omdbEnabled: e.target.checked })
                }
                className="h-4 w-4 rounded border-slate-300 accent-amber-600"
              />
              启用 OMDb
            </label>
            {canEdit && (
              <button
                type="button"
                disabled={testingTarget !== null}
                onClick={() => void handleTest('omdb')}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-amber-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {testingTarget === 'omdb' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <PlugZap className="h-3.5 w-3.5" />
                )}
                测试 OMDb 连接
              </button>
            )}
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-3.5">
          <label className="block text-xs">
            <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
              <KeyRound className="h-3.5 w-3.5 text-amber-600" />
              OMDb API Key
            </span>
            <div className="relative mt-1.5">
              <input
                type={showOmdbKey ? 'text' : 'password'}
                disabled={!isAdmin}
                value={draft.omdbApiKey ?? ''}
                onChange={(e) =>
                  setDraft({ ...draft, omdbApiKey: e.target.value })
                }
                placeholder="选填（或通过环境变量 OMDB_API_KEY 配置）"
                className="glass-control w-full rounded-xl py-2 pl-3 pr-9 font-mono text-xs text-slate-900 placeholder:text-slate-400"
              />
              <button
                type="button"
                onClick={() => setShowOmdbKey((v) => !v)}
                aria-label={showOmdbKey ? '隐藏密钥' : '显示密钥'}
                className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700"
              >
                {showOmdbKey ? (
                  <EyeOff className="h-3.5 w-3.5" />
                ) : (
                  <Eye className="h-3.5 w-3.5" />
                )}
              </button>
            </div>
          </label>

          <label className="block text-xs">
            <span className="text-slate-600 font-medium">OMDb API 服务地址</span>
            <input
              type="text"
              disabled={!isAdmin}
              value={draft.omdbBaseUrl ?? 'https://www.omdbapi.com'}
              onChange={(e) =>
                setDraft({ ...draft, omdbBaseUrl: e.target.value })
              }
              placeholder="https://www.omdbapi.com"
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
            />
          </label>
        </div>

        {renderTestBadge('omdb')}
      </section>

      {/* Manga Metadata Providers Section */}
      <section className="glass-panel rounded-2xl p-6 space-y-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex items-start gap-3">
            <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-orange-500/12 border border-orange-500/20 text-orange-600">
              <BookOpen className="h-5 w-5" />
            </div>
            <div>
              <h3 className="text-base font-semibold text-slate-900">
                漫画元数据源（Bangumi × AniList × MangaDex）
              </h3>
              <p className="mt-0.5 text-xs text-slate-500 leading-relaxed max-w-3xl">
                三源免密钥开箱即用：Bangumi 提供中文标题/简介/评分与出版信息，AniList 补充卷话总数与原名评分，MangaDex 提供 `/aggregate` 精确卷话目录与多语种封面。
              </p>
            </div>
          </div>

          <div className="w-full sm:w-64 text-xs">
            <span className="text-slate-600 font-medium">漫画默认检索策略</span>
            <div className="mt-1">
              <GlassSelect
                ariaLabel="漫画默认检索策略"
                value={draft.preferMangaSource ?? 'hybrid'}
                onChange={(val) => {
                  if (!isAdmin) return;
                  setDraft({ ...draft, preferMangaSource: val as MetadataSource });
                }}
                className="w-full"
                options={[
                  { value: 'hybrid', label: '三源智能融合（推荐）' },
                  { value: 'bangumi', label: 'Bangumi 优先（中文信息）' },
                  { value: 'anilist', label: 'AniList 优先（评分与卷话）' },
                  { value: 'mangadex', label: 'MangaDex 优先（章节目录）' },
                ]}
              />
            </div>
          </div>
        </div>

        <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
          {/* Bangumi Card */}
          <div className="rounded-xl border border-slate-900/10 bg-white/55 dark:bg-white/[0.03] p-4 flex flex-col justify-between space-y-3">
            <div className="space-y-3">
              <div className="flex items-start justify-between gap-2">
                <div>
                  <h4 className="text-sm font-semibold text-slate-900">Bangumi 番组计划</h4>
                  <p className="text-[11px] text-slate-500 mt-0.5">支持 `bgm:123` 快捷检索</p>
                </div>
                <label className="inline-flex items-center gap-1.5 text-xs text-slate-700 cursor-pointer shrink-0">
                  <input
                    type="checkbox"
                    disabled={!isAdmin}
                    checked={draft.bangumiEnabled ?? true}
                    onChange={(e) =>
                      setDraft({ ...draft, bangumiEnabled: e.target.checked })
                    }
                    className="h-3.5 w-3.5 rounded border-slate-300 accent-pink-600"
                  />
                  启用
                </label>
              </div>
              <label className="block text-xs">
                <span className="text-slate-600">API 地址</span>
                <input
                  type="text"
                  disabled={!isAdmin}
                  value={draft.bangumiBaseUrl ?? 'https://api.bgm.tv'}
                  onChange={(e) =>
                    setDraft({ ...draft, bangumiBaseUrl: e.target.value })
                  }
                  className="glass-control mt-1 w-full rounded-xl px-3 py-1.5 font-mono text-[11px] text-slate-900"
                />
              </label>
              <label className="block text-xs">
                <span className="text-slate-600">Access Token（可选）</span>
                <div className="relative mt-1">
                  <input
                    type={showBgmToken ? 'text' : 'password'}
                    disabled={!isAdmin}
                    value={draft.bangumiAccessToken ?? ''}
                    onChange={(e) =>
                      setDraft({ ...draft, bangumiAccessToken: e.target.value })
                    }
                    placeholder="留空免密钥（或 BANGUMI_ACCESS_TOKEN）"
                    className="glass-control w-full rounded-xl py-1.5 pl-3 pr-8 font-mono text-[11px] text-slate-900 placeholder:text-slate-400"
                  />
                  <button
                    type="button"
                    onClick={() => setShowBgmToken((v) => !v)}
                    aria-label={showBgmToken ? '隐藏令牌' : '显示令牌'}
                    className="absolute right-2 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700"
                  >
                    {showBgmToken ? <EyeOff className="h-3 w-3" /> : <Eye className="h-3 w-3" />}
                  </button>
                </div>
              </label>
              {renderTestBadge('bangumi')}
            </div>
            {canEdit && (
              <button
                type="button"
                disabled={testingTarget !== null}
                onClick={() => void handleTest('bangumi')}
                className="glass-control w-full inline-flex items-center justify-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-pink-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {testingTarget === 'bangumi' ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <PlugZap className="h-3.5 w-3.5" />}
                测试 Bangumi 连接
              </button>
            )}
          </div>

          {/* AniList Card */}
          <div className="rounded-xl border border-slate-900/10 bg-white/55 dark:bg-white/[0.03] p-4 flex flex-col justify-between space-y-3">
            <div className="space-y-3">
              <div className="flex items-start justify-between gap-2">
                <div>
                  <h4 className="text-sm font-semibold text-slate-900">AniList GraphQL</h4>
                  <p className="text-[11px] text-slate-500 mt-0.5">免密钥 · 支持 `anilist:123`</p>
                </div>
                <label className="inline-flex items-center gap-1.5 text-xs text-slate-700 cursor-pointer shrink-0">
                  <input
                    type="checkbox"
                    disabled={!isAdmin}
                    checked={draft.anilistEnabled ?? true}
                    onChange={(e) =>
                      setDraft({ ...draft, anilistEnabled: e.target.checked })
                    }
                    className="h-3.5 w-3.5 rounded border-slate-300 accent-indigo-600"
                  />
                  启用
                </label>
              </div>
              <label className="block text-xs">
                <span className="text-slate-600">GraphQL 地址</span>
                <input
                  type="text"
                  disabled={!isAdmin}
                  value={draft.anilistBaseUrl ?? 'https://graphql.anilist.co'}
                  onChange={(e) =>
                    setDraft({ ...draft, anilistBaseUrl: e.target.value })
                  }
                  className="glass-control mt-1 w-full rounded-xl px-3 py-1.5 font-mono text-[11px] text-slate-900"
                />
              </label>
              <div className="rounded-lg border border-slate-900/6 bg-white/40 dark:bg-white/[0.02] px-2.5 py-2 text-[11px] text-slate-500 leading-relaxed">
                提供卷数、话数、高清封面、日文原名与标准化十分制评分。
              </div>
              {renderTestBadge('anilist')}
            </div>
            {canEdit && (
              <button
                type="button"
                disabled={testingTarget !== null}
                onClick={() => void handleTest('anilist')}
                className="glass-control w-full inline-flex items-center justify-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-indigo-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {testingTarget === 'anilist' ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <PlugZap className="h-3.5 w-3.5" />}
                测试 AniList 连接
              </button>
            )}
          </div>

          {/* MangaDex Card */}
          <div className="rounded-xl border border-slate-900/10 bg-white/55 dark:bg-white/[0.03] p-4 flex flex-col justify-between space-y-3">
            <div className="space-y-3">
              <div className="flex items-start justify-between gap-2">
                <div>
                  <h4 className="text-sm font-semibold text-slate-900">MangaDex REST v5</h4>
                  <p className="text-[11px] text-slate-500 mt-0.5">免密钥 · 支持 `mangadex:uuid`</p>
                </div>
                <label className="inline-flex items-center gap-1.5 text-xs text-slate-700 cursor-pointer shrink-0">
                  <input
                    type="checkbox"
                    disabled={!isAdmin}
                    checked={draft.mangadexEnabled ?? true}
                    onChange={(e) =>
                      setDraft({ ...draft, mangadexEnabled: e.target.checked })
                    }
                    className="h-3.5 w-3.5 rounded border-slate-300 accent-orange-600"
                  />
                  启用
                </label>
              </div>
              <label className="block text-xs">
                <span className="text-slate-600">API 服务地址</span>
                <input
                  type="text"
                  disabled={!isAdmin}
                  value={draft.mangadexBaseUrl ?? 'https://api.mangadex.org'}
                  onChange={(e) =>
                    setDraft({ ...draft, mangadexBaseUrl: e.target.value })
                  }
                  className="glass-control mt-1 w-full rounded-xl px-3 py-1.5 font-mono text-[11px] text-slate-900"
                />
              </label>
              <label className="block text-xs">
                <span className="text-slate-600">封面 CDN 地址</span>
                <input
                  type="text"
                  disabled={!isAdmin}
                  value={draft.mangadexCoverBaseUrl ?? 'https://uploads.mangadex.org'}
                  onChange={(e) =>
                    setDraft({ ...draft, mangadexCoverBaseUrl: e.target.value })
                  }
                  className="glass-control mt-1 w-full rounded-xl px-3 py-1.5 font-mono text-[11px] text-slate-900"
                />
              </label>
              {renderTestBadge('mangadex')}
            </div>
            {canEdit && (
              <button
                type="button"
                disabled={testingTarget !== null}
                onClick={() => void handleTest('mangadex')}
                className="glass-control w-full inline-flex items-center justify-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-orange-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {testingTarget === 'mangadex' ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <PlugZap className="h-3.5 w-3.5" />}
                测试 MangaDex 连接
              </button>
            )}
          </div>
        </div>
      </section>

      {/* Persistent Two-Tier Metadata & Poster Cache Section */}
      <section className="glass-panel rounded-2xl p-6 space-y-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex items-start gap-3">
            <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-indigo-500/12 border border-indigo-500/20 text-indigo-600 dark:text-indigo-400">
              <Database className="h-5 w-5" />
            </div>
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="text-base font-semibold text-slate-900">
                  {tr(
                    '双层持久化元数据与海报缓存',
                    'Two-Tier Persistent Metadata & Poster Cache'
                  )}
                </h3>
                <span
                  className={`rounded-full px-2 py-0.5 text-[10px] font-medium border ${
                    (draft.cacheEnabled ?? true)
                      ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                      : 'border-slate-900/10 bg-slate-900/[0.04] text-slate-500'
                  }`}
                >
                  {(draft.cacheEnabled ?? true)
                    ? cacheStats?.persistent
                      ? tr('L1 内存 + L2 磁盘已启用', 'L1 RAM + L2 Disk Active')
                      : tr('L1 内存缓存已启用', 'L1 RAM Cache Active')
                    : tr('缓存已停用', 'Cache Disabled')}
                </span>
              </div>
              <p className="mt-0.5 text-xs text-slate-500 leading-relaxed max-w-3xl">
                {tr(
                  '自动将 TMDB/豆瓣检索结果、分季分集详情与海报/背景图持久化至本地磁盘并配合 LRU 热内存加速；容器或服务重启后依然即时命中，显著降低上游频控风险。',
                  'Persists TMDB/Douban searches, series/episode guides, and posters on disk with an LRU memory tier so restarts remain instant and resilient against upstream rate limits.'
                )}
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={cacheBusy !== null}
              onClick={() => void handleRefreshCacheStats()}
              className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
            >
              <RefreshCw
                className={`h-3.5 w-3.5 ${cacheBusy === 'refresh' ? 'animate-spin' : ''}`}
              />
              {tr('刷新统计', 'Refresh Stats')}
            </button>
            {isAdmin && (
              <button
                type="submit"
                disabled={saving}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-1.5 text-xs font-semibold text-white disabled:opacity-50"
              >
                {saving ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Save className="h-3.5 w-3.5" />
                )}
                {tr('保存缓存策略', 'Save Cache Policy')}
              </button>
            )}
          </div>
        </div>

        {/* Policy Settings Row */}
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3.5 pt-2 border-t border-slate-900/10">
          <div className="flex items-end">
            <label className="flex items-start gap-2.5 rounded-xl border border-slate-900/10 bg-white/55 dark:bg-white/[0.03] px-3.5 py-2.5 text-xs text-slate-700 cursor-pointer w-full">
              <input
                type="checkbox"
                disabled={!isAdmin}
                checked={draft.cacheEnabled ?? true}
                onChange={(e) =>
                  setDraft({ ...draft, cacheEnabled: e.target.checked })
                }
                className="mt-0.5 h-4 w-4 rounded border-slate-300 accent-indigo-600"
              />
              <span className="min-w-0">
                <span className="font-semibold text-slate-900 block">
                  {tr('开启元数据与图片缓存', 'Enable Metadata & Image Cache')}
                </span>
                <span className="block text-[11px] text-slate-500 mt-0.5">
                  {tr(
                    '包含单飞请求去重与跨重启磁盘持久化',
                    'Includes singleflight deduplication & disk persistence'
                  )}
                </span>
              </span>
            </label>
          </div>

          <label className="block text-xs">
            <span className="text-slate-600 font-medium">
              {tr('详情元数据有效期（小时）', 'Detail Metadata TTL (hours)')}
            </span>
            <input
              type="number"
              min={1}
              max={720}
              disabled={!isAdmin}
              value={draft.cacheTtlHours ?? 24}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  cacheTtlHours: Math.max(
                    1,
                    Math.min(720, Number(e.target.value) || 24)
                  ),
                })
              }
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
            />
            <span className="mt-1 block text-[11px] text-slate-400">
              {tr('搜索自动取 ≤1 小时，榜单 ≤2 小时', 'Search capped at 1h, trending at 2h')}
            </span>
          </label>

          <label className="block text-xs">
            <span className="text-slate-600 font-medium">
              {tr('海报与剧照有效期（天）', 'Poster & Still TTL (days)')}
            </span>
            <input
              type="number"
              min={1}
              max={365}
              disabled={!isAdmin}
              value={draft.imageCacheTtlDays ?? 7}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  imageCacheTtlDays: Math.max(
                    1,
                    Math.min(365, Number(e.target.value) || 7)
                  ),
                })
              }
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
            />
            <span className="mt-1 block text-[11px] text-slate-400">
              {tr('同步应用浏览器 ETag 强缓存协商', 'Also sets browser ETag & Cache-Control')}
            </span>
          </label>

          <label className="block text-xs">
            <span className="text-slate-600 font-medium">
              {tr('磁盘缓存配额上限（MB）', 'Disk Quota Limit (MB)')}
            </span>
            <input
              type="number"
              min={32}
              max={10240}
              step={32}
              disabled={!isAdmin}
              value={draft.cacheMaxSizeMb ?? 512}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  cacheMaxSizeMb: Math.max(
                    32,
                    Math.min(10240, Number(e.target.value) || 512)
                  ),
                })
              }
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
            />
            <span className="mt-1 block text-[11px] text-slate-400">
              {tr('超额时自动按 LRU 淘汰最久未访问条目', 'Auto-evicts oldest LRU entries when full')}
            </span>
          </label>
        </div>

        {/* Live Telemetry Cards */}
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3.5">
          <div className="rounded-xl border border-slate-900/8 bg-white/55 dark:bg-white/[0.03] p-3.5 space-y-1.5">
            <div className="flex items-center justify-between text-[11px] text-slate-500">
              <span className="inline-flex items-center gap-1 font-medium">
                <Sparkles className="h-3.5 w-3.5 text-sky-500" />
                {tr('元数据条目', 'Metadata Entries')}
              </span>
              <span className="font-mono text-slate-400">
                {formatBytes(cacheStats?.dataSizeBytes)}
              </span>
            </div>
            <p className="text-xl font-bold font-mono text-slate-900 tabular-nums">
              {cacheStats?.dataEntries ?? 0}
            </p>
            <p className="text-[11px] text-slate-500 truncate">
              TMDB {cacheStats?.tmdbDataEntries ?? 0} ·{' '}
              {tr('豆瓣', 'Douban')} {cacheStats?.doubanDataEntries ?? 0} ·{' '}
              OMDb {cacheStats?.omdbDataEntries ?? 0} ·{' '}
              BGM {cacheStats?.bangumiDataEntries ?? 0} ·{' '}
              AL {cacheStats?.anilistDataEntries ?? 0} ·{' '}
              MD {cacheStats?.mangadexDataEntries ?? 0} ·{' '}
              {tr('融合', 'Hybrid')} {cacheStats?.hybridDataEntries ?? 0}
            </p>
          </div>

          <div className="rounded-xl border border-slate-900/8 bg-white/55 dark:bg-white/[0.03] p-3.5 space-y-1.5">
            <div className="flex items-center justify-between text-[11px] text-slate-500">
              <span className="inline-flex items-center gap-1 font-medium">
                <ImageIcon className="h-3.5 w-3.5 text-emerald-500" />
                {tr('海报与剧照', 'Cached Images')}
              </span>
              <span className="font-mono text-slate-400">
                {formatBytes(cacheStats?.imageSizeBytes)}
              </span>
            </div>
            <p className="text-xl font-bold font-mono text-slate-900 tabular-nums">
              {cacheStats?.imageEntries ?? 0}
            </p>
            <p className="text-[11px] text-slate-500 truncate">
              {tr('L1 热内存', 'L1 RAM')}: {cacheStats?.memoryImageEntries ?? 0}{' '}
              ({formatBytes(cacheStats?.memoryImageBytes)})
            </p>
          </div>

          <div className="rounded-xl border border-slate-900/8 bg-white/55 dark:bg-white/[0.03] p-3.5 space-y-1.5">
            <div className="flex items-center justify-between text-[11px] text-slate-500">
              <span className="inline-flex items-center gap-1 font-medium">
                <Zap className="h-3.5 w-3.5 text-amber-500" />
                {tr('缓存命中率', 'Hit Rate')}
              </span>
              <span className="font-mono text-slate-400">
                {(cacheStats?.hits ?? 0) + (cacheStats?.misses ?? 0)}{' '}
                {tr('次请求', 'req')}
              </span>
            </div>
            <p className="text-xl font-bold font-mono text-slate-900 tabular-nums">
              {(cacheStats?.hitRatePercent ?? 0).toFixed(1)}%
            </p>
            <p className="text-[11px] text-slate-500 truncate">
              {tr('内存', 'RAM')} {cacheStats?.memoryHits ?? 0} ·{' '}
              {tr('磁盘', 'Disk')} {cacheStats?.diskHits ?? 0} ·{' '}
              {tr('回源', 'Miss')} {cacheStats?.misses ?? 0}
            </p>
          </div>

          <div className="rounded-xl border border-slate-900/8 bg-white/55 dark:bg-white/[0.03] p-3.5 space-y-1.5">
            <div className="flex items-center justify-between text-[11px] text-slate-500">
              <span className="inline-flex items-center gap-1 font-medium">
                <HardDrive className="h-3.5 w-3.5 text-indigo-500" />
                {tr('磁盘配额占用', 'Disk Quota Usage')}
              </span>
              <span className="font-mono text-slate-400">
                {cacheStats?.maxSizeMb ?? draft.cacheMaxSizeMb ?? 512} MB
              </span>
            </div>
            <p className="text-xl font-bold font-mono text-slate-900 tabular-nums">
              {formatBytes(cacheStats?.totalSizeBytes)}
            </p>
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-slate-900/10">
              <div
                className="h-full rounded-full bg-gradient-to-r from-sky-500 to-indigo-500 transition-all"
                style={{
                  width: `${Math.min(
                    100,
                    ((cacheStats?.totalSizeBytes ?? 0) /
                      Math.max(
                        1,
                        (cacheStats?.maxSizeMb ?? draft.cacheMaxSizeMb ?? 512) *
                          1024 *
                          1024
                      )) *
                      100
                  ).toFixed(1)}%`,
                }}
              />
            </div>
          </div>
        </div>

        {/* Directory & Timestamp Metadata */}
        <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-slate-500">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 min-w-0">
            {cacheStats?.cacheDir && (
              <span className="font-mono truncate max-w-full" title={cacheStats.cacheDir}>
                {tr('缓存目录', 'Cache Dir')}: {cacheStats.cacheDir}
              </span>
            )}
            {cacheStats?.lastWarmedAt && (
              <span>
                {tr('最近预热', 'Last Warmed')}: {cacheStats.lastWarmedAt}
              </span>
            )}
            {cacheStats?.lastPrunedAt && (
              <span>
                {tr('最近清理', 'Last Pruned')}: {cacheStats.lastPrunedAt}
              </span>
            )}
          </div>

          {(cacheStats?.recentEntries?.length ?? 0) > 0 && (
            <button
              type="button"
              onClick={() => setShowRecentEntries((v) => !v)}
              className="inline-flex items-center gap-1 font-medium text-sky-700 hover:text-sky-800 dark:text-sky-300"
            >
              {showRecentEntries ? (
                <ChevronUp className="h-3.5 w-3.5" />
              ) : (
                <ChevronDown className="h-3.5 w-3.5" />
              )}
              {showRecentEntries
                ? tr('收起最近缓存条目', 'Hide Recent Entries')
                : tr(
                    `查看最近缓存条目 (${cacheStats?.recentEntries?.length ?? 0})`,
                    `Inspect Recent Entries (${cacheStats?.recentEntries?.length ?? 0})`
                  )}
            </button>
          )}
        </div>

        {/* Action Bar */}
        {canEdit && (
          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-900/10 pt-4">
            <div className="flex flex-wrap items-center gap-2.5">
              <button
                type="button"
                disabled={cacheBusy !== null}
                onClick={() => void handleWarmCache()}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {cacheBusy === 'warm' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Flame className="h-3.5 w-3.5 text-amber-500" />
                )}
                {cacheBusy === 'warm'
                  ? tr('正在预热媒体库缓存...', 'Warming library cache...')
                  : tr('预热媒体库海报与元数据', 'Warm Library Cache')}
              </button>

              <label className="inline-flex items-center gap-1.5 text-xs text-slate-600 cursor-pointer">
                <input
                  type="checkbox"
                  checked={warmIncludeStills}
                  onChange={(e) => setWarmIncludeStills(e.target.checked)}
                  className="h-3.5 w-3.5 rounded border-slate-300 accent-sky-600"
                />
                {tr('含分集剧照', 'Include episode stills')}
              </label>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={cacheBusy !== null}
                onClick={() => void handlePruneCache()}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {cacheBusy === 'prune' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <RefreshCw className="h-3.5 w-3.5" />
                )}
                {tr('清理过期条目', 'Prune Expired')}
              </button>

              <button
                type="button"
                disabled={cacheBusy !== null}
                onClick={() => void handleClearCache('data')}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {cacheBusy === 'clear-data' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Trash2 className="h-3.5 w-3.5" />
                )}
                {tr('清空元数据', 'Clear Metadata')}
              </button>

              <button
                type="button"
                disabled={cacheBusy !== null}
                onClick={() => void handleClearCache('images')}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {cacheBusy === 'clear-images' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Trash2 className="h-3.5 w-3.5" />
                )}
                {tr('清空海报缓存', 'Clear Images')}
              </button>

              <button
                type="button"
                disabled={cacheBusy !== null}
                onClick={() => void handleClearCache('all')}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-rose-700 dark:text-rose-300 hover:bg-rose-50 dark:hover:bg-rose-500/15 disabled:opacity-50"
              >
                {cacheBusy === 'clear-all' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Trash2 className="h-3.5 w-3.5" />
                )}
                {tr('全部清空', 'Clear All')}
              </button>
            </div>
          </div>
        )}

        {cacheNotice && (
          <div
            className={`flex items-start gap-2 rounded-xl border px-3.5 py-2.5 text-xs ${
              cacheNotice.ok
                ? 'border-emerald-200 bg-emerald-50/80 dark:border-emerald-500/30 dark:bg-emerald-500/12 text-emerald-900 dark:text-emerald-200'
                : 'border-amber-200 bg-amber-50/85 dark:border-amber-500/30 dark:bg-amber-500/12 text-amber-900 dark:text-amber-200'
            }`}
          >
            {cacheNotice.ok ? (
              <CheckCircle2 className="h-4 w-4 shrink-0 mt-0.5 text-emerald-600" />
            ) : (
              <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5 text-amber-600" />
            )}
            <span className="leading-relaxed">{cacheNotice.message}</span>
          </div>
        )}

        {showRecentEntries && (cacheStats?.recentEntries?.length ?? 0) > 0 && (
          <div className="overflow-x-auto rounded-xl border border-slate-900/10 bg-white/50 dark:bg-white/[0.02]">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-900/10 text-[11px] text-slate-500">
                <tr>
                  <th className="px-3 py-2 font-medium">{tr('类型', 'Type')}</th>
                  <th className="px-3 py-2 font-medium">{tr('词条 / 资源', 'Entry')}</th>
                  <th className="px-3 py-2 font-medium">{tr('大小', 'Size')}</th>
                  <th className="px-3 py-2 font-medium">{tr('层级', 'Tier')}</th>
                  <th className="px-3 py-2 font-medium">{tr('过期时间', 'Expires')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-900/6">
                {cacheStats?.recentEntries?.map((ent) => (
                  <tr key={`${ent.kind}-${ent.key}`} className="hover:bg-slate-900/[0.02]">
                    <td className="px-3 py-2 whitespace-nowrap">
                      <span className="rounded-md bg-slate-900/[0.06] px-1.5 py-0.5 font-mono text-[10px] text-slate-700">
                        {ent.source} · {ent.category}
                      </span>
                    </td>
                    <td className="px-3 py-2 max-w-[280px] truncate text-slate-800" title={ent.label}>
                      {ent.label}
                    </td>
                    <td className="px-3 py-2 whitespace-nowrap font-mono text-slate-500">
                      {ent.sizeBytes > 0 ? formatBytes(ent.sizeBytes) : '—'}
                    </td>
                    <td className="px-3 py-2 whitespace-nowrap">
                      <span
                        className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
                          ent.inMemory
                            ? 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'
                            : 'bg-sky-500/12 text-sky-700 dark:text-sky-300'
                        }`}
                      >
                        {ent.inMemory
                          ? tr('内存 + 磁盘', 'RAM + Disk')
                          : tr('磁盘持久化', 'Disk')}
                      </span>
                    </td>
                    <td className="px-3 py-2 whitespace-nowrap font-mono text-[11px] text-slate-500">
                      {ent.expiresAt}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </form>
  );
}
