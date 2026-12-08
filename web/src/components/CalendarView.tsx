import { useMemo, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  CalendarPlus,
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  Search,
} from 'lucide-react';
import type { Episode, Series } from '@/types';
import { formatEpisodeCode } from '@/lib/helpers';

interface CalendarViewProps {
  series: Series[];
  apiKey: string;
  canEdit: boolean;
  onSelectSeries: (seriesId: string) => void;
  onOpenInteractiveSearch: (series: Series, episode: Episode) => void;
  onNotify: (msg: string) => void;
}

const WEEKDAY_LABELS = ['周一', '周二', '周三', '周四', '周五', '周六', '周日'];

function getTodayIso(): string {
  const now = new Date();
  const y = now.getFullYear();
  const m = String(now.getMonth() + 1).padStart(2, '0');
  const d = String(now.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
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

export function CalendarView({
  series,
  apiKey,
  canEdit,
  onSelectSeries,
  onOpenInteractiveSearch,
  onNotify,
}: CalendarViewProps) {
  const todayIso = useMemo(() => getTodayIso(), []);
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
        weekday: WEEKDAY_LABELS[idx % 7],
        isToday: iso === todayIso,
      };
    });
  }, [todayIso, weekOffset]);

  const episodesByDate = useMemo(() => {
    const map = new Map<string, Array<{ series: Series; episode: Episode }>>();
    for (const s of series) {
      if (!showUnmonitored && !s.monitored) continue;
      for (const season of s.seasons) {
        for (const ep of season.episodes) {
          if (!showUnmonitored && !ep.monitored) continue;
          const bucket = map.get(ep.airDate) ?? [];
          bucket.push({ series: s, episode: ep });
          map.set(ep.airDate, bucket);
        }
      }
    }
    return map;
  }, [series, showUnmonitored]);

  const rangeLabel = `${days[0].iso} 至 ${days[days.length - 1].iso}`;
  const icalUrl = `${window.location.origin}/api/v3/feed/calendar.ics?apikey=${encodeURIComponent(apiKey)}${showUnmonitored ? '&unmonitored=true' : ''}`;

  const handleCopyIcal = async () => {
    try {
      await navigator.clipboard.writeText(icalUrl);
    } catch {
      // ignore sandbox clipboard errors
    }
    setCopiedIcal(true);
    onNotify('iCal 日历订阅链接已复制');
    window.setTimeout(() => setCopiedIcal(false), 1800);
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex flex-wrap items-center gap-3">
          <div className="glass-control inline-flex items-center rounded-xl p-1">
            <button
              type="button"
              onClick={() => shiftWeek(weekOffset - 1)}
              aria-label="上一周"
              className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
            >
              <ChevronLeft className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={() => shiftWeek(0)}
              className="px-3 py-1 text-xs font-medium text-slate-800 hover:text-sky-600 whitespace-nowrap transition-colors"
            >
              回到本周
            </button>
            <button
              type="button"
              onClick={() => shiftWeek(weekOffset + 1)}
              aria-label="下一周"
              className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
            >
              <ChevronRight className="h-4 w-4" />
            </button>
          </div>
          <span className="font-mono text-xs tabular-nums text-slate-500">
            {rangeLabel}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-4 text-xs text-slate-600">
          <label className="inline-flex items-center gap-2 cursor-pointer text-slate-700">
            <input
              type="checkbox"
              checked={showUnmonitored}
              onChange={(e) => setShowUnmonitored(e.target.checked)}
              className="h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
            />
            显示未监控剧集
          </label>

          <button
            type="button"
            onClick={() => setShowIcalPanel((v) => !v)}
            className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
          >
            <CalendarPlus className="h-3.5 w-3.5" />
            iCal 日历订阅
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
                RFC 5545 标准日历订阅源（支持 Apple 日历 / Google Calendar / Outlook）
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
                  已复制
                </>
              ) : (
                <>
                  <Copy className="h-3.5 w-3.5" />
                  复制订阅链接
                </>
              )}
            </button>
          </motion.div>
        )}
      </AnimatePresence>

      <div className="glass-panel overflow-hidden rounded-2xl">
        <motion.div
          key={weekOffset}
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
                    {day.isToday ? ' · 今天' : ''}
                  </span>
                </div>

                <div className="mt-2.5 flex-1 space-y-2">
                  {items.length === 0 ? (
                    <p className="text-[11px] text-slate-400 pt-2">无排期</p>
                  ) : (
                    items.map(({ series: s, episode: ep }) => {
                      const code = formatEpisodeCode(
                        ep.seasonNumber,
                        ep.episodeNumber
                      );
                      const statusLabel =
                        ep.status === 'downloaded'
                          ? '已入库'
                          : ep.status === 'missing'
                            ? '缺失'
                            : ep.status === 'downloading'
                              ? '下载中'
                              : '即将播出';
                      const statusTextColor =
                        ep.status === 'downloaded'
                          ? 'text-emerald-600'
                          : ep.status === 'missing'
                            ? 'text-amber-600'
                            : ep.status === 'downloading'
                              ? 'text-sky-600'
                              : 'text-slate-500';

                      return (
                        <div
                          key={ep.id}
                          className="rounded-xl border border-slate-900/10 bg-white/80 hover:bg-white dark:bg-white/[0.04] dark:hover:bg-white/[0.08] hover:border-sky-500/30 shadow-[0_1px_2px_rgba(15,23,42,0.04)] p-2.5 space-y-1.5 transition-colors"
                        >
                          <button
                            type="button"
                            onClick={() => onSelectSeries(s.id)}
                            className="block w-full text-left text-xs font-semibold text-slate-900 hover:text-sky-600 truncate transition-colors"
                          >
                            {s.title}
                          </button>
                          <p className="text-[11px] text-slate-600 truncate">
                            <span className="font-mono text-slate-800">
                              {code}
                            </span>{' '}
                            {ep.title}
                          </p>
                          <div className="flex items-center justify-between pt-0.5 text-[11px]">
                            <span className={`font-medium ${statusTextColor}`}>
                              {statusLabel}
                            </span>
                            {canEdit && ep.status === 'missing' && (
                              <button
                                type="button"
                                onClick={() => onOpenInteractiveSearch(s, ep)}
                                aria-label={`检索 ${s.title} ${code}`}
                                className="inline-flex items-center gap-1 text-sky-600 hover:text-sky-700 font-medium transition-colors"
                              >
                                <Search className="h-3 w-3" />
                                检索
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
