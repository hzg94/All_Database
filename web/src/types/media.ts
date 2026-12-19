export type SeriesStatus = 'continuing' | 'ended' | 'upcoming';
export type SeriesType = 'standard' | 'anime' | 'daily' | 'manga';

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

export type MetadataSource =
  | 'hybrid'
  | 'tmdb'
  | 'douban'
  | 'omdb'
  | 'bangumi'
  | 'anilist'
  | 'mangadex'
  | 'local';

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
  omdbEnabled?: boolean;
  omdbApiKey?: string;
  omdbBaseUrl?: string;
  omdbStatus?: 'online' | 'offline' | string;
  omdbLatencyMs?: number;
  omdbLastMessage?: string;
  omdbLastCheckedAt?: string;
  bangumiEnabled?: boolean;
  bangumiAccessToken?: string;
  bangumiBaseUrl?: string;
  bangumiStatus?: 'online' | 'offline' | string;
  bangumiLatencyMs?: number;
  bangumiLastMessage?: string;
  bangumiLastCheckedAt?: string;
  anilistEnabled?: boolean;
  anilistBaseUrl?: string;
  anilistStatus?: 'online' | 'offline' | string;
  anilistLatencyMs?: number;
  anilistLastMessage?: string;
  anilistLastCheckedAt?: string;
  mangadexEnabled?: boolean;
  mangadexBaseUrl?: string;
  mangadexCoverBaseUrl?: string;
  mangadexStatus?: 'online' | 'offline' | string;
  mangadexLatencyMs?: number;
  mangadexLastMessage?: string;
  mangadexLastCheckedAt?: string;
  preferSource: MetadataSource;
  preferMangaSource?: MetadataSource;
  enableImageProxy: boolean;
  httpProxy?: string;
  cacheEnabled?: boolean;
  cacheTtlHours?: number;
  imageCacheTtlDays?: number;
  cacheMaxSizeMb?: number;
}

export interface MetadataExportResult {
  seriesId: string;
  mediaType: string;
  directory: string;
  filesWritten: string[];
  message: string;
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
  omdbDataEntries?: number;
  bangumiDataEntries?: number;
  anilistDataEntries?: number;
  mangadexDataEntries?: number;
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
  omdbConfigured?: boolean;
  bangumiEnabled?: boolean;
  anilistEnabled?: boolean;
  mangadexEnabled?: boolean;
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
  bangumiId?: number;
  anilistId?: number;
  mangadexId?: string;
  malId?: number;
  posterUrl?: string;
  backdropUrl?: string;
  rating?: number;
  doubanRating?: number;
  imdbRating?: number;
  rottenTomatoesRating?: number;
  metacriticScore?: number;
  bangumiRating?: number;
  anilistRating?: number;
  voteCount?: number;
  cast?: string[];
  directors?: string[];
  writers?: string[];
  authors?: string[];
  publisher?: string;
  demographic?: string;
  volumesCount?: number;
  chaptersCount?: number;
  isbn?: string;
  releaseDate?: string;
  tagline?: string;
  certification?: string;
  collectionName?: string;
  budget?: number;
  revenue?: number;
  boxOffice?: string;
  awards?: string;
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
  bangumiId?: number;
  anilistId?: number;
  mangadexId?: string;
  malId?: number;
  posterUrl?: string;
  backdropUrl?: string;
  rating?: number;
  doubanRating?: number;
  imdbRating?: number;
  rottenTomatoesRating?: number;
  metacriticScore?: number;
  bangumiRating?: number;
  anilistRating?: number;
  voteCount?: number;
  cast?: string[];
  directors?: string[];
  writers?: string[];
  authors?: string[];
  publisher?: string;
  demographic?: string;
  volumesCount?: number;
  chaptersCount?: number;
  isbn?: string;
  releaseDate?: string;
  tagline?: string;
  certification?: string;
  collectionName?: string;
  budget?: number;
  revenue?: number;
  boxOffice?: string;
  awards?: string;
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

