package store

import (
	"os"
	"strings"

	"jumai/internal/model"
)

const ReferenceToday = "2026-12-08"

// BoolPtr returns a heap-allocated copy of a boolean value.
func BoolPtr(v bool) *bool {
	b := v
	return &b
}

func DefaultMetadataConfig() model.MetadataConfig {
	tmdbKey := strings.TrimSpace(os.Getenv("TMDB_API_KEY"))
	if tmdbKey == "" {
		tmdbKey = strings.TrimSpace(os.Getenv("TMDB_BEARER_TOKEN"))
	}
	omdbKey := strings.TrimSpace(os.Getenv("OMDB_API_KEY"))
	bgmToken := strings.TrimSpace(os.Getenv("BANGUMI_ACCESS_TOKEN"))
	return model.MetadataConfig{
		TmdbEnabled:          true,
		TmdbAPIKey:           tmdbKey,
		TmdbBaseURL:          "https://api.themoviedb.org/3",
		TmdbImageBaseURL:     "https://image.tmdb.org/t/p/w500",
		TmdbLanguage:         "zh-CN",
		DoubanEnabled:        true,
		DoubanBaseURL:        "https://movie.douban.com",
		DoubanMobileURL:      "https://m.douban.com/rexxar/api/v2",
		DoubanCookie:         strings.TrimSpace(os.Getenv("DOUBAN_COOKIE")),
		OmdbEnabled:          omdbKey != "",
		OmdbAPIKey:           omdbKey,
		OmdbBaseURL:          "https://www.omdbapi.com",
		BangumiEnabled:       true,
		BangumiAccessToken:   bgmToken,
		BangumiBaseURL:       "https://api.bgm.tv",
		AniListEnabled:       true,
		AniListBaseURL:       "https://graphql.anilist.co",
		MangaDexEnabled:      true,
		MangaDexBaseURL:      "https://api.mangadex.org",
		MangaDexCoverBaseURL: "https://uploads.mangadex.org",
		PreferSource:         model.MetadataSourceHybrid,
		PreferMangaSource:    model.MetadataSourceHybrid,
		EnableImageProxy:     true,
		HttpProxy:            strings.TrimSpace(os.Getenv("JUMAI_METADATA_PROXY")),
		CacheEnabled:         BoolPtr(true),
		CacheTTLHours:        24,
		ImageCacheTTLDays:    7,
		CacheMaxSizeMB:       512,
	}
}

func NormalizeMetadataConfig(cfg model.MetadataConfig) model.MetadataConfig {
	def := DefaultMetadataConfig()
	// Handle zero-initialized config from older database snapshots
	if cfg.TmdbBaseURL == "" && cfg.DoubanBaseURL == "" && !cfg.TmdbEnabled && !cfg.DoubanEnabled {
		cfg.TmdbEnabled = true
		cfg.DoubanEnabled = true
		cfg.EnableImageProxy = true
	}
	// Migrate legacy snapshots created before manga providers existed
	if cfg.BangumiBaseURL == "" && cfg.AniListBaseURL == "" && cfg.MangaDexBaseURL == "" {
		cfg.BangumiEnabled = true
		cfg.AniListEnabled = true
		cfg.MangaDexEnabled = true
	}
	if cfg.OmdbBaseURL == "" && (strings.TrimSpace(cfg.OmdbAPIKey) != "" || def.OmdbAPIKey != "") {
		cfg.OmdbEnabled = true
	}
	if strings.TrimSpace(cfg.TmdbBaseURL) == "" {
		cfg.TmdbBaseURL = def.TmdbBaseURL
	}
	if strings.TrimSpace(cfg.TmdbImageBaseURL) == "" {
		cfg.TmdbImageBaseURL = def.TmdbImageBaseURL
	}
	if strings.TrimSpace(cfg.TmdbLanguage) == "" {
		cfg.TmdbLanguage = def.TmdbLanguage
	}
	if strings.TrimSpace(cfg.DoubanBaseURL) == "" {
		cfg.DoubanBaseURL = def.DoubanBaseURL
	}
	if strings.TrimSpace(cfg.DoubanMobileURL) == "" {
		cfg.DoubanMobileURL = def.DoubanMobileURL
	}
	if strings.TrimSpace(cfg.OmdbBaseURL) == "" {
		cfg.OmdbBaseURL = def.OmdbBaseURL
	}
	if strings.TrimSpace(cfg.BangumiBaseURL) == "" {
		cfg.BangumiBaseURL = def.BangumiBaseURL
	}
	if strings.TrimSpace(cfg.AniListBaseURL) == "" {
		cfg.AniListBaseURL = def.AniListBaseURL
	}
	if strings.TrimSpace(cfg.MangaDexBaseURL) == "" {
		cfg.MangaDexBaseURL = def.MangaDexBaseURL
	}
	if strings.TrimSpace(cfg.MangaDexCoverBaseURL) == "" {
		cfg.MangaDexCoverBaseURL = def.MangaDexCoverBaseURL
	}
	if cfg.PreferSource == "" {
		cfg.PreferSource = model.MetadataSourceHybrid
	}
	switch cfg.PreferMangaSource {
	case model.MetadataSourceHybrid, model.MetadataSourceBangumi, model.MetadataSourceAniList, model.MetadataSourceMangaDex:
	default:
		cfg.PreferMangaSource = model.MetadataSourceHybrid
	}
	if strings.TrimSpace(cfg.TmdbAPIKey) == "" && def.TmdbAPIKey != "" {
		cfg.TmdbAPIKey = def.TmdbAPIKey
	}
	if strings.TrimSpace(cfg.DoubanCookie) == "" && def.DoubanCookie != "" {
		cfg.DoubanCookie = def.DoubanCookie
	}
	if strings.TrimSpace(cfg.OmdbAPIKey) == "" && def.OmdbAPIKey != "" {
		cfg.OmdbAPIKey = def.OmdbAPIKey
	}
	if strings.TrimSpace(cfg.BangumiAccessToken) == "" && def.BangumiAccessToken != "" {
		cfg.BangumiAccessToken = def.BangumiAccessToken
	}
	if strings.TrimSpace(cfg.HttpProxy) == "" && def.HttpProxy != "" {
		cfg.HttpProxy = def.HttpProxy
	}
	if cfg.CacheEnabled == nil {
		cfg.CacheEnabled = BoolPtr(true)
	} else {
		cfg.CacheEnabled = BoolPtr(*cfg.CacheEnabled)
	}
	if cfg.CacheTTLHours <= 0 {
		cfg.CacheTTLHours = def.CacheTTLHours
	} else if cfg.CacheTTLHours > 720 {
		cfg.CacheTTLHours = 720
	}
	if cfg.ImageCacheTTLDays <= 0 {
		cfg.ImageCacheTTLDays = def.ImageCacheTTLDays
	} else if cfg.ImageCacheTTLDays > 365 {
		cfg.ImageCacheTTLDays = 365
	}
	if cfg.CacheMaxSizeMB <= 0 {
		cfg.CacheMaxSizeMB = def.CacheMaxSizeMB
	} else if cfg.CacheMaxSizeMB < 32 {
		cfg.CacheMaxSizeMB = 32
	} else if cfg.CacheMaxSizeMB > 10240 {
		cfg.CacheMaxSizeMB = 10240
	}
	return cfg
}

func firstNonEmptyEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func DefaultAIConfig() model.AIConfig {
	provider := model.AIProviderType(strings.ToLower(firstNonEmptyEnv("JUMAI_AI_PROVIDER")))
	switch provider {
	case model.AIProviderOpenAI, model.AIProviderAnthropic, model.AIProviderGemini:
	default:
		provider = model.AIProviderOpenAI
	}
	apiKey := firstNonEmptyEnv("JUMAI_AI_API_KEY", "OPENAI_API_KEY")
	baseURL := firstNonEmptyEnv("JUMAI_AI_BASE_URL", "OPENAI_BASE_URL")
	if baseURL == "" {
		switch provider {
		case model.AIProviderAnthropic:
			baseURL = "https://api.anthropic.com"
		case model.AIProviderGemini:
			baseURL = "https://generativelanguage.googleapis.com/v1beta"
		default:
			baseURL = "https://api.openai.com/v1"
		}
	}
	modelName := firstNonEmptyEnv("JUMAI_AI_MODEL", "OPENAI_MODEL")
	if modelName == "" {
		switch provider {
		case model.AIProviderAnthropic:
			modelName = "claude-3-5-haiku-latest"
		case model.AIProviderGemini:
			modelName = "gemini-2.5-flash"
		default:
			modelName = "gpt-4o-mini"
		}
	}
	return model.AIConfig{
		Enabled:           apiKey != "",
		Provider:          provider,
		BaseURL:           baseURL,
		APIKey:            apiKey,
		Model:             modelName,
		HttpProxy:         firstNonEmptyEnv("JUMAI_AI_PROXY", "JUMAI_METADATA_PROXY"),
		TimeoutSeconds:    60,
		BatchSize:         1,
		DefaultImportMode: model.ManualBindInPlace,
	}
}

func NormalizeAIConfig(cfg model.AIConfig) model.AIConfig {
	def := DefaultAIConfig()
	switch model.AIProviderType(strings.ToLower(strings.TrimSpace(string(cfg.Provider)))) {
	case model.AIProviderAnthropic:
		cfg.Provider = model.AIProviderAnthropic
	case model.AIProviderGemini:
		cfg.Provider = model.AIProviderGemini
	default:
		cfg.Provider = model.AIProviderOpenAI
	}
	if strings.TrimSpace(cfg.BaseURL) == "" {
		switch cfg.Provider {
		case model.AIProviderAnthropic:
			cfg.BaseURL = "https://api.anthropic.com"
		case model.AIProviderGemini:
			cfg.BaseURL = "https://generativelanguage.googleapis.com/v1beta"
		default:
			cfg.BaseURL = def.BaseURL
		}
	}
	if strings.TrimSpace(cfg.Model) == "" {
		switch cfg.Provider {
		case model.AIProviderAnthropic:
			cfg.Model = "claude-3-5-haiku-latest"
		case model.AIProviderGemini:
			cfg.Model = "gemini-2.5-flash"
		default:
			cfg.Model = def.Model
		}
	}
	if strings.TrimSpace(cfg.APIKey) == "" && def.APIKey != "" {
		cfg.APIKey = def.APIKey
	}
	if strings.TrimSpace(cfg.HttpProxy) == "" && def.HttpProxy != "" {
		cfg.HttpProxy = def.HttpProxy
	}
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = 60
	} else if cfg.TimeoutSeconds > 300 {
		cfg.TimeoutSeconds = 300
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 1
	} else if cfg.BatchSize > 80 {
		cfg.BatchSize = 80
	}
	switch cfg.DefaultImportMode {
	case model.ManualBindInPlace, model.ManualBindHardlink, model.ManualBindCopy, model.ManualBindMove:
	default:
		cfg.DefaultImportMode = model.ManualBindInPlace
	}
	return cfg
}

// DefaultWorkspaceSnapshot returns a clean initial workspace state with quality profiles and empty indexers (loaded on demand via public presets or manual setup).
func DefaultWorkspaceSnapshot() model.WorkspaceSnapshot {
	return model.WorkspaceSnapshot{
		QualityProfiles: []model.QualityProfile{
			{
				ID:             "qp-1080-web",
				Name:           "WEB-DL 1080p",
				Cutoff:         model.QualityWEBDL1080p,
				UpgradeAllowed: true,
				AllowedQualities: []model.QualityTier{
					model.QualityWEBDL720p,
					model.QualityWEBDL1080p,
					model.QualityBluray1080p,
				},
				Language: "中英双语",
			},
			{
				ID:             "qp-4k-hdr",
				Name:           "4K HDR 典藏",
				Cutoff:         model.QualityWEBDL2160p,
				UpgradeAllowed: true,
				AllowedQualities: []model.QualityTier{
					model.QualityWEBDL1080p,
					model.QualityBluray1080p,
					model.QualityWEBDL2160p,
					model.QualityRemux2160p,
				},
				Language: "原音 + 简繁字幕",
			},
			{
				ID:             "qp-anime-1080",
				Name:           "动漫 1080p 精压",
				Cutoff:         model.QualityBluray1080p,
				UpgradeAllowed: true,
				AllowedQualities: []model.QualityTier{
					model.QualityWEBDL720p,
					model.QualityWEBDL1080p,
					model.QualityBluray1080p,
				},
				Language: "日语 + 简日双语",
			},
		},
		RootFolders:     []model.RootFolder{},
		Indexers:        []model.Indexer{},
		DownloadClients: []model.DownloadClient{},
		Naming: model.MediaNamingConfig{
			RenameEpisodes:           true,
			AutoRenameOnUpdate:       true,
			AutoRenameOnScan:         true,
			RenameSidecarFiles:       true,
			SeriesFolderFormat:       model.DefaultSeriesFolderFormat,
			StandardEpisodeFormat:    model.DefaultEpisodeFormat,
			AnimeEpisodeFormat:       model.DefaultEpisodeFormat,
			DailyEpisodeFormat:       model.DefaultEpisodeFormat,
			SeasonFolderFormat:       model.DefaultSeasonFolderFormat,
			MovieFolderFormat:        model.DefaultMovieFolderFormat,
			MovieFileFormat:          model.DefaultMovieFileFormat,
			MangaFolderFormat:        model.DefaultMangaFolderFormat,
			MangaChapterFormat:       model.DefaultMangaChapterFormat,
			ReplaceIllegalCharacters: true,
			CreateEmptySeriesFolders: true,
			AutoCleanFolders:         false,
			CleanMaxDepth:            model.DefaultFolderCleanMaxDepth,
			CleanArchiveDir:          model.DefaultFolderCleanArchiveDir,
		},
		Automation: model.AutomationConfig{
			AutoDownloadSimulation:     false,
			AutoImportCompleted:        true,
			RssSyncIntervalMinutes:     15,
			HealthCheckIntervalMinutes: 30,
			MinSeeders:                 3,
		},
		Metadata:      DefaultMetadataConfig(),
		AI:            DefaultAIConfig(),
		Series:        []model.Series{},
		Queue:         []model.QueueItem{},
		History:       []model.HistoryRecord{},
		Blocklist:     []model.BlocklistItem{},
		Catalog:       []model.CatalogSeriesItem{},
		Notifications: []model.NotificationItem{},
		ScheduledTasks: []model.ScheduledTaskInfo{
			{
				ID:              "task-rss-sync",
				Name:            "RSS 增量订阅同步",
				Description:     "轮询所有已启用 RSS 的索引器并自动抓取符合画质阈值的缺失或升级分集",
				IntervalMinutes: 15,
				LastRunAt:       "尚未运行",
				LastResult:      "等待首次执行",
			},
			{
				ID:              "task-auto-rename",
				Name:            "媒体库自动重命名与目录整理",
				Description:     "扫描存储目录未规范视频与已入库分集，按模板自动重命名视频及同目录外挂字幕",
				IntervalMinutes: 30,
				LastRunAt:       "尚未运行",
				LastResult:      "等待首次执行",
			},
			{
				ID:              "task-clean-folders",
				Name:            "自动清理多余与空文件夹",
				Description:     "从底层向上扫描存储目录（最高 5 层）：无视频但含其他文件的目录自动移入 archiver，空目录直接移除",
				IntervalMinutes: 60,
				LastRunAt:       "尚未运行",
				LastResult:      "等待首次执行",
			},
			{
				ID:              "task-refresh-series",
				Name:            "剧集排期与磁盘扫描",
				Description:     "同步剧集播出日期状态（即将播出 → 缺失）并更新媒体根目录可用容量",
				IntervalMinutes: 60,
				LastRunAt:       "尚未运行",
				LastResult:      "等待首次执行",
			},
			{
				ID:              "task-ai-scan",
				Name:            "AI 智能扫描路径与影视入库",
				Description:     "调用已配置的 AI 模型扫描媒体库根目录新增影片与剧集，自动匹配元数据并入库",
				IntervalMinutes: 60,
				LastRunAt:       "尚未运行",
				LastResult:      "等待首次执行",
			},
			{
				ID:              "task-health-check",
				Name:            "系统组件健康巡检",
				Description:     "实时并发探测索引器、下载客户端 RPC、存储根目录读写容量、TMDB/豆瓣元数据与 AI 服务连通性",
				IntervalMinutes: 30,
				LastRunAt:       "尚未运行",
				LastResult:      "等待首次执行",
			},
			{
				ID:              "task-notification-digest",
				Name:            "通知汇总与 Webhook 定时投递",
				Description:     "按账号时区检查每日晚间汇总 (21:00) 与每周播出入库周报，向外部 Webhook 与通知中心投递汇总消息",
				IntervalMinutes: 5,
				LastRunAt:       "尚未运行",
				LastResult:      "等待首次执行",
			},
		},
	}
}
