import { useEffect, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  FolderMinus,
  FolderOpen,
  FolderPlus,
  FolderSearch,
  FolderSync,
  Save,
  Trash2,
} from 'lucide-react';
import type { MediaNamingConfig, RootFolder } from '@/types';
import {
  DEFAULT_EPISODE_FORMAT,
  DEFAULT_MANGA_CHAPTER_FORMAT,
  DEFAULT_MANGA_FOLDER_FORMAT,
  DEFAULT_MOVIE_FILE_FORMAT,
  DEFAULT_MOVIE_FOLDER_FORMAT,
  DEFAULT_SERIES_FOLDER_FORMAT,
  formatEpisodeFilename,
  formatSeasonFolder,
  formatSeriesFolder,
} from '@/lib/helpers';
import { useI18n } from '@/i18n/context';

interface NamingAndStorageTabProps {
  naming: MediaNamingConfig;
  rootFolders: RootFolder[];
  isAdmin: boolean;
  canEdit: boolean;
  onSaveNaming: (naming: MediaNamingConfig) => Promise<void>;
  onOpenAddRootFolder: () => void;
  onOpenFileManager?: (initialPath?: string) => void;
  onDeleteRootFolder: (id: string) => Promise<void>;
  onOpenGlobalRenamePreview?: () => void;
  onOpenFolderCleanup?: (paths?: string[]) => void;
  onOpenAIScan?: (paths?: string[]) => void;
}

export function NamingAndStorageTab({
  naming,
  rootFolders,
  isAdmin,
  canEdit,
  onSaveNaming,
  onOpenAddRootFolder,
  onOpenFileManager,
  onDeleteRootFolder,
  onOpenGlobalRenamePreview,
  onOpenFolderCleanup,
  onOpenAIScan,
}: NamingAndStorageTabProps) {
  const { tr } = useI18n();
  const [namingDraft, setNamingDraft] = useState<MediaNamingConfig>(naming);
  const [activeNamingField, setActiveNamingField] = useState<
    | 'seriesFolderFormat'
    | 'seasonFolderFormat'
    | 'movieFolderFormat'
    | 'movieFileFormat'
    | 'mangaFolderFormat'
    | 'mangaChapterFormat'
    | 'standardEpisodeFormat'
    | 'animeEpisodeFormat'
    | 'dailyEpisodeFormat'
  >('standardEpisodeFormat');

  useEffect(() => {
    setNamingDraft(naming);
  }, [naming]);

  const insertNamingToken = (token: string) => {
    if (!isAdmin) return;
    setNamingDraft((prev) => {
      const cur = (prev[activeNamingField] as string | undefined) ?? '';
      const sep =
        cur.length > 0 && !cur.endsWith(' ') && !cur.endsWith('/') && !cur.endsWith('[') && !cur.endsWith('(')
          ? ' '
          : '';
      return {
        ...prev,
        [activeNamingField]: `${cur}${sep}${token}`,
      };
    });
  };

  const seriesFolderPreview = formatSeriesFolder(
    namingDraft.seriesFolderFormat,
    {
      title: '深空:轨道',
      originalTitle: 'Deep Orbit',
      year: 2025,
      tmdbId: 139024,
      imdbId: 'tt2948102',
    },
    namingDraft.replaceIllegalCharacters
  );

  const seasonFolderPreview = formatSeasonFolder(
    namingDraft.seasonFolderFormat,
    2,
    namingDraft.replaceIllegalCharacters
  );

  const standardPreview = formatEpisodeFilename(
    namingDraft.standardEpisodeFormat,
    {
      seriesTitle: '深空:轨道',
      originalTitle: 'Deep Orbit',
      year: 2025,
      tmdbId: 139024,
      imdbId: 'tt2948102',
      seasonNumber: 2,
      episodeNumber: 3,
      episodeTitle: '远日点/盲区',
      quality: 'WEBDL-2160p',
      releaseGroup: 'FLUX',
    },
    namingDraft.replaceIllegalCharacters
  );

  const animePreview = formatEpisodeFilename(
    namingDraft.animeEpisodeFormat,
    {
      seriesTitle: '苍穹回响',
      originalTitle: 'Echoes of Firmament',
      year: 2026,
      tmdbId: 205412,
      seasonNumber: 1,
      episodeNumber: 4,
      episodeTitle: '积雨云之上',
      quality: 'Bluray-1080p',
      releaseGroup: 'VCB-Studio',
    },
    namingDraft.replaceIllegalCharacters
  );

  const dailyPreview = formatEpisodeFilename(
    namingDraft.dailyEpisodeFormat || DEFAULT_EPISODE_FORMAT,
    {
      seriesTitle: '寰宇晚间观察',
      year: 2026,
      seasonNumber: 1,
      episodeNumber: 12,
      episodeTitle: '年末科技特辑',
      airDate: '2026-12-08',
      quality: 'WEBDL-1080p',
      releaseGroup: 'WEB',
    },
    namingDraft.replaceIllegalCharacters
  );

  const movieFolderPreview = formatSeriesFolder(
    namingDraft.movieFolderFormat || DEFAULT_MOVIE_FOLDER_FORMAT,
    {
      title: '沙丘2',
      originalTitle: 'Dune Part Two',
      year: 2024,
      tmdbId: 693134,
      imdbId: 'tt15239678',
    },
    namingDraft.replaceIllegalCharacters
  );

  const movieFilePreview = formatEpisodeFilename(
    namingDraft.movieFileFormat || DEFAULT_MOVIE_FILE_FORMAT,
    {
      seriesTitle: '沙丘2',
      originalTitle: 'Dune Part Two',
      year: 2024,
      tmdbId: 693134,
      imdbId: 'tt15239678',
      seasonNumber: 1,
      episodeNumber: 1,
      episodeTitle: '沙丘2 (正片)',
      quality: 'Remux-2160p',
      releaseGroup: 'Framestor',
    },
    namingDraft.replaceIllegalCharacters,
    '.mkv'
  );

  const mangaFolderPreview = formatSeriesFolder(
    namingDraft.mangaFolderFormat || DEFAULT_MANGA_FOLDER_FORMAT,
    {
      title: '迷宫饭',
      originalTitle: 'ダンジョン飯',
      year: 2014,
      authors: ['九井谅子'],
      bangumiId: 127700,
      anilistId: 86082,
    },
    namingDraft.replaceIllegalCharacters
  );

  const mangaChapterPreview = formatEpisodeFilename(
    namingDraft.mangaChapterFormat || DEFAULT_MANGA_CHAPTER_FORMAT,
    {
      seriesTitle: '迷宫饭',
      originalTitle: 'ダンジョン飯',
      year: 2014,
      author: '九井谅子',
      bangumiId: 127700,
      anilistId: 86082,
      seasonNumber: 2,
      episodeNumber: 15,
      episodeTitle: '第 15 话',
      quality: 'WEBDL-1080p',
      releaseGroup: 'LOCAL',
    },
    namingDraft.replaceIllegalCharacters,
    '.cbz'
  );

  return (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  onSaveNaming(namingDraft);
                }}
                className="glass-panel lg:col-span-7 rounded-2xl p-6 space-y-5"
              >
                <div className="flex flex-wrap items-start justify-between gap-4">
                  <div>
                    <h3 className="text-base font-semibold text-slate-900">
                      自动重命名与硬链接目录规则
                    </h3>
                    <p className="mt-0.5 text-xs text-slate-500">
                      下载入库、元数据更新或目录巡检时自动规整目录层级与分集文件名，原生兼容 Plex / Jellyfin / Emby / Infuse
                    </p>
                  </div>
                  {canEdit && onOpenGlobalRenamePreview && (
                    <button
                      type="button"
                      onClick={onOpenGlobalRenamePreview}
                      className="glass-nav-active inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-semibold text-sky-700 hover:bg-sky-500/20 transition-colors shrink-0"
                    >
                      <FolderSync className="h-3.5 w-3.5" />
                      全库重命名预览与整理
                    </button>
                  )}
                </div>

                {/* Auto-Rename & Folder Strategy Toggles */}
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 rounded-2xl border border-slate-900/10 bg-slate-900/[0.02] p-3.5">
                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.renameEpisodes}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          renameEpisodes: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr('入库自动重命名分集', 'Auto-rename episodes on import')}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '下载完成入库时按模板格式化文件名并保留原容器后缀',
                          'Format imported video filenames using naming templates while preserving container extensions'
                        )}
                      </p>
                    </div>
                  </label>

                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.autoRenameOnUpdate ?? true}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          autoRenameOnUpdate: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr('规则与元数据变更时自动同步', 'Sync filenames on template or metadata update')}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '修改命名模板、剧名/类型或同步 TMDB·豆瓣后自动重命名已入库文件',
                          'Automatically rename existing files when templates, titles, or TMDB/Douban metadata change'
                        )}
                      </p>
                    </div>
                  </label>

                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.autoRenameOnScan ?? true}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          autoRenameOnScan: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr('目录巡检自动发现并重命名归档', 'Auto-discover & organize on folder scan')}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '后台定时扫描剧集目录中的未入库视频，自动识别 SxxExx 并规整入库',
                          'Periodically detect unmapped SxxExx videos in series folders and organize them into library'
                        )}
                      </p>
                    </div>
                  </label>

                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.renameSidecarFiles ?? true}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          renameSidecarFiles: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr('联动重命名外挂字幕与 NFO', 'Rename sidecar subtitles & NFO files')}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '同步迁移同目录 .ass / .srt / .vtt / .sup / .nfo 并保留 .zh-CN 语言标签',
                          'Move matching .ass / .srt / .vtt / .sup / .nfo files alongside videos and preserve language tags'
                        )}
                      </p>
                    </div>
                  </label>

                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer sm:col-span-2">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.createEmptySeriesFolders ?? false}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          createEmptySeriesFolders: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr(
                          '自动预建空剧集主目录与已监控季目录',
                          'Pre-create empty series & monitored season folders on disk'
                        )}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '添加剧集、切换监控状态或挂载新根目录时，在本地存储路径下物理创建剧集与已监控分季空目录（自动锚定已有目录避免重复建夹）',
                          'Physically create series and monitored season directories in writable local root folders upon adding series or toggling monitor status'
                        )}
                      </p>
                    </div>
                  </label>

                  <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer sm:col-span-2">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.autoWriteMetadataFiles ?? false}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          autoWriteMetadataFiles: e.target.checked,
                        })
                      }
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-indigo-600"
                    />
                    <div>
                      <p className="font-semibold text-slate-900">
                        {tr(
                          '自动写入元数据文件（movie.nfo / tvshow.nfo / ComicInfo.xml + series.json）',
                          'Auto-write metadata sidecars (movie.nfo / tvshow.nfo / ComicInfo.xml + series.json)'
                        )}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {tr(
                          '入库、匹配或刷新元数据时自动向作品目录写入 Kodi/Jellyfin/Emby/Komga/Kavita 兼容元数据',
                          'Write Kodi/Jellyfin/Emby/Komga/Kavita compatible metadata sidecars on add, match, or refresh'
                        )}
                      </p>
                    </div>
                  </label>
                </div>

                {/* Token Quick-Insert Bar */}
                {isAdmin && (
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-[11px] text-slate-500">
                      <span>点击占位符快速插入至当前聚焦的输入框：</span>
                      <span className="font-mono text-sky-700">{activeNamingField}</span>
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {[
                        '{Title Initial}',
                        '{Series Title}',
                        '{Original Title}',
                        '{Year}',
                        '{TmdbId}',
                        '{Author}',
                        'S{season:00}E{episode:00}',
                        '{volume:00}',
                        '{chapter:000}',
                        '{episode:00}',
                        '{Episode Title}',
                        '{Air-Date}',
                        '{Resolution}',
                        '{Quality Full}',
                        '{Release Group}',
                      ].map((token) => (
                        <button
                          key={token}
                          type="button"
                          onClick={() => insertNamingToken(token)}
                          className="glass-control rounded-lg px-2 py-1 font-mono text-[11px] text-slate-700 hover:bg-white dark:hover:bg-white/[0.08] hover:text-sky-700 transition-colors"
                        >
                          {token}
                        </button>
                      ))}
                    </div>
                  </div>
                )}

                <div className="space-y-4">
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                    <label className="block text-xs">
                      <span className="text-slate-600">剧集主目录格式</span>
                      <input
                        type="text"
                        disabled={!isAdmin}
                        value={namingDraft.seriesFolderFormat ?? DEFAULT_SERIES_FOLDER_FORMAT}
                        onFocus={() => setActiveNamingField('seriesFolderFormat')}
                        onChange={(e) =>
                          setNamingDraft({
                            ...namingDraft,
                            seriesFolderFormat: e.target.value,
                          })
                        }
                        placeholder={DEFAULT_SERIES_FOLDER_FORMAT}
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                    </label>

                    <label className="block text-xs">
                      <span className="text-slate-600">分季子目录格式</span>
                      <input
                        type="text"
                        disabled={!isAdmin}
                        value={namingDraft.seasonFolderFormat}
                        onFocus={() => setActiveNamingField('seasonFolderFormat')}
                        onChange={(e) =>
                          setNamingDraft({
                            ...namingDraft,
                            seasonFolderFormat: e.target.value,
                          })
                        }
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                    </label>
                  </div>
                  <p className="-mt-2 text-xs text-slate-500">
                    目录结构预览：
                    <span className="ml-1 font-mono text-slate-700 break-all">
                      /media/tv/{seriesFolderPreview}/{seasonFolderPreview}/
                    </span>
                  </p>

                  {/* Movie Naming Templates */}
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 pt-2 border-t border-slate-900/10">
                    <label className="block text-xs">
                      <span className="text-slate-600">电影主目录格式（平铺无季目录）</span>
                      <input
                        type="text"
                        disabled={!isAdmin}
                        value={namingDraft.movieFolderFormat ?? DEFAULT_MOVIE_FOLDER_FORMAT}
                        onFocus={() => setActiveNamingField('movieFolderFormat')}
                        onChange={(e) =>
                          setNamingDraft({
                            ...namingDraft,
                            movieFolderFormat: e.target.value,
                          })
                        }
                        placeholder={DEFAULT_MOVIE_FOLDER_FORMAT}
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                    </label>
                    <label className="block text-xs">
                      <span className="text-slate-600">电影文件命名模板</span>
                      <input
                        type="text"
                        disabled={!isAdmin}
                        value={namingDraft.movieFileFormat ?? DEFAULT_MOVIE_FILE_FORMAT}
                        onFocus={() => setActiveNamingField('movieFileFormat')}
                        onChange={(e) =>
                          setNamingDraft({
                            ...namingDraft,
                            movieFileFormat: e.target.value,
                          })
                        }
                        placeholder={DEFAULT_MOVIE_FILE_FORMAT}
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                    </label>
                  </div>
                  <p className="-mt-2 text-xs text-slate-500">
                    电影预览：
                    <span className="ml-1 font-mono text-amber-700 break-all">
                      /media/movies/{movieFolderPreview}/{movieFilePreview}
                    </span>
                  </p>

                  {/* Manga Naming Templates */}
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 pt-2 border-t border-slate-900/10">
                    <label className="block text-xs">
                      <span className="text-slate-600">漫画主目录格式（支持 {'{Author}'}）</span>
                      <input
                        type="text"
                        disabled={!isAdmin}
                        value={namingDraft.mangaFolderFormat ?? DEFAULT_MANGA_FOLDER_FORMAT}
                        onFocus={() => setActiveNamingField('mangaFolderFormat')}
                        onChange={(e) =>
                          setNamingDraft({
                            ...namingDraft,
                            mangaFolderFormat: e.target.value,
                          })
                        }
                        placeholder={DEFAULT_MANGA_FOLDER_FORMAT}
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                    </label>
                    <label className="block text-xs">
                      <span className="text-slate-600">漫画章节命名模板</span>
                      <input
                        type="text"
                        disabled={!isAdmin}
                        value={namingDraft.mangaChapterFormat ?? DEFAULT_MANGA_CHAPTER_FORMAT}
                        onFocus={() => setActiveNamingField('mangaChapterFormat')}
                        onChange={(e) =>
                          setNamingDraft({
                            ...namingDraft,
                            mangaChapterFormat: e.target.value,
                          })
                        }
                        placeholder={DEFAULT_MANGA_CHAPTER_FORMAT}
                        className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                      />
                    </label>
                  </div>
                  <p className="-mt-2 text-xs text-slate-500">
                    漫画预览：
                    <span className="ml-1 font-mono text-orange-700 break-all">
                      /media/manga/{mangaFolderPreview}/{mangaChapterPreview}
                    </span>
                  </p>

                  <label className="block text-xs">
                    <span className="text-slate-600">标准剧集命名模板</span>
                    <input
                      type="text"
                      disabled={!isAdmin}
                      value={namingDraft.standardEpisodeFormat}
                      onFocus={() => setActiveNamingField('standardEpisodeFormat')}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          standardEpisodeFormat: e.target.value,
                        })
                      }
                      className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                    />
                    <p className="mt-1.5 text-xs text-slate-500">
                      实时预览：
                      <span className="ml-1 font-mono text-emerald-700 break-all">
                        {standardPreview}
                      </span>
                    </p>
                  </label>

                  <label className="block text-xs">
                    <span className="text-slate-600">动漫番剧命名模板</span>
                    <input
                      type="text"
                      disabled={!isAdmin}
                      value={namingDraft.animeEpisodeFormat}
                      onFocus={() => setActiveNamingField('animeEpisodeFormat')}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          animeEpisodeFormat: e.target.value,
                        })
                      }
                      className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                    />
                    <p className="mt-1.5 text-xs text-slate-500">
                      实时预览：
                      <span className="ml-1 font-mono text-sky-700 break-all">
                        {animePreview}
                      </span>
                    </p>
                  </label>

                  <label className="block text-xs">
                    <span className="text-slate-600">日播节目命名模板</span>
                    <input
                      type="text"
                      disabled={!isAdmin}
                      value={namingDraft.dailyEpisodeFormat}
                      onFocus={() => setActiveNamingField('dailyEpisodeFormat')}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          dailyEpisodeFormat: e.target.value,
                        })
                      }
                      className="glass-control mt-1.5 w-full rounded-xl px-3 py-2 font-mono text-xs text-slate-900"
                    />
                    <p className="mt-1.5 text-xs text-slate-500">
                      实时预览：
                      <span className="ml-1 font-mono text-indigo-700 break-all">
                        {dailyPreview}
                      </span>
                    </p>
                  </label>

                  <label className="inline-flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
                    <input
                      type="checkbox"
                      disabled={!isAdmin}
                      checked={namingDraft.replaceIllegalCharacters}
                      onChange={(e) =>
                        setNamingDraft({
                          ...namingDraft,
                          replaceIllegalCharacters: e.target.checked,
                        })
                      }
                      className="h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-sky-600"
                    />
                    自动清理文件名非法字符 (: ? / * &lt; &gt;)
                  </label>

                  {/* Bottom-Up Redundant & Empty Folder Auto-Cleanup Config (Max 5 Levels) */}
                  <div className="rounded-2xl border border-amber-500/25 bg-amber-500/10 p-4 space-y-3.5">
                    <div className="flex flex-wrap items-start justify-between gap-3">
                      <label className="flex items-start gap-2.5 text-xs text-slate-700 cursor-pointer flex-1 min-w-[220px]">
                        <input
                          type="checkbox"
                          disabled={!isAdmin}
                          checked={namingDraft.autoCleanFolders ?? false}
                          onChange={(e) =>
                            setNamingDraft({
                              ...namingDraft,
                              autoCleanFolders: e.target.checked,
                            })
                          }
                          className="mt-0.5 h-4 w-4 rounded border-slate-300 bg-white dark:bg-white/10 accent-amber-600"
                        />
                        <div>
                          <p className="font-semibold text-slate-900">
                            {tr(
                              '后台定时自动清理多余与空文件夹（自底向上 · 最高 5 层）',
                              'Auto-clean redundant & empty folders bottom-up (max 5 levels)'
                            )}
                          </p>
                          <p className="mt-0.5 text-[11px] text-slate-500 leading-relaxed">
                            {tr(
                              '从最底层向上逐级扫描存储目录：没有视频但包含其他文件（字幕、NFO、海报等）的文件夹自动移入 archiver 目录下保留层级，什么都没有的空文件夹直接移除',
                              'Scan bottom-up up to 5 levels: folders without videos that contain other files are moved under archiver, and completely empty folders are removed'
                            )}
                          </p>
                        </div>
                      </label>

                      {canEdit && onOpenFolderCleanup && (
                        <button
                          type="button"
                          onClick={() => onOpenFolderCleanup()}
                          className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-semibold text-amber-800 hover:bg-white dark:hover:bg-white/[0.08] shrink-0"
                        >
                          <FolderMinus className="h-3.5 w-3.5 text-amber-600" />
                          预览并清理多余目录
                        </button>
                      )}
                    </div>

                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-1">
                      <div className="text-xs space-y-1.5">
                        <span className="text-slate-600">
                          自底向上最高扫描层级（上限 5 层）
                        </span>
                        <div className="glass-control flex items-center justify-between gap-1 rounded-xl p-1">
                          {[1, 2, 3, 4, 5].map((d) => {
                            const curDepth = Math.min(
                              5,
                              Math.max(1, namingDraft.cleanMaxDepth ?? 5)
                            );
                            const active = curDepth === d;
                            return (
                              <button
                                key={d}
                                type="button"
                                disabled={!isAdmin}
                                onClick={() =>
                                  setNamingDraft({
                                    ...namingDraft,
                                    cleanMaxDepth: d,
                                  })
                                }
                                className={`flex-1 rounded-lg py-1 font-mono text-[11px] transition-colors ${
                                  active
                                    ? 'bg-amber-500/15 text-amber-900 font-semibold'
                                    : 'text-slate-600 hover:text-slate-900'
                                }`}
                              >
                                {d} 层
                              </button>
                            );
                          })}
                        </div>
                      </div>

                      <label className="block text-xs space-y-1.5">
                        <span className="text-slate-600">
                          无视频非空目录归档位置（默认 archiver）
                        </span>
                        <input
                          type="text"
                          disabled={!isAdmin}
                          value={namingDraft.cleanArchiveDir ?? 'archiver'}
                          onChange={(e) =>
                            setNamingDraft({
                              ...namingDraft,
                              cleanArchiveDir: e.target.value,
                            })
                          }
                          placeholder="archiver"
                          className="glass-control w-full rounded-xl px-3 py-1.5 font-mono text-xs text-slate-900"
                        />
                      </label>
                    </div>
                  </div>
                </div>

                {isAdmin && (
                  <div className="flex flex-wrap items-center justify-between gap-3 pt-2 border-t border-slate-900/10">
                    <span className="text-[11px] text-slate-500">
                      {namingDraft.autoRenameOnUpdate ?? true
                        ? '保存后将自动把新命名规范应用至库内现有分集'
                        : '当前仅对后续新入库分集生效（可点击右上角手动预览整理）'}
                    </span>
                    <button
                      type="submit"
                      className="glass-cta inline-flex items-center gap-1.5 rounded-full px-5 py-2 text-xs font-semibold text-white"
                    >
                      <Save className="h-3.5 w-3.5" />
                      保存命名规则
                    </button>
                  </div>
                )}
              </form>

              <div className="glass-panel lg:col-span-5 rounded-2xl p-6 space-y-5">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div>
                    <h3 className="text-base font-semibold text-slate-900">
                      媒体库根目录与独立文件管理
                    </h3>
                    <p className="mt-0.5 text-xs text-slate-500">
                      支持在线文件管理与 Go Statfs 物理磁盘空间探测
                    </p>
                  </div>
                  <div className="flex flex-wrap items-center gap-2 shrink-0">
                    {canEdit && onOpenFolderCleanup && rootFolders.length > 0 && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.03 }}
                        whileTap={{ scale: 0.96 }}
                        onClick={() => onOpenFolderCleanup()}
                        className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-amber-800 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
                      >
                        <FolderMinus className="h-3.5 w-3.5 text-amber-600" />
                        清理多余目录
                      </motion.button>
                    )}
                    {canEdit && onOpenAIScan && rootFolders.length > 0 && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.03 }}
                        whileTap={{ scale: 0.96 }}
                        onClick={() => onOpenAIScan()}
                        className="glass-nav-active inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-sky-700 hover:bg-sky-500/20 whitespace-nowrap"
                      >
                        <FolderSearch className="h-3.5 w-3.5" />
                        AI 扫描全部路径
                      </motion.button>
                    )}
                    {canEdit && onOpenFileManager && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.03 }}
                        whileTap={{ scale: 0.96 }}
                        onClick={() => onOpenFileManager(rootFolders[0]?.path)}
                        className="glass-control inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-sky-700 hover:bg-white dark:hover:bg-white/[0.08] whitespace-nowrap"
                      >
                        <FolderOpen className="h-3.5 w-3.5" />
                        文件管理
                      </motion.button>
                    )}
                    {isAdmin && (
                      <motion.button
                        type="button"
                        whileHover={{ scale: 1.03 }}
                        whileTap={{ scale: 0.96 }}
                        onClick={onOpenAddRootFolder}
                        className="glass-cta inline-flex items-center gap-1.5 rounded-full px-3.5 py-2 text-xs font-semibold text-white whitespace-nowrap"
                      >
                        <FolderPlus className="h-3.5 w-3.5" />
                        挂载路径
                      </motion.button>
                    )}
                  </div>
                </div>

                {rootFolders.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-slate-900/15 bg-slate-900/[0.02] px-4 py-8 text-center space-y-2.5">
                    <p className="text-xs font-medium text-slate-700">
                      暂未配置媒体库存储路径
                    </p>
                    <p className="text-[11px] text-slate-500">
                      {isAdmin
                        ? '点击右上角「文件管理」或「挂载路径」打开独立文件管理弹窗浏览并挂载目录'
                        : '请联系系统管理员通过独立文件管理弹窗挂载媒体库存储路径'}
                    </p>
                  </div>
                ) : (
                  <motion.div layout className="divide-y divide-slate-900/10">
                    <AnimatePresence mode="popLayout" initial={false}>
                      {rootFolders.map((rf) => {
                        const used = Math.max(0, rf.totalSpaceGB - rf.freeSpaceGB);
                        const usedPct =
                          rf.totalSpaceGB > 0
                            ? Math.round((used / rf.totalSpaceGB) * 100)
                            : 0;
                        return (
                          <motion.div
                            layout
                            key={rf.id}
                            initial={{ opacity: 0, y: 8 }}
                            animate={{ opacity: 1, y: 0 }}
                            exit={{ opacity: 0, scale: 0.96 }}
                            transition={{ type: 'spring', stiffness: 400, damping: 32 }}
                            className="py-3.5 first:pt-1 space-y-2"
                          >
                            <div className="flex items-center justify-between gap-2 text-xs">
                              <div className="flex items-center gap-2 min-w-0">
                                {canEdit && onOpenFileManager ? (
                                  <button
                                    type="button"
                                    onClick={() => onOpenFileManager(rf.path)}
                                    title="在独立文件管理弹窗中打开此目录"
                                    className="inline-flex items-center gap-1.5 font-mono text-slate-900 hover:text-sky-700 truncate transition-colors"
                                  >
                                    <FolderOpen className="h-3.5 w-3.5 text-sky-600 shrink-0" />
                                    <span className="truncate">{rf.path}</span>
                                  </button>
                                ) : (
                                  <span className="font-mono text-slate-900 truncate">
                                    {rf.path}
                                  </span>
                                )}
                                <span className="text-[10px] text-slate-400 shrink-0">
                                  {rf.isSimulated ? 'NAS 挂载' : '本地磁盘'}
                                </span>
                                {!rf.isSimulated && !rf.accessible && (
                                  <span
                                    title={rf.lastMessage || '目录不存在或已断开挂载'}
                                    className="shrink-0 rounded-full border border-rose-500/25 bg-rose-500/10 px-2 py-0.5 text-[10px] font-medium text-rose-700"
                                  >
                                    目录离线
                                  </span>
                                )}
                                {!rf.isSimulated && rf.accessible && rf.writable === false && (
                                  <span className="shrink-0 rounded-full border border-amber-500/25 bg-amber-500/10 px-2 py-0.5 text-[10px] font-medium text-amber-700">
                                    只读
                                  </span>
                                )}
                              </div>
                              <div className="flex items-center gap-2 shrink-0">
                                <span className="font-mono tabular-nums text-slate-600">
                                  可用 {(rf.freeSpaceGB / 1000).toFixed(2)} /{' '}
                                  {(rf.totalSpaceGB / 1000).toFixed(1)} TB
                                </span>
                                {canEdit && onOpenAIScan && (
                                  <button
                                    type="button"
                                    onClick={() => onOpenAIScan([rf.path])}
                                    title="调用 AI 自动扫描此路径下已有的电影和剧集"
                                    className="text-[11px] font-medium text-emerald-600 hover:text-emerald-700 transition-colors"
                                  >
                                    AI 扫描
                                  </button>
                                )}
                                {canEdit && onOpenFolderCleanup && !rf.isSimulated && (
                                  <button
                                    type="button"
                                    onClick={() => onOpenFolderCleanup([rf.path])}
                                    title="自底向上扫描清理此根目录下的空文件夹与无视频冗余目录"
                                    className="text-[11px] font-medium text-amber-700 hover:text-amber-800 transition-colors"
                                  >
                                    清理
                                  </button>
                                )}
                                {canEdit && onOpenFileManager && (
                                  <button
                                    type="button"
                                    onClick={() => onOpenFileManager(rf.path)}
                                    className="text-[11px] font-medium text-sky-600 hover:text-sky-700 transition-colors"
                                  >
                                    管理
                                  </button>
                                )}
                                {isAdmin && (
                                  <button
                                    type="button"
                                    onClick={() => onDeleteRootFolder(rf.id)}
                                    title="移除此存储路径"
                                    className="text-slate-400 hover:text-rose-600 transition-colors"
                                  >
                                    <Trash2 className="h-3.5 w-3.5" />
                                  </button>
                                )}
                              </div>
                            </div>
                            <div className="h-1.5 w-full overflow-hidden rounded-full bg-slate-900/10">
                              <motion.div
                                initial={false}
                                animate={{ width: `${usedPct}%` }}
                                transition={{ type: 'spring', stiffness: 300, damping: 30 }}
                                className={`h-full rounded-full ${
                                  usedPct > 85
                                    ? 'bg-gradient-to-r from-amber-500 to-amber-400'
                                    : 'bg-gradient-to-r from-sky-600 to-sky-400'
                                }`}
                              />
                            </div>
                          </motion.div>
                        );
                      })}
                    </AnimatePresence>
                  </motion.div>
                )}
              </div>
            </div>
  );
}
