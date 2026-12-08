import { useCallback, useEffect, useMemo, useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  CheckSquare,
  FileText,
  FolderSync,
  HardDrive,
  Loader2,
  RefreshCw,
  Search,
  Sparkles,
  Square,
  Subtitles,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import { formatEpisodeCode } from '@/lib/helpers';
import type {
  BootstrapPayload,
  RenameExecutionResult,
  RenamePreviewItem,
} from '@/types';

interface RenamePreviewModalProps {
  title: string;
  seriesIds?: string[];
  seasonNumber?: number;
  onClose: () => void;
  onCompleted: (bootstrap: BootstrapPayload, result: RenameExecutionResult) => void;
}

function splitPathParts(fullPath: string): { dir: string; file: string } {
  const idx = fullPath.lastIndexOf('/');
  if (idx === -1) return { dir: '', file: fullPath };
  return {
    dir: fullPath.slice(0, idx),
    file: fullPath.slice(idx + 1),
  };
}

export function RenamePreviewModal({
  title,
  seriesIds,
  seasonNumber,
  onClose,
  onCompleted,
}: RenamePreviewModalProps) {
  const [scanDisk, setScanDisk] = useState(true);
  const [loading, setLoading] = useState(true);
  const [executing, setExecuting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [items, setItems] = useState<RenamePreviewItem[]>([]);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [query, setQuery] = useState('');

  const loadPreview = useCallback(
    async (withDiskScan: boolean) => {
      setLoading(true);
      setError(null);
      try {
        const res = await api.previewRename({
          seriesIds,
          seasonNumber,
          scanDisk: withDiskScan,
        });
        const list = res.items ?? [];
        setItems(list);
        setSelectedIds(
          list.filter((item) => !item.conflict).map((item) => item.id)
        );
      } catch (err) {
        setError(err instanceof Error ? err.message : '加载重命名预览失败');
      } finally {
        setLoading(false);
      }
    },
    [seriesIds, seasonNumber]
  );

  useEffect(() => {
    loadPreview(scanDisk);
  }, [loadPreview, scanDisk]);

  const filteredItems = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return items;
    return items.filter(
      (it) =>
        it.seriesTitle.toLowerCase().includes(q) ||
        it.episodeTitle.toLowerCase().includes(q) ||
        it.existingPath.toLowerCase().includes(q) ||
        it.newPath.toLowerCase().includes(q) ||
        formatEpisodeCode(it.seasonNumber, it.episodeNumber)
          .toLowerCase()
          .includes(q)
    );
  }, [items, query]);

  const selectableFiltered = useMemo(
    () => filteredItems.filter((it) => !it.conflict),
    [filteredItems]
  );

  const toggleSelect = (id: string) => {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]
    );
  };

  const toggleSelectAll = () => {
    const selectableIds = selectableFiltered.map((x) => x.id);
    const allChecked =
      selectableIds.length > 0 &&
      selectableIds.every((id) => selectedIds.includes(id));
    if (allChecked) {
      setSelectedIds((prev) => prev.filter((id) => !selectableIds.includes(id)));
    } else {
      setSelectedIds((prev) => Array.from(new Set([...prev, ...selectableIds])));
    }
  };

  const handleExecute = async () => {
    if (selectedIds.length === 0 || executing) return;
    setExecuting(true);
    setError(null);
    try {
      const res = await api.executeRename({
        seriesIds,
        seasonNumber,
        itemIds: selectedIds,
        scanDisk,
      });
      onCompleted(res.bootstrap, res.result);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '执行自动重命名失败');
      setExecuting(false);
    }
  };

  const libraryCount = items.filter((i) => i.source === 'library').length;
  const diskDiscoverCount = items.filter(
    (i) => i.source === 'disk_unmapped'
  ).length;
  const physicalCount = items.filter((i) => i.existingExists).length;
  const sidecarTotal = items.reduce(
    (sum, i) => sum + (i.sidecarFiles?.length ?? 0),
    0
  );

  const allFilteredSelected =
    selectableFiltered.length > 0 &&
    selectableFiltered.every((it) => selectedIds.includes(it.id));

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      className="fixed inset-0 z-50 flex items-center justify-center p-4 sm:p-6"
    >
      <motion.div
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        exit={{ opacity: 0 }}
        onClick={onClose}
        className="fixed inset-0 bg-slate-950/45 backdrop-blur-sm"
      />

      <motion.div
        initial={{ opacity: 0, y: 18, scale: 0.97 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 12, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 380, damping: 32 }}
        className="glass-modal relative z-10 flex max-h-[88vh] w-full max-w-4xl flex-col overflow-hidden rounded-3xl"
      >
        {/* Header */}
        <div className="flex items-start justify-between gap-4 border-b border-slate-900/10 px-6 py-5">
          <div className="flex items-start gap-3 min-w-0">
            <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-2xl bg-sky-500/12 border border-sky-500/20 text-sky-600">
              <FolderSync className="h-5 w-5" />
            </div>
            <div className="min-w-0">
              <h2 className="text-lg font-bold tracking-tight text-slate-900 truncate">
                {title}
              </h2>
              <p className="mt-0.5 text-xs text-slate-500">
                根据「媒体命名与存储」模板自动比对分集路径、扫描本地未归档视频并同步重命名同目录外挂字幕
              </p>
            </div>
          </div>

          <button
            type="button"
            onClick={onClose}
            aria-label="关闭弹窗"
            className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Summary & Controls Bar */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-900/10 bg-slate-900/[0.02] px-6 py-3.5 text-xs">
          <div className="flex flex-wrap items-center gap-2">
            <span className="glass-control inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-slate-700">
              <FileText className="h-3.5 w-3.5 text-sky-600" />
              <span>路径待规整</span>
              <span className="font-mono font-semibold text-slate-900">
                {libraryCount}
              </span>
            </span>

            <span className="glass-control inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-slate-700">
              <HardDrive className="h-3.5 w-3.5 text-emerald-600" />
              <span>磁盘新发现视频</span>
              <span className="font-mono font-semibold text-emerald-700">
                {diskDiscoverCount}
              </span>
            </span>

            {physicalCount > 0 && (
              <span className="glass-control inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-slate-700">
                <span>物理磁盘重命名</span>
                <span className="font-mono font-semibold text-sky-700">
                  {physicalCount}
                </span>
              </span>
            )}

            {sidecarTotal > 0 && (
              <span className="glass-control inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-indigo-700">
                <Subtitles className="h-3.5 w-3.5" />
                <span>联动外挂字幕/NFO</span>
                <span className="font-mono font-semibold">{sidecarTotal}</span>
              </span>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            <label className="inline-flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
              <input
                type="checkbox"
                checked={scanDisk}
                onChange={(e) => setScanDisk(e.target.checked)}
                className="h-3.5 w-3.5 rounded border-slate-300 accent-sky-600"
              />
              <span>扫描本地磁盘未入库视频</span>
            </label>

            <button
              type="button"
              disabled={loading}
              onClick={() => loadPreview(scanDisk)}
              className="glass-control inline-flex items-center gap-1 rounded-xl px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
            >
              <RefreshCw
                className={`h-3.5 w-3.5 ${loading ? 'animate-spin text-sky-600' : ''}`}
              />
              重新检测
            </button>
          </div>
        </div>

        {/* Search & Bulk Select Bar */}
        {!loading && items.length > 0 && (
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-900/10 px-6 py-2.5 text-xs">
            <button
              type="button"
              onClick={toggleSelectAll}
              className="inline-flex items-center gap-1.5 font-medium text-slate-700 hover:text-sky-700 transition-colors"
            >
              {allFilteredSelected ? (
                <CheckSquare className="h-4 w-4 text-sky-600" />
              ) : (
                <Square className="h-4 w-4 text-slate-400" />
              )}
              <span>
                全选可执行项 ({selectedIds.length} /{' '}
                {items.filter((i) => !i.conflict).length})
              </span>
            </button>

            <div className="relative w-full sm:w-64">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="筛选剧名、集号或文件名..."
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

          {loading ? (
            <div className="flex flex-col items-center justify-center py-16 text-slate-500 gap-2.5">
              <Loader2 className="h-6 w-6 animate-spin text-sky-600" />
              <p className="text-xs">
                正在比对分集命名模板并扫描本地存储目录...
              </p>
            </div>
          ) : items.length === 0 ? (
            <div className="flex flex-col items-center justify-center py-16 text-center space-y-2.5">
              <div className="flex h-12 w-12 items-center justify-center rounded-2xl bg-emerald-500/12 text-emerald-600">
                <CheckCircle2 className="h-6 w-6" />
              </div>
              <p className="text-sm font-semibold text-slate-900">
                所有分集文件名与目录结构均已符合当前命名规范
              </p>
              <p className="text-xs text-slate-500 max-w-md">
                无需任何手动调整。后续新下载完成的分集或目录扫描发现的本地视频将按模板自动重命名归档。
              </p>
            </div>
          ) : filteredItems.length === 0 ? (
            <div className="py-12 text-center text-xs text-slate-500">
              当前筛选词下无匹配的重命名项
            </div>
          ) : (
            filteredItems.map((item) => {
              const checked = selectedIds.includes(item.id);
              const code = formatEpisodeCode(
                item.seasonNumber,
                item.episodeNumber
              );
              const oldParts = splitPathParts(item.existingPath);
              const newParts = splitPathParts(item.newPath);
              const dirChanged =
                oldParts.dir !== '' && oldParts.dir !== newParts.dir;

              return (
                <div
                  key={item.id}
                  onClick={() => {
                    if (!item.conflict) toggleSelect(item.id);
                  }}
                  className={`rounded-2xl border p-4 transition-all ${
                    item.conflict
                      ? 'border-amber-300/70 bg-amber-50/50 dark:border-amber-500/30 dark:bg-amber-500/10 opacity-80 cursor-not-allowed'
                      : checked
                        ? 'border-sky-500/35 bg-sky-500/[0.04] dark:bg-sky-500/[0.08] cursor-pointer shadow-sm'
                        : 'border-slate-900/10 bg-white/55 dark:bg-white/[0.03] hover:border-slate-900/20 cursor-pointer'
                  }`}
                >
                  <div className="flex items-start justify-between gap-3">
                    <div className="flex items-center gap-2.5 min-w-0 flex-wrap">
                      <button
                        type="button"
                        disabled={Boolean(item.conflict)}
                        onClick={(e) => {
                          e.stopPropagation();
                          if (!item.conflict) toggleSelect(item.id);
                        }}
                        className="text-slate-500 hover:text-sky-600 disabled:opacity-40"
                      >
                        {checked ? (
                          <CheckSquare className="h-4 w-4 text-sky-600" />
                        ) : (
                          <Square className="h-4 w-4" />
                        )}
                      </button>

                      <span className="font-semibold text-xs text-slate-900">
                        {item.seriesTitle}
                      </span>
                      <span className="rounded-md bg-slate-900/[0.06] px-1.5 py-0.5 font-mono text-[11px] font-semibold text-slate-800">
                        {code}
                      </span>
                      <span className="text-xs text-slate-600 truncate">
                        {item.episodeTitle}
                      </span>
                    </div>

                    <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                      {item.source === 'disk_unmapped' ? (
                        <span className="rounded-md border border-emerald-500/30 bg-emerald-500/12 px-2 py-0.5 text-[10px] font-semibold text-emerald-700">
                          磁盘新发现并入库
                        </span>
                      ) : (
                        <span className="rounded-md border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 text-[10px] font-medium text-sky-700">
                          已入库路径规整
                        </span>
                      )}

                      {item.existingExists && (
                        <span className="rounded-md border border-slate-900/12 bg-white/75 dark:bg-white/[0.06] px-1.5 py-0.5 font-mono text-[10px] text-slate-600">
                          物理文件
                        </span>
                      )}

                      <span className="rounded-md border border-slate-900/10 bg-slate-900/[0.03] px-1.5 py-0.5 font-mono text-[10px] text-slate-700">
                        {item.quality}
                      </span>

                      {item.sidecarFiles && item.sidecarFiles.length > 0 && (
                        <span
                          title={`同步重命名: ${item.sidecarFiles.join(', ')}`}
                          className="inline-flex items-center gap-1 rounded-md border border-indigo-500/25 bg-indigo-500/10 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700"
                        >
                          <Subtitles className="h-3 w-3" />
                          +{item.sidecarFiles.length} 字幕/NFO
                        </span>
                      )}
                    </div>
                  </div>

                  {/* Diff Lines */}
                  <div className="mt-3 grid grid-cols-1 gap-1.5 rounded-xl border border-slate-900/8 bg-slate-900/[0.02] p-3 font-mono text-[11px]">
                    <div className="flex items-start gap-2 text-slate-500 break-all">
                      <span className="shrink-0 rounded bg-rose-500/12 px-1.5 py-0.5 text-[10px] font-sans font-semibold text-rose-700">
                        原名
                      </span>
                      <div>
                        {dirChanged && (
                          <span className="text-slate-400">
                            {oldParts.dir}/
                          </span>
                        )}
                        <span className="line-through decoration-rose-400/70 text-slate-600">
                          {oldParts.file}
                        </span>
                      </div>
                    </div>

                    <div className="flex items-start gap-2 text-slate-900 break-all">
                      <span className="shrink-0 rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-sans font-semibold text-emerald-700">
                        新名
                      </span>
                      <div>
                        <span
                          className={
                            dirChanged
                              ? 'text-sky-700 font-medium'
                              : 'text-slate-400'
                          }
                        >
                          {newParts.dir}/
                        </span>
                        <span className="font-semibold text-emerald-700 dark:text-emerald-400">
                          {newParts.file}
                        </span>
                      </div>
                    </div>
                  </div>

                  {item.conflict && (
                    <p className="mt-2 flex items-center gap-1.5 text-[11px] font-medium text-amber-700">
                      <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                      <span>{item.conflict}</span>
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
            {items.length > 0 ? (
              <span className="inline-flex items-center gap-1.5">
                <ArrowRight className="h-3.5 w-3.5 text-sky-600" />
                支持跨目录迁移、保留原视频容器后缀（.mkv / .mp4）并自动清理空旧季目录
              </span>
            ) : (
              '命名模板可在「系统设置 → 媒体命名与存储」中自定义'
            )}
          </p>

          <div className="flex items-center gap-2.5">
            <button
              type="button"
              onClick={onClose}
              className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
            >
              关闭
            </button>

            {items.length > 0 && (
              <button
                type="button"
                disabled={selectedIds.length === 0 || executing}
                onClick={handleExecute}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white disabled:opacity-45 disabled:cursor-not-allowed"
              >
                {executing ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Sparkles className="h-3.5 w-3.5" />
                )}
                {executing
                  ? '正在重命名整理...'
                  : `立即重命名整理 (${selectedIds.length} 项)`}
              </button>
            )}
          </div>
        </div>
      </motion.div>
    </div>
  );
}
