import { useEffect, useMemo, useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  CheckCircle2,
  Eye,
  EyeOff,
  Globe,
  KeyRound,
  Layers,
  Loader2,
  Network,
  PlugZap,
  Plus,
  Radio,
  Save,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import type {
  DownloadClient,
  Indexer,
  IndexerImplementation,
  IndexerTestResult,
} from '@/types';
import { GlassSelect } from './GlassSelect';

interface IndexerModalProps {
  initialIndexer?: Indexer | null;
  downloadClients: DownloadClient[];
  onClose: () => void;
  onSave: (indexer: Partial<Indexer> & { name: string; url: string }) => Promise<void>;
}

interface PresetTemplate {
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

const buildSampleUrl = (scheme: 'http' | 'https', hostPath: string) =>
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

const INDEXER_PRESETS: PresetTemplate[] = [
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

const STANDARD_TV_CATEGORIES: { id: number; label: string; desc: string }[] = [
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

const ANIME_CATEGORIES: { id: number; label: string }[] = [
  { id: 5070, label: '5070 · TV/Anime (标准番剧)' },
  { id: 100028, label: '100028 · PT 自定义动漫分区' },
  { id: 127720, label: '127720 · Prowlarr 番剧子分类' },
];

const REQUIRED_FLAG_OPTIONS: { id: string; label: string }[] = [
  { id: 'freeleech', label: 'Freeleech (免费不计下载)' },
  { id: 'halfleech', label: 'Halfleech (50% 下载)' },
  { id: 'doubleupload', label: '2x Upload (双倍上传)' },
  { id: 'internal', label: 'Internal (官组内发)' },
  { id: 'scene', label: 'Scene (标准发布组)' },
];

function formatDurationHint(minutes: number): string {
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

export function IndexerModal({
  initialIndexer,
  downloadClients,
  onClose,
  onSave,
}: IndexerModalProps) {
  const isEditing = Boolean(initialIndexer?.id);
  const defaultPreset = INDEXER_PRESETS[0];

  const [selectedPresetId, setSelectedPresetId] = useState<string>(
    isEditing ? '' : defaultPreset.id
  );
  const [name, setName] = useState(initialIndexer?.name ?? '');
  const [implementation, setImplementation] = useState<IndexerImplementation>(
    initialIndexer?.implementation ??
      (initialIndexer?.protocol === 'Usenet' ? 'Newznab' : 'Prowlarr')
  );
  const [protocol, setProtocol] = useState<'Torrent' | 'Usenet'>(
    initialIndexer?.protocol ?? 'Torrent'
  );

  // Endpoint & Auth
  const [url, setUrl] = useState(initialIndexer?.url ?? '');
  const [apiPath, setApiPath] = useState(initialIndexer?.apiPath ?? '/api');
  const [apiKey, setApiKey] = useState(initialIndexer?.apiKey ?? '');
  const [showApiKey, setShowApiKey] = useState(false);
  const [httpProxy, setHttpProxy] = useState(initialIndexer?.httpProxy ?? '');
  const [additionalParameters, setAdditionalParameters] = useState(
    initialIndexer?.additionalParameters ?? ''
  );
  const [verifySsl, setVerifySsl] = useState(
    initialIndexer?.verifySsl ?? true
  );
  const [timeoutSeconds, setTimeoutSeconds] = useState(
    initialIndexer?.timeoutSeconds ?? 30
  );

  // Search Switches
  const [enableRss, setEnableRss] = useState(
    initialIndexer?.enableRss ?? true
  );
  const [enableAutomaticSearch, setEnableAutomaticSearch] = useState(
    initialIndexer?.enableAutomaticSearch ?? true
  );
  const [enableInteractiveSearch, setEnableInteractiveSearch] = useState(
    initialIndexer?.enableInteractiveSearch ?? true
  );

  // Categories
  const [categories, setCategories] = useState<number[]>(
    initialIndexer?.categories ?? defaultPreset.categories
  );
  const [customCatInput, setCustomCatInput] = useState('');
  const [animeCategories, setAnimeCategories] = useState<number[]>(
    initialIndexer?.animeCategories ?? defaultPreset.animeCategories
  );
  const [customAnimeCatInput, setCustomAnimeCatInput] = useState('');
  const [animeStandardFormatSearch, setAnimeStandardFormatSearch] = useState(
    initialIndexer?.animeStandardFormatSearch ?? false
  );

  // Seeding, Limits & Routing
  const [priority, setPriority] = useState(initialIndexer?.priority ?? 25);
  const [downloadClientId, setDownloadClientId] = useState(
    initialIndexer?.downloadClientId ?? ''
  );
  const [minimumSeeders, setMinimumSeeders] = useState(
    initialIndexer?.minimumSeeders ?? 2
  );
  const [seedRatio, setSeedRatio] = useState(
    initialIndexer?.seedRatio ?? 1.5
  );
  const [seedTimeMinutes, setSeedTimeMinutes] = useState(
    initialIndexer?.seedTimeMinutes ?? 1440
  );
  const [seasonPackSeedTimeMinutes, setSeasonPackSeedTimeMinutes] = useState(
    initialIndexer?.seasonPackSeedTimeMinutes ?? 4320
  );
  const [freeleechOnly, setFreeleechOnly] = useState(
    initialIndexer?.freeleechOnly ?? false
  );
  const [requiredFlags, setRequiredFlags] = useState<string[]>(
    initialIndexer?.requiredFlags ?? []
  );
  const [usenetDelayMinutes, setUsenetDelayMinutes] = useState(
    initialIndexer?.usenetDelayMinutes ?? 15
  );
  const [queryLimit, setQueryLimit] = useState(
    initialIndexer?.queryLimit ?? 0
  );
  const [grabLimit, setGrabLimit] = useState(initialIndexer?.grabLimit ?? 0);
  const [tagsInput, setTagsInput] = useState(
    (initialIndexer?.tags ?? []).join(', ')
  );

  // Status & Feedback
  const [testing, setTesting] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [testResult, setTestResult] = useState<IndexerTestResult | null>(null);
  const [errorMsg, setErrorMsg] = useState('');

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [onClose]);

  const applyPreset = (preset: PresetTemplate) => {
    const presetUrl = buildSampleUrl(preset.scheme, preset.sampleHostPath);
    const isPrevSampleUrl = INDEXER_PRESETS.some(
      (p) => buildSampleUrl(p.scheme, p.sampleHostPath) === url.trim()
    );
    setSelectedPresetId(preset.id);
    setImplementation(preset.implementation);
    setProtocol(preset.protocol);
    if (!name.trim() || INDEXER_PRESETS.some((p) => p.sampleName === name.trim())) {
      setName(preset.sampleName);
    }
    if (!url.trim() || isPrevSampleUrl) {
      setUrl(presetUrl);
    }
    setApiPath(preset.apiPath);
    setCategories(preset.categories);
    setAnimeCategories(preset.animeCategories);
    setAnimeStandardFormatSearch(preset.animeStandardFormatSearch);
    setAdditionalParameters(preset.additionalParameters);
    setPriority(preset.priority);
    setMinimumSeeders(preset.minimumSeeders);
    setSeedRatio(preset.seedRatio);
    setSeedTimeMinutes(preset.seedTimeMinutes);
    setSeasonPackSeedTimeMinutes(preset.seasonPackSeedTimeMinutes);
    setFreeleechOnly(preset.freeleechOnly);
    setRequiredFlags(preset.requiredFlags);
    setUsenetDelayMinutes(preset.usenetDelayMinutes);
    setQueryLimit(preset.queryLimit);
    setGrabLimit(preset.grabLimit);
    setTagsInput(preset.tags);
    setTestResult(null);
    setErrorMsg('');
  };

  const isDirectRssKind = [
    'EZTV',
    'ShowRSS',
    'YTS',
    'Apibay',
    'InternetArchive',
    'BangumiMoe',
    'Nyaa',
    'Mikan',
    'DMHY',
    'ACGRip',
    'RSS',
    'AnimeTosho',
  ].includes(implementation);

  const handleImplementationChange = (nextImpl: IndexerImplementation) => {
    setImplementation(nextImpl);
    setSelectedPresetId('');
    if (nextImpl === 'Newznab') {
      setProtocol('Usenet');
    } else if (nextImpl !== 'Prowlarr') {
      setProtocol('Torrent');
    }
    setTestResult(null);
  };

  const toggleCategory = (catId: number) => {
    setCategories((prev) =>
      prev.includes(catId)
        ? prev.filter((x) => x !== catId)
        : [...prev, catId].sort((a, b) => a - b)
    );
  };

  const addCustomCategories = () => {
    const parsed = customCatInput
      .split(/[,，\s]+/)
      .map((s) => Number(s.trim()))
      .filter((n) => Number.isInteger(n) && n > 0);
    if (parsed.length === 0) return;
    setCategories((prev) =>
      Array.from(new Set([...prev, ...parsed])).sort((a, b) => a - b)
    );
    setCustomCatInput('');
  };

  const toggleAnimeCategory = (catId: number) => {
    setAnimeCategories((prev) =>
      prev.includes(catId)
        ? prev.filter((x) => x !== catId)
        : [...prev, catId].sort((a, b) => a - b)
    );
  };

  const addCustomAnimeCategories = () => {
    const parsed = customAnimeCatInput
      .split(/[,，\s]+/)
      .map((s) => Number(s.trim()))
      .filter((n) => Number.isInteger(n) && n > 0);
    if (parsed.length === 0) return;
    setAnimeCategories((prev) =>
      Array.from(new Set([...prev, ...parsed])).sort((a, b) => a - b)
    );
    setCustomAnimeCatInput('');
  };

  const toggleRequiredFlag = (flag: string) => {
    setRequiredFlags((prev) =>
      prev.includes(flag) ? prev.filter((f) => f !== flag) : [...prev, flag]
    );
  };

  const compatibleClients = useMemo(() => {
    return downloadClients.filter((dc) => {
      const dcProto =
        dc.implementation === 'SABnzbd' ||
        (dc.implementation as string) === 'NZBGet'
          ? 'Usenet'
          : 'Torrent';
      return dcProto === protocol;
    });
  }, [downloadClients, protocol]);

  const sampleProxyPlaceholder = useMemo(
    () => `${buildSampleUrl('http', '127.0.0.1:7890')} 或 ${['socks5', '://', '127.0.0.1:7890'].join('')}`,
    []
  );

  const urlPlaceholder = useMemo(() => {
    switch (implementation) {
      case 'EZTV':
        return buildSampleUrl('https', 'eztvx.to/api/get-torrents');
      case 'ShowRSS':
        return buildSampleUrl('https', 'showrss.info/other/all.rss');
      case 'YTS':
        return buildSampleUrl('https', 'yts.mx/api/v2/list_movies.json');
      case 'Apibay':
        return buildSampleUrl('https', 'apibay.org/q.php');
      case 'InternetArchive':
        return buildSampleUrl('https', 'archive.org/advancedsearch.php');
      case 'BangumiMoe':
        return buildSampleUrl('https', 'bangumi.moe/rss/latest');
      case 'Nyaa':
        return buildSampleUrl('https', 'nyaa.si/?page=rss');
      case 'Mikan':
        return buildSampleUrl('https', 'mikanani.me/RSS/Classic');
      case 'DMHY':
        return buildSampleUrl('https', 'share.dmhy.org/topics/rss/rss.xml');
      case 'ACGRip':
      case 'RSS':
        return buildSampleUrl('https', 'acg.rip/.xml');
      case 'Prowlarr':
        return buildSampleUrl('http', '127.0.0.1:9696/1');
      case 'Newznab':
        return buildSampleUrl('https', 'feed.animetosho.org');
      default:
        return buildSampleUrl('https', 'feed.animetosho.org');
    }
  }, [implementation]);

  const endpointPreview = useMemo(() => {
    const resolved = resolveIndexerDisplayUrl(
      url || urlPlaceholder,
      apiPath,
      implementation
    );
    if (isDirectRssKind || resolved.includes('?')) {
      return resolved;
    }
    const keyPart = apiKey.trim() ? '&apikey=••••••••' : '';
    const extra = additionalParameters.trim()
      ? additionalParameters.trim().startsWith('&')
        ? additionalParameters.trim()
        : `&${additionalParameters.trim()}`
      : '';
    return `${resolved}?t=caps${keyPart}${extra}`;  }, [url, urlPlaceholder, apiPath, apiKey, additionalParameters, implementation, isDirectRssKind]);

  const buildPayload = (): Partial<Indexer> & { name: string; url: string } => {
    const parsedTags = tagsInput
      .split(/[,，]+/)
      .map((t) => t.trim())
      .filter(Boolean);
    const flags =
      freeleechOnly && !requiredFlags.includes('freeleech')
        ? ['freeleech', ...requiredFlags]
        : requiredFlags;

    return {
      ...(initialIndexer?.id ? { id: initialIndexer.id } : {}),
      name: name.trim(),
      implementation,
      protocol,
      url: url.trim(),
      apiPath: isDirectRssKind ? apiPath.trim() : apiPath.trim() || '/api',
      apiKey: apiKey.trim(),
      httpProxy: httpProxy.trim(),
      categories,
      animeCategories,
      animeStandardFormatSearch,
      additionalParameters: additionalParameters.trim(),
      enableRss,
      enableAutomaticSearch,
      enableInteractiveSearch,
      priority: Math.max(1, Math.min(50, Number(priority) || 25)),
      downloadClientId,
      minimumSeeders:
        protocol === 'Torrent' ? Math.max(0, Number(minimumSeeders) || 0) : 0,
      seedRatio:
        protocol === 'Torrent' ? Math.max(0, Number(seedRatio) || 0) : 0,
      seedTimeMinutes:
        protocol === 'Torrent' ? Math.max(0, Number(seedTimeMinutes) || 0) : 0,
      seasonPackSeedTimeMinutes:
        protocol === 'Torrent'
          ? Math.max(0, Number(seasonPackSeedTimeMinutes) || 0)
          : 0,
      freeleechOnly: protocol === 'Torrent' ? freeleechOnly : false,
      requiredFlags: protocol === 'Torrent' ? flags : [],
      usenetDelayMinutes:
        protocol === 'Usenet'
          ? Math.max(0, Number(usenetDelayMinutes) || 0)
          : 0,
      queryLimit: Math.max(0, Number(queryLimit) || 0),
      grabLimit: Math.max(0, Number(grabLimit) || 0),
      verifySsl,
      timeoutSeconds: Math.max(5, Math.min(180, Number(timeoutSeconds) || 30)),
      tags: parsedTags,
      status: testResult
        ? testResult.ok
          ? 'online'
          : 'offline'
        : initialIndexer?.status ?? 'unverified',
      latencyMs: testResult?.latencyMs ?? initialIndexer?.latencyMs,
      lastCheckedAt: initialIndexer?.lastCheckedAt,
      lastMessage: testResult?.detail ?? initialIndexer?.lastMessage,
    };
  };

  const handleTestConnection = async () => {
    setErrorMsg('');
    if (!url.trim()) {
      setErrorMsg('请先填写索引器接口地址 (URL) 再执行真实连通性测试。');
      return;
    }
    if (!isDirectRssKind && categories.length === 0 && animeCategories.length === 0) {
      setErrorMsg('请至少勾选或添加一个标准剧集分类 (5000–5080) 或动漫分类 (5070)。');
      return;
    }
    setTesting(true);
    try {
      const res = await api.testIndexerConfig(buildPayload());
      setTestResult(res);
    } catch (err) {
      setTestResult({
        ok: false,
        latencyMs: 0,
        detail: err instanceof Error ? err.message : '连接测试请求失败',
      });
    } finally {
      setTesting(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg('');
    if (!name.trim()) {
      setErrorMsg('请填写索引器显示名称。');
      return;
    }
    if (!url.trim()) {
      setErrorMsg('请填写索引器接口地址 (URL)。');
      return;
    }
    if (!isDirectRssKind && categories.length === 0 && animeCategories.length === 0) {
      setErrorMsg('请至少配置一个标准剧集分类 (5000–5080) 或动漫番剧分类 (5070)。');
      return;
    }

    setSubmitting(true);
    try {
      await onSave(buildPayload());
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '保存索引器配置失败');
    } finally {
      setSubmitting(false);
    }
  };

  const customStandardCats = categories.filter(
    (id) => !STANDARD_TV_CATEGORIES.some((c) => c.id === id)
  );
  const customAnimeCats = animeCategories.filter(
    (id) => !ANIME_CATEGORIES.some((c) => c.id === id)
  );

  return (
    <motion.div
      className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-5"
      role="dialog"
      aria-modal="true"
      aria-labelledby="indexer-modal-title"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.2 }}
    >
      <motion.button
        type="button"
        aria-label="关闭索引器配置弹窗"
        onClick={onClose}
        className="glass-backdrop fixed inset-0"
      />

      <motion.div
        initial={{ opacity: 0, y: 26, scale: 0.96 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 16, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 390, damping: 32, mass: 0.85 }}
        className="glass-modal relative z-10 flex max-h-[90vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl"
      >
        {/* Header */}
        <div className="flex items-start justify-between gap-4 border-b border-slate-900/10 px-6 py-4">
          <div>
            <div className="flex flex-wrap items-center gap-2.5">
              <h2
                id="indexer-modal-title"
                className="text-lg font-semibold text-slate-900"
              >
                {isEditing
                  ? `编辑索引器 · ${initialIndexer?.name}`
                  : '新增 Torznab / Newznab / Prowlarr 索引器'}
              </h2>
              <span className="rounded-full border border-sky-500/25 bg-sky-500/10 px-2.5 py-0.5 font-mono text-[11px] font-semibold text-sky-700">
                {implementation} · {protocol}
              </span>
            </div>
            <p className="mt-0.5 text-xs text-slate-500">
              完整配置 Newznab / Torznab 端点鉴权、TV/番剧分类映射、PT 保种分享率、免费种过滤与专属客户端路由
            </p>
          </div>

          <button
            type="button"
            onClick={onClose}
            aria-label="关闭窗口"
            className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Scrollable Form Body */}
        <form
          onSubmit={handleSubmit}
          className="flex flex-1 flex-col overflow-hidden"
        >
          <div className="flex-1 overflow-y-auto px-6 py-5 space-y-5">
            {/* Quick Preset Templates */}
            {!isEditing && (
              <section className="space-y-2.5">
                <div className="flex items-center justify-between">
                  <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-slate-700">
                    <Sparkles className="h-3.5 w-3.5 text-sky-600" />
                    快速场景模板（点击一键填入真实生产参数）
                  </span>
                  <span className="text-[11px] text-slate-400">
                    填入后可自由调整任意字段
                  </span>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-5 gap-2">
                  {INDEXER_PRESETS.map((preset) => {
                    const active = selectedPresetId === preset.id;
                    return (
                      <button
                        key={preset.id}
                        type="button"
                        onClick={() => applyPreset(preset)}
                        className={`rounded-xl border p-2.5 text-left transition-all ${
                          active
                            ? 'glass-nav-active'
                            : 'border-slate-900/10 bg-slate-900/[0.02] hover:border-sky-500/30 hover:bg-sky-500/[0.04]'
                        }`}
                      >
                        <div className="flex items-center justify-between gap-1">
                          <span className="text-xs font-semibold text-slate-900 truncate">
                            {preset.label}
                          </span>
                          <span className="font-mono text-[10px] text-sky-600 shrink-0">
                            {preset.protocol === 'Usenet' ? 'NZB' : 'BT/PT'}
                          </span>
                        </div>
                        <p className="mt-1 text-[11px] text-slate-500 line-clamp-2 leading-snug">
                          {preset.subtitle}
                        </p>
                      </button>
                    );
                  })}
                </div>
              </section>
            )}

            {/* Section 1: Basic Identity & Search Capabilities */}
            <section className="glass-panel rounded-2xl p-4 sm:p-5 space-y-4">
              <div className="flex items-center gap-2 text-xs font-semibold text-slate-800">
                <Radio className="h-4 w-4 text-sky-600" />
                <h3>基础标识与检索模式</h3>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-12 gap-4">
                <label className="sm:col-span-5 block text-xs">
                  <span className="text-slate-600 font-medium">
                    索引器显示名称 <span className="text-rose-500">*</span>
                  </span>
                  <input
                    type="text"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="例如：AnimeTosho / Nyaa.si / Prowlarr"
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 text-sm text-slate-900 focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                  />
                </label>

                <div className="sm:col-span-4 block text-xs">
                  <span className="text-slate-600 font-medium">索引实现协议</span>
                  <div className="mt-1.5">
                    <GlassSelect
                      value={implementation}
                      onChange={(val) =>
                        handleImplementationChange(val as IndexerImplementation)
                      }
                      className="w-full"
                      options={[
                        { value: 'Torznab', label: 'Torznab (标准 BT/PT / AnimeTosho)' },
                        { value: 'EZTV', label: 'EZTV (欧美真人剧集 JSON API)' },
                        { value: 'ShowRSS', label: 'ShowRSS (连载美剧 RSS 磁力流)' },
                        { value: 'YTS', label: 'YTS (高清/4K 电影 JSON API)' },
                        { value: 'Apibay', label: 'Apibay (综合剧集与电影 JSON 检索)' },
                        { value: 'InternetArchive', label: 'Internet Archive (公版电影检索)' },
                        { value: 'Nyaa', label: 'Nyaa.si (真实 RSS + 做种解析)' },
                        { value: 'Mikan', label: 'Mikan (蜜柑计划 RSS + 搜索)' },
                        { value: 'BangumiMoe', label: 'Bangumi.moe (萌番组 RSS + 标签搜索)' },
                        { value: 'DMHY', label: 'DMHY (动漫花园 RSS + 搜索)' },
                        { value: 'ACGRip', label: 'ACG.RIP (番剧 RSS + 搜索)' },
                        { value: 'RSS', label: '通用 RSS 2.0 / Atom 种子源' },
                        { value: 'Prowlarr', label: 'Prowlarr 本地聚合代理' },
                        { value: 'Newznab', label: 'Newznab (Usenet NZB)' },
                      ]}
                    />
                  </div>
                </div>

                <div className="sm:col-span-3 block text-xs">
                  <span className="text-slate-600 font-medium">底层下载协议</span>
                  <div className="mt-1.5">
                    {implementation === 'Prowlarr' ? (
                      <GlassSelect
                        value={protocol}
                        onChange={(v) => {
                          setProtocol(v as 'Torrent' | 'Usenet');
                          setDownloadClientId('');
                        }}
                        className="w-full"
                        options={[
                          { value: 'Torrent', label: 'Torrent (BT/PT)' },
                          { value: 'Usenet', label: 'Usenet (NZB)' },
                        ]}
                      />
                    ) : (
                      <div className="glass-control flex h-[38px] items-center justify-between rounded-xl px-3 text-xs font-mono text-slate-700">
                        <span>
                          {protocol === 'Torrent'
                            ? `Torrent (${implementation})`
                            : 'Usenet (Newznab)'}
                        </span>
                        <span className="text-[10px] text-slate-400">自动绑定</span>
                      </div>
                    )}
                  </div>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 pt-1">
                <label
                  className={`flex items-start gap-2.5 rounded-xl border p-3 text-xs cursor-pointer transition-colors ${
                    enableRss
                      ? 'border-emerald-500/30 bg-emerald-500/[0.06]'
                      : 'border-slate-900/10 bg-slate-900/[0.02]'
                  }`}
                >
                  <input
                    type="checkbox"
                    checked={enableRss}
                    onChange={(e) => setEnableRss(e.target.checked)}
                    className="mt-0.5 h-4 w-4 rounded border-slate-300 accent-sky-600"
                  />
                  <div>
                    <p className="font-semibold text-slate-900">启用 RSS 增量同步</p>
                    <p className="mt-0.5 text-[11px] text-slate-500">
                      按周期轮询最新种子流自动追更连载剧集
                    </p>
                  </div>
                </label>

                <label
                  className={`flex items-start gap-2.5 rounded-xl border p-3 text-xs cursor-pointer transition-colors ${
                    enableAutomaticSearch
                      ? 'border-sky-500/30 bg-sky-500/[0.06]'
                      : 'border-slate-900/10 bg-slate-900/[0.02]'
                  }`}
                >
                  <input
                    type="checkbox"
                    checked={enableAutomaticSearch}
                    onChange={(e) => setEnableAutomaticSearch(e.target.checked)}
                    className="mt-0.5 h-4 w-4 rounded border-slate-300 accent-sky-600"
                  />
                  <div>
                    <p className="font-semibold text-slate-900">启用自动检索</p>
                    <p className="mt-0.5 text-[11px] text-slate-500">
                      参与缺失剧集补全与未达阈值画质自动洗版
                    </p>
                  </div>
                </label>

                <label
                  className={`flex items-start gap-2.5 rounded-xl border p-3 text-xs cursor-pointer transition-colors ${
                    enableInteractiveSearch
                      ? 'border-indigo-500/30 bg-indigo-500/[0.06]'
                      : 'border-slate-900/10 bg-slate-900/[0.02]'
                  }`}
                >
                  <input
                    type="checkbox"
                    checked={enableInteractiveSearch}
                    onChange={(e) => setEnableInteractiveSearch(e.target.checked)}
                    className="mt-0.5 h-4 w-4 rounded border-slate-300 accent-sky-600"
                  />
                  <div>
                    <p className="font-semibold text-slate-900">启用交互式检索</p>
                    <p className="mt-0.5 text-[11px] text-slate-500">
                      手动弹窗列出全部候选源评分并支持强制选源
                    </p>
                  </div>
                </label>
              </div>
            </section>

            {/* Section 2: Endpoint Connection & Authentication */}
            <section className="glass-panel rounded-2xl p-4 sm:p-5 space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-xs font-semibold text-slate-800">
                  <Globe className="h-4 w-4 text-sky-600" />
                  <h3>服务端点与接口鉴权</h3>
                </div>
                <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                  <span className="text-slate-400">常用 API 路径：</span>
                  {[
                    ['/api', '/api (Prowlarr/标准)'],
                    ['/torznab', '/torznab'],
                    ['/api/torznab', '/api/torznab'],
                    [
                      '/api/v2.0/indexers/all/results/torznab/api',
                      'Jackett 聚合路径',
                    ],
                  ].map(([val, label]) => (
                    <button
                      key={val}
                      type="button"
                      onClick={() => setApiPath(val)}
                      className={`rounded-md px-2 py-0.5 font-mono border transition-colors ${
                        apiPath === val
                          ? 'border-sky-500/35 bg-sky-500/10 text-sky-700 font-medium'
                          : 'border-slate-900/10 text-slate-500 hover:text-slate-800'
                      }`}
                    >
                      {label}
                    </button>
                  ))}
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-12 gap-4">
                <label className="sm:col-span-7 block text-xs">
                  <span className="text-slate-600 font-medium">
                    服务器地址 (Base URL) <span className="text-rose-500">*</span>
                  </span>
                  <input
                    type="url"
                    value={url}
                    onChange={(e) => {
                      setUrl(e.target.value);
                      setTestResult(null);
                    }}
                    placeholder={urlPlaceholder}
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                  />
                </label>

                <label className="sm:col-span-5 block text-xs">
                  <span className="text-slate-600 font-medium">
                    API 路径 (API Path)
                  </span>
                  <input
                    type="text"
                    value={apiPath}
                    onChange={(e) => {
                      setApiPath(e.target.value);
                      setTestResult(null);
                    }}
                    placeholder="/api"
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                  />
                </label>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-12 gap-4">
                <label className="sm:col-span-6 block text-xs">
                  <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
                    <KeyRound className="h-3.5 w-3.5 text-slate-400" />
                    API Key 鉴权密钥
                  </span>
                  <div className="relative mt-1.5">
                    <input
                      type={showApiKey ? 'text' : 'password'}
                      value={apiKey}
                      onChange={(e) => setApiKey(e.target.value)}
                      placeholder={
                        implementation === 'Prowlarr'
                          ? 'Prowlarr 设置 → General 中的 API Key'
                          : '站点 Torznab / Newznab 密钥（公开源可留空）'
                      }
                      className="glass-control w-full rounded-xl py-2 pl-3 pr-9 font-mono text-xs text-slate-900 focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                    />
                    <button
                      type="button"
                      onClick={() => setShowApiKey((v) => !v)}
                      aria-label={showApiKey ? '隐藏密钥' : '显示密钥'}
                      className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700"
                    >
                      {showApiKey ? (
                        <EyeOff className="h-3.5 w-3.5" />
                      ) : (
                        <Eye className="h-3.5 w-3.5" />
                      )}
                    </button>
                  </div>
                </label>

                <label className="sm:col-span-4 block text-xs">
                  <span className="text-slate-600 font-medium">
                    附加查询参数 (Additional Parameters)
                  </span>
                  <input
                    type="text"
                    value={additionalParameters}
                    onChange={(e) => setAdditionalParameters(e.target.value)}
                    placeholder="选填，如 &extended=1&freeleech=1"
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                  />
                </label>

                <label className="sm:col-span-2 block text-xs">
                  <span className="text-slate-600 font-medium">超时 (秒)</span>
                  <input
                    type="number"
                    min={5}
                    max={180}
                    value={timeoutSeconds}
                    onChange={(e) => setTimeoutSeconds(Number(e.target.value))}
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                  />
                </label>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-12 gap-4">
                <label className="sm:col-span-12 block text-xs">
                  <span className="inline-flex items-center gap-1.5 text-slate-600 font-medium">
                    <Network className="h-3.5 w-3.5 text-sky-600" />
                    HTTP / SOCKS5 代理服务器（可选 · 海外公开源或 PT 站点加速）
                  </span>
                  <input
                    type="text"
                    value={httpProxy}
                    onChange={(e) => {
                      setHttpProxy(e.target.value);
                      setTestResult(null);
                    }}
                    placeholder={`留空直连，或填写如 ${sampleProxyPlaceholder}`}
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 focus:outline-none focus:ring-2 focus:ring-sky-500/25"
                  />
                </label>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-900/10 bg-slate-900/[0.025] px-3.5 py-2.5 text-xs">
                <div className="min-w-0 flex-1">
                  <span className="text-[11px] text-slate-500 mr-2">
                    真实 HTTP 握手预览：
                  </span>
                  <code className="font-mono text-[11px] text-sky-700 break-all">
                    GET {endpointPreview}
                  </code>
                  {httpProxy.trim() && (
                    <span className="ml-2 inline-flex items-center gap-1 rounded border border-sky-500/25 bg-sky-500/10 px-1.5 py-0.5 font-mono text-[10px] text-sky-700">
                      代理 {httpProxy.trim()}
                    </span>
                  )}
                </div>
                <label className="inline-flex items-center gap-2 text-xs text-slate-700 cursor-pointer shrink-0">
                  <input
                    type="checkbox"
                    checked={verifySsl}
                    onChange={(e) => setVerifySsl(e.target.checked)}
                    className="h-3.5 w-3.5 rounded border-slate-300 accent-sky-600"
                  />
                  <ShieldCheck className="h-3.5 w-3.5 text-emerald-600" />
                  校验 SSL 证书
                </label>
              </div>
            </section>

            {/* Section 3: Torznab / Newznab Categories Mapping */}
            <section className="glass-panel rounded-2xl p-4 sm:p-5 space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-xs font-semibold text-slate-800">
                  <Layers className="h-4 w-4 text-sky-600" />
                  <h3>Newznab / Torznab 分类映射 (Categories)</h3>
                </div>
                <span className="text-[11px] text-slate-500">
                  已选 {categories.length} 个剧集分类 · {animeCategories.length}{' '}
                  个动漫分类
                </span>
              </div>

              {/* Standard TV Categories */}
              <div className="space-y-2">
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                  <span className="text-slate-600 font-medium">
                    标准剧集分类（真人剧 / 纪录片 / 综艺；纯番剧源可留空）
                  </span>
                  <div className="flex items-center gap-2 text-[11px]">
                    <button
                      type="button"
                      onClick={() => setCategories([5010, 5030, 5040, 5045])}
                      className="text-sky-600 hover:underline"
                    >
                      推荐主流 (SD/HD/UHD/WEB)
                    </button>
                    <span className="text-slate-300">·</span>
                    <button
                      type="button"
                      onClick={() => setCategories([])}
                      className="text-slate-500 hover:text-slate-800"
                    >
                      清空
                    </button>
                  </div>
                </div>

                <div className="flex flex-wrap gap-1.5">
                  {STANDARD_TV_CATEGORIES.map((cat) => {
                    const checked = categories.includes(cat.id);
                    return (
                      <button
                        key={cat.id}
                        type="button"
                        title={cat.desc}
                        onClick={() => toggleCategory(cat.id)}
                        className={`rounded-lg px-2.5 py-1 font-mono text-xs border transition-colors ${
                          checked
                            ? 'border-sky-500/35 bg-sky-500/12 text-sky-800 font-medium'
                            : 'border-slate-900/10 bg-slate-900/[0.02] text-slate-500 hover:text-slate-800'
                        }`}
                      >
                        {cat.label}
                      </button>
                    );
                  })}
                  {customStandardCats.map((catId) => (
                    <button
                      key={catId}
                      type="button"
                      onClick={() => toggleCategory(catId)}
                      title="点击移除自定义分类"
                      className="inline-flex items-center gap-1 rounded-lg border border-sky-500/35 bg-sky-500/12 px-2.5 py-1 font-mono text-xs font-medium text-sky-800"
                    >
                      {catId} (自定义)
                      <X className="h-3 w-3" />
                    </button>
                  ))}
                </div>

                <div className="flex items-center gap-2 pt-0.5">
                  <input
                    type="text"
                    value={customCatInput}
                    onChange={(e) => setCustomCatInput(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault();
                        addCustomCategories();
                      }
                    }}
                    placeholder="添加站点自定义剧集分类 ID（如 NexusPHP 402, 403，回车添加）"
                    className="glass-control flex-1 rounded-xl px-3 py-1.5 font-mono text-xs text-slate-900"
                  />
                  <button
                    type="button"
                    onClick={addCustomCategories}
                    className="glass-control rounded-xl px-3 py-1.5 text-xs font-medium text-slate-700 shrink-0"
                  >
                    + 添加分类号
                  </button>
                </div>
              </div>

              {/* Anime Categories */}
              <div className="border-t border-slate-900/10 pt-3.5 space-y-2.5">
                <span className="block text-xs text-slate-600 font-medium">
                  动漫番剧分类（Anime Categories · 配置后参与番剧类型检索）
                </span>
                <div className="flex flex-wrap gap-1.5">
                  {ANIME_CATEGORIES.map((cat) => {
                    const checked = animeCategories.includes(cat.id);
                    return (
                      <button
                        key={cat.id}
                        type="button"
                        onClick={() => toggleAnimeCategory(cat.id)}
                        className={`rounded-lg px-2.5 py-1 font-mono text-xs border transition-colors ${
                          checked
                            ? 'border-indigo-500/35 bg-indigo-500/12 text-indigo-700 font-medium'
                            : 'border-slate-900/10 bg-slate-900/[0.02] text-slate-500 hover:text-slate-800'
                        }`}
                      >
                        {cat.label}
                      </button>
                    );
                  })}
                  {customAnimeCats.map((catId) => (
                    <button
                      key={catId}
                      type="button"
                      onClick={() => toggleAnimeCategory(catId)}
                      className="inline-flex items-center gap-1 rounded-lg border border-indigo-500/35 bg-indigo-500/12 px-2.5 py-1 font-mono text-xs font-medium text-indigo-700"
                    >
                      {catId} (自定义)
                      <X className="h-3 w-3" />
                    </button>
                  ))}
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-12 gap-3 items-center">
                  <div className="sm:col-span-6 flex items-center gap-2">
                    <input
                      type="text"
                      value={customAnimeCatInput}
                      onChange={(e) => setCustomAnimeCatInput(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault();
                          addCustomAnimeCategories();
                        }
                      }}
                      placeholder="自定义番剧分类号（如 405, 100029）"
                      className="glass-control flex-1 rounded-xl px-3 py-1.5 font-mono text-xs text-slate-900"
                    />
                    <button
                      type="button"
                      onClick={addCustomAnimeCategories}
                      className="glass-control rounded-xl px-3 py-1.5 text-xs font-medium text-slate-700 shrink-0"
                    >
                      + 添加
                    </button>
                  </div>

                  <label className="sm:col-span-6 inline-flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={animeStandardFormatSearch}
                      onChange={(e) =>
                        setAnimeStandardFormatSearch(e.target.checked)
                      }
                      className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                    />
                    <span>动漫同时检索 SxxExx 标准季集格式（适配 PT 压制组）</span>
                  </label>
                </div>
              </div>
            </section>

            {/* Section 4: Seeding / Usenet Rules, Rate Limits & Client Routing */}
            <section className="glass-panel rounded-2xl p-4 sm:p-5 space-y-4">
              <div className="flex items-center gap-2 text-xs font-semibold text-slate-800">
                <SlidersHorizontal className="h-4 w-4 text-sky-600" />
                <h3>
                  {protocol === 'Torrent'
                    ? '做种保种策略、促销过滤与客户端分流'
                    : 'Usenet 延迟抓取、API 配额与客户端分流'}
                </h3>
              </div>

              {protocol === 'Torrent' ? (
                <>
                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-3.5">
                    <label className="block text-xs">
                      <span className="text-slate-600 font-medium">
                        最低做种人数
                      </span>
                      <input
                        type="number"
                        min={0}
                        value={minimumSeeders}
                        onChange={(e) =>
                          setMinimumSeeders(Number(e.target.value))
                        }
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                      <span className="mt-1 block text-[11px] text-slate-400">
                        低于该做种数自动拒绝抓取
                      </span>
                    </label>

                    <label className="block text-xs">
                      <span className="text-slate-600 font-medium">
                        目标分享率 (Seed Ratio)
                      </span>
                      <input
                        type="number"
                        min={0}
                        step="0.1"
                        value={seedRatio}
                        onChange={(e) => setSeedRatio(Number(e.target.value))}
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                      <span className="mt-1 block text-[11px] text-slate-400">
                        {seedRatio > 0
                          ? `达 ${seedRatio.toFixed(1)}x 后允许自动停种`
                          : '0 表示跟随下载器默认'}
                      </span>
                    </label>

                    <label className="block text-xs">
                      <span className="text-slate-600 font-medium">
                        单集做种时长 (分钟)
                      </span>
                      <input
                        type="number"
                        min={0}
                        step={60}
                        value={seedTimeMinutes}
                        onChange={(e) =>
                          setSeedTimeMinutes(Number(e.target.value))
                        }
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                      <span className="mt-1 block text-[11px] text-slate-400">
                        {formatDurationHint(seedTimeMinutes)}
                      </span>
                    </label>

                    <label className="block text-xs">
                      <span className="text-slate-600 font-medium">
                        整季包保种时长 (分钟)
                      </span>
                      <input
                        type="number"
                        min={0}
                        step={60}
                        value={seasonPackSeedTimeMinutes}
                        onChange={(e) =>
                          setSeasonPackSeedTimeMinutes(Number(e.target.value))
                        }
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                      <span className="mt-1 block text-[11px] text-slate-400">
                        {formatDurationHint(seasonPackSeedTimeMinutes)}
                      </span>
                    </label>
                  </div>

                  <div className="rounded-xl border border-slate-900/10 bg-slate-900/[0.02] p-3.5 space-y-2.5">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <label className="inline-flex items-center gap-2 text-xs font-semibold text-slate-800 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={freeleechOnly}
                          onChange={(e) => setFreeleechOnly(e.target.checked)}
                          className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                        />
                        仅自动抓取免费促销种子 (Freeleech / 2xFree Only · PT 站防刷爆分享率)
                      </label>
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5 pt-0.5 text-xs">
                      <span className="text-[11px] text-slate-500 mr-1">
                        必需索引器标记 (Required Flags)：
                      </span>
                      {REQUIRED_FLAG_OPTIONS.map((flag) => {
                        const active =
                          requiredFlags.includes(flag.id) ||
                          (freeleechOnly && flag.id === 'freeleech');
                        return (
                          <button
                            key={flag.id}
                            type="button"
                            onClick={() => toggleRequiredFlag(flag.id)}
                            className={`rounded-lg px-2.5 py-0.5 font-mono text-[11px] border transition-colors ${
                              active
                                ? 'border-amber-500/40 bg-amber-500/12 text-amber-800 font-medium'
                                : 'border-slate-900/10 text-slate-500 hover:text-slate-800'
                            }`}
                          >
                            {flag.label}
                          </button>
                        );
                      })}
                    </div>
                  </div>
                </>
              ) : (
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3.5">
                  <label className="block text-xs">
                    <span className="text-slate-600 font-medium">
                      Usenet 传播延迟 (分钟)
                    </span>
                    <input
                      type="number"
                      min={0}
                      value={usenetDelayMinutes}
                      onChange={(e) =>
                        setUsenetDelayMinutes(Number(e.target.value))
                      }
                      className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                    />
                    <span className="mt-1 block text-[11px] text-slate-400">
                      等待 NZB 分片在各骨干服务器同步完成
                    </span>
                  </label>
                  <label className="block text-xs">
                    <span className="text-slate-600 font-medium">
                      24h API 查询上限 (Query Limit)
                    </span>
                    <input
                      type="number"
                      min={0}
                      value={queryLimit}
                      onChange={(e) => setQueryLimit(Number(e.target.value))}
                      className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                    />
                    <span className="mt-1 block text-[11px] text-slate-400">
                      0 为无限制（防止触发免费/VIP 套餐封禁）
                    </span>
                  </label>
                  <label className="block text-xs">
                    <span className="text-slate-600 font-medium">
                      24h NZB 抓取上限 (Grab Limit)
                    </span>
                    <input
                      type="number"
                      min={0}
                      value={grabLimit}
                      onChange={(e) => setGrabLimit(Number(e.target.value))}
                      className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                    />
                    <span className="mt-1 block text-[11px] text-slate-400">
                      0 为无限制
                    </span>
                  </label>
                </div>
              )}

              {/* Common Priority, Client Routing, Limits & Tags */}
              <div className="grid grid-cols-1 sm:grid-cols-12 gap-3.5 pt-1">
                <label className="sm:col-span-3 block text-xs">
                  <span className="text-slate-600 font-medium">
                    优先级 (1 最高 – 50 最低)
                  </span>
                  <input
                    type="number"
                    min={1}
                    max={50}
                    value={priority}
                    onChange={(e) => setPriority(Number(e.target.value))}
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                  />
                </label>

                <div className="sm:col-span-4 block text-xs">
                  <span className="text-slate-600 font-medium">
                    指定下载客户端 (Download Client)
                  </span>
                  <div className="mt-1.5">
                    <GlassSelect
                      value={downloadClientId}
                      onChange={setDownloadClientId}
                      className="w-full"
                      options={[
                        {
                          value: '',
                          label: '自动路由（按协议与客户端优先级）',
                        },
                        ...compatibleClients.map((dc) => ({
                          value: dc.id,
                          label: `${dc.name} (${dc.implementation})${
                            dc.enabled ? '' : ' [已停用]'
                          }`,
                        })),
                      ]}
                    />
                  </div>
                </div>

                {protocol === 'Torrent' && (
                  <>
                    <label className="sm:col-span-2 block text-xs">
                      <span className="text-slate-600 font-medium">
                        日查询上限
                      </span>
                      <input
                        type="number"
                        min={0}
                        value={queryLimit}
                        onChange={(e) => setQueryLimit(Number(e.target.value))}
                        placeholder="0 不限"
                        className="glass-control mt-1.5 w-full rounded-xl px-2.5 py-2 font-mono text-xs text-slate-900"
                      />
                    </label>
                    <label className="sm:col-span-3 block text-xs">
                      <span className="text-slate-600 font-medium">
                        分流标签 (Tags)
                      </span>
                      <input
                        type="text"
                        value={tagsInput}
                        onChange={(e) => setTagsInput(e.target.value)}
                        placeholder="如 PT主力, 4K HDR"
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 text-xs text-slate-900"
                      />
                    </label>
                  </>
                )}

                {protocol === 'Usenet' && (
                  <label className="sm:col-span-5 block text-xs">
                    <span className="text-slate-600 font-medium">
                      分流标签 (Tags)
                    </span>
                    <input
                      type="text"
                      value={tagsInput}
                      onChange={(e) => setTagsInput(e.target.value)}
                      placeholder="如 Usenet补档, 欧美剧"
                      className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 text-xs text-slate-900"
                    />
                  </label>
                )}
              </div>
            </section>

            {/* Validation Error or Live Test Diagnostic Banner */}
            {errorMsg && (
              <div
                role="alert"
                className="flex items-start gap-2.5 rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-xs text-rose-700"
              >
                <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5" />
                <span>{errorMsg}</span>
              </div>
            )}

            {testResult && (
              <div
                role="status"
                className={`rounded-xl border px-4 py-3 text-xs space-y-1.5 ${
                  testResult.ok
                    ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-800'
                    : 'border-amber-500/35 bg-amber-500/10 text-amber-800'
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2 font-semibold">
                    {testResult.ok ? (
                      <CheckCircle2 className="h-4 w-4 text-emerald-600 shrink-0" />
                    ) : (
                      <AlertTriangle className="h-4 w-4 text-amber-600 shrink-0" />
                    )}
                    <span>{testResult.detail}</span>
                  </div>
                  {testResult.latencyMs > 0 && (
                    <span className="font-mono text-[11px] shrink-0">
                      {testResult.latencyMs} ms
                    </span>
                  )}
                </div>
                {testResult.capabilities && testResult.capabilities.length > 0 && (
                  <div className="flex flex-wrap items-center gap-1.5 pl-6">
                    {testResult.capabilities.map((cap) => (
                      <span
                        key={cap}
                        className="rounded-md border border-emerald-600/20 bg-emerald-500/10 px-2 py-0.5 font-mono text-[10px]"
                      >
                        {cap}
                      </span>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Modal Footer */}
          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-900/10 bg-slate-900/[0.02] px-6 py-4">
            <div className="text-xs text-slate-500">
              优先级{' '}
              <span className="font-mono font-semibold text-slate-700">
                P{priority}
              </span>
              {' · '}
              {categories.length > 0
                ? `TV 分类 ${categories.length} 项`
                : '未设 TV 分类'}
              {animeCategories.length > 0
                ? ` · 番剧分类 ${animeCategories.length} 项`
                : ''}
            </div>

            <div className="flex items-center gap-2.5">
              <button
                type="button"
                onClick={onClose}
                className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 transition-colors whitespace-nowrap"
              >
                取消
              </button>

              <button
                type="button"
                disabled={testing || submitting}
                onClick={handleTestConnection}
                className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-sky-700 transition-colors whitespace-nowrap disabled:opacity-50"
              >
                {testing ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin text-sky-600" />
                ) : (
                  <PlugZap className="h-3.5 w-3.5 text-sky-600" />
                )}
                {testing ? '正在握手探测...' : '测试连接'}
              </button>

              <button
                type="submit"
                disabled={submitting || testing}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white transition-all whitespace-nowrap disabled:opacity-50"
              >
                {isEditing ? (
                  <Save className="h-3.5 w-3.5" />
                ) : (
                  <Plus className="h-3.5 w-3.5" />
                )}
                {submitting
                  ? '正在保存...'
                  : isEditing
                    ? '保存索引器配置'
                    : '接入索引器'}
              </button>
            </div>
          </div>
        </form>
      </motion.div>
    </motion.div>
  );
}
