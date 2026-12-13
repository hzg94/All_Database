import type { Episode, EpisodeStatus, Series } from '../types';
import { formatEpisodeCode } from './helpers';
import { convertEpisodeAirSlot, type EpisodeAirSlot } from './timezone';

export type CalendarRangeMode = 'week' | 'twoWeek' | 'month';
export type CalendarViewMode = 'grid' | 'agenda';
export type CalendarStatusFilter = 'all' | EpisodeStatus;
export type CalendarWeekStart = 'monday' | 'sunday';
export type CalendarDateMode = 'timezone' | 'origin';

export interface CalendarDayCell {
  iso: string;
  year: number;
  month: number;
  dayOfMonth: number;
  weekday: string;
  isToday: boolean;
  inCurrentMonth: boolean;
}

export interface ProjectedCalendarEpisode {
  series: Series;
  episode: Episode;
  slot: EpisodeAirSlot | null;
  localTime: string;
}

export interface CalendarStatusCounts {
  all: number;
  downloaded: number;
  missing: number;
  downloading: number;
  upcoming: number;
}

export interface SeriesDayGroup {
  series: Series;
  slot: EpisodeAirSlot | null;
  localTime: string;
  episodes: Episode[];
  counts: CalendarStatusCounts;
  dominantStatus: EpisodeStatus;
  rangeCode: string;
}

export interface GridFoldPolicy {
  visibleWhenFolded: number;
  foldThreshold: number;
}

export function parseIsoDate(iso: string): Date {
  const [y, m, d] = iso.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d));
}

export function formatIsoDate(date: Date): string {
  const y = date.getUTCFullYear();
  const m = String(date.getUTCMonth() + 1).padStart(2, '0');
  const d = String(date.getUTCDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

function getWeekStart(
  baseIso: string,
  weekOffset: number,
  weekStart: CalendarWeekStart = 'monday'
): Date {
  const date = parseIsoDate(baseIso);
  const day = date.getUTCDay();
  const diff =
    weekStart === 'sunday' ? -day : day === 0 ? -6 : 1 - day;
  date.setUTCDate(date.getUTCDate() + diff + weekOffset * 7);
  return date;
}

function getTargetMonthStart(baseIso: string, monthOffset: number): Date {
  const base = parseIsoDate(baseIso);
  return new Date(
    Date.UTC(base.getUTCFullYear(), base.getUTCMonth() + monthOffset, 1)
  );
}

export function buildCalendarDays(
  todayIso: string,
  periodOffset: number,
  rangeMode: CalendarRangeMode,
  weekdayHeaders: string[],
  weekStart: CalendarWeekStart = 'monday'
): CalendarDayCell[] {
  if (rangeMode === 'month') {
    const monthStart = getTargetMonthStart(todayIso, periodOffset);
    const targetYear = monthStart.getUTCFullYear();
    const targetMonth = monthStart.getUTCMonth() + 1;
    const monthEnd = new Date(Date.UTC(targetYear, targetMonth, 0));

    const startDow = monthStart.getUTCDay();
    const diffToGridStart =
      weekStart === 'sunday' ? -startDow : startDow === 0 ? -6 : 1 - startDow;
    const gridStart = new Date(monthStart);
    gridStart.setUTCDate(monthStart.getUTCDate() + diffToGridStart);

    const endDow = monthEnd.getUTCDay();
    const diffToGridEnd =
      weekStart === 'sunday' ? 6 - endDow : endDow === 0 ? 0 : 7 - endDow;
    const gridEnd = new Date(monthEnd);
    gridEnd.setUTCDate(monthEnd.getUTCDate() + diffToGridEnd);

    const totalDays =
      Math.round((gridEnd.getTime() - gridStart.getTime()) / 86400000) + 1;

    return Array.from({ length: totalDays }, (_, idx) => {
      const d = new Date(gridStart);
      d.setUTCDate(gridStart.getUTCDate() + idx);
      const iso = formatIsoDate(d);
      const year = d.getUTCFullYear();
      const month = d.getUTCMonth() + 1;
      return {
        iso,
        year,
        month,
        dayOfMonth: d.getUTCDate(),
        weekday: weekdayHeaders[idx % 7] ?? '',
        isToday: iso === todayIso,
        inCurrentMonth: year === targetYear && month === targetMonth,
      };
    });
  }

  const totalDays = rangeMode === 'week' ? 7 : 14;
  const start = getWeekStart(todayIso, periodOffset, weekStart);
  return Array.from({ length: totalDays }, (_, idx) => {
    const d = new Date(start);
    d.setUTCDate(start.getUTCDate() + idx);
    const iso = formatIsoDate(d);
    return {
      iso,
      year: d.getUTCFullYear(),
      month: d.getUTCMonth() + 1,
      dayOfMonth: d.getUTCDate(),
      weekday: weekdayHeaders[idx % 7] ?? '',
      isToday: iso === todayIso,
      inCurrentMonth: true,
    };
  });
}

export function formatCalendarRangeLabel(
  days: CalendarDayCell[],
  rangeMode: CalendarRangeMode,
  periodOffset: number,
  todayIso: string,
  locale: string,
  toConnector: string
): string {
  if (rangeMode === 'month') {
    const monthStart = getTargetMonthStart(todayIso, periodOffset);
    const year = monthStart.getUTCFullYear();
    const month = monthStart.getUTCMonth() + 1;
    if (locale === 'en-US') {
      return new Intl.DateTimeFormat('en-US', {
        month: 'long',
        year: 'numeric',
        timeZone: 'UTC',
      }).format(monthStart);
    }
    return `${year} 年 ${String(month).padStart(2, '0')} 月`;
  }
  if (days.length === 0) return '';
  const first = days[0].iso;
  const last = days[days.length - 1].iso;
  return locale === 'en-US' ? `${first} – ${last}` : `${first} ${toConnector} ${last}`;
}

export function emptyStatusCounts(): CalendarStatusCounts {
  return {
    all: 0,
    downloaded: 0,
    missing: 0,
    downloading: 0,
    upcoming: 0,
  };
}

export function addStatusCount(
  counts: CalendarStatusCounts,
  status: EpisodeStatus
): void {
  counts.all += 1;
  counts[status] += 1;
}

export function getDominantStatus(counts: CalendarStatusCounts): EpisodeStatus {
  if (counts.downloading > 0) return 'downloading';
  if (counts.missing > 0) return 'missing';
  if (counts.upcoming > 0) return 'upcoming';
  return 'downloaded';
}

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

export function formatGroupRangeCode(episodes: Episode[]): string {
  if (episodes.length === 0) return '';
  if (episodes.length === 1) {
    return formatEpisodeCode(
      episodes[0].seasonNumber,
      episodes[0].episodeNumber
    );
  }

  const seasons = Array.from(
    new Set(episodes.map((ep) => ep.seasonNumber))
  ).sort((a, b) => a - b);

  if (seasons.length === 1) {
    const sn = seasons[0];
    const epNums = Array.from(
      new Set(episodes.map((ep) => ep.episodeNumber))
    ).sort((a, b) => a - b);
    const isConsecutive = epNums.every(
      (num, idx) => idx === 0 || num === epNums[idx - 1] + 1
    );
    const firstCode = formatEpisodeCode(sn, epNums[0]);
    if (epNums.length === 1) {
      return firstCode;
    }
    if (isConsecutive) {
      return `${firstCode}–E${pad2(epNums[epNums.length - 1])}`;
    }
    if (epNums.length === 2) {
      return `${firstCode}, E${pad2(epNums[1])}`;
    }
    return `${firstCode}…E${pad2(epNums[epNums.length - 1])}`;
  }

  const isConsecutiveSeasons = seasons.every(
    (num, idx) => idx === 0 || num === seasons[idx - 1] + 1
  );
  const firstS = `S${pad2(seasons[0])}`;
  const lastS = `S${pad2(seasons[seasons.length - 1])}`;
  if (isConsecutiveSeasons) {
    return `${firstS}–${lastS}`;
  }
  if (seasons.length === 2) {
    return `${firstS}, ${lastS}`;
  }
  return `${firstS}…${lastS}`;
}

export function projectCalendarEpisodes(
  seriesList: Series[],
  options: {
    showUnmonitored: boolean;
    effectiveTimezone: string;
    query?: string;
    dateMode?: CalendarDateMode;
  }
): Map<string, ProjectedCalendarEpisode[]> {
  const map = new Map<string, ProjectedCalendarEpisode[]>();
  const q = (options.query ?? '').trim().toLowerCase();
  const dateMode: CalendarDateMode = options.dateMode ?? 'timezone';

  for (const s of seriesList) {
    if (!options.showUnmonitored && !s.monitored) continue;

    const seriesHaystack = `${s.title} ${s.originalTitle ?? ''} ${s.network ?? ''}`.toLowerCase();
    const seriesMatchesQuery = !q || seriesHaystack.includes(q);

    for (const season of s.seasons ?? []) {
      for (const ep of season.episodes ?? []) {
        if (!options.showUnmonitored && !ep.monitored) continue;
        const cleanAir = (ep.airDate ?? '').trim().slice(0, 10);
        if (!cleanAir) continue;

        if (q && !seriesMatchesQuery) {
          const code = formatEpisodeCode(ep.seasonNumber, ep.episodeNumber);
          const epHaystack = `${ep.title ?? ''} ${code}`.toLowerCase();
          if (!epHaystack.includes(q)) continue;
        }

        const slot = convertEpisodeAirSlot(
          s,
          cleanAir,
          options.effectiveTimezone
        );
        const dateKey =
          dateMode === 'timezone' && slot ? slot.localDateIso : cleanAir;
        const localTime =
          s.mediaType === 'movie'
            ? ''
            : slot
              ? dateMode === 'timezone'
                ? slot.localTime
                : slot.originTime
              : '';
        const effectiveSlot =
          slot && dateMode === 'origin' ? { ...slot, dayShift: 0 } : slot;

        const bucket = map.get(dateKey) ?? [];
        bucket.push({
          series: s,
          episode: ep,
          slot: effectiveSlot,
          localTime,
        });
        map.set(dateKey, bucket);
      }
    }
  }

  for (const list of map.values()) {
    list.sort((a, b) => {
      if (a.localTime !== b.localTime) {
        if (!a.localTime) return 1;
        if (!b.localTime) return -1;
        return a.localTime.localeCompare(b.localTime);
      }
      const titleCmp = a.series.title.localeCompare(b.series.title);
      if (titleCmp !== 0) return titleCmp;
      if (a.episode.seasonNumber !== b.episode.seasonNumber) {
        return a.episode.seasonNumber - b.episode.seasonNumber;
      }
      return a.episode.episodeNumber - b.episode.episodeNumber;
    });
  }

  return map;
}

export function groupDayEpisodes(
  items: ProjectedCalendarEpisode[],
  statusFilter: CalendarStatusFilter = 'all'
): SeriesDayGroup[] {
  const bySeries = new Map<string, ProjectedCalendarEpisode[]>();

  for (const item of items) {
    if (statusFilter !== 'all' && item.episode.status !== statusFilter) {
      continue;
    }
    const existing = bySeries.get(item.series.id);
    if (existing) {
      existing.push(item);
    } else {
      bySeries.set(item.series.id, [item]);
    }
  }

  const groups: SeriesDayGroup[] = [];
  for (const list of bySeries.values()) {
    const sortedEpisodes = list
      .map((item) => item.episode)
      .sort((a, b) => {
        if (a.seasonNumber !== b.seasonNumber) {
          return a.seasonNumber - b.seasonNumber;
        }
        return a.episodeNumber - b.episodeNumber;
      });

    const counts = emptyStatusCounts();
    for (const ep of sortedEpisodes) {
      addStatusCount(counts, ep.status);
    }

    const first = list[0];
    groups.push({
      series: first.series,
      slot: first.slot,
      localTime: first.localTime,
      episodes: sortedEpisodes,
      counts,
      dominantStatus: getDominantStatus(counts),
      rangeCode: formatGroupRangeCode(sortedEpisodes),
    });
  }

  groups.sort((a, b) => {
    if (a.localTime !== b.localTime) {
      if (!a.localTime) return 1;
      if (!b.localTime) return -1;
      return a.localTime.localeCompare(b.localTime);
    }
    return a.series.title.localeCompare(b.series.title);
  });

  return groups;
}

export function computeRangeStatusCounts(
  days: CalendarDayCell[],
  episodesByDate: Map<string, ProjectedCalendarEpisode[]>,
  onlyCurrentMonth: boolean
): CalendarStatusCounts {
  const counts = emptyStatusCounts();
  for (const day of days) {
    if (onlyCurrentMonth && !day.inCurrentMonth) continue;
    const items = episodesByDate.get(day.iso);
    if (!items) continue;
    for (const item of items) {
      addStatusCount(counts, item.episode.status);
    }
  }
  return counts;
}

export function getGridFoldPolicy(rangeMode: CalendarRangeMode): GridFoldPolicy {
  if (rangeMode === 'month') {
    return { visibleWhenFolded: 2, foldThreshold: 3 };
  }
  return { visibleWhenFolded: 4, foldThreshold: 5 };
}

export function readStoredChoice<T extends string>(
  key: string,
  allowed: readonly T[],
  fallback: T
): T {
  try {
    if (typeof window === 'undefined') return fallback;
    const raw = window.localStorage.getItem(key) as T | null;
    if (raw && allowed.includes(raw)) return raw;
  } catch {
    // ignore storage errors
  }
  return fallback;
}

export function writeStoredValue(key: string, value: string): void {
  try {
    if (typeof window === 'undefined') return;
    window.localStorage.setItem(key, value);
  } catch {
    // ignore storage errors
  }
}
