import { useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  FolderGit2,
  HardDriveDownload,
  Loader2,
  Lock,
  PlugZap,
  Plus,
  Settings2,
} from 'lucide-react';
import type { DownloadClient } from '@/types';
import { useI18n } from '@/i18n/context';

interface DownloadClientsTabProps {
  downloadClients: DownloadClient[];
  isAdmin: boolean;
  canEdit: boolean;
  onOpenCreate: () => void;
  onOpenEdit: (client: DownloadClient) => void;
  onSaveClient: (client: Partial<DownloadClient> & { name: string; host: string; port: number }) => Promise<void>;
  onDeleteClient: (id: string) => Promise<void>;
  onTestClient: (id: string, name: string) => Promise<void>;
}

export function DownloadClientsTab({
  downloadClients,
  isAdmin,
  canEdit,
  onOpenCreate: openCreateClientModal,
  onOpenEdit: openEditClientModal,
  onSaveClient,
  onDeleteClient,
  onTestClient,
}: DownloadClientsTabProps) {
  const { tr } = useI18n();
  const [testingClientId, setTestingClientId] = useState<string | null>(null);

  return (
            <div className="space-y-5">
              <div className="glass-panel flex flex-wrap items-center justify-between gap-4 rounded-2xl px-5 py-4">
                <div className="flex items-center gap-3">
                  <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-sky-500/10 border border-sky-500/20 text-sky-700">
                    <HardDriveDownload className="h-4 w-4" />
                  </div>
                  <div>
                    <h3 className="text-sm font-semibold text-slate-900">
                      BT / PT 与 Usenet 下载客户端集群
                    </h3>
                    <p className="mt-0.5 text-xs text-slate-500">
                      已启用{' '}
                      <span className="font-mono font-semibold text-slate-800">
                        {downloadClients.filter((c) => c.enabled).length}
                      </span>{' '}
                      / {downloadClients.length} 个下载节点 · 支持 qBittorrent、Transmission、Deluge、rTorrent、Aria2、SABnzbd、NZBGet
                    </p>
                  </div>
                </div>

                {isAdmin && (
                  <motion.button
                    type="button"
                    whileHover={{ scale: 1.03 }}
                    whileTap={{ scale: 0.96 }}
                    transition={{ type: 'spring', stiffness: 450, damping: 26 }}
                    onClick={openCreateClientModal}
                    className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white whitespace-nowrap"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    新增下载器
                  </motion.button>
                )}
              </div>

              {downloadClients.length === 0 ? (
                <motion.div
                  initial={{ opacity: 0, y: 12, scale: 0.98 }}
                  animate={{ opacity: 1, y: 0, scale: 1 }}
                  transition={{ type: 'spring', stiffness: 380, damping: 30 }}
                  className="glass-panel rounded-2xl p-10 text-center space-y-3"
                >
                  <p className="text-sm font-medium text-slate-700">
                    尚未配置任何下载客户端节点
                  </p>
                  <p className="text-xs text-slate-500">
                    添加 qBittorrent、Transmission 等 BT/PT 下载器以启用自动推送、硬链接路径映射与保种控制。
                  </p>
                  {isAdmin && (
                    <motion.button
                      type="button"
                      whileHover={{ scale: 1.03 }}
                      whileTap={{ scale: 0.96 }}
                      onClick={openCreateClientModal}
                      className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      新增首个下载器
                    </motion.button>
                  )}
                </motion.div>
              ) : (
                <motion.div
                  layout
                  className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4"
                >
                  <AnimatePresence mode="popLayout">
                  {downloadClients.map((client, idx) => {
                    const isUsenet =
                      client.protocol === 'Usenet' ||
                      client.implementation === 'SABnzbd' ||
                      client.implementation === 'NZBGet';
                    const scheme = client.useSsl ? 'https' : 'http';
                    const seedDays =
                      client.seedTimeLimitMinutes && client.seedTimeLimitMinutes > 0
                        ? Math.round((client.seedTimeLimitMinutes / 1440) * 10) / 10
                        : 0;
                    const initialStateLabel =
                      client.initialState === 'forceStart'
                        ? '强制开始'
                        : client.initialState === 'paused'
                          ? '暂停添加'
                          : '自动开始';
                    const isTestingThis = testingClientId === client.id;

                    return (
                      <motion.div
                        layout
                        key={client.id}
                        initial={{ opacity: 0, y: 18, scale: 0.965 }}
                        animate={{ opacity: 1, y: 0, scale: 1 }}
                        exit={{ opacity: 0, scale: 0.92, transition: { duration: 0.16 } }}
                        whileHover={{ y: -3 }}
                        transition={{
                          type: 'spring',
                          stiffness: 380,
                          damping: 30,
                          mass: 0.85,
                          delay: idx * 0.04,
                        }}
                        className="glass-panel flex flex-col justify-between rounded-2xl p-5 space-y-4"
                      >
                        <div className="space-y-3">
                          <div className="flex items-start justify-between gap-2">
                            <div className="min-w-0">
                              <div className="flex items-center gap-2">
                                <h3 className="text-base font-semibold text-slate-900 truncate">
                                  {client.name}
                                </h3>
                                <span className="shrink-0 rounded-md bg-slate-900/[0.05] px-1.5 py-0.5 font-mono text-[10px] font-medium text-slate-600">
                                  P{client.priority}
                                </span>
                              </div>
                              <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[11px]">
                                <span
                                  className={`rounded-md px-2 py-0.5 font-medium border ${
                                    isUsenet
                                      ? 'border-indigo-500/25 bg-indigo-500/10 text-indigo-700'
                                      : 'border-sky-500/25 bg-sky-500/10 text-sky-700'
                                  }`}
                                >
                                  {isUsenet ? 'Usenet' : 'BT / PT'} · {client.implementation}
                                </span>
                                {client.useSsl && (
                                  <span className="inline-flex items-center gap-0.5 rounded-md border border-emerald-500/25 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700">
                                    <Lock className="h-2.5 w-2.5" />
                                    HTTPS
                                  </span>
                                )}
                                <span className="rounded-md border border-slate-900/10 bg-white/70 dark:bg-white/[0.05] px-1.5 py-0.5 font-mono text-[10px] text-slate-700">
                                  分类: {client.category}
                                </span>
                                {client.animeCategory && (
                                  <span className="rounded-md border border-violet-500/20 bg-violet-500/10 px-1.5 py-0.5 font-mono text-[10px] text-violet-700">
                                    番剧: {client.animeCategory}
                                  </span>
                                )}
                              </div>
                            </div>

                            <span
                              className={`shrink-0 rounded-full px-2.5 py-0.5 text-[11px] font-medium border ${
                                !client.enabled
                                  ? 'border-slate-900/10 bg-slate-900/[0.04] text-slate-500'
                                  : client.status === 'offline' || client.status === 'warning'
                                    ? 'border-rose-500/25 bg-rose-500/10 text-rose-700'
                                    : client.status === 'online'
                                      ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                                      : 'border-amber-500/25 bg-amber-500/10 text-amber-700'
                              }`}
                            >
                              {!client.enabled
                                ? '已停用'
                                : client.status === 'offline' || client.status === 'warning'
                                  ? '连接失败'
                                  : client.status === 'online'
                                    ? client.latencyMs
                                      ? `已连接 (${client.latencyMs}ms)`
                                      : '已连接'
                                    : '待测试'}
                            </span>
                          </div>

                          <div className="rounded-xl border border-slate-900/8 bg-white/55 dark:bg-white/[0.03] px-3 py-2.5 space-y-1.5 text-xs">
                            <div className="flex items-center justify-between gap-2">
                              <p className="font-mono text-xs text-slate-700 tabular-nums truncate">
                                {scheme}://{client.host}:{client.port}
                                {client.urlBase || ''}
                                {client.username ? ` (${client.username})` : ''}
                              </p>
                              {client.serverVersion && (
                                <span className="shrink-0 rounded bg-emerald-500/10 px-1.5 py-0.5 font-mono text-[10px] font-medium text-emerald-700">
                                  {client.serverVersion}
                                </span>
                              )}
                            </div>

                            {client.savePath && (
                              <p className="font-mono text-[11px] text-slate-500 truncate">
                                保存路径：{client.savePath}
                              </p>
                            )}

                            {client.remotePath && client.localPath && (
                              <p
                                title={`${client.remotePath} → ${client.localPath}`}
                                className="flex items-center gap-1 font-mono text-[11px] text-sky-700 truncate"
                              >
                                <FolderGit2 className="h-3 w-3 shrink-0" />
                                <span>
                                  {client.remotePath} → {client.localPath}
                                </span>
                              </p>
                            )}

                            {!isUsenet ? (
                              <p className="text-[11px] text-slate-500">
                                {initialStateLabel}
                                {client.seedRatioLimit && client.seedRatioLimit > 0
                                  ? ` · 分享率 ${client.seedRatioLimit}x`
                                  : ''}
                                {seedDays > 0 ? ` · 做种 ${seedDays}天` : ''}
                                {' · '}
                                {client.removeCompletedDownloads
                                  ? '达标后删种'
                                  : 'PT长期保种'}
                                {' · '}
                                {(client.removeSourceFiles ??
                                client.removeCompletedDownloads)
                                  ? '入库移除原文件'
                                  : '保留原文件'}
                                {client.implementation === 'Aria2' &&
                                client.dontSaveTorrent
                                  ? ' · 不保存种子文件'
                                  : ''}
                              </p>
                            ) : (
                              <p className="text-[11px] text-slate-500">
                                {initialStateLabel} ·{' '}
                                {client.removeCompletedDownloads
                                  ? '入库后自动清理历史'
                                  : '保留下载历史'}
                                {' · '}
                                {(client.removeSourceFiles ??
                                client.removeCompletedDownloads)
                                  ? '移除原文件'
                                  : '保留原文件'}
                              </p>
                            )}
                          </div>

                          {client.tags && client.tags.length > 0 && (
                            <div className="flex flex-wrap gap-1">
                              {client.tags.map((tag) => (
                                <span
                                  key={tag}
                                  className="rounded-md bg-slate-900/[0.04] px-2 py-0.5 text-[10px] text-slate-600"
                                >
                                  #{tag}
                                </span>
                              ))}
                            </div>
                          )}

                          {(client.lastMessage || client.lastCheckedAt) && (
                            <div className="space-y-0.5">
                              {client.lastMessage && (
                                <p
                                  title={client.lastMessage}
                                  className={`text-[11px] line-clamp-2 leading-snug ${
                                    client.status === 'offline' || client.status === 'warning'
                                      ? 'text-rose-600 dark:text-rose-400'
                                      : 'text-emerald-700 dark:text-emerald-400'
                                  }`}
                                >
                                  {client.lastMessage}
                                </p>
                              )}
                              {client.lastCheckedAt && (
                                <p className="text-[10px] text-slate-400 font-mono">
                                  最近探测：{client.lastCheckedAt}
                                </p>
                              )}
                            </div>
                          )}
                        </div>

                        <div className="border-t border-slate-900/10 pt-3.5 flex items-center justify-between gap-2">
                          {isAdmin ? (
                            <div className="flex items-center gap-2.5">
                              <button
                                type="button"
                                onClick={() => openEditClientModal(client)}
                                className="inline-flex items-center gap-1 text-xs font-medium text-sky-700 hover:text-sky-800 transition-colors"
                              >
                                <Settings2 className="h-3.5 w-3.5" />
                                配置
                              </button>
                              <button
                                type="button"
                                onClick={() => {
                                  onSaveClient({
                                    ...client,
                                    enabled: !client.enabled,
                                  }).catch(() => {});
                                }}
                                className="text-xs text-slate-600 hover:text-slate-900 font-medium transition-colors"
                              >
                                {client.enabled ? '停用' : '启用'}
                              </button>
                              <button
                                type="button"
                                onClick={() => onDeleteClient(client.id)}
                                className="text-xs text-slate-400 hover:text-rose-600 transition-colors"
                              >
                                删除
                              </button>
                            </div>
                          ) : (
                            <span />
                          )}
                          {canEdit && (
                            <motion.button
                              type="button"
                              disabled={isTestingThis}
                              whileHover={{ scale: 1.03 }}
                              whileTap={{ scale: 0.95 }}
                              onClick={async () => {
                                setTestingClientId(client.id);
                                try {
                                  await onTestClient(client.id, client.name);
                                } finally {
                                  setTestingClientId(null);
                                }
                              }}
                              className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-60"
                            >
                              {isTestingThis ? (
                                <Loader2 className="h-3.5 w-3.5 animate-spin text-sky-600" />
                              ) : (
                                <PlugZap className="h-3.5 w-3.5 text-sky-600" />
                              )}
                              {isTestingThis ? '探测中...' : '测试连接'}
                            </motion.button>
                          )}
                        </div>
                      </motion.div>
                    );
                  })}
                  </AnimatePresence>
                </motion.div>
              )}
            </div>
  );
}
