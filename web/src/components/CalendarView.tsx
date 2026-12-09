import { useEffect, useMemo, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  CalendarPlus,
  Check,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  Search,
} from 'lucide-react';
import type { Episode, Series } from '@/types';
import { formatEpisodeCode } from '@/lib/helpers';
import {
  convertEpisodeAirSlot,
  type EpisodeAirSlot,
  formatClockInTimezone,
  getTimezoneOffsetLabel,
  getTodayIsoInTimezone,
  normalizeTimezone,
} from '@/lib/timezone';
import { useI18n } from '@/i18n/context';
import { GlassSelect } from './GlassSelect';

interface CalendarViewProps {
  series: Series[];
  apiKey: string;
  canEdit: boolean;
  timezone?: string;
  onChangeTimezone?: (nextTimezone: string) => void;
  onSelectSeries: (seriesId: string) => void;
  onOpenInteractiveSearch: (series: Series, episode: Episode) => void;
  onNotify: (msg: string) => void;
}

function parseIsoDate(iso: string): Date {
  const [y, m, d] = iso.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d));
}

function formatIsoDate(date: Date): string {
  const y = date.getUTCFullYear();
  const m = String(date.getUTCMonth() + 1).padStart(2, '0');
  const d = String(date.getUTCDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

function getMondayOfWeek(baseIso: string, weekOffset: number): Date {
  const date = parseIsoDate(baseIso);
  const day = date.getUTCDay();
  const diffToMonday = day === 0 ? -6 : 1 - day;
  date.setUTCDate(date.getUTCDate() + diffToMonday + weekOffset * 7);
  return date;
}

interface ProjectedCalendarEpisode {
  series: Series;
  episode: Episode;
  slot: EpisodeAirSlot | null;
  localTime: string;
}

export function CalendarView({
  series,
  apiKey,
  canEdit,
  timezone,
  onChangeTimezone,
  onSelectSeries,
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

  const [weekOffset, setWeekOffset] = useState(0);
  const [weekDirection, setWeekDirection] = useState<1 | -1>(1);
  const [hasShifted, setHasShifted] = useState(false);
  const [showUnmonitored, setShowUnmonitored] = useState(false);
  const [showIcalPanel, setShowIcalPanel] = useState(false);
  const [copiedIcal, setCopiedIcal] = useState(false);

  const shiftWeek = (next: number) => {
    setWeekDirection(next >= weekOffset ? 1 : -1);
    setHasShifted(true);
    setWeekOffset(next);
  };

  // Monday-first weekday headers derived from localized Sunday-first weekdayLabels
  const mondayFirstWeekdays = useMemo(
    () => [
      weekdayLabels[1],
      weekdayLabels[2],
      weekdayLabels[3],
      weekdayLabels[4],
      weekdayLabels[5],
      weekdayLabels[6],
      weekdayLabels[0],
    ],
    [weekdayLabels]
  );

  const days = useMemo(() => {
    const start = getMondayOfWeek(todayIso, weekOffset);
    return Array.from({ length: 14 }, (_, idx) => {
      const d = new Date(start);
      d.setUTCDate(start.getUTCDate() + idx);
      const iso = formatIsoDate(d);
      return {
        iso,
        dayOfMonth: d.getUTCDate(),
        month: d.getUTCMonth() + 1,
        weekday: mondayFirstWeekdays[idx % 7],
        isToday: iso === todayIso,
      };
    });
  }, [todayIso, weekOffset, mondayFirstWeekdays]);

  const episodesByDate = useMemo(() => {
    const map = new Map<string, ProjectedCalendarEpisode[]>();
    for (const s of series) {
      if (!showUnmonitored && !s.monitored) continue;
      for (const season of s.seasons) {
        for (const ep of season.episodes) {
          if (!showUnmonitored && !ep.monitored) continue;
          if (!ep.airDate) continue;
          const slot = convertEpisodeAirSlot(s, ep.airDate, effectiveTimezone);
          const dateKey = slot ? slot.localDateIso : ep.airDate;
          const localTime = slot ? slot.localTime : '';
          const bucket = map.get(dateKey) ?? [];
          bucket.push({ series: s, episode: ep, slot, localTime });
          map.set(dateKey, bucket);
        }
      }
    }
    for (const list of map.values()) {
      list.sort((a, b) => {
        if (a.localTime !== b.localTime) {
          return a.localTime.localeCompare(b.localTime);
        }
        const titleCmp = a.series.title.localeCompare(b.series.title);
        if (titleCmp !== 0) return titleCmp;
        return a.episode.episodeNumber - b.episode.episodeNumber;
      });
    }
    return map;
  }, [series, showUnmonitored, effectiveTimezone]);

  const rangeLabel =
    locale === 'en-US'
      ? `${days[0].iso} – ${days[days.length - 1].iso}`
      : `${days[0].iso} ${tr('至', 'to')} ${days[days.length - 1].iso}`;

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

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex flex-wrap items-center gap-3">
          <div className="glass-control inline-flex items-center rounded-xl p-1">
            <button
              type="button"
              onClick={() => shiftWeek(weekOffset - 1)}
              aria-label={tr('上一周', 'Previous week')}
              className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
            >
              <ChevronLeft className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={() => shiftWeek(0)}
              className="px-3 py-1 text-xs font-medium text-slate-800 hover:text-sky-600 whitespace-nowrap transition-colors"
            >
              {tr('回到本周', 'This Week')}
            </button>
            <button
              type="button"
              onClick={() => shiftWeek(weekOffset + 1)}
              aria-label={tr('下一周', 'Next week')}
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
            title={tr(
              `当前日历按 ${effectiveTimezone} (${tzOffsetLabel}) 换算播出日期与时刻`,
              `Broadcast dates and times are projected into ${effectiveTimezone} (${tzOffsetLabel})`
            )}
          >
            <Clock className="h-3 w-3 shrink-0" />
            <span>{getTimezoneShortLabel(effectiveTimezone)}</span>
            <span className="font-mono opacity-80">{tzOffsetLabel}</span>
            <span className="font-mono font-semibold tabular-nums">
              {liveClock}
            </span>
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-3 text-xs text-slate-600">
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

          <label className="inline-flex items-center gap-2 cursor-pointer text-slate-700">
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
            {tr('iCal 日历订阅', 'iCal Feed')}
          </button>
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

      <div className="glass-panel overflow-hidden rounded-2xl">
        <motion.div
          key={`${weekOffset}-${effectiveTimezone}`}
          initial={hasShifted ? { x: weekDirection * 72 } : false}
          animate={{ x: 0 }}
          transition={{ type: 'spring', stiffness: 360, damping: 34, mass: 0.85 }}
          className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-7 -mr-px -mb-px"
        >
          {days.map((day) => {
            const items = episodesByDate.get(day.iso) ?? [];
            return (
              <div
                key={day.iso}
                className={`min-h-[168px] p-3 flex flex-col border-r border-b border-slate-900/10 ${
                  day.isToday
                    ? 'bg-sky-500/[0.07] shadow-[inset_0_2px_0_0_var(--accent-500)]'
                    : 'bg-transparent'
                }`}
              >
                <div className="flex items-baseline justify-between border-b border-slate-900/10 pb-2">
                  <span className="text-xs text-slate-500">{day.weekday}</span>
                  <span
                    className={`font-mono text-xs tabular-nums ${
                      day.isToday
                        ? 'font-semibold text-sky-700'
                        : 'text-slate-700'
                    }`}
                  >
                    {day.month}/{day.dayOfMonth}
                    {day.isToday ? ` · ${tr('今天', 'Today')}` : ''}
                  </span>
                </div>

                <div className="mt-2.5 flex-1 space-y-2">
                  {items.length === 0 ? (
                    <p className="text-[11px] text-slate-400 pt-2">
                      {tr('无排期', 'No airings')}
                    </p>
                  ) : (
                    items.map(({ series: s, episode: ep, slot }) => {
                      const code = formatEpisodeCode(
                        ep.seasonNumber,
                        ep.episodeNumber
                      );
                      const displayTitle =
                        locale === 'en-US' && s.originalTitle
                          ? s.originalTitle
                          : s.title;
                      const displayEpTitle = localizeText(ep.title);
                      const statusLabel =
                        ep.status === 'downloaded'
                          ? tr('已入库', 'Downloaded')
                          : ep.status === 'missing'
                            ? tr('缺失', 'Missing')
                            : ep.status === 'downloading'
                              ? tr('下载中', 'Downloading')
                              : tr('即将播出', 'Upcoming');
                      const statusTextColor =
                        ep.status === 'downloaded'
                          ? 'text-emerald-600'
                          : ep.status === 'missing'
                            ? 'text-amber-600'
                            : ep.status === 'downloading'
                              ? 'text-sky-600'
                              : 'text-slate-500';

                      const shiftBadge =
                        slot && slot.dayShift !== 0
                          ? slot.dayShift > 0
                            ? tr(`+${slot.dayShift}天`, `+${slot.dayShift}d`)
                            : tr(`${slot.dayShift}天`, `${slot.dayShift}d`)
                          : null;

                      const slotTooltip = slot
                        ? tr(
                            `原首播: ${slot.originDateIso} ${slot.originTime} (${slot.originTimezone}) → 当前时区: ${slot.localDateIso} ${slot.localTime} (${slot.targetTimezone})`,
                            `Original air: ${slot.originDateIso} ${slot.originTime} (${slot.originTimezone}) → Local: ${slot.localDateIso} ${slot.localTime} (${slot.targetTimezone})`
                          )
                        : undefined;

                      return (
                        <div
                          key={ep.id}
                          title={slotTooltip}
                          className="rounded-xl border border-slate-900/10 bg-white/80 hover:bg-white dark:bg-white/[0.04] dark:hover:bg-white/[0.08] hover:border-sky-500/30 shadow-[0_1px_2px_rgba(15,23,42,0.04)] p-2.5 space-y-1.5 transition-colors"
                        >
                          <div className="flex items-center justify-between gap-1.5">
                            <button
                              type="button"
                              onClick={() => onSelectSeries(s.id)}
                              className="block min-w-0 flex-1 text-left text-xs font-semibold text-slate-900 hover:text-sky-600 truncate transition-colors"
                            >
                              {displayTitle}
                            </button>
                            {slot && (
                              <span className="inline-flex items-center gap-1 shrink-0 font-mono text-[10px] font-medium tabular-nums text-slate-500">
                                <span>{slot.localTime}</span>
                                {shiftBadge && (
                                  <span className="rounded bg-sky-500/10 px-1 py-0.5 text-[10px] font-semibold text-sky-700">
                                    {shiftBadge}
                                  </span>
                                )}
                              </span>
                            )}
                          </div>
                          <p className="text-[11px] text-slate-600 truncate">
                            <span className="font-mono text-slate-800">
                              {code}
                            </span>{' '}
                            {displayEpTitle}
                          </p>
                          <div className="flex items-center justify-between pt-0.5 text-[11px]">
                            <span className={`font-medium ${statusTextColor}`}>
                              {statusLabel}
                            </span>
                            {canEdit && ep.status === 'missing' && (
                              <button
                                type="button"
                                onClick={() => onOpenInteractiveSearch(s, ep)}
                                aria-label={tr(
                                  `检索 ${displayTitle} ${code}`,
                                  `Search ${displayTitle} ${code}`
                                )}
                                className="inline-flex items-center gap-1 text-sky-600 hover:text-sky-700 font-medium transition-colors"
                              >
                                <Search className="h-3 w-3" />
                                {tr('检索', 'Search')}
                              </button>
                            )}
                          </div>
                        </div>
                      );
                    })
                  )}
                </div>
              </div>
            );
          })}
        </motion.div>
      </div>
    </div>
  );
}
