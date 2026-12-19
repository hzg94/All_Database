import {
  Check,
  Monitor,
  Moon,
  RotateCcw,
  Sun,
} from 'lucide-react';
import type { ThemeMode } from '@/types';
import { ACCENT_THEMES, useTheme } from '@/hooks/useTheme';
import { useI18n } from '@/i18n/context';

interface AppearanceTabProps {
  onNotify: (message: string) => void;
}

export function AppearanceTab({ onNotify }: AppearanceTabProps) {
  const { mode, isDark, accent, setMode, setAccent, resetTheme } = useTheme();
  const { tr } = useI18n();

  return (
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
  );
}
