import { useState } from 'react';
import { motion } from 'motion/react';
import {
  ArrowUpCircle,
  ArrowUpRight,
  Link2,
  Search,
  UserSearch,
} from 'lucide-react';
import type { Episode, QualityProfile, Series } from '@/types';
import {
  formatEpisodeCode,
  getCutoffUnmetEpisodes,
  getMissingEpisodes,
} from '@/lib/helpers';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { useI18n } from '@/i18n/context';
import { convertEpisodeAirSlot, normalizeTimezone } from '@/lib/timezone';

interface WantedViewProps {
  series: Series[];
  qualityProfiles: QualityProfile[];
  canEdit: boolean;
  timezone?: string;
  onSelectSeries: (seriesId: string) => void;
  onAutoSearchEpisode: (seriesId: string, episodeId: string) => void;
  onOpenInteractiveSearch: (series: Series, episode: Episode) => void;
  onOpenManualBind?: (series: Series, episode: Episode) => void;
  onSearchAllMissing: () => void;
  onSearchAllCutoff: () => void;
}

export function WantedView({
  series,
  qualityProfiles,
  canEdit,
  timezone,
  onSelectSeries,
  onAutoSearchEpisode,
  onOpenInteractiveSearch,
  onOpenManualBind,
  onSearchAllMissing,
  onSearchAllCutoff,
}: WantedViewProps) {
  const { locale, tr, localizeText } = useI18n();
  const effectiveTimezone = normalizeTimezone(timezone);
  const [tab, setTab] = useState<'missing' | 'cutoff'>('missing');
  const [tabDirection, setTabDirection] = useState<1 | -1>(1);
  const [hasSwitched, setHasSwitched] = useState(false);
  const [bindWantedTabs, tabRect, tabAnimate] = useSlidingIndicator(tab);

  const handleSelectTab = (next: 'missing' | 'cutoff') => {
    setTabDirection(next === 'cutoff' ? 1 : -1);
    setHasSwitched(true);
    setTab(next);
  };

  const missingList = getMissingEpisodes(series);
  const cutoffList = getCutoffUnmetEpisodes(series, qualityProfiles);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-slate-900/10 pb-4">
        <div
          ref={bindWantedTabs}
          role="tablist"
          aria-label={tr('缺失与画质升级分类', 'Missing & Cutoff Unmet tabs')}
          className="glass-control relative inline-flex items-center gap-1 rounded-xl p-1"
        >
          {tabRect.ready && (
            <motion.div
              aria-hidden="true"
              initial={false}
              animate={{
                x: tabRect.left,
                width: tabRect.width,
              }}
              transition={
                tabAnimate
                  ? { type: 'spring', stiffness: 400, damping: 32, mass: 0.8 }
                  : { duration: 0 }
              }
              className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-lg"
            />
          )}
          {(
            [
              {
                id: 'missing',
                label: tr('缺失剧集', 'Missing Episodes'),
                count: missingList.length,
                color: 'text-amber-600',
              },
              {
                id: 'cutoff',
                label: tr('待升级画质', 'Cutoff Unmet'),
                count: cutoffList.length,
                color: 'text-sky-600',
              },
            ] as const
          ).map((item) => {
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                data-indicator-key={item.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => handleSelectTab(item.id)}
                className={`relative z-10 px-3.5 py-1.5 text-xs font-medium rounded-lg transition-colors whitespace-nowrap ${
                  active
                    ? 'text-slate-900 font-semibold'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                {item.label}{' '}
                <span className={`ml-1 font-mono tabular-nums ${item.color}`}>
                  {item.count}
                </span>
              </button>
            );
          })}
        </div>

        {canEdit && tab === 'missing' && (
          <button
            type="button"
            disabled={missingList.length === 0}
            onClick={onSearchAllMissing}
            className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white disabled:opacity-40 disabled:cursor-not-allowed transition-all whitespace-nowrap"
          >
            <Search className="h-3.5 w-3.5" />
            {tr(
              `一键检索全部缺失 (${missingList.length})`,
              `Search All Missing (${missingList.length})`
            )}
          </button>
        )}

        {canEdit && tab === 'cutoff' && (
          <button
            type="button"
            disabled={cutoffList.length === 0}
            onClick={onSearchAllCutoff}
            className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white disabled:opacity-40 disabled:cursor-not-allowed transition-all whitespace-nowrap"
          >
            <ArrowUpCircle className="h-3.5 w-3.5" />
            {tr(
              `一键自动洗版升级 (${cutoffList.length})`,
              `Upgrade All Cutoff Unmet (${cutoffList.length})`
            )}
          </button>
        )}
      </div>

      <div className="overflow-x-clip">
        <motion.div
          key={tab}
          initial={hasSwitched ? { x: tabDirection * 72 } : false}
          animate={{ x: 0 }}
          transition={{ type: 'spring', stiffness: 360, damping: 34, mass: 0.85 }}
        >
          {tab === 'missing' && (
            <div className="glass-panel overflow-x-auto rounded-2xl">
              {missingList.length === 0 ? (
                <div className="px-6 py-16 text-center">
                  <p className="text-sm font-medium text-emerald-600">
                    {tr(
                      '所有监控中的已播剧集均已入库或正在下载',
                      'All monitored aired episodes are downloaded or in queue'
                    )}
                  </p>
                  <p className="mt-1 text-xs text-slate-500">
                    {tr(
                      '新剧集播出后若未自动命中 RSS，将汇总显示在此队列中。',
                      'Newly aired episodes not grabbed automatically via RSS will appear here.'
                    )}
                  </p>
                </div>
              ) : (
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr className="border-b border-slate-900/10 bg-slate-900/[0.02] text-xs text-slate-500">
                      <th className="py-3.5 pl-5 pr-3 font-medium">
                        {tr('剧集标题', 'Series')}
                      </th>
                      <th className="px-3 py-3.5 font-medium">
                        {tr('集号', 'Episode')}
                      </th>
                      <th className="px-3 py-3.5 font-medium">
                        {tr('分集名称', 'Title')}
                      </th>
                      <th className="px-3 py-3.5 font-medium">
                        {tr('播出时间', 'Air Date')} ({effectiveTimezone})
                      </th>
                      <th className="py-3.5 pl-3 pr-5 font-medium text-right">
                        {tr('操作', 'Actions')}
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-900/[0.07]">
                    {missingList.map(({ series: s, episode: ep }) => {
                      const code = formatEpisodeCode(
                        ep.seasonNumber,
                        ep.episodeNumber
                      );
                      const displaySeriesTitle =
                        locale === 'en-US' && s.originalTitle
                          ? s.originalTitle
                          : s.title;
                      const slot = convertEpisodeAirSlot(
                        s,
                        ep.airDate,
                        effectiveTimezone
                      );
                      return (
                        <tr
                          key={ep.id}
                          className="hover:bg-slate-900/[0.03] transition-colors"
                        >
                          <td className="py-3.5 pl-5 pr-3 whitespace-nowrap">
                            <button
                              type="button"
                              onClick={() => onSelectSeries(s.id)}
                              className="font-medium text-slate-900 hover:text-sky-600 transition-colors"
                            >
                              {displaySeriesTitle}
                            </button>
                          </td>
                          <td className="px-3 py-3.5 font-mono text-xs text-amber-600 font-medium whitespace-nowrap">
                            {code}
                          </td>
                          <td className="px-3 py-3.5 text-sm text-slate-900">
                            {localizeText(ep.title)}
                          </td>
                          <td className="px-3 py-3.5 font-mono text-xs tabular-nums text-slate-500 whitespace-nowrap">
                            {slot
                              ? `${slot.localDateIso} ${slot.localTime}`
                              : ep.airDate}
                          </td>
                          <td className="py-3.5 pl-3 pr-5 text-right whitespace-nowrap">
                            {canEdit && (
                              <div className="inline-flex items-center gap-2">
                                <button
                                  type="button"
                                  onClick={() =>
                                    onAutoSearchEpisode(s.id, ep.id)
                                  }
                                  className="glass-nav-active inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-sky-700 hover:bg-sky-500/20 transition-all whitespace-nowrap"
                                >
                                  <Search className="h-3.5 w-3.5" />
                                  {tr('自动检索', 'Auto Search')}
                                </button>
                                <button
                                  type="button"
                                  onClick={() =>
                                    onOpenInteractiveSearch(s, ep)
                                  }
                                  className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] hover:text-slate-900 transition-colors whitespace-nowrap"
                                >
                                  <UserSearch className="h-3.5 w-3.5" />
                                  {tr('交互式检索', 'Interactive')}
                                </button>
                                {onOpenManualBind && (
                                  <button
                                    type="button"
                                    onClick={() => onOpenManualBind(s, ep)}
                                    className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] hover:text-sky-700 transition-colors whitespace-nowrap"
                                  >
                                    <Link2 className="h-3.5 w-3.5" />
                                    {tr('绑定本地', 'Bind Local')}
                                  </button>
                                )}
                              </div>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              )}
            </div>
          )}

          {tab === 'cutoff' && (
            <div className="glass-panel overflow-x-auto rounded-2xl">
              {cutoffList.length === 0 ? (
                <div className="px-6 py-16 text-center text-sm text-slate-600">
                  {tr(
                    '当前所有已入库分集均已达到设定画质阈值',
                    'All downloaded episodes meet or exceed their quality profile cutoff'
                  )}
                </div>
              ) : (
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr className="border-b border-slate-900/10 bg-slate-900/[0.02] text-xs text-slate-500">
                      <th className="py-3.5 pl-5 pr-3 font-medium">
                        {tr('剧集标题', 'Series')}
                      </th>
                      <th className="px-3 py-3.5 font-medium">
                        {tr('集号与分集', 'Episode')}
                      </th>
                      <th className="px-3 py-3.5 font-medium">
                        {tr('画质配置', 'Quality Profile')}
                      </th>
                      <th className="px-3 py-3.5 font-medium">
                        {tr('当前 → 目标画质', 'Current → Cutoff')}
                      </th>
                      <th className="py-3.5 pl-3 pr-5 font-medium text-right">
                        {tr('操作', 'Actions')}
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-900/[0.07]">
                    {cutoffList.map((item) => {
                      const code = formatEpisodeCode(
                        item.episode.seasonNumber,
                        item.episode.episodeNumber
                      );
                      const displaySeriesTitle =
                        locale === 'en-US' && item.series.originalTitle
                          ? item.series.originalTitle
                          : item.series.title;
                      return (
                        <tr
                          key={item.episode.id}
                          className="hover:bg-slate-900/[0.03] transition-colors"
                        >
                          <td className="py-3.5 pl-5 pr-3 whitespace-nowrap">
                            <button
                              type="button"
                              onClick={() => onSelectSeries(item.series.id)}
                              className="font-medium text-slate-900 hover:text-sky-600 transition-colors"
                            >
                              {displaySeriesTitle}
                            </button>
                          </td>
                          <td className="px-3 py-3.5 whitespace-nowrap">
                            <span className="font-mono text-xs text-slate-800">
                              {code}
                            </span>
                            <span className="ml-2 text-xs text-slate-500">
                              {localizeText(item.episode.title)}
                            </span>
                          </td>
                          <td className="px-3 py-3.5 text-xs text-slate-700 whitespace-nowrap">
                            {localizeText(item.profileName)}
                          </td>
                          <td className="px-3 py-3.5 font-mono text-xs whitespace-nowrap">
                            <span className="text-amber-600 font-medium">
                              {item.currentQuality}
                            </span>
                            <ArrowUpRight
                              className="mx-1.5 inline h-3.5 w-3.5 text-slate-400"
                              aria-hidden="true"
                            />
                            <span className="text-emerald-600 font-medium">
                              {item.cutoffQuality}
                            </span>
                          </td>
                          <td className="py-3.5 pl-3 pr-5 text-right whitespace-nowrap">
                            {canEdit && (
                              <div className="inline-flex items-center gap-2">
                                <button
                                  type="button"
                                  onClick={() =>
                                    onAutoSearchEpisode(
                                      item.series.id,
                                      item.episode.id
                                    )
                                  }
                                  className="glass-nav-active inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-sky-700 hover:bg-sky-500/20 transition-all"
                                >
                                  <ArrowUpCircle className="h-3.5 w-3.5" />
                                  {tr('自动升级', 'Auto Upgrade')}
                                </button>
                                <button
                                  type="button"
                                  onClick={() =>
                                    onOpenInteractiveSearch(
                                      item.series,
                                      item.episode
                                    )
                                  }
                                  className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] hover:text-slate-900 transition-colors"
                                >
                                  <UserSearch className="h-3.5 w-3.5" />
                                  {tr('挑选升级源', 'Pick Release')}
                                </button>
                                {onOpenManualBind && (
                                  <button
                                    type="button"
                                    onClick={() =>
                                      onOpenManualBind(
                                        item.series,
                                        item.episode
                                      )
                                    }
                                    className="glass-control inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] hover:text-sky-700 transition-colors"
                                  >
                                    <Link2 className="h-3.5 w-3.5" />
                                    {tr('绑定本地', 'Bind Local')}
                                  </button>
                                )}
                              </div>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              )}
            </div>
          )}
        </motion.div>
      </div>
    </div>
  );
}
