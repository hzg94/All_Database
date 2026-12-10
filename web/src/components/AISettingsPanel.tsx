import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  Bot,
  CheckCircle2,
  Cpu,
  Eye,
  EyeOff,
  FolderSearch,
  KeyRound,
  Loader2,
  Network,
  PlugZap,
  Save,
  Sparkles,
} from 'lucide-react';
import type { AIConfig, AIProviderType, ManualBindMode } from '@/types';
import { GlassSelect } from './GlassSelect';

interface AITestOutcome {
  ok: boolean;
  latencyMs: number;
  detail: string;
}

interface AISettingsPanelProps {
  ai?: AIConfig;
  isAdmin: boolean;
  canEdit: boolean;
  onSave: (config: AIConfig) => Promise<void>;
  onTest: (config: AIConfig) => Promise<AITestOutcome>;
  onOpenAIScan?: () => void;
}

const DEFAULT_AI_CONFIG: AIConfig = {
  enabled: false,
  provider: 'openai',
  baseUrl: 'https://api.openai.com/v1',
  apiKey: '',
  model: 'gpt-4o-mini',
  httpProxy: '',
  timeoutSeconds: 60,
  batchSize: 1,
  autoScanOnSchedule: false,
  defaultImportMode: 'inplace',
};

const AI_PRESETS: Array<{
  id: string;
  label: string;
  provider: AIProviderType;
  baseUrl: string;
  model: string;
  hint: string;
}> = [
  {
    id: 'openai',
    label: 'OpenAI',
    provider: 'openai',
    baseUrl: 'https://api.openai.com/v1',
    model: 'gpt-4o-mini',
    hint: '官方 OpenAI 接口',
  },
  {
    id: 'deepseek',
    label: 'DeepSeek',
    provider: 'openai',
    baseUrl: 'https://api.deepseek.com/v1',
    model: 'deepseek-chat',
    hint: '高性价比中文影视识别',
  },
  {
    id: 'qwen',
    label: '通义千问 Qwen',
    provider: 'openai',
    baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    model: 'qwen-plus',
    hint: '阿里云百炼兼容协议',
  },
  {
    id: 'zhipu',
    label: '智谱 GLM',
    provider: 'openai',
    baseUrl: 'https://open.bigmodel.cn/api/paas/v4',
    model: 'glm-4-flash',
    hint: '智谱开放平台',
  },
  {
    id: 'moonshot',
    label: 'Moonshot Kimi',
    provider: 'openai',
    baseUrl: 'https://api.moonshot.cn/v1',
    model: 'moonshot-v1-8k',
    hint: '月之暗面兼容协议',
  },
  {
    id: 'siliconflow',
    label: 'SiliconFlow',
    provider: 'openai',
    baseUrl: 'https://api.siliconflow.cn/v1',
    model: 'Qwen/Qwen2.5-72B-Instruct',
    hint: '硅基流动模型聚合',
  },
  {
    id: 'ollama',
    label: '本地 Ollama',
    provider: 'openai',
    baseUrl: 'http://localhost:11434/v1',
    model: 'qwen2.5:14b',
    hint: '本地私有模型免密钥',
  },
  {
    id: 'gemini',
    label: 'Google Gemini',
    provider: 'gemini',
    baseUrl: 'https://generativelanguage.googleapis.com/v1beta',
    model: 'gemini-2.5-flash',
    hint: 'Gemini 原生 JSON 模式',
  },
  {
    id: 'anthropic',
    label: 'Anthropic Claude',
    provider: 'anthropic',
    baseUrl: 'https://api.anthropic.com',
    model: 'claude-3-5-haiku-latest',
    hint: 'Claude Messages API',
  },
];

export function AISettingsPanel({
  ai,
  isAdmin,
  canEdit,
  onSave,
  onTest,
  onOpenAIScan,
}: AISettingsPanelProps) {
  const [draft, setDraft] = useState<AIConfig>(() => ({
    ...DEFAULT_AI_CONFIG,
    ...ai,
  }));
  const [showKey, setShowKey] = useState(false);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<AITestOutcome | null>(null);

  useEffect(() => {
    if (ai) {
      setDraft({
        ...DEFAULT_AI_CONFIG,
        ...ai,
      });
    }
  }, [ai]);

  const applyPreset = (presetId: string) => {
    if (!isAdmin) return;
    const preset = AI_PRESETS.find((p) => p.id === presetId);
    if (!preset) return;
    setDraft((prev) => ({
      ...prev,
      enabled: true,
      provider: preset.provider,
      baseUrl: preset.baseUrl,
      model: preset.model,
    }));
    setTestResult(null);
  };

  const handleTest = async () => {
    setTesting(true);
    try {
      const res = await onTest(draft);
      setTestResult(res);
    } catch (err) {
      setTestResult({
        ok: false,
        latencyMs: 0,
        detail: err instanceof Error ? err.message : 'AI 模型连通性检测失败',
      });
    } finally {
      setTesting(false);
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

  return (
    <form onSubmit={handleSubmit} className="space-y-6">
      <section className="glass-panel rounded-2xl p-6 space-y-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex items-start gap-3">
            <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-sky-500/12 border border-sky-500/20 text-sky-600">
              <Bot className="h-5 w-5" />
            </div>
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="text-base font-semibold text-slate-900">
                  AI 影视路径智能识别与自动归档引擎
                </h3>
                <span
                  className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium border ${
                    draft.enabled
                      ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700'
                      : 'border-slate-900/10 bg-slate-900/[0.04] text-slate-500'
                  }`}
                >
                  {draft.enabled ? '已启用' : '未启用'}
                </span>
              </div>
              <p className="mt-0.5 text-xs text-slate-500 leading-relaxed max-w-3xl">
                自动扫描存储目录或指定路径中的已有电影、剧集与动漫番剧文件，调用大模型智能提取片名、年份、季集编号、画质与字幕组，并联动 TMDB/豆瓣元数据自动建库绑定。
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            {canEdit && onOpenAIScan && (
              <button
                type="button"
                onClick={onOpenAIScan}
                className="glass-nav-active inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-sky-700 hover:bg-sky-500/20 whitespace-nowrap"
              >
                <FolderSearch className="h-3.5 w-3.5" />
                立即扫描路径导入
              </button>
            )}
            {canEdit && (
              <button
                type="button"
                disabled={testing}
                onClick={() => void handleTest()}
                className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-medium text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] disabled:opacity-50 whitespace-nowrap"
              >
                {testing ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <PlugZap className="h-3.5 w-3.5" />
                )}
                {testing ? '测试中...' : '测试 AI 连接'}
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
                {saving ? '保存中...' : '保存 AI 配置'}
              </button>
            )}
          </div>
        </div>

        {/* Preset Provider Chips */}
        <div className="space-y-2 pt-2 border-t border-slate-900/10">
          <div className="flex items-center justify-between gap-2 text-xs">
            <span className="inline-flex items-center gap-1.5 font-medium text-slate-600">
              <Sparkles className="h-3.5 w-3.5 text-sky-600" />
              快速填充常用大模型服务预设：
            </span>
            <label className="inline-flex items-center gap-2 text-xs font-medium text-slate-700 cursor-pointer">
              <input
                type="checkbox"
                disabled={!isAdmin}
                checked={draft.enabled}
                onChange={(e) =>
                  setDraft({ ...draft, enabled: e.target.checked })
                }
                className="h-4 w-4 rounded border-slate-300 accent-sky-600"
              />
              启用 AI 自动识别引擎
            </label>
          </div>
          <div className="flex flex-wrap gap-2">
            {AI_PRESETS.map((p) => {
              const active =
                draft.provider === p.provider &&
                draft.baseUrl.replace(/\/+$/, '').toLowerCase() ===
                  p.baseUrl.toLowerCase();
              return (
                <button
                  key={p.id}
                  type="button"
                  disabled={!isAdmin}
                  title={p.hint}
                  onClick={() => applyPreset(p.id)}
                  className={`rounded-xl px-3 py-1.5 text-xs border transition-colors ${
                    active
                      ? 'border-sky-500/35 bg-sky-500/12 text-sky-700 font-semibold'
                      : 'border-slate-900/10 bg-white/55 dark:bg-white/[0.04] text-slate-700 hover:border-sky-500/30'
                  }`}
                >
                  {p.label}
                </button>
              );
            })}
          </div>
        </div>

        {/* Main AI Configuration Fields */}
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4 pt-2">
          <div className="block text-xs">
            <span className="text-slate-600 font-medium">接口协议类型</span>
            <div className="mt-1.5">
              <GlassSelect
                ariaLabel="AI 接口协议类型"
                value={draft.provider}
                onChange={(val) => {
                  if (!isAdmin) return;
                  const nextProvider = val as AIProviderType;
                  setDraft((prev) => ({
                    ...prev,
                    provider: nextProvider,
                    baseUrl:
                      nextProvider === 'anthropic' &&
                      prev.baseUrl.includes('openai')
                        ? 'https://api.anthropic.com'
                        : nextProvider === 'gemini' &&
                            prev.baseUrl.includes('openai')
                          ? 'https://generativelanguage.googleapis.com/v1beta'
                          : prev.baseUrl,
                  }));
                }}
                className="w-full"
                options={[
                  {
                    value: 'openai',
                    label:
                      'OpenAI 兼容协议（OpenAI / DeepSeek / 通义 / 智谱 / Ollama / OneAPI）',
                  },
                  {
                    value: 'gemini',
                    label: 'Google Gemini 原生协议 (generateContent)',
                  },
                  {
                    value: 'anthropic',
                    label: 'Anthropic Claude Messages 协议',
                  },
                ]}
              />
            </div>
          </div>

          <label className="block text-xs">
            <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
              <Cpu className="h-3.5 w-3.5 text-sky-600" />
              模型名称 (Model)
            </span>
            <input
              type="text"
              disabled={!isAdmin}
              value={draft.model}
              onChange={(e) => setDraft({ ...draft, model: e.target.value })}
              placeholder="例如：gpt-4o-mini / deepseek-chat / qwen-plus / gemini-2.5-flash"
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 placeholder:text-slate-400"
            />
          </label>

          <label className="block text-xs">
            <span className="text-slate-600 font-medium">
              API 服务地址 (Base URL)
            </span>
            <input
              type="text"
              disabled={!isAdmin}
              value={draft.baseUrl}
              onChange={(e) => setDraft({ ...draft, baseUrl: e.target.value })}
              placeholder="https://api.openai.com/v1"
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 placeholder:text-slate-400"
            />
          </label>

          <label className="block text-xs">
            <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
              <KeyRound className="h-3.5 w-3.5 text-sky-600" />
              API Key（本地 Ollama/内网节点可留空）
            </span>
            <div className="relative mt-1.5">
              <input
                type={showKey ? 'text' : 'password'}
                disabled={!isAdmin}
                value={draft.apiKey}
                onChange={(e) => setDraft({ ...draft, apiKey: e.target.value })}
                placeholder="填写密钥，或通过环境变量 JUMAI_AI_API_KEY / OPENAI_API_KEY 注入"
                className="glass-control w-full rounded-xl py-2 pl-3 pr-9 font-mono text-xs text-slate-900 placeholder:text-slate-400"
              />
              <button
                type="button"
                onClick={() => setShowKey((v) => !v)}
                aria-label={showKey ? '隐藏 API Key' : '显示 API Key'}
                className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700"
              >
                {showKey ? (
                  <EyeOff className="h-3.5 w-3.5" />
                ) : (
                  <Eye className="h-3.5 w-3.5" />
                )}
              </button>
            </div>
          </label>
        </div>

        {/* Scan Behavior & Advanced Parameters */}
        <div className="grid grid-cols-1 md:grid-cols-4 gap-4 pt-2 border-t border-slate-900/10">
          <div className="block text-xs">
            <span className="text-slate-600 font-medium">默认文件入库方式</span>
            <div className="mt-1.5">
              <GlassSelect
                ariaLabel="默认文件入库方式"
                value={draft.defaultImportMode ?? 'inplace'}
                onChange={(val) => {
                  if (!isAdmin) return;
                  setDraft({
                    ...draft,
                    defaultImportMode: val as ManualBindMode,
                  });
                }}
                className="w-full"
                options={[
                  { value: 'inplace', label: '原位直连（不移动原文件）' },
                  { value: 'hardlink', label: '硬链接整理入库（PT 推荐）' },
                  { value: 'copy', label: '复制并重命名入库' },
                  { value: 'move', label: '移动并重命名入库' },
                ]}
              />
            </div>
          </div>

          <label className="block text-xs">
            <span className="text-slate-600 font-medium">
              单次调用识别文件数（1 = 逐个扫描）
            </span>
            <input
              type="number"
              min={1}
              max={80}
              disabled={!isAdmin}
              value={draft.batchSize ?? 1}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  batchSize: Math.max(1, Math.min(80, Number(e.target.value) || 1)),
                })
              }
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
            />
          </label>

          <label className="block text-xs">
            <span className="text-slate-600 font-medium">请求超时（秒）</span>
            <input
              type="number"
              min={10}
              max={300}
              disabled={!isAdmin}
              value={draft.timeoutSeconds ?? 60}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  timeoutSeconds: Math.max(
                    10,
                    Math.min(300, Number(e.target.value) || 60)
                  ),
                })
              }
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
            />
          </label>

          <label className="block text-xs">
            <span className="inline-flex items-center gap-1 text-slate-600 font-medium">
              <Network className="h-3.5 w-3.5 text-slate-400" />
              HTTP 代理（可选）
            </span>
            <input
              type="text"
              disabled={!isAdmin}
              value={draft.httpProxy ?? ''}
              onChange={(e) =>
                setDraft({ ...draft, httpProxy: e.target.value })
              }
              placeholder="例如 http://127.0.0.1:7890"
              className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900 placeholder:text-slate-400"
            />
          </label>
        </div>

        <label className="flex items-start gap-2.5 rounded-xl border border-slate-900/10 bg-white/55 dark:bg-white/[0.03] px-4 py-3 text-xs text-slate-700 cursor-pointer">
          <input
            type="checkbox"
            disabled={!isAdmin}
            checked={Boolean(draft.autoScanOnSchedule)}
            onChange={(e) =>
              setDraft({ ...draft, autoScanOnSchedule: e.target.checked })
            }
            className="mt-0.5 h-4 w-4 rounded border-slate-300 accent-sky-600"
          />
          <div>
            <p className="font-semibold text-slate-900">
              后台定时自动扫描已挂载存储路径并导入新影视
            </p>
            <p className="text-[11px] text-slate-500 mt-0.5">
              开启后，后台调度器按「系统状态与定时任务」中的扫描周期（默认每 60 分钟，可随时调短至 1 分钟）自动巡检所有已挂载根目录中尚未绑定入库的本地视频文件，调用 AI 识别片名/季集并匹配 TMDB/豆瓣后自动归档。
            </p>
          </div>
        </label>

        {testResult && (
          <div
            className={`flex items-start gap-2 rounded-xl border px-3.5 py-2.5 text-xs ${
              testResult.ok
                ? 'border-emerald-200 bg-emerald-50/80 dark:border-emerald-500/30 dark:bg-emerald-500/12 text-emerald-900 dark:text-emerald-200'
                : 'border-amber-200 bg-amber-50/85 dark:border-amber-500/30 dark:bg-amber-500/12 text-amber-900 dark:text-amber-200'
            }`}
          >
            {testResult.ok ? (
              <CheckCircle2 className="h-4 w-4 shrink-0 mt-0.5 text-emerald-600" />
            ) : (
              <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5 text-amber-600" />
            )}
            <div className="min-w-0 flex-1">
              <p className="font-medium leading-relaxed break-words">
                {testResult.detail}
              </p>
              {testResult.latencyMs > 0 && (
                <p className="mt-0.5 font-mono text-[11px] opacity-75">
                  响应耗时 {testResult.latencyMs} ms
                </p>
              )}
            </div>
          </div>
        )}
      </section>
    </form>
  );
}
