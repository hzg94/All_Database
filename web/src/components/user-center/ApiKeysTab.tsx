import { useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Check,
  Copy,
  Eye,
  EyeOff,
  RefreshCw,
} from 'lucide-react';
import { api } from '@/api/client';
import type { UserProfile } from '@/types';

interface ApiKeysTabProps {
  user: UserProfile;
  onUserUpdated: (user: UserProfile) => void;
  onNotify: (message: string) => void;
}

export function ApiKeysTab({
  user,
  onUserUpdated,
  onNotify,
}: ApiKeysTabProps) {
  const [revealApiKey, setRevealApiKey] = useState(false);
  const [copiedKey, setCopiedKey] = useState(false);
  const [copiedCurl, setCopiedCurl] = useState(false);
  const [confirmRotateKey, setConfirmRotateKey] = useState(false);

  const handleCopyText = async (text: string, type: 'key' | 'curl') => {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      // ignore sandbox clipboard restriction
    }
    if (type === 'key') {
      setCopiedKey(true);
      onNotify('API 密钥已复制');
      window.setTimeout(() => setCopiedKey(false), 1800);
    } else {
      setCopiedCurl(true);
      onNotify('cURL 示例已复制');
      window.setTimeout(() => setCopiedCurl(false), 1800);
    }
  };

  const maskedApiKey = `${user.apiKey.slice(0, 6)}${'•'.repeat(24)}${user.apiKey.slice(-4)}`;
  const curlSnippet = `curl -H "X-Api-Key: ${revealApiKey ? user.apiKey : '<YOUR_API_KEY>'}" \\\n  "${window.location.origin}/api/v3/series"`;

  return (
            <div className="space-y-6">
              <section className="glass-panel rounded-2xl p-6 space-y-5">
                <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-b border-slate-900/8 pb-4">
                  <div>
                    <h2 className="text-base font-semibold text-slate-900">
                      个人自动化 API 密钥
                    </h2>
                    <p className="mt-0.5 text-xs text-slate-500">
                      Go 后端原生支持通过 X-Api-Key 请求头或 ?apikey= 参数鉴权访问 /api/v3/*
                    </p>
                  </div>
                  <span className="font-mono text-xs text-slate-400 tabular-nums whitespace-nowrap">
                    生成日期 {user.apiKeyCreatedAt}
                  </span>
                </div>

                <div className="flex flex-col md:flex-row items-stretch md:items-center gap-3">
                  <div className="glass-control flex-1 rounded-xl px-4 py-3 font-mono text-xs sm:text-sm text-slate-900 tracking-wide overflow-x-auto whitespace-nowrap">
                    {revealApiKey ? user.apiKey : maskedApiKey}
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    <button
                      type="button"
                      onClick={() => setRevealApiKey((v) => !v)}
                      className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2.5 text-xs font-medium text-slate-700 hover:text-slate-900 whitespace-nowrap"
                    >
                      {revealApiKey ? (
                        <>
                          <EyeOff className="h-3.5 w-3.5" />
                          <span>隐藏密钥</span>
                        </>
                      ) : (
                        <>
                          <Eye className="h-3.5 w-3.5" />
                          <span>显示密钥</span>
                        </>
                      )}
                    </button>
                    <button
                      type="button"
                      onClick={() => handleCopyText(user.apiKey, 'key')}
                      className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2.5 text-xs font-medium text-sky-700 hover:text-sky-800 whitespace-nowrap"
                    >
                      {copiedKey ? (
                        <>
                          <Check className="h-3.5 w-3.5" />
                          <span>已复制</span>
                        </>
                      ) : (
                        <>
                          <Copy className="h-3.5 w-3.5" />
                          <span>复制密钥</span>
                        </>
                      )}
                    </button>
                    <button
                      type="button"
                      onClick={() => setConfirmRotateKey((v) => !v)}
                      className="glass-control inline-flex items-center gap-1.5 rounded-full px-4 py-2.5 text-xs font-medium text-amber-700 hover:text-amber-800 whitespace-nowrap"
                    >
                      <RefreshCw className="h-3.5 w-3.5" />
                      <span>重置密钥</span>
                    </button>
                  </div>
                </div>

                <AnimatePresence>
                  {confirmRotateKey && (
                    <motion.div
                      initial={{ opacity: 0, y: -8 }}
                      animate={{ opacity: 1, y: 0 }}
                      exit={{ opacity: 0, y: -6 }}
                      className="rounded-2xl border border-amber-200 bg-amber-50/80 dark:border-amber-500/30 dark:bg-amber-500/12 px-4 py-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3"
                    >
                      <p className="text-xs text-amber-900">
                        重置后旧密钥会立即在服务端失效，已接入的脚本或 iCal 订阅链接需同步更新。
                      </p>
                      <div className="flex items-center gap-2 shrink-0">
                        <button
                          type="button"
                          onClick={() => setConfirmRotateKey(false)}
                          className="glass-control rounded-full px-3.5 py-1.5 text-xs font-medium text-slate-700"
                        >
                          取消
                        </button>
                        <button
                          type="button"
                          onClick={async () => {
                            const res = await api.rotateApiKey();
                            onUserUpdated(res.user);
                            setRevealApiKey(true);
                            setConfirmRotateKey(false);
                            onNotify('个人 API 密钥已重新生成');
                          }}
                          className="rounded-full bg-amber-600 px-4 py-1.5 text-xs font-semibold text-white hover:bg-amber-500"
                        >
                          确认生成新密钥
                        </button>
                      </div>
                    </motion.div>
                  )}
                </AnimatePresence>
              </section>

              <section className="glass-panel rounded-2xl p-6 space-y-3">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <h3 className="text-sm font-semibold text-slate-900">
                      真实可用的 Go API 调用示例
                    </h3>
                    <p className="mt-0.5 text-xs text-slate-500">
                      可在终端直接执行此命令读取当前 SQLite 媒体库中的剧集 JSON 数据
                    </p>
                  </div>
                  <button
                    type="button"
                    onClick={() => handleCopyText(curlSnippet, 'curl')}
                    className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium text-slate-700 hover:text-slate-900 whitespace-nowrap"
                  >
                    {copiedCurl ? (
                      <>
                        <Check className="h-3.5 w-3.5 text-emerald-600" />
                        <span>已复制</span>
                      </>
                    ) : (
                      <>
                        <Copy className="h-3.5 w-3.5" />
                        <span>复制示例</span>
                      </>
                    )}
                  </button>
                </div>
                <pre className="glass-control rounded-xl p-4 font-mono text-xs text-slate-800 overflow-x-auto leading-relaxed">
                  {curlSnippet}
                </pre>
              </section>
            </div>
  );
}
