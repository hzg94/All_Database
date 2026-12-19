import type {
  AIConfig,
  AIScanApplyResult,
  AIScanJob,
  BootstrapPayload,
  ManualBindMode,
  QualityProfile,
  RootFolder,
} from '@/types';

export interface AIScanModalProps {
  rootFolders: RootFolder[];
  qualityProfiles: QualityProfile[];
  aiConfig?: AIConfig;
  enableImageProxy?: boolean;
  initialPaths?: string[];
  attachJob?: boolean;
  backgroundJob: AIScanJob | null;
  onBackgroundJobChange: (job: AIScanJob | null) => void;
  onMinimizeToBackground: () => void;
  onOpenFileManager?: (
    currentPath: string,
    onSelect: (path: string) => void
  ) => void;
  onOpenAISettings?: () => void;
  onClose: () => void;
  onCompleted: (bootstrap: BootstrapPayload, result: AIScanApplyResult) => void;
}

export const IMPORT_MODE_OPTIONS: Array<{ value: ManualBindMode; label: string }> = [
  { value: 'inplace', label: '原位直连绑定（保留原路径不移动）' },
  { value: 'hardlink', label: '硬链接并按模板整理入库' },
  { value: 'copy', label: '复制并按模板重命名入库' },
  { value: 'move', label: '移动并按模板重命名入库' },
];

export type LiveScanItemStatus =
  | 'calling'
  | 'identified'
  | 'skipped'
  | 'ignored'
  | 'failed'
  | 'discovered';

export interface LiveScanFeedItem {
  key: string;
  index?: number;
  relPath: string;
  sizeGB?: number;
  status: LiveScanItemStatus;
  detail: string;
}

