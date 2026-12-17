import { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion } from 'motion/react';
import {
  Bell,
  Check,
  Copy,
  ExternalLink,
  Eye,
  EyeOff,
  KeyRound,
  Loader2,
  LogOut,
  Monitor,
  MonitorSmartphone,
  Moon,
  Palette,
  Pencil,
  Plus,
  QrCode,
  RefreshCw,
  RotateCcw,
  Save,
  Send,
  ShieldCheck,
  Sun,
  Trash2,
  User,
  Users,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import {
  ROLE_LABELS,
  type BootstrapPayload,
  type DigestFrequency,
  type NotificationPrefs,
  type QualityProfile,
  type TOTPSetupPayload,
  type ThemeMode,
  type UserProfile,
  type UserRole,
  type WebhookTestOutcome,
} from '@/types';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { ACCENT_THEMES, useTheme } from '@/hooks/useTheme';
import {
  type AppLocale,
  LANGUAGE_OPTIONS as I18N_LANGUAGE_OPTIONS,
  normalizeLocale,
  useI18n,
} from '@/i18n/context';
import {
  formatClockInTimezone,
  getTimezoneOffsetLabel,
  normalizeTimezone,
} from '@/lib/timezone';
import { GlassSelect } from './GlassSelect';
import { QrCodeSvg } from './QrCodeSvg';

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

function generateTemporaryPassword(length = 12): string {
  const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%';
  const bytes = new Uint32Array(length);
  if (typeof window !== 'undefined' && window.crypto?.getRandomValues) {
    window.crypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < length; i += 1) {
      bytes[i] = Math.floor(Math.random() * alphabet.length);
    }
  }
  return Array.from(bytes, (v) => alphabet[v % alphabet.length]).join('');
}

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
  const { mode, isDark, accent, setMode, setAccent, resetTheme } = useTheme();
  const {
    tr,
    localizeText,
    roleLabel,
    setLocale,
    getTimezoneOptions,
  } = useI18n();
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
  const [timezone, setTimezone] = useState(() => normalizeTimezone(user.timezone));
  const [language, setLanguage] = useState<AppLocale>(() =>
    normalizeLocale(user.language)
  );
  const [defaultQualityId, setDefaultQualityId] = useState(
    user.defaultQualityProfileId
  );
  const [profileError, setProfileError] = useState('');

  useEffect(() => {
    setTimezone(normalizeTimezone(user.timezone));
  }, [user.timezone]);

  useEffect(() => {
    setLanguage(normalizeLocale(user.language));
  }, [user.language]);

  const timezoneSelectOptions = getTimezoneOptions(timezone);
  const languageSelectOptions = I18N_LANGUAGE_OPTIONS.map((item) => ({
    value: item.value,
    label: item.label,
  }));
  const DIGEST_OPTIONS: Array<{ value: DigestFrequency; label: string }> = [
    { value: 'realtime', label: tr('事件触发时实时推送', 'Real-time on event') },
    { value: 'daily', label: tr('每日晚间汇总 (21:00)', 'Daily evening digest (21:00)') },
    { value: 'weekly', label: tr('每周播出与入库周报', 'Weekly broadcast & import digest') },
  ];
  const ROLE_SELECT_OPTIONS: Array<{ value: UserRole; label: string }> = [
    { value: 'curator', label: tr('媒体库策展', 'Library Curator') },
    { value: 'viewer', label: tr('只读成员', 'Read-only Viewer') },
    { value: 'admin', label: tr('系统管理员', 'Administrator') },
  ];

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
  const [updatingRoleId, setUpdatingRoleId] = useState<string | null>(null);
  const [confirmDeleteMemberId, setConfirmDeleteMemberId] = useState<string | null>(null);

  // Edit Member Role & Info Modal
  const [editingMember, setEditingMember] = useState<UserProfile | null>(null);
  const [editMemDisplay, setEditMemDisplay] = useState('');
  const [editMemEmail, setEditMemEmail] = useState('');
  const [editMemRole, setEditMemRole] = useState<UserRole>('curator');
  const [editMemError, setEditMemError] = useState('');
  const [editMemSubmitting, setEditMemSubmitting] = useState(false);

  // Reset Member Password Modal
  const [resetPwdMember, setResetPwdMember] = useState<UserProfile | null>(null);
  const [resetNewPassword, setResetNewPassword] = useState('');
  const [resetConfirmPassword, setResetConfirmPassword] = useState('');
  const [showResetPassword, setShowResetPassword] = useState(false);
  const [copiedResetPassword, setCopiedResetPassword] = useState(false);
  const [resetRevokeSessions, setResetRevokeSessions] = useState(true);
  const [resetClearTotp, setResetClearTotp] = useState(false);
  const [resetPwdError, setResetPwdError] = useState('');
  const [resetPwdSubmitting, setResetPwdSubmitting] = useState(false);

  // API key state
  const [revealApiKey, setRevealApiKey] = useState(false);
  const [copiedKey, setCopiedKey] = useState(false);
  const [copiedCurl, setCopiedCurl] = useState(false);
  const [confirmRotateKey, setConfirmRotateKey] = useState(false);

  // Notification draft & live Webhook / Digest probe state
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

  // Confirm drawers
  const [confirmLogout, setConfirmLogout] = useState(false);
  const [confirmResetInstance, setConfirmResetInstance] = useState(false);
  const [confirmDisableTotp, setConfirmDisableTotp] = useState(false);
  const [disableTotpVerifyInput, setDisableTotpVerifyInput] = useState('');
  const [disableTotpError, setDisableTotpError] = useState('');
  const [disableTotpSubmitting, setDisableTotpSubmitting] = useState(false);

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

  const handleQuickTimezoneChange = async (nextTzRaw: string) => {
    const normTz = normalizeTimezone(nextTzRaw);
    setTimezone(normTz);
    try {
      const res = await api.updateProfile({ timezone: normTz });
      setProfileError('');
      onUserUpdated(res.user);
      onNotify(
        tr(
          `播出日历时区已更新为 ${res.user.timezone}`,
          `Broadcast calendar timezone updated to ${res.user.timezone}`
        )
      );
    } catch (err) {
      setProfileError(err instanceof Error ? err.message : tr('保存时区失败', 'Failed to save timezone'));
    }
  };

  const handleQuickLanguageChange = async (nextLangRaw: string) => {
    const normLang = normalizeLocale(nextLangRaw);
    setLanguage(normLang);
    setLocale(normLang);
    try {
      const res = await api.updateProfile({ language: normLang });
      setProfileError('');
      onUserUpdated(res.user);
      onNotify(
        normLang === 'en-US'
          ? 'Console language switched to English (US)'
          : normLang === 'zh-TW'
            ? '控制台介面語言已切換為繁體中文'
            : '控制台界面语言已切换为简体中文'
      );
    } catch (err) {
      setProfileError(err instanceof Error ? err.message : tr('保存语言失败', 'Failed to save language'));
    }
  };

  const handleSaveProfile = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const normTz = normalizeTimezone(timezone);
      const normLang = normalizeLocale(language);
      setLocale(normLang);
      const res = await api.updateProfile({
        displayName,
        email,
        bio,
        timezone: normTz,
        language: normLang,
        defaultQualityProfileId: defaultQualityId,
      });
      setProfileError('');
      onUserUpdated(res.user);
      onNotify(tr('个人资料与偏好设置已保存至数据库', 'Profile and regional preferences saved'));
    } catch (err) {
      setProfileError(err instanceof Error ? err.message : tr('保存失败', 'Failed to save'));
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

  const handleDisableTotp = async (e: React.FormEvent) => {
    e.preventDefault();
    const raw = disableTotpVerifyInput.trim();
    if (!raw) {
      setDisableTotpError('请输入当前登录密码或 6 位动态口令以确认解绑');
      return;
    }
    setDisableTotpSubmitting(true);
    setDisableTotpError('');
    try {
      const res = await api.disableTotp({
        password: disableTotpVerifyInput,
        code: raw,
      });
      onUserUpdated(res.user);
      setTotpSetup(null);
      setShowManualTotpSecret(false);
      setConfirmDisableTotp(false);
      setDisableTotpVerifyInput('');
      onNotify('已关闭两步动态口令验证');
    } catch (err) {
      const msg = err instanceof Error ? err.message : '操作失败';
      setDisableTotpError(msg);
    } finally {
      setDisableTotpSubmitting(false);
    }
  };

  useEffect(() => {
    if (!editingMember && !resetPwdMember) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      if (editingMember && !editMemSubmitting) {
        setEditingMember(null);
      }
      if (resetPwdMember && !resetPwdSubmitting) {
        setResetPwdMember(null);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [editingMember, editMemSubmitting, resetPwdMember, resetPwdSubmitting]);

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

  const handleInlineRoleChange = async (member: UserProfile, nextRole: UserRole) => {
    if (member.role === nextRole || updatingRoleId === member.id) return;
    setUpdatingRoleId(member.id);
    try {
      const res = await api.updateMember(member.id, { role: nextRole });
      setMembers(res.members);
      if (res.currentUser) {
        onUserUpdated(res.currentUser);
      }
      onNotify(`已将 @${member.username} 的角色权限更新为「${ROLE_LABELS[nextRole]}」`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '修改成员角色失败');
    } finally {
      setUpdatingRoleId(null);
    }
  };

  const openEditMemberModal = (member: UserProfile) => {
    setEditingMember(member);
    setEditMemDisplay(member.displayName);
    setEditMemEmail(member.email);
    setEditMemRole(member.role);
    setEditMemError('');
    setConfirmDeleteMemberId(null);
  };

  const handleEditMemberSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editingMember) return;
    setEditMemSubmitting(true);
    setEditMemError('');
    try {
      const payload: {
        displayName: string;
        email: string;
        role?: UserRole;
      } = {
        displayName: editMemDisplay,
        email: editMemEmail,
      };
      if (editingMember.id !== user.id) {
        payload.role = editMemRole;
      }
      const res = await api.updateMember(editingMember.id, payload);
      setMembers(res.members);
      if (res.currentUser) {
        onUserUpdated(res.currentUser);
        setDisplayName(res.currentUser.displayName);
        setEmail(res.currentUser.email);
      }
      setEditingMember(null);
      onNotify(`已保存成员 @${res.member.username} 的资料与权限配置`);
    } catch (err) {
      setEditMemError(err instanceof Error ? err.message : '更新成员信息失败');
    } finally {
      setEditMemSubmitting(false);
    }
  };

  const openResetPasswordModal = (member: UserProfile) => {
    setResetPwdMember(member);
    setResetNewPassword('');
    setResetConfirmPassword('');
    setShowResetPassword(false);
    setCopiedResetPassword(false);
    setResetRevokeSessions(member.id !== user.id);
    setResetClearTotp(false);
    setResetPwdError('');
    setConfirmDeleteMemberId(null);
  };

  const handleGenerateResetPassword = () => {
    const pwd = generateTemporaryPassword(12);
    setResetNewPassword(pwd);
    setResetConfirmPassword(pwd);
    setShowResetPassword(true);
    setCopiedResetPassword(false);
    setResetPwdError('');
  };

  const handleCopyResetPassword = async () => {
    if (!resetNewPassword) return;
    try {
      await navigator.clipboard.writeText(resetNewPassword);
    } catch {
      // ignore sandbox clipboard restriction
    }
    setCopiedResetPassword(true);
    onNotify('临时登录密码已复制到剪贴板');
    window.setTimeout(() => setCopiedResetPassword(false), 1800);
  };

  const handleResetMemberPasswordSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!resetPwdMember) return;
    if (resetNewPassword.length < 6) {
      setResetPwdError('新密码长度至少为 6 位字符');
      return;
    }
    if (resetNewPassword !== resetConfirmPassword) {
      setResetPwdError('两次输入的新密码不一致');
      return;
    }
    setResetPwdSubmitting(true);
    setResetPwdError('');
    try {
      const res = await api.resetMemberPassword(resetPwdMember.id, {
        newPassword: resetNewPassword,
        confirmPassword: resetConfirmPassword,
        revokeSessions: resetRevokeSessions,
        resetTotp: resetClearTotp,
      });
      setMembers(res.members);
      if (res.currentUser) {
        onUserUpdated(res.currentUser);
      }
      const username = resetPwdMember.username;
      setResetPwdMember(null);
      onNotify(`已通过 PBKDF2 重置 @${username} 的登录密码`);
    } catch (err) {
      setResetPwdError(err instanceof Error ? err.message : '重置成员密码失败');
    } finally {
      setResetPwdSubmitting(false);
    }
  };

  const handleDeleteMember = async (id: string) => {
    try {
      const res = await api.deleteMember(id);
      setMembers(res.members);
      setConfirmDeleteMemberId(null);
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
    label: `${localizeText(p.name)} (${tr('目标', 'Cutoff')} ${p.cutoff})`,
  }));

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
            <div className="space-y-6">
              <section
                aria-label={tr('当前工作区数据统计', 'Workspace statistics')}
                className="glass-panel rounded-2xl grid grid-cols-2 lg:grid-cols-4 divide-y lg:divide-y-0 lg:divide-x divide-slate-900/8"
              >
                <div className="p-5">
                  <p className="text-xs text-slate-500">{tr('监控中剧集', 'Monitored Series')}</p>
                  <p className="mt-1.5 font-mono text-2xl font-bold tabular-nums text-slate-900">
                    {workspaceStats.monitoredSeries}
                    <span className="ml-1 text-sm font-normal text-slate-400">
                      / {workspaceStats.totalSeries}
                    </span>
                  </p>
                </div>
                <div className="p-5">
                  <p className="text-xs text-slate-500">{tr('已入库分集', 'Downloaded Episodes')}</p>
                  <p className="mt-1.5 font-mono text-2xl font-bold tabular-nums text-emerald-600">
                    {workspaceStats.downloadedEpisodes}
                  </p>
                </div>
                <div className="p-5">
                  <p className="text-xs text-slate-500">{tr('活跃下载队列', 'Active Queue')}</p>
                  <p className="mt-1.5 font-mono text-2xl font-bold tabular-nums text-sky-600">
                    {workspaceStats.activeQueue}
                  </p>
                </div>
                <div className="p-5">
                  <p className="text-xs text-slate-500">{tr('媒体库总占用', 'Library Storage')}</p>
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
                      {tr('基本资料与区域偏好', 'Profile & Regional Preferences')}
                    </h2>
                    <p className="mt-0.5 text-xs text-slate-500">
                      {tr(
                        '自定义控制台显示名称、播出日历时区、界面语言与默认剧集画质配置（切换语言与时区将立即生效并持久化）',
                        'Customize display name, broadcast calendar timezone, console language, and default quality profile (language & timezone take effect immediately)'
                      )}
                    </p>
                  </div>
                  <span className="font-mono text-xs text-slate-400 tabular-nums whitespace-nowrap">
                    {tr('创建于', 'Created')} {user.createdAt}
                  </span>
                </div>

                {profileError && (
                  <div className="rounded-xl border border-rose-200 bg-rose-50/90 text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-300 px-4 py-2.5 text-xs font-medium">
                    {localizeText(profileError)}
                  </div>
                )}

                <div className="grid grid-cols-1 md:grid-cols-2 gap-5">
                  <div>
                    <label
                      htmlFor="uc-display-name"
                      className="block text-xs font-medium text-slate-700 mb-1.5"
                    >
                      {tr('显示名称', 'Display Name')}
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
                      {tr('电子邮箱', 'Email Address')}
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
                    {tr('个人备注 / 职责说明', 'Bio / Role Notes')}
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
                      {tr('播出日历时区', 'Broadcast Calendar Timezone')}
                    </span>
                    <GlassSelect
                      value={timezone}
                      ariaLabel={tr('播出日历时区', 'Broadcast Calendar Timezone')}
                      onChange={(val) => void handleQuickTimezoneChange(val)}
                      options={timezoneSelectOptions}
                      className="w-full"
                    />
                    <p className="mt-1.5 text-[11px] text-slate-500 font-mono tabular-nums">
                      {tr('当前时区时刻', 'Current local time')}: {formatClockInTimezone(timezone)} ({getTimezoneOffsetLabel(timezone)})
                    </p>
                  </div>
                  <div>
                    <span className="block text-xs font-medium text-slate-700 mb-1.5">
                      {tr('控制台语言', 'Console Language')}
                    </span>
                    <GlassSelect
                      value={language}
                      ariaLabel={tr('控制台语言', 'Console Language')}
                      onChange={(val) => void handleQuickLanguageChange(val)}
                      options={languageSelectOptions}
                      className="w-full"
                    />
                    <p className="mt-1.5 text-[11px] text-slate-500">
                      {tr(
                        '同步作用于全局界面文案与 iCal 订阅日历语言',
                        'Applies immediately to UI labels and iCal calendar feed'
                      )}
                    </p>
                  </div>
                  <div>
                    <span className="block text-xs font-medium text-slate-700 mb-1.5">
                      {tr('默认剧集画质配置', 'Default Quality Profile')}
                    </span>
                    <GlassSelect
                      value={defaultQualityId}
                      ariaLabel={tr('默认剧集画质配置', 'Default Quality Profile')}
                      onChange={setDefaultQualityId}
                      options={qualityOptions}
                      className="w-full"
                    />
                  </div>
                </div>

                <div className="flex justify-end pt-2 border-t border-slate-900/8">
                  <button
                    type="submit"
                    className="glass-cta inline-flex items-center gap-2 rounded-full px-5 py-2.5 text-xs font-semibold text-white"
                  >
                    <Save className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>{tr('保存个人资料', 'Save Profile')}</span>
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
                        className={`group rounded-2xl border p-4 text-left transition-colors ${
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
                        className={`flex flex-col justify-between gap-3.5 rounded-2xl border p-4 text-left transition-colors ${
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
                          onClick={() => {
                            setConfirmDisableTotp((v) => !v);
                            setDisableTotpVerifyInput('');
                            setDisableTotpError('');
                          }}
                          className="glass-control rounded-full px-3.5 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-500/15 shrink-0"
                        >
                          {confirmDisableTotp ? '取消解绑' : '解绑两步验证'}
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

                    {confirmDisableTotp && user.twoFactorEnabled && (
                      <form
                        onSubmit={handleDisableTotp}
                        className="rounded-2xl border border-rose-200/90 bg-rose-50/70 dark:border-rose-500/30 dark:bg-rose-500/10 p-4 space-y-3 text-xs"
                      >
                        <p className="font-semibold text-slate-900">
                          安全验证：请输入当前登录密码或 6 位实时动态口令确认解绑
                        </p>
                        {disableTotpError && (
                          <p className="text-rose-600 dark:text-rose-300 font-medium">
                            {disableTotpError}
                          </p>
                        )}
                        <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-2.5">
                          <input
                            type="password"
                            value={disableTotpVerifyInput}
                            onChange={(e) => setDisableTotpVerifyInput(e.target.value)}
                            placeholder="当前登录密码 或 6 位动态口令"
                            autoComplete="current-password"
                            className="glass-control flex-1 rounded-xl px-3.5 py-2 text-xs text-slate-900"
                          />
                          <button
                            type="submit"
                            disabled={disableTotpSubmitting}
                            className="rounded-full bg-rose-600 hover:bg-rose-700 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white shrink-0"
                          >
                            {disableTotpSubmitting ? '验证中...' : '确认关闭 2FA'}
                          </button>
                        </div>
                      </form>
                    )}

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
                    共 {(user.sessions ?? []).length} 个会话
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
                      {(user.sessions ?? []).map((session) => (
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
                        options={ROLE_SELECT_OPTIONS}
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
                    {members.map((m) => {
                      const isSelf = m.id === user.id;
                      const isRoleUpdating = updatingRoleId === m.id;
                      const isConfirmingDelete = confirmDeleteMemberId === m.id;
                      return (
                        <tr key={m.id} className="hover:bg-slate-900/[0.02]">
                          <td className="py-3.5 pl-6 pr-3 whitespace-nowrap">
                            <div className="inline-flex items-center gap-2.5">
                              <span
                                aria-hidden="true"
                                className={`inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-gradient-to-br ${m.avatarHue} text-xs font-bold text-white shadow-2xs`}
                              >
                                {m.avatarInitials}
                              </span>
                              <div>
                                <div className="flex items-center gap-1.5">
                                  <span className="font-semibold text-slate-900">
                                    {m.displayName}
                                  </span>
                                  {isSelf && (
                                    <span className="rounded-full border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 text-[10px] font-medium text-sky-700">
                                      当前账号
                                    </span>
                                  )}
                                  {m.twoFactorEnabled && (
                                    <span className="rounded-full border border-emerald-500/25 bg-emerald-500/10 px-1.5 py-0.5 font-mono text-[10px] font-medium text-emerald-700">
                                      2FA
                                    </span>
                                  )}
                                </div>
                                <span className="font-mono text-xs text-slate-500">
                                  @{m.username}
                                </span>
                              </div>
                            </div>
                          </td>
                          <td className="px-3 py-3.5 text-xs text-slate-600 whitespace-nowrap">
                            {m.email}
                          </td>
                          <td className="px-3 py-3.5 text-xs whitespace-nowrap">
                            {isSelf ? (
                              <span className="inline-flex items-center rounded-lg border border-sky-500/20 bg-sky-500/8 px-2.5 py-1 text-xs font-medium text-sky-700">
                                {ROLE_LABELS[m.role]}
                              </span>
                            ) : (
                              <div className="inline-flex items-center gap-2">
                                <GlassSelect
                                  value={m.role}
                                  onChange={(val) =>
                                    void handleInlineRoleChange(m, val as UserRole)
                                  }
                                  ariaLabel={`修改 @${m.username} 的角色权限`}
                                  size="sm"
                                  className="w-34 rounded-xl py-1.5 font-medium"
                                  options={ROLE_SELECT_OPTIONS}
                                />
                                {isRoleUpdating && (
                                  <Loader2
                                    className="h-3.5 w-3.5 animate-spin text-sky-600"
                                    aria-label="正在保存角色"
                                  />
                                )}
                              </div>
                            )}
                          </td>
                          <td className="px-3 py-3.5 font-mono text-xs text-slate-500 whitespace-nowrap">
                            {m.lastLoginAt}
                          </td>
                          <td className="py-3.5 pl-3 pr-6 text-right whitespace-nowrap">
                            {isConfirmingDelete ? (
                              <div className="inline-flex items-center justify-end gap-2">
                                <span className="text-xs text-rose-700">
                                  确认移除 @{m.username}？
                                </span>
                                <button
                                  type="button"
                                  onClick={() => setConfirmDeleteMemberId(null)}
                                  className="glass-control rounded-full px-2.5 py-1 text-xs font-medium text-slate-600 hover:text-slate-900"
                                >
                                  取消
                                </button>
                                <button
                                  type="button"
                                  onClick={() => void handleDeleteMember(m.id)}
                                  className="rounded-full bg-rose-600 px-3 py-1 text-xs font-semibold text-white hover:bg-rose-500"
                                >
                                  确认移除
                                </button>
                              </div>
                            ) : (
                              <div className="inline-flex items-center justify-end gap-2">
                                <button
                                  type="button"
                                  onClick={() => openEditMemberModal(m)}
                                  className="glass-control inline-flex items-center gap-1 rounded-full px-3 py-1 text-xs font-medium text-slate-700 hover:text-sky-700"
                                >
                                  <Pencil className="h-3 w-3" aria-hidden="true" />
                                  <span>编辑</span>
                                </button>
                                <button
                                  type="button"
                                  onClick={() => openResetPasswordModal(m)}
                                  className="glass-control inline-flex items-center gap-1 rounded-full px-3 py-1 text-xs font-medium text-slate-700 hover:text-amber-700"
                                >
                                  <KeyRound className="h-3 w-3" aria-hidden="true" />
                                  <span>重置密码</span>
                                </button>
                                {!isSelf && (
                                  <button
                                    type="button"
                                    onClick={() => setConfirmDeleteMemberId(m.id)}
                                    className="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-medium text-rose-600 hover:bg-rose-500/10 hover:text-rose-700 transition-colors"
                                  >
                                    <Trash2 className="h-3 w-3" aria-hidden="true" />
                                    <span>移除</span>
                                  </button>
                                )}
                              </div>
                            )}
                          </td>
                        </tr>
                      );
                    })}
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
          )}
        </motion.div>
      </div>

      {typeof document !== 'undefined' &&
        createPortal(
          <AnimatePresence>
            {editingMember && (
              <motion.div
                key="edit-member-modal"
                className="fixed inset-0 z-50 flex items-center justify-center p-4"
                role="dialog"
                aria-modal="true"
                aria-labelledby="edit-member-modal-title"
                initial={{ opacity: 0 }}
                animate={{ opacity: 1 }}
                exit={{ opacity: 0 }}
              >
                <motion.button
                  type="button"
                  aria-label="关闭成员编辑弹窗"
                  onClick={() => {
                    if (!editMemSubmitting) setEditingMember(null);
                  }}
                  className="glass-backdrop fixed inset-0"
                />
                <motion.div
                  initial={{ opacity: 0, y: 20, scale: 0.96 }}
                  animate={{ opacity: 1, y: 0, scale: 1 }}
                  exit={{ opacity: 0, y: 14, scale: 0.97 }}
                  transition={{ type: 'spring', stiffness: 410, damping: 32 }}
                  className="glass-modal relative z-10 w-full max-w-md overflow-hidden rounded-2xl"
                >
                  <div className="flex items-center justify-between border-b border-slate-900/10 px-6 py-4">
                    <div>
                      <h2
                        id="edit-member-modal-title"
                        className="text-base font-semibold text-slate-900"
                      >
                        编辑成员资料与权限
                      </h2>
                      <p className="mt-0.5 text-xs text-slate-500">
                        账号 <span className="font-mono">@{editingMember.username}</span> · 创建于 {editingMember.createdAt}
                      </p>
                    </div>
                    <button
                      type="button"
                      onClick={() => {
                        if (!editMemSubmitting) setEditingMember(null);
                      }}
                      aria-label="关闭弹窗"
                      className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900"
                    >
                      <X className="h-4 w-4" />
                    </button>
                  </div>

                  <form onSubmit={handleEditMemberSubmit} className="p-6 space-y-4" noValidate>
                    {editMemError && (
                      <div className="rounded-xl border border-rose-200 bg-rose-50/90 text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-300 px-3.5 py-2 text-xs font-medium">
                        {editMemError}
                      </div>
                    )}

                    <div>
                      <label
                        htmlFor="edit-member-display"
                        className="block text-xs font-medium text-slate-700 mb-1.5"
                      >
                        显示名称
                      </label>
                      <input
                        id="edit-member-display"
                        type="text"
                        value={editMemDisplay}
                        onChange={(e) => setEditMemDisplay(e.target.value)}
                        placeholder="成员昵称或姓名"
                        className="glass-control w-full rounded-xl px-3.5 py-2 text-sm text-slate-900"
                      />
                    </div>

                    <div>
                      <label
                        htmlFor="edit-member-email"
                        className="block text-xs font-medium text-slate-700 mb-1.5"
                      >
                        电子邮箱
                      </label>
                      <input
                        id="edit-member-email"
                        type="email"
                        value={editMemEmail}
                        onChange={(e) => setEditMemEmail(e.target.value)}
                        placeholder="member@jumai.local"
                        className="glass-control w-full rounded-xl px-3.5 py-2 text-sm text-slate-900"
                      />
                    </div>

                    <div>
                      <span className="block text-xs font-medium text-slate-700 mb-1.5">
                        角色权限
                      </span>
                      {editingMember.id === user.id ? (
                        <div className="rounded-xl border border-sky-500/25 bg-sky-500/8 px-3.5 py-2.5 text-xs text-slate-600">
                          <span className="font-semibold text-sky-700">
                            {ROLE_LABELS[editingMember.role]}
                          </span>
                          <span className="ml-1.5">
                            （当前登录管理员账号不可降级自身权限）
                          </span>
                        </div>
                      ) : (
                        <div className="space-y-2">
                          <GlassSelect
                            value={editMemRole}
                            onChange={(val) => setEditMemRole(val as UserRole)}
                            options={ROLE_SELECT_OPTIONS}
                            className="w-full"
                          />
                          <p className="text-[11px] leading-relaxed text-slate-500">
                            {ROLE_DESCRIPTIONS[editMemRole]}
                          </p>
                        </div>
                      )}
                    </div>

                    <div className="flex items-center justify-end gap-2.5 pt-3 border-t border-slate-900/10">
                      <button
                        type="button"
                        disabled={editMemSubmitting}
                        onClick={() => setEditingMember(null)}
                        className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700"
                      >
                        取消
                      </button>
                      <button
                        type="submit"
                        disabled={editMemSubmitting}
                        className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white disabled:opacity-50"
                      >
                        {editMemSubmitting ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <Save className="h-3.5 w-3.5" />
                        )}
                        <span>保存修改</span>
                      </button>
                    </div>
                  </form>
                </motion.div>
              </motion.div>
            )}

            {resetPwdMember && (
              <motion.div
                key="reset-member-pwd-modal"
                className="fixed inset-0 z-50 flex items-center justify-center p-4"
                role="dialog"
                aria-modal="true"
                aria-labelledby="reset-member-pwd-title"
                initial={{ opacity: 0 }}
                animate={{ opacity: 1 }}
                exit={{ opacity: 0 }}
              >
                <motion.button
                  type="button"
                  aria-label="关闭重置密码弹窗"
                  onClick={() => {
                    if (!resetPwdSubmitting) setResetPwdMember(null);
                  }}
                  className="glass-backdrop fixed inset-0"
                />
                <motion.div
                  initial={{ opacity: 0, y: 20, scale: 0.96 }}
                  animate={{ opacity: 1, y: 0, scale: 1 }}
                  exit={{ opacity: 0, y: 14, scale: 0.97 }}
                  transition={{ type: 'spring', stiffness: 410, damping: 32 }}
                  className="glass-modal relative z-10 w-full max-w-md overflow-hidden rounded-2xl"
                >
                  <div className="flex items-center justify-between border-b border-slate-900/10 px-6 py-4">
                    <div>
                      <h2
                        id="reset-member-pwd-title"
                        className="text-base font-semibold text-slate-900"
                      >
                        重置成员登录密码
                      </h2>
                      <p className="mt-0.5 text-xs text-slate-500">
                        为 {resetPwdMember.displayName}（<span className="font-mono">@{resetPwdMember.username}</span>）签发新密码
                      </p>
                    </div>
                    <button
                      type="button"
                      onClick={() => {
                        if (!resetPwdSubmitting) setResetPwdMember(null);
                      }}
                      aria-label="关闭弹窗"
                      className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900"
                    >
                      <X className="h-4 w-4" />
                    </button>
                  </div>

                  <form
                    onSubmit={handleResetMemberPasswordSubmit}
                    className="p-6 space-y-4"
                    noValidate
                  >
                    {resetPwdError && (
                      <div className="rounded-xl border border-rose-200 bg-rose-50/90 text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-300 px-3.5 py-2 text-xs font-medium">
                        {resetPwdError}
                      </div>
                    )}

                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs text-slate-500">
                        使用 PBKDF2-HMAC-SHA256 加密存储
                      </span>
                      <div className="inline-flex items-center gap-1.5">
                        <button
                          type="button"
                          onClick={handleGenerateResetPassword}
                          className="glass-control inline-flex items-center gap-1 rounded-full px-3 py-1 text-xs font-medium text-sky-700 hover:text-sky-800"
                        >
                          <RefreshCw className="h-3 w-3" aria-hidden="true" />
                          <span>随机生成</span>
                        </button>
                        {resetNewPassword && (
                          <button
                            type="button"
                            onClick={() => void handleCopyResetPassword()}
                            className="glass-control inline-flex items-center gap-1 rounded-full px-3 py-1 text-xs font-medium text-slate-700 hover:text-slate-900"
                          >
                            {copiedResetPassword ? (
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
                        )}
                        <button
                          type="button"
                          onClick={() => setShowResetPassword((v) => !v)}
                          aria-label={showResetPassword ? '隐藏密码' : '显示密码'}
                          className="glass-control rounded-full p-1.5 text-slate-500 hover:text-slate-900"
                        >
                          {showResetPassword ? (
                            <EyeOff className="h-3.5 w-3.5" />
                          ) : (
                            <Eye className="h-3.5 w-3.5" />
                          )}
                        </button>
                      </div>
                    </div>

                    <div>
                      <label
                        htmlFor="reset-member-new-pwd"
                        className="block text-xs font-medium text-slate-700 mb-1.5"
                      >
                        新登录密码
                      </label>
                      <input
                        id="reset-member-new-pwd"
                        type={showResetPassword ? 'text' : 'password'}
                        value={resetNewPassword}
                        onChange={(e) => setResetNewPassword(e.target.value)}
                        placeholder="至少 6 位字符"
                        autoComplete="new-password"
                        className="glass-control w-full rounded-xl px-3.5 py-2 font-mono text-sm text-slate-900 placeholder:font-sans"
                      />
                    </div>

                    <div>
                      <label
                        htmlFor="reset-member-confirm-pwd"
                        className="block text-xs font-medium text-slate-700 mb-1.5"
                      >
                        确认新密码
                      </label>
                      <input
                        id="reset-member-confirm-pwd"
                        type={showResetPassword ? 'text' : 'password'}
                        value={resetConfirmPassword}
                        onChange={(e) => setResetConfirmPassword(e.target.value)}
                        placeholder="再次输入新登录密码"
                        autoComplete="new-password"
                        className="glass-control w-full rounded-xl px-3.5 py-2 font-mono text-sm text-slate-900 placeholder:font-sans"
                      />
                    </div>

                    <div className="space-y-2.5 rounded-xl border border-slate-900/8 bg-slate-900/[0.02] p-3.5 text-xs">
                      <label className="flex items-start gap-2.5 cursor-pointer text-slate-700">
                        <input
                          type="checkbox"
                          checked={resetRevokeSessions}
                          onChange={(e) => setResetRevokeSessions(e.target.checked)}
                          className="mt-0.5 h-3.5 w-3.5 rounded border-slate-300 accent-sky-600"
                        />
                        <span>
                          {resetPwdMember.id === user.id
                            ? '同时注销除当前设备外的其他登录会话'
                            : `强制下线该成员已登录的设备会话（当前 ${(resetPwdMember.sessions ?? []).length} 个会话）`}
                        </span>
                      </label>

                      {resetPwdMember.twoFactorEnabled && (
                        <label className="flex items-start gap-2.5 cursor-pointer text-slate-700">
                          <input
                            type="checkbox"
                            checked={resetClearTotp}
                            onChange={(e) => setResetClearTotp(e.target.checked)}
                            className="mt-0.5 h-3.5 w-3.5 rounded border-slate-300 accent-amber-600"
                          />
                          <span>
                            同时解绑该成员的 TOTP 两步动态口令（适用于丢失手机验证器场景）
                          </span>
                        </label>
                      )}
                    </div>

                    <div className="flex items-center justify-end gap-2.5 pt-3 border-t border-slate-900/10">
                      <button
                        type="button"
                        disabled={resetPwdSubmitting}
                        onClick={() => setResetPwdMember(null)}
                        className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700"
                      >
                        取消
                      </button>
                      <button
                        type="submit"
                        disabled={resetPwdSubmitting}
                        className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white disabled:opacity-50"
                      >
                        {resetPwdSubmitting ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <KeyRound className="h-3.5 w-3.5" />
                        )}
                        <span>确认重置密码</span>
                      </button>
                    </div>
                  </form>
                </motion.div>
              </motion.div>
            )}
          </AnimatePresence>,
          document.body
        )}
    </div>
  );
}
