import type { CatalogSeriesItem, MetadataCacheStats, MetadataConfig, QualityProfile, Series } from './media';
import type { BlocklistItem, DownloadClient, HistoryRecord, Indexer, QueueItem, RssSyncState } from './activity';
import type { AIConfig } from './ai';

export interface RootFolder {
  id: string;
  path: string;
  freeSpaceGB: number;
  totalSpaceGB: number;
  accessible: boolean;
  writable?: boolean;
  isSimulated: boolean;
  lastCheckedAt?: string;
  lastMessage?: string;
}

export interface MediaNamingConfig {
  renameEpisodes: boolean;
  autoRenameOnUpdate?: boolean;
  autoRenameOnScan?: boolean;
  renameSidecarFiles?: boolean;
  autoWriteMetadataFiles?: boolean;
  seriesFolderFormat?: string;
  movieFolderFormat?: string;
  movieFileFormat?: string;
  mangaFolderFormat?: string;
  mangaChapterFormat?: string;
  standardEpisodeFormat: string;
  animeEpisodeFormat: string;
  dailyEpisodeFormat: string;
  seasonFolderFormat: string;
  replaceIllegalCharacters: boolean;
  createEmptySeriesFolders: boolean;
  autoCleanFolders?: boolean;
  cleanMaxDepth?: number;
  cleanArchiveDir?: string;
}

export interface AutomationConfig {
  autoDownloadSimulation: boolean;
  autoImportCompleted: boolean;
  rssSyncIntervalMinutes: number;
  healthCheckIntervalMinutes?: number;
  minSeeders: number;
}


export interface NotificationItem {
  id: string;
  category: 'grab' | 'import' | 'upgrade' | 'health' | 'system';
  title: string;
  message: string;
  seriesId?: string;
  timestamp: string;
  read: boolean;
}

export interface HealthCheckItem {
  id: string;
  source: string;
  target?: string;
  severity: 'warning' | 'error' | 'ok';
  message: string;
  action?: string;
  latencyMs?: number;
  checkedAt?: string;
  liveProbed?: boolean;
}

export interface HealthCheckComponentProbe {
  category: 'indexer' | 'download_client' | 'root_folder' | 'metadata' | 'ai' | 'database' | string;
  id: string;
  name: string;
  ok: boolean;
  status: 'online' | 'offline' | 'warning' | 'skipped' | string;
  latencyMs?: number;
  detail?: string;
  checkedAt: string;
}

export interface HealthCheckReport {
  checkedAt: string;
  durationMs: number;
  totalProbed: number;
  onlineCount: number;
  offlineCount: number;
  issueCount: number;
  errorCount: number;
  warningCount: number;
  summary: string;
  probes: HealthCheckComponentProbe[];
  checks: HealthCheckItem[];
}

export interface ScheduledTaskInfo {
  id: string;
  name: string;
  description: string;
  intervalMinutes: number;
  lastRunAt: string;
  lastResult: string;
  running: boolean;
}

export interface SystemStatus {
  version: string;
  goVersion: string;
  storageEngine: string;
  databasePath: string;
  uptimeSeconds: number;
  startedAt: string;
  serverTime: string;
  healthChecks: HealthCheckItem[];
  scheduledTasks: ScheduledTaskInfo[];
  metadataCache?: MetadataCacheStats;
}


export interface WorkspaceSnapshot {
  series: Series[];
  qualityProfiles: QualityProfile[];
  indexers: Indexer[];
  downloadClients: DownloadClient[];
  rootFolders: RootFolder[];
  naming: MediaNamingConfig;
  automation: AutomationConfig;
  metadata?: MetadataConfig;
  ai?: AIConfig;
  rssSync?: RssSyncState;
  queue: QueueItem[];
  history: HistoryRecord[];
  blocklist: BlocklistItem[];
  catalog: CatalogSeriesItem[];
  notifications: NotificationItem[];
  scheduledTasks: ScheduledTaskInfo[];
}

export interface BootstrapPayload {
  workspace: WorkspaceSnapshot;
  systemStatus: SystemStatus;
}

