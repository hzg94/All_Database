import { useEffect, useMemo, useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Clapperboard,
  Film,
  Globe,
  Layers,
  Loader2,
  Network,
  PlugZap,
  Sparkles,
  Tv,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import type {
  BootstrapPayload,
  Indexer,
  PublicIndexerPreset,
  PublicIndexerProbeOutcome,
  PublicIndexerProxyScope,
} from '@/types';
import { GlassSelect } from './GlassSelect';
import { resolveIndexerDisplayUrl } from './IndexerModal';

interface PublicIndexerPresetsModalProps {
  existingIndexers: Indexer[];
  defaultHttpProxy?: string;
  onClose: () => void;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onNotify: (message: string) => void;
}

type FilterCategory = 'all_tabs' | 'tv' | 'movie' | 'all' | 'anime';

const CATEGORY_TABS: Array<{
  id: FilterCategory;
  label: string;
}> = [
  { id: 'all_tabs', label: '全部公开源' },
  { id: 'tv', label: '真人剧集' },
  { id: 'movie', label: '高清电影' },
  { id: 'all', label: '综合影视' },
  { id: 'anime', label: '动漫番剧' },
];

const CATEGORY_LABELS: Record<string, string> = {
  tv: '真人剧集',
  movie: '高清电影',
  all: '综合影视',
  anime: '动漫番剧',
};

const sampleHttpProxyHint = ['http', '://', '127.0.0.1:7890'].join('');
const sampleSocksProxyHint = ['socks5', '://', '127.0.0.1:7890'].join('');

function normalizeUrlKey(raw?: string): string {
  return (raw || '').trim().replace(/\/+$/, '').toLowerCase();
}

export function PublicIndexerPresetsModal({
  existingIndexers,
  defaultHttpProxy,
  onClose,
  onBootstrapUpdated,
  onNotify,
}: PublicIndexerPresetsModalProps) {
  const [presets, setPresets] = useState<PublicIndexerPreset[]>([]);
  const [loadingList, setLoadingList] = useState(true);
  const [activeCategory, setActiveCategory] =
    useState<FilterCategory>('all_tabs');
  const [selectedIds, setSelectedIds] = useState<string[]>([]);

  const initialProxy = useMemo(() => {
    const fromIndexer = existingIndexers.find(
      (ix) => (ix.httpProxy || '').trim() !== ''
    )?.httpProxy;
    return (fromIndexer || defaultHttpProxy || '').trim();
  }, [existingIndexers, defaultHttpProxy]);

  const [httpProxy, setHttpProxy] = useState(initialProxy);
  const [proxyScope, setProxyScope] =
    useState<PublicIndexerProxyScope>('recommended');

  const [probing, setProbing] = useState(false);
  const [importing, setImporting] = useState(false);
  const [outcomes, setOutcomes] = useState<
    Record<string, PublicIndexerProbeOutcome>
  >({});
  const [summaryBanner, setSummaryBanner] = useState<{
    tone: 'ok' | 'warn' | 'err';
    text: string;
  } | null>(null);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [onClose]);

  const existingMatcher = useMemo(() => {
    const byId = new Map<string, Indexer>();
    const byUrl = new Map<string, Indexer>();
    for (const ix of existingIndexers) {
      byId.set(ix.id, ix);
      const u = normalizeUrlKey(ix.url);
      if (u) byUrl.set(u, ix);
    }
    return (preset: PublicIndexerPreset): Indexer | undefined => {
      return (
        byId.get(preset.id) ||
        byId.get(preset.indexer.id) ||
        byUrl.get(normalizeUrlKey(preset.indexer.url))
      );
    };
  }, [existingIndexers]);

  useEffect(() => {
    let cancelled = false;
    setLoadingList(true);
    api
      .listPublicIndexerPresets()
      .then((res) => {
        if (cancelled) return;
        const list = res.presets || [];
        setPresets(list);
        const unconfiguredRec = list
          .filter((p) => p.recommended && !existingMatcher(p))
          .map((p) => p.id);
        if (unconfiguredRec.length > 0) {
          setSelectedIds(unconfiguredRec);
        } else {
          const unconfiguredAny = list
            .filter((p) => !existingMatcher(p))
            .map((p) => p.id);
          setSelectedIds(
            unconfiguredAny.length > 0
              ? unconfiguredAny
              : list.filter((p) => p.recommended).map((p) => p.id)
          );
        }
      })
      .catch((err) => {
        if (cancelled) return;
        setSummaryBanner({
          tone: 'err',
          text:
            err instanceof Error
              ? err.message
              : '加载内置公开索引源预设列表失败',
        });
      })
      .finally(() => {
        if (!cancelled) setLoadingList(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const categoryCounts = useMemo(() => {
    const counts: Record<FilterCategory, number> = {
      all_tabs: presets.length,
      tv: 0,
      movie: 0,
      all: 0,
      anime: 0,
    };
    for (const p of presets) {
      const cat = p.category as FilterCategory;
      if (cat in counts) {
        counts[cat] += 1;
      }
    }
    return counts;
  }, [presets]);

  const visiblePresets = useMemo(() => {
    if (activeCategory === 'all_tabs') return presets;
    return presets.filter((p) => p.category === activeCategory);
  }, [presets, activeCategory]);

  const togglePreset = (id: string) => {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]
    );
  };

  const selectRecommended = () => {
    setSelectedIds(presets.filter((p) => p.recommended).map((p) => p.id));
  };

  const selectUnconfigured = () => {
    setSelectedIds(
      presets.filter((p) => !existingMatcher(p)).map((p) => p.id)
    );
  };

  const selectDirectCN = () => {
    setSelectedIds(presets.filter((p) => !p.needsProxy).map((p) => p.id));
  };

  const selectVisibleAll = () => {
    const visibleIds = visiblePresets.map((p) => p.id);
    setSelectedIds((prev) => Array.from(new Set([...prev, ...visibleIds])));
  };

  const selectionStats = useMemo(() => {
    let toAdd = 0;
    let toUpdate = 0;
    for (const p of presets) {
      if (!selectedIds.includes(p.id)) continue;
      if (existingMatcher(p)) {
        toUpdate += 1;
      } else {
        toAdd += 1;
      }
    }
    return { total: selectedIds.length, toAdd, toUpdate };
  }, [presets, selectedIds, existingMatcher]);

  const willUseProxy = (preset: PublicIndexerPreset): boolean => {
    if (!httpProxy.trim() || proxyScope === 'none') return false;
    if (proxyScope === 'all') return true;
    return preset.needsProxy;
  };

  const handleProbeSelected = async () => {
    if (selectedIds.length === 0) {
      setSummaryBanner({
        tone: 'warn',
        text: '请至少勾选 1 个公开索引源再执行并发握手测速。',
      });
      return;
    }
    setProbing(true);
    setSummaryBanner(null);
    try {
      const res = await api.probePublicIndexerPresets({
        presetIds: selectedIds,
        httpProxy: httpProxy.trim(),
        proxyScope,
      });
      const nextMap: Record<string, PublicIndexerProbeOutcome> = {
        ...outcomes,
      };
      for (const item of res.outcomes || []) {
        nextMap[item.id] = item;
      }
      setOutcomes(nextMap);
      setSummaryBanner({
        tone: res.onlineCount === res.totalCount ? 'ok' : 'warn',
        text: `并发真实 HTTP 握手完成：${res.onlineCount} / ${res.totalCount} 个所选公开源在线可达（尚未写入数据库，确认无误后点击右下角导入）。`,
      });
    } catch (err) {
      setSummaryBanner({
        tone: 'err',
        text: err instanceof Error ? err.message : '并发测速请求失败',
      });
    } finally {
      setProbing(false);
    }
  };

  const handleImportSelected = async () => {
    if (selectedIds.length === 0) {
      setSummaryBanner({
        tone: 'warn',
        text: '请至少勾选 1 个需要接入或更新的公开索引源。',
      });
      return;
    }
    setImporting(true);
    setSummaryBanner(null);
    try {
      const res = await api.loadPublicIndexerPresets({
        presetIds: selectedIds,
        httpProxy: httpProxy.trim(),
        proxyScope,
        probeLive: true,
      });
      const nextMap: Record<string, PublicIndexerProbeOutcome> = {
        ...outcomes,
      };
      for (const item of res.outcomes || []) {
        nextMap[item.id] = item;
      }
      setOutcomes(nextMap);
      onBootstrapUpdated?.(res.bootstrap);
      const msg = `公开源导入完成：新增 ${res.addedCount} 个、更新 ${res.updatedCount} 个，真实握手在线 ${res.onlineCount}/${res.totalCount} 个`;
      setSummaryBanner({
        tone: res.onlineCount > 0 ? 'ok' : 'warn',
        text: msg,
      });
      onNotify(msg);
    } catch (err) {
      setSummaryBanner({
        tone: 'err',
        text: err instanceof Error ? err.message : '导入公开索引源失败',
      });
    } finally {
      setImporting(false);
    }
  };

  const renderCategoryIcon = (cat: string) => {
    switch (cat) {
      case 'tv':
        return <Tv className="h-3.5 w-3.5 text-sky-600" />;
      case 'movie':
        return <Film className="h-3.5 w-3.5 text-indigo-600" />;
      case 'all':
        return <Layers className="h-3.5 w-3.5 text-emerald-600" />;
      default:
        return <Clapperboard className="h-3.5 w-3.5 text-violet-600" />;
    }
  };

  return (
    <motion.div
      className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-5"
      role="dialog"
      aria-modal="true"
      aria-labelledby="public-presets-modal-title"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.2 }}
    >
      <motion.button
        type="button"
        aria-label="关闭公开源导入弹窗"
        onClick={onClose}
        className="glass-backdrop fixed inset-0"
      />

      <motion.div
        initial={{ opacity: 0, y: 26, scale: 0.96 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 16, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 390, damping: 32, mass: 0.85 }}
        className="glass-modal relative z-10 flex max-h-[90vh] w-full max-w-5xl flex-col overflow-hidden rounded-2xl"
      >
        {/* Header */}
        <div className="flex items-start justify-between gap-4 border-b border-slate-900/10 px-6 py-4">
          <div>
            <div className="flex flex-wrap items-center gap-2.5">
              <h2
                id="public-presets-modal-title"
                className="text-lg font-semibold text-slate-900"
              >
                真实公开索引源勾选导入与并发测活
              </h2>
              <span className="rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2.5 py-0.5 font-mono text-[11px] font-semibold text-emerald-700">
                真人剧集 · 高清电影 · 动漫番剧 · 零假状态
              </span>
            </div>
            <p className="mt-0.5 text-xs text-slate-500">
              按需勾选公开 BT / Torznab / JSON API / RSS 索引源，导入时并发发起真实 HTTP 握手探测并持久化真实在线状态与延迟；已接入源再次勾选可批量同步代理配置并重测连通性
            </p>
          </div>

          <button
            type="button"
            onClick={onClose}
            aria-label="关闭窗口"
            className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto px-6 py-5 space-y-4">
          {/* Proxy Configuration Bar */}
          <section className="glass-panel rounded-2xl p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2 text-xs font-semibold text-slate-800">
                <Network className="h-4 w-4 text-sky-600" />
                <h3>HTTP / SOCKS5 代理加速（可选 · 解决海外公开源直连超时）</h3>
              </div>
              <span className="text-[11px] text-slate-500">
                支持 {sampleHttpProxyHint} 或 {sampleSocksProxyHint}（亦支持环境变量 JUMAI_INDEXER_PROXY）
              </span>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-12 gap-3 items-end">
              <label className="sm:col-span-7 block text-xs">
                <span className="text-slate-600 font-medium">
                  代理服务器地址 (HTTP / HTTPS / SOCKS5)
                </span>
                <input
                  type="text"
                  value={httpProxy}
                  onChange={(e) => setHttpProxy(e.target.value)}
                  placeholder={`留空直连，或填写如 ${sampleHttpProxyHint} / 127.0.0.1:7890`}
                  className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                />
              </label>

              <div className="sm:col-span-5 block text-xs">
                <span className="text-slate-600 font-medium">代理应用范围</span>
                <div className="mt-1.5">
                  <GlassSelect
                    value={proxyScope}
                    onChange={(val) =>
                      setProxyScope(val as PublicIndexerProxyScope)
                    }
                    className="w-full"
                    options={[
                      {
                        value: 'recommended',
                        label: '智能分流（仅对海外建议代理源启用，国内源直连）',
                      },
                      {
                        value: 'all',
                        label: '全局代理（对当前勾选的全部源启用代理）',
                      },
                      {
                        value: 'none',
                        label: '不使用代理（清空所选源代理并全部直连）',
                      },
                    ]}
                  />
                </div>
              </div>
            </div>
          </section>

          {/* Category Filter & Quick Select Toolbar */}
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="glass-control inline-flex flex-wrap items-center gap-1 rounded-xl p-1">
              {CATEGORY_TABS.map((t) => {
                const active = activeCategory === t.id;
                return (
                  <button
                    key={t.id}
                    type="button"
                    onClick={() => setActiveCategory(t.id)}
                    className={`rounded-lg px-3 py-1.5 text-xs font-medium transition-colors whitespace-nowrap ${
                      active
                        ? 'glass-nav-active text-slate-900 font-semibold'
                        : 'text-slate-600 hover:text-slate-900'
                    }`}
                  >
                    {t.label}
                    <span className="ml-1 font-mono text-[10px] opacity-75">
                      ({categoryCounts[t.id]})
                    </span>
                  </button>
                );
              })}
            </div>

            <div className="flex flex-wrap items-center gap-1.5 text-xs">
              <button
                type="button"
                onClick={selectRecommended}
                className="glass-control rounded-lg px-2.5 py-1.5 text-[11px] font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
              >
                勾选推荐组合
              </button>
              <button
                type="button"
                onClick={selectUnconfigured}
                className="glass-control rounded-lg px-2.5 py-1.5 text-[11px] font-medium text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08]"
              >
                仅选未接入
              </button>
              <button
                type="button"
                onClick={selectDirectCN}
                className="glass-control rounded-lg px-2.5 py-1.5 text-[11px] font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
              >
                国内直连源
              </button>
              <button
                type="button"
                onClick={selectVisibleAll}
                className="glass-control rounded-lg px-2.5 py-1.5 text-[11px] font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
              >
                全选当前页
              </button>
              <button
                type="button"
                onClick={() => setSelectedIds([])}
                className="glass-control rounded-lg px-2.5 py-1.5 text-[11px] text-slate-500 hover:text-slate-800"
              >
                清空
              </button>
            </div>
          </div>

          {/* Feedback Banner */}
          {summaryBanner && (
            <div
              role="status"
              className={`flex items-start gap-2.5 rounded-xl border px-4 py-3 text-xs ${
                summaryBanner.tone === 'ok'
                  ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-800'
                  : summaryBanner.tone === 'warn'
                    ? 'border-amber-500/35 bg-amber-500/10 text-amber-800'
                    : 'border-rose-500/30 bg-rose-500/10 text-rose-700'
              }`}
            >
              {summaryBanner.tone === 'ok' ? (
                <CheckCircle2 className="h-4 w-4 text-emerald-600 shrink-0 mt-0.5" />
              ) : (
                <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5" />
              )}
              <span>{summaryBanner.text}</span>
            </div>
          )}

          {/* Presets Grid */}
          {loadingList ? (
            <div className="glass-panel flex items-center justify-center gap-2.5 rounded-2xl py-16 text-xs text-slate-500">
              <Loader2 className="h-4 w-4 animate-spin text-sky-600" />
              <span>正在加载内置真实公开源矩阵...</span>
            </div>
          ) : (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
              {visiblePresets.map((preset) => {
                const checked = selectedIds.includes(preset.id);
                const existing = existingMatcher(preset);
                const outcome = outcomes[preset.id];
                const proxyActive = willUseProxy(preset);
                const displayUrl = resolveIndexerDisplayUrl(
                  preset.indexer.url,
                  preset.indexer.apiPath,
                  preset.indexer.implementation
                );

                return (
                  <motion.div
                    key={preset.id}
                    layout
                    whileHover={{ y: -1.5 }}
                    onClick={() => togglePreset(preset.id)}
                    className={`cursor-pointer rounded-2xl border p-4 transition-all space-y-2.5 ${
                      checked
                        ? 'border-sky-500/40 bg-sky-500/[0.055] shadow-sm'
                        : 'border-slate-900/10 bg-white/55 dark:bg-white/[0.025] hover:border-sky-500/25'
                    }`}
                  >
                    <div className="flex items-start justify-between gap-2.5">
                      <div className="flex items-start gap-2.5 min-w-0">
                        <span
                          className={`mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded border transition-colors ${
                            checked
                              ? 'border-sky-600 bg-sky-600 text-white'
                              : 'border-slate-300 bg-white/80 dark:border-slate-600 dark:bg-white/5'
                          }`}
                        >
                          {checked && <Check className="h-3 w-3 stroke-[2.6]" />}
                        </span>
                        <div className="min-w-0">
                          <div className="flex flex-wrap items-center gap-1.5">
                            {renderCategoryIcon(preset.category)}
                            <span className="text-sm font-semibold text-slate-900 truncate">
                              {preset.indexer.name}
                            </span>
                            <span className="rounded-md border border-slate-900/10 bg-slate-900/[0.04] px-1.5 py-0.5 font-mono text-[10px] font-medium text-slate-700">
                              {preset.indexer.implementation}
                            </span>
                            {preset.recommended && (
                              <span className="rounded-md border border-sky-500/25 bg-sky-500/10 px-1.5 py-0.5 text-[10px] font-medium text-sky-700">
                                推荐
                              </span>
                            )}
                          </div>
                          <p className="mt-1 text-xs text-slate-500 leading-snug">
                            {preset.subtitle}
                          </p>
                        </div>
                      </div>

                      <div className="flex flex-col items-end gap-1 shrink-0">
                        <span className="rounded-full border border-slate-900/10 bg-slate-900/[0.03] px-2 py-0.5 text-[10px] font-medium text-slate-600">
                          {CATEGORY_LABELS[preset.category] || preset.category}
                        </span>
                        {existing ? (
                          <span
                            className={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${
                              existing.status === 'online'
                                ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                                : existing.status === 'offline'
                                  ? 'border-rose-500/25 bg-rose-500/10 text-rose-700'
                                  : 'border-amber-500/25 bg-amber-500/10 text-amber-700'
                            }`}
                          >
                            {existing.status === 'online'
                              ? `已接入 · 在线${existing.latencyMs ? ` ${existing.latencyMs}ms` : ''}`
                              : existing.status === 'offline'
                                ? '已接入 · 离线'
                                : '已接入 · 待验证'}
                          </span>
                        ) : (
                          <span className="rounded-full border border-slate-900/10 px-2 py-0.5 text-[10px] text-slate-400">
                            未接入
                          </span>
                        )}
                      </div>
                    </div>

                    <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5 text-[11px]">
                      <span
                        title={displayUrl}
                        className="inline-flex items-center gap-1 font-mono text-[11px] text-slate-600 truncate max-w-[65%]"
                      >
                        <Globe className="h-3 w-3 text-slate-400 shrink-0" />
                        <span className="truncate">{displayUrl}</span>
                      </span>

                      <div className="flex items-center gap-1.5 shrink-0">
                        {preset.needsProxy ? (
                          <span
                            className={`rounded-md border px-1.5 py-0.5 text-[10px] font-medium ${
                              proxyActive
                                ? 'border-sky-500/30 bg-sky-500/10 text-sky-700'
                                : 'border-amber-500/30 bg-amber-500/10 text-amber-700'
                            }`}
                          >
                            {proxyActive ? '经代理探测' : '海外源 · 建议代理'}
                          </span>
                        ) : (
                          <span className="rounded-md border border-emerald-500/25 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700">
                            {proxyActive ? '全局代理' : '可直连'}
                          </span>
                        )}
                      </div>
                    </div>

                    {/* Live Handshake Result Row */}
                    {outcome && (
                      <div
                        className={`flex items-start justify-between gap-2 rounded-xl border px-3 py-2 text-[11px] ${
                          outcome.ok
                            ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-800'
                            : 'border-rose-500/25 bg-rose-500/10 text-rose-700'
                        }`}
                      >
                        <div className="flex items-start gap-1.5 min-w-0">
                          {outcome.ok ? (
                            <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 shrink-0 mt-0.5" />
                          ) : (
                            <AlertTriangle className="h-3.5 w-3.5 text-rose-600 shrink-0 mt-0.5" />
                          )}
                          <span className="line-clamp-2 leading-snug">
                            {outcome.detail}
                          </span>
                        </div>
                        {outcome.latencyMs > 0 && (
                          <span className="font-mono text-[10px] shrink-0">
                            {outcome.latencyMs}ms
                          </span>
                        )}
                      </div>
                    )}
                  </motion.div>
                );
              })}
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-900/10 bg-slate-900/[0.02] px-6 py-4">
          <div className="text-xs text-slate-600">
            已勾选{' '}
            <span className="font-mono font-semibold text-slate-900">
              {selectionStats.total}
            </span>{' '}
            / {presets.length} 个公开源
            {selectionStats.total > 0 && (
              <span className="text-slate-500">
                （新增 {selectionStats.toAdd} 个
                {selectionStats.toUpdate > 0
                  ? ` · 更新并重测 ${selectionStats.toUpdate} 个`
                  : ''}
                ）
              </span>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            <button
              type="button"
              onClick={onClose}
              className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 transition-colors whitespace-nowrap"
            >
              关闭
            </button>

            <button
              type="button"
              disabled={
                probing || importing || loadingList || selectedIds.length === 0
              }
              onClick={handleProbeSelected}
              className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-sky-700 transition-colors whitespace-nowrap disabled:opacity-50"
            >
              {probing ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin text-sky-600" />
              ) : (
                <PlugZap className="h-3.5 w-3.5 text-sky-600" />
              )}
              {probing ? '并发握手中...' : '先测速所选源'}
            </button>

            <button
              type="button"
              disabled={
                importing || probing || loadingList || selectedIds.length === 0
              }
              onClick={handleImportSelected}
              className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white transition-all whitespace-nowrap disabled:opacity-50"
            >
              {importing ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Sparkles className="h-3.5 w-3.5" />
              )}
              {importing
                ? '正在导入并真实握手...'
                : `导入所选 (${selectionStats.total}) 并真实测活`}
            </button>
          </div>
        </div>
      </motion.div>
    </motion.div>
  );
}
