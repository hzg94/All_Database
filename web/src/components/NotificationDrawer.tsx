import { motion } from 'motion/react';
import {
  AlertTriangle,
  ArrowUpCircle,
  Bell,
  CheckCheck,
  CheckCircle2,
  Download,
  Send,
  Trash2,
  X,
} from 'lucide-react';
import type { NotificationItem } from '@/types';
import { useI18n } from '@/i18n/context';

interface NotificationDrawerProps {
  notifications: NotificationItem[];
  canManage?: boolean;
  onClose: () => void;
  onMarkAllRead: () => void;
  onClearAll: () => void;
  onSendTest: () => void;
  onSelectSeries: (seriesId: string) => void;
}

export function NotificationDrawer({
  notifications,
  canManage = true,
  onClose,
  onMarkAllRead,
  onClearAll,
  onSendTest,
  onSelectSeries,
}: NotificationDrawerProps) {
  const { tr, localizeText } = useI18n();

  const getIcon = (cat: NotificationItem['category']) => {
    switch (cat) {
      case 'grab':
        return <Download className="h-4 w-4 text-sky-600 shrink-0" />;
      case 'import':
        return <CheckCircle2 className="h-4 w-4 text-emerald-600 shrink-0" />;
      case 'upgrade':
        return <ArrowUpCircle className="h-4 w-4 text-indigo-600 shrink-0" />;
      case 'health':
        return <AlertTriangle className="h-4 w-4 text-amber-600 shrink-0" />;
      default:
        return <Bell className="h-4 w-4 text-slate-600 shrink-0" />;
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex justify-end"
      role="dialog"
      aria-modal="true"
      aria-label={tr('自动化通知中心', 'Automation Notification Center')}
    >
      <motion.button
        type="button"
        aria-label={tr('关闭通知抽屉', 'Close notification drawer')}
        onClick={onClose}
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        exit={{ opacity: 0 }}
        className="glass-backdrop fixed inset-0"
      />
      <motion.aside
        initial={{ x: '100%' }}
        animate={{ x: 0 }}
        exit={{ x: '100%' }}
        transition={{ type: 'spring', stiffness: 380, damping: 34 }}
        className="glass-modal relative z-10 flex h-full w-full max-w-md flex-col border-l border-slate-900/10"
      >
        <div className="flex items-center justify-between border-b border-slate-900/10 px-5 py-4">
          <h2 className="text-base font-semibold text-slate-900">
            {tr('自动化事件通知', 'Automation Notifications')}
          </h2>
          <button
            type="button"
            onClick={onClose}
            aria-label={tr('关闭', 'Close')}
            className="rounded-xl p-1.5 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex items-center justify-between gap-2 border-b border-slate-900/10 bg-slate-900/[0.02] px-5 py-2.5 text-xs">
          <button
            type="button"
            onClick={onSendTest}
            className="inline-flex items-center gap-1.5 font-medium text-sky-700 hover:text-sky-800"
          >
            <Send className="h-3.5 w-3.5" />
            {tr('测试推送', 'Send Test')}
          </button>
          {canManage && (
            <div className="flex items-center gap-3">
              <button
                type="button"
                onClick={onMarkAllRead}
                disabled={notifications.length === 0}
                className="inline-flex items-center gap-1 text-slate-600 hover:text-slate-900 disabled:opacity-40"
              >
                <CheckCheck className="h-3.5 w-3.5" />
                {tr('全部已读', 'Mark all read')}
              </button>
              <button
                type="button"
                onClick={onClearAll}
                disabled={notifications.length === 0}
                className="inline-flex items-center gap-1 text-slate-500 hover:text-rose-600 disabled:opacity-40"
              >
                <Trash2 className="h-3.5 w-3.5" />
                {tr('清空', 'Clear')}
              </button>
            </div>
          )}
        </div>

        <div className="flex-1 overflow-y-auto divide-y divide-slate-900/8">
          {notifications.length === 0 ? (
            <div className="px-6 py-20 text-center">
              <p className="text-sm font-medium text-slate-900">
                {tr('暂无自动化事件记录', 'No automation events yet')}
              </p>
              <p className="mt-1 text-xs text-slate-500">
                {tr(
                  '资源抓取、重命名入库、画质升级与巡检提醒将实时汇总在此处。',
                  'Release grabs, imports, quality upgrades, and health alerts appear here in real time.'
                )}
              </p>
            </div>
          ) : (
            notifications.map((n) => (
              <div
                key={n.id}
                className={`px-5 py-4 transition-colors ${
                  n.read ? 'bg-transparent' : 'bg-sky-500/[0.05]'
                }`}
              >
                <div className="flex items-start gap-3">
                  <div className="mt-0.5">{getIcon(n.category)}</div>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center justify-between gap-2">
                      <p className="text-xs font-semibold text-slate-900 truncate">
                        {localizeText(n.title)}
                      </p>
                      {!n.read && (
                        <span className="h-2 w-2 rounded-full bg-sky-500 shrink-0" />
                      )}
                    </div>
                    <p className="mt-1 text-xs text-slate-600 leading-relaxed break-words">
                      {localizeText(n.message)}
                    </p>
                    <div className="mt-2 flex items-center justify-between text-[11px] text-slate-400">
                      <span className="font-mono tabular-nums">
                        {n.timestamp}
                      </span>
                      {n.seriesId && (
                        <button
                          type="button"
                          onClick={() => {
                            onSelectSeries(n.seriesId!);
                            onClose();
                          }}
                          className="font-medium text-sky-600 hover:text-sky-700"
                        >
                          {tr('查看剧集 →', 'View Series →')}
                        </button>
                      )}
                    </div>
                  </div>
                </div>
              </div>
            ))
          )}
        </div>
      </motion.aside>
    </div>
  );
}
