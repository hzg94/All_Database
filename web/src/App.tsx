import { useCallback, useEffect, useRef, useState } from 'react';
import { AnimatePresence, MotionConfig, motion } from 'motion/react';
import { Bell, Loader2, Menu, Plus, X } from 'lucide-react';
import { ApiError, api, setStoredToken } from '@/api/client';
import {
  computeSeriesStats,
  formatEpisodeCode,
  getMissingEpisodes,
} from '@/lib/helpers';
import { useEventStream } from '@/hooks/useEventStream';
import { useLiquidGlassHighlight } from '@/hooks/useLiquidGlassHighlight';
import { ThemeProvider, useTheme } from '@/hooks/useTheme';
import type {
  AccentTheme,
  AIScanJob,
  BootstrapPayload,
  CatalogSeriesItem,
  Episode,
  MonitorStrategy,
  QueueItem,
  ReleaseCandidate,
  Series,
  SetupOwnerPayload,
  ThemeMode,
  UserProfile,
} from '@/types';
import { SidebarNav, type NavSection } from './components/SidebarNav';
import { SeriesLibraryView } from './components/SeriesLibraryView';
import { SeriesDetailView } from './components/SeriesDetailView';
import { InteractiveSearchModal } from './components/InteractiveSearchModal';
import { AddSeriesModal } from './components/AddSeriesModal';
import {
  FileManagerModal,
  type FileManagerMode,
} from './components/FileManagerModal';
import { ManualBindModal } from './components/ManualBindModal';
import { AIScanModal } from './components/AIScanModal';
import { BackgroundScanBadge } from './components/BackgroundScanBadge';
import { PosterPickerModal } from './components/PosterPickerModal';
import { RenamePreviewModal } from './components/RenamePreviewModal';
import { FolderCleanupModal } from './components/FolderCleanupModal';
import { CalendarView } from './components/CalendarView';
import { ActivityView } from './components/ActivityView';
import { WantedView } from './components/WantedView';
import { SettingsView, type SettingsTab } from './components/SettingsView';
import { AuthScreen } from './components/AuthScreen';
import { UserCenterView } from './components/UserCenterView';
import { NotificationDrawer } from './components/NotificationDrawer';
import { ThemeSwitcher } from './components/ThemeSwitcher';
import { LanguageSwitcher } from './components/LanguageSwitcher';
import {
  type AppLocale,
  I18nProvider,
  normalizeLocale,
  useI18n,
} from '@/i18n/context';
import { normalizeTimezone } from '@/lib/timezone';

function ThemeUserSync({ user }: { user: UserProfile | null }) {
  const { syncFromUser } = useTheme();
  useEffect(() => {
    syncFromUser(user);
  }, [syncFromUser, user]);
  return null;
}

function I18nUserSync({ user }: { user: UserProfile | null }) {
  const { setLocale } = useI18n();
  const userId = user?.id;
  const userLang = user?.language;
  useEffect(() => {
    if (userId && userLang) {
      setLocale(normalizeLocale(userLang));
    }
  }, [userId, userLang, setLocale]);
  return null;
}

const SECTION_ORDER: NavSection[] = [
  'series',
  'calendar',
  'activity',
  'wanted',
  'settings',
  'account',
];

export function App() {
  return (
    <I18nProvider>
      <AppShell />
    </I18nProvider>
  );
}

function AppShell() {
  useLiquidGlassHighlight();
  const { locale, tr, localizeText } = useI18n();

  const sectionTitles: Record<NavSection, string> = {
    series: tr('剧集库', 'Series Library'),
    calendar: tr('播出日历', 'Broadcast Calendar'),
    activity: tr('下载活动', 'Activity'),
    wanted: tr('缺失与升级', 'Wanted & Cutoff'),
    settings: tr('系统设置', 'System Settings'),
    account: tr('用户中心', 'User Center'),
  };
  const [authReady, setAuthReady] = useState(false);
  const [isInitialized, setIsInitialized] = useState(false);
  const [activeUser, setActiveUser] = useState<UserProfile | null>(null);
  const [data, setData] = useState<BootstrapPayload | null>(null);

  const [activeSection, setActiveSection] = useState<NavSection>('series');
  const [navDirection, setNavDirection] = useState<1 | -1>(1);
  const [navAxis, setNavAxis] = useState<'x' | 'y'>('y');
  const [hasNavigated, setHasNavigated] = useState(false);
  const [selectedSeriesId, setSelectedSeriesId] = useState<string | null>(null);
  const [settingsInitialTab, setSettingsInitialTab] = useState<
    SettingsTab | undefined
  >(undefined);

  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [addModalOpen, setAddModalOpen] = useState(false);
  const [notifOpen, setNotifOpen] = useState(false);
  const [interactiveSearchTarget, setInteractiveSearchTarget] = useState<{
    series: Series;
    episode: Episode;
  } | null>(null);
  const [manualBindTarget, setManualBindTarget] = useState<{
    series?: Series | null;
    episode?: Episode | null;
  } | null>(null);
  const [fileManagerTarget, setFileManagerTarget] = useState<{
    mode?: FileManagerMode;
    initialPath?: string;
    allowSelectExisting?: boolean;
    selectPathOnly?: boolean;
    onSelectPath?: (path: string) => void;
  } | null>(null);
  const [posterPickerSeriesId, setPosterPickerSeriesId] = useState<
    string | null
  >(null);
  const [renameModalTarget, setRenameModalTarget] = useState<{
    title: string;
    seriesIds?: string[];
    seasonNumber?: number;
  } | null>(null);
  const [folderCleanupTarget, setFolderCleanupTarget] = useState<{
    title?: string;
    paths?: string[];
  } | null>(null);
  const [aiScanTarget, setAiScanTarget] = useState<{
    initialPaths?: string[];
    attachJob?: boolean;
  } | null>(null);
  const [backgroundScanJob, setBackgroundScanJob] = useState<AIScanJob | null>(
    null
  );
  const [sseConnected, setSseConnected] = useState(false);
  const [toast, setToast] = useState<string | null>(null);

  const aiScanOpenRef = useRef(false);
  aiScanOpenRef.current = Boolean(aiScanTarget);
  const prevScanStateRef = useRef<{ id: string; status: string } | null>(null);

  const notify = useCallback((msg: string) => {
    setToast(msg);
  }, []);

  const syncBackgroundScanJob = useCallback(
    (job: AIScanJob | null) => {
      setBackgroundScanJob(job);
      if (!job) {
        prevScanStateRef.current = null;
        return;
      }
      const prev = prevScanStateRef.current;
      prevScanStateRef.current = { id: job.id, status: job.status };

      const transitionedFromRunning =
        prev && prev.id === job.id && prev.status === 'running' && job.status !== 'running';

      if (transitionedFromRunning) {
        if (job.status === 'completed') {
          void refreshBootstrap();
        }
        if (!aiScanOpenRef.current) {
          if (job.status === 'completed') {
            if (
              job.applyResult &&
              (job.applyResult.createdSeriesCount > 0 ||
                job.applyResult.boundFilesCount > 0)
            ) {
              notify(
                `后台 AI 扫描入库完成：新增 ${job.applyResult.createdSeriesCount} 部、关联 ${job.applyResult.updatedSeriesCount} 部，绑定 ${job.applyResult.boundFilesCount} 个文件`
              );
            } else if ((job.preview?.groups?.length ?? 0) > 0 && !job.autoImport) {
              notify(
                `后台 AI 扫描完成：识别 ${job.preview?.groups.length ?? 0} 部影视（${job.preview?.identifiedFiles ?? 0} 个文件），请点击右下角卡片确认入库`
              );
            } else {
              notify('后台 AI 扫描完成：暂无待入库的新增视频文件');
            }
          } else if (job.status === 'stopped') {
            notify(
              `后台 AI 扫描已停止，已保留 ${job.preview?.groups?.length ?? 0} 部已识别影视`
            );
          } else if (job.status === 'failed') {
            notify(`后台 AI 扫描失败：${job.error || '请检查 AI 模型配置'}`);
          }
        }
      }
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [notify]
  );

  const runWithNotify = useCallback(
    async (task: () => Promise<void>, fallbackErr: string) => {
      try {
        await task();
      } catch (err) {
        notify(err instanceof Error ? err.message : fallbackErr);
      }
    },
    [notify]
  );

  const refreshBootstrap = useCallback(async () => {
    try {
      const boot = await api.getBootstrap();
      setData(boot);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setActiveUser(null);
      }
    }
  }, []);

  const loadSessionWorkspace = useCallback(async (isActive?: () => boolean) => {
    const [boot, bgScan] = await Promise.all([
      api.getBootstrap(),
      api.getBackgroundAIScan().catch(() => ({ ok: false, job: null })),
    ]);
    if (isActive && !isActive()) return;
    setData(boot);
    if (bgScan.job) {
      prevScanStateRef.current = {
        id: bgScan.job.id,
        status: bgScan.job.status,
      };
      setBackgroundScanJob(bgScan.job);
    }
  }, []);

  useEffect(() => {
    let active = true;
    api
      .getAuthStatus()
      .then(async (st) => {
        if (!active) return;
        setIsInitialized(st.initialized);
        if (st.user) {
          setActiveUser(st.user);
          try {
            await loadSessionWorkspace(() => active);
          } catch (err) {
            if (!active) return;
            if (err instanceof ApiError && err.status === 401) {
              setStoredToken('');
            }
            setActiveUser(null);
          }
        }
      })
      .catch(() => {})
      .finally(() => {
        if (active) setAuthReady(true);
      });
    return () => {
      active = false;
    };
  }, [loadSessionWorkspace]);

  // Subscribe to real-time SSE updates from Go server
  const handleQueueProgress = useCallback((queue: QueueItem[]) => {
    const safeQueue = Array.isArray(queue) ? queue : [];
    setData((prev) =>
      prev
        ? {
            ...prev,
            workspace: {
              ...prev.workspace,
              queue: safeQueue,
            },
          }
        : prev
    );
  }, []);

  useEventStream({
    enabled: Boolean(activeUser),
    onQueueProgress: handleQueueProgress,
    onWorkspaceUpdated: refreshBootstrap,
    onAIScanProgress: syncBackgroundScanJob,
    onConnectionChange: setSseConnected,
  });

  useEffect(() => {
    if (!activeUser || backgroundScanJob?.status !== 'running' || sseConnected) return;
    const timer = window.setInterval(() => {
      api
        .getBackgroundAIScan()
        .then((res) => {
          syncBackgroundScanJob(res.job);
        })
        .catch(() => {});
    }, 2500);
    return () => window.clearInterval(timer);
  }, [activeUser, backgroundScanJob?.status, sseConnected, syncBackgroundScanJob]);

  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(() => setToast(null), 4000);
    return () => window.clearTimeout(timer);
  }, [toast]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) {
        setAddModalOpen(false);
        setInteractiveSearchTarget(null);
        setPosterPickerSeriesId(null);
        setRenameModalTarget(null);
        setFolderCleanupTarget(null);
        setMobileNavOpen(false);
        setNotifOpen(false);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const handleLogin = async (
    identifier: string,
    password: string,
    rememberMe: boolean,
    totpCode?: string
  ) => {
    try {
      const res = await api.login({
        identifier,
        password,
        totpCode,
        rememberMe,
      });
      setStoredToken(res.token, rememberMe);
      setActiveUser(res.user);
      setIsInitialized(true);
      await loadSessionWorkspace();
      setActiveSection('series');
      setSelectedSeriesId(null);
      setHasNavigated(false);
      notify(`欢迎回来，${res.user.displayName}`);
      return { ok: true };
    } catch (err) {
      if (err instanceof ApiError) {
        return {
          ok: false,
          error: err.message,
          totpRequired: err.totpRequired,
        };
      }
      return { ok: false, error: '登录请求异常' };
    }
  };

  const handleInitializeOwner = async (
    payload: SetupOwnerPayload,
    rememberMe: boolean
  ) => {
    try {
      const res = await api.setupOwner({ ...payload, rememberMe });
      setStoredToken(res.token, rememberMe);
      setActiveUser(res.user);
      setIsInitialized(true);
      await loadSessionWorkspace();
      setActiveSection('series');
      setSelectedSeriesId(null);
      setHasNavigated(false);
      notify(`实例初始化完成，已关闭公开注册，欢迎 ${res.user.displayName}`);
      return { ok: true };
    } catch (err) {
      return {
        ok: false,
        error: err instanceof Error ? err.message : '初始化失败',
      };
    }
  };

  const handleLogout = async () => {
    try {
      await api.logout();
    } catch {
      // ignore
    }
    setStoredToken('');
    setAddModalOpen(false);
    setInteractiveSearchTarget(null);
    setManualBindTarget(null);
    setFileManagerTarget(null);
    setFolderCleanupTarget(null);
    setAiScanTarget(null);
    setBackgroundScanJob(null);
    prevScanStateRef.current = null;
    setMobileNavOpen(false);
    setNotifOpen(false);
    setSelectedSeriesId(null);
    setActiveUser(null);
    notify('已安全退出当前账号');
  };

  const handleResetInstance = async () => {
    await api.resetInstance();
    setStoredToken('');
    setAiScanTarget(null);
    setBackgroundScanJob(null);
    prevScanStateRef.current = null;
    setActiveUser(null);
    setIsInitialized(false);
    notify('已重置账号初始化状态，可重新配置管理员');
  };

  const handleNavigate = (
    section: NavSection,
    initialSettingsTab?: SettingsTab
  ) => {
    const prevIdx = SECTION_ORDER.indexOf(activeSection);
    const nextIdx = SECTION_ORDER.indexOf(section);
    if (section === activeSection && selectedSeriesId) {
      setNavAxis('x');
      setNavDirection(-1);
    } else {
      setNavAxis('y');
      setNavDirection(nextIdx >= prevIdx ? 1 : -1);
    }
    setHasNavigated(true);
    setSettingsInitialTab(initialSettingsTab);
    setActiveSection(section);
    setSelectedSeriesId(null);
  };

  const handleSelectSeries = (seriesId: string) => {
    setNavAxis('x');
    setNavDirection(1);
    setHasNavigated(true);
    setActiveSection('series');
    setSelectedSeriesId(seriesId);
  };

  const ws = data?.workspace;
  const sys = data?.systemStatus;

  const canEdit =
    activeUser?.role === 'admin' || activeUser?.role === 'curator';
  const isAdmin = activeUser?.role === 'admin';

  const missingCount = ws ? getMissingEpisodes(ws.series ?? []).length : 0;
  const unreadNotifs = ws
    ? (ws.notifications ?? []).filter((n) => !n.read).length
    : 0;
  const healthWarnings = sys
    ? (sys.healthChecks ?? []).filter((h) => h.severity !== 'ok').length
    : 0;

  const selectedSeries =
    ws && selectedSeriesId
      ? (ws.series ?? []).find((s) => s.id === selectedSeriesId) ?? null
      : null;

  const workspaceStats = (ws?.series ?? []).reduce(
    (acc, s) => {
      const stats = computeSeriesStats(s);
      if (s.monitored) acc.monitoredSeries += 1;
      acc.downloadedEpisodes += stats.downloadedEpisodes;
      acc.storageGB += stats.sizeGB;
      return acc;
    },
    {
      monitoredSeries: 0,
      totalSeries: ws?.series?.length ?? 0,
      downloadedEpisodes: 0,
      activeQueue: ws?.queue?.length ?? 0,
      storageGB: 0,
    }
  );

  const handleAddSeries = async (payload: {
    catalogItem: CatalogSeriesItem;
    qualityProfileId: string;
    rootFolder: string;
    monitorStrategy: MonitorStrategy;
    searchMissingNow: boolean;
    saveToCatalog?: boolean;
  }) => {
    const res = await api.addSeries(payload);
    setData(res.bootstrap);
    setActiveSection('series');
    setSelectedSeriesId(res.createdSeries.id);
    if (res.warning) {
      notify(res.warning);
    } else {
      notify(
        res.queuedCount > 0
          ? `已添加《${res.createdSeries.title}》，并自动推送 ${res.queuedCount} 集至下载队列`
          : `已将《${res.createdSeries.title}》添加至剧集库`
      );
    }
  };

  const handleGrabRelease = async (
    seriesId: string,
    episodeId: string,
    release: ReleaseCandidate
  ) => {
    const res = await api.grabRelease(seriesId, episodeId, release);
    setData(res.bootstrap);
    notify(`已抓取 ${release.quality} 资源并推送至下载队列`);
  };

  const handleAutoSearchEpisode = async (
    seriesId: string,
    episodeId: string
  ) => {
    try {
      const res = await api.autoSearchEpisode(seriesId, episodeId);
      setData(res.bootstrap);
      if (res.grabbed) {
        notify('自动检索命中最佳源，已加入下载队列');
      } else {
        notify('未找到符合画质阈值的可用资源，请尝试交互式检索');
      }
    } catch (err) {
      notify(err instanceof Error ? err.message : '自动检索失败');
    }
  };

  const handlePersistTheme = useCallback(
    (prefs: { themeMode?: ThemeMode; accentTheme?: AccentTheme }) => {
      if (!activeUser) return;
      api
        .updateProfile(prefs)
        .then((res) => setActiveUser(res.user))
        .catch(() => {});
    },
    [activeUser]
  );

  const handlePersistLocale = useCallback(
    (nextLocale: AppLocale) => {
      if (!activeUser) return;
      setActiveUser((prev) =>
        prev ? { ...prev, language: nextLocale } : prev
      );
      api
        .updateProfile({ language: nextLocale })
        .then((res) => setActiveUser(res.user))
        .catch(() => {});
    },
    [activeUser]
  );

  const handleChangeTimezone = useCallback(
    (nextTimezone: string) => {
      if (!activeUser) return;
      const norm = normalizeTimezone(nextTimezone);
      setActiveUser((prev) => (prev ? { ...prev, timezone: norm } : prev));
      api
        .updateProfile({ timezone: norm })
        .then((res) => {
          setActiveUser(res.user);
          notify(
            tr(
              `播出日历时区已切换并保存为 ${res.user.timezone}`,
              `Broadcast calendar timezone saved as ${res.user.timezone}`
            )
          );
        })
        .catch((err) => {
          notify(
            err instanceof Error
              ? err.message
              : tr('保存时区设置失败', 'Failed to save timezone')
          );
        });
    },
    [activeUser, notify, tr]
  );

  return (
    <ThemeProvider onPersist={handlePersistTheme}>
      <ThemeUserSync user={activeUser} />
      <I18nUserSync user={activeUser} />
      <MotionConfig reducedMotion="user">
        <div className="app-canvas relative min-h-screen min-h-[100dvh] flex text-slate-900 overflow-x-clip">
          <div
            aria-hidden="true"
            className="pointer-events-none fixed inset-0 z-0 overflow-hidden"
          >
            <div className="liquid-orb-a absolute -top-28 -left-20 h-[720px] w-[720px] blur-[110px]" />
            <div className="liquid-orb-b absolute top-[14%] -right-24 h-[680px] w-[680px] blur-[120px]" />
            <div className="liquid-orb-c absolute -bottom-32 left-[22%] h-[640px] w-[640px] blur-[115px]" />
            <div className="liquid-caustic-ribbon absolute top-[18%] left-[26%] h-[520px] w-[760px] rounded-full blur-[130px] opacity-75 dark:opacity-55" />
            <div className="ambient-top-sheen absolute inset-0" />
          </div>

        <AnimatePresence mode="wait">
          {!authReady ? (
            <div
              key="auth-loading"
              className="relative z-10 flex-1 min-h-screen min-h-[100dvh] flex items-center justify-center text-sm text-slate-500 gap-2"
            >
              <Loader2 className="h-4 w-4 animate-spin text-sky-600" />
              {tr('正在连接剧脉 Go 服务端...', 'Connecting to Jumai Go server...')}
            </div>
          ) : !activeUser ? (
            <div key="auth-view" className="relative z-10 flex-1 min-w-0 w-full">
              <AuthScreen
                isInitialized={isInitialized}
                onLogin={handleLogin}
                onInitializeOwner={handleInitializeOwner}
              />
            </div>
          ) : !ws || !sys ? (
            <div
              key="data-loading"
              className="relative z-10 flex-1 min-h-screen min-h-[100dvh] flex items-center justify-center text-sm text-slate-500 gap-2"
            >
              <Loader2 className="h-4 w-4 animate-spin text-sky-600" />
              {tr('正在加载媒体库数据...', 'Loading media library...')}
            </div>
          ) : (
            <motion.div
              key="workspace-shell"
              initial={false}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.2, ease: 'easeOut' }}
              className="relative z-10 flex flex-1 min-w-0"
            >
              <SidebarNav
                activeSection={activeSection}
                onNavigate={handleNavigate}
                seriesCount={ws.series?.length ?? 0}
                queueCount={ws.queue?.length ?? 0}
                missingCount={missingCount}
                healthWarnings={healthWarnings}
                currentUser={activeUser}
                onLogout={handleLogout}
                mobileOpen={mobileNavOpen}
                onCloseMobile={() => setMobileNavOpen(false)}
              />

              <div className="relative z-10 flex-1 flex flex-col min-w-0">
                <header className="glass-topbar sticky top-0 z-30 flex h-16 items-center justify-between gap-2 sm:gap-4 px-3 sm:px-8">
                  <div className="flex items-center gap-2 sm:gap-3 min-w-0">
                    <button
                      type="button"
                      onClick={() => setMobileNavOpen(true)}
                      aria-label="打开导航菜单"
                      className="lg:hidden shrink-0 rounded-xl p-2 text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
                    >
                      <Menu className="h-5 w-5" />
                    </button>

                    <div className="overflow-hidden min-w-0">
                      <motion.nav
                        key={`crumb-${activeSection}-${selectedSeries?.id ?? 'root'}`}
                        initial={
                          hasNavigated
                            ? navAxis === 'x'
                              ? { x: navDirection * 24 }
                              : { y: navDirection * 20 }
                            : false
                        }
                        animate={{ x: 0, y: 0 }}
                        transition={{
                          type: 'spring',
                          stiffness: 380,
                          damping: 32,
                          mass: 0.8,
                        }}
                        aria-label="面包屑导航"
                        className="flex items-center gap-2 text-sm min-w-0"
                      >
                        <button
                          type="button"
                          onClick={() => handleNavigate(activeSection)}
                          className={`whitespace-nowrap shrink-0 transition-colors ${
                            selectedSeries
                              ? 'text-slate-500 hover:text-slate-900'
                              : 'font-semibold text-slate-900'
                          }`}
                        >
                          {sectionTitles[activeSection]}
                        </button>
                        {selectedSeries && (
                          <>
                            <span className="text-slate-300" aria-hidden="true">
                              /
                            </span>
                            <span className="font-semibold text-slate-900 truncate">
                              {locale === 'en-US' && selectedSeries.originalTitle
                                ? selectedSeries.originalTitle
                                : selectedSeries.title}
                            </span>
                          </>
                        )}
                      </motion.nav>
                    </div>
                  </div>

                  <div className="flex items-center gap-1.5 sm:gap-2 shrink-0">
                    <LanguageSwitcher onPersistLocale={handlePersistLocale} />
                    <ThemeSwitcher />

                    <button
                      type="button"
                      onClick={() => setNotifOpen(true)}
                      aria-label={tr('打开自动化事件通知', 'Open automation notifications')}
                      className="glass-control relative rounded-full p-2 text-slate-600 hover:bg-white dark:hover:bg-white/[0.08] hover:text-slate-900 transition-colors"
                    >
                      <Bell className="h-4 w-4" />
                      {unreadNotifs > 0 && (
                        <span className="absolute -top-0.5 -right-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-sky-500 px-1 font-mono text-[10px] font-bold text-white">
                          {unreadNotifs}
                        </span>
                      )}
                    </button>

                    {canEdit && activeSection === 'series' && !selectedSeries && (
                      <button
                        type="button"
                        onClick={() => setAddModalOpen(true)}
                        aria-label={tr('添加剧集', 'Add Series')}
                        className="glass-cta inline-flex items-center gap-1.5 rounded-full px-3 py-2 sm:px-4 text-xs font-semibold text-white transition-colors duration-150 whitespace-nowrap"
                      >
                        <Plus className="h-4 w-4" aria-hidden="true" />
                        <span className="hidden min-[390px]:inline">
                          {tr('添加剧集', 'Add Series')}
                        </span>
                      </button>
                    )}
                  </div>
                </header>

                <main className="flex-1 px-4 py-6 sm:px-8 sm:py-7 max-w-[1600px] w-full mx-auto overflow-x-clip">
                  <motion.div
                    key={
                      selectedSeries
                        ? `detail-${selectedSeries.id}`
                        : activeSection
                    }
                    initial={
                      hasNavigated
                        ? navAxis === 'x'
                          ? { x: navDirection * 72 }
                          : { y: navDirection * 48 }
                        : false
                    }
                    animate={{ x: 0, y: 0 }}
                    transition={{
                      type: 'spring',
                      stiffness: 340,
                      damping: 32,
                      mass: 0.85,
                    }}
                  >
                    {activeSection === 'series' && selectedSeries ? (
                      <SeriesDetailView
                        series={selectedSeries}
                        qualityProfiles={ws.qualityProfiles}
                        rootFolders={ws.rootFolders}
                        naming={ws.naming}
                        metadataConfig={ws.metadata}
                        timezone={activeUser.timezone}
                        canEdit={canEdit}
                        onOpenFileManager={
                          isAdmin
                            ? (currentPath, onSelect) =>
                                setFileManagerTarget({
                                  mode: 'pick',
                                  initialPath: currentPath,
                                  allowSelectExisting: true,
                                  onSelectPath: onSelect,
                                })
                            : undefined
                        }
                        onOpenManageFiles={
                          canEdit
                            ? (initialPath) =>
                                setFileManagerTarget({
                                  mode: 'manage',
                                  initialPath,
                                })
                            : undefined
                        }
                        onOpenPosterPicker={
                          canEdit
                            ? (s) => setPosterPickerSeriesId(s.id)
                            : undefined
                        }
                        onBack={() => {
                          setNavAxis('x');
                          setNavDirection(-1);
                          setHasNavigated(true);
                          setSelectedSeriesId(null);
                        }}
                        onToggleSeriesMonitor={async (id) => {
                          const res = await api.toggleSeriesMonitor(id);
                          setData(res.bootstrap);
                          notify('已更新剧集监控状态');
                        }}
                        onToggleSeasonMonitor={async (id, sn) => {
                          const res = await api.toggleSeasonMonitor(id, sn);
                          setData(res.bootstrap);
                          notify(`已更新第 ${sn} 季监控状态`);
                        }}
                        onSearchSeasonMissing={(id, sn) =>
                          void runWithNotify(async () => {
                            const res = await api.searchSeasonMissing(id, sn);
                            setData(res.bootstrap);
                            notify(
                              res.queuedCount > 0
                                ? `已为第 ${sn} 季自动推送 ${res.queuedCount} 集缺失资源`
                                : `第 ${sn} 季暂无可自动抓取的缺失分集`
                            );
                          }, `检索第 ${sn} 季缺失失败`)
                        }
                        onToggleEpisodeMonitor={async (id, epId) => {
                          const res = await api.toggleEpisodeMonitor(id, epId);
                          setData(res.bootstrap);
                        }}
                        onDeleteEpisodeFile={(id, epId) =>
                          runWithNotify(async () => {
                            const res = await api.deleteEpisodeFile(id, epId);
                            setData(res.bootstrap);
                            const delFiles = res.deletedFiles ?? 0;
                            const delSubs = res.deletedSidecars ?? 0;
                            if (delFiles > 0) {
                              notify(
                                delSubs > 0
                                  ? `已从磁盘删除分集物理文件（含 ${delSubs} 个外挂字幕/NFO），状态已重置为缺失`
                                  : '已从磁盘删除分集物理视频文件，状态已重置为缺失'
                              );
                            } else {
                              notify('已清理分集入库记录并重置为缺失状态（原磁盘文件已不存在或仍被其他分集共用）');
                            }
                          }, '删除分集物理文件失败')
                        }
                        onAutoSearchEpisode={handleAutoSearchEpisode}
                        onOpenInteractiveSearch={(s, ep) =>
                          setInteractiveSearchTarget({ series: s, episode: ep })
                        }
                        onOpenManualBind={(s, ep) =>
                          setManualBindTarget({
                            series: s,
                            episode: ep ?? null,
                          })
                        }
                        onOpenRenamePreview={
                          canEdit
                            ? (seriesId, seasonNumber) =>
                                setRenameModalTarget({
                                  title:
                                    typeof seasonNumber === 'number'
                                      ? `《${selectedSeries.title}》第 ${seasonNumber} 季 · 自动重命名预览`
                                      : `《${selectedSeries.title}》· 自动重命名与磁盘整理`,
                                  seriesIds: [seriesId],
                                  seasonNumber,
                                })
                            : undefined
                        }
                        onQuickRenameEpisode={
                          canEdit
                            ? async (seriesId, episodeId) => {
                                const res = await api.executeRename({
                                  seriesIds: [seriesId],
                                  itemIds: [episodeId],
                                  scanDisk: false,
                                });
                                setData(res.bootstrap);
                                if (res.result.renamedCount > 0) {
                                  notify(
                                    `已按命名模板自动规整该集文件名${res.result.sidecarMoves > 0 ? `（含 ${res.result.sidecarMoves} 个外挂字幕）` : ''}`
                                  );
                                } else {
                                  notify('该集路径已符合当前命名规范');
                                }
                              }
                            : undefined
                        }
                        onSearchAllMissing={(id) =>
                          void runWithNotify(async () => {
                            const res = await api.searchSeriesMissing(id);
                            setData(res.bootstrap);
                            notify(
                              res.queuedCount > 0
                                ? `已自动抓取 ${res.queuedCount} 集缺失资源`
                                : '当前没有可自动补全的缺失分集'
                            );
                          }, '检索缺失资源失败')
                        }
                        onRefreshMetadata={async (id) => {
                          const res = await api.refreshSeries(id);
                          setData(res.bootstrap);
                          notify(
                            `《${selectedSeries.title}》元数据与排期已同步（更新 ${res.updatedEpisodes} 项）`
                          );
                        }}
                        onMatchMetadata={async (id, item, overwriteTitle) => {
                          const res = await api.matchSeriesMetadata(id, {
                            catalogItem: item,
                            overwriteTitle,
                          });
                          setData(res.bootstrap);
                          notify(
                            `已将《${res.series.title}》绑定并同步至最新 TMDB/豆瓣元数据`
                          );
                        }}
                        onUpdateSettings={async (id, updates) => {
                          const res = await api.updateSeries(id, updates);
                          setData(res.bootstrap);
                          notify('剧集配置已持久化保存');
                        }}
                        onDeleteSeries={(id, deleteFiles = true) =>
                          runWithNotify(async () => {
                            const title = selectedSeries.title;
                            const res = await api.deleteSeries(id, deleteFiles);
                            setData(res.bootstrap);
                            setSelectedSeriesId(null);
                            if (!deleteFiles) {
                              notify(`已从剧集库移除《${title}》（已保留磁盘物理文件）`);
                            } else if ((res.deletedFiles ?? 0) > 0 || (res.deletedDirs ?? 0) > 0) {
                              notify(
                                `已移除《${title}》，并同步从磁盘删除 ${res.deletedFiles ?? 0} 个视频文件${(res.deletedSidecars ?? 0) > 0 ? `、${res.deletedSidecars} 个外挂字幕` : ''}`
                              );
                            } else {
                              notify(`已从剧集库移除《${title}》`);
                            }
                          }, '删除剧集及磁盘文件失败')
                        }
                      />
                    ) : activeSection === 'series' ? (
                      <SeriesLibraryView
                        series={ws.series}
                        qualityProfiles={ws.qualityProfiles}
                        rootFolders={ws.rootFolders}
                        enableImageProxy={ws.metadata?.enableImageProxy ?? true}
                        canEdit={canEdit}
                        onSelectSeries={handleSelectSeries}
                        onToggleMonitor={async (id) => {
                          const res = await api.toggleSeriesMonitor(id);
                          setData(res.bootstrap);
                        }}
                        onOpenAddSeries={() => setAddModalOpen(true)}
                        onTriggerMissingSearch={(id) =>
                          void runWithNotify(async () => {
                            const res = await api.searchSeriesMissing(id);
                            setData(res.bootstrap);
                            notify(
                              res.queuedCount > 0
                                ? `已自动抓取 ${res.queuedCount} 集缺失资源`
                                : '当前没有可自动补全的缺失分集'
                            );
                          }, '检索缺失资源失败')
                        }
                        onOpenPosterPicker={
                          canEdit
                            ? (s) => setPosterPickerSeriesId(s.id)
                            : undefined
                        }
                        onOpenBatchRename={
                          canEdit
                            ? (ids) =>
                                setRenameModalTarget({
                                  title: `批量自动重命名预览（已选 ${ids.length} 部剧集）`,
                                  seriesIds: ids,
                                })
                            : undefined
                        }
                        onOpenAIScan={
                          canEdit
                            ? () => setAiScanTarget({})
                            : undefined
                        }
                        backgroundScanJob={backgroundScanJob}
                        onMassEdit={(payload) =>
                          runWithNotify(async () => {
                            const res = await api.massEditSeries(payload);
                            setData(res.bootstrap);
                            if (payload.delete) {
                              if (payload.deleteFiles === false) {
                                notify(`已批量移除 ${res.affected} 部剧集记录（保留磁盘物理文件）`);
                              } else {
                                notify(
                                  `已批量移除 ${res.affected} 部剧集，并从磁盘删除 ${res.deletedFiles ?? 0} 个视频文件`
                                );
                              }
                            } else {
                              notify(`批量操作已应用至 ${res.affected} 部剧集`);
                            }
                          }, '批量操作执行失败')
                        }
                      />
                    ) : activeSection === 'calendar' ? (
                      <CalendarView
                        series={ws.series}
                        apiKey={activeUser.apiKey}
                        canEdit={canEdit}
                        enableImageProxy={ws.metadata?.enableImageProxy ?? true}
                        timezone={activeUser.timezone}
                        onChangeTimezone={handleChangeTimezone}
                        onSelectSeries={handleSelectSeries}
                        onAutoSearchEpisode={handleAutoSearchEpisode}
                        onOpenInteractiveSearch={(s, ep) =>
                          setInteractiveSearchTarget({ series: s, episode: ep })
                        }
                        onNotify={notify}
                      />
                    ) : activeSection === 'activity' ? (
                      <ActivityView
                        queue={ws.queue}
                        history={ws.history}
                        blocklist={ws.blocklist}
                        downloadClients={ws.downloadClients}
                        automation={ws.automation}
                        canEdit={canEdit}
                        isAdmin={isAdmin}
                        onTogglePause={(id) =>
                          void runWithNotify(async () => {
                            const res = await api.toggleQueuePause(id);
                            setData(res.bootstrap);
                          }, '切换下载任务状态失败')
                        }
                        onCompleteImport={(id, removeSource) =>
                          void runWithNotify(async () => {
                            const target = (ws.queue ?? []).find((q) => q.id === id);
                            const res = await api.completeQueueImport(
                              id,
                              removeSource
                            );
                            setData(res.bootstrap);
                            if (target) {
                              const code = formatEpisodeCode(
                                target.seasonNumber,
                                target.episodeNumber
                              );
                              const suffix =
                                removeSource === true
                                  ? '并已移除下载原文件'
                                  : removeSource === false
                                    ? '（已保留下载原文件）'
                                    : '';
                              notify(
                                `《${target.seriesTitle}》${code} 已完成磁盘文件归档入库${suffix}`
                              );
                            }
                          }, '文件入库失败，请检查下载状态或远程路径映射')
                        }
                        onRemoveQueue={(id, addToBlocklist, deleteFiles) =>
                          void runWithNotify(async () => {
                            const res = await api.removeQueue(
                              id,
                              addToBlocklist,
                              deleteFiles
                            );
                            setData(res.bootstrap);
                            const fileNote =
                              deleteFiles === true
                                ? '并移除下载原文件'
                                : deleteFiles === false
                                  ? '（已保留磁盘原文件）'
                                  : '';
                            notify(
                              addToBlocklist
                                ? `已从下载器移除任务并加入黑名单${fileNote}`
                                : `已从下载器取消并移除任务${fileNote}`
                            );
                          }, '移除下载任务失败')
                        }
                        onSyncQueue={async () => {
                          await runWithNotify(async () => {
                            const res = await api.syncQueue();
                            setData(res.bootstrap);
                            notify(
                              res.importedCount > 0
                                ? `已同步 ${res.syncedCount} 个远端任务，并自动入库 ${res.importedCount} 集`
                                : `已与下载客户端同步（当前追踪 ${res.syncedCount} 个任务）`
                            );
                          }, '同步下载客户端队列失败');
                        }}
                        onToggleAutoImport={(enabled) =>
                          void runWithNotify(async () => {
                            const res = await api.updateAutomation({
                              ...ws.automation,
                              autoImportCompleted: enabled,
                            });
                            setData(res.bootstrap);
                            notify(
                              enabled
                                ? '已开启下载完成后自动硬链接 / 移动重命名入库'
                                : '已关闭自动入库（下载完成后需手动点击「立即入库」）'
                            );
                          }, '更新自动入库配置失败')
                        }
                        onClearHistory={async () => {
                          const res = await api.clearHistory();
                          setData(res.bootstrap);
                          notify('历史活动记录已清空');
                        }}
                        onAddBlocklist={async (payload) => {
                          const res = await api.addBlocklistItem(payload);
                          setData(res.bootstrap);
                          notify('已新增手动黑名单拦截规则');
                        }}
                        onRemoveBlocklist={async (id) => {
                          const res = await api.removeBlocklistItem(id);
                          setData(res.bootstrap);
                          notify('已将该资源移出黑名单');
                        }}
                        onClearBlocklist={async () => {
                          const res = await api.clearBlocklist();
                          setData(res.bootstrap);
                          notify('已清空全部黑名单记录');
                        }}
                        onSelectSeries={handleSelectSeries}
                      />
                    ) : activeSection === 'wanted' ? (
                      <WantedView
                        series={ws.series}
                        qualityProfiles={ws.qualityProfiles}
                        canEdit={canEdit}
                        timezone={activeUser.timezone}
                        onSelectSeries={handleSelectSeries}
                        onAutoSearchEpisode={handleAutoSearchEpisode}
                        onOpenInteractiveSearch={(s, ep) =>
                          setInteractiveSearchTarget({ series: s, episode: ep })
                        }
                        onOpenManualBind={(s, ep) =>
                          setManualBindTarget({
                            series: s,
                            episode: ep,
                          })
                        }
                        onSearchAllMissing={() =>
                          void runWithNotify(async () => {
                            const res = await api.searchAllMissing();
                            setData(res.bootstrap);
                            notify(
                              res.queuedCount > 0
                                ? `批量检索完成，已推送 ${res.queuedCount} 集缺失剧集至下载队列`
                                : '未匹配到符合规则的新资源'
                            );
                          }, '批量检索缺失失败')
                        }
                        onSearchAllCutoff={() =>
                          void runWithNotify(async () => {
                            const res = await api.searchAllCutoff();
                            setData(res.bootstrap);
                            notify(
                              res.queuedCount > 0
                                ? `洗版检索完成，已推送 ${res.queuedCount} 集高画质升级源至下载队列`
                                : '暂无更高画质的可用升级源'
                            );
                          }, '批量洗版检索失败')
                        }
                      />
                    ) : activeSection === 'settings' ? (
                      <SettingsView
                        qualityProfiles={ws.qualityProfiles}
                        indexers={ws.indexers}
                        downloadClients={ws.downloadClients}
                        rootFolders={ws.rootFolders}
                        naming={ws.naming}
                        automation={ws.automation}
                        metadata={ws.metadata}
                        ai={ws.ai}
                        rssSync={ws.rssSync}
                        initialTab={settingsInitialTab}
                        systemStatus={sys}
                        isAdmin={isAdmin}
                        canEdit={canEdit}
                        onSaveProfile={async (p) => {
                          try {
                            const res = await api.saveQualityProfile(p);
                            setData(res.bootstrap);
                            notify(`画质方案「${p.name}」已保存`);
                          } catch (err) {
                            notify(err instanceof Error ? err.message : '保存失败');
                          }
                        }}
                        onDeleteProfile={async (id) => {
                          try {
                            const res = await api.deleteQualityProfile(id);
                            setData(res.bootstrap);
                            notify('已删除该画质方案');
                          } catch (err) {
                            notify(err instanceof Error ? err.message : '删除失败');
                          }
                        }}
                        onSaveIndexer={async (idx) => {
                          try {
                            const res = await api.saveIndexer(idx);
                            setData(res.bootstrap);
                            notify(
                              idx.id
                                ? `索引器「${idx.name}」配置已更新`
                                : `已接入索引器「${idx.name}」`
                            );
                          } catch (err) {
                            notify(err instanceof Error ? err.message : '保存失败');
                            throw err;
                          }
                        }}
                        onDeleteIndexer={async (id) => {
                          const res = await api.deleteIndexer(id);
                          setData(res.bootstrap);
                          notify('已移除索引器');
                        }}
                        onTestIndexer={async (id, name) => {
                          const res = await api.testIndexer(id);
                          setData(res.bootstrap);
                          notify(`「${name}」：${res.detail}`);
                        }}
                        onSaveClient={async (dc) => {
                          try {
                            const res = await api.saveDownloadClient(dc);
                            setData(res.bootstrap);
                            notify(
                              dc.id
                                ? `下载客户端「${dc.name}」配置已更新`
                                : `已新增下载客户端「${dc.name}」`
                            );
                          } catch (err) {
                            notify(err instanceof Error ? err.message : '保存失败');
                            throw err;
                          }
                        }}
                        onDeleteClient={async (id) => {
                          const res = await api.deleteDownloadClient(id);
                          setData(res.bootstrap);
                          notify('已删除下载客户端节点');
                        }}
                        onTestClient={async (id, name) => {
                          const res = await api.testDownloadClient(id);
                          setData(res.bootstrap);
                          notify(
                            res.ok
                              ? `「${name}」连接成功：${res.detail}`
                              : `「${name}」连接失败：${res.detail}`
                          );
                        }}
                        onOpenAddRootFolder={() =>
                          setFileManagerTarget({
                            mode: 'pick',
                            allowSelectExisting: false,
                          })
                        }
                        onOpenFileManager={(initialPath) =>
                          setFileManagerTarget({
                            mode: 'manage',
                            initialPath,
                          })
                        }
                        onDeleteRootFolder={async (id) => {
                          try {
                            const res = await api.deleteRootFolder(id);
                            setData(res.bootstrap);
                            notify('已移除根目录');
                          } catch (err) {
                            notify(err instanceof Error ? err.message : '移除失败');
                          }
                        }}
                        onSaveNaming={async (cfg) => {
                          const res = await api.updateNaming(cfg);
                          setData(res.bootstrap);
                          const total =
                            (res.renameResult?.renamedCount ?? 0) +
                            (res.renameResult?.importedCount ?? 0);
                          notify(
                            total > 0
                              ? `媒体自动重命名规则已保存，并自动同步规整 ${total} 集文件`
                              : '媒体自动重命名规则已保存'
                          );
                        }}
                        onOpenGlobalRenamePreview={
                          canEdit
                            ? () =>
                                setRenameModalTarget({
                                  title: '全库自动重命名预览与目录整理',
                                })
                            : undefined
                        }
                        onOpenFolderCleanup={
                          canEdit
                            ? (paths) =>
                                setFolderCleanupTarget({
                                  title:
                                    paths && paths.length === 1
                                      ? `自底向上清理多余目录 · ${paths[0]}`
                                      : '全库自底向上自动清理多余与空文件夹',
                                  paths,
                                })
                            : undefined
                        }
                        onSaveAutomation={async (cfg) => {
                          const res = await api.updateAutomation(cfg);
                          setData(res.bootstrap);
                          notify('自动化抓取与入库参数已保存');
                        }}
                        onSaveMetadata={async (cfg) => {
                          const res = await api.updateMetadataConfig(cfg);
                          setData(res.bootstrap);
                          notify('TMDB 与豆瓣影视元数据配置已持久化保存');
                        }}
                        onTestMetadata={async (target, cfg) => {
                          const res = await api.testMetadataProvider({
                            target,
                            config: cfg,
                          });
                          notify(res.detail);
                          return res;
                        }}
                        onSaveAI={async (cfg) => {
                          try {
                            const res = await api.updateAIConfig(cfg);
                            setData(res.bootstrap);
                            notify('AI 智能扫描引擎配置已保存');
                          } catch (err) {
                            notify(err instanceof Error ? err.message : '保存 AI 配置失败');
                            throw err;
                          }
                        }}
                        onTestAI={async (cfg) => {
                          const res = await api.testAIProvider(cfg);
                          notify(res.detail);
                          return res;
                        }}
                        onOpenAIScan={(paths) =>
                          setAiScanTarget({ initialPaths: paths })
                        }
                        onRunTask={(taskId) =>
                          runWithNotify(async () => {
                            const res = await api.runScheduledTask(taskId);
                            setData(res.bootstrap);
                            notify(res.result);
                          }, '执行后台任务失败')
                        }
                        onNavigateActivity={() => handleNavigate('activity')}
                        onExportBackup={async () => {
                          const snap = await api.exportBackup();
                          const blob = new Blob(
                            [JSON.stringify(snap, null, 2)],
                            { type: 'application/json' }
                          );
                          const url = URL.createObjectURL(blob);
                          const a = document.createElement('a');
                          a.href = url;
                          a.download = `jumai-backup-${new Date().toISOString().slice(0, 10)}.json`;
                          a.click();
                          URL.revokeObjectURL(url);
                          notify('媒体库备份 JSON 已导出');
                        }}
                        onImportBackup={async (snap) => {
                          const res = await api.restoreBackup(snap);
                          setData(res.bootstrap);
                          notify('媒体库快照恢复成功');
                        }}
                        onBootstrapUpdated={setData}
                        onNotify={notify}
                      />
                    ) : (
                      <UserCenterView
                        key={activeUser.id}
                        user={activeUser}
                        qualityProfiles={ws.qualityProfiles}
                        workspaceStats={workspaceStats}
                        onUserUpdated={setActiveUser}
                        onBootstrapUpdated={setData}
                        onResetInstance={handleResetInstance}
                        onLogout={handleLogout}
                        onNotify={notify}
                      />
                    )}
                  </motion.div>
                </main>
              </div>
            </motion.div>
          )}
        </AnimatePresence>

        <AnimatePresence>
          {addModalOpen && ws && (
            <AddSeriesModal
              key="add-series-modal"
              catalog={ws.catalog}
              existingSeries={ws.series}
              qualityProfiles={ws.qualityProfiles}
              rootFolders={ws.rootFolders}
              metadataConfig={ws.metadata}
              defaultQualityProfileId={activeUser?.defaultQualityProfileId}
              onOpenFileManager={
                isAdmin
                  ? (currentPath, onSelect) =>
                      setFileManagerTarget({
                        mode: 'pick',
                        initialPath: currentPath,
                        allowSelectExisting: true,
                        onSelectPath: onSelect,
                      })
                  : undefined
              }
              onOpenMetadataSettings={() =>
                handleNavigate('settings', 'metadata')
              }
              onClose={() => setAddModalOpen(false)}
              onAddSeries={handleAddSeries}
            />
          )}
        </AnimatePresence>

        <AnimatePresence>
          {posterPickerSeriesId && ws && (() => {
            const targetSeries = (ws.series ?? []).find(
              (s) => s.id === posterPickerSeriesId
            );
            if (!targetSeries) return null;
            return (
              <PosterPickerModal
                key={`poster-picker-${targetSeries.id}`}
                series={targetSeries}
                onClose={() => setPosterPickerSeriesId(null)}
                onUploadFile={async (seriesId, file) => {
                  const res = await api.uploadPoster(file, seriesId);
                  if (res.bootstrap) setData(res.bootstrap);
                  notify(`已上传并更新《${targetSeries.title}》海报`);
                }}
                onFetchRemoteUrl={async (seriesId, url) => {
                  const res = await api.fetchRemotePoster(url, seriesId);
                  if (res.bootstrap) setData(res.bootstrap);
                  notify(`已抓取并缓存《${targetSeries.title}》海报到本地`);
                }}
                onApplyPreset={async (seriesId, updates) => {
                  const res = await api.updateSeries(seriesId, updates);
                  setData(res.bootstrap);
                  notify(`已更新《${targetSeries.title}》海报样式`);
                }}
              />
            );
          })()}
        </AnimatePresence>

        <AnimatePresence>
          {aiScanTarget && ws && (
            <AIScanModal
              key="ai-scan-modal"
              rootFolders={ws.rootFolders}
              qualityProfiles={ws.qualityProfiles}
              aiConfig={ws.ai}
              enableImageProxy={ws.metadata?.enableImageProxy ?? true}
              initialPaths={aiScanTarget.initialPaths}
              attachJob={aiScanTarget.attachJob}
              backgroundJob={backgroundScanJob}
              onBackgroundJobChange={syncBackgroundScanJob}
              onMinimizeToBackground={() => {
                setAiScanTarget(null);
                notify('AI 扫描已转入后台运行，可通过右下角进度卡片查看或控制');
              }}
              onOpenFileManager={(currentPath, onSelect) =>
                setFileManagerTarget({
                  mode: 'pick',
                  initialPath: currentPath,
                  allowSelectExisting: true,
                  selectPathOnly: true,
                  onSelectPath: onSelect,
                })
              }
              onOpenAISettings={() => {
                setAiScanTarget(null);
                handleNavigate('settings', 'ai');
              }}
              onClose={() => setAiScanTarget(null)}
              onCompleted={(boot, res) => {
                setData(boot);
                notify(
                  `AI 扫描入库完成：新增 ${res.createdSeriesCount} 部影视、关联 ${res.updatedSeriesCount} 部，绑定 ${res.boundFilesCount} 个文件`
                );
              }}
            />
          )}
        </AnimatePresence>

        <AnimatePresence>
          {fileManagerTarget && ws && (
            <FileManagerModal
              key="file-manager-modal"
              mode={fileManagerTarget.mode ?? 'manage'}
              rootFolders={ws.rootFolders}
              series={ws.series}
              naming={ws.naming}
              initialPath={fileManagerTarget.initialPath}
              allowSelectExisting={fileManagerTarget.allowSelectExisting}
              selectPathOnly={fileManagerTarget.selectPathOnly}
              isAdmin={isAdmin}
              canEdit={canEdit}
              onClose={() => setFileManagerTarget(null)}
              onSelectPath={fileManagerTarget.onSelectPath}
              onOpenAIScanPath={
                canEdit
                  ? (path) => {
                      setFileManagerTarget(null);
                      setAiScanTarget({ initialPaths: [path] });
                    }
                  : undefined
              }
              onBootstrapUpdated={setData}
              onNotify={notify}
              onAddRootFolder={async (payload) => {
                const res = await api.addRootFolder(payload);
                setData(res.bootstrap);
                notify(`已挂载媒体根目录 ${res.rootFolder.path}`);
                return res.rootFolder;
              }}
              onDeleteRootFolder={async (id) => {
                const res = await api.deleteRootFolder(id);
                setData(res.bootstrap);
                notify('已取消挂载媒体根目录');
              }}
            />
          )}
        </AnimatePresence>

        <AnimatePresence>
          {manualBindTarget && ws && (
            <ManualBindModal
              key="manual-bind-modal"
              seriesList={ws.series}
              rootFolders={ws.rootFolders}
              initialSeries={manualBindTarget.series ?? selectedSeries}
              initialEpisode={manualBindTarget.episode ?? null}
              onClose={() => setManualBindTarget(null)}
              onBindSuccess={(res, boot) => {
                setData(boot);
                if (res.boundCount === 1 && res.results[0]) {
                  const r = res.results[0];
                  notify(
                    `已手动绑定《${r.seriesTitle}》${r.episodeCode} (${r.quality})`
                  );
                } else {
                  notify(`手动绑定完成，共关联 ${res.boundCount} 集本地视频文件`);
                }
              }}
            />
          )}
        </AnimatePresence>

        <AnimatePresence>
          {renameModalTarget && ws && (
            <RenamePreviewModal
              key={`rename-modal-${renameModalTarget.title}`}
              title={renameModalTarget.title}
              seriesIds={renameModalTarget.seriesIds}
              seasonNumber={renameModalTarget.seasonNumber}
              onClose={() => setRenameModalTarget(null)}
              onCompleted={(boot, result) => {
                setData(boot);
                const parts: string[] = [];
                if (result.renamedCount > 0) {
                  parts.push(`规整 ${result.renamedCount} 集路径`);
                }
                if (result.importedCount > 0) {
                  parts.push(`新发现并归档 ${result.importedCount} 集本地视频`);
                }
                if (result.sidecarMoves > 0) {
                  parts.push(`联动 ${result.sidecarMoves} 个外挂字幕`);
                }
                notify(
                  parts.length > 0
                    ? `自动重命名完成：${parts.join('，')}`
                    : '文件命名均已符合当前规范'
                );
              }}
            />
          )}
        </AnimatePresence>

        <AnimatePresence>
          {folderCleanupTarget && ws && (
            <FolderCleanupModal
              key={`folder-cleanup-${folderCleanupTarget.paths?.join(',') ?? 'all'}`}
              title={folderCleanupTarget.title}
              paths={folderCleanupTarget.paths}
              defaultMaxDepth={ws.naming.cleanMaxDepth ?? 5}
              defaultArchiveDir={ws.naming.cleanArchiveDir ?? 'archiver'}
              onClose={() => setFolderCleanupTarget(null)}
              onCompleted={({ summary, bootstrap }) => {
                if (bootstrap) {
                  setData(bootstrap);
                }
                notify(summary);
              }}
            />
          )}
        </AnimatePresence>

        <AnimatePresence>
          {interactiveSearchTarget && ws && (
            <InteractiveSearchModal
              key="interactive-search-modal"
              series={interactiveSearchTarget.series}
              episode={interactiveSearchTarget.episode}
              qualityProfile={(ws.qualityProfiles ?? []).find(
                (p) =>
                  p.id === interactiveSearchTarget.series.qualityProfileId
              )}
              onClose={() => setInteractiveSearchTarget(null)}
              onGrabRelease={handleGrabRelease}
            />
          )}
        </AnimatePresence>

        <AnimatePresence>
          {notifOpen && ws && (
            <NotificationDrawer
              key="notif-drawer"
              notifications={ws.notifications}
              canManage={canEdit}
              onClose={() => setNotifOpen(false)}
              onMarkAllRead={async () => {
                const res = await api.markAllNotificationsRead();
                setData(res.bootstrap);
              }}
              onClearAll={async () => {
                const res = await api.clearNotifications();
                setData(res.bootstrap);
              }}
              onSendTest={async () => {
                const res = await api.sendTestNotification();
                setData(res.bootstrap);
                if (res.user) {
                  setActiveUser(res.user);
                }
                if (res.webhook?.attempted) {
                  notify(
                    res.webhook.ok
                      ? `站内测试通知与 ${res.webhook.provider || 'Webhook'} 推送均已送达 (${res.webhook.latencyMs ?? 1} ms)`
                      : `站内通知已记录，但外部 Webhook 推送失败：${res.webhook.detail}`
                  );
                } else {
                  notify('测试通知已发送至站内通知中心');
                }
              }}
              onSelectSeries={handleSelectSeries}
            />
          )}
        </AnimatePresence>

        <AnimatePresence>
          {activeUser && canEdit && backgroundScanJob && !aiScanTarget && (
            <BackgroundScanBadge
              key={`bg-scan-${backgroundScanJob.id}`}
              job={backgroundScanJob}
              onOpenModal={() => setAiScanTarget({ attachJob: true })}
              onStop={async () => {
                try {
                  const res = await api.stopBackgroundAIScan(
                    backgroundScanJob.id
                  );
                  syncBackgroundScanJob(res.job);
                  notify('已停止后台 AI 扫描任务');
                } catch (err) {
                  notify(
                    err instanceof Error ? err.message : '停止后台扫描失败'
                  );
                }
              }}
              onDismiss={async () => {
                try {
                  await api.clearBackgroundAIScan(backgroundScanJob.id);
                  syncBackgroundScanJob(null);
                } catch (err) {
                  notify(
                    err instanceof Error ? err.message : '清除后台扫描状态失败'
                  );
                }
              }}
            />
          )}
        </AnimatePresence>

        <AnimatePresence>
          {toast && (
            <motion.div
              role="status"
              aria-live="polite"
              initial={{ opacity: 0, y: -10, scale: 0.97 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: -8, scale: 0.97 }}
              transition={{ type: 'spring', stiffness: 420, damping: 30 }}
              className="glass-modal fixed top-20 right-6 z-50 flex items-center gap-3 rounded-2xl px-4 py-3 text-xs font-medium text-slate-900"
            >
              <span>{localizeText(toast)}</span>
              <button
                type="button"
                onClick={() => setToast(null)}
                aria-label="关闭通知"
                className="text-slate-500 hover:text-slate-900"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </motion.div>
          )}
        </AnimatePresence>
        </div>
      </MotionConfig>
    </ThemeProvider>
  );
}
