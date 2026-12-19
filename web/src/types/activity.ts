import type { MetadataSource, QualityTier, SeriesType } from './media';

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

