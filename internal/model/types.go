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
	MetadataSourceHybrid MetadataSource = "hybrid"
	MetadataSourceTMDB   MetadataSource = "tmdb"
	MetadataSourceDouban MetadataSource = "douban"
	MetadataSourceLocal  MetadataSource = "local"
)

type MetadataConfig struct {
	TmdbEnabled      bool           `json:"tmdbEnabled"`
	TmdbAPIKey       string         `json:"tmdbApiKey"`
	TmdbBaseURL      string         `json:"tmdbBaseUrl"`
	TmdbImageBaseURL string         `json:"tmdbImageBaseUrl"`
	TmdbLanguage     string         `json:"tmdbLanguage"`
	DoubanEnabled    bool           `json:"doubanEnabled"`
	DoubanBaseURL    string         `json:"doubanBaseUrl"`
	DoubanMobileURL  string         `json:"doubanMobileUrl"`
	DoubanCookie     string         `json:"doubanCookie,omitempty"`
	PreferSource     MetadataSource `json:"preferSource"`
	EnableImageProxy bool           `json:"enableImageProxy"`
	HttpProxy        string         `json:"httpProxy,omitempty"`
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
	ID               string         `json:"id"`
	Title            string         `json:"title"`
	OriginalTitle    string         `json:"originalTitle"`
	Year             int            `json:"year"`
	MediaType        string         `json:"mediaType,omitempty"` // "tv" | "movie"
	Source           MetadataSource `json:"source,omitempty"`
	TmdbID           int            `json:"tmdbId,omitempty"`
	ImdbID           string         `json:"imdbId,omitempty"`
	DoubanID         string         `json:"doubanId,omitempty"`
	PosterURL        string         `json:"posterUrl,omitempty"`
	BackdropURL      string         `json:"backdropUrl,omitempty"`
	Rating           float64        `json:"rating,omitempty"`
	DoubanRating     float64        `json:"doubanRating,omitempty"`
	VoteCount        int            `json:"voteCount,omitempty"`
	Cast             []string       `json:"cast,omitempty"`
	Directors        []string       `json:"directors,omitempty"`
	OriginCountry    string         `json:"originCountry,omitempty"`
	Network          string         `json:"network"`
	Status           SeriesStatus   `json:"status"`
	SeriesType       SeriesType     `json:"seriesType"`
	Monitored        bool           `json:"monitored"`
	QualityProfileID string         `json:"qualityProfileId"`
	RootFolder       string         `json:"rootFolder"`
	RuntimeMinutes   int            `json:"runtimeMinutes"`
	Genres           []string       `json:"genres"`
	Tags             []string       `json:"tags,omitempty"`
	Overview         string         `json:"overview"`
	PosterKey        string         `json:"posterKey"`
	AccentHue        string         `json:"accentHue"`
	AddedAt          string         `json:"addedAt"`
	LastRefreshedAt  string         `json:"lastRefreshedAt,omitempty"`
	Seasons          []Season       `json:"seasons"`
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
	SeedRatioLimit           float64  `json:"seedRatioLimit,omitempty"`
	SeedTimeLimitMinutes     int      `json:"seedTimeLimitMinutes,omitempty"`
	RemoveCompletedDownloads bool     `json:"removeCompletedDownloads"`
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
	ID           string  `json:"id"`
	Path         string  `json:"path"`
	FreeSpaceGB  float64 `json:"freeSpaceGB"`
	TotalSpaceGB float64 `json:"totalSpaceGB"`
	Accessible   bool    `json:"accessible"`
	IsSimulated  bool    `json:"isSimulated"`
}

const (
	DefaultSeriesFolderFormat = "{Title Initial}/{Series Title}({Year})"
	DefaultSeasonFolderFormat = "Season {season:00}"
	DefaultEpisodeFormat      = "{Series Title}({Year}) - S{season:00}E{episode:00} - {Resolution}"
)

type MediaNamingConfig struct {
	RenameEpisodes           bool   `json:"renameEpisodes"`
	AutoRenameOnUpdate       bool   `json:"autoRenameOnUpdate"`
	AutoRenameOnScan         bool   `json:"autoRenameOnScan"`
	RenameSidecarFiles       bool   `json:"renameSidecarFiles"`
	SeriesFolderFormat       string `json:"seriesFolderFormat"`
	StandardEpisodeFormat    string `json:"standardEpisodeFormat"`
	AnimeEpisodeFormat       string `json:"animeEpisodeFormat"`
	DailyEpisodeFormat       string `json:"dailyEpisodeFormat"`
	SeasonFolderFormat       string `json:"seasonFolderFormat"`
	ReplaceIllegalCharacters bool   `json:"replaceIllegalCharacters"`
	CreateEmptySeriesFolders bool   `json:"createEmptySeriesFolders"`
}

type AutomationConfig struct {
	AutoDownloadSimulation bool `json:"autoDownloadSimulation"`
	AutoImportCompleted    bool `json:"autoImportCompleted"`
	RssSyncIntervalMinutes int  `json:"rssSyncIntervalMinutes"`
	MinSeeders             int  `json:"minSeeders"`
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
	ID           string      `json:"id"`
	Title        string      `json:"title"`
	Indexer      string      `json:"indexer"`
	Protocol     string      `json:"protocol"`
	Quality      QualityTier `json:"quality"`
	SizeGB       float64     `json:"sizeGB"`
	Seeders      int         `json:"seeders"`
	Leechers     int         `json:"leechers"`
	SeedersKnown bool        `json:"seedersKnown"`
	AgeHours     int         `json:"ageHours"`
	PublishedAt  string      `json:"publishedAt,omitempty"`
	Language     string      `json:"language"`
	ReleaseGroup string      `json:"releaseGroup"`
	DownloadURL  string      `json:"downloadUrl,omitempty"`
	MagnetURL    string      `json:"magnetUrl,omitempty"`
	InfoHash     string      `json:"infoHash,omitempty"`
	PageURL      string      `json:"pageUrl,omitempty"`
	Score        int         `json:"score"`
	IsUpgrade    bool        `json:"isUpgrade"`
	Rejections   []string    `json:"rejections"`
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
	CatalogID         string         `json:"catalogId"`
	Title             string         `json:"title"`
	OriginalTitle     string         `json:"originalTitle"`
	Year              int            `json:"year"`
	MediaType         string         `json:"mediaType,omitempty"` // "tv" | "movie"
	Source            MetadataSource `json:"source,omitempty"`
	TmdbID            int            `json:"tmdbId,omitempty"`
	ImdbID            string         `json:"imdbId,omitempty"`
	DoubanID          string         `json:"doubanId,omitempty"`
	PosterURL         string         `json:"posterUrl,omitempty"`
	BackdropURL       string         `json:"backdropUrl,omitempty"`
	Rating            float64        `json:"rating,omitempty"`
	DoubanRating      float64        `json:"doubanRating,omitempty"`
	VoteCount         int            `json:"voteCount,omitempty"`
	Cast              []string       `json:"cast,omitempty"`
	Directors         []string       `json:"directors,omitempty"`
	OriginCountry     string         `json:"originCountry,omitempty"`
	Network           string         `json:"network"`
	Status            SeriesStatus   `json:"status"`
	SeriesType        SeriesType     `json:"seriesType"`
	RuntimeMinutes    int            `json:"runtimeMinutes"`
	Genres            []string       `json:"genres"`
	Overview          string         `json:"overview"`
	AccentHue         string         `json:"accentHue"`
	PosterKey         string         `json:"posterKey,omitempty"`
	SeasonsCount      int            `json:"seasonsCount"`
	EpisodesPerSeason int            `json:"episodesPerSeason"`
	Seasons           []Season       `json:"seasons,omitempty"`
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
	ID       string `json:"id"`
	Source   string `json:"source"`
	Severity string `json:"severity"` // "warning" | "error" | "ok"
	Message  string `json:"message"`
	Action   string `json:"action,omitempty"`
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
	OnGrab          bool            `json:"onGrab"`
	OnImport        bool            `json:"onImport"`
	OnUpgrade       bool            `json:"onUpgrade"`
	OnHealthIssue   bool            `json:"onHealthIssue"`
	DigestFrequency DigestFrequency `json:"digestFrequency"`
	WebhookURL      string          `json:"webhookUrl,omitempty"`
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
	Profile           UserProfile `json:"profile"`
	PasswordHash      string      `json:"passwordHash"`
	TotpSecret        string      `json:"totpSecret,omitempty"`
	PendingTotpSecret string      `json:"pendingTotpSecret,omitempty"`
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
