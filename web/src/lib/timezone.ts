import type { Series } from '../types';

export interface TimezoneOptionMeta {
  value: string;
  zhCN: string;
  zhTW: string;
  enUS: string;
  shortZhCN: string;
  shortZhTW: string;
  shortEnUS: string;
}

export const TIMEZONE_PRESETS: TimezoneOptionMeta[] = [
  {
    value: 'Asia/Shanghai',
    zhCN: 'Asia/Shanghai (中国标准时间)',
    zhTW: 'Asia/Shanghai (中原標準時間)',
    enUS: 'Asia/Shanghai (China Standard)',
    shortZhCN: '上海 / 北京',
    shortZhTW: '上海 / 北京',
    shortEnUS: 'Shanghai / CST',
  },
  {
    value: 'Asia/Hong_Kong',
    zhCN: 'Asia/Hong_Kong (中国香港时间)',
    zhTW: 'Asia/Hong_Kong (香港時間)',
    enUS: 'Asia/Hong_Kong (Hong Kong)',
    shortZhCN: '中国香港',
    shortZhTW: '香港',
    shortEnUS: 'Hong Kong / HKT',
  },
  {
    value: 'Asia/Taipei',
    zhCN: 'Asia/Taipei (台北标准时间)',
    zhTW: 'Asia/Taipei (台北標準時間)',
    enUS: 'Asia/Taipei (Taipei)',
    shortZhCN: '中国台北',
    shortZhTW: '台北',
    shortEnUS: 'Taipei / CST',
  },
  {
    value: 'Asia/Singapore',
    zhCN: 'Asia/Singapore (新加坡时间)',
    zhTW: 'Asia/Singapore (新加坡時間)',
    enUS: 'Asia/Singapore (Singapore)',
    shortZhCN: '新加坡',
    shortZhTW: '新加坡',
    shortEnUS: 'Singapore / SGT',
  },
  {
    value: 'Asia/Tokyo',
    zhCN: 'Asia/Tokyo (日本标准时间)',
    zhTW: 'Asia/Tokyo (日本標準時間)',
    enUS: 'Asia/Tokyo (Japan Standard)',
    shortZhCN: '东京 / JST',
    shortZhTW: '東京 / JST',
    shortEnUS: 'Tokyo / JST',
  },
  {
    value: 'Asia/Seoul',
    zhCN: 'Asia/Seoul (韩国标准时间)',
    zhTW: 'Asia/Seoul (韓國標準時間)',
    enUS: 'Asia/Seoul (Korea Standard)',
    shortZhCN: '首尔 / KST',
    shortZhTW: '首爾 / KST',
    shortEnUS: 'Seoul / KST',
  },
  {
    value: 'UTC',
    zhCN: 'UTC (协调世界时)',
    zhTW: 'UTC (協調世界時)',
    enUS: 'UTC (Coordinated Universal)',
    shortZhCN: 'UTC 世界时',
    shortZhTW: 'UTC 世界時',
    shortEnUS: 'UTC',
  },
  {
    value: 'Europe/London',
    zhCN: 'Europe/London (伦敦时间)',
    zhTW: 'Europe/London (倫敦時間)',
    enUS: 'Europe/London (UK / London)',
    shortZhCN: '伦敦 / UK',
    shortZhTW: '倫敦 / UK',
    shortEnUS: 'London / GMT·BST',
  },
  {
    value: 'America/New_York',
    zhCN: 'America/New_York (美东时间)',
    zhTW: 'America/New_York (美東時間)',
    enUS: 'America/New_York (US Eastern)',
    shortZhCN: '纽约 / 美东',
    shortZhTW: '紐約 / 美東',
    shortEnUS: 'New York / ET',
  },
  {
    value: 'America/Los_Angeles',
    zhCN: 'America/Los_Angeles (美西时间)',
    zhTW: 'America/Los_Angeles (美西時間)',
    enUS: 'America/Los_Angeles (US Pacific)',
    shortZhCN: '洛杉矶 / 美西',
    shortZhTW: '洛杉磯 / 美西',
    shortEnUS: 'Los Angeles / PT',
  },
];

const CANONICAL_TIMEZONE_ALIASES: Record<string, string> = {
  utc: 'UTC',
  'etc/utc': 'UTC',
  gmt: 'UTC',
  'etc/gmt': 'UTC',
  'asia/shanghai': 'Asia/Shanghai',
  'asia/beijing': 'Asia/Shanghai',
  'asia/chongqing': 'Asia/Shanghai',
  prc: 'Asia/Shanghai',
  'asia/hong_kong': 'Asia/Hong_Kong',
  'asia/taipei': 'Asia/Taipei',
  'asia/singapore': 'Asia/Singapore',
  'asia/tokyo': 'Asia/Tokyo',
  'asia/seoul': 'Asia/Seoul',
  'europe/london': 'Europe/London',
  'europe/paris': 'Europe/Paris',
  'europe/berlin': 'Europe/Berlin',
  'america/new_york': 'America/New_York',
  'america/chicago': 'America/Chicago',
  'america/denver': 'America/Denver',
  'america/los_angeles': 'America/Los_Angeles',
  'australia/sydney': 'Australia/Sydney',
};

const validTzCache = new Map<string, boolean>();

export function isValidTimezone(tz: string): boolean {
  const trimmed = tz.trim();
  if (!trimmed) return false;
  const cached = validTzCache.get(trimmed);
  if (cached !== undefined) return cached;
  try {
    new Intl.DateTimeFormat('en-US', { timeZone: trimmed });
    validTzCache.set(trimmed, true);
    return true;
  } catch {
    validTzCache.set(trimmed, false);
    return false;
  }
}

export function normalizeTimezone(raw?: string | null): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return 'Asia/Shanghai';
  const mapped = CANONICAL_TIMEZONE_ALIASES[trimmed.toLowerCase()] ?? trimmed;
  if (isValidTimezone(mapped)) {
    return mapped;
  }
  return 'Asia/Shanghai';
}

interface ZonedParts {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  second: number;
}

const dtfCache = new Map<string, Intl.DateTimeFormat>();

function getZonedFormatter(timeZone: string): Intl.DateTimeFormat {
  const tz = normalizeTimezone(timeZone);
  let fmt = dtfCache.get(tz);
  if (!fmt) {
    fmt = new Intl.DateTimeFormat('en-US', {
      timeZone: tz,
      hourCycle: 'h23',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
    dtfCache.set(tz, fmt);
  }
  return fmt;
}

function extractZonedParts(date: Date, timeZone: string): ZonedParts {
  const parts = getZonedFormatter(timeZone).formatToParts(date);
  let year = 1970;
  let month = 1;
  let day = 1;
  let hour = 0;
  let minute = 0;
  let second = 0;
  for (const p of parts) {
    switch (p.type) {
      case 'year':
        year = Number(p.value);
        break;
      case 'month':
        month = Number(p.value);
        break;
      case 'day':
        day = Number(p.value);
        break;
      case 'hour':
        hour = Number(p.value) % 24;
        break;
      case 'minute':
        minute = Number(p.value);
        break;
      case 'second':
        second = Number(p.value);
        break;
    }
  }
  return { year, month, day, hour, minute, second };
}

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

export function getTodayIsoInTimezone(timezone?: string | null, now: Date = new Date()): string {
  const p = extractZonedParts(now, normalizeTimezone(timezone));
  return `${p.year}-${pad2(p.month)}-${pad2(p.day)}`;
}

export function formatClockInTimezone(
  timezone?: string | null,
  now: Date = new Date(),
  withSeconds = false
): string {
  const p = extractZonedParts(now, normalizeTimezone(timezone));
  return withSeconds
    ? `${pad2(p.hour)}:${pad2(p.minute)}:${pad2(p.second)}`
    : `${pad2(p.hour)}:${pad2(p.minute)}`;
}

export function formatDateTimeInTimezone(timezone?: string | null, now: Date = new Date()): string {
  const p = extractZonedParts(now, normalizeTimezone(timezone));
  return `${p.year}-${pad2(p.month)}-${pad2(p.day)} ${pad2(p.hour)}:${pad2(p.minute)}`;
}

export function getTimezoneOffsetMinutes(instant: Date, timeZone: string): number {
  const p = extractZonedParts(instant, timeZone);
  const asUtcMs = Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second);
  const baseMs = Math.floor(instant.getTime() / 1000) * 1000;
  return Math.round((asUtcMs - baseMs) / 60000);
}

export function getTimezoneOffsetLabel(timezone?: string | null, now: Date = new Date()): string {
  const tz = normalizeTimezone(timezone);
  if (tz === 'UTC') return 'UTC+00:00';
  const offsetMin = getTimezoneOffsetMinutes(now, tz);
  const sign = offsetMin >= 0 ? '+' : '-';
  const abs = Math.abs(offsetMin);
  const hh = pad2(Math.floor(abs / 60));
  const mm = pad2(abs % 60);
  return `UTC${sign}${hh}:${mm}`;
}

export function wallTimeInZoneToUtcDate(
  year: number,
  month: number,
  day: number,
  hour: number,
  minute: number,
  timeZone: string
): Date {
  const tz = normalizeTimezone(timeZone);
  const guessUtcMs = Date.UTC(year, month - 1, day, hour, minute, 0, 0);
  const offset1 = getTimezoneOffsetMinutes(new Date(guessUtcMs), tz);
  const pass1Ms = guessUtcMs - offset1 * 60000;
  const offset2 = getTimezoneOffsetMinutes(new Date(pass1Ms), tz);
  return new Date(guessUtcMs - offset2 * 60000);
}

function containsCountryToken(originCountry: string | undefined, targets: string[]): boolean {
  if (!originCountry || !originCountry.trim()) return false;
  const tokens = originCountry
    .split(/[/,;| ]+/)
    .map((t) => t.trim().toUpperCase())
    .filter(Boolean);
  const upperTargets = new Set(targets.map((t) => t.toUpperCase()));
  return tokens.some((tok) => upperTargets.has(tok));
}

function containsAnyKeyword(haystack: string | undefined, keywords: string[]): boolean {
  if (!haystack) return false;
  const lower = haystack.toLowerCase();
  return keywords.some((kw) => lower.includes(kw.toLowerCase()));
}

export interface OriginBroadcastSlot {
  originTimezone: string;
  hour: number;
  minute: number;
}

export function resolveSeriesOriginBroadcastSlot(
  series: Pick<Series, 'originCountry' | 'network' | 'seriesType'>
): OriginBroadcastSlot {
  const net = (series.network ?? '').trim();
  const oc = (series.originCountry ?? '').trim();

  // 1. Japan
  if (
    containsCountryToken(oc, ['JP', 'JPN', '日本']) ||
    containsAnyKeyword(net, [
      'tokyo mx',
      'tv tokyo',
      'mbs',
      'tbs',
      'fuji tv',
      'at-x',
      'nhk',
      'bs11',
      'tv asahi',
      'nippon tv',
      'abema',
      'wowow',
    ])
  ) {
    return series.seriesType === 'anime'
      ? { originTimezone: 'Asia/Tokyo', hour: 23, minute: 30 }
      : { originTimezone: 'Asia/Tokyo', hour: 22, minute: 0 };
  }

  // 2. South Korea
  if (
    containsCountryToken(oc, ['KR', 'KOR', '韩国', '韓國']) ||
    containsAnyKeyword(net, ['tvn', 'jtbc', 'sbs', 'kbs', 'mbc', 'ena', 'tving', 'coupang', 'wavve', 'ocn'])
  ) {
    return { originTimezone: 'Asia/Seoul', hour: 21, minute: 30 };
  }

  // 3. United Kingdom
  if (
    containsCountryToken(oc, ['GB', 'UK', 'GBR', '英国', '英國']) ||
    containsAnyKeyword(net, ['bbc', 'itv', 'channel 4', 'channel 5', 'sky atlantic', 'sky one', 'sky max'])
  ) {
    return { originTimezone: 'Europe/London', hour: 21, minute: 0 };
  }

  // 4. North America (US / Canada)
  if (
    containsCountryToken(oc, ['US', 'USA', 'CA', 'CAN', '美国', '美國', '加拿大']) ||
    containsAnyKeyword(net, [
      'hbo',
      'max',
      'apple tv',
      'netflix',
      'amc',
      'fx',
      'hulu',
      'disney+',
      'amazon',
      'prime video',
      'cbs',
      'nbc',
      'abc',
      'showtime',
      'starz',
      'paramount',
      'peacock',
      'the cw',
      'syfy',
      'usa network',
      'adult swim',
    ])
  ) {
    return { originTimezone: 'America/New_York', hour: 21, minute: 0 };
  }

  // 5. Hong Kong
  if (
    containsCountryToken(oc, ['HK', 'HKG', '中国香港', '香港']) ||
    containsAnyKeyword(net, ['tvb', 'viutv', '翡翠台', 'myTV'])
  ) {
    return { originTimezone: 'Asia/Hong_Kong', hour: 20, minute: 30 };
  }

  // 6. Taiwan
  if (
    containsCountryToken(oc, ['TW', 'TWN', '中国台湾', '台灣', '台湾']) ||
    containsAnyKeyword(net, ['pts', '公视', '公視', '台视', '台視', '华视', '華視', '八大', '三立'])
  ) {
    return { originTimezone: 'Asia/Taipei', hour: 21, minute: 0 };
  }

  // 7. Mainland China
  if (
    containsCountryToken(oc, ['CN', 'CHN', '中国', '中國', '中国大陆']) ||
    containsAnyKeyword(net, ['腾讯', '爱奇艺', '优酷', '芒果', 'bilibili', '哔哩哔哩', 'cctv', '卫视', '豆瓣'])
  ) {
    return { originTimezone: 'Asia/Shanghai', hour: 20, minute: 0 };
  }

  // 8. Anime fallback
  if (series.seriesType === 'anime') {
    return { originTimezone: 'Asia/Tokyo', hour: 23, minute: 30 };
  }

  return { originTimezone: 'Asia/Shanghai', hour: 20, minute: 0 };
}

export interface EpisodeAirSlot {
  localDateIso: string;
  localTime: string;
  originDateIso: string;
  originTimezone: string;
  originTime: string;
  targetTimezone: string;
  dayShift: number;
  startUtcMs: number;
  endUtcMs: number;
}

export function convertEpisodeAirSlot(
  series: Pick<Series, 'originCountry' | 'network' | 'seriesType' | 'runtimeMinutes' | 'mediaType'>,
  airDate: string | undefined | null,
  targetTimezone?: string | null
): EpisodeAirSlot | null {
  const cleanDate = (airDate ?? '').trim().slice(0, 10);
  if (!/^\d{4}-\d{2}-\d{2}$/.test(cleanDate)) {
    return null;
  }
  const [yStr, mStr, dStr] = cleanDate.split('-');
  const year = Number(yStr);
  const month = Number(mStr);
  const day = Number(dStr);
  if (!year || !month || !day) return null;

  const canonicalTarget = normalizeTimezone(targetTimezone);
  if (series.mediaType === 'movie') {
    const startInstant = wallTimeInZoneToUtcDate(year, month, day, 0, 0, canonicalTarget);
    const runtime = series.runtimeMinutes && series.runtimeMinutes > 0 ? series.runtimeMinutes : 115;
    return {
      localDateIso: cleanDate,
      localTime: '',
      originDateIso: cleanDate,
      originTimezone: canonicalTarget,
      originTime: '00:00',
      targetTimezone: canonicalTarget,
      dayShift: 0,
      startUtcMs: startInstant.getTime(),
      endUtcMs: startInstant.getTime() + runtime * 60000,
    };
  }

  const { originTimezone, hour, minute } = resolveSeriesOriginBroadcastSlot(series);

  const startInstant = wallTimeInZoneToUtcDate(year, month, day, hour, minute, originTimezone);
  const runtime =
    series.runtimeMinutes && series.runtimeMinutes > 0
      ? series.runtimeMinutes
      : series.seriesType === 'anime'
      ? 24
      : 45;
  const endInstant = new Date(startInstant.getTime() + runtime * 60000);

  const proj = extractZonedParts(startInstant, canonicalTarget);
  const localDateIso = `${proj.year}-${pad2(proj.month)}-${pad2(proj.day)}`;
  const localTime = `${pad2(proj.hour)}:${pad2(proj.minute)}`;

  const origDayUtc = Date.UTC(year, month - 1, day);
  const projDayUtc = Date.UTC(proj.year, proj.month - 1, proj.day);
  const dayShift = Math.round((projDayUtc - origDayUtc) / 86400000);

  return {
    localDateIso,
    localTime,
    originDateIso: cleanDate,
    originTimezone,
    originTime: `${pad2(hour)}:${pad2(minute)}`,
    targetTimezone: canonicalTarget,
    dayShift,
    startUtcMs: startInstant.getTime(),
    endUtcMs: endInstant.getTime(),
  };
}
