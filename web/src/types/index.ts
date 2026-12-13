export type SeriesStatus = 'continuing' | 'ended' | 'upcoming';
export type SeriesType = 'standard' | 'anime' | 'daily';

export type EpisodeStatus =
  | 'downloaded'
  | 'missing'
  | 'downloading'
  | 'upcoming';

export type QualityTier =
  | 'SDTV'
  | 'WEBDL-720p'
  | 'Bluray-720p'
  | 'WEBDL-1080p'
  | 'Bluray-1080p'
  | 'WEBDL-2160p'
  | 'Remux-2160p';

export const ALL_QUALITIES: QualityTier[] = [
  'SDTV',
  'WEBDL-720p',
  'Bluray-720p',
  'WEBDL-1080p',
  'Bluray-1080p',
  'WEBDL-2160p',
  'Remux-2160p',
];

export type MonitorStrategy = 'all' | 'future' | 'missing' | 'none';

export type MetadataSource = 'hybrid' | 'tmdb' | 'douban' | 'local';

export interface MetadataConfig {
  tmdbEnabled: boolean;
  tmdbApiKey: string;
  tmdbBaseUrl: string;
  tmdbImageBaseUrl: string;
  tmdbLanguage: string;
  tmdbStatus?: 'online' | 'offline' | string;
  tmdbLatencyMs?: number;
  tmdbLastMessage?: string;
  tmdbLastCheckedAt?: string;
  doubanEnabled: boolean;
  doubanBaseUrl: string;
  doubanMobileUrl: string;
  doubanCookie?: string;
  doubanStatus?: 'online' | 'offline' | string;
  doubanLatencyMs?: number;
  doubanLastMessage?: string;
  doubanLastCheckedAt?: string;
  preferSource: MetadataSource;
  enableImageProxy: boolean;
  httpProxy?: string;
  cacheEnabled?: boolean;
  cacheTtlHours?: number;
  imageCacheTtlDays?: number;
  cacheMaxSizeMb?: number;
}

export interface MetadataCacheEntryInfo {
  key: string;
  kind: 'data' | 'image' | string;
  category: string;
  source: string;
  label: string;
  sizeBytes: number;
  createdAt: string;
  expiresAt: string;
  lastAccess: string;
  inMemory: boolean;
  expired: boolean;
}

export interface MetadataCacheStats {
  enabled: boolean;
  persistent: boolean;
  cacheDir?: string;
  ttlHours: number;
  imageTtlDays: number;
  maxSizeMb: number;
  dataEntries: number;
  imageEntries: number;
  memoryDataEntries: number;
  memoryImageEntries: number;
  memoryImageBytes: number;
  dataSizeBytes: number;
  imageSizeBytes: number;
  totalSizeBytes: number;
  expiredEntries: number;
  tmdbDataEntries: number;
  doubanDataEntries: number;
  hybridDataEntries: number;
  hits: number;
  memoryHits: number;
  diskHits: number;
  misses: number;
  hitRatePercent: number;
  lastWarmedAt?: string;
  lastPrunedAt?: string;
  lastClearedAt?: string;
  recentEntries?: MetadataCacheEntryInfo[];
}

export interface MetadataCacheClearResult {
  scope: 'all' | 'data' | 'images' | string;
  removedEntries: number;
  freedBytes: number;
  message: string;
  stats: MetadataCacheStats;
}

export interface MetadataCachePruneResult {
  removedExpired: number;
  evictedForCap: number;
  freedBytes: number;
  message: string;
  stats: MetadataCacheStats;
}

export interface MetadataCacheWarmResult {
  totalSeries: number;
  metadataWarmed: number;
  imagesWarmed: number;
  failedCount: number;
  durationMs: number;
  message: string;
  stats: MetadataCacheStats;
}

export interface MetadataSearchResponse {
  query?: string;
  source: MetadataSource | string;
  items: CatalogSeriesItem[];
  cacheHit?: boolean;
  warnings?: string[];
}

export interface Episode {
  id: string;
  seasonNumber: number;
  episodeNumber: number;
  title: string;
  airDate: string;
  overview?: string;
  stillUrl?: string;
  rating?: number;
  monitored: boolean;
  status: EpisodeStatus;
  quality?: QualityTier;
  sizeGB?: number;
  releaseGroup?: string;
  filePath?: string;
  manualInPlace?: boolean;
}

export interface Season {
  seasonNumber: number;
  title?: string;
  overview?: string;
  posterUrl?: string;
  airDate?: string;
  monitored: boolean;
  episodes: Episode[];
}

export interface Series {
  id: string;
  title: string;
  originalTitle: string;
  year: number;
  mediaType?: string;
  source?: MetadataSource;
  tmdbId?: number;
  imdbId?: string;
  doubanId?: string;
  posterUrl?: string;
  backdropUrl?: string;
  rating?: number;
  doubanRating?: number;
  voteCount?: number;
  cast?: string[];
  directors?: string[];
  originCountry?: string;
  network: string;
  status: SeriesStatus;
  seriesType: SeriesType;
  monitored: boolean;
  qualityProfileId: string;
  rootFolder: string;
  runtimeMinutes: number;
  genres: string[];
  tags?: string[];
  overview: string;
  posterKey: string;
  accentHue: string;
  addedAt: string;
  lastRefreshedAt?: string;
  seasons: Season[];
}

export interface QualityProfile {
  id: string;
  name: string;
  cutoff: QualityTier;
  upgradeAllowed: boolean;
  allowedQualities: QualityTier[];
  language: string;
}

export type IndexerImplementation =
  | 'Torznab'
  | 'Newznab'
  | 'Prowlarr'
  | 'EZTV'
  | 'ShowRSS'
  | 'YTS'
  | 'Apibay'
  | 'InternetArchive'
  | 'BangumiMoe'
  | 'Nyaa'
  | 'Mikan'
  | 'DMHY'
  | 'ACGRip'
  | 'RSS'
  | (string & {});

export interface Indexer {
  id: string;
  name: string;
  implementation?: IndexerImplementation;
  protocol: 'Torrent' | 'Usenet';
  url: string;
  apiPath?: string;
  apiKey?: string;
  httpProxy?: string;
  categories?: number[];
  animeCategories?: number[];
  animeStandardFormatSearch?: boolean;
  additionalParameters?: string;
  enableRss: boolean;
  enableAutomaticSearch: boolean;
  enableInteractiveSearch: boolean;
  priority: number;
  downloadClientId?: string;
  minimumSeeders?: number;
  seedRatio: number;
  seedTimeMinutes?: number;
  seasonPackSeedTimeMinutes?: number;
  freeleechOnly?: boolean;
  requiredFlags?: string[];
  usenetDelayMinutes?: number;
  queryLimit?: number;
  grabLimit?: number;
  verifySsl?: boolean;
  timeoutSeconds?: number;
  tags?: string[];
  status: 'online' | 'unverified' | 'warning' | 'offline';
  lastCheckedAt?: string;
  latencyMs?: number;
  lastMessage?: string;
}

export interface IndexerTestResult {
  ok: boolean;
  latencyMs: number;
  detail: string;
  resolvedUrl?: string;
  capabilities?: string[];
}

export type PublicIndexerCategory = 'tv' | 'movie' | 'all' | 'anime';
export type PublicIndexerProxyScope = 'recommended' | 'all' | 'none';

export interface PublicIndexerPreset {
  id: string;
  category: PublicIndexerCategory | string;
  region: 'cn' | 'global' | string;
  needsProxy: boolean;
  recommended: boolean;
  subtitle: string;
  sampleQuery?: string;
  indexer: Indexer;
}

export interface PublicIndexerProbeOutcome {
  id: string;
  name: string;
  ok: boolean;
  status: 'online' | 'offline' | 'unverified' | string;
  latencyMs: number;
  detail: string;
  resolvedUrl?: string;
  capabilities?: string[];
}

export type DownloadClientImplementation =
  | 'qBittorrent'
  | 'Transmission'
  | 'Deluge'
  | 'rTorrent'
  | 'Aria2'
  | 'SABnzbd'
  | 'NZBGet';

export interface DownloadClient {
  id: string;
  name: string;
  implementation: DownloadClientImplementation;
  protocol?: 'Torrent' | 'Usenet';
  host: string;
  port: number;
  useSsl?: boolean;
  skipCertVerify?: boolean;
  urlBase?: string;
  username?: string;
  password?: string;
  apiKey?: string;
  category: string;
  animeCategory?: string;
  tags?: string[];
  savePath?: string;
  remotePath?: string;
  localPath?: string;
  initialState?: 'start' | 'forceStart' | 'paused';
  contentLayout?: 'original' | 'subfolder' | 'noSubfolder';
  recentPriority?: 'default' | 'first';
  sequentialOrder?: boolean;
  firstAndLastPiece?: boolean;
  dontSaveTorrent?: boolean;
  seedRatioLimit?: number;
  seedTimeLimitMinutes?: number;
  removeCompletedDownloads?: boolean;
  removeSourceFiles?: boolean;
  removeFailedDownloads?: boolean;
  enabled: boolean;
  priority: number;
  status?: 'online' | 'offline' | 'unverified' | 'warning';
  latencyMs?: number;
  serverVersion?: string;
  lastMessage?: string;
  lastCheckedAt?: string;
}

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
  seriesFolderFormat?: string;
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

export interface QueueItem {
  id: string;
  seriesId: string;
  seriesTitle: string;
  episodeId: string;
  seasonNumber: number;
  episodeNumber: number;
  episodeTitle: string;
  releaseTitle: string;
  quality: QualityTier;
  protocol: 'Torrent' | 'Usenet';
  indexer: string;
  downloadClient: string;
  downloadClientId?: string;
  externalId?: string;
  infoHash?: string;
  magnetUrl?: string;
  downloadUrl?: string;
  contentPath?: string;
  savePath?: string;
  clientState?: string;
  sizeGB: number;
  progress: number;
  speedMBps: number;
  etaMinutes: number;
  status: 'downloading' | 'paused' | 'queued' | 'completed' | 'failed';
  errorMessage?: string;
  addedAt: string;
}

export type HistoryEventType =
  | 'grabbed'
  | 'imported'
  | 'upgraded'
  | 'renamed'
  | 'failed'
  | 'deleted';

export interface HistoryRecord {
  id: string;
  seriesId: string;
  seriesTitle: string;
  seasonNumber: number;
  episodeNumber: number;
  episodeTitle: string;
  eventType: HistoryEventType;
  quality: QualityTier;
  sourceTitle: string;
  indexer?: string;
  downloadClient?: string;
  timestamp: string;
  details: string;
}

export interface BlocklistItem {
  id: string;
  seriesId: string;
  seriesTitle: string;
  episodeCode: string;
  sourceTitle: string;
  quality: QualityTier;
  indexer: string;
  reason: string;
  blockedAt: string;
}

export interface IndexerQueryDiag {
  indexerId: string;
  indexerName: string;
  implementation: string;
  query: string;
  endpoint?: string;
  count: number;
  latencyMs: number;
  ok: boolean;
  message?: string;
}

export interface ReleaseCandidate {
  id: string;
  guid?: string;
  title: string;
  indexer: string;
  protocol: 'Torrent' | 'Usenet';
  quality: QualityTier;
  sizeGB: number;
  seeders: number;
  leechers: number;
  seedersKnown?: boolean;
  freeleech?: boolean;
  ageHours: number;
  publishedAt?: string;
  publishedUnix?: number;
  language: string;
  releaseGroup: string;
  downloadUrl?: string;
  magnetUrl?: string;
  infoHash?: string;
  pageUrl?: string;
  score: number;
  isUpgrade: boolean;
  rejections: string[];
}

export interface CatalogSeriesItem {
  catalogId: string;
  title: string;
  originalTitle: string;
  year: number;
  mediaType?: string;
  source?: MetadataSource;
  tmdbId?: number;
  imdbId?: string;
  doubanId?: string;
  posterUrl?: string;
  backdropUrl?: string;
  rating?: number;
  doubanRating?: number;
  voteCount?: number;
  cast?: string[];
  directors?: string[];
  originCountry?: string;
  network: string;
  status: SeriesStatus;
  seriesType: SeriesType;
  runtimeMinutes: number;
  genres: string[];
  overview: string;
  accentHue: string;
  posterKey?: string;
  seasonsCount: number;
  episodesPerSeason: number;
  seasons?: Season[];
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

export type UserRole = 'admin' | 'curator' | 'viewer';
export type DigestFrequency = 'realtime' | 'daily' | 'weekly';

export const ROLE_LABELS: Record<UserRole, string> = {
  admin: '系统管理员',
  curator: '媒体库策展',
  viewer: '只读成员',
};

export interface NotificationPrefs {
  onGrab: boolean;
  onImport: boolean;
  onUpgrade: boolean;
  onHealthIssue: boolean;
  digestFrequency: DigestFrequency;
  webhookUrl?: string;
  pendingDigestCount?: number;
  lastDigestSentAt?: string;
  lastWebhookSentAt?: string;
  lastWebhookStatus?: 'ok' | 'error' | string;
  lastWebhookDetail?: string;
}

export interface WebhookTestOutcome {
  attempted: boolean;
  ok: boolean;
  provider?: string;
  statusCode?: number;
  latencyMs?: number;
  detail: string;
}

export interface DigestFlushOutcome {
  flushedAccounts: number;
  bufferedEventsCount: number;
  frequency: DigestFrequency;
  summaryTitle: string;
  summaryMessage: string;
  webhook: WebhookTestOutcome;
}

export interface UserSessionDevice {
  id: string;
  device: string;
  client: string;
  location: string;
  ip: string;
  createdAt?: string;
  lastActive: string;
  current: boolean;
}

export type ThemeMode = 'light' | 'dark' | 'system';
export type AccentTheme =
  | 'sky'
  | 'indigo'
  | 'violet'
  | 'emerald'
  | 'amber'
  | 'rose';

export interface UserProfile {
  id: string;
  username: string;
  displayName: string;
  email: string;
  role: UserRole;
  bio: string;
  timezone: string;
  language: string;
  themeMode?: ThemeMode;
  accentTheme?: AccentTheme;
  defaultQualityProfileId: string;
  avatarInitials: string;
  avatarHue: string;
  createdAt: string;
  lastLoginAt: string;
  twoFactorEnabled: boolean;
  apiKey: string;
  apiKeyCreatedAt: string;
  notifications: NotificationPrefs;
  sessions: UserSessionDevice[];
}

export interface RssIndexerCursor {
  indexerId: string;
  indexerName: string;
  etag?: string;
  lastModified?: string;
  lastTopFingerprint?: string;
  lastPublishedUnix?: number;
  lastSyncedAt?: string;
  lastSyncedUnix?: number;
  lastTotalItems: number;
  lastNewItems: number;
  lastMatchedItems: number;
  lastGrabbedItems: number;
  notModified304?: boolean;
  latencyMs?: number;
  lastError?: string;
}

export interface RssGrabbedItemSummary {
  seriesId: string;
  seriesTitle: string;
  episodeId: string;
  episodeCode: string;
  releaseTitle: string;
  indexer: string;
  quality: QualityTier;
  downloadClient: string;
  isUpgrade: boolean;
}

export interface RssIndexerSyncSummary {
  indexerId: string;
  indexerName: string;
  ok: boolean;
  notModified304?: boolean;
  totalItems: number;
  newItems: number;
  skippedSeen: number;
  matchedItems: number;
  grabbedItems: number;
  latencyMs: number;
  message?: string;
}

export interface RssSyncReport {
  runAt: string;
  trigger: 'manual' | 'scheduled' | 'full_resync' | 'reset' | string;
  durationMs: number;
  enabledRssIndexers: number;
  succeededIndexers: number;
  failedIndexers: number;
  notModifiedIndexers: number;
  totalFeedItems: number;
  incrementalNewItems: number;
  skippedSeenItems: number;
  deferredRetryItems?: number;
  matchedEpisodes: number;
  grabbedMissingCount: number;
  grabbedUpgradeCount: number;
  skippedDownloaderReason?: string;
  grabbedItems?: RssGrabbedItemSummary[];
  indexerSummaries?: RssIndexerSyncSummary[];
}

export interface RssSyncState {
  lastSyncUnix?: number;
  libraryMonitorChangedUnix?: number;
  seenItemsCount: number;
  cursors?: Record<string, RssIndexerCursor>;
  lastReport?: RssSyncReport;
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

export interface SeriesFilterOptions {
  query: string;
  statusFilter: 'all' | 'continuing' | 'ended' | 'missing' | 'unmonitored';
  genreFilter?: string;
  sortBy: 'title' | 'year' | 'rating' | 'missing' | 'size' | 'addedAt';
}

export interface SeriesComputedStats {
  totalEpisodes: number;
  monitoredEpisodes: number;
  downloadedEpisodes: number;
  missingEpisodes: number;
  downloadingEpisodes: number;
  upcomingEpisodes: number;
  sizeGB: number;
  nextAirDate: string | null;
}

export interface SetupOwnerPayload {
  username: string;
  displayName: string;
  email: string;
  password: string;
  confirmPassword: string;
}

export interface TOTPSetupPayload {
  secret: string;
  otpAuthUri: string;
  sampleCode: string;
}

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
