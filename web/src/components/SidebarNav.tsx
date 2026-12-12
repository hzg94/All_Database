import { AnimatePresence, motion } from 'motion/react';
import {
  Activity,
  AlertCircle,
  CalendarDays,
  Clapperboard,
  LogOut,
  Settings,
  User,
  X,
} from 'lucide-react';
import type { UserProfile } from '@/types';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { useI18n } from '@/i18n/context';

export type NavSection =
  | 'series'
  | 'calendar'
  | 'activity'
  | 'wanted'
  | 'settings'
  | 'account';

interface SidebarNavProps {
  activeSection: NavSection;
  onNavigate: (section: NavSection) => void;
  seriesCount: number;
  queueCount: number;
  missingCount: number;
  healthWarnings: number;
  currentUser: UserProfile;
  onLogout: () => void;
  mobileOpen: boolean;
  onCloseMobile: () => void;
}

function SidebarNavPanel({
  activeSection,
  onNavigate,
  seriesCount,
  queueCount,
  missingCount,
  healthWarnings,
  currentUser,
  onLogout,
  onCloseMobile,
}: Omit<SidebarNavProps, 'mobileOpen'>) {
  const { tr, roleLabel } = useI18n();
  const [bindNav, rect, shouldAnimate] = useSlidingIndicator(activeSection);

  const navItems: Array<{
    id: NavSection;
    label: string;
    icon: typeof Clapperboard;
  }> = [
    { id: 'series', label: tr('剧集库', 'Series Library'), icon: Clapperboard },
    { id: 'calendar', label: tr('播出日历', 'Broadcast Calendar'), icon: CalendarDays },
    { id: 'activity', label: tr('下载活动', 'Activity'), icon: Activity },
    { id: 'wanted', label: tr('缺失与升级', 'Wanted & Cutoff'), icon: AlertCircle },
    { id: 'settings', label: tr('系统设置', 'System Settings'), icon: Settings },
    { id: 'account', label: tr('用户中心', 'User Center'), icon: User },
  ];

  const getCount = (id: NavSection): number | null => {
    if (id === 'series') return seriesCount;
    if (id === 'activity') return queueCount;
    if (id === 'wanted') return missingCount;
    if (id === 'settings') return healthWarnings > 0 ? healthWarnings : null;
    return null;
  };

  return (
    <div className="glass-sidebar flex h-full min-h-0 flex-col">
      <div className="flex h-16 shrink-0 items-center justify-between px-6 border-b border-slate-900/10">
        <button
          type="button"
          onClick={() => {
            onNavigate('series');
            onCloseMobile();
          }}
          className="flex items-baseline gap-2 text-left text-lg font-bold tracking-tight text-slate-900 whitespace-nowrap shrink-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-500 rounded-sm"
        >
          <span>{tr('剧脉', 'Jumai', '劇脈')}</span>
          <span className="text-[11px] font-mono font-medium text-sky-600">
            Go · v2.4
          </span>
        </button>
        <button
          type="button"
          onClick={onCloseMobile}
          aria-label={tr('关闭侧边导航', 'Close navigation')}
          className="lg:hidden p-2 text-slate-500 hover:text-slate-900 rounded-xl hover:bg-slate-900/[0.06] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-500"
        >
          <X className="h-5 w-5" />
        </button>
      </div>

      <nav aria-label={tr('主导航', 'Main navigation')} className="flex-1 min-h-0 overflow-y-auto px-3 py-5">
        <div ref={bindNav} className="relative flex flex-col gap-1.5">
          {rect.ready && (
            <motion.div
              aria-hidden="true"
              initial={false}
              animate={{ y: rect.top, height: rect.height }}
              transition={
                shouldAnimate
                  ? { type: 'spring', stiffness: 360, damping: 30, mass: 0.85 }
                  : { duration: 0 }
              }
              className="glass-nav-active pointer-events-none absolute inset-x-0 top-0 rounded-xl"
            />
          )}

          {navItems.map((item) => {
            const Icon = item.icon;
            const isActive = activeSection === item.id;
            const count = getCount(item.id);
            return (
              <motion.button
                key={item.id}
                data-indicator-key={item.id}
                type="button"
                whileTap={{ scale: 0.985 }}
                onClick={() => {
                  onNavigate(item.id);
                  onCloseMobile();
                }}
                aria-current={isActive ? 'page' : undefined}
                className={`relative z-10 w-full flex items-center justify-between px-3.5 py-2.5 rounded-xl text-sm font-medium transition-colors duration-150 whitespace-nowrap focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-500 ${
                  isActive
                    ? 'text-sky-700 font-semibold'
                    : 'text-slate-600 hover:text-slate-900 hover:bg-slate-900/[0.04]'
                }`}
              >
                <span className="flex items-center gap-3">
                  <motion.span
                    animate={{ x: isActive ? 2 : 0 }}
                    transition={{ type: 'spring', stiffness: 420, damping: 28 }}
                    className="inline-flex"
                  >
                    <Icon className="h-4 w-4 shrink-0" aria-hidden="true" />
                  </motion.span>
                  <span>{item.label}</span>
                </span>
                {count !== null && count > 0 && (
                  <span
                    className={`font-mono text-xs tabular-nums transition-colors duration-150 ${
                      item.id === 'wanted' || item.id === 'settings'
                        ? 'text-amber-600 font-semibold'
                        : isActive
                          ? 'text-sky-700'
                          : 'text-slate-500'
                    }`}
                  >
                    {count}
                  </span>
                )}
              </motion.button>
            );
          })}
        </div>
      </nav>

      <div className="shrink-0 px-3 pt-3 pb-[max(1.5rem,env(safe-area-inset-bottom))] border-t border-slate-900/10 space-y-2.5">
        <div className="flex items-center justify-between gap-2 rounded-2xl px-2.5 py-2 hover:bg-slate-900/[0.03] transition-colors">
          <button
            type="button"
            onClick={() => {
              onNavigate('account');
              onCloseMobile();
            }}
            aria-label={tr(
              `进入 ${currentUser.displayName} 的用户中心`,
              `Open ${currentUser.displayName}'s profile`
            )}
            className="flex items-center gap-2.5 min-w-0 flex-1 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-500 rounded-xl"
          >
            <div
              className={`h-8 w-8 shrink-0 rounded-xl bg-gradient-to-br ${currentUser.avatarHue} flex items-center justify-center text-white text-xs font-bold`}
              aria-hidden="true"
            >
              {currentUser.avatarInitials}
            </div>
            <div className="min-w-0">
              <p className="text-xs font-semibold text-slate-900 truncate">
                {currentUser.displayName}
              </p>
              <p className="text-[11px] text-slate-500 truncate">
                {roleLabel(currentUser.role)}
              </p>
            </div>
          </button>
          <button
            type="button"
            onClick={() => {
              onCloseMobile();
              onLogout();
            }}
            aria-label={tr('退出当前账号', 'Sign out')}
            title={tr('退出登录', 'Sign Out')}
            className="rounded-xl p-2 text-slate-400 hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-500/15 transition-colors shrink-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-rose-500"
          >
            <LogOut className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>
      </div>
    </div>
  );
}

export function SidebarNav({
  activeSection,
  onNavigate,
  seriesCount,
  queueCount,
  missingCount,
  healthWarnings,
  currentUser,
  onLogout,
  mobileOpen,
  onCloseMobile,
}: SidebarNavProps) {
  const { tr } = useI18n();
  return (
    <>
      <aside className="relative z-20 hidden lg:block w-[248px] shrink-0 h-screen sticky top-0">
        <SidebarNavPanel
          activeSection={activeSection}
          onNavigate={onNavigate}
          seriesCount={seriesCount}
          queueCount={queueCount}
          missingCount={missingCount}
          healthWarnings={healthWarnings}
          currentUser={currentUser}
          onLogout={onLogout}
          onCloseMobile={onCloseMobile}
        />
      </aside>

      <AnimatePresence>
        {mobileOpen && (
          <div
            className="fixed inset-0 z-50 lg:hidden flex"
            role="dialog"
            aria-modal="true"
            aria-label={tr('移动端导航菜单', 'Mobile navigation menu')}
          >
            <motion.button
              type="button"
              aria-label={tr('关闭菜单遮罩', 'Close menu overlay')}
              onClick={onCloseMobile}
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.2 }}
              className="glass-backdrop fixed inset-0"
            />
            <motion.div
              initial={{ x: '-100%' }}
              animate={{ x: 0 }}
              exit={{ x: '-100%' }}
              transition={{ type: 'spring', stiffness: 360, damping: 32 }}
              className="relative z-10 w-[264px] max-w-[80vw] h-full"
            >
              <SidebarNavPanel
                activeSection={activeSection}
                onNavigate={onNavigate}
                seriesCount={seriesCount}
                queueCount={queueCount}
                missingCount={missingCount}
                healthWarnings={healthWarnings}
                currentUser={currentUser}
                onLogout={onLogout}
                onCloseMobile={onCloseMobile}
              />
            </motion.div>
          </div>
        )}
      </AnimatePresence>
    </>
  );
}
