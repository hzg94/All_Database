import { useEffect, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Bell,
  Check,
  Copy,
  ExternalLink,
  Eye,
  EyeOff,
  KeyRound,
  LogOut,
  Monitor,
  MonitorSmartphone,
  Moon,
  Palette,
  Plus,
  QrCode,
  RefreshCw,
  RotateCcw,
  Save,
  ShieldCheck,
  Sun,
  Trash2,
  User,
  Users,
} from 'lucide-react';
import { api } from '@/api/client';
import {
  ROLE_LABELS,
  type DigestFrequency,
  type NotificationPrefs,
  type QualityProfile,
  type TOTPSetupPayload,
  type ThemeMode,
  type UserProfile,
  type UserRole,
} from '@/types';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { ACCENT_THEMES, useTheme } from '@/hooks/useTheme';
import { GlassSelect } from './GlassSelect';
import { QrCodeSvg } from './QrCodeSvg';

type UserCenterTab =
  | 'profile'
  | 'appearance'
  | 'security'
  | 'members'
  | 'api'
  | 'notifications';

const TIMEZONE_OPTIONS = [
  { value: 'Asia/Shanghai', label: '中国标准时间 (Asia/Shanghai · UTC+8)' },
  { value: 'Asia/Tokyo', label: '日本标准时间 (Asia/Tokyo · UTC+9)' },
  { value: 'Asia/Hong_Kong', label: '香港时间 (Asia/Hong_Kong · UTC+8)' },
  { value: 'UTC', label: '协调世界时 (UTC+0)' },
];

const LANGUAGE_OPTIONS = [
  { value: 'zh-CN', label: '简体中文' },
  { value: 'zh-TW', label: '繁體中文' },
  { value: 'en-US', label: 'English (US)' },
];

const DIGEST_OPTIONS: Array<{ value: DigestFrequency; label: string }> = [
  { value: 'realtime', label: '事件触发时实时推送' },
  { value: 'daily', label: '每日晚间汇总 (21:00)' },
  { value: 'weekly', label: '每周播出与入库周报' },
];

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
  onResetInstance: () => Promise<void>;
  onLogout: () => Promise<void>;
  onNotify: (message: string) => void;
}

export function UserCenterView({
  user,
  qualityProfiles,
  workspaceStats,
  onUserUpdated,
  onResetInstance,
  onLogout,
  onNotify,
}: UserCenterViewProps) {
  const isAdmin = user.role === 'admin';
  const { mode, isDark, accent, setMode, setAccent, resetTheme } = useTheme();
  const tabOrder: UserCenterTab[] = isAdmin
    ? ['profile', 'appearance', 'security', 'members', 'api', 'notifications']
    : ['profile', 'appearance', 'security', 'api', 'notifications'];

  const [tab, setTab] = useState<UserCenterTab>('profile');
  const [tabDirection, setTabDirection] = useState<1 | -1>(1);
  const [hasSwitched, setHasSwitched] = useState(false);
  const [bindTabs, tabRect, tabAnimate] = useSlidingIndicator(tab);

  // Profile drafts
  const [displayName, setDisplayName] = useState(user.displayName);
  const [email, setEmail] = useState(user.email);
  const [bio, setBio] = useState(user.bio);
  const [timezone, setTimezone] = useState(user.timezone);
  const [language, setLanguage] = useState(user.language);
  const [defaultQualityId, setDefaultQualityId] = useState(
    user.defaultQualityProfileId
  );
  const [profileError, setProfileError] = useState('');

  // Password drafts
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [showPasswords, setShowPasswords] = useState(false);
  const [passwordError, setPasswordError] = useState('');

  // TOTP Setup Wizard
  const [totpSetup, setTotpSetup] = useState<TOTPSetupPayload | null>(null);
  const [totpVerifyCode, setTotpVerifyCode] = useState('');
  const [showManualTotpSecret, setShowManualTotpSecret] = useState(false);
  const [copiedTotpSecret, setCopiedTotpSecret] = useState(false);

  // Members Management (Admin)
  const [members, setMembers] = useState<UserProfile[]>([]);
  const [memUsername, setMemUsername] = useState('');
  const [memDisplay, setMemDisplay] = useState('');
  const [memEmail, setMemEmail] = useState('');
  const [memPassword, setMemPassword] = useState('');
  const [memRole, setMemRole] = useState<UserRole>('curator');

  // API key state
  const [revealApiKey, setRevealApiKey] = useState(false);
  const [copiedKey, setCopiedKey] = useState(false);
  const [copiedCurl, setCopiedCurl] = useState(false);
  const [confirmRotateKey, setConfirmRotateKey] = useState(false);

  // Notification draft
  const [notifDraft, setNotifDraft] = useState<NotificationPrefs>(
    user.notifications
  );

  // Confirm drawers
  const [confirmLogout, setConfirmLogout] = useState(false);
  const [confirmResetInstance, setConfirmResetInstance] = useState(false);

  useEffect(() => {
    if (isAdmin && tab === 'members') {
      api
        .listMembers()
        .then((res) => setMembers(res.members))
        .catch(() => {});
    }
  }, [isAdmin, tab]);

  const handleSelectTab = (next: UserCenterTab) => {
    if (next === tab) return;
    setTabDirection(tabOrder.indexOf(next) >= tabOrder.indexOf(tab) ? 1 : -1);
    setHasSwitched(true);
    setTab(next);
  };

  const handleSaveProfile = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const res = await api.updateProfile({
        displayName,
        email,
        bio,
        timezone,
        language,
        defaultQualityProfileId: defaultQualityId,
      });
      setProfileError('');
      onUserUpdated(res.user);
      onNotify('个人资料与偏好设置已保存至数据库');
    } catch (err) {
      setProfileError(err instanceof Error ? err.message : '保存失败');
    }
  };

  const handlePasswordSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      await api.changePassword({
        currentPassword,
        newPassword,
        confirmPassword,
      });
      setPasswordError('');
      setCurrentPassword('');
      setNewPassword('');
      setConfirmPassword('');
      onNotify('登录密码已通过 PBKDF2 加密更新');
    } catch (err) {
      setPasswordError(err instanceof Error ? err.message : '修改密码失败');
    }
  };

  const handleStartTotp = async () => {
    try {
      const res = await api.beginTotpSetup();
      setTotpSetup(res.setup);
      setTotpVerifyCode('');
      setCopiedTotpSecret(false);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '生成配对二维码失败');
    }
  };

  const handleCopyTotpSecret = async (secret: string) => {
    try {
      await navigator.clipboard.writeText(secret);
    } catch {
      // ignore sandbox clipboard restriction
    }
    setCopiedTotpSecret(true);
    onNotify('TOTP Base32 密钥已复制');
    window.setTimeout(() => setCopiedTotpSecret(false), 1800);
  };

  const handleConfirmTotp = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const res = await api.verifyTotp(totpVerifyCode);
      onUserUpdated(res.user);
      setTotpSetup(null);
      setTotpVerifyCode('');
      setShowManualTotpSecret(false);
      onNotify('TOTP 两步动态口令验证已扫码绑定生效');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '动态口令校验失败');
    }
  };

  const handleDisableTotp = async () => {
    try {
      const res = await api.disableTotp();
      onUserUpdated(res.user);
      setTotpSetup(null);
      setShowManualTotpSecret(false);
      onNotify('已关闭两步动态口令验证');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '操作失败');
    }
  };

  const handleCreateMember = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const res = await api.createMember({
        username: memUsername,
        displayName: memDisplay,
        email: memEmail,
        password: memPassword,
        role: memRole,
      });
      setMembers(res.members);
      setMemUsername('');
      setMemDisplay('');
      setMemEmail('');
      setMemPassword('');
      onNotify(`已创建成员账号 @${res.member.username}`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '创建成员失败');
    }
  };

  const handleDeleteMember = async (id: string) => {
    try {
      const res = await api.deleteMember(id);
      setMembers(res.members);
      onNotify('已移除该成员账号');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '移除成员失败');
    }
  };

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

  const qualityOptions = qualityProfiles.map((p) => ({
    value: p.id,
    label: `${p.name}（目标 ${p.cutoff}）`,
  }));

  const handleSaveNotifications = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const res = await api.updateProfile({ notifications: notifDraft });
      onUserUpdated(res.user);
      onNotify('自动化事件通知偏好已保存');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '保存失败');
    }
  };

  const tabItems = [
    { id: 'profile' as const, label: '个人资料', icon: User },
    { id: 'appearance' as const, label: '外观与主题', icon: Palette },
    { id: 'security' as const, label: '安全与会话', icon: ShieldCheck },
    ...(isAdmin
      ? [{ id: 'members' as const, label: '成员与权限', icon: Users }]
      : []),
    { id: 'api' as const, label: '自动化 API 密钥', icon: KeyRound },
    { id: 'notifications' as const, label: '通知偏好', icon: Bell },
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
                  {ROLE_LABELS[user.role]}
                </span>
              </div>
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-500">
                <span className="font-mono">@{user.username}</span>
                <span aria-hidden="true">·</span>
                <span>{user.email}</span>
                <span aria-hidden="true">·</span>
                <span className="font-mono tabular-nums">
                  最近登录 {user.lastLoginAt}
                </span>
              </div>
              {user.bio && (
                <p className="text-xs text-slate-600 pt-0.5 line-clamp-2">
                  {user.bio}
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
              <span>退出登录</span>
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
            <div className="space-y-6">
              <section
                aria-label="当前工作区数据统计"
                className="glass-panel rounded-2xl grid grid-cols-2 lg:grid-cols-4 divide-y lg:divide-y-0 lg:divide-x divide-slate-900/8"
              >
                <div className="p-5">
                  <p className="text-xs text-slate-500">监控中剧集</p>
                  <p className="mt-1.5 font-mono text-2xl font-bold tabular-nums text-slate-900">
                    {workspaceStats.monitoredSeries}
                    <span className="ml-1 text-sm font-normal text-slate-400">
                      / {workspaceStats.totalSeries}
                    </span>
                  </p>
                </div>
                <div className="p-5">
                  <p className="text-xs text-slate-500">已入库分集</p>
                  <p className="mt-1.5 font-mono text-2xl font-bold tabular-nums text-emerald-600">
                    {workspaceStats.downloadedEpisodes}
                  </p>
                </div>
                <div className="p-5">
                  <p className="text-xs text-slate-500">活跃下载队列</p>
                  <p className="mt-1.5 font-mono text-2xl font-bold tabular-nums text-sky-600">
                    {workspaceStats.activeQueue}
                  </p>
                </div>
                <div className="p-5">
                  <p className="text-xs text-slate-500">媒体库总占用</p>
                  <p className="mt-1.5 font-mono text-2xl font-bold tabular-nums text-slate-900">
                    {workspaceStats.storageGB.toFixed(1)}
                    <span className="ml-1 text-xs font-normal text-slate-500">
                      GB
                    </span>
                  </p>
                </div>
              </section>

              <form
                onSubmit={handleSaveProfile}
                className="glass-panel rounded-2xl p-6 space-y-6"
                noValidate
              >
                <div className="flex items-center justify-between gap-4 border-b border-slate-900/8 pb-4">
                  <div>
                    <h2 className="text-base font-semibold text-slate-900">
                      基本资料与区域偏好
                    </h2>
                    <p className="mt-0.5 text-xs text-slate-500">
                      自定义控制台显示名称、播出日历时区与默认剧集画质配置
                    </p>
                  </div>
                  <span className="font-mono text-xs text-slate-400 tabular-nums whitespace-nowrap">
                    创建于 {user.createdAt}
                  </span>
                </div>

                {profileError && (
                  <div className="rounded-xl border border-rose-200 bg-rose-50/90 text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-300 px-4 py-2.5 text-xs font-medium">
                    {profileError}
                  </div>
                )}

                <div className="grid grid-cols-1 md:grid-cols-2 gap-5">
                  <div>
                    <label
                      htmlFor="uc-display-name"
                      className="block text-xs font-medium text-slate-700 mb-1.5"
                    >
                      显示名称
                    </label>
                    <input
                      id="uc-display-name"
                      type="text"
                      value={displayName}
                      onChange={(e) => setDisplayName(e.target.value)}
                      className="glass-control w-full rounded-xl px-3.5 py-2.5 text-sm text-slate-900"
                    />
                  </div>
                  <div>
                    <label
                      htmlFor="uc-email"
                      className="block text-xs font-medium text-slate-700 mb-1.5"
                    >
                      电子邮箱
                    </label>
                    <input
                      id="uc-email"
                      type="email"
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                      className="glass-control w-full rounded-xl px-3.5 py-2.5 text-sm text-slate-900"
                    />
                  </div>
                </div>

                <div>
                  <label
                    htmlFor="uc-bio"
                    className="block text-xs font-medium text-slate-700 mb-1.5"
                  >
                    个人备注 / 职责说明
                  </label>
                  <textarea
                    id="uc-bio"
                    rows={2}
                    value={bio}
                    onChange={(e) => setBio(e.target.value)}
                    className="glass-control w-full rounded-xl px-3.5 py-2.5 text-sm text-slate-900 resize-none"
                  />
                </div>

                <div className="grid grid-cols-1 md:grid-cols-3 gap-5">
                  <div>
                    <span className="block text-xs font-medium text-slate-700 mb-1.5">
                      播出日历时区
                    </span>
                    <GlassSelect
                      value={timezone}
                      onChange={setTimezone}
                      options={TIMEZONE_OPTIONS}
                    />
                  </div>
                  <div>
                    <span className="block text-xs font-medium text-slate-700 mb-1.5">
                      控制台语言
                    </span>
                    <GlassSelect
                      value={language}
                      onChange={setLanguage}
                      options={LANGUAGE_OPTIONS}
                    />
                  </div>
                  <div>
                    <span className="block text-xs font-medium text-slate-700 mb-1.5">
                      默认剧集画质配置
                    </span>
                    <GlassSelect
                      value={defaultQualityId}
                      onChange={setDefaultQualityId}
                      options={qualityOptions}
                    />
                  </div>
                </div>

                <div className="flex justify-end pt-2 border-t border-slate-900/8">
                  <button
                    type="submit"
                    className="glass-cta inline-flex items-center gap-2 rounded-full px-5 py-2.5 text-xs font-semibold text-white"
                  >
                    <Save className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>保存个人资料</span>
                  </button>
                </div>
              </form>
            </div>
          )}

          {tab === 'appearance' && (
            <div className="space-y-6">
              <section className="glass-panel rounded-2xl p-6 space-y-5">
                <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-b border-slate-900/8 pb-4">
                  <div>
                    <h2 className="text-base font-semibold text-slate-900">
                      外观与夜间模式
                    </h2>
                    <p className="mt-0.5 text-xs text-slate-500">
                      在浅色液态玻璃与深空夜间模式间自由切换，设置将实时同步至浏览器与个人账号数据库
                    </p>
                  </div>
                  <div className="flex items-center gap-3 shrink-0">
                    <span className="inline-flex items-center gap-1.5 rounded-full border border-sky-500/25 bg-sky-500/10 px-3 py-1 text-xs font-medium text-sky-700">
                      {isDark ? (
                        <Moon className="h-3.5 w-3.5" aria-hidden="true" />
                      ) : (
                        <Sun className="h-3.5 w-3.5" aria-hidden="true" />
                      )}
                      <span>
                        当前生效：{isDark ? '夜间深空模式' : '浅色玻璃模式'}
                      </span>
                    </span>
                    {(mode !== 'system' || accent !== 'sky') && (
                      <button
                        type="button"
                        onClick={() => {
                          resetTheme();
                          onNotify('已恢复默认外观模式与晴空青蓝主题');
                        }}
                        className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium text-slate-600 hover:text-slate-900"
                      >
                        <RotateCcw className="h-3.5 w-3.5" />
                        <span>恢复默认</span>
                      </button>
                    )}
                  </div>
                </div>

                <div
                  role="radiogroup"
                  aria-label="选择外观模式"
                  className="grid grid-cols-1 md:grid-cols-3 gap-4"
                >
                  {(
                    [
                      {
                        id: 'light' as ThemeMode,
                        title: '浅色液态玻璃',
                        subtitle: '高折射白昼毛玻璃质感，适合明亮环境浏览',
                        icon: Sun,
                      },
                      {
                        id: 'dark' as ThemeMode,
                        title: '夜间深空玻璃',
                        subtitle: '低眩光曜石深空底色，夜间追剧与巡检更护眼',
                        icon: Moon,
                      },
                      {
                        id: 'system' as ThemeMode,
                        title: '跟随系统自动切换',
                        subtitle: '实时响应 macOS / Windows / iOS 系统昼夜外观',
                        icon: Monitor,
                      },
                    ] as const
                  ).map((option) => {
                    const Icon = option.icon;
                    const selected = mode === option.id;
                    return (
                      <button
                        key={option.id}
                        type="button"
                        role="radio"
                        aria-checked={selected}
                        onClick={() => {
                          setMode(option.id);
                          onNotify(`已切换外观为「${option.title}」`);
                        }}
                        className={`group rounded-2xl border p-4 text-left transition-all ${
                          selected
                            ? 'glass-nav-active ring-1 ring-sky-500/35'
                            : 'glass-control hover:border-sky-500/30'
                        }`}
                      >
                        {/* Visual Miniature Window Preview */}
                        <div
                          aria-hidden="true"
                          className="relative mb-3.5 h-24 w-full overflow-hidden rounded-xl border border-black/10 dark:border-white/10"
                        >
                          {option.id === 'light' && (
                            <div className="h-full w-full bg-gradient-to-br from-[#f8fbff] via-white to-[#eef6ff] p-2.5 flex gap-2">
                              <div className="w-1/4 rounded-lg bg-white/95 border border-slate-950/10 p-1.5 space-y-1.5 shadow-2xs">
                                <div className="h-1.5 w-3/4 rounded-full bg-sky-500/70" />
                                <div className="h-1.5 w-full rounded-full bg-slate-950/12" />
                                <div className="h-1.5 w-2/3 rounded-full bg-slate-950/12" />
                              </div>
                              <div className="flex-1 rounded-lg bg-white/90 border border-slate-950/8 p-2 flex flex-col justify-between shadow-2xs">
                                <div className="flex items-center justify-between">
                                  <div className="h-2 w-14 rounded-full bg-slate-950/75" />
                                  <div className="h-3 w-8 rounded-full bg-sky-500" />
                                </div>
                                <div className="grid grid-cols-3 gap-1.5">
                                  <div className="h-8 rounded-md bg-slate-950/6 border border-slate-950/8" />
                                  <div className="h-8 rounded-md bg-sky-500/15 border border-sky-500/30" />
                                  <div className="h-8 rounded-md bg-slate-950/6 border border-slate-950/8" />
                                </div>
                              </div>
                            </div>
                          )}
                          {option.id === 'dark' && (
                            <div className="h-full w-full bg-gradient-to-br from-[#070b14] via-[#0c1426] to-[#111c34] p-2.5 flex gap-2">
                              <div className="w-1/4 rounded-lg bg-white/[0.06] border border-white/10 p-1.5 space-y-1.5">
                                <div className="h-1.5 w-3/4 rounded-full bg-sky-400/80" />
                                <div className="h-1.5 w-full rounded-full bg-white/15" />
                                <div className="h-1.5 w-2/3 rounded-full bg-white/15" />
                              </div>
                              <div className="flex-1 rounded-lg bg-white/[0.05] border border-white/10 p-2 flex flex-col justify-between">
                                <div className="flex items-center justify-between">
                                  <div className="h-2 w-14 rounded-full bg-white/85" />
                                  <div className="h-3 w-8 rounded-full bg-sky-500" />
                                </div>
                                <div className="grid grid-cols-3 gap-1.5">
                                  <div className="h-8 rounded-md bg-white/[0.06] border border-white/10" />
                                  <div className="h-8 rounded-md bg-sky-500/25 border border-sky-400/40" />
                                  <div className="h-8 rounded-md bg-white/[0.06] border border-white/10" />
                                </div>
                              </div>
                            </div>
                          )}
                          {option.id === 'system' && (
                            <div className="h-full w-full grid grid-cols-2">
                              <div className="bg-gradient-to-br from-[#f8fbff] to-[#e9f2ff] p-2.5 flex flex-col justify-between border-r border-slate-950/10">
                                <div className="h-2 w-10 rounded-full bg-slate-950/70" />
                                <div className="space-y-1.5">
                                  <div className="h-6 rounded-md bg-white/90 border border-slate-950/10" />
                                  <div className="h-3 w-12 rounded-full bg-sky-500" />
                                </div>
                              </div>
                              <div className="bg-gradient-to-br from-[#070b14] to-[#111c34] p-2.5 flex flex-col justify-between">
                                <div className="h-2 w-10 rounded-full bg-white/85" />
                                <div className="space-y-1.5">
                                  <div className="h-6 rounded-md bg-white/[0.07] border border-white/12" />
                                  <div className="h-3 w-12 rounded-full bg-sky-500" />
                                </div>
                              </div>
                            </div>
                          )}
                        </div>

                        <div className="flex items-center justify-between gap-2">
                          <span className="inline-flex items-center gap-2 text-sm font-semibold text-slate-900">
                            <Icon className="h-4 w-4 text-sky-600" aria-hidden="true" />
                            <span>{option.title}</span>
                          </span>
                          {selected && (
                            <span className="inline-flex h-5 w-5 items-center justify-center rounded-full bg-sky-500 text-white">
                              <Check className="h-3 w-3" aria-hidden="true" />
                            </span>
                          )}
                        </div>
                        <p className="mt-1 text-xs text-slate-500 leading-relaxed">
                          {option.subtitle}
                        </p>
                      </button>
                    );
                  })}
                </div>
              </section>

              <section className="glass-panel rounded-2xl p-6 space-y-5">
                <div className="border-b border-slate-900/8 pb-4">
                  <h2 className="text-base font-semibold text-slate-900">
                    光学液态玻璃主题色
                  </h2>
                  <p className="mt-0.5 text-xs text-slate-500">
                    定制全局强调色、导航流光、交互按钮与背景环境光晕，在浅色与夜间模式下均经过对比度校准
                  </p>
                </div>

                <div
                  role="radiogroup"
                  aria-label="选择液态玻璃主题色"
                  className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4"
                >
                  {ACCENT_THEMES.map((item) => {
                    const selected = accent === item.id;
                    return (
                      <button
                        key={item.id}
                        type="button"
                        role="radio"
                        aria-checked={selected}
                        onClick={() => {
                          setAccent(item.id);
                          onNotify(`已应用「${item.name}」主题配色`);
                        }}
                        className={`flex flex-col justify-between gap-3.5 rounded-2xl border p-4 text-left transition-all ${
                          selected
                            ? 'glass-nav-active ring-1 ring-sky-500/35'
                            : 'glass-control hover:border-sky-500/30'
                        }`}
                      >
                        <div className="flex items-start justify-between gap-3">
                          <div className="flex items-center gap-3">
                            <span
                              aria-hidden="true"
                              className="h-9 w-9 rounded-xl shrink-0 shadow-sm ring-1 ring-black/10 dark:ring-white/20"
                              style={{
                                background: `linear-gradient(135deg, ${item.secondaryHex} 0%, ${item.primaryHex} 100%)`,
                              }}
                            />
                            <div>
                              <p className="text-sm font-semibold text-slate-900">
                                {item.name}
                              </p>
                              <p className="font-mono text-[11px] text-slate-500 uppercase">
                                {item.primaryHex}
                              </p>
                            </div>
                          </div>
                          {selected && (
                            <span className="inline-flex h-5 w-5 items-center justify-center rounded-full bg-sky-500 text-white shrink-0">
                              <Check className="h-3 w-3" aria-hidden="true" />
                            </span>
                          )}
                        </div>
                        <p className="text-xs text-slate-500 leading-relaxed">
                          {item.description}
                        </p>
                      </button>
                    );
                  })}
                </div>
              </section>
            </div>
          )}

          {tab === 'security' && (
            <div className="space-y-6">
              <div className="grid grid-cols-1 lg:grid-cols-2 gap-6 items-stretch">
                <form
                  onSubmit={handlePasswordSubmit}
                  className="glass-panel rounded-2xl p-6 flex flex-col justify-between space-y-5"
                  noValidate
                >
                  <div className="space-y-4">
                    <div className="flex items-center justify-between">
                      <div>
                        <h2 className="text-base font-semibold text-slate-900">
                          修改登录密码
                        </h2>
                        <p className="mt-0.5 text-xs text-slate-500">
                          使用 PBKDF2-HMAC-SHA256 120,000 次迭代哈希保护
                        </p>
                      </div>
                      <button
                        type="button"
                        onClick={() => setShowPasswords((v) => !v)}
                        className="glass-control rounded-full p-2 text-slate-500 hover:text-slate-900"
                      >
                        {showPasswords ? (
                          <EyeOff className="h-4 w-4" />
                        ) : (
                          <Eye className="h-4 w-4" />
                        )}
                      </button>
                    </div>

                    {passwordError && (
                      <div className="rounded-xl border border-rose-200 bg-rose-50/90 text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-300 px-3.5 py-2 text-xs font-medium">
                        {passwordError}
                      </div>
                    )}

                    <div>
                      <label className="block text-xs font-medium text-slate-700 mb-1">
                        当前密码
                      </label>
                      <input
                        type={showPasswords ? 'text' : 'password'}
                        value={currentPassword}
                        onChange={(e) => setCurrentPassword(e.target.value)}
                        placeholder="输入当前登录密码"
                        className="glass-control w-full rounded-xl px-3.5 py-2 text-sm text-slate-900"
                      />
                    </div>

                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                      <div>
                        <label className="block text-xs font-medium text-slate-700 mb-1">
                          新密码
                        </label>
                        <input
                          type={showPasswords ? 'text' : 'password'}
                          value={newPassword}
                          onChange={(e) => setNewPassword(e.target.value)}
                          placeholder="至少 6 位字符"
                          className="glass-control w-full rounded-xl px-3.5 py-2 text-sm text-slate-900"
                        />
                      </div>
                      <div>
                        <label className="block text-xs font-medium text-slate-700 mb-1">
                          确认新密码
                        </label>
                        <input
                          type={showPasswords ? 'text' : 'password'}
                          value={confirmPassword}
                          onChange={(e) => setConfirmPassword(e.target.value)}
                          placeholder="再次输入新密码"
                          className="glass-control w-full rounded-xl px-3.5 py-2 text-sm text-slate-900"
                        />
                      </div>
                    </div>
                  </div>

                  <div className="flex justify-end pt-2 border-t border-slate-900/8">
                    <button
                      type="submit"
                      className="glass-cta rounded-full px-5 py-2 text-xs font-semibold text-white"
                    >
                      更新密码
                    </button>
                  </div>
                </form>

                {/* Real RFC 6238 TOTP Two-Factor Card */}
                <div className="glass-panel rounded-2xl p-6 flex flex-col justify-between space-y-5">
                  <div className="space-y-4">
                    <div>
                      <h2 className="text-base font-semibold text-slate-900">
                        RFC 6238 动态口令验证 (TOTP)
                      </h2>
                      <p className="mt-0.5 text-xs text-slate-500">
                        兼容 Google Authenticator、1Password 与 Apple 密码验证器
                      </p>
                    </div>

                    <div className="flex items-center justify-between gap-4 py-3.5 border-y border-slate-900/8">
                      <div>
                        <p className="text-sm font-semibold text-slate-900">
                          两步验证状态：
                          <span
                            className={
                              user.twoFactorEnabled
                                ? 'ml-1.5 text-emerald-600'
                                : 'ml-1.5 text-slate-500'
                            }
                          >
                            {user.twoFactorEnabled ? '已启用保护' : '未启用'}
                          </span>
                        </p>
                        <p className="mt-0.5 text-xs text-slate-500">
                          {user.twoFactorEnabled
                            ? '每次账号密码登录时均需输入 6 位实时动态口令'
                            : '点击右侧按钮生成配对二维码，使用验证器扫码绑定'}
                        </p>
                      </div>
                      {user.twoFactorEnabled ? (
                        <button
                          type="button"
                          onClick={handleDisableTotp}
                          className="glass-control rounded-full px-3.5 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-500/15 shrink-0"
                        >
                          解绑两步验证
                        </button>
                      ) : totpSetup ? (
                        <button
                          type="button"
                          onClick={handleStartTotp}
                          className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium text-sky-700 hover:text-sky-800 shrink-0"
                        >
                          <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
                          <span>重新生成</span>
                        </button>
                      ) : (
                        <button
                          type="button"
                          onClick={handleStartTotp}
                          className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-1.5 text-xs font-semibold text-white shrink-0"
                        >
                          <QrCode className="h-3.5 w-3.5" aria-hidden="true" />
                          <span>配置 TOTP</span>
                        </button>
                      )}
                    </div>

                    {totpSetup && !user.twoFactorEnabled && (
                      <form
                        onSubmit={handleConfirmTotp}
                        className="rounded-2xl border border-sky-200/90 bg-sky-50/70 dark:border-sky-500/30 dark:bg-sky-500/10 p-4 space-y-3.5 text-xs"
                      >
                        <div className="flex flex-col sm:flex-row items-center sm:items-start gap-4">
                          <div className="shrink-0 rounded-2xl bg-white p-2.5 shadow-sm border border-sky-200/80">
                            <QrCodeSvg
                              value={totpSetup.otpAuthUri}
                              size={148}
                              ariaLabel={`Jumai 账号 ${user.email} 的 TOTP 配对二维码`}
                            />
                          </div>

                          <div className="flex-1 min-w-0 space-y-2 text-center sm:text-left">
                            <p className="font-semibold text-slate-900">
                              1. 使用验证器 App 扫描二维码
                            </p>
                            <p className="text-[11px] leading-relaxed text-slate-600">
                              打开 Google Authenticator、1Password、Microsoft Authenticator 或系统「密码」App 扫描二维码添加令牌（账号：<span className="font-mono text-slate-800">{user.email}</span>）。
                            </p>
                            <div className="flex flex-wrap items-center justify-center sm:justify-start gap-2 pt-0.5">
                              <a
                                href={totpSetup.otpAuthUri}
                                className="glass-control inline-flex items-center gap-1 rounded-full px-3 py-1 text-[11px] font-medium text-sky-700 hover:text-sky-900"
                              >
                                <ExternalLink className="h-3 w-3" aria-hidden="true" />
                                <span>唤起本机密码器</span>
                              </a>
                              <button
                                type="button"
                                onClick={() => setShowManualTotpSecret((v) => !v)}
                                className="text-[11px] font-medium text-slate-500 hover:text-slate-800 underline underline-offset-2"
                              >
                                {showManualTotpSecret ? '收起手动密钥' : '无法扫码？手动输入密钥'}
                              </button>
                            </div>

                            {showManualTotpSecret && (
                              <div className="mt-2 rounded-xl bg-white/90 dark:bg-black/30 border border-sky-200/80 dark:border-sky-500/25 p-2.5 space-y-1.5 text-left">
                                <div className="flex items-center justify-between gap-2">
                                  <span className="text-[11px] font-medium text-slate-500">
                                    Base32 密钥（SHA1 · 6 位 · 30s）
                                  </span>
                                  <button
                                    type="button"
                                    onClick={() => handleCopyTotpSecret(totpSetup.secret)}
                                    className="inline-flex items-center gap-1 text-[11px] font-medium text-sky-700 hover:text-sky-900"
                                  >
                                    {copiedTotpSecret ? (
                                      <>
                                        <Check className="h-3 w-3 text-emerald-600" />
                                        <span>已复制</span>
                                      </>
                                    ) : (
                                      <>
                                        <Copy className="h-3 w-3" />
                                        <span>复制</span>
                                      </>
                                    )}
                                  </button>
                                </div>
                                <p className="font-mono text-[11px] text-slate-800 break-all select-all tracking-wider">
                                  {totpSetup.secret.replace(/(.{4})/g, '$1 ').trim()}
                                </p>
                              </div>
                            )}
                          </div>
                        </div>

                        <div className="pt-3 border-t border-sky-200/70 dark:border-sky-500/25 space-y-2">
                          <label
                            htmlFor="totp-verify-code"
                            className="block font-semibold text-slate-900"
                          >
                            2. 输入验证器显示的 6 位动态口令完成绑定
                          </label>
                          <div className="flex items-center gap-2">
                            <input
                              id="totp-verify-code"
                              type="text"
                              inputMode="numeric"
                              autoComplete="one-time-code"
                              maxLength={6}
                              value={totpVerifyCode}
                              onChange={(e) =>
                                setTotpVerifyCode(
                                  e.target.value.replace(/\D/g, '').slice(0, 6)
                                )
                              }
                              placeholder="输入 6 位动态验证码"
                              className="glass-control flex-1 rounded-xl px-3.5 py-2 font-mono text-sm tracking-[0.2em] text-slate-900 placeholder:tracking-normal placeholder:text-xs"
                            />
                            <button
                              type="button"
                              onClick={() => {
                                setTotpSetup(null);
                                setTotpVerifyCode('');
                                setShowManualTotpSecret(false);
                              }}
                              className="glass-control rounded-full px-3.5 py-2 text-xs font-medium text-slate-600 hover:text-slate-900 shrink-0"
                            >
                              取消
                            </button>
                            <button
                              type="submit"
                              disabled={totpVerifyCode.trim().length !== 6}
                              className="glass-cta rounded-full px-4 py-2 text-xs font-semibold text-white shrink-0 disabled:opacity-50"
                            >
                              校验并开启
                            </button>
                          </div>
                        </div>
                      </form>
                    )}
                  </div>

                  {isAdmin && (
                    <div className="pt-3 border-t border-slate-900/8 space-y-3">
                      <div className="flex items-center justify-between gap-3">
                        <p className="text-xs text-slate-500">
                          权限等级：{ROLE_LABELS[user.role]}
                        </p>
                        <button
                          type="button"
                          onClick={() => setConfirmResetInstance((v) => !v)}
                          className="text-xs font-medium text-slate-500 hover:text-rose-600 transition-colors whitespace-nowrap"
                        >
                          重置账号初始化状态
                        </button>
                      </div>
                      <AnimatePresence>
                        {confirmResetInstance && (
                          <motion.div
                            initial={{ opacity: 0, y: -6 }}
                            animate={{ opacity: 1, y: 0 }}
                            exit={{ opacity: 0, y: -4 }}
                            className="rounded-xl border border-rose-200 bg-rose-50/85 dark:border-rose-500/30 dark:bg-rose-500/12 p-3 space-y-2.5"
                          >
                            <p className="text-xs text-rose-800 leading-relaxed">
                              将清空所有登录账号并返回首次初始化向导，SQLite 中的剧集库与配置保留不变。
                            </p>
                            <div className="flex items-center justify-end gap-2">
                              <button
                                type="button"
                                onClick={() => setConfirmResetInstance(false)}
                                className="glass-control rounded-full px-3 py-1 text-xs font-medium text-slate-700"
                              >
                                取消
                              </button>
                              <button
                                type="button"
                                onClick={onResetInstance}
                                className="rounded-full bg-rose-600 px-3.5 py-1 text-xs font-semibold text-white hover:bg-rose-500"
                              >
                                确认重置
                              </button>
                            </div>
                          </motion.div>
                        )}
                      </AnimatePresence>
                    </div>
                  )}
                </div>
              </div>

              <section className="glass-panel rounded-2xl overflow-hidden">
                <div className="px-6 py-4 border-b border-slate-900/8 flex items-center justify-between gap-4">
                  <div className="flex items-center gap-2.5">
                    <MonitorSmartphone
                      className="h-4 w-4 text-sky-600"
                      aria-hidden="true"
                    />
                    <h2 className="text-sm font-semibold text-slate-900">
                      服务端活跃会话与桥接设备
                    </h2>
                  </div>
                  <span className="font-mono text-xs text-slate-500 tabular-nums">
                    共 {user.sessions.length} 个会话
                  </span>
                </div>
                <div className="overflow-x-auto">
                  <table className="w-full text-left text-xs">
                    <thead>
                      <tr className="border-b border-slate-900/8 text-slate-500">
                        <th className="px-6 py-3 font-medium">设备环境</th>
                        <th className="px-4 py-3 font-medium">客户端</th>
                        <th className="px-4 py-3 font-medium">网络位置与 IP</th>
                        <th className="px-4 py-3 font-medium">最近活跃</th>
                        <th className="px-6 py-3 font-medium text-right">
                          操作
                        </th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-900/6">
                      {user.sessions.map((session) => (
                        <tr
                          key={session.id}
                          className="hover:bg-slate-900/[0.02] transition-colors"
                        >
                          <td className="px-6 py-3.5 font-medium text-slate-900 whitespace-nowrap">
                            {session.device}
                          </td>
                          <td className="px-4 py-3.5 text-slate-600 whitespace-nowrap">
                            {session.client}
                          </td>
                          <td className="px-4 py-3.5 text-slate-600 whitespace-nowrap">
                            <span>{session.location}</span>
                            <span className="mx-1.5 text-slate-300">·</span>
                            <span className="font-mono tabular-nums text-slate-500">
                              {session.ip}
                            </span>
                          </td>
                          <td className="px-4 py-3.5 font-mono tabular-nums text-slate-500 whitespace-nowrap">
                            {session.lastActive}
                          </td>
                          <td className="px-6 py-3.5 text-right whitespace-nowrap">
                            {session.current ? (
                              <span className="font-medium text-sky-700">
                                当前设备
                              </span>
                            ) : (
                              <button
                                type="button"
                                onClick={async () => {
                                  try {
                                    const res = await api.revokeSession(
                                      session.id
                                    );
                                    onUserUpdated(res.user);
                                    onNotify('已注销该设备的服务端会话令牌');
                                  } catch (err) {
                                    onNotify(
                                      err instanceof Error
                                        ? err.message
                                        : '注销失败'
                                    );
                                  }
                                }}
                                className="inline-flex items-center gap-1 text-rose-600 hover:text-rose-700 font-medium"
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                                <span>注销会话</span>
                              </button>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
            </div>
          )}

          {/* Tab 3: Team Members & RBAC (Admin Only) */}
          {tab === 'members' && isAdmin && (
            <div className="space-y-6">
              <form
                onSubmit={handleCreateMember}
                className="glass-panel rounded-2xl p-6 space-y-4"
              >
                <div>
                  <h2 className="text-base font-semibold text-slate-900">
                    邀请家庭或团队协作成员 (RBAC 权限控制)
                  </h2>
                  <p className="mt-0.5 text-xs text-slate-500">
                    「媒体库策展」可添加剧集与检索抓取；「只读成员」仅可浏览剧集库与日历，禁止修改或删除
                  </p>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-12 gap-3 items-end">
                  <label className="sm:col-span-2 block text-xs">
                    <span className="text-slate-600">用户名</span>
                    <input
                      type="text"
                      value={memUsername}
                      onChange={(e) => setMemUsername(e.target.value)}
                      placeholder="curator01"
                      className="glass-control mt-1 w-full rounded-xl px-3 py-2 text-xs text-slate-900"
                    />
                  </label>
                  <label className="sm:col-span-2 block text-xs">
                    <span className="text-slate-600">显示名称</span>
                    <input
                      type="text"
                      value={memDisplay}
                      onChange={(e) => setMemDisplay(e.target.value)}
                      placeholder="苏策展"
                      className="glass-control mt-1 w-full rounded-xl px-3 py-2 text-xs text-slate-900"
                    />
                  </label>
                  <label className="sm:col-span-3 block text-xs">
                    <span className="text-slate-600">电子邮箱</span>
                    <input
                      type="email"
                      value={memEmail}
                      onChange={(e) => setMemEmail(e.target.value)}
                      placeholder="curator@jumai.local"
                      className="glass-control mt-1 w-full rounded-xl px-3 py-2 text-xs text-slate-900"
                    />
                  </label>
                  <label className="sm:col-span-2 block text-xs">
                    <span className="text-slate-600">初始密码</span>
                    <input
                      type="password"
                      value={memPassword}
                      onChange={(e) => setMemPassword(e.target.value)}
                      placeholder="至少 6 位"
                      className="glass-control mt-1 w-full rounded-xl px-3 py-2 text-xs text-slate-900"
                    />
                  </label>
                  <div className="sm:col-span-2 block text-xs">
                    <span className="text-slate-600">角色权限</span>
                    <div className="mt-1">
                      <GlassSelect
                        value={memRole}
                        onChange={(v) => setMemRole(v as UserRole)}
                        size="sm"
                        className="w-full py-2 rounded-xl"
                        options={[
                          { value: 'curator', label: '媒体库策展' },
                          { value: 'viewer', label: '只读成员' },
                          { value: 'admin', label: '系统管理员' },
                        ]}
                      />
                    </div>
                  </div>
                  <div className="sm:col-span-1">
                    <button
                      type="submit"
                      className="glass-cta w-full inline-flex items-center justify-center gap-1 rounded-full px-3 py-2 text-xs font-semibold text-white"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      创建
                    </button>
                  </div>
                </div>
              </form>

              <section className="glass-panel rounded-2xl overflow-x-auto">
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr className="border-b border-slate-900/10 bg-slate-900/[0.02] text-xs text-slate-500">
                      <th className="py-3.5 pl-6 pr-3 font-medium">成员</th>
                      <th className="px-3 py-3.5 font-medium">邮箱</th>
                      <th className="px-3 py-3.5 font-medium">角色权限</th>
                      <th className="px-3 py-3.5 font-medium">最近登录</th>
                      <th className="py-3.5 pl-3 pr-6 font-medium text-right">
                        操作
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-900/[0.07]">
                    {members.map((m) => (
                      <tr key={m.id} className="hover:bg-slate-900/[0.02]">
                        <td className="py-3.5 pl-6 pr-3 whitespace-nowrap">
                          <span className="font-semibold text-slate-900">
                            {m.displayName}
                          </span>
                          <span className="ml-2 font-mono text-xs text-slate-500">
                            @{m.username}
                          </span>
                        </td>
                        <td className="px-3 py-3.5 text-xs text-slate-600">
                          {m.email}
                        </td>
                        <td className="px-3 py-3.5 text-xs font-medium text-sky-700">
                          {ROLE_LABELS[m.role]}
                        </td>
                        <td className="px-3 py-3.5 font-mono text-xs text-slate-500">
                          {m.lastLoginAt}
                        </td>
                        <td className="py-3.5 pl-3 pr-6 text-right">
                          {m.id === user.id ? (
                            <span className="text-xs text-slate-400">
                              当前账号
                            </span>
                          ) : (
                            <button
                              type="button"
                              onClick={() => handleDeleteMember(m.id)}
                              className="text-xs font-medium text-rose-600 hover:text-rose-700"
                            >
                              移除成员
                            </button>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </section>
            </div>
          )}

          {tab === 'api' && (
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
          )}

          {tab === 'notifications' && (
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
                <div>
                  <span className="block text-xs font-medium text-slate-700 mb-1.5">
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
                </div>
                <label className="block text-xs">
                  <span className="font-medium text-slate-700">
                    外部 Webhook 回调地址（选填）
                  </span>
                  <input
                    type="url"
                    value={notifDraft.webhookUrl ?? ''}
                    onChange={(e) =>
                      setNotifDraft((prev) => ({
                        ...prev,
                        webhookUrl: e.target.value,
                      }))
                    }
                    placeholder="https://bark.local/push 或 Discord Webhook"
                    className="glass-control mt-1.5 w-full rounded-xl px-3.5 py-2 font-mono text-xs text-slate-900"
                  />
                </label>
              </div>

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
          )}
        </motion.div>
      </div>
    </div>
  );
}
