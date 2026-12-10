import { useEffect, useMemo, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  AlertTriangle,
  CheckCircle2,
  Eye,
  EyeOff,
  Loader2,
  PlugZap,
  Plus,
  Save,
  ShieldAlert,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import type {
  DownloadClient,
  DownloadClientImplementation,
} from '@/types';
import { GlassSelect } from './GlassSelect';

export interface DownloadClientPreset {
  implementation: DownloadClientImplementation;
  label: string;
  protocol: 'Torrent' | 'Usenet';
  badge: string;
  defaultPort: number;
  defaultUrlBase: string;
  defaultCategory: string;
  authMode: 'userpass' | 'passwordOnly' | 'tokenOnly' | 'apikeyAndOptionalBasic';
  rpcHint: string;
  description: string;
}

export const DOWNLOAD_CLIENT_PRESETS: DownloadClientPreset[] = [
  {
    implementation: 'qBittorrent',
    label: 'qBittorrent',
    protocol: 'Torrent',
    badge: 'BT / PT 主力',
    defaultPort: 8080,
    defaultUrlBase: '',
    defaultCategory: 'tv-sonarr',
    authMode: 'userpass',
    rpcHint: '/api/v2',
    description: '支持分类自动归档、多标签、子目录布局、首尾分片优先与分享率限制',
  },
  {
    implementation: 'Transmission',
    label: 'Transmission',
    protocol: 'Torrent',
    badge: 'PT 轻量保种',
    defaultPort: 9091,
    defaultUrlBase: '/transmission/rpc',
    defaultCategory: 'tv-sonarr',
    authMode: 'userpass',
    rpcHint: '/transmission/rpc',
    description: '低内存占用，适合 NAS 7×24 大规模挂机保种与独立目录分发',
  },
  {
    implementation: 'Deluge',
    label: 'Deluge',
    protocol: 'Torrent',
    badge: 'BT 抢速盒子',
    defaultPort: 8112,
    defaultUrlBase: '/json',
    defaultCategory: 'tv-sonarr',
    authMode: 'passwordOnly',
    rpcHint: '/json',
    description: '通过 Deluge WebUI JSON-RPC 连接（需启用 Label 插件以支持分类）',
  },
  {
    implementation: 'rTorrent',
    label: 'rTorrent',
    protocol: 'Torrent',
    badge: 'Seedbox 常用',
    defaultPort: 8080,
    defaultUrlBase: '/RPC2',
    defaultCategory: 'tv-sonarr',
    authMode: 'userpass',
    rpcHint: '/RPC2',
    description: '通过 XML-RPC / ruTorrent HTTP RPC 通道连接高性能专用盒子',
  },
  {
    implementation: 'Aria2',
    label: 'Aria2',
    protocol: 'Torrent',
    badge: 'JSON-RPC',
    defaultPort: 6800,
    defaultUrlBase: '/jsonrpc',
    defaultCategory: 'tv-sonarr',
    authMode: 'tokenOnly',
    rpcHint: '/jsonrpc',
    description: '支持 BT 磁力与多线程协议，使用 rpc-secret Token 令牌鉴权',
  },
  {
    implementation: 'SABnzbd',
    label: 'SABnzbd',
    protocol: 'Usenet',
    badge: 'Usenet',
    defaultPort: 8085,
    defaultUrlBase: '',
    defaultCategory: 'tv',
    authMode: 'apikeyAndOptionalBasic',
    rpcHint: '/api',
    description: '主流 Usenet 自动解压与校验下载器，使用完整 API Key 通信',
  },
  {
    implementation: 'NZBGet',
    label: 'NZBGet',
    protocol: 'Usenet',
    badge: 'Usenet C++',
    defaultPort: 6789,
    defaultUrlBase: '/jsonrpc',
    defaultCategory: 'tv',
    authMode: 'userpass',
    rpcHint: '/jsonrpc',
    description: '轻量高速 C++ Usenet 客户端，使用 ControlUsername 与密码认证',
  },
];

export function getClientPreset(
  impl: DownloadClientImplementation
): DownloadClientPreset {
  return (
    DOWNLOAD_CLIENT_PRESETS.find((p) => p.implementation === impl) ??
    DOWNLOAD_CLIENT_PRESETS[0]
  );
}

interface AnimatedSwitchProps {
  checked: boolean;
  onChange: (next: boolean) => void;
  tone?: 'sky' | 'amber';
  ariaLabel?: string;
}

function AnimatedSwitch({
  checked,
  onChange,
  tone = 'sky',
  ariaLabel,
}: AnimatedSwitchProps) {
  const activeBg =
    tone === 'amber'
      ? 'bg-amber-500 border-amber-500/40'
      : 'bg-sky-500 border-sky-500/40';
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={ariaLabel}
      onClick={() => onChange(!checked)}
      className={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full border p-0.5 transition-colors duration-200 focus:outline-none focus:ring-2 focus:ring-sky-500/30 ${
        checked
          ? activeBg
          : 'border-slate-900/15 bg-slate-900/12 dark:border-white/15 dark:bg-white/12'
      }`}
    >
      <motion.span
        layout
        transition={{ type: 'spring', stiffness: 540, damping: 32, mass: 0.7 }}
        className={`h-3.5 w-3.5 rounded-full bg-white shadow-sm ${
          checked ? 'ml-auto' : 'ml-0'
        }`}
      />
    </button>
  );
}

interface DownloadClientModalProps {
  initialClient?: DownloadClient | null;
  existingCount: number;
  onClose: () => void;
  onSave: (
    client: Partial<DownloadClient> & {
      name: string;
      host: string;
      port: number;
    }
  ) => Promise<void>;
}

type ModalSection = 'connection' | 'paths' | 'behavior';

const MODAL_SECTION_ORDER: ModalSection[] = ['connection', 'paths', 'behavior'];

const QUICK_TAGS = ['剧脉自动化', 'PT保种', '洗版升级', '新番追更'];

const SEED_TIME_PRESETS: ReadonlyArray<readonly [string, number]> = [
  ['不限', 0],
  ['3天 (H&R)', 4320],
  ['10天', 14400],
  ['30天', 43200],
];

export function DownloadClientModal({
  initialClient,
  existingCount,
  onClose,
  onSave,
}: DownloadClientModalProps) {
  const isEditing = Boolean(initialClient?.id);
  const initialPreset = getClientPreset(
    initialClient?.implementation ?? 'qBittorrent'
  );

  const [section, setSection] = useState<ModalSection>('connection');
  const [sectionDir, setSectionDir] = useState<1 | -1>(1);
  const [hasSwitchedSection, setHasSwitchedSection] = useState(false);
  const [bindSectionTabs, sectionRect, sectionAnimate] =
    useSlidingIndicator(section);

  const [implementation, setImplementation] =
    useState<DownloadClientImplementation>(
      initialClient?.implementation ?? 'qBittorrent'
    );
  const [name, setName] = useState(
    initialClient?.name ?? 'qBittorrent NAS 下载节点'
  );
  const [enabled, setEnabled] = useState(initialClient?.enabled ?? true);
  const [priority, setPriority] = useState(
    initialClient?.priority ?? Math.min(50, existingCount + 1)
  );

  // Connection & SSL
  const [host, setHost] = useState(initialClient?.host ?? '');
  const [port, setPort] = useState(
    initialClient?.port ?? initialPreset.defaultPort
  );
  const [useSsl, setUseSsl] = useState(initialClient?.useSsl ?? false);
  const [skipCertVerify, setSkipCertVerify] = useState(
    initialClient?.skipCertVerify ?? false
  );
  const [urlBase, setUrlBase] = useState(
    initialClient?.urlBase ?? initialPreset.defaultUrlBase
  );

  // Auth
  const [username, setUsername] = useState(
    initialClient?.username ??
      (initialPreset.authMode === 'userpass' ? 'admin' : '')
  );
  const [password, setPassword] = useState(initialClient?.password ?? '');
  const [apiKey, setApiKey] = useState(initialClient?.apiKey ?? '');
  const [showSecret, setShowSecret] = useState(false);

  // Categories, Tags & Paths
  const [category, setCategory] = useState(
    initialClient?.category ?? initialPreset.defaultCategory
  );
  const [animeCategory, setAnimeCategory] = useState(
    initialClient?.animeCategory ?? ''
  );
  const [tags, setTags] = useState<string[]>(
    initialClient?.tags ?? ['剧脉自动化']
  );
  const [tagInput, setTagInput] = useState('');
  const [savePath, setSavePath] = useState(initialClient?.savePath ?? '');
  const [remotePath, setRemotePath] = useState(initialClient?.remotePath ?? '');
  const [localPath, setLocalPath] = useState(initialClient?.localPath ?? '');

  // Torrent / Seeding / Cleanup behavior
  const [initialState, setInitialState] = useState<
    'start' | 'forceStart' | 'paused'
  >(initialClient?.initialState ?? 'start');
  const [contentLayout, setContentLayout] = useState<
    'original' | 'subfolder' | 'noSubfolder'
  >(initialClient?.contentLayout ?? 'original');
  const [recentPriority, setRecentPriority] = useState<'default' | 'first'>(
    initialClient?.recentPriority ?? 'first'
  );
  const [sequentialOrder, setSequentialOrder] = useState(
    initialClient?.sequentialOrder ?? false
  );
  const [firstAndLastPiece, setFirstAndLastPiece] = useState(
    initialClient?.firstAndLastPiece ?? true
  );
  const [dontSaveTorrent, setDontSaveTorrent] = useState(
    initialClient?.dontSaveTorrent ?? false
  );
  const [seedRatioLimit, setSeedRatioLimit] = useState<number>(
    initialClient?.seedRatioLimit ?? 2.0
  );
  const [seedTimeLimitMinutes, setSeedTimeLimitMinutes] = useState<number>(
    initialClient?.seedTimeLimitMinutes ?? 14400
  );
  const [removeCompletedDownloads, setRemoveCompletedDownloads] = useState(
    initialClient?.removeCompletedDownloads ?? false
  );
  const [removeSourceFiles, setRemoveSourceFiles] = useState(
    initialClient?.removeSourceFiles ??
      initialClient?.removeCompletedDownloads ??
      false
  );
  const [removeFailedDownloads, setRemoveFailedDownloads] = useState(
    initialClient?.removeFailedDownloads ?? true
  );

  // Submission & test state
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<{
    ok: boolean;
    latencyMs: number;
    detail: string;
  } | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onClose]);

  const activePreset = useMemo(
    () => getClientPreset(implementation),
    [implementation]
  );

  const switchSection = (next: ModalSection) => {
    if (next === section) return;
    setSectionDir(
      MODAL_SECTION_ORDER.indexOf(next) >= MODAL_SECTION_ORDER.indexOf(section)
        ? 1
        : -1
    );
    setHasSwitchedSection(true);
    setSection(next);
  };

  const handleSelectImplementation = (next: DownloadClientImplementation) => {
    if (next === implementation) return;
    const prevPreset = getClientPreset(implementation);
    const nextPreset = getClientPreset(next);
    setImplementation(next);
    setTestResult(null);
    setErrorMsg('');

    if (!isEditing) {
      if (port === prevPreset.defaultPort) {
        setPort(nextPreset.defaultPort);
      }
      if (urlBase === prevPreset.defaultUrlBase) {
        setUrlBase(nextPreset.defaultUrlBase);
      }
      if (category === prevPreset.defaultCategory) {
        setCategory(nextPreset.defaultCategory);
      }
      if (!name.trim() || name.includes(prevPreset.label)) {
        setName(
          `${nextPreset.label} ${
            nextPreset.protocol === 'Usenet' ? 'Usenet 节点' : 'NAS 下载节点'
          }`
        );
      }
      if (nextPreset.protocol === 'Usenet') {
        setRemoveCompletedDownloads(true);
        setRemoveSourceFiles(true);
      } else {
        setRemoveCompletedDownloads(false);
        setRemoveSourceFiles(false);
      }
    }
  };

  const rpcEndpointPreview = useMemo(() => {
    const scheme = useSsl ? 'https' : 'http';
    const cleanHost = host.trim() || '127.0.0.1';
    const cleanBase = urlBase.trim()
      ? (urlBase.trim().startsWith('/')
          ? urlBase.trim()
          : `/${urlBase.trim()}`
        ).replace(/\/+$/, '')
      : '';

    let suffix = cleanBase;
    switch (implementation) {
      case 'qBittorrent':
        suffix = `${cleanBase}/api/v2`;
        break;
      case 'Transmission':
        suffix = cleanBase || '/transmission/rpc';
        break;
      case 'Deluge':
        suffix = cleanBase || '/json';
        break;
      case 'rTorrent':
        suffix = cleanBase || '/RPC2';
        break;
      case 'Aria2':
      case 'NZBGet':
        suffix = cleanBase || '/jsonrpc';
        break;
      case 'SABnzbd':
        suffix = `${cleanBase}/api`;
        break;
    }
    return `${scheme}://${cleanHost}:${port || activePreset.defaultPort}${suffix}`;
  }, [useSsl, host, port, urlBase, implementation, activePreset.defaultPort]);

  const buildPayload = (): Partial<DownloadClient> & {
    name: string;
    host: string;
    port: number;
  } => ({
    ...(initialClient?.id ? { id: initialClient.id } : {}),
    name: name.trim(),
    implementation,
    protocol: activePreset.protocol,
    host: host.trim(),
    port: Number(port) || activePreset.defaultPort,
    useSsl,
    skipCertVerify: useSsl ? skipCertVerify : false,
    urlBase: urlBase.trim(),
    username: username.trim(),
    password,
    apiKey: apiKey.trim(),
    category: category.trim() || activePreset.defaultCategory,
    animeCategory: animeCategory.trim(),
    tags,
    savePath: savePath.trim(),
    remotePath: remotePath.trim(),
    localPath: localPath.trim(),
    initialState,
    contentLayout,
    recentPriority,
    sequentialOrder:
      activePreset.protocol === 'Torrent' ? sequentialOrder : false,
    firstAndLastPiece:
      activePreset.protocol === 'Torrent' ? firstAndLastPiece : false,
    dontSaveTorrent: implementation === 'Aria2' ? dontSaveTorrent : false,
    seedRatioLimit:
      activePreset.protocol === 'Torrent'
        ? Math.max(0, Number(seedRatioLimit) || 0)
        : 0,
    seedTimeLimitMinutes:
      activePreset.protocol === 'Torrent'
        ? Math.max(0, Math.round(Number(seedTimeLimitMinutes) || 0))
        : 0,
    removeCompletedDownloads,
    removeSourceFiles,
    removeFailedDownloads,
    enabled,
    priority: Math.max(1, Math.min(50, Number(priority) || 1)),
  });

  const addTag = (raw: string) => {
    const parts = raw
      .split(/[,，\s]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (parts.length === 0) return;
    setTags((prev) => {
      const next = [...prev];
      for (const p of parts) {
        if (!next.some((t) => t.toLowerCase() === p.toLowerCase())) {
          next.push(p);
        }
      }
      return next;
    });
    setTagInput('');
  };

  const removeTag = (target: string) => {
    setTags((prev) => prev.filter((t) => t !== target));
  };

  const handleTestConnection = async () => {
    if (!host.trim()) {
      setErrorMsg('请先填写下载器主机 IP 或域名');
      switchSection('connection');
      return;
    }
    if (port <= 0 || port > 65535) {
      setErrorMsg('端口号需在 1–65535 之间');
      switchSection('connection');
      return;
    }
    setErrorMsg('');
    setTesting(true);
    setTestResult(null);
    try {
      const res = await api.testDownloadClientConfig(buildPayload());
      setTestResult(res);
    } catch (err) {
      setTestResult({
        ok: false,
        latencyMs: 0,
        detail: err instanceof Error ? err.message : '连接探测请求失败',
      });
    } finally {
      setTesting(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) {
      setErrorMsg('请填写下载器节点名称');
      switchSection('connection');
      return;
    }
    if (!host.trim()) {
      setErrorMsg('请填写下载器主机 IP 或域名');
      switchSection('connection');
      return;
    }
    if (!port || port <= 0 || port > 65535) {
      setErrorMsg('请输入有效端口号 (1–65535)');
      switchSection('connection');
      return;
    }
    if (implementation === 'SABnzbd' && !apiKey.trim() && !username.trim()) {
      setErrorMsg('SABnzbd 客户端需要填写 API Key');
      switchSection('connection');
      return;
    }
    if (
      (remotePath.trim() && !localPath.trim()) ||
      (!remotePath.trim() && localPath.trim())
    ) {
      setErrorMsg(
        '启用远程路径映射时，需同时填写「下载器远程路径」与「剧脉本地挂载路径」'
      );
      switchSection('paths');
      return;
    }

    setErrorMsg('');
    setSubmitting(true);
    try {
      await onSave(buildPayload());
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '保存下载客户端失败');
    } finally {
      setSubmitting(false);
    }
  };

  const torrentPresets = DOWNLOAD_CLIENT_PRESETS.filter(
    (p) => p.protocol === 'Torrent'
  );
  const usenetPresets = DOWNLOAD_CLIENT_PRESETS.filter(
    (p) => p.protocol === 'Usenet'
  );

  return (
    <motion.div
      className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-5"
      role="dialog"
      aria-modal="true"
      aria-labelledby="download-client-modal-title"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.2 }}
    >
      <motion.button
        type="button"
        aria-label="关闭下载器配置弹窗"
        onClick={onClose}
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        exit={{ opacity: 0 }}
        transition={{ duration: 0.2 }}
        className="glass-backdrop fixed inset-0"
      />

      <motion.div
        initial={{ opacity: 0, y: 28, scale: 0.955 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 18, scale: 0.965 }}
        transition={{ type: 'spring', stiffness: 410, damping: 32, mass: 0.82 }}
        className="glass-modal relative z-10 flex max-h-[90vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl"
      >
        {/* Header */}
        <div className="flex items-center justify-between gap-4 border-b border-slate-900/10 px-6 py-4">
          <div className="flex items-center min-w-0">
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h2
                  id="download-client-modal-title"
                  className="text-lg font-semibold text-slate-900 truncate"
                >
                  {isEditing
                    ? `编辑下载器 · ${initialClient?.name}`
                    : '新增 BT / PT / Usenet 下载器'}
                </h2>
                <AnimatePresence mode="wait" initial={false}>
                  <motion.span
                    key={`${activePreset.protocol}-${activePreset.implementation}`}
                    initial={{ opacity: 0, y: -4, scale: 0.92 }}
                    animate={{ opacity: 1, y: 0, scale: 1 }}
                    exit={{ opacity: 0, y: 4, scale: 0.92 }}
                    transition={{ duration: 0.16, ease: 'easeOut' }}
                    className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium border ${
                      activePreset.protocol === 'Torrent'
                        ? 'border-sky-500/25 bg-sky-500/10 text-sky-700'
                        : 'border-indigo-500/25 bg-indigo-500/10 text-indigo-700'
                    }`}
                  >
                    {activePreset.protocol === 'Torrent'
                      ? `BitTorrent / PT · ${activePreset.label}`
                      : `Usenet · ${activePreset.label}`}
                  </motion.span>
                </AnimatePresence>
              </div>
              <AnimatePresence mode="wait" initial={false}>
                <motion.p
                  key={activePreset.implementation}
                  initial={{ opacity: 0, y: 4 }}
                  animate={{ opacity: 1, y: 0 }}
                  exit={{ opacity: 0, y: -4 }}
                  transition={{ duration: 0.15, ease: 'easeOut' }}
                  className="mt-0.5 text-xs text-slate-500 truncate"
                >
                  {activePreset.description}
                </motion.p>
              </AnimatePresence>
            </div>
          </div>

          <motion.button
            type="button"
            onClick={onClose}
            aria-label="关闭弹窗"
            whileHover={{ scale: 1.06, rotate: 90 }}
            whileTap={{ scale: 0.92 }}
            transition={{ type: 'spring', stiffness: 420, damping: 24 }}
            className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
          >
            <X className="h-4 w-4" />
          </motion.button>
        </div>

        <form
          onSubmit={handleSubmit}
          className="flex flex-1 flex-col overflow-hidden"
        >
          <div className="grid grid-cols-1 lg:grid-cols-12 flex-1 overflow-y-auto divide-y lg:divide-y-0 lg:divide-x divide-slate-900/10">
            {/* Left Sidebar: Client Implementation Selector with Shared Sliding Highlight */}
            <div className="lg:col-span-4 p-5 space-y-4 bg-slate-900/[0.015]">
              <div className="space-y-2">
                <p className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">
                  BT / PT 种子下载器
                </p>
                <div className="grid grid-cols-2 lg:grid-cols-1 gap-1.5">
                  {torrentPresets.map((preset) => {
                    const selected = implementation === preset.implementation;
                    return (
                      <motion.button
                        key={preset.implementation}
                        type="button"
                        onClick={() =>
                          handleSelectImplementation(preset.implementation)
                        }
                        whileHover={{ x: 2 }}
                        whileTap={{ scale: 0.985 }}
                        transition={{
                          type: 'spring',
                          stiffness: 450,
                          damping: 30,
                        }}
                        className={`relative flex items-center justify-between gap-2 rounded-xl border px-3 py-2.5 text-left transition-colors ${
                          selected
                            ? 'border-transparent text-slate-900'
                            : 'border-slate-900/10 bg-white/65 dark:bg-white/[0.03] text-slate-700 hover:bg-white dark:hover:bg-white/[0.07] hover:border-slate-900/20'
                        }`}
                      >
                        {selected && (
                          <motion.div
                            layoutId="dc-modal-preset-pill"
                            transition={{
                              type: 'spring',
                              stiffness: 430,
                              damping: 33,
                              mass: 0.8,
                            }}
                            className="glass-nav-active pointer-events-none absolute inset-0 rounded-xl"
                          />
                        )}
                        <div className="relative z-10 min-w-0">
                          <p className="text-xs font-semibold truncate">
                            {preset.label}
                          </p>
                          <p className="font-mono text-[10px] text-slate-500 truncate">
                            :{preset.defaultPort}
                            {preset.rpcHint}
                          </p>
                        </div>
                        <span
                          className={`relative z-10 shrink-0 rounded-md px-1.5 py-0.5 text-[10px] font-medium transition-colors ${
                            selected
                              ? 'bg-sky-500/15 text-sky-800'
                              : 'bg-slate-900/[0.04] text-slate-500'
                          }`}
                        >
                          {preset.badge}
                        </span>
                      </motion.button>
                    );
                  })}
                </div>
              </div>

              <div className="space-y-2">
                <p className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">
                  Usenet 新闻组客户端
                </p>
                <div className="grid grid-cols-2 lg:grid-cols-1 gap-1.5">
                  {usenetPresets.map((preset) => {
                    const selected = implementation === preset.implementation;
                    return (
                      <motion.button
                        key={preset.implementation}
                        type="button"
                        onClick={() =>
                          handleSelectImplementation(preset.implementation)
                        }
                        whileHover={{ x: 2 }}
                        whileTap={{ scale: 0.985 }}
                        transition={{
                          type: 'spring',
                          stiffness: 450,
                          damping: 30,
                        }}
                        className={`relative flex items-center justify-between gap-2 rounded-xl border px-3 py-2.5 text-left transition-colors ${
                          selected
                            ? 'border-transparent text-slate-900'
                            : 'border-slate-900/10 bg-white/65 dark:bg-white/[0.03] text-slate-700 hover:bg-white dark:hover:bg-white/[0.07] hover:border-slate-900/20'
                        }`}
                      >
                        {selected && (
                          <motion.div
                            layoutId="dc-modal-preset-pill"
                            transition={{
                              type: 'spring',
                              stiffness: 430,
                              damping: 33,
                              mass: 0.8,
                            }}
                            className="glass-nav-active pointer-events-none absolute inset-0 rounded-xl"
                          />
                        )}
                        <div className="relative z-10 min-w-0">
                          <p className="text-xs font-semibold truncate">
                            {preset.label}
                          </p>
                          <p className="font-mono text-[10px] text-slate-500 truncate">
                            :{preset.defaultPort}
                            {preset.rpcHint}
                          </p>
                        </div>
                        <span
                          className={`relative z-10 shrink-0 rounded-md px-1.5 py-0.5 text-[10px] font-medium transition-colors ${
                            selected
                              ? 'bg-indigo-500/15 text-indigo-800'
                              : 'bg-slate-900/[0.04] text-slate-500'
                          }`}
                        >
                          {preset.badge}
                        </span>
                      </motion.button>
                    );
                  })}
                </div>
              </div>

              <div className="rounded-xl border border-slate-900/10 bg-white/70 dark:bg-white/[0.04] p-3 space-y-1.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="font-medium text-slate-700">
                    启用该下载器
                  </span>
                  <AnimatedSwitch
                    checked={enabled}
                    onChange={setEnabled}
                    ariaLabel="启用该下载器"
                  />
                </div>
                <p className="text-[11px] text-slate-500 leading-relaxed">
                  停用后仍保留连接凭据与路径映射，但自动抓取与手动推送不会调度该节点。
                </p>
              </div>
            </div>

            {/* Right Main Configuration Panel */}
            <div className="lg:col-span-8 p-6 space-y-5 overflow-x-clip">
              {/* Sub-navigation Tabs with Sliding Liquid Glass Pill */}
              <div
                ref={bindSectionTabs}
                role="tablist"
                aria-label="下载器参数分组"
                className="glass-control relative inline-flex flex-wrap items-center gap-1 rounded-xl p-1 text-xs"
              >
                {sectionRect.ready && (
                  <motion.div
                    aria-hidden="true"
                    initial={false}
                    animate={{
                      x: sectionRect.left,
                      y: sectionRect.top - 4,
                      width: sectionRect.width,
                      height: sectionRect.height,
                    }}
                    transition={
                      sectionAnimate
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
                {(
                  [
                    ['connection', '连接与鉴权'],
                    ['paths', '分类与目录映射'],
                    [
                      'behavior',
                      activePreset.protocol === 'Torrent'
                        ? 'BT/PT 保种与队列策略'
                        : '队列与入库清理策略',
                    ],
                  ] as const
                ).map(([key, label]) => {
                  const active = section === key;
                  return (
                    <button
                      key={key}
                      data-indicator-key={key}
                      type="button"
                      role="tab"
                      aria-selected={active}
                      onClick={() => switchSection(key)}
                      className={`relative z-10 inline-flex items-center rounded-lg px-3 py-1.5 font-medium transition-colors ${
                        active
                          ? 'text-sky-700 font-semibold'
                          : 'text-slate-600 hover:text-slate-900'
                      }`}
                    >
                      {label}
                    </button>
                  );
                })}
              </div>

              {/* Animated Directional Section Content */}
              <AnimatePresence mode="wait" initial={false}>
                <motion.div
                  key={section}
                  initial={
                    hasSwitchedSection
                      ? { opacity: 0, x: sectionDir * 36 }
                      : false
                  }
                  animate={{ opacity: 1, x: 0 }}
                  exit={{ opacity: 0, x: -sectionDir * 28 }}
                  transition={{
                    type: 'spring',
                    stiffness: 390,
                    damping: 34,
                    mass: 0.82,
                  }}
                >
                  {/* Section 1: Connection & Authentication */}
                  {section === 'connection' && (
                    <div className="space-y-4">
                      <div className="grid grid-cols-1 sm:grid-cols-12 gap-3.5">
                        <label className="sm:col-span-8 block text-xs">
                          <span className="text-slate-600 font-medium">
                            节点显示名称 *
                          </span>
                          <input
                            type="text"
                            value={name}
                            onChange={(e) => setName(e.target.value)}
                            placeholder={`如：${activePreset.label} NAS 主力下载机`}
                            className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 text-sm text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                          />
                        </label>
                        <label className="sm:col-span-4 block text-xs">
                          <span className="text-slate-600 font-medium">
                            调度优先级 (1–50)
                          </span>
                          <input
                            type="number"
                            min={1}
                            max={50}
                            value={priority}
                            onChange={(e) =>
                              setPriority(Number(e.target.value))
                            }
                            className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-sm text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                          />
                        </label>
                      </div>

                      <div className="grid grid-cols-1 sm:grid-cols-12 gap-3.5">
                        <label className="sm:col-span-6 block text-xs">
                          <span className="text-slate-600 font-medium">
                            主机 IP / 域名 *
                          </span>
                          <input
                            type="text"
                            value={host}
                            onChange={(e) => setHost(e.target.value)}
                            placeholder="例如：127.0.0.1 或 qb.nas.local"
                            className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                          />
                        </label>
                        <label className="sm:col-span-3 block text-xs">
                          <span className="text-slate-600 font-medium">
                            端口 *
                          </span>
                          <input
                            type="number"
                            min={1}
                            max={65535}
                            value={port}
                            onChange={(e) => setPort(Number(e.target.value))}
                            className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                          />
                        </label>
                        <label className="sm:col-span-3 block text-xs">
                          <span className="text-slate-600 font-medium">
                            URL Base / RPC 路径
                          </span>
                          <input
                            type="text"
                            value={urlBase}
                            onChange={(e) => setUrlBase(e.target.value)}
                            placeholder={
                              activePreset.defaultUrlBase || '留空为根路径'
                            }
                            className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                          />
                        </label>
                      </div>

                      {/* TLS / SSL toggles + Real-time Endpoint Preview */}
                      <motion.div
                        layout
                        transition={{
                          type: 'spring',
                          stiffness: 400,
                          damping: 32,
                        }}
                        className="rounded-xl border border-slate-900/10 bg-slate-900/[0.02] p-3.5 space-y-2.5"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-3">
                          <div className="inline-flex items-center gap-2.5 text-xs text-slate-700">
                            <AnimatedSwitch
                              checked={useSsl}
                              onChange={setUseSsl}
                              ariaLabel="启用 HTTPS / SSL 加密连接"
                            />
                            <span
                              onClick={() => setUseSsl((v) => !v)}
                              className="font-medium cursor-pointer select-none"
                            >
                              启用 HTTPS / SSL 加密连接
                            </span>
                          </div>

                          <AnimatePresence initial={false}>
                            {useSsl && (
                              <motion.div
                                key="ssl-skip-verify"
                                initial={{ opacity: 0, x: 12, scale: 0.95 }}
                                animate={{ opacity: 1, x: 0, scale: 1 }}
                                exit={{ opacity: 0, x: 10, scale: 0.95 }}
                                transition={{
                                  type: 'spring',
                                  stiffness: 440,
                                  damping: 30,
                                }}
                                className="inline-flex items-center gap-2 text-xs text-amber-700"
                              >
                                <AnimatedSwitch
                                  checked={skipCertVerify}
                                  onChange={setSkipCertVerify}
                                  tone="amber"
                                  ariaLabel="跳过局域网自签名 SSL 证书校验"
                                />
                                <span
                                  onClick={() => setSkipCertVerify((v) => !v)}
                                  className="cursor-pointer select-none"
                                >
                                  跳过局域网自签名 SSL 证书校验
                                </span>
                              </motion.div>
                            )}
                          </AnimatePresence>
                        </div>

                        <p className="text-[11px] text-slate-500 flex items-center gap-1.5 break-all">
                          <span className="shrink-0 text-slate-400">
                            目标接口：
                          </span>
                          <motion.span
                            key={rpcEndpointPreview}
                            initial={{ opacity: 0.55 }}
                            animate={{ opacity: 1 }}
                            transition={{ duration: 0.18 }}
                            className="font-mono text-sky-700"
                          >
                            {rpcEndpointPreview}
                          </motion.span>
                        </p>
                      </motion.div>

                      {/* Dynamic Authentication Credentials with Smooth Morph */}
                      <div className="space-y-3 pt-1">
                        <p className="text-xs font-semibold text-slate-800">
                          身份认证凭据（{activePreset.label}）
                        </p>

                        <AnimatePresence mode="wait" initial={false}>
                          <motion.div
                            key={activePreset.authMode}
                            initial={{ opacity: 0, y: 8 }}
                            animate={{ opacity: 1, y: 0 }}
                            exit={{ opacity: 0, y: -8 }}
                            transition={{
                              type: 'spring',
                              stiffness: 420,
                              damping: 32,
                            }}
                            className="space-y-3"
                          >
                            {(activePreset.authMode === 'tokenOnly' ||
                              activePreset.authMode ===
                                'apikeyAndOptionalBasic') && (
                              <label className="block text-xs">
                                <span className="text-slate-600">
                                  {implementation === 'Aria2'
                                    ? 'Aria2 RPC 密钥令牌 (rpc-secret)'
                                    : 'SABnzbd Full API Key *'}
                                </span>
                                <div className="relative mt-1.5">
                                  <input
                                    type={showSecret ? 'text' : 'password'}
                                    value={apiKey}
                                    onChange={(e) => setApiKey(e.target.value)}
                                    placeholder={
                                      implementation === 'Aria2'
                                        ? '对应 aria2.conf 中的 rpc-secret（无密码可留空）'
                                        : '在 SABnzbd Config → General 中复制 API Key'
                                    }
                                    className="glass-control w-full rounded-xl py-2 pl-3 pr-9 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                                  />
                                  <button
                                    type="button"
                                    onClick={() => setShowSecret((v) => !v)}
                                    aria-label={
                                      showSecret ? '隐藏密钥' : '显示密钥'
                                    }
                                    className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700 transition-colors"
                                  >
                                    {showSecret ? (
                                      <EyeOff className="h-3.5 w-3.5" />
                                    ) : (
                                      <Eye className="h-3.5 w-3.5" />
                                    )}
                                  </button>
                                </div>
                              </label>
                            )}

                            {activePreset.authMode === 'passwordOnly' && (
                              <label className="block text-xs">
                                <span className="text-slate-600">
                                  Deluge WebUI 访问密码 *
                                </span>
                                <div className="relative mt-1.5">
                                  <input
                                    type={showSecret ? 'text' : 'password'}
                                    value={password}
                                    onChange={(e) =>
                                      setPassword(e.target.value)
                                    }
                                    placeholder="Deluge Web 界面登录密码（默认通常为 deluge）"
                                    className="glass-control w-full rounded-xl py-2 pl-3 pr-9 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                                  />
                                  <button
                                    type="button"
                                    onClick={() => setShowSecret((v) => !v)}
                                    aria-label={
                                      showSecret ? '隐藏密码' : '显示密码'
                                    }
                                    className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700 transition-colors"
                                  >
                                    {showSecret ? (
                                      <EyeOff className="h-3.5 w-3.5" />
                                    ) : (
                                      <Eye className="h-3.5 w-3.5" />
                                    )}
                                  </button>
                                </div>
                              </label>
                            )}

                            {(activePreset.authMode === 'userpass' ||
                              activePreset.authMode ===
                                'apikeyAndOptionalBasic') && (
                              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                                <label className="block text-xs">
                                  <span className="text-slate-600">
                                    {activePreset.authMode ===
                                    'apikeyAndOptionalBasic'
                                      ? '反代 HTTP Basic 用户名（选填）'
                                      : 'WebUI / RPC 用户名'}
                                  </span>
                                  <input
                                    type="text"
                                    autoComplete="off"
                                    value={username}
                                    onChange={(e) =>
                                      setUsername(e.target.value)
                                    }
                                    placeholder="如 admin"
                                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                                  />
                                </label>
                                <label className="block text-xs">
                                  <span className="text-slate-600">
                                    {activePreset.authMode ===
                                    'apikeyAndOptionalBasic'
                                      ? '反代 HTTP Basic 密码（选填）'
                                      : 'WebUI / RPC 密码'}
                                  </span>
                                  <div className="relative mt-1.5">
                                    <input
                                      type={showSecret ? 'text' : 'password'}
                                      autoComplete="new-password"
                                      value={password}
                                      onChange={(e) =>
                                        setPassword(e.target.value)
                                      }
                                      placeholder="输入客户端访问密码（本地免密白名单可留空）"
                                      className="glass-control w-full rounded-xl py-2 pl-3 pr-9 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                                    />
                                    <button
                                      type="button"
                                      onClick={() => setShowSecret((v) => !v)}
                                      aria-label={
                                        showSecret ? '隐藏密码' : '显示密码'
                                      }
                                      className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700 transition-colors"
                                    >
                                      {showSecret ? (
                                        <EyeOff className="h-3.5 w-3.5" />
                                      ) : (
                                        <Eye className="h-3.5 w-3.5" />
                                      )}
                                    </button>
                                  </div>
                                </label>
                              </div>
                            )}
                          </motion.div>
                        </AnimatePresence>
                      </div>
                    </div>
                  )}

                  {/* Section 2: Categories, Tags, Save Path & Docker/NAS Path Mapping */}
                  {section === 'paths' && (
                    <div className="space-y-4">
                      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                        <label className="block text-xs">
                          <span className="text-slate-600 font-medium">
                            标准剧集分类 (Category / Label)
                          </span>
                          <input
                            type="text"
                            value={category}
                            onChange={(e) => setCategory(e.target.value)}
                            placeholder="tv-sonarr"
                            className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                          />
                          <p className="mt-1 text-[11px] text-slate-500">
                            推送下载时自动创建并归入该分类，隔离个人手动下载任务
                          </p>
                        </label>

                        <label className="block text-xs">
                          <span className="text-slate-600 font-medium">
                            动漫番剧独立分类（选填）
                          </span>
                          <input
                            type="text"
                            value={animeCategory}
                            onChange={(e) => setAnimeCategory(e.target.value)}
                            placeholder="如 anime-sonarr（留空则共用剧集分类）"
                            className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                          />
                          <p className="mt-1 text-[11px] text-slate-500">
                            配置后，动漫类型剧集将优先匹配此节点并归入番剧分类
                          </p>
                        </label>
                      </div>

                      {/* Animated Torrent Tags */}
                      <div className="space-y-2">
                        <span className="block text-xs font-medium text-slate-600">
                          自动附加种子标签 (Tags)
                        </span>
                        <div className="flex items-center gap-2">
                          <input
                            type="text"
                            value={tagInput}
                            onChange={(e) => setTagInput(e.target.value)}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter' || e.key === ',') {
                                e.preventDefault();
                                addTag(tagInput);
                              }
                            }}
                            placeholder="输入标签后按回车添加（如：PT保种、自动追更）"
                            className="glass-control flex-1 rounded-xl px-3 py-2 text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                          />
                          <motion.button
                            type="button"
                            whileTap={{ scale: 0.96 }}
                            onClick={() => addTag(tagInput)}
                            className="glass-control rounded-xl px-3 py-2 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
                          >
                            添加标签
                          </motion.button>
                        </div>

                        <motion.div
                          layout
                          className="flex flex-wrap items-center gap-1.5 pt-0.5"
                        >
                          <AnimatePresence mode="popLayout" initial={false}>
                            {tags.map((t) => (
                              <motion.span
                                layout
                                key={t}
                                initial={{ opacity: 0, scale: 0.78 }}
                                animate={{ opacity: 1, scale: 1 }}
                                exit={{ opacity: 0, scale: 0.72 }}
                                transition={{
                                  type: 'spring',
                                  stiffness: 460,
                                  damping: 28,
                                }}
                                className="inline-flex items-center gap-1 rounded-lg border border-sky-500/25 bg-sky-500/10 px-2.5 py-0.5 text-xs font-medium text-sky-800"
                              >
                                {t}
                                <button
                                  type="button"
                                  onClick={() => removeTag(t)}
                                  aria-label={`移除标签 ${t}`}
                                  className="ml-0.5 text-sky-600 hover:text-rose-600 transition-colors"
                                >
                                  <X className="h-3 w-3" />
                                </button>
                              </motion.span>
                            ))}
                            {QUICK_TAGS.filter((qt) => !tags.includes(qt)).map(
                              (qt) => (
                                <motion.button
                                  layout
                                  key={`quick-${qt}`}
                                  type="button"
                                  initial={{ opacity: 0, scale: 0.85 }}
                                  animate={{ opacity: 1, scale: 1 }}
                                  exit={{ opacity: 0, scale: 0.8 }}
                                  whileHover={{ scale: 1.04 }}
                                  whileTap={{ scale: 0.94 }}
                                  transition={{
                                    type: 'spring',
                                    stiffness: 440,
                                    damping: 28,
                                  }}
                                  onClick={() => addTag(qt)}
                                  className="rounded-lg border border-dashed border-slate-900/15 px-2 py-0.5 text-[11px] text-slate-500 hover:border-sky-500/40 hover:text-sky-700 transition-colors"
                                >
                                  + {qt}
                                </motion.button>
                              )
                            )}
                          </AnimatePresence>
                        </motion.div>
                      </div>

                      {/* Save Path */}
                      <label className="block text-xs">
                        <span className="text-slate-600 font-medium">
                          下载器指定保存目录（Save Path，选填）
                        </span>
                        <input
                          type="text"
                          value={savePath}
                          onChange={(e) => setSavePath(e.target.value)}
                          placeholder="如 /downloads/tv（留空则遵循下载器分类或全局默认目录）"
                          className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                        />
                      </label>

                      {/* Docker / NAS Remote Path Mapping */}
                      <div className="rounded-xl border border-slate-900/10 bg-slate-900/[0.02] p-4 space-y-3">
                        <div>
                          <h4 className="text-xs font-semibold text-slate-900">
                            Docker / NAS 跨容器远程路径映射（Remote Path Mapping）
                          </h4>
                          <p className="mt-0.5 text-[11px] text-slate-500 leading-relaxed">
                            当下载器运行在独立 Docker 容器或远程 NAS 时，将下载器上报的内部路径转换为剧脉宿主可访问路径，确保
                            <strong>硬链接秒入库</strong>不跨文件系统失败。
                          </p>
                        </div>
                        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                          <label className="block text-xs">
                            <span className="text-slate-600">
                              下载器远程路径（容器内视角）
                            </span>
                            <input
                              type="text"
                              value={remotePath}
                              onChange={(e) => setRemotePath(e.target.value)}
                              placeholder="如 /downloads"
                              className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                            />
                          </label>
                          <label className="block text-xs">
                            <span className="text-slate-600">
                              剧脉本地路径（宿主机挂载视角）
                            </span>
                            <input
                              type="text"
                              value={localPath}
                              onChange={(e) => setLocalPath(e.target.value)}
                              placeholder="如 /mnt/user/downloads"
                              className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                            />
                          </label>
                        </div>
                      </div>
                    </div>
                  )}

                  {/* Section 3: Torrent / PT Seeding & Post-Import Cleanup Rules */}
                  {section === 'behavior' && (
                    <div className="space-y-4">
                      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3.5">
                        <div className="block text-xs">
                          <span className="text-slate-600 font-medium">
                            任务添加初始状态
                          </span>
                          <div className="mt-1.5">
                            <GlassSelect
                              value={initialState}
                              onChange={(v) =>
                                setInitialState(
                                  v as 'start' | 'forceStart' | 'paused'
                                )
                              }
                              className="w-full"
                              options={
                                activePreset.protocol === 'Torrent'
                                  ? [
                                      { value: 'start', label: '正常开始下载' },
                                      {
                                        value: 'forceStart',
                                        label: '强制开始（PT 抢上传）',
                                      },
                                      {
                                        value: 'paused',
                                        label: '以暂停状态添加',
                                      },
                                    ]
                                  : [
                                      { value: 'start', label: '正常开始队列' },
                                      {
                                        value: 'forceStart',
                                        label: '高优先级立即下载',
                                      },
                                      {
                                        value: 'paused',
                                        label: '以暂停状态添加',
                                      },
                                    ]
                              }
                            />
                          </div>
                        </div>

                        {activePreset.protocol === 'Torrent' && (
                          <div className="block text-xs">
                            <span className="text-slate-600 font-medium">
                              种子文件目录布局
                            </span>
                            <div className="mt-1.5">
                              <GlassSelect
                                value={contentLayout}
                                onChange={(v) =>
                                  setContentLayout(
                                    v as
                                      | 'original'
                                      | 'subfolder'
                                      | 'noSubfolder'
                                  )
                                }
                                className="w-full"
                                options={[
                                  {
                                    value: 'original',
                                    label: '保持种子原始结构',
                                  },
                                  {
                                    value: 'subfolder',
                                    label: '强制创建子文件夹',
                                  },
                                  {
                                    value: 'noSubfolder',
                                    label: '不创建子文件夹',
                                  },
                                ]}
                              />
                            </div>
                          </div>
                        )}

                        <div className="block text-xs">
                          <span className="text-slate-600 font-medium">
                            新近播出剧集队列顺序
                          </span>
                          <div className="mt-1.5">
                            <GlassSelect
                              value={recentPriority}
                              onChange={(v) =>
                                setRecentPriority(v as 'default' | 'first')
                              }
                              className="w-full"
                              options={[
                                { value: 'first', label: '队列置顶优先下载' },
                                { value: 'default', label: '常规队列顺序' },
                              ]}
                            />
                          </div>
                        </div>
                      </div>

                      {activePreset.protocol === 'Torrent' && (
                        <>
                          {/* Piece Download Options with Animated Spring Switches */}
                          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                            <div
                              onClick={() => setSequentialOrder((v) => !v)}
                              className="flex items-start justify-between gap-2.5 rounded-xl border border-slate-900/10 bg-white/60 dark:bg-white/[0.04] p-3 text-xs cursor-pointer transition-colors hover:border-sky-500/30"
                            >
                              <div>
                                <p className="font-medium text-slate-900">
                                  顺序下载分片（Sequential）
                                </p>
                                <p className="mt-0.5 text-[11px] text-slate-500">
                                  按视频时间轴顺序请求分片，适合边下边播（PT 抢种建议关闭）
                                </p>
                              </div>
                              <div
                                onClick={(e) => e.stopPropagation()}
                                className="pt-0.5"
                              >
                                <AnimatedSwitch
                                  checked={sequentialOrder}
                                  onChange={setSequentialOrder}
                                  ariaLabel="顺序下载分片"
                                />
                              </div>
                            </div>

                            <div
                              onClick={() => setFirstAndLastPiece((v) => !v)}
                              className="flex items-start justify-between gap-2.5 rounded-xl border border-slate-900/10 bg-white/60 dark:bg-white/[0.04] p-3 text-xs cursor-pointer transition-colors hover:border-sky-500/30"
                            >
                              <div>
                                <p className="font-medium text-slate-900">
                                  首尾分片优先
                                </p>
                                <p className="mt-0.5 text-[11px] text-slate-500">
                                  优先拉取容器头尾元数据，加速编码校验与媒体库刮削探测
                                </p>
                              </div>
                              <div
                                onClick={(e) => e.stopPropagation()}
                                className="pt-0.5"
                              >
                                <AnimatedSwitch
                                  checked={firstAndLastPiece}
                                  onChange={setFirstAndLastPiece}
                                  ariaLabel="首尾分片优先"
                                />
                              </div>
                            </div>
                          </div>

                          <AnimatePresence initial={false}>
                            {implementation === 'Aria2' && (
                              <motion.div
                                key="aria2-dont-save-torrent"
                                initial={{ opacity: 0, height: 0, y: -6 }}
                                animate={{ opacity: 1, height: 'auto', y: 0 }}
                                exit={{ opacity: 0, height: 0, y: -6 }}
                                transition={{
                                  type: 'spring',
                                  stiffness: 420,
                                  damping: 32,
                                }}
                                className="overflow-hidden"
                              >
                                <div
                                  onClick={() => setDontSaveTorrent((v) => !v)}
                                  className="flex items-start justify-between gap-2.5 rounded-xl border border-slate-900/10 bg-white/60 dark:bg-white/[0.04] p-3 text-xs cursor-pointer transition-colors hover:border-sky-500/30"
                                >
                                  <div>
                                    <p className="font-medium text-slate-900">
                                      不保存 BT 种子文件
                                    </p>
                                    <p className="mt-0.5 text-[11px] text-slate-500">
                                      推送磁力链接或 .torrent 任务时向 Aria2 传递 bt-save-metadata=false、rpc-save-upload-metadata=false 与 follow-torrent=mem，不在下载目录保存 .torrent 文件（开启后 Aria2 的 --save-session 将无法持久化通过 RPC 上传的种子任务）
                                    </p>
                                  </div>
                                  <div
                                    onClick={(e) => e.stopPropagation()}
                                    className="pt-0.5"
                                  >
                                    <AnimatedSwitch
                                      checked={dontSaveTorrent}
                                      onChange={setDontSaveTorrent}
                                      ariaLabel="不保存 BT 种子文件"
                                    />
                                  </div>
                                </div>
                              </motion.div>
                            )}
                          </AnimatePresence>

                          {/* PT Seeding Limits */}
                          <div className="rounded-xl border border-slate-900/10 bg-slate-900/[0.02] p-4 space-y-3">
                            <div>
                              <h4 className="text-xs font-semibold text-slate-900">
                                PT 分享率与做种时长保护
                              </h4>
                              <p className="mt-0.5 text-[11px] text-slate-500">
                                设为 <span className="font-mono">0</span>{' '}
                                表示不限制或遵循索引器/下载器自身的全局做种策略（防止
                                H&amp;R 考核违规）。
                              </p>
                            </div>

                            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                              <label className="block text-xs">
                                <span className="text-slate-600">
                                  目标分享率阈值（Ratio）
                                </span>
                                <input
                                  type="number"
                                  min={0}
                                  step="0.1"
                                  value={seedRatioLimit}
                                  onChange={(e) =>
                                    setSeedRatioLimit(Number(e.target.value))
                                  }
                                  className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                                />
                              </label>

                              <div className="block text-xs">
                                <span className="text-slate-600">
                                  目标做种时长（分钟）
                                </span>
                                <input
                                  type="number"
                                  min={0}
                                  step={60}
                                  value={seedTimeLimitMinutes}
                                  onChange={(e) =>
                                    setSeedTimeLimitMinutes(
                                      Number(e.target.value)
                                    )
                                  }
                                  className="glass-control mt-1 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 transition-shadow focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                                />
                                <div className="mt-1.5 flex flex-wrap gap-1.5">
                                  {SEED_TIME_PRESETS.map(([lbl, mins]) => {
                                    const active = seedTimeLimitMinutes === mins;
                                    return (
                                      <motion.button
                                        key={lbl}
                                        type="button"
                                        whileTap={{ scale: 0.94 }}
                                        onClick={() =>
                                          setSeedTimeLimitMinutes(mins)
                                        }
                                        className={`relative rounded-md px-2 py-0.5 text-[10px] font-mono border transition-colors ${
                                          active
                                            ? 'border-sky-500/35 text-sky-800 font-semibold'
                                            : 'border-slate-900/10 bg-white dark:bg-white/[0.05] text-slate-500 hover:text-slate-800'
                                        }`}
                                      >
                                        {active && (
                                          <motion.span
                                            layoutId="dc-seed-preset-pill"
                                            transition={{
                                              type: 'spring',
                                              stiffness: 450,
                                              damping: 30,
                                            }}
                                            className="pointer-events-none absolute inset-0 rounded-md bg-sky-500/14"
                                          />
                                        )}
                                        <span className="relative z-10">
                                          {lbl}
                                        </span>
                                      </motion.button>
                                    );
                                  })}
                                </div>
                              </div>
                            </div>
                          </div>
                        </>
                      )}

                      {/* Post-Import Cleanup with Smooth Accordion Warning */}
                      <div className="space-y-2.5">
                        <div
                          onClick={() =>
                            setRemoveCompletedDownloads((v) => !v)
                          }
                          className="flex items-start justify-between gap-3 rounded-xl border border-slate-900/10 bg-white/70 dark:bg-white/[0.04] p-3.5 text-xs cursor-pointer transition-colors hover:border-sky-500/30"
                        >
                          <div className="space-y-0.5">
                            <p className="font-medium text-slate-900">
                              硬链接入库且做种达标后自动移除下载器任务
                            </p>
                            <p className="text-[11px] text-slate-500">
                              {activePreset.protocol === 'Torrent'
                                ? 'PT 私人站点长期保种赚取魔力值时建议关闭；公网 BT 或网盘中转建议开启。'
                                : 'Usenet 下载解压并导入媒体库后自动清理历史队列。'}
                            </p>
                          </div>
                          <div
                            onClick={(e) => e.stopPropagation()}
                            className="pt-0.5"
                          >
                            <AnimatedSwitch
                              checked={removeCompletedDownloads}
                              onChange={setRemoveCompletedDownloads}
                              ariaLabel="硬链接入库且做种达标后自动移除下载器任务"
                            />
                          </div>
                        </div>

                        <AnimatePresence initial={false}>
                          {activePreset.protocol === 'Torrent' &&
                            removeCompletedDownloads && (
                              <motion.div
                                key="pt-hr-warning"
                                initial={{ opacity: 0, height: 0, y: -6 }}
                                animate={{ opacity: 1, height: 'auto', y: 0 }}
                                exit={{ opacity: 0, height: 0, y: -6 }}
                                transition={{
                                  type: 'spring',
                                  stiffness: 420,
                                  damping: 32,
                                }}
                                className="overflow-hidden"
                              >
                                <div className="flex items-center gap-2 rounded-xl border border-amber-200 bg-amber-50/80 dark:border-amber-500/30 dark:bg-amber-500/12 px-3 py-2 text-[11px] text-amber-800">
                                  <ShieldAlert className="h-4 w-4 shrink-0 text-amber-600" />
                                  <span>
                                    已开启自动删种：请确认上方分享率或做种时长已满足对应
                                    PT 站点的 H&amp;R 考核要求。
                                  </span>
                                </div>
                              </motion.div>
                            )}
                        </AnimatePresence>

                        <div
                          onClick={() => setRemoveSourceFiles((v) => !v)}
                          className="flex items-start justify-between gap-3 rounded-xl border border-slate-900/10 bg-white/70 dark:bg-white/[0.04] p-3.5 text-xs cursor-pointer transition-colors hover:border-sky-500/30"
                        >
                          <div className="space-y-0.5">
                            <p className="font-medium text-slate-900">
                              入库后移除下载原文件
                            </p>
                            <p className="text-[11px] text-slate-500">
                              {activePreset.protocol === 'Torrent'
                                ? '开启后将在归档入库时直接移动视频与字幕并清理下载目录原文件与任务以释放空间；PT 长期保种建议关闭。'
                                : '开启后将在解压归档入库时直接移动并清理下载目录原文件，避免占用双倍磁盘空间。'}
                            </p>
                          </div>
                          <div
                            onClick={(e) => e.stopPropagation()}
                            className="pt-0.5"
                          >
                            <AnimatedSwitch
                              checked={removeSourceFiles}
                              onChange={setRemoveSourceFiles}
                              ariaLabel="入库后移除下载原文件"
                            />
                          </div>
                        </div>

                        <AnimatePresence initial={false}>
                          {activePreset.protocol === 'Torrent' &&
                            removeSourceFiles && (
                              <motion.div
                                key="torrent-remove-source-warning"
                                initial={{ opacity: 0, height: 0, y: -6 }}
                                animate={{ opacity: 1, height: 'auto', y: 0 }}
                                exit={{ opacity: 0, height: 0, y: -6 }}
                                transition={{
                                  type: 'spring',
                                  stiffness: 420,
                                  damping: 32,
                                }}
                                className="overflow-hidden"
                              >
                                <div className="flex items-center gap-2 rounded-xl border border-amber-200 bg-amber-50/80 dark:border-amber-500/30 dark:bg-amber-500/12 px-3 py-2 text-[11px] text-amber-800">
                                  <ShieldAlert className="h-4 w-4 shrink-0 text-amber-600" />
                                  <span>
                                    已开启移除下载原文件：入库时将直接移动源文件并同步清理对应种子任务，完成后不再继续做种。
                                  </span>
                                </div>
                              </motion.div>
                            )}
                        </AnimatePresence>

                        <div
                          onClick={() => setRemoveFailedDownloads((v) => !v)}
                          className="flex items-start justify-between gap-3 rounded-xl border border-slate-900/10 bg-white/70 dark:bg-white/[0.04] p-3.5 text-xs cursor-pointer transition-colors hover:border-sky-500/30"
                        >
                          <div className="space-y-0.5">
                            <p className="font-medium text-slate-900">
                              自动清理校验失败或坏种任务
                            </p>
                            <p className="text-[11px] text-slate-500">
                              当分片损坏或解压失败时自动从客户端移除并写入黑名单，触发重抓可用源。
                            </p>
                          </div>
                          <div
                            onClick={(e) => e.stopPropagation()}
                            className="pt-0.5"
                          >
                            <AnimatedSwitch
                              checked={removeFailedDownloads}
                              onChange={setRemoveFailedDownloads}
                              ariaLabel="自动清理校验失败或坏种任务"
                            />
                          </div>
                        </div>
                      </div>
                    </div>
                  )}
                </motion.div>
              </AnimatePresence>

              {/* Animated Inline Test Result or Error Alert */}
              <AnimatePresence mode="popLayout">
                {testResult && (
                  <motion.div
                    key={`test-${testResult.ok}-${testResult.detail}`}
                    role="status"
                    initial={{ opacity: 0, y: 10, scale: 0.98 }}
                    animate={{ opacity: 1, y: 0, scale: 1 }}
                    exit={{ opacity: 0, y: 6, scale: 0.97 }}
                    transition={{ type: 'spring', stiffness: 440, damping: 30 }}
                    className={`flex items-start gap-2.5 rounded-xl border px-3.5 py-2.5 text-xs ${
                      testResult.ok
                        ? 'border-emerald-200 bg-emerald-50/85 dark:border-emerald-500/30 dark:bg-emerald-500/12 text-emerald-900'
                        : 'border-rose-200 bg-rose-50/90 text-rose-800 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-200'
                    }`}
                  >
                    {testResult.ok ? (
                      <CheckCircle2 className="h-4 w-4 text-emerald-600 shrink-0 mt-0.5" />
                    ) : (
                      <AlertTriangle className="h-4 w-4 text-rose-600 dark:text-rose-400 shrink-0 mt-0.5" />
                    )}
                    <span className="font-mono break-all">
                      {testResult.detail}
                    </span>
                  </motion.div>
                )}

                {errorMsg && (
                  <motion.div
                    key={`err-${errorMsg}`}
                    role="alert"
                    initial={{ opacity: 0, y: 10, scale: 0.98 }}
                    animate={{ opacity: 1, y: 0, scale: 1 }}
                    exit={{ opacity: 0, y: 6, scale: 0.97 }}
                    transition={{ type: 'spring', stiffness: 440, damping: 30 }}
                    className="rounded-xl border border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-300 px-3.5 py-2.5 text-xs"
                  >
                    {errorMsg}
                  </motion.div>
                )}
              </AnimatePresence>
            </div>
          </div>

          {/* Footer */}
          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-900/10 bg-slate-900/[0.02] px-6 py-4">
            <motion.button
              type="button"
              onClick={handleTestConnection}
              disabled={testing || submitting}
              whileHover={{ scale: 1.02 }}
              whileTap={{ scale: 0.96 }}
              transition={{ type: 'spring', stiffness: 450, damping: 28 }}
              className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
            >
              {testing ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin text-sky-600" />
              ) : (
                <PlugZap className="h-3.5 w-3.5 text-sky-600" />
              )}
              {testing ? '正在探测 RPC 握手...' : '测试连接'}
            </motion.button>

            <div className="flex items-center gap-2.5">
              <motion.button
                type="button"
                onClick={onClose}
                whileHover={{ scale: 1.02 }}
                whileTap={{ scale: 0.96 }}
                transition={{ type: 'spring', stiffness: 450, damping: 28 }}
                className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
              >
                取消
              </motion.button>
              <motion.button
                type="submit"
                disabled={submitting}
                whileHover={{ scale: 1.02 }}
                whileTap={{ scale: 0.96 }}
                transition={{ type: 'spring', stiffness: 450, damping: 28 }}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white disabled:opacity-50"
              >
                {submitting ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : isEditing ? (
                  <Save className="h-3.5 w-3.5" />
                ) : (
                  <Plus className="h-3.5 w-3.5" />
                )}
                {submitting
                  ? '正在保存...'
                  : isEditing
                    ? '保存下载器配置'
                    : '添加下载器'}
              </motion.button>
            </div>
          </div>
        </form>
      </motion.div>
    </motion.div>
  );
}
