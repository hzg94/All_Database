package model

// RenamePreviewItem describes an episode or unmapped local disk file whose path can be organized/renamed.
type RenamePreviewItem struct {
	ID             string      `json:"id"`
	SeriesID       string      `json:"seriesId"`
	SeriesTitle    string      `json:"seriesTitle"`
	SeasonNumber   int         `json:"seasonNumber"`
	EpisodeNumber  int         `json:"episodeNumber"`
	EpisodeID      string      `json:"episodeId"`
	EpisodeTitle   string      `json:"episodeTitle"`
	Quality        QualityTier `json:"quality"`
	ReleaseGroup   string      `json:"releaseGroup,omitempty"`
	SizeGB         float64     `json:"sizeGB,omitempty"`
	Source         string      `json:"source"` // "library" | "disk_unmapped"
	ExistingPath   string      `json:"existingPath"`
	NewPath        string      `json:"newPath"`
	ExistingExists bool        `json:"existingExists"`
	SidecarFiles   []string    `json:"sidecarFiles,omitempty"`
	Conflict       string      `json:"conflict,omitempty"`
}

// RenameExecutionItem records a single completed rename/import operation.
type RenameExecutionItem struct {
	SeriesID     string `json:"seriesId"`
	SeriesTitle  string `json:"seriesTitle"`
	EpisodeID    string `json:"episodeId"`
	EpisodeCode  string `json:"episodeCode"`
	OldPath      string `json:"oldPath"`
	NewPath      string `json:"newPath"`
	PhysicalMove bool   `json:"physicalMove"`
	SidecarMoved int    `json:"sidecarMoved"`
	Source       string `json:"source"`
}

// RenameExecutionResult summarizes a batch or automatic rename execution.
type RenameExecutionResult struct {
	RenamedCount  int                   `json:"renamedCount"`
	ImportedCount int                   `json:"importedCount"`
	PhysicalMoves int                   `json:"physicalMoves"`
	SidecarMoves  int                   `json:"sidecarMoves"`
	SkippedCount  int                   `json:"skippedCount"`
	Errors        []string              `json:"errors,omitempty"`
	Items         []RenameExecutionItem `json:"items"`
}
