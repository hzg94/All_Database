import { useEffect, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion } from 'motion/react';
import {
  CalendarDays,
  CalendarPlus,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  Globe,
  List,
  Search,
  UserSearch,
  X,
} from 'lucide-react';
import type { Episode, EpisodeStatus, Series } from '@/types';
import { formatEpisodeCode } from '@/lib/helpers';
import {
  buildCalendarDays,
  type CalendarDateMode,
  type CalendarDayCell,
  type CalendarRangeMode,
  type CalendarStatusFilter,
  type CalendarViewMode,
  type CalendarWeekStart,
  computeRangeStatusCounts,
  formatCalendarRangeLabel,
  getGridFoldPolicy,
  groupDayEpisodes,
  projectCalendarEpisodes,
  readStoredChoice,
  type SeriesDayGroup,
  writeStoredValue,
} from '@/lib/calendar';
import {
  formatClockInTimezone,
  getTimezoneOffsetLabel,
  getTimezoneOffsetMinutes,
  getTodayIsoInTimezone,
  isValidTimezone,
  normalizeTimezone,
} from '@/lib/timezone';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { useI18n } from '@/i18n/context';
import { GlassSelect } from './GlassSelect';
import { SeriesPoster } from './SeriesPoster';

interface CalendarViewProps {
  series: Series[];
  apiKey: string;
  canEdit: boolean;
  timezone?: string;
  enableImageProxy?: boolean;
  onChangeTimezone?: (nextTimezone: string) => void;
  onSelectSeries: (seriesId: string) => void;
  onAutoSearchEpisode?: (seriesId: string, episodeId: string) => void;
  onOpenInteractiveSearch: (series: Series, episode: Episode) => void;
  onNotify: (msg: string) => void;
}

const RANGE_MODES: readonly CalendarRangeMode[] = ['week', 'twoWeek', 'month'];
const VIEW_MODES: readonly CalendarViewMode[] = ['grid', 'agenda'];
const WEEK_STARTS: readonly CalendarWeekStart[] = ['monday', 'sunday'];
const DATE_MODES: readonly CalendarDateMode[] = ['timezone', 'origin'];
const STORAGE_RANGE_KEY = 'jumai-calendar-range';
const STORAGE_VIEW_KEY = 'jumai-calendar-view';
const STORAGE_WEEK_START = 'jumai-calendar-week-start';
const STORAGE_DATE_MODE = 'jumai-calendar-date-mode';
const AGENDA_DAY_FOLD_LIMIT = 9;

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

interface StatusVisualMeta {
  label: string;
  shortLabel: string;
  barClass: string;
  dotClass: string;
  textClass: string;
  pillClass: string;
}

export function CalendarView({
  series,
  apiKey,
  canEdit,
  timezone,
  enableImageProxy = true,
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

  const [rangeMode, setRangeMode] = useState<CalendarRangeMode>(() =>
    readStoredChoice(STORAGE_RANGE_KEY, RANGE_MODES, 'twoWeek')
  );
  const [viewMode, setViewMode] = useState<CalendarViewMode>(() =>
    readStoredChoice(STORAGE_VIEW_KEY, VIEW_MODES, 'grid')
  );
  const [weekStart, setWeekStart] = useState<CalendarWeekStart>(() =>
    readStoredChoice(
      STORAGE_WEEK_START,
      WEEK_STARTS,
      locale === 'en-US' ? 'sunday' : 'monday'
    )
  );
  const [dateMode, setDateMode] = useState<CalendarDateMode>(() =>
    readStoredChoice(STORAGE_DATE_MODE, DATE_MODES, 'timezone')
  );
  const [periodOffset, setPeriodOffset] = useState(0);
  const [periodDirection, setPeriodDirection] = useState<1 | -1>(1);
  const [hasShifted, setHasShifted] = useState(false);

  const [statusFilter, setStatusFilter] = useState<CalendarStatusFilter>('all');
  const [searchQuery, setSearchQuery] = useState('');
  const [showUnmonitored, setShowUnmonitored] = useState(false);
  const [showIcalPanel, setShowIcalPanel] = useState(false);
  const [copiedIcal, setCopiedIcal] = useState(false);

  const [expandedGroupKeys, setExpandedGroupKeys] = useState<Set<string>>(
    () => new Set()
  );
  const [expandedAgendaDays, setExpandedAgendaDays] = useState<Set<string>>(
    () => new Set()
  );
  const [detailDayIso, setDetailDayIso] = useState<string | null>(null);

  const [bindRangeTabs, rangeRect, rangeAnimate] =
    useSlidingIndicator(rangeMode);
  const [bindViewTabs, viewRect, viewAnimate] = useSlidingIndicator(viewMode);

  const handleRangeChange = (next: CalendarRangeMode) => {
    if (next === rangeMode) return;
    setRangeMode(next);
    writeStoredValue(STORAGE_RANGE_KEY, next);
    setPeriodOffset(0);
    setHasShifted(false);
    setDetailDayIso(null);
  };

  const handleViewChange = (next: CalendarViewMode) => {
    if (next === viewMode) return;
    setViewMode(next);
    writeStoredValue(STORAGE_VIEW_KEY, next);
    setHasShifted(false);
    setDetailDayIso(null);
  };

  const handleWeekStartChange = (next: CalendarWeekStart) => {
    if (next === weekStart) return;
    setWeekStart(next);
    writeStoredValue(STORAGE_WEEK_START, next);
    setHasShifted(false);
    setDetailDayIso(null);
  };

  const handleDateModeChange = (next: CalendarDateMode) => {
    if (next === dateMode) return;
    setDateMode(next);
    writeStoredValue(STORAGE_DATE_MODE, next);
    setHasShifted(false);
    setDetailDayIso(null);
  };

  const shiftPeriod = (next: number) => {
    setPeriodDirection(next >= periodOffset ? 1 : -1);
    setHasShifted(true);
    setPeriodOffset(next);
  };

  const toggleGroupExpanded = (groupKey: string) => {
    setExpandedGroupKeys((prev) => {
      const next = new Set(prev);
      if (next.has(groupKey)) {
        next.delete(groupKey);
      } else {
        next.add(groupKey);
      }
      return next;
    });
  };

  const toggleAgendaDayExpanded = (dayIso: string) => {
    setExpandedAgendaDays((prev) => {
      const next = new Set(prev);
      if (next.has(dayIso)) {
        next.delete(dayIso);
      } else {
        next.add(dayIso);
      }
      return next;
    });
  };

  useEffect(() => {
    if (!detailDayIso) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setDetailDayIso(null);
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [detailDayIso]);

  // Weekday headers derived from localized Sunday-first weekdayLabels
  const orderedWeekdays = useMemo(
    () =>
      weekStart === 'sunday'
        ? [
            weekdayLabels[0],
            weekdayLabels[1],
            weekdayLabels[2],
            weekdayLabels[3],
            weekdayLabels[4],
            weekdayLabels[5],
            weekdayLabels[6],
          ]
        : [
            weekdayLabels[1],
            weekdayLabels[2],
            weekdayLabels[3],
            weekdayLabels[4],
            weekdayLabels[5],
            weekdayLabels[6],
            weekdayLabels[0],
          ],
    [weekdayLabels, weekStart]
  );

  const days = useMemo(
    () =>
      buildCalendarDays(
        todayIso,
        periodOffset,
        rangeMode,
        orderedWeekdays,
        weekStart
      ),
    [todayIso, periodOffset, rangeMode, orderedWeekdays, weekStart]
  );

  const episodesByDate = useMemo(
    () =>
      projectCalendarEpisodes(series, {
        showUnmonitored,
        effectiveTimezone,
        query: searchQuery,
        dateMode,
      }),
    [series, showUnmonitored, effectiveTimezone, searchQuery, dateMode]
  );

  const rangeCounts = useMemo(
    () =>
      computeRangeStatusCounts(days, episodesByDate, rangeMode === 'month'),
    [days, episodesByDate, rangeMode]
  );

  const dayGroupsMap = useMemo(() => {
    const map = new Map<string, SeriesDayGroup[]>();
    for (const day of days) {
      const items = episodesByDate.get(day.iso);
      if (!items || items.length === 0) {
        map.set(day.iso, []);
        continue;
      }
      map.set(day.iso, groupDayEpisodes(items, statusFilter));
    }
    return map;
  }, [days, episodesByDate, statusFilter]);

  const agendaDays = useMemo(
    () =>
      days.filter((day) => {
        if (rangeMode === 'month' && !day.inCurrentMonth) return false;
        return (dayGroupsMap.get(day.iso)?.length ?? 0) > 0;
      }),
    [days, dayGroupsMap, rangeMode]
  );

  const visibleSummary = useMemo(() => {
    const uniqueSeries = new Set<string>();
    let episodeCount = 0;
    for (const day of days) {
      if (rangeMode === 'month' && !day.inCurrentMonth) continue;
      for (const g of dayGroupsMap.get(day.iso) ?? []) {
        uniqueSeries.add(g.series.id);
        episodeCount += g.episodes.length;
      }
    }
    return { seriesCount: uniqueSeries.size, episodeCount };
  }, [days, dayGroupsMap, rangeMode]);

  const rangeLabel = useMemo(
    () =>
      formatCalendarRangeLabel(
        days,
        rangeMode,
        periodOffset,
        todayIso,
        locale,
        tr('至', 'to')
      ),
    [days, rangeMode, periodOffset, todayIso, locale, tr]
  );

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

  const getStatusMeta = (status: EpisodeStatus): StatusVisualMeta => {
    switch (status) {
      case 'downloaded':
        return {
          label: tr('已入库', 'Downloaded', '已入庫'),
          shortLabel: tr('已入库', 'Ready', '已入庫'),
          barClass: 'bg-emerald-500',
          dotClass: 'bg-emerald-500',
          textClass: 'text-emerald-600',
          pillClass:
            'border-emerald-500/25 bg-emerald-500/10 text-emerald-700',
        };
      case 'missing':
        return {
          label: tr('缺失', 'Missing'),
          shortLabel: tr('缺失', 'Missing'),
          barClass: 'bg-amber-500',
          dotClass: 'bg-amber-500',
          textClass: 'text-amber-600',
          pillClass: 'border-amber-500/25 bg-amber-500/10 text-amber-700',
        };
      case 'downloading':
        return {
          label: tr('下载中', 'Downloading', '下載中'),
          shortLabel: tr('下载中', 'DL', '下載中'),
          barClass: 'bg-sky-500',
          dotClass: 'bg-sky-500',
          textClass: 'text-sky-600',
          pillClass: 'border-sky-500/25 bg-sky-500/10 text-sky-700',
        };
      case 'upcoming':
      default:
        return {
          label: tr('即将播出', 'Upcoming', '即將開播'),
          shortLabel: tr('待播', 'Soon', '待播'),
          barClass: 'bg-slate-400',
          dotClass: 'bg-slate-400',
          textClass: 'text-slate-500',
          pillClass: 'border-slate-400/25 bg-slate-500/10 text-slate-600',
        };
    }
  };

  const getDisplaySeriesTitle = (s: Series): string =>
    locale === 'en-US' && s.originalTitle ? s.originalTitle : s.title;

  const formatShiftBadge = (group: Pick<SeriesDayGroup, 'slot'>): string | null => {
    const slot = group.slot;
    if (!slot || slot.dayShift === 0) return null;
    return slot.dayShift > 0
      ? tr(`+${slot.dayShift}天`, `+${slot.dayShift}d`)
      : tr(`${slot.dayShift}天`, `${slot.dayShift}d`);
  };

  const formatSlotTooltip = (
    group: Pick<SeriesDayGroup, 'slot'>
  ): string | undefined => {
    const slot = group.slot;
    if (!slot) return undefined;
    return tr(
      `原首播: ${slot.originDateIso} ${slot.originTime} (${slot.originTimezone}) → 当前时区: ${slot.localDateIso} ${slot.localTime} (${slot.targetTimezone})`,
      `Original air: ${slot.originDateIso} ${slot.originTime} (${slot.originTimezone}) → Local: ${slot.localDateIso} ${slot.localTime} (${slot.targetTimezone})`
    );
  };

  const formatGroupStatusSummary = (group: SeriesDayGroup): string => {
    const total = group.episodes.length;
    if (total === 1) {
      return getStatusMeta(group.episodes[0].status).label;
    }
    const { counts } = group;
    if (counts.downloaded === total) {
      return tr(`全部已入库 (${total})`, `${total}/${total} ready`, `全部已入庫 (${total})`);
    }
    if (counts.missing === total) {
      return tr(`缺 ${total} 集`, `${total} missing`);
    }
    if (counts.downloading === total) {
      return tr(`下载中 · ${total} 集`, `${total} downloading`, `下載中 · ${total} 集`);
    }
    if (counts.upcoming === total) {
      return tr(`即将播出`, `Upcoming`, `即將開播`);
    }
    if (counts.missing > 0 && counts.downloaded > 0) {
      return tr(
        `入库 ${counts.downloaded}/${total} · 缺 ${counts.missing}`,
        `${counts.downloaded}/${total} · ${counts.missing} miss`,
        `入庫 ${counts.downloaded}/${total} · 缺 ${counts.missing}`
      );
    }
    if (counts.missing > 0) {
      return tr(
        `缺 ${counts.missing}/${total} 集`,
        `${counts.missing}/${total} missing`
      );
    }
    if (counts.downloading > 0) {
      return tr(
        `下载中 ${counts.downloading} · ${counts.downloaded}/${total}`,
        `${counts.downloading} DL · ${counts.downloaded}/${total}`,
        `下載中 ${counts.downloading} · ${counts.downloaded}/${total}`
      );
    }
    return tr(
      `已入库 ${counts.downloaded}/${total}`,
      `${counts.downloaded}/${total} ready`,
      `已入庫 ${counts.downloaded}/${total}`
    );
  };

  const foldPolicy = getGridFoldPolicy(rangeMode);
  const hasActiveFilter = statusFilter !== 'all' || searchQuery.trim() !== '';

  const clearFilters = () => {
    setStatusFilter('all');
    setSearchQuery('');
  };

  const detailDay: CalendarDayCell | null = useMemo(() => {
    if (!detailDayIso) return null;
    const found = days.find((d) => d.iso === detailDayIso);
    if (found) return found;
    const items = episodesByDate.get(detailDayIso);
    if (!items) return null;
    const [y, m, d] = detailDayIso.split('-').map(Number);
    const utc = new Date(Date.UTC(y, m - 1, d));
    return {
      iso: detailDayIso,
      year: y,
      month: m,
      dayOfMonth: d,
      weekday: weekdayLabels[utc.getUTCDay()] ?? '',
      isToday: detailDayIso === todayIso,
      inCurrentMonth: true,
    };
  }, [detailDayIso, days, episodesByDate, weekdayLabels, todayIso]);

  const detailDayGroups = useMemo(() => {
    if (!detailDay) return [];
    const fromMap = dayGroupsMap.get(detailDay.iso);
    if (fromMap) return fromMap;
    return groupDayEpisodes(
      episodesByDate.get(detailDay.iso) ?? [],
      statusFilter
    );
  }, [detailDay, dayGroupsMap, episodesByDate, statusFilter]);

  const statusTabs: Array<{
    id: CalendarStatusFilter;
    label: string;
    count: number;
    dotClass?: string;
  }> = [
    {
      id: 'all',
      label: tr('全部', 'All'),
      count: rangeCounts.all,
    },
    {
      id: 'missing',
      label: tr('缺失', 'Missing'),
      count: rangeCounts.missing,
      dotClass: 'bg-amber-500',
    },
    {
      id: 'downloading',
      label: tr('下载中', 'Downloading', '下載中'),
      count: rangeCounts.downloading,
      dotClass: 'bg-sky-500',
    },
    {
      id: 'downloaded',
      label: tr('已入库', 'Downloaded', '已入庫'),
      count: rangeCounts.downloaded,
      dotClass: 'bg-emerald-500',
    },
    {
      id: 'upcoming',
      label: tr('即将播出', 'Upcoming', '即將開播'),
      count: rangeCounts.upcoming,
      dotClass: 'bg-slate-400',
    },
  ];

  const renderSingleEpisodeSearchBtn = (
    s: Series,
    ep: Episode,
    compact = false
  ) => {
    if (!canEdit || ep.status !== 'missing') return null;
    const code = formatEpisodeCode(ep.seasonNumber, ep.episodeNumber);
    const displayTitle = getDisplaySeriesTitle(s);
    return (
      <div className="inline-flex items-center gap-0.5 shrink-0">
        {onAutoSearchEpisode && (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onAutoSearchEpisode(s.id, ep.id);
            }}
            aria-label={tr(
              `自动检索 ${displayTitle} ${code}`,
              `Auto search ${displayTitle} ${code}`,
              `自動搜尋 ${displayTitle} ${code}`
            )}
            title={tr(
              '自动检索并推送最佳资源',
              'Auto search best release'
            )}
            className={`inline-flex items-center gap-1 rounded-md font-medium text-sky-600 hover:bg-sky-500/12 hover:text-sky-700 transition-colors shrink-0 ${
              compact ? 'px-1.5 py-0.5 text-[10px]' : 'px-2 py-0.5 text-[11px]'
            }`}
          >
            <Search className="h-3 w-3" />
            {tr('自动', 'Auto')}
          </button>
        )}
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            setDetailDayIso(null);
            onOpenInteractiveSearch(s, ep);
          }}
          aria-label={tr(
            `检索 ${displayTitle} ${code}`,
            `Search ${displayTitle} ${code}`,
            `搜尋 ${displayTitle} ${code}`
          )}
          className={`inline-flex items-center gap-1 rounded-md font-medium text-sky-600 hover:bg-sky-500/12 hover:text-sky-700 transition-colors shrink-0 ${
            compact ? 'px-1.5 py-0.5 text-[10px]' : 'px-2 py-0.5 text-[11px]'
          }`}
        >
          <UserSearch className="h-3 w-3" />
          {tr('检索', 'Search', '搜尋')}
        </button>
      </div>
    );
  };

  const renderGroupCard = (
    dayIso: string,
    group: SeriesDayGroup,
    variant: 'grid' | 'agenda' | 'modal'
  ) => {
    const { series: s, episodes, dominantStatus, rangeCode } = group;
    const isMulti = episodes.length > 1;
    const singleEp = episodes[0];
    const displayTitle = getDisplaySeriesTitle(s);
    const dominantMeta = getStatusMeta(dominantStatus);
    const shiftBadge = formatShiftBadge(group);
    const slotTooltip = formatSlotTooltip(group);
    const groupKey = `${variant}:${dayIso}:${s.id}`;
    const isExpanded = expandedGroupKeys.has(groupKey);
    const missingEpisodes = episodes.filter((ep) => ep.status === 'missing');
    const quickMissingEp =
      missingEpisodes.length === 1 ? missingEpisodes[0] : null;

    if (variant === 'grid') {
      return (
        <div
          key={s.id}
          title={slotTooltip}
          className="glass-subcard relative overflow-hidden rounded-xl pl-2.5 pr-2 py-1.5"
        >
          <span
            aria-hidden="true"
            className={`absolute inset-y-1.5 left-1 w-[3px] rounded-full ${dominantMeta.barClass}`}
          />

          <div className="flex items-center justify-between gap-1.5">
            <button
              type="button"
              onClick={() => onSelectSeries(s.id)}
              className="block min-w-0 flex-1 text-left text-xs font-semibold text-slate-900 hover:text-sky-600 truncate transition-colors"
            >
              {displayTitle}
            </button>
            {group.localTime && (
              <span className="inline-flex items-center gap-0.5 shrink-0 font-mono text-[10px] font-medium tabular-nums text-slate-500">
                <span>{group.localTime}</span>
                {shiftBadge && (
                  <span className="rounded bg-sky-500/10 px-1 text-[9px] font-semibold text-sky-700">
                    {shiftBadge}
                  </span>
                )}
              </span>
            )}
          </div>

          {!isMulti && singleEp ? (
            <div className="mt-0.5 flex items-center justify-between gap-1.5">
              <p
                className="min-w-0 flex-1 truncate text-[11px] text-slate-600"
                title={`${rangeCode} ${localizeText(singleEp.title)}`}
              >
                <span className="font-mono font-medium text-slate-800">
                  {rangeCode}
                </span>{' '}
                <span>{localizeText(singleEp.title)}</span>
              </p>
              {canEdit && singleEp.status === 'missing' ? (
                renderSingleEpisodeSearchBtn(s, singleEp, true)
              ) : (
                <span
                  className={`shrink-0 text-[10px] font-medium ${dominantMeta.textClass}`}
                >
                  {dominantMeta.shortLabel}
                </span>
              )}
            </div>
          ) : (
            <>
              <div className="mt-0.5 flex items-center justify-between gap-1">
                <div className="min-w-0 flex-1 flex items-center gap-1.5 truncate">
                  <span className="font-mono text-[10px] font-semibold text-slate-800 shrink-0">
                    {rangeCode}
                  </span>
                  <span
                    className={`truncate text-[10px] font-medium ${dominantMeta.textClass}`}
                  >
                    {formatGroupStatusSummary(group)}
                  </span>
                </div>
                <div className="flex items-center gap-0.5 shrink-0">
                  {quickMissingEp &&
                    renderSingleEpisodeSearchBtn(s, quickMissingEp, true)}
                  <button
                    type="button"
                    onClick={() => toggleGroupExpanded(groupKey)}
                    aria-expanded={isExpanded}
                    className="inline-flex items-center gap-0.5 rounded-md px-1.5 py-0.5 text-[10px] font-medium text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
                  >
                    <span className="font-mono tabular-nums">
                      {tr(`${episodes.length}集`, `${episodes.length}e`)}
                    </span>
                    <ChevronDown
                      className={`h-3 w-3 transition-transform duration-150 ${
                        isExpanded ? 'rotate-180' : ''
                      }`}
                    />
                  </button>
                </div>
              </div>

              {isExpanded && (
                <div className="mt-1.5 max-h-40 overflow-y-auto border-t border-slate-900/10 pt-1.5 pr-0.5 space-y-1">
                  {episodes.map((ep) => {
                    const code = formatEpisodeCode(
                      ep.seasonNumber,
                      ep.episodeNumber
                    );
                    const epMeta = getStatusMeta(ep.status);
                    return (
                      <div
                        key={ep.id}
                        className="flex items-center justify-between gap-1.5 rounded-lg px-1.5 py-1 hover:bg-slate-900/[0.04]"
                      >
                        <div className="min-w-0 flex-1 flex items-center gap-1.5">
                          <span
                            className={`h-1.5 w-1.5 rounded-full shrink-0 ${epMeta.dotClass}`}
                          />
                          <span className="font-mono text-[10px] font-medium text-slate-800 shrink-0">
                            {code}
                          </span>
                          <span className="truncate text-[10px] text-slate-500">
                            {localizeText(ep.title)}
                          </span>
                        </div>
                        {canEdit && ep.status === 'missing' ? (
                          renderSingleEpisodeSearchBtn(s, ep, true)
                        ) : (
                          <span
                            className={`shrink-0 text-[10px] ${epMeta.textClass}`}
                          >
                            {epMeta.shortLabel}
                          </span>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </>
          )}
        </div>
      );
    }

    // Spacious card for Agenda view & Day Detail Modal
    const autoExpandInModal = variant === 'modal' && episodes.length <= 4;
    const showExpandedList = isMulti && (isExpanded || autoExpandInModal);

    return (
      <div
        key={s.id}
        title={slotTooltip}
        className="glass-subcard relative overflow-hidden rounded-xl p-2.5 pl-3.5"
      >
        <span
          aria-hidden="true"
          className={`absolute inset-y-2 left-1.5 w-[3px] rounded-full ${dominantMeta.barClass}`}
        />

        <div className="flex items-start gap-2.5">
          <button
            type="button"
            onClick={() => {
              setDetailDayIso(null);
              onSelectSeries(s.id);
            }}
            aria-label={tr(
              `查看 ${displayTitle} 详情`,
              `View ${displayTitle}`,
              `檢視 ${displayTitle} 詳情`
            )}
            className="w-9 aspect-[2/3] shrink-0 overflow-hidden rounded-md ring-1 ring-slate-900/10 dark:ring-white/15 shadow-sm"
          >
            <SeriesPoster
              posterKey={s.posterKey}
              posterUrl={s.posterUrl}
              enableImageProxy={enableImageProxy}
              title={displayTitle}
              year={s.year}
              mediaType={s.mediaType}
              accentHue={s.accentHue}
              showFallbackCaption={false}
              hoverZoom={false}
              className="h-full w-full"
            />
          </button>

          <div className="min-w-0 flex-1">
            <div className="flex items-center justify-between gap-2">
              <button
                type="button"
                onClick={() => {
                  setDetailDayIso(null);
                  onSelectSeries(s.id);
                }}
                className="min-w-0 flex-1 text-left text-xs font-semibold text-slate-900 hover:text-sky-600 truncate transition-colors"
              >
                {displayTitle}
              </button>

              {group.localTime && (
                <span className="inline-flex items-center gap-1 shrink-0 font-mono text-[10px] font-medium tabular-nums text-slate-500">
                  <span>{group.localTime}</span>
                  {shiftBadge && (
                    <span className="rounded bg-sky-500/10 px-1 py-0.5 text-[10px] font-semibold text-sky-700">
                      {shiftBadge}
                    </span>
                  )}
                </span>
              )}
            </div>

            {!isMulti && singleEp ? (
              <>
                <p
                  className="mt-1 truncate text-[11px] text-slate-600"
                  title={localizeText(singleEp.title)}
                >
                  <span className="font-mono font-medium text-slate-800">
                    {rangeCode}
                  </span>{' '}
                  {localizeText(singleEp.title)}
                </p>
                <div className="mt-1 flex items-center justify-between gap-2">
                  <span
                    className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium ${dominantMeta.pillClass}`}
                  >
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${dominantMeta.dotClass}`}
                    />
                    {dominantMeta.label}
                  </span>
                  {renderSingleEpisodeSearchBtn(s, singleEp)}
                </div>
              </>
            ) : (
              <>
                <div className="mt-1 flex flex-wrap items-center justify-between gap-1.5">
                  <div className="flex items-center gap-1.5 min-w-0">
                    <span className="font-mono text-[11px] font-semibold text-slate-800">
                      {rangeCode}
                    </span>
                    <span className="rounded-md bg-slate-900/[0.05] px-1.5 py-0.5 font-mono text-[10px] font-medium tabular-nums text-slate-600">
                      {tr(`${episodes.length} 集`, `${episodes.length} eps`)}
                    </span>
                    <span
                      className={`text-[11px] font-medium truncate ${dominantMeta.textClass}`}
                    >
                      {formatGroupStatusSummary(group)}
                    </span>
                  </div>

                  <div className="flex items-center gap-1 shrink-0">
                    {quickMissingEp &&
                      renderSingleEpisodeSearchBtn(s, quickMissingEp, true)}
                    {!autoExpandInModal && (
                      <button
                        type="button"
                        onClick={() => toggleGroupExpanded(groupKey)}
                        aria-expanded={isExpanded}
                        className="inline-flex items-center gap-0.5 rounded-lg px-2 py-0.5 text-[11px] font-medium text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
                      >
                        {isExpanded
                          ? tr('收起', 'Collapse')
                          : tr('展开明细', 'Episodes', '展開明細')}
                        <ChevronDown
                          className={`h-3 w-3 transition-transform duration-150 ${
                            isExpanded ? 'rotate-180' : ''
                          }`}
                        />
                      </button>
                    )}
                  </div>
                </div>

                {showExpandedList && (
                  <div
                    className={`mt-2 border-t border-slate-900/10 pt-1.5 space-y-1 ${
                      variant === 'modal'
                        ? 'max-h-60 overflow-y-auto pr-1'
                        : 'max-h-48 overflow-y-auto pr-1'
                    }`}
                  >
                    {episodes.map((ep) => {
                      const code = formatEpisodeCode(
                        ep.seasonNumber,
                        ep.episodeNumber
                      );
                      const epMeta = getStatusMeta(ep.status);
                      return (
                        <div
                          key={ep.id}
                          className="flex items-center justify-between gap-2 rounded-lg px-2 py-1 hover:bg-slate-900/[0.04]"
                        >
                          <div className="min-w-0 flex-1 flex items-center gap-2">
                            <span
                              className={`h-1.5 w-1.5 rounded-full shrink-0 ${epMeta.dotClass}`}
                            />
                            <span className="font-mono text-[11px] font-medium text-slate-800 shrink-0">
                              {code}
                            </span>
                            <span className="truncate text-[11px] text-slate-600">
                              {localizeText(ep.title)}
                            </span>
                          </div>
                          {canEdit && ep.status === 'missing' ? (
                            renderSingleEpisodeSearchBtn(s, ep, true)
                          ) : (
                            <span
                              className={`shrink-0 text-[10px] font-medium ${epMeta.textClass}`}
                            >
                              {epMeta.shortLabel}
                            </span>
                          )}
                        </div>
                      );
                    })}
                  </div>
                )}
              </>
            )}
          </div>
        </div>
      </div>
    );
  };

  const renderMonthGroupPill = (dayIso: string, group: SeriesDayGroup) => {
    const dominantMeta = getStatusMeta(group.dominantStatus);
    const displayTitle = getDisplaySeriesTitle(group.series);
    const badgeText =
      group.episodes.length > 1
        ? tr(`${group.episodes.length}集`, `${group.episodes.length}e`)
        : group.rangeCode;

    return (
      <button
        key={group.series.id}
        type="button"
        onClick={() => setDetailDayIso(dayIso)}
        title={`${displayTitle} · ${group.rangeCode} (${formatGroupStatusSummary(group)})`}
        className="glass-subcard w-full flex items-center justify-between gap-1.5 rounded-lg px-2 py-1 text-left transition-colors"
      >
        <span className="min-w-0 flex-1 flex items-center gap-1.5">
          <span
            className={`h-1.5 w-1.5 rounded-full shrink-0 ${dominantMeta.dotClass}`}
          />
          <span className="truncate text-[11px] font-medium text-slate-800">
            {displayTitle}
          </span>
        </span>
        <span className="shrink-0 font-mono text-[10px] tabular-nums text-slate-500">
          {badgeText}
        </span>
      </button>
    );
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 xl:flex-row xl:items-center xl:justify-between">
        <div className="flex flex-wrap items-center gap-2.5">
          <div className="glass-control inline-flex items-center rounded-xl p-1">
            <button
              type="button"
              onClick={() => shiftPeriod(periodOffset - 1)}
              aria-label={
                rangeMode === 'month'
                  ? tr('上一月', 'Previous month')
                  : tr('上一周', 'Previous week', '上一週')
              }
              className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
            >
              <ChevronLeft className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={() => shiftPeriod(0)}
              className="px-3 py-1 text-xs font-medium text-slate-800 hover:text-sky-600 whitespace-nowrap transition-colors"
            >
              {rangeMode === 'month'
                ? tr('回到本月', 'This Month')
                : tr('回到本周', 'This Week', '回到本週')}
            </button>
            <button
              type="button"
              onClick={() => shiftPeriod(periodOffset + 1)}
              aria-label={
                rangeMode === 'month'
                  ? tr('下一月', 'Next month')
                  : tr('下一周', 'Next week', '下一週')
              }
              className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
            >
              <ChevronRight className="h-4 w-4" />
            </button>
          </div>

          <span className="font-mono text-xs tabular-nums text-slate-500">
            {rangeLabel}
          </span>

          <span
            className="inline-flex items-center gap-1.5 rounded-lg border border-sky-500/20 bg-sky-500/[0.07] px-2.5 py-1 text-[11px] font-medium text-sky-700"
            title={
              dateMode === 'timezone'
                ? tr(
                    `当前日历按 ${effectiveTimezone} (${tzOffsetLabel}) 换算播出日期与时刻`,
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
              className="inline-flex items-center gap-1 rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1 text-[11px] font-medium text-amber-700 hover:bg-amber-500/20 transition-colors"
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

        <div className="flex flex-wrap items-center gap-2.5 text-xs text-slate-600">
          <div
            role="group"
            aria-label={tr('每周起始日', 'First day of week')}
            className="glass-control inline-flex items-center rounded-xl p-1"
          >
            <button
              type="button"
              onClick={() => handleWeekStartChange('monday')}
              aria-pressed={weekStart === 'monday'}
              className={`rounded-lg px-2 py-1 text-xs font-medium whitespace-nowrap transition-colors ${
                weekStart === 'monday'
                  ? 'glass-active-pill text-sky-700 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr('周一起始', 'Mon–Sun')}
            </button>
            <button
              type="button"
              onClick={() => handleWeekStartChange('sunday')}
              aria-pressed={weekStart === 'sunday'}
              className={`rounded-lg px-2 py-1 text-xs font-medium whitespace-nowrap transition-colors ${
                weekStart === 'sunday'
                  ? 'glass-active-pill text-sky-700 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr('周日起始', 'Sun–Sat')}
            </button>
          </div>

          <div
            role="group"
            aria-label={tr('日期对齐方式', 'Date alignment mode')}
            className="glass-control inline-flex items-center rounded-xl p-1"
          >
            <button
              type="button"
              onClick={() => handleDateModeChange('timezone')}
              aria-pressed={dateMode === 'timezone'}
              title={tr(
                '将海外晚间首播时间自动换算至当前所选时区（如美剧周日晚首播 → 北京时间周一上午）',
                'Convert overseas prime-time broadcasts into selected timezone'
              )}
              className={`rounded-lg px-2 py-1 text-xs font-medium whitespace-nowrap transition-colors ${
                dateMode === 'timezone'
                  ? 'glass-active-pill text-sky-700 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr('按时区换算', 'Local TZ')}
            </button>
            <button
              type="button"
              onClick={() => handleDateModeChange('origin')}
              aria-pressed={dateMode === 'origin'}
              title={tr(
                '严格按 TMDB / 豆瓣原始首播日历日期显示，不跨天偏移',
                'Match exact TMDB / Douban premiere calendar date without day shift'
              )}
              className={`rounded-lg px-2 py-1 text-xs font-medium whitespace-nowrap transition-colors ${
                dateMode === 'origin'
                  ? 'glass-active-pill text-sky-700 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {tr('原首播日', 'Origin Date')}
            </button>
          </div>
          <div
            ref={bindRangeTabs}
            role="group"
            aria-label={tr('日历跨度', 'Calendar range', '日曆跨度')}
            className="glass-control relative flex items-center gap-0.5 rounded-xl p-1"
          >
            {rangeRect.ready && (
              <motion.div
                aria-hidden="true"
                initial={false}
                animate={{ x: rangeRect.left, width: rangeRect.width }}
                transition={
                  rangeAnimate
                    ? { type: 'spring', stiffness: 420, damping: 32, mass: 0.78 }
                    : { duration: 0 }
                }
                className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-lg"
              />
            )}
            {(
              [
                { id: 'week', label: tr('1周', '1W', '1週') },
                { id: 'twoWeek', label: tr('2周', '2W', '2週') },
                { id: 'month', label: tr('月', 'Month') },
              ] as const
            ).map((opt) => {
              const active = rangeMode === opt.id;
              return (
                <button
                  key={opt.id}
                  data-indicator-key={opt.id}
                  type="button"
                  onClick={() => handleRangeChange(opt.id)}
                  aria-pressed={active}
                  className={`relative z-10 rounded-lg px-2.5 py-1 text-xs font-medium whitespace-nowrap transition-colors ${
                    active
                      ? 'text-sky-700 font-semibold'
                      : 'text-slate-600 hover:text-slate-900'
                  }`}
                >
                  {opt.label}
                </button>
              );
            })}
          </div>

          <div
            ref={bindViewTabs}
            role="group"
            aria-label={tr('日历视图模式', 'Calendar view mode', '日曆視圖模式')}
            className="glass-control relative flex items-center gap-0.5 rounded-xl p-1"
          >
            {viewRect.ready && (
              <motion.div
                aria-hidden="true"
                initial={false}
                animate={{ x: viewRect.left, width: viewRect.width }}
                transition={
                  viewAnimate
                    ? { type: 'spring', stiffness: 420, damping: 32, mass: 0.78 }
                    : { duration: 0 }
                }
                className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-lg"
              />
            )}
            {(
              [
                {
                  id: 'grid',
                  label: tr('网格', 'Grid', '網格'),
                  icon: CalendarDays,
                },
                {
                  id: 'agenda',
                  label: tr('日程', 'Agenda'),
                  icon: List,
                },
              ] as const
            ).map((opt) => {
              const active = viewMode === opt.id;
              const Icon = opt.icon;
              return (
                <button
                  key={opt.id}
                  data-indicator-key={opt.id}
                  type="button"
                  onClick={() => handleViewChange(opt.id)}
                  aria-pressed={active}
                  className={`relative z-10 inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium whitespace-nowrap transition-colors ${
                    active
                      ? 'text-sky-700 font-semibold'
                      : 'text-slate-600 hover:text-slate-900'
                  }`}
                >
                  <Icon className="h-3.5 w-3.5" aria-hidden="true" />
                  {opt.label}
                </button>
              );
            })}
          </div>

          {onChangeTimezone && (
            <div className="w-52 sm:w-60">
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

          <button
            type="button"
            onClick={() => setShowIcalPanel((v) => !v)}
            className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
          >
            <CalendarPlus className="h-3.5 w-3.5" />
            {tr('iCal 日历订阅', 'iCal Feed')}
          </button>
        </div>
      </div>

      <div className="flex flex-col gap-2.5 lg:flex-row lg:items-center lg:justify-between">
        <div
          role="tablist"
          aria-label={tr('剧集状态筛选', 'Episode status filter')}
          className="flex flex-wrap items-center gap-1.5"
        >
          {statusTabs.map((tab) => {
            const active = statusFilter === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setStatusFilter(tab.id)}
                className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs transition-colors whitespace-nowrap ${
                  active
                    ? 'glass-nav-active text-sky-700 font-semibold'
                    : 'glass-control text-slate-600 hover:text-slate-900'
                }`}
              >
                {tab.dotClass && (
                  <span
                    aria-hidden="true"
                    className={`h-1.5 w-1.5 rounded-full ${tab.dotClass}`}
                  />
                )}
                <span>{tab.label}</span>
                <span className="font-mono text-[11px] tabular-nums opacity-75">
                  {tab.count}
                </span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-3 text-xs text-slate-600">
          <div className="relative w-full sm:w-48">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 z-10 h-3.5 w-3.5 -translate-y-1/2 text-slate-400"
              aria-hidden="true"
            />
            <input
              type="search"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={tr('筛选剧名或集名...', 'Filter series...')}
              aria-label={tr('筛选日历剧集', 'Filter calendar series')}
              className="glass-control w-full rounded-xl py-1.5 pl-8 pr-2.5 text-xs text-slate-900 placeholder:text-slate-400 focus:outline-none"
            />
          </div>

          <label className="inline-flex items-center gap-1.5 cursor-pointer text-slate-700 whitespace-nowrap">
            <input
              type="checkbox"
              checked={showUnmonitored}
              onChange={(e) => setShowUnmonitored(e.target.checked)}
              className="h-3.5 w-3.5 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
            />
            {tr('显示未监控剧集', 'Include unmonitored', '顯示未監控劇集')}
          </label>

          <span className="font-mono text-[11px] tabular-nums text-slate-500 whitespace-nowrap">
            {tr(
              `${visibleSummary.seriesCount} 部 · ${visibleSummary.episodeCount} 集`,
              `${visibleSummary.seriesCount} series · ${visibleSummary.episodeCount} eps`
            )}
          </span>

          {hasActiveFilter && (
            <button
              type="button"
              onClick={clearFilters}
              className="rounded-lg px-2 py-1 text-[11px] font-medium text-sky-600 hover:bg-sky-500/10 hover:text-sky-700 transition-colors whitespace-nowrap"
            >
              {tr('重置筛选', 'Reset')}
            </button>
          )}
        </div>
      </div>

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

      {viewMode === 'grid' ? (
        <div className="glass-panel overflow-hidden rounded-2xl">
          <div className="hidden lg:grid lg:grid-cols-7 border-b border-slate-900/10 bg-slate-900/[0.02]">
            {orderedWeekdays.map((label) => (
              <div
                key={label}
                className="px-3 py-2 text-center text-[11px] font-semibold tracking-wide text-slate-500 border-r last:border-r-0 border-slate-900/10"
              >
                {label}
              </div>
            ))}
          </div>

          <motion.div
            key={`${rangeMode}-${weekStart}-${periodOffset}-${effectiveTimezone}-${dateMode}`}
            initial={hasShifted ? { x: periodDirection * 72 } : false}
            animate={{ x: 0 }}
            transition={{
              type: 'spring',
              stiffness: 360,
              damping: 34,
              mass: 0.85,
            }}
            className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-7 -mr-px -mb-px"
          >
            {days.map((day) => {
              const groups = dayGroupsMap.get(day.iso) ?? [];
              const totalEpisodes = groups.reduce(
                (sum, g) => sum + g.episodes.length,
                0
              );
              const isFolded = groups.length > foldPolicy.foldThreshold;
              const visibleGroups = isFolded
                ? groups.slice(0, foldPolicy.visibleWhenFolded)
                : groups;
              const hiddenGroups = isFolded
                ? groups.slice(foldPolicy.visibleWhenFolded)
                : [];
              const hiddenEpisodesCount = hiddenGroups.reduce(
                (sum, g) => sum + g.episodes.length,
                0
              );
              const hiddenStatuses = new Set<EpisodeStatus>();
              for (const hg of hiddenGroups) {
                if (hg.counts.missing > 0) hiddenStatuses.add('missing');
                if (hg.counts.downloading > 0)
                  hiddenStatuses.add('downloading');
                if (hg.counts.downloaded > 0) hiddenStatuses.add('downloaded');
                if (hg.counts.upcoming > 0) hiddenStatuses.add('upcoming');
              }

              const cellMinHeight =
                rangeMode === 'month'
                  ? groups.length === 0
                    ? 'min-h-[48px] lg:min-h-[108px]'
                    : 'min-h-[80px] lg:min-h-[108px]'
                  : groups.length === 0
                    ? 'min-h-[54px] sm:min-h-[88px] lg:min-h-[144px]'
                    : 'min-h-[92px] lg:min-h-[144px]';

              const hidePaddingOnMobile =
                rangeMode === 'month' && !day.inCurrentMonth
                  ? 'hidden lg:flex'
                  : 'flex';

              return (
                <div
                  key={day.iso}
                  className={`${hidePaddingOnMobile} ${cellMinHeight} ${
                    rangeMode === 'month' ? 'p-2' : 'p-2.5'
                  } flex-col border-r border-b border-slate-900/10 transition-colors ${
                    day.isToday
                      ? 'bg-sky-500/[0.07] shadow-[inset_0_2px_0_0_var(--accent-500)]'
                      : !day.inCurrentMonth
                        ? 'bg-slate-900/[0.015] opacity-55'
                        : 'bg-transparent'
                  }`}
                >
                  <div className="flex items-center justify-between gap-1.5 border-b border-slate-900/10 pb-1.5">
                    <div className="flex items-baseline gap-1.5 min-w-0">
                      <span className="lg:hidden text-[11px] text-slate-500 shrink-0">
                        {day.weekday}
                      </span>
                      <span
                        className={`font-mono text-xs tabular-nums truncate ${
                          day.isToday
                            ? 'font-semibold text-sky-700'
                            : 'text-slate-700'
                        }`}
                      >
                        {day.month}/{day.dayOfMonth}
                        {day.isToday ? ` · ${tr('今天', 'Today')}` : ''}
                      </span>
                    </div>

                    {totalEpisodes > 0 && (
                      <button
                        type="button"
                        onClick={() => setDetailDayIso(day.iso)}
                        title={tr(
                          `查看 ${day.iso} 全部 ${groups.length} 部剧 (${totalEpisodes} 集)`,
                          `View all ${groups.length} series (${totalEpisodes} eps) on ${day.iso}`,
                          `檢視 ${day.iso} 全部 ${groups.length} 部劇 (${totalEpisodes} 集)`
                        )}
                        className="rounded-md bg-slate-900/[0.05] px-1.5 py-0.5 font-mono text-[10px] font-medium tabular-nums text-slate-600 hover:bg-sky-500/15 hover:text-sky-700 transition-colors shrink-0"
                      >
                        {tr(`${totalEpisodes}集`, `${totalEpisodes}e`)}
                      </button>
                    )}
                  </div>

                  <div
                    className={`mt-2 flex-1 ${
                      rangeMode === 'month' ? 'space-y-1' : 'space-y-1.5'
                    }`}
                  >
                    {groups.length === 0 ? (
                      <p className="text-[11px] text-slate-400 pt-0.5">
                        {hasActiveFilter
                          ? tr('无匹配', 'No match', '無符合')
                          : tr('无排期', 'No airings')}
                      </p>
                    ) : (
                      <>
                        {visibleGroups.map((group) =>
                          rangeMode === 'month'
                            ? renderMonthGroupPill(day.iso, group)
                            : renderGroupCard(day.iso, group, 'grid')
                        )}

                        {isFolded && (
                          <button
                            type="button"
                            onClick={() => setDetailDayIso(day.iso)}
                            className="glass-control w-full flex items-center justify-between gap-1.5 rounded-xl px-2.5 py-1.5 text-[11px] font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] transition-colors"
                          >
                            <span className="truncate">
                              {tr(
                                `+${hiddenGroups.length} 部剧 · ${hiddenEpisodesCount} 集`,
                                `+${hiddenGroups.length} more · ${hiddenEpisodesCount}e`,
                                `+${hiddenGroups.length} 部劇 · ${hiddenEpisodesCount} 集`
                              )}
                            </span>
                            <span className="flex items-center gap-1 shrink-0">
                              {hiddenStatuses.has('missing') && (
                                <span className="h-1.5 w-1.5 rounded-full bg-amber-500" />
                              )}
                              {hiddenStatuses.has('downloading') && (
                                <span className="h-1.5 w-1.5 rounded-full bg-sky-500" />
                              )}
                              {hiddenStatuses.has('downloaded') && (
                                <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                              )}
                              {hiddenStatuses.has('upcoming') && (
                                <span className="h-1.5 w-1.5 rounded-full bg-slate-400" />
                              )}
                            </span>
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
      ) : (
        <motion.div
          key={`agenda-${rangeMode}-${periodOffset}-${effectiveTimezone}`}
          initial={hasShifted ? { x: periodDirection * 72 } : false}
          animate={{ x: 0 }}
          transition={{
            type: 'spring',
            stiffness: 360,
            damping: 34,
            mass: 0.85,
          }}
          className="space-y-3"
        >
          {agendaDays.length === 0 ? (
            <div className="glass-panel rounded-2xl px-6 py-12 text-center space-y-3">
              <p className="text-sm font-medium text-slate-600">
                {hasActiveFilter
                  ? tr(
                      '当前筛选条件下本时段暂无播出排期',
                      'No matching airings found in this range',
                      '目前篩選條件下本時段暫無播出排期'
                    )
                  : tr(
                      '当前时段暂无播出排期',
                      'No scheduled airings in this range'
                    )}
              </p>
              {hasActiveFilter && (
                <button
                  type="button"
                  onClick={clearFilters}
                  className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-medium text-sky-700"
                >
                  {tr('清除筛选条件', 'Clear filters', '清除篩選條件')}
                </button>
              )}
            </div>
          ) : (
            agendaDays.map((day) => {
              const groups = dayGroupsMap.get(day.iso) ?? [];
              const totalEps = groups.reduce(
                (sum, g) => sum + g.episodes.length,
                0
              );
              const missingInDay = groups.reduce(
                (sum, g) => sum + g.counts.missing,
                0
              );
              const isDayExpanded = expandedAgendaDays.has(day.iso);
              const hasDayOverflow = groups.length > AGENDA_DAY_FOLD_LIMIT;
              const visibleGroups =
                hasDayOverflow && !isDayExpanded
                  ? groups.slice(0, AGENDA_DAY_FOLD_LIMIT)
                  : groups;

              return (
                <section
                  key={day.iso}
                  className={`glass-panel rounded-2xl p-3.5 sm:p-4 ${
                    day.isToday
                      ? 'shadow-[inset_0_2px_0_0_var(--accent-500)]'
                      : ''
                  }`}
                >
                  <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-900/10 pb-2.5 mb-3">
                    <div className="flex items-center gap-2">
                      <span
                        className={`font-mono text-sm font-semibold tabular-nums ${
                          day.isToday ? 'text-sky-700' : 'text-slate-900'
                        }`}
                      >
                        {day.iso}
                      </span>
                      <span className="text-xs font-medium text-slate-500">
                        {day.weekday}
                      </span>
                      {day.isToday && (
                        <span className="rounded-full bg-sky-500/15 px-2 py-0.5 text-[11px] font-semibold text-sky-700">
                          {tr('今天', 'Today')}
                        </span>
                      )}
                    </div>

                    <div className="flex items-center gap-2 text-xs">
                      {missingInDay > 0 && (
                        <span className="inline-flex items-center gap-1 rounded-full border border-amber-500/25 bg-amber-500/10 px-2 py-0.5 text-[11px] font-medium text-amber-700">
                          {tr(`缺 ${missingInDay} 集`, `${missingInDay} missing`)}
                        </span>
                      )}
                      <span className="font-mono text-[11px] tabular-nums text-slate-500">
                        {tr(
                          `${groups.length} 部剧 · ${totalEps} 集`,
                          `${groups.length} series · ${totalEps} eps`,
                          `${groups.length} 部劇 · ${totalEps} 集`
                        )}
                      </span>
                    </div>
                  </div>

                  <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-2.5">
                    {visibleGroups.map((group) =>
                      renderGroupCard(day.iso, group, 'agenda')
                    )}
                  </div>

                  {hasDayOverflow && (
                    <div className="mt-3 flex justify-center">
                      <button
                        type="button"
                        onClick={() => toggleAgendaDayExpanded(day.iso)}
                        className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
                      >
                        {isDayExpanded
                          ? tr('收起多余剧集', 'Show fewer', '收起多餘劇集')
                          : tr(
                              `展开当日其余 ${groups.length - AGENDA_DAY_FOLD_LIMIT} 部剧集`,
                              `Show ${groups.length - AGENDA_DAY_FOLD_LIMIT} more series`,
                              `展開當日其餘 ${groups.length - AGENDA_DAY_FOLD_LIMIT} 部劇集`
                            )}
                        <ChevronDown
                          className={`h-3.5 w-3.5 transition-transform duration-150 ${
                            isDayExpanded ? 'rotate-180' : ''
                          }`}
                        />
                      </button>
                    </div>
                  )}
                </section>
              );
            })
          )}
        </motion.div>
      )}

      {typeof document !== 'undefined' &&
        createPortal(
          <AnimatePresence>
            {detailDay && (
              <motion.div
                key="day-detail-modal"
                className="fixed inset-0 z-50 flex items-center justify-center p-4"
                role="dialog"
                aria-modal="true"
                aria-labelledby="calendar-day-detail-title"
                initial={{ opacity: 0 }}
                animate={{ opacity: 1 }}
                exit={{ opacity: 0 }}
                transition={{ duration: 0.18 }}
              >
                <button
                  type="button"
                  aria-label={tr('关闭当日排期弹窗', 'Close day schedule modal')}
                  onClick={() => setDetailDayIso(null)}
                  className="glass-backdrop fixed inset-0"
                />

                <motion.div
                  initial={{ opacity: 0, y: 24, scale: 0.96 }}
                  animate={{ opacity: 1, y: 0, scale: 1 }}
                  exit={{ opacity: 0, y: 16, scale: 0.97 }}
                  transition={{
                    type: 'spring',
                    stiffness: 420,
                    damping: 32,
                    mass: 0.85,
                  }}
                  className="glass-modal relative z-10 flex max-h-[82vh] w-full max-w-2xl flex-col overflow-hidden rounded-3xl"
                >
                  <div className="flex items-start justify-between gap-4 border-b border-slate-900/10 px-5 py-4">
                    <div>
                      <div className="flex flex-wrap items-center gap-2">
                        <h2
                          id="calendar-day-detail-title"
                          className="font-mono text-base font-bold tabular-nums text-slate-900"
                        >
                          {detailDay.iso}
                        </h2>
                        <span className="text-sm font-medium text-slate-500">
                          {detailDay.weekday}
                        </span>
                        {detailDay.isToday && (
                          <span className="rounded-full bg-sky-500/15 px-2 py-0.5 text-[11px] font-semibold text-sky-700">
                            {tr('今天', 'Today')}
                          </span>
                        )}
                      </div>
                      <p className="mt-1 text-xs text-slate-500">
                        {tr(
                          `共 ${detailDayGroups.length} 部剧集 · ${detailDayGroups.reduce((s, g) => s + g.episodes.length, 0)} 集排期`,
                          `${detailDayGroups.length} series · ${detailDayGroups.reduce((s, g) => s + g.episodes.length, 0)} scheduled episodes`,
                          `共 ${detailDayGroups.length} 部劇集 · ${detailDayGroups.reduce((s, g) => s + g.episodes.length, 0)} 集排期`
                        )}
                      </p>
                    </div>
                    <button
                      type="button"
                      onClick={() => setDetailDayIso(null)}
                      aria-label={tr('关闭', 'Close')}
                      className="rounded-xl p-1.5 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
                    >
                      <X className="h-4 w-4" />
                    </button>
                  </div>

                  <div className="flex-1 overflow-y-auto p-4 sm:p-5 space-y-2.5">
                    {detailDayGroups.length === 0 ? (
                      <p className="py-8 text-center text-xs text-slate-500">
                        {tr('当日暂无匹配排期', 'No matching airings on this day')}
                      </p>
                    ) : (
                      detailDayGroups.map((group) =>
                        renderGroupCard(detailDay.iso, group, 'modal')
                      )
                    )}
                  </div>
                </motion.div>
              </motion.div>
            )}
          </AnimatePresence>,
          document.body
        )}
    </div>
  );
}
