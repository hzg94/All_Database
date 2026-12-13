import { useEffect, useRef, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  Download,
  Eye,
  FolderGit2,
  FolderMinus,
  FolderOpen,
  FolderPlus,
  FolderSearch,
  FolderSync,
  HardDriveDownload,
  Loader2,
  Lock,
  Network,
  Play,
  PlugZap,
  Plus,
  Radio,
  RefreshCw,
  Save,
  Settings2,
  Sparkles,
  Trash2,
  Upload,
} from 'lucide-react';
import { api } from '@/api/client';
import {
  ALL_QUALITIES,
  type AIConfig,
  type AutomationConfig,
  type BootstrapPayload,
  type DownloadClient,
  type HealthCheckReport,
  type Indexer,
  type MediaNamingConfig,
  type MetadataConfig,
  type QualityProfile,
  type QualityTier,
  type RootFolder,
  type RssSyncState,
  type SystemStatus,
  type WorkspaceSnapshot,
} from '@/types';
import {
  DEFAULT_EPISODE_FORMAT,
  DEFAULT_SERIES_FOLDER_FORMAT,
  formatEpisodeFilename,
  formatSeasonFolder,
  formatSeriesFolder,
} from '@/lib/helpers';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { useI18n } from '@/i18n/context';
import { DownloadClientModal } from './DownloadClientModal';
import { GlassSelect } from './GlassSelect';
import { IndexerLivePreviewModal } from './IndexerLivePreviewModal';
import {
  IndexerModal,
  resolveIndexerDisplayUrl,
} from './IndexerModal';
import { PublicIndexerPresetsModal } from './PublicIndexerPresetsModal';
import { MetadataSettingsPanel } from './MetadataSettingsPanel';
import { AISettingsPanel } from './AISettingsPanel';

interface SettingsViewProps {
  qualityProfiles: QualityProfile[];
  indexers: Indexer[];
  downloadClients: DownloadClient[];
  rootFolders: RootFolder[];
  naming: MediaNamingConfig;
  automation: AutomationConfig;
  metadata?: MetadataConfig;
  ai?: AIConfig;
  rssSync?: RssSyncState;
  initialTab?: SettingsTab;
  systemStatus: SystemStatus;
  isAdmin: boolean;
  canEdit: boolean;
  onSaveProfile: (profile: Partial<QualityProfile> & { name: string }) => Promise<void>;
  onDeleteProfile: (id: string) => Promise<void>;
  onSaveIndexer: (indexer: Partial<Indexer> & { name: string; url: string }) => Promise<void>;
  onDeleteIndexer: (id: string) => Promise<void>;
  onTestIndexer: (id: string, name: string) => Promise<void>;
  onSaveClient: (client: Partial<DownloadClient> & { name: string; host: string; port: number }) => Promise<void>;
  onDeleteClient: (id: string) => Promise<void>;
  onTestClient: (id: string, name: string) => Promise<void>;
  onOpenAddRootFolder: () => void;
  onOpenFileManager?: (initialPath?: string) => void;
  onDeleteRootFolder: (id: string) => Promise<void>;
  onSaveNaming: (naming: MediaNamingConfig) => Promise<void>;
  onOpenGlobalRenamePreview?: () => void;
  onOpenFolderCleanup?: (paths?: string[]) => void;
  onSaveAutomation: (automation: AutomationConfig) => Promise<void>;
  onSaveMetadata?: (config: MetadataConfig) => Promise<void>;
  onTestMetadata?: (
    target: 'tmdb' | 'douban' | 'all',
    config: MetadataConfig
  ) => Promise<{ ok: boolean; latencyMs: number; detail: string }>;
  onSaveAI?: (config: AIConfig) => Promise<void>;
  onTestAI?: (
    config: AIConfig
  ) => Promise<{ ok: boolean; latencyMs: number; detail: string }>;
  onOpenAIScan?: (paths?: string[]) => void;
  onRunTask: (taskId: string) => Promise<void>;
  onNavigateActivity?: () => void;
  onExportBackup: () => Promise<void>;
  onImportBackup: (snapshot: WorkspaceSnapshot) => Promise<void>;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onNotify: (message: string) => void;
}

export type SettingsTab =
  | 'profiles'
  | 'metadata'
  | 'ai'
  | 'indexers'
  | 'clients'
  | 'naming'
  | 'system';

const SETTINGS_TAB_ORDER: SettingsTab[] = [
  'profiles',
  'metadata',
  'ai',
  'indexers',
  'clients',
  'naming',
  'system',
];

export function SettingsView({
  qualityProfiles,
  indexers,
  downloadClients,
  rootFolders,
  naming,
  automation,
  metadata,
  ai,
  rssSync,
  initialTab,
  systemStatus,
  isAdmin,
  canEdit,
  onSaveProfile,
  onDeleteProfile,
  onSaveIndexer,
  onDeleteIndexer,
  onTestIndexer,
  onSaveClient,
  onDeleteClient,
  onTestClient,
  onOpenAddRootFolder,
  onOpenFileManager,
  onDeleteRootFolder,
  onSaveNaming,
  onOpenGlobalRenamePreview,
  onOpenFolderCleanup,
  onSaveAutomation,
  onSaveMetadata,
  onTestMetadata,
  onSaveAI,
  onTestAI,
  onOpenAIScan,
  onRunTask,
  onNavigateActivity,
  onExportBackup,
  onImportBackup,
  onBootstrapUpdated,
  onNotify,
}: SettingsViewProps) {
  const { tr, localizeText } = useI18n();
  const [tab, setTab] = useState<SettingsTab>(initialTab ?? 'profiles');
  const [tabDirection, setTabDirection] = useState<1 | -1>(1);
  const [hasSwitched, setHasSwitched] = useState(false);
  const [bindSettingsTabs, tabRect, tabAnimate] = useSlidingIndicator(tab);

  useEffect(() => {
    if (initialTab) {
      setTab(initialTab);
    }
  }, [initialTab]);

  // Quality profile form
  const [newProfileName, setNewProfileName] = useState('');
  const [newProfileLang, setNewProfileLang] = useState('中英双语');
  const [newProfileCutoff, setNewProfileCutoff] =
    useState<QualityTier>('WEBDL-1080p');
  const [newAllowed, setNewAllowed] = useState<QualityTier[]>([
    'WEBDL-720p',
    'WEBDL-1080p',
    'Bluray-1080p',
  ]);

  // Indexer modal & live preview state
  const [indexerModalOpen, setIndexerModalOpen] = useState(false);
  const [editingIndexer, setEditingIndexer] = useState<Indexer | null>(null);
  const [previewingIndexer, setPreviewingIndexer] = useState<Indexer | null>(null);
  const [probingAll, setProbingAll] = useState(false);
  const [publicPresetsModalOpen, setPublicPresetsModalOpen] = useState(false);

  // Download client modal & testing state
  const [clientModalOpen, setClientModalOpen] = useState(false);
  const [editingClient, setEditingClient] = useState<DownloadClient | null>(null);
  const [testingClientId, setTestingClientId] = useState<string | null>(null);

  // Naming draft
  const [namingDraft, setNamingDraft] = useState<MediaNamingConfig>(naming);
  const [activeNamingField, setActiveNamingField] = useState<
    | 'seriesFolderFormat'
    | 'seasonFolderFormat'
    | 'standardEpisodeFormat'
    | 'animeEpisodeFormat'
    | 'dailyEpisodeFormat'
  >('standardEpisodeFormat');

  useEffect(() => {
    setNamingDraft(naming);
  }, [naming]);

  // Automation draft, scheduled task interval drafts & backup file input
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

  const handleSelectTab = (next: SettingsTab) => {
    setTabDirection(
      SETTINGS_TAB_ORDER.indexOf(next) >= SETTINGS_TAB_ORDER.indexOf(tab)
        ? 1
        : -1
    );
    setHasSwitched(true);
    setTab(next);
  };

  const toggleNewAllowed = (q: QualityTier) => {
    setNewAllowed((prev) =>
      prev.includes(q)
        ? prev.length > 1
          ? prev.filter((x) => x !== q)
          : prev
        : [...prev, q]
    );
  };

  const toggleProfileQuality = (profile: QualityProfile, q: QualityTier) => {
    if (!isAdmin) return;
    const exists = profile.allowedQualities.includes(q);
    if (exists && profile.allowedQualities.length <= 1) {
      onNotify('至少需保留一项允许画质');
      return;
    }
    const nextQualities = exists
      ? profile.allowedQualities.filter((x) => x !== q)
      : [...profile.allowedQualities, q];
    onSaveProfile({ ...profile, allowedQualities: nextQualities });
  };

  const handleCreateProfile = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newProfileName.trim()) {
      onNotify('请输入画质配置名称');
      return;
    }
    const allowed = newAllowed.includes(newProfileCutoff)
      ? newAllowed
      : [...newAllowed, newProfileCutoff];
    await onSaveProfile({
      name: newProfileName.trim(),
      cutoff: newProfileCutoff,
      upgradeAllowed: true,
      allowedQualities: allowed,
      language: newProfileLang.trim() || '中英双语',
    });
    setNewProfileName('');
  };

  const openCreateIndexerModal = () => {
    setEditingIndexer(null);
    setIndexerModalOpen(true);
  };

  const openEditIndexerModal = (indexer: Indexer) => {
    setEditingIndexer(indexer);
    setIndexerModalOpen(true);
  };

  const openCreateClientModal = () => {
    setEditingClient(null);
    setClientModalOpen(true);
  };

  const openEditClientModal = (client: DownloadClient) => {
    setEditingClient(client);
    setClientModalOpen(true);
  };



  const insertNamingToken = (token: string) => {
    if (!isAdmin) return;
    setNamingDraft((prev) => {
      const cur = (prev[activeNamingField] as string | undefined) ?? '';
      const sep =
        cur.length > 0 && !cur.endsWith(' ') && !cur.endsWith('/') && !cur.endsWith('[') && !cur.endsWith('(')
          ? ' '
          : '';
      return {
        ...prev,
        [activeNamingField]: `${cur}${sep}${token}`,
      };
    });
  };

  const seriesFolderPreview = formatSeriesFolder(
    namingDraft.seriesFolderFormat,
    {
      title: '深空:轨道',
      originalTitle: 'Deep Orbit',
      year: 2025,
      tmdbId: 139024,
      imdbId: 'tt2948102',
    },
    namingDraft.replaceIllegalCharacters
  );

  const seasonFolderPreview = formatSeasonFolder(
    namingDraft.seasonFolderFormat,
    2,
    namingDraft.replaceIllegalCharacters
  );

  const standardPreview = formatEpisodeFilename(
    namingDraft.standardEpisodeFormat,
    {
      seriesTitle: '深空:轨道',
      originalTitle: 'Deep Orbit',
      year: 2025,
      tmdbId: 139024,
      imdbId: 'tt2948102',
      seasonNumber: 2,
      episodeNumber: 3,
      episodeTitle: '远日点/盲区',
      quality: 'WEBDL-2160p',
      releaseGroup: 'FLUX',
    },
    namingDraft.replaceIllegalCharacters
  );

  const animePreview = formatEpisodeFilename(
    namingDraft.animeEpisodeFormat,
    {
      seriesTitle: '苍穹回响',
      originalTitle: 'Echoes of Firmament',
      year: 2026,
      tmdbId: 205412,
      seasonNumber: 1,
      episodeNumber: 4,
      episodeTitle: '积雨云之上',
      quality: 'Bluray-1080p',
      releaseGroup: 'VCB-Studio',
    },
    namingDraft.replaceIllegalCharacters
  );

  const dailyPreview = formatEpisodeFilename(
    namingDraft.dailyEpisodeFormat || DEFAULT_EPISODE_FORMAT,
    {
      seriesTitle: '寰宇晚间观察',
      year: 2026,
      seasonNumber: 1,
      episodeNumber: 12,
      episodeTitle: '年末科技特辑',
      airDate: '2026-12-08',
      quality: 'WEBDL-1080p',
      releaseGroup: 'WEB',
    },
    namingDraft.replaceIllegalCharacters
  );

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
      <div
        ref={bindSettingsTabs}
        role="tablist"
        aria-label={tr('系统设置模块', 'System settings tabs')}
        className="glass-control relative inline-flex flex-wrap items-center gap-1 rounded-xl p-1"
      >
        {tabRect.ready && (
          <motion.div
            aria-hidden="true"
            initial={false}
            animate={{
              x: tabRect.left,
              y: tabRect.top - 4,
              width: tabRect.width,
              height: tabRect.height,
            }}
            transition={
              tabAnimate
                ? { type: 'spring', stiffness: 400, damping: 32, mass: 0.8 }
                : { duration: 0 }
            }
            className="glass-active-pill pointer-events-none absolute top-1 left-0 rounded-lg"
          />
        )}
        {(
          [
            ['profiles', tr('画质配置', 'Quality Profiles')],
            ['metadata', tr('影视元数据', 'Metadata')],
            ['ai', tr('AI 智能扫描', 'AI Scanner')],
            ['indexers', tr('索引器', 'Indexers')],
            ['clients', tr('下载客户端', 'Download Clients')],
            ['naming', tr('媒体命名与存储', 'Naming & Storage')],
            ['system', tr('系统巡检与任务', 'System & Tasks')],
          ] as const
        ).map(([id, label]) => {
          const active = tab === id;
          return (
            <button
              key={id}
              data-indicator-key={id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => handleSelectTab(id)}
              className={`relative z-10 px-3.5 py-1.5 text-xs font-medium rounded-lg transition-colors whitespace-nowrap ${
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

      <div className="overflow-x-clip">
        <motion.div
          key={tab}
          initial={hasSwitched ? { x: tabDirection * 72 } : false}
          animate={{ x: 0 }}
          transition={{ type: 'spring', stiffness: 360, damping: 34, mass: 0.85 }}
        >
          {/* Tab 1: Quality Profiles */}
          {tab === 'profiles' && (
            <div className="space-y-6">
              <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
                {qualityProfiles.map((profile) => (
                  <div
                    key={profile.id}
                    className="glass-panel flex flex-col justify-between rounded-2xl p-5 space-y-4"
                  >
                    <div>
                      <div className="flex items-start justify-between gap-2">
                        <div>
                          <h3 className="text-base font-semibold text-slate-900">
                            {localizeText(profile.name)}
                          </h3>
                          <p className="mt-0.5 text-xs text-slate-500">
                            {tr('阈值', 'Cutoff')}{' '}
                            <span className="font-mono text-sky-600 font-medium">
                              {profile.cutoff}
                            </span>{' '}
                            · {localizeText(profile.language)}
                          </p>
                        </div>
                        {isAdmin && qualityProfiles.length > 1 && (
                          <button
                            type="button"
                            onClick={() => onDeleteProfile(profile.id)}
                            title="删除该画质方案"
                            className="rounded-lg p-1.5 text-slate-400 hover:bg-rose-50 dark:hover:bg-rose-500/15 hover:text-rose-600 transition-colors"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        )}
                      </div>

                      <div className="mt-3.5">
                        <p className="text-[11px] text-slate-500 mb-1.5">
                          允许抓取的画质层级（点击切换）：
                        </p>
                        <div className="flex flex-wrap gap-1.5">
                          {ALL_QUALITIES.map((q) => {
                            const active = profile.allowedQualities.includes(q);
                            return (
                              <button
                                key={q}
                                type="button"
                                disabled={!isAdmin}
                                onClick={() => toggleProfileQuality(profile, q)}
                                className={`rounded-lg px-2 py-0.5 font-mono text-[11px] border transition-colors ${
                                  active
                                    ? 'border-sky-500/30 bg-sky-500/10 text-sky-800 font-medium'
                                    : 'border-slate-900/10 bg-white/50 dark:bg-white/[0.04] text-slate-400 hover:text-slate-700'
                                }`}
                              >
                                {q}
                              </button>
                            );
                          })}
                        </div>
                      </div>
                    </div>

                    <div className="border-t border-slate-900/10 pt-3.5 flex items-center justify-between gap-2 text-xs">
                      <label className="inline-flex items-center gap-2 text-slate-700 cursor-pointer">
                        <input
                          type="checkbox"
                          disabled={!isAdmin}
                          checked={profile.upgradeAllowed}
                          onChange={() =>
                            onSaveProfile({
                              ...profile,
                              upgradeAllowed: !profile.upgradeAllowed,
                            })
                          }
                          className="h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                        />
                        允许洗版升级
                      </label>

                      <GlassSelect
                        ariaLabel={`${profile.name} 画质阈值`}
                        value={profile.cutoff}
                        onChange={(val) => {
                          if (!isAdmin) return;
                          const nextCutoff = val as QualityTier;
                          const nextAllowed = profile.allowedQualities.includes(
                            nextCutoff
                          )
                            ? profile.allowedQualities
                            : [...profile.allowedQualities, nextCutoff];
                          onSaveProfile({
                            ...profile,
                            cutoff: nextCutoff,
                            allowedQualities: nextAllowed,
                          });
                        }}
                        size="sm"
                        mono
                        align="right"
                        className="min-w-[132px]"
                        options={ALL_QUALITIES.map((q) => ({
                          value: q,
                          label: q,
                        }))}
                      />
                    </div>
                  </div>
                ))}
              </div>

              {isAdmin && (
                <form
                  onSubmit={handleCreateProfile}
                  className="glass-panel rounded-2xl p-5 space-y-4"
                >
                  <h3 className="text-sm font-semibold text-slate-900">
                    新建画质配置方案
                  </h3>
                  <div className="grid grid-cols-1 sm:grid-cols-4 gap-4 items-end">
                    <label className="block text-xs">
                      <span className="text-slate-600">配置名称</span>
                      <input
                        type="text"
                        value={newProfileName}
                        onChange={(e) => setNewProfileName(e.target.value)}
                        placeholder="例如：杜比视界 4K 优先"
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 text-sm text-slate-900"
                      />
                    </label>
                    <label className="block text-xs">
                      <span className="text-slate-600">偏好语言</span>
                      <input
                        type="text"
                        value={newProfileLang}
                        onChange={(e) => setNewProfileLang(e.target.value)}
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 text-sm text-slate-900"
                      />
                    </label>
                    <div className="block text-xs">
                      <span className="text-slate-600">
                        升级停止阈值（Cutoff）
                      </span>
                      <div className="mt-1.5">
                        <GlassSelect
                          value={newProfileCutoff}
                          onChange={(val) =>
                            setNewProfileCutoff(val as QualityTier)
                          }
                          mono
                          className="w-full"
                          options={ALL_QUALITIES.map((q) => ({
                            value: q,
                            label: q,
                          }))}
                        />
                      </div>
                    </div>
                    <button
                      type="submit"
                      className="glass-cta inline-flex items-center justify-center gap-1.5 rounded-full px-4 py-2.5 text-xs font-semibold text-white whitespace-nowrap"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      创建画质方案
                    </button>
                  </div>
                  <div className="flex flex-wrap items-center gap-2 pt-1 text-xs">
                    <span className="text-slate-500">初始允许画质：</span>
                    {ALL_QUALITIES.map((q) => {
                      const checked = newAllowed.includes(q);
                      return (
                        <button
                          key={q}
                          type="button"
                          onClick={() => toggleNewAllowed(q)}
                          className={`rounded-lg px-2.5 py-1 font-mono text-xs border transition-colors ${
                            checked
                              ? 'border-sky-500/35 bg-sky-500/10 text-sky-800 font-medium'
                              : 'border-slate-900/10 bg-white/50 dark:bg-white/[0.04] text-slate-500'
                          }`}
                        >
                          {q}
                        </button>
                      );
                    })}
                  </div>
                </form>
              )}
            </div>
          )}

          {/* Tab 2: Indexers */}
          {tab === 'indexers' && (
            <div className="space-y-5">
              <div className="glass-panel flex flex-wrap items-center justify-between gap-4 rounded-2xl px-5 py-4">
                <div className="flex items-center gap-3">
                  <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-sky-500/10 border border-sky-500/20 text-sky-700">
                    <Radio className="h-4 w-4" />
                  </div>
                  <div>
                    <h3 className="text-sm font-semibold text-slate-900">
                      真实在线索引源矩阵 (Torznab / EZTV / YTS / Apibay / ShowRSS / Mikan / Nyaa / Prowlarr)
                    </h3>
                    <p className="mt-0.5 text-xs text-slate-500">
                      已启用 RSS 同步{' '}
                      <span className="font-mono font-semibold text-slate-800">
                        {indexers.filter((i) => i.enableRss).length}
                      </span>{' '}
                      / {indexers.length} 个索引源 · 所有连通性探测与种子搜索均执行真实 HTTP 请求（无模拟握手与假在线状态）
                    </p>
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  {isAdmin && (
                    <button
                      type="button"
                      onClick={() => setPublicPresetsModalOpen(true)}
                      className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
                    >
                      <Sparkles className="h-3.5 w-3.5 text-emerald-600" />
                      一键载入真实公开源
                    </button>
                  )}

                  {canEdit && indexers.length > 0 && (
                    <button
                      type="button"
                      disabled={probingAll}
                      onClick={async () => {
                        setProbingAll(true);
                        try {
                          const res = await api.testAllIndexers();
                          onBootstrapUpdated?.(res.bootstrap);
                          onNotify(
                            `真实 HTTP 批量探测完成：${res.onlineCount} / ${res.totalCount} 个索引源在线`
                          );
                        } catch (err) {
                          onNotify(
                            err instanceof Error ? err.message : '批量探测失败'
                          );
                        } finally {
                          setProbingAll(false);
                        }
                      }}
                      className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap disabled:opacity-50"
                    >
                      <RefreshCw
                        className={`h-3.5 w-3.5 ${
                          probingAll ? 'animate-spin' : ''
                        }`}
                      />
                      {probingAll ? '正在真实探测...' : '批量探测全部'}
                    </button>
                  )}

                  {isAdmin && (
                    <button
                      type="button"
                      onClick={openCreateIndexerModal}
                      className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white whitespace-nowrap"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      新增索引器
                    </button>
                  )}
                </div>
              </div>

              {indexers.length === 0 ? (
                <div className="glass-panel rounded-2xl p-10 text-center space-y-3">
                  <p className="text-sm font-medium text-slate-700">
                    当前尚未配置索引器
                  </p>
                  <p className="text-xs text-slate-500 max-w-2xl mx-auto">
                    支持按分类勾选导入 EZTV、ShowRSS、YTS 4K、Apibay、Nyaa 真人区、蜜柑计划 Mikan、萌番组 Bangumi.moe、AnimeTosho 等 13 个真实公开源并并发执行 HTTP 握手测活，或手动接入本地 Prowlarr / PT 私站。
                  </p>
                  {isAdmin && (
                    <div className="flex flex-wrap items-center justify-center gap-2.5 pt-1">
                      <button
                        type="button"
                        onClick={() => setPublicPresetsModalOpen(true)}
                        className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08]"
                      >
                        <Sparkles className="h-3.5 w-3.5 text-emerald-600" />
                        一键载入真实公开源
                      </button>
                      <button
                        type="button"
                        onClick={openCreateIndexerModal}
                        className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white"
                      >
                        <Plus className="h-3.5 w-3.5" />
                        手动新增索引器
                      </button>
                    </div>
                  )}
                </div>
              ) : (
                <div className="glass-panel overflow-x-auto rounded-2xl">
                  <table className="w-full text-left text-sm">
                    <thead>
                      <tr className="border-b border-slate-900/10 bg-slate-900/[0.02] text-xs text-slate-500">
                        <th className="py-3.5 pl-5 pr-3 font-medium whitespace-nowrap">
                          索引器与真实状态
                        </th>
                        <th className="px-3 py-3.5 font-medium whitespace-nowrap">
                          接口端点与分类映射
                        </th>
                        <th className="px-3 py-3.5 font-medium whitespace-nowrap">
                          RSS 同步
                        </th>
                        <th className="px-3 py-3.5 font-medium whitespace-nowrap">
                          自动检索
                        </th>
                        <th className="px-3 py-3.5 font-medium whitespace-nowrap">
                          交互检索
                        </th>
                        <th className="px-3 py-3.5 font-medium text-right whitespace-nowrap">
                          调度与保种 / 限流
                        </th>
                        <th className="py-3.5 pl-3 pr-5 font-medium text-right whitespace-nowrap">
                          操作
                        </th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-900/[0.07]">
                      {indexers.map((idx) => {
                        const impl =
                          idx.implementation ||
                          (idx.protocol === 'Usenet' ? 'Newznab' : 'Torznab');
                        const displayUrl = resolveIndexerDisplayUrl(
                          idx.url,
                          idx.apiPath,
                          impl
                        );
                        const tvCats = idx.categories ?? [];
                        const animeCats = idx.animeCategories ?? [];
                        const boundClient = idx.downloadClientId
                          ? downloadClients.find(
                              (c) => c.id === idx.downloadClientId
                            )
                          : undefined;
                        const seedHours =
                          idx.seedTimeMinutes && idx.seedTimeMinutes > 0
                            ? Math.round((idx.seedTimeMinutes / 60) * 10) / 10
                            : 0;

                        return (
                          <tr
                            key={idx.id}
                            className="hover:bg-slate-900/[0.03] transition-colors"
                          >
                            <td className="py-3.5 pl-5 pr-3 align-top max-w-xs">
                              <div className="flex flex-wrap items-center gap-1.5">
                                <span className="font-semibold text-slate-900">
                                  {idx.name}
                                </span>
                                <span
                                  className={`rounded-md border px-1.5 py-0.5 font-mono text-[10px] font-medium ${
                                    impl === 'Prowlarr'
                                      ? 'border-sky-500/25 bg-sky-500/10 text-sky-700'
                                      : impl === 'Newznab'
                                        ? 'border-indigo-500/25 bg-indigo-500/10 text-indigo-700'
                                        : 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                                  }`}
                                >
                                  {impl}
                                </span>
                                {idx.freeleechOnly && (
                                  <span className="rounded-md border border-amber-500/30 bg-amber-500/12 px-1.5 py-0.5 font-mono text-[10px] font-medium text-amber-700">
                                    Freeleech
                                  </span>
                                )}
                              </div>

                              <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-slate-500">
                                {idx.status === 'online' ? (
                                  <span className="text-emerald-600 font-medium">
                                    在线
                                    {idx.latencyMs ? ` (${idx.latencyMs}ms)` : ''}
                                  </span>
                                ) : idx.status === 'offline' ? (
                                  <span className="text-rose-600 font-medium">
                                    连接失败
                                  </span>
                                ) : (
                                  <span className="text-amber-600 font-medium">
                                    待验证
                                  </span>
                                )}
                                {idx.httpProxy && (
                                  <span
                                    title={`代理: ${idx.httpProxy}`}
                                    className="inline-flex items-center gap-0.5 rounded border border-sky-500/20 bg-sky-500/10 px-1.5 py-0.5 text-[10px] font-medium text-sky-700"
                                  >
                                    <Network className="h-2.5 w-2.5" />
                                    代理已配
                                  </span>
                                )}
                                {idx.apiKey && (
                                  <span className="inline-flex items-center gap-0.5 text-[11px] text-slate-400">
                                    <Lock className="h-2.5 w-2.5" />
                                    密钥已配
                                  </span>
                                )}
                              </div>

                              {idx.lastMessage && (
                                <p
                                  title={idx.lastMessage}
                                  className={`mt-1 text-[11px] truncate ${
                                    idx.status === 'offline'
                                      ? 'text-rose-600'
                                      : 'text-slate-500'
                                  }`}
                                >
                                  {idx.lastMessage}
                                </p>
                              )}

                              {idx.tags && idx.tags.length > 0 && (
                                <div className="mt-1.5 flex flex-wrap gap-1">
                                  {idx.tags.map((tag) => (
                                    <span
                                      key={tag}
                                      className="rounded-md bg-slate-900/[0.04] px-1.5 py-0.5 text-[10px] text-slate-600"
                                    >
                                      #{tag}
                                    </span>
                                  ))}
                                </div>
                              )}
                            </td>

                            <td className="px-3 py-3.5 align-top">
                              <p
                                title={displayUrl}
                                className="font-mono text-xs text-slate-700 truncate max-w-xs"
                              >
                                {displayUrl}
                              </p>
                              <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[11px]">
                                {tvCats.length > 0 && (
                                  <span className="rounded-md border border-slate-900/10 bg-slate-900/[0.025] px-1.5 py-0.5 font-mono text-[10px] text-slate-600">
                                    TV: {tvCats.slice(0, 4).join(', ')}
                                    {tvCats.length > 4
                                      ? ` +${tvCats.length - 4}`
                                      : ''}
                                  </span>
                                )}
                                {animeCats.length > 0 && (
                                  <span className="rounded-md border border-indigo-500/20 bg-indigo-500/10 px-1.5 py-0.5 font-mono text-[10px] text-indigo-700">
                                    番剧: {animeCats.join(', ')}
                                    {idx.animeStandardFormatSearch
                                      ? ' (含SxxExx)'
                                      : ''}
                                  </span>
                                )}
                                {boundClient && (
                                  <span className="rounded-md border border-sky-500/20 bg-sky-500/10 px-1.5 py-0.5 text-[10px] text-sky-700">
                                    定向 → {boundClient.name}
                                  </span>
                                )}
                              </div>
                            </td>

                            <td className="px-3 py-3.5 align-middle">
                              <button
                                type="button"
                                disabled={!isAdmin}
                                onClick={() => {
                                  onSaveIndexer({
                                    ...idx,
                                    enableRss: !idx.enableRss,
                                  }).catch(() => {});
                                }}
                                className={`text-xs font-medium px-2.5 py-1 rounded-lg border transition-colors whitespace-nowrap ${
                                  idx.enableRss
                                    ? 'border-emerald-600/25 bg-emerald-500/10 text-emerald-700'
                                    : 'border-slate-900/10 bg-slate-900/[0.03] text-slate-500'
                                }`}
                              >
                                {idx.enableRss ? '已启用' : '已关闭'}
                              </button>
                            </td>

                            <td className="px-3 py-3.5 align-middle">
                              <button
                                type="button"
                                disabled={!isAdmin}
                                onClick={() => {
                                  onSaveIndexer({
                                    ...idx,
                                    enableAutomaticSearch:
                                      !idx.enableAutomaticSearch,
                                  }).catch(() => {});
                                }}
                                className={`text-xs font-medium px-2.5 py-1 rounded-lg border transition-colors whitespace-nowrap ${
                                  idx.enableAutomaticSearch
                                    ? 'border-sky-600/25 bg-sky-500/10 text-sky-700'
                                    : 'border-slate-900/10 bg-slate-900/[0.03] text-slate-500'
                                }`}
                              >
                                {idx.enableAutomaticSearch ? '已启用' : '已关闭'}
                              </button>
                            </td>

                            <td className="px-3 py-3.5 align-middle">
                              <button
                                type="button"
                                disabled={!isAdmin}
                                onClick={() => {
                                  onSaveIndexer({
                                    ...idx,
                                    enableInteractiveSearch:
                                      !idx.enableInteractiveSearch,
                                  }).catch(() => {});
                                }}
                                className={`text-xs font-medium px-2.5 py-1 rounded-lg border transition-colors whitespace-nowrap ${
                                  idx.enableInteractiveSearch
                                    ? 'border-indigo-600/25 bg-indigo-500/10 text-indigo-700'
                                    : 'border-slate-900/10 bg-slate-900/[0.03] text-slate-500'
                                }`}
                              >
                                {idx.enableInteractiveSearch ? '已启用' : '已关闭'}
                              </button>
                            </td>

                            <td className="px-3 py-3.5 text-right font-mono text-xs tabular-nums text-slate-700 whitespace-nowrap align-middle">
                              {idx.protocol === 'Torrent' ? (
                                <div>
                                  <p className="font-semibold text-slate-800">
                                    P{idx.priority} ·{' '}
                                    {idx.seedRatio > 0
                                      ? `${idx.seedRatio.toFixed(1)}x`
                                      : '默认率'}
                                  </p>
                                  <p className="mt-0.5 text-[11px] text-slate-500">
                                    ≥{idx.minimumSeeders ?? 1}种
                                    {seedHours > 0 ? ` · ${seedHours}h保种` : ''}
                                  </p>
                                </div>
                              ) : (
                                <div>
                                  <p className="font-semibold text-slate-800">
                                    P{idx.priority} · Usenet
                                  </p>
                                  <p className="mt-0.5 text-[11px] text-slate-500">
                                    {idx.usenetDelayMinutes
                                      ? `延迟${idx.usenetDelayMinutes}m`
                                      : '即时'}
                                    {idx.queryLimit
                                      ? ` · 日限${idx.queryLimit}次`
                                      : ''}
                                  </p>
                                </div>
                              )}
                            </td>

                            <td className="py-3.5 pl-3 pr-5 text-right whitespace-nowrap align-middle">
                              <div className="inline-flex items-center gap-1.5">
                                <button
                                  type="button"
                                  onClick={() => setPreviewingIndexer(idx)}
                                  title="查看该索引源实时返回的真实种子列表"
                                  className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08]"
                                >
                                  <Eye className="h-3.5 w-3.5" />
                                  实时数据
                                </button>
                                {isAdmin && (
                                  <button
                                    type="button"
                                    onClick={() => openEditIndexerModal(idx)}
                                    className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
                                  >
                                    <Settings2 className="h-3.5 w-3.5" />
                                    配置
                                  </button>
                                )}
                                {canEdit && (
                                  <button
                                    type="button"
                                    onClick={() => onTestIndexer(idx.id, idx.name)}
                                    className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
                                  >
                                    <PlugZap className="h-3.5 w-3.5 text-sky-600" />
                                    测试
                                  </button>
                                )}
                                {isAdmin && (
                                  <button
                                    type="button"
                                    onClick={() => onDeleteIndexer(idx.id)}
                                    title="移除该索引器"
                                    className="rounded-lg p-1.5 text-slate-400 hover:bg-rose-50 dark:hover:bg-rose-500/15 hover:text-rose-600 transition-colors"
                                  >
                                    <Trash2 className="h-3.5 w-3.5" />
                                  </button>
                                )}
                              </div>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          )}

          {/* Tab 3: Download Clients */}
          {tab === 'clients' && (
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
          )}

          {/* Tab 4: Media Management & Naming */}
          {tab === 'naming' && (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  onSaveNaming(namingDraft);
                }}
                className="glass-panel lg:col-span-7 rounded-2xl p-6 space-y-5"
              >
                <div className="flex flex-wrap items-start justify-between gap-4">
                  <div>
                    <h3 className="text-base font-semibold text-slate-900">
                      自动重命名与硬链接目录规则
                    </h3>
                    <p className="mt-0.5 text-xs text-slate-500">
                      下载入库、元数据更新或目录巡检时自动规整目录层级与分集文件名，原生兼容 Plex / Jellyfin / Emby / Infuse
                    </p>
                  </div>
                  {canEdit && onOpenGlobalRenamePreview && (
                    <button
                      type="button"
                      onClick={onOpenGlobalRenamePreview}
                      className="glass-nav-active inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-semibold text-sky-700 hover:bg-sky-500/20 transition-colors shrink-0"
                    >
                      <FolderSync className="h-3.5 w-3.5" />
                      全库重命名预览与整理
                    </button>
                  )}
                </div>

                {/* Auto-Rename & Folder Strategy Toggles */}
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 rounded-2xl border border-slate-900/10 bg-slate-900/[0.02] p-3.5">
                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.renameEpisodes}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          renameEpisodes: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr('入库自动重命名分集', 'Auto-rename episodes on import')}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '下载完成入库时按模板格式化文件名并保留原容器后缀',
                          'Format imported video filenames using naming templates while preserving container extensions'
                        )}
                      </p>
                    </div>
                  </label>

                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.autoRenameOnUpdate ?? true}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          autoRenameOnUpdate: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr('规则与元数据变更时自动同步', 'Sync filenames on template or metadata update')}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '修改命名模板、剧名/类型或同步 TMDB·豆瓣后自动重命名已入库文件',
                          'Automatically rename existing files when templates, titles, or TMDB/Douban metadata change'
                        )}
                      </p>
                    </div>
                  </label>

                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.autoRenameOnScan ?? true}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          autoRenameOnScan: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr('目录巡检自动发现并重命名归档', 'Auto-discover & organize on folder scan')}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '后台定时扫描剧集目录中的未入库视频，自动识别 SxxExx 并规整入库',
                          'Periodically detect unmapped SxxExx videos in series folders and organize them into library'
                        )}
                      </p>
                    </div>
                  </label>

                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.renameSidecarFiles ?? true}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          renameSidecarFiles: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr('联动重命名外挂字幕与 NFO', 'Rename sidecar subtitles & NFO files')}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '同步迁移同目录 .ass / .srt / .vtt / .sup / .nfo 并保留 .zh-CN 语言标签',
                          'Move matching .ass / .srt / .vtt / .sup / .nfo files alongside videos and preserve language tags'
                        )}
                      </p>
                    </div>
                  </label>

                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer sm:col-span-2">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.createEmptySeriesFolders ?? false}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          createEmptySeriesFolders: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr(
                          '自动预建空剧集主目录与已监控季目录',
                          'Pre-create empty series & monitored season folders on disk'
                        )}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '添加剧集、切换监控状态或挂载新根目录时，在本地存储路径下物理创建剧集与已监控分季空目录（自动锚定已有目录避免重复建夹）',
                          'Physically create series and monitored season directories in writable local root folders upon adding series or toggling monitor status'
                        )}
                      </p>
                    </div>
                  </label>
                </div>

                {/* Token Quick-Insert Bar */}
                {isAdmin && (
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-[11px] text-slate-500">
                      <span>点击占位符快速插入至当前聚焦的输入框：</span>
                      <span className="font-mono text-sky-700">{activeNamingField}</span>
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {[
                        '{Title Initial}',
                        '{Series Title}',
                        '{Original Title}',
                        '{Year}',
                        '{TmdbId}',
                        'S{season:00}E{episode:00}',
                        '{episode:00}',
                        '{Episode Title}',
                        '{Air-Date}',
                        '{Resolution}',
                        '{Quality Full}',
                        '{Release Group}',
                      ].map((token) => (
                        <button
                          key={token}
                          type="button"
                          onClick={() => insertNamingToken(token)}
                          className="glass-control rounded-lg px-2 py-1 font-mono text-[11px] text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] hover:text-sky-700 transition-colors"
                        >
                          {token}
                        </button>
                      ))}
                    </div>
                  </div>
                )}

                <div className="space-y-4">
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                    <label className="block text-xs">
                      <span className="text-slate-600">剧集主目录格式</span>
                      <input
                        type="text"
                        disabled={!isAdmin}
                        value={namingDraft.seriesFolderFormat ?? DEFAULT_SERIES_FOLDER_FORMAT}
                        onFocus={() => setActiveNamingField('seriesFolderFormat')}
                        onChange={(e) =>
                          setNamingDraft({
                            ...namingDraft,
                            seriesFolderFormat: e.target.value,
                          })
                        }
                        placeholder={DEFAULT_SERIES_FOLDER_FORMAT}
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                    </label>

                    <label className="block text-xs">
                      <span className="text-slate-600">分季子目录格式</span>
                      <input
                        type="text"
                        disabled={!isAdmin}
                        value={namingDraft.seasonFolderFormat}
                        onFocus={() => setActiveNamingField('seasonFolderFormat')}
                        onChange={(e) =>
                          setNamingDraft({
                            ...namingDraft,
                            seasonFolderFormat: e.target.value,
                          })
                        }
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                    </label>
                  </div>
                  <p className="-mt-2 text-xs text-slate-500">
                    目录结构预览：
                    <span className="ml-1 font-mono text-slate-700 break-all">
                      /media/tv/{seriesFolderPreview}/{seasonFolderPreview}/
                    </span>
                  </p>

                  <label className="block text-xs">
                    <span className="text-slate-600">标准剧集命名模板</span>
                    <input
                      type="text"
                      disabled={!isAdmin}
                      value={namingDraft.standardEpisodeFormat}
                      onFocus={() => setActiveNamingField('standardEpisodeFormat')}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          standardEpisodeFormat: e.target.value,
                        })
                      }
                      className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                    />
                    <p className="mt-1.5 text-xs text-slate-500">
                      实时预览：
                      <span className="ml-1 font-mono text-emerald-700 break-all">
                        {standardPreview}
                      </span>
                    </p>
                  </label>

                  <label className="block text-xs">
                    <span className="text-slate-600">动漫番剧命名模板</span>
                    <input
                      type="text"
                      disabled={!isAdmin}
                      value={namingDraft.animeEpisodeFormat}
                      onFocus={() => setActiveNamingField('animeEpisodeFormat')}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          animeEpisodeFormat: e.target.value,
                        })
                      }
                      className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                    />
                    <p className="mt-1.5 text-xs text-slate-500">
                      实时预览：
                      <span className="ml-1 font-mono text-sky-700 break-all">
                        {animePreview}
                      </span>
                    </p>
                  </label>

                  <label className="block text-xs">
                    <span className="text-slate-600">日播节目命名模板</span>
                    <input
                      type="text"
                      disabled={!isAdmin}
                      value={namingDraft.dailyEpisodeFormat}
                      onFocus={() => setActiveNamingField('dailyEpisodeFormat')}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          dailyEpisodeFormat: e.target.value,
                        })
                      }
                      className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                    />
                    <p className="mt-1.5 text-xs text-slate-500">
                      实时预览：
                      <span className="ml-1 font-mono text-indigo-700 break-all">
                        {dailyPreview}
                      </span>
                    </p>
                  </label>

                  <label className="inline-flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.replaceIllegalCharacters}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          replaceIllegalCharacters: e.target.checked,
                        })
                      }
                      className="h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    自动清理文件名非法字符 (: ? / * &lt; &gt;)
                  </label>

                  {/* Bottom-Up Redundant & Empty Folder Auto-Cleanup Config (Max 5 Levels) */}
                  <div className="rounded-2xl border border-amber-500/25 bg-amber-500/10 p-4 space-y-3.5">
                    <div className="flex flex-wrap items-start justify-between gap-3">
                      <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer flex-1 min-w-[220px]">
                        <input
                          type="checkbox"
                          disabled={!isAdmin}
                          checked={namingDraft.autoCleanFolders ?? false}
                          onChange={(e) =>
                            setNamingDraft({
                              ...namingDraft,
                              autoCleanFolders: e.target.checked,
                            })
                          }
                          className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-amber-600"
                        />
                        <div>
                          <p className="font-semibold text-slate-900">
                            {tr(
                              '后台定时自动清理多余与空文件夹（自底向上 · 最高 5 层）',
                              'Auto-clean redundant & empty folders bottom-up (max 5 levels)'
                            )}
                          </p>
                          <p className="mt-0.5 text-[11px] text-slate-500 leading-relaxed">
                            {tr(
                              '从最底层向上逐级扫描存储目录：没有视频但包含其他文件（字幕、NFO、海报等）的文件夹自动移入 archiver 目录下保留层级，什么都没有的空文件夹直接移除',
                              'Scan bottom-up up to 5 levels: folders without videos that contain other files are moved under archiver, and completely empty folders are removed'
                            )}
                          </p>
                        </div>
                      </label>

                      {canEdit && onOpenFolderCleanup && (
                        <button
                          type="button"
                          onClick={() => onOpenFolderCleanup()}
                          className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-semibold text-amber-800 hover:bg-white dark:hover:bg-white/[0.08] shrink-0"
                        >
                          <FolderMinus className="h-3.5 w-3.5 text-amber-600" />
                          预览并清理多余目录
                        </button>
                      )}
                    </div>

                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-1">
                      <div className="text-xs space-y-1.5">
                        <span className="text-slate-600">
                          自底向上最高扫描层级（上限 5 层）
                        </span>
                        <div className="glass-control flex items-center justify-between gap-1 rounded-xl p-1">
                          {[1, 2, 3, 4, 5].map((d) => {
                            const curDepth = Math.min(
                              5,
                              Math.max(1, namingDraft.cleanMaxDepth ?? 5)
                            );
                            const active = curDepth === d;
                            return (
                              <button
                                key={d}
                                type="button"
                                disabled={!isAdmin}
                                onClick={() =>
                                  setNamingDraft({
                                    ...namingDraft,
                                    cleanMaxDepth: d,
                                  })
                                }
                                className={`flex-1 rounded-lg py-1 font-mono text-[11px] transition-colors ${
                                  active
                                    ? 'bg-amber-500/15 text-amber-900 font-semibold'
                                    : 'text-slate-600 hover:text-slate-900'
                                }`}
                              >
                                {d} 层
                              </button>
                            );
                          })}
                        </div>
                      </div>

                      <label className="block text-xs space-y-1.5">
                        <span className="text-slate-600">
                          无视频非空目录归档位置（默认 archiver）
                        </span>
                        <input
                          type="text"
                          disabled={!isAdmin}
                          value={namingDraft.cleanArchiveDir ?? 'archiver'}
                          onChange={(e) =>
                            setNamingDraft({
                              ...namingDraft,
                              cleanArchiveDir: e.target.value,
                            })
                          }
                          placeholder="archiver"
                          className="glass-control w-full rounded-xl px-3 py-1.5 font-mono text-xs text-slate-900"
                        />
                      </label>
                    </div>
                  </div>
                </div>

                {isAdmin && (
                  <div className="flex flex-wrap items-center justify-between gap-3 pt-2 border-t border-slate-900/10">
                    <span className="text-[11px] text-slate-500">
                      {namingDraft.autoRenameOnUpdate ?? true
                        ? '保存后将自动把新命名规范应用至库内现有分集'
                        : '当前仅对后续新入库分集生效（可点击右上角手动预览整理）'}
                    </span>
                    <button
                      type="submit"
                      className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white"
                    >
                      <Save className="h-3.5 w-3.5" />
                      保存命名规则
                    </button>
                  </div>
                )}
              </form>

              <div className="glass-panel lg:col-span-5 rounded-2xl p-6 space-y-5">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div>
                    <h3 className="text-base font-semibold text-slate-900">
                      媒体库根目录与独立文件管理
                    </h3>
                    <p className="mt-0.5 text-xs text-slate-500">
                      支持在线文件管理与 Go Statfs 物理磁盘空间探测
                    </p>
                  </div>
                  <div className="flex flex-wrap items-center gap-2 shrink-0">
                    {canEdit && onOpenFolderCleanup && rootFolders.length > 0 && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.03 }}
                        whileTap={{ scale: 0.96 }}
                        onClick={() => onOpenFolderCleanup()}
                        className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-amber-800 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
                      >
                        <FolderMinus className="h-3.5 w-3.5 text-amber-600" />
                        清理多余目录
                      </motion.button>
                    )}
                    {canEdit && onOpenAIScan && rootFolders.length > 0 && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.03 }}
                        whileTap={{ scale: 0.96 }}
                        onClick={() => onOpenAIScan()}
                        className="glass-nav-active inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-sky-700 hover:bg-sky-500/20 whitespace-nowrap"
                      >
                        <FolderSearch className="h-3.5 w-3.5" />
                        AI 扫描全部路径
                      </motion.button>
                    )}
                    {canEdit && onOpenFileManager && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.03 }}
                        whileTap={{ scale: 0.96 }}
                        onClick={() => onOpenFileManager(rootFolders[0]?.path)}
                        className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
                      >
                        <FolderOpen className="h-3.5 w-3.5" />
                        文件管理
                      </motion.button>
                    )}
                    {isAdmin && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.03 }}
                        whileTap={{ scale: 0.96 }}
                        onClick={onOpenAddRootFolder}
                        className="glass-cta inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-white whitespace-nowrap"
                      >
                        <FolderPlus className="h-3.5 w-3.5" />
                        挂载路径
                      </motion.button>
                    )}
                  </div>
                </div>

                {rootFolders.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-slate-900/15 bg-slate-900/[0.02] px-4 py-8 text-center space-y-2.5">
                    <p className="text-xs font-medium text-slate-700">
                      暂未配置媒体库存储路径
                    </p>
                    <p className="text-[11px] text-slate-500">
                      {isAdmin
                        ? '点击右上角「文件管理」或「挂载路径」打开独立文件管理弹窗浏览并挂载目录'
                        : '请联系系统管理员通过独立文件管理弹窗挂载媒体库存储路径'}
                    </p>
                  </div>
                ) : (
                  <motion.div layout className="divide-y divide-slate-900/10">
                    <AnimatePresence mode="popLayout" initial={false}>
                      {rootFolders.map((rf) => {
                        const used = Math.max(0, rf.totalSpaceGB - rf.freeSpaceGB);
                        const usedPct =
                          rf.totalSpaceGB > 0
                            ? Math.round((used / rf.totalSpaceGB) * 100)
                            : 0;
                        return (
                          <motion.div
                            layout
                            key={rf.id}
                            initial={{ opacity: 0, y: 8 }}
                            animate={{ opacity: 1, y: 0 }}
                            exit={{ opacity: 0, scale: 0.96 }}
                            transition={{ type: 'spring', stiffness: 400, damping: 32 }}
                            className="py-3.5 first:pt-1 space-y-2"
                          >
                            <div className="flex items-center justify-between gap-2 text-xs">
                              <div className="flex items-center gap-2 min-w-0">
                                {canEdit && onOpenFileManager ? (
                                  <button
                                    type="button"
                                    onClick={() => onOpenFileManager(rf.path)}
                                    title="在独立文件管理弹窗中打开此目录"
                                    className="inline-flex items-center gap-1.5 font-mono text-slate-900 hover:text-sky-700 truncate transition-colors"
                                  >
                                    <FolderOpen className="h-3.5 w-3.5 text-sky-600 shrink-0" />
                                    <span className="truncate">{rf.path}</span>
                                  </button>
                                ) : (
                                  <span className="font-mono text-slate-900 truncate">
                                    {rf.path}
                                  </span>
                                )}
                                <span className="text-[10px] text-slate-400 shrink-0">
                                  {rf.isSimulated ? 'NAS 挂载' : '本地磁盘'}
                                </span>
                                {!rf.isSimulated && !rf.accessible && (
                                  <span
                                    title={rf.lastMessage || '目录不存在或已断开挂载'}
                                    className="shrink-0 rounded-full border border-rose-500/25 bg-rose-500/10 px-2 py-0.5 text-[10px] font-medium text-rose-700"
                                  >
                                    目录离线
                                  </span>
                                )}
                                {!rf.isSimulated && rf.accessible && rf.writable === false && (
                                  <span className="shrink-0 rounded-full border border-amber-500/25 bg-amber-500/10 px-2 py-0.5 text-[10px] font-medium text-amber-700">
                                    只读
                                  </span>
                                )}
                              </div>
                              <div className="flex items-center gap-2 shrink-0">
                                <span className="font-mono tabular-nums text-slate-600">
                                  可用 {(rf.freeSpaceGB / 1000).toFixed(2)} /{' '}
                                  {(rf.totalSpaceGB / 1000).toFixed(1)} TB
                                </span>
                                {canEdit && onOpenAIScan && (
                                  <button
                                    type="button"
                                    onClick={() => onOpenAIScan([rf.path])}
                                    title="调用 AI 自动扫描此路径下已有的电影和剧集"
                                    className="text-[11px] font-medium text-emerald-600 hover:text-emerald-700 transition-colors"
                                  >
                                    AI 扫描
                                  </button>
                                )}
                                {canEdit && onOpenFolderCleanup && !rf.isSimulated && (
                                  <button
                                    type="button"
                                    onClick={() => onOpenFolderCleanup([rf.path])}
                                    title="自底向上扫描清理此根目录下的空文件夹与无视频冗余目录"
                                    className="text-[11px] font-medium text-amber-700 hover:text-amber-800 transition-colors"
                                  >
                                    清理
                                  </button>
                                )}
                                {canEdit && onOpenFileManager && (
                                  <button
                                    type="button"
                                    onClick={() => onOpenFileManager(rf.path)}
                                    className="text-[11px] font-medium text-sky-600 hover:text-sky-700 transition-colors"
                                  >
                                    管理
                                  </button>
                                )}
                                {isAdmin && (
                                  <button
                                    type="button"
                                    onClick={() => onDeleteRootFolder(rf.id)}
                                    title="移除此存储路径"
                                    className="text-slate-400 hover:text-rose-600 transition-colors"
                                  >
                                    <Trash2 className="h-3.5 w-3.5" />
                                  </button>
                                )}
                              </div>
                            </div>
                            <div className="h-1.5 w-full overflow-hidden rounded-full bg-slate-900/10">
                              <motion.div
                                initial={false}
                                animate={{ width: `${usedPct}%` }}
                                transition={{ type: 'spring', stiffness: 300, damping: 30 }}
                                className={`h-full rounded-full ${
                                  usedPct > 85
                                    ? 'bg-gradient-to-r from-amber-500 to-amber-400'
                                    : 'bg-gradient-to-r from-sky-600 to-sky-400'
                                }`}
                              />
                            </div>
                          </motion.div>
                        );
                      })}
                    </AnimatePresence>
                  </motion.div>
                )}
              </div>
            </div>
          )}

          {/* Tab 5: System Status, Health Checks, Scheduled Tasks & Backup */}
          {tab === 'system' && (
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
          )}

          {/* Tab: TMDB & Douban Metadata */}
          {tab === 'metadata' && onSaveMetadata && onTestMetadata && (
            <MetadataSettingsPanel
              metadata={metadata}
              initialCacheStats={systemStatus.metadataCache}
              isAdmin={isAdmin}
              canEdit={canEdit}
              onSave={onSaveMetadata}
              onTest={onTestMetadata}
              onBootstrapUpdated={onBootstrapUpdated}
              onNotify={onNotify}
            />
          )}

          {/* Tab: AI Media Scanner & Recognition */}
          {tab === 'ai' && onSaveAI && onTestAI && (
            <AISettingsPanel
              ai={ai}
              isAdmin={isAdmin}
              canEdit={canEdit}
              onSave={onSaveAI}
              onTest={onTestAI}
              onOpenAIScan={onOpenAIScan ? () => onOpenAIScan() : undefined}
            />
          )}
        </motion.div>
      </div>

      <AnimatePresence>
        {indexerModalOpen && (
          <IndexerModal
            key={editingIndexer?.id ?? 'new-indexer'}
            initialIndexer={editingIndexer}
            downloadClients={downloadClients}
            onClose={() => {
              setIndexerModalOpen(false);
              setEditingIndexer(null);
            }}
            onSave={onSaveIndexer}
          />
        )}
      </AnimatePresence>

      <AnimatePresence>
        {publicPresetsModalOpen && (
          <PublicIndexerPresetsModal
            key="public-indexer-presets-modal"
            existingIndexers={indexers}
            defaultHttpProxy={metadata?.httpProxy || ai?.httpProxy}
            onClose={() => setPublicPresetsModalOpen(false)}
            onBootstrapUpdated={onBootstrapUpdated}
            onNotify={onNotify}
          />
        )}
      </AnimatePresence>

      <AnimatePresence>
        {previewingIndexer && (
          <IndexerLivePreviewModal
            key={`preview-${previewingIndexer.id}`}
            indexer={previewingIndexer}
            onClose={() => setPreviewingIndexer(null)}
            onBootstrapUpdated={onBootstrapUpdated}
            onNotify={onNotify}
          />
        )}
      </AnimatePresence>

      <AnimatePresence>
        {clientModalOpen && (
          <DownloadClientModal
            key={editingClient?.id ?? 'new-download-client'}
            initialClient={editingClient}
            existingCount={downloadClients.length}
            onClose={() => {
              setClientModalOpen(false);
              setEditingClient(null);
            }}
            onSave={onSaveClient}
          />
        )}
      </AnimatePresence>
    </div>
  );
}
