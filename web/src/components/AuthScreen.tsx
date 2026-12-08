import { useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  ArrowRight,
  Check,
  Eye,
  EyeOff,
  KeyRound,
  Lock,
  Mail,
  ShieldCheck,
  Smartphone,
  User,
} from 'lucide-react';
import type { SetupOwnerPayload } from '@/types';
import { ThemeSwitcher } from './ThemeSwitcher';

interface AuthScreenProps {
  isInitialized: boolean;
  onLogin: (
    identifier: string,
    password: string,
    rememberMe: boolean,
    totpCode?: string
  ) => Promise<{ ok: boolean; error?: string; totpRequired?: boolean }>;
  onInitializeOwner: (
    payload: SetupOwnerPayload,
    rememberMe: boolean
  ) => Promise<{ ok: boolean; error?: string }>;
}

export function AuthScreen({
  isInitialized,
  onLogin,
  onInitializeOwner,
}: AuthScreenProps) {
  const [identifier, setIdentifier] = useState('');
  const [password, setPassword] = useState('');
  const [totpCode, setTotpCode] = useState('');
  const [needsTotp, setNeedsTotp] = useState(false);
  const [showPassword, setShowPassword] = useState(false);
  const [rememberMe, setRememberMe] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  const [setupUsername, setSetupUsername] = useState('');
  const [setupDisplayName, setSetupDisplayName] = useState('');
  const [setupEmail, setSetupEmail] = useState('');
  const [setupPassword, setSetupPassword] = useState('');
  const [setupConfirm, setSetupConfirm] = useState('');
  const [showSetupPassword, setShowSetupPassword] = useState(false);

  const handleLoginSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    try {
      const res = await onLogin(
        identifier,
        password,
        rememberMe,
        needsTotp ? totpCode : undefined
      );
      if (!res.ok) {
        if (res.totpRequired) {
          setNeedsTotp(true);
          setError('该账号已开启 TOTP 两步验证，请输入 6 位动态口令');
        } else {
          setError(res.error ?? '登录失败，请检查账号和密码。');
        }
      } else {
        setError('');
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleSetupSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    try {
      const res = await onInitializeOwner(
        {
          username: setupUsername,
          displayName: setupDisplayName,
          email: setupEmail,
          password: setupPassword,
          confirmPassword: setupConfirm,
        },
        rememberMe
      );
      if (!res.ok) {
        setError(res.error ?? '初始化失败，请检查表单信息。');
      } else {
        setError('');
      }
    } finally {
      setSubmitting(false);
    }
  };

  const fillInitialExample = () => {
    setError('');
    setSetupUsername('admin');
    setSetupDisplayName('林深');
    setSetupEmail('admin@jumai.local');
    setSetupPassword('jumai2026');
    setSetupConfirm('jumai2026');
  };

  return (
    <motion.div
      key={isInitialized ? 'auth-login-screen' : 'auth-setup-screen'}
      initial={{ opacity: 0, y: 16 }}
      animate={{ opacity: 1, y: 0 }}
      exit={{ opacity: 0, y: -12, scale: 0.99 }}
      transition={{ type: 'spring', stiffness: 320, damping: 30, mass: 0.9 }}
      className="relative z-10 min-h-screen flex flex-col items-center justify-center px-4 py-10 sm:px-8"
    >
      <div className="fixed top-5 right-5 z-30">
        <ThemeSwitcher />
      </div>

      <div className="w-full max-w-[460px] space-y-6">
        <div className="text-center space-y-1.5">
          <h1 className="text-2xl font-bold tracking-tight text-slate-900">
            剧脉
          </h1>
          <p className="text-xs text-slate-500">
            剧集自动化管理平台 · Go + React 全栈引擎
          </p>
        </div>

        <section className="glass-modal rounded-3xl p-6 sm:p-8">
          <div className="mb-6 pb-4 border-b border-slate-900/8">
            <h2 className="text-base font-bold tracking-tight text-slate-900 flex items-center gap-2">
              {isInitialized ? (
                <>
                  <Lock className="h-4 w-4 text-sky-600" aria-hidden="true" />
                  <span>控制台登录</span>
                </>
              ) : (
                <>
                  <ShieldCheck
                    className="h-4 w-4 text-sky-600"
                    aria-hidden="true"
                  />
                  <span>首次初始化 · 创建系统管理员</span>
                </>
              )}
            </h2>
            <p className="mt-1 text-xs text-slate-500">
              {isInitialized
                ? '私人实例已关闭公开注册，请使用管理员或受邀成员账号登录'
                : '仅首次访问可创建管理员账号，凭据将通过 PBKDF2 安全持久化至 SQLite'}
            </p>
          </div>

          <AnimatePresence mode="wait">
            {error && (
              <motion.div
                key="auth-error"
                role="alert"
                initial={{ opacity: 0, y: -6, scale: 0.98 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: -4, scale: 0.98 }}
                transition={{ type: 'spring', stiffness: 420, damping: 30 }}
                className="mb-5 rounded-2xl border border-rose-200 bg-rose-50/90 text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-300 px-4 py-3 text-xs font-medium"
              >
                {error}
              </motion.div>
            )}
          </AnimatePresence>

          {isInitialized ? (
            <form onSubmit={handleLoginSubmit} className="space-y-4" noValidate>
              <div>
                <label
                  htmlFor="login-identifier"
                  className="block text-xs font-medium text-slate-700 mb-1.5"
                >
                  用户名或电子邮箱
                </label>
                <div className="relative">
                  <User
                    className="pointer-events-none absolute left-3.5 top-1/2 z-10 h-4 w-4 -translate-y-1/2 text-slate-400"
                    aria-hidden="true"
                  />
                  <input
                    id="login-identifier"
                    type="text"
                    autoComplete="username"
                    value={identifier}
                    onChange={(e) => {
                      setIdentifier(e.target.value);
                      if (error) setError('');
                    }}
                    placeholder="输入用户名或电子邮箱"
                    className="glass-control w-full rounded-xl pl-10 pr-4 py-2.5 text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                  />
                </div>
              </div>

              <div>
                <label
                  htmlFor="login-password"
                  className="block text-xs font-medium text-slate-700 mb-1.5"
                >
                  登录密码
                </label>
                <div className="relative">
                  <Lock
                    className="pointer-events-none absolute left-3.5 top-1/2 z-10 h-4 w-4 -translate-y-1/2 text-slate-400"
                    aria-hidden="true"
                  />
                  <input
                    id="login-password"
                    type={showPassword ? 'text' : 'password'}
                    autoComplete="current-password"
                    value={password}
                    onChange={(e) => {
                      setPassword(e.target.value);
                      if (error) setError('');
                    }}
                    placeholder="输入登录密码"
                    className="glass-control w-full rounded-xl pl-10 pr-11 py-2.5 text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                  />
                  <button
                    type="button"
                    onClick={() => setShowPassword((v) => !v)}
                    aria-label={showPassword ? '隐藏密码' : '显示密码'}
                    className="absolute right-2.5 top-1/2 z-10 -translate-y-1/2 rounded-lg p-1.5 text-slate-400 hover:text-slate-700 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-500"
                  >
                    {showPassword ? (
                      <EyeOff className="h-4 w-4" aria-hidden="true" />
                    ) : (
                      <Eye className="h-4 w-4" aria-hidden="true" />
                    )}
                  </button>
                </div>
              </div>

              {needsTotp && (
                <motion.div
                  initial={{ opacity: 0, y: -6 }}
                  animate={{ opacity: 1, y: 0 }}
                >
                  <label
                    htmlFor="login-totp"
                    className="block text-xs font-medium text-sky-700 mb-1.5"
                  >
                    两步验证动态口令 (6 位数字)
                  </label>
                  <div className="relative">
                    <Smartphone
                      className="pointer-events-none absolute left-3.5 top-1/2 z-10 h-4 w-4 -translate-y-1/2 text-sky-500"
                      aria-hidden="true"
                    />
                    <input
                      id="login-totp"
                      type="text"
                      inputMode="numeric"
                      autoComplete="one-time-code"
                      maxLength={6}
                      value={totpCode}
                      onChange={(e) =>
                        setTotpCode(e.target.value.replace(/\D/g, '').slice(0, 6))
                      }
                      placeholder="输入验证器 App 中的 6 位验证码"
                      className="glass-control w-full rounded-xl pl-10 pr-4 py-2.5 font-mono text-sm tracking-widest text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                    />
                  </div>
                </motion.div>
              )}

              <div className="flex items-center justify-between pt-1">
                <label className="inline-flex items-center gap-2 text-xs text-slate-600 cursor-pointer select-none">
                  <input
                    type="checkbox"
                    checked={rememberMe}
                    onChange={(e) => setRememberMe(e.target.checked)}
                    className="h-4 w-4 rounded border-slate-300 text-sky-600 focus:ring-sky-500"
                  />
                  <span>保持登录会话 (30 天)</span>
                </label>
              </div>

              <button
                type="submit"
                disabled={submitting}
                className="glass-cta w-full inline-flex items-center justify-center gap-2 rounded-full px-5 py-3 text-sm font-semibold text-white transition-all duration-150 disabled:opacity-50"
              >
                <span>{submitting ? '正在验证...' : '进入剧脉控制台'}</span>
                <ArrowRight className="h-4 w-4" aria-hidden="true" />
              </button>
            </form>
          ) : (
            <form onSubmit={handleSetupSubmit} className="space-y-3.5" noValidate>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                <div>
                  <label
                    htmlFor="setup-username"
                    className="block text-xs font-medium text-slate-700 mb-1"
                  >
                    管理员用户名
                  </label>
                  <div className="relative">
                    <User
                      className="pointer-events-none absolute left-3 top-1/2 z-10 h-4 w-4 -translate-y-1/2 text-slate-400"
                      aria-hidden="true"
                    />
                    <input
                      id="setup-username"
                      type="text"
                      autoComplete="username"
                      value={setupUsername}
                      onChange={(e) => {
                        setSetupUsername(e.target.value);
                        if (error) setError('');
                      }}
                      placeholder="如 admin"
                      className="glass-control w-full rounded-xl pl-9 pr-3 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                    />
                  </div>
                </div>
                <div>
                  <label
                    htmlFor="setup-displayname"
                    className="block text-xs font-medium text-slate-700 mb-1"
                  >
                    显示名称
                  </label>
                  <input
                    id="setup-displayname"
                    type="text"
                    value={setupDisplayName}
                    onChange={(e) => {
                      setSetupDisplayName(e.target.value);
                      if (error) setError('');
                    }}
                    placeholder="如 林深"
                    className="glass-control w-full rounded-xl px-3.5 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                  />
                </div>
              </div>

              <div>
                <label
                  htmlFor="setup-email"
                  className="block text-xs font-medium text-slate-700 mb-1"
                >
                  管理员电子邮箱
                </label>
                <div className="relative">
                  <Mail
                    className="pointer-events-none absolute left-3.5 top-1/2 z-10 h-4 w-4 -translate-y-1/2 text-slate-400"
                    aria-hidden="true"
                  />
                  <input
                    id="setup-email"
                    type="email"
                    autoComplete="email"
                    value={setupEmail}
                    onChange={(e) => {
                      setSetupEmail(e.target.value);
                      if (error) setError('');
                    }}
                    placeholder="admin@jumai.local"
                    className="glass-control w-full rounded-xl pl-10 pr-4 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                <div>
                  <label
                    htmlFor="setup-password"
                    className="block text-xs font-medium text-slate-700 mb-1"
                  >
                    设置登录密码
                  </label>
                  <div className="relative">
                    <Lock
                      className="pointer-events-none absolute left-3 top-1/2 z-10 h-4 w-4 -translate-y-1/2 text-slate-400"
                      aria-hidden="true"
                    />
                    <input
                      id="setup-password"
                      type={showSetupPassword ? 'text' : 'password'}
                      autoComplete="new-password"
                      value={setupPassword}
                      onChange={(e) => {
                        setSetupPassword(e.target.value);
                        if (error) setError('');
                      }}
                      placeholder="至少 6 位字符"
                      className="glass-control w-full rounded-xl pl-9 pr-9 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                    />
                    <button
                      type="button"
                      onClick={() => setShowSetupPassword((v) => !v)}
                      aria-label={
                        showSetupPassword ? '隐藏初始密码' : '显示初始密码'
                      }
                      className="absolute right-2 top-1/2 z-10 -translate-y-1/2 rounded-lg p-1 text-slate-400 hover:text-slate-700"
                    >
                      {showSetupPassword ? (
                        <EyeOff className="h-3.5 w-3.5" aria-hidden="true" />
                      ) : (
                        <Eye className="h-3.5 w-3.5" aria-hidden="true" />
                      )}
                    </button>
                  </div>
                </div>

                <div>
                  <label
                    htmlFor="setup-confirm"
                    className="block text-xs font-medium text-slate-700 mb-1"
                  >
                    确认密码
                  </label>
                  <input
                    id="setup-confirm"
                    type={showSetupPassword ? 'text' : 'password'}
                    autoComplete="new-password"
                    value={setupConfirm}
                    onChange={(e) => {
                      setSetupConfirm(e.target.value);
                      if (error) setError('');
                    }}
                    placeholder="再次输入密码"
                    className="glass-control w-full rounded-xl px-3.5 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                  />
                </div>
              </div>

              <label className="inline-flex items-center gap-2 text-xs text-slate-600 cursor-pointer select-none pt-0.5">
                <input
                  type="checkbox"
                  checked={rememberMe}
                  onChange={(e) => setRememberMe(e.target.checked)}
                  className="h-4 w-4 rounded border-slate-300 text-sky-600 focus:ring-sky-500"
                />
                <span>初始化完成后保持本地登录状态</span>
              </label>

              <button
                type="submit"
                disabled={submitting}
                className="glass-cta w-full inline-flex items-center justify-center gap-2 rounded-full px-5 py-3 text-sm font-semibold text-white transition-all duration-150 disabled:opacity-50"
              >
                <Check className="h-4 w-4" aria-hidden="true" />
                <span>{submitting ? '正在创建...' : '完成初始化并进入控制台'}</span>
              </button>
            </form>
          )}

          {!isInitialized && (
            <div className="mt-5 pt-4 border-t border-slate-900/10 flex items-center justify-between gap-3">
              <span className="inline-flex items-center gap-1.5 text-xs text-slate-500">
                <KeyRound
                  className="h-3.5 w-3.5 text-sky-600 shrink-0"
                  aria-hidden="true"
                />
                <span>快速测试</span>
              </span>
              <button
                type="button"
                onClick={fillInitialExample}
                className="glass-control rounded-full px-3.5 py-1.5 text-xs font-medium text-slate-700 hover:text-slate-900 transition-colors whitespace-nowrap"
              >
                填入示例管理员信息
              </button>
            </div>
          )}
        </section>
      </div>
    </motion.div>
  );
}
