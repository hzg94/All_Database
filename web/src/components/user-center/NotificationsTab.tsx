import { useEffect, useState } from 'react';
import {
  Loader2,
  Save,
  Send,
} from 'lucide-react';
import { api } from '@/api/client';
import type {
  BootstrapPayload,
  DigestFrequency,
  NotificationPrefs,
  UserProfile,
  WebhookTestOutcome,
} from '@/types';
import { useI18n } from '@/i18n/context';
import { GlassSelect } from '../GlassSelect';

interface NotificationsTabProps {
  user: UserProfile;
  onUserUpdated: (user: UserProfile) => void;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onNotify: (message: string) => void;
}

export function NotificationsTab({
  user,
  onUserUpdated,
  onBootstrapUpdated,
  onNotify,
}: NotificationsTabProps) {
  const { tr } = useI18n();
  const DIGEST_OPTIONS: Array<{ value: DigestFrequency; label: string }> = [
    { value: 'realtime', label: tr('事件触发时实时推送', 'Real-time on event') },
    { value: 'daily', label: tr('每日晚间汇总 (21:00)', 'Daily evening digest (21:00)') },
    { value: 'weekly', label: tr('每周播出与入库周报', 'Weekly broadcast & import digest') },
  ];

  const [notifDraft, setNotifDraft] = useState<NotificationPrefs>(
    user.notifications
  );
  const [testingWebhook, setTestingWebhook] = useState(false);
  const [flushingDigest, setFlushingDigest] = useState(false);
  const [webhookProbe, setWebhookProbe] = useState<WebhookTestOutcome | null>(
    null
  );

  useEffect(() => {
    setNotifDraft((prev) => ({
      ...prev,
      pendingDigestCount: user.notifications.pendingDigestCount,
      lastDigestSentAt: user.notifications.lastDigestSentAt,
      lastWebhookSentAt: user.notifications.lastWebhookSentAt,
      lastWebhookStatus: user.notifications.lastWebhookStatus,
      lastWebhookDetail: user.notifications.lastWebhookDetail,
    }));
  }, [user.notifications]);

  const handleSaveNotifications = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const res = await api.updateProfile({ notifications: notifDraft });
      setNotifDraft(res.user.notifications);
      setWebhookProbe(null);
      onUserUpdated(res.user);
      onNotify('自动化事件通知偏好与推送策略已保存');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '保存失败');
    }
  };

  const handleTestWebhookLive = async () => {
    const candidateUrl = (notifDraft.webhookUrl ?? '').trim();
    if (!candidateUrl) {
      onNotify('请先输入 http:// 或 https:// 外部 Webhook 回调地址');
      return;
    }
    setTestingWebhook(true);
    try {
      const res = await api.testWebhook(candidateUrl);
      setWebhookProbe(res.webhook);
      if (res.user) {
        onUserUpdated(res.user);
      }
      onNotify(
        res.webhook.ok
          ? `${res.webhook.provider || 'Webhook'} 测试推送成功 (${res.webhook.latencyMs ?? 1} ms)`
          : `Webhook 测试推送失败：${res.webhook.detail}`
      );
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '测试 Webhook 失败');
    } finally {
      setTestingWebhook(false);
    }
  };

  const handleFlushDigestNow = async () => {
    setFlushingDigest(true);
    try {
      const res = await api.flushNotificationDigest();
      onUserUpdated(res.user);
      onBootstrapUpdated?.(res.bootstrap);
      if (res.digest.webhook?.attempted) {
        setWebhookProbe(res.digest.webhook);
        onNotify(
          res.digest.webhook.ok
            ? `已立即合并 ${res.digest.bufferedEventsCount} 条事件并投递至 ${res.digest.webhook.provider || 'Webhook'}`
            : `汇总投递失败（已保留待发队列）：${res.digest.webhook.detail}`
        );
      } else {
        onNotify(
          `已生成「${res.digest.summaryTitle}」并投递至站内通知中心（合并 ${res.digest.bufferedEventsCount} 条事件）`
        );
      }
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '发送汇总通知失败');
    } finally {
      setFlushingDigest(false);
    }
  };

  return (
            <form
              onSubmit={handleSaveNotifications}
              className="glass-panel rounded-2xl p-6 space-y-6"
            >
              <div className="border-b border-slate-900/8 pb-4">
                <h2 className="text-base font-semibold text-slate-900">
                  自动化工作流通知偏好
                </h2>
                <p className="mt-0.5 text-xs text-slate-500">
                  控制 Go 引擎在各生命周期事件发生时是否写入实时通知中心或触发 Webhook
                </p>
              </div>

              <div className="divide-y divide-slate-900/8">
                {(
                  [
                    {
                      key: 'onGrab',
                      title: '资源抓取成功 (On Grab)',
                      desc: 'RSS 或自动检索命中符合画质规则的新源并推送至下载器时提醒',
                    },
                    {
                      key: 'onImport',
                      title: '分集重命名并入库 (On Import)',
                      desc: '下载完成、校验通过并按命名模板移动至媒体库根目录后提醒',
                    },
                    {
                      key: 'onUpgrade',
                      title: '画质自动洗版升级 (On Upgrade)',
                      desc: '获取到更高清晰度或 HDR 版本并替换旧文件时提醒',
                    },
                    {
                      key: 'onHealthIssue',
                      title: '索引器与下载客户端告警 (Health Check)',
                      desc: '索引器连通失败、存储根目录余量偏低或下载任务受阻时提醒',
                    },
                  ] as const
                ).map((item) => {
                  const checked = notifDraft[item.key];
                  return (
                    <div
                      key={item.key}
                      className="py-4 first:pt-0 flex items-center justify-between gap-4"
                    >
                      <div>
                        <p className="text-sm font-medium text-slate-900">
                          {item.title}
                        </p>
                        <p className="mt-0.5 text-xs text-slate-500">
                          {item.desc}
                        </p>
                      </div>
                      <button
                        type="button"
                        role="switch"
                        aria-checked={checked}
                        onClick={() =>
                          setNotifDraft((prev) => ({
                            ...prev,
                            [item.key]: !prev[item.key],
                          }))
                        }
                        className={`relative inline-flex h-6 w-11 shrink-0 items-center rounded-full transition-colors ${
                          checked ? 'bg-sky-500' : 'bg-slate-300'
                        }`}
                      >
                        <span
                          className={`inline-block h-4 w-4 transform rounded-full bg-white shadow transition-transform ${
                            checked ? 'translate-x-6' : 'translate-x-1'
                          }`}
                        />
                      </button>
                    </div>
                  );
                })}
              </div>

              <div className="grid grid-cols-1 md:grid-cols-2 gap-4 pt-2">
                <div className="space-y-1.5">
                  <span className="block text-xs font-medium text-slate-700">
                    推送汇总频率
                  </span>
                  <GlassSelect
                    value={notifDraft.digestFrequency}
                    onChange={(val) =>
                      setNotifDraft((prev) => ({
                        ...prev,
                        digestFrequency: val as DigestFrequency,
                      }))
                    }
                    options={DIGEST_OPTIONS}
                  />
                  <p className="text-[11px] text-slate-500 leading-relaxed">
                    {notifDraft.digestFrequency === 'daily'
                      ? `事件将持久缓冲至待发队列，每日 21:00 (${user.timezone || 'Asia/Shanghai'}) 自动合并投递`
                      : notifDraft.digestFrequency === 'weekly'
                        ? `事件将持久缓冲至待发队列，每周日 21:00 (${user.timezone || 'Asia/Shanghai'}) 合并未来 7 天播出排期与入库周报投递`
                        : '事件触发时立即写入通知中心，并异步向已配置的外部 Webhook 实时发送 HTTP 推送'}
                  </p>
                </div>

                <div className="space-y-1.5 text-xs">
                  <label
                    htmlFor="uc-webhook-url"
                    className="block font-medium text-slate-700"
                  >
                    外部 Webhook 回调地址（选填）
                  </label>
                  <div className="flex items-center gap-2">
                    <input
                      id="uc-webhook-url"
                      type="url"
                      value={notifDraft.webhookUrl ?? ''}
                      onChange={(e) => {
                        const val = e.target.value;
                        setWebhookProbe(null);
                        setNotifDraft((prev) => ({
                          ...prev,
                          webhookUrl: val,
                        }));
                      }}
                      placeholder="https://bark.local/push 或 Discord / 飞书 / 钉钉 / 企微 Webhook"
                      className="glass-control flex-1 min-w-0 rounded-xl px-3.5 py-2 font-mono text-xs text-slate-900"
                    />
                    <button
                      type="button"
                      disabled={testingWebhook || !(notifDraft.webhookUrl ?? '').trim()}
                      onClick={handleTestWebhookLive}
                      className="glass-control inline-flex items-center gap-1.5 rounded-xl px-3 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap shrink-0 disabled:opacity-45"
                    >
                      {testingWebhook ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin text-sky-600" />
                      ) : (
                        <Send className="h-3.5 w-3.5 text-sky-600" />
                      )}
                      <span>{testingWebhook ? '推送中...' : '测试推送'}</span>
                    </button>
                  </div>
                  <p className="text-[11px] text-slate-500">
                    原生识别 Bark、Discord、飞书/Lark、钉钉、企业微信、Slack、Telegram、Gotify 及标准 JSON Webhook
                  </p>
                </div>
              </div>

              {(webhookProbe || user.notifications.lastWebhookDetail) && (
                <div
                  className={`rounded-xl border px-4 py-2.5 text-xs flex flex-wrap items-center justify-between gap-2 ${
                    (webhookProbe ? webhookProbe.ok : user.notifications.lastWebhookStatus === 'ok')
                      ? 'border-emerald-200 bg-emerald-50/70 dark:border-emerald-500/30 dark:bg-emerald-500/12 text-emerald-900'
                      : 'border-rose-200 bg-rose-50/90 dark:border-rose-500/30 dark:bg-rose-500/12 text-rose-700 dark:text-rose-300'
                  }`}
                >
                  <span className="font-medium">
                    {webhookProbe
                      ? webhookProbe.detail
                      : user.notifications.lastWebhookDetail}
                  </span>
                  {user.notifications.lastWebhookSentAt && (
                    <span className="font-mono text-[11px] opacity-80 tabular-nums">
                      最近投递 {user.notifications.lastWebhookSentAt}
                    </span>
                  )}
                </div>
              )}

              {(notifDraft.digestFrequency !== 'realtime' ||
                (user.notifications.pendingDigestCount ?? 0) > 0 ||
                Boolean(user.notifications.lastDigestSentAt)) && (
                <div className="rounded-xl border border-sky-500/20 bg-sky-500/[0.06] px-4 py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3 text-xs">
                  <div className="space-y-0.5">
                    <p className="font-semibold text-slate-900">
                      待汇总队列：{' '}
                      <span className="font-mono text-sky-700 tabular-nums">
                        {user.notifications.pendingDigestCount ?? 0}
                      </span>{' '}
                      条事件
                      {user.notifications.lastDigestSentAt && (
                        <span className="ml-2 font-normal text-slate-500 font-mono tabular-nums">
                          · 上次汇总 {user.notifications.lastDigestSentAt}
                        </span>
                      )}
                    </p>
                    <p className="text-[11px] text-slate-500">
                      Go 后台调度器会自动在窗口时刻投递，也可随时点击右侧按钮立即合并发送当前汇总简报
                    </p>
                  </div>
                  <button
                    type="button"
                    disabled={flushingDigest}
                    onClick={handleFlushDigestNow}
                    className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap shrink-0 disabled:opacity-50"
                  >
                    {flushingDigest ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin text-sky-600" />
                    ) : (
                      <Send className="h-3.5 w-3.5 text-sky-600" />
                    )}
                    <span>{flushingDigest ? '正在投递...' : '立即发送汇总'}</span>
                  </button>
                </div>
              )}

              <div className="flex justify-end pt-3 border-t border-slate-900/8">
                <button
                  type="submit"
                  className="glass-cta inline-flex items-center gap-2 rounded-full px-5 py-2.5 text-xs font-semibold text-white"
                >
                  <Save className="h-3.5 w-3.5" aria-hidden="true" />
                  <span>保存通知偏好</span>
                </button>
              </div>
            </form>
  );
}
