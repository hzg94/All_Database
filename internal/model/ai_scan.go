package model

// AIProviderType identifies the wire protocol used by the configured LLM provider.
type AIProviderType string

const (
	AIProviderOpenAI    AIProviderType = "openai"
	AIProviderAnthropic AIProviderType = "anthropic"
	AIProviderGemini    AIProviderType = "gemini"
)

// AIConfig configures the LLM service used to scan paths and recognize existing movies/series.
type AIConfig struct {
	Enabled            bool           `json:"enabled"`
	Provider           AIProviderType `json:"provider"`
	BaseURL            string         `json:"baseUrl"`
	APIKey             string         `json:"apiKey"`
	Model              string         `json:"model"`
	HttpProxy          string         `json:"httpProxy,omitempty"`
	TimeoutSeconds     int            `json:"timeoutSeconds,omitempty"`
	BatchSize          int            `json:"batchSize,omitempty"`
	AutoScanOnSchedule bool           `json:"autoScanOnSchedule,omitempty"`
	DefaultImportMode  ManualBindMode `json:"defaultImportMode,omitempty"`
	Status             string         `json:"status,omitempty"`
	LatencyMs          int            `json:"latencyMs,omitempty"`
	LastMessage        string         `json:"lastMessage,omitempty"`
	LastCheckedAt      string         `json:"lastCheckedAt,omitempty"`
}

// AIScanRequest configures a path scan & AI identification run.
type AIScanRequest struct {
	Paths            []string        `json:"paths,omitempty"`
	Recursive        bool            `json:"recursive"`
	MaxDepth         int             `json:"maxDepth,omitempty"`
	MaxFiles         int             `json:"maxFiles,omitempty"`
	SkipBound        bool            `json:"skipBound"`
	SkipSamples      bool            `json:"skipSamples"`
	MinFileSizeMB    float64         `json:"minFileSizeMB,omitempty"`
	OneByOne         bool            `json:"oneByOne,omitempty"`
	ImportMode       ManualBindMode  `json:"importMode,omitempty"`
	TargetRootFolder string          `json:"targetRootFolder,omitempty"`
	QualityProfileID string          `json:"qualityProfileId,omitempty"`
	MonitorStrategy  MonitorStrategy `json:"monitorStrategy,omitempty"`
	MatchMetadata    bool            `json:"matchMetadata"`
	AutoImport       bool            `json:"autoImport"`
}

// AIScanFileCandidate represents one local video file classified by AI.
type AIScanFileCandidate struct {
	FilePath       string      `json:"filePath"`
	RelPath        string      `json:"relPath"`
	FileName       string      `json:"fileName"`
	SizeBytes      int64       `json:"sizeBytes"`
	SizeGB         float64     `json:"sizeGB"`
	SeasonNumber   int         `json:"seasonNumber"`
	EpisodeNumber  int         `json:"episodeNumber"`
	EpisodeTitle   string      `json:"episodeTitle,omitempty"`
	Quality        QualityTier `json:"quality"`
	ReleaseGroup   string      `json:"releaseGroup"`
	Confidence     string      `json:"confidence"` // "high" | "medium" | "low"
	Reason         string      `json:"reason,omitempty"`
	Ignore         bool        `json:"ignore,omitempty"`
	Selected       bool        `json:"selected"`
	AlreadyBoundTo string      `json:"alreadyBoundTo,omitempty"`
}

// AIScanWorkGroup groups recognized files belonging to the same movie or series.
type AIScanWorkGroup struct {
	GroupKey            string                `json:"groupKey"`
	Title               string                `json:"title"`
	OriginalTitle       string                `json:"originalTitle"`
	SearchQuery         string                `json:"searchQuery"`
	Year                int                   `json:"year"`
	MediaType           string                `json:"mediaType"`  // "tv" | "movie"
	SeriesType          SeriesType            `json:"seriesType"` // "standard" | "anime" | "daily"
	Confidence          string                `json:"confidence"`
	ExistingSeriesID    string                `json:"existingSeriesId,omitempty"`
	ExistingSeriesTitle string                `json:"existingSeriesTitle,omitempty"`
	MatchedCatalogItem  *CatalogSeriesItem    `json:"matchedCatalogItem,omitempty"`
	TargetRootFolder    string                `json:"targetRootFolder"`
	QualityProfileID    string                `json:"qualityProfileId"`
	MonitorStrategy     MonitorStrategy       `json:"monitorStrategy"`
	Selected            bool                  `json:"selected"`
	Files               []AIScanFileCandidate `json:"files"`
}

// AIScanPreviewResult summarizes what the AI scanner discovered in the target paths.
type AIScanPreviewResult struct {
	ScanID            string                `json:"scanId"`
	ScannedAt         string                `json:"scannedAt"`
	ScannedPaths      []string              `json:"scannedPaths"`
	AIProvider        string                `json:"aiProvider"`
	AIModel           string                `json:"aiModel"`
	ImportMode        ManualBindMode        `json:"importMode"`
	TotalFilesFound   int                   `json:"totalFilesFound"`
	SkippedBoundFiles int                   `json:"skippedBoundFiles"`
	SkippedSamples    int                   `json:"skippedSamples"`
	IdentifiedFiles   int                   `json:"identifiedFiles"`
	IgnoredByAIFiles  int                   `json:"ignoredByAiFiles"`
	UnidentifiedFiles []string              `json:"unidentifiedFiles,omitempty"`
	Groups            []AIScanWorkGroup     `json:"groups"`
	IgnoredItems      []AIScanFileCandidate `json:"ignoredItems,omitempty"`
	Warnings          []string              `json:"warnings,omitempty"`
}

// AIScanApplyFile describes one file confirmed for import into a media work.
type AIScanApplyFile struct {
	FilePath      string      `json:"filePath"`
	SeasonNumber  int         `json:"seasonNumber"`
	EpisodeNumber int         `json:"episodeNumber"`
	EpisodeTitle  string      `json:"episodeTitle,omitempty"`
	Quality       QualityTier `json:"quality,omitempty"`
	ReleaseGroup  string      `json:"releaseGroup,omitempty"`
}

// AIScanApplyGroup describes one confirmed work (new or existing) and its files to bind.
type AIScanApplyGroup struct {
	ExistingSeriesID string             `json:"existingSeriesId,omitempty"`
	CatalogItem      *CatalogSeriesItem `json:"catalogItem,omitempty"`
	Title            string             `json:"title"`
	OriginalTitle    string             `json:"originalTitle,omitempty"`
	Year             int                `json:"year,omitempty"`
	MediaType        string             `json:"mediaType,omitempty"`
	SeriesType       SeriesType         `json:"seriesType,omitempty"`
	RootFolder       string             `json:"rootFolder,omitempty"`
	QualityProfileID string             `json:"qualityProfileId,omitempty"`
	MonitorStrategy  MonitorStrategy    `json:"monitorStrategy,omitempty"`
	Files            []AIScanApplyFile  `json:"files"`
}

// AIScanApplyRequest commits selected AI-recognized works and files into the library.
type AIScanApplyRequest struct {
	JobID            string             `json:"jobId,omitempty"`
	ImportMode       ManualBindMode     `json:"importMode,omitempty"`
	QualityProfileID string             `json:"qualityProfileId,omitempty"`
	MonitorStrategy  MonitorStrategy    `json:"monitorStrategy,omitempty"`
	Groups           []AIScanApplyGroup `json:"groups"`
}

// AIScanApplyGroupOutcome reports the import outcome for a single work group.
type AIScanApplyGroupOutcome struct {
	SeriesID     string `json:"seriesId"`
	SeriesTitle  string `json:"seriesTitle"`
	MediaType    string `json:"mediaType"`
	CreatedNew   bool   `json:"createdNew"`
	BoundCount   int    `json:"boundCount"`
	CreatedSlots int    `json:"createdSlots"`
}

// AIScanApplyResult summarizes a committed AI auto-scan import batch.
type AIScanApplyResult struct {
	CreatedSeriesCount int                       `json:"createdSeriesCount"`
	UpdatedSeriesCount int                       `json:"updatedSeriesCount"`
	BoundFilesCount    int                       `json:"boundFilesCount"`
	ImportMode         ManualBindMode            `json:"importMode"`
	Groups             []AIScanApplyGroupOutcome `json:"groups"`
	Errors             []string                  `json:"errors,omitempty"`
}

// AIScanStreamEvent represents one incremental progress or result frame during a streaming one-by-one AI scan.
type AIScanStreamEvent struct {
	Type              string                   `json:"type"`
	Phase             string                   `json:"phase,omitempty"`
	CurrentIndex      int                      `json:"currentIndex,omitempty"`
	TotalCandidates   int                      `json:"totalCandidates,omitempty"`
	TotalFilesFound   int                      `json:"totalFilesFound,omitempty"`
	SkippedBoundFiles int                      `json:"skippedBoundFiles,omitempty"`
	SkippedSamples    int                      `json:"skippedSamples,omitempty"`
	IdentifiedFiles   int                      `json:"identifiedFiles,omitempty"`
	IgnoredByAIFiles  int                      `json:"ignoredByAiFiles,omitempty"`
	CurrentFilePath   string                   `json:"currentFilePath,omitempty"`
	CurrentRelPath    string                   `json:"currentRelPath,omitempty"`
	CurrentFileName   string                   `json:"currentFileName,omitempty"`
	CurrentSizeGB     float64                  `json:"currentSizeGB,omitempty"`
	Message           string                   `json:"message,omitempty"`
	FileCandidate     *AIScanFileCandidate     `json:"fileCandidate,omitempty"`
	Group             *AIScanWorkGroup         `json:"group,omitempty"`
	Preview           *AIScanPreviewResult     `json:"preview,omitempty"`
	ImportOutcome     *AIScanApplyGroupOutcome `json:"importOutcome,omitempty"`
	ApplyResult       *AIScanApplyResult       `json:"applyResult,omitempty"`
	Bootstrap         any                      `json:"bootstrap,omitempty"`
	Error             string                   `json:"error,omitempty"`
}

// AIScanJobStatus identifies the lifecycle state of a server-managed background AI scan job.
type AIScanJobStatus string

const (
	AIScanJobRunning   AIScanJobStatus = "running"
	AIScanJobCompleted AIScanJobStatus = "completed"
	AIScanJobStopped   AIScanJobStatus = "stopped"
	AIScanJobFailed    AIScanJobStatus = "failed"
)

// AIScanFeedEntry records one recent item in the live one-by-one AI identification feed.
type AIScanFeedEntry struct {
	Key     string  `json:"key"`
	Index   int     `json:"index,omitempty"`
	RelPath string  `json:"relPath"`
	SizeGB  float64 `json:"sizeGB,omitempty"`
	Status  string  `json:"status"` // "calling" | "identified" | "ignored" | "failed"
	Detail  string  `json:"detail"`
}

// AIScanJob represents an asynchronous or tracked background AI scan task managed by the Go server.
type AIScanJob struct {
	ID                   string               `json:"id"`
	Status               AIScanJobStatus      `json:"status"`
	Phase                string               `json:"phase"`
	AutoImport           bool                 `json:"autoImport"`
	Trigger              string               `json:"trigger"` // "manual" | "background" | "scheduled"
	Request              AIScanRequest        `json:"request"`
	StartedAt            string               `json:"startedAt"`
	UpdatedAt            string               `json:"updatedAt"`
	FinishedAt           string               `json:"finishedAt,omitempty"`
	CurrentIndex         int                  `json:"currentIndex"`
	TotalCandidates      int                  `json:"totalCandidates"`
	CurrentFilePath      string               `json:"currentFilePath,omitempty"`
	CurrentRelPath       string               `json:"currentRelPath,omitempty"`
	CurrentSizeGB        float64              `json:"currentSizeGB,omitempty"`
	LatestIdentifiedPath string               `json:"latestIdentifiedPath,omitempty"`
	StatusLine           string               `json:"statusLine"`
	Error                string               `json:"error,omitempty"`
	Feed                 []AIScanFeedEntry    `json:"feed"`
	Preview              *AIScanPreviewResult `json:"preview,omitempty"`
	ApplyResult          *AIScanApplyResult   `json:"applyResult,omitempty"`
}
