import { useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Bell,
  KeyRound,
  LogOut,
  Palette,
  RotateCcw,
  ShieldCheck,
  User,
  Users,
} from 'lucide-react';
import type {
  BootstrapPayload,
  QualityProfile,
  UserProfile,
  UserRole,
} from '@/types';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { useI18n } from '@/i18n/context';
import { ProfileTab } from './user-center/ProfileTab';
import { AppearanceTab } from './user-center/AppearanceTab';
import { SecurityTab } from './user-center/SecurityTab';
import { MembersTab } from './user-center/MembersTab';
import { ApiKeysTab } from './user-center/ApiKeysTab';
import { NotificationsTab } from './user-center/NotificationsTab';

type UserCenterTab =
  | 'profile'
  | 'appearance'
  | 'security'
  | 'members'
  | 'api'
  | 'notifications';

const ROLE_DESCRIPTIONS: Record<UserRole, string> = {
  admin: '拥有完整系统管理权限，可配置索引器、下载客户端、存储目录与团队成员权限',
  curator: '可添加/编辑剧集、手动绑定本地媒体文件、检索并推送下载任务，不可改动系统级设置',
  viewer: '仅可浏览剧集海报墙、播出日历与状态看板，禁止修改剧集库或触发下载',
};

interface UserCenterViewProps {
  user: UserProfile;
  qualityProfiles: QualityProfile[];
  workspaceStats: {
    monitoredSeries: number;
    totalSeries: number;
    downloadedEpisodes: number;
    activeQueue: number;
    storageGB: number;
  };
  onUserUpdated: (user: UserProfile) => void;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onResetInstance: () => Promise<void>;
  onLogout: () => Promise<void>;
  onNotify: (message: string) => void;
}

export function UserCenterView({
  user,
  qualityProfiles,
  workspaceStats,
  onUserUpdated,
  onBootstrapUpdated,
  onResetInstance,
  onLogout,
  onNotify,
}: UserCenterViewProps) {
  const isAdmin = user.role === 'admin';
  const { tr, localizeText, roleLabel } = useI18n();
  const tabOrder: UserCenterTab[] = isAdmin
    ? ['profile', 'appearance', 'security', 'members', 'api', 'notifications']
    : ['profile', 'appearance', 'security', 'api', 'notifications'];

  const [tab, setTab] = useState<UserCenterTab>('profile');
  const [tabDirection, setTabDirection] = useState<1 | -1>(1);
  const [hasSwitched, setHasSwitched] = useState(false);
  const [bindTabs, tabRect, tabAnimate] = useSlidingIndicator(tab);

  const [confirmLogout, setConfirmLogout] = useState(false);
  const [confirmResetInstance, setConfirmResetInstance] = useState(false);

  const handleSelectTab = (next: UserCenterTab) => {
    if (next === tab) return;
    setTabDirection(tabOrder.indexOf(next) >= tabOrder.indexOf(tab) ? 1 : -1);
    setHasSwitched(true);
    setTab(next);
  };

  const tabItems = [
    { id: 'profile' as const, label: tr('个人资料', 'Profile'), icon: User },
    { id: 'appearance' as const, label: tr('外观与主题', 'Appearance'), icon: Palette },
    { id: 'security' as const, label: tr('安全与会话', 'Security & Sessions'), icon: ShieldCheck },
    ...(isAdmin
      ? [{ id: 'members' as const, label: tr('成员与权限', 'Team & RBAC'), icon: Users }]
      : []),
    { id: 'api' as const, label: tr('自动化 API 密钥', 'API Keys'), icon: KeyRound },
    { id: 'notifications' as const, label: tr('通知偏好', 'Notifications'), icon: Bell },
  ];

  return (
    <div className="space-y-6">
      <section className="glass-panel rounded-2xl p-5 sm:p-6">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-5">
          <div className="flex items-start sm:items-center gap-4 min-w-0">
            <div
              className={`h-14 w-14 sm:h-16 sm:w-16 shrink-0 rounded-2xl bg-gradient-to-br ${user.avatarHue} flex items-center justify-center text-white text-lg font-bold shadow-[0_8px_20px_-6px_rgba(14,165,233,0.45)]`}
              aria-hidden="true"
            >
              {user.avatarInitials}
            </div>
            <div className="min-w-0 space-y-1">
              <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                <h1 className="text-xl sm:text-2xl font-bold tracking-tight text-slate-900 truncate">
                  {user.displayName}
                </h1>
                <span className="text-xs font-medium text-sky-700">
                  {roleLabel(user.role)}
                </span>
              </div>
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-500">
                <span className="font-mono">@{user.username}</span>
                <span aria-hidden="true">·</span>
                <span>{user.email}</span>
                <span aria-hidden="true">·</span>
                <span className="font-mono tabular-nums">
                  {tr('最近登录', 'Last login')} {localizeText(user.lastLoginAt)}
                </span>
              </div>
              {user.bio && (
                <p className="text-xs text-slate-600 pt-0.5 line-clamp-2">
                  {localizeText(user.bio)}
                </p>
              )}
            </div>
          </div>

          <div className="flex items-center gap-2.5 shrink-0">
            <button
              type="button"
              onClick={() => setConfirmLogout((v) => !v)}
              className="glass-control inline-flex items-center gap-2 rounded-full px-4 py-2 text-xs font-semibold text-slate-700 hover:text-rose-600 hover:border-rose-200 transition-colors whitespace-nowrap"
            >
              <LogOut className="h-3.5 w-3.5" aria-hidden="true" />
              <span>{tr('退出登录', 'Sign Out')}</span>
            </button>
          </div>
        </div>

        <AnimatePresence>
          {confirmLogout && (
            <motion.div
              role="alertdialog"
              aria-label="确认退出登录"
              initial={{ opacity: 0, y: -8, scale: 0.985 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: -6, scale: 0.985 }}
              className="mt-5 pt-4 border-t border-slate-900/10 flex flex-col sm:flex-row sm:items-center justify-between gap-3"
            >
              <p className="text-xs text-slate-600">
                退出后将注销当前浏览器服务端会话令牌，SQLite 中的所有剧集与配置均持久保留。
              </p>
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={() => setConfirmLogout(false)}
                  className="glass-control rounded-full px-3.5 py-1.5 text-xs font-medium text-slate-700"
                >
                  取消
                </button>
                <button
                  type="button"
                  onClick={onLogout}
                  className="rounded-full bg-rose-600 px-4 py-1.5 text-xs font-semibold text-white hover:bg-rose-500 transition-colors"
                >
                  确认退出登录
                </button>
              </div>
            </motion.div>
          )}
        </AnimatePresence>
      </section>

      <div className="overflow-x-auto pb-1">
        <div
          ref={bindTabs}
          role="tablist"
          aria-label="用户中心分区"
          className="glass-control relative inline-flex items-center rounded-full p-1"
        >
          {tabRect.ready && (
            <motion.div
              aria-hidden="true"
              initial={false}
              animate={{ x: tabRect.left, width: tabRect.width }}
              transition={
                tabAnimate
                  ? { type: 'spring', stiffness: 420, damping: 32, mass: 0.8 }
                  : { duration: 0 }
              }
              className="glass-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-full"
            />
          )}
          {tabItems.map((item) => {
            const Icon = item.icon;
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                type="button"
                role="tab"
                data-indicator-key={item.id}
                aria-selected={active}
                onClick={() => handleSelectTab(item.id)}
                className={`relative z-10 inline-flex items-center gap-2 rounded-full px-4 py-1.5 text-xs font-semibold transition-colors whitespace-nowrap shrink-0 ${
                  active
                    ? 'text-sky-700'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                <Icon className="h-3.5 w-3.5" aria-hidden="true" />
                <span>{item.label}</span>
              </button>
            );
          })}
        </div>
      </div>

      <div className="overflow-x-clip">
        <motion.div
          key={tab}
          initial={hasSwitched ? { x: tabDirection * 64 } : false}
          animate={{ x: 0 }}
          transition={{ type: 'spring', stiffness: 360, damping: 32, mass: 0.85 }}
        >
          {tab === 'profile' && (
            <ProfileTab
              user={user}
              qualityProfiles={qualityProfiles}
              workspaceStats={workspaceStats}
              onUserUpdated={onUserUpdated}
              onNotify={onNotify}
            />
          )}

          {tab === 'appearance' && <AppearanceTab onNotify={onNotify} />}

          {tab === 'security' && (
            <SecurityTab
              user={user}
              onUserUpdated={onUserUpdated}
              onResetInstance={onResetInstance}
              onNotify={onNotify}
            />
          )}

          {tab === 'members' && isAdmin && (
            <MembersTab
              user={user}
              onUserUpdated={onUserUpdated}
              onNotify={onNotify}
            />
          )}

          {tab === 'api' && (
            <ApiKeysTab
              user={user}
              onUserUpdated={onUserUpdated}
              onNotify={onNotify}
            />
          )}

          {tab === 'notifications' && (
            <NotificationsTab
              user={user}
              onUserUpdated={onUserUpdated}
              onBootstrapUpdated={onBootstrapUpdated}
              onNotify={onNotify}
            />
          )}
        </motion.div>
      </div>
    </div>
  );
}
