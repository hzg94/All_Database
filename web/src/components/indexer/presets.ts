import type { Indexer, IndexerImplementation } from '@/types';

export interface PresetTemplate {
  id: string;
  label: string;
  subtitle: string;
  implementation: IndexerImplementation;
  protocol: 'Torrent' | 'Usenet';
  sampleName: string;
  scheme: 'http' | 'https';
  sampleHostPath: string;
  apiPath: string;
  categories: number[];
  animeCategories: number[];
  animeStandardFormatSearch: boolean;
  additionalParameters: string;
  priority: number;
  minimumSeeders: number;
  seedRatio: number;
  seedTimeMinutes: number;
  seasonPackSeedTimeMinutes: number;
  freeleechOnly: boolean;
  requiredFlags: string[];
  usenetDelayMinutes: number;
  queryLimit: number;
  grabLimit: number;
  tags: string;
}

export const buildSampleUrl = (scheme: 'http' | 'https', hostPath: string) =>
  `${scheme}://${hostPath}`;

export const REAL_PUBLIC_INDEXER_PRESETS: Array<
  Partial<Indexer> & { name: string; url: string }
> = [
  {
    id: 'idx-animetosho',
    name: 'AnimeTosho (Torznab)',
    implementation: 'Torznab',
    protocol: 'Torrent',
    url: 'https://feed.animetosho.org',
    apiPath: '/api',
    categories: [5070],
    animeCategories: [5070],
    animeStandardFormatSearch: true,
    enableRss: true,
    enableAutomaticSearch: true,
    enableInteractiveSearch: true,
    priority: 10,
    minimumSeeders: 1,
    seedRatio: 1.0,
    queryLimit: 50,
    verifySsl: true,
    timeoutSeconds: 15,
    tags: ['Torznab', '国际番剧'],
  },
  {
    id: 'idx-nyaa',
    name: 'Nyaa.si (RSS)',
    implementation: 'Nyaa',
    protocol: 'Torrent',
    url: 'https://nyaa.si/?page=rss',
    apiPath: '/',
    categories: [5030, 5040, 5070],
    animeCategories: [5070],
    animeStandardFormatSearch: true,
    enableRss: true,
    enableAutomaticSearch: true,
    enableInteractiveSearch: true,
    priority: 15,
    minimumSeeders: 2,
    seedRatio: 1.0,
    queryLimit: 50,
    verifySsl: true,
    timeoutSeconds: 15,
    tags: ['RSS', '高做种源'],
  },
  {
    id: 'idx-mikan',
    name: '蜜柑计划 Mikan',
    implementation: 'Mikan',
    protocol: 'Torrent',
    url: 'https://mikanani.me/RSS/Classic',
    apiPath: '/RSS/Classic',
    categories: [5070],
    animeCategories: [5070],
    animeStandardFormatSearch: true,
    enableRss: true,
    enableAutomaticSearch: true,
    enableInteractiveSearch: true,
    priority: 20,
    minimumSeeders: 1,
    seedRatio: 1.0,
    queryLimit: 50,
    verifySsl: true,
    timeoutSeconds: 15,
    tags: ['简繁字幕组', '番剧搜索'],
  },
  {
    id: 'idx-dmhy',
    name: '动漫花园 DMHY',
    implementation: 'DMHY',
    protocol: 'Torrent',
    url: 'https://share.dmhy.org/topics/rss/rss.xml',
    apiPath: '/topics/rss/rss.xml',
    categories: [5030, 5040, 5070],
    animeCategories: [5070],
    animeStandardFormatSearch: true,
    enableRss: true,
    enableAutomaticSearch: true,
    enableInteractiveSearch: true,
    priority: 25,
    minimumSeeders: 1,
    seedRatio: 1.0,
    queryLimit: 50,
    verifySsl: true,
    timeoutSeconds: 15,
    tags: ['BT花园', '字幕组'],
  },
  {
    id: 'idx-acgrip',
    name: 'ACG.RIP 番剧源',
    implementation: 'ACGRip',
    protocol: 'Torrent',
    url: 'https://acg.rip/.xml',
    apiPath: '/.xml',
    categories: [5070],
    animeCategories: [5070],
    animeStandardFormatSearch: true,
    enableRss: true,
    enableAutomaticSearch: true,
    enableInteractiveSearch: true,
    priority: 30,
    minimumSeeders: 1,
    seedRatio: 1.0,
    queryLimit: 50,
    verifySsl: true,
    timeoutSeconds: 15,
    tags: ['ACG', 'RSS'],
  },
];

export const INDEXER_PRESETS: PresetTemplate[] = [
  {
    id: 'eztv-tv',
    label: 'EZTV 欧美剧集源',
    subtitle: '欧美真人剧集 JSON API · 原生支持 IMDb ID 与季集做种解析',
    implementation: 'EZTV',
    protocol: 'Torrent',
    sampleName: 'EZTV 欧美剧集源',
    scheme: 'https',
    sampleHostPath: 'eztvx.to/api/get-torrents',
    apiPath: '/api/get-torrents',
    categories: [5000, 5010, 5030, 5040, 5045],
    animeCategories: [],
    animeStandardFormatSearch: false,
    additionalParameters: '',
    priority: 12,
    minimumSeeders: 2,
    seedRatio: 1.0,
    seedTimeMinutes: 720,
    seasonPackSeedTimeMinutes: 1440,
    freeleechOnly: false,
    requiredFlags: [],
    usenetDelayMinutes: 0,
    queryLimit: 50,
    grabLimit: 0,
    tags: '欧美剧集, 真人剧, JSON',
  },
  {
    id: 'yts-movie',
    label: 'YTS 高清电影源',
    subtitle: '1080p / 2160p 4K 电影 JSON API · 原生解析多清晰度磁力与做种数',
    implementation: 'YTS',
    protocol: 'Torrent',
    sampleName: 'YTS 高清电影源',
    scheme: 'https',
    sampleHostPath: 'yts.mx/api/v2/list_movies.json',
    apiPath: '/api/v2/list_movies.json',
    categories: [2000, 2040, 2045, 5040, 5045],
    animeCategories: [],
    animeStandardFormatSearch: false,
    additionalParameters: '',
    priority: 14,
    minimumSeeders: 2,
    seedRatio: 1.0,
    seedTimeMinutes: 720,
    seasonPackSeedTimeMinutes: 1440,
    freeleechOnly: false,
    requiredFlags: [],
    usenetDelayMinutes: 0,
    queryLimit: 50,
    grabLimit: 0,
    tags: '高清电影, 4K, JSON',
  },
  {
    id: 'mikan-rss',
    label: '蜜柑计划 Mikan',
    subtitle: '国内直连番剧源 · 支持中文剧名实时检索与字幕组 RSS',
    implementation: 'Mikan',
    protocol: 'Torrent',
    sampleName: '蜜柑计划 Mikan',
    scheme: 'https',
    sampleHostPath: 'mikanani.me/RSS/Classic',
    apiPath: '/RSS/Classic',
    categories: [5070],
    animeCategories: [5070],
    animeStandardFormatSearch: true,
    additionalParameters: '',
    priority: 18,
    minimumSeeders: 1,
    seedRatio: 1.0,
    seedTimeMinutes: 720,
    seasonPackSeedTimeMinutes: 1440,
    freeleechOnly: false,
    requiredFlags: [],
    usenetDelayMinutes: 0,
    queryLimit: 50,
    grabLimit: 0,
    tags: '简繁字幕组, 番剧搜索',
  },
  {
    id: 'animetosho',
    label: 'AnimeTosho (免密钥)',
    subtitle: '真实在线 Torznab 接口 · 免 API Key 直连测试与检索',
    implementation: 'Torznab',
    protocol: 'Torrent',
    sampleName: 'AnimeTosho (Torznab)',
    scheme: 'https',
    sampleHostPath: 'feed.animetosho.org',
    apiPath: '/api',
    categories: [5070],
    animeCategories: [5070],
    animeStandardFormatSearch: true,
    additionalParameters: '',
    priority: 10,
    minimumSeeders: 1,
    seedRatio: 1.0,
    seedTimeMinutes: 720,
    seasonPackSeedTimeMinutes: 1440,
    freeleechOnly: false,
    requiredFlags: [],
    usenetDelayMinutes: 0,
    queryLimit: 50,
    grabLimit: 0,
    tags: 'Torznab, 国际番剧',
  },
  {
    id: 'prowlarr-local',
    label: 'Prowlarr 本地桥接',
    subtitle: '接入本机或 NAS 已部署的 Prowlarr / Jackett 实例 (需 API Key)',
    implementation: 'Prowlarr',
    protocol: 'Torrent',
    sampleName: 'Prowlarr 本地聚合',
    scheme: 'http',
    sampleHostPath: '127.0.0.1:9696/1',
    apiPath: '/api',
    categories: [5010, 5030, 5040, 5045],
    animeCategories: [5070],
    animeStandardFormatSearch: true,
    additionalParameters: '',
    priority: 12,
    minimumSeeders: 2,
    seedRatio: 1.5,
    seedTimeMinutes: 1440,
    seasonPackSeedTimeMinutes: 4320,
    freeleechOnly: false,
    requiredFlags: [],
    usenetDelayMinutes: 0,
    queryLimit: 0,
    grabLimit: 0,
    tags: 'Prowlarr聚合',
  },
];

export const STANDARD_TV_CATEGORIES: { id: number; label: string; desc: string }[] = [
  { id: 5000, label: '5000 · TV 全部', desc: '聚合主类' },
  { id: 5010, label: '5010 · WEB-DL', desc: '流媒体直灌' },
  { id: 5020, label: '5020 · Foreign', desc: '外语/多语剧' },
  { id: 5030, label: '5030 · TV/SD', desc: '标清 480p' },
  { id: 5040, label: '5040 · TV/HD', desc: '高清 720p/1080p' },
  { id: 5045, label: '5045 · TV/UHD', desc: '4K 2160p HDR' },
  { id: 2000, label: '2000 · Movies 电影', desc: '电影主类' },
  { id: 2040, label: '2040 · Movies/HD', desc: '1080p 高清电影' },
  { id: 2045, label: '2045 · Movies/UHD', desc: '4K HDR 电影' },
  { id: 5080, label: '5080 · Documentary', desc: '纪录片影视' },
];

export const ANIME_CATEGORIES: { id: number; label: string }[] = [
  { id: 5070, label: '5070 · TV/Anime (标准番剧)' },
  { id: 100028, label: '100028 · PT 自定义动漫分区' },
  { id: 127720, label: '127720 · Prowlarr 番剧子分类' },
];

export const REQUIRED_FLAG_OPTIONS: { id: string; label: string }[] = [
  { id: 'freeleech', label: 'Freeleech (免费不计下载)' },
  { id: 'halfleech', label: 'Halfleech (50% 下载)' },
  { id: 'doubleupload', label: '2x Upload (双倍上传)' },
  { id: 'internal', label: 'Internal (官组内发)' },
  { id: 'scene', label: 'Scene (标准发布组)' },
];

export function formatDurationHint(minutes: number): string {
  if (!minutes || minutes <= 0) return '不限制（跟随下载客户端）';
  if (minutes >= 1440 && minutes % 1440 === 0) {
    return `约 ${minutes / 1440} 天 (${minutes / 60} 小时)`;
  }
  return `约 ${(minutes / 60).toFixed(1)} 小时`;
}

export function resolveIndexerDisplayUrl(
  url: string,
  apiPath?: string,
  implementation?: string
): string {
  const raw = (url || '').trim();
  if (!raw) return '';
  const impl = (implementation || '').toLowerCase();
  const lowerRaw = raw.toLowerCase();
  const isDirect =
    [
      'eztv',
      'showrss',
      'yts',
      'apibay',
      'internetarchive',
      'bangumimoe',
      'nyaa',
      'mikan',
      'dmhy',
      'acgrip',
      'rss',
      'animetosho',
    ].includes(impl) ||
    raw.includes('?') ||
    lowerRaw.endsWith('.xml') ||
    lowerRaw.endsWith('.rss') ||
    lowerRaw.endsWith('.json') ||
    lowerRaw.endsWith('.php');
  if (isDirect) {
    return raw;
  }
  const base = raw.replace(/\/+$/, '');
  let path = (apiPath || '/api').trim();
  if (!path) path = '/api';
  if (!path.startsWith('/')) path = `/${path}`;
  if (base.toLowerCase().endsWith(path.toLowerCase())) {
    return base;
  }
  return `${base}${path}`;
}
