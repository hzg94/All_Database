import { useCallback, useEffect, useMemo, useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  Archive,
  ArrowUp,
  CheckCircle2,
  CheckSquare,
  FileText,
  FolderMinus,
  Layers,
  Loader2,
  RefreshCw,
  Search,
  Sparkles,
  Square,
  Trash2,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import type {
  BootstrapPayload,
  FolderCleanupActionType,
  FolderCleanupItem,
  FolderCleanupResult,
} from '@/types';

interface FolderCleanupModalProps {
  title?: string;
  paths?: string[];
  defaultMaxDepth?: number;
  defaultArchiveDir?: string;
  onClose: () => void;
  onCompleted: (payload: {
    result: FolderCleanupResult;
    summary: string;
    bootstrap?: BootstrapPayload;
  }) => void;
}

type ActionFilter = 'all' | FolderCleanupActionType;

function clampDepth(v?: number): number {
  if (!v || !Number.isFinite(v) || v <= 0) return 5;
  return Math.min(5, Math.max(1, Math.round(v)));
}

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  if (bytes >= 1024 * 1024 * 1024) {
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
  }
  if (bytes >= 1024 * 1024) {
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }
  if (bytes >= 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  return `${bytes} B`;
}

export function FolderCleanupModal({
  title = '自底向上自动清理多余文件夹',
  paths,
  defaultMaxDepth = 5,
  defaultArchiveDir = 'archiver',
  onClose,
  onCompleted,
}: FolderCleanupModalProps) {
  const [maxDepth, setMaxDepth] = useState<number>(() =>
    clampDepth(defaultMaxDepth)
  );
  const [archiveDir, setArchiveDir] = useState<string>(
    (defaultArchiveDir || 'archiver').trim() || 'archiver'
  );
  const [loading, setLoading] = useState(true);
  const [executing, setExecuting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [preview, setPreview] = useState<FolderCleanupResult | null>(null);
  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [actionFilter, setActionFilter] = useState<ActionFilter>('all');
  const [query, setQuery] = useState('');

  const loadPreview = useCallback(
    async (depthArg: number, archiveArg: string) => {
      setLoading(true);
      setError(null);
      try {
        const cleanArch = archiveArg.trim() || 'archiver';
        const res = await api.cleanRedundantFolders({
          paths: paths && paths.length > 0 ? paths : undefined,
          maxDepth: clampDepth(depthArg),
          archiveDir: cleanArch,
          dryRun: true,
        });
        const items = Array.isArray(res.result.items) ? res.result.items : [];
        setPreview({
          ...res.result,
          items,
          scannedRoots: Array.isArray(res.result.scannedRoots)
            ? res.result.scannedRoots
            : [],
          warnings: Array.isArray(res.result.warnings)
            ? res.result.warnings
            : [],
        });
        setSelectedPaths(items.map((it) => it.path));
      } catch (err) {
        setError(err instanceof Error ? err.message : '扫描冗余目录预览失败');
      } finally {
        setLoading(false);
      }
    },
    [paths]
  );

  useEffect(() => {
    void loadPreview(maxDepth, archiveDir);
    // Initial scan on open
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Intercept Escape so closing this modal does not close FileManagerModal underneath
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        if (!executing) {
          onClose();
        }
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [executing, onClose]);

  const items: FolderCleanupItem[] = preview?.items ?? [];

  const filteredItems = useMemo(() => {
    const q = query.trim().toLowerCase();
    return items.filter((it) => {
      if (actionFilter !== 'all' && it.action !== actionFilter) {
        return false;
      }
      if (!q) return true;
      return (
        it.relPath.toLowerCase().includes(q) ||
        it.path.toLowerCase().includes(q) ||
        (it.targetPath ?? '').toLowerCase().includes(q) ||
        (it.sampleFiles ?? []).some((f) => f.toLowerCase().includes(q))
      );
    });
  }, [actionFilter, items, query]);

  const archiveItemsCount = useMemo(
    () => items.filter((it) => it.action === 'archive').length,
    [items]
  );
  const removeItemsCount = useMemo(
    () => items.filter((it) => it.action === 'remove').length,
    [items]
  );

  const allFilteredSelected =
    filteredItems.length > 0 &&
    filteredItems.every((it) => selectedPaths.includes(it.path));

  const toggleSelect = (p: string) => {
    setSelectedPaths((prev) =>
      prev.includes(p) ? prev.filter((x) => x !== p) : [...prev, p]
    );
  };

  const toggleSelectAllFiltered = () => {
    const targetPaths = filteredItems.map((it) => it.path);
    if (allFilteredSelected) {
      setSelectedPaths((prev) => prev.filter((p) => !targetPaths.includes(p)));
    } else {
      setSelectedPaths((prev) => Array.from(new Set([...prev, ...targetPaths])));
    }
  };

  const handleExecute = async () => {
    if (selectedPaths.length === 0 || executing) return;
    setExecuting(true);
    setError(null);
    try {
      const cleanArch = archiveDir.trim() || 'archiver';
      const res = await api.cleanRedundantFolders({
        paths: paths && paths.length > 0 ? paths : undefined,
        maxDepth: clampDepth(maxDepth),
        archiveDir: cleanArch,
        dryRun: false,
        itemPaths: selectedPaths,
      });
      onCompleted({
        result: res.result,
        summary: res.summary,
        bootstrap: res.bootstrap,
      });
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '执行目录清理失败');
      setExecuting(false);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      style={{ zIndex: 70 }}
      className="fixed inset-0 z-[70] flex items-center justify-center p-4 sm:p-6"
    >
      <motion.div
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        exit={{ opacity: 0 }}
        onClick={() => {
          if (!executing) onClose();
        }}
        className="fixed inset-0 bg-slate-950/45 backdrop-blur-sm"
      />

      <motion.div
        initial={{ opacity: 0, y: 20, scale: 0.965 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 14, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 390, damping: 32 }}
        className="glass-modal relative z-10 flex max-h-[88vh] w-full max-w-4xl flex-col overflow-hidden rounded-3xl"
      >
        {/* Header */}
        <div className="flex items-start justify-between gap-4 border-b border-slate-900/10 px-6 py-5">
          <div className="flex items-start gap-3 min-w-0">
            <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-2xl border border-amber-500/25 bg-amber-500/12 text-amber-600">
              <FolderMinus className="h-5 w-5" />
            </div>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-lg font-bold tracking-tight text-slate-900 truncate">
                  {title}
                </h2>
                <span className="inline-flex items-center gap-1 rounded-full border border-sky-500/25 bg-sky-500/10 px-2.5 py-0.5 font-mono text-[11px] font-semibold text-sky-700">
                  <ArrowUp className="h-3 w-3" />
                  L{maxDepth} → L1 自底向上
                </span>
              </div>
              <p className="mt-0.5 text-xs text-slate-500">
                从最底层向上逐级扫描（最高 5 个层级）：无视频但有其他文件的目录自动移入{' '}
                <code className="font-mono text-slate-700">
                  {archiveDir.trim() || 'archiver'}
                </code>{' '}
                下保留层级，完全空白的文件夹直接移除
              </p>
            </div>
          </div>

          <button
            type="button"
            disabled={executing}
            onClick={onClose}
            aria-label="关闭目录清理弹窗"
            className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors disabled:opacity-40"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Scan Parameters & Stats Bar */}
        <div className="border-b border-slate-900/10 bg-slate-900/[0.02] px-6 py-3.5 space-y-3 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-2">
              <span className="glass-control inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-slate-700">
                <Layers className="h-3.5 w-3.5 text-sky-600" />
                <span>已巡检子目录</span>
                <span className="font-mono font-semibold text-slate-900">
                  {preview?.scannedDirs ?? 0}
                </span>
              </span>

              <span className="glass-control inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-amber-800">
                <Archive className="h-3.5 w-3.5 text-amber-600" />
                <span>移入 {preview?.archiveDir || archiveDir || 'archiver'}</span>
                <span className="font-mono font-semibold">
                  {archiveItemsCount}
                </span>
                {(preview?.archivedFiles ?? 0) > 0 && (
                  <span className="text-[11px] text-slate-500">
                    ({preview?.archivedFiles} 个文件 ·{' '}
                    {formatBytes(preview?.reclaimedBytes)})
                  </span>
                )}
              </span>

              <span className="glass-control inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-rose-700">
                <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                <span>移除空目录</span>
                <span className="font-mono font-semibold">
                  {removeItemsCount}
                </span>
              </span>
            </div>

            <button
              type="button"
              disabled={loading || executing}
              onClick={() => void loadPreview(maxDepth, archiveDir)}
              className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
            >
              <RefreshCw
                className={`h-3.5 w-3.5 ${
                  loading ? 'animate-spin text-sky-600' : ''
                }`}
              />
              重新扫描预览
            </button>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 pt-0.5">
            <div className="flex flex-wrap items-center gap-3">
              <div className="flex items-center gap-1.5">
                <span className="text-slate-600">最高扫描层级：</span>
                <div className="glass-control inline-flex items-center gap-0.5 rounded-xl p-0.5">
                  {[1, 2, 3, 4, 5].map((d) => {
                    const active = maxDepth === d;
                    return (
                      <button
                        key={d}
                        type="button"
                        disabled={loading || executing}
                        onClick={() => {
                          setMaxDepth(d);
                          void loadPreview(d, archiveDir);
                        }}
                        className={`rounded-lg px-2.5 py-1 font-mono text-[11px] transition-colors ${
                          active
                            ? 'bg-sky-500/15 text-sky-700 font-semibold'
                            : 'text-slate-600 hover:text-slate-900'
                        }`}
                      >
                        {d} 层
                      </button>
                    );
                  })}
                </div>
              </div>

              <label className="inline-flex items-center gap-1.5">
                <span className="text-slate-600 shrink-0">归档目标目录：</span>
                <input
                  type="text"
                  disabled={executing}
                  value={archiveDir}
                  onChange={(e) => setArchiveDir(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      void loadPreview(maxDepth, archiveDir);
                    }
                  }}
                  placeholder="archiver"
                  className="glass-control w-40 rounded-xl px-2.5 py-1 font-mono text-xs text-slate-900"
                />
              </label>
            </div>

            {paths && paths.length > 0 && (
              <div className="flex items-center gap-1.5 text-[11px] text-slate-500 min-w-0">
                <span className="shrink-0">指定范围：</span>
                <code className="font-mono text-slate-800 truncate max-w-[260px]">
                  {paths.join(', ')}
                </code>
              </div>
            )}
          </div>
        </div>

        {/* Filter & Bulk Select Toolbar */}
        {!loading && items.length > 0 && (
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-900/10 px-6 py-2.5 text-xs">
            <div className="flex flex-wrap items-center gap-3">
              <button
                type="button"
                onClick={toggleSelectAllFiltered}
                className="inline-flex items-center gap-1.5 font-medium text-slate-700 hover:text-sky-700 transition-colors"
              >
                {allFilteredSelected ? (
                  <CheckSquare className="h-4 w-4 text-sky-600" />
                ) : (
                  <Square className="h-4 w-4 text-slate-400" />
                )}
                <span>
                  全选 ({selectedPaths.length} / {items.length})
                </span>
              </button>

              <div className="glass-control inline-flex items-center gap-0.5 rounded-xl p-0.5 text-[11px]">
                {(
                  [
                    ['all', `全部 (${items.length})`],
                    ['archive', `移入 archiver (${archiveItemsCount})`],
                    ['remove', `移除空目录 (${removeItemsCount})`],
                  ] as const
                ).map(([key, label]) => (
                  <button
                    key={key}
                    type="button"
                    onClick={() => setActionFilter(key)}
                    className={`rounded-lg px-2.5 py-0.5 font-medium transition-colors ${
                      actionFilter === key
                        ? 'bg-sky-500/15 text-sky-700 font-semibold'
                        : 'text-slate-500 hover:text-slate-900'
                    }`}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>

            <div className="relative w-full sm:w-60">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="筛选目录或附属文件名..."
                className="glass-control w-full rounded-xl py-1.5 pl-8 pr-3 text-xs text-slate-900 placeholder:text-slate-400"
              />
            </div>
          </div>
        )}

        {/* Body */}
        <div className="flex-1 overflow-y-auto px-6 py-4 space-y-3">
          {error && (
            <div className="flex items-center gap-2 rounded-2xl border border-rose-300/60 bg-rose-50/90 dark:border-rose-500/30 dark:bg-rose-500/15 px-4 py-3 text-xs text-rose-800">
              <AlertTriangle className="h-4 w-4 shrink-0 text-rose-600" />
              <span>{error}</span>
            </div>
          )}

          {preview?.warnings && preview.warnings.length > 0 && (
            <div className="rounded-2xl border border-amber-500/25 bg-amber-500/10 px-4 py-2.5 space-y-1 text-xs text-amber-800">
              {preview.warnings.map((w, idx) => (
                <div key={idx} className="flex items-center gap-2">
                  <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-600" />
                  <span>{w}</span>
                </div>
              ))}
            </div>
          )}

          {loading ? (
            <div className="flex flex-col items-center justify-center py-16 text-slate-500 gap-2.5">
              <Loader2 className="h-6 w-6 animate-spin text-sky-600" />
              <p className="text-xs">
                正在自底向上（最高 {maxDepth} 层）扫描存储目录与视频/附属文件分布...
              </p>
            </div>
          ) : (preview?.scannedRoots.length ?? 0) === 0 ? (
            <div className="flex flex-col items-center justify-center py-16 text-center space-y-2">
              <FolderMinus className="h-8 w-8 text-slate-300" />
              <p className="text-sm font-semibold text-slate-900">
                当前没有可扫描的本地可写存储根目录
              </p>
              <p className="text-xs text-slate-500 max-w-md">
                请先在「系统设置 → 媒体命名与存储」挂载本地可读写存储根目录，或从独立文件管理器进入目标文件夹执行清理。
              </p>
            </div>
          ) : items.length === 0 ? (
            <div className="flex flex-col items-center justify-center py-16 text-center space-y-2.5">
              <div className="flex h-12 w-12 items-center justify-center rounded-2xl bg-emerald-500/12 text-emerald-600">
                <CheckCircle2 className="h-6 w-6" />
              </div>
              <p className="text-sm font-semibold text-slate-900">
                目录结构整洁，未发现空文件夹或无视频冗余目录
              </p>
              <p className="text-xs text-slate-500 max-w-md">
                已从底层向上完成 {preview?.scannedDirs ?? 0} 个子目录巡检（最高{' '}
                {preview?.maxDepth ?? maxDepth} 层），所有保留目录均含有视频文件或受系统保护。
              </p>
            </div>
          ) : filteredItems.length === 0 ? (
            <div className="py-12 text-center text-xs text-slate-500">
              当前筛选条件下无匹配目录
            </div>
          ) : (
            filteredItems.map((item) => {
              const checked = selectedPaths.includes(item.path);
              const isArchive = item.action === 'archive';

              return (
                <div
                  key={item.path}
                  onClick={() => toggleSelect(item.path)}
                  className={`rounded-2xl border p-3.5 transition-all cursor-pointer ${
                    checked
                      ? 'border-sky-500/35 bg-sky-500/[0.04] dark:bg-sky-500/[0.08] shadow-sm'
                      : 'border-slate-900/10 bg-white/55 dark:bg-white/[0.03] hover:border-slate-900/20'
                  }`}
                >
                  <div className="flex flex-wrap items-start justify-between gap-2.5">
                    <div className="flex items-center gap-2 min-w-0 flex-1">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          toggleSelect(item.path);
                        }}
                        className="text-slate-500 hover:text-sky-600 shrink-0"
                      >
                        {checked ? (
                          <CheckSquare className="h-4 w-4 text-sky-600" />
                        ) : (
                          <Square className="h-4 w-4" />
                        )}
                      </button>

                      <span
                        title={`目录层级第 ${item.depth} 层（自底向上顺序执行）`}
                        className="shrink-0 rounded-md border border-sky-500/25 bg-sky-500/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-sky-700"
                      >
                        L{item.depth}
                      </span>

                      <span
                        title={item.path}
                        className="font-mono text-xs font-semibold text-slate-900 break-all"
                      >
                        {item.relPath}
                      </span>
                    </div>

                    <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                      {isArchive ? (
                        <>
                          <span className="inline-flex items-center gap-1 rounded-md border border-amber-500/30 bg-amber-500/12 px-2 py-0.5 text-[10px] font-semibold text-amber-800">
                            <Archive className="h-3 w-3" />
                            无视频 · 移入 {preview?.archiveDir || 'archiver'}
                          </span>
                          <span className="rounded-md border border-slate-900/10 bg-slate-900/[0.03] px-1.5 py-0.5 font-mono text-[10px] text-slate-700">
                            {item.otherFilesCount ?? 0} 个文件 ·{' '}
                            {formatBytes(item.totalSizeBytes)}
                          </span>
                        </>
                      ) : (
                        <span className="inline-flex items-center gap-1 rounded-md border border-rose-500/25 bg-rose-500/10 px-2 py-0.5 text-[10px] font-semibold text-rose-700">
                          <Trash2 className="h-3 w-3" />
                          空目录 · 直接移除
                        </span>
                      )}
                    </div>
                  </div>

                  {isArchive ? (
                    <div className="mt-2.5 rounded-xl border border-slate-900/8 bg-slate-900/[0.02] px-3 py-2 space-y-1.5 text-[11px]">
                      <div className="flex items-start gap-2 font-mono text-slate-600 break-all">
                        <span className="shrink-0 rounded bg-amber-500/15 px-1.5 py-0.5 font-sans text-[10px] font-semibold text-amber-800">
                          移动至
                        </span>
                        <span className="text-sky-700 font-medium">
                          {item.targetPath}
                        </span>
                      </div>
                      {item.sampleFiles && item.sampleFiles.length > 0 && (
                        <div className="flex flex-wrap items-center gap-1.5 text-slate-500">
                          <FileText className="h-3 w-3 text-slate-400 shrink-0" />
                          <span>包含文件：</span>
                          {item.sampleFiles.map((sf) => (
                            <code
                              key={sf}
                              className="rounded bg-white/80 dark:bg-white/[0.06] border border-slate-900/10 px-1.5 py-0.5 font-mono text-[10px] text-slate-700"
                            >
                              {sf}
                            </code>
                          ))}
                          {(item.otherFilesCount ?? 0) >
                            item.sampleFiles.length && (
                            <span className="font-mono text-[10px] text-slate-400">
                              +
                              {(item.otherFilesCount ?? 0) -
                                item.sampleFiles.length}{' '}
                              个文件
                            </span>
                          )}
                        </div>
                      )}
                    </div>
                  ) : (
                    <p className="mt-1.5 pl-6 text-[11px] text-slate-500">
                      来源根目录：<code className="font-mono">{item.scanRoot}</code> ·
                      无任何视频或附属数据（自动清理 .DS_Store / Thumbs.db 残留后移除）
                    </p>
                  )}
                </div>
              );
            })
          )}
        </div>

        {/* Footer */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-900/10 bg-slate-900/[0.02] px-6 py-4">
          <p className="text-xs text-slate-500">
            自动跳过{' '}
            <code className="font-mono text-slate-700">
              {preview?.archiveDir || archiveDir || 'archiver'}
            </code>{' '}
            自身、含深层视频目录、已绑定分集及下载中任务目录
          </p>

          <div className="flex items-center gap-2.5">
            <button
              type="button"
              disabled={executing}
              onClick={onClose}
              className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-40"
            >
              关闭
            </button>

            {items.length > 0 && (
              <button
                type="button"
                disabled={selectedPaths.length === 0 || executing}
                onClick={() => void handleExecute()}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white disabled:opacity-45 disabled:cursor-not-allowed"
              >
                {executing ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Sparkles className="h-3.5 w-3.5" />
                )}
                {executing
                  ? '正在自底向上清理...'
                  : `立即执行清理 (${selectedPaths.length} 项)`}
              </button>
            )}
          </div>
        </div>
      </motion.div>
    </div>
  );
}
