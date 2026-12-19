import type { CatalogSeriesItem, MonitorStrategy, QualityTier, SeriesType } from './media';
import type { BootstrapPayload } from './system';

export interface FileSystemEntry {
  name: string;
  path: string;
  type: 'directory' | 'file';
  sizeBytes?: number;
  modifiedAt?: string;
  writable: boolean;
  isSimulated: boolean;
  alreadyMounted?: boolean;
  seriesCount?: number;
  isMediaFile?: boolean;
  boundSeriesId?: string;
  boundSeriesTitle?: string;
  boundEpisodeId?: string;
  boundEpisodeCode?: string;
}

export interface FileSystemQuickRoot {
  label: string;
  path: string;
  category: 'local' | 'volume' | 'nas';
  freeSpaceGB?: number;
  totalSpaceGB?: number;
  isSimulated: boolean;
}

export interface FileSystemBrowsePayload {
  currentPath: string;
  parentPath?: string;
  exists: boolean;
  isDir: boolean;
  writable: boolean;
  parentWritable: boolean;
  isSimulated: boolean;
  alreadyMounted: boolean;
  freeSpaceGB: number;
  totalSpaceGB: number;
  entries: FileSystemEntry[];
  quickRoots: FileSystemQuickRoot[];
  readWarning?: string;
}

export type ManualBindMode = 'inplace' | 'hardlink' | 'copy' | 'move';

export interface ManualBindCandidate {
  filePath: string;
  fileName: string;
  sizeBytes: number;
  sizeGB: number;
  isMediaFile: boolean;
  detectedQuality: QualityTier;
  detectedGroup: string;
  matchedSeriesId?: string;
  matchedSeason?: number;
  matchedEpisode?: number;
  matchedEpisodeId?: string;
  matchConfidence?: 'exact' | 'parsed' | 'guessed' | 'unmatched' | string;
  alreadyBoundTo?: string;
  targetPreviewPath?: string;
}

export interface ManualBindItemInput {
  filePath: string;
  seriesId: string;
  episodeId?: string;
  seasonNumber?: number;
  episodeNumber?: number;
  episodeTitle?: string;
  quality?: QualityTier;
  releaseGroup?: string;
}

export interface ManualBindItemResult {
  seriesId: string;
  seriesTitle: string;
  episodeId: string;
  seasonNumber: number;
  episodeNumber: number;
  episodeCode: string;
  sourcePath: string;
  boundPath: string;
  quality: QualityTier;
  releaseGroup: string;
  sizeGB: number;
  createdSlot?: boolean;
}

export interface ManualBindResponse {
  boundCount: number;
  mode: ManualBindMode;
  results: ManualBindItemResult[];
}

export interface RenamePreviewItem {
  id: string;
  seriesId: string;
  seriesTitle: string;
  seasonNumber: number;
  episodeNumber: number;
  episodeId: string;
  episodeTitle: string;
  quality: QualityTier;
  releaseGroup?: string;
  sizeGB?: number;
  source: 'library' | 'disk_unmapped';
  existingPath: string;
  newPath: string;
  existingExists: boolean;
  sidecarFiles?: string[];
  conflict?: string;
}

export interface RenameExecutionItem {
  seriesId: string;
  seriesTitle: string;
  episodeId: string;
  episodeCode: string;
  oldPath: string;
  newPath: string;
  physicalMove: boolean;
  sidecarMoved: number;
  source: string;
}

export interface RenameExecutionResult {
  renamedCount: number;
  importedCount: number;
  physicalMoves: number;
  sidecarMoves: number;
  skippedCount: number;
  errors?: string[];
  items: RenameExecutionItem[];
}

export type FolderCleanupActionType = 'remove' | 'archive';

export interface FolderCleanupRequest {
  paths?: string[];
  maxDepth?: number;
  archiveDir?: string;
  dryRun: boolean;
  itemPaths?: string[];
}

export interface FolderCleanupItem {
  path: string;
  relPath: string;
  scanRoot: string;
  depth: number;
  action: FolderCleanupActionType;
  targetPath?: string;
  otherFilesCount?: number;
  sampleFiles?: string[];
  totalSizeBytes?: number;
  executed?: boolean;
  skipped?: boolean;
  error?: string;
}

export interface FolderCleanupResult {
  scannedRoots: string[];
  scannedDirs: number;
  maxDepth: number;
  archiveDir: string;
  dryRun: boolean;
  removedDirs: number;
  archivedDirs: number;
  archivedFiles: number;
  skippedDirs: number;
  reclaimedBytes: number;
  warnings?: string[];
  items: FolderCleanupItem[];
}

export type AIProviderType = 'openai' | 'anthropic' | 'gemini';

export interface AIConfig {
  enabled: boolean;
  provider: AIProviderType;
  baseUrl: string;
  apiKey: string;
  model: string;
  httpProxy?: string;
  timeoutSeconds?: number;
  batchSize?: number;
  autoScanOnSchedule?: boolean;
  defaultImportMode?: ManualBindMode;
  status?: 'online' | 'offline' | string;
  latencyMs?: number;
  lastMessage?: string;
  lastCheckedAt?: string;
}

export interface AIScanRequest {
  paths?: string[];
  recursive: boolean;
  maxDepth?: number;
  maxFiles?: number;
  skipBound: boolean;
  skipSamples: boolean;
  minFileSizeMB?: number;
  oneByOne?: boolean;
  importMode?: ManualBindMode;
  targetRootFolder?: string;
  qualityProfileId?: string;
  monitorStrategy?: MonitorStrategy;
  matchMetadata: boolean;
  autoImport: boolean;
}

export interface AIScanFileCandidate {
  filePath: string;
  relPath: string;
  fileName: string;
  sizeBytes: number;
  sizeGB: number;
  seasonNumber: number;
  episodeNumber: number;
  episodeTitle?: string;
  quality: QualityTier;
  releaseGroup: string;
  confidence: 'high' | 'medium' | 'low' | string;
  reason?: string;
  ignore?: boolean;
  selected: boolean;
  alreadyBoundTo?: string;
}

export interface AIScanWorkGroup {
  groupKey: string;
  title: string;
  originalTitle: string;
  searchQuery: string;
  year: number;
  mediaType: 'tv' | 'movie' | string;
  seriesType: SeriesType;
  confidence: string;
  existingSeriesId?: string;
  existingSeriesTitle?: string;
  matchedCatalogItem?: CatalogSeriesItem;
  targetRootFolder: string;
  qualityProfileId: string;
  monitorStrategy: MonitorStrategy;
  selected: boolean;
  files: AIScanFileCandidate[];
}

export interface AIScanPreviewResult {
  scanId: string;
  scannedAt: string;
  scannedPaths: string[];
  aiProvider: string;
  aiModel: string;
  importMode: ManualBindMode;
  totalFilesFound: number;
  skippedBoundFiles: number;
  skippedSamples: number;
  identifiedFiles: number;
  ignoredByAiFiles: number;
  unidentifiedFiles?: string[];
  groups: AIScanWorkGroup[];
  ignoredItems?: AIScanFileCandidate[];
  warnings?: string[];
}

export interface AIScanApplyFile {
  filePath: string;
  seasonNumber: number;
  episodeNumber: number;
  episodeTitle?: string;
  quality?: QualityTier;
  releaseGroup?: string;
}

export interface AIScanApplyGroup {
  existingSeriesId?: string;
  catalogItem?: CatalogSeriesItem;
  title: string;
  originalTitle?: string;
  year?: number;
  mediaType?: string;
  seriesType?: SeriesType;
  rootFolder?: string;
  qualityProfileId?: string;
  monitorStrategy?: MonitorStrategy;
  files: AIScanApplyFile[];
}

export interface AIScanApplyRequest {
  jobId?: string;
  importMode?: ManualBindMode;
  qualityProfileId?: string;
  monitorStrategy?: MonitorStrategy;
  groups: AIScanApplyGroup[];
}

export interface AIScanApplyGroupOutcome {
  seriesId: string;
  seriesTitle: string;
  mediaType: string;
  createdNew: boolean;
  boundCount: number;
  createdSlots: number;
}

export interface AIScanApplyResult {
  createdSeriesCount: number;
  updatedSeriesCount: number;
  boundFilesCount: number;
  importMode: ManualBindMode;
  groups: AIScanApplyGroupOutcome[];
  errors?: string[];
}

export type AIScanStreamEventType =
  | 'scan_started'
  | 'file_discovered'
  | 'ai_calling'
  | 'file_identified'
  | 'file_skipped_bound'
  | 'file_ignored'
  | 'file_failed'
  | 'metadata_matching'
  | 'group_updated'
  | 'importing'
  | 'completed'
  | 'error';

export interface AIScanStreamEvent {
  type: AIScanStreamEventType;
  phase?: 'discovering' | 'identifying' | 'importing' | 'done' | string;
  currentIndex?: number;
  totalCandidates?: number;
  totalFilesFound?: number;
  skippedBoundFiles?: number;
  skippedSamples?: number;
  identifiedFiles?: number;
  ignoredByAiFiles?: number;
  currentFilePath?: string;
  currentRelPath?: string;
  currentFileName?: string;
  currentSizeGB?: number;
  message?: string;
  fileCandidate?: AIScanFileCandidate;
  group?: AIScanWorkGroup;
  preview?: AIScanPreviewResult;
  importOutcome?: AIScanApplyGroupOutcome;
  applyResult?: AIScanApplyResult;
  bootstrap?: BootstrapPayload;
  error?: string;
}

export type AIScanJobStatus = 'running' | 'completed' | 'stopped' | 'failed';

export interface AIScanFeedEntry {
  key: string;
  index?: number;
  relPath: string;
  sizeGB?: number;
  status: 'calling' | 'identified' | 'ignored' | 'failed' | string;
  detail: string;
}

export interface AIScanJob {
  id: string;
  status: AIScanJobStatus;
  phase: 'discovering' | 'identifying' | 'importing' | 'done' | 'stopped' | string;
  autoImport: boolean;
  trigger: 'manual' | 'background' | 'scheduled' | string;
  request: AIScanRequest;
  startedAt: string;
  updatedAt: string;
  finishedAt?: string;
  currentIndex: number;
  totalCandidates: number;
  currentFilePath?: string;
  currentRelPath?: string;
  currentSizeGB?: number;
  latestIdentifiedPath?: string;
  statusLine: string;
  error?: string;
  feed: AIScanFeedEntry[];
  preview?: AIScanPreviewResult;
  applyResult?: AIScanApplyResult;
}
