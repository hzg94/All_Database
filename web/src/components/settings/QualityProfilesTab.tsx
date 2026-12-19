import { useState } from 'react';
import {
  Plus,
  Trash2,
} from 'lucide-react';
import { ALL_QUALITIES, type QualityProfile, type QualityTier } from '@/types';
import { useI18n } from '@/i18n/context';
import { GlassSelect } from '../GlassSelect';

interface QualityProfilesTabProps {
  qualityProfiles: QualityProfile[];
  isAdmin: boolean;
  onSaveProfile: (profile: Partial<QualityProfile> & { name: string }) => Promise<void>;
  onDeleteProfile: (id: string) => Promise<void>;
  onNotify: (message: string) => void;
}

export function QualityProfilesTab({
  qualityProfiles,
  isAdmin,
  onSaveProfile,
  onDeleteProfile,
  onNotify,
}: QualityProfilesTabProps) {
  const { tr, localizeText } = useI18n();
  const [newProfileName, setNewProfileName] = useState('');
  const [newProfileLang, setNewProfileLang] = useState('中英双语');
  const [newProfileCutoff, setNewProfileCutoff] =
    useState<QualityTier>('WEBDL-1080p');
  const [newAllowed, setNewAllowed] = useState<QualityTier[]>([
    'WEBDL-720p',
    'WEBDL-1080p',
    'Bluray-1080p',
  ]);

  const toggleNewAllowed = (q: QualityTier) => {
    setNewAllowed((prev) =>
      prev.includes(q)
        ? prev.length > 1
          ? prev.filter((x) => x !== q)
          : prev
        : [...prev, q]
    );
  };

  const toggleProfileQuality = (profile: QualityProfile, q: QualityTier) => {
    if (!isAdmin) return;
    const exists = profile.allowedQualities.includes(q);
    if (exists && profile.allowedQualities.length <= 1) {
      onNotify('至少需保留一项允许画质');
      return;
    }
    const nextQualities = exists
      ? profile.allowedQualities.filter((x) => x !== q)
      : [...profile.allowedQualities, q];
    onSaveProfile({ ...profile, allowedQualities: nextQualities });
  };

  const handleCreateProfile = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newProfileName.trim()) {
      onNotify('请输入画质配置名称');
      return;
    }
    const allowed = newAllowed.includes(newProfileCutoff)
      ? newAllowed
      : [...newAllowed, newProfileCutoff];
    await onSaveProfile({
      name: newProfileName.trim(),
      cutoff: newProfileCutoff,
      upgradeAllowed: true,
      allowedQualities: allowed,
      language: newProfileLang.trim() || '中英双语',
    });
    setNewProfileName('');
  };

  return (
            <div className="space-y-6">
              <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
                {qualityProfiles.map((profile) => (
                  <div
                    key={profile.id}
                    className="glass-panel flex flex-col justify-between rounded-2xl p-5 space-y-4"
                  >
                    <div>
                      <div className="flex items-start justify-between gap-2">
                        <div>
                          <h3 className="text-base font-semibold text-slate-900">
                            {localizeText(profile.name)}
                          </h3>
                          <p className="mt-0.5 text-xs text-slate-500">
                            {tr('阈值', 'Cutoff')}{' '}
                            <span className="font-mono text-sky-600 font-medium">
                              {profile.cutoff}
                            </span>{' '}
                            · {localizeText(profile.language)}
                          </p>
                        </div>
                        {isAdmin && qualityProfiles.length > 1 && (
                          <button
                            type="button"
                            onClick={() => onDeleteProfile(profile.id)}
                            title="删除该画质方案"
                            className="rounded-lg p-1.5 text-slate-400 hover:bg-rose-50 dark:hover:bg-rose-500/15 hover:text-rose-600 transition-colors"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        )}
                      </div>

                      <div className="mt-3.5">
                        <p className="text-[11px] text-slate-500 mb-1.5">
                          允许抓取的画质层级（点击切换）：
                        </p>
                        <div className="flex flex-wrap gap-1.5">
                          {ALL_QUALITIES.map((q) => {
                            const active = profile.allowedQualities.includes(q);
                            return (
                              <button
                                key={q}
                                type="button"
                                disabled={!isAdmin}
                                onClick={() => toggleProfileQuality(profile, q)}
                                className={`rounded-lg px-2 py-0.5 font-mono text-[11px] border transition-colors ${
                                  active
                                    ? 'border-sky-500/30 bg-sky-500/10 text-sky-800 font-medium'
                                    : 'border-slate-900/10 bg-white/50 dark:bg-white/[0.04] text-slate-400 hover:text-slate-700'
                                }`}
                              >
                                {q}
                              </button>
                            );
                          })}
                        </div>
                      </div>
                    </div>

                    <div className="border-t border-slate-900/10 pt-3.5 flex items-center justify-between gap-2 text-xs">
                      <label className="inline-flex items-center gap-2 text-slate-700 cursor-pointer">
                        <input
                          type="checkbox"
                          disabled={!isAdmin}
                          checked={profile.upgradeAllowed}
                          onChange={() =>
                            onSaveProfile({
                              ...profile,
                              upgradeAllowed: !profile.upgradeAllowed,
                            })
                          }
                          className="h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                        />
                        允许洗版升级
                      </label>

                      <GlassSelect
                        ariaLabel={`${profile.name} 画质阈值`}
                        value={profile.cutoff}
                        onChange={(val) => {
                          if (!isAdmin) return;
                          const nextCutoff = val as QualityTier;
                          const nextAllowed = profile.allowedQualities.includes(
                            nextCutoff
                          )
                            ? profile.allowedQualities
                            : [...profile.allowedQualities, nextCutoff];
                          onSaveProfile({
                            ...profile,
                            cutoff: nextCutoff,
                            allowedQualities: nextAllowed,
                          });
                        }}
                        size="sm"
                        mono
                        align="right"
                        className="min-w-[132px]"
                        options={ALL_QUALITIES.map((q) => ({
                          value: q,
                          label: q,
                        }))}
                      />
                    </div>
                  </div>
                ))}
              </div>

              {isAdmin && (
                <form
                  onSubmit={handleCreateProfile}
                  className="glass-panel rounded-2xl p-5 space-y-4"
                >
                  <h3 className="text-sm font-semibold text-slate-900">
                    新建画质配置方案
                  </h3>
                  <div className="grid grid-cols-1 sm:grid-cols-4 gap-4 items-end">
                    <label className="block text-xs">
                      <span className="text-slate-600">配置名称</span>
                      <input
                        type="text"
                        value={newProfileName}
                        onChange={(e) => setNewProfileName(e.target.value)}
                        placeholder="例如：杜比视界 4K 优先"
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 text-sm text-slate-900"
                      />
                    </label>
                    <label className="block text-xs">
                      <span className="text-slate-600">偏好语言</span>
                      <input
                        type="text"
                        value={newProfileLang}
                        onChange={(e) => setNewProfileLang(e.target.value)}
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 text-sm text-slate-900"
                      />
                    </label>
                    <div className="block text-xs">
                      <span className="text-slate-600">
                        升级停止阈值（Cutoff）
                      </span>
                      <div className="mt-1.5">
                        <GlassSelect
                          value={newProfileCutoff}
                          onChange={(val) =>
                            setNewProfileCutoff(val as QualityTier)
                          }
                          mono
                          className="w-full"
                          options={ALL_QUALITIES.map((q) => ({
                            value: q,
                            label: q,
                          }))}
                        />
                      </div>
                    </div>
                    <button
                      type="submit"
                      className="glass-cta inline-flex items-center justify-center gap-1.5 rounded-full px-4 py-2.5 text-xs font-semibold text-white whitespace-nowrap"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      创建画质方案
                    </button>
                  </div>
                  <div className="flex flex-wrap items-center gap-2 pt-1 text-xs">
                    <span className="text-slate-500">初始允许画质：</span>
                    {ALL_QUALITIES.map((q) => {
                      const checked = newAllowed.includes(q);
                      return (
                        <button
                          key={q}
                          type="button"
                          onClick={() => toggleNewAllowed(q)}
                          className={`rounded-lg px-2.5 py-1 font-mono text-xs border transition-colors ${
                            checked
                              ? 'border-sky-500/35 bg-sky-500/10 text-sky-800 font-medium'
                              : 'border-slate-900/10 bg-white/50 dark:bg-white/[0.04] text-slate-500'
                          }`}
                        >
                          {q}
                        </button>
                      );
                    })}
                  </div>
                </form>
              )}
            </div>
  );
}
