import type {
  BootstrapPayload,
  ManualBindMode,
  MediaNamingConfig,
  QualityTier,
  RootFolder,
  Series,
} from '@/types';

export type FileManagerMode = 'manage' | 'pick';

export interface FileManagerModalProps {
  mode?: FileManagerMode;
  rootFolders: RootFolder[];
  series?: Series[];
  naming?: MediaNamingConfig;
  initialPath?: string;
  allowSelectExisting?: boolean;
  selectPathOnly?: boolean;
  isAdmin?: boolean;
  canEdit?: boolean;
  onClose: () => void;
  onAddRootFolder: (payload: {
    path: string;
    totalSpaceGB?: number;
    createIfMissing?: boolean;
  }) => Promise<RootFolder | void>;
  onDeleteRootFolder?: (id: string) => Promise<void>;
  onSelectPath?: (path: string) => void;
  onOpenAIScanPath?: (path: string) => void;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onNotify?: (message: string) => void;
}

export type EntryFilterTab = 'all' | 'dirs' | 'media';
export type ViewLayoutMode = 'list' | 'grid';
export type ActivePane = 'explorer' | 'bind';

export interface ClipboardState {
  mode: 'copy' | 'move';
  paths: string[];
  sourceDir: string;
}

export interface EditableBindRow {
  filePath: string;
  fileName: string;
  sizeGB: number;
  selected: boolean;
  seriesId: string;
  seasonNumber: number;
  episodeNumber: number;
  episodeId: string;
  quality: QualityTier;
  releaseGroup: string;
  matchConfidence: string;
  alreadyBoundTo?: string;
  targetPreviewPath?: string;
}

export const BIND_MODES: ReadonlyArray<{
  id: ManualBindMode;
  label: string;
  desc: string;
}> = [
  {
    id: 'hardlink',
    label: '硬链接整理',
    desc: '零双倍空间占用，按剧脉命名模板硬链接归档至媒体库目录（推荐 PT 保种）',
  },
  {
    id: 'inplace',
    label: '原位直连',
    desc: '不移动或改名磁盘原文件，直接将该绝对路径关联至对应剧集分集',
  },
  {
    id: 'move',
    label: '移动并重命名',
    desc: '将原文件直接迁移并重命名到剧集标准季目录中',
  },
  {
    id: 'copy',
    label: '复制并重命名',
    desc: '保留源文件副本，复制一份规范命名的媒体文件至剧集目录',
  },
];

export function computePathDepth(p: string): number {
  if (!p || p === '/') return 0;
  return p.split('/').filter(Boolean).length;
}
