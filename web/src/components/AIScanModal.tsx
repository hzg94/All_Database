import { useEffect, useMemo, useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  Bot,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Film,
  FolderOpen,
  FolderSearch,
  Layers,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  Settings2,
  Sparkles,
  Trash2,
  Tv,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import {
  ALL_QUALITIES,
  type AIConfig,
  type AIScanApplyGroup,
  type AIScanApplyResult,
  type AIScanPreviewResult,
  type AIScanWorkGroup,
  type BootstrapPayload,
  type CatalogSeriesItem,
  type ManualBindMode,
  type MonitorStrategy,
  type QualityProfile,
  type QualityTier,
  type RootFolder,
  type SeriesType,
} from '@/types';
import { GlassSelect } from './GlassSelect';
import { SeriesPoster } from './SeriesPoster';

interface AIScanModalProps {
  rootFolders: RootFolder[];
  qualityProfiles: QualityProfile[];
  aiConfig?: AIConfig;
  enableImageProxy?: boolean;
  initialPaths?: string[];
  onOpenFileManager?: (
    currentPath: string,
    onSelect: (path: string) => void
  ) => void;
  onOpenAISettings?: () => void;
  onClose: () => void;
  onCompleted: (bootstrap: BootstrapPayload, result: AIScanApplyResult) => void;
}

const IMPORT_MODE_OPTIONS: Array<{ value: ManualBindMode; label: string }> = [
  { value: 'inplace', label: '原位直连绑定（保留原路径不移动）' },
  { value: 'hardlink', label: '硬链接并按模板整理入库' },
  { value: 'copy', label: '复制并按模板重命名入库' },
  { value: 'move', label: '移动并按模板重命名入库' },
];

export function AIScanModal({
  rootFolders,
  qualityProfiles,
  aiConfig,
  enableImageProxy = true,
  initialPaths,
  onOpenFileManager,
  onOpenAISettings,
  onClose,
  onCompleted,
}: AIScanModalProps) {
  const [selectedPaths, setSelectedPaths] = useState<string[]>(() => {
    if (initialPaths && initialPaths.length > 0) {
      return initialPaths;
    }
    return rootFolders.filter((r) => !r.isSimulated).map((r) => r.path);
  });
  const [customPathInput, setCustomPathInput] = useState('');
  const [recursive, setRecursive] = useState(true);
  const [skipBound, setSkipBound] = useState(true);
  const [skipSamples, setSkipSamples] = useState(true);
  const [matchMetadata, setMatchMetadata] = useState(true);
  const [importMode, setImportMode] = useState<ManualBindMode>(
    aiConfig?.defaultImportMode || 'inplace'
  );
  const [qualityProfileId, setQualityProfileId] = useState(
    qualityProfiles[0]?.id || ''
  );
  const [monitorStrategy, setMonitorStrategy] =
    useState<MonitorStrategy>('all');
  const [targetRootFolder, setTargetRootFolder] = useState('');

  const [scanning, setScanning] = useState(false);
  const [applying, setApplying] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');
  const [preview, setPreview] = useState<AIScanPreviewResult | null>(null);
  const [groups, setGroups] = useState<AIScanWorkGroup[]>([]);
  const [applyOutcome, setApplyOutcome] = useState<AIScanApplyResult | null>(
    null
  );
  const [showIgnored, setShowIgnored] = useState(false);
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>(
    {}
  );

  // Inline metadata rematch state per groupKey
  const [rematchGroupKey, setRematchGroupKey] = useState<string | null>(null);
  const [rematchQuery, setRematchQuery] = useState('');
  const [rematchLoading, setRematchLoading] = useState(false);
  const [rematchItems, setRematchItems] = useState<CatalogSeriesItem[]>([]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) {
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onClose]);

  const toggleRootPath = (path: string) => {
    setSelectedPaths((prev) =>
      prev.includes(path) ? prev.filter((p) => p !== path) : [...prev, path]
    );
  };

  const addCustomPath = (raw: string) => {
    const clean = raw.trim();
    if (!clean) return;
    if (!clean.startsWith('/')) {
      setErrorMsg('本地目录路径必须以 / 开头');
      return;
    }
    setErrorMsg('');
    setSelectedPaths((prev) => (prev.includes(clean) ? prev : [...prev, clean]));
    setCustomPathInput('');
  };

  const handleRunScan = async (autoImport: boolean) => {
    if (selectedPaths.length === 0) {
      setErrorMsg('请至少选择一个存储根目录或添加本地扫描路径');
      return;
    }
    setErrorMsg('');
    setApplyOutcome(null);
    setScanning(true);
    try {
      const res = await api.scanPathsWithAI({
        paths: selectedPaths,
        recursive,
        skipBound,
        skipSamples,
        matchMetadata,
        importMode,
        targetRootFolder: targetRootFolder || undefined,
        qualityProfileId: qualityProfileId || undefined,
        monitorStrategy,
        autoImport,
      });
      setPreview(res.preview);
      setGroups(res.preview.groups ?? []);
      const exp: Record<string, boolean> = {};
      for (const g of res.preview.groups ?? []) {
        exp[g.groupKey] = true;
      }
      setExpandedGroups(exp);

      if (autoImport && res.applyResult && res.bootstrap) {
        setApplyOutcome(res.applyResult);
        onCompleted(res.bootstrap, res.applyResult);
      }
    } catch (err) {
      setErrorMsg(
        err instanceof Error ? err.message : 'AI 扫描路径失败，请检查配置'
      );
    } finally {
      setScanning(false);
    }
  };

  const selectedCounts = useMemo(() => {
    let workCount = 0;
    let fileCount = 0;
    for (const g of groups) {
      if (!g.selected) continue;
      const picked = g.files.filter((f) => f.selected).length;
      if (picked > 0) {
        workCount++;
        fileCount += picked;
      }
    }
    return { workCount, fileCount };
  }, [groups]);

  const handleApplyImport = async () => {
    const payloadGroups: AIScanApplyGroup[] = [];
    for (const g of groups) {
      if (!g.selected) continue;
      const chosenFiles = g.files.filter((f) => f.selected);
      if (chosenFiles.length === 0) continue;
      payloadGroups.push({
        existingSeriesId: g.existingSeriesId || undefined,
        catalogItem: g.matchedCatalogItem,
        title: g.title,
        originalTitle: g.originalTitle,
        year: g.year,
        mediaType: g.mediaType,
        seriesType: g.seriesType,
        rootFolder: g.targetRootFolder || targetRootFolder || undefined,
        qualityProfileId: g.qualityProfileId || qualityProfileId || undefined,
        monitorStrategy: g.monitorStrategy || monitorStrategy,
        files: chosenFiles.map((f) => ({
          filePath: f.filePath,
          seasonNumber: f.seasonNumber,
          episodeNumber: f.episodeNumber,
          episodeTitle: f.episodeTitle,
          quality: f.quality,
          releaseGroup: f.releaseGroup,
        })),
      });
    }

    if (payloadGroups.length === 0) {
      setErrorMsg('请至少保留一部包含视频文件的影视作品');
      return;
    }

    setErrorMsg('');
    setApplying(true);
    try {
      const res = await api.applyAIScan({
        importMode,
        qualityProfileId: qualityProfileId || undefined,
        monitorStrategy,
        groups: payloadGroups,
      });
      setApplyOutcome(res.result);
      onCompleted(res.bootstrap, res.result);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '导入影视失败');
    } finally {
      setApplying(false);
    }
  };

  const openRematch = async (group: AIScanWorkGroup) => {
    if (rematchGroupKey === group.groupKey) {
      setRematchGroupKey(null);
      return;
    }
    const q = group.searchQuery || group.title || group.originalTitle;
    setRematchGroupKey(group.groupKey);
    setRematchQuery(q);
    setRematchLoading(true);
    try {
      const res = await api.searchMetadata({
        q,
        mediaType: group.mediaType || 'all',
      });
      setRematchItems(res.result.items ?? []);
    } catch {
      setRematchItems([]);
    } finally {
      setRematchLoading(false);
    }
  };

  const runRematchSearch = async (group: AIScanWorkGroup) => {
    if (!rematchQuery.trim()) return;
    setRematchLoading(true);
    try {
      const res = await api.searchMetadata({
        q: rematchQuery.trim(),
        mediaType: 'all',
      });
      setRematchItems(res.result.items ?? []);
    } finally {
      setRematchLoading(false);
    }
  };

  const selectRematchItem = (groupKey: string, item: CatalogSeriesItem) => {
    setGroups((prev) =>
      prev.map((g) => {
        if (g.groupKey !== groupKey) return g;
        return {
          ...g,
          existingSeriesId: undefined,
          existingSeriesTitle: undefined,
          matchedCatalogItem: item,
          title: item.title || g.title,
          originalTitle: item.originalTitle || g.originalTitle,
          year: item.year || g.year,
          mediaType: item.mediaType || g.mediaType,
          seriesType: item.seriesType || g.seriesType,
        };
      })
    );
    setRematchGroupKey(null);
  };

  const updateGroup = (
    groupKey: string,
    updater: (g: AIScanWorkGroup) => AIScanWorkGroup
  ) => {
    setGroups((prev) =>
      prev.map((g) => (g.groupKey === groupKey ? updater(g) : g))
    );
  };

  const aiReady = Boolean(aiConfig?.enabled && aiConfig?.model);

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 sm:p-6 overflow-y-auto"
      role="dialog"
      aria-modal="true"
      aria-label="AI 智能扫描路径与影视入库"
    >
      <motion.button
        type="button"
        aria-label="关闭 AI 扫描弹窗"
        onClick={onClose}
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        exit={{ opacity: 0 }}
        className="glass-backdrop fixed inset-0"
      />
      <motion.div
        initial={{ opacity: 0, scale: 0.96, y: 12 }}
        animate={{ opacity: 1, scale: 1, y: 0 }}
        exit={{ opacity: 0, scale: 0.96, y: 8 }}
        transition={{ type: 'spring', stiffness: 380, damping: 32 }}
        className="glass-modal relative z-10 w-full max-w-5xl max-h-[90vh] flex flex-col rounded-3xl overflow-hidden shadow-2xl"
      >
        {/* Header */}
        <div className="flex items-center justify-between gap-4 border-b border-slate-900/10 px-6 py-4">
          <div className="flex items-center gap-3 min-w-0">
            <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-sky-500/12 border border-sky-500/20 text-sky-600">
              <Bot className="h-5 w-5" />
            </div>
            <div className="min-w-0">
              <h2 className="text-base font-semibold text-slate-900 truncate">
                AI 智能扫描路径与已有影视入库
              </h2>
              <p className="text-xs text-slate-500 truncate">
                调用 AI 模型识别本地目录中的电影、电视剧与番剧文件，联动 TMDB/豆瓣匹配元数据并自动绑定入库
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2 shrink-0">
            {onOpenAISettings && (
              <button
                type="button"
                onClick={onOpenAISettings}
                className="glass-control inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
              >
                <Settings2 className="h-3.5 w-3.5 text-sky-600" />
                AI 模型设置
              </button>
            )}
            <button
              type="button"
              onClick={onClose}
              aria-label="关闭弹窗"
              className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto px-6 py-5 space-y-5">
          {!aiReady && (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-amber-300/70 bg-amber-50/85 dark:border-amber-500/30 dark:bg-amber-500/12 px-4 py-3 text-xs text-amber-900 dark:text-amber-200">
              <div className="flex items-center gap-2.5">
                <AlertTriangle className="h-4 w-4 shrink-0 text-amber-600" />
                <span>
                  尚未启用或配置 AI 识别模型（支持 OpenAI / DeepSeek / 通义千问 / 智谱 / Gemini / Claude / 本地 Ollama）。
                </span>
              </div>
              {onOpenAISettings && (
                <button
                  type="button"
                  onClick={onOpenAISettings}
                  className="rounded-full bg-amber-600 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-amber-500 shrink-0"
                >
                  前往配置 AI 模型 →
                </button>
              )}
            </div>
          )}

          {errorMsg && (
            <div className="flex items-start gap-2 rounded-2xl border border-rose-300 bg-rose-50/85 dark:border-rose-500/30 dark:bg-rose-500/12 px-4 py-3 text-xs text-rose-900 dark:text-rose-200">
              <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5 text-rose-600" />
              <p className="leading-relaxed">{errorMsg}</p>
            </div>
          )}

          {applyOutcome && (
            <div className="rounded-2xl border border-emerald-300 bg-emerald-50/85 dark:border-emerald-500/30 dark:bg-emerald-500/12 p-4 space-y-2 text-xs text-emerald-950 dark:text-emerald-200">
              <div className="flex items-center gap-2 font-semibold text-sm">
                <CheckCircle2 className="h-4 w-4 text-emerald-600" />
                <span>
                  AI 扫描入库完成：新增 {applyOutcome.createdSeriesCount} 部影视 · 关联{' '}
                  {applyOutcome.updatedSeriesCount} 部已有影视 · 共绑定{' '}
                  {applyOutcome.boundFilesCount} 个本地文件
                </span>
              </div>
              {applyOutcome.groups.length > 0 && (
                <div className="flex flex-wrap gap-2 pt-1">
                  {applyOutcome.groups.map((g) => (
                    <span
                      key={g.seriesId}
                      className="inline-flex items-center gap-1 rounded-lg border border-emerald-500/25 bg-white/75 dark:bg-white/[0.06] px-2.5 py-1 text-[11px]"
                    >
                      {g.mediaType === 'movie' ? (
                        <Film className="h-3 w-3 text-indigo-600" />
                      ) : (
                        <Tv className="h-3 w-3 text-sky-600" />
                      )}
                      <span className="font-semibold">《{g.seriesTitle}》</span>
                      <span className="text-slate-500">
                        {g.createdNew ? '新建' : '合并'} · {g.boundCount} 文件
                      </span>
                    </span>
                  ))}
                </div>
              )}
              {applyOutcome.errors && applyOutcome.errors.length > 0 && (
                <ul className="list-disc pl-5 text-rose-700 dark:text-rose-300 space-y-0.5">
                  {applyOutcome.errors.map((e, i) => (
                    <li key={i}>{e}</li>
                  ))}
                </ul>
              )}
            </div>
          )}

          {/* Scan Configuration Panel */}
          {!preview ? (
            <div className="space-y-5">
              {/* Target Paths */}
              <div className="glass-panel rounded-2xl p-5 space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 className="text-sm font-semibold text-slate-900">
                      1. 选择要扫描的本地影视目录路径
                    </h3>
                    <p className="text-xs text-slate-500 mt-0.5">
                      可勾选已挂载的媒体库根目录，或添加任意本地电影/剧集下载文件夹路径
                    </p>
                  </div>
                  {onOpenFileManager && (
                    <button
                      type="button"
                      onClick={() =>
                        onOpenFileManager(
                          selectedPaths[0] || rootFolders[0]?.path || '',
                          (picked) => addCustomPath(picked)
                        )
                      }
                      className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
                    >
                      <FolderOpen className="h-3.5 w-3.5" />
                      浏览文件夹添加
                    </button>
                  )}
                </div>

                {rootFolders.length > 0 && (
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                    {rootFolders.map((rf) => {
                      const checked = selectedPaths.includes(rf.path);
                      return (
                        <label
                          key={rf.id}
                          className={`flex items-center justify-between gap-3 rounded-xl border px-3.5 py-2.5 text-xs cursor-pointer transition-colors ${
                            checked
                              ? 'border-sky-500/40 bg-sky-500/10 text-slate-900'
                              : 'border-slate-900/10 bg-white/55 dark:bg-white/[0.03] text-slate-700'
                          }`}
                        >
                          <span className="flex items-center gap-2.5 min-w-0">
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={() => toggleRootPath(rf.path)}
                              className="h-4 w-4 rounded border-slate-300 accent-sky-600 shrink-0"
                            />
                            <span className="font-mono truncate">{rf.path}</span>
                          </span>
                          <span className="shrink-0 text-[10px] text-slate-400">
                            {rf.isSimulated ? '虚拟路径' : '本地磁盘'}
                          </span>
                        </label>
                      );
                    })}
                  </div>
                )}

                <div className="flex items-center gap-2">
                  <input
                    type="text"
                    value={customPathInput}
                    onChange={(e) => setCustomPathInput(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault();
                        addCustomPath(customPathInput);
                      }
                    }}
                    placeholder="手动输入本地绝对路径，例如 /Volumes/Media/Movies 或 /Users/xxx/Downloads"
                    className="glass-control flex-1 rounded-xl px-3.5 py-2 font-mono text-xs text-slate-900 placeholder:text-slate-400"
                  />
                  <button
                    type="button"
                    onClick={() => addCustomPath(customPathInput)}
                    className="glass-control inline-flex items-center gap-1 rounded-xl px-3.5 py-2 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] shrink-0"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    加入路径
                  </button>
                </div>

                {selectedPaths.length > 0 && (
                  <div className="flex flex-wrap gap-2 pt-1">
                    {selectedPaths.map((p) => (
                      <span
                        key={p}
                        className="inline-flex items-center gap-1.5 rounded-full border border-sky-500/25 bg-sky-500/10 px-3 py-1 font-mono text-[11px] text-sky-800 dark:text-sky-200"
                      >
                        <span className="max-w-xs truncate">{p}</span>
                        <button
                          type="button"
                          onClick={() => toggleRootPath(p)}
                          aria-label={`移除路径 ${p}`}
                          className="text-sky-600 hover:text-rose-600"
                        >
                          <X className="h-3 w-3" />
                        </button>
                      </span>
                    ))}
                  </div>
                )}
              </div>

              {/* Scan & Import Policy */}
              <div className="glass-panel rounded-2xl p-5 space-y-4">
                <h3 className="text-sm font-semibold text-slate-900">
                  2. 识别与入库策略
                </h3>
                <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3.5 text-xs">
                  <div>
                    <span className="text-slate-600 font-medium">
                      文件入库方式
                    </span>
                    <div className="mt-1.5">
                      <GlassSelect
                        ariaLabel="文件入库方式"
                        value={importMode}
                        onChange={(v) => setImportMode(v as ManualBindMode)}
                        className="w-full"
                        options={IMPORT_MODE_OPTIONS}
                      />
                    </div>
                  </div>

                  <div>
                    <span className="text-slate-600 font-medium">
                      新建影视默认画质配置
                    </span>
                    <div className="mt-1.5">
                      <GlassSelect
                        ariaLabel="默认画质配置"
                        value={qualityProfileId}
                        onChange={setQualityProfileId}
                        className="w-full"
                        options={qualityProfiles.map((p) => ({
                          value: p.id,
                          label: p.name,
                        }))}
                      />
                    </div>
                  </div>

                  <div>
                    <span className="text-slate-600 font-medium">
                      新建影视监控策略
                    </span>
                    <div className="mt-1.5">
                      <GlassSelect
                        ariaLabel="监控策略"
                        value={monitorStrategy}
                        onChange={(v) =>
                          setMonitorStrategy(v as MonitorStrategy)
                        }
                        className="w-full"
                        options={[
                          { value: 'all', label: '监控全部季/集' },
                          { value: 'missing', label: '仅监控缺失与已播集' },
                          { value: 'future', label: '仅监控未来新剧集' },
                          { value: 'none', label: '仅建库归档（暂不自动追更）' },
                        ]}
                      />
                    </div>
                  </div>

                  <div>
                    <span className="text-slate-600 font-medium">
                      整理目标根目录（可选）
                    </span>
                    <div className="mt-1.5">
                      <GlassSelect
                        ariaLabel="整理目标根目录"
                        value={targetRootFolder}
                        onChange={setTargetRootFolder}
                        mono
                        className="w-full"
                        options={[
                          { value: '', label: '自动匹配所在根目录' },
                          ...rootFolders.map((r) => ({
                            value: r.path,
                            label: r.path,
                          })),
                        ]}
                      />
                    </div>
                  </div>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3 pt-1">
                  <label className="flex items-center gap-2 rounded-xl border border-slate-900/10 bg-white/50 dark:bg-white/[0.03] px-3 py-2 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={recursive}
                      onChange={(e) => setRecursive(e.target.checked)}
                      className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                    />
                    <span>递归扫描子目录</span>
                  </label>
                  <label className="flex items-center gap-2 rounded-xl border border-slate-900/10 bg-white/50 dark:bg-white/[0.03] px-3 py-2 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={skipBound}
                      onChange={(e) => setSkipBound(e.target.checked)}
                      className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                    />
                    <span>跳过已绑定入库的文件</span>
                  </label>
                  <label className="flex items-center gap-2 rounded-xl border border-slate-900/10 bg-white/50 dark:bg-white/[0.03] px-3 py-2 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={skipSamples}
                      onChange={(e) => setSkipSamples(e.target.checked)}
                      className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                    />
                    <span>过滤 Sample/Trailer 花絮</span>
                  </label>
                  <label className="flex items-center gap-2 rounded-xl border border-slate-900/10 bg-white/50 dark:bg-white/[0.03] px-3 py-2 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={matchMetadata}
                      onChange={(e) => setMatchMetadata(e.target.checked)}
                      className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                    />
                    <span>自动匹配 TMDB/豆瓣元数据</span>
                  </label>
                </div>
              </div>
            </div>
          ) : (
            /* Preview & Confirmation View */
            <div className="space-y-4">
              {/* Stats Strip */}
              <div className="glass-panel rounded-2xl grid grid-cols-2 sm:grid-cols-5 divide-y sm:divide-y-0 sm:divide-x divide-slate-900/10 text-xs">
                <div className="px-4 py-3">
                  <p className="text-slate-500">发现视频文件</p>
                  <p className="mt-1 font-mono text-lg font-semibold text-slate-900">
                    {preview.totalFilesFound}
                  </p>
                </div>
                <div className="px-4 py-3">
                  <p className="text-slate-500">已跳过已入库</p>
                  <p className="mt-1 font-mono text-lg font-semibold text-slate-600">
                    {preview.skippedBoundFiles}
                  </p>
                </div>
                <div className="px-4 py-3">
                  <p className="text-slate-500">过滤花絮/采样</p>
                  <p className="mt-1 font-mono text-lg font-semibold text-slate-600">
                    {preview.skippedSamples + preview.ignoredByAiFiles}
                  </p>
                </div>
                <div className="px-4 py-3">
                  <p className="text-slate-500">AI 识别影视作品</p>
                  <p className="mt-1 font-mono text-lg font-semibold text-sky-600">
                    {groups.length} 部
                  </p>
                </div>
                <div className="px-4 py-3">
                  <p className="text-slate-500">待绑定媒体文件</p>
                  <p className="mt-1 font-mono text-lg font-semibold text-emerald-600">
                    {preview.identifiedFiles} 个
                  </p>
                </div>
              </div>

              {preview.warnings && preview.warnings.length > 0 && (
                <div className="rounded-2xl border border-amber-200 bg-amber-50/80 dark:border-amber-500/30 dark:bg-amber-500/12 px-4 py-3 text-xs text-amber-900 dark:text-amber-200 space-y-1">
                  {preview.warnings.map((w, idx) => (
                    <p key={idx}>• {w}</p>
                  ))}
                </div>
              )}

              {groups.length === 0 ? (
                <div className="glass-panel rounded-2xl p-10 text-center space-y-2">
                  <p className="text-sm font-medium text-slate-800">
                    未发现待识别的新增影视文件
                  </p>
                  <p className="text-xs text-slate-500">
                    目录内的视频文件可能均已绑定入库，或可以关闭「跳过已绑定入库的文件」后重新扫描。
                  </p>
                </div>
              ) : (
                <div className="space-y-3.5">
                  {groups.map((grp) => {
                    const isExpanded = expandedGroups[grp.groupKey] ?? true;
                    const cat = grp.matchedCatalogItem;
                    const activeFilesCount = grp.files.filter(
                      (f) => f.selected
                    ).length;

                    return (
                      <div
                        key={grp.groupKey}
                        className={`glass-panel rounded-2xl overflow-hidden transition-all ${
                          grp.selected ? '' : 'opacity-60'
                        }`}
                      >
                        <div className="p-4 flex flex-col lg:flex-row lg:items-start justify-between gap-4">
                          <div className="flex items-start gap-3.5 min-w-0 flex-1">
                            <input
                              type="checkbox"
                              checked={grp.selected}
                              onChange={(e) =>
                                updateGroup(grp.groupKey, (cur) => ({
                                  ...cur,
                                  selected: e.target.checked,
                                }))
                              }
                              className="mt-1.5 h-4 w-4 rounded border-slate-300 accent-sky-600 shrink-0"
                            />

                            <div className="w-14 h-20 rounded-xl overflow-hidden shrink-0 border border-slate-900/10">
                              <SeriesPoster
                                posterKey={cat?.posterKey || grp.groupKey}
                                posterUrl={cat?.posterUrl}
                                enableImageProxy={enableImageProxy}
                                title={grp.title}
                                originalTitle={grp.originalTitle}
                                year={grp.year}
                                network={cat?.network || ''}
                                accentHue={cat?.accentHue || '#0EA5E9'}
                                className="h-full w-full"
                              />
                            </div>

                            <div className="min-w-0 flex-1 space-y-2">
                              <div className="flex flex-wrap items-center gap-2">
                                <input
                                  type="text"
                                  value={grp.title}
                                  onChange={(e) =>
                                    updateGroup(grp.groupKey, (cur) => ({
                                      ...cur,
                                      title: e.target.value,
                                    }))
                                  }
                                  className="glass-control rounded-lg px-2.5 py-1 text-sm font-semibold text-slate-900 min-w-[160px]"
                                />
                                <span
                                  className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium border ${
                                    grp.mediaType === 'movie'
                                      ? 'border-indigo-500/25 bg-indigo-500/10 text-indigo-700'
                                      : grp.seriesType === 'anime'
                                        ? 'border-violet-500/25 bg-violet-500/10 text-violet-700'
                                        : 'border-sky-500/25 bg-sky-500/10 text-sky-700'
                                  }`}
                                >
                                  {grp.mediaType === 'movie' ? (
                                    <>
                                      <Film className="h-3 w-3" /> 电影
                                    </>
                                  ) : grp.seriesType === 'anime' ? (
                                    <>
                                      <Sparkles className="h-3 w-3" /> 动漫番剧
                                    </>
                                  ) : (
                                    <>
                                      <Tv className="h-3 w-3" /> 电视剧集
                                    </>
                                  )}
                                </span>
                                {grp.year > 0 && (
                                  <span className="font-mono text-xs text-slate-500">
                                    {grp.year}
                                  </span>
                                )}
                                {grp.existingSeriesId ? (
                                  <span className="rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2.5 py-0.5 text-[11px] font-medium text-emerald-700">
                                    合并入已有作品：《{grp.existingSeriesTitle}》
                                  </span>
                                ) : cat ? (
                                  <span className="rounded-full border border-sky-500/25 bg-sky-500/10 px-2.5 py-0.5 text-[11px] font-medium text-sky-700">
                                    已匹配
                                    {cat.tmdbId ? ` TMDB #${cat.tmdbId}` : ''}
                                    {cat.doubanId ? ` · 豆瓣 #${cat.doubanId}` : ''}
                                  </span>
                                ) : (
                                  <span className="rounded-full border border-slate-900/10 bg-slate-900/[0.04] px-2.5 py-0.5 text-[11px] text-slate-600">
                                    AI 本地识别（未命中在线库）
                                  </span>
                                )}
                              </div>

                              <div className="flex flex-wrap items-center gap-2 text-xs">
                                <GlassSelect
                                  size="sm"
                                  value={grp.mediaType}
                                  onChange={(v) =>
                                    updateGroup(grp.groupKey, (cur) => ({
                                      ...cur,
                                      mediaType: v,
                                    }))
                                  }
                                  options={[
                                    { value: 'tv', label: '电视剧 / 番剧' },
                                    { value: 'movie', label: '电影' },
                                  ]}
                                />
                                {grp.mediaType !== 'movie' && (
                                  <GlassSelect
                                    size="sm"
                                    value={grp.seriesType}
                                    onChange={(v) =>
                                      updateGroup(grp.groupKey, (cur) => ({
                                        ...cur,
                                        seriesType: v as SeriesType,
                                      }))
                                    }
                                    options={[
                                      { value: 'standard', label: '标准剧集' },
                                      { value: 'anime', label: '动漫番剧' },
                                      { value: 'daily', label: '日播节目' },
                                    ]}
                                  />
                                )}
                                <button
                                  type="button"
                                  onClick={() => void openRematch(grp)}
                                  className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
                                >
                                  <Search className="h-3 w-3" />
                                  重新匹配 TMDB/豆瓣
                                </button>
                                <button
                                  type="button"
                                  onClick={() =>
                                    setExpandedGroups((prev) => ({
                                      ...prev,
                                      [grp.groupKey]: !isExpanded,
                                    }))
                                  }
                                  className="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[11px] text-slate-500 hover:text-slate-900"
                                >
                                  {isExpanded ? (
                                    <ChevronDown className="h-3.5 w-3.5" />
                                  ) : (
                                    <ChevronRight className="h-3.5 w-3.5" />
                                  )}
                                  {activeFilesCount} / {grp.files.length} 个文件
                                </button>
                              </div>

                              {/* Inline Rematch Panel */}
                              {rematchGroupKey === grp.groupKey && (
                                <div className="mt-2 rounded-xl border border-sky-500/25 bg-white/75 dark:bg-slate-900/60 p-3 space-y-2.5">
                                  <div className="flex items-center gap-2">
                                    <input
                                      type="text"
                                      value={rematchQuery}
                                      onChange={(e) =>
                                        setRematchQuery(e.target.value)
                                      }
                                      onKeyDown={(e) => {
                                        if (e.key === 'Enter') {
                                          e.preventDefault();
                                          void runRematchSearch(grp);
                                        }
                                      }}
                                      placeholder="输入片名、TMDB ID (tmdb:123) 或豆瓣 ID..."
                                      className="glass-control flex-1 rounded-lg px-2.5 py-1.5 text-xs"
                                    />
                                    <button
                                      type="button"
                                      onClick={() => void runRematchSearch(grp)}
                                      disabled={rematchLoading}
                                      className="glass-cta rounded-lg px-3 py-1.5 text-xs font-medium text-white"
                                    >
                                      {rematchLoading ? '检索中...' : '检索'}
                                    </button>
                                  </div>
                                  {rematchItems.length > 0 && (
                                    <div className="max-h-40 overflow-y-auto divide-y divide-slate-900/10">
                                      {rematchItems.slice(0, 6).map((item) => (
                                        <button
                                          key={item.catalogId}
                                          type="button"
                                          onClick={() =>
                                            selectRematchItem(
                                              grp.groupKey,
                                              item
                                            )
                                          }
                                          className="w-full py-1.5 px-2 flex items-center justify-between gap-2 text-left text-xs hover:bg-sky-500/10 rounded-lg transition-colors"
                                        >
                                          <span className="truncate font-medium text-slate-900">
                                            {item.title}{' '}
                                            <span className="text-slate-400 font-normal">
                                              ({item.year}) ·{' '}
                                              {item.mediaType === 'movie'
                                                ? '电影'
                                                : '剧集'}
                                            </span>
                                          </span>
                                          <span className="shrink-0 text-sky-600 font-medium inline-flex items-center gap-1">
                                            <Check className="h-3 w-3" /> 选择
                                          </span>
                                        </button>
                                      ))}
                                    </div>
                                  )}
                                </div>
                              )}
                            </div>
                          </div>
                        </div>

                        {/* File Rows */}
                        {isExpanded && (
                          <div className="border-t border-slate-900/10 bg-slate-900/[0.02] divide-y divide-slate-900/[0.06] px-4 py-1">
                            {grp.files.map((f, fIdx) => (
                              <div
                                key={f.filePath}
                                className="py-2 flex flex-wrap items-center justify-between gap-3 text-xs"
                              >
                                <div className="flex items-center gap-2.5 min-w-0 flex-1">
                                  <input
                                    type="checkbox"
                                    checked={f.selected}
                                    onChange={(e) =>
                                      updateGroup(grp.groupKey, (cur) => ({
                                        ...cur,
                                        files: cur.files.map((item, idx) =>
                                          idx === fIdx
                                            ? {
                                                ...item,
                                                selected: e.target.checked,
                                              }
                                            : item
                                        ),
                                      }))
                                    }
                                    className="h-3.5 w-3.5 rounded border-slate-300 accent-sky-600 shrink-0"
                                  />
                                  <div className="min-w-0 flex-1">
                                    <p
                                      title={f.filePath}
                                      className="font-mono text-xs text-slate-800 truncate"
                                    >
                                      {f.relPath}
                                    </p>
                                    <p className="text-[11px] text-slate-500 flex flex-wrap items-center gap-2 mt-0.5">
                                      <span className="font-mono">
                                        {f.sizeGB.toFixed(2)} GB
                                      </span>
                                      {f.reason && (
                                        <span>· AI：{f.reason}</span>
                                      )}
                                      {f.alreadyBoundTo && (
                                        <span className="text-amber-600">
                                          · 原已绑定 {f.alreadyBoundTo}
                                        </span>
                                      )}
                                    </p>
                                  </div>
                                </div>

                                <div className="flex items-center gap-2 shrink-0">
                                  {grp.mediaType !== 'movie' && (
                                    <div className="inline-flex items-center gap-1 font-mono text-[11px]">
                                      <span className="text-slate-400">S</span>
                                      <input
                                        type="number"
                                        min={0}
                                        max={99}
                                        value={f.seasonNumber}
                                        onChange={(e) =>
                                          updateGroup(grp.groupKey, (cur) => ({
                                            ...cur,
                                            files: cur.files.map((item, idx) =>
                                              idx === fIdx
                                                ? {
                                                    ...item,
                                                    seasonNumber: Math.max(
                                                      0,
                                                      Number(e.target.value) ||
                                                        0
                                                    ),
                                                  }
                                                : item
                                            ),
                                          }))
                                        }
                                        className="glass-control w-12 rounded-lg px-1.5 py-1 text-center font-mono text-xs"
                                      />
                                      <span className="text-slate-400">E</span>
                                      <input
                                        type="number"
                                        min={1}
                                        max={9999}
                                        value={f.episodeNumber}
                                        onChange={(e) =>
                                          updateGroup(grp.groupKey, (cur) => ({
                                            ...cur,
                                            files: cur.files.map((item, idx) =>
                                              idx === fIdx
                                                ? {
                                                    ...item,
                                                    episodeNumber: Math.max(
                                                      1,
                                                      Number(e.target.value) ||
                                                        1
                                                    ),
                                                  }
                                                : item
                                            ),
                                          }))
                                        }
                                        className="glass-control w-14 rounded-lg px-1.5 py-1 text-center font-mono text-xs"
                                      />
                                    </div>
                                  )}

                                  <GlassSelect
                                    size="sm"
                                    mono
                                    value={f.quality}
                                    onChange={(val) =>
                                      updateGroup(grp.groupKey, (cur) => ({
                                        ...cur,
                                        files: cur.files.map((item, idx) =>
                                          idx === fIdx
                                            ? {
                                                ...item,
                                                quality: val as QualityTier,
                                              }
                                            : item
                                        ),
                                      }))
                                    }
                                    options={ALL_QUALITIES.map((q) => ({
                                      value: q,
                                      label: q,
                                    }))}
                                  />
                                </div>
                              </div>
                            ))}
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}

              {preview.ignoredItems && preview.ignoredItems.length > 0 && (
                <div className="glass-panel rounded-2xl px-4 py-3 text-xs">
                  <button
                    type="button"
                    onClick={() => setShowIgnored((v) => !v)}
                    className="flex items-center justify-between w-full text-left font-medium text-slate-600 hover:text-slate-900"
                  >
                    <span className="inline-flex items-center gap-1.5">
                      <Trash2 className="h-3.5 w-3.5 text-slate-400" />
                      AI 自动过滤了 {preview.ignoredItems.length}{' '}
                      个预告/花絮/特典无关视频（点击展开）
                    </span>
                    {showIgnored ? (
                      <ChevronDown className="h-4 w-4" />
                    ) : (
                      <ChevronRight className="h-4 w-4" />
                    )}
                  </button>
                  {showIgnored && (
                    <div className="mt-2.5 space-y-1 border-t border-slate-900/10 pt-2 font-mono text-[11px] text-slate-500">
                      {preview.ignoredItems.map((it) => (
                        <p key={it.filePath} className="truncate">
                          {it.relPath}
                          {it.reason ? ` (${it.reason})` : ''}
                        </p>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-900/10 bg-slate-900/[0.02] px-6 py-4">
          {!preview ? (
            <>
              <span className="text-xs text-slate-500">
                当前 AI 模型：
                <span className="font-mono font-semibold text-slate-800 ml-1">
                  {aiConfig?.enabled
                    ? `${aiConfig.provider} / ${aiConfig.model}`
                    : '未启用'}
                </span>
              </span>
              <div className="flex flex-wrap items-center gap-2.5">
                <button
                  type="button"
                  onClick={onClose}
                  className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700"
                >
                  取消
                </button>
                <button
                  type="button"
                  disabled={scanning || !aiReady || selectedPaths.length === 0}
                  onClick={() => void handleRunScan(false)}
                  className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
                >
                  {scanning ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <FolderSearch className="h-3.5 w-3.5" />
                  )}
                  {scanning ? 'AI 正在识别...' : '扫描并预览结果'}
                </button>
                <button
                  type="button"
                  disabled={scanning || !aiReady || selectedPaths.length === 0}
                  onClick={() => void handleRunScan(true)}
                  className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white disabled:opacity-50"
                >
                  {scanning ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Sparkles className="h-3.5 w-3.5" />
                  )}
                  {scanning ? 'AI 自动扫描入库中...' : '一键 AI 扫描并自动入库'}
                </button>
              </div>
            </>
          ) : (
            <>
              <button
                type="button"
                disabled={scanning || applying}
                onClick={() => {
                  setPreview(null);
                  setGroups([]);
                  setApplyOutcome(null);
                }}
                className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-medium text-slate-700"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                调整路径重新扫描
              </button>

              <div className="flex flex-wrap items-center gap-2.5">
                <button
                  type="button"
                  onClick={onClose}
                  className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700"
                >
                  {applyOutcome ? '完成并关闭' : '取消'}
                </button>
                {!applyOutcome && groups.length > 0 && (
                  <button
                    type="button"
                    disabled={applying || selectedCounts.fileCount === 0}
                    onClick={() => void handleApplyImport()}
                    className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white disabled:opacity-50"
                  >
                    {applying ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Layers className="h-3.5 w-3.5" />
                    )}
                    {applying
                      ? '正在建库与绑定...'
                      : `确认导入 ${selectedCounts.workCount} 部影视 (${selectedCounts.fileCount} 个文件)`}
                  </button>
                )}
              </div>
            </>
          )}
        </div>
      </motion.div>
    </div>
  );
}
