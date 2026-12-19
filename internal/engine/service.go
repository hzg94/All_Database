package engine

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"jumai/internal/ai"
	"jumai/internal/metadata"
	"jumai/internal/model"
	"jumai/internal/security"
	"jumai/internal/sse"
	"jumai/internal/store"
)

var (
	ErrUnauthorized = errors.New("未登录或会话已失效")
	ErrForbidden    = errors.New("当前账号权限不足")
	ErrNotFound     = errors.New("未找到请求的资源")
	ErrValidation   = errors.New("请求参数校验失败")
	ErrConflict     = errors.New("存在正在进行中的任务冲突")
	ErrTOTPRequired = errors.New("TOTP_REQUIRED")
	emailPattern    = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,20}$`)
	avatarGradients = []string{
		"from-sky-500 to-indigo-500",
		"from-emerald-500 to-teal-500",
		"from-amber-500 to-orange-500",
		"from-violet-500 to-purple-500",
	}
)

type Service struct {
	mu               sync.RWMutex
	healthCheckMu    sync.Mutex
	rssMu            sync.Mutex
	cleanFoldersMu   sync.Mutex
	schedMu          sync.Mutex
	autoTaskInFlight map[string]bool
	taskLastRun      map[string]time.Time
	lastHealthDigest string
	schedNotify      chan struct{}
	webhookWG        sync.WaitGroup
	digestRetryMu    sync.Mutex
	digestRetryAfter map[string]time.Time
	aiScanMu         sync.Mutex
	aiScanJob        *model.AIScanJob
	aiScanCancel     context.CancelFunc
	aiScanStopID     string
	aiScanDoneCh     chan struct{}
	loginGuardMu     sync.Mutex
	loginFailures    map[string]loginFailureRecord
	usedTotpCodes    map[string]usedTotpRecord
	store            store.Store
	hub              *sse.Hub
	meta             *metadata.Provider
	ai               *ai.Client
	state            model.FullDatabaseState
	startedAt        time.Time
}

func NewService(st store.Store, hub *sse.Hub) (*Service, error) {
	loaded, err := st.Load()
	if err != nil {
		return nil, err
	}
	migrated := reconcileStartupState(&loaded)
	var metaCacheDir string
	if st != nil && strings.TrimSpace(st.Path()) != "" {
		metaCacheDir = filepath.Join(filepath.Dir(st.Path()), "metadata-cache")
	}
	metaProv := metadata.NewProviderWithCacheDir(metaCacheDir)
	metaProv.ApplyConfig(loaded.Workspace.Metadata)

	svc := &Service{
		autoTaskInFlight: make(map[string]bool),
		taskLastRun:      make(map[string]time.Time),
		schedNotify:      make(chan struct{}, 1),
		loginFailures:    make(map[string]loginFailureRecord),
		usedTotpCodes:    make(map[string]usedTotpRecord),
		store:            st,
		hub:              hub,
		meta:             metaProv,
		ai:               ai.NewClient(),
		state:            loaded,
		startedAt:        time.Now(),
	}
	svc.seedScheduledTaskTimestampsLocked()
	if migrated {
		_ = svc.persistLocked()
	}
	return svc, nil
}

// Shutdown cancels any active background AI scan and waits for in-flight background workers and webhook deliveries
// up to ctx deadline before the underlying Store is closed.
func (s *Service) Shutdown(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.aiScanMu.Lock()
	cancel := s.aiScanCancel
	doneCh := s.aiScanDoneCh
	s.aiScanMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if doneCh != nil {
		select {
		case <-doneCh:
		case <-ctx.Done():
		}
	}
	whDone := make(chan struct{})
	go func() {
		s.webhookWG.Wait()
		close(whDone)
	}()
	select {
	case <-whDone:
	case <-ctx.Done():
	}
}

func (s *Service) persistLocked() error {
	return s.store.Save(s.state)
}

func (s *Service) persistBucketsLocked(buckets ...string) error {
	if bs, ok := s.store.(store.BucketStore); ok && len(buckets) > 0 {
		return bs.SaveBuckets(s.state, buckets...)
	}
	return s.store.Save(s.state)
}

func (s *Service) primaryUserPrefsLocked() (timezone string, language string) {
	for _, acc := range s.state.Accounts {
		if acc.Profile.Role == model.RoleAdmin {
			tz := strings.TrimSpace(acc.Profile.Timezone)
			if tz == "" {
				tz = "Asia/Shanghai"
			}
			lang := strings.TrimSpace(acc.Profile.Language)
			if lang == "" {
				lang = LocaleZhCN
			}
			return tz, lang
		}
	}
	if len(s.state.Accounts) > 0 {
		tz := strings.TrimSpace(s.state.Accounts[0].Profile.Timezone)
		if tz == "" {
			tz = "Asia/Shanghai"
		}
		lang := strings.TrimSpace(s.state.Accounts[0].Profile.Language)
		if lang == "" {
			lang = LocaleZhCN
		}
		return tz, lang
	}
	return "Asia/Shanghai", LocaleZhCN
}

func (s *Service) primaryLocationLocked() (*time.Location, string) {
	tz, _ := s.primaryUserPrefsLocked()
	loc, canonical, err := ResolveTimezoneLocation(tz)
	if err != nil || loc == nil {
		return time.FixedZone("Asia/Shanghai", 8*3600), "Asia/Shanghai"
	}
	return loc, canonical
}

func (s *Service) broadcastState(eventType string, extra any) {
	if s.hub == nil {
		return
	}
	s.hub.Broadcast(eventType, extra)
}

func (s *Service) pushNotificationLocked(category, title, message, seriesID string) {
	now := time.Now()
	nowLabel := FormatLocalTimestamp(now)
	nowRFC3339 := now.Format(time.RFC3339)

	if len(s.state.Accounts) == 0 {
		item := model.NotificationItem{
			ID:        security.GenerateID("ntf"),
			Category:  category,
			Title:     title,
			Message:   message,
			SeriesID:  seriesID,
			Timestamp: nowLabel,
			Read:      false,
		}
		s.state.Workspace.Notifications = append([]model.NotificationItem{item}, s.state.Workspace.Notifications...)
		if len(s.state.Workspace.Notifications) > 50 {
			s.state.Workspace.Notifications = s.state.Workspace.Notifications[:50]
		}
		return
	}

	wroteInApp := false
	for i := range s.state.Accounts {
		acc := &s.state.Accounts[i]
		prefs := acc.Profile.Notifications
		if !NotificationCategoryEnabled(prefs, category) {
			continue
		}
		freq, err := NormalizeDigestFrequency(prefs.DigestFrequency)
		if err != nil {
			freq = model.DigestRealtime
		}

		loc := LoadAccountTimezone(acc.Profile.Timezone)
		accLocalNow := now.In(loc)
		accTimestamp := FormatLocalTimestamp(accLocalNow)

		if freq == model.DigestDaily || freq == model.DigestWeekly {
			s.appendPendingDigestEventLocked(i, model.DigestBufferedEvent{
				ID:        security.GenerateID("dge"),
				Category:  category,
				Title:     title,
				Message:   message,
				SeriesID:  seriesID,
				Timestamp: accTimestamp,
			})
			continue
		}

		if !wroteInApp {
			wroteInApp = true
			item := model.NotificationItem{
				ID:        security.GenerateID("ntf"),
				Category:  category,
				Title:     title,
				Message:   message,
				SeriesID:  seriesID,
				Timestamp: accTimestamp,
				Read:      false,
			}
			s.state.Workspace.Notifications = append([]model.NotificationItem{item}, s.state.Workspace.Notifications...)
			if len(s.state.Workspace.Notifications) > 50 {
				s.state.Workspace.Notifications = s.state.Workspace.Notifications[:50]
			}
		}

		if whURL := strings.TrimSpace(prefs.WebhookURL); whURL != "" {
			s.dispatchRealtimeWebhookAsync(acc.Profile.ID, whURL, WebhookEventPayload{
				EventType: category,
				Frequency: model.DigestRealtime,
				Title:     title,
				Message:   message,
				SeriesID:  seriesID,
				Timestamp: accTimestamp,
				SentAt:    nowRFC3339,
			})
		}
	}
}

// ============================================================================
// Workspace Snapshot & System Status
// ============================================================================

type FullBootstrapPayload struct {
	Workspace    model.WorkspaceSnapshot `json:"workspace"`
	SystemStatus model.SystemStatus      `json:"systemStatus"`
}

func cloneNonNilSlice[T any](src []T) []T {
	if len(src) == 0 {
		return []T{}
	}
	out := make([]T, len(src))
	copy(out, src)
	return out
}

func normalizeSeriesSlices(ser *model.Series) {
	if ser == nil {
		return
	}
	ser.Genres = cloneNonNilSlice(ser.Genres)
	ser.Tags = cloneNonNilSlice(ser.Tags)
	ser.Cast = cloneNonNilSlice(ser.Cast)
	ser.Directors = cloneNonNilSlice(ser.Directors)
	ser.Writers = cloneNonNilSlice(ser.Writers)
	ser.Authors = cloneNonNilSlice(ser.Authors)
	if len(ser.Seasons) == 0 {
		ser.Seasons = []model.Season{}
		return
	}
	seasons := make([]model.Season, len(ser.Seasons))
	for j, sea := range ser.Seasons {
		seaCopy := sea
		seaCopy.Episodes = cloneNonNilSlice(sea.Episodes)
		seasons[j] = seaCopy
	}
	ser.Seasons = seasons
}

func normalizeWorkspaceSnapshotSlices(ws *model.WorkspaceSnapshot) {
	if ws == nil {
		return
	}
	ws.QualityProfiles = cloneNonNilSlice(ws.QualityProfiles)
	for i := range ws.QualityProfiles {
		ws.QualityProfiles[i].AllowedQualities = cloneNonNilSlice(ws.QualityProfiles[i].AllowedQualities)
	}
	ws.Indexers = cloneNonNilSlice(ws.Indexers)
	for i := range ws.Indexers {
		ws.Indexers[i].Categories = cloneNonNilSlice(ws.Indexers[i].Categories)
		ws.Indexers[i].AnimeCategories = cloneNonNilSlice(ws.Indexers[i].AnimeCategories)
		if len(ws.Indexers[i].RequiredFlags) > 0 {
			ws.Indexers[i].RequiredFlags = cloneNonNilSlice(ws.Indexers[i].RequiredFlags)
		}
		if len(ws.Indexers[i].Tags) > 0 {
			ws.Indexers[i].Tags = cloneNonNilSlice(ws.Indexers[i].Tags)
		}
	}
	ws.DownloadClients = cloneNonNilSlice(ws.DownloadClients)
	for i := range ws.DownloadClients {
		if len(ws.DownloadClients[i].Tags) > 0 {
			ws.DownloadClients[i].Tags = cloneNonNilSlice(ws.DownloadClients[i].Tags)
		}
	}
	ws.RootFolders = cloneNonNilSlice(ws.RootFolders)
	ws.Queue = cloneNonNilSlice(ws.Queue)
	for i := range ws.Queue {
		if len(ws.Queue[i].TaskFiles) > 0 {
			ws.Queue[i].TaskFiles = cloneNonNilSlice(ws.Queue[i].TaskFiles)
		}
	}
	ws.History = cloneNonNilSlice(ws.History)
	ws.Blocklist = cloneNonNilSlice(ws.Blocklist)
	ws.Catalog = cloneNonNilSlice(ws.Catalog)
	for i := range ws.Catalog {
		ws.Catalog[i].Genres = cloneNonNilSlice(ws.Catalog[i].Genres)
		if len(ws.Catalog[i].Writers) > 0 {
			ws.Catalog[i].Writers = cloneNonNilSlice(ws.Catalog[i].Writers)
		}
		if len(ws.Catalog[i].Authors) > 0 {
			ws.Catalog[i].Authors = cloneNonNilSlice(ws.Catalog[i].Authors)
		}
	}
	ws.Notifications = cloneNonNilSlice(ws.Notifications)
	ws.ScheduledTasks = cloneNonNilSlice(ws.ScheduledTasks)
	ws.Series = cloneNonNilSlice(ws.Series)
	for i := range ws.Series {
		normalizeSeriesSlices(&ws.Series[i])
	}
}

func cloneWorkspaceSnapshotForRead(src model.WorkspaceSnapshot) model.WorkspaceSnapshot {
	ws := src
	normalizeWorkspaceSnapshotSlices(&ws)
	ws.RssSync.SeenItemsCount = len(src.RssSync.SeenItems)
	ws.RssSync.SeenItems = nil
	if len(src.RssSync.Cursors) > 0 {
		cursors := make(map[string]model.RssIndexerCursor, len(src.RssSync.Cursors))
		for k, v := range src.RssSync.Cursors {
			cursors[k] = v
		}
		ws.RssSync.Cursors = cursors
	}
	if src.RssSync.LastReport != nil {
		repCopy := *src.RssSync.LastReport
		if len(src.RssSync.LastReport.GrabbedItems) > 0 {
			repCopy.GrabbedItems = cloneNonNilSlice(src.RssSync.LastReport.GrabbedItems)
		} else {
			repCopy.GrabbedItems = nil
		}
		if len(src.RssSync.LastReport.IndexerSummaries) > 0 {
			repCopy.IndexerSummaries = cloneNonNilSlice(src.RssSync.LastReport.IndexerSummaries)
		} else {
			repCopy.IndexerSummaries = nil
		}
		ws.RssSync.LastReport = &repCopy
	}
	return ws
}

func redactSecretInText(text, secret string) string {
	if text == "" || secret == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "[REDACTED]")
}

func redactWorkspaceSecretsForRole(ws *model.WorkspaceSnapshot, sys *model.SystemStatus, role model.UserRole) {
	if role == model.RoleAdmin {
		return
	}
	var secrets []string
	collect := func(s string) {
		if s != "" {
			secrets = append(secrets, s)
		}
	}
	if ws != nil {
		collect(ws.AI.APIKey)
		collect(ws.Metadata.TmdbAPIKey)
		collect(ws.Metadata.DoubanCookie)
		collect(ws.Metadata.OmdbAPIKey)
		collect(ws.Metadata.BangumiAccessToken)
		ws.AI.LastMessage = redactSecretInText(ws.AI.LastMessage, ws.AI.APIKey)
		ws.AI.APIKey = ""
		ws.Metadata.TmdbLastMessage = redactSecretInText(ws.Metadata.TmdbLastMessage, ws.Metadata.TmdbAPIKey)
		ws.Metadata.TmdbAPIKey = ""
		ws.Metadata.DoubanLastMessage = redactSecretInText(ws.Metadata.DoubanLastMessage, ws.Metadata.DoubanCookie)
		ws.Metadata.DoubanCookie = ""
		ws.Metadata.OmdbLastMessage = redactSecretInText(ws.Metadata.OmdbLastMessage, ws.Metadata.OmdbAPIKey)
		ws.Metadata.OmdbAPIKey = ""
		ws.Metadata.BangumiLastMessage = redactSecretInText(ws.Metadata.BangumiLastMessage, ws.Metadata.BangumiAccessToken)
		ws.Metadata.BangumiAccessToken = ""
		for i := range ws.Indexers {
			collect(ws.Indexers[i].APIKey)
			ws.Indexers[i].LastMessage = redactSecretInText(ws.Indexers[i].LastMessage, ws.Indexers[i].APIKey)
			ws.Indexers[i].APIKey = ""
		}
		for i := range ws.DownloadClients {
			collect(ws.DownloadClients[i].Password)
			collect(ws.DownloadClients[i].APIKey)
			ws.DownloadClients[i].LastMessage = redactSecretInText(ws.DownloadClients[i].LastMessage, ws.DownloadClients[i].Password)
			ws.DownloadClients[i].LastMessage = redactSecretInText(ws.DownloadClients[i].LastMessage, ws.DownloadClients[i].APIKey)
			ws.DownloadClients[i].Password = ""
			ws.DownloadClients[i].APIKey = ""
		}
	}
	if sys != nil {
		if len(secrets) > 0 && len(sys.HealthChecks) > 0 {
			for i := range sys.HealthChecks {
				for _, sec := range secrets {
					sys.HealthChecks[i].Message = redactSecretInText(sys.HealthChecks[i].Message, sec)
				}
			}
		}
		if role == model.RoleViewer {
			sys.DatabasePath = ""
		}
	}
}

func (s *Service) GetBootstrapPayload() FullBootstrapPayload {
	return s.GetBootstrapPayloadForRole(model.RoleAdmin)
}

func (s *Service) GetBootstrapPayloadForRole(role model.UserRole) FullBootstrapPayload {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ws := cloneWorkspaceSnapshotForRead(s.state.Workspace)
	sys := s.buildSystemStatusLocked()
	sys.ScheduledTasks = ws.ScheduledTasks
	redactWorkspaceSecretsForRole(&ws, &sys, role)
	return FullBootstrapPayload{
		Workspace:    ws,
		SystemStatus: sys,
	}
}

func (s *Service) buildSystemStatusLocked() model.SystemStatus {
	loc, _ := s.primaryLocationLocked()
	tasksCopy := cloneNonNilSlice(s.state.Workspace.ScheduledTasks)
	healthChecks := cloneNonNilSlice(ComputeHealthChecksWithStore(s.state.Workspace, s.store.Path()))
	var cacheStats *model.MetadataCacheStats
	if s.meta != nil {
		st := s.meta.CacheStats(store.NormalizeMetadataConfig(s.state.Workspace.Metadata), false)
		cacheStats = &st
	}
	return model.SystemStatus{
		Version:        "2.4.0",
		GoVersion:      runtime.Version(),
		StorageEngine:  s.store.EngineName(),
		DatabasePath:   s.store.Path(),
		UptimeSeconds:  int64(time.Since(s.startedAt).Seconds()),
		StartedAt:      FormatLocalTimestamp(s.startedAt.In(loc)),
		ServerTime:     FormatLocalTimestamp(time.Now().In(loc)),
		HealthChecks:   healthChecks,
		ScheduledTasks: tasksCopy,
		MetadataCache:  cacheStats,
	}
}
