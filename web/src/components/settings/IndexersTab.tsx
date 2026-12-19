import { useState } from 'react';
import {
  Eye,
  Lock,
  Network,
  PlugZap,
  Plus,
  Radio,
  RefreshCw,
  Settings2,
  Sparkles,
  Trash2,
} from 'lucide-react';
import { api } from '@/api/client';
import type { BootstrapPayload, DownloadClient, Indexer } from '@/types';
import { useI18n } from '@/i18n/context';
import { resolveIndexerDisplayUrl } from '../IndexerModal';

interface IndexersTabProps {
  indexers: Indexer[];
  downloadClients: DownloadClient[];
  isAdmin: boolean;
  canEdit: boolean;
  onOpenCreate: () => void;
  onOpenEdit: (indexer: Indexer) => void;
  onOpenPublicPresets: () => void;
  onPreview: (indexer: Indexer) => void;
  onSaveIndexer: (indexer: Partial<Indexer> & { name: string; url: string }) => Promise<void>;
  onDeleteIndexer: (id: string) => Promise<void>;
  onTestIndexer: (id: string, name: string) => Promise<void>;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onNotify: (message: string) => void;
}

export function IndexersTab({
  indexers,
  downloadClients,
  isAdmin,
  canEdit,
  onOpenCreate: openCreateIndexerModal,
  onOpenEdit: openEditIndexerModal,
  onOpenPublicPresets,
  onPreview,
  onSaveIndexer,
  onDeleteIndexer,
  onTestIndexer,
  onBootstrapUpdated,
  onNotify,
}: IndexersTabProps) {
  const { tr } = useI18n();
  const [probingAll, setProbingAll] = useState(false);
  const setPublicPresetsModalOpen = (open: boolean) => { if (open) onOpenPublicPresets(); };
  const setPreviewingIndexer = (idx: Indexer | null) => { if (idx) onPreview(idx); };

  return (
            <div className="space-y-5">
              <div className="glass-panel flex flex-wrap items-center justify-between gap-4 rounded-2xl px-5 py-4">
                <div className="flex items-center gap-3">
                  <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-sky-500/10 border border-sky-500/20 text-sky-700">
                    <Radio className="h-4 w-4" />
                  </div>
                  <div>
                    <h3 className="text-sm font-semibold text-slate-900">
                      真实在线索引源矩阵 (Torznab / EZTV / YTS / Apibay / ShowRSS / Mikan / Nyaa / Prowlarr)
                    </h3>
                    <p className="mt-0.5 text-xs text-slate-500">
                      已启用 RSS 同步{' '}
                      <span className="font-mono font-semibold text-slate-800">
                        {indexers.filter((i) => i.enableRss).length}
                      </span>{' '}
                      / {indexers.length} 个索引源 · 所有连通性探测与种子搜索均执行真实 HTTP 请求（无模拟握手与假在线状态）
                    </p>
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  {isAdmin && (
                    <button
                      type="button"
                      onClick={() => setPublicPresetsModalOpen(true)}
                      className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
                    >
                      <Sparkles className="h-3.5 w-3.5 text-emerald-600" />
                      一键载入真实公开源
                    </button>
                  )}

                  {canEdit && indexers.length > 0 && (
                    <button
                      type="button"
                      disabled={probingAll}
                      onClick={async () => {
                        setProbingAll(true);
                        try {
                          const res = await api.testAllIndexers();
                          onBootstrapUpdated?.(res.bootstrap);
                          onNotify(
                            `真实 HTTP 批量探测完成：${res.onlineCount} / ${res.totalCount} 个索引源在线`
                          );
                        } catch (err) {
                          onNotify(
                            err instanceof Error ? err.message : '批量探测失败'
                          );
                        } finally {
                          setProbingAll(false);
                        }
                      }}
                      className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap disabled:opacity-50"
                    >
                      <RefreshCw
                        className={`h-3.5 w-3.5 ${
                          probingAll ? 'animate-spin' : ''
                        }`}
                      />
                      {probingAll ? '正在真实探测...' : '批量探测全部'}
                    </button>
                  )}

                  {isAdmin && (
                    <button
                      type="button"
                      onClick={openCreateIndexerModal}
                      className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white whitespace-nowrap"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      新增索引器
                    </button>
                  )}
                </div>
              </div>

              {indexers.length === 0 ? (
                <div className="glass-panel rounded-2xl p-10 text-center space-y-3">
                  <p className="text-sm font-medium text-slate-700">
                    当前尚未配置索引器
                  </p>
                  <p className="text-xs text-slate-500 max-w-2xl mx-auto">
                    支持按分类勾选导入 EZTV、ShowRSS、YTS 4K、Apibay、Nyaa 真人区、蜜柑计划 Mikan、萌番组 Bangumi.moe、AnimeTosho 等 13 个真实公开源并并发执行 HTTP 握手测活，或手动接入本地 Prowlarr / PT 私站。
                  </p>
                  {isAdmin && (
                    <div className="flex flex-wrap items-center justify-center gap-2.5 pt-1">
                      <button
                        type="button"
                        onClick={() => setPublicPresetsModalOpen(true)}
                        className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08]"
                      >
                        <Sparkles className="h-3.5 w-3.5 text-emerald-600" />
                        一键载入真实公开源
                      </button>
                      <button
                        type="button"
                        onClick={openCreateIndexerModal}
                        className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white"
                      >
                        <Plus className="h-3.5 w-3.5" />
                        手动新增索引器
                      </button>
                    </div>
                  )}
                </div>
              ) : (
                <div className="glass-panel overflow-x-auto rounded-2xl">
                  <table className="w-full text-left text-sm">
                    <thead>
                      <tr className="border-b border-slate-900/10 bg-slate-900/[0.02] text-xs text-slate-500">
                        <th className="py-3.5 pl-5 pr-3 font-medium whitespace-nowrap">
                          索引器与真实状态
                        </th>
                        <th className="px-3 py-3.5 font-medium whitespace-nowrap">
                          接口端点与分类映射
                        </th>
                        <th className="px-3 py-3.5 font-medium whitespace-nowrap">
                          RSS 同步
                        </th>
                        <th className="px-3 py-3.5 font-medium whitespace-nowrap">
                          自动检索
                        </th>
                        <th className="px-3 py-3.5 font-medium whitespace-nowrap">
                          交互检索
                        </th>
                        <th className="px-3 py-3.5 font-medium text-right whitespace-nowrap">
                          调度与保种 / 限流
                        </th>
                        <th className="py-3.5 pl-3 pr-5 font-medium text-right whitespace-nowrap">
                          操作
                        </th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-900/[0.07]">
                      {indexers.map((idx) => {
                        const impl =
                          idx.implementation ||
                          (idx.protocol === 'Usenet' ? 'Newznab' : 'Torznab');
                        const displayUrl = resolveIndexerDisplayUrl(
                          idx.url,
                          idx.apiPath,
                          impl
                        );
                        const tvCats = idx.categories ?? [];
                        const animeCats = idx.animeCategories ?? [];
                        const boundClient = idx.downloadClientId
                          ? downloadClients.find(
                              (c) => c.id === idx.downloadClientId
                            )
                          : undefined;
                        const seedHours =
                          idx.seedTimeMinutes && idx.seedTimeMinutes > 0
                            ? Math.round((idx.seedTimeMinutes / 60) * 10) / 10
                            : 0;

                        return (
                          <tr
                            key={idx.id}
                            className="hover:bg-slate-900/[0.03] transition-colors"
                          >
                            <td className="py-3.5 pl-5 pr-3 align-top max-w-xs">
                              <div className="flex flex-wrap items-center gap-1.5">
                                <span className="font-semibold text-slate-900">
                                  {idx.name}
                                </span>
                                <span
                                  className={`rounded-md border px-1.5 py-0.5 font-mono text-[10px] font-medium ${
                                    impl === 'Prowlarr'
                                      ? 'border-sky-500/25 bg-sky-500/10 text-sky-700'
                                      : impl === 'Newznab'
                                        ? 'border-indigo-500/25 bg-indigo-500/10 text-indigo-700'
                                        : 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                                  }`}
                                >
                                  {impl}
                                </span>
                                {idx.freeleechOnly && (
                                  <span className="rounded-md border border-amber-500/30 bg-amber-500/12 px-1.5 py-0.5 font-mono text-[10px] font-medium text-amber-700">
                                    Freeleech
                                  </span>
                                )}
                              </div>

                              <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-slate-500">
                                {idx.status === 'online' ? (
                                  <span className="text-emerald-600 font-medium">
                                    在线
                                    {idx.latencyMs ? ` (${idx.latencyMs}ms)` : ''}
                                  </span>
                                ) : idx.status === 'offline' ? (
                                  <span className="text-rose-600 font-medium">
                                    连接失败
                                  </span>
                                ) : (
                                  <span className="text-amber-600 font-medium">
                                    待验证
                                  </span>
                                )}
                                {idx.httpProxy && (
                                  <span
                                    title={`代理: ${idx.httpProxy}`}
                                    className="inline-flex items-center gap-0.5 rounded border border-sky-500/20 bg-sky-500/10 px-1.5 py-0.5 text-[10px] font-medium text-sky-700"
                                  >
                                    <Network className="h-2.5 w-2.5" />
                                    代理已配
                                  </span>
                                )}
                                {idx.apiKey && (
                                  <span className="inline-flex items-center gap-0.5 text-[11px] text-slate-400">
                                    <Lock className="h-2.5 w-2.5" />
                                    密钥已配
                                  </span>
                                )}
                              </div>

                              {idx.lastMessage && (
                                <p
                                  title={idx.lastMessage}
                                  className={`mt-1 text-[11px] truncate ${
                                    idx.status === 'offline'
                                      ? 'text-rose-600'
                                      : 'text-slate-500'
                                  }`}
                                >
                                  {idx.lastMessage}
                                </p>
                              )}

                              {idx.tags && idx.tags.length > 0 && (
                                <div className="mt-1.5 flex flex-wrap gap-1">
                                  {idx.tags.map((tag) => (
                                    <span
                                      key={tag}
                                      className="rounded-md bg-slate-900/[0.04] px-1.5 py-0.5 text-[10px] text-slate-600"
                                    >
                                      #{tag}
                                    </span>
                                  ))}
                                </div>
                              )}
                            </td>

                            <td className="px-3 py-3.5 align-top">
                              <p
                                title={displayUrl}
                                className="font-mono text-xs text-slate-700 truncate max-w-xs"
                              >
                                {displayUrl}
                              </p>
                              <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[11px]">
                                {tvCats.length > 0 && (
                                  <span className="rounded-md border border-slate-900/10 bg-slate-900/[0.025] px-1.5 py-0.5 font-mono text-[10px] text-slate-600">
                                    TV: {tvCats.slice(0, 4).join(', ')}
                                    {tvCats.length > 4
                                      ? ` +${tvCats.length - 4}`
                                      : ''}
                                  </span>
                                )}
                                {animeCats.length > 0 && (
                                  <span className="rounded-md border border-indigo-500/20 bg-indigo-500/10 px-1.5 py-0.5 font-mono text-[10px] text-indigo-700">
                                    番剧: {animeCats.join(', ')}
                                    {idx.animeStandardFormatSearch
                                      ? ' (含SxxExx)'
                                      : ''}
                                  </span>
                                )}
                                {boundClient && (
                                  <span className="rounded-md border border-sky-500/20 bg-sky-500/10 px-1.5 py-0.5 text-[10px] text-sky-700">
                                    定向 → {boundClient.name}
                                  </span>
                                )}
                              </div>
                            </td>

                            <td className="px-3 py-3.5 align-middle">
                              <button
                                type="button"
                                disabled={!isAdmin}
                                onClick={() => {
                                  onSaveIndexer({
                                    ...idx,
                                    enableRss: !idx.enableRss,
                                  }).catch(() => {});
                                }}
                                className={`text-xs font-medium px-2.5 py-1 rounded-lg border transition-colors whitespace-nowrap ${
                                  idx.enableRss
                                    ? 'border-emerald-600/25 bg-emerald-500/10 text-emerald-700'
                                    : 'border-slate-900/10 bg-slate-900/[0.03] text-slate-500'
                                }`}
                              >
                                {idx.enableRss ? '已启用' : '已关闭'}
                              </button>
                            </td>

                            <td className="px-3 py-3.5 align-middle">
                              <button
                                type="button"
                                disabled={!isAdmin}
                                onClick={() => {
                                  onSaveIndexer({
                                    ...idx,
                                    enableAutomaticSearch:
                                      !idx.enableAutomaticSearch,
                                  }).catch(() => {});
                                }}
                                className={`text-xs font-medium px-2.5 py-1 rounded-lg border transition-colors whitespace-nowrap ${
                                  idx.enableAutomaticSearch
                                    ? 'border-sky-600/25 bg-sky-500/10 text-sky-700'
                                    : 'border-slate-900/10 bg-slate-900/[0.03] text-slate-500'
                                }`}
                              >
                                {idx.enableAutomaticSearch ? '已启用' : '已关闭'}
                              </button>
                            </td>

                            <td className="px-3 py-3.5 align-middle">
                              <button
                                type="button"
                                disabled={!isAdmin}
                                onClick={() => {
                                  onSaveIndexer({
                                    ...idx,
                                    enableInteractiveSearch:
                                      !idx.enableInteractiveSearch,
                                  }).catch(() => {});
                                }}
                                className={`text-xs font-medium px-2.5 py-1 rounded-lg border transition-colors whitespace-nowrap ${
                                  idx.enableInteractiveSearch
                                    ? 'border-indigo-600/25 bg-indigo-500/10 text-indigo-700'
                                    : 'border-slate-900/10 bg-slate-900/[0.03] text-slate-500'
                                }`}
                              >
                                {idx.enableInteractiveSearch ? '已启用' : '已关闭'}
                              </button>
                            </td>

                            <td className="px-3 py-3.5 text-right font-mono text-xs tabular-nums text-slate-700 whitespace-nowrap align-middle">
                              {idx.protocol === 'Torrent' ? (
                                <div>
                                  <p className="font-semibold text-slate-800">
                                    P{idx.priority} ·{' '}
                                    {idx.seedRatio > 0
                                      ? `${idx.seedRatio.toFixed(1)}x`
                                      : '默认率'}
                                  </p>
                                  <p className="mt-0.5 text-[11px] text-slate-500">
                                    ≥{idx.minimumSeeders ?? 1}种
                                    {seedHours > 0 ? ` · ${seedHours}h保种` : ''}
                                  </p>
                                </div>
                              ) : (
                                <div>
                                  <p className="font-semibold text-slate-800">
                                    P{idx.priority} · Usenet
                                  </p>
                                  <p className="mt-0.5 text-[11px] text-slate-500">
                                    {idx.usenetDelayMinutes
                                      ? `延迟${idx.usenetDelayMinutes}m`
                                      : '即时'}
                                    {idx.queryLimit
                                      ? ` · 日限${idx.queryLimit}次`
                                      : ''}
                                  </p>
                                </div>
                              )}
                            </td>

                            <td className="py-3.5 pl-3 pr-5 text-right whitespace-nowrap align-middle">
                              <div className="inline-flex items-center gap-1.5">
                                <button
                                  type="button"
                                  onClick={() => setPreviewingIndexer(idx)}
                                  title="查看该索引源实时返回的真实种子列表"
                                  className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08]"
                                >
                                  <Eye className="h-3.5 w-3.5" />
                                  实时数据
                                </button>
                                {isAdmin && (
                                  <button
                                    type="button"
                                    onClick={() => openEditIndexerModal(idx)}
                                    className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
                                  >
                                    <Settings2 className="h-3.5 w-3.5" />
                                    配置
                                  </button>
                                )}
                                {canEdit && (
                                  <button
                                    type="button"
                                    onClick={() => onTestIndexer(idx.id, idx.name)}
                                    className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
                                  >
                                    <PlugZap className="h-3.5 w-3.5 text-sky-600" />
                                    测试
                                  </button>
                                )}
                                {isAdmin && (
                                  <button
                                    type="button"
                                    onClick={() => onDeleteIndexer(idx.id)}
                                    title="移除该索引器"
                                    className="rounded-lg p-1.5 text-slate-400 hover:bg-rose-50 dark:hover:bg-rose-500/15 hover:text-rose-600 transition-colors"
                                  >
                                    <Trash2 className="h-3.5 w-3.5" />
                                  </button>
                                )}
                              </div>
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
}
