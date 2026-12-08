import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Eye,
  EyeOff,
  Film,
  Globe,
  Image as ImageIcon,
  KeyRound,
  Loader2,
  Network,
  PlugZap,
  Save,
  Sparkles,
  Tv,
} from 'lucide-react';
import type { MetadataConfig, MetadataSource } from '@/types';
import { GlassSelect } from './GlassSelect';

interface MetadataTestOutcome {
  ok: boolean;
  latencyMs: number;
  detail: string;
}

interface MetadataSettingsPanelProps {
  metadata?: MetadataConfig;
  isAdmin: boolean;
  canEdit: boolean;
  onSave: (config: MetadataConfig) => Promise<void>;
  onTest: (
    target: 'tmdb' | 'douban' | 'all',
    config: MetadataConfig
  ) => Promise<MetadataTestOutcome>;
}

const DEFAULT_METADATA_CONFIG: MetadataConfig = {
  tmdbEnabled: true,
  tmdbApiKey: '',
  tmdbBaseUrl: 'https://api.themoviedb.org/3',
  tmdbImageBaseUrl: 'https://image.tmdb.org/t/p',
  tmdbLanguage: 'zh-CN',
  doubanEnabled: true,
  doubanBaseUrl: 'https://movie.douban.com',
  doubanMobileUrl: '',
  doubanCookie: '',
  preferSource: 'hybrid',
  enableImageProxy: true,
  httpProxy: '',
};

export function MetadataSettingsPanel({
  metadata,
  isAdmin,
  canEdit,
  onSave,
  onTest,
}: MetadataSettingsPanelProps) {
  const [draft, setDraft] = useState<MetadataConfig>(() => ({
    ...DEFAULT_METADATA_CONFIG,
    ...metadata,
  }));
  const [showTmdbKey, setShowTmdbKey] = useState(false);
  const [showDoubanToken, setShowDoubanToken] = useState(false);
  const [saving, setSaving] = useState(false);
  const [testingTarget, setTestingTarget] = useState<
    'tmdb' | 'douban' | 'all' | null
  >(null);
  const [testResults, setTestResults] = useState<
    Partial<Record<'tmdb' | 'douban' | 'all', MetadataTestOutcome>>
  >({});

  useEffect(() => {
    if (metadata) {
      setDraft({
        ...DEFAULT_METADATA_CONFIG,
        ...metadata,
      });
    }
  }, [metadata]);

  const handleTest = async (target: 'tmdb' | 'douban' | 'all') => {
    setTestingTarget(target);
    try {
      const res = await onTest(target, draft);
      setTestResults((prev) => ({ ...prev, [target]: res }));
    } catch (err) {
      setTestResults((prev) => ({
        ...prev,
        [target]: {
          ok: false,
          latencyMs: 0,
          detail: err instanceof Error ? err.message : '连通性检测异常',
        },
      }));
    } finally {
      setTestingTarget(null);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!isAdmin) return;
    setSaving(true);
    try {
      await onSave(draft);
    } finally {
      setSaving(false);
    }
  };

  const renderTestBadge = (target: 'tmdb' | 'douban' | 'all') => {
    const res = testResults[target];
    if (!res) return null;
    return (
      <div
        className={`mt-3 flex items-start gap-2 rounded-xl border px-3.5 py-2.5 text-xs ${
          res.ok
            ? 'border-emerald-200 bg-emerald-50/80 dark:border-emerald-500/30 dark:bg-emerald-500/12 text-emerald-900 dark:text-emerald-200'
            : 'border-amber-200 bg-amber-50/85 dark:border-amber-500/30 dark:bg-amber-500/12 text-amber-900 dark:text-amber-200'
        }`}
      >
        {res.ok ? (
          <CheckCircle2 className="h-4 w-4 shrink-0 mt-0.5 text-emerald-600" />
        ) : (
          <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5 text-amber-600" />
        )}
        <div className="min-w-0 flex-1">
          <p className="font-medium leading-relaxed break-words">{res.detail}</p>
          {res.latencyMs > 0 && (
            <p className="mt-0.5 font-mono text-[11px] opacity-75">
              响应耗时 {res.latencyMs} ms
            </p>
          )}
        </div>
      </div>
    );
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-6">
      <section className="glass-panel rounded-2xl p-6 space-y-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex items-start gap-3">
            <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-sky-500/12 border border-sky-500/20 text-sky-600">
              <Sparkles className="h-5 w-5" />
            </div>
            <div>
              <h3 className="text-base font-semibold text-slate-900">
                TMDB × 豆瓣双源元数据融合引擎
              </h3>
              <p className="mt-0.5 text-xs text-slate-500 leading-relaxed max-w-3xl">
                入库与刷新时自动并发聚合豆瓣中文译名、剧情简介、豆瓣评分演职员，以及 TMDB 精确分季/分集标题、首播排期与高清海报；内置服务端图片缓存通道。
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2.5">
            {canEdit && (
              <button
                type="button"
                disabled={testingTarget !== null}
                onClick={() => void handleTest('all')}
                className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50 whitespace-nowrap"
              >
                {testingTarget === 'all' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <PlugZap className="h-3.5 w-3.5" />
                )}
                一键检测双源连通性
              </button>
            )}
            {isAdmin && (
              <button
                type="submit"
                disabled={saving}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white disabled:opacity-50 whitespace-nowrap"
              >
                {saving ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Save className="h-3.5 w-3.5" />
                )}
                {saving ? '保存中...' : '保存元数据配置'}
              </button>
            )}
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-4 pt-2 border-t border-slate-900/10">
          <div className="block text-xs">
            <span className="text-slate-600 font-medium">默认检索与水合策略</span>
            <div className="mt-1.5">
              <GlassSelect
                ariaLabel="默认检索与水合策略"
                value={draft.preferSource}
                onChange={(val) => {
                  if (!isAdmin) return;
                  setDraft({ ...draft, preferSource: val as MetadataSource });
                }}
                className="w-full"
                options={[
                  {
                    value: 'hybrid',
                    label: '双源智能融合（推荐：豆瓣译名评分 + TMDB 分集排期）',
                  },
                  {
                    value: 'douban',
                    label: '豆瓣优先（免密钥直连，侧重华语译名与豆瓣热榜）',
                  },
                  {
                    value: 'tmdb',
                    label: 'TMDB 优先（侧重国际标准分季与分集剧照）',
                  },
                ]}
              />
            </div>
          </div>

          <label className="block text-xs">
            <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
              <Network className="h-3.5 w-3.5 text-slate-400" />
              网络转发网关（可选）
            </span>
            <input
              type="text"
              disabled={!isAdmin}
              value={draft.httpProxy ?? ''}
              onChange={(e) =>
                setDraft({ ...draft, httpProxy: e.target.value })
              }
              placeholder="选填网关地址（也可通过环境变量 JUMAI_METADATA_PROXY 配置）"
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 placeholder:text-slate-400"
            />
          </label>

          <div className="flex items-end pb-1">
            <label className="flex items-start gap-2.5 rounded-xl border border-slate-900/10 bg-white/55 dark:bg-white/[0.03] px-3.5 py-2 text-xs text-slate-700 cursor-pointer w-full">
              <input
                type="checkbox"
                disabled={!isAdmin}
                checked={draft.enableImageProxy}
                onChange={(e) =>
                  setDraft({ ...draft, enableImageProxy: e.target.checked })
                }
                className="mt-0.5 h-4 w-4 rounded border-slate-300 accent-sky-600"
              />
              <span className="min-w-0">
                <span className="inline-flex items-center gap-1 font-semibold text-slate-900">
                  <ImageIcon className="h-3.5 w-3.5 text-sky-600" />
                  启用服务端海报图片缓存转发
                </span>
                <span className="block text-[11px] text-slate-500 mt-0.5">
                  通过服务端统一拉取并走内存 TTL 缓存，保障海报墙高速稳定加载
                </span>
              </span>
            </label>
          </div>
        </div>

        {renderTestBadge('all')}
      </section>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <section className="glass-panel rounded-2xl p-6 flex flex-col justify-between space-y-5">
          <div className="space-y-4">
            <div className="flex items-start justify-between gap-3">
              <div className="flex items-center gap-3">
                <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-sky-500/12 border border-sky-500/20 text-sky-600">
                  <Tv className="h-4 w-4" />
                </div>
                <div>
                  <div className="flex items-center gap-2">
                    <h4 className="text-sm font-semibold text-slate-900">
                      TMDB (The Movie Database)
                    </h4>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-medium border ${
                        draft.tmdbEnabled
                          ? draft.tmdbApiKey.trim()
                            ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                            : 'border-amber-500/25 bg-amber-500/10 text-amber-700'
                          : 'border-slate-900/10 bg-slate-900/[0.04] text-slate-500'
                      }`}
                    >
                      {!draft.tmdbEnabled
                        ? '已停用'
                        : draft.tmdbApiKey.trim()
                          ? '密钥已配置'
                          : '待填 API Key'}
                    </span>
                  </div>
                  <p className="mt-0.5 text-xs text-slate-500">
                    提供精确分季/分集列表、首播日期、IMDb 映射与高清剧照海报
                  </p>
                </div>
              </div>

              <label className="inline-flex items-center gap-2 text-xs font-medium text-slate-700 cursor-pointer shrink-0">
                <input
                  type="checkbox"
                  disabled={!isAdmin}
                  checked={draft.tmdbEnabled}
                  onChange={(e) =>
                    setDraft({ ...draft, tmdbEnabled: e.target.checked })
                  }
                  className="h-4 w-4 rounded border-slate-300 accent-sky-600"
                />
                启用 TMDB
              </label>
            </div>

            <div className="space-y-3.5">
              <label className="block text-xs">
                <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
                  <KeyRound className="h-3.5 w-3.5 text-sky-600" />
                  TMDB v3 API Key 或 v4 Read Access Token
                </span>
                <div className="relative mt-1.5">
                  <input
                    type={showTmdbKey ? 'text' : 'password'}
                    disabled={!isAdmin}
                    value={draft.tmdbApiKey}
                    onChange={(e) =>
                      setDraft({ ...draft, tmdbApiKey: e.target.value })
                    }
                    placeholder="填写 v3 API Key 或 v4 Read Access Token（或环境变量 TMDB_API_KEY）"
                    className="glass-control w-full rounded-xl py-2 pl-3 pr-9 font-mono text-xs text-slate-900 placeholder:text-slate-400"
                  />
                  <button
                    type="button"
                    onClick={() => setShowTmdbKey((v) => !v)}
                    aria-label={showTmdbKey ? '隐藏密钥' : '显示密钥'}
                    className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700"
                  >
                    {showTmdbKey ? (
                      <EyeOff className="h-3.5 w-3.5" />
                    ) : (
                      <Eye className="h-3.5 w-3.5" />
                    )}
                  </button>
                </div>
              </label>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                <div className="block text-xs">
                  <span className="text-slate-600">元数据语言偏好</span>
                  <div className="mt-1.5">
                    <GlassSelect
                      ariaLabel="TMDB 元数据语言"
                      value={draft.tmdbLanguage}
                      onChange={(val) => {
                        if (!isAdmin) return;
                        setDraft({ ...draft, tmdbLanguage: val });
                      }}
                      mono
                      className="w-full"
                      options={[
                        { value: 'zh-CN', label: 'zh-CN (简体中文)' },
                        { value: 'zh-TW', label: 'zh-TW (繁體中文)' },
                        { value: 'en-US', label: 'en-US (English)' },
                        { value: 'ja-JP', label: 'ja-JP (日本語)' },
                      ]}
                    />
                  </div>
                </div>

                <label className="block text-xs">
                  <span className="text-slate-600">API 服务地址</span>
                  <input
                    type="text"
                    disabled={!isAdmin}
                    value={draft.tmdbBaseUrl}
                    onChange={(e) =>
                      setDraft({ ...draft, tmdbBaseUrl: e.target.value })
                    }
                    placeholder="https://api.themoviedb.org/3"
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                  />
                </label>
              </div>

              <label className="block text-xs">
                <span className="text-slate-600">海报与剧照图片服务地址</span>
                <input
                  type="text"
                  disabled={!isAdmin}
                  value={draft.tmdbImageBaseUrl}
                  onChange={(e) =>
                    setDraft({ ...draft, tmdbImageBaseUrl: e.target.value })
                  }
                  placeholder="https://image.tmdb.org/t/p"
                  className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                />
              </label>
            </div>

            {renderTestBadge('tmdb')}
          </div>

          <div className="border-t border-slate-900/10 pt-3.5 flex items-center justify-between gap-3 text-xs">
            <span className="text-slate-500">
              支持 `tmdb:95396` 或 `tt11280740` 快捷检索
            </span>
            {canEdit && (
              <button
                type="button"
                disabled={testingTarget !== null}
                onClick={() => void handleTest('tmdb')}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {testingTarget === 'tmdb' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <PlugZap className="h-3.5 w-3.5" />
                )}
                测试 TMDB 连接
              </button>
            )}
          </div>
        </section>

        <section className="glass-panel rounded-2xl p-6 flex flex-col justify-between space-y-5">
          <div className="space-y-4">
            <div className="flex items-start justify-between gap-3">
              <div className="flex items-center gap-3">
                <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-emerald-500/12 border border-emerald-500/20 text-emerald-600">
                  <Globe className="h-4 w-4" />
                </div>
                <div>
                  <div className="flex items-center gap-2">
                    <h4 className="text-sm font-semibold text-slate-900">
                      豆瓣电影 / 剧集 (Douban)
                    </h4>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-medium border ${
                        draft.doubanEnabled
                          ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                          : 'border-slate-900/10 bg-slate-900/[0.04] text-slate-500'
                      }`}
                    >
                      {draft.doubanEnabled ? '免密钥就绪' : '已停用'}
                    </span>
                  </div>
                  <p className="mt-0.5 text-xs text-slate-500">
                    开箱即用获取华语译名、豆瓣评分、热门剧集/番剧榜单、导演与主演阵容
                  </p>
                </div>
              </div>

              <label className="inline-flex items-center gap-2 text-xs font-medium text-slate-700 cursor-pointer shrink-0">
                <input
                  type="checkbox"
                  disabled={!isAdmin}
                  checked={draft.doubanEnabled}
                  onChange={(e) =>
                    setDraft({ ...draft, doubanEnabled: e.target.checked })
                  }
                  className="h-4 w-4 rounded border-slate-300 accent-emerald-600"
                />
                启用豆瓣
              </label>
            </div>

            <div className="space-y-3.5">
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                <label className="block text-xs">
                  <span className="text-slate-600">豆瓣主站地址</span>
                  <input
                    type="text"
                    disabled={!isAdmin}
                    value={draft.doubanBaseUrl}
                    onChange={(e) =>
                      setDraft({ ...draft, doubanBaseUrl: e.target.value })
                    }
                    placeholder="默认使用官方站点地址"
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                  />
                </label>

                <label className="block text-xs">
                  <span className="text-slate-600">移动端元数据地址</span>
                  <input
                    type="text"
                    disabled={!isAdmin}
                    value={draft.doubanMobileUrl}
                    onChange={(e) =>
                      setDraft({ ...draft, doubanMobileUrl: e.target.value })
                    }
                    placeholder="留空自动使用默认移动端地址"
                    className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                  />
                </label>
              </div>

              <label className="block text-xs">
                <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
                  <Film className="h-3.5 w-3.5 text-emerald-600" />
                  可选会话标识（用于批量同步场景）
                </span>
                <div className="relative mt-1.5">
                  <input
                    type={showDoubanToken ? 'text' : 'password'}
                    disabled={!isAdmin}
                    value={draft.doubanCookie ?? ''}
                    onChange={(e) =>
                      setDraft({ ...draft, doubanCookie: e.target.value })
                    }
                    placeholder="默认留空即可免密钥运行（也可通过环境变量 DOUBAN_COOKIE 配置）"
                    className="glass-control w-full rounded-xl py-2 pl-3 pr-9 font-mono text-xs text-slate-900 placeholder:text-slate-400"
                  />
                  <button
                    type="button"
                    onClick={() => setShowDoubanToken((v) => !v)}
                    aria-label={showDoubanToken ? '隐藏内容' : '显示内容'}
                    className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700"
                  >
                    {showDoubanToken ? (
                      <EyeOff className="h-3.5 w-3.5" />
                    ) : (
                      <Eye className="h-3.5 w-3.5" />
                    )}
                  </button>
                </div>
              </label>

              <div className="rounded-xl border border-slate-900/8 bg-white/50 dark:bg-white/[0.03] px-3.5 py-2.5 text-[11px] text-slate-600 leading-relaxed">
                多通道容灾机制：豆瓣检索与详情支持多端点自动回退与内存结果缓存，无需依赖第三方中转服务即可稳定获取华语影视资料。
              </div>
            </div>

            {renderTestBadge('douban')}
          </div>

          <div className="border-t border-slate-900/10 pt-3.5 flex items-center justify-between gap-3 text-xs">
            <span className="text-slate-500">
              支持 `douban:34894753` 编号快捷定位词条
            </span>
            {canEdit && (
              <button
                type="button"
                disabled={testingTarget !== null}
                onClick={() => void handleTest('douban')}
                className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-emerald-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50"
              >
                {testingTarget === 'douban' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <PlugZap className="h-3.5 w-3.5" />
                )}
                测试豆瓣连接
              </button>
            )}
          </div>
        </section>
      </div>
    </form>
  );
}
