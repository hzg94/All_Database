import { useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Check,
  Copy,
  ExternalLink,
  Eye,
  EyeOff,
  MonitorSmartphone,
  QrCode,
  RefreshCw,
  Trash2,
} from 'lucide-react';
import { api } from '@/api/client';
import { ROLE_LABELS, type TOTPSetupPayload, type UserProfile } from '@/types';
import { QrCodeSvg } from '../QrCodeSvg';

interface SecurityTabProps {
  user: UserProfile;
  onUserUpdated: (user: UserProfile) => void;
  onResetInstance: () => Promise<void>;
  onNotify: (message: string) => void;
}

export function SecurityTab({
  user,
  onUserUpdated,
  onResetInstance,
  onNotify,
}: SecurityTabProps) {
  const isAdmin = user.role === 'admin';
  const [confirmResetInstance, setConfirmResetInstance] = useState(false);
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

  const [confirmDisableTotp, setConfirmDisableTotp] = useState(false);
  const [disableTotpVerifyInput, setDisableTotpVerifyInput] = useState('');
  const [disableTotpError, setDisableTotpError] = useState('');
  const [disableTotpSubmitting, setDisableTotpSubmitting] = useState(false);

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

  return (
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
  );
}
