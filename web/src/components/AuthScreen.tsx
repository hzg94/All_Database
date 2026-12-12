import { useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  ArrowRight,
  Check,
  Eye,
  EyeOff,
  Lock,
  Mail,
  ShieldCheck,
  Smartphone,
  User,
} from 'lucide-react';
import type { SetupOwnerPayload } from '@/types';
import { useI18n } from '@/i18n/context';
import { ThemeSwitcher } from './ThemeSwitcher';
import { LanguageSwitcher } from './LanguageSwitcher';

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
  const { tr, localizeText } = useI18n();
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
          setError(
            tr(
              '该账号已开启 TOTP 两步验证，请输入 6 位动态口令',
              'Two-factor authentication is enabled; enter your 6-digit TOTP code'
            )
          );
        } else {
          setError(
            res.error ??
              tr('登录失败，请检查账号和密码。', 'Sign-in failed; check username and password.')
          );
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
        setError(
          res.error ??
            tr('初始化失败，请检查表单信息。', 'Setup failed; please verify form fields.')
        );
      } else {
        setError('');
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="relative z-10 min-h-screen min-h-[100dvh] w-full flex flex-col items-center px-4 pt-[max(1rem,env(safe-area-inset-top))] pb-[max(2rem,env(safe-area-inset-bottom))] sm:px-8 sm:py-10"
    >
      <div className="w-full max-w-[460px] flex items-center justify-end gap-2 mb-4 md:mb-0 md:w-auto md:max-w-none md:fixed md:top-5 md:right-5 z-30">
        <LanguageSwitcher />
        <ThemeSwitcher />
      </div>

      <motion.div
        key={isInitialized ? 'auth-login-screen' : 'auth-setup-screen'}
        initial={{ y: 12 }}
        animate={{ y: 0 }}
        exit={{ opacity: 0, y: -10, scale: 0.99 }}
        transition={{ type: 'spring', stiffness: 320, damping: 30, mass: 0.9 }}
        className="my-auto w-full max-w-[460px] space-y-5 sm:space-y-6"
      >
        <div className="text-center space-y-1.5">
          <h1 className="text-2xl font-bold tracking-tight text-slate-900">
            {tr('剧脉', 'Jumai', '劇脈')}
          </h1>
          <p className="text-xs text-slate-500">
            {tr(
              '剧集自动化管理平台 · Go + React 全栈引擎',
              'Personal TV Library & Automation Platform · Go + React'
            )}
          </p>
        </div>

        <section className="glass-modal rounded-3xl p-6 sm:p-8">
          <div className="mb-6 pb-4 border-b border-slate-900/8">
            <h2 className="text-base font-bold tracking-tight text-slate-900 flex items-center gap-2">
              {isInitialized ? (
                <>
                  <Lock className="h-4 w-4 text-sky-600" aria-hidden="true" />
                  <span>{tr('控制台登录', 'Console Sign In')}</span>
                </>
              ) : (
                <>
                  <ShieldCheck
                    className="h-4 w-4 text-sky-600"
                    aria-hidden="true"
                  />
                  <span>
                    {tr(
                      '首次初始化 · 创建系统管理员',
                      'Initial Setup · Create Administrator'
                    )}
                  </span>
                </>
              )}
            </h2>
            <p className="mt-1 text-xs text-slate-500">
              {isInitialized
                ? tr(
                    '私人实例已关闭公开注册，请使用管理员或受邀成员账号登录',
                    'Public sign-up is disabled; sign in with an admin or invited member account'
                  )
                : tr(
                    '仅首次访问可创建管理员账号，凭据将通过 PBKDF2 安全持久化至 SQLite',
                    'One-time owner setup; credentials are hashed with PBKDF2 and stored in SQLite'
                  )}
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
                {localizeText(error)}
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
                  {tr('用户名或电子邮箱', 'Username or Email')}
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
                    placeholder={tr('输入用户名或电子邮箱', 'Enter username or email')}
                    className="glass-control w-full rounded-xl pl-10 pr-4 py-2.5 text-base sm:text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                  />
                </div>
              </div>

              <div>
                <label
                  htmlFor="login-password"
                  className="block text-xs font-medium text-slate-700 mb-1.5"
                >
                  {tr('登录密码', 'Password')}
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
                    placeholder={tr('输入登录密码', 'Enter password')}
                    className="glass-control w-full rounded-xl pl-10 pr-11 py-2.5 text-base sm:text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                  />
                  <button
                    type="button"
                    onClick={() => setShowPassword((v) => !v)}
                    aria-label={
                      showPassword
                        ? tr('隐藏密码', 'Hide password')
                        : tr('显示密码', 'Show password')
                    }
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
                    {tr('两步验证动态口令 (6 位数字)', '2FA TOTP Code (6 digits)')}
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
                      placeholder={tr(
                        '输入验证器 App 中的 6 位验证码',
                        '6-digit authenticator code'
                      )}
                      className="glass-control w-full rounded-xl pl-10 pr-4 py-2.5 font-mono text-base sm:text-sm tracking-widest text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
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
                  <span>{tr('保持登录会话 (30 天)', 'Keep me signed in (30 days)')}</span>
                </label>
              </div>

              <button
                type="submit"
                disabled={submitting}
                className="glass-cta w-full inline-flex items-center justify-center gap-2 rounded-full px-5 py-3 text-sm font-semibold text-white transition-all duration-150 disabled:opacity-50"
              >
                <span>
                  {submitting
                    ? tr('正在验证...', 'Verifying...')
                    : tr('进入剧脉控制台', 'Sign In to Jumai')}
                </span>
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
                    {tr('管理员用户名', 'Admin Username')}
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
                      placeholder={tr('如 admin', 'e.g. admin')}
                      className="glass-control w-full rounded-xl pl-9 pr-3 py-2 text-base sm:text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                    />
                  </div>
                </div>
                <div>
                  <label
                    htmlFor="setup-displayname"
                    className="block text-xs font-medium text-slate-700 mb-1"
                  >
                    {tr('显示名称', 'Display Name')}
                  </label>
                  <input
                    id="setup-displayname"
                    type="text"
                    value={setupDisplayName}
                    onChange={(e) => {
                      setSetupDisplayName(e.target.value);
                      if (error) setError('');
                    }}
                    placeholder={tr('如 林深', 'e.g. Alex')}
                    className="glass-control w-full rounded-xl px-3.5 py-2 text-base sm:text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                  />
                </div>
              </div>

              <div>
                <label
                  htmlFor="setup-email"
                  className="block text-xs font-medium text-slate-700 mb-1"
                >
                  {tr('管理员电子邮箱', 'Admin Email')}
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
                    className="glass-control w-full rounded-xl pl-10 pr-4 py-2 text-base sm:text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                <div>
                  <label
                    htmlFor="setup-password"
                    className="block text-xs font-medium text-slate-700 mb-1"
                  >
                    {tr('设置登录密码', 'Password')}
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
                      placeholder={tr('至少 6 位字符', 'Min 6 characters')}
                      className="glass-control w-full rounded-xl pl-9 pr-9 py-2 text-base sm:text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                    />
                    <button
                      type="button"
                      onClick={() => setShowSetupPassword((v) => !v)}
                      aria-label={
                        showSetupPassword
                          ? tr('隐藏初始密码', 'Hide password')
                          : tr('显示初始密码', 'Show password')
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
                    {tr('确认密码', 'Confirm Password')}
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
                    placeholder={tr('再次输入密码', 'Re-enter password')}
                    className="glass-control w-full rounded-xl px-3.5 py-2 text-base sm:text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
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
                <span>
                  {tr(
                    '初始化完成后保持本地登录状态',
                    'Keep me signed in after setup'
                  )}
                </span>
              </label>

              <button
                type="submit"
                disabled={submitting}
                className="glass-cta w-full inline-flex items-center justify-center gap-2 rounded-full px-5 py-3 text-sm font-semibold text-white transition-all duration-150 disabled:opacity-50"
              >
                <Check className="h-4 w-4" aria-hidden="true" />
                <span>
                  {submitting
                    ? tr('正在创建...', 'Creating...')
                    : tr('完成初始化并进入控制台', 'Complete Setup & Enter Console')}
                </span>
              </button>
            </form>
          )}
        </section>
      </motion.div>
    </div>
  );
}
