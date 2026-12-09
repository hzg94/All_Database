import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  AlertTriangle,
  ArrowUp,
  Check,
  CheckCircle2,
  ChevronRight,
  Eye,
  FileText,
  FileVideo,
  Folder,
  FolderCheck,
  FolderInput,
  FolderSearch,
  HardDrive,
  Home,
  Link2,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  Server,
  Sparkles,
  Trash2,
  Unlock,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import { formatEpisodeCode } from '@/lib/helpers';
import {
  ALL_QUALITIES,
  type Episode,
  type FileSystemBrowsePayload,
  type FileSystemEntry,
  type FileSystemQuickRoot,
  type ManualBindCandidate,
  type ManualBindItemInput,
  type ManualBindMode,
  type ManualBindResponse,
  type QualityTier,
  type RootFolder,
  type Series,
} from '@/types';
import { GlassSelect } from './GlassSelect';

interface ManualBindModalProps {
  seriesList: Series[];
  rootFolders: RootFolder[];
  initialSeries?: Series | null;
  initialEpisode?: Episode | null;
  initialPath?: string;
  onClose: () => void;
  onBindSuccess: (
    res: ManualBindResponse,
    bootstrap: Awaited<ReturnType<typeof api.manualBindFiles>>['bootstrap']
  ) => void;
}

interface DraftBindRow {
  filePath: string;
  fileName: string;
  sizeBytes: number;
  sizeGB: number;
  seriesId: string;
  useCustomSlot: boolean;
  episodeId: string;
  seasonNumber: number;
  episodeNumber: number;
  episodeTitle: string;
  quality: QualityTier;
  releaseGroup: string;
  alreadyBoundTo?: string;
  matchConfidence?: string;
}

const BIND_MODES: Array<{
  id: ManualBindMode;
  label: string;
  shortDesc: string;
}> = [
  {
    id: 'inplace',
    label: '原位直连绑定',
    shortDesc: '推荐：直接关联原文件路径，不移动不复制，不影响做种',
  },
  {
    id: 'hardlink',
    label: '硬链接整理入库',
    shortDesc: '按命名规则硬链接至剧集根目录，零额外空间占用',
  },
  {
    id: 'copy',
    label: '复制重命名入库',
    shortDesc: '复制一份至剧集根目录并按命名模板规范重命名',
  },
  {
    id: 'move',
    label: '移动重命名入库',
    shortDesc: '将原文件移动至剧集根目录并按命名模板规范重命名',
  },
];

function formatFileSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return '—';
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

function parentDirOf(filePath?: string): string {
  const clean = (filePath ?? '').trim();
  if (!clean || !clean.startsWith('/')) return '';
  const idx = clean.lastIndexOf('/');
  if (idx <= 0) return '/';
  return clean.slice(0, idx);
}

export function ManualBindModal({
  seriesList,
  rootFolders,
  initialSeries = null,
  initialEpisode = null,
  initialPath = '',
  onClose,
  onBindSuccess,
}: ManualBindModalProps) {
  const defaultSeriesId =
    initialSeries?.id ?? (seriesList.length > 0 ? seriesList[0].id : '');

  const [defaultTargetSeriesId, setDefaultTargetSeriesId] =
    useState<string>(defaultSeriesId);
  const [lockedEpisode, setLockedEpisode] = useState<Episode | null>(
    initialEpisode
  );
  const [bindMode, setBindMode] = useState<ManualBindMode>('inplace');

  // File browser state
  const [browse, setBrowse] = useState<FileSystemBrowsePayload | null>(null);
  const [loadingDir, setLoadingDir] = useState(true);
  const [videoOnly, setVideoOnly] = useState(true);
  const [showHidden, setShowHidden] = useState(false);
  const [recursiveScan, setRecursiveScan] = useState(true);
  const [filterQuery, setFilterQuery] = useState('');

  // Address bar editing
  const [editingAddress, setEditingAddress] = useState(false);
  const [addressInput, setAddressInput] = useState('');
  const addressInputRef = useRef<HTMLInputElement | null>(null);

  // Selected rows in right mapping queue
  const [rows, setRows] = useState<DraftBindRow[]>([]);
  const [inspecting, setInspecting] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  const seriesMap = useMemo(
    () => new Map(seriesList.map((s) => [s.id, s])),
    [seriesList]
  );

  const activeDefaultSeries = seriesMap.get(defaultTargetSeriesId) ?? null;

  const computeStartBrowsePath = useCallback((): string => {
    if (initialPath && initialPath.startsWith('/')) {
      return initialPath;
    }
    if (initialEpisode?.filePath && initialEpisode.filePath.startsWith('/')) {
      // Only jump to existing episode file directory if it's not a simulated /media/* placeholder
      if (!initialEpisode.filePath.startsWith('/media/')) {
        return parentDirOf(initialEpisode.filePath);
      }
    }
    if (
      initialSeries?.rootFolder &&
      initialSeries.rootFolder.startsWith('/') &&
      !initialSeries.rootFolder.startsWith('/media/')
    ) {
      return initialSeries.rootFolder;
    }
    const localRoot = rootFolders.find((rf) => !rf.isSimulated && rf.path);
    if (localRoot) return localRoot.path;
    return '';
  }, [initialEpisode, initialPath, initialSeries, rootFolders]);

  const candidateToDraftRow = useCallback(
    (
      cand: ManualBindCandidate,
      overrideSeriesId?: string,
      overrideEp?: Episode | null
    ): DraftBindRow => {
      const targetSeriesId =
        overrideSeriesId ||
        cand.matchedSeriesId ||
        defaultTargetSeriesId ||
        (seriesList[0]?.id ?? '');
      const ser = seriesMap.get(targetSeriesId);

      if (overrideEp && ser) {
        return {
          filePath: cand.filePath,
          fileName: cand.fileName,
          sizeBytes: cand.sizeBytes,
          sizeGB: cand.sizeGB,
          seriesId: ser.id,
          useCustomSlot: false,
          episodeId: overrideEp.id,
          seasonNumber: overrideEp.seasonNumber,
          episodeNumber: overrideEp.episodeNumber,
          episodeTitle: overrideEp.title,
          quality: cand.detectedQuality || 'WEBDL-1080p',
          releaseGroup: cand.detectedGroup || 'LOCAL',
          alreadyBoundTo: cand.alreadyBoundTo,
          matchConfidence: 'exact',
        };
      }

      let epId = cand.matchedEpisodeId ?? '';
      let sn = cand.matchedSeason ?? 1;
      let en = cand.matchedEpisode ?? 1;
      let useCustomSlot = false;

      if (ser) {
        // Verify epId belongs to ser
        let matchedEpObj: Episode | undefined;
        for (const sea of ser.seasons) {
          for (const ep of sea.episodes) {
            if (epId && ep.id === epId) {
              matchedEpObj = ep;
              break;
            }
            if (
              !epId &&
              cand.matchedEpisode &&
              sea.seasonNumber === sn &&
              ep.episodeNumber === cand.matchedEpisode
            ) {
              matchedEpObj = ep;
              break;
            }
          }
          if (matchedEpObj) break;
        }

        if (matchedEpObj) {
          epId = matchedEpObj.id;
          sn = matchedEpObj.seasonNumber;
          en = matchedEpObj.episodeNumber;
        } else if (cand.matchedEpisode && cand.matchedEpisode > 0) {
          // Auto-parsed an episode number that doesn't exist in ser.seasons yet -> enable custom slot creation!
          useCustomSlot = true;
          epId = '';
          sn = Math.max(0, cand.matchedSeason ?? 1);
          en = cand.matchedEpisode;
        } else {
          // Pick first missing episode in ser, or first episode overall
          let fallbackEp: Episode | undefined;
          for (const sea of ser.seasons) {
            for (const ep of sea.episodes) {
              if (!fallbackEp) fallbackEp = ep;
              if (ep.status === 'missing') {
                fallbackEp = ep;
                break;
              }
            }
            if (fallbackEp?.status === 'missing') break;
          }
          if (fallbackEp) {
            epId = fallbackEp.id;
            sn = fallbackEp.seasonNumber;
            en = fallbackEp.episodeNumber;
          } else {
            useCustomSlot = true;
            epId = '';
            sn = 1;
            en = 1;
          }
        }
      }

      return {
        filePath: cand.filePath,
        fileName: cand.fileName,
        sizeBytes: cand.sizeBytes,
        sizeGB: cand.sizeGB,
        seriesId: targetSeriesId,
        useCustomSlot,
        episodeId: epId,
        seasonNumber: sn,
        episodeNumber: en,
        episodeTitle: '',
        quality: cand.detectedQuality || 'WEBDL-1080p',
        releaseGroup: cand.detectedGroup || 'LOCAL',
        alreadyBoundTo: cand.alreadyBoundTo,
        matchConfidence: cand.matchConfidence,
      };
    },
    [defaultTargetSeriesId, seriesList, seriesMap]
  );

  const inspectAndEnqueueFiles = useCallback(
    async (
      filePaths: string[],
      opts?: { replaceAll?: boolean }
    ) => {
      if (filePaths.length === 0) return;
      setInspecting(true);
      setErrorMsg('');
      try {
        const res = await api.previewManualBind({
          filePaths,
          seriesId: defaultTargetSeriesId || undefined,
          episodeId: lockedEpisode?.id || undefined,
          recursive: recursiveScan,
          mode: bindMode,
        });
        const cands = res.candidates ?? [];
        if (cands.length === 0) {
          setErrorMsg('所选路径中未检测到可绑定的本地视频文件');
          return;
        }

        setRows((prev) => {
          if (lockedEpisode && cands.length === 1) {
            return [
              candidateToDraftRow(
                cands[0],
                defaultTargetSeriesId,
                lockedEpisode
              ),
            ];
          }
          const base = opts?.replaceAll ? [] : [...prev];
          const existingIdx = new Map(base.map((r, i) => [r.filePath, i]));
          for (const c of cands) {
            const nextRow = candidateToDraftRow(
              c,
              defaultTargetSeriesId || undefined,
              null
            );
            const idx = existingIdx.get(c.filePath);
            if (idx !== undefined) {
              base[idx] = nextRow;
            } else {
              existingIdx.set(c.filePath, base.length);
              base.push(nextRow);
            }
          }
          return base;
        });
      } catch (err) {
        setErrorMsg(
          err instanceof Error ? err.message : '解析本地视频文件信息失败'
        );
      } finally {
        setInspecting(false);
      }
    },
    [
      bindMode,
      candidateToDraftRow,
      defaultTargetSeriesId,
      lockedEpisode,
      recursiveScan,
    ]
  );

  const loadDirectory = useCallback(
    async (targetPath: string, opts?: { hidden?: boolean }) => {
      setLoadingDir(true);
      setErrorMsg('');
      try {
        const res = await api.browseFileSystem({
          path: targetPath,
          includeFiles: true,
          showHidden: opts?.hidden ?? showHidden,
        });
        setBrowse(res.browse);
        setAddressInput(res.browse.currentPath);
        setFilterQuery('');

        // If user pasted a direct file path into the address bar, browseFileSystem resolves to its parent directory;
        // check if targetPath matched a file inside res.browse.entries and automatically enqueue it!
        const cleanInput = targetPath.trim().replace(/\/+$/, '');
        if (
          cleanInput &&
          cleanInput !== res.browse.currentPath &&
          res.browse.entries.some(
            (e) => e.type === 'file' && e.path === cleanInput
          )
        ) {
          void inspectAndEnqueueFiles([cleanInput]);
        }
      } catch (err) {
        setErrorMsg(
          err instanceof Error ? err.message : '读取服务端本地目录失败'
        );
      } finally {
        setLoadingDir(false);
      }
    },
    [inspectAndEnqueueFiles, showHidden]
  );

  useEffect(() => {
    void loadDirectory(computeStartBrowsePath());
    // Only on initial mount
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (editingAddress) {
      addressInputRef.current?.focus();
      addressInputRef.current?.select();
    }
  }, [editingAddress]);

  // Intercept Escape so closing ManualBindModal does not dismiss underlying views
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        if (editingAddress) {
          setEditingAddress(false);
          if (browse) setAddressInput(browse.currentPath);
        } else {
          onClose();
        }
      }
    };
    window.addEventListener('keydown', handleKeyDown, true);
    return () => window.removeEventListener('keydown', handleKeyDown, true);
  }, [browse, editingAddress, onClose]);

  const currentPath = browse?.currentPath || '/';

  const breadcrumbs = useMemo(() => {
    if (!currentPath || currentPath === '/') {
      return [{ label: '/', path: '/' }];
    }
    const parts = currentPath.split('/').filter(Boolean);
    const items: Array<{ label: string; path: string }> = [
      { label: '/', path: '/' },
    ];
    let acc = '';
    for (const part of parts) {
      acc += `/${part}`;
      items.push({ label: part, path: acc });
    }
    return items;
  }, [currentPath]);

  const visibleEntries = useMemo(() => {
    if (!browse) return [];
    const q = filterQuery.trim().toLowerCase();
    return browse.entries.filter((e) => {
      if (e.type === 'file' && videoOnly && !e.isMediaFile) {
        return false;
      }
      if (q && !e.name.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
  }, [browse, filterQuery, videoOnly]);

  const selectedFilePathSet = useMemo(
    () => new Set(rows.map((r) => r.filePath)),
    [rows]
  );

  const handleToggleEntryFile = (entry: FileSystemEntry) => {
    if (entry.type !== 'file') return;
    if (lockedEpisode) {
      if (selectedFilePathSet.has(entry.path) && rows.length === 1) {
        setRows([]);
        return;
      }
      void inspectAndEnqueueFiles([entry.path], { replaceAll: true });
      return;
    }
    if (selectedFilePathSet.has(entry.path)) {
      setRows((prev) => prev.filter((r) => r.filePath !== entry.path));
    } else {
      void inspectAndEnqueueFiles([entry.path]);
    }
  };

  const handleScanCurrentDirectory = async () => {
    if (!browse || !browse.exists) return;
    setInspecting(true);
    setErrorMsg('');
    try {
      const res = await api.previewManualBind({
        dirPath: currentPath,
        seriesId: defaultTargetSeriesId || undefined,
        recursive: recursiveScan,
        mediaOnly: videoOnly,
        mode: bindMode,
      });
      const cands = res.candidates ?? [];
      if (cands.length === 0) {
        setErrorMsg(
          `目录 ${currentPath} ${recursiveScan ? '（含子目录）' : ''} 下未扫描到视频文件，可尝试关闭「仅视频」筛选`
        );
        return;
      }
      if (cands.length > 1 && lockedEpisode) {
        setLockedEpisode(null);
      }
      setRows((prev) => {
        const base = [...prev];
        const idxMap = new Map(base.map((r, i) => [r.filePath, i]));
        for (const c of cands) {
          const draft = candidateToDraftRow(
            c,
            defaultTargetSeriesId || undefined,
            cands.length === 1 ? lockedEpisode : null
          );
          const idx = idxMap.get(c.filePath);
          if (idx !== undefined) {
            base[idx] = draft;
          } else {
            idxMap.set(c.filePath, base.length);
            base.push(draft);
          }
        }
        return base;
      });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '扫描目录视频失败');
    } finally {
      setInspecting(false);
    }
  };

  const updateRow = (filePath: string, updater: (row: DraftBindRow) => DraftBindRow) => {
    setRows((prev) =>
      prev.map((r) => (r.filePath === filePath ? updater(r) : r))
    );
  };

  const handleDefaultSeriesChange = (nextSeriesId: string) => {
    setDefaultTargetSeriesId(nextSeriesId);
    setLockedEpisode(null);
    const ser = seriesMap.get(nextSeriesId);
    if (!ser) return;

    // Also re-map queued rows to the newly selected default series for convenience
    setRows((prev) =>
      prev.map((row) => {
        let matchedEp: Episode | undefined;
        for (const sea of ser.seasons) {
          if (sea.seasonNumber === row.seasonNumber) {
            matchedEp = sea.episodes.find(
              (e) => e.episodeNumber === row.episodeNumber
            );
            break;
          }
        }
        if (matchedEp) {
          return {
            ...row,
            seriesId: nextSeriesId,
            useCustomSlot: false,
            episodeId: matchedEp.id,
            seasonNumber: matchedEp.seasonNumber,
            episodeNumber: matchedEp.episodeNumber,
          };
        }
        const firstEp = ser.seasons[0]?.episodes[0];
        if (!row.useCustomSlot && firstEp && row.episodeNumber <= 0) {
          return {
            ...row,
            seriesId: nextSeriesId,
            useCustomSlot: false,
            episodeId: firstEp.id,
            seasonNumber: firstEp.seasonNumber,
            episodeNumber: firstEp.episodeNumber,
          };
        }
        return {
          ...row,
          seriesId: nextSeriesId,
          useCustomSlot: true,
          episodeId: '',
        };
      })
    );
  };

  const totalSelectedGB = useMemo(
    () => rows.reduce((acc, r) => acc + (r.sizeGB || 0), 0),
    [rows]
  );

  const hasSimulatedRootWarning = useMemo(() => {
    if (bindMode === 'inplace') return false;
    return rows.some((r) => {
      const ser = seriesMap.get(r.seriesId);
      if (!ser) return false;
      const rf = rootFolders.find((x) => x.path === ser.rootFolder);
      return Boolean(rf?.isSimulated || ser.rootFolder.startsWith('/media/'));
    });
  }, [bindMode, rootFolders, rows, seriesMap]);

  const handleConfirmBind = async () => {
    if (rows.length === 0) {
      setErrorMsg('请先从左侧选择至少一个本地视频文件');
      return;
    }

    const items: ManualBindItemInput[] = [];
    for (const r of rows) {
      if (!r.seriesId) {
        setErrorMsg(`请为文件「${r.fileName}」选择目标剧集`);
        return;
      }
      if (!r.useCustomSlot && !r.episodeId) {
        setErrorMsg(`请为文件「${r.fileName}」选择目标分集`);
        return;
      }
      if (r.useCustomSlot && r.episodeNumber <= 0) {
        setErrorMsg(`文件「${r.fileName}」的集号需大于 0`);
        return;
      }
      items.push({
        filePath: r.filePath,
        seriesId: r.seriesId,
        episodeId: r.useCustomSlot ? undefined : r.episodeId,
        seasonNumber: r.seasonNumber,
        episodeNumber: r.episodeNumber,
        episodeTitle: r.useCustomSlot
          ? r.episodeTitle.trim() || undefined
          : undefined,
        quality: r.quality,
        releaseGroup: r.releaseGroup.trim() || 'LOCAL',
      });
    }

    setSubmitting(true);
    setErrorMsg('');
    try {
      const res = await api.manualBindFiles({
        mode: bindMode,
        items,
      });
      onBindSuccess(res.result, res.bootstrap);
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '手动绑定本地文件失败');
    } finally {
      setSubmitting(false);
    }
  };

  const renderQuickRootIcon = (item: FileSystemQuickRoot) => {
    if (item.category === 'nas') {
      return <Server className="h-3 w-3 text-indigo-500 shrink-0" />;
    }
    if (item.category === 'volume') {
      return <HardDrive className="h-3 w-3 text-emerald-600 shrink-0" />;
    }
    if (item.label.includes('主目录')) {
      return <Home className="h-3 w-3 text-sky-600 shrink-0" />;
    }
    return <Folder className="h-3 w-3 text-sky-600 shrink-0" />;
  };

  const lockedEpisodeCode = lockedEpisode
    ? formatEpisodeCode(lockedEpisode.seasonNumber, lockedEpisode.episodeNumber)
    : null;

  return (
    <motion.div
      className="fixed inset-0 z-[60] flex items-center justify-center p-3 sm:p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="manual-bind-modal-title"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.2 }}
    >
      <motion.button
        type="button"
        aria-label="关闭手动绑定窗口"
        onClick={onClose}
        className="glass-backdrop fixed inset-0"
      />

      <motion.div
        initial={{ opacity: 0, y: 24, scale: 0.96 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 16, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 400, damping: 32, mass: 0.85 }}
        className="glass-modal relative z-10 flex max-h-[90vh] w-full max-w-6xl flex-col overflow-hidden rounded-2xl"
      >
        {/* Header */}
        <div className="flex items-center justify-between gap-4 border-b border-slate-900/10 px-5 sm:px-6 py-4">
          <div className="flex items-center gap-3 min-w-0">
            <div className="glass-nav-active flex h-9 w-9 shrink-0 items-center justify-center rounded-xl text-sky-600">
              <Link2 className="h-4 w-4" />
            </div>
            <div className="min-w-0">
              <h2
                id="manual-bind-modal-title"
                className="text-base sm:text-lg font-semibold text-slate-900 truncate"
              >
                手动绑定本地文件
                {activeDefaultSeries ? ` · 《${activeDefaultSeries.title}》` : ''}
                {lockedEpisodeCode ? (
                  <span className="ml-1.5 font-mono text-sky-600">
                    {lockedEpisodeCode}
                  </span>
                ) : null}
              </h2>
              <p className="mt-0.5 text-xs text-slate-500 truncate">
                浏览服务端磁盘上的本地视频文件并关联为指定剧集分集，支持智能季集号识别、原位直连与硬链接整理入库
              </p>
            </div>
          </div>

          <button
            type="button"
            onClick={onClose}
            aria-label="关闭手动绑定弹窗"
            className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Top Configuration Bar: Default Target Series & Bind Mode */}
        <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-3 border-b border-slate-900/10 bg-slate-900/[0.02] px-5 sm:px-6 py-3">
          <div className="flex flex-wrap items-center gap-2.5 min-w-0">
            <span className="text-xs font-medium text-slate-600 shrink-0">
              目标剧集：
            </span>
            <div className="min-w-[220px] max-w-xs flex-1">
              <GlassSelect
                ariaLabel="默认目标剧集"
                size="sm"
                value={defaultTargetSeriesId}
                onChange={handleDefaultSeriesChange}
                className="w-full"
                options={seriesList.map((s) => ({
                  value: s.id,
                  label: `${s.title} (${s.year})`,
                }))}
              />
            </div>

            {lockedEpisode && activeDefaultSeries && (
              <div className="inline-flex items-center gap-1.5 rounded-xl border border-sky-500/25 bg-sky-500/10 px-2.5 py-1 text-xs text-sky-800">
                <span>
                  锁定分集：
                  <strong className="font-mono ml-0.5">
                    {lockedEpisodeCode}
                  </strong>{' '}
                  {lockedEpisode.title}
                </span>
                <button
                  type="button"
                  onClick={() => setLockedEpisode(null)}
                  title="解除单集锁定，切换为多集批量绑定模式"
                  className="ml-1 inline-flex items-center gap-0.5 rounded-md bg-sky-500/15 px-1.5 py-0.5 text-[11px] font-semibold text-sky-700 hover:bg-sky-500/25 transition-colors"
                >
                  <Unlock className="h-2.5 w-2.5" />
                  批量多集
                </button>
              </div>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-xs font-medium text-slate-600 mr-1">
              入库方式：
            </span>
            <div
              role="radiogroup"
              aria-label="本地文件绑定入库方式"
              className="glass-control inline-flex flex-wrap items-center gap-1 rounded-xl p-1"
            >
              {BIND_MODES.map((m) => {
                const active = bindMode === m.id;
                return (
                  <button
                    key={m.id}
                    type="button"
                    role="radio"
                    aria-checked={active}
                    title={m.shortDesc}
                    onClick={() => setBindMode(m.id)}
                    className={`rounded-lg px-2.5 py-1 text-xs transition-all whitespace-nowrap ${
                      active
                        ? 'glass-active-pill text-slate-900 font-semibold'
                        : 'text-slate-600 hover:text-slate-900'
                    }`}
                  >
                    {m.label}
                  </button>
                );
              })}
            </div>
          </div>
        </div>

        {/* Main Split Workbench: Left Local File Explorer | Right Episode Mapping Queue */}
        <div className="grid grid-cols-1 lg:grid-cols-12 flex-1 min-h-[420px] overflow-hidden divide-y lg:divide-y-0 lg:divide-x divide-slate-900/10">
          {/* ==============================================================
           * Left Pane (5 cols): Local Host File Browser
           * ============================================================== */}
          <div className="lg:col-span-5 flex flex-col overflow-hidden bg-slate-900/[0.01]">
            {/* Quick Root Chips */}
            <div className="flex items-center gap-1.5 overflow-x-auto border-b border-slate-900/10 px-3.5 py-2 no-scrollbar">
              {(browse?.quickRoots ?? []).map((qr) => {
                const active = currentPath === qr.path;
                return (
                  <button
                    key={qr.path}
                    type="button"
                    onClick={() => void loadDirectory(qr.path)}
                    title={qr.path}
                    className={`inline-flex items-center gap-1.5 rounded-lg px-2 py-1 text-[11px] shrink-0 transition-colors ${
                      active
                        ? 'glass-nav-active text-sky-700 font-semibold'
                        : 'glass-control text-slate-600 hover:text-slate-900'
                    }`}
                  >
                    {renderQuickRootIcon(qr)}
                    <span>{qr.label}</span>
                  </button>
                );
              })}
              {rootFolders
                .filter((rf) => !rf.isSimulated)
                .map((rf) => (
                  <button
                    key={rf.id}
                    type="button"
                    onClick={() => void loadDirectory(rf.path)}
                    className={`inline-flex items-center gap-1 rounded-lg px-2 py-1 font-mono text-[11px] shrink-0 transition-colors ${
                      currentPath === rf.path
                        ? 'glass-nav-active text-sky-700 font-semibold'
                        : 'glass-control text-slate-600 hover:text-slate-900'
                    }`}
                  >
                    <FolderCheck className="h-3 w-3 text-emerald-600 shrink-0" />
                    <span>{rf.path}</span>
                  </button>
                ))}
            </div>

            {/* Breadcrumb / Direct Path Input Toolbar */}
            <div className="flex items-center gap-1.5 border-b border-slate-900/10 px-3.5 py-2">
              <button
                type="button"
                disabled={!browse?.parentPath || loadingDir}
                onClick={() => {
                  if (browse?.parentPath) void loadDirectory(browse.parentPath);
                }}
                title="返回上级目录"
                className="glass-control rounded-lg p-1.5 text-slate-700 disabled:opacity-40"
              >
                <ArrowUp className="h-3.5 w-3.5" />
              </button>

              <button
                type="button"
                disabled={loadingDir}
                onClick={() => void loadDirectory(currentPath)}
                title="刷新目录"
                className="glass-control rounded-lg p-1.5 text-slate-700 disabled:opacity-40"
              >
                <RefreshCw
                  className={`h-3.5 w-3.5 ${loadingDir ? 'animate-spin text-sky-600' : ''}`}
                />
              </button>

              <div className="flex-1 min-w-0">
                {editingAddress ? (
                  <form
                    onSubmit={(e) => {
                      e.preventDefault();
                      const clean = addressInput.trim();
                      if (!clean) return;
                      setEditingAddress(false);
                      void loadDirectory(clean);
                    }}
                    className="flex items-center gap-1"
                  >
                    <input
                      ref={addressInputRef}
                      type="text"
                      value={addressInput}
                      onChange={(e) => setAddressInput(e.target.value)}
                      placeholder="粘贴目录或视频文件完整路径..."
                      className="glass-control flex-1 min-w-0 rounded-lg px-2.5 py-1 font-mono text-xs text-slate-900 focus:outline-none focus:border-sky-500/70"
                    />
                    <button
                      type="submit"
                      className="glass-cta rounded-lg px-2.5 py-1 text-xs font-semibold text-white shrink-0"
                    >
                      前往
                    </button>
                  </form>
                ) : (
                  <div className="glass-control flex items-center justify-between gap-1 rounded-lg px-2 py-1">
                    <div className="flex items-center gap-0.5 overflow-x-auto text-xs font-mono no-scrollbar">
                      {breadcrumbs.map((crumb, idx) => {
                        const isLast = idx === breadcrumbs.length - 1;
                        return (
                          <div
                            key={crumb.path}
                            className="inline-flex items-center shrink-0"
                          >
                            {idx > 0 && (
                              <ChevronRight className="h-3 w-3 text-slate-400 mx-0.5" />
                            )}
                            <button
                              type="button"
                              onClick={() => void loadDirectory(crumb.path)}
                              className={`rounded px-1 py-0.5 transition-colors ${
                                isLast
                                  ? 'bg-sky-500/12 text-sky-700 font-semibold'
                                  : 'text-slate-600 hover:text-slate-900'
                              }`}
                            >
                              {crumb.label}
                            </button>
                          </div>
                        );
                      })}
                    </div>

                    <button
                      type="button"
                      onClick={() => {
                        setAddressInput(currentPath);
                        setEditingAddress(true);
                      }}
                      title="手动输入目录或视频文件路径"
                      className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] text-slate-500 hover:text-sky-700 shrink-0"
                    >
                      <FolderInput className="h-3 w-3" />
                      <span>路径</span>
                    </button>
                  </div>
                )}
              </div>
            </div>

            {/* Filter & Directory Scan Bar */}
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-900/10 px-3.5 py-2 text-xs">
              <div className="relative flex-1 min-w-[120px]">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
                <input
                  type="search"
                  value={filterQuery}
                  onChange={(e) => setFilterQuery(e.target.value)}
                  placeholder="筛选文件名..."
                  className="glass-control w-full rounded-lg py-1 pl-8 pr-2 text-xs text-slate-900 placeholder:text-slate-400 focus:outline-none"
                />
              </div>

              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => setVideoOnly((v) => !v)}
                  title="仅展示视频媒体文件与文件夹"
                  className={`inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[11px] border transition-colors ${
                    videoOnly
                      ? 'border-sky-500/30 bg-sky-500/10 text-sky-700 font-medium'
                      : 'border-slate-900/10 text-slate-500 hover:text-slate-800'
                  }`}
                >
                  <FileVideo className="h-3 w-3" />
                  仅视频
                </button>

                <button
                  type="button"
                  onClick={() => {
                    const next = !showHidden;
                    setShowHidden(next);
                    void loadDirectory(currentPath, { hidden: next });
                  }}
                  title="显示隐藏文件与文件夹"
                  className={`inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[11px] border transition-colors ${
                    showHidden
                      ? 'border-sky-500/30 bg-sky-500/10 text-sky-700 font-medium'
                      : 'border-slate-900/10 text-slate-500 hover:text-slate-800'
                  }`}
                >
                  <Eye className="h-3 w-3" />
                </button>

                <button
                  type="button"
                  disabled={loadingDir || inspecting || !browse?.exists}
                  onClick={handleScanCurrentDirectory}
                  title="自动扫描当前目录及分季子目录中的全部视频并智能匹配集号"
                  className="glass-nav-active inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-semibold text-sky-700 hover:bg-sky-500/20 disabled:opacity-40 transition-colors"
                >
                  {inspecting ? (
                    <Loader2 className="h-3 w-3 animate-spin" />
                  ) : (
                    <FolderSearch className="h-3 w-3" />
                  )}
                  扫描目录视频
                </button>
              </div>
            </div>

            {browse?.readWarning && (
              <div className="mx-3 mt-2 flex items-center gap-2 rounded-xl border border-amber-500/25 bg-amber-500/10 px-3 py-1.5 text-[11px] text-amber-800">
                <AlertTriangle className="h-3.5 w-3.5 text-amber-600 shrink-0" />
                <span>{browse.readWarning}</span>
              </div>
            )}

            {/* File & Directory List */}
            <div className="flex-1 overflow-y-auto p-2.5">
              {loadingDir ? (
                <div className="flex items-center justify-center gap-2 py-16 text-xs text-slate-500">
                  <Loader2 className="h-4 w-4 animate-spin text-sky-600" />
                  正在读取本地目录...
                </div>
              ) : visibleEntries.length === 0 ? (
                <div className="flex flex-col items-center justify-center py-14 px-4 text-center space-y-2">
                  <FileVideo className="h-7 w-7 text-slate-300" />
                  <p className="text-xs font-medium text-slate-600">
                    {!browse?.exists
                      ? `路径 ${currentPath} 在本地磁盘不存在`
                      : videoOnly
                        ? '当前目录下暂无可识别的视频文件'
                        : '当前目录为空'}
                  </p>
                  {videoOnly && browse?.exists && (
                    <button
                      type="button"
                      onClick={() => setVideoOnly(false)}
                      className="glass-control rounded-lg px-2.5 py-1 text-[11px] text-sky-700"
                    >
                      显示全部文件类型
                    </button>
                  )}
                </div>
              ) : (
                <div className="divide-y divide-slate-900/[0.06] rounded-xl border border-slate-900/10 overflow-hidden">
                  {visibleEntries.map((entry) => {
                    if (entry.type === 'directory') {
                      return (
                        <button
                          key={entry.path}
                          type="button"
                          onClick={() => void loadDirectory(entry.path)}
                          className="group w-full flex items-center justify-between gap-2 px-3 py-2 text-left text-xs hover:bg-slate-900/[0.04] transition-colors"
                        >
                          <div className="flex items-center gap-2 min-w-0">
                            <Folder className="h-4 w-4 text-sky-600 shrink-0" />
                            <span className="font-mono font-medium text-slate-900 group-hover:text-sky-700 truncate">
                              {entry.name}
                            </span>
                          </div>
                          <ChevronRight className="h-3.5 w-3.5 text-slate-400 group-hover:text-sky-600 shrink-0" />
                        </button>
                      );
                    }

                    const isSelected = selectedFilePathSet.has(entry.path);
                    const isBound = Boolean(entry.boundEpisodeCode);

                    return (
                      <button
                        key={entry.path}
                        type="button"
                        onClick={() => handleToggleEntryFile(entry)}
                        className={`w-full flex items-center justify-between gap-2.5 px-3 py-2 text-left text-xs transition-colors ${
                          isSelected
                            ? 'bg-sky-500/12 text-sky-900'
                            : 'hover:bg-slate-900/[0.04] text-slate-800'
                        }`}
                      >
                        <div className="flex items-center gap-2 min-w-0">
                          <div
                            className={`flex h-4 w-4 shrink-0 items-center justify-center rounded border transition-colors ${
                              isSelected
                                ? 'border-sky-500 bg-sky-500 text-white'
                                : 'border-slate-300 dark:border-slate-600 bg-transparent'
                            }`}
                          >
                            {isSelected && <Check className="h-3 w-3" />}
                          </div>
                          {entry.isMediaFile ? (
                            <FileVideo className="h-4 w-4 text-sky-600 shrink-0" />
                          ) : (
                            <FileText className="h-4 w-4 text-slate-400 shrink-0" />
                          )}
                          <div className="min-w-0">
                            <p
                              title={entry.name}
                              className="font-mono text-xs truncate"
                            >
                              {entry.name}
                            </p>
                            {isBound && (
                              <p className="text-[10px] text-emerald-600 truncate">
                                已绑定 · 《{entry.boundSeriesTitle}》
                                {entry.boundEpisodeCode}
                              </p>
                            )}
                          </div>
                        </div>

                        <span className="font-mono text-[11px] tabular-nums text-slate-500 shrink-0">
                          {formatFileSize(entry.sizeBytes)}
                        </span>
                      </button>
                    );
                  })}
                </div>
              )}
            </div>
          </div>

          {/* ==============================================================
           * Right Pane (7 cols): Pending Bindings & Episode Mapping Editor
           * ============================================================== */}
          <div className="lg:col-span-7 flex flex-col overflow-hidden">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-900/10 px-4 sm:px-5 py-2.5 text-xs">
              <div className="flex items-center gap-2">
                <span className="font-semibold text-slate-900">
                  待绑定映射队列 ({rows.length})
                </span>
                <label className="inline-flex items-center gap-1.5 text-[11px] text-slate-500 cursor-pointer ml-2">
                  <input
                    type="checkbox"
                    checked={recursiveScan}
                    onChange={(e) => setRecursiveScan(e.target.checked)}
                    className="h-3.5 w-3.5 rounded border-slate-300 accent-sky-600"
                  />
                  目录扫描含分季子目录
                </label>
              </div>

              {rows.length > 0 && (
                <button
                  type="button"
                  onClick={() => setRows([])}
                  className="inline-flex items-center gap-1 text-[11px] text-slate-500 hover:text-rose-600 transition-colors"
                >
                  <Trash2 className="h-3 w-3" />
                  清空列表
                </button>
              )}
            </div>

            <div className="flex-1 overflow-y-auto p-4 space-y-3">
              {rows.length === 0 ? (
                <div className="flex h-full min-h-[260px] flex-col items-center justify-center rounded-2xl border border-dashed border-slate-900/15 px-6 py-12 text-center">
                  <div className="flex h-11 w-11 items-center justify-center rounded-2xl bg-sky-500/10 text-sky-600">
                    <Sparkles className="h-5 w-5" />
                  </div>
                  <p className="mt-3 text-sm font-semibold text-slate-900">
                    {lockedEpisode && activeDefaultSeries
                      ? `请在左侧点击要绑定至《${activeDefaultSeries.title}》${lockedEpisodeCode} 的本地视频文件`
                      : '从左侧点击视频文件，或一键「扫描目录视频」批量识别季号与集号'}
                  </p>
                  <p className="mt-1.5 max-w-md text-xs leading-relaxed text-slate-500">
                    支持 <code className="font-mono">.mkv</code> /{' '}
                    <code className="font-mono">.mp4</code> /{' '}
                    <code className="font-mono">.avi</code> /{' '}
                    <code className="font-mono">.ts</code>{' '}
                    等本地媒体文件，自动提取画质层级、字幕组标签与 SxxExx 集数，也支持手动指定任意剧集分集或自动补建新集号。
                  </p>
                </div>
              ) : (
                <AnimatePresence initial={false}>
                  {rows.map((row) => {
                    const targetSer = seriesMap.get(row.seriesId);
                    const sortedSeasons = targetSer
                      ? [...targetSer.seasons].sort(
                          (a, b) => a.seasonNumber - b.seasonNumber
                        )
                      : [];
                    const currentSeasonObj = sortedSeasons.find(
                      (s) => s.seasonNumber === row.seasonNumber
                    );
                    const episodesInSeason = currentSeasonObj
                      ? [...currentSeasonObj.episodes].sort(
                          (a, b) => a.episodeNumber - b.episodeNumber
                        )
                      : [];

                    return (
                      <motion.div
                        key={row.filePath}
                        layout
                        initial={{ opacity: 0, y: 8 }}
                        animate={{ opacity: 1, y: 0 }}
                        exit={{ opacity: 0, scale: 0.98 }}
                        className="glass-panel rounded-2xl p-3.5 space-y-3"
                      >
                        {/* Source File Header */}
                        <div className="flex items-start justify-between gap-3">
                          <div className="min-w-0 flex-1">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <FileVideo className="h-3.5 w-3.5 text-sky-600 shrink-0" />
                              <span className="font-mono text-xs font-semibold text-slate-900 break-all">
                                {row.fileName}
                              </span>
                              <span className="rounded-md bg-slate-900/[0.05] px-1.5 py-0.5 font-mono text-[10px] text-slate-600 shrink-0">
                                {formatFileSize(row.sizeBytes)}
                              </span>
                              {row.useCustomSlot && (
                                <span className="rounded-md border border-sky-500/25 bg-sky-500/10 px-1.5 py-0.5 text-[10px] font-medium text-sky-700 shrink-0">
                                  自动补建分集
                                </span>
                              )}
                              {row.alreadyBoundTo && (
                                <span className="rounded-md border border-amber-500/25 bg-amber-500/10 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 shrink-0">
                                  当前已绑 {row.alreadyBoundTo}
                                </span>
                              )}
                            </div>
                            <p
                              title={row.filePath}
                              className="mt-0.5 font-mono text-[11px] text-slate-400 truncate"
                            >
                              {row.filePath}
                            </p>
                          </div>

                          <button
                            type="button"
                            onClick={() =>
                              setRows((prev) =>
                                prev.filter((x) => x.filePath !== row.filePath)
                              )
                            }
                            aria-label={`移除待绑定文件 ${row.fileName}`}
                            className="rounded-lg p-1 text-slate-400 hover:bg-rose-500/10 hover:text-rose-600 transition-colors shrink-0"
                          >
                            <X className="h-3.5 w-3.5" />
                          </button>
                        </div>

                        {/* Mapping Controls Grid */}
                        <div className="grid grid-cols-1 sm:grid-cols-12 gap-2.5 items-end">
                          {/* Target Series */}
                          <div className="sm:col-span-4 text-xs">
                            <span className="text-[11px] text-slate-500">
                              绑定至剧集
                            </span>
                            <div className="mt-1">
                              <GlassSelect
                                ariaLabel="绑定目标剧集"
                                size="sm"
                                value={row.seriesId}
                                onChange={(nextSerId) => {
                                  const nextSer = seriesMap.get(nextSerId);
                                  updateRow(row.filePath, (cur) => {
                                    if (!nextSer) {
                                      return { ...cur, seriesId: nextSerId };
                                    }
                                    const sea = (nextSer.seasons ?? []).find(
                                      (s) => s.seasonNumber === cur.seasonNumber
                                    );
                                    const ep = sea?.episodes?.find(
                                      (e) =>
                                        e.episodeNumber === cur.episodeNumber
                                    );
                                    if (ep) {
                                      return {
                                        ...cur,
                                        seriesId: nextSerId,
                                        useCustomSlot: false,
                                        episodeId: ep.id,
                                      };
                                    }
                                    const fallback =
                                      nextSer.seasons?.[0]?.episodes?.[0];
                                    if (fallback && !cur.useCustomSlot) {
                                      return {
                                        ...cur,
                                        seriesId: nextSerId,
                                        useCustomSlot: false,
                                        episodeId: fallback.id,
                                        seasonNumber: fallback.seasonNumber,
                                        episodeNumber: fallback.episodeNumber,
                                      };
                                    }
                                    return {
                                      ...cur,
                                      seriesId: nextSerId,
                                      useCustomSlot: true,
                                      episodeId: '',
                                    };
                                  });
                                }}
                                className="w-full"
                                options={seriesList.map((s) => ({
                                  value: s.id,
                                  label: s.title,
                                }))}
                              />
                            </div>
                          </div>

                          {/* Season & Episode Selector (or Custom Season/Episode Inputs) */}
                          {!row.useCustomSlot && sortedSeasons.length > 0 ? (
                            <>
                              <div className="sm:col-span-3 text-xs">
                                <span className="text-[11px] text-slate-500">
                                  分季
                                </span>
                                <div className="mt-1">
                                  <GlassSelect
                                    ariaLabel="选择分季"
                                    size="sm"
                                    value={String(row.seasonNumber)}
                                    onChange={(val) => {
                                      if (val === '__custom__') {
                                        updateRow(row.filePath, (cur) => ({
                                          ...cur,
                                          useCustomSlot: true,
                                          episodeId: '',
                                        }));
                                        return;
                                      }
                                      const nextSn = Number(val);
                                      const sea = sortedSeasons.find(
                                        (s) => s.seasonNumber === nextSn
                                      );
                                      const firstEp = sea?.episodes[0];
                                      updateRow(row.filePath, (cur) => ({
                                        ...cur,
                                        seasonNumber: nextSn,
                                        episodeId: firstEp?.id ?? '',
                                        episodeNumber:
                                          firstEp?.episodeNumber ?? 1,
                                        useCustomSlot: !firstEp,
                                      }));
                                    }}
                                    className="w-full"
                                    options={[
                                      ...sortedSeasons.map((s) => ({
                                        value: String(s.seasonNumber),
                                        label:
                                          s.title || `第 ${s.seasonNumber} 季`,
                                      })),
                                      {
                                        value: '__custom__',
                                        label: '+ 自定义季/集号',
                                      },
                                    ]}
                                  />
                                </div>
                              </div>

                              <div className="sm:col-span-5 text-xs">
                                <span className="text-[11px] text-slate-500">
                                  目标分集
                                </span>
                                <div className="mt-1">
                                  <GlassSelect
                                    ariaLabel="选择分集"
                                    size="sm"
                                    value={row.episodeId}
                                    onChange={(val) => {
                                      if (val === '__custom_ep__') {
                                        const nextEn =
                                          episodesInSeason.length > 0
                                            ? episodesInSeason[
                                                episodesInSeason.length - 1
                                              ].episodeNumber + 1
                                            : 1;
                                        updateRow(row.filePath, (cur) => ({
                                          ...cur,
                                          useCustomSlot: true,
                                          episodeId: '',
                                          episodeNumber: nextEn,
                                        }));
                                        return;
                                      }
                                      const epObj = episodesInSeason.find(
                                        (e) => e.id === val
                                      );
                                      if (epObj) {
                                        updateRow(row.filePath, (cur) => ({
                                          ...cur,
                                          episodeId: epObj.id,
                                          seasonNumber: epObj.seasonNumber,
                                          episodeNumber: epObj.episodeNumber,
                                        }));
                                      }
                                    }}
                                    className="w-full"
                                    options={[
                                      ...episodesInSeason.map((ep) => {
                                        const code = formatEpisodeCode(
                                          ep.seasonNumber,
                                          ep.episodeNumber
                                        );
                                        const stTag =
                                          ep.status === 'downloaded'
                                            ? `[已有 ${ep.quality || '文件'}]`
                                            : ep.status === 'missing'
                                              ? '[缺失]'
                                              : '';
                                        return {
                                          value: ep.id,
                                          label: `${code} · ${ep.title} ${stTag}`.trim(),
                                        };
                                      }),
                                      {
                                        value: '__custom_ep__',
                                        label: '+ 新建其他集号...',
                                      },
                                    ]}
                                  />
                                </div>
                              </div>
                            </>
                          ) : (
                            <div className="sm:col-span-8 flex flex-wrap items-end gap-2 text-xs">
                              <label className="w-20">
                                <span className="text-[11px] text-slate-500">
                                  季号
                                </span>
                                <input
                                  type="number"
                                  min={0}
                                  max={99}
                                  value={row.seasonNumber}
                                  onChange={(e) =>
                                    updateRow(row.filePath, (cur) => ({
                                      ...cur,
                                      seasonNumber: Math.max(
                                        0,
                                        Number(e.target.value) || 0
                                      ),
                                    }))
                                  }
                                  className="glass-control mt-1 w-full rounded-xl px-2.5 py-1.5 font-mono text-xs text-slate-900"
                                />
                              </label>
                              <label className="w-20">
                                <span className="text-[11px] text-slate-500">
                                  集号
                                </span>
                                <input
                                  type="number"
                                  min={1}
                                  max={9999}
                                  value={row.episodeNumber}
                                  onChange={(e) =>
                                    updateRow(row.filePath, (cur) => ({
                                      ...cur,
                                      episodeNumber: Math.max(
                                        1,
                                        Number(e.target.value) || 1
                                      ),
                                    }))
                                  }
                                  className="glass-control mt-1 w-full rounded-xl px-2.5 py-1.5 font-mono text-xs text-slate-900"
                                />
                              </label>
                              <label className="flex-1 min-w-[110px]">
                                <span className="text-[11px] text-slate-500">
                                  分集标题（选填）
                                </span>
                                <input
                                  type="text"
                                  value={row.episodeTitle}
                                  onChange={(e) =>
                                    updateRow(row.filePath, (cur) => ({
                                      ...cur,
                                      episodeTitle: e.target.value,
                                    }))
                                  }
                                  placeholder={`第 ${row.episodeNumber} 集`}
                                  className="glass-control mt-1 w-full rounded-xl px-2.5 py-1.5 text-xs text-slate-900"
                                />
                              </label>
                              {sortedSeasons.length > 0 && (
                                <button
                                  type="button"
                                  onClick={() => {
                                    const firstEp =
                                      sortedSeasons[0]?.episodes[0];
                                    if (firstEp) {
                                      updateRow(row.filePath, (cur) => ({
                                        ...cur,
                                        useCustomSlot: false,
                                        episodeId: firstEp.id,
                                        seasonNumber: firstEp.seasonNumber,
                                        episodeNumber: firstEp.episodeNumber,
                                      }));
                                    }
                                  }}
                                  className="glass-control rounded-xl px-2.5 py-1.5 text-[11px] text-sky-700 whitespace-nowrap"
                                >
                                  选已有分集
                                </button>
                              )}
                            </div>
                          )}
                        </div>

                        {/* Quality, Release Group & Organization Target Preview */}
                        <div className="grid grid-cols-1 sm:grid-cols-12 gap-2.5 items-center pt-1 border-t border-slate-900/[0.06]">
                          <div className="sm:col-span-4 flex items-center gap-2 text-xs">
                            <span className="text-[11px] text-slate-500 shrink-0">
                              画质：
                            </span>
                            <GlassSelect
                              ariaLabel="画质层级"
                              size="sm"
                              mono
                              value={row.quality}
                              onChange={(val) =>
                                updateRow(row.filePath, (cur) => ({
                                  ...cur,
                                  quality: val as QualityTier,
                                }))
                              }
                              className="flex-1"
                              options={ALL_QUALITIES.map((q) => ({
                                value: q,
                                label: q,
                              }))}
                            />
                          </div>

                          <div className="sm:col-span-4 flex items-center gap-2 text-xs">
                            <span className="text-[11px] text-slate-500 shrink-0">
                              发布组：
                            </span>
                            <input
                              type="text"
                              value={row.releaseGroup}
                              onChange={(e) =>
                                updateRow(row.filePath, (cur) => ({
                                  ...cur,
                                  releaseGroup: e.target.value,
                                }))
                              }
                              placeholder="LOCAL / 字幕组"
                              className="glass-control flex-1 min-w-0 rounded-xl px-2.5 py-1 font-mono text-xs text-slate-900"
                            />
                          </div>

                          <div className="sm:col-span-4 text-right text-[11px] text-slate-500 truncate">
                            {bindMode === 'inplace' ? (
                              <span className="inline-flex items-center gap-1 text-emerald-600 font-medium">
                                <CheckCircle2 className="h-3 w-3" />
                                原位直连（保留源路径）
                              </span>
                            ) : targetSer ? (
                              <span
                                title={`将整理至 ${targetSer.rootFolder}/${targetSer.title}`}
                                className="font-mono text-sky-700 truncate"
                              >
                                → {targetSer.rootFolder}/{targetSer.title}
                              </span>
                            ) : null}
                          </div>
                        </div>
                      </motion.div>
                    );
                  })}
                </AnimatePresence>
              )}
            </div>
          </div>
        </div>

        {/* Footer: Alerts, Summary & Confirm Action */}
        <div className="border-t border-slate-900/10 bg-slate-900/[0.025] px-5 sm:px-6 py-3.5 space-y-2.5">
          {hasSimulatedRootWarning && (
            <div className="flex items-center justify-between gap-3 rounded-xl border border-amber-500/25 bg-amber-500/10 px-3.5 py-2 text-xs text-amber-800">
              <div className="flex items-center gap-2">
                <AlertTriangle className="h-3.5 w-3.5 text-amber-600 shrink-0" />
                <span>
                  所选剧集的根目录位于虚拟路径（如 <code className="font-mono">/media/*</code>），在当前机器无物理写入权限；建议切换为「原位直连绑定」或先修改剧集根目录。
                </span>
              </div>
              <button
                type="button"
                onClick={() => setBindMode('inplace')}
                className="glass-control rounded-lg px-2.5 py-1 text-[11px] font-semibold text-sky-700 shrink-0"
              >
                切回原位直连
              </button>
            </div>
          )}

          {errorMsg && (
            <div
              role="alert"
              className="flex items-center gap-2 rounded-xl border border-rose-500/25 bg-rose-500/10 px-3.5 py-2 text-xs text-rose-700"
            >
              <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
              <span>{errorMsg}</span>
            </div>
          )}

          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div className="text-xs text-slate-600">
              {rows.length > 0 ? (
                <span>
                  已选{' '}
                  <strong className="font-mono text-slate-900">
                    {rows.length}
                  </strong>{' '}
                  个本地文件（共{' '}
                  <span className="font-mono tabular-nums">
                    {totalSelectedGB.toFixed(2)} GB
                  </span>
                  ） · 模式：
                  <span className="font-medium text-sky-700 ml-0.5">
                    {BIND_MODES.find((m) => m.id === bindMode)?.label}
                  </span>
                </span>
              ) : (
                <span className="text-slate-500">
                  点击左侧文件加入绑定队列，或在路径栏直接粘贴本地视频完整路径
                </span>
              )}
            </div>

            <div className="flex items-center justify-end gap-2.5">
              <button
                type="button"
                onClick={onClose}
                className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 whitespace-nowrap"
              >
                取消
              </button>
              <button
                type="button"
                disabled={submitting || rows.length === 0}
                onClick={handleConfirmBind}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white transition-all whitespace-nowrap disabled:opacity-45 disabled:cursor-not-allowed"
              >
                {submitting ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Plus className="h-3.5 w-3.5" />
                )}
                {submitting
                  ? '正在绑定入库...'
                  : rows.length > 0
                    ? `确认绑定 (${rows.length})`
                    : '确认绑定'}
              </button>
            </div>
          </div>
        </div>
      </motion.div>
    </motion.div>
  );
}
