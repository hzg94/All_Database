import { useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  Bot,
  CheckCircle2,
  ExternalLink,
  Loader2,
  Square,
  X,
} from 'lucide-react';
import type { AIScanJob } from '@/types';
import { useI18n } from '@/i18n/context';

interface BackgroundScanBadgeProps {
  job: AIScanJob;
  onOpenModal: () => void;
  onStop: () => Promise<void>;
  onDismiss: () => Promise<void>;
}

export function BackgroundScanBadge({
  job,
  onOpenModal,
  onStop,
  onDismiss,
}: BackgroundScanBadgeProps) {
  const { tr } = useI18n();
  const [stopping, setStopping] = useState(false);
  const [dismissing, setDismissing] = useState(false);

  const isRunning = job.status === 'running';
  const isStopped = job.status === 'stopped';
  const isFailed = job.status === 'failed';
  const groupsCount = job.preview?.groups?.length ?? 0;
  const identifiedFiles = job.preview?.identifiedFiles ?? 0;
  const pendingConfirm =
    !isRunning && !isFailed && !job.applyResult && groupsCount > 0;

  const pct =
    job.totalCandidates > 0
      ? job.status === 'completed'
        ? 100
        : Math.min(100, Math.round((job.currentIndex / job.totalCandidates) * 100))
      : job.status === 'completed'
        ? 100
        : 0;

  const title = isRunning
    ? job.trigger === 'scheduled'
      ? tr('定时后台扫描中', 'Scheduled AI Scan')
      : tr('后台 AI 扫描中', 'Background AI Scan')
    : isFailed
      ? tr('后台扫描异常', 'Background Scan Failed')
      : isStopped
        ? pendingConfirm
          ? tr('后台扫描已停止 · 可确认入库', 'Scan Stopped · Review Ready')
          : tr('后台扫描已停止', 'Background Scan Stopped')
        : pendingConfirm
          ? tr('后台扫描完成 · 待确认入库', 'Scan Complete · Ready to Import')
          : job.applyResult && job.applyResult.boundFilesCount > 0
            ? tr('后台扫描并入库完成', 'Background Scan Imported')
            : tr('后台扫描完成', 'Background Scan Complete');

  const subtitle = isRunning
    ? job.currentRelPath || job.statusLine
    : isFailed
      ? job.error || job.statusLine
      : job.applyResult &&
          (job.applyResult.createdSeriesCount > 0 ||
            job.applyResult.boundFilesCount > 0)
        ? tr(
            `新增 ${job.applyResult.createdSeriesCount} 部、关联 ${job.applyResult.updatedSeriesCount} 部 · 绑定 ${job.applyResult.boundFilesCount} 个文件`,
            `Added ${job.applyResult.createdSeriesCount}, linked ${job.applyResult.updatedSeriesCount} · ${job.applyResult.boundFilesCount} files bound`
          )
        : groupsCount > 0
          ? tr(
              `已识别 ${groupsCount} 部影视（${identifiedFiles} 个文件），点击查看并确认入库`,
              `Identified ${groupsCount} titles (${identifiedFiles} files). Review & import.`
            )
          : job.statusLine;

  return (
    <motion.aside
      aria-label={tr('后台扫描任务状态', 'Background AI scan status')}
      initial={{ opacity: 0, y: 18, scale: 0.96 }}
      animate={{ opacity: 1, y: 0, scale: 1 }}
      exit={{ opacity: 0, y: 14, scale: 0.96 }}
      transition={{ type: 'spring', stiffness: 400, damping: 32 }}
      className="glass-modal fixed bottom-5 right-5 z-40 w-[352px] max-w-[calc(100vw-2rem)] rounded-2xl p-3.5 shadow-2xl border border-slate-900/12"
    >
      <div className="flex items-start justify-between gap-2.5">
        <div className="flex items-start gap-2.5 min-w-0">
          <div
            className={`mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-xl border ${
              isRunning
                ? 'border-sky-500/25 bg-sky-500/12 text-sky-600'
                : isFailed
                  ? 'border-rose-500/25 bg-rose-500/12 text-rose-600'
                  : isStopped
                    ? 'border-amber-500/25 bg-amber-500/12 text-amber-600'
                    : 'border-emerald-500/25 bg-emerald-500/12 text-emerald-600'
            }`}
          >
            {isRunning ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : isFailed ? (
              <AlertTriangle className="h-4 w-4" />
            ) : isStopped ? (
              <Bot className="h-4 w-4" />
            ) : (
              <CheckCircle2 className="h-4 w-4" />
            )}
          </div>
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <p className="text-xs font-semibold text-slate-900 truncate">
                {title}
              </p>
              {job.totalCandidates > 0 && (
                <span className="shrink-0 rounded-full border border-sky-500/25 bg-sky-500/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-sky-700">
                  {job.currentIndex}/{job.totalCandidates}
                </span>
              )}
            </div>
            <p
              title={subtitle}
              className={`mt-0.5 text-[11px] truncate ${
                isRunning
                  ? 'font-mono text-slate-600'
                  : isFailed
                    ? 'text-rose-700'
                    : 'text-slate-600'
              }`}
            >
              {subtitle}
            </p>
          </div>
        </div>

        {!isRunning && (
          <button
            type="button"
            disabled={dismissing}
            onClick={() => {
              setDismissing(true);
              void onDismiss().finally(() => setDismissing(false));
            }}
            aria-label={tr('关闭后台扫描状态卡片', 'Dismiss background scan card')}
            className="rounded-lg p-1 text-slate-400 hover:bg-slate-900/[0.06] hover:text-slate-800 shrink-0 transition-colors"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        )}
      </div>

      {(isRunning || job.totalCandidates > 0) && (
        <div className="mt-2.5 space-y-1">
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-slate-900/[0.08] dark:bg-white/[0.1]">
            <motion.div
              initial={false}
              animate={{
                width:
                  isRunning && job.totalCandidates === 0 ? '28%' : `${pct}%`,
              }}
              transition={{ ease: 'easeOut', duration: 0.25 }}
              className={`h-full rounded-full ${
                isRunning
                  ? 'bg-gradient-to-r from-sky-500 to-indigo-500'
                  : isFailed
                    ? 'bg-rose-500'
                    : isStopped
                      ? 'bg-amber-500'
                      : 'bg-emerald-500'
              }`}
            />
          </div>
          {isRunning && (
            <div className="flex items-center justify-between text-[10px] text-slate-500 font-mono">
              <span>
                {groupsCount > 0
                  ? tr(
                      `已识别 ${groupsCount} 部 · ${identifiedFiles} 文件`,
                      `${groupsCount} titles · ${identifiedFiles} files`
                    )
                  : job.phase === 'discovering'
                    ? tr('正在扫描目录...', 'Discovering files...')
                    : job.phase === 'importing'
                      ? tr('正在自动入库...', 'Importing...')
                      : tr('AI 识别队列中...', 'Identifying...')}
              </span>
              {job.totalCandidates > 0 && <span>{pct}%</span>}
            </div>
          )}
        </div>
      )}

      <div className="mt-3 flex items-center justify-end gap-2">
        {isRunning ? (
          <>
            <button
              type="button"
              disabled={stopping}
              onClick={() => {
                setStopping(true);
                void onStop().finally(() => setStopping(false));
              }}
              className="inline-flex items-center gap-1 rounded-full border border-rose-500/30 bg-rose-500/10 px-2.5 py-1 text-[11px] font-medium text-rose-700 hover:bg-rose-500/20 disabled:opacity-50 transition-colors"
            >
              <Square className="h-2.5 w-2.5 fill-current" />
              {stopping ? tr('停止中...', 'Stopping...') : tr('停止', 'Stop')}
            </button>
            <button
              type="button"
              onClick={onOpenModal}
              className="glass-cta inline-flex items-center gap-1 rounded-full px-3 py-1 text-[11px] font-semibold text-white"
            >
              <ExternalLink className="h-3 w-3" />
              {tr('查看详情', 'View Progress')}
            </button>
          </>
        ) : (
          <>
            <button
              type="button"
              disabled={dismissing}
              onClick={() => {
                setDismissing(true);
                void onDismiss().finally(() => setDismissing(false));
              }}
              className="glass-control rounded-full px-3 py-1 text-[11px] font-medium text-slate-600 hover:text-slate-900"
            >
              {tr('清除', 'Dismiss')}
            </button>
            <button
              type="button"
              onClick={onOpenModal}
              className="glass-cta inline-flex items-center gap-1 rounded-full px-3 py-1 text-[11px] font-semibold text-white"
            >
              <ExternalLink className="h-3 w-3" />
              {pendingConfirm
                ? tr('确认入库', 'Review & Import')
                : tr('查看结果', 'View Result')}
            </button>
          </>
        )}
      </div>
    </motion.aside>
  );
}
