import { useCallback, useEffect, useState } from 'react';
import { motion } from 'motion/react';
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  ExternalLink,
  FileDown,
  Loader2,
  Magnet,
  RefreshCw,
  Search,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import type {
  BootstrapPayload,
  Indexer,
  IndexerQueryDiag,
  ReleaseCandidate,
} from '@/types';

interface IndexerLivePreviewModalProps {
  indexer: Indexer;
  onClose: () => void;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onNotify: (message: string) => void;
}

export function IndexerLivePreviewModal({
  indexer,
  onClose,
  onBootstrapUpdated,
  onNotify,
}: IndexerLivePreviewModalProps) {
  const [queryInput, setQueryInput] = useState('');
  const [releases, setReleases] = useState<ReleaseCandidate[]>([]);
  const [diag, setDiag] = useState<IndexerQueryDiag | null>(null);
  const [loading, setLoading] = useState(true);

  const runPreview = useCallback(
    async (q: string) => {
      setLoading(true);
      try {
        const res = await api.previewIndexer(indexer.id, q);
        setReleases(res.releases ?? []);
        setDiag(res.diagnostic);
        if (res.bootstrap && onBootstrapUpdated) {
          onBootstrapUpdated(res.bootstrap);
        }
      } catch (err) {
        setReleases([]);
        setDiag({
          indexerId: indexer.id,
          indexerName: indexer.name,
          implementation: indexer.implementation ?? 'Torznab',
          query: q,
          endpoint: indexer.url,
          count: 0,
          latencyMs: 0,
          ok: false,
          message: err instanceof Error ? err.message : '实时抓取失败',
        });
      } finally {
        setLoading(false);
      }
    },
    [indexer.id, indexer.implementation, indexer.name, indexer.url, onBootstrapUpdated]
  );

  useEffect(() => {
    void runPreview('');
  }, [runPreview]);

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

  const copyText = async (text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text);
      onNotify(`已复制${label}`);
    } catch {
      onNotify(`复制失败，请手动右键复制${label}`);
    }
  };

  return (
    <motion.div
      className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-5"
      role="dialog"
      aria-modal="true"
      aria-labelledby="indexer-live-preview-title"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.2 }}
    >
      <motion.button
        type="button"
        aria-label="关闭索引器实时数据窗口"
        onClick={onClose}
        className="glass-backdrop fixed inset-0"
      />

      <motion.div
        initial={{ opacity: 0, y: 26, scale: 0.96 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 16, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 390, damping: 32, mass: 0.85 }}
        className="glass-modal relative z-10 flex max-h-[88vh] w-full max-w-6xl flex-col overflow-hidden rounded-2xl"
      >
        <div className="flex flex-wrap items-start justify-between gap-4 border-b border-slate-900/10 px-6 py-4">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h2
                id="indexer-live-preview-title"
                className="text-lg font-semibold text-slate-900"
              >
                实时索引数据流 · {indexer.name}
              </h2>
              <span className="rounded-full border border-sky-500/25 bg-sky-500/10 px-2.5 py-0.5 font-mono text-[11px] font-semibold text-sky-700">
                {indexer.implementation || indexer.protocol}
              </span>
            </div>
            <p className="mt-1 text-xs text-slate-500 font-mono truncate max-w-3xl">
              {diag?.endpoint || indexer.url}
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

        {/* Live Search & Diagnostic Strip */}
        <div className="border-b border-slate-900/10 bg-slate-900/[0.02] px-6 py-3.5 space-y-2.5">
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void runPreview(queryInput);
            }}
            className="flex flex-wrap items-center gap-2.5"
          >
            <div className="relative flex-1 min-w-[220px]">
              <Search className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-slate-400" />
              <input
                type="text"
                value={queryInput}
                onChange={(e) => setQueryInput(e.target.value)}
                placeholder="输入关键词测试真实搜索（如 Frieren / 芙莉莲 / 1080p），留空读取最新 RSS 流..."
                className="glass-control w-full rounded-xl py-2 pl-9 pr-3 text-xs text-slate-900"
              />
            </div>

            <button
              type="submit"
              disabled={loading}
              className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white whitespace-nowrap disabled:opacity-50"
            >
              {loading ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Search className="h-3.5 w-3.5" />
              )}
              实时检索
            </button>

            <button
              type="button"
              disabled={loading}
              onClick={() => {
                setQueryInput('');
                void runPreview('');
              }}
              className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
              最新 RSS 流
            </button>
          </form>

          {diag && (
            <div
              className={`flex flex-wrap items-center justify-between gap-2 rounded-xl border px-3.5 py-2 text-xs ${
                diag.ok
                  ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-800'
                  : 'border-rose-500/30 bg-rose-500/10 text-rose-800'
              }`}
            >
              <div className="flex items-center gap-2 min-w-0">
                {diag.ok ? (
                  <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 shrink-0" />
                ) : (
                  <AlertTriangle className="h-3.5 w-3.5 text-rose-600 shrink-0" />
                )}
                <span className="font-medium truncate">{diag.message}</span>
              </div>
              <span className="font-mono text-[11px] shrink-0">
                {diag.latencyMs > 0 ? `${diag.latencyMs} ms` : ''}
              </span>
            </div>
          )}
        </div>

        {/* Results Table */}
        <div className="flex-1 overflow-auto">
          {loading ? (
            <div className="flex items-center justify-center gap-2 py-20 text-sm text-slate-600">
              <Loader2 className="h-4 w-4 animate-spin text-sky-600" />
              正在通过真实 HTTP 请求拉取 {indexer.name} 实时索引数据...
            </div>
          ) : releases.length === 0 ? (
            <div className="py-16 px-6 text-center space-y-2">
              <p className="text-sm font-medium text-slate-700">
                {diag?.ok
                  ? '当前关键词未匹配到发布项'
                  : '未能从该索引源获取到数据'}
              </p>
              <p className="text-xs text-slate-500">
                {diag?.ok
                  ? '可尝试切换其他中/日/英剧集名关键词，或点击「最新 RSS 流」查看站点实时发布列表。'
                  : '请检查当前网络环境能否直连该站点，或在系统环境变量中配置 HTTP_PROXY / HTTPS_PROXY。'}
              </p>
            </div>
          ) : (
            <table className="w-full text-left text-sm">
              <thead className="sticky top-0 bg-white/90 dark:bg-[#0d1527]/90 backdrop-blur-md border-b border-slate-900/10 text-xs text-slate-600">
                <tr>
                  <th className="py-3 pl-6 pr-3 font-medium whitespace-nowrap">
                    真实种子标题 / 发布时间
                  </th>
                  <th className="px-3 py-3 font-medium whitespace-nowrap">
                    解析画质与字幕
                  </th>
                  <th className="px-3 py-3 font-medium text-right whitespace-nowrap">
                    体积
                  </th>
                  <th className="px-3 py-3 font-medium text-right whitespace-nowrap">
                    做种 / 下载
                  </th>
                  <th className="py-3 pl-3 pr-6 font-medium text-right whitespace-nowrap">
                    真实链接
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-900/[0.07]">
                {releases.map((rel) => (
                  <tr
                    key={rel.id}
                    className="hover:bg-slate-900/[0.03] transition-colors"
                  >
                    <td className="py-3 pl-6 pr-3 max-w-xl">
                      <p
                        title={rel.title}
                        className="font-mono text-xs text-slate-900 break-all line-clamp-2"
                      >
                        {rel.title}
                      </p>
                      <p className="mt-1 text-[11px] text-slate-500 font-mono">
                        发布组：{rel.releaseGroup}
                        {rel.publishedAt
                          ? ` · ${rel.publishedAt}`
                          : ` · ${rel.ageHours} 小时前`}
                        {rel.infoHash ? ` · Hash: ${rel.infoHash.slice(0, 10)}…` : ''}
                      </p>
                    </td>
                    <td className="px-3 py-3 text-xs whitespace-nowrap">
                      <span className="font-mono font-medium text-slate-900">
                        {rel.quality}
                      </span>
                      <span className="text-slate-500"> · {rel.language}</span>
                    </td>
                    <td className="px-3 py-3 text-right font-mono text-xs tabular-nums text-slate-700 whitespace-nowrap">
                      {rel.sizeGB > 0 ? `${rel.sizeGB.toFixed(2)} GB` : '—'}
                    </td>
                    <td className="px-3 py-3 text-right font-mono text-xs tabular-nums whitespace-nowrap">
                      {rel.seedersKnown ? (
                        <>
                          <span
                            className={
                              rel.seeders >= 10
                                ? 'text-emerald-600 font-medium'
                                : rel.seeders >= 1
                                  ? 'text-amber-600 font-medium'
                                  : 'text-slate-500'
                            }
                          >
                            {rel.seeders}
                          </span>
                          <span className="text-slate-300"> / </span>
                          <span className="text-slate-600">{rel.leechers}</span>
                        </>
                      ) : (
                        <span className="rounded-md bg-slate-900/[0.05] px-1.5 py-0.5 text-[10px] text-slate-600">
                          RSS 源
                        </span>
                      )}
                    </td>
                    <td className="py-3 pl-3 pr-6 text-right whitespace-nowrap">
                      <div className="inline-flex items-center gap-1.5">
                        {rel.magnetUrl && (
                          <button
                            type="button"
                            onClick={() =>
                              void copyText(rel.magnetUrl!, '磁力链接 (Magnet)')
                            }
                            title="复制真实 Magnet 磁力链接"
                            className="glass-control inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[11px] font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08]"
                          >
                            <Magnet className="h-3 w-3" />
                            磁力
                            <Copy className="h-2.5 w-2.5 opacity-70" />
                          </button>
                        )}
                        {rel.downloadUrl && (
                          <a
                            href={rel.downloadUrl}
                            target="_blank"
                            rel="noreferrer"
                            title="下载 .torrent 种子文件"
                            className="glass-control inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[11px] font-medium text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08]"
                          >
                            <FileDown className="h-3 w-3" />
                            种子
                          </a>
                        )}
                        {rel.pageUrl && (
                          <a
                            href={rel.pageUrl}
                            target="_blank"
                            rel="noreferrer"
                            title="打开源站发布详情页"
                            className="glass-control inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[11px] text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
                          >
                            <ExternalLink className="h-3 w-3" />
                            原帖
                          </a>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </motion.div>
    </motion.div>
  );
}
