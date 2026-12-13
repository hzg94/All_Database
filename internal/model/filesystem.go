package model

// FileSystemEntry represents a directory or file entry returned by the file manager API.
type FileSystemEntry struct {
	Name             string `json:"name"`
	Path             string `json:"path"`
	Type             string `json:"type"` // "directory" | "file"
	SizeBytes        int64  `json:"sizeBytes,omitempty"`
	ModifiedAt       string `json:"modifiedAt,omitempty"`
	Writable         bool   `json:"writable"`
	IsSimulated      bool   `json:"isSimulated"`
	AlreadyMounted   bool   `json:"alreadyMounted,omitempty"`
	SeriesCount      int    `json:"seriesCount,omitempty"`
	IsMediaFile      bool   `json:"isMediaFile,omitempty"`
	BoundSeriesID    string `json:"boundSeriesId,omitempty"`
	BoundSeriesTitle string `json:"boundSeriesTitle,omitempty"`
	BoundEpisodeID   string `json:"boundEpisodeId,omitempty"`
	BoundEpisodeCode string `json:"boundEpisodeCode,omitempty"`
}

// FileSystemQuickRoot represents a bookmarked root/volume in the file manager sidebar.
type FileSystemQuickRoot struct {
	Label        string  `json:"label"`
	Path         string  `json:"path"`
	Category     string  `json:"category"` // "local" | "volume" | "nas"
	FreeSpaceGB  float64 `json:"freeSpaceGB,omitempty"`
	TotalSpaceGB float64 `json:"totalSpaceGB,omitempty"`
	IsSimulated  bool    `json:"isSimulated"`
}

// FileSystemBrowsePayload is returned by GET /api/v3/filesystem.
type FileSystemBrowsePayload struct {
	CurrentPath    string                `json:"currentPath"`
	ParentPath     string                `json:"parentPath,omitempty"`
	Exists         bool                  `json:"exists"`
	IsDir          bool                  `json:"isDir"`
	Writable       bool                  `json:"writable"`
	ParentWritable bool                  `json:"parentWritable"`
	IsSimulated    bool                  `json:"isSimulated"`
	AlreadyMounted bool                  `json:"alreadyMounted"`
	FreeSpaceGB    float64               `json:"freeSpaceGB"`
	TotalSpaceGB   float64               `json:"totalSpaceGB"`
	Entries        []FileSystemEntry     `json:"entries"`
	QuickRoots     []FileSystemQuickRoot `json:"quickRoots"`
	ReadWarning    string                `json:"readWarning,omitempty"`
}

// ManualBindMode specifies how local files are bound into the media library.
type ManualBindMode string

const (
	ManualBindInPlace  ManualBindMode = "inplace"  // 原位直连绑定（保留原文件路径）
	ManualBindHardlink ManualBindMode = "hardlink" // 硬链接并按命名规则整理入库
	ManualBindCopy     ManualBindMode = "copy"     // 复制并按命名规则整理入库
	ManualBindMove     ManualBindMode = "move"     // 移动并按命名规则整理入库
)

// ManualBindPreviewRequest is sent to POST /api/v3/manual-bind/preview.
type ManualBindPreviewRequest struct {
	DirPath    string         `json:"dirPath,omitempty"`
	FilePaths  []string       `json:"filePaths,omitempty"`
	SeriesID   string         `json:"seriesId,omitempty"`
	EpisodeID  string         `json:"episodeId,omitempty"`
	Recursive  bool           `json:"recursive,omitempty"`
	MediaOnly  bool           `json:"mediaOnly,omitempty"`
	Mode       ManualBindMode `json:"mode,omitempty"`
}

// ManualBindCandidate represents a scanned local file with auto-detected metadata and episode mapping.
type ManualBindCandidate struct {
	FilePath          string      `json:"filePath"`
	FileName          string      `json:"fileName"`
	SizeBytes         int64       `json:"sizeBytes"`
	SizeGB            float64     `json:"sizeGB"`
	IsMediaFile       bool        `json:"isMediaFile"`
	DetectedQuality   QualityTier `json:"detectedQuality"`
	DetectedGroup     string      `json:"detectedGroup"`
	MatchedSeriesID   string      `json:"matchedSeriesId,omitempty"`
	MatchedSeason     int         `json:"matchedSeason,omitempty"`
	MatchedEpisode    int         `json:"matchedEpisode,omitempty"`
	MatchedEpisodeID  string      `json:"matchedEpisodeId,omitempty"`
	MatchConfidence   string      `json:"matchConfidence,omitempty"` // "exact" | "parsed" | "guessed" | "unmatched"
	AlreadyBoundTo    string      `json:"alreadyBoundTo,omitempty"`
	TargetPreviewPath string      `json:"targetPreviewPath,omitempty"`
}

// ManualBindItemInput describes a single file-to-episode binding operation.
type ManualBindItemInput struct {
	FilePath      string      `json:"filePath"`
	SeriesID      string      `json:"seriesId"`
	EpisodeID     string      `json:"episodeId,omitempty"`
	SeasonNumber  int         `json:"seasonNumber,omitempty"`
	EpisodeNumber int         `json:"episodeNumber,omitempty"`
	EpisodeTitle  string      `json:"episodeTitle,omitempty"`
	Quality       QualityTier `json:"quality,omitempty"`
	ReleaseGroup  string      `json:"releaseGroup,omitempty"`
}

// ManualBindRequest is sent to POST /api/v3/manual-bind.
type ManualBindRequest struct {
	Mode  ManualBindMode        `json:"mode"`
	Items []ManualBindItemInput `json:"items"`
}

// ManualBindItemResult reports the completed binding outcome for a single file.
type ManualBindItemResult struct {
	SeriesID      string      `json:"seriesId"`
	SeriesTitle   string      `json:"seriesTitle"`
	EpisodeID     string      `json:"episodeId"`
	SeasonNumber  int         `json:"seasonNumber"`
	EpisodeNumber int         `json:"episodeNumber"`
	EpisodeCode   string      `json:"episodeCode"`
	SourcePath    string      `json:"sourcePath"`
	BoundPath     string      `json:"boundPath"`
	Quality       QualityTier `json:"quality"`
	ReleaseGroup  string      `json:"releaseGroup"`
	SizeGB        float64     `json:"sizeGB"`
	CreatedSlot   bool        `json:"createdSlot,omitempty"`
}

// ManualBindResponse summarizes a completed manual binding batch.
type ManualBindResponse struct {
	BoundCount int                    `json:"boundCount"`
	Mode       ManualBindMode         `json:"mode"`
	Results    []ManualBindItemResult `json:"results"`
}

// FolderCleanupActionType specifies the bottom-up cleanup action for a video-free folder.
type FolderCleanupActionType string

const (
	FolderCleanupRemove  FolderCleanupActionType = "remove"  // 空文件夹直接移除
	FolderCleanupArchive FolderCleanupActionType = "archive" // 无视频但包含其他文件，移动到 archiver 下
)

// FolderCleanupRequest is sent to POST /api/v3/filesystem/clean-folders.
type FolderCleanupRequest struct {
	Paths      []string `json:"paths,omitempty"`      // 扫描根目录列表；为空则扫描全部本地已挂载媒体库根目录
	MaxDepth   int      `json:"maxDepth,omitempty"`   // 最高扫描层级（1~5，默认 5）
	ArchiveDir string   `json:"archiveDir,omitempty"` // 归档目录名称或绝对路径（默认 "archiver"）
	DryRun     bool     `json:"dryRun,omitempty"`     // true 仅预览，false 执行物理移动/移除
	ItemPaths  []string `json:"itemPaths,omitempty"`  // 可选：仅执行预览列表中勾选的指定文件夹路径
}

// FolderCleanupItem describes a single redundant or empty folder discovered during bottom-up scanning.
type FolderCleanupItem struct {
	Path            string                  `json:"path"`
	RelPath         string                  `json:"relPath"`
	ScanRoot        string                  `json:"scanRoot"`
	Depth           int                     `json:"depth"`
	Action          FolderCleanupActionType `json:"action"` // "remove" | "archive"
	TargetPath      string                  `json:"targetPath,omitempty"`
	OtherFilesCount int                     `json:"otherFilesCount"`
	SampleFiles     []string                `json:"sampleFiles,omitempty"`
	TotalSizeBytes  int64                   `json:"totalSizeBytes,omitempty"`
	Executed        bool                    `json:"executed,omitempty"`
	Skipped         bool                    `json:"skipped,omitempty"`
	Error           string                  `json:"error,omitempty"`
}

// FolderCleanupResult summarizes a bottom-up folder cleanup preview or execution run.
type FolderCleanupResult struct {
	ScannedRoots   []string            `json:"scannedRoots"`
	MaxDepth       int                 `json:"maxDepth"`
	ArchiveDir     string              `json:"archiveDir"`
	DryRun         bool                `json:"dryRun"`
	ScannedDirs    int                 `json:"scannedDirs"`
	RemovedDirs    int                 `json:"removedDirs"`
	ArchivedDirs   int                 `json:"archivedDirs"`
	ArchivedFiles  int                 `json:"archivedFiles"`
	ReclaimedBytes int64               `json:"reclaimedBytes,omitempty"`
	SkippedDirs    int                 `json:"skippedDirs,omitempty"`
	Warnings       []string            `json:"warnings,omitempty"`
	Items          []FolderCleanupItem `json:"items"`
}
