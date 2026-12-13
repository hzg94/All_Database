import { useEffect, useMemo, useRef, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  CalendarDays,
  CalendarPlus,
  Check,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  Eye,
  Globe,
  ListFilter,
  Search,
  UserSearch,
} from 'lucide-react';
import type { Episode, EpisodeStatus, Series } from '@/types';
import { formatEpisodeCode } from '@/lib/helpers';
import {
  convertEpisodeAirSlot,
  type EpisodeAirSlot,
  formatClockInTimezone,
  getTimezoneOffsetLabel,
  getTimezoneOffsetMinutes,
  getTodayIsoInTimezone,
  isValidTimezone,
  normalizeTimezone,
} from '@/lib/timezone';
import { useI18n } from '@/i18n/context';
import { GlassSelect } from './GlassSelect';
import { SeriesPoster } from './SeriesPoster';

interface CalendarViewProps {
  series: Series[];
  apiKey: string;
  canEdit: boolean;
  enableImageProxy?: boolean;
  timezone?: string;
  onChangeTimezone?: (nextTimezone: string) => void;
  onSelectSeries: (seriesId: string) => void;
  onAutoSearchEpisode?: (seriesId: string, episodeId: string) => void;
  onOpenInteractiveSearch: (series: Series, episode: Episode) => void;
  onNotify: (msg: string) => void;
}

type CalendarGridMode = 'month' | 'twoweeks';
type WeekStartDay = 'monday' | 'sunday';
type DateProjectionMode = 'timezone' | 'origin';
type ScheduleListScope = 'day' | 'period';
type ScheduleStatusFilter = 'all' | EpisodeStatus;

const DAY_MS = 86_400_000;
const STORAGE_GRID_MODE = 'jumai-calendar-grid-mode';
const STORAGE_WEEK_START = 'jumai-calendar-week-start';
const STORAGE_DATE_MODE = 'jumai-calendar-date-mode';

function parseIsoDateUtcMs(iso: string): number {
  const [y, m, d] = iso.split('-').map(Number);
  return Date.UTC(y, m - 1, d);
}

function formatUtcMsToIso(utcMs: number): string {
  const date = new Date(utcMs);
  const y = date.getUTCFullYear();
  const m = String(date.getUTCMonth() + 1).padStart(2, '0');
  const d = String(date.getUTCDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

function addDaysIso(baseIso: string, deltaDays: number): string {
  return formatUtcMsToIso(parseIsoDateUtcMs(baseIso) + deltaDays * DAY_MS);
}

function getWeekStartUtcMs(
  baseUtcMs: number,
  weekStart: WeekStartDay,
  weekOffset = 0
): number {
  const dow = new Date(baseUtcMs).getUTCDay(); // 0 = Sun .. 6 = Sat
  const diff =
    weekStart === 'sunday' ? -dow : dow === 0 ? -6 : 1 - dow;
  return baseUtcMs + (diff + weekOffset * 7) * DAY_MS;
}

function addMonthsToYearMonth(
  year: number,
  month1: number,
  monthOffset: number
): { year: number; month: number } {
  const totalMonths = year * 12 + (month1 - 1) + monthOffset;
  const nextYear = Math.floor(totalMonths / 12);
  const nextMonth = (((totalMonths % 12) + 12) % 12) + 1;
  return { year: nextYear, month: nextMonth };
}

function detectBrowserTimezone(): string | null {
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (tz && isValidTimezone(tz)) {
      return normalizeTimezone(tz);
    }
  } catch {
    // ignore environment errors
  }
  return null;
}

interface CalendarDayCell {
  iso: string;
  year: number;
  month: number;
  dayOfMonth: number;
  weekdayIndex: number; // 0 = Sun .. 6 = Sat
  weekdayLabel: string;
  isCurrentMonth: boolean;
  isToday: boolean;
  isWeekend: boolean;
}

interface ProjectedCalendarEpisode {
  series: Series;
  episode: Episode;
  slot: EpisodeAirSlot | null;
  dateKey: string;
  localTime: string;
  dayShift: number;
}

interface DaySeriesGroup {
  series: Series;
  episodes: ProjectedCalendarEpisode[];
  primaryTime: string;
  primarySlot: EpisodeAirSlot | null;
  dayShift: number;
  dominantStatus: EpisodeStatus;
  episodeSummaryCode: string;
}

function resolveGroupDominantStatus(
  items: ProjectedCalendarEpisode[]
): EpisodeStatus {
  if (items.some((i) => i.episode.status === 'downloading')) {
    return 'downloading';
  }
  if (items.some((i) => i.episode.status === 'missing')) {
    return 'missing';
  }
  if (items.some((i) => i.episode.status === 'upcoming')) {
    return 'upcoming';
  }
  return 'downloaded';
}

function buildEpisodeSummaryCode(items: ProjectedCalendarEpisode[]): string {
  if (items.length === 0) return '';
  if (items.length === 1) {
    const ep = items[0].episode;
    return formatEpisodeCode(ep.seasonNumber, ep.episodeNumber);
  }
  const sorted = [...items].sort(
    (a, b) =>
      a.episode.seasonNumber - b.episode.seasonNumber ||
      a.episode.episodeNumber - b.episode.episodeNumber
  );
  const first = sorted[0].episode;
  const last = sorted[sorted.length - 1].episode;
  if (first.seasonNumber === last.seasonNumber) {
    const s = String(first.seasonNumber).padStart(2, '0');
    const e1 = String(first.episodeNumber).padStart(2, '0');
    const e2 = String(last.episodeNumber).padStart(2, '0');
    return `S${s}E${e1}–E${e2}`;
  }
  return `${formatEpisodeCode(first.seasonNumber, first.episodeNumber)}–${formatEpisodeCode(last.seasonNumber, last.episodeNumber)}`;
}

function statusDotClass(status: EpisodeStatus): string {
  switch (status) {
    case 'downloaded':
      return 'bg-emerald-500';
    case 'downloading':
      return 'bg-sky-500';
    case 'missing':
      return 'bg-amber-500';
    case 'upcoming':
    default:
      return 'bg-slate-400';
  }
}

function statusBadgeStyle(status: EpisodeStatus): string {
  switch (status) {
    case 'downloaded':
      return 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700';
    case 'downloading':
      return 'border-sky-500/25 bg-sky-500/10 text-sky-700';
    case 'missing':
      return 'border-amber-500/25 bg-amber-500/10 text-amber-700';
    case 'upcoming':
    default:
      return 'border-slate-500/20 bg-slate-500/10 text-slate-600';
  }
}

export function CalendarView({
  series,
  apiKey,
  canEdit,
  enableImageProxy = true,
  timezone,
  onChangeTimezone,
  onSelectSeries,
  onAutoSearchEpisode,
  onOpenInteractiveSearch,
  onNotify,
}: CalendarViewProps) {
  const {
    locale,
    tr,
    localizeText,
    weekdayLabels,
    getTimezoneOptions,
    getTimezoneShortLabel,
  } = useI18n();

  const effectiveTimezone = useMemo(
    () => normalizeTimezone(timezone),
    [timezone]
  );
  const browserTimezone = useMemo(() => detectBrowserTimezone(), []);

  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    setNow(new Date());
    const timer = window.setInterval(() => setNow(new Date()), 30000);
    return () => window.clearInterval(timer);
  }, [effectiveTimezone]);

  const todayIso = useMemo(
    () => getTodayIsoInTimezone(effectiveTimezone, now),
    [effectiveTimezone, now]
  );
  const liveClock = useMemo(
    () => formatClockInTimezone(effectiveTimezone, now),
    [effectiveTimezone, now]
  );
  const tzOffsetLabel = useMemo(
    () => getTimezoneOffsetLabel(effectiveTimezone, now),
    [effectiveTimezone, now]
  );
  const tzOptions = useMemo(
    () => getTimezoneOptions(effectiveTimezone),
    [getTimezoneOptions, effectiveTimezone]
  );

  const hasBrowserTzOffsetDiff = useMemo(() => {
    if (!browserTimezone || browserTimezone === effectiveTimezone) return false;
    return (
      getTimezoneOffsetMinutes(now, browserTimezone) !==
      getTimezoneOffsetMinutes(now, effectiveTimezone)
    );
  }, [browserTimezone, effectiveTimezone, now]);

  const [gridMode, setGridMode] = useState<CalendarGridMode>(() => {
    try {
      const saved = localStorage.getItem(STORAGE_GRID_MODE);
      if (saved === 'month' || saved === 'twoweeks') return saved;
    } catch {
      // ignore
    }
    return 'month';
  });

  const [weekStart, setWeekStart] = useState<WeekStartDay>(() => {
    try {
      const saved = localStorage.getItem(STORAGE_WEEK_START);
      if (saved === 'monday' || saved === 'sunday') return saved;
    } catch {
      // ignore
    }
    return locale === 'en-US' ? 'sunday' : 'monday';
  });

  const [dateMode, setDateMode] = useState<DateProjectionMode>(() => {
    try {
      const saved = localStorage.getItem(STORAGE_DATE_MODE);
      if (saved === 'timezone' || saved === 'origin') return saved;
    } catch {
      // ignore
    }
    return 'timezone';
  });

  const [periodOffset, setPeriodOffset] = useState(0);
  const [slideDirection, setSlideDirection] = useState<1 | -1>(1);
  const [hasShifted, setHasShifted] = useState(false);
  const [showUnmonitored, setShowUnmonitored] = useState(false);
  const [showIcalPanel, setShowIcalPanel] = useState(false);
  const [copiedIcal, setCopiedIcal] = useState(false);

  const [selectedDateIso, setSelectedDateIso] = useState<string>(() => todayIso);
  const [listScope, setListScope] = useState<ScheduleListScope>('day');
  const [userPickedScope, setUserPickedScope] = useState(false);
  const [statusFilter, setStatusFilter] =
    useState<ScheduleStatusFilter>('all');

  const scheduleListRef = useRef<HTMLElement | null>(null);

  const handleChangeGridMode = (next: CalendarGridMode) => {
    setGridMode(next);
    setPeriodOffset(0);
    setSelectedDateIso(todayIso);
    try {
      localStorage.setItem(STORAGE_GRID_MODE, next);
    } catch {
      // ignore
    }
  };

  const handleChangeWeekStart = (next: WeekStartDay) => {
    setWeekStart(next);
    try {
      localStorage.setItem(STORAGE_WEEK_START, next);
    } catch {
      // ignore
    }
  };

  const handleChangeDateMode = (next: DateProjectionMode) => {
    setDateMode(next);
    try {
      localStorage.setItem(STORAGE_DATE_MODE, next);
    } catch {
      // ignore
    }
  };

  const shiftPeriod = (nextOffset: number) => {
    setSlideDirection(nextOffset >= periodOffset ? 1 : -1);
    setHasShifted(true);
    setPeriodOffset(nextOffset);
    if (nextOffset === 0) {
      setSelectedDateIso(todayIso);
    }
  };

  const orderedWeekdayHeaders = useMemo(() => {
    if (weekStart === 'sunday') {
      return [0, 1, 2, 3, 4, 5, 6].map((idx) => ({
        weekdayIndex: idx,
        label: weekdayLabels[idx],
        isWeekend: idx === 0 || idx === 6,
      }));
    }
    return [1, 2, 3, 4, 5, 6, 0].map((idx) => ({
      weekdayIndex: idx,
      label: weekdayLabels[idx],
      isWeekend: idx === 0 || idx === 6,
    }));
  }, [weekStart, weekdayLabels]);

  const { days, headerTitle, rangeStartIso, rangeEndIso, activeMonthMeta } =
    useMemo(() => {
      const [todayY, todayM] = todayIso.split('-').map(Number);

      if (gridMode === 'month') {
        const target = addMonthsToYearMonth(todayY, todayM, periodOffset);
        const firstOfMonthMs = Date.UTC(target.year, target.month - 1, 1);
        const daysInMonth = new Date(
          Date.UTC(target.year, target.month, 0)
        ).getUTCDate();
        const gridStartMs = getWeekStartUtcMs(firstOfMonthMs, weekStart, 0);
        const leadingDays = Math.round(
          (firstOfMonthMs - gridStartMs) / DAY_MS
        );
        const totalCells = Math.ceil((leadingDays + daysInMonth) / 7) * 7;

        const cells: CalendarDayCell[] = Array.from(
          { length: totalCells },
          (_, idx) => {
            const ms = gridStartMs + idx * DAY_MS;
            const d = new Date(ms);
            const y = d.getUTCFullYear();
            const m = d.getUTCMonth() + 1;
            const dom = d.getUTCDate();
            const dow = d.getUTCDay();
            const iso = formatUtcMsToIso(ms);
            return {
              iso,
              year: y,
              month: m,
              dayOfMonth: dom,
              weekdayIndex: dow,
              weekdayLabel: weekdayLabels[dow],
              isCurrentMonth: y === target.year && m === target.month,
              isToday: iso === todayIso,
              isWeekend: dow === 0 || dow === 6,
            };
          }
        );

        const monthLabel =
          locale === 'en-US'
            ? new Intl.DateTimeFormat('en-US', {
                month: 'long',
                year: 'numeric',
                timeZone: 'UTC',
              }).format(new Date(firstOfMonthMs))
            : `${target.year} ${tr('年', '/')} ${String(target.month).padStart(2, '0')} ${tr('月', '')}`;

        const monthStartIso = `${target.year}-${String(target.month).padStart(2, '0')}-01`;
        const monthEndIso = `${target.year}-${String(target.month).padStart(2, '0')}-${String(daysInMonth).padStart(2, '0')}`;

        return {
          days: cells,
          headerTitle: monthLabel,
          rangeStartIso: monthStartIso,
          rangeEndIso: monthEndIso,
          activeMonthMeta: target,
        };
      }

      // Two-week view (14 days = 2 full 7-column weeks)
      const todayMs = parseIsoDateUtcMs(todayIso);
      const startMs = getWeekStartUtcMs(todayMs, weekStart, periodOffset);
      const cells: CalendarDayCell[] = Array.from({ length: 14 }, (_, idx) => {
        const ms = startMs + idx * DAY_MS;
        const d = new Date(ms);
        const y = d.getUTCFullYear();
        const m = d.getUTCMonth() + 1;
        const dom = d.getUTCDate();
        const dow = d.getUTCDay();
        const iso = formatUtcMsToIso(ms);
        return {
          iso,
          year: y,
          month: m,
          dayOfMonth: dom,
          weekdayIndex: dow,
          weekdayLabel: weekdayLabels[dow],
          isCurrentMonth: true,
          isToday: iso === todayIso,
          isWeekend: dow === 0 || dow === 6,
        };
      });

      const firstIso = cells[0].iso;
      const lastIso = cells[cells.length - 1].iso;
      const title =
        locale === 'en-US'
          ? `${firstIso} – ${lastIso}`
          : `${firstIso} ${tr('至', 'to')} ${lastIso}`;

      return {
        days: cells,
        headerTitle: title,
        rangeStartIso: firstIso,
        rangeEndIso: lastIso,
        activeMonthMeta: null,
      };
    }, [todayIso, gridMode, periodOffset, weekStart, weekdayLabels, locale, tr]);

  const { groupsByDate, hiddenUnmonitoredInPeriod } = useMemo(() => {
    const rawByDate = new Map<string, ProjectedCalendarEpisode[]>();
    let hiddenUnmonitored = 0;

    for (const s of series) {
      const seriesMonitored = Boolean(s.monitored);
      for (const season of s.seasons ?? []) {
        for (const ep of season.episodes ?? []) {
          const cleanAir = (ep.airDate ?? '').trim().slice(0, 10);
          if (!/^\d{4}-\d{2}-\d{2}$/.test(cleanAir)) continue;

          const slot = convertEpisodeAirSlot(s, cleanAir, effectiveTimezone);
          const dateKey =
            dateMode === 'timezone' && slot ? slot.localDateIso : cleanAir;

          const isMon = seriesMonitored && Boolean(ep.monitored);
          if (!showUnmonitored && !isMon) {
            if (dateKey >= rangeStartIso && dateKey <= rangeEndIso) {
              hiddenUnmonitored += 1;
            }
            continue;
          }

          const localTime =
            s.mediaType === 'movie'
              ? ''
              : slot
                ? dateMode === 'timezone'
                  ? slot.localTime
                  : slot.originTime
                : '';
          const dayShift =
            dateMode === 'timezone' && slot ? slot.dayShift : 0;

          const bucket = rawByDate.get(dateKey) ?? [];
          bucket.push({
            series: s,
            episode: ep,
            slot,
            dateKey,
            localTime,
            dayShift,
          });
          rawByDate.set(dateKey, bucket);
        }
      }
    }

    const groupedMap = new Map<string, DaySeriesGroup[]>();
    for (const [dateKey, epList] of rawByDate.entries()) {
      epList.sort((a, b) => {
        if (a.localTime !== b.localTime) {
          if (!a.localTime) return 1;
          if (!b.localTime) return -1;
          return a.localTime.localeCompare(b.localTime);
        }
        const titleCmp = a.series.title.localeCompare(b.series.title, 'zh-CN');
        if (titleCmp !== 0) return titleCmp;
        if (a.episode.seasonNumber !== b.episode.seasonNumber) {
          return a.episode.seasonNumber - b.episode.seasonNumber;
        }
        return a.episode.episodeNumber - b.episode.episodeNumber;
      });

      const bySeries = new Map<string, ProjectedCalendarEpisode[]>();
      const seriesOrder: string[] = [];
      for (const item of epList) {
        let arr = bySeries.get(item.series.id);
        if (!arr) {
          arr = [];
          bySeries.set(item.series.id, arr);
          seriesOrder.push(item.series.id);
        }
        arr.push(item);
      }

      const dayGroups: DaySeriesGroup[] = seriesOrder.map((sid) => {
        const items = bySeries.get(sid)!;
        const first = items[0];
        return {
          series: first.series,
          episodes: items,
          primaryTime: first.localTime,
          primarySlot: first.slot,
          dayShift: first.dayShift,
          dominantStatus: resolveGroupDominantStatus(items),
          episodeSummaryCode: buildEpisodeSummaryCode(items),
        };
      });

      groupedMap.set(dateKey, dayGroups);
    }

    return {
      groupsByDate: groupedMap,
      hiddenUnmonitoredInPeriod: hiddenUnmonitored,
    };
  }, [
    series,
    showUnmonitored,
    effectiveTimezone,
    dateMode,
    rangeStartIso,
    rangeEndIso,
  ]);

  // Keep selectedDateIso anchored inside the visible period when shifting months/weeks
  useEffect(() => {
    const visibleIsos = new Set(days.map((d) => d.iso));
    if (visibleIsos.has(selectedDateIso)) return;

    if (todayIso >= rangeStartIso && todayIso <= rangeEndIso) {
      setSelectedDateIso(todayIso);
      return;
    }

    const firstWithAirings = days.find(
      (d) => d.isCurrentMonth && (groupsByDate.get(d.iso)?.length ?? 0) > 0
    );
    if (firstWithAirings) {
      setSelectedDateIso(firstWithAirings.iso);
      return;
    }
    setSelectedDateIso(rangeStartIso);
  }, [days, rangeStartIso, rangeEndIso, todayIso, selectedDateIso, groupsByDate]);

  // Smart default scope: show 'day' when selectedDate has items, otherwise 'period' so list below is immediately informative
  useEffect(() => {
    if (userPickedScope) return;
    const selectedHasItems =
      (groupsByDate.get(selectedDateIso)?.length ?? 0) > 0;
    setListScope(selectedHasItems ? 'day' : 'period');
  }, [groupsByDate, selectedDateIso, userPickedScope]);

  const handleSelectDay = (iso: string, scrollToList = false) => {
    setSelectedDateIso(iso);
    setListScope('day');
    setUserPickedScope(true);
    if (scrollToList && scheduleListRef.current) {
      scheduleListRef.current.scrollIntoView({
        behavior: 'smooth',
        block: 'nearest',
      });
    }
  };

  const periodDayEntries = useMemo(() => {
    const entries: {
      iso: string;
      weekdayLabel: string;
      isToday: boolean;
      groups: DaySeriesGroup[];
    }[] = [];

    for (const day of days) {
      if (gridMode === 'month' && !day.isCurrentMonth) continue;
      const groups = groupsByDate.get(day.iso) ?? [];
      if (groups.length > 0) {
        entries.push({
          iso: day.iso,
          weekdayLabel: day.weekdayLabel,
          isToday: day.isToday,
          groups,
        });
      }
    }
    return entries;
  }, [days, gridMode, groupsByDate]);

  const periodTotals = useMemo(() => {
    const seriesSet = new Set<string>();
    let totalSlots = 0;
    let totalEpisodes = 0;
    for (const entry of periodDayEntries) {
      totalSlots += entry.groups.length;
      for (const g of entry.groups) {
        seriesSet.add(g.series.id);
        totalEpisodes += g.episodes.length;
      }
    }
    return {
      uniqueSeries: seriesSet.size,
      totalSlots,
      totalEpisodes,
    };
  }, [periodDayEntries]);

  const selectedDayMeta = useMemo(() => {
    const found = days.find((d) => d.iso === selectedDateIso);
    if (found) return found;
    const ms = parseIsoDateUtcMs(selectedDateIso);
    const d = new Date(ms);
    const dow = d.getUTCDay();
    return {
      iso: selectedDateIso,
      year: d.getUTCFullYear(),
      month: d.getUTCMonth() + 1,
      dayOfMonth: d.getUTCDate(),
      weekdayIndex: dow,
      weekdayLabel: weekdayLabels[dow],
      isCurrentMonth: true,
      isToday: selectedDateIso === todayIso,
      isWeekend: dow === 0 || dow === 6,
    };
  }, [days, selectedDateIso, weekdayLabels, todayIso]);

  const selectedDayGroups = useMemo(
    () => groupsByDate.get(selectedDateIso) ?? [],
    [groupsByDate, selectedDateIso]
  );

  const visibleScheduleSections = useMemo(() => {
    const filterGroup = (g: DaySeriesGroup): DaySeriesGroup | null => {
      if (statusFilter === 'all') return g;
      const matchedEps = g.episodes.filter(
        (e) => e.episode.status === statusFilter
      );
      if (matchedEps.length === 0) return null;
      return {
        ...g,
        episodes: matchedEps,
        dominantStatus: resolveGroupDominantStatus(matchedEps),
        episodeSummaryCode: buildEpisodeSummaryCode(matchedEps),
      };
    };

    if (listScope === 'day') {
      const filtered = selectedDayGroups
        .map(filterGroup)
        .filter((g): g is DaySeriesGroup => g !== null);
      return [
        {
          iso: selectedDayMeta.iso,
          weekdayLabel: selectedDayMeta.weekdayLabel,
          isToday: selectedDayMeta.isToday,
          groups: filtered,
        },
      ];
    }

    return periodDayEntries
      .map((entry) => ({
        ...entry,
        groups: entry.groups
          .map(filterGroup)
          .filter((g): g is DaySeriesGroup => g !== null),
      }))
      .filter((entry) => entry.groups.length > 0);
  }, [
    listScope,
    selectedDayGroups,
    selectedDayMeta,
    periodDayEntries,
    statusFilter,
  ]);

  const icalUrl = `${window.location.origin}/api/v3/feed/calendar.ics?apikey=${encodeURIComponent(
    apiKey
  )}&tz=${encodeURIComponent(effectiveTimezone)}&lang=${encodeURIComponent(
    locale
  )}${showUnmonitored ? '&unmonitored=true' : ''}`;

  const handleCopyIcal = async () => {
    try {
      await navigator.clipboard.writeText(icalUrl);
    } catch {
      // ignore sandbox clipboard errors
    }
    setCopiedIcal(true);
    onNotify(tr('iCal 日历订阅链接已复制', 'iCal feed URL copied to clipboard'));
    window.setTimeout(() => setCopiedIcal(false), 1800);
  };

  const renderEpisodeStatusText = (ep: Episode) => {
    switch (ep.status) {
      case 'downloaded':
        return ep.quality
          ? `${tr('已入库', 'Downloaded')} · ${ep.quality}`
          : tr('已入库', 'Downloaded');
      case 'downloading':
        return tr('下载中', 'Downloading');
      case 'missing':
        return tr('缺失待抓', 'Missing');
      case 'upcoming':
      default:
        return tr('即将播出', 'Upcoming');
    }
  };

  return (
    <div className="space-y-6">
      {/* Top Toolbar */}
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex flex-wrap items-center gap-2.5">
          {/* Month / Two-week navigation */}
          <div className="glass-control inline-flex items-center rounded-xl p-1">
            <button
              type="button"
              onClick={() => shiftPeriod(periodOffset - 1)}
              aria-label={
                gridMode === 'month'
                  ? tr('上个月', 'Previous month')
                  : tr('上一周期', 'Previous period')
              }
              className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
            >
              <ChevronLeft className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={() => {
                shiftPeriod(0);
                setSelectedDateIso(todayIso);
              }}
              className="px-3 py-1 text-xs font-semibold text-slate-800 hover:text-sky-600 whitespace-nowrap transition-colors"
            >
              {gridMode === 'month'
                ? tr('回到本月', 'This Month')
                : tr('回到本周', 'This Week')}
            </button>
            <button
              type="button"
              onClick={() => shiftPeriod(periodOffset + 1)}
              aria-label={
                gridMode === 'month'
                  ? tr('下个月', 'Next month')
                  : tr('下一周期', 'Next period')
              }
              className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
            >
              <ChevronRight className="h-4 w-4" />
            </button>
          </div>

          <h2 className="text-sm font-bold tracking-tight text-slate-900 tabular-nums px-1">
            {headerTitle}
          </h2>

          {/* Grid Mode Switcher: Month vs Two-Week */}
          <div
            role="group"
            aria-label={tr('日历视图模式', 'Calendar view mode')}
            className="glass-control inline-flex items-center rounded-xl p-0.5 text-xs"
          >
            <button
              type="button"
              onClick={() => handleChangeGridMode('month')}
              className={`rounded-lg px-2.5 py-1 font-medium transition-all ${
                gridMode === 'month'
                  ? 'glass-active-pill text-slate-900 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr('月历', 'Month')}
            </button>
            <button
              type="button"
              onClick={() => handleChangeGridMode('twoweeks')}
              className={`rounded-lg px-2.5 py-1 font-medium transition-all ${
                gridMode === 'twoweeks'
                  ? 'glass-active-pill text-slate-900 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr('双周', '2 Weeks')}
            </button>
          </div>

          {/* Week Start Switcher: Monday vs Sunday */}
          <div
            role="group"
            aria-label={tr('每周起始日', 'First day of week')}
            className="glass-control inline-flex items-center rounded-xl p-0.5 text-xs"
          >
            <button
              type="button"
              onClick={() => handleChangeWeekStart('monday')}
              className={`rounded-lg px-2.5 py-1 font-medium transition-all ${
                weekStart === 'monday'
                  ? 'glass-active-pill text-slate-900 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr('周一起始', 'Mon–Sun')}
            </button>
            <button
              type="button"
              onClick={() => handleChangeWeekStart('sunday')}
              className={`rounded-lg px-2.5 py-1 font-medium transition-all ${
                weekStart === 'sunday'
                  ? 'glass-active-pill text-slate-900 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr('周日起始', 'Sun–Sat')}
            </button>
          </div>

          {/* Live Timezone Clock Badge */}
          <span
            className="inline-flex items-center gap-1.5 rounded-xl border border-sky-500/20 bg-sky-500/[0.07] px-2.5 py-1 text-[11px] font-medium text-sky-700"
            title={
              dateMode === 'timezone'
                ? tr(
                    `当前按 ${effectiveTimezone} (${tzOffsetLabel}) 换算当地播出日期与时刻`,
                    `Broadcast dates and times are projected into ${effectiveTimezone} (${tzOffsetLabel})`
                  )
                : tr(
                    `当前按剧集原始首播日期排布（今天日期基准：${effectiveTimezone}）`,
                    `Arranged by original premiere date (Today anchored to ${effectiveTimezone})`
                  )
            }
          >
            <Clock className="h-3 w-3 shrink-0" />
            <span>{getTimezoneShortLabel(effectiveTimezone)}</span>
            <span className="font-mono opacity-80">{tzOffsetLabel}</span>
            <span className="font-mono font-semibold tabular-nums">
              {liveClock}
            </span>
          </span>

          {onChangeTimezone && browserTimezone && hasBrowserTzOffsetDiff && (
            <button
              type="button"
              onClick={() => onChangeTimezone(browserTimezone)}
              className="inline-flex items-center gap-1 rounded-xl border border-amber-500/30 bg-amber-500/10 px-2.5 py-1 text-[11px] font-medium text-amber-700 hover:bg-amber-500/20 transition-colors"
              title={tr(
                `检测到当前设备系统时区为 ${browserTimezone}，与日历设定时区 (${effectiveTimezone}) 不同，点击一键对齐本机日历`,
                `Device timezone (${browserTimezone}) differs from calendar timezone (${effectiveTimezone}). Click to align.`
              )}
            >
              <Globe className="h-3 w-3 shrink-0" />
              {tr(
                `同步本机时区 (${browserTimezone})`,
                `Sync Local TZ (${browserTimezone})`
              )}
            </button>
          )}
        </div>

        {/* Right Controls */}
        <div className="flex flex-wrap items-center gap-2.5 text-xs text-slate-600">
          {/* Date Projection Mode: Local Timezone vs Original Air Date */}
          <div
            role="group"
            aria-label={tr('日期对齐方式', 'Date alignment mode')}
            className="glass-control inline-flex items-center rounded-xl p-0.5 text-xs"
          >
            <button
              type="button"
              onClick={() => handleChangeDateMode('timezone')}
              title={tr(
                '将海外晚间首播时间自动换算至当前所选时区（如美剧周日晚首播 → 北京时间周一上午）',
                'Convert overseas prime-time broadcasts into selected timezone'
              )}
              className={`rounded-lg px-2.5 py-1 font-medium transition-all ${
                dateMode === 'timezone'
                  ? 'glass-active-pill text-slate-900 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr('按时区换算', 'Local TZ')}
            </button>
            <button
              type="button"
              onClick={() => handleChangeDateMode('origin')}
              title={tr(
                '严格按 TMDB / 豆瓣原始首播日历日期显示，不跨天偏移',
                'Match exact TMDB / Douban premiere calendar date without day shift'
              )}
              className={`rounded-lg px-2.5 py-1 font-medium transition-all ${
                dateMode === 'origin'
                  ? 'glass-active-pill text-slate-900 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr('原首播日', 'Origin Date')}
            </button>
          </div>

          {onChangeTimezone && (
            <div className="w-56 sm:w-64">
              <GlassSelect
                size="sm"
                align="right"
                value={effectiveTimezone}
                ariaLabel={tr('播出日历时区', 'Broadcast Calendar Timezone')}
                onChange={(nextTz) => onChangeTimezone(nextTz)}
                options={tzOptions}
                className="w-full"
              />
            </div>
          )}

          <label className="inline-flex items-center gap-2 cursor-pointer text-slate-700 select-none">
            <input
              type="checkbox"
              checked={showUnmonitored}
              onChange={(e) => setShowUnmonitored(e.target.checked)}
              className="h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
            />
            {tr('显示未监控剧集', 'Include unmonitored')}
          </label>

          <button
            type="button"
            onClick={() => setShowIcalPanel((v) => !v)}
            className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
          >
            <CalendarPlus className="h-3.5 w-3.5" />
            {tr('iCal 订阅', 'iCal Feed')}
          </button>
        </div>
      </div>

      {/* iCal Feed Drawer */}
      <AnimatePresence>
        {showIcalPanel && (
          <motion.div
            initial={{ opacity: 0, y: -8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: -6 }}
            className="glass-panel rounded-2xl p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3"
          >
            <div className="min-w-0 flex-1">
              <p className="text-xs font-semibold text-slate-900">
                {tr(
                  `RFC 5545 标准日历订阅源（已绑定时区 ${effectiveTimezone}，支持 Apple 日历 / Google Calendar / Outlook）`,
                  `RFC 5545 iCalendar Subscription (${effectiveTimezone} · Apple Calendar / Google Calendar / Outlook)`
                )}
              </p>
              <p className="mt-1 font-mono text-xs text-slate-600 truncate">
                {icalUrl}
              </p>
            </div>
            <button
              type="button"
              onClick={handleCopyIcal}
              className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white shrink-0"
            >
              {copiedIcal ? (
                <>
                  <Check className="h-3.5 w-3.5" />
                  {tr('已复制', 'Copied')}
                </>
              ) : (
                <>
                  <Copy className="h-3.5 w-3.5" />
                  {tr('复制订阅链接', 'Copy Feed URL')}
                </>
              )}
            </button>
          </motion.div>
        )}
      </AnimatePresence>

      {/* Aligned 7-Column Calendar Grid (Each day cell renders AT MOST 1 TV series + overflow count) */}
      <section
        aria-label={tr('播出日历网格', 'Broadcast calendar grid')}
        className="glass-panel overflow-hidden rounded-2xl"
      >
        <div className="overflow-x-auto">
          <div style={{ minWidth: 680 }}>
            {/* Fixed 7-Column Weekday Header Bar */}
            <div className="grid grid-cols-7 border-b border-slate-900/10 bg-slate-900/[0.02]">
              {orderedWeekdayHeaders.map((wh) => (
                <div
                  key={wh.weekdayIndex}
                  className={`px-3 py-2.5 text-center text-xs font-semibold tracking-wide ${
                    wh.isWeekend ? 'text-sky-700' : 'text-slate-600'
                  }`}
                >
                  {wh.label}
                </div>
              ))}
            </div>

            {/* 7-Column Calendar Cells */}
            <motion.div
              key={`${gridMode}-${weekStart}-${periodOffset}-${effectiveTimezone}-${dateMode}`}
              initial={
                hasShifted ? { x: slideDirection * 56, opacity: 0.92 } : false
              }
              animate={{ x: 0, opacity: 1 }}
              transition={{
                type: 'spring',
                stiffness: 360,
                damping: 34,
                mass: 0.85,
              }}
              className="grid grid-cols-7 -mr-px -mb-px"
            >
              {days.map((day) => {
                const dayGroups = groupsByDate.get(day.iso) ?? [];
                const featuredGroup = dayGroups[0] ?? null;
                const extraSeriesCount = Math.max(0, dayGroups.length - 1);
                const totalEpisodesOnDay = dayGroups.reduce(
                  (sum, g) => sum + g.episodes.length,
                  0
                );
                const isSelected = day.iso === selectedDateIso;

                const featuredTitle = featuredGroup
                  ? locale === 'en-US' && featuredGroup.series.originalTitle
                    ? featuredGroup.series.originalTitle
                    : featuredGroup.series.title
                  : '';

                const showMonthPrefix =
                  day.dayOfMonth === 1 ||
                  gridMode === 'twoweeks' ||
                  (activeMonthMeta !== null && !day.isCurrentMonth);

                return (
                  <div
                    key={day.iso}
                    role="button"
                    tabIndex={0}
                    style={{ minHeight: gridMode === 'month' ? 116 : 132 }}
                    onClick={() => handleSelectDay(day.iso)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        handleSelectDay(day.iso);
                      }
                    }}
                    aria-pressed={isSelected}
                    className={`group relative flex flex-col border-r border-b border-slate-900/10 p-2.5 text-left transition-colors cursor-pointer select-none ${
                      !day.isCurrentMonth
                        ? 'bg-slate-900/[0.02] opacity-50 hover:opacity-80'
                        : day.isToday
                          ? 'bg-sky-500/[0.08]'
                          : 'bg-transparent hover:bg-slate-900/[0.03]'
                    } ${
                      isSelected
                        ? 'ring-2 ring-inset ring-sky-500 bg-sky-500/[0.07]'
                        : ''
                    }`}
                  >
                    {/* Cell Date Header */}
                    <div className="flex items-center justify-between gap-1">
                      <span
                        className={`inline-flex items-center gap-1 font-mono text-xs tabular-nums ${
                          day.isToday
                            ? 'rounded-full bg-sky-500 px-2 py-0.5 font-bold text-white shadow-xs'
                            : isSelected
                              ? 'font-bold text-sky-700'
                              : day.isCurrentMonth
                                ? 'font-medium text-slate-700'
                                : 'text-slate-400'
                        }`}
                      >
                        <span>
                          {showMonthPrefix
                            ? `${day.month}/${day.dayOfMonth}`
                            : day.dayOfMonth}
                        </span>
                        {day.isToday && (
                          <span className="font-sans text-[10px] font-semibold">
                            {tr('今天', 'Today')}
                          </span>
                        )}
                      </span>

                      {dayGroups.length > 0 && featuredGroup && (
                        <span
                          className="inline-flex items-center gap-1 rounded-full bg-slate-900/[0.05] px-1.5 py-0.5 font-mono text-[10px] font-medium tabular-nums text-slate-600"
                          title={tr(
                            `当日共 ${dayGroups.length} 部剧集、${totalEpisodesOnDay} 集排期`,
                            `${dayGroups.length} series (${totalEpisodesOnDay} episodes) on this day`
                          )}
                        >
                          <span
                            className={`h-1.5 w-2 rounded-full ${statusDotClass(
                              featuredGroup.dominantStatus
                            )}`}
                          />
                          {dayGroups.length}
                          {tr('部', '')}
                        </span>
                      )}
                    </div>

                    {/* Cell Body: Strictly AT MOST ONE series card */}
                    <div className="mt-2 flex-1 flex flex-col justify-between gap-1.5">
                      {!featuredGroup ? (
                        gridMode === 'twoweeks' ? (
                          <p className="text-[11px] text-slate-400 pt-1">
                            {tr('无排期', 'No airings')}
                          </p>
                        ) : null
                      ) : (
                        <>
                          <div
                            className="glass-subcard rounded-xl px-2.5 py-1.5 space-y-0.5"
                            title={`${featuredTitle} · ${featuredGroup.episodeSummaryCode}${
                              featuredGroup.primaryTime
                                ? ` (${featuredGroup.primaryTime})`
                                : ''
                            }`}
                          >
                            <div className="flex items-center justify-between gap-1">
                              <span className="inline-flex items-center gap-1.5 min-w-0 flex-1">
                                <span
                                  className={`h-2 w-2 shrink-0 rounded-full ${statusDotClass(
                                    featuredGroup.dominantStatus
                                  )}`}
                                />
                                <span className="truncate text-xs font-semibold text-slate-900">
                                  {featuredTitle}
                                </span>
                              </span>
                              {featuredGroup.primaryTime && (
                                <span className="shrink-0 font-mono text-[10px] tabular-nums text-slate-500">
                                  {featuredGroup.primaryTime}
                                </span>
                              )}
                            </div>

                            <div className="flex items-center justify-between gap-1 text-[10px] text-slate-500">
                              <span className="font-mono text-slate-700 truncate">
                                {featuredGroup.episodeSummaryCode}
                                {featuredGroup.episodes.length > 1
                                  ? ` (${featuredGroup.episodes.length}${tr('集', 'ep')})`
                                  : featuredGroup.episodes[0]?.episode.title
                                    ? ` ${localizeText(featuredGroup.episodes[0].episode.title)}`
                                    : ''}
                              </span>
                              {featuredGroup.dayShift !== 0 && (
                                <span className="shrink-0 rounded bg-sky-500/12 px-1 font-mono text-[9px] font-semibold text-sky-700">
                                  {featuredGroup.dayShift > 0
                                    ? `+${featuredGroup.dayShift}${tr('天', 'd')}`
                                    : `${featuredGroup.dayShift}${tr('天', 'd')}`}
                                </span>
                              )}
                            </div>
                          </div>

                          {extraSeriesCount > 0 && (
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                handleSelectDay(day.iso, true);
                              }}
                              className="w-full rounded-lg border border-sky-500/20 bg-sky-500/10 hover:bg-sky-500/20 px-2 py-0.5 text-center text-[10px] font-semibold text-sky-700 transition-colors truncate"
                            >
                              {tr(
                                `+ 还有 ${extraSeriesCount} 部剧集 · 查看下方列表`,
                                `+ ${extraSeriesCount} more series · View list`
                              )}
                            </button>
                          )}
                        </>
                      )}
                    </div>
                  </div>
                );
              })}
            </motion.div>
          </div>
        </div>
      </section>

      {/* Bottom Section: Detailed Calendar Schedule List */}
      <section
        ref={scheduleListRef}
        aria-label={tr('播出日历排期列表', 'Broadcast calendar schedule list')}
        className="glass-panel rounded-2xl overflow-hidden"
      >
        <div className="flex flex-col gap-3 border-b border-slate-900/10 px-5 py-4 lg:flex-row lg:items-center lg:justify-between">
          <div className="flex flex-wrap items-center gap-3">
            <div className="inline-flex items-center gap-2">
              <CalendarDays className="h-4 w-4 text-sky-600 shrink-0" />
              <h3 className="text-sm font-bold text-slate-900">
                {tr('播出日历列表', 'Calendar Schedule List')}
              </h3>
            </div>

            {/* Scope Toggle: Selected Day vs Period List */}
            <div
              role="group"
              aria-label={tr('排期列表范围', 'Schedule list scope')}
              className="glass-control inline-flex items-center rounded-xl p-0.5 text-xs"
            >
              <button
                type="button"
                onClick={() => {
                  setListScope('day');
                  setUserPickedScope(true);
                }}
                className={`rounded-lg px-3 py-1 font-medium transition-all ${
                  listScope === 'day'
                    ? 'glass-active-pill text-slate-900 font-semibold'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                {tr('所选日期', 'Selected Day')} ({selectedDayMeta.month}/
                {selectedDayMeta.dayOfMonth} · {selectedDayGroups.length}
                {tr('部', '')})
              </button>
              <button
                type="button"
                onClick={() => {
                  setListScope('period');
                  setUserPickedScope(true);
                }}
                className={`rounded-lg px-3 py-1 font-medium transition-all ${
                  listScope === 'period'
                    ? 'glass-active-pill text-slate-900 font-semibold'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                {gridMode === 'month'
                  ? tr('本月全部排期', 'Full Month List')
                  : tr('双周全部排期', 'Full 2-Week List')}{' '}
                ({periodTotals.totalEpisodes}
                {tr('集', '')})
              </button>
            </div>

            {listScope === 'day' && (
              <div className="inline-flex items-center gap-1 text-xs text-slate-500">
                <button
                  type="button"
                  onClick={() =>
                    handleSelectDay(addDaysIso(selectedDateIso, -1))
                  }
                  aria-label={tr('前一天', 'Previous day')}
                  className="glass-control rounded-lg p-1 text-slate-600 hover:text-slate-900"
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                </button>
                <span className="px-1.5 font-mono text-xs font-medium text-slate-700 tabular-nums">
                  {selectedDayMeta.iso} {selectedDayMeta.weekdayLabel}
                  {selectedDayMeta.isToday ? ` · ${tr('今天', 'Today')}` : ''}
                </span>
                <button
                  type="button"
                  onClick={() =>
                    handleSelectDay(addDaysIso(selectedDateIso, 1))
                  }
                  aria-label={tr('后一天', 'Next day')}
                  className="glass-control rounded-lg p-1 text-slate-600 hover:text-slate-900"
                >
                  <ChevronRight className="h-3.5 w-3.5" />
                </button>
              </div>
            )}
          </div>

          {/* Status Filter Pills */}
          <div className="flex flex-wrap items-center gap-1.5 text-xs">
            <ListFilter className="h-3.5 w-3.5 text-slate-400 shrink-0" />
            {(
              [
                { id: 'all', label: tr('全部', 'All') },
                { id: 'upcoming', label: tr('即将播出', 'Upcoming') },
                { id: 'missing', label: tr('缺失待抓', 'Missing') },
                { id: 'downloading', label: tr('下载中', 'Downloading') },
                { id: 'downloaded', label: tr('已入库', 'Downloaded') },
              ] as const
            ).map((f) => {
              const active = statusFilter === f.id;
              return (
                <button
                  key={f.id}
                  type="button"
                  onClick={() => setStatusFilter(f.id)}
                  className={`rounded-lg px-2.5 py-1 text-xs font-medium transition-colors ${
                    active
                      ? 'glass-nav-active text-sky-700 font-semibold'
                      : 'glass-control text-slate-600 hover:text-slate-900'
                  }`}
                >
                  {f.label}
                </button>
              );
            })}
          </div>
        </div>

        {/* Schedule List Body */}
        <div className="divide-y divide-slate-900/[0.07]">
          {visibleScheduleSections.length === 0 ||
          visibleScheduleSections.every((sec) => sec.groups.length === 0) ? (
            <div className="px-6 py-12 text-center space-y-3">
              <p className="text-sm font-medium text-slate-600">
                {listScope === 'day'
                  ? tr(
                      `${selectedDayMeta.iso} (${selectedDayMeta.weekdayLabel}) 暂无符合筛选条件的播出排期`,
                      `No scheduled airings on ${selectedDayMeta.iso} (${selectedDayMeta.weekdayLabel})`
                    )
                  : tr(
                      '当前日历周期内暂无符合筛选条件的剧集播出排期',
                      'No scheduled airings in the current calendar period'
                    )}
              </p>

              <div className="flex flex-wrap items-center justify-center gap-2.5">
                {listScope === 'day' && periodDayEntries.length > 0 && (
                  <button
                    type="button"
                    onClick={() => {
                      setListScope('period');
                      setUserPickedScope(true);
                    }}
                    className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-medium text-sky-700"
                  >
                    <CalendarDays className="h-3.5 w-3.5" />
                    {tr(
                      `查看当期全部排期（共 ${periodTotals.uniqueSeries} 部 / ${periodTotals.totalEpisodes} 集）`,
                      `View all ${periodTotals.totalEpisodes} airings in this period`
                    )}
                  </button>
                )}

                {!showUnmonitored && hiddenUnmonitoredInPeriod > 0 && (
                  <button
                    type="button"
                    onClick={() => setShowUnmonitored(true)}
                    className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-medium text-amber-700"
                  >
                    <Eye className="h-3.5 w-3.5" />
                    {tr(
                      `当前周期内有 ${hiddenUnmonitoredInPeriod} 集未监控剧集已隐藏，点击显示`,
                      `Show ${hiddenUnmonitoredInPeriod} hidden unmonitored episode(s)`
                    )}
                  </button>
                )}

                {statusFilter !== 'all' && (
                  <button
                    type="button"
                    onClick={() => setStatusFilter('all')}
                    className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-medium text-slate-700"
                  >
                    {tr('重置状态筛选', 'Clear status filter')}
                  </button>
                )}
              </div>
            </div>
          ) : (
            visibleScheduleSections.map((section) => {
              const sectionEpisodeCount = section.groups.reduce(
                (acc, g) => acc + g.episodes.length,
                0
              );
              return (
                <div key={section.iso} className="p-4 sm:p-5 space-y-3">
                  {/* Day Group Header */}
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="inline-flex items-center gap-2">
                      <span
                        className={`font-mono text-xs font-bold tabular-nums px-2.5 py-0.5 rounded-full ${
                          section.isToday
                            ? 'bg-sky-500 text-white'
                            : 'bg-slate-900/[0.06] text-slate-800'
                        }`}
                      >
                        {section.iso}
                      </span>
                      <span className="text-xs font-semibold text-slate-700">
                        {section.weekdayLabel}
                        {section.isToday ? ` · ${tr('今天', 'Today')}` : ''}
                      </span>
                    </div>
                    <span className="text-xs text-slate-500 font-mono tabular-nums">
                      {tr(
                        `共 ${section.groups.length} 部剧集 · ${sectionEpisodeCount} 集`,
                        `${section.groups.length} series · ${sectionEpisodeCount} ep(s)`
                      )}
                    </span>
                  </div>

                  {/* Series Items for This Date */}
                  <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
                    {section.groups.map((group) => {
                      const s = group.series;
                      const displayTitle =
                        locale === 'en-US' && s.originalTitle
                          ? s.originalTitle
                          : s.title;
                      const slot = group.primarySlot;
                      const shiftBadge =
                        group.dayShift !== 0
                          ? group.dayShift > 0
                            ? tr(`+${group.dayShift}天`, `+${group.dayShift}d`)
                            : tr(`${group.dayShift}天`, `${group.dayShift}d`)
                          : null;
                      const originHint =
                        slot &&
                        s.mediaType !== 'movie' &&
                        (dateMode === 'origin' ||
                          slot.originTimezone !== slot.targetTimezone)
                          ? tr(
                              `原首播 ${slot.originDateIso} ${slot.originTime} (${slot.originTimezone})`,
                              `Origin ${slot.originDateIso} ${slot.originTime} (${slot.originTimezone})`
                            )
                          : null;

                      const singleEp =
                        group.episodes.length === 1
                          ? group.episodes[0].episode
                          : null;

                      return (
                        <div
                          key={`${section.iso}-${s.id}`}
                          className="glass-subcard rounded-2xl p-3.5 flex items-start gap-3.5"
                        >
                          {/* Poster Thumbnail */}
                          <button
                            type="button"
                            onClick={() => onSelectSeries(s.id)}
                            className="w-12 aspect-[2/3] shrink-0 overflow-hidden rounded-lg ring-1 ring-slate-900/12 hover:opacity-80 transition-opacity"
                            aria-label={displayTitle}
                          >
                            <SeriesPoster
                              posterKey={s.posterKey}
                              posterUrl={s.posterUrl}
                              enableImageProxy={enableImageProxy}
                              title={displayTitle}
                              originalTitle={s.originalTitle}
                              year={s.year}
                              network={s.network}
                              mediaType={s.mediaType}
                              accentHue={s.accentHue}
                              className="h-full w-full"
                            />
                          </button>

                          {/* Series & Episode Info */}
                          <div className="min-w-0 flex-1 space-y-1.5">
                            <div className="flex items-start justify-between gap-2">
                              <div className="min-w-0 flex-1">
                                <button
                                  type="button"
                                  onClick={() => onSelectSeries(s.id)}
                                  className="block w-full text-left text-sm font-bold text-slate-900 hover:text-sky-600 truncate transition-colors"
                                >
                                  {displayTitle}
                                </button>
                                <p className="text-[11px] text-slate-500 truncate">
                                  {[s.network, s.originCountry]
                                    .filter(Boolean)
                                    .join(' · ')}
                                  {!s.monitored
                                    ? ` · ${tr('未监控', 'Unmonitored')}`
                                    : ''}
                                </p>
                              </div>

                              <div className="flex items-center gap-1.5 shrink-0">
                                {group.primaryTime && (
                                  <span
                                    title={originHint ?? undefined}
                                    className="inline-flex items-center gap-1 rounded-lg bg-slate-900/[0.05] px-2 py-0.5 font-mono text-xs font-semibold tabular-nums text-slate-700"
                                  >
                                    <Clock className="h-3 w-3 text-sky-600" />
                                    {group.primaryTime}
                                  </span>
                                )}
                                {shiftBadge && (
                                  <span
                                    title={originHint ?? undefined}
                                    className="rounded-md bg-sky-500/12 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-sky-700"
                                  >
                                    {shiftBadge}
                                  </span>
                                )}
                              </div>
                            </div>

                            {singleEp ? (
                              <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                                <p className="text-xs text-slate-700 min-w-0 truncate">
                                  <span className="font-mono font-semibold text-slate-900">
                                    {formatEpisodeCode(
                                      singleEp.seasonNumber,
                                      singleEp.episodeNumber
                                    )}
                                  </span>{' '}
                                  <span>{localizeText(singleEp.title)}</span>
                                </p>

                                <div className="flex items-center gap-1.5 shrink-0">
                                  <span
                                    className={`inline-flex items-center rounded-md border px-2 py-0.5 text-[11px] font-medium ${statusBadgeStyle(
                                      singleEp.status
                                    )}`}
                                  >
                                    {renderEpisodeStatusText(singleEp)}
                                  </span>

                                  {canEdit && singleEp.status === 'missing' && (
                                    <>
                                      {onAutoSearchEpisode && (
                                        <button
                                          type="button"
                                          onClick={() =>
                                            onAutoSearchEpisode(
                                              s.id,
                                              singleEp.id
                                            )
                                          }
                                          className="glass-control inline-flex items-center gap-1 rounded-lg px-2 py-0.5 text-[11px] font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
                                          title={tr(
                                            '自动检索并推送最佳资源',
                                            'Auto search best release'
                                          )}
                                        >
                                          <Search className="h-3 w-3" />
                                          {tr('自动', 'Auto')}
                                        </button>
                                      )}
                                      <button
                                        type="button"
                                        onClick={() =>
                                          onOpenInteractiveSearch(s, singleEp)
                                        }
                                        className="glass-control inline-flex items-center gap-1 rounded-lg px-2 py-0.5 text-[11px] font-medium text-slate-700 hover:text-sky-700"
                                        title={tr(
                                          '交互式手动挑选资源',
                                          'Interactive release search'
                                        )}
                                      >
                                        <UserSearch className="h-3 w-3" />
                                        {tr('检索', 'Search')}
                                      </button>
                                    </>
                                  )}
                                </div>
                              </div>
                            ) : (
                              /* Multi-episode airing on the same day for this series */
                              <div className="space-y-1.5 pt-0.5">
                                <div className="flex items-center justify-between text-xs">
                                  <span className="font-mono font-semibold text-slate-800">
                                    {group.episodeSummaryCode} ·{' '}
                                    {tr(
                                      `当日连更 ${group.episodes.length} 集`,
                                      `${group.episodes.length} episodes airing`
                                    )}
                                  </span>
                                </div>
                                <div className="flex flex-wrap gap-1.5 max-h-36 overflow-y-auto pr-1">
                                  {group.episodes.map(({ episode: ep }) => {
                                    const code = formatEpisodeCode(
                                      ep.seasonNumber,
                                      ep.episodeNumber
                                    );
                                    return (
                                      <div
                                        key={ep.id}
                                        className={`inline-flex items-center gap-1.5 rounded-lg border px-2 py-0.5 text-[11px] ${statusBadgeStyle(
                                          ep.status
                                        )}`}
                                      >
                                        <span className="font-mono font-semibold">
                                          {code}
                                        </span>
                                        <span className="max-w-[160px] truncate opacity-90">
                                          {localizeText(ep.title)}
                                        </span>
                                        {canEdit && ep.status === 'missing' && (
                                          <button
                                            type="button"
                                            onClick={() =>
                                              onOpenInteractiveSearch(s, ep)
                                            }
                                            className="ml-0.5 inline-flex items-center gap-0.5 rounded bg-sky-500/15 px-1.5 py-0.5 font-medium text-sky-700 hover:bg-sky-500/25"
                                            title={tr(
                                              `检索 ${displayTitle} ${code}`,
                                              `Search ${displayTitle} ${code}`
                                            )}
                                          >
                                            <Search className="h-2.5 w-2.5" />
                                            {tr('检索', 'Search')}
                                          </button>
                                        )}
                                      </div>
                                    );
                                  })}
                                </div>
                              </div>
                            )}

                            {originHint && (
                              <p className="text-[10px] text-slate-400 font-mono truncate">
                                {originHint}
                              </p>
                            )}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </div>
              );
            })
          )}
        </div>
      </section>
    </div>
  );
}
