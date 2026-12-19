package model

// SeriesStatus represents the broadcast lifecycle of a series.
type SeriesStatus string

const (
	SeriesContinuing SeriesStatus = "continuing"
	SeriesEnded      SeriesStatus = "ended"
	SeriesUpcoming   SeriesStatus = "upcoming"
)

// SeriesType affects folder and episode naming rules.
type SeriesType string

const (
	SeriesStandard SeriesType = "standard"
	SeriesAnime    SeriesType = "anime"
	SeriesDaily    SeriesType = "daily"
	SeriesManga    SeriesType = "manga"
)

// EpisodeStatus represents the acquisition state of an episode.
type EpisodeStatus string

const (
	EpisodeDownloaded  EpisodeStatus = "downloaded"
	EpisodeMissing     EpisodeStatus = "missing"
	EpisodeDownloading EpisodeStatus = "downloading"
	EpisodeUpcoming    EpisodeStatus = "upcoming"
)

// QualityTier defines supported video quality tiers ordered by rank.
type QualityTier string

const (
	QualitySDTV        QualityTier = "SDTV"
	QualityWEBDL720p   QualityTier = "WEBDL-720p"
	QualityBluray720p  QualityTier = "Bluray-720p"
	QualityWEBDL1080p  QualityTier = "WEBDL-1080p"
	QualityBluray1080p QualityTier = "Bluray-1080p"
	QualityWEBDL2160p  QualityTier = "WEBDL-2160p"
	QualityRemux2160p  QualityTier = "Remux-2160p"
)

var AllQualityTiers = []QualityTier{
	QualitySDTV,
	QualityWEBDL720p,
	QualityBluray720p,
	QualityWEBDL1080p,
	QualityBluray1080p,
	QualityWEBDL2160p,
	QualityRemux2160p,
}

var QualityRank = map[QualityTier]int{
	QualitySDTV:        1,
	QualityWEBDL720p:   2,
	QualityBluray720p:  3,
	QualityWEBDL1080p:  4,
	QualityBluray1080p: 5,
	QualityWEBDL2160p:  6,
	QualityRemux2160p:  7,
}

type MonitorStrategy string

const (
	MonitorAll     MonitorStrategy = "all"
	MonitorFuture  MonitorStrategy = "future"
	MonitorMissing MonitorStrategy = "missing"
	MonitorNone    MonitorStrategy = "none"
)

type MetadataSource string

const (
	MetadataSourceHybrid   MetadataSource = "hybrid"
	MetadataSourceTMDB     MetadataSource = "tmdb"
	MetadataSourceDouban   MetadataSource = "douban"
	MetadataSourceOMDb     MetadataSource = "omdb"
	MetadataSourceBangumi  MetadataSource = "bangumi"
	MetadataSourceAniList  MetadataSource = "anilist"
	MetadataSourceMangaDex MetadataSource = "mangadex"
	MetadataSourceLocal    MetadataSource = "local"
)

type MetadataConfig struct {
	TmdbEnabled           bool           `json:"tmdbEnabled"`
	TmdbAPIKey            string         `json:"tmdbApiKey"`
	TmdbBaseURL           string         `json:"tmdbBaseUrl"`
	TmdbImageBaseURL      string         `json:"tmdbImageBaseUrl"`
	TmdbLanguage          string         `json:"tmdbLanguage"`
	TmdbStatus            string         `json:"tmdbStatus,omitempty"`
	TmdbLatencyMs         int            `json:"tmdbLatencyMs,omitempty"`
	TmdbLastMessage       string         `json:"tmdbLastMessage,omitempty"`
	TmdbLastCheckedAt     string         `json:"tmdbLastCheckedAt,omitempty"`
	DoubanEnabled         bool           `json:"doubanEnabled"`
	DoubanBaseURL         string         `json:"doubanBaseUrl"`
	DoubanMobileURL       string         `json:"doubanMobileUrl"`
	DoubanCookie          string         `json:"doubanCookie,omitempty"`
	DoubanStatus          string         `json:"doubanStatus,omitempty"`
	DoubanLatencyMs       int            `json:"doubanLatencyMs,omitempty"`
	DoubanLastMessage     string         `json:"doubanLastMessage,omitempty"`
	DoubanLastCheckedAt   string         `json:"doubanLastCheckedAt,omitempty"`
	OmdbEnabled           bool           `json:"omdbEnabled"`
	OmdbAPIKey            string         `json:"omdbApiKey,omitempty"`
	OmdbBaseURL           string         `json:"omdbBaseUrl,omitempty"`
	OmdbStatus            string         `json:"omdbStatus,omitempty"`
	OmdbLatencyMs         int            `json:"omdbLatencyMs,omitempty"`
	OmdbLastMessage       string         `json:"omdbLastMessage,omitempty"`
	OmdbLastCheckedAt     string         `json:"omdbLastCheckedAt,omitempty"`
	BangumiEnabled        bool           `json:"bangumiEnabled"`
	BangumiAccessToken    string         `json:"bangumiAccessToken,omitempty"`
	BangumiBaseURL        string         `json:"bangumiBaseUrl,omitempty"`
	BangumiStatus         string         `json:"bangumiStatus,omitempty"`
	BangumiLatencyMs      int            `json:"bangumiLatencyMs,omitempty"`
	BangumiLastMessage    string         `json:"bangumiLastMessage,omitempty"`
	BangumiLastCheckedAt  string         `json:"bangumiLastCheckedAt,omitempty"`
	AniListEnabled        bool           `json:"anilistEnabled"`
	AniListBaseURL        string         `json:"anilistBaseUrl,omitempty"`
	AniListStatus         string         `json:"anilistStatus,omitempty"`
	AniListLatencyMs      int            `json:"anilistLatencyMs,omitempty"`
	AniListLastMessage    string         `json:"anilistLastMessage,omitempty"`
	AniListLastCheckedAt  string         `json:"anilistLastCheckedAt,omitempty"`
	MangaDexEnabled       bool           `json:"mangadexEnabled"`
	MangaDexBaseURL       string         `json:"mangadexBaseUrl,omitempty"`
	MangaDexCoverBaseURL  string         `json:"mangadexCoverBaseUrl,omitempty"`
	MangaDexStatus        string         `json:"mangadexStatus,omitempty"`
	MangaDexLatencyMs     int            `json:"mangadexLatencyMs,omitempty"`
	MangaDexLastMessage   string         `json:"mangadexLastMessage,omitempty"`
	MangaDexLastCheckedAt string         `json:"mangadexLastCheckedAt,omitempty"`
	PreferSource          MetadataSource `json:"preferSource"`
	PreferMangaSource     MetadataSource `json:"preferMangaSource,omitempty"`
	EnableImageProxy      bool           `json:"enableImageProxy"`
	HttpProxy             string         `json:"httpProxy,omitempty"`
	CacheEnabled          *bool          `json:"cacheEnabled,omitempty"`
	CacheTTLHours         int            `json:"cacheTtlHours,omitempty"`
	ImageCacheTTLDays     int            `json:"imageCacheTtlDays,omitempty"`
	CacheMaxSizeMB        int            `json:"cacheMaxSizeMb,omitempty"`
}

// MetadataCacheEntryInfo describes a single cached metadata payload or image artifact.
type MetadataCacheEntryInfo struct {
	Key        string `json:"key"`
	Kind       string `json:"kind"`     // "data" | "image"
	Category   string `json:"category"` // "search" | "trending" | "detail" | "imdb" | "hydrate" | "image"
	Source     string `json:"source"`   // "tmdb" | "douban" | "hybrid" | "image"
	Label      string `json:"label"`
	SizeBytes  int64  `json:"sizeBytes"`
	CreatedAt  string `json:"createdAt"`
	ExpiresAt  string `json:"expiresAt"`
	LastAccess string `json:"lastAccess"`
	InMemory   bool   `json:"inMemory"`
	Expired    bool   `json:"expired"`
}

// MetadataCacheStats summarizes L1 memory + L2 persistent disk metadata and poster cache usage.
type MetadataCacheStats struct {
	Enabled            bool                     `json:"enabled"`
	Persistent         bool                     `json:"persistent"`
	CacheDir           string                   `json:"cacheDir,omitempty"`
	TTLHours           int                      `json:"ttlHours"`
	ImageTTLDays       int                      `json:"imageTtlDays"`
	MaxSizeMB          int                      `json:"maxSizeMb"`
	DataEntries        int                      `json:"dataEntries"`
	ImageEntries       int                      `json:"imageEntries"`
	MemoryDataEntries  int                      `json:"memoryDataEntries"`
	MemoryImageEntries int                      `json:"memoryImageEntries"`
	MemoryImageBytes   int64                    `json:"memoryImageBytes"`
	DataSizeBytes      int64                    `json:"dataSizeBytes"`
	ImageSizeBytes     int64                    `json:"imageSizeBytes"`
	TotalSizeBytes     int64                    `json:"totalSizeBytes"`
	ExpiredEntries     int                      `json:"expiredEntries"`
	TmdbDataEntries     int                      `json:"tmdbDataEntries"`
	DoubanDataEntries   int                      `json:"doubanDataEntries"`
	OmdbDataEntries     int                      `json:"omdbDataEntries,omitempty"`
	BangumiDataEntries  int                      `json:"bangumiDataEntries,omitempty"`
	AniListDataEntries  int                      `json:"anilistDataEntries,omitempty"`
	MangaDexDataEntries int                      `json:"mangadexDataEntries,omitempty"`
	HybridDataEntries   int                      `json:"hybridDataEntries"`
	Hits               int64                    `json:"hits"`
	MemoryHits         int64                    `json:"memoryHits"`
	DiskHits           int64                    `json:"diskHits"`
	Misses             int64                    `json:"misses"`
	HitRatePercent     float64                  `json:"hitRatePercent"`
	LastWarmedAt       string                   `json:"lastWarmedAt,omitempty"`
	LastPrunedAt       string                   `json:"lastPrunedAt,omitempty"`
	LastClearedAt      string                   `json:"lastClearedAt,omitempty"`
	RecentEntries      []MetadataCacheEntryInfo `json:"recentEntries,omitempty"`
}

// MetadataCacheClearResult reports entries removed and bytes freed by a manual cache clear.
type MetadataCacheClearResult struct {
	Scope          string             `json:"scope"` // "all" | "data" | "images"
	RemovedEntries int                `json:"removedEntries"`
	FreedBytes     int64              `json:"freedBytes"`
	Message        string             `json:"message"`
	Stats          MetadataCacheStats `json:"stats"`
}

// MetadataCachePruneResult reports expired or quota-evicted entries cleaned from cache.
type MetadataCachePruneResult struct {
	RemovedExpired int                `json:"removedExpired"`
	EvictedForCap  int                `json:"evictedForCap"`
	FreedBytes     int64              `json:"freedBytes"`
	Message        string             `json:"message"`
	Stats          MetadataCacheStats `json:"stats"`
}

// MetadataCacheWarmResult reports metadata and poster pre-warming progress for library series.
type MetadataCacheWarmResult struct {
	TotalSeries    int                `json:"totalSeries"`
	MetadataWarmed int                `json:"metadataWarmed"`
	ImagesWarmed   int                `json:"imagesWarmed"`
	FailedCount    int                `json:"failedCount"`
	DurationMs     int                `json:"durationMs"`
	Message        string             `json:"message"`
	Stats          MetadataCacheStats `json:"stats"`
}

type Episode struct {
	ID            string        `json:"id"`
	SeasonNumber  int           `json:"seasonNumber"`
	EpisodeNumber int           `json:"episodeNumber"`
	Title         string        `json:"title"`
	AirDate       string        `json:"airDate"` // YYYY-MM-DD
	Overview      string        `json:"overview,omitempty"`
	StillURL      string        `json:"stillUrl,omitempty"`
	Rating        float64       `json:"rating,omitempty"`
	Monitored     bool          `json:"monitored"`
	Status        EpisodeStatus `json:"status"`
	Quality       QualityTier   `json:"quality,omitempty"`
	SizeGB        float64       `json:"sizeGB,omitempty"`
	ReleaseGroup  string        `json:"releaseGroup,omitempty"`
	FilePath      string        `json:"filePath,omitempty"`
	ManualInPlace bool          `json:"manualInPlace,omitempty"`
}

type Season struct {
	SeasonNumber int       `json:"seasonNumber"`
	Title        string    `json:"title,omitempty"`
	Overview     string    `json:"overview,omitempty"`
	PosterURL    string    `json:"posterUrl,omitempty"`
	AirDate      string    `json:"airDate,omitempty"`
	Monitored    bool      `json:"monitored"`
	Episodes     []Episode `json:"episodes"`
}

type Series struct {
	ID                   string         `json:"id"`
	Title                string         `json:"title"`
	OriginalTitle        string         `json:"originalTitle"`
	Year                 int            `json:"year"`
	MediaType            string         `json:"mediaType,omitempty"` // "tv" | "movie" | "manga"
	Source               MetadataSource `json:"source,omitempty"`
	TmdbID               int            `json:"tmdbId,omitempty"`
	ImdbID               string         `json:"imdbId,omitempty"`
	DoubanID             string         `json:"doubanId,omitempty"`
	BangumiID            int            `json:"bangumiId,omitempty"`
	AniListID            int            `json:"anilistId,omitempty"`
	MangaDexID           string         `json:"mangadexId,omitempty"`
	MalID                int            `json:"malId,omitempty"`
	PosterURL            string         `json:"posterUrl,omitempty"`
	BackdropURL          string         `json:"backdropUrl,omitempty"`
	Rating               float64        `json:"rating,omitempty"`
	DoubanRating         float64        `json:"doubanRating,omitempty"`
	ImdbRating           float64        `json:"imdbRating,omitempty"`
	RottenTomatoesRating int            `json:"rottenTomatoesRating,omitempty"`
	MetacriticScore      int            `json:"metacriticScore,omitempty"`
	BangumiRating        float64        `json:"bangumiRating,omitempty"`
	AniListRating        float64        `json:"anilistRating,omitempty"`
	VoteCount            int            `json:"voteCount,omitempty"`
	ReleaseDate          string         `json:"releaseDate,omitempty"`
	Tagline              string         `json:"tagline,omitempty"`
	Certification        string         `json:"certification,omitempty"`
	CollectionName       string         `json:"collectionName,omitempty"`
	Budget               int64          `json:"budget,omitempty"`
	Revenue              int64          `json:"revenue,omitempty"`
	BoxOffice            string         `json:"boxOffice,omitempty"`
	Awards               string         `json:"awards,omitempty"`
	Writers              []string       `json:"writers,omitempty"`
	Authors              []string       `json:"authors,omitempty"`
	Publisher            string         `json:"publisher,omitempty"`
	Demographic          string         `json:"demographic,omitempty"`
	VolumesCount         int            `json:"volumesCount,omitempty"`
	ChaptersCount        int            `json:"chaptersCount,omitempty"`
	ISBN                 string         `json:"isbn,omitempty"`
	Cast                 []string       `json:"cast,omitempty"`
	Directors            []string       `json:"directors,omitempty"`
	OriginCountry        string         `json:"originCountry,omitempty"`
	Network              string         `json:"network"`
	Status               SeriesStatus   `json:"status"`
	SeriesType           SeriesType     `json:"seriesType"`
	Monitored            bool           `json:"monitored"`
	QualityProfileID     string         `json:"qualityProfileId"`
	RootFolder           string         `json:"rootFolder"`
	RuntimeMinutes       int            `json:"runtimeMinutes"`
	Genres               []string       `json:"genres"`
	Tags                 []string       `json:"tags,omitempty"`
	Overview             string         `json:"overview"`
	PosterKey            string         `json:"posterKey"`
	AccentHue            string         `json:"accentHue"`
	AddedAt              string         `json:"addedAt"`
	LastRefreshedAt      string         `json:"lastRefreshedAt,omitempty"`
	Seasons              []Season       `json:"seasons"`
}

type QualityProfile struct {
	ID               string        `json:"id"`
	Name             string        `json:"name"`
	Cutoff           QualityTier   `json:"cutoff"`
	UpgradeAllowed   bool          `json:"upgradeAllowed"`
	AllowedQualities []QualityTier `json:"allowedQualities"`
	Language         string        `json:"language"`
}

type Indexer struct {
	ID                        string   `json:"id"`
	Name                      string   `json:"name"`
	Implementation            string   `json:"implementation"` // "Torznab" | "Newznab" | "Prowlarr" | "EZTV" | "ShowRSS" | "YTS" | "Apibay" | "Nyaa" | "Mikan" | "DMHY" | "ACGRip" | "RSS"
	Protocol                  string   `json:"protocol"`       // "Torrent" | "Usenet"
	URL                       string   `json:"url"`
	APIPath                   string   `json:"apiPath"`
	APIKey                    string   `json:"apiKey,omitempty"`
	HttpProxy                 string   `json:"httpProxy,omitempty"`
	Categories                []int    `json:"categories"`
	AnimeCategories           []int    `json:"animeCategories"`
	AnimeStandardFormatSearch bool     `json:"animeStandardFormatSearch"`
	AdditionalParameters      string   `json:"additionalParameters,omitempty"`
	EnableRss                 bool     `json:"enableRss"`
	EnableAutomaticSearch     bool     `json:"enableAutomaticSearch"`
	EnableInteractiveSearch   bool     `json:"enableInteractiveSearch"`
	Priority                  int      `json:"priority"`
	DownloadClientID          string   `json:"downloadClientId,omitempty"`
	MinimumSeeders            int      `json:"minimumSeeders"`
	SeedRatio                 float64  `json:"seedRatio"`
	SeedTimeMinutes           int      `json:"seedTimeMinutes"`
	SeasonPackSeedTimeMinutes int      `json:"seasonPackSeedTimeMinutes"`
	FreeleechOnly             bool     `json:"freeleechOnly"`
	RequiredFlags             []string `json:"requiredFlags,omitempty"`
	UsenetDelayMinutes        int      `json:"usenetDelayMinutes"`
	QueryLimit                int      `json:"queryLimit"`
	GrabLimit                 int      `json:"grabLimit"`
	VerifySsl                 bool     `json:"verifySsl"`
	TimeoutSeconds            int      `json:"timeoutSeconds"`
	Tags                      []string `json:"tags,omitempty"`
	Status                    string   `json:"status"` // "online" | "unverified" | "warning" | "offline"
	LastCheckedAt             string   `json:"lastCheckedAt,omitempty"`
	LatencyMs                 int      `json:"latencyMs,omitempty"`
	LastMessage               string   `json:"lastMessage,omitempty"`
}

// PublicIndexerPreset describes a built-in real public indexer template selectable in the one-click import modal.
type PublicIndexerPreset struct {
	ID          string  `json:"id"`
	Category    string  `json:"category"` // "tv" | "movie" | "all" | "anime"
	Region      string  `json:"region"`   // "cn" | "global"
	NeedsProxy  bool    `json:"needsProxy"`
	Recommended bool    `json:"recommended"`
	Subtitle    string  `json:"subtitle"`
	SampleQuery string  `json:"sampleQuery,omitempty"`
	Indexer     Indexer `json:"indexer"`
}

// PublicIndexerProbeOutcome captures the real live HTTP handshake result for a single preset during batch probe/import.
type PublicIndexerProbeOutcome struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	OK           bool     `json:"ok"`
	Status       string   `json:"status"`
	LatencyMs    int      `json:"latencyMs"`
	Detail       string   `json:"detail"`
	ResolvedURL  string   `json:"resolvedUrl,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type DownloadClient struct {
	ID                       string   `json:"id"`
	Name                     string   `json:"name"`
	Implementation           string   `json:"implementation"` // "qBittorrent" | "Transmission" | "Deluge" | "rTorrent" | "Aria2" | "SABnzbd" | "NZBGet"
	Protocol                 string   `json:"protocol,omitempty"` // "Torrent" | "Usenet"
	Host                     string   `json:"host"`
	Port                     int      `json:"port"`
	UseSSL                   bool     `json:"useSsl"`
	SkipCertVerify           bool     `json:"skipCertVerify,omitempty"`
	URLBase                  string   `json:"urlBase,omitempty"`
	Username                 string   `json:"username,omitempty"`
	Password                 string   `json:"password,omitempty"`
	APIKey                   string   `json:"apiKey,omitempty"`
	Category                 string   `json:"category"`
	AnimeCategory            string   `json:"animeCategory,omitempty"`
	Tags                     []string `json:"tags,omitempty"`
	SavePath                 string   `json:"savePath,omitempty"`
	RemotePath               string   `json:"remotePath,omitempty"`
	LocalPath                string   `json:"localPath,omitempty"`
	InitialState             string   `json:"initialState,omitempty"`   // "start" | "forceStart" | "paused"
	ContentLayout            string   `json:"contentLayout,omitempty"`  // "original" | "subfolder" | "noSubfolder"
	RecentPriority           string   `json:"recentPriority,omitempty"` // "default" | "first"
	SequentialOrder          bool     `json:"sequentialOrder,omitempty"`
	FirstAndLastPiece        bool     `json:"firstAndLastPiece,omitempty"`
	DontSaveTorrent          bool     `json:"dontSaveTorrent,omitempty"`
	SeedRatioLimit           float64  `json:"seedRatioLimit,omitempty"`
	SeedTimeLimitMinutes     int      `json:"seedTimeLimitMinutes,omitempty"`
	RemoveCompletedDownloads bool     `json:"removeCompletedDownloads"`
	RemoveSourceFiles        *bool    `json:"removeSourceFiles,omitempty"`
	RemoveFailedDownloads    bool     `json:"removeFailedDownloads"`
	Enabled                  bool     `json:"enabled"`
	Priority                 int      `json:"priority"`
	Status                   string   `json:"status,omitempty"` // "online" | "offline" | "unverified" | "warning"
	LatencyMs                int      `json:"latencyMs,omitempty"`
	ServerVersion            string   `json:"serverVersion,omitempty"`
	LastMessage              string   `json:"lastMessage,omitempty"`
	LastCheckedAt            string   `json:"lastCheckedAt,omitempty"`
}

type RootFolder struct {
	ID            string  `json:"id"`
	Path          string  `json:"path"`
	FreeSpaceGB   float64 `json:"freeSpaceGB"`
	TotalSpaceGB  float64 `json:"totalSpaceGB"`
	Accessible    bool    `json:"accessible"`
	Writable      bool    `json:"writable"`
	IsSimulated   bool    `json:"isSimulated"`
	LastCheckedAt string  `json:"lastCheckedAt,omitempty"`
	LastMessage   string  `json:"lastMessage,omitempty"`
}

const (
	DefaultSeriesFolderFormat    = "{Title Initial}/{Series Title}({Year})"
	DefaultSeasonFolderFormat    = "Season {season:00}"
	DefaultEpisodeFormat         = "{Series Title}({Year}) - S{season:00}E{episode:00} - {Resolution}"
	DefaultMovieFolderFormat     = "{Title Initial}/{Series Title}({Year})"
	DefaultMovieFileFormat       = "{Series Title}({Year}) - {Resolution}"
	DefaultMangaFolderFormat     = "{Title Initial}/{Series Title}({Year})"
	DefaultMangaChapterFormat    = "{Series Title} - Vol.{volume:00} Ch.{chapter:000}"
	DefaultFolderCleanMaxDepth   = 5
	MaxFolderCleanDepthLimit     = 5
	DefaultFolderCleanArchiveDir = "archiver"
)

type MediaNamingConfig struct {
	RenameEpisodes           bool   `json:"renameEpisodes"`
	AutoRenameOnUpdate       bool   `json:"autoRenameOnUpdate"`
	AutoRenameOnScan         bool   `json:"autoRenameOnScan"`
	RenameSidecarFiles       bool   `json:"renameSidecarFiles"`
	AutoWriteMetadataFiles   bool   `json:"autoWriteMetadataFiles,omitempty"`
	SeriesFolderFormat       string `json:"seriesFolderFormat"`
	StandardEpisodeFormat    string `json:"standardEpisodeFormat"`
	AnimeEpisodeFormat       string `json:"animeEpisodeFormat"`
	DailyEpisodeFormat       string `json:"dailyEpisodeFormat"`
	SeasonFolderFormat       string `json:"seasonFolderFormat"`
	MovieFolderFormat        string `json:"movieFolderFormat,omitempty"`
	MovieFileFormat          string `json:"movieFileFormat,omitempty"`
	MangaFolderFormat        string `json:"mangaFolderFormat,omitempty"`
	MangaChapterFormat       string `json:"mangaChapterFormat,omitempty"`
	ReplaceIllegalCharacters bool   `json:"replaceIllegalCharacters"`
	CreateEmptySeriesFolders bool   `json:"createEmptySeriesFolders"`
	AutoCleanFolders         bool   `json:"autoCleanFolders"`
	CleanMaxDepth            int    `json:"cleanMaxDepth,omitempty"`
	CleanArchiveDir          string `json:"cleanArchiveDir,omitempty"`
}

// MetadataExportResult reports sidecar NFO / ComicInfo.xml / series.json files written for a library work.
type MetadataExportResult struct {
	SeriesID     string   `json:"seriesId"`
	MediaType    string   `json:"mediaType"`
	Directory    string   `json:"directory"`
	FilesWritten []string `json:"filesWritten"`
	Message      string   `json:"message"`
}

type AutomationConfig struct {
	AutoDownloadSimulation     bool `json:"autoDownloadSimulation"`
	AutoImportCompleted        bool `json:"autoImportCompleted"`
	RssSyncIntervalMinutes     int  `json:"rssSyncIntervalMinutes"`
	HealthCheckIntervalMinutes int  `json:"healthCheckIntervalMinutes"`
	MinSeeders                 int  `json:"minSeeders"`
}

type QueueItem struct {
	ID               string      `json:"id"`
	SeriesID         string      `json:"seriesId"`
	SeriesTitle      string      `json:"seriesTitle"`
	EpisodeID        string      `json:"episodeId"`
	SeasonNumber     int         `json:"seasonNumber"`
	EpisodeNumber    int         `json:"episodeNumber"`
	EpisodeTitle     string      `json:"episodeTitle"`
	ReleaseTitle     string      `json:"releaseTitle"`
	Quality          QualityTier `json:"quality"`
	Protocol         string      `json:"protocol"`
	Indexer          string      `json:"indexer"`
	DownloadClient   string      `json:"downloadClient"`
	DownloadClientID string      `json:"downloadClientId,omitempty"`
	ExternalID       string      `json:"externalId,omitempty"`
	InfoHash         string      `json:"infoHash,omitempty"`
	MagnetURL        string      `json:"magnetUrl,omitempty"`
	DownloadURL      string      `json:"downloadUrl,omitempty"`
	ClientTaskName   string      `json:"clientTaskName,omitempty"`
	TaskFiles        []string    `json:"taskFiles,omitempty"`
	ContentPath      string      `json:"contentPath,omitempty"`
	SavePath         string      `json:"savePath,omitempty"`
	ClientState      string      `json:"clientState,omitempty"`
	SizeGB           float64     `json:"sizeGB"`
	Progress         float64     `json:"progress"` // 0-100
	SpeedMBps        float64     `json:"speedMBps"`
	EtaMinutes       int         `json:"etaMinutes"`
	Status           string      `json:"status"` // "downloading" | "paused" | "queued" | "completed" | "failed"
	ErrorMessage     string      `json:"errorMessage,omitempty"`
	AddedAt          string      `json:"addedAt"`
}

type HistoryEventType string

const (
	HistoryGrabbed  HistoryEventType = "grabbed"
	HistoryImported HistoryEventType = "imported"
	HistoryUpgraded HistoryEventType = "upgraded"
	HistoryRenamed  HistoryEventType = "renamed"
	HistoryFailed   HistoryEventType = "failed"
	HistoryDeleted  HistoryEventType = "deleted"
)

type HistoryRecord struct {
	ID             string           `json:"id"`
	SeriesID       string           `json:"seriesId"`
	SeriesTitle    string           `json:"seriesTitle"`
	SeasonNumber   int              `json:"seasonNumber"`
	EpisodeNumber  int              `json:"episodeNumber"`
	EpisodeTitle   string           `json:"episodeTitle"`
	EventType      HistoryEventType `json:"eventType"`
	Quality        QualityTier      `json:"quality"`
	SourceTitle    string           `json:"sourceTitle"`
	Indexer        string           `json:"indexer,omitempty"`
	DownloadClient string           `json:"downloadClient,omitempty"`
	Timestamp      string           `json:"timestamp"`
	Details        string           `json:"details"`
}

type BlocklistItem struct {
	ID          string      `json:"id"`
	SeriesID    string      `json:"seriesId"`
	SeriesTitle string      `json:"seriesTitle"`
	EpisodeCode string      `json:"episodeCode"`
	SourceTitle string      `json:"sourceTitle"`
	Quality     QualityTier `json:"quality"`
	Indexer     string      `json:"indexer"`
	Reason      string      `json:"reason"`
	BlockedAt   string      `json:"blockedAt"`
}

type ReleaseCandidate struct {
	ID            string      `json:"id"`
	GUID          string      `json:"guid,omitempty"`
	Title         string      `json:"title"`
	Indexer       string      `json:"indexer"`
	Protocol      string      `json:"protocol"`
	Quality       QualityTier `json:"quality"`
	SizeGB        float64     `json:"sizeGB"`
	Seeders       int         `json:"seeders"`
	Leechers      int         `json:"leechers"`
	SeedersKnown  bool        `json:"seedersKnown"`
	Freeleech     bool        `json:"freeleech,omitempty"`
	AgeHours      int         `json:"ageHours"`
	PublishedAt   string      `json:"publishedAt,omitempty"`
	PublishedUnix int64       `json:"publishedUnix,omitempty"`
	Language      string      `json:"language"`
	ReleaseGroup  string      `json:"releaseGroup"`
	DownloadURL   string      `json:"downloadUrl,omitempty"`
	MagnetURL     string      `json:"magnetUrl,omitempty"`
	InfoHash      string      `json:"infoHash,omitempty"`
	PageURL       string      `json:"pageUrl,omitempty"`
	Score         int         `json:"score"`
	IsUpgrade     bool        `json:"isUpgrade"`
	Rejections    []string    `json:"rejections"`
}

type IndexerQueryDiag struct {
	IndexerID      string `json:"indexerId"`
	IndexerName    string `json:"indexerName"`
	Implementation string `json:"implementation"`
	Query          string `json:"query"`
	Endpoint       string `json:"endpoint,omitempty"`
	Count          int    `json:"count"`
	LatencyMs      int    `json:"latencyMs"`
	OK             bool   `json:"ok"`
	Message        string `json:"message,omitempty"`
}

type CatalogSeriesItem struct {
	CatalogID            string         `json:"catalogId"`
	Title                string         `json:"title"`
	OriginalTitle        string         `json:"originalTitle"`
	Year                 int            `json:"year"`
	MediaType            string         `json:"mediaType,omitempty"` // "tv" | "movie" | "manga"
	Source               MetadataSource `json:"source,omitempty"`
	TmdbID               int            `json:"tmdbId,omitempty"`
	ImdbID               string         `json:"imdbId,omitempty"`
	DoubanID             string         `json:"doubanId,omitempty"`
	BangumiID            int            `json:"bangumiId,omitempty"`
	AniListID            int            `json:"anilistId,omitempty"`
	MangaDexID           string         `json:"mangadexId,omitempty"`
	MalID                int            `json:"malId,omitempty"`
	PosterURL            string         `json:"posterUrl,omitempty"`
	BackdropURL          string         `json:"backdropUrl,omitempty"`
	Rating               float64        `json:"rating,omitempty"`
	DoubanRating         float64        `json:"doubanRating,omitempty"`
	ImdbRating           float64        `json:"imdbRating,omitempty"`
	RottenTomatoesRating int            `json:"rottenTomatoesRating,omitempty"`
	MetacriticScore      int            `json:"metacriticScore,omitempty"`
	BangumiRating        float64        `json:"bangumiRating,omitempty"`
	AniListRating        float64        `json:"anilistRating,omitempty"`
	VoteCount            int            `json:"voteCount,omitempty"`
	ReleaseDate          string         `json:"releaseDate,omitempty"`
	Tagline              string         `json:"tagline,omitempty"`
	Certification        string         `json:"certification,omitempty"`
	CollectionName       string         `json:"collectionName,omitempty"`
	Budget               int64          `json:"budget,omitempty"`
	Revenue              int64          `json:"revenue,omitempty"`
	BoxOffice            string         `json:"boxOffice,omitempty"`
	Awards               string         `json:"awards,omitempty"`
	Writers              []string       `json:"writers,omitempty"`
	Authors              []string       `json:"authors,omitempty"`
	Publisher            string         `json:"publisher,omitempty"`
	Demographic          string         `json:"demographic,omitempty"`
	VolumesCount         int            `json:"volumesCount,omitempty"`
	ChaptersCount        int            `json:"chaptersCount,omitempty"`
	ISBN                 string         `json:"isbn,omitempty"`
	Cast                 []string       `json:"cast,omitempty"`
	Directors            []string       `json:"directors,omitempty"`
	OriginCountry        string         `json:"originCountry,omitempty"`
	Network              string         `json:"network"`
	Status               SeriesStatus   `json:"status"`
	SeriesType           SeriesType     `json:"seriesType"`
	RuntimeMinutes       int            `json:"runtimeMinutes"`
	Genres               []string       `json:"genres"`
	Overview             string         `json:"overview"`
	AccentHue            string         `json:"accentHue"`
	PosterKey            string         `json:"posterKey,omitempty"`
	SeasonsCount         int            `json:"seasonsCount"`
	EpisodesPerSeason    int            `json:"episodesPerSeason"`
	Seasons              []Season       `json:"seasons,omitempty"`
}

type NotificationItem struct {
	ID        string `json:"id"`
	Category  string `json:"category"` // "grab" | "import" | "upgrade" | "health" | "system"
	Title     string `json:"title"`
	Message   string `json:"message"`
	SeriesID  string `json:"seriesId,omitempty"`
	Timestamp string `json:"timestamp"`
	Read      bool   `json:"read"`
}

type HealthCheckItem struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	Target     string `json:"target,omitempty"`
	Severity   string `json:"severity"` // "warning" | "error" | "ok"
	Message    string `json:"message"`
	Action     string `json:"action,omitempty"`
	LatencyMs  int    `json:"latencyMs,omitempty"`
	CheckedAt  string `json:"checkedAt,omitempty"`
	LiveProbed bool   `json:"liveProbed,omitempty"`
}

type HealthCheckComponentProbe struct {
	Category  string `json:"category"` // "indexer" | "download_client" | "root_folder" | "metadata" | "ai" | "database"
	ID        string `json:"id"`
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	Status    string `json:"status"` // "online" | "offline" | "skipped" | "warning"
	LatencyMs int    `json:"latencyMs,omitempty"`
	Detail    string `json:"detail,omitempty"`
	CheckedAt string `json:"checkedAt"`
}

type HealthCheckReport struct {
	CheckedAt    string                      `json:"checkedAt"`
	DurationMs   int                         `json:"durationMs"`
	TotalProbed  int                         `json:"totalProbed"`
	OnlineCount  int                         `json:"onlineCount"`
	OfflineCount int                         `json:"offlineCount"`
	IssueCount   int                         `json:"issueCount"`
	ErrorCount   int                         `json:"errorCount"`
	WarningCount int                         `json:"warningCount"`
	Summary      string                      `json:"summary"`
	Probes       []HealthCheckComponentProbe `json:"probes"`
	Checks       []HealthCheckItem           `json:"checks"`
}

type ScheduledTaskInfo struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	IntervalMinutes int    `json:"intervalMinutes"`
	LastRunAt       string `json:"lastRunAt"`
	LastResult      string `json:"lastResult"`
	Running         bool   `json:"running"`
}

type SystemStatus struct {
	Version        string              `json:"version"`
	GoVersion      string              `json:"goVersion"`
	StorageEngine  string              `json:"storageEngine"`
	DatabasePath   string              `json:"databasePath"`
	UptimeSeconds  int64               `json:"uptimeSeconds"`
	StartedAt      string              `json:"startedAt"`
	ServerTime     string              `json:"serverTime"`
	HealthChecks   []HealthCheckItem   `json:"healthChecks"`
	ScheduledTasks []ScheduledTaskInfo `json:"scheduledTasks"`
	MetadataCache  *MetadataCacheStats `json:"metadataCache,omitempty"`
}

type UserRole string

const (
	RoleAdmin   UserRole = "admin"
	RoleCurator UserRole = "curator"
	RoleViewer  UserRole = "viewer"
)

type DigestFrequency string

const (
	DigestRealtime DigestFrequency = "realtime"
	DigestDaily    DigestFrequency = "daily"
	DigestWeekly   DigestFrequency = "weekly"
)

type NotificationPrefs struct {
	OnGrab             bool            `json:"onGrab"`
	OnImport           bool            `json:"onImport"`
	OnUpgrade          bool            `json:"onUpgrade"`
	OnHealthIssue      bool            `json:"onHealthIssue"`
	DigestFrequency    DigestFrequency `json:"digestFrequency"`
	WebhookURL         string          `json:"webhookUrl,omitempty"`
	PendingDigestCount int             `json:"pendingDigestCount,omitempty"`
	LastDigestSentAt   string          `json:"lastDigestSentAt,omitempty"`
	LastWebhookSentAt  string          `json:"lastWebhookSentAt,omitempty"`
	LastWebhookStatus  string          `json:"lastWebhookStatus,omitempty"` // "ok" | "error" | ""
	LastWebhookDetail  string          `json:"lastWebhookDetail,omitempty"`
}

type DigestBufferedEvent struct {
	ID        string `json:"id"`
	Category  string `json:"category"` // "grab" | "import" | "upgrade" | "health" | "system"
	Title     string `json:"title"`
	Message   string `json:"message"`
	SeriesID  string `json:"seriesId,omitempty"`
	Timestamp string `json:"timestamp"`
}

type WebhookTestOutcome struct {
	Attempted  bool   `json:"attempted"`
	OK         bool   `json:"ok"`
	Provider   string `json:"provider,omitempty"`
	StatusCode int    `json:"statusCode,omitempty"`
	LatencyMs  int    `json:"latencyMs,omitempty"`
	Detail     string `json:"detail"`
}

type DigestFlushOutcome struct {
	FlushedAccounts     int                `json:"flushedAccounts"`
	BufferedEventsCount int                `json:"bufferedEventsCount"`
	Frequency           DigestFrequency    `json:"frequency"`
	SummaryTitle        string             `json:"summaryTitle"`
	SummaryMessage      string             `json:"summaryMessage"`
	Webhook             WebhookTestOutcome `json:"webhook"`
}

type UserSessionDevice struct {
	ID         string `json:"id"`
	TokenHash  string `json:"-"`
	Device     string `json:"device"`
	Client     string `json:"client"`
	Location   string `json:"location"`
	IP         string `json:"ip"`
	CreatedAt  string `json:"createdAt"`
	LastActive string `json:"lastActive"`
	Current    bool   `json:"current"`
}

type UserProfile struct {
	ID                      string              `json:"id"`
	Username                string              `json:"username"`
	DisplayName             string              `json:"displayName"`
	Email                   string              `json:"email"`
	Role                    UserRole            `json:"role"`
	Bio                     string              `json:"bio"`
	Timezone                string              `json:"timezone"`
	Language                string              `json:"language"`
	ThemeMode               string              `json:"themeMode,omitempty"`
	AccentTheme             string              `json:"accentTheme,omitempty"`
	DefaultQualityProfileID string              `json:"defaultQualityProfileId"`
	AvatarInitials          string              `json:"avatarInitials"`
	AvatarHue               string              `json:"avatarHue"`
	CreatedAt               string              `json:"createdAt"`
	LastLoginAt             string              `json:"lastLoginAt"`
	TwoFactorEnabled        bool                `json:"twoFactorEnabled"`
	APIKey                  string              `json:"apiKey"`
	APIKeyCreatedAt         string              `json:"apiKeyCreatedAt"`
	Notifications           NotificationPrefs   `json:"notifications"`
	Sessions                []UserSessionDevice `json:"sessions"`
}

type UserAccount struct {
	Profile            UserProfile           `json:"profile"`
	PasswordHash       string                `json:"passwordHash"`
	TotpSecret         string                `json:"totpSecret,omitempty"`
	PendingTotpSecret  string                `json:"pendingTotpSecret,omitempty"`
	PendingDigest      []DigestBufferedEvent `json:"pendingDigest,omitempty"`
	LastDigestWindowID string                `json:"lastDigestWindowId,omitempty"`
}

type RssIndexerCursor struct {
	IndexerID          string `json:"indexerId"`
	IndexerName        string `json:"indexerName"`
	ETag               string `json:"etag,omitempty"`
	LastModified       string `json:"lastModified,omitempty"`
	LastTopFingerprint string `json:"lastTopFingerprint,omitempty"`
	LastPublishedUnix  int64  `json:"lastPublishedUnix,omitempty"`
	LastSyncedAt       string `json:"lastSyncedAt,omitempty"`
	LastSyncedUnix     int64  `json:"lastSyncedUnix,omitempty"`
	LastTotalItems     int    `json:"lastTotalItems"`
	LastNewItems       int    `json:"lastNewItems"`
	LastMatchedItems   int    `json:"lastMatchedItems"`
	LastGrabbedItems   int    `json:"lastGrabbedItems"`
	NotModified304     bool   `json:"notModified304,omitempty"`
	LatencyMs          int    `json:"latencyMs,omitempty"`
	LastError          string `json:"lastError,omitempty"`
}

type RssSeenItem struct {
	Fingerprint   string `json:"fingerprint"`
	IndexerID     string `json:"indexerId"`
	Title         string `json:"title,omitempty"`
	PublishedUnix int64  `json:"publishedUnix,omitempty"`
	SeenAtUnix    int64  `json:"seenAtUnix"`
}

type RssGrabbedItemSummary struct {
	SeriesID       string      `json:"seriesId"`
	SeriesTitle    string      `json:"seriesTitle"`
	EpisodeID      string      `json:"episodeId"`
	EpisodeCode    string      `json:"episodeCode"`
	ReleaseTitle   string      `json:"releaseTitle"`
	Indexer        string      `json:"indexer"`
	Quality        QualityTier `json:"quality"`
	DownloadClient string      `json:"downloadClient"`
	IsUpgrade      bool        `json:"isUpgrade"`
}

type RssIndexerSyncSummary struct {
	IndexerID      string `json:"indexerId"`
	IndexerName    string `json:"indexerName"`
	OK             bool   `json:"ok"`
	NotModified304 bool   `json:"notModified304,omitempty"`
	TotalItems     int    `json:"totalItems"`
	NewItems       int    `json:"newItems"`
	SkippedSeen    int    `json:"skippedSeen"`
	MatchedItems   int    `json:"matchedItems"`
	GrabbedItems   int    `json:"grabbedItems"`
	LatencyMs      int    `json:"latencyMs"`
	Message        string `json:"message,omitempty"`
}

type RssSyncReport struct {
	RunAt                   string                  `json:"runAt"`
	Trigger                 string                  `json:"trigger"` // "manual" | "scheduled" | "full_resync"
	DurationMs              int                     `json:"durationMs"`
	EnabledRssIndexers      int                     `json:"enabledRssIndexers"`
	SucceededIndexers       int                     `json:"succeededIndexers"`
	FailedIndexers          int                     `json:"failedIndexers"`
	NotModifiedIndexers     int                     `json:"notModifiedIndexers"`
	TotalFeedItems          int                     `json:"totalFeedItems"`
	IncrementalNewItems     int                     `json:"incrementalNewItems"`
	SkippedSeenItems        int                     `json:"skippedSeenItems"`
	DeferredRetryItems      int                     `json:"deferredRetryItems,omitempty"`
	MatchedEpisodes         int                     `json:"matchedEpisodes"`
	GrabbedMissingCount     int                     `json:"grabbedMissingCount"`
	GrabbedUpgradeCount     int                     `json:"grabbedUpgradeCount"`
	SkippedDownloaderReason string                  `json:"skippedDownloaderReason,omitempty"`
	GrabbedItems            []RssGrabbedItemSummary `json:"grabbedItems,omitempty"`
	IndexerSummaries        []RssIndexerSyncSummary `json:"indexerSummaries,omitempty"`
}

type RssSyncState struct {
	LastSyncUnix              int64                       `json:"lastSyncUnix,omitempty"`
	LibraryMonitorChangedUnix int64                       `json:"libraryMonitorChangedUnix,omitempty"`
	SeenItemsCount            int                         `json:"seenItemsCount"`
	Cursors                   map[string]RssIndexerCursor `json:"cursors,omitempty"`
	SeenItems                 []RssSeenItem               `json:"seenItems,omitempty"`
	LastReport                *RssSyncReport              `json:"lastReport,omitempty"`
}

type WorkspaceSnapshot struct {
	Series          []Series            `json:"series"`
	QualityProfiles []QualityProfile    `json:"qualityProfiles"`
	Indexers        []Indexer           `json:"indexers"`
	DownloadClients []DownloadClient    `json:"downloadClients"`
	RootFolders     []RootFolder        `json:"rootFolders"`
	Naming          MediaNamingConfig   `json:"naming"`
	Automation      AutomationConfig    `json:"automation"`
	Metadata        MetadataConfig      `json:"metadata"`
	AI              AIConfig            `json:"ai"`
	RssSync         RssSyncState        `json:"rssSync"`
	Queue           []QueueItem         `json:"queue"`
	History         []HistoryRecord     `json:"history"`
	Blocklist       []BlocklistItem     `json:"blocklist"`
	Catalog         []CatalogSeriesItem `json:"catalog"`
	Notifications   []NotificationItem  `json:"notifications"`
	ScheduledTasks  []ScheduledTaskInfo `json:"scheduledTasks"`
}

type FullDatabaseState struct {
	Workspace WorkspaceSnapshot `json:"workspace"`
	Accounts  []UserAccount     `json:"accounts"`
}

type SeriesComputedStats struct {
	TotalEpisodes       int     `json:"totalEpisodes"`
	MonitoredEpisodes   int     `json:"monitoredEpisodes"`
	DownloadedEpisodes  int     `json:"downloadedEpisodes"`
	MissingEpisodes     int     `json:"missingEpisodes"`
	DownloadingEpisodes int     `json:"downloadingEpisodes"`
	UpcomingEpisodes    int     `json:"upcomingEpisodes"`
	SizeGB              float64 `json:"sizeGB"`
	NextAirDate         string  `json:"nextAirDate,omitempty"`
}
