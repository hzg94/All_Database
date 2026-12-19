import { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion } from 'motion/react';
import {
  Check,
  Copy,
  Eye,
  EyeOff,
  KeyRound,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  Save,
  Trash2,
  X,
} from 'lucide-react';
import { api } from '@/api/client';
import { ROLE_LABELS, type UserProfile, type UserRole } from '@/types';
import { useI18n } from '@/i18n/context';
import { GlassSelect } from '../GlassSelect';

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

interface MembersTabProps {
  user: UserProfile;
  onUserUpdated: (user: UserProfile) => void;
  onNotify: (message: string) => void;
}

export function MembersTab({
  user,
  onUserUpdated,
  onNotify,
}: MembersTabProps) {
  const { tr, roleLabel } = useI18n();
  const ROLE_SELECT_OPTIONS: Array<{ value: UserRole; label: string }> = [
    { value: 'curator', label: tr('媒体库策展', 'Library Curator') },
    { value: 'viewer', label: tr('只读成员', 'Read-only Viewer') },
    { value: 'admin', label: tr('系统管理员', 'Administrator') },
  ];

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

  useEffect(() => {
    api
      .listMembers()
      .then((res) => setMembers(res.members))
      .catch(() => {});
  }, []);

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

  return (
    <>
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
    </>
  );
}
