import { useCallback, type Dispatch, type SetStateAction } from 'react';
import { api } from '@/api/client';
import type { AppLocale } from '@/i18n/context';
import { normalizeTimezone } from '@/lib/timezone';
import type {
  AccentTheme,
  BootstrapPayload,
  CatalogSeriesItem,
  MonitorStrategy,
  QueueItem,
  ReleaseCandidate,
  ThemeMode,
  UserProfile,
} from '@/types';

interface UseAppActionsOptions {
  activeUser: UserProfile | null;
  setActiveUser: Dispatch<SetStateAction<UserProfile | null>>;
  setData: Dispatch<SetStateAction<BootstrapPayload | null>>;
  onSeriesCreated: (seriesId: string) => void;
  notify: (message: string) => void;
  tr: (zh: string, en: string) => string;
}

export function useAppActions({
  activeUser,
  setActiveUser,
  setData,
  onSeriesCreated,
  notify,
  tr,
}: UseAppActionsOptions) {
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

  const handleQueueProgress = useCallback(
    (queue: QueueItem[]) => {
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
    },
    [setData]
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
    onSeriesCreated(res.createdSeries.id);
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
    [activeUser, setActiveUser]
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
    [activeUser, setActiveUser]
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
    [activeUser, notify, setActiveUser, tr]
  );

  return {
    runWithNotify,
    handleQueueProgress,
    handleAddSeries,
    handleGrabRelease,
    handleAutoSearchEpisode,
    handlePersistTheme,
    handlePersistLocale,
    handleChangeTimezone,
  };
}
