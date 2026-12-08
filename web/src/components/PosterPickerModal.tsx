import { useRef, useState } from 'react';
import { motion } from 'motion/react';
import {
  Check,
  Loader2,
  RotateCcw,
  Star,
  Upload,
  X,
} from 'lucide-react';
import type { Series } from '@/types';
import { BUILTIN_POSTERS, SeriesPoster } from './SeriesPoster';

interface PosterPickerModalProps {
  series: Series;
  onClose: () => void;
  onUploadFile: (seriesId: string, file: File) => Promise<void>;
  onFetchRemoteUrl: (seriesId: string, url: string) => Promise<void>;
  onApplyPreset: (
    seriesId: string,
    updates: {
      posterUrl: string;
      posterKey?: string;
      accentHue?: string;
    }
  ) => Promise<void>;
}

const ACCENT_SWATCHES = [
  { label: '深空蓝', hue: '#0EA5E9' },
  { label: '星云靛', hue: '#6366F1' },
  { label: '极光紫', hue: '#8B5CF6' },
  { label: '翡翠绿', hue: '#10B981' },
  { label: '流金琥珀', hue: '#D97706' },
  { label: '绯红霓虹', hue: '#F43F5E' },
];

export function PosterPickerModal({
  series,
  onClose,
  onUploadFile,
  onFetchRemoteUrl,
  onApplyPreset,
}: PosterPickerModalProps) {
  const [tab, setTab] = useState<'upload' | 'url' | 'gallery'>('upload');
  const [remoteUrl, setRemoteUrl] = useState(
    series.posterUrl?.startsWith('http') ? series.posterUrl : ''
  );
  const [cacheToLocal, setCacheToLocal] = useState(true);
  const [selectedKey, setSelectedKey] = useState(series.posterKey || 'deep-orbit');
  const [selectedHue, setSelectedHue] = useState(series.accentHue || '#0EA5E9');
  const [previewUrl, setPreviewUrl] = useState(series.posterUrl || '');
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [dragging, setDragging] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const handleFileChosen = (file: File | undefined) => {
    if (!file) return;
    if (!file.type.startsWith('image/')) {
      setErrorMsg('请选择 JPG、PNG、WebP、AVIF 或 GIF 格式的图片文件');
      return;
    }
    if (file.size > 10 * 1024 * 1024) {
      setErrorMsg('单张海报图片不能超过 10 MB');
      return;
    }
    setErrorMsg('');
    setSelectedFile(file);
    const objectUrl = URL.createObjectURL(file);
    setPreviewUrl(objectUrl);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg('');
    setSubmitting(true);
    try {
      if (tab === 'upload') {
        if (!selectedFile) {
          setErrorMsg('请先点击或拖拽选择一张本地海报图片');
          setSubmitting(false);
          return;
        }
        await onUploadFile(series.id, selectedFile);
      } else if (tab === 'url') {
        const clean = remoteUrl.trim();
        if (!clean) {
          setErrorMsg('请输入有效的海报图片链接 (http:// 或 https://)');
          setSubmitting(false);
          return;
        }
        if (cacheToLocal && /^https?:\/\//i.test(clean)) {
          await onFetchRemoteUrl(series.id, clean);
        } else {
          await onApplyPreset(series.id, { posterUrl: clean });
        }
      } else {
        await onApplyPreset(series.id, {
          posterUrl: '',
          posterKey: selectedKey,
          accentHue: selectedHue,
        });
      }
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '更换海报失败');
    } finally {
      setSubmitting(false);
    }
  };

  const handleResetDefault = async () => {
    setErrorMsg('');
    setSubmitting(true);
    try {
      await onApplyPreset(series.id, {
        posterUrl: '',
        posterKey: series.posterKey === 'typography' ? 'deep-orbit' : series.posterKey,
      });
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '重置海报失败');
    } finally {
      setSubmitting(false);
    }
  };

  const activePreviewUrl =
    tab === 'upload'
      ? previewUrl
      : tab === 'url'
        ? remoteUrl.trim() || series.posterUrl || ''
        : '';

  const activePreviewKey =
    tab === 'gallery' ? selectedKey : series.posterKey;

  const displayRating = series.doubanRating || series.rating || 0;

  return (
    <motion.div
      className="fixed inset-0 z-50 flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="poster-picker-title"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.18 }}
    >
      <motion.button
        type="button"
        aria-label="关闭更换海报弹窗"
        onClick={onClose}
        className="glass-backdrop fixed inset-0"
      />

      <motion.div
        initial={{ opacity: 0, y: 24, scale: 0.96 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 16, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 400, damping: 32, mass: 0.85 }}
        className="glass-modal relative z-10 flex max-h-[88vh] w-full max-w-3xl flex-col overflow-hidden rounded-2xl"
      >
        <div className="flex items-center justify-between border-b border-slate-900/10 px-6 py-4">
          <div className="min-w-0">
            <h2
              id="poster-picker-title"
              className="text-base font-semibold text-slate-900 truncate"
            >
              更换海报 · 《{series.title}》
            </h2>
            <p className="text-xs text-slate-500">
              支持本地高清海报上传、豆瓣/TMDB 防盗链拉取缓存或内置海报切换
            </p>
          </div>

          <button
            type="button"
            onClick={onClose}
            aria-label="关闭弹窗"
            className="rounded-xl p-2 text-slate-500 hover:bg-slate-900/[0.06] hover:text-slate-900 transition-colors"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSave} className="flex flex-1 flex-col overflow-hidden">
          <div className="grid grid-cols-1 md:grid-cols-12 flex-1 overflow-y-auto divide-y md:divide-y-0 md:divide-x divide-slate-900/10">
            {/* Left Live 2:3 Poster Wall Tile Preview */}
            <div className="md:col-span-5 p-6 flex flex-col items-center justify-center bg-slate-900/[0.02]">
              <p className="mb-3 text-[11px] font-medium uppercase tracking-wider text-slate-500">
                海报墙实时预览 (2:3)
              </p>
              <div className="group relative w-48 sm:w-52 aspect-[2/3] overflow-hidden rounded-2xl shadow-[0_20px_44px_-12px_rgba(15,23,42,0.35)] ring-1 ring-slate-900/10 dark:ring-white/15">
                <SeriesPoster
                  posterKey={activePreviewKey}
                  posterUrl={activePreviewUrl}
                  title={series.title}
                  originalTitle={series.originalTitle}
                  year={series.year}
                  network={series.network}
                  accentHue={selectedHue}
                  showFallbackCaption={false}
                  priority
                  className="h-full w-full"
                />
                <div className="pointer-events-none absolute inset-0 bg-gradient-to-t from-slate-950/92 via-slate-950/28 to-transparent" />

                {displayRating > 0 && (
                  <div className="absolute left-2.5 top-2.5 inline-flex items-center gap-1 rounded-lg border border-white/15 bg-slate-950/65 px-2 py-0.5 text-[11px] font-semibold text-amber-300 backdrop-blur-md">
                    <Star className="h-3 w-3 fill-amber-400 text-amber-400" />
                    <span className="font-mono tabular-nums">
                      {displayRating.toFixed(1)}
                    </span>
                  </div>
                )}

                <div className="pointer-events-none absolute inset-x-0 bottom-0 p-3.5">
                  <p className="text-sm font-bold text-white line-clamp-1 drop-shadow-sm">
                    {series.title}
                  </p>
                  <p className="mt-0.5 text-[11px] text-white/75 truncate">
                    {series.year} · {series.network}
                  </p>
                </div>
              </div>
            </div>

            {/* Right Configuration Tabs */}
            <div className="md:col-span-7 p-6 space-y-4">
              <div className="glass-control inline-flex w-full items-center rounded-xl p-1 text-xs">
                <button
                  type="button"
                  onClick={() => {
                    setTab('upload');
                    setErrorMsg('');
                  }}
                  className={`flex-1 inline-flex items-center justify-center rounded-lg px-3 py-1.5 font-medium transition-colors ${
                    tab === 'upload'
                      ? 'glass-active-pill text-sky-700 font-semibold'
                      : 'text-slate-600 hover:text-slate-900'
                  }`}
                >
                  本地上传
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setTab('url');
                    setErrorMsg('');
                  }}
                  className={`flex-1 inline-flex items-center justify-center rounded-lg px-3 py-1.5 font-medium transition-colors ${
                    tab === 'url'
                      ? 'glass-active-pill text-sky-700 font-semibold'
                      : 'text-slate-600 hover:text-slate-900'
                  }`}
                >
                  网络链接
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setTab('gallery');
                    setErrorMsg('');
                  }}
                  className={`flex-1 inline-flex items-center justify-center rounded-lg px-3 py-1.5 font-medium transition-colors ${
                    tab === 'gallery'
                      ? 'glass-active-pill text-sky-700 font-semibold'
                      : 'text-slate-600 hover:text-slate-900'
                  }`}
                >
                  内置画廊
                </button>
              </div>

              {tab === 'upload' && (
                <div className="space-y-3">
                  <input
                    ref={fileInputRef}
                    type="file"
                    accept="image/jpeg,image/png,image/webp,image/avif,image/gif"
                    onChange={(e) => handleFileChosen(e.target.files?.[0])}
                    className="hidden"
                  />
                  <div
                    onDragOver={(e) => {
                      e.preventDefault();
                      setDragging(true);
                    }}
                    onDragLeave={() => setDragging(false)}
                    onDrop={(e) => {
                      e.preventDefault();
                      setDragging(false);
                      handleFileChosen(e.dataTransfer.files?.[0]);
                    }}
                    onClick={() => fileInputRef.current?.click()}
                    className={`cursor-pointer rounded-2xl border-2 border-dashed p-8 text-center transition-all ${
                      dragging
                        ? 'border-sky-500 bg-sky-500/10'
                        : 'border-slate-900/15 dark:border-white/15 hover:border-sky-500/50 hover:bg-slate-900/[0.02]'
                    }`}
                  >
                    <div className="mx-auto flex h-11 w-11 items-center justify-center rounded-2xl bg-sky-500/12 text-sky-600">
                      <Upload className="h-5 w-5" />
                    </div>
                    <p className="mt-3 text-sm font-medium text-slate-900">
                      {selectedFile
                        ? `已选择：${selectedFile.name}`
                        : '点击选择或拖拽竖版海报图片至此'}
                    </p>
                    <p className="mt-1 text-xs text-slate-500">
                      推荐 2:3 比例（如 1000×1500），支持 JPG / PNG / WebP / AVIF，最大 10 MB
                    </p>
                  </div>
                </div>
              )}

              {tab === 'url' && (
                <div className="space-y-3.5">
                  <label className="block text-xs">
                    <span className="font-medium text-slate-700">
                      远程海报图片 URL
                    </span>
                    <input
                      type="url"
                      value={remoteUrl}
                      onChange={(e) => setRemoteUrl(e.target.value)}
                      placeholder="https://image.tmdb.org/t/p/w500/... 或豆瓣海报地址"
                      className="glass-control mt-1.5 w-full rounded-xl px-3.5 py-2.5 text-xs font-mono text-slate-900 placeholder:text-slate-400 focus:border-sky-500/70 focus:outline-none focus:ring-2 focus:ring-sky-500/20"
                    />
                  </label>

                  <label className="flex items-start gap-2.5 rounded-xl border border-slate-900/10 bg-slate-900/[0.02] p-3 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={cacheToLocal}
                      onChange={(e) => setCacheToLocal(e.target.checked)}
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 accent-sky-600"
                    />
                    <span>
                      <strong className="font-semibold text-slate-900">
                        服务端抓取并持久化到本地海报库
                      </strong>
                      <span className="mt-0.5 block text-slate-500">
                        由 Go 服务端自动附带防盗链请求头下载至 `/posters/`，避免豆瓣或外链失效导致海报墙破图。
                      </span>
                    </span>
                  </label>
                </div>
              )}

              {tab === 'gallery' && (
                <div className="space-y-4">
                  <div>
                    <p className="text-xs font-medium text-slate-700 mb-2">
                      精选高清视觉海报
                    </p>
                    <div className="grid grid-cols-3 sm:grid-cols-4 gap-2.5">
                      {BUILTIN_POSTERS.map((preset) => {
                        const active = selectedKey === preset.key;
                        return (
                          <button
                            key={preset.key}
                            type="button"
                            onClick={() => {
                              setSelectedKey(preset.key);
                              setSelectedHue(preset.hue);
                            }}
                            className={`group relative aspect-[2/3] overflow-hidden rounded-xl border text-left transition-all ${
                              active
                                ? 'ring-2 ring-sky-500 border-sky-500'
                                : 'border-slate-900/10 opacity-85 hover:opacity-100'
                            }`}
                          >
                            <img
                              src={preset.url}
                              alt={preset.label}
                              className="h-full w-full object-cover"
                            />
                            <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-slate-950/90 to-transparent p-1.5">
                              <p className="text-[10px] font-medium text-white truncate">
                                {preset.label}
                              </p>
                            </div>
                            {active && (
                              <span className="absolute right-1.5 top-1.5 flex h-5 w-5 items-center justify-center rounded-full bg-sky-500 text-white shadow">
                                <Check className="h-3 w-3" />
                              </span>
                            )}
                          </button>
                        );
                      })}

                      {/* Minimal Typographic Cover Option */}
                      <button
                        type="button"
                        onClick={() => setSelectedKey('typography')}
                        className={`relative aspect-[2/3] overflow-hidden rounded-xl border p-2 text-left transition-all flex flex-col justify-between bg-[#0c1324] ${
                          selectedKey === 'typography'
                            ? 'ring-2 ring-sky-500 border-sky-500'
                            : 'border-slate-900/10 opacity-85 hover:opacity-100'
                        }`}
                        style={{
                          backgroundImage: `radial-gradient(circle at 80% 20%, ${selectedHue}55 0%, transparent 65%)`,
                        }}
                      >
                        <span className="font-mono text-[9px] text-white/50">
                          MINIMAL
                        </span>
                        <span className="text-xs font-bold text-white">
                          极简光影字标
                        </span>
                        {selectedKey === 'typography' && (
                          <span className="absolute right-1.5 top-1.5 flex h-5 w-5 items-center justify-center rounded-full bg-sky-500 text-white shadow">
                            <Check className="h-3 w-3" />
                          </span>
                        )}
                      </button>
                    </div>
                  </div>

                  <div>
                    <p className="text-xs font-medium text-slate-700 mb-2">
                      海报光晕主题色
                    </p>
                    <div className="flex flex-wrap items-center gap-2">
                      {ACCENT_SWATCHES.map((sw) => {
                        const active =
                          selectedHue.toLowerCase() === sw.hue.toLowerCase();
                        return (
                          <button
                            key={sw.hue}
                            type="button"
                            onClick={() => setSelectedHue(sw.hue)}
                            className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs transition-all ${
                              active
                                ? 'glass-nav-active text-slate-900 font-semibold'
                                : 'glass-control text-slate-600 hover:text-slate-900'
                            }`}
                          >
                            <span
                              className="h-2.5 w-2.5 rounded-full"
                              style={{ backgroundColor: sw.hue }}
                            />
                            {sw.label}
                          </button>
                        );
                      })}
                    </div>
                  </div>
                </div>
              )}

              {errorMsg && (
                <p
                  role="alert"
                  className="rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-300"
                >
                  {errorMsg}
                </p>
              )}
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-900/10 bg-slate-900/[0.02] px-6 py-4">
            {series.posterUrl ? (
              <button
                type="button"
                disabled={submitting}
                onClick={handleResetDefault}
                className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-500 hover:text-slate-900 transition-colors"
              >
                <RotateCcw className="h-3.5 w-3.5" />
                恢复默认内置海报
              </button>
            ) : (
              <span className="text-xs text-slate-500">
                修改后将实时同步至海报墙与 SQLite3 数据库
              </span>
            )}

            <div className="flex items-center gap-2.5">
              <button
                type="button"
                onClick={onClose}
                className="glass-control rounded-full px-4 py-2 text-xs font-medium text-slate-700 hover:bg-white dark:hover:bg-white/[0.08]"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={submitting}
                className="glass-cta inline-flex items-center gap-1.5 rounded-full px-4 py-2 text-xs font-semibold text-white disabled:opacity-50"
              >
                {submitting ? (
                  <>
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    正在保存海报...
                  </>
                ) : (
                  <>
                    <Check className="h-3.5 w-3.5" />
                    应用到海报墙
                  </>
                )}
              </button>
            </div>
          </div>
        </form>
      </motion.div>
    </motion.div>
  );
}
