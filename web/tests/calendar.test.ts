import { describe, expect, test } from 'bun:test';
import type { Episode, Series } from '../src/types';
import {
  buildCalendarDays,
  computeRangeStatusCounts,
  formatCalendarRangeLabel,
  formatGroupRangeCode,
  getGridFoldPolicy,
  groupDayEpisodes,
  projectCalendarEpisodes,
} from '../src/lib/calendar';

function makeEpisode(
  id: string,
  seasonNumber: number,
  episodeNumber: number,
  airDate: string,
  status: Episode['status'] = 'upcoming',
  monitored = true
): Episode {
  return {
    id,
    seasonNumber,
    episodeNumber,
    title: `第 ${episodeNumber} 集`,
    airDate,
    monitored,
    status,
  };
}

function makeSeries(
  id: string,
  title: string,
  episodes: Episode[],
  overrides: Partial<Series> = {}
): Series {
  return {
    id,
    title,
    originalTitle: title,
    year: 2026,
    network: 'CCTV',
    originCountry: 'CN',
    status: 'continuing',
    seriesType: 'standard',
    monitored: true,
    qualityProfileId: 'qp-1080-web',
    rootFolder: '/media',
    runtimeMinutes: 45,
    genres: ['剧情'],
    overview: '',
    posterKey: 'deep-orbit',
    accentHue: '#0EA5E9',
    addedAt: '2026-12-01T00:00:00Z',
    seasons: [
      {
        seasonNumber: 1,
        monitored: true,
        episodes,
      },
    ],
    ...overrides,
  };
}

const WEEKDAYS = ['周一', '周二', '周三', '周四', '周五', '周六', '周日'];

describe('buildCalendarDays', () => {
  test('builds 7-day Monday-first week around todayIso', () => {
    const days = buildCalendarDays('2026-12-12', 0, 'week', WEEKDAYS);
    expect(days).toHaveLength(7);
    expect(days[0].iso).toBe('2026-12-07');
    expect(days[0].weekday).toBe('周一');
    expect(days[5].iso).toBe('2026-12-12');
    expect(days[5].isToday).toBe(true);
    expect(days[6].iso).toBe('2026-12-13');
  });

  test('builds 14-day twoWeek grid and shifts across month boundary', () => {
    const days = buildCalendarDays('2026-12-28', 0, 'twoWeek', WEEKDAYS);
    expect(days).toHaveLength(14);
    expect(days[0].iso).toBe('2026-12-28');
    expect(days[13].iso).toBe('2027-01-10');
  });

  test('builds complete Monday-Sunday month grid with inCurrentMonth flags', () => {
    // Dec 2026: Dec 1 is Tuesday -> starts Nov 30 (Mon), Dec 31 is Thursday -> ends Jan 3 (Sun) => 35 days
    const days = buildCalendarDays('2026-12-12', 0, 'month', WEEKDAYS);
    expect(days.length % 7).toBe(0);
    expect(days).toHaveLength(35);
    expect(days[0].iso).toBe('2026-11-30');
    expect(days[0].inCurrentMonth).toBe(false);
    expect(days[1].iso).toBe('2026-12-01');
    expect(days[1].inCurrentMonth).toBe(true);
    expect(days[34].iso).toBe('2027-01-03');
    expect(days[34].inCurrentMonth).toBe(false);
  });

  test('formats month and range labels properly', () => {
    const monthDays = buildCalendarDays('2026-12-12', 1, 'month', WEEKDAYS);
    expect(
      formatCalendarRangeLabel(monthDays, 'month', 1, '2026-12-12', 'zh-CN', '至')
    ).toBe('2027 年 01 月');
    expect(
      formatCalendarRangeLabel(monthDays, 'month', 1, '2026-12-12', 'en-US', 'to')
    ).toBe('January 2027');
  });
});

describe('formatGroupRangeCode', () => {
  test('formats single, consecutive, non-consecutive, and multi-season episodes', () => {
    expect(
      formatGroupRangeCode([makeEpisode('1', 1, 5, '2026-12-12')])
    ).toBe('S01E05');

    const binge = Array.from({ length: 12 }, (_, i) =>
      makeEpisode(`b-${i + 1}`, 2, i + 1, '2026-12-12')
    );
    expect(formatGroupRangeCode(binge)).toBe('S02E01–E12');

    expect(
      formatGroupRangeCode([
        makeEpisode('a', 1, 1, '2026-12-12'),
        makeEpisode('b', 1, 3, '2026-12-12'),
      ])
    ).toBe('S01E01, E03');

    expect(
      formatGroupRangeCode([
        makeEpisode('a', 1, 1, '2026-12-12'),
        makeEpisode('b', 1, 3, '2026-12-12'),
        makeEpisode('c', 1, 6, '2026-12-12'),
      ])
    ).toBe('S01E01…E06');

    expect(
      formatGroupRangeCode([
        makeEpisode('a', 1, 1, '2026-12-12'),
        makeEpisode('b', 2, 1, '2026-12-12'),
      ])
    ).toBe('S01–S02');
  });
});

describe('projectCalendarEpisodes and groupDayEpisodes', () => {
  test('groups same-day binge drop episodes into a single series group with accurate counts', () => {
    const bingeEpisodes = Array.from({ length: 24 }, (_, idx) =>
      makeEpisode(
        `ep-${idx + 1}`,
        1,
        idx + 1,
        '2026-12-12',
        idx < 20 ? 'downloaded' : idx < 22 ? 'missing' : 'upcoming'
      )
    );
    const bingeShow = makeSeries('s-binge', '三体', bingeEpisodes);
    const otherShow = makeSeries('s-other', '漫长的季节', [
      makeEpisode('o-1', 1, 4, '2026-12-12', 'downloaded'),
    ]);

    const projected = projectCalendarEpisodes([bingeShow, otherShow], {
      showUnmonitored: false,
      effectiveTimezone: 'Asia/Shanghai',
    });

    const dayItems = projected.get('2026-12-12') ?? [];
    expect(dayItems).toHaveLength(25);

    const groups = groupDayEpisodes(dayItems, 'all');
    expect(groups).toHaveLength(2);

    const threeBodyGroup = groups.find((g) => g.series.id === 's-binge');
    expect(threeBodyGroup).toBeDefined();
    expect(threeBodyGroup!.episodes).toHaveLength(24);
    expect(threeBodyGroup!.rangeCode).toBe('S01E01–E24');
    expect(threeBodyGroup!.counts).toEqual({
      all: 24,
      downloaded: 20,
      missing: 2,
      downloading: 0,
      upcoming: 2,
    });
    expect(threeBodyGroup!.dominantStatus).toBe('missing');

    const missingOnly = groupDayEpisodes(dayItems, 'missing');
    expect(missingOnly).toHaveLength(1);
    expect(missingOnly[0].episodes).toHaveLength(2);
    expect(missingOnly[0].rangeCode).toBe('S01E21–E22');
  });

  test('filters by query, unmonitored flag, and computes range status counts', () => {
    const s1 = makeSeries(
      's1',
      '繁花',
      [makeEpisode('e1', 1, 1, '2026-12-10', 'missing')],
      { originalTitle: 'Blossoms Shanghai' }
    );
    const s2 = makeSeries(
      's2',
      '未监控剧',
      [makeEpisode('e2', 1, 1, '2026-12-11', 'downloaded')],
      { monitored: false }
    );

    const mapMonitored = projectCalendarEpisodes([s1, s2], {
      showUnmonitored: false,
      effectiveTimezone: 'Asia/Shanghai',
      query: 'blossoms',
    });
    expect(mapMonitored.get('2026-12-10')).toHaveLength(1);
    expect(mapMonitored.get('2026-12-11')).toBeUndefined();

    const days = buildCalendarDays('2026-12-12', 0, 'week', WEEKDAYS);
    const counts = computeRangeStatusCounts(days, mapMonitored, false);
    expect(counts.all).toBe(1);
    expect(counts.missing).toBe(1);
  });

  test('returns grid fold policies that avoid +1 folding', () => {
    expect(getGridFoldPolicy('week')).toEqual({
      visibleWhenFolded: 4,
      foldThreshold: 5,
    });
    expect(getGridFoldPolicy('month')).toEqual({
      visibleWhenFolded: 2,
      foldThreshold: 3,
    });
  });

  test('supports Sunday-first weekStart for week and month grids', () => {
    const sunWeekdays = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];
    const weekDays = buildCalendarDays(
      '2026-12-12',
      0,
      'week',
      sunWeekdays,
      'sunday'
    );
    expect(weekDays).toHaveLength(7);
    expect(weekDays[0].iso).toBe('2026-12-06');
    expect(weekDays[0].weekday).toBe('周日');
    expect(weekDays[6].iso).toBe('2026-12-12');

    const monthDays = buildCalendarDays(
      '2026-12-12',
      0,
      'month',
      sunWeekdays,
      'sunday'
    );
    expect(monthDays.length % 7).toBe(0);
    // Dec 1, 2026 is Tuesday -> Sunday start is Nov 29; Dec 31 is Thursday -> Saturday end is Jan 2 (35 days)
    expect(monthDays).toHaveLength(35);
    expect(monthDays[0].iso).toBe('2026-11-29');
    expect(monthDays[0].inCurrentMonth).toBe(false);
    expect(monthDays[2].iso).toBe('2026-12-01');
    expect(monthDays[2].inCurrentMonth).toBe(true);
    expect(monthDays[34].iso).toBe('2027-01-02');
    expect(monthDays[34].inCurrentMonth).toBe(false);
  });

  test('supports dateMode origin vs timezone for cross-day overseas airings', () => {
    const usShow = makeSeries(
      's-us',
      'Severance',
      [makeEpisode('e1', 2, 1, '2026-12-12', 'upcoming')],
      {
        originCountry: 'US',
        network: 'Apple TV+',
      }
    );

    const tzMap = projectCalendarEpisodes([usShow], {
      showUnmonitored: false,
      effectiveTimezone: 'Asia/Shanghai',
      dateMode: 'timezone',
    });
    const originMap = projectCalendarEpisodes([usShow], {
      showUnmonitored: false,
      effectiveTimezone: 'Asia/Shanghai',
      dateMode: 'origin',
    });

    // US prime-time broadcast on 2026-12-12 shifts to 2026-12-13 in Asia/Shanghai
    const tzEntries = tzMap.get('2026-12-13') ?? [];
    expect(tzEntries).toHaveLength(1);
    expect(tzEntries[0].slot?.dayShift).toBe(1);

    // Origin mode keeps the original airDate without dayShift badge
    const originEntries = originMap.get('2026-12-12') ?? [];
    expect(originEntries).toHaveLength(1);
    expect(originEntries[0].slot?.dayShift).toBe(0);
    expect(originMap.get('2026-12-13')).toBeUndefined();
  });
});
