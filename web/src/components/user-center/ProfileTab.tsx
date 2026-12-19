import { useEffect, useState } from 'react';
import {
  Save,
} from 'lucide-react';
import { api } from '@/api/client';
import type { QualityProfile, UserProfile } from '@/types';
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
import { GlassSelect } from '../GlassSelect';

interface ProfileTabProps {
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
  onNotify: (message: string) => void;
}

export function ProfileTab({
  user,
  qualityProfiles,
  workspaceStats,
  onUserUpdated,
  onNotify,
}: ProfileTabProps) {
  const { tr, localizeText, setLocale, getTimezoneOptions } = useI18n();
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
    setDisplayName(user.displayName);
    setEmail(user.email);
  }, [user.displayName, user.email]);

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

  const qualityOptions = qualityProfiles.map((p) => ({
    value: p.id,
    label: `${localizeText(p.name)} (${tr('目标', 'Cutoff')} ${p.cutoff})`,
  }));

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


  return (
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
  );
}
