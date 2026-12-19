import { useEffect, useRef, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  Download,
  Loader2,
  Play,
  RefreshCw,
  Save,
  Upload,
} from 'lucide-react';
import { api } from '@/api/client';
import type {
  AutomationConfig,
  BootstrapPayload,
  HealthCheckReport,
  RssSyncState,
  SystemStatus,
  WorkspaceSnapshot,
} from '@/types';
import { useI18n } from '@/i18n/context';
import { SETTINGS_TAB_ORDER, type SettingsTab } from '../SettingsView';

interface SystemMaintenanceTabProps {
  automation: AutomationConfig;
  rssSync?: RssSyncState;
  systemStatus: SystemStatus;
  isAdmin: boolean;
  canEdit: boolean;
  onSaveAutomation: (automation: AutomationConfig) => Promise<void>;
  onRunTask: (taskId: string) => Promise<void>;
  onNavigateActivity?: () => void;
  onSelectTab: (tab: SettingsTab) => void;
  onExportBackup: () => Promise<void>;
  onImportBackup: (snapshot: WorkspaceSnapshot) => Promise<void>;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onNotify: (message: string) => void;
}

export function SystemMaintenanceTab({
  automation,
  rssSync,
  systemStatus,
  isAdmin,
  canEdit,
  onSaveAutomation,
  onRunTask,
  onNavigateActivity,
  onSelectTab: handleSelectTab,
  onExportBackup,
  onImportBackup,
  onBootstrapUpdated,
  onNotify,
}: SystemMaintenanceTabProps) {
  const { tr, localizeText } = useI18n();
  const resolveHealthInterval = (
    autoCfg: AutomationConfig,
    tasks: SystemStatus['scheduledTasks']
  ) => {
    if (
      typeof autoCfg.healthCheckIntervalMinutes === 'number' &&
      autoCfg.healthCheckIntervalMinutes >= 1
    ) {
      return autoCfg.healthCheckIntervalMinutes;
    }
    const healthTask = tasks.find((t) => t.id === 'task-health-check');
    return healthTask?.intervalMinutes ?? 30;
  };

  const [autoDraft, setAutoDraft] = useState<AutomationConfig>(() => ({
    ...automation,
    healthCheckIntervalMinutes: resolveHealthInterval(
      automation,
      systemStatus.scheduledTasks
    ),
  }));
  const [taskIntervalDrafts, setTaskIntervalDrafts] = useState<
    Record<string, number>
  >(() => {
    const init: Record<string, number> = {};
    for (const t of systemStatus.scheduledTasks) {
      init[t.id] = t.intervalMinutes;
    }
    return init;
  });
  const [savingTaskId, setSavingTaskId] = useState<string | null>(null);
  const [runningTaskId, setRunningTaskId] = useState<string | null>(null);
  const [resettingRss, setResettingRss] = useState(false);
  const [probingHealth, setProbingHealth] = useState(false);
  const [lastHealthReport, setLastHealthReport] = useState<HealthCheckReport | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const handleResetAndResyncRss = async () => {
    setResettingRss(true);
    try {
      const res = await api.resetRssSync(true);
      onBootstrapUpdated?.(res.bootstrap);
      onNotify(res.result);
    } catch (err) {
      onNotify(
        err instanceof Error ? err.message : '重置 RSS 游标并全量重扫失败'
      );
    } finally {
      setResettingRss(false);
    }
  };

  const handleRunLiveHealthCheck = async () => {
    setProbingHealth(true);
    try {
      const res = await api.runHealthCheck();
      if (res.report) {
        setLastHealthReport(res.report);
      }
      onBootstrapUpdated?.(res.bootstrap);
      onNotify(res.result);
    } catch (err) {
      onNotify(
        err instanceof Error ? err.message : '执行实时健康巡检失败'
      );
    } finally {
      setProbingHealth(false);
    }
  };

  useEffect(() => {
    setAutoDraft({
      ...automation,
      healthCheckIntervalMinutes: resolveHealthInterval(
        automation,
        systemStatus.scheduledTasks
      ),
    });
  }, [automation, systemStatus.scheduledTasks]);

  useEffect(() => {
    setTaskIntervalDrafts((prev) => {
      const next = { ...prev };
      for (const t of systemStatus.scheduledTasks) {
        next[t.id] = t.intervalMinutes;
      }
      return next;
    });
  }, [systemStatus.scheduledTasks]);

  const handleSaveTaskInterval = async (
    taskId: string,
    taskName: string,
    currentInterval: number
  ) => {
    const raw = Number(taskIntervalDrafts[taskId]);
    if (!Number.isFinite(raw) || raw < 1 || raw > 10080) {
      onNotify('任务执行周期需在 1 至 10080 分钟之间');
      setTaskIntervalDrafts((prev) => ({ ...prev, [taskId]: currentInterval }));
      return;
    }
    const nextVal = Math.round(raw);
    if (nextVal === currentInterval) {
      return;
    }
    setSavingTaskId(taskId);
    try {
      const res = await api.updateScheduledTaskInterval(taskId, nextVal);
      onBootstrapUpdated?.(res.bootstrap);
      onNotify(
        `已将「${taskName}」自动调度周期更新为每 ${res.task.intervalMinutes} 分钟（即时生效）`
      );
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '更新任务周期失败');
      setTaskIntervalDrafts((prev) => ({ ...prev, [taskId]: currentInterval }));
    } finally {
      setSavingTaskId(null);
    }
  };

  const handleFileRestore = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      const text = await file.text();
      const parsed = JSON.parse(text) as WorkspaceSnapshot;
      await onImportBackup(parsed);
    } catch {
      onNotify('备份 JSON 解析或恢复失败，请确认文件格式');
    } finally {
      e.target.value = '';
    }
  };

  return (
            <div className="space-y-6">
              {/* Go Backend Runtime Strip */}
              <section className="glass-panel rounded-2xl grid grid-cols-2 lg:grid-cols-4 divide-y lg:divide-y-0 lg:divide-x divide-slate-900/10">
                <div className="p-5">
                  <p className="text-xs text-slate-500">{tr('服务端版本与运行时', 'Server & Runtime')}</p>
                  <p className="mt-1.5 font-mono text-sm font-semibold text-slate-900">
                    Jumai v{systemStatus.version} · {systemStatus.goVersion}
                  </p>
                </div>
                <div className="p-5">
                  <p className="text-xs text-slate-500">{tr('持久化数据库引擎', 'Storage Engine')}</p>
                  <p className="mt-1.5 font-mono text-sm font-semibold text-emerald-700">
                    {systemStatus.storageEngine}
                  </p>
                </div>
                <div className="p-5">
                  <p className="text-xs text-slate-500">{tr('进程运行时长', 'Uptime')}</p>
                  <p className="mt-1.5 font-mono text-sm font-semibold text-slate-900">
                    {Math.max(1, Math.floor(systemStatus.uptimeSeconds / 60))}{' '}
                    {tr('分钟', 'min')} ({tr('启动于', 'since')} {systemStatus.startedAt})
                  </p>
                </div>
                <div className="p-5">
                  <p className="text-xs text-slate-500">{tr('数据库文件路径', 'Database Path')}</p>
                  <p
                    title={systemStatus.databasePath}
                    className="mt-1.5 font-mono text-xs text-slate-700 truncate"
                  >
                    {systemStatus.databasePath}
                  </p>
                </div>
              </section>

              <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
                {/* Health Checks & Scheduled Tasks */}
                <div className="lg:col-span-7 space-y-6">
                  <section className="glass-panel rounded-2xl p-6 space-y-4">
                    {(() => {
                      const errCnt = systemStatus.healthChecks.filter(
                        (h) => h.severity === 'error'
                      ).length;
                      const warnCnt = systemStatus.healthChecks.filter(
                        (h) => h.severity === 'warning'
                      ).length;
                      const okCnt = systemStatus.healthChecks.filter(
                        (h) => h.severity === 'ok'
                      ).length;
                      return (
                        <div className="flex flex-wrap items-center justify-between gap-2.5">
                          <div className="flex flex-wrap items-center gap-2">
                            <Activity className="h-4 w-4 text-sky-600" />
                            <h3 className="text-base font-semibold text-slate-900">
                              系统健康诊断
                            </h3>
                            {errCnt > 0 && (
                              <span className="rounded-full border border-rose-500/25 bg-rose-500/10 px-2 py-0.5 font-mono text-[11px] font-medium text-rose-700">
                                异常 {errCnt}
                              </span>
                            )}
                            {warnCnt > 0 && (
                              <span className="rounded-full border border-amber-500/25 bg-amber-500/10 px-2 py-0.5 font-mono text-[11px] font-medium text-amber-700">
                                告警 {warnCnt}
                              </span>
                            )}
                            {okCnt > 0 && (
                              <span className="rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2 py-0.5 font-mono text-[11px] font-medium text-emerald-700">
                                健康 {okCnt}
                              </span>
                            )}
                          </div>
                          {canEdit && (
                            <button
                              type="button"
                              disabled={probingHealth}
                              onClick={() => void handleRunLiveHealthCheck()}
                              className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
                            >
                              <RefreshCw
                                className={`h-3.5 w-3.5 ${
                                  probingHealth ? 'animate-spin' : ''
                                }`}
                              />
                              {probingHealth ? '实时探测中...' : '实时连通性检测'}
                            </button>
                          )}
                        </div>
                      );
                    })()}

                    {lastHealthReport && (
                      <div className="rounded-xl border border-sky-500/20 bg-sky-500/[0.06] px-3.5 py-2.5 space-y-2 text-xs">
                        <div className="flex flex-wrap items-center justify-between gap-2 text-slate-700">
                          <span className="font-medium text-slate-900">
                            最近实时探测：在线{' '}
                            <span className="font-mono font-semibold text-emerald-700">
                              {lastHealthReport.onlineCount}/{lastHealthReport.totalProbed}
                            </span>{' '}
                            项活跃组件
                            {lastHealthReport.offlineCount > 0 && (
                              <span className="ml-1.5 font-mono font-semibold text-rose-600">
                                （离线 {lastHealthReport.offlineCount}）
                              </span>
                            )}
                          </span>
                          <span className="font-mono text-[11px] text-slate-500">
                            耗时 {lastHealthReport.durationMs} ms · {lastHealthReport.checkedAt}
                          </span>
                        </div>
                        {lastHealthReport.probes.length > 0 && (
                          <div className="flex flex-wrap gap-1.5">
                            {lastHealthReport.probes.map((p) => (
                              <span
                                key={`${p.category}-${p.id}`}
                                title={p.detail || p.name}
                                className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 font-mono text-[10px] ${
                                  p.status === 'skipped'
                                    ? 'border-slate-900/10 bg-slate-900/[0.03] text-slate-500'
                                    : p.ok
                                      ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-800'
                                      : 'border-rose-500/25 bg-rose-500/10 text-rose-800'
                                }`}
                              >
                                <span className="truncate max-w-[160px]">{p.name}</span>
                                {p.status === 'skipped' ? (
                                  <span>已停用</span>
                                ) : typeof p.latencyMs === 'number' && p.latencyMs > 0 ? (
                                  <span>{p.latencyMs}ms</span>
                                ) : (
                                  <span>{p.ok ? '正常' : '异常'}</span>
                                )}
                              </span>
                            ))}
                          </div>
                        )}
                      </div>
                    )}

                    <div className="space-y-2.5">
                      {systemStatus.healthChecks.map((hc) => (
                        <div
                          key={hc.id}
                          className={`flex items-start justify-between gap-3 rounded-xl border p-3.5 text-xs ${
                            hc.severity === 'ok'
                              ? 'border-emerald-200 bg-emerald-50/70 dark:border-emerald-500/30 dark:bg-emerald-500/12 text-emerald-900'
                              : hc.severity === 'error'
                                ? 'border-rose-200 bg-rose-50/80 dark:border-rose-500/30 dark:bg-rose-500/12 text-rose-900'
                                : 'border-amber-200 bg-amber-50/80 dark:border-amber-500/30 dark:bg-amber-500/12 text-amber-900'
                          }`}
                        >
                          <div className="flex items-start gap-2.5 min-w-0">
                            {hc.severity === 'ok' ? (
                              <CheckCircle2 className="h-4 w-4 text-emerald-600 shrink-0 mt-0.5" />
                            ) : hc.severity === 'error' ? (
                              <AlertTriangle className="h-4 w-4 text-rose-600 shrink-0 mt-0.5" />
                            ) : (
                              <AlertTriangle className="h-4 w-4 text-amber-600 shrink-0 mt-0.5" />
                            )}
                            <div className="space-y-1 min-w-0">
                              <div className="leading-relaxed break-words">
                                <span className="font-semibold">
                                  [{localizeText(hc.source)}]
                                </span>{' '}
                                <span>{localizeText(hc.message)}</span>
                              </div>
                              {(hc.target || hc.liveProbed || hc.latencyMs || hc.checkedAt) && (
                                <div className="flex flex-wrap items-center gap-1.5 text-[10px] font-mono opacity-80">
                                  {hc.target && (
                                    <span className="rounded bg-black/[0.05] dark:bg-white/[0.08] px-1.5 py-0.5 truncate max-w-[240px]">
                                      {hc.target}
                                    </span>
                                  )}
                                  {typeof hc.latencyMs === 'number' && hc.latencyMs > 0 && (
                                    <span className="rounded bg-black/[0.05] dark:bg-white/[0.08] px-1.5 py-0.5">
                                      {hc.latencyMs} ms
                                    </span>
                                  )}
                                  {hc.liveProbed && (
                                    <span className="rounded bg-black/[0.05] dark:bg-white/[0.08] px-1.5 py-0.5">
                                      实时探测
                                    </span>
                                  )}
                                  {hc.checkedAt && (
                                    <span>{hc.checkedAt}</span>
                                  )}
                                </div>
                              )}
                            </div>
                          </div>
                          {hc.action && (
                            <button
                              type="button"
                              onClick={() => {
                                if (hc.action?.startsWith('activity:')) {
                                  onNavigateActivity?.();
                                  return;
                                }
                                const target = hc.action?.split(':')[1] as
                                  | SettingsTab
                                  | undefined;
                                if (
                                  target &&
                                  SETTINGS_TAB_ORDER.includes(target)
                                ) {
                                  handleSelectTab(target);
                                }
                              }}
                              className="font-semibold text-sky-700 hover:underline whitespace-nowrap shrink-0"
                            >
                              前往处理 →
                            </button>
                          )}
                        </div>
                      ))}
                    </div>
                  </section>

                  <section className="glass-panel rounded-2xl p-6 space-y-4">
                    <div>
                      <h3 className="text-base font-semibold text-slate-900">
                        Go 后台定时任务调度器
                      </h3>
                      <p className="mt-0.5 text-xs text-slate-500">
                        各后台任务按配置周期由 Go 调度器自动触发执行，修改分钟数后即时唤醒重排期，无需重启服务
                      </p>
                    </div>
                    <div className="divide-y divide-slate-900/10">
                      {systemStatus.scheduledTasks.map((task) => {
                        const isRunning =
                          task.running || runningTaskId === task.id;
                        const draftVal =
                          taskIntervalDrafts[task.id] ?? task.intervalMinutes;
                        const isDirty =
                          Number(draftVal) !== task.intervalMinutes;
                        const isSavingThis = savingTaskId === task.id;

                        const isRssTask = task.id === 'task-rss-sync';
                        const rssRep = isRssTask ? rssSync?.lastReport : undefined;
                        const rssSeenCount = isRssTask
                          ? rssSync?.seenItemsCount ?? 0
                          : 0;
                        const taskBusy =
                          isRunning ||
                          (isRssTask && resettingRss) ||
                          (task.id === 'task-health-check' && probingHealth);

                        return (
                          <div
                            key={task.id}
                            className="py-3.5 first:pt-0 space-y-2.5"
                          >
                            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                              <div className="space-y-1 min-w-0">
                                <div className="flex flex-wrap items-center gap-2">
                                  <span className="text-sm font-semibold text-slate-900">
                                    {localizeText(task.name)}
                                  </span>
                                  <span className="font-mono text-xs text-slate-500">
                                    {tr(`每 ${task.intervalMinutes} 分钟`, `Every ${task.intervalMinutes} min`)}
                                  </span>
                                  {taskBusy && (
                                    <span className="inline-flex items-center gap-1 rounded-full border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 text-[10px] font-medium text-sky-700">
                                      <Loader2 className="h-2.5 w-2.5 animate-spin" />
                                      {tr('执行中', 'Running')}
                                    </span>
                                  )}
                                </div>
                                <p className="text-xs text-slate-500">
                                  {localizeText(task.description)}
                                </p>
                                <p className="text-[11px] font-mono text-slate-600">
                                  {tr('上次运行：', 'Last run: ')}{localizeText(task.lastRunAt)} · {localizeText(task.lastResult)}
                                </p>
                              </div>
                              {canEdit && (
                                <div className="flex flex-wrap items-center gap-2 shrink-0">
                                  <div className="inline-flex items-center gap-1.5 text-xs text-slate-500">
                                    <span>周期</span>
                                    <input
                                      type="number"
                                      min={1}
                                      max={10080}
                                      aria-label={`${task.name}周期分钟`}
                                      disabled={isSavingThis}
                                      value={draftVal}
                                      onChange={(e) =>
                                        setTaskIntervalDrafts((prev) => ({
                                          ...prev,
                                          [task.id]: Number(e.target.value),
                                        }))
                                      }
                                      onKeyDown={(e) => {
                                        if (e.key === 'Enter') {
                                          e.preventDefault();
                                          void handleSaveTaskInterval(
                                            task.id,
                                            task.name,
                                            task.intervalMinutes
                                          );
                                        }
                                      }}
                                      onBlur={() => {
                                        if (isDirty) {
                                          void handleSaveTaskInterval(
                                            task.id,
                                            task.name,
                                            task.intervalMinutes
                                          );
                                        }
                                      }}
                                      style={{ width: '4.25rem' }}
                                      className="glass-control rounded-lg px-2 py-1 font-mono text-xs text-slate-900"
                                    />
                                    <span>分</span>
                                  </div>
                                  {isRssTask && (rssSeenCount > 0 || rssRep) && (
                                    <button
                                      type="button"
                                      disabled={taskBusy}
                                      title="清空 HTTP ETag/Last-Modified 游标与已读指纹缓存，并立即全量重扫 RSS 订阅流"
                                      onClick={handleResetAndResyncRss}
                                      className="glass-control inline-flex items-center gap-1 rounded-full px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-white dark:hover:bg-white/[0.08] hover:text-slate-900 shrink-0 disabled:opacity-50"
                                    >
                                      <RefreshCw
                                        className={`h-3 w-3 ${
                                          resettingRss ? 'animate-spin' : ''
                                        }`}
                                      />
                                      重置游标重扫
                                    </button>
                                  )}
                                  <button
                                    type="button"
                                    disabled={taskBusy}
                                    onClick={async () => {
                                      setRunningTaskId(task.id);
                                      try {
                                        if (task.id === 'task-health-check') {
                                          await handleRunLiveHealthCheck();
                                        } else {
                                          await onRunTask(task.id);
                                        }
                                      } finally {
                                        setRunningTaskId(null);
                                      }
                                    }}
                                    className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] shrink-0 disabled:opacity-50"
                                  >
                                    {taskBusy ? (
                                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                                    ) : (
                                      <Play className="h-3.5 w-3.5" />
                                    )}
                                    {taskBusy ? '执行中...' : '立即执行'}
                                  </button>
                                </div>
                              )}
                            </div>

                            {isRssTask && (rssRep || rssSeenCount > 0) && (
                              <div className="rounded-xl border border-slate-900/10 bg-slate-900/[0.02] dark:bg-white/[0.03] px-3.5 py-2.5 space-y-2">
                                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-slate-600">
                                  {rssRep && (
                                    <>
                                      <span>
                                        在线源{' '}
                                        <strong className="text-emerald-700">
                                          {rssRep.succeededIndexers}/
                                          {rssRep.enabledRssIndexers}
                                        </strong>
                                        {rssRep.notModifiedIndexers > 0 &&
                                          ` (304未变 ${rssRep.notModifiedIndexers})`}
                                      </span>
                                      <span>
                                        新增条目{' '}
                                        <strong className="text-sky-700">
                                          {rssRep.incrementalNewItems}
                                        </strong>
                                        {rssRep.skippedSeenItems > 0 &&
                                          ` · 跳过已读 ${rssRep.skippedSeenItems}`}
                                      </span>
                                      <span>
                                        自动抓取{' '}
                                        <strong className="text-slate-900">
                                          {rssRep.grabbedMissingCount +
                                            rssRep.grabbedUpgradeCount}
                                        </strong>
                                        {rssRep.grabbedUpgradeCount > 0 &&
                                          ` (含洗版 ${rssRep.grabbedUpgradeCount})`}
                                      </span>
                                      {typeof rssRep.deferredRetryItems ===
                                        'number' &&
                                        rssRep.deferredRetryItems > 0 && (
                                          <span className="text-amber-700">
                                            待重试 {rssRep.deferredRetryItems}
                                          </span>
                                        )}
                                    </>
                                  )}
                                  <span>指纹水位 {rssSeenCount} 条</span>
                                  {rssRep && (
                                    <span className="text-slate-400">
                                      {rssRep.durationMs} ms
                                    </span>
                                  )}
                                </div>

                                {rssRep?.skippedDownloaderReason && (
                                  <p className="text-[11px] text-amber-700">
                                    已保留命中条目供下载器恢复后自动重试：{
                                      rssRep.skippedDownloaderReason
                                    }
                                  </p>
                                )}

                                {rssRep?.grabbedItems &&
                                  rssRep.grabbedItems.length > 0 && (
                                    <div className="flex flex-wrap items-center gap-1.5">
                                      {rssRep.grabbedItems
                                        .slice(0, 6)
                                        .map((g) => (
                                          <span
                                            key={`${g.episodeId}-${g.releaseTitle}`}
                                            title={`${g.releaseTitle} → ${g.downloadClient}`}
                                            className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 font-mono text-[10px] ${
                                              g.isUpgrade
                                                ? 'border-indigo-500/25 bg-indigo-500/10 text-indigo-800'
                                                : 'border-emerald-500/25 bg-emerald-500/10 text-emerald-800'
                                            }`}
                                          >
                                            <span>
                                              {g.seriesTitle} {g.episodeCode}
                                            </span>
                                            <span>· {g.quality}</span>
                                            {g.isUpgrade && <span>洗版</span>}
                                          </span>
                                        ))}
                                      {rssRep.grabbedItems.length > 6 && (
                                        <span className="font-mono text-[10px] text-slate-500">
                                          +{rssRep.grabbedItems.length - 6} 集
                                        </span>
                                      )}
                                    </div>
                                  )}
                              </div>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  </section>
                </div>

                {/* Automation Parameters & JSON Backup/Restore */}
                <div className="lg:col-span-5 space-y-6">
                  <form
                    onSubmit={(e) => {
                      e.preventDefault();
                      onSaveAutomation(autoDraft);
                    }}
                    className="glass-panel rounded-2xl p-6 space-y-4"
                  >
                    <div>
                      <h3 className="text-base font-semibold text-slate-900">
                        自动化抓取与入库参数
                      </h3>
                      <p className="mt-0.5 text-xs text-slate-500">
                        Go 后台调度器每 2.5 秒通过原生 RPC 轮询在线下载器并经 SSE 推送真实进度
                      </p>
                    </div>
                    <div className="space-y-1">
                      <label className="flex items-center justify-between gap-3 text-xs text-slate-700 cursor-pointer">
                        <span>下载进度达 100% 后自动硬链接 / 移动重命名入库</span>
                        <input
                          type="checkbox"
                          disabled={!canEdit}
                          checked={autoDraft.autoImportCompleted}
                          onChange={(e) =>
                            setAutoDraft({
                              ...autoDraft,
                              autoImportCompleted: e.target.checked,
                            })
                          }
                          className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                        />
                      </label>
                      <p className="text-[11px] text-slate-500">
                        自动入库时是否保留或移除下载原文件，默认遵循各下载客户端配置的「入库后移除下载原文件」策略。
                      </p>
                    </div>
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-1">
                      <label className="block text-xs">
                        <span className="text-slate-600">
                          RSS 轮询周期（分钟）
                        </span>
                        <input
                          type="number"
                          min={1}
                          max={10080}
                          disabled={!canEdit}
                          value={autoDraft.rssSyncIntervalMinutes}
                          onChange={(e) =>
                            setAutoDraft({
                              ...autoDraft,
                              rssSyncIntervalMinutes: Number(e.target.value),
                            })
                          }
                          className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                        />
                      </label>
                      <label className="block text-xs">
                        <span className="text-slate-600">
                          健康巡检周期（分钟）
                        </span>
                        <input
                          type="number"
                          min={1}
                          max={10080}
                          disabled={!canEdit}
                          value={autoDraft.healthCheckIntervalMinutes ?? 30}
                          onChange={(e) =>
                            setAutoDraft({
                              ...autoDraft,
                              healthCheckIntervalMinutes: Number(
                                e.target.value
                              ),
                            })
                          }
                          className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                        />
                      </label>
                      <label className="block text-xs sm:col-span-2">
                        <span className="text-slate-600">
                          Torrent 最低做种阈值
                        </span>
                        <input
                          type="number"
                          min={1}
                          disabled={!canEdit}
                          value={autoDraft.minSeeders}
                          onChange={(e) =>
                            setAutoDraft({
                              ...autoDraft,
                              minSeeders: Number(e.target.value),
                            })
                          }
                          className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                        />
                      </label>
                    </div>
                    {canEdit && (
                      <div className="flex justify-end pt-2">
                        <button
                          type="submit"
                          className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white"
                        >
                          <Save className="h-3.5 w-3.5" />
                          保存自动化参数
                        </button>
                      </div>
                    )}
                  </form>

                  {isAdmin && (
                    <section className="glass-panel rounded-2xl p-6 space-y-4">
                      <div>
                        <h3 className="text-base font-semibold text-slate-900">
                          媒体库快照备份与恢复
                        </h3>
                        <p className="mt-1 text-xs text-slate-500 leading-relaxed">
                          导出包含全部剧集、画质方案、索引器、下载节点与历史记录的完整 JSON 快照，用于跨机器迁移或容灾恢复。
                        </p>
                      </div>
                      <div className="flex flex-wrap items-center gap-3">
                        <button
                          type="button"
                          onClick={onExportBackup}
                          className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white"
                        >
                          <Download className="h-3.5 w-3.5" />
                          导出 JSON 备份
                        </button>
                        <input
                          ref={fileInputRef}
                          type="file"
                          accept="application/json"
                          onChange={handleFileRestore}
                          className="hidden"
                        />
                        <button
                          type="button"
                          onClick={() => fileInputRef.current?.click()}
                          className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
                        >
                          <Upload className="h-3.5 w-3.5" />
                          从备份文件恢复
                        </button>
                      </div>
                    </section>
                  )}
                </div>
              </div>
            </div>
  );
}
