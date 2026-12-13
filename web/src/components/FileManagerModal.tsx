import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  Check,
  CheckCircle2,
  CheckSquare,
  ChevronRight,
  ClipboardPaste,
  Copy,
  Eye,
  EyeOff,
  FileText,
  Film,
  Folder,
  FolderCheck,
  FolderMinus,
  FolderInput,
  FolderOpen,
  FolderPlus,
  HardDrive,
  Home,
  LayoutGrid,
  Link2,
  List,
  Loader2,
  Lock,
  Pencil,
  RefreshCw,
  Scissors,
  Search,
  Server,
  Sparkles,
  Square,
  Trash2,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import {
  ALL_QUALITIES,
  type BootstrapPayload,
  type FileSystemBrowsePayload,
  type FileSystemEntry,
  type FileSystemQuickRoot,
  type ManualBindCandidate,
  type ManualBindItemInput,
  type ManualBindMode,
  type MediaNamingConfig,
  type QualityTier,
  type RootFolder,
  type Series,
} from '@/types';
import { FolderCleanupModal } from './FolderCleanupModal';
import { GlassSelect } from './GlassSelect';

export type FileManagerMode = 'manage' | 'pick';

export interface FileManagerModalProps {
  mode?: FileManagerMode;
  rootFolders: RootFolder[];
  series?: Series[];
  naming?: MediaNamingConfig;
  initialPath?: string;
  allowSelectExisting?: boolean;
  selectPathOnly?: boolean;
  isAdmin?: boolean;
  canEdit?: boolean;
  onClose: () => void;
  onAddRootFolder: (payload: {
    path: string;
    totalSpaceGB?: number;
    createIfMissing?: boolean;
  }) => Promise<RootFolder | void>;
  onDeleteRootFolder?: (id: string) => Promise<void>;
  onSelectPath?: (path: string) => void;
  onOpenAIScanPath?: (path: string) => void;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onNotify?: (message: string) => void;
}

type EntryFilterTab = 'all' | 'dirs' | 'media';
type ViewLayoutMode = 'list' | 'grid';
type ActivePane = 'explorer' | 'bind';

interface ClipboardState {
  mode: 'copy' | 'move';
  paths: string[];
  sourceDir: string;
}

interface EditableBindRow {
  filePath: string;
  fileName: string;
  sizeGB: number;
  selected: boolean;
  seriesId: string;
  seasonNumber: number;
  episodeNumber: number;
  episodeId: string;
  quality: QualityTier;
  releaseGroup: string;
  matchConfidence: string;
  alreadyBoundTo?: string;
  targetPreviewPath?: string;
}

const BIND_MODES: ReadonlyArray<{
  id: ManualBindMode;
  label: string;
  desc: string;
}> = [
  {
    id: 'hardlink',
    label: '硬链接整理',
    desc: '零双倍空间占用，按剧脉命名模板硬链接归档至媒体库目录（推荐 PT 保种）',
  },
  {
    id: 'inplace',
    label: '原位直连',
    desc: '不移动或改名磁盘原文件，直接将该绝对路径关联至对应剧集分集',
  },
  {
    id: 'move',
    label: '移动并重命名',
    desc: '将原文件直接迁移并重命名到剧集标准季目录中',
  },
  {
    id: 'copy',
    label: '复制并重命名',
    desc: '保留源文件副本，复制一份规范命名的媒体文件至剧集目录',
  },
];

function formatCapacity(gb: number): string {
  if (gb >= 1000) {
    return `${(gb / 1000).toFixed(2)} TB`;
  }
  return `${gb.toFixed(1)} GB`;
}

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

function computePathDepth(p: string): number {
  if (!p || p === '/') return 0;
  return p.split('/').filter(Boolean).length;
}

export function FileManagerModal({
  mode = 'manage',
  rootFolders,
  series = [],
  naming,
  initialPath = '',
  allowSelectExisting = false,
  selectPathOnly = false,
  isAdmin = true,
  canEdit = true,
  onClose,
  onAddRootFolder,
  onDeleteRootFolder,
  onSelectPath,
  onOpenAIScanPath,
  onBootstrapUpdated,
  onNotify,
}: FileManagerModalProps) {
  const isPicker = mode === 'pick';

  // Pane & navigation transition state
  const [activePane, setActivePane] = useState<ActivePane>('explorer');
  const [browse, setBrowse] = useState<FileSystemBrowsePayload | null>(null);
  const [initialLoading, setInitialLoading] = useState(true);
  const [navigating, setNavigating] = useState(false);
  const [navMotion, setNavMotion] = useState<{
    axis: 'x' | 'y';
    dir: 1 | -1;
  }>({ axis: 'x', dir: 1 });
  const [hasNavigatedDir, setHasNavigatedDir] = useState(false);

  // Browser history stack for Back / Forward transitions
  const [historyStack, setHistoryStack] = useState<string[]>([]);
  const [historyIndex, setHistoryIndex] = useState(-1);
  const historyRef = useRef<{ stack: string[]; idx: number }>({
    stack: [],
    idx: -1,
  });

  // View & filter options
  const [includeFiles, setIncludeFiles] = useState<boolean>(!isPicker);
  const [showHidden, setShowHidden] = useState(false);
  const [entryFilter, setEntryFilter] = useState<EntryFilterTab>('all');
  const [viewLayout, setViewLayout] = useState<ViewLayoutMode>('list');
  const [filterQuery, setFilterQuery] = useState('');

  // Sliding pill indicators
  const [bindFilterTabs, filterRect, filterAnimate] =
    useSlidingIndicator(entryFilter);
  const [bindLayoutTabs, layoutRect, layoutAnimate] =
    useSlidingIndicator(viewLayout);
  const [bindModeTabs, bindModeRect, bindModeAnimate] =
    useSlidingIndicator(activePane);

  // Selection, clipboard, inline rename & delete state
  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [clipboard, setClipboard] = useState<ClipboardState | null>(null);
  const [pasteOverwrite, setPasteOverwrite] = useState(false);
  const [transferring, setTransferring] = useState(false);

  const [renamingPath, setRenamingPath] = useState<string | null>(null);
  const [renameValue, setRenameValue] = useState('');
  const [renameSubmitting, setRenameSubmitting] = useState(false);
  const renameInputRef = useRef<HTMLInputElement | null>(null);

  const [confirmDeletePaths, setConfirmDeletePaths] = useState<string[] | null>(
    null
  );
  const [deleteSubmitting, setDeleteSubmitting] = useState(false);

  // Address bar editing state
  const [editingAddress, setEditingAddress] = useState(false);
  const [addressInput, setAddressInput] = useState(initialPath);
  const addressInputRef = useRef<HTMLInputElement | null>(null);
  const breadcrumbScrollRef = useRef<HTMLDivElement | null>(null);

  // Inline mkdir state
  const [creatingFolder, setCreatingFolder] = useState(false);
  const [newFolderName, setNewFolderName] = useState('');
  const [enterAfterCreate, setEnterAfterCreate] = useState(isPicker);
  const [mkdirSubmitting, setMkdirSubmitting] = useState(false);
  const newFolderInputRef = useRef<HTMLInputElement | null>(null);

  // Root folder mount / virtual NAS capacity state
  const [virtualTotalGB, setVirtualTotalGB] = useState(8000);
  const [submittingMount, setSubmittingMount] = useState(false);
  const [unmountingId, setUnmountingId] = useState<string | null>(null);
  const [cleanupOpen, setCleanupOpen] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');
  const [statusBanner, setStatusBanner] = useState<string | null>(null);

  // Manual Media Bind state
  const [bindMode, setBindMode] = useState<ManualBindMode>('hardlink');
  const [bindRecursive, setBindRecursive] = useState(true);
  const [bindTargetPaths, setBindTargetPaths] = useState<string[]>([]);
  const [bindScanDir, setBindScanDir] = useState<string>('');
  const [bindLoading, setBindLoading] = useState(false);
  const [bindSubmitting, setBindSubmitting] = useState(false);
  const [bindRows, setBindRows] = useState<EditableBindRow[]>([]);
  const [bindMethodTabs, bindMethodRect, bindMethodAnimate] =
    useSlidingIndicator(bindMode);

  const flashBanner = useCallback((msg: string) => {
    setStatusBanner(msg);
  }, []);

  useEffect(() => {
    if (!statusBanner) return;
    const t = window.setTimeout(() => setStatusBanner(null), 3600);
    return () => window.clearTimeout(t);
  }, [statusBanner]);

  const currentPath = browse?.currentPath || '/';

  const loadDirectory = useCallback(
    async (
      targetPath: string,
      opts?: {
        files?: boolean;
        hidden?: boolean;
        historyAction?: 'push' | 'replace' | 'traverse';
        traverseIdx?: number;
        motionHint?: { axis: 'x' | 'y'; dir: 1 | -1 };
      }
    ) => {
      const prevPath = browse?.currentPath;
      const effectiveFiles = opts?.files ?? includeFiles;
      const effectiveHidden = opts?.hidden ?? showHidden;

      if (prevPath && prevPath !== targetPath) {
        if (opts?.motionHint) {
          setNavMotion(opts.motionHint);
        } else {
          const prevDepth = computePathDepth(prevPath);
          const nextDepth = computePathDepth(targetPath);
          setNavMotion({
            axis: 'x',
            dir: nextDepth >= prevDepth ? 1 : -1,
          });
        }
        setHasNavigatedDir(true);
      }

      setNavigating(true);
      setErrorMsg('');

      try {
        const res = await api.browseFileSystem({
          path: targetPath,
          includeFiles: effectiveFiles,
          showHidden: effectiveHidden,
        });
        const resolved = res.browse.currentPath;
        setBrowse(res.browse);
        setAddressInput(resolved);
        setFilterQuery('');
        setSelectedPaths([]);
        setRenamingPath(null);
        setConfirmDeletePaths(null);

        const action = opts?.historyAction ?? 'push';
        if (action === 'traverse' && typeof opts?.traverseIdx === 'number') {
          historyRef.current.idx = opts.traverseIdx;
          setHistoryIndex(opts.traverseIdx);
        } else if (action === 'replace') {
          const nextStack = [...historyRef.current.stack];
          const curIdx = Math.max(0, historyRef.current.idx);
          nextStack[curIdx] = resolved;
          historyRef.current = { stack: nextStack, idx: curIdx };
          setHistoryStack(nextStack);
          setHistoryIndex(curIdx);
        } else {
          const curStack = historyRef.current.stack;
          const curIdx = historyRef.current.idx;
          if (curIdx >= 0 && curStack[curIdx] === resolved) {
            // Same directory refresh; preserve history stack
          } else {
            const nextStack = [...curStack.slice(0, curIdx + 1), resolved];
            const nextIdx = nextStack.length - 1;
            historyRef.current = { stack: nextStack, idx: nextIdx };
            setHistoryStack(nextStack);
            setHistoryIndex(nextIdx);
          }
        }
      } catch (err) {
        setErrorMsg(
          err instanceof Error ? err.message : '读取服务端目录列表失败'
        );
      } finally {
        setInitialLoading(false);
        setNavigating(false);
      }
    },
    [browse?.currentPath, includeFiles, showHidden]
  );

  useEffect(() => {
    void loadDirectory(initialPath, {
      files: !isPicker,
      historyAction: 'push',
    });
    // Only run on initial mount
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (editingAddress) {
      addressInputRef.current?.focus();
      addressInputRef.current?.select();
    }
  }, [editingAddress]);

  useEffect(() => {
    if (creatingFolder) {
      newFolderInputRef.current?.focus();
    }
  }, [creatingFolder]);

  useEffect(() => {
    if (renamingPath) {
      renameInputRef.current?.focus();
      renameInputRef.current?.select();
    }
  }, [renamingPath]);

  useEffect(() => {
    if (breadcrumbScrollRef.current) {
      breadcrumbScrollRef.current.scrollLeft =
        breadcrumbScrollRef.current.scrollWidth;
    }
  }, [currentPath, editingAddress]);

  // Intercept Escape so closing active drawers/inputs doesn't close parent modals underneath
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (cleanupOpen) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        if (renamingPath) {
          setRenamingPath(null);
          setRenameValue('');
        } else if (confirmDeletePaths) {
          setConfirmDeletePaths(null);
        } else if (creatingFolder) {
          setCreatingFolder(false);
          setNewFolderName('');
        } else if (editingAddress) {
          setEditingAddress(false);
          if (browse) setAddressInput(browse.currentPath);
        } else if (activePane === 'bind') {
          setActivePane('explorer');
        } else if (selectedPaths.length > 0) {
          setSelectedPaths([]);
        } else {
          onClose();
        }
      }
    };
    window.addEventListener('keydown', handleKeyDown, true);
    return () => window.removeEventListener('keydown', handleKeyDown, true);
  }, [
    activePane,
    browse,
    cleanupOpen,
    confirmDeletePaths,
    creatingFolder,
    editingAddress,
    onClose,
    renamingPath,
    selectedPaths.length,
  ]);

  const canGoBack = historyIndex > 0;
  const canGoForward =
    historyIndex >= 0 && historyIndex < historyStack.length - 1;

  const handleGoBack = () => {
    if (!canGoBack || navigating) return;
    const targetIdx = historyIndex - 1;
    void loadDirectory(historyStack[targetIdx], {
      historyAction: 'traverse',
      traverseIdx: targetIdx,
      motionHint: { axis: 'x', dir: -1 },
    });
  };

  const handleGoForward = () => {
    if (!canGoForward || navigating) return;
    const targetIdx = historyIndex + 1;
    void loadDirectory(historyStack[targetIdx], {
      historyAction: 'traverse',
      traverseIdx: targetIdx,
      motionHint: { axis: 'x', dir: 1 },
    });
  };

  const mountedByPath = useMemo(() => {
    const map = new Map<string, RootFolder>();
    for (const rf of rootFolders) {
      const clean = rf.path.replace(/\/+$/, '') || '/';
      map.set(clean, rf);
    }
    return map;
  }, [rootFolders]);

  const currentMountedRoot = mountedByPath.get(currentPath);
  const isCurrentMounted =
    Boolean(currentMountedRoot) || Boolean(browse?.alreadyMounted);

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

  const filteredEntries = useMemo(() => {
    if (!browse) return [];
    const q = filterQuery.trim().toLowerCase();
    return browse.entries.filter((e) => {
      if (entryFilter === 'dirs' && e.type !== 'directory') return false;
      if (entryFilter === 'media' && e.type === 'file' && !e.isMediaFile) {
        return false;
      }
      if (entryFilter === 'media' && e.type === 'directory') {
        // Keep directories only if query matches, or hide directories in pure media view unless empty
        return false;
      }
      if (q && !e.name.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [browse, entryFilter, filterQuery]);

  const dirCount = useMemo(
    () => (browse?.entries ?? []).filter((e) => e.type === 'directory').length,
    [browse]
  );

  const fileCount = useMemo(
    () => (browse?.entries ?? []).filter((e) => e.type === 'file').length,
    [browse]
  );

  const mediaCount = useMemo(
    () =>
      (browse?.entries ?? []).filter((e) => e.type === 'file' && e.isMediaFile)
        .length,
    [browse]
  );

  const selectedEntries = useMemo(() => {
    if (!browse || selectedPaths.length === 0) return [];
    const set = new Set(selectedPaths);
    return browse.entries.filter((e) => set.has(e.path));
  }, [browse, selectedPaths]);

  const toggleSelectEntry = (path: string) => {
    setSelectedPaths((prev) =>
      prev.includes(path) ? prev.filter((p) => p !== path) : [...prev, path]
    );
  };

  const toggleSelectAllVisible = () => {
    if (filteredEntries.length === 0) return;
    const allSelected = filteredEntries.every((e) =>
      selectedPaths.includes(e.path)
    );
    if (allSelected) {
      setSelectedPaths([]);
    } else {
      setSelectedPaths(filteredEntries.map((e) => e.path));
    }
  };

  const handleFilterTabChange = (next: EntryFilterTab) => {
    setEntryFilter(next);
    if (next !== 'dirs' && !includeFiles) {
      setIncludeFiles(true);
      void loadDirectory(currentPath, {
        files: true,
        hidden: showHidden,
        historyAction: 'replace',
      });
    }
  };

  const handleToggleFiles = () => {
    const next = !includeFiles;
    setIncludeFiles(next);
    if (!next && entryFilter === 'media') {
      setEntryFilter('all');
    }
    void loadDirectory(currentPath, {
      files: next,
      hidden: showHidden,
      historyAction: 'replace',
    });
  };

  const handleToggleHidden = () => {
    const next = !showHidden;
    setShowHidden(next);
    void loadDirectory(currentPath, {
      files: includeFiles,
      hidden: next,
      historyAction: 'replace',
    });
  };

  const handleAddressSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const clean = addressInput.trim();
    if (!clean) return;
    setEditingAddress(false);
    void loadDirectory(clean, { historyAction: 'push' });
  };

  const handleCreateSubfolder = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleanName = newFolderName.trim();
    if (!cleanName) {
      setErrorMsg('请输入新文件夹名称');
      return;
    }
    setMkdirSubmitting(true);
    setErrorMsg('');
    try {
      const res = await api.createFileSystemDirectory({
        parentPath: currentPath,
        name: cleanName,
        includeFiles,
        showHidden,
        stayInParent: !enterAfterCreate,
      });
      setBrowse(res.browse);
      setAddressInput(res.browse.currentPath);
      setNewFolderName('');
      setCreatingFolder(false);
      if (enterAfterCreate) {
        const nextStack = [
          ...historyRef.current.stack.slice(0, historyRef.current.idx + 1),
          res.browse.currentPath,
        ];
        historyRef.current = { stack: nextStack, idx: nextStack.length - 1 };
        setHistoryStack(nextStack);
        setHistoryIndex(nextStack.length - 1);
      } else {
        setSelectedPaths([res.createdPath]);
      }
      flashBanner(`已新建文件夹「${cleanName}」`);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '新建文件夹失败');
    } finally {
      setMkdirSubmitting(false);
    }
  };

  const handleCreateMissingCurrentPath = async () => {
    if (!browse || browse.exists) return;
    setMkdirSubmitting(true);
    setErrorMsg('');
    try {
      const res = await api.createFileSystemDirectory({
        path: browse.currentPath,
        includeFiles,
        showHidden,
      });
      setBrowse(res.browse);
      setAddressInput(res.browse.currentPath);
      flashBanner(`已创建本地目录 ${res.createdPath}`);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '创建目录失败');
    } finally {
      setMkdirSubmitting(false);
    }
  };

  const beginRename = (entry: FileSystemEntry) => {
    setRenamingPath(entry.path);
    setRenameValue(entry.name);
    setErrorMsg('');
  };

  const handleRenameSubmit = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!renamingPath) return;
    const cleanName = renameValue.trim();
    if (!cleanName) {
      setErrorMsg('名称不能为空');
      return;
    }
    setRenameSubmitting(true);
    setErrorMsg('');
    try {
      const res = await api.renameFileSystemEntry({
        path: renamingPath,
        newName: cleanName,
        browsePath: currentPath,
        includeFiles,
        showHidden,
      });
      setBrowse(res.browse);
      if (res.bootstrap) {
        onBootstrapUpdated?.(res.bootstrap);
      }
      setRenamingPath(null);
      setRenameValue('');
      setSelectedPaths([res.renamedPath]);
      flashBanner(`已重命名为「${cleanName}」`);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '重命名失败');
    } finally {
      setRenameSubmitting(false);
    }
  };

  const stageClipboard = (clipMode: 'copy' | 'move', paths: string[]) => {
    if (paths.length === 0) return;
    setClipboard({
      mode: clipMode,
      paths,
      sourceDir: currentPath,
    });
    setErrorMsg('');
    flashBanner(
      clipMode === 'copy'
        ? `已复制 ${paths.length} 个项目，进入目标目录后可点击粘贴`
        : `已剪切 ${paths.length} 个项目，进入目标目录后可点击移动至此`
    );
  };

  const handlePasteHere = async () => {
    if (!clipboard || clipboard.paths.length === 0) return;
    setTransferring(true);
    setErrorMsg('');
    try {
      const res = await api.transferFileSystemEntries({
        mode: clipboard.mode,
        sourcePaths: clipboard.paths,
        destDir: currentPath,
        overwrite: pasteOverwrite,
        includeFiles,
        showHidden,
      });
      setBrowse(res.browse);
      if (res.bootstrap) {
        onBootstrapUpdated?.(res.bootstrap);
      }
      const label = clipboard.mode === 'copy' ? '复制粘贴' : '移动';
      const msg = `已成功${label} ${res.transferredCount} 个项目至 ${currentPath}`;
      flashBanner(msg);
      onNotify?.(msg);
      if (clipboard.mode === 'move') {
        setClipboard(null);
      }
      setSelectedPaths([]);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '文件传输操作失败');
    } finally {
      setTransferring(false);
    }
  };

  const handleConfirmDelete = async () => {
    if (!confirmDeletePaths || confirmDeletePaths.length === 0) return;
    setDeleteSubmitting(true);
    setErrorMsg('');
    try {
      const res = await api.deleteFileSystemEntries({
        paths: confirmDeletePaths,
        browsePath: currentPath,
        includeFiles,
        showHidden,
      });
      setBrowse(res.browse);
      if (res.bootstrap) {
        onBootstrapUpdated?.(res.bootstrap);
      }
      const msg = `已从磁盘移除 ${res.deletedCount} 个项目`;
      flashBanner(msg);
      onNotify?.(msg);
      setConfirmDeletePaths(null);
      setSelectedPaths([]);
      if (clipboard) {
        const deletedSet = new Set(confirmDeletePaths);
        const remaining = clipboard.paths.filter((p) => !deletedSet.has(p));
        setClipboard(
          remaining.length > 0 ? { ...clipboard, paths: remaining } : null
        );
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '删除失败');
    } finally {
      setDeleteSubmitting(false);
    }
  };

  const handleMountDirectory = async (targetDirPath: string) => {
    setSubmittingMount(true);
    setErrorMsg('');
    try {
      const isCurrent = targetDirPath === currentPath;
      const shouldCreateLocal =
        isCurrent &&
        Boolean(browse && !browse.exists && browse.parentWritable && !browse.isSimulated);
      await onAddRootFolder({
        path: targetDirPath,
        totalSpaceGB:
          isCurrent && browse?.isSimulated
            ? Math.max(100, Number(virtualTotalGB) || 8000)
            : undefined,
        createIfMissing: shouldCreateLocal,
      });
      await loadDirectory(currentPath, { historyAction: 'replace' });
      flashBanner(`已挂载媒体库根目录 ${targetDirPath}`);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '挂载存储路径失败');
    } finally {
      setSubmittingMount(false);
    }
  };

  const handleUnmountRootFolder = async (rf: RootFolder) => {
    if (!onDeleteRootFolder) return;
    setUnmountingId(rf.id);
    setErrorMsg('');
    try {
      await onDeleteRootFolder(rf.id);
      await loadDirectory(currentPath, { historyAction: 'replace' });
      flashBanner(`已取消挂载 ${rf.path}`);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '取消挂载失败');
    } finally {
      setUnmountingId(null);
    }
  };

  const handlePickerConfirm = async () => {
    if (!browse) return;

    if (selectPathOnly) {
      if (!browse.exists) {
        setErrorMsg('所选目录不存在，请先创建或进入有效目录');
        return;
      }
      onSelectPath?.(currentPath);
      onClose();
      return;
    }

    if (isCurrentMounted) {
      if (allowSelectExisting) {
        onSelectPath?.(currentPath);
        onClose();
      } else {
        setErrorMsg('该路径已在媒体库根目录列表中，请选择其他目录');
      }
      return;
    }

    setSubmittingMount(true);
    setErrorMsg('');
    try {
      const shouldCreateLocal =
        !browse.exists && browse.parentWritable && !browse.isSimulated;
      await onAddRootFolder({
        path: currentPath,
        totalSpaceGB: browse.isSimulated
          ? Math.max(100, Number(virtualTotalGB) || 8000)
          : undefined,
        createIfMissing: shouldCreateLocal,
      });
      onSelectPath?.(currentPath);
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '添加存储路径失败');
    } finally {
      setSubmittingMount(false);
    }
  };

  // ============================================================================
  // Manual Media Bind Scanning & Execution
  // ============================================================================

  const mapCandidatesToRows = useCallback(
    (candidates: ManualBindCandidate[]): EditableBindRow[] => {
      const fallbackSeriesId = series[0]?.id ?? '';
      return candidates.map((c) => {
        const sid = c.matchedSeriesId || fallbackSeriesId;
        const matchedSer = series.find((s) => s.id === sid);
        const sn =
          typeof c.matchedSeason === 'number' && c.matchedSeason >= 0
            ? c.matchedSeason
            : matchedSer?.seasons[0]?.seasonNumber ?? 1;
        const en =
          c.matchedEpisode && c.matchedEpisode > 0 ? c.matchedEpisode : 1;
        return {
          filePath: c.filePath,
          fileName: c.fileName,
          sizeGB: c.sizeGB,
          selected: c.isMediaFile,
          seriesId: sid,
          seasonNumber: sn,
          episodeNumber: en,
          episodeId: c.matchedEpisodeId ?? '',
          quality: c.detectedQuality || 'WEBDL-1080p',
          releaseGroup: c.detectedGroup || 'LOCAL',
          matchConfidence: c.matchConfidence || 'unmatched',
          alreadyBoundTo: c.alreadyBoundTo,
          targetPreviewPath: c.targetPreviewPath,
        };
      });
    },
    [series]
  );

  const runBindPreview = useCallback(
    async (opts: {
      paths?: string[];
      dirPath?: string;
      nextMode?: ManualBindMode;
      recursive?: boolean;
    }) => {
      const effectiveMode = opts.nextMode ?? bindMode;
      const effectiveRec = opts.recursive ?? bindRecursive;
      const paths = opts.paths ?? bindTargetPaths;
      const dir = opts.dirPath ?? bindScanDir;

      setBindLoading(true);
      setErrorMsg('');
      try {
        const res = await api.previewManualBind({
          filePaths: paths.length > 0 ? paths : undefined,
          dirPath: paths.length === 0 ? dir || currentPath : undefined,
          recursive: effectiveRec,
          mediaOnly: paths.length === 0,
          mode: effectiveMode,
        });
        setBindRows(mapCandidatesToRows(res.candidates));
      } catch (err) {
        setErrorMsg(
          err instanceof Error ? err.message : '扫描本地视频文件失败'
        );
      } finally {
        setBindLoading(false);
      }
    },
    [
      bindMode,
      bindRecursive,
      bindScanDir,
      bindTargetPaths,
      currentPath,
      mapCandidatesToRows,
    ]
  );

  const openBindPaneForSelection = (explicitPaths?: string[]) => {
    const targets =
      explicitPaths && explicitPaths.length > 0
        ? explicitPaths
        : selectedPaths;
    if (targets.length > 0) {
      setBindTargetPaths(targets);
      setBindScanDir('');
      setActivePane('bind');
      void runBindPreview({ paths: targets, dirPath: '' });
    } else {
      setBindTargetPaths([]);
      setBindScanDir(currentPath);
      setActivePane('bind');
      void runBindPreview({ paths: [], dirPath: currentPath });
    }
  };

  const handleExecuteManualBind = async () => {
    const activeRows = bindRows.filter((r) => r.selected);
    if (activeRows.length === 0) {
      setErrorMsg('请至少勾选一个需要绑定入库的视频文件');
      return;
    }
    for (const r of activeRows) {
      if (!r.seriesId) {
        setErrorMsg(`请先为「${r.fileName}」指定目标剧集`);
        return;
      }
      if (r.episodeNumber <= 0) {
        setErrorMsg(`请为「${r.fileName}」填写有效集号`);
        return;
      }
    }

    const items: ManualBindItemInput[] = activeRows.map((r) => {
      const ser = series.find((s) => s.id === r.seriesId);
      const exactEp = (ser?.seasons ?? [])
        .find((sea) => sea.seasonNumber === r.seasonNumber)
        ?.episodes?.find((ep) => ep.episodeNumber === r.episodeNumber);
      return {
        filePath: r.filePath,
        seriesId: r.seriesId,
        episodeId: exactEp?.id,
        seasonNumber: r.seasonNumber,
        episodeNumber: r.episodeNumber,
        quality: r.quality,
        releaseGroup: r.releaseGroup,
      };
    });

    setBindSubmitting(true);
    setErrorMsg('');
    try {
      const res = await api.manualBindFiles({
        mode: bindMode,
        items,
      });
      onBootstrapUpdated?.(res.bootstrap);
      const msg = `已成功将 ${res.result.boundCount} 个本地媒体文件绑定入库`;
      onNotify?.(msg);
      flashBanner(msg);
      setActivePane('explorer');
      await loadDirectory(currentPath, {
        files: true,
        historyAction: 'replace',
      });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '手动绑定入库失败');
    } finally {
      setBindSubmitting(false);
    }
  };

  const renderQuickRootIcon = (item: FileSystemQuickRoot) => {
    if (item.category === 'nas') {
      return <Server className="h-3.5 w-3.5 text-indigo-500 shrink-0" />;
    }
    if (item.category === 'volume') {
      return <HardDrive className="h-3.5 w-3.5 text-emerald-600 shrink-0" />;
    }
    if (item.label.includes('主目录')) {
      return <Home className="h-3.5 w-3.5 text-sky-600 shrink-0" />;
    }
    return <HardDrive className="h-3.5 w-3.5 text-sky-600 shrink-0" />;
  };

  const displayTotalGB =
    browse?.isSimulated && !isCurrentMounted
      ? Math.max(100, Number(virtualTotalGB) || 8000)
      : browse?.totalSpaceGB ?? 0;

  const displayFreeGB =
    browse?.isSimulated && !isCurrentMounted
      ? Math.round(displayTotalGB * 0.65 * 10) / 10
      : browse?.freeSpaceGB ?? 0;

  const usedPct =
    displayTotalGB > 0
      ? Math.min(
          100,
          Math.max(
            0,
            Math.round(
              ((displayTotalGB - displayFreeGB) / displayTotalGB) * 100
            )
          )
        )
      : 0;

  const activeSidebarKey = useMemo(() => {
    const exactMounted = rootFolders.find((rf) => rf.path === currentPath);
    if (exactMounted) return `rf:${exactMounted.id}`;
    const exactQuick = (browse?.quickRoots ?? []).find(
      (qr) => qr.path === currentPath
    );
    if (exactQuick) return `qr:${exactQuick.path}`;
    const ancestorMounted = rootFolders.find(
      (rf) => rf.path !== '/' && currentPath.startsWith(`${rf.path}/`)
    );
    if (ancestorMounted) return `rf:${ancestorMounted.id}`;
    const ancestorQuick = (browse?.quickRoots ?? []).find(
      (qr) => qr.path !== '/' && currentPath.startsWith(`${qr.path}/`)
    );
    if (ancestorQuick) return `qr:${ancestorQuick.path}`;
    return '';
  }, [browse?.quickRoots, currentPath, rootFolders]);

  return (
    <motion.div
      className="fixed inset-0 z-[60] flex items-center justify-center p-3 sm:p-5"
      role="dialog"
      aria-modal="true"
      aria-labelledby="file-manager-modal-title"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.22, ease: 'easeOut' }}
    >
      <motion.button
        type="button"
        aria-label="关闭独立文件管理弹窗"
        onClick={onClose}
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        exit={{ opacity: 0 }}
        transition={{ duration: 0.2 }}
        className="glass-backdrop fixed inset-0"
      />

      <motion.div
        initial={{ opacity: 0, y: 30, scale: 0.955 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 20, scale: 0.965 }}
        transition={{
          type: 'spring',
          stiffness: 410,
          damping: 32,
          mass: 0.82,
        }}
        className="glass-modal relative z-10 flex max-h-[90vh] w-full max-w-6xl flex-col overflow-hidden rounded-2xl"
      >
        {/* Top Shimmer Indicator during async navigation */}
        <AnimatePresence>
          {navigating && !initialLoading && (
            <motion.div
              key="fm-nav-progress"
              initial={{ opacity: 0, scaleX: 0.15 }}
              animate={{ opacity: 1, scaleX: 1 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.28, ease: 'easeOut' }}
              style={{ transformOrigin: 'left' }}
              className="pointer-events-none absolute inset-x-0 top-0 z-30 h-0.5 bg-gradient-to-r from-sky-400 via-sky-500 to-indigo-500"
            />
          )}
        </AnimatePresence>

        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-900/10 px-5 sm:px-6 py-3.5">
          <div className="flex items-center gap-3 min-w-0">
            <motion.div
              whileHover={{ scale: 1.05, rotate: -4 }}
              transition={{ type: 'spring', stiffness: 440, damping: 24 }}
              className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-sky-500/25 bg-sky-500/12 text-sky-600"
            >
              <FolderOpen className="h-4 w-4" />
            </motion.div>

            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h2
                  id="file-manager-modal-title"
                  className="text-base sm:text-lg font-semibold text-slate-900 truncate"
                >
                  {isPicker
                    ? allowSelectExisting
                      ? '文件管理器 · 选择或挂载存储路径'
                      : '文件管理器 · 挂载媒体库根目录'
                    : '独立文件管理器'}
                </h2>

                <AnimatePresence mode="wait" initial={false}>
                  <motion.span
                    key={`${mode}-${activePane}-${isCurrentMounted}`}
                    initial={{ opacity: 0, y: -4, scale: 0.92 }}
                    animate={{ opacity: 1, y: 0, scale: 1 }}
                    exit={{ opacity: 0, y: 4, scale: 0.92 }}
                    transition={{ duration: 0.15, ease: 'easeOut' }}
                    className={`rounded-full border px-2.5 py-0.5 text-[11px] font-medium ${
                      activePane === 'bind'
                        ? 'border-indigo-500/25 bg-indigo-500/10 text-indigo-700'
                        : isCurrentMounted
                          ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                          : 'border-sky-500/25 bg-sky-500/10 text-sky-700'
                    }`}
                  >
                    {activePane === 'bind'
                      ? '媒体智能绑定入库'
                      : isCurrentMounted
                        ? '已挂载媒体库目录'
                        : isPicker
                          ? '路径浏览与挂载'
                          : '本地磁盘与 NAS 卷管理'}
                  </motion.span>
                </AnimatePresence>
              </div>

              <p className="mt-0.5 text-xs text-slate-500 truncate">
                {activePane === 'bind'
                  ? '自动解析文件名季号、集号与画质层级，支持硬链接零空间归档或原位直连绑定'
                  : '支持目录平滑切换、新建/重命名/复制移动/安全删除、存储空间实时探测及视频入库绑定'}
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2.5 shrink-0">
            {canEdit && series.length > 0 && (
              <div
                ref={bindModeTabs}
                role="tablist"
                aria-label="文件管理器工作视图"
                className="glass-control relative hidden sm:inline-flex items-center gap-1 rounded-xl p-1 text-xs"
              >
                {bindModeRect.ready && (
                  <motion.div
                    aria-hidden="true"
                    initial={false}
                    animate={{
                      x: bindModeRect.left,
                      width: bindModeRect.width,
                    }}
                    transition={
                      bindModeAnimate
                        ? {
                            type: 'spring',
                            stiffness: 420,
                            damping: 32,
                            mass: 0.8,
                          }
                        : { duration: 0 }
                    }
                    className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-lg"
                  />
                )}
                <button
                  data-indicator-key="explorer"
                  type="button"
                  role="tab"
                  aria-selected={activePane === 'explorer'}
                  onClick={() => setActivePane('explorer')}
                  className={`relative z-10 inline-flex items-center gap-1.5 rounded-lg px-3 py-1 font-medium transition-colors ${
                    activePane === 'explorer'
                      ? 'text-sky-700 font-semibold'
                      : 'text-slate-600 hover:text-slate-900'
                  }`}
                >
                  <HardDrive className="h-3.5 w-3.5" />
                  文件浏览
                </button>
                <button
                  data-indicator-key="bind"
                  type="button"
                  role="tab"
                  aria-selected={activePane === 'bind'}
                  onClick={() => openBindPaneForSelection()}
                  className={`relative z-10 inline-flex items-center gap-1.5 rounded-lg px-3 py-1 font-medium transition-colors ${
                    activePane === 'bind'
                      ? 'text-sky-700 font-semibold'
                      : 'text-slate-600 hover:text-slate-900'
                  }`}
                >
                  <Link2 className="h-3.5 w-3.5" />
                  媒体绑定
                  {selectedPaths.length > 0 && (
                    <span className="rounded-full bg-sky-500/15 px-1.5 py-0.5 font-mono text-[10px] text-sky-700">
                      {selectedPaths.length}
                    </span>
                  )}
                </button>
              </div>
            )}

            <motion.button
              type="button"
              onClick={onClose}
              aria-label="关闭文件管理弹窗"
              whileHover={{ scale: 1.06, rotate: 90 }}
              whileTap={{ scale: 0.92 }}
              transition={{ type: 'spring', stiffness: 420, damping: 24 }}
              className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
            >
              <X className="h-4 w-4" />
            </motion.button>
          </div>
        </div>

        {/* Main Animated Pane Switcher: File Explorer vs. Smart Media Bind */}
        <div className="flex-1 flex flex-col overflow-hidden">
          <AnimatePresence mode="wait" initial={false}>
            {activePane === 'explorer' ? (
              <motion.div
                key="pane-explorer"
                initial={{ opacity: 0, x: -28 }}
                animate={{ opacity: 1, x: 0 }}
                exit={{ opacity: 0, x: -24 }}
                transition={{
                  type: 'spring',
                  stiffness: 390,
                  damping: 34,
                  mass: 0.82,
                }}
                className="flex-1 flex flex-col overflow-hidden"
              >
                {/* Navigation & Morphing Breadcrumb / Address Toolbar */}
                <div className="flex flex-wrap items-center gap-1.5 sm:gap-2 border-b border-slate-900/10 bg-slate-900/[0.02] px-4 sm:px-6 py-2.5">
                  <div className="inline-flex items-center gap-1">
                    <motion.button
                      type="button"
                      whileTap={{ scale: 0.92 }}
                      disabled={!canGoBack || navigating}
                      onClick={handleGoBack}
                      title="后退"
                      aria-label="返回上一个访问目录"
                      className="glass-control inline-flex items-center justify-center rounded-xl p-1.5 text-slate-700 disabled:opacity-35 disabled:cursor-not-allowed transition-colors"
                    >
                      <ArrowLeft className="h-3.5 w-3.5" />
                    </motion.button>

                    <motion.button
                      type="button"
                      whileTap={{ scale: 0.92 }}
                      disabled={!canGoForward || navigating}
                      onClick={handleGoForward}
                      title="前进"
                      aria-label="前进到下一个访问目录"
                      className="glass-control inline-flex items-center justify-center rounded-xl p-1.5 text-slate-700 disabled:opacity-35 disabled:cursor-not-allowed transition-colors"
                    >
                      <ArrowRight className="h-3.5 w-3.5" />
                    </motion.button>

                    <motion.button
                      type="button"
                      whileTap={{ scale: 0.92 }}
                      disabled={!browse?.parentPath || navigating}
                      onClick={() => {
                        if (browse?.parentPath) {
                          void loadDirectory(browse.parentPath, {
                            motionHint: { axis: 'x', dir: -1 },
                          });
                        }
                      }}
                      title="返回上级目录"
                      className="glass-control inline-flex items-center gap-1 rounded-xl px-2.5 py-1.5 text-xs font-medium text-slate-700 disabled:opacity-35 disabled:cursor-not-allowed transition-colors"
                    >
                      <ArrowUp className="h-3.5 w-3.5" />
                      <span className="hidden md:inline">上级</span>
                    </motion.button>

                    <motion.button
                      type="button"
                      whileTap={{ scale: 0.92 }}
                      disabled={navigating}
                      onClick={() =>
                        void loadDirectory(currentPath, {
                          historyAction: 'replace',
                        })
                      }
                      title="刷新当前目录"
                      aria-label="刷新当前目录"
                      className="glass-control inline-flex items-center justify-center rounded-xl p-1.5 text-slate-700 disabled:opacity-40 transition-colors"
                    >
                      <RefreshCw
                        className={`h-3.5 w-3.5 ${
                          navigating ? 'animate-spin text-sky-600' : ''
                        }`}
                      />
                    </motion.button>
                  </div>

                  {/* Animated Breadcrumb / Direct Path Input */}
                  <div className="flex-1 min-w-[200px]">
                    <AnimatePresence mode="wait" initial={false}>
                      {editingAddress ? (
                        <motion.form
                          key="address-editor"
                          initial={{ opacity: 0, y: -5, scale: 0.99 }}
                          animate={{ opacity: 1, y: 0, scale: 1 }}
                          exit={{ opacity: 0, y: 5, scale: 0.99 }}
                          transition={{ duration: 0.14, ease: 'easeOut' }}
                          onSubmit={handleAddressSubmit}
                          className="flex items-center gap-1.5"
                        >
                          <input
                            ref={addressInputRef}
                            type="text"
                            value={addressInput}
                            onChange={(e) => setAddressInput(e.target.value)}
                            placeholder="输入绝对路径，如 /Volumes/Media 或 /Users/..."
                            className="glass-control flex-1 rounded-xl px-3 py-1.5 font-mono text-xs text-slate-900 focus:border-sky-500/70 focus:outline-none focus:ring-2 focus:ring-sky-500/20"
                          />
                          <motion.button
                            type="submit"
                            whileTap={{ scale: 0.95 }}
                            className="glass-cta rounded-xl px-3 py-1.5 text-xs font-semibold text-white shrink-0"
                          >
                            前往
                          </motion.button>
                          <button
                            type="button"
                            onClick={() => {
                              setEditingAddress(false);
                              setAddressInput(currentPath);
                            }}
                            className="glass-control rounded-xl px-2.5 py-1.5 text-xs text-slate-600 shrink-0"
                          >
                            取消
                          </button>
                        </motion.form>
                      ) : (
                        <motion.div
                          key="breadcrumb-bar"
                          initial={{ opacity: 0, y: 5 }}
                          animate={{ opacity: 1, y: 0 }}
                          exit={{ opacity: 0, y: -5 }}
                          transition={{ duration: 0.14, ease: 'easeOut' }}
                          className="glass-control flex items-center justify-between gap-2 rounded-xl px-2.5 py-1 min-h-[32px]"
                        >
                          <div
                            ref={breadcrumbScrollRef}
                            className="flex items-center gap-0.5 overflow-x-auto text-xs font-mono no-scrollbar scroll-smooth"
                            aria-label="目录层级路径"
                          >
                            {breadcrumbs.map((crumb, idx) => {
                              const isLast = idx === breadcrumbs.length - 1;
                              return (
                                <motion.div
                                  layout="position"
                                  key={crumb.path}
                                  className="inline-flex items-center shrink-0"
                                >
                                  {idx > 0 && (
                                    <ChevronRight className="h-3 w-3 text-slate-400 mx-0.5" />
                                  )}
                                  <button
                                    type="button"
                                    onClick={() => {
                                      if (!isLast) {
                                        void loadDirectory(crumb.path, {
                                          motionHint: { axis: 'x', dir: -1 },
                                        });
                                      }
                                    }}
                                    className={`relative rounded-md px-1.5 py-0.5 transition-colors ${
                                      isLast
                                        ? 'bg-sky-500/14 text-sky-700 font-semibold'
                                        : 'text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900'
                                    }`}
                                  >
                                    {crumb.label === '/'
                                      ? '根目录 /'
                                      : crumb.label}
                                  </button>
                                </motion.div>
                              );
                            })}
                          </div>

                          <button
                            type="button"
                            onClick={() => {
                              setAddressInput(currentPath);
                              setEditingAddress(true);
                            }}
                            title="手动输入或粘贴绝对路径"
                            className="inline-flex items-center gap-1 rounded-lg px-2 py-0.5 text-[11px] font-medium text-slate-500 hover:bg-slate-900/[0.06] hover:text-sky-700 shrink-0 transition-colors"
                          >
                            <FolderInput className="h-3 w-3" />
                            <span>路径跳转</span>
                          </button>
                        </motion.div>
                      )}
                    </AnimatePresence>
                  </div>

                  {/* Action Buttons: Clean Redundant Folders, AI Scan, Mount Toggle & New Folder */}
                  <div className="flex items-center gap-1.5 shrink-0">
                    {canEdit && !isPicker && browse?.exists && !browse.isSimulated && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.02 }}
                        whileTap={{ scale: 0.96 }}
                        disabled={initialLoading || !currentPath}
                        onClick={() => setCleanupOpen(true)}
                        title="从最底层向上（最高 5 层）扫描当前目录：无视频但有其他文件的文件夹移入 archiver 下，空文件夹直接移除"
                        className="glass-control inline-flex items-center gap-1.5 rounded-xl px-2.5 py-1.5 text-xs font-semibold text-amber-800 hover:bg-white dark:hover:bg-white/[0.08] transition-colors disabled:opacity-40"
                      >
                        <FolderMinus className="h-3.5 w-3.5 text-amber-600" />
                        <span className="hidden xl:inline">清理多余目录</span>
                      </motion.button>
                    )}
                    {canEdit && !isPicker && onOpenAIScanPath && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.02 }}
                        whileTap={{ scale: 0.96 }}
                        disabled={initialLoading || !currentPath}
                        onClick={() => onOpenAIScanPath(currentPath)}
                        title="调用 AI 自动扫描此目录中已有的影视文件并归档入库"
                        className="glass-nav-active inline-flex items-center gap-1.5 rounded-xl px-2.5 py-1.5 text-xs font-semibold text-sky-700 hover:bg-sky-500/20 transition-colors disabled:opacity-40"
                      >
                        <Sparkles className="h-3.5 w-3.5" />
                        <span className="hidden xl:inline">AI 扫描此路径</span>
                      </motion.button>
                    )}
                    {isAdmin && !isPicker && (
                      currentMountedRoot ? (
                        <motion.button
                          type="button"
                          whileHover={{ scale: 1.02 }}
                          whileTap={{ scale: 0.96 }}
                          disabled={unmountingId === currentMountedRoot.id}
                          onClick={() =>
                            void handleUnmountRootFolder(currentMountedRoot)
                          }
                          title="取消将当前目录作为媒体库根目录"
                          className="glass-control inline-flex items-center gap-1.5 rounded-xl px-2.5 py-1.5 text-xs font-medium text-emerald-700 hover:text-rose-600 transition-colors"
                        >
                          <FolderMinus className="h-3.5 w-3.5" />
                          <span className="hidden xl:inline">取消挂载</span>
                        </motion.button>
                      ) : (
                        <motion.button
                          type="button"
                          whileHover={{ scale: 1.02 }}
                          whileTap={{ scale: 0.96 }}
                          disabled={submittingMount || initialLoading}
                          onClick={() => void handleMountDirectory(currentPath)}
                          title="将当前目录挂载到剧脉媒体库根目录列表"
                          className="glass-control inline-flex items-center gap-1.5 rounded-xl px-2.5 py-1.5 text-xs font-medium text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08] transition-colors"
                        >
                          <HardDrive className="h-3.5 w-3.5" />
                          <span className="hidden xl:inline">挂载为媒体库</span>
                        </motion.button>
                      )
                    )}

                    {canEdit && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.02 }}
                        whileTap={{ scale: 0.96 }}
                        disabled={
                          initialLoading ||
                          Boolean(
                            browse &&
                              browse.exists &&
                              !browse.writable &&
                              !browse.isSimulated
                          )
                        }
                        onClick={() => {
                          setCreatingFolder((v) => !v);
                          setErrorMsg('');
                        }}
                        className={`inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium transition-colors ${
                          creatingFolder
                            ? 'glass-nav-active text-sky-700 font-semibold'
                            : 'glass-control text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]'
                        } disabled:opacity-40 disabled:cursor-not-allowed`}
                      >
                        <FolderPlus className="h-3.5 w-3.5" />
                        <span>新建文件夹</span>
                      </motion.button>
                    )}
                  </div>
                </div>

                {/* Main Split Explorer */}
                <div className="grid grid-cols-1 lg:grid-cols-12 flex-1 min-h-0 overflow-hidden divide-y lg:divide-y-0 lg:divide-x divide-slate-900/10">
                  {/* Left Quick Roots & Mounted Locations Sidebar with Shared Sliding Highlight */}
                  <aside className="lg:col-span-3 overflow-y-auto bg-slate-900/[0.015] p-3.5 space-y-5 max-h-40 lg:max-h-none">
                    <div className="space-y-1.5">
                      <p className="px-2 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
                        快捷存储卷
                      </p>
                      <div className="space-y-1">
                        {(browse?.quickRoots ?? []).map((qr) => {
                          const itemKey = `qr:${qr.path}`;
                          const isPillTarget = activeSidebarKey === itemKey;
                          const isExact = currentPath === qr.path;
                          return (
                            <motion.button
                              key={qr.path}
                              type="button"
                              whileHover={{ x: 2 }}
                              whileTap={{ scale: 0.985 }}
                              onClick={() =>
                                void loadDirectory(qr.path, {
                                  motionHint: { axis: 'y', dir: 1 },
                                })
                              }
                              className={`relative w-full flex items-center justify-between gap-2 rounded-xl px-2.5 py-2 text-left text-xs transition-colors ${
                                isExact || isPillTarget
                                  ? 'text-sky-700 font-semibold'
                                  : 'text-slate-700 hover:bg-slate-900/[0.04]'
                              }`}
                            >
                              {isPillTarget && (
                                <motion.div
                                  layoutId="fm-sidebar-active-pill"
                                  transition={{
                                    type: 'spring',
                                    stiffness: 430,
                                    damping: 33,
                                    mass: 0.8,
                                  }}
                                  className="glass-nav-active pointer-events-none absolute inset-0 rounded-xl"
                                />
                              )}
                              <div className="relative z-10 flex items-center gap-2 min-w-0">
                                {renderQuickRootIcon(qr)}
                                <div className="min-w-0">
                                  <p className="truncate">{qr.label}</p>
                                  <p className="font-mono text-[10px] text-slate-400 truncate">
                                    {qr.path}
                                  </p>
                                </div>
                              </div>
                              {qr.totalSpaceGB ? (
                                <span className="relative z-10 font-mono text-[10px] text-slate-500 tabular-nums shrink-0">
                                  {formatCapacity(qr.freeSpaceGB ?? 0)}
                                </span>
                              ) : null}
                            </motion.button>
                          );
                        })}
                      </div>
                    </div>

                    <div className="space-y-1.5 pt-2.5 border-t border-slate-900/10">
                      <div className="flex items-center justify-between px-2">
                        <p className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">
                          媒体库根目录 ({rootFolders.length})
                        </p>
                      </div>

                      {rootFolders.length === 0 ? (
                        <p className="px-2.5 py-2 text-[11px] text-slate-400 leading-relaxed">
                          暂未挂载媒体根目录，浏览至目标文件夹后可一键挂载。
                        </p>
                      ) : (
                        <motion.div layout className="space-y-1">
                          <AnimatePresence mode="popLayout" initial={false}>
                            {rootFolders.map((rf) => {
                              const itemKey = `rf:${rf.id}`;
                              const isPillTarget = activeSidebarKey === itemKey;
                              return (
                                <motion.div
                                  layout
                                  key={rf.id}
                                  initial={{ opacity: 0, y: 8, scale: 0.96 }}
                                  animate={{ opacity: 1, y: 0, scale: 1 }}
                                  exit={{ opacity: 0, scale: 0.92 }}
                                  transition={{
                                    type: 'spring',
                                    stiffness: 420,
                                    damping: 30,
                                  }}
                                  className="group relative flex items-center rounded-xl"
                                >
                                  {isPillTarget && (
                                    <motion.div
                                      layoutId="fm-sidebar-active-pill"
                                      transition={{
                                        type: 'spring',
                                        stiffness: 430,
                                        damping: 33,
                                        mass: 0.8,
                                      }}
                                      className="glass-nav-active pointer-events-none absolute inset-0 rounded-xl"
                                    />
                                  )}
                                  <button
                                    type="button"
                                    onClick={() =>
                                      void loadDirectory(rf.path, {
                                        motionHint: { axis: 'y', dir: 1 },
                                      })
                                    }
                                    className={`relative z-10 flex-1 flex items-center justify-between gap-2 rounded-xl px-2.5 py-2 text-left text-xs min-w-0 transition-colors ${
                                      isPillTarget
                                        ? 'text-sky-700 font-semibold'
                                        : 'text-slate-700 hover:bg-slate-900/[0.04]'
                                    }`}
                                  >
                                    <div className="flex items-center gap-2 min-w-0">
                                      <FolderCheck className="h-3.5 w-3.5 text-emerald-600 shrink-0" />
                                      <div className="min-w-0">
                                        <p className="font-mono truncate">
                                          {rf.path}
                                        </p>
                                        <p className="font-mono text-[10px] text-slate-400">
                                          余 {formatCapacity(rf.freeSpaceGB)} ·{' '}
                                          {rf.isSimulated ? 'NAS' : '本地'}
                                        </p>
                                      </div>
                                    </div>
                                  </button>

                                  {isAdmin && onDeleteRootFolder && (
                                    <button
                                      type="button"
                                      disabled={unmountingId === rf.id}
                                      onClick={() =>
                                        void handleUnmountRootFolder(rf)
                                      }
                                      title="取消挂载该媒体库根目录"
                                      aria-label={`取消挂载 ${rf.path}`}
                                      className="relative z-10 mr-1.5 opacity-0 group-hover:opacity-100 focus:opacity-100 rounded-lg p-1 text-slate-400 hover:bg-rose-500/12 hover:text-rose-600 transition-all"
                                    >
                                      <X className="h-3 w-3" />
                                    </button>
                                  )}
                                </motion.div>
                              );
                            })}
                          </AnimatePresence>
                        </motion.div>
                      )}
                    </div>
                  </aside>

                  {/* Right Directory Explorer & Operations */}
                  <div className="lg:col-span-9 flex flex-col min-h-0 overflow-hidden">
                    {/* Sub-toolbar: Select-All, Search, Sliding Type Filter, Hidden/File toggles & Grid/List Switcher */}
                    <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-900/10 px-4 py-2 text-xs">
                      <div className="flex items-center gap-2 flex-1 min-w-[200px]">
                        {canEdit && (
                          <button
                            type="button"
                            onClick={toggleSelectAllVisible}
                            title="全选或取消全选当前列表"
                            className="glass-control inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[11px] font-medium text-slate-600 hover:text-slate-900 transition-colors shrink-0"
                          >
                            {filteredEntries.length > 0 &&
                            filteredEntries.every((e) =>
                              selectedPaths.includes(e.path)
                            ) ? (
                              <CheckSquare className="h-3.5 w-3.5 text-sky-600" />
                            ) : (
                              <Square className="h-3.5 w-3.5 text-slate-400" />
                            )}
                            <span className="hidden sm:inline">全选</span>
                          </button>
                        )}

                        <div className="relative flex-1 max-w-xs">
                          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
                          <input
                            type="search"
                            value={filterQuery}
                            onChange={(e) => setFilterQuery(e.target.value)}
                            placeholder="筛选当前目录名称..."
                            className="glass-control w-full rounded-lg py-1 pl-8 pr-2.5 text-xs text-slate-900 placeholder:text-slate-400 focus:border-sky-500/70 focus:outline-none"
                          />
                        </div>
                      </div>

                      <div className="flex flex-wrap items-center gap-2">
                        {/* Sliding Type Filter Pill */}
                        <div
                          ref={bindFilterTabs}
                          role="tablist"
                          aria-label="文件类型筛选"
                          className="glass-control relative inline-flex items-center gap-0.5 rounded-lg p-0.5 text-[11px]"
                        >
                          {filterRect.ready && (
                            <motion.div
                              aria-hidden="true"
                              initial={false}
                              animate={{
                                x: filterRect.left,
                                width: filterRect.width,
                              }}
                              transition={
                                filterAnimate
                                  ? {
                                      type: 'spring',
                                      stiffness: 420,
                                      damping: 32,
                                      mass: 0.8,
                                    }
                                  : { duration: 0 }
                              }
                              className="glass-active-pill pointer-events-none absolute top-0.5 bottom-0.5 left-0 rounded-md"
                            />
                          )}
                          {(
                            [
                              ['all', `全部 (${dirCount + (includeFiles ? fileCount : 0)})`],
                              ['dirs', `文件夹 (${dirCount})`],
                              ['media', `视频 (${mediaCount})`],
                            ] as const
                          ).map(([id, label]) => (
                            <button
                              key={id}
                              data-indicator-key={id}
                              type="button"
                              role="tab"
                              aria-selected={entryFilter === id}
                              onClick={() => handleFilterTabChange(id)}
                              className={`relative z-10 rounded-md px-2 py-0.5 font-medium transition-colors whitespace-nowrap ${
                                entryFilter === id
                                  ? 'text-sky-700 font-semibold'
                                  : 'text-slate-500 hover:text-slate-900'
                              }`}
                            >
                              {label}
                            </button>
                          ))}
                        </div>

                        {isPicker && (
                          <button
                            type="button"
                            onClick={handleToggleFiles}
                            className={`inline-flex items-center rounded-lg px-2 py-1 text-[11px] border transition-colors ${
                              includeFiles
                                ? 'border-sky-500/30 bg-sky-500/10 text-sky-700 font-medium'
                                : 'border-slate-900/10 text-slate-500 hover:text-slate-800'
                            }`}
                          >
                            显示文件
                          </button>
                        )}

                        <button
                          type="button"
                          onClick={handleToggleHidden}
                          title="显示或隐藏以 . 开头的隐藏文件"
                          className={`inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[11px] border transition-colors ${
                            showHidden
                              ? 'border-sky-500/30 bg-sky-500/10 text-sky-700 font-medium'
                              : 'border-slate-900/10 text-slate-500 hover:text-slate-800'
                          }`}
                        >
                          {showHidden ? (
                            <Eye className="h-3 w-3" />
                          ) : (
                            <EyeOff className="h-3 w-3" />
                          )}
                          <span className="hidden sm:inline">隐藏项</span>
                        </button>

                        {/* List / Grid Layout Sliding Switcher */}
                        <div
                          ref={bindLayoutTabs}
                          role="group"
                          aria-label="目录布局切换"
                          className="glass-control relative inline-flex items-center gap-0.5 rounded-lg p-0.5"
                        >
                          {layoutRect.ready && (
                            <motion.div
                              aria-hidden="true"
                              initial={false}
                              animate={{
                                x: layoutRect.left,
                                width: layoutRect.width,
                              }}
                              transition={
                                layoutAnimate
                                  ? {
                                      type: 'spring',
                                      stiffness: 440,
                                      damping: 32,
                                      mass: 0.8,
                                    }
                                  : { duration: 0 }
                              }
                              className="glass-active-pill pointer-events-none absolute top-0.5 bottom-0.5 left-0 rounded-md"
                            />
                          )}
                          <button
                            data-indicator-key="list"
                            type="button"
                            onClick={() => setViewLayout('list')}
                            aria-label="详细列表视图"
                            className={`relative z-10 rounded-md p-1 transition-colors ${
                              viewLayout === 'list'
                                ? 'text-sky-600'
                                : 'text-slate-500 hover:text-slate-900'
                            }`}
                          >
                            <List className="h-3.5 w-3.5" />
                          </button>
                          <button
                            data-indicator-key="grid"
                            type="button"
                            onClick={() => setViewLayout('grid')}
                            aria-label="图标网格视图"
                            className={`relative z-10 rounded-md p-1 transition-colors ${
                              viewLayout === 'grid'
                                ? 'text-sky-600'
                                : 'text-slate-500 hover:text-slate-900'
                            }`}
                          >
                            <LayoutGrid className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      </div>
                    </div>

                    {/* Animated Collapsible Drawers: Selection Toolbar, Clipboard, Mkdir, Delete Confirm */}
                    <AnimatePresence initial={false}>
                      {/* Batch Selection Action Bar */}
                      {canEdit && selectedPaths.length > 0 && (
                        <motion.div
                          key="fm-selection-bar"
                          initial={{ opacity: 0, height: 0 }}
                          animate={{ opacity: 1, height: 'auto' }}
                          exit={{ opacity: 0, height: 0 }}
                          transition={{
                            type: 'spring',
                            stiffness: 420,
                            damping: 34,
                          }}
                          className="overflow-hidden border-b border-slate-900/10 bg-sky-500/[0.06]"
                        >
                          <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-2 text-xs">
                            <div className="flex items-center gap-2 text-slate-700">
                              <span className="inline-flex items-center rounded-md bg-sky-500/15 px-2 py-0.5 font-mono text-[11px] font-semibold text-sky-700">
                                已选 {selectedPaths.length} 项
                              </span>
                              {selectedEntries.length === 1 && (
                                <span className="font-mono text-[11px] text-slate-500 truncate max-w-[220px]">
                                  {selectedEntries[0].name}
                                </span>
                              )}
                            </div>

                            <div className="flex flex-wrap items-center gap-1.5">
                              {selectedEntries.length === 1 && (
                                <motion.button
                                  type="button"
                                  whileTap={{ scale: 0.95 }}
                                  onClick={() => beginRename(selectedEntries[0])}
                                  className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium text-slate-700 hover:text-sky-700"
                                >
                                  <Pencil className="h-3 w-3" />
                                  重命名
                                </motion.button>
                              )}

                              <motion.button
                                type="button"
                                whileTap={{ scale: 0.95 }}
                                onClick={() =>
                                  stageClipboard('copy', selectedPaths)
                                }
                                className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium text-slate-700 hover:text-sky-700"
                              >
                                <Copy className="h-3 w-3" />
                                复制
                              </motion.button>

                              <motion.button
                                type="button"
                                whileTap={{ scale: 0.95 }}
                                onClick={() =>
                                  stageClipboard('move', selectedPaths)
                                }
                                className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium text-slate-700 hover:text-sky-700"
                              >
                                <Scissors className="h-3 w-3" />
                                剪切
                              </motion.button>

                              {series.length > 0 &&
                                selectedEntries.some(
                                  (e) =>
                                    e.type === 'directory' || e.isMediaFile
                                ) && (
                                  <motion.button
                                    type="button"
                                    whileTap={{ scale: 0.95 }}
                                    onClick={() =>
                                      openBindPaneForSelection(selectedPaths)
                                    }
                                    className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-semibold text-indigo-700"
                                  >
                                    <Link2 className="h-3 w-3" />
                                    绑定到剧集
                                  </motion.button>
                                )}

                              {isAdmin && (
                                <motion.button
                                  type="button"
                                  whileTap={{ scale: 0.95 }}
                                  onClick={() =>
                                    setConfirmDeletePaths(selectedPaths)
                                  }
                                  className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium text-rose-600 hover:bg-rose-500/10"
                                >
                                  <Trash2 className="h-3 w-3" />
                                  删除
                                </motion.button>
                              )}

                              <button
                                type="button"
                                onClick={() => setSelectedPaths([])}
                                className="rounded-lg px-2 py-1 text-[11px] text-slate-500 hover:text-slate-900"
                              >
                                取消选择
                              </button>
                            </div>
                          </div>
                        </motion.div>
                      )}

                      {/* Clipboard Paste Drawer */}
                      {canEdit && clipboard && (
                        <motion.div
                          key="fm-clipboard-bar"
                          initial={{ opacity: 0, height: 0 }}
                          animate={{ opacity: 1, height: 'auto' }}
                          exit={{ opacity: 0, height: 0 }}
                          transition={{
                            type: 'spring',
                            stiffness: 420,
                            damping: 34,
                          }}
                          className="overflow-hidden border-b border-slate-900/10 bg-indigo-500/[0.06]"
                        >
                          <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-2 text-xs">
                            <div className="flex items-center gap-2 min-w-0">
                              <span
                                className={`rounded-md px-2 py-0.5 text-[11px] font-semibold ${
                                  clipboard.mode === 'copy'
                                    ? 'bg-sky-500/15 text-sky-700'
                                    : 'bg-amber-500/15 text-amber-700'
                                }`}
                              >
                                {clipboard.mode === 'copy'
                                  ? '剪贴板 · 复制'
                                  : '剪贴板 · 移动'}
                              </span>
                              <span className="text-slate-600 truncate">
                                待处理 {clipboard.paths.length} 项（来自{' '}
                                <code className="font-mono text-slate-800">
                                  {clipboard.sourceDir}
                                </code>
                                ）
                              </span>
                            </div>

                            <div className="flex items-center gap-2 shrink-0">
                              <label className="inline-flex items-center gap-1.5 text-[11px] text-slate-600 cursor-pointer">
                                <input
                                  type="checkbox"
                                  checked={pasteOverwrite}
                                  onChange={(e) =>
                                    setPasteOverwrite(e.target.checked)
                                  }
                                  className="h-3.5 w-3.5 rounded border-slate-300 accent-sky-600"
                                />
                                覆盖同名项
                              </label>
                              <motion.button
                                type="button"
                                whileTap={{ scale: 0.95 }}
                                disabled={transferring}
                                onClick={() => void handlePasteHere()}
                                className="glass-cta inline-flex items-center gap-1 rounded-lg px-3 py-1 text-xs font-semibold text-white disabled:opacity-50"
                              >
                                {transferring ? (
                                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                                ) : (
                                  <ClipboardPaste className="h-3.5 w-3.5" />
                                )}
                                {clipboard.mode === 'copy'
                                  ? '粘贴到当前目录'
                                  : '移动到当前目录'}
                              </motion.button>
                              <button
                                type="button"
                                onClick={() => setClipboard(null)}
                                className="glass-control rounded-lg px-2 py-1 text-[11px] text-slate-500 hover:text-slate-900"
                              >
                                清空
                              </button>
                            </div>
                          </div>
                        </motion.div>
                      )}

                      {/* Inline New Folder Form */}
                      {creatingFolder && (
                        <motion.form
                          key="fm-mkdir-drawer"
                          initial={{ opacity: 0, height: 0 }}
                          animate={{ opacity: 1, height: 'auto' }}
                          exit={{ opacity: 0, height: 0 }}
                          transition={{
                            type: 'spring',
                            stiffness: 420,
                            damping: 34,
                          }}
                          onSubmit={handleCreateSubfolder}
                          className="border-b border-slate-900/10 bg-sky-500/[0.06] px-4 py-2.5 flex flex-wrap items-center gap-2 overflow-hidden"
                        >
                          <span className="text-xs text-slate-600 shrink-0">
                            在{' '}
                            <code className="font-mono text-slate-900">
                              {currentPath}
                            </code>{' '}
                            下新建：
                          </span>
                          <input
                            ref={newFolderInputRef}
                            type="text"
                            value={newFolderName}
                            onChange={(e) => setNewFolderName(e.target.value)}
                            placeholder="文件夹名称（如 tv-4k、Season 01 或 anime）"
                            className="glass-control flex-1 min-w-[160px] rounded-lg px-2.5 py-1 text-xs font-mono text-slate-900 focus:outline-none focus:border-sky-500/70"
                          />
                          <label className="inline-flex items-center gap-1.5 text-[11px] text-slate-600 cursor-pointer shrink-0">
                            <input
                              type="checkbox"
                              checked={enterAfterCreate}
                              onChange={(e) =>
                                setEnterAfterCreate(e.target.checked)
                              }
                              className="h-3.5 w-3.5 rounded border-slate-300 accent-sky-600"
                            />
                            创建后直接进入
                          </label>
                          <motion.button
                            type="submit"
                            whileTap={{ scale: 0.95 }}
                            disabled={mkdirSubmitting}
                            className="glass-cta inline-flex items-center gap-1 rounded-lg px-3 py-1 text-xs font-semibold text-white disabled:opacity-50"
                          >
                            <Check className="h-3.5 w-3.5" />
                            {mkdirSubmitting ? '创建中...' : '确认创建'}
                          </motion.button>
                          <button
                            type="button"
                            onClick={() => {
                              setCreatingFolder(false);
                              setNewFolderName('');
                            }}
                            className="glass-control rounded-lg px-2.5 py-1 text-xs text-slate-600"
                          >
                            取消
                          </button>
                        </motion.form>
                      )}

                      {/* Safe Delete Confirmation Drawer */}
                      {confirmDeletePaths && confirmDeletePaths.length > 0 && (
                        <motion.div
                          key="fm-delete-confirm"
                          role="alertdialog"
                          aria-label="确认删除磁盘文件"
                          initial={{ opacity: 0, height: 0 }}
                          animate={{ opacity: 1, height: 'auto' }}
                          exit={{ opacity: 0, height: 0 }}
                          transition={{
                            type: 'spring',
                            stiffness: 420,
                            damping: 34,
                          }}
                          className="overflow-hidden border-b border-rose-500/20 bg-rose-500/[0.08]"
                        >
                          <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-xs">
                            <div className="flex items-center gap-2 text-rose-800 min-w-0">
                              <AlertTriangle className="h-4 w-4 text-rose-600 shrink-0" />
                              <span className="truncate">
                                确定永久删除所选{' '}
                                <strong>{confirmDeletePaths.length}</strong>{' '}
                                个磁盘项目（如{' '}
                                <code className="font-mono">
                                  {confirmDeletePaths[0].split('/').pop()}
                                </code>
                                ）？若含已入库视频，对应分集将自动重置为缺失。
                              </span>
                            </div>
                            <div className="flex items-center gap-2 shrink-0">
                              <button
                                type="button"
                                onClick={() => setConfirmDeletePaths(null)}
                                className="glass-control rounded-lg px-2.5 py-1 text-xs text-slate-700"
                              >
                                取消
                              </button>
                              <motion.button
                                type="button"
                                whileTap={{ scale: 0.95 }}
                                disabled={deleteSubmitting}
                                onClick={() => void handleConfirmDelete()}
                                className="inline-flex items-center gap-1 rounded-lg bg-rose-600 px-3 py-1 text-xs font-semibold text-white hover:bg-rose-500 disabled:opacity-50"
                              >
                                {deleteSubmitting ? (
                                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                                ) : (
                                  <Trash2 className="h-3.5 w-3.5" />
                                )}
                                确认删除
                              </motion.button>
                            </div>
                          </div>
                        </motion.div>
                      )}
                    </AnimatePresence>

                    {/* Status Banners */}
                    <AnimatePresence>
                      {statusBanner && (
                        <motion.div
                          key={`banner-${statusBanner}`}
                          initial={{ opacity: 0, y: -8 }}
                          animate={{ opacity: 1, y: 0 }}
                          exit={{ opacity: 0, y: -8 }}
                          transition={{ duration: 0.18 }}
                          className="mx-4 mt-2.5 flex items-center justify-between gap-2 rounded-xl border border-emerald-500/25 bg-emerald-500/10 px-3.5 py-2 text-xs text-emerald-800"
                        >
                          <div className="flex items-center gap-2">
                            <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 shrink-0" />
                            <span>{statusBanner}</span>
                          </div>
                          <button
                            type="button"
                            onClick={() => setStatusBanner(null)}
                            className="text-emerald-700/70 hover:text-emerald-900"
                          >
                            <X className="h-3 w-3" />
                          </button>
                        </motion.div>
                      )}
                    </AnimatePresence>

                    {browse && !browse.exists && (
                      <div className="mx-4 mt-3 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-sky-500/25 bg-sky-500/[0.07] px-3.5 py-2.5 text-xs">
                        <div className="space-y-0.5">
                          <p className="font-semibold text-sky-800">
                            目标路径 {browse.currentPath} 尚未创建
                          </p>
                          <p className="text-slate-600">
                            {browse.isSimulated
                              ? '该路径位于虚拟 NAS 命名空间，可直接作为虚拟 NAS 挂载根目录添加。'
                              : browse.parentWritable
                                ? '上级目录具备写入权限，可立即在本地磁盘创建该目录。'
                                : '上级目录为只读权限，挂载后将以虚拟 NAS 模式运行。'}
                          </p>
                        </div>
                        {browse.parentWritable && !browse.isSimulated && (
                          <button
                            type="button"
                            disabled={mkdirSubmitting}
                            onClick={handleCreateMissingCurrentPath}
                            className="glass-control inline-flex items-center gap-1 rounded-lg px-3 py-1.5 text-xs font-semibold text-sky-700 shrink-0"
                          >
                            <FolderPlus className="h-3.5 w-3.5" />
                            {mkdirSubmitting ? '创建中...' : '立即创建该目录'}
                          </button>
                        )}
                      </div>
                    )}

                    {browse?.readWarning && (
                      <div className="mx-4 mt-2.5 flex items-center gap-2 rounded-xl border border-amber-500/25 bg-amber-500/10 px-3.5 py-2 text-xs text-amber-800">
                        <AlertTriangle className="h-3.5 w-3.5 text-amber-600 shrink-0" />
                        <span>{browse.readWarning}</span>
                      </div>
                    )}

                    {/* Directional Transition Container for Directory Entries */}
                    <div className="flex-1 overflow-y-auto p-3 overflow-x-clip">
                      {initialLoading ? (
                        <div className="flex items-center justify-center gap-2 py-20 text-xs text-slate-500">
                          <Loader2 className="h-4 w-4 animate-spin text-sky-600" />
                          正在读取服务端文件系统...
                        </div>
                      ) : (
                        <AnimatePresence mode="wait" initial={false}>
                          <motion.div
                            key={`${currentPath}::${viewLayout}::${entryFilter}`}
                            initial={
                              hasNavigatedDir
                                ? navMotion.axis === 'x'
                                  ? { opacity: 0, x: navMotion.dir * 32 }
                                  : { opacity: 0, y: navMotion.dir * 18 }
                                : { opacity: 0 }
                            }
                            animate={{ opacity: 1, x: 0, y: 0 }}
                            exit={
                              navMotion.axis === 'x'
                                ? { opacity: 0, x: -navMotion.dir * 22 }
                                : { opacity: 0, y: -navMotion.dir * 12 }
                            }
                            transition={{
                              type: 'spring',
                              stiffness: 410,
                              damping: 35,
                              mass: 0.8,
                            }}
                          >
                            {filteredEntries.length === 0 ? (
                              <div className="flex flex-col items-center justify-center py-16 text-center space-y-2">
                                <FolderOpen className="h-8 w-8 text-slate-300" />
                                <p className="text-xs font-medium text-slate-600">
                                  {filterQuery
                                    ? `未找到匹配「${filterQuery}」的项目`
                                    : entryFilter === 'media'
                                      ? '当前目录下未检测到视频媒体文件'
                                      : browse?.exists
                                        ? '当前目录为空，可新建子文件夹、粘贴项目或直接挂载'
                                        : '目录尚未创建，可点击上方创建或右下角确认挂载'}
                                </p>
                              </div>
                            ) : viewLayout === 'list' ? (
                              <div className="divide-y divide-slate-900/[0.06] rounded-xl border border-slate-900/10 overflow-hidden">
                                <AnimatePresence mode="popLayout" initial={false}>
                                  {filteredEntries.map((entry) => {
                                    const isDir = entry.type === 'directory';
                                    const mountedRf = mountedByPath.get(
                                      entry.path
                                    );
                                    const isMounted =
                                      Boolean(entry.alreadyMounted) ||
                                      Boolean(mountedRf);
                                    const isSelected = selectedPaths.includes(
                                      entry.path
                                    );
                                    const isRenaming =
                                      renamingPath === entry.path;

                                    return (
                                      <motion.div
                                        layout="position"
                                        key={entry.path}
                                        initial={{ opacity: 0, y: 6 }}
                                        animate={{ opacity: 1, y: 0 }}
                                        exit={{
                                          opacity: 0,
                                          scale: 0.97,
                                          transition: { duration: 0.14 },
                                        }}
                                        className={`group flex items-center justify-between gap-3 px-3.5 py-2.5 text-xs transition-colors ${
                                          isSelected
                                            ? 'bg-sky-500/[0.09]'
                                            : 'hover:bg-slate-900/[0.035]'
                                        }`}
                                      >
                                        <div className="flex items-center gap-2.5 min-w-0 flex-1">
                                          {canEdit && (
                                            <button
                                              type="button"
                                              onClick={(e) => {
                                                e.stopPropagation();
                                                toggleSelectEntry(entry.path);
                                              }}
                                              aria-label={`选择 ${entry.name}`}
                                              className="text-slate-400 hover:text-sky-600 shrink-0 transition-colors"
                                            >
                                              {isSelected ? (
                                                <CheckSquare className="h-4 w-4 text-sky-600" />
                                              ) : (
                                                <Square className="h-4 w-4 opacity-60 group-hover:opacity-100" />
                                              )}
                                            </button>
                                          )}

                                          {isDir ? (
                                            isMounted ? (
                                              <FolderCheck className="h-4 w-4 text-emerald-600 shrink-0" />
                                            ) : entry.isSimulated ? (
                                              <Server className="h-4 w-4 text-indigo-500 shrink-0" />
                                            ) : (
                                              <Folder className="h-4 w-4 text-sky-600 shrink-0" />
                                            )
                                          ) : entry.isMediaFile ? (
                                            <Film className="h-4 w-4 text-indigo-500 shrink-0" />
                                          ) : (
                                            <FileText className="h-4 w-4 text-slate-400 shrink-0" />
                                          )}

                                          {isRenaming ? (
                                            <form
                                              onSubmit={handleRenameSubmit}
                                              className="flex items-center gap-1.5 flex-1 min-w-0"
                                            >
                                              <input
                                                ref={renameInputRef}
                                                type="text"
                                                value={renameValue}
                                                onChange={(e) =>
                                                  setRenameValue(e.target.value)
                                                }
                                                className="glass-control flex-1 min-w-[140px] rounded-lg px-2 py-0.5 font-mono text-xs text-slate-900 focus:border-sky-500 focus:outline-none"
                                              />
                                              <button
                                                type="submit"
                                                disabled={renameSubmitting}
                                                className="glass-cta rounded-md px-2 py-0.5 text-[11px] font-semibold text-white"
                                              >
                                                保存
                                              </button>
                                              <button
                                                type="button"
                                                onClick={() => {
                                                  setRenamingPath(null);
                                                  setRenameValue('');
                                                }}
                                                className="glass-control rounded-md px-2 py-0.5 text-[11px] text-slate-600"
                                              >
                                                取消
                                              </button>
                                            </form>
                                          ) : isDir ? (
                                            <button
                                              type="button"
                                              onClick={() =>
                                                void loadDirectory(entry.path, {
                                                  motionHint: {
                                                    axis: 'x',
                                                    dir: 1,
                                                  },
                                                })
                                              }
                                              className="flex flex-wrap items-center gap-1.5 min-w-0 text-left flex-1"
                                            >
                                              <span className="font-mono font-medium text-slate-900 group-hover:text-sky-700 truncate transition-colors">
                                                {entry.name}
                                              </span>
                                              {isMounted && (
                                                <span className="rounded-md border border-emerald-500/25 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 shrink-0">
                                                  已挂载
                                                </span>
                                              )}
                                              {!entry.writable &&
                                                !entry.isSimulated && (
                                                  <span className="inline-flex items-center gap-0.5 rounded-md border border-slate-900/10 bg-slate-900/[0.04] px-1.5 py-0.5 text-[10px] text-slate-500 shrink-0">
                                                    <Lock className="h-2.5 w-2.5" />
                                                    只读
                                                  </span>
                                                )}
                                              {entry.seriesCount ? (
                                                <span className="rounded-md bg-sky-500/10 px-1.5 py-0.5 text-[10px] text-sky-700 shrink-0">
                                                  {entry.seriesCount} 部剧集
                                                </span>
                                              ) : null}
                                            </button>
                                          ) : (
                                            <button
                                              type="button"
                                              onClick={() =>
                                                toggleSelectEntry(entry.path)
                                              }
                                              className="flex flex-wrap items-center gap-1.5 min-w-0 text-left flex-1"
                                            >
                                              <span className="font-mono text-slate-800 truncate">
                                                {entry.name}
                                              </span>
                                              {entry.isMediaFile && (
                                                <span className="rounded-md border border-indigo-500/20 bg-indigo-500/10 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700 shrink-0">
                                                  视频
                                                </span>
                                              )}
                                              {entry.boundSeriesTitle && (
                                                <span className="rounded-md border border-emerald-500/25 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 shrink-0">
                                                  已入库 · 《
                                                  {entry.boundSeriesTitle}》
                                                  {entry.boundEpisodeCode}
                                                </span>
                                              )}
                                            </button>
                                          )}
                                        </div>

                                        {/* Right Metadata & Quick Hover Operations */}
                                        <div className="flex items-center gap-2.5 shrink-0">
                                          {!isDir && (
                                            <span className="font-mono text-[11px] tabular-nums text-slate-500">
                                              {formatFileSize(entry.sizeBytes)}
                                            </span>
                                          )}
                                          {entry.modifiedAt && (
                                            <span className="hidden md:inline font-mono text-[11px] text-slate-400">
                                              {entry.modifiedAt}
                                            </span>
                                          )}

                                          {canEdit && !isRenaming && (
                                            <div className="hidden sm:inline-flex items-center gap-1 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity">
                                              {(entry.isMediaFile ||
                                                (isDir && !isPicker)) &&
                                                series.length > 0 && (
                                                  <button
                                                    type="button"
                                                    onClick={() =>
                                                      openBindPaneForSelection([
                                                        entry.path,
                                                      ])
                                                    }
                                                    title="识别并绑定到剧集库"
                                                    className="rounded-lg p-1 text-slate-400 hover:bg-indigo-500/12 hover:text-indigo-600 transition-colors"
                                                  >
                                                    <Link2 className="h-3.5 w-3.5" />
                                                  </button>
                                                )}

                                              {isDir &&
                                                isAdmin &&
                                                !isPicker &&
                                                !isMounted && (
                                                  <button
                                                    type="button"
                                                    onClick={() =>
                                                      void handleMountDirectory(
                                                        entry.path
                                                      )
                                                    }
                                                    title="挂载为媒体库根目录"
                                                    className="rounded-lg p-1 text-slate-400 hover:bg-emerald-500/12 hover:text-emerald-600 transition-colors"
                                                  >
                                                    <HardDrive className="h-3.5 w-3.5" />
                                                  </button>
                                                )}

                                              <button
                                                type="button"
                                                onClick={() =>
                                                  beginRename(entry)
                                                }
                                                title="重命名"
                                                className="rounded-lg p-1 text-slate-400 hover:bg-slate-900/[0.06] hover:text-sky-600 transition-colors"
                                              >
                                                <Pencil className="h-3.5 w-3.5" />
                                              </button>

                                              <button
                                                type="button"
                                                onClick={() =>
                                                  stageClipboard('copy', [
                                                    entry.path,
                                                  ])
                                                }
                                                title="复制"
                                                className="rounded-lg p-1 text-slate-400 hover:bg-slate-900/[0.06] hover:text-sky-600 transition-colors"
                                              >
                                                <Copy className="h-3.5 w-3.5" />
                                              </button>

                                              {isAdmin && !isMounted && (
                                                <button
                                                  type="button"
                                                  onClick={() =>
                                                    setConfirmDeletePaths([
                                                      entry.path,
                                                    ])
                                                  }
                                                  title="删除"
                                                  className="rounded-lg p-1 text-slate-400 hover:bg-rose-500/12 hover:text-rose-600 transition-colors"
                                                >
                                                  <Trash2 className="h-3.5 w-3.5" />
                                                </button>
                                              )}
                                            </div>
                                          )}

                                          {isDir && (
                                            <button
                                              type="button"
                                              onClick={() =>
                                                void loadDirectory(entry.path, {
                                                  motionHint: {
                                                    axis: 'x',
                                                    dir: 1,
                                                  },
                                                })
                                              }
                                              className="inline-flex items-center gap-0.5 text-[11px] text-slate-400 group-hover:text-sky-600 transition-colors"
                                            >
                                              <ChevronRight className="h-3.5 w-3.5" />
                                            </button>
                                          )}
                                        </div>
                                      </motion.div>
                                    );
                                  })}
                                </AnimatePresence>
                              </div>
                            ) : (
                              /* Grid Layout View */
                              <div className="grid grid-cols-2 sm:grid-cols-3 xl:grid-cols-4 gap-2.5">
                                <AnimatePresence mode="popLayout" initial={false}>
                                  {filteredEntries.map((entry) => {
                                    const isDir = entry.type === 'directory';
                                    const isMounted =
                                      Boolean(entry.alreadyMounted) ||
                                      mountedByPath.has(entry.path);
                                    const isSelected = selectedPaths.includes(
                                      entry.path
                                    );

                                    return (
                                      <motion.div
                                        layout
                                        key={entry.path}
                                        initial={{ opacity: 0, scale: 0.94 }}
                                        animate={{ opacity: 1, scale: 1 }}
                                        exit={{ opacity: 0, scale: 0.9 }}
                                        whileHover={{ y: -2 }}
                                        transition={{
                                          type: 'spring',
                                          stiffness: 420,
                                          damping: 30,
                                        }}
                                        className={`group relative rounded-xl border p-3 text-xs transition-colors ${
                                          isSelected
                                            ? 'glass-nav-active border-sky-500/35'
                                            : 'border-slate-900/10 bg-white/60 dark:bg-white/[0.03] hover:border-sky-500/30'
                                        }`}
                                      >
                                        <div className="flex items-start justify-between gap-2">
                                          <button
                                            type="button"
                                            onClick={() =>
                                              isDir
                                                ? void loadDirectory(
                                                    entry.path,
                                                    {
                                                      motionHint: {
                                                        axis: 'x',
                                                        dir: 1,
                                                      },
                                                    }
                                                  )
                                                : toggleSelectEntry(entry.path)
                                            }
                                            className="flex h-9 w-9 items-center justify-center rounded-xl bg-slate-900/[0.04] dark:bg-white/[0.06]"
                                          >
                                            {isDir ? (
                                              isMounted ? (
                                                <FolderCheck className="h-5 w-5 text-emerald-600" />
                                              ) : (
                                                <Folder className="h-5 w-5 text-sky-600" />
                                              )
                                            ) : entry.isMediaFile ? (
                                              <Film className="h-5 w-5 text-indigo-500" />
                                            ) : (
                                              <FileText className="h-5 w-5 text-slate-400" />
                                            )}
                                          </button>

                                          {canEdit && (
                                            <button
                                              type="button"
                                              onClick={() =>
                                                toggleSelectEntry(entry.path)
                                              }
                                              className="text-slate-400 hover:text-sky-600"
                                            >
                                              {isSelected ? (
                                                <CheckSquare className="h-4 w-4 text-sky-600" />
                                              ) : (
                                                <Square className="h-4 w-4" />
                                              )}
                                            </button>
                                          )}
                                        </div>

                                        <button
                                          type="button"
                                          onClick={() =>
                                            isDir
                                              ? void loadDirectory(entry.path, {
                                                  motionHint: {
                                                    axis: 'x',
                                                    dir: 1,
                                                  },
                                                })
                                              : toggleSelectEntry(entry.path)
                                          }
                                          className="mt-2.5 block w-full text-left"
                                        >
                                          <p
                                            title={entry.name}
                                            className="font-mono font-medium text-slate-900 truncate group-hover:text-sky-700"
                                          >
                                            {entry.name}
                                          </p>
                                          <p className="mt-0.5 text-[10px] text-slate-500 truncate">
                                            {isDir
                                              ? isMounted
                                                ? '已挂载媒体库目录'
                                                : '文件夹 · 点击进入'
                                              : `${formatFileSize(entry.sizeBytes)}${
                                                  entry.boundEpisodeCode
                                                    ? ` · ${entry.boundEpisodeCode}`
                                                    : ''
                                                }`}
                                          </p>
                                        </button>
                                      </motion.div>
                                    );
                                  })}
                                </AnimatePresence>
                              </div>
                            )}
                          </motion.div>
                        </AnimatePresence>
                      )}
                    </div>
                  </div>
                </div>
              </motion.div>
            ) : (
              /* ==============================================================
               * Pane 2: Smart Local Media Library Bind View (Animated Slide-In)
               * ============================================================== */
              <motion.div
                key="pane-bind"
                initial={{ opacity: 0, x: 32 }}
                animate={{ opacity: 1, x: 0 }}
                exit={{ opacity: 0, x: 24 }}
                transition={{
                  type: 'spring',
                  stiffness: 390,
                  damping: 34,
                  mass: 0.82,
                }}
                className="flex-1 flex flex-col min-h-0 overflow-hidden"
              >
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-900/10 bg-slate-900/[0.02] px-5 sm:px-6 py-3">
                  <div className="flex items-center gap-3 min-w-0">
                    <motion.button
                      type="button"
                      whileTap={{ scale: 0.94 }}
                      onClick={() => setActivePane('explorer')}
                      className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-slate-700 hover:text-slate-900 shrink-0"
                    >
                      <ArrowLeft className="h-3.5 w-3.5" />
                      返回文件列表
                    </motion.button>
                    <div className="text-xs min-w-0">
                      <span className="text-slate-500">扫描范围：</span>
                      <code className="font-mono font-semibold text-slate-900 truncate">
                        {bindTargetPaths.length > 0
                          ? `已选 ${bindTargetPaths.length} 个指定项目`
                          : bindScanDir || currentPath}
                      </code>
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center gap-3 text-xs">
                    <label className="inline-flex items-center gap-1.5 text-slate-600 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={bindRecursive}
                        onChange={(e) => {
                          const next = e.target.checked;
                          setBindRecursive(next);
                          void runBindPreview({ recursive: next });
                        }}
                        className="h-3.5 w-3.5 rounded border-slate-300 accent-sky-600"
                      />
                      递归扫描子目录
                    </label>
                    <button
                      type="button"
                      disabled={bindLoading}
                      onClick={() => void runBindPreview({})}
                      className="glass-control inline-flex items-center gap-1 rounded-xl px-3 py-1.5 text-xs font-medium text-sky-700"
                    >
                      <RefreshCw
                        className={`h-3.5 w-3.5 ${
                          bindLoading ? 'animate-spin' : ''
                        }`}
                      />
                      重新识别
                    </button>
                  </div>
                </div>

                {/* Bind Mode Sliding Selector */}
                <div className="border-b border-slate-900/10 px-5 sm:px-6 py-3 space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div
                      ref={bindMethodTabs}
                      role="radiogroup"
                      aria-label="入库归档方式"
                      className="glass-control relative inline-flex flex-wrap items-center gap-1 rounded-xl p-1 text-xs"
                    >
                      {bindMethodRect.ready && (
                        <motion.div
                          aria-hidden="true"
                          initial={false}
                          animate={{
                            x: bindMethodRect.left,
                            y: bindMethodRect.top - 4,
                            width: bindMethodRect.width,
                            height: bindMethodRect.height,
                          }}
                          transition={
                            bindMethodAnimate
                              ? {
                                  type: 'spring',
                                  stiffness: 420,
                                  damping: 32,
                                  mass: 0.8,
                                }
                              : { duration: 0 }
                          }
                          className="glass-active-pill pointer-events-none absolute top-1 left-0 rounded-lg"
                        />
                      )}
                      {BIND_MODES.map((bm) => (
                        <button
                          key={bm.id}
                          data-indicator-key={bm.id}
                          type="button"
                          onClick={() => {
                            setBindMode(bm.id);
                            void runBindPreview({ nextMode: bm.id });
                          }}
                          className={`relative z-10 rounded-lg px-3 py-1.5 font-medium transition-colors ${
                            bindMode === bm.id
                              ? 'text-sky-700 font-semibold'
                              : 'text-slate-600 hover:text-slate-900'
                          }`}
                        >
                          {bm.label}
                        </button>
                      ))}
                    </div>

                    <span className="text-[11px] text-slate-500">
                      {BIND_MODES.find((m) => m.id === bindMode)?.desc}
                    </span>
                  </div>
                </div>

                {/* Candidate Rows */}
                <div className="flex-1 overflow-y-auto p-4 sm:p-5 space-y-2.5">
                  {bindLoading ? (
                    <div className="flex items-center justify-center gap-2 py-20 text-xs text-slate-500">
                      <Loader2 className="h-4 w-4 animate-spin text-sky-600" />
                      正在智能解析本地视频文件名、剧集匹配与目标路径...
                    </div>
                  ) : bindRows.length === 0 ? (
                    <div className="flex flex-col items-center justify-center py-16 text-center space-y-2">
                      <Sparkles className="h-7 w-7 text-slate-300" />
                      <p className="text-xs font-medium text-slate-600">
                        所选范围内未发现可绑定的本地视频文件（支持 MKV / MP4 / AVI / TS / MOV 等）
                      </p>
                    </div>
                  ) : (
                    bindRows.map((row, idx) => (
                      <motion.div
                        layout
                        key={row.filePath}
                        initial={{ opacity: 0, y: 10 }}
                        animate={{ opacity: 1, y: 0 }}
                        transition={{
                          type: 'spring',
                          stiffness: 400,
                          damping: 32,
                          delay: Math.min(idx * 0.025, 0.2),
                        }}
                        className={`rounded-xl border p-3.5 space-y-2.5 text-xs transition-colors ${
                          row.selected
                            ? 'border-sky-500/30 bg-white/75 dark:bg-white/[0.04]'
                            : 'border-slate-900/10 bg-slate-900/[0.02] opacity-65'
                        }`}
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <label className="flex items-center gap-2 min-w-0 cursor-pointer">
                            <input
                              type="checkbox"
                              checked={row.selected}
                              onChange={(e) => {
                                const checked = e.target.checked;
                                setBindRows((prev) =>
                                  prev.map((r, i) =>
                                    i === idx ? { ...r, selected: checked } : r
                                  )
                                );
                              }}
                              className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                            />
                            <Film className="h-4 w-4 text-indigo-500 shrink-0" />
                            <span className="font-mono font-semibold text-slate-900 truncate">
                              {row.fileName}
                            </span>
                            <span className="font-mono text-[11px] text-slate-400 shrink-0">
                              ({row.sizeGB.toFixed(2)} GB)
                            </span>
                          </label>

                          <div className="flex items-center gap-1.5">
                            {row.alreadyBoundTo && (
                              <span className="rounded-md bg-emerald-500/12 px-2 py-0.5 text-[10px] font-medium text-emerald-700">
                                当前已绑：{row.alreadyBoundTo}
                              </span>
                            )}
                            <span
                              className={`rounded-md px-2 py-0.5 text-[10px] font-medium ${
                                row.matchConfidence === 'parsed' ||
                                row.matchConfidence === 'exact'
                                  ? 'bg-sky-500/12 text-sky-700'
                                  : 'bg-amber-500/12 text-amber-700'
                              }`}
                            >
                              {row.matchConfidence === 'parsed' ||
                              row.matchConfidence === 'exact'
                                ? '智能识别命中'
                                : '请核对季集号'}
                            </span>
                          </div>
                        </div>

                        <div className="grid grid-cols-1 sm:grid-cols-12 gap-2.5 items-center">
                          <div className="sm:col-span-5">
                            <GlassSelect
                              size="sm"
                              value={row.seriesId}
                              onChange={(val) =>
                                setBindRows((prev) =>
                                  prev.map((r, i) =>
                                    i === idx ? { ...r, seriesId: val } : r
                                  )
                                )
                              }
                              options={series.map((s) => ({
                                value: s.id,
                                label: `${s.title} (${s.year})`,
                              }))}
                            />
                          </div>

                          <label className="sm:col-span-2 flex items-center gap-1.5">
                            <span className="text-slate-500 shrink-0">季</span>
                            <input
                              type="number"
                              min={0}
                              max={50}
                              value={row.seasonNumber}
                              onChange={(e) =>
                                setBindRows((prev) =>
                                  prev.map((r, i) =>
                                    i === idx
                                      ? {
                                          ...r,
                                          seasonNumber: Number(e.target.value),
                                        }
                                      : r
                                  )
                                )
                              }
                              className="glass-control w-full rounded-lg px-2 py-1 font-mono text-xs text-slate-900"
                            />
                          </label>

                          <label className="sm:col-span-2 flex items-center gap-1.5">
                            <span className="text-slate-500 shrink-0">集</span>
                            <input
                              type="number"
                              min={1}
                              max={2000}
                              value={row.episodeNumber}
                              onChange={(e) =>
                                setBindRows((prev) =>
                                  prev.map((r, i) =>
                                    i === idx
                                      ? {
                                          ...r,
                                          episodeNumber: Number(e.target.value),
                                        }
                                      : r
                                  )
                                )
                              }
                              className="glass-control w-full rounded-lg px-2 py-1 font-mono text-xs text-slate-900"
                            />
                          </label>

                          <div className="sm:col-span-3">
                            <GlassSelect
                              size="sm"
                              mono
                              value={row.quality}
                              onChange={(val) =>
                                setBindRows((prev) =>
                                  prev.map((r, i) =>
                                    i === idx
                                      ? { ...r, quality: val as QualityTier }
                                      : r
                                  )
                                )
                              }
                              options={ALL_QUALITIES.map((q) => ({
                                value: q,
                                label: q,
                              }))}
                            />
                          </div>
                        </div>

                        {row.targetPreviewPath && bindMode !== 'inplace' && (
                          <p className="font-mono text-[11px] text-slate-500 truncate">
                            归档预览 →{' '}
                            <span className="text-sky-700">
                              {row.targetPreviewPath}
                            </span>
                          </p>
                        )}
                      </motion.div>
                    ))
                  )}
                </div>
              </motion.div>
            )}
          </AnimatePresence>
        </div>

        {/* Footer: Disk Space Gauge, Error Alert & Mode-Aware Action CTAs */}
        <div className="border-t border-slate-900/10 bg-slate-900/[0.025] px-5 sm:px-6 py-3.5 space-y-2.5">
          <AnimatePresence>
            {errorMsg && (
              <motion.div
                key={`err-${errorMsg}`}
                role="alert"
                initial={{ opacity: 0, y: 6 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: 4 }}
                className="flex items-center justify-between gap-2 rounded-xl border border-rose-500/25 bg-rose-500/10 px-3.5 py-2 text-xs text-rose-700"
              >
                <div className="flex items-center gap-2">
                  <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                  <span>{errorMsg}</span>
                </div>
                <button
                  type="button"
                  onClick={() => setErrorMsg('')}
                  className="text-rose-500 hover:text-rose-800"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </motion.div>
            )}
          </AnimatePresence>

          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3.5">
            {/* Storage Inspector & Capacity Gauge */}
            <div className="flex-1 min-w-0 space-y-1.5">
              <div className="flex flex-wrap items-center gap-2 text-xs">
                <span className="text-slate-500">当前位置：</span>
                <code className="rounded-lg border border-slate-900/10 bg-slate-900/[0.04] px-2 py-0.5 font-mono font-semibold text-slate-900 break-all">
                  {currentPath}
                </code>

                {browse && (
                  <>
                    <span
                      className={`rounded-md px-1.5 py-0.5 text-[10px] font-medium ${
                        browse.isSimulated
                          ? 'bg-indigo-500/10 text-indigo-700'
                          : 'bg-sky-500/10 text-sky-700'
                      }`}
                    >
                      {browse.isSimulated
                        ? '虚拟 NAS 空间'
                        : '物理磁盘 (Statfs)'}
                    </span>

                    {browse.exists ? (
                      browse.writable ? (
                        <span className="inline-flex items-center gap-1 text-[11px] text-emerald-600 font-medium">
                          <CheckCircle2 className="h-3 w-3" />
                          可读写
                        </span>
                      ) : (
                        <span className="inline-flex items-center gap-1 text-[11px] text-amber-600 font-medium">
                          <Lock className="h-3 w-3" />
                          只读
                        </span>
                      )
                    ) : (
                      <span className="text-[11px] text-sky-600 font-medium">
                        待创建路径
                      </span>
                    )}
                  </>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-3 text-xs">
                <div className="flex items-center gap-2 min-w-[200px] max-w-xs flex-1">
                  <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-slate-900/10">
                    <motion.div
                      initial={false}
                      animate={{ width: `${usedPct}%` }}
                      transition={{
                        type: 'spring',
                        stiffness: 300,
                        damping: 30,
                      }}
                      className={`h-full rounded-full ${
                        usedPct > 85
                          ? 'bg-gradient-to-r from-amber-500 to-amber-400'
                          : 'bg-gradient-to-r from-sky-600 to-sky-400'
                      }`}
                    />
                  </div>
                  <span className="font-mono text-[11px] tabular-nums text-slate-500 shrink-0">
                    可用 {formatCapacity(displayFreeGB)} /{' '}
                    {formatCapacity(displayTotalGB)}
                  </span>
                </div>

                {browse?.isSimulated && !isCurrentMounted && (
                  <label className="inline-flex items-center gap-1.5 text-[11px] text-slate-600">
                    <span>虚拟容量(GB)：</span>
                    <input
                      type="number"
                      min={100}
                      step={500}
                      value={virtualTotalGB}
                      onChange={(e) =>
                        setVirtualTotalGB(Number(e.target.value))
                      }
                      className="glass-control w-20 rounded-lg px-2 py-0.5 font-mono text-xs text-slate-900"
                    />
                  </label>
                )}
              </div>
            </div>

            {/* Footer Right CTAs */}
            <div className="flex items-center justify-end gap-2.5 shrink-0">
              {activePane === 'bind' ? (
                <>
                  <motion.button
                    type="button"
                    whileTap={{ scale: 0.96 }}
                    onClick={() => setActivePane('explorer')}
                    className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 whitespace-nowrap"
                  >
                    返回浏览
                  </motion.button>
                  <motion.button
                    type="button"
                    whileHover={{ scale: 1.02 }}
                    whileTap={{ scale: 0.96 }}
                    disabled={
                      bindSubmitting ||
                      bindLoading ||
                      bindRows.filter((r) => r.selected).length === 0
                    }
                    onClick={() => void handleExecuteManualBind()}
                    className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white whitespace-nowrap disabled:opacity-45"
                  >
                    {bindSubmitting ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Link2 className="h-3.5 w-3.5" />
                    )}
                    {bindSubmitting
                      ? '正在入库...'
                      : `确认绑定 (${bindRows.filter((r) => r.selected).length})`}
                  </motion.button>
                </>
              ) : isPicker ? (
                <>
                  <motion.button
                    type="button"
                    whileTap={{ scale: 0.96 }}
                    onClick={onClose}
                    className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 whitespace-nowrap"
                  >
                    取消
                  </motion.button>
                  <motion.button
                    type="button"
                    whileHover={{ scale: 1.02 }}
                    whileTap={{ scale: 0.96 }}
                    disabled={
                      submittingMount ||
                      initialLoading ||
                      !browse ||
                      (isCurrentMounted && !allowSelectExisting)
                    }
                    onClick={() => void handlePickerConfirm()}
                    className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white transition-all whitespace-nowrap disabled:opacity-45 disabled:cursor-not-allowed"
                  >
                    {selectPathOnly ? (
                      <>
                        <FolderCheck className="h-3.5 w-3.5" />
                        选择此扫描目录
                      </>
                    ) : isCurrentMounted ? (
                      <>
                        <FolderCheck className="h-3.5 w-3.5" />
                        {allowSelectExisting
                          ? '选择此已挂载路径'
                          : '该路径已挂载'}
                      </>
                    ) : (
                      <>
                        <FolderPlus className="h-3.5 w-3.5" />
                        {submittingMount
                          ? '正在挂载...'
                          : browse &&
                              !browse.exists &&
                              browse.parentWritable &&
                              !browse.isSimulated
                            ? '创建并选择此路径'
                            : allowSelectExisting
                              ? '挂载并选择此路径'
                              : '添加此存储路径'}
                      </>
                    )}
                  </motion.button>
                </>
              ) : (
                <>
                  {canEdit && series.length > 0 && (
                    <motion.button
                      type="button"
                      whileHover={{ scale: 1.02 }}
                      whileTap={{ scale: 0.96 }}
                      onClick={() => openBindPaneForSelection()}
                      className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-medium text-indigo-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
                    >
                      <Link2 className="h-3.5 w-3.5" />
                      {selectedPaths.length > 0
                        ? `绑定所选 (${selectedPaths.length})`
                        : '扫描当前目录入库'}
                    </motion.button>
                  )}

                  {isAdmin && !isCurrentMounted && (
                    <motion.button
                      type="button"
                      whileHover={{ scale: 1.02 }}
                      whileTap={{ scale: 0.96 }}
                      disabled={submittingMount || initialLoading || !browse}
                      onClick={() => void handleMountDirectory(currentPath)}
                      className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap disabled:opacity-45"
                    >
                      <FolderPlus className="h-3.5 w-3.5" />
                      {submittingMount ? '挂载中...' : '挂载当前目录'}
                    </motion.button>
                  )}

                  <motion.button
                    type="button"
                    whileHover={{ scale: 1.02 }}
                    whileTap={{ scale: 0.96 }}
                    onClick={onClose}
                    className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white whitespace-nowrap"
                  >
                    完成
                  </motion.button>
                </>
              )}
            </div>
          </div>
        </div>
      </motion.div>

      <AnimatePresence>
        {cleanupOpen && (
          <FolderCleanupModal
            key={`fm-cleanup-${currentPath}`}
            title={`清理多余与空文件夹 · ${currentPath}`}
            paths={[currentPath]}
            defaultMaxDepth={naming?.cleanMaxDepth ?? 5}
            defaultArchiveDir={naming?.cleanArchiveDir ?? 'archiver'}
            onClose={() => setCleanupOpen(false)}
            onCompleted={({ summary, bootstrap }) => {
              if (bootstrap) {
                onBootstrapUpdated?.(bootstrap);
              }
              flashBanner(summary);
              onNotify?.(summary);
              void loadDirectory(currentPath, {
                files: includeFiles,
                hidden: showHidden,
                historyAction: 'replace',
              });
            }}
          />
        )}
      </AnimatePresence>
    </motion.div>
  );
}
