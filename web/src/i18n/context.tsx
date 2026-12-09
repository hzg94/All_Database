import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import type { EpisodeStatus, SeriesStatus, SeriesType, UserRole } from '../types';
import { getTimezoneOffsetLabel, normalizeTimezone, TIMEZONE_PRESETS } from '../lib/timezone';
import { toTraditionalChinese } from './zhTW';

export type AppLocale = 'zh-CN' | 'zh-TW' | 'en-US';

export const LOCALE_STORAGE_KEY = 'jumai-locale';

export interface LanguageOptionItem {
  value: AppLocale;
  label: string;
  shortLabel: string;
  badge: string;
}

export const LANGUAGE_OPTIONS: LanguageOptionItem[] = [
  { value: 'zh-CN', label: '简体中文', shortLabel: '简中', badge: 'CN' },
  { value: 'zh-TW', label: '繁體中文', shortLabel: '繁中', badge: 'TW' },
  { value: 'en-US', label: 'English (US)', shortLabel: 'EN', badge: 'EN' },
];

export function normalizeLocale(raw?: string | null): AppLocale {
  const clean = (raw ?? '').trim().toLowerCase();
  if (!clean) return 'zh-CN';
  if (
    clean === 'en' ||
    clean === 'en-us' ||
    clean === 'en_us' ||
    clean === 'en-gb' ||
    clean.startsWith('en-')
  ) {
    return 'en-US';
  }
  if (
    clean === 'zh-tw' ||
    clean === 'zh_tw' ||
    clean === 'zh-hk' ||
    clean === 'zh_hk' ||
    clean === 'zh-mo' ||
    clean === 'zh-hant' ||
    clean === 'tw' ||
    clean === 'hk'
  ) {
    return 'zh-TW';
  }
  return 'zh-CN';
}

function readInitialLocale(): AppLocale {
  if (typeof window === 'undefined') return 'zh-CN';
  try {
    const saved = localStorage.getItem(LOCALE_STORAGE_KEY);
    if (saved) return normalizeLocale(saved);
  } catch {
    // ignore storage errors
  }
  return 'zh-CN';
}

const DYNAMIC_EN_EXACT: Record<string, string> = {
  // Seeded Quality Profiles
  '4K UHD · HDR 收藏级': '4K UHD · HDR Collector',
  '1080p WEB-DL 主力追剧': '1080p WEB-DL Daily Driver',
  '番剧动漫 1080p 双语': 'Anime 1080p Dual-Sub',
  '中英双语': 'Bilingual (ZH/EN)',
  '简繁日双语': 'ZH/JP Subs',
  '原盘多音轨': 'Multi-Audio Original',
  // Genres
  剧情: 'Drama',
  科幻: 'Sci-Fi',
  悬疑: 'Mystery',
  动画: 'Animation',
  动漫: 'Anime',
  喜剧: 'Comedy',
  动作: 'Action',
  犯罪: 'Crime',
  奇幻: 'Fantasy',
  冒险: 'Adventure',
  惊悚: 'Thriller',
  恐怖: 'Horror',
  爱情: 'Romance',
  历史: 'History',
  战争: 'War',
  家庭: 'Family',
  纪录片: 'Documentary',
  音乐: 'Music',
  西部: 'Western',
  真人秀: 'Reality',
  脱口秀: 'Talk Show',
  // Scheduled Tasks
  'RSS 增量订阅同步': 'RSS Incremental Feed Sync',
  '轮询所有已启用索引器的最新 RSS 种子流并执行画质规则匹配':
    'Poll latest RSS feeds across all enabled indexers and evaluate quality profile rules',
  '剧集排期与磁盘扫描': 'Series Schedule & Disk Scan',
  '同步剧集最新播出日期、扫描媒体库根目录文件变动并校准缺失状态':
    'Sync latest episode air dates, scan media root folders, and reconcile missing status',
  '系统与客户端健康巡检': 'System & Client Health Check',
  '检测索引器连通性、下载客户端 RPC 状态以及存储卷剩余容量告警':
    'Check indexer connectivity, download client RPC status, and storage volume free space',
  '媒体库自动重命名与目录整理': 'Library Auto-Rename & Folder Organizer',
  '扫描存储目录未规范视频与已入库分集，按模板自动重命名视频及同目录外挂字幕':
    'Scan storage folders and organize episode videos & sidecar subtitles using naming templates',
  'AI 智能扫描路径与影视入库': 'AI Smart Path Scan & Library Import',
  '调用已配置的 AI 模型扫描媒体库根目录新增影片与剧集，自动匹配元数据并入库':
    'Invoke configured AI model to identify unmapped videos in root folders and match metadata',
  尚未运行: 'Never run',
  等待首次执行: 'Waiting for first run',
  尚未登录: 'Never signed in',
  当前活跃: 'Active now',
  本地私有网络: 'Private LAN',
  '剧脉 Web 控制台': 'Jumai Web Console',
  '所有索引器、下载客户端与媒体库存储根目录均运行正常':
    'All indexers, download clients, and library root folders are healthy',
  '当前没有启用任何可用索引器，RSS 订阅与自动检索将无法工作':
    'No indexers are enabled; RSS sync and automatic search cannot run',
  '尚未配置任何下载器，无法创建下载任务；请前往「下载客户端」添加并启用可用节点':
    'No download client configured; add and enable one under Download Clients',
  '所有下载客户端均已停用，无法创建下载任务；请至少启用一个下载器':
    'All download clients are disabled; enable at least one client',
  '尚未配置媒体库存储路径，请前往「媒体命名与存储」通过文件管理器添加路径':
    'No media library root folder configured; add a path under Naming & Storage',
  // Health Check Sources
  索引器: 'Indexer',
  下载客户端: 'Download Client',
  存储路径: 'Storage Path',
  存储空间: 'Disk Space',
  下载队列: 'Download Queue',
  下载入库: 'Import Pipeline',
  系统巡检: 'Health Check',
  数据库: 'Database',
};

function translateDynamicToEnglish(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return raw;
  if (DYNAMIC_EN_EXACT[trimmed]) return DYNAMIC_EN_EXACT[trimmed];

  // Episode default title: "第 3 集" -> "Episode 3"
  const epMatch = trimmed.match(/^第\s*(\d+)\s*[集话話]$/);
  if (epMatch) return `Episode ${epMatch[1]}`;

  // Common device descriptions
  if (trimmed.includes('桌面端') && trimmed.includes('浏览器')) {
    return trimmed
      .replace('桌面端', 'Desktop')
      .replace('浏览器', 'Browser');
  }
  if (trimmed.includes('移动设备')) {
    return trimmed.replace('移动设备', 'Mobile');
  }

  return raw;
}

export interface SelectOptionItem {
  value: string;
  label: string;
}

export interface I18nContextValue {
  locale: AppLocale;
  setLocale: (next: AppLocale) => void;
  tr: (zhCN: string, enUS: string, zhTW?: string) => string;
  localizeText: (raw: string | undefined | null) => string;
  roleLabel: (role: UserRole) => string;
  seriesStatusLabel: (status: SeriesStatus) => string;
  seriesTypeLabel: (type: SeriesType) => string;
  episodeStatusLabel: (status: EpisodeStatus) => string;
  weekdayLabels: string[];
  languageOptions: LanguageOptionItem[];
  getTimezoneOptions: (currentTimezone?: string | null) => SelectOptionItem[];
  getTimezoneShortLabel: (timezone?: string | null) => string;
}

const I18nContext = createContext<I18nContextValue | null>(null);

export function I18nProvider({ children }: { children: React.ReactNode }) {
  const [locale, setLocaleState] = useState<AppLocale>(readInitialLocale);

  const setLocale = useCallback((next: AppLocale) => {
    const norm = normalizeLocale(next);
    setLocaleState(norm);
    try {
      localStorage.setItem(LOCALE_STORAGE_KEY, norm);
    } catch {
      // ignore storage errors
    }
  }, []);

  useEffect(() => {
    const root = document.documentElement;
    root.lang = locale;
    root.dataset.locale = locale;
    if (locale === 'en-US') {
      document.title = 'Jumai · Personal TV Library & Automation Console';
    } else if (locale === 'zh-TW') {
      document.title = '劇脈 · 私人劇集庫與自動化下載中心';
    } else {
      document.title = '剧脉 · 私人剧集库与自动化下载中心';
    }
  }, [locale]);

  const tr = useCallback(
    (zhCN: string, enUS: string, zhTW?: string): string => {
      if (locale === 'en-US') return enUS;
      if (locale === 'zh-TW') return zhTW ?? toTraditionalChinese(zhCN);
      return zhCN;
    },
    [locale]
  );

  const localizeText = useCallback(
    (raw: string | undefined | null): string => {
      if (!raw) return '';
      if (locale === 'en-US') return translateDynamicToEnglish(raw);
      if (locale === 'zh-TW') return toTraditionalChinese(raw);
      return raw;
    },
    [locale]
  );

  const roleLabel = useCallback(
    (role: UserRole): string => {
      switch (role) {
        case 'admin':
          return tr('系统管理员', 'Administrator', '系統管理員');
        case 'curator':
          return tr('媒体库策展员', 'Library Curator', '媒體庫策展員');
        case 'viewer':
          return tr('访客只读', 'Read-only Viewer', '訪客唯讀');
      }
    },
    [tr]
  );

  const seriesStatusLabel = useCallback(
    (status: SeriesStatus): string => {
      switch (status) {
        case 'continuing':
          return tr('连载中', 'Continuing', '連載中');
        case 'upcoming':
          return tr('即将开播', 'Upcoming', '即將開播');
        case 'ended':
          return tr('已完结', 'Ended', '已完結');
      }
    },
    [tr]
  );

  const seriesTypeLabel = useCallback(
    (type: SeriesType): string => {
      switch (type) {
        case 'anime':
          return tr('番剧 / 动漫', 'Anime', '番劇 / 動漫');
        case 'daily':
          return tr('日播节目', 'Daily Show', '日播節目');
        default:
          return tr('标准剧集', 'Standard Series', '標準劇集');
      }
    },
    [tr]
  );

  const episodeStatusLabel = useCallback(
    (status: EpisodeStatus): string => {
      switch (status) {
        case 'downloaded':
          return tr('已入库', 'Downloaded', '已入庫');
        case 'downloading':
          return tr('下载中', 'Downloading', '下載中');
        case 'missing':
          return tr('缺失待抓', 'Missing', '缺失待抓');
        case 'upcoming':
          return tr('未开播', 'Upcoming', '未開播');
      }
    },
    [tr]
  );

  const weekdayLabels = useMemo(() => {
    if (locale === 'en-US') {
      return ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
    }
    if (locale === 'zh-TW') {
      return ['週日', '週一', '週二', '週三', '週四', '週五', '週六'];
    }
    return ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];
  }, [locale]);

  const getTimezoneOptions = useCallback(
    (currentTimezone?: string | null): SelectOptionItem[] => {
      const now = new Date();
      const opts: SelectOptionItem[] = TIMEZONE_PRESETS.map((item) => {
        const offset = getTimezoneOffsetLabel(item.value, now);
        const base =
          locale === 'en-US' ? item.enUS : locale === 'zh-TW' ? item.zhTW : item.zhCN;
        return {
          value: item.value,
          label: `${base} · ${offset}`,
        };
      });
      if (currentTimezone && currentTimezone.trim()) {
        const norm = normalizeTimezone(currentTimezone);
        if (!opts.some((o) => o.value === norm)) {
          opts.unshift({
            value: norm,
            label: `${norm} · ${getTimezoneOffsetLabel(norm, now)}`,
          });
        }
      }
      return opts;
    },
    [locale]
  );

  const getTimezoneShortLabel = useCallback(
    (timezone?: string | null): string => {
      const norm = normalizeTimezone(timezone);
      const found = TIMEZONE_PRESETS.find((t) => t.value === norm);
      if (!found) return norm;
      if (locale === 'en-US') return found.shortEnUS;
      if (locale === 'zh-TW') return found.shortZhTW;
      return found.shortZhCN;
    },
    [locale]
  );

  const value = useMemo<I18nContextValue>(
    () => ({
      locale,
      setLocale,
      tr,
      localizeText,
      roleLabel,
      seriesStatusLabel,
      seriesTypeLabel,
      episodeStatusLabel,
      weekdayLabels,
      languageOptions: LANGUAGE_OPTIONS,
      getTimezoneOptions,
      getTimezoneShortLabel,
    }),
    [
      locale,
      setLocale,
      tr,
      localizeText,
      roleLabel,
      seriesStatusLabel,
      seriesTypeLabel,
      episodeStatusLabel,
      weekdayLabels,
      getTimezoneOptions,
      getTimezoneShortLabel,
    ]
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext);
  if (!ctx) {
    throw new Error('useI18n must be used inside I18nProvider');
  }
  return ctx;
}
