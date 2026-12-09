import { useMemo, useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  Ban,
  CheckCircle2,
  FolderOpen,
  Pause,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Trash2,
  Zap,
} from 'lucide-react';
import {
  ALL_QUALITIES,
  type AutomationConfig,
  type BlocklistItem,
  type HistoryEventType,
  type HistoryRecord,
  type QualityTier,
  type QueueItem,
} from '@/types';
import { formatEpisodeCode } from '@/lib/helpers';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { GlassSelect } from './GlassSelect';

interface ActivityViewProps {
  queue: QueueItem[];
  history: HistoryRecord[];
  blocklist: BlocklistItem[];
  automation: AutomationConfig;
  canEdit: boolean;
  isAdmin: boolean;
  onTogglePause: (queueItemId: string) => void;
  onCompleteImport: (queueItemId: string) => void;
  onRemoveQueue: (queueItemId: string, addToBlocklist: boolean) => void;
  onSyncQueue: () => Promise<void>;
  onToggleAutoImport: (enabled: boolean) => void;
  onClearHistory: () => void;
  onAddBlocklist: (payload: {
    sourceTitle: string;
    indexer: string;
    reason: string;
    quality: QualityTier;
  }) => Promise<void>;
  onRemoveBlocklist: (blocklistId: string) => void;
  onClearBlocklist: () => void;
  onSelectSeries: (seriesId: string) => void;
}

type ActivityTab = 'queue' | 'history' | 'blocklist';

const EVENT_LABELS: Record<HistoryEventType, { text: string; color: string }> = {
  grabbed: { text: '已抓取', color: 'text-sky-600' },
  imported: { text: '已入库', color: 'text-emerald-600' },
  upgraded: { text: '画质升级', color: 'text-indigo-600' },
  renamed: { text: '已重命名', color: 'text-teal-600' },
  failed: { text: '下载失败', color: 'text-red-600' },
  deleted: { text: '已移除', color: 'text-slate-500' },
};

const ACTIVITY_TAB_ORDER: ActivityTab[] = ['queue', 'history', 'blocklist'];
const HISTORY_FILTER_ORDER: Array<'all' | HistoryEventType> = [
  'all',
  'grabbed',
  'imported',
  'upgraded',
  'renamed',
  'failed',
  'deleted',
];

export function ActivityView({
  queue,
  history,
  blocklist,
  automation,
  canEdit,
  isAdmin,
  onTogglePause,
  onCompleteImport,
  onRemoveQueue,
  onSyncQueue,
  onToggleAutoImport,
  onClearHistory,
  onAddBlocklist,
  onRemoveBlocklist,
  onClearBlocklist,
  onSelectSeries,
}: ActivityViewProps) {
  const [activeTab, setActiveTab] = useState<ActivityTab>('queue');
  const [tabDirection, setTabDirection] = useState<1 | -1>(1);
  const [hasSwitchedTab, setHasSwitchedTab] = useState(false);
  const [historyFilter, setHistoryFilter] = useState<'all' | HistoryEventType>(
    'all'
  );
  const [historyDirection, setHistoryDirection] = useState<1 | -1>(1);
  const [hasSwitchedHistory, setHasSwitchedHistory] = useState(false);
  const [historyQuery, setHistoryQuery] = useState('');
  const [syncingQueue, setSyncingQueue] = useState(false);

  // Manual blocklist addition form
  const [blkSource, setBlkSource] = useState('');
  const [blkReason, setBlkReason] = useState('包含水印或假源');
  const [blkQuality, setBlkQuality] = useState<QualityTier>('WEBDL-1080p');

  const [bindActivityTabs, tabRect, tabAnimate] =
    useSlidingIndicator(activeTab);
  const [bindHistoryTabs, historyRect, historyAnimate] =
    useSlidingIndicator(historyFilter);

  const handleSelectTab = (next: ActivityTab) => {
    setTabDirection(
      ACTIVITY_TAB_ORDER.indexOf(next) >= ACTIVITY_TAB_ORDER.indexOf(activeTab)
        ? 1
        : -1
    );
    setHasSwitchedTab(true);
    setActiveTab(next);
  };

  const handleSelectHistoryFilter = (next: 'all' | HistoryEventType) => {
    setHistoryDirection(
      HISTORY_FILTER_ORDER.indexOf(next) >=
        HISTORY_FILTER_ORDER.indexOf(historyFilter)
        ? 1
        : -1
    );
    setHasSwitchedHistory(true);
    setHistoryFilter(next);
  };

  const filteredHistory = useMemo(() => {
    const q = historyQuery.trim().toLowerCase();
    return history.filter((item) => {
      if (historyFilter !== 'all' && item.eventType !== historyFilter) {
        return false;
      }
      if (!q) return true;
      return (
        item.seriesTitle.toLowerCase().includes(q) ||
        item.sourceTitle.toLowerCase().includes(q) ||
        item.details.toLowerCase().includes(q)
      );
    });
  }, [history, historyFilter, historyQuery]);

  const handleCreateBlockRule = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!blkSource.trim()) return;
    await onAddBlocklist({
      sourceTitle: blkSource.trim(),
      indexer: '全局手动拦截',
      reason: blkReason.trim() || '管理员手动拦截',
      quality: blkQuality,
    });
    setBlkSource('');
  };

  const handleManualSync = async () => {
    if (syncingQueue) return;
    setSyncingQueue(true);
    try {
      await onSyncQueue();
    } finally {
      setSyncingQueue(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-slate-900/10 pb-4">
        <div
          ref={bindActivityTabs}
          role="tablist"
          aria-label="下载活动分类"
          className="glass-control relative inline-flex items-center gap-1 rounded-xl p-1"
        >
          {tabRect.ready && (
            <motion.div
              aria-hidden="true"
              initial={false}
              animate={{
                x: tabRect.left,
                width: tabRect.width,
              }}
              transition={
                tabAnimate
                  ? { type: 'spring', stiffness: 400, damping: 32, mass: 0.8 }
                  : { duration: 0 }
              }
              className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-lg"
            />
          )}
          {(
            [
              {
                id: 'queue',
                label: '下载队列',
                count: queue.length,
                color: 'text-sky-600',
              },
              {
                id: 'history',
                label: '历史记录',
                count: history.length,
                color: 'text-slate-500',
              },
              {
                id: 'blocklist',
                label: '黑名单',
                count: blocklist.length,
                color: 'text-amber-600',
              },
            ] as const
          ).map((item) => {
            const active = activeTab === item.id;
            return (
              <button
                key={item.id}
                data-indicator-key={item.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => handleSelectTab(item.id)}
                className={`relative z-10 px-3.5 py-1.5 text-xs font-medium rounded-lg transition-colors whitespace-nowrap ${
                  active
                    ? 'text-slate-900 font-semibold'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                {item.label}{' '}
                <span className={`ml-1 font-mono tabular-nums ${item.color}`}>
                  {item.count}
                </span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-3">
          {activeTab === 'queue' && canEdit && (
            <>
              <button
                type="button"
                disabled={syncingQueue}
                onClick={handleManualSync}
                className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] hover:text-slate-900 transition-all disabled:opacity-60"
              >
                <RefreshCw
                  className={`h-3.5 w-3.5 text-sky-600 ${
                    syncingQueue ? 'animate-spin' : ''
                  }`}
                />
                {syncingQueue ? '同步下载器中...' : '立即同步下载器'}
              </button>

              <button
                type="button"
                onClick={() =>
                  onToggleAutoImport(!automation.autoImportCompleted)
                }
                className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium transition-all ${
                  automation.autoImportCompleted
                    ? 'glass-nav-active text-sky-700 font-semibold'
                    : 'glass-control text-slate-600 hover:text-slate-900'
                }`}
              >
                <Zap className="h-3.5 w-3.5" />
                {automation.autoImportCompleted
                  ? '完成后自动硬链接入库：已开启'
                  : '完成后自动硬链接入库：已关闭'}
              </button>
            </>
          )}

          {activeTab === 'queue' && queue.length > 0 && (
            <p className="text-xs text-slate-600 font-mono tabular-nums">
              总下行速率：
              <span className="text-sky-600 font-semibold">
                {queue
                  .reduce(
                    (acc, q) =>
                      acc + (q.status === 'downloading' ? q.speedMBps : 0),
                    0
                  )
                  .toFixed(2)}{' '}
                MB/s
              </span>
            </p>
          )}
        </div>
      </div>

      <div className="overflow-x-clip">
        <motion.div
          key={activeTab}
          initial={hasSwitchedTab ? { x: tabDirection * 72 } : false}
          animate={{ x: 0 }}
          transition={{ type: 'spring', stiffness: 360, damping: 34, mass: 0.85 }}
        >
          {activeTab === 'queue' && (
            <div className="glass-panel overflow-x-auto rounded-2xl">
              {queue.length === 0 ? (
                <div className="px-6 py-16 text-center">
                  <p className="text-sm font-medium text-slate-900">
                    当前下载队列为空
                  </p>
                  <p className="mt-1 text-xs text-slate-500">
                    当在剧集详情页抓取资源或 RSS 订阅命中时，任务将真实推送至配置的下载客户端，并通过 RPC 与 SSE 实时同步进度与物理入库。
                  </p>
                </div>
              ) : (
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr className="border-b border-slate-900/10 bg-slate-900/[0.02] text-xs text-slate-500">
                      <th className="py-3.5 pl-5 pr-3 font-medium">
                        剧集与分集
                      </th>
                      <th className="px-3 py-3.5 font-medium">
                        发布文件名与客户端状态
                      </th>
                      <th className="px-3 py-3.5 font-medium">画质</th>
                      <th className="px-3 py-3.5 font-medium w-48">下载进度</th>
                      <th className="px-3 py-3.5 font-medium text-right">
                        速率 / 剩余
                      </th>
                      <th className="py-3.5 pl-3 pr-5 font-medium text-right">
                        操作
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-900/[0.07]">
                    {queue.map((item) => {
                      const code = formatEpisodeCode(
                        item.seasonNumber,
                        item.episodeNumber
                      );
                      const isPaused = item.status === 'paused';
                      const isQueued = item.status === 'queued';
                      const isCompleted = item.status === 'completed';
                      const isFailed = item.status === 'failed';

                      const statusText = isCompleted
                        ? '已完成 · 待入库'
                        : isFailed
                          ? '下载异常'
                          : isPaused
                            ? '已暂停'
                            : isQueued
                              ? '队列等待中'
                              : `${item.progress.toFixed(1)}%`;

                      const statusColor = isCompleted
                        ? 'text-emerald-600 font-medium'
                        : isFailed
                          ? 'text-rose-600 font-medium'
                          : isPaused || isQueued
                            ? 'text-amber-600 font-medium'
                            : 'text-sky-600 font-medium';

                      const barClass = isCompleted
                        ? 'bg-gradient-to-r from-emerald-600 to-emerald-400'
                        : isFailed
                          ? 'bg-gradient-to-r from-rose-600 to-rose-400'
                          : isPaused || isQueued
                            ? 'bg-gradient-to-r from-amber-500 to-amber-400'
                            : 'bg-gradient-to-r from-sky-600 to-sky-400';

                      const displayPath = item.contentPath || item.savePath;

                      return (
                        <tr
                          key={item.id}
                          className="hover:bg-slate-900/[0.03] transition-colors"
                        >
                          <td className="py-3.5 pl-5 pr-3 whitespace-nowrap align-top">
                            <button
                              type="button"
                              onClick={() => onSelectSeries(item.seriesId)}
                              className="font-medium text-slate-900 hover:text-sky-600 transition-colors"
                            >
                              {item.seriesTitle}
                            </button>
                            <p className="mt-0.5 text-xs text-slate-500">
                              <span className="font-mono text-slate-700">
                                {code}
                              </span>{' '}
                              · {item.episodeTitle}
                            </p>
                          </td>
                          <td className="px-3 py-3.5 max-w-sm align-top">
                            <p
                              title={item.releaseTitle}
                              className="font-mono text-xs text-slate-900 truncate"
                            >
                              {item.releaseTitle}
                            </p>
                            <p className="mt-0.5 text-xs text-slate-500">
                              {item.downloadClient} · {item.indexer}
                              {item.clientState ? (
                                <span className="ml-1.5 font-mono text-[11px] text-slate-400">
                                  ({item.clientState})
                                </span>
                              ) : null}
                            </p>
                            {displayPath && (
                              <p
                                title={displayPath}
                                className="mt-0.5 flex items-center gap-1 font-mono text-[11px] text-slate-400 truncate"
                              >
                                <FolderOpen className="h-3 w-3 shrink-0" />
                                <span className="truncate">{displayPath}</span>
                              </p>
                            )}
                            {item.errorMessage && (
                              <p
                                title={item.errorMessage}
                                className="mt-1 flex items-start gap-1 text-[11px] text-rose-600 dark:text-rose-400 leading-snug"
                              >
                                <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5" />
                                <span className="line-clamp-2">
                                  {item.errorMessage}
                                </span>
                              </p>
                            )}
                          </td>
                          <td className="px-3 py-3.5 font-mono text-xs text-slate-700 whitespace-nowrap align-top">
                            {item.quality}
                          </td>
                          <td className="px-3 py-3.5 align-top">
                            <div className="flex items-center justify-between text-xs font-mono tabular-nums">
                              <span className={statusColor}>{statusText}</span>
                              <span className="text-slate-500">
                                {item.sizeGB > 0
                                  ? `${item.sizeGB.toFixed(2)} GB`
                                  : '—'}
                              </span>
                            </div>
                            <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-slate-900/10">
                              <div
                                className={`h-full rounded-full transition-all duration-500 ${barClass}`}
                                style={{
                                  width: `${Math.min(100, Math.max(0, item.progress))}%`,
                                }}
                              />
                            </div>
                          </td>
                          <td className="px-3 py-3.5 text-right font-mono text-xs tabular-nums whitespace-nowrap align-top">
                            {isCompleted ? (
                              <>
                                <p className="text-emerald-600 font-medium">
                                  100% 完成
                                </p>
                                <p className="text-slate-500">等待磁盘归档</p>
                              </>
                            ) : isFailed ? (
                              <>
                                <p className="text-rose-600">0.00 MB/s</p>
                                <p className="text-rose-500">任务异常</p>
                              </>
                            ) : isPaused || isQueued ? (
                              <>
                                <p className="text-slate-900">0.00 MB/s</p>
                                <p className="text-slate-500">—</p>
                              </>
                            ) : (
                              <>
                                <p className="text-slate-900">
                                  {item.speedMBps.toFixed(2)} MB/s
                                </p>
                                <p className="text-slate-500">
                                  {item.etaMinutes > 0
                                    ? `约 ${item.etaMinutes} 分钟`
                                    : '测算中'}
                                </p>
                              </>
                            )}
                          </td>
                          <td className="py-3.5 pl-3 pr-5 text-right whitespace-nowrap align-top">
                            {canEdit && (
                              <div className="inline-flex items-center gap-1.5">
                                {!isCompleted && (
                                  <button
                                    type="button"
                                    title={
                                      isPaused
                                        ? '在下载客户端恢复该任务'
                                        : '在下载客户端暂停该任务'
                                    }
                                    onClick={() => onTogglePause(item.id)}
                                    className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
                                  >
                                    {isPaused ? (
                                      <Play className="h-4 w-4" />
                                    ) : (
                                      <Pause className="h-4 w-4" />
                                    )}
                                  </button>
                                )}
                                <button
                                  type="button"
                                  title="校验下载完成文件并硬链接/移动重命名至媒体库"
                                  onClick={() => onCompleteImport(item.id)}
                                  className={`inline-flex items-center gap-1 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-colors whitespace-nowrap ${
                                    isCompleted
                                      ? 'border-emerald-600/35 bg-emerald-500/15 text-emerald-700 hover:bg-emerald-500/25 font-semibold'
                                      : 'border-emerald-600/25 bg-emerald-500/10 text-emerald-700 hover:bg-emerald-500/20'
                                  }`}
                                >
                                  <CheckCircle2 className="h-3.5 w-3.5" />
                                  立即入库
                                </button>
                                <button
                                  type="button"
                                  onClick={() => onRemoveQueue(item.id, true)}
                                  title="从下载器移除任务并加入黑名单"
                                  className="rounded-lg p-1.5 text-slate-500 hover:bg-red-50 dark:hover:bg-red-500/15 hover:text-red-600 dark:hover:text-red-400 transition-colors"
                                >
                                  <Ban className="h-4 w-4" />
                                </button>
                                <button
                                  type="button"
                                  onClick={() => onRemoveQueue(item.id, false)}
                                  title="从下载器取消并移除任务"
                                  className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
                                >
                                  <Trash2 className="h-4 w-4" />
                                </button>
                              </div>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              )}
            </div>
          )}

          {activeTab === 'history' && (
            <div className="space-y-4">
              <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                <div className="relative w-full sm:w-72">
                  <Search
                    className="pointer-events-none absolute left-3 top-1/2 z-10 h-4 w-4 -translate-y-1/2 text-slate-400"
                    aria-hidden="true"
                  />
                  <input
                    type="search"
                    value={historyQuery}
                    onChange={(e) => setHistoryQuery(e.target.value)}
                    placeholder="检索剧集或发布文件名..."
                    aria-label="筛选历史记录"
                    className="glass-control w-full rounded-xl py-2 pl-9 pr-3 text-xs text-slate-900 placeholder:text-slate-400 focus:border-sky-500/70 focus:outline-none focus:ring-2 focus:ring-sky-500/20"
                  />
                </div>

                <div className="flex flex-wrap items-center gap-3">
                  <div
                    ref={bindHistoryTabs}
                    className="glass-control relative inline-flex items-center gap-1 rounded-xl p-1"
                  >
                    {historyRect.ready && (
                      <motion.div
                        aria-hidden="true"
                        initial={false}
                        animate={{
                          x: historyRect.left,
                          width: historyRect.width,
                        }}
                        transition={
                          historyAnimate
                            ? {
                                type: 'spring',
                                stiffness: 400,
                                damping: 32,
                                mass: 0.8,
                              }
                            : { duration: 0 }
                        }
                        className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-lg"
                      />
                    )}
                    {(
                      [
                        ['all', '全部'],
                        ['grabbed', '已抓取'],
                        ['imported', '已入库'],
                        ['upgraded', '画质升级'],
                        ['renamed', '已重命名'],
                        ['failed', '失败'],
                        ['deleted', '已移除'],
                      ] as const
                    ).map(([key, label]) => {
                      const active = historyFilter === key;
                      return (
                        <button
                          key={key}
                          data-indicator-key={key}
                          type="button"
                          onClick={() => handleSelectHistoryFilter(key)}
                          className={`relative z-10 px-2.5 py-1 text-xs rounded-lg transition-colors whitespace-nowrap ${
                            active
                              ? 'text-slate-900 font-semibold'
                              : 'text-slate-600 hover:text-slate-900'
                          }`}
                        >
                          {label}
                        </button>
                      );
                    })}
                  </div>

                  {isAdmin && history.length > 0 && (
                    <button
                      type="button"
                      onClick={onClearHistory}
                      className="glass-control inline-flex items-center gap-1 rounded-xl px-3 py-1.5 text-xs text-slate-600 hover:text-rose-600"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                      清空历史
                    </button>
                  )}
                </div>
              </div>

              <div className="overflow-x-clip">
                <motion.div
                  key={historyFilter}
                  initial={
                    hasSwitchedHistory ? { x: historyDirection * 48 } : false
                  }
                  animate={{ x: 0 }}
                  transition={{
                    type: 'spring',
                    stiffness: 380,
                    damping: 34,
                    mass: 0.8,
                  }}
                  className="glass-panel overflow-x-auto rounded-2xl"
                >
                  {filteredHistory.length === 0 ? (
                    <div className="px-6 py-16 text-center text-sm text-slate-500">
                      暂无匹配的历史活动记录
                    </div>
                  ) : (
                    <table className="w-full text-left text-sm">
                      <thead>
                        <tr className="border-b border-slate-900/10 bg-slate-900/[0.02] text-xs text-slate-500">
                          <th className="py-3.5 pl-5 pr-3 font-medium">事件</th>
                          <th className="px-3 py-3.5 font-medium">
                            剧集与集号
                          </th>
                          <th className="px-3 py-3.5 font-medium">画质</th>
                          <th className="px-3 py-3.5 font-medium">
                            来源与说明
                          </th>
                          <th className="py-3.5 pl-3 pr-5 font-medium text-right">
                            时间
                          </th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-900/[0.07]">
                        {filteredHistory.map((rec) => {
                          const meta =
                            EVENT_LABELS[rec.eventType] ?? EVENT_LABELS.grabbed;
                          const code = formatEpisodeCode(
                            rec.seasonNumber,
                            rec.episodeNumber
                          );
                          return (
                            <tr
                              key={rec.id}
                              className="hover:bg-slate-900/[0.03] transition-colors"
                            >
                              <td className="py-3.5 pl-5 pr-3 text-xs font-medium whitespace-nowrap">
                                <span className={meta.color}>{meta.text}</span>
                              </td>
                              <td className="px-3 py-3.5 whitespace-nowrap">
                                <button
                                  type="button"
                                  onClick={() => onSelectSeries(rec.seriesId)}
                                  className="text-sm font-medium text-slate-900 hover:text-sky-600 transition-colors"
                                >
                                  {rec.seriesTitle}
                                </button>
                                <span className="ml-2 font-mono text-xs text-slate-500">
                                  {code}
                                </span>
                              </td>
                              <td className="px-3 py-3.5 font-mono text-xs text-slate-700 whitespace-nowrap">
                                {rec.quality || '—'}
                              </td>
                              <td className="px-3 py-3.5 max-w-md">
                                <p className="font-mono text-xs text-slate-800 truncate">
                                  {rec.sourceTitle}
                                </p>
                                <p className="mt-0.5 text-xs text-slate-500">
                                  {rec.details}
                                </p>
                              </td>
                              <td className="py-3.5 pl-3 pr-5 text-right font-mono text-xs tabular-nums text-slate-500 whitespace-nowrap">
                                {rec.timestamp}
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  )}
                </motion.div>
              </div>
            </div>
          )}

          {activeTab === 'blocklist' && (
            <div className="space-y-5">
              {canEdit && (
                <form
                  onSubmit={handleCreateBlockRule}
                  className="glass-panel rounded-2xl p-5"
                >
                  <div className="flex items-center justify-between gap-3 mb-3">
                    <h3 className="text-sm font-semibold text-slate-900">
                      手动添加发布源黑名单规则
                    </h3>
                    {isAdmin && blocklist.length > 0 && (
                      <button
                        type="button"
                        onClick={onClearBlocklist}
                        className="text-xs text-slate-500 hover:text-rose-600"
                      >
                        清空全部黑名单
                      </button>
                    )}
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-12 gap-3 items-end">
                    <label className="sm:col-span-5 block text-xs">
                      <span className="text-slate-600">精确发布资源名称</span>
                      <input
                        type="text"
                        value={blkSource}
                        onChange={(e) => setBlkSource(e.target.value)}
                        placeholder="如 Deep.Orbit.S02E03.2160p.WEB.CAM-FAKEGRP"
                        className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                    </label>
                    <label className="sm:col-span-3 block text-xs">
                      <span className="text-slate-600">拦截原因</span>
                      <input
                        type="text"
                        value={blkReason}
                        onChange={(e) => setBlkReason(e.target.value)}
                        className="glass-control mt-1 w-full rounded-xl px-3 py-2 text-xs text-slate-900"
                      />
                    </label>
                    <div className="sm:col-span-2 block text-xs">
                      <span className="text-slate-600">画质标记</span>
                      <div className="mt-1">
                        <GlassSelect
                          value={blkQuality}
                          onChange={(v) => setBlkQuality(v as QualityTier)}
                          mono
                          className="w-full"
                          options={ALL_QUALITIES.map((q) => ({
                            value: q,
                            label: q,
                          }))}
                        />
                      </div>
                    </div>
                    <div className="sm:col-span-2">
                      <button
                        type="submit"
                        className="glass-cta w-full inline-flex items-center justify-center gap-1 rounded-full px-4 py-2 text-xs font-semibold text-white"
                      >
                        <Plus className="h-3.5 w-3.5" />
                        加入黑名单
                      </button>
                    </div>
                  </div>
                </form>
              )}

              <div className="glass-panel overflow-x-auto rounded-2xl">
                {blocklist.length === 0 ? (
                  <div className="px-6 py-16 text-center text-sm text-slate-600">
                    当前没有被屏蔽的异常发布源
                  </div>
                ) : (
                  <table className="w-full text-left text-sm">
                    <thead>
                      <tr className="border-b border-slate-900/10 bg-slate-900/[0.02] text-xs text-slate-500">
                        <th className="py-3.5 pl-5 pr-3 font-medium">剧集</th>
                        <th className="px-3 py-3.5 font-medium">
                          被拦截的资源名
                        </th>
                        <th className="px-3 py-3.5 font-medium">
                          画质 / 索引器
                        </th>
                        <th className="px-3 py-3.5 font-medium">拦截原因</th>
                        <th className="py-3.5 pl-3 pr-5 font-medium text-right">
                          操作
                        </th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-900/[0.07]">
                      {blocklist.map((blk) => (
                        <tr
                          key={blk.id}
                          className="hover:bg-slate-900/[0.03] transition-colors"
                        >
                          <td className="py-3.5 pl-5 pr-3 whitespace-nowrap">
                            <p className="font-medium text-slate-900">
                              {blk.seriesTitle}
                            </p>
                            <p className="font-mono text-xs text-slate-500">
                              {blk.episodeCode}
                            </p>
                          </td>
                          <td className="px-3 py-3.5 font-mono text-xs text-slate-800 max-w-xs truncate">
                            {blk.sourceTitle}
                          </td>
                          <td className="px-3 py-3.5 text-xs text-slate-500 whitespace-nowrap">
                            <span className="font-mono text-slate-800">
                              {blk.quality}
                            </span>{' '}
                            · {blk.indexer}
                          </td>
                          <td className="px-3 py-3.5 text-xs text-amber-700 font-medium">
                            {blk.reason}
                          </td>
                          <td className="py-3.5 pl-3 pr-5 text-right whitespace-nowrap">
                            {canEdit && (
                              <button
                                type="button"
                                onClick={() => onRemoveBlocklist(blk.id)}
                                className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] hover:text-slate-900 transition-colors"
                              >
                                <RotateCcw className="h-3.5 w-3.5" />
                                移除黑名单
                              </button>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </div>
            </div>
          )}
        </motion.div>
      </div>
    </div>
  );
}
