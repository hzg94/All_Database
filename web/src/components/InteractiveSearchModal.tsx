import { useCallback, useEffect, useMemo, useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  ArrowUpCircle,
  CheckCircle2,
  Download,
  ExternalLink,
  FileDown,
  Loader2,
  Magnet,
  Radio,
  Search,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import { useI18n } from '@/i18n/context';
import { formatEpisodeCode } from '@/lib/helpers';
import type {
  Episode,
  IndexerQueryDiag,
  QualityProfile,
  ReleaseCandidate,
  Series,
} from '@/types';

interface InteractiveSearchModalProps {
  series: Series;
  episode: Episode;
  qualityProfile: QualityProfile | undefined;
  onClose: () => void;
  onGrabRelease: (
    seriesId: string,
    episodeId: string,
    release: ReleaseCandidate
  ) => Promise<void>;
}

export function InteractiveSearchModal({
  series,
  episode,
  qualityProfile,
  onClose,
  onGrabRelease,
}: InteractiveSearchModalProps) {
  const { locale, tr, localizeText } = useI18n();
  const [candidates, setCandidates] = useState<ReleaseCandidate[]>([]);
  const [diagnostics, setDiagnostics] = useState<IndexerQueryDiag[]>([]);
  const [queryInput, setQueryInput] = useState('');
  const [loading, setLoading] = useState(true);
  const [hideRejected, setHideRejected] = useState(false);
  const [sortKey, setSortKey] = useState<'score' | 'seeders' | 'size'>('score');
  const [grabbingId, setGrabbingId] = useState<string | null>(null);
  const [grabError, setGrabError] = useState('');

  const runSearch = useCallback(
    async (overrideQuery?: string) => {
      setLoading(true);
      setGrabError('');
      try {
        const res = await api.listReleases(series.id, episode.id, overrideQuery);
        setCandidates(res.releases ?? []);
        setDiagnostics(res.diagnostics ?? []);
        if (overrideQuery === undefined && res.query !== undefined) {
          setQueryInput(res.query);
        }
      } finally {
        setLoading(false);
      }
    },
    [series.id, episode.id]
  );

  useEffect(() => {
    void runSearch();
  }, [runSearch]);

  const visibleCandidates = useMemo(() => {
    const list = hideRejected
      ? candidates.filter((c) => c.rejections.length === 0)
      : candidates;
    return [...list].sort((a, b) => {
      if (sortKey === 'seeders') return b.seeders - a.seeders;
      if (sortKey === 'size') return b.sizeGB - a.sizeGB;
      return b.score - a.score;
    });
  }, [candidates, hideRejected, sortKey]);

  const code = formatEpisodeCode(episode.seasonNumber, episode.episodeNumber);
  const displaySeriesTitle =
    locale === 'en-US' && series.originalTitle
      ? series.originalTitle
      : series.title;

  return (
    <motion.div
      className="fixed inset-0 z-50 flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="interactive-search-title"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.2 }}
    >
      <motion.button
        type="button"
        aria-label={tr('关闭交互式检索窗口', 'Close interactive search modal')}
        onClick={onClose}
        className="glass-backdrop fixed inset-0"
      />

      <motion.div
        initial={{ opacity: 0, y: 28, scale: 0.96 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 18, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 400, damping: 32, mass: 0.85 }}
        className="glass-modal relative z-10 flex max-h-[88vh] w-full max-w-6xl flex-col overflow-hidden rounded-2xl"
      >
        <div className="flex flex-wrap items-start justify-between gap-4 border-b border-slate-900/10 px-6 py-4">
          <div>
            <h2
              id="interactive-search-title"
              className="text-lg font-semibold text-slate-900"
            >
              {tr('交互式真实索引检索', 'Interactive Live Indexer Search')} ·{' '}
              {displaySeriesTitle}{' '}
              <span className="font-mono text-sky-600">{code}</span>
            </h2>
            <p className="mt-1 text-xs text-slate-600">
              {tr('分集：', 'Episode: ')}
              {localizeText(episode.title)} · {tr('画质方案：', 'Profile: ')}
              {qualityProfile
                ? localizeText(qualityProfile.name)
                : tr('默认', 'Default')}
              {episode.quality
                ? ` · ${tr('当前已有：', 'Current: ')}${episode.quality}`
                : ''}
            </p>
          </div>

          <div className="flex items-center gap-3">
            <label className="inline-flex items-center gap-1.5 text-xs text-slate-700 cursor-pointer">
              <input
                type="checkbox"
                checked={hideRejected}
                onChange={(e) => setHideRejected(e.target.checked)}
                className="h-3.5 w-3.5 rounded border-slate-300 accent-sky-600"
              />
              {tr('仅显示通过规则的资源', 'Valid releases only')}
            </label>

            <div className="glass-control inline-flex items-center rounded-xl p-1 text-xs">
              {(
                [
                  ['score', tr('综合评分', 'Score')],
                  ['seeders', tr('做种数', 'Seeders')],
                  ['size', tr('体积', 'Size')],
                ] as const
              ).map(([k, label]) => (
                <button
                  key={k}
                  type="button"
                  onClick={() => setSortKey(k)}
                  className={`rounded-lg px-2.5 py-1 transition-colors ${
                    sortKey === k
                      ? 'glass-active-pill text-slate-900 font-semibold'
                      : 'text-slate-600 hover:text-slate-900'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>

            <button
              type="button"
              onClick={onClose}
              aria-label={tr('关闭窗口', 'Close')}
              className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>

        {/* Live Search Override & Per-Indexer Diagnostics */}
        <div className="border-b border-slate-900/10 bg-slate-900/[0.02] px-6 py-3 space-y-2.5">
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void runSearch(queryInput || '__rss__');
            }}
            className="flex flex-wrap items-center gap-2"
          >
            <div className="relative flex-1 min-w-[220px]">
              <Search className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-slate-400" />
              <input
                type="text"
                value={queryInput}
                onChange={(e) => setQueryInput(e.target.value)}
                placeholder={tr(
                  '输入检索关键词（可自定义译名/罗马音，如 Frieren 01 / 芙莉莲）...',
                  'Enter custom search keywords (e.g. Frieren 01 / S01E01)...'
                )}
                className="glass-control w-full rounded-xl py-1.5 pl-9 pr-3 font-mono text-xs text-slate-900"
              />
            </div>

            <button
              type="submit"
              disabled={loading}
              className="glass-cta inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-semibold text-white whitespace-nowrap disabled:opacity-50"
            >
              {loading ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Search className="h-3.5 w-3.5" />
              )}
              {tr('实时查询', 'Live Query')}
            </button>

            <button
              type="button"
              disabled={loading}
              onClick={() => {
                setQueryInput('');
                void runSearch('__rss__');
              }}
              className="glass-control inline-flex items-center gap-1 rounded-full px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
            >
              <Radio className="h-3.5 w-3.5 text-sky-600" />
              {tr('最新 RSS 源流', 'Latest RSS Feed')}
            </button>
          </form>

          {diagnostics.length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5">
              {diagnostics.map((d) => (
                <span
                  key={d.indexerId}
                  title={`${d.endpoint}\n${d.message}`}
                  className={`inline-flex items-center gap-1 rounded-lg border px-2 py-0.5 font-mono text-[11px] ${
                    d.ok
                      ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-800'
                      : 'border-rose-500/25 bg-rose-500/10 text-rose-700'
                  }`}
                >
                  <span className="font-sans font-medium">{d.indexerName}</span>
                  <span>·</span>
                  <span>
                    {d.ok
                      ? tr(`${d.count}条`, `${d.count} items`)
                      : tr('连接失败', 'Failed')}
                  </span>
                  {d.latencyMs > 0 && (
                    <span className="opacity-75">({d.latencyMs}ms)</span>
                  )}
                </span>
              ))}
            </div>
          )}

          {grabError && (
            <div
              role="alert"
              className="flex items-start gap-2 rounded-xl border border-rose-500/25 bg-rose-500/10 px-3.5 py-2 text-xs text-rose-700 dark:text-rose-300"
            >
              <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5" />
              <span>{localizeText(grabError)}</span>
            </div>
          )}
        </div>

        <div className="flex-1 overflow-auto">
          {loading ? (
            <div className="flex items-center justify-center gap-2 py-20 text-sm text-slate-600">
              <Loader2 className="h-4 w-4 animate-spin text-sky-600" />
              {tr(
                '正在并发请求所有已启用索引器的真实 HTTP 接口...',
                'Concurrently querying live HTTP endpoints across all enabled indexers...'
              )}
            </div>
          ) : visibleCandidates.length === 0 ? (
            <div className="py-16 px-6 text-center space-y-2">
              <p className="text-sm font-medium text-slate-700">
                {tr(
                  `未在在线索引源中检索到匹配「${queryInput || displaySeriesTitle}」的真实种子`,
                  `No live releases found matching "${queryInput || displaySeriesTitle}"`
                )}
              </p>
              <p className="text-xs text-slate-500">
                {tr(
                  '可上方修改中/英文关键词重新查询（例如输入真实连载番剧名或点击「最新 RSS 源流」查看各站实时种子）。',
                  'Try modifying the search keywords above or click "Latest RSS Feed" to browse recent live releases.'
                )}
              </p>
            </div>
          ) : (
            <table className="w-full text-left text-sm">
              <thead className="sticky top-0 bg-white/90 dark:bg-[#0d1527]/90 backdrop-blur-md border-b border-slate-900/10 text-xs text-slate-600">
                <tr>
                  <th className="py-3 pl-6 pr-3 font-medium whitespace-nowrap">
                    {tr('资源标题', 'Release Title')}
                  </th>
                  <th className="px-3 py-3 font-medium whitespace-nowrap">
                    {tr('索引器', 'Indexer')}
                  </th>
                  <th className="px-3 py-3 font-medium whitespace-nowrap">
                    {tr('画质与语言', 'Quality & Language')}
                  </th>
                  <th className="px-3 py-3 font-medium text-right whitespace-nowrap">
                    {tr('体积', 'Size')}
                  </th>
                  <th className="px-3 py-3 font-medium text-right whitespace-nowrap">
                    {tr('做种 / 下载', 'Seeders / Leechers')}
                  </th>
                  <th className="px-3 py-3 font-medium whitespace-nowrap">
                    {tr('规则校验', 'Rule Check')}
                  </th>
                  <th className="py-3 pl-3 pr-6 font-medium text-right whitespace-nowrap">
                    {tr('操作', 'Action')}
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-900/[0.07]">
                {visibleCandidates.map((rel) => {
                  const rejected = rel.rejections.length > 0;
                  return (
                    <tr
                      key={rel.id}
                      className="hover:bg-slate-900/[0.03] transition-colors"
                    >
                      <td className="py-3.5 pl-6 pr-3 max-w-md">
                        <div className="flex items-center gap-2">
                          <p
                            title={rel.title}
                            className="font-mono text-xs text-slate-900 truncate"
                          >
                            {rel.title}
                          </p>
                          {rel.freeleech && (
                            <span className="inline-flex items-center rounded-md bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-700 shrink-0">
                              Free
                            </span>
                          )}
                          {rel.isUpgrade && !rejected && (
                            <span className="inline-flex items-center gap-0.5 rounded-md bg-indigo-500/10 px-1.5 py-0.5 text-[10px] font-semibold text-indigo-700 shrink-0">
                              <ArrowUpCircle className="h-3 w-3" />
                              {tr('洗版', 'Upgrade')}
                            </span>
                          )}
                        </div>
                        <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-slate-500 font-mono tabular-nums">
                          <span>
                            {rel.protocol} · {rel.releaseGroup} ·{' '}
                            {rel.publishedAt ||
                              tr(`${rel.ageHours} 小时前`, `${rel.ageHours}h ago`)}
                          </span>
                          {rel.magnetUrl && (
                            <a
                              href={rel.magnetUrl}
                              title={tr('Magnet 磁力链接', 'Magnet URI')}
                              className="inline-flex items-center gap-0.5 text-[11px] text-sky-600 hover:underline"
                            >
                              <Magnet className="h-3 w-3" />
                              {tr('磁力', 'Magnet')}
                            </a>
                          )}
                          {rel.downloadUrl && (
                            <a
                              href={rel.downloadUrl}
                              target="_blank"
                              rel="noreferrer"
                              title={tr('下载种子 / NZB', 'Download .torrent / .nzb')}
                              className="inline-flex items-center gap-0.5 text-[11px] text-emerald-600 hover:underline"
                            >
                              <FileDown className="h-3 w-3" />
                              {tr('种子', 'File')}
                            </a>
                          )}
                          {rel.pageUrl && (
                            <a
                              href={rel.pageUrl}
                              target="_blank"
                              rel="noreferrer"
                              title={tr('源站发布页', 'Release details page')}
                              className="inline-flex items-center gap-0.5 text-[11px] text-slate-500 hover:text-slate-800 hover:underline"
                            >
                              <ExternalLink className="h-3 w-3" />
                              {tr('原帖', 'Page')}
                            </a>
                          )}
                        </div>
                      </td>
                      <td className="px-3 py-3.5 text-xs text-slate-700 whitespace-nowrap">
                        {rel.indexer}
                      </td>
                      <td className="px-3 py-3.5 text-xs whitespace-nowrap">
                        <span className="font-mono text-slate-900 font-medium">
                          {rel.quality}
                        </span>
                        <span className="text-slate-500">
                          {' '}
                          · {localizeText(rel.language)}
                        </span>
                      </td>
                      <td className="px-3 py-3.5 text-right font-mono text-xs tabular-nums text-slate-700 whitespace-nowrap">
                        {rel.sizeGB > 0 ? `${rel.sizeGB.toFixed(2)} GB` : '—'}
                      </td>
                      <td className="px-3 py-3.5 text-right font-mono text-xs tabular-nums whitespace-nowrap">
                        {rel.seedersKnown !== false ? (
                          <>
                            <span
                              className={
                                rel.seeders >= 10
                                  ? 'text-emerald-600 font-medium'
                                  : rel.seeders >= 3
                                    ? 'text-amber-600 font-medium'
                                    : 'text-red-600 font-medium'
                              }
                            >
                              {rel.seeders}
                            </span>
                            <span className="text-slate-300"> / </span>
                            <span className="text-slate-600">{rel.leechers}</span>
                          </>
                        ) : (
                          <span className="rounded-md bg-slate-900/[0.05] px-1.5 py-0.5 text-[10px] text-slate-600">
                            {tr('RSS 源', 'RSS Feed')}
                          </span>
                        )}
                      </td>
                      <td className="px-3 py-3.5 text-xs max-w-[220px]">
                        {rejected ? (
                          <div
                            title={rel.rejections.join('\n')}
                            className="flex items-start gap-1.5 text-amber-700"
                          >
                            <AlertTriangle
                              className="h-3.5 w-3.5 shrink-0 mt-0.5 text-amber-600"
                              aria-hidden="true"
                            />
                            <span>{localizeText(rel.rejections[0])}</span>
                          </div>
                        ) : (
                          <div className="flex items-center gap-1.5 text-emerald-700">
                            <CheckCircle2
                              className="h-3.5 w-3.5 shrink-0 text-emerald-600"
                              aria-hidden="true"
                            />
                            <span>
                              {tr(
                                `符合画质规则 (${rel.score} 分)`,
                                `Matches profile (${rel.score} pts)`
                              )}
                            </span>
                          </div>
                        )}
                      </td>
                      <td className="py-3.5 pl-3 pr-6 text-right whitespace-nowrap">
                        <button
                          type="button"
                          disabled={grabbingId === rel.id}
                          onClick={async () => {
                            setGrabError('');
                            setGrabbingId(rel.id);
                            try {
                              await onGrabRelease(series.id, episode.id, rel);
                              onClose();
                            } catch (err) {
                              setGrabError(
                                err instanceof Error
                                  ? err.message
                                  : tr('创建下载任务失败', 'Failed to submit download')
                              );
                            } finally {
                              setGrabbingId(null);
                            }
                          }}
                          className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-semibold transition-all whitespace-nowrap ${
                            rejected
                              ? 'glass-control text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]'
                              : 'glass-cta text-white'
                          }`}
                        >
                          <Download className="h-3.5 w-3.5" />
                          {rejected
                            ? tr('强制抓取', 'Force Grab')
                            : tr('抓取下载', 'Grab')}
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          )}
        </div>
      </motion.div>
    </motion.div>
  );
}
