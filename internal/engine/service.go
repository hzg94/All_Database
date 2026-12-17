package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"jumai/internal/ai"
	"jumai/internal/indexer"
	"jumai/internal/metadata"
	"jumai/internal/model"
	"jumai/internal/security"
	"jumai/internal/sse"
	"jumai/internal/store"
)

var (
	ErrUnauthorized   = errors.New("未登录或会话已失效")
	ErrForbidden      = errors.New("当前账号权限不足")
	ErrNotFound       = errors.New("未找到请求的资源")
	ErrValidation     = errors.New("请求参数校验失败")
	ErrConflict       = errors.New("存在正在进行中的任务冲突")
	ErrTOTPRequired   = errors.New("TOTP_REQUIRED")
	emailPattern      = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	usernamePattern   = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,20}$`)
	avatarGradients   = []string{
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

var legacyDefaultRootFolderIDs = map[string]bool{
	"rf-tv":    true,
	"rf-anime": true,
	"rf-4k":    true,
}

var legacyDefaultQueueIDs = map[string]bool{
	"q-1": true,
	"q-2": true,
}

func NewService(st store.Store, hub *sse.Hub) (*Service, error) {
	loaded, err := st.Load()
	if err != nil {
		return nil, err
	}
	migrated := false

	// Remove legacy seeded default root folders & refresh probes on user-added paths
	cleanedRoots := make([]model.RootFolder, 0, len(loaded.Workspace.RootFolders))
	for _, rf := range loaded.Workspace.RootFolders {
		if legacyDefaultRootFolderIDs[rf.ID] {
			migrated = true
			continue
		}
		cleanedRoots = append(cleanedRoots, ProbeRootFolder(rf, loaded.Workspace.Series))
	}
	loaded.Workspace.RootFolders = cleanedRoots

	// Remove legacy seeded default download queue tasks & reconcile orphaned downloading episode states
	activeQueueEpisodes := make(map[string]bool, len(loaded.Workspace.Queue))
	cleanedQueue := make([]model.QueueItem, 0, len(loaded.Workspace.Queue))
	for _, q := range loaded.Workspace.Queue {
		if legacyDefaultQueueIDs[q.ID] {
			migrated = true
			continue
		}
		if q.ExternalID == "" && q.InfoHash == "" && q.SpeedMBps > 0 {
			q.SpeedMBps = 0
			q.EtaMinutes = 0
			migrated = true
		}
		cleanedQueue = append(cleanedQueue, q)
		activeQueueEpisodes[q.EpisodeID] = true
	}
	loaded.Workspace.Queue = cleanedQueue

	for i := range loaded.Workspace.Series {
		for j := range loaded.Workspace.Series[i].Seasons {
			for k := range loaded.Workspace.Series[i].Seasons[j].Episodes {
				ep := &loaded.Workspace.Series[i].Seasons[j].Episodes[k]
				if ep.Status == model.EpisodeDownloading && !activeQueueEpisodes[ep.ID] {
					if ep.Quality != "" {
						ep.Status = model.EpisodeDownloaded
					} else {
						ep.Status = model.EpisodeMissing
					}
					migrated = true
				}
			}
		}
		// Clean up legacy AI-scan / manual-bind fabricated same-day AirDate stamps (all episodes stamped with AddedAt)
		ser := &loaded.Workspace.Series[i]
		if ser.TmdbID == 0 && ser.AddedAt != "" && !strings.EqualFold(ser.MediaType, "movie") {
			for j := range ser.Seasons {
				eps := ser.Seasons[j].Episodes
				if len(eps) >= 2 {
					allSameAddedAt := true
					for _, ep := range eps {
						if ep.AirDate != ser.AddedAt {
							allSameAddedAt = false
							break
						}
					}
					if allSameAddedAt {
						for k := range ser.Seasons[j].Episodes {
							ser.Seasons[j].Episodes[k].AirDate = ""
						}
						migrated = true
					}
				}
			}
		}
		if ser.TmdbID == 0 && strings.EqualFold(ser.MediaType, "movie") && ser.Source == model.MetadataSourceLocal {
			fakeJan1 := fmt.Sprintf("%d-01-01", ser.Year)
			for j := range ser.Seasons {
				for k := range ser.Seasons[j].Episodes {
					ep := &ser.Seasons[j].Episodes[k]
					if ep.AirDate == ser.AddedAt || (ser.Year > 0 && ep.AirDate == fakeJan1) {
						ep.AirDate = ""
						migrated = true
					}
				}
			}
		}
	}

	if MigrateLegacyFakeIndexers(&loaded.Workspace) {
		migrated = true
	}
	for i := range loaded.Accounts {
		cleanSessions := make([]model.UserSessionDevice, 0, len(loaded.Accounts[i].Profile.Sessions))
		for _, sess := range loaded.Accounts[i].Profile.Sessions {
			if sess.ID == "sess-prowlarr-bridge" {
				migrated = true
				continue
			}
			cleanSessions = append(cleanSessions, sess)
		}
		loaded.Accounts[i].Profile.Sessions = cleanSessions
	}
	for i := range loaded.Workspace.Indexers {
		normIdx := NormalizeIndexer(loaded.Workspace.Indexers[i])
		if normIdx.Status == "online" && normIdx.LastCheckedAt == "" && normIdx.LatencyMs == 0 && normIdx.LastMessage == "" {
			normIdx.Status = "unverified"
			migrated = true
		}
		loaded.Workspace.Indexers[i] = normIdx
	}
	for i := range loaded.Workspace.DownloadClients {
		normDC := NormalizeDownloadClient(loaded.Workspace.DownloadClients[i])
		if normDC.LastCheckedAt == "" && (normDC.ID == "dc-qb" || normDC.ID == "dc-tr" || normDC.ID == "dc-sab") && normDC.Status == "online" {
			normDC.Status = "unverified"
			normDC.LatencyMs = 0
			migrated = true
		}
		loaded.Workspace.DownloadClients[i] = normDC
	}
	loaded.Workspace.Metadata = store.NormalizeMetadataConfig(loaded.Workspace.Metadata)
	loaded.Workspace.AI = store.NormalizeAIConfig(loaded.Workspace.AI)
	normNaming, namingChanged := NormalizeNamingConfig(loaded.Workspace.Naming, true)
	loaded.Workspace.Naming = normNaming
	if namingChanged {
		migrated = true
	}
	for i := range loaded.Accounts {
		acc := &loaded.Accounts[i]
		if freq, fErr := NormalizeDigestFrequency(acc.Profile.Notifications.DigestFrequency); fErr == nil {
			if acc.Profile.Notifications.DigestFrequency != freq {
				acc.Profile.Notifications.DigestFrequency = freq
				migrated = true
			}
		} else {
			acc.Profile.Notifications.DigestFrequency = model.DigestRealtime
			migrated = true
		}
		acc.Profile.Notifications.PendingDigestCount = len(acc.PendingDigest)
	}
	loaded.Workspace.RssSync.SeenItemsCount = len(loaded.Workspace.RssSync.SeenItems)
	if ReconcileScheduledTasksLocked(&loaded.Workspace) {
		migrated = true
	}
	normalizeWorkspaceSnapshotSlices(&loaded.Workspace)
	if loaded.Accounts == nil {
		loaded.Accounts = []model.UserAccount{}
	}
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

type loginFailureRecord struct {
	count        int
	windowStart  time.Time
	lockedUntil  time.Time
}

type usedTotpRecord struct {
	code      string
	expiresAt time.Time
}

const (
	maxLoginFailuresBeforeCooldown = 5
	loginFailureWindow             = 5 * time.Minute
	loginCooldownDuration          = 60 * time.Second
	totpReplayWindow               = 90 * time.Second
)

func (s *Service) checkLoginCooldown(key string, now time.Time) error {
	s.loginGuardMu.Lock()
	defer s.loginGuardMu.Unlock()
	rec, ok := s.loginFailures[key]
	if !ok {
		return nil
	}
	if !rec.lockedUntil.IsZero() && now.Before(rec.lockedUntil) {
		waitSec := int(math.Ceil(rec.lockedUntil.Sub(now).Seconds()))
		if waitSec < 1 {
			waitSec = 1
		}
		return fmt.Errorf("%w: 登录尝试过于频繁，请 %d 秒后再试", ErrUnauthorized, waitSec)
	}
	return nil
}

func (s *Service) recordLoginFailure(key string, now time.Time) {
	s.loginGuardMu.Lock()
	defer s.loginGuardMu.Unlock()
	rec, ok := s.loginFailures[key]
	if !ok || now.Sub(rec.windowStart) > loginFailureWindow || (!rec.lockedUntil.IsZero() && !now.Before(rec.lockedUntil)) {
		rec = loginFailureRecord{
			count:       1,
			windowStart: now,
		}
	} else {
		rec.count++
		if rec.count >= maxLoginFailuresBeforeCooldown {
			rec.lockedUntil = now.Add(loginCooldownDuration)
		}
	}
	s.loginFailures[key] = rec
}

func (s *Service) clearLoginFailures(key string) {
	s.loginGuardMu.Lock()
	delete(s.loginFailures, key)
	s.loginGuardMu.Unlock()
}

func (s *Service) consumeLoginTOTP(userID, rawCode string, now time.Time) bool {
	cleanCode := strings.ReplaceAll(strings.TrimSpace(rawCode), " ", "")
	s.loginGuardMu.Lock()
	defer s.loginGuardMu.Unlock()
	if prev, ok := s.usedTotpCodes[userID]; ok && now.Before(prev.expiresAt) && prev.code == cleanCode {
		return false
	}
	s.usedTotpCodes[userID] = usedTotpRecord{
		code:      cleanCode,
		expiresAt: now.Add(totpReplayWindow),
	}
	return true
}

func (s *Service) clearUsedTOTP(userID string) {
	s.loginGuardMu.Lock()
	delete(s.usedTotpCodes, userID)
	s.loginGuardMu.Unlock()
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
// Authentication, Sessions, TOTP 2FA & Member Management
// ============================================================================

type AuthStatusResponse struct {
	Initialized bool               `json:"initialized"`
	User        *model.UserProfile `json:"user,omitempty"`
}

func sanitizeUserForSession(acc model.UserAccount, currentTokenHash string) model.UserProfile {
	prof := acc.Profile
	if freq, err := NormalizeDigestFrequency(prof.Notifications.DigestFrequency); err == nil {
		prof.Notifications.DigestFrequency = freq
	} else {
		prof.Notifications.DigestFrequency = model.DigestRealtime
	}
	prof.Notifications.PendingDigestCount = len(acc.PendingDigest)
	sessions := make([]model.UserSessionDevice, 0, len(prof.Sessions))
	for _, sess := range prof.Sessions {
		copySess := sess
		copySess.Current = currentTokenHash != "" && sess.TokenHash == currentTokenHash
		sessions = append(sessions, copySess)
	}
	prof.Sessions = sessions
	return prof
}

func (s *Service) GetAuthStatus(rawToken string) AuthStatusResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()

	initialized := len(s.state.Accounts) > 0
	if rawToken == "" {
		return AuthStatusResponse{Initialized: initialized}
	}
	hash := security.HashToken(rawToken)
	for _, acc := range s.state.Accounts {
		for _, sess := range acc.Profile.Sessions {
			if sess.TokenHash == hash {
				u := sanitizeUserForSession(acc, hash)
				return AuthStatusResponse{
					Initialized: initialized,
					User:        &u,
				}
			}
		}
	}
	return AuthStatusResponse{Initialized: initialized}
}

func (s *Service) AuthenticateRequest(rawToken, apiKey string) (*model.UserProfile, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if strings.TrimSpace(apiKey) != "" {
		cleanKey := strings.TrimSpace(apiKey)
		for _, acc := range s.state.Accounts {
			if acc.Profile.APIKey != "" && acc.Profile.APIKey == cleanKey {
				u := sanitizeUserForSession(acc, "")
				return &u, "", nil
			}
		}
		return nil, "", ErrUnauthorized
	}

	if strings.TrimSpace(rawToken) == "" {
		return nil, "", ErrUnauthorized
	}
	hash := security.HashToken(rawToken)
	for _, acc := range s.state.Accounts {
		for _, sess := range acc.Profile.Sessions {
			if sess.TokenHash == hash {
				u := sanitizeUserForSession(acc, hash)
				return &u, hash, nil
			}
		}
	}
	return nil, "", ErrUnauthorized
}

type SetupOwnerInput struct {
	Username        string `json:"username"`
	DisplayName     string `json:"displayName"`
	Email           string `json:"email"`
	Password        string `json:"password"`
	ConfirmPassword string `json:"confirmPassword"`
}

func parseClientDevice(userAgent string) (device string, client string) {
	ua := strings.ToLower(userAgent)
	client = "剧脉 Web 控制台"
	switch {
	case strings.Contains(ua, "iphone") || strings.Contains(ua, "ipad"):
		device = "iOS 移动设备 · Safari"
	case strings.Contains(ua, "android"):
		device = "Android 移动设备 · Chrome"
	case strings.Contains(ua, "macintosh") || strings.Contains(ua, "mac os"):
		device = "macOS 桌面端 · 浏览器"
	case strings.Contains(ua, "windows"):
		device = "Windows 桌面端 · 浏览器"
	case strings.Contains(ua, "linux"):
		device = "Linux 节点 · 浏览器"
	case strings.Contains(ua, "curl"):
		device = "命令行终端"
		client = "cURL / 自动化脚本"
	default:
		device = "当前浏览器 · 桌面端"
	}
	return device, client
}

func (s *Service) SetupOwner(input SetupOwnerInput, userAgent, remoteIP string) (model.UserProfile, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.state.Accounts) > 0 {
		return model.UserProfile{}, "", fmt.Errorf("%w: 当前私人实例已完成初始化，不允许公开注册新账号", ErrValidation)
	}

	username := strings.TrimSpace(input.Username)
	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = username
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))

	if !usernamePattern.MatchString(username) {
		return model.UserProfile{}, "", fmt.Errorf("%w: 管理员用户名需为 3–20 位字母、数字、下划线或连字符", ErrValidation)
	}
	if !emailPattern.MatchString(email) {
		return model.UserProfile{}, "", fmt.Errorf("%w: 请输入有效的电子邮箱地址", ErrValidation)
	}
	if len(input.Password) < 6 {
		return model.UserProfile{}, "", fmt.Errorf("%w: 登录密码长度至少为 6 位字符", ErrValidation)
	}
	if input.Password != input.ConfirmPassword {
		return model.UserProfile{}, "", fmt.Errorf("%w: 两次输入的密码不一致", ErrValidation)
	}

	pwdHash, err := security.HashPassword(input.Password)
	if err != nil {
		return model.UserProfile{}, "", err
	}
	apiKey, err := security.GenerateAPIKey()
	if err != nil {
		return model.UserProfile{}, "", err
	}
	rawToken, tokenHash, err := security.GenerateSessionToken()
	if err != nil {
		return model.UserProfile{}, "", err
	}

	now := time.Now()
	today := FormatTodayISO(now)
	nowLabel := FormatLocalTimestamp(now)
	device, client := parseClientDevice(userAgent)
	if remoteIP == "" {
		remoteIP = "127.0.0.1"
	}

	defaultQP := "qp-4k-hdr"
	if len(s.state.Workspace.QualityProfiles) > 0 {
		defaultQP = s.state.Workspace.QualityProfiles[0].ID
		for _, qp := range s.state.Workspace.QualityProfiles {
			if qp.ID == "qp-4k-hdr" {
				defaultQP = qp.ID
				break
			}
		}
	}

	profile := model.UserProfile{
		ID:                      security.GenerateID("usr-owner"),
		Username:                username,
		DisplayName:             displayName,
		Email:                   email,
		Role:                    model.RoleAdmin,
		Bio:                     "私人剧集库管理员，负责自动化监控、索引器调度与画质洗版策略。",
		Timezone:                "Asia/Shanghai",
		Language:                "zh-CN",
		ThemeMode:               "system",
		AccentTheme:             "sky",
		DefaultQualityProfileID: defaultQP,
		AvatarInitials:          DeriveAvatarInitials(displayName, username),
		AvatarHue:               "from-sky-500 to-indigo-500",
		CreatedAt:               today,
		LastLoginAt:             nowLabel,
		TwoFactorEnabled:        false,
		APIKey:                  apiKey,
		APIKeyCreatedAt:         today,
		Notifications: model.NotificationPrefs{
			OnGrab:          true,
			OnImport:        true,
			OnUpgrade:       true,
			OnHealthIssue:   true,
			DigestFrequency: model.DigestRealtime,
		},
		Sessions: []model.UserSessionDevice{
			{
				ID:         security.GenerateID("sess"),
				TokenHash:  tokenHash,
				Device:     device,
				Client:     client,
				Location:   "本地私有网络",
				IP:         remoteIP,
				CreatedAt:  nowLabel,
				LastActive: "当前活跃",
				Current:    true,
			},
		},
	}

	acc := model.UserAccount{
		Profile:      profile,
		PasswordHash: pwdHash,
	}
	s.state.Accounts = []model.UserAccount{acc}
	if err := s.persistLocked(); err != nil {
		return model.UserProfile{}, "", err
	}
	return sanitizeUserForSession(acc, tokenHash), rawToken, nil
}

type LoginInput struct {
	Identifier string `json:"identifier"`
	Password   string `json:"password"`
	TotpCode   string `json:"totpCode,omitempty"`
}

func (s *Service) Login(input LoginInput, userAgent, remoteIP string) (model.UserProfile, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.state.Accounts) == 0 {
		return model.UserProfile{}, "", fmt.Errorf("%w: 实例尚未初始化，请先创建管理员账号", ErrValidation)
	}
	cleanID := strings.ToLower(strings.TrimSpace(input.Identifier))
	if cleanID == "" || input.Password == "" {
		return model.UserProfile{}, "", fmt.Errorf("%w: 请输入账号与登录密码", ErrValidation)
	}
	cleanIP := strings.TrimSpace(remoteIP)
	if cleanIP == "" {
		cleanIP = "127.0.0.1"
	}
	now := time.Now()
	rateKey := cleanID + "|" + cleanIP
	if err := s.checkLoginCooldown(rateKey, now); err != nil {
		return model.UserProfile{}, "", err
	}

	idx := -1
	for i, acc := range s.state.Accounts {
		if strings.ToLower(acc.Profile.Username) == cleanID || strings.ToLower(acc.Profile.Email) == cleanID {
			idx = i
			break
		}
	}
	if idx == -1 {
		s.recordLoginFailure(rateKey, now)
		return model.UserProfile{}, "", fmt.Errorf("%w: 账号不存在，请核对用户名或邮箱", ErrUnauthorized)
	}

	target := &s.state.Accounts[idx]
	if !security.VerifyPassword(input.Password, target.PasswordHash) {
		s.recordLoginFailure(rateKey, now)
		return model.UserProfile{}, "", fmt.Errorf("%w: 密码不正确，请重新输入", ErrUnauthorized)
	}

	if target.Profile.TwoFactorEnabled && target.TotpSecret != "" {
		if strings.TrimSpace(input.TotpCode) == "" {
			return model.UserProfile{}, "", ErrTOTPRequired
		}
		if !security.VerifyTOTPCode(target.TotpSecret, input.TotpCode, now) {
			s.recordLoginFailure(rateKey, now)
			return model.UserProfile{}, "", fmt.Errorf("%w: 动态口令验证码无效或已过期", ErrUnauthorized)
		}
		if !s.consumeLoginTOTP(target.Profile.ID, input.TotpCode, now) {
			return model.UserProfile{}, "", fmt.Errorf("%w: 该动态口令已使用，请等待下一个 30 秒周期的新验证码", ErrUnauthorized)
		}
	}
	s.clearLoginFailures(rateKey)

	rawToken, tokenHash, err := security.GenerateSessionToken()
	if err != nil {
		return model.UserProfile{}, "", err
	}
	nowLabel := FormatLocalTimestamp(time.Now())
	device, client := parseClientDevice(userAgent)
	if remoteIP == "" {
		remoteIP = "127.0.0.1"
	}

	newSess := model.UserSessionDevice{
		ID:         security.GenerateID("sess"),
		TokenHash:  tokenHash,
		Device:     device,
		Client:     client,
		Location:   "本地私有网络",
		IP:         remoteIP,
		CreatedAt:  nowLabel,
		LastActive: nowLabel,
		Current:    true,
	}
	target.Profile.LastLoginAt = nowLabel
	target.Profile.Sessions = append([]model.UserSessionDevice{newSess}, target.Profile.Sessions...)
	if len(target.Profile.Sessions) > 15 {
		target.Profile.Sessions = target.Profile.Sessions[:15]
	}

	if err := s.persistLocked(); err != nil {
		return model.UserProfile{}, "", err
	}
	return sanitizeUserForSession(*target, tokenHash), rawToken, nil
}

func (s *Service) Logout(userID, tokenHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.state.Accounts {
		if s.state.Accounts[i].Profile.ID != userID {
			continue
		}
		filtered := make([]model.UserSessionDevice, 0, len(s.state.Accounts[i].Profile.Sessions))
		for _, sess := range s.state.Accounts[i].Profile.Sessions {
			if tokenHash != "" && sess.TokenHash == tokenHash {
				continue
			}
			filtered = append(filtered, sess)
		}
		s.state.Accounts[i].Profile.Sessions = filtered
		return s.persistLocked()
	}
	return nil
}

type UpdateProfileInput struct {
	DisplayName             *string                  `json:"displayName,omitempty"`
	Email                   *string                  `json:"email,omitempty"`
	Bio                     *string                  `json:"bio,omitempty"`
	Timezone                *string                  `json:"timezone,omitempty"`
	Language                *string                  `json:"language,omitempty"`
	ThemeMode               *string                  `json:"themeMode,omitempty"`
	AccentTheme             *string                  `json:"accentTheme,omitempty"`
	DefaultQualityProfileID *string                  `json:"defaultQualityProfileId,omitempty"`
	Notifications           *model.NotificationPrefs `json:"notifications,omitempty"`
}

var validThemeModes = map[string]bool{
	"light":  true,
	"dark":   true,
	"system": true,
}

var validAccentThemes = map[string]bool{
	"sky":     true,
	"indigo":  true,
	"violet":  true,
	"emerald": true,
	"amber":   true,
	"rose":    true,
}

func (s *Service) UpdateProfile(userID, tokenHash string, input UpdateProfileInput) (model.UserProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i, acc := range s.state.Accounts {
		if acc.Profile.ID == userID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return model.UserProfile{}, ErrNotFound
	}

	prof := &s.state.Accounts[idx].Profile
	if input.DisplayName != nil {
		dn := strings.TrimSpace(*input.DisplayName)
		if dn == "" {
			return model.UserProfile{}, fmt.Errorf("%w: 显示名称不能为空", ErrValidation)
		}
		prof.DisplayName = dn
		prof.AvatarInitials = DeriveAvatarInitials(dn, prof.Username)
	}
	if input.Email != nil {
		em := strings.ToLower(strings.TrimSpace(*input.Email))
		if !emailPattern.MatchString(em) {
			return model.UserProfile{}, fmt.Errorf("%w: 请输入有效的电子邮箱地址", ErrValidation)
		}
		for i, other := range s.state.Accounts {
			if i != idx && strings.ToLower(other.Profile.Email) == em {
				return model.UserProfile{}, fmt.Errorf("%w: 该邮箱已被其他成员账号使用", ErrValidation)
			}
		}
		prof.Email = em
	}
	if input.Bio != nil {
		prof.Bio = strings.TrimSpace(*input.Bio)
	}
	if input.Timezone != nil && strings.TrimSpace(*input.Timezone) != "" {
		_, canonicalTZ, err := ResolveTimezoneLocation(*input.Timezone)
		if err != nil {
			return model.UserProfile{}, err
		}
		prof.Timezone = canonicalTZ
	}
	if input.Language != nil && strings.TrimSpace(*input.Language) != "" {
		normLang, err := NormalizeLocale(*input.Language)
		if err != nil {
			return model.UserProfile{}, err
		}
		prof.Language = normLang
	}
	if input.ThemeMode != nil && *input.ThemeMode != "" {
		tm := strings.ToLower(strings.TrimSpace(*input.ThemeMode))
		if !validThemeModes[tm] {
			return model.UserProfile{}, fmt.Errorf("%w: 不支持的外观模式 %s", ErrValidation, tm)
		}
		prof.ThemeMode = tm
	}
	if input.AccentTheme != nil && *input.AccentTheme != "" {
		at := strings.ToLower(strings.TrimSpace(*input.AccentTheme))
		if !validAccentThemes[at] {
			return model.UserProfile{}, fmt.Errorf("%w: 不支持的主题配色 %s", ErrValidation, at)
		}
		prof.AccentTheme = at
	}
	if input.DefaultQualityProfileID != nil && *input.DefaultQualityProfileID != "" {
		prof.DefaultQualityProfileID = *input.DefaultQualityProfileID
	}
	if input.Notifications != nil {
		normNotif, err := NormalizeAndValidateNotificationPrefs(*input.Notifications, prof.Notifications)
		if err != nil {
			return model.UserProfile{}, err
		}
		prof.Notifications = normNotif
	}

	if err := s.persistLocked(); err != nil {
		return model.UserProfile{}, err
	}
	return sanitizeUserForSession(s.state.Accounts[idx], tokenHash), nil
}

func (s *Service) ChangePassword(userID, currentPwd, newPwd, confirmPwd string, keepTokenHash ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	currentTH := ""
	if len(keepTokenHash) > 0 {
		currentTH = strings.TrimSpace(keepTokenHash[0])
	}

	for i := range s.state.Accounts {
		if s.state.Accounts[i].Profile.ID != userID {
			continue
		}
		if !security.VerifyPassword(currentPwd, s.state.Accounts[i].PasswordHash) {
			return fmt.Errorf("%w: 当前密码验证失败", ErrValidation)
		}
		if len(newPwd) < 6 {
			return fmt.Errorf("%w: 新密码长度至少为 6 位字符", ErrValidation)
		}
		if newPwd != confirmPwd {
			return fmt.Errorf("%w: 两次输入的新密码不一致", ErrValidation)
		}
		if newPwd == currentPwd {
			return fmt.Errorf("%w: 新密码不能与当前密码相同", ErrValidation)
		}
		hash, err := security.HashPassword(newPwd)
		if err != nil {
			return err
		}
		s.state.Accounts[i].PasswordHash = hash
		if currentTH != "" {
			kept := make([]model.UserSessionDevice, 0, 1)
			for _, sess := range s.state.Accounts[i].Profile.Sessions {
				if sess.TokenHash == currentTH {
					kept = append(kept, sess)
				}
			}
			s.state.Accounts[i].Profile.Sessions = kept
		} else {
			s.state.Accounts[i].Profile.Sessions = []model.UserSessionDevice{}
		}
		return s.persistLocked()
	}
	return ErrNotFound
}

type TOTPSetupPayload struct {
	Secret     string `json:"secret"`
	OtpAuthURI string `json:"otpAuthUri"`
	SampleCode string `json:"sampleCode"`
}

func (s *Service) BeginTOTPSetup(userID string) (TOTPSetupPayload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.state.Accounts {
		if s.state.Accounts[i].Profile.ID != userID {
			continue
		}
		secret, err := security.GenerateTOTPSecret()
		if err != nil {
			return TOTPSetupPayload{}, err
		}
		s.state.Accounts[i].PendingTotpSecret = secret
		if err := s.persistLocked(); err != nil {
			return TOTPSetupPayload{}, err
		}
		uri := security.BuildOTPAuthURI("Jumai", s.state.Accounts[i].Profile.Email, secret)
		sample, _ := security.ComputeTOTPCode(secret, time.Now())
		return TOTPSetupPayload{
			Secret:     secret,
			OtpAuthURI: uri,
			SampleCode: sample,
		}, nil
	}
	return TOTPSetupPayload{}, ErrNotFound
}

func (s *Service) VerifyAndEnableTOTP(userID, tokenHash, code string) (model.UserProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.state.Accounts {
		if s.state.Accounts[i].Profile.ID != userID {
			continue
		}
		secret := s.state.Accounts[i].PendingTotpSecret
		if secret == "" {
			secret = s.state.Accounts[i].TotpSecret
		}
		if secret == "" {
			return model.UserProfile{}, fmt.Errorf("%w: 请先生成两步验证密钥", ErrValidation)
		}
		if !security.VerifyTOTPCode(secret, code, time.Now()) {
			return model.UserProfile{}, fmt.Errorf("%w: 6 位动态验证码校验未通过", ErrValidation)
		}
		s.state.Accounts[i].TotpSecret = secret
		s.state.Accounts[i].PendingTotpSecret = ""
		s.state.Accounts[i].Profile.TwoFactorEnabled = true
		if err := s.persistLocked(); err != nil {
			return model.UserProfile{}, err
		}
		return sanitizeUserForSession(s.state.Accounts[i], tokenHash), nil
	}
	return model.UserProfile{}, ErrNotFound
}

func (s *Service) DisableTOTP(userID, tokenHash, currentPassword, totpCode string) (model.UserProfile, error) {
	if strings.TrimSpace(tokenHash) == "" {
		return model.UserProfile{}, fmt.Errorf("%w: 解绑两步验证必须通过 Web 登录会话操作，不支持仅凭 API Key 调用", ErrForbidden)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.state.Accounts {
		if s.state.Accounts[i].Profile.ID != userID {
			continue
		}
		acc := &s.state.Accounts[i]
		pwdOK := currentPassword != "" && security.VerifyPassword(currentPassword, acc.PasswordHash)
		otpOK := strings.TrimSpace(totpCode) != "" && acc.TotpSecret != "" && security.VerifyTOTPCode(acc.TotpSecret, totpCode, time.Now())
		if !pwdOK && !otpOK {
			return model.UserProfile{}, fmt.Errorf("%w: 解绑两步验证需验证当前登录密码或 6 位实时动态口令", ErrValidation)
		}
		acc.TotpSecret = ""
		acc.PendingTotpSecret = ""
		acc.Profile.TwoFactorEnabled = false
		s.clearUsedTOTP(userID)
		if err := s.persistLocked(); err != nil {
			return model.UserProfile{}, err
		}
		return sanitizeUserForSession(*acc, tokenHash), nil
	}
	return model.UserProfile{}, ErrNotFound
}

func (s *Service) RotateAPIKey(userID, tokenHash string) (model.UserProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.state.Accounts {
		if s.state.Accounts[i].Profile.ID != userID {
			continue
		}
		key, err := security.GenerateAPIKey()
		if err != nil {
			return model.UserProfile{}, err
		}
		s.state.Accounts[i].Profile.APIKey = key
		s.state.Accounts[i].Profile.APIKeyCreatedAt = FormatTodayISO(time.Now())
		if err := s.persistLocked(); err != nil {
			return model.UserProfile{}, err
		}
		return sanitizeUserForSession(s.state.Accounts[i], tokenHash), nil
	}
	return model.UserProfile{}, ErrNotFound
}

func (s *Service) RevokeSession(userID, tokenHash, sessionID string) (model.UserProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.state.Accounts {
		if s.state.Accounts[i].Profile.ID != userID {
			continue
		}
		found := false
		next := make([]model.UserSessionDevice, 0, len(s.state.Accounts[i].Profile.Sessions))
		for _, sess := range s.state.Accounts[i].Profile.Sessions {
			if sess.ID == sessionID {
				if tokenHash != "" && sess.TokenHash == tokenHash {
					return model.UserProfile{}, fmt.Errorf("%w: 无法直接注销当前活跃会话，请使用退出登录", ErrValidation)
				}
				found = true
				continue
			}
			next = append(next, sess)
		}
		if !found {
			return model.UserProfile{}, ErrNotFound
		}
		s.state.Accounts[i].Profile.Sessions = next
		if err := s.persistLocked(); err != nil {
			return model.UserProfile{}, err
		}
		return sanitizeUserForSession(s.state.Accounts[i], tokenHash), nil
	}
	return model.UserProfile{}, ErrNotFound
}

func (s *Service) ResetInstanceAuth() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Accounts = []model.UserAccount{}
	return s.persistLocked()
}

// Member Management (Admin RBAC)
func maskMemberProfile(acc model.UserAccount) model.UserProfile {
	p := sanitizeUserForSession(acc, "")
	if len(p.APIKey) >= 6 {
		p.APIKey = p.APIKey[:6] + "••••••••"
	} else if p.APIKey != "" {
		p.APIKey = "••••••••"
	}
	return p
}

func isValidUserRole(role model.UserRole) bool {
	return role == model.RoleAdmin || role == model.RoleCurator || role == model.RoleViewer
}

func userRoleRank(role model.UserRole) int {
	switch role {
	case model.RoleAdmin:
		return 3
	case model.RoleCurator:
		return 2
	case model.RoleViewer:
		return 1
	default:
		return 0
	}
}

func (s *Service) countAdminsLocked() int {
	cnt := 0
	for _, acc := range s.state.Accounts {
		if acc.Profile.Role == model.RoleAdmin {
			cnt++
		}
	}
	return cnt
}

func (s *Service) ListMembers() []model.UserProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.UserProfile, 0, len(s.state.Accounts))
	for _, acc := range s.state.Accounts {
		out = append(out, maskMemberProfile(acc))
	}
	return out
}

type CreateMemberInput struct {
	Username    string         `json:"username"`
	DisplayName string         `json:"displayName"`
	Email       string         `json:"email"`
	Password    string         `json:"password"`
	Role        model.UserRole `json:"role"`
}

func (s *Service) CreateMember(input CreateMemberInput) (model.UserProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	username := strings.TrimSpace(input.Username)
	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = username
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if !usernamePattern.MatchString(username) {
		return model.UserProfile{}, fmt.Errorf("%w: 用户名需为 3–20 位字母、数字、下划线或连字符", ErrValidation)
	}
	if !emailPattern.MatchString(email) {
		return model.UserProfile{}, fmt.Errorf("%w: 请输入有效邮箱地址", ErrValidation)
	}
	if len(input.Password) < 6 {
		return model.UserProfile{}, fmt.Errorf("%w: 初始密码至少 6 位字符", ErrValidation)
	}
	if strings.TrimSpace(string(input.Role)) == "" {
		input.Role = model.RoleViewer
	} else if !isValidUserRole(input.Role) {
		return model.UserProfile{}, fmt.Errorf("%w: 不支持的角色权限 %s", ErrValidation, input.Role)
	}
	for _, acc := range s.state.Accounts {
		if strings.EqualFold(acc.Profile.Username, username) || strings.EqualFold(acc.Profile.Email, email) {
			return model.UserProfile{}, fmt.Errorf("%w: 用户名或邮箱已存在", ErrValidation)
		}
	}

	hash, err := security.HashPassword(input.Password)
	if err != nil {
		return model.UserProfile{}, err
	}
	apiKey, err := security.GenerateAPIKey()
	if err != nil {
		return model.UserProfile{}, err
	}
	today := FormatTodayISO(time.Now())
	hue := avatarGradients[len(s.state.Accounts)%len(avatarGradients)]
	prof := model.UserProfile{
		ID:                      security.GenerateID("usr"),
		Username:                username,
		DisplayName:             displayName,
		Email:                   email,
		Role:                    input.Role,
		Bio:                     "团队协作账号",
		Timezone:                "Asia/Shanghai",
		Language:                "zh-CN",
		ThemeMode:               "system",
		AccentTheme:             "sky",
		DefaultQualityProfileID: "qp-1080-web",
		AvatarInitials:          DeriveAvatarInitials(displayName, username),
		AvatarHue:               hue,
		CreatedAt:               today,
		LastLoginAt:             "尚未登录",
		APIKey:                  apiKey,
		APIKeyCreatedAt:         today,
		Notifications: model.NotificationPrefs{
			OnGrab:          true,
			OnImport:        true,
			OnUpgrade:       false,
			OnHealthIssue:   false,
			DigestFrequency: model.DigestDaily,
		},
		Sessions: []model.UserSessionDevice{},
	}
	acc := model.UserAccount{
		Profile:      prof,
		PasswordHash: hash,
	}
	s.state.Accounts = append(s.state.Accounts, acc)
	if err := s.persistLocked(); err != nil {
		return model.UserProfile{}, err
	}
	return maskMemberProfile(acc), nil
}

type UpdateMemberInput struct {
	Role        *model.UserRole `json:"role,omitempty"`
	DisplayName *string         `json:"displayName,omitempty"`
	Email       *string         `json:"email,omitempty"`
}

func (s *Service) UpdateMember(actorID, targetID string, input UpdateMemberInput) (model.UserProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if input.Role == nil && input.DisplayName == nil && input.Email == nil {
		return model.UserProfile{}, fmt.Errorf("%w: 未提供待更新的成员属性", ErrValidation)
	}

	idx := -1
	for i, acc := range s.state.Accounts {
		if acc.Profile.ID == targetID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return model.UserProfile{}, ErrNotFound
	}

	prof := &s.state.Accounts[idx].Profile
	if input.Role != nil {
		nextRole := model.UserRole(strings.ToLower(strings.TrimSpace(string(*input.Role))))
		if !isValidUserRole(nextRole) {
			return model.UserProfile{}, fmt.Errorf("%w: 不支持的角色权限 %s", ErrValidation, *input.Role)
		}
		if actorID == targetID && nextRole != model.RoleAdmin {
			return model.UserProfile{}, fmt.Errorf("%w: 不能降级当前登录管理员自身的权限角色", ErrValidation)
		}
		if prof.Role == model.RoleAdmin && nextRole != model.RoleAdmin && s.countAdminsLocked() <= 1 {
			return model.UserProfile{}, fmt.Errorf("%w: 系统中至少需要保留一名系统管理员", ErrValidation)
		}
		prevRank := userRoleRank(prof.Role)
		nextRank := userRoleRank(nextRole)
		prof.Role = nextRole
		if nextRank < prevRank {
			if newKey, kErr := security.GenerateAPIKey(); kErr == nil {
				prof.APIKey = newKey
				prof.APIKeyCreatedAt = FormatTodayISO(time.Now())
			}
		}
	}

	if input.DisplayName != nil {
		dn := strings.TrimSpace(*input.DisplayName)
		if dn == "" {
			return model.UserProfile{}, fmt.Errorf("%w: 显示名称不能为空", ErrValidation)
		}
		prof.DisplayName = dn
		prof.AvatarInitials = DeriveAvatarInitials(dn, prof.Username)
	}

	if input.Email != nil {
		em := strings.ToLower(strings.TrimSpace(*input.Email))
		if !emailPattern.MatchString(em) {
			return model.UserProfile{}, fmt.Errorf("%w: 请输入有效邮箱地址", ErrValidation)
		}
		for i, other := range s.state.Accounts {
			if i != idx && strings.EqualFold(other.Profile.Email, em) {
				return model.UserProfile{}, fmt.Errorf("%w: 该邮箱已被其他成员账号使用", ErrValidation)
			}
		}
		prof.Email = em
	}

	if err := s.persistLocked(); err != nil {
		return model.UserProfile{}, err
	}
	return maskMemberProfile(s.state.Accounts[idx]), nil
}

type ResetMemberPasswordInput struct {
	NewPassword     string `json:"newPassword"`
	ConfirmPassword string `json:"confirmPassword"`
	RevokeSessions  *bool  `json:"revokeSessions,omitempty"`
	ResetTotp       bool   `json:"resetTotp,omitempty"`
}

func (s *Service) ResetMemberPassword(actorID, actorTokenHash, targetID string, input ResetMemberPasswordInput) (model.UserProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i, acc := range s.state.Accounts {
		if acc.Profile.ID == targetID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return model.UserProfile{}, ErrNotFound
	}

	if len(input.NewPassword) < 6 {
		return model.UserProfile{}, fmt.Errorf("%w: 新密码长度至少为 6 位字符", ErrValidation)
	}
	if input.NewPassword != input.ConfirmPassword {
		return model.UserProfile{}, fmt.Errorf("%w: 两次输入的新密码不一致", ErrValidation)
	}

	hash, err := security.HashPassword(input.NewPassword)
	if err != nil {
		return model.UserProfile{}, err
	}

	target := &s.state.Accounts[idx]
	target.PasswordHash = hash

	revoke := true
	if input.RevokeSessions != nil {
		revoke = *input.RevokeSessions
	}
	if revoke {
		if actorID == targetID && actorTokenHash != "" {
			kept := make([]model.UserSessionDevice, 0, 1)
			for _, sess := range target.Profile.Sessions {
				if sess.TokenHash == actorTokenHash {
					kept = append(kept, sess)
				}
			}
			target.Profile.Sessions = kept
		} else {
			target.Profile.Sessions = []model.UserSessionDevice{}
		}
	}

	if input.ResetTotp {
		target.TotpSecret = ""
		target.PendingTotpSecret = ""
		target.Profile.TwoFactorEnabled = false
		s.clearUsedTOTP(targetID)
	}

	if err := s.persistLocked(); err != nil {
		return model.UserProfile{}, err
	}
	return maskMemberProfile(*target), nil
}

func (s *Service) DeleteMember(actorID, targetID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if actorID == targetID {
		return fmt.Errorf("%w: 不能删除当前登录的管理员自身账号", ErrValidation)
	}
	next := make([]model.UserAccount, 0, len(s.state.Accounts))
	removed := false
	for _, acc := range s.state.Accounts {
		if acc.Profile.ID == targetID {
			removed = true
			continue
		}
		next = append(next, acc)
	}
	if !removed {
		return ErrNotFound
	}
	s.state.Accounts = next
	return s.persistLocked()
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

func redactWorkspaceSecretsForRole(ws *model.WorkspaceSnapshot, sys *model.SystemStatus, role model.UserRole) {
	if role == model.RoleAdmin {
		return
	}
	if ws != nil {
		ws.AI.APIKey = ""
		ws.Metadata.TmdbAPIKey = ""
		ws.Metadata.DoubanCookie = ""
		for i := range ws.Indexers {
			ws.Indexers[i].APIKey = ""
		}
		for i := range ws.DownloadClients {
			ws.DownloadClients[i].Password = ""
			ws.DownloadClients[i].APIKey = ""
		}
	}
	if sys != nil && role == model.RoleViewer {
		sys.DatabasePath = ""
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

// ============================================================================
// Series, Seasons, Episodes & Mass Editor
// ============================================================================

type AddSeriesInput struct {
	CatalogItem      model.CatalogSeriesItem `json:"catalogItem"`
	QualityProfileID string                  `json:"qualityProfileId"`
	RootFolder       string                  `json:"rootFolder"`
	MonitorStrategy  model.MonitorStrategy   `json:"monitorStrategy"`
	SearchMissingNow bool                    `json:"searchMissingNow"`
	SaveToCatalog    bool                    `json:"saveToCatalog"`
}

func (s *Service) AddSeries(input AddSeriesInput) (model.Series, int, error) {
	created, queued, _, err := s.AddSeriesEx(input)
	return created, queued, err
}

func (s *Service) AddSeriesEx(input AddSeriesInput) (model.Series, int, string, error) {
	if strings.TrimSpace(input.CatalogItem.Title) == "" && input.CatalogItem.TmdbID <= 0 && strings.TrimSpace(input.CatalogItem.DoubanID) == "" {
		return model.Series{}, 0, "", fmt.Errorf("%w: 剧集标题不能为空", ErrValidation)
	}

	// Perform TMDB / Douban detail & episode hydration outside s.mu lock
	cat := s.hydrateCatalogItemForAdd(input.CatalogItem)

	s.mu.Lock()
	title := strings.TrimSpace(cat.Title)
	if title == "" {
		title = strings.TrimSpace(input.CatalogItem.Title)
	}
	if title == "" {
		s.mu.Unlock()
		return model.Series{}, 0, "", fmt.Errorf("%w: 剧集标题不能为空", ErrValidation)
	}
	cat.Title = title

	for _, existing := range s.state.Workspace.Series {
		if cat.TmdbID > 0 && existing.TmdbID == cat.TmdbID && (cat.MediaType == "" || existing.MediaType == "" || existing.MediaType == cat.MediaType) {
			s.mu.Unlock()
			return model.Series{}, 0, "", fmt.Errorf("%w: 《%s》(TMDB #%d) 已在剧集库中，无需重复添加", ErrValidation, existing.Title, cat.TmdbID)
		}
		if cat.DoubanID != "" && existing.DoubanID == cat.DoubanID {
			s.mu.Unlock()
			return model.Series{}, 0, "", fmt.Errorf("%w: 《%s》(豆瓣 #%s) 已在剧集库中，无需重复添加", ErrValidation, existing.Title, cat.DoubanID)
		}
		if cat.TmdbID > 0 && existing.TmdbID > 0 && existing.TmdbID != cat.TmdbID {
			continue
		}
		if cat.DoubanID != "" && existing.DoubanID != "" && existing.DoubanID != cat.DoubanID {
			continue
		}
		if isConflictingAnimeSeriesType(cat.SeriesType, existing.SeriesType, cat.MediaType) {
			continue
		}
		if strings.EqualFold(existing.Title, title) && (cat.MediaType == "" || existing.MediaType == "" || existing.MediaType == cat.MediaType) {
			s.mu.Unlock()
			return model.Series{}, 0, "", fmt.Errorf("%w: 《%s》已在剧集库中，无需重复添加", ErrValidation, title)
		}
	}

	if cat.CatalogID == "" {
		cat.CatalogID = security.GenerateID("cat")
	}
	if cat.OriginalTitle == "" {
		cat.OriginalTitle = title
	}
	if cat.Year <= 0 {
		cat.Year = time.Now().Year()
	}
	if cat.Network == "" {
		cat.Network = "Streaming"
	}
	if cat.Status == "" {
		cat.Status = model.SeriesContinuing
	}
	if cat.SeriesType == "" {
		cat.SeriesType = model.SeriesStandard
	}
	if cat.RuntimeMinutes <= 0 {
		if cat.SeriesType == model.SeriesAnime {
			cat.RuntimeMinutes = 24
		} else {
			cat.RuntimeMinutes = 50
		}
	}
	if len(cat.Genres) == 0 {
		cat.Genres = []string{"剧情"}
	}
	if cat.AccentHue == "" {
		cat.AccentHue = "#0EA5E9"
	}
	if cat.SeasonsCount <= 0 {
		cat.SeasonsCount = 1
	}
	if len(cat.Seasons) == 0 {
		if cat.SeasonsCount > 12 {
			cat.SeasonsCount = 12
		}
		if cat.EpisodesPerSeason <= 0 {
			cat.EpisodesPerSeason = 6
		}
		if cat.EpisodesPerSeason > 36 {
			cat.EpisodesPerSeason = 36
		}
	}

	if input.SaveToCatalog {
		existsInCat := false
		for _, c := range s.state.Workspace.Catalog {
			if strings.EqualFold(c.Title, cat.Title) || (cat.TmdbID > 0 && c.TmdbID == cat.TmdbID) || (cat.DoubanID != "" && c.DoubanID == cat.DoubanID) {
				existsInCat = true
				break
			}
		}
		if !existsInCat {
			catCopy := cat
			catCopy.Seasons = nil
			s.state.Workspace.Catalog = append([]model.CatalogSeriesItem{catCopy}, s.state.Workspace.Catalog...)
		}
	}

	seriesID := security.GenerateID("ser")
	loc, _ := s.primaryLocationLocked()
	now := time.Now().In(loc)
	today := FormatTodayISO(now)

	var seasons []model.Season
	if len(cat.Seasons) > 0 {
		seasons = buildSeasonsFromHydrated(seriesID, cat.Seasons, input.MonitorStrategy, today)
	}
	if len(seasons) == 0 {
		seasons = make([]model.Season, 0, cat.SeasonsCount)
		for sn := 1; sn <= cat.SeasonsCount; sn++ {
			eps := make([]model.Episode, 0, cat.EpisodesPerSeason)
			for en := 1; en <= cat.EpisodesPerSeason; en++ {
				isPastYear := cat.Year > 0 && cat.Year < now.Year()
				isFuture := !isPastYear && sn == cat.SeasonsCount && en == cat.EpisodesPerSeason && cat.Status == model.SeriesContinuing
				airDate := ""
				if !isPastYear && cat.Source != model.MetadataSourceDouban && cat.Source != model.MetadataSourceLocal {
					if isFuture {
						airDate = FormatTodayISO(now.AddDate(0, 0, 4))
					} else {
						offsetDays := (cat.EpisodesPerSeason - en + 1) * 7
						airDate = FormatTodayISO(now.AddDate(0, 0, -offsetDays))
					}
				}
				var monitored bool
				switch input.MonitorStrategy {
				case model.MonitorAll:
					monitored = true
				case model.MonitorFuture:
					monitored = isFuture
				case model.MonitorMissing:
					monitored = !isFuture
				default:
					monitored = false
				}
				epStatus := model.EpisodeMissing
				if isFuture {
					epStatus = model.EpisodeUpcoming
				}
				eps = append(eps, model.Episode{
					ID:            fmt.Sprintf("ep-%s-s%de%d", seriesID, sn, en),
					SeasonNumber:  sn,
					EpisodeNumber: en,
					Title:         fmt.Sprintf("第 %d 集", en),
					AirDate:       airDate,
					Monitored:     monitored,
					Status:        epStatus,
				})
			}
			seasons = append(seasons, model.Season{
				SeasonNumber: sn,
				Monitored:    input.MonitorStrategy != model.MonitorNone,
				Episodes:     eps,
			})
		}
	}

	posterKey := cat.PosterKey
	if posterKey == "" {
		posterKey = cat.CatalogID
	}

	created := model.Series{
		ID:               seriesID,
		Title:            title,
		OriginalTitle:    cat.OriginalTitle,
		Year:             cat.Year,
		MediaType:        cat.MediaType,
		Source:           cat.Source,
		TmdbID:           cat.TmdbID,
		ImdbID:           cat.ImdbID,
		DoubanID:         cat.DoubanID,
		PosterURL:        strings.TrimSpace(cat.PosterURL),
		BackdropURL:      strings.TrimSpace(cat.BackdropURL),
		Rating:           cat.Rating,
		DoubanRating:     cat.DoubanRating,
		VoteCount:        cat.VoteCount,
		Cast:             cat.Cast,
		Directors:        cat.Directors,
		OriginCountry:    cat.OriginCountry,
		Network:          cat.Network,
		Status:           cat.Status,
		SeriesType:       cat.SeriesType,
		Monitored:        input.MonitorStrategy != model.MonitorNone,
		QualityProfileID: input.QualityProfileID,
		RootFolder:       input.RootFolder,
		RuntimeMinutes:   cat.RuntimeMinutes,
		Genres:           cloneNonNilSlice(cat.Genres),
		Overview:         cat.Overview,
		PosterKey:        posterKey,
		AccentHue:        cat.AccentHue,
		AddedAt:          today,
		LastRefreshedAt:  FormatLocalTimestamp(now),
		Seasons:          seasons,
	}

	normalizeSeriesSlices(&created)
	s.state.Workspace.Series = append([]model.Series{created}, s.state.Workspace.Series...)
	if created.Monitored {
		s.bumpRssLibraryMonitorVersionLocked()
	}

	if s.state.Workspace.Naming.RenameEpisodes && s.state.Workspace.Naming.AutoRenameOnScan {
		s.executeRenameLocked(map[string]bool{seriesID: true}, nil, nil, true, false, "新增剧集目录自动识别重命名")
	}
	s.ensureEmptySeriesFoldersLocked(map[string]bool{seriesID: true})
	created = s.state.Workspace.Series[0]

	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.Series{}, 0, "", err
	}
	s.mu.Unlock()

	queuedCount := 0
	warningMsg := ""
	if input.SearchMissingNow {
		cnt, searchErr := s.SearchSeriesMissing(seriesID)
		if searchErr != nil {
			warningMsg = fmt.Sprintf("已添加《%s》，但%s，未自动推送下载任务", created.Title, trimValidationPrefix(searchErr.Error()))
			s.mu.Lock()
			s.pushNotificationLocked("health", fmt.Sprintf("《%s》未推送下载队列", created.Title), warningMsg, seriesID)
			_ = s.persistLocked()
			s.mu.Unlock()
		} else {
			queuedCount = cnt
			s.mu.RLock()
			for _, ser := range s.state.Workspace.Series {
				if ser.ID == seriesID {
					created = ser
					break
				}
			}
			s.mu.RUnlock()
		}
	}

	s.broadcastState("workspace_updated", map[string]any{"seriesId": seriesID})
	return created, queuedCount, warningMsg, nil
}

type UpdateSeriesInput struct {
	Title            *string             `json:"title,omitempty"`
	OriginalTitle    *string             `json:"originalTitle,omitempty"`
	Network          *string             `json:"network,omitempty"`
	Status           *model.SeriesStatus `json:"status,omitempty"`
	SeriesType       *model.SeriesType   `json:"seriesType,omitempty"`
	QualityProfileID *string             `json:"qualityProfileId,omitempty"`
	RootFolder       *string             `json:"rootFolder,omitempty"`
	Monitored        *bool               `json:"monitored,omitempty"`
	Overview         *string             `json:"overview,omitempty"`
	Tags             *[]string           `json:"tags,omitempty"`
	PosterURL        *string             `json:"posterUrl,omitempty"`
	PosterKey        *string             `json:"posterKey,omitempty"`
	BackdropURL      *string             `json:"backdropUrl,omitempty"`
	AccentHue        *string             `json:"accentHue,omitempty"`
	Rating           *float64            `json:"rating,omitempty"`
	DoubanRating     *float64            `json:"doubanRating,omitempty"`
	TmdbID           *int                `json:"tmdbId,omitempty"`
	DoubanID         *string             `json:"doubanId,omitempty"`
	ImdbID           *string             `json:"imdbId,omitempty"`
}

func (s *Service) UpdateSeries(seriesID string, input UpdateSeriesInput) (model.Series, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		ser := &s.state.Workspace.Series[i]
		pathRelevantChanged := false
		if input.Title != nil && strings.TrimSpace(*input.Title) != "" {
			nextTitle := strings.TrimSpace(*input.Title)
			if ser.Title != nextTitle {
				ser.Title = nextTitle
				pathRelevantChanged = true
			}
		}
		if input.OriginalTitle != nil && strings.TrimSpace(*input.OriginalTitle) != "" {
			nextOrig := strings.TrimSpace(*input.OriginalTitle)
			if ser.OriginalTitle != nextOrig {
				ser.OriginalTitle = nextOrig
				pathRelevantChanged = true
			}
		}
		if input.Network != nil && strings.TrimSpace(*input.Network) != "" {
			ser.Network = strings.TrimSpace(*input.Network)
		}
		if input.Status != nil && *input.Status != "" {
			ser.Status = *input.Status
		}
		rssMatchRelevantChanged := pathRelevantChanged
		if input.SeriesType != nil && *input.SeriesType != "" {
			if ser.SeriesType != *input.SeriesType {
				ser.SeriesType = *input.SeriesType
				pathRelevantChanged = true
				rssMatchRelevantChanged = true
			}
		}
		if input.QualityProfileID != nil && *input.QualityProfileID != "" {
			if ser.QualityProfileID != *input.QualityProfileID {
				ser.QualityProfileID = *input.QualityProfileID
				rssMatchRelevantChanged = true
			}
		}
		if input.RootFolder != nil && *input.RootFolder != "" {
			if ser.RootFolder != *input.RootFolder {
				ser.RootFolder = *input.RootFolder
				pathRelevantChanged = true
			}
		}
		if input.Monitored != nil {
			if !ser.Monitored && *input.Monitored {
				rssMatchRelevantChanged = true
			}
			ser.Monitored = *input.Monitored
		}
		if ser.Monitored && rssMatchRelevantChanged {
			s.bumpRssLibraryMonitorVersionLocked()
		}
		if input.Overview != nil {
			ser.Overview = strings.TrimSpace(*input.Overview)
		}
		if input.Tags != nil {
			ser.Tags = cleanStringList(*input.Tags)
		}
		if input.PosterURL != nil {
			ser.PosterURL = strings.TrimSpace(*input.PosterURL)
		}
		if input.PosterKey != nil && strings.TrimSpace(*input.PosterKey) != "" {
			ser.PosterKey = strings.TrimSpace(*input.PosterKey)
		}
		if input.BackdropURL != nil {
			ser.BackdropURL = strings.TrimSpace(*input.BackdropURL)
		}
		if input.AccentHue != nil && strings.TrimSpace(*input.AccentHue) != "" {
			ser.AccentHue = strings.TrimSpace(*input.AccentHue)
		}
		if input.Rating != nil && *input.Rating >= 0 && *input.Rating <= 10 {
			ser.Rating = math.Round(*input.Rating*10) / 10
		}
		if input.DoubanRating != nil && *input.DoubanRating >= 0 && *input.DoubanRating <= 10 {
			ser.DoubanRating = math.Round(*input.DoubanRating*10) / 10
		}
		if input.TmdbID != nil && *input.TmdbID >= 0 {
			if ser.TmdbID != *input.TmdbID {
				ser.TmdbID = *input.TmdbID
				pathRelevantChanged = true
			}
		}
		if input.DoubanID != nil {
			ser.DoubanID = strings.TrimSpace(*input.DoubanID)
		}
		if input.ImdbID != nil {
			nextImdb := strings.TrimSpace(*input.ImdbID)
			if ser.ImdbID != nextImdb {
				ser.ImdbID = nextImdb
				pathRelevantChanged = true
			}
		}
		normalizeSeriesSlices(ser)
		if pathRelevantChanged && s.state.Workspace.Naming.RenameEpisodes && s.state.Workspace.Naming.AutoRenameOnUpdate {
			s.executeRenameLocked(map[string]bool{seriesID: true}, nil, nil, s.state.Workspace.Naming.AutoRenameOnScan, false, "剧集配置更新自动重命名")
		}
		s.ensureEmptySeriesFoldersLocked(map[string]bool{seriesID: true})
		if err := s.persistLocked(); err != nil {
			return model.Series{}, err
		}
		s.broadcastState("workspace_updated", map[string]any{"seriesId": seriesID})
		return s.state.Workspace.Series[i], nil
	}
	return model.Series{}, ErrNotFound
}

type MassEditSeriesInput struct {
	SeriesIDs        []string `json:"seriesIds"`
	Monitored        *bool    `json:"monitored,omitempty"`
	QualityProfileID string   `json:"qualityProfileId,omitempty"`
	RootFolder       string   `json:"rootFolder,omitempty"`
	Delete           bool     `json:"delete,omitempty"`
	DeleteFiles      *bool    `json:"deleteFiles,omitempty"`
}

func sumSeriesDownloadedSizeGB(ser model.Series) float64 {
	var total float64
	for _, sea := range ser.Seasons {
		for _, ep := range sea.Episodes {
			if ep.Status == model.EpisodeDownloaded && ep.SizeGB > 0 {
				total += ep.SizeGB
			}
		}
	}
	return total
}

func formatSeriesDeletedHistoryDetail(deleteFiles bool, stats DeleteMediaStats) string {
	if !deleteFiles {
		return "已从剧集库移除剧集记录（保留磁盘物理文件）"
	}
	if stats.DeletedFiles > 0 || stats.DeletedDirs > 0 {
		parts := make([]string, 0, 3)
		if stats.DeletedFiles > 0 {
			parts = append(parts, fmt.Sprintf("删除 %d 个视频文件", stats.DeletedFiles))
		}
		if stats.DeletedSidecars > 0 {
			parts = append(parts, fmt.Sprintf("%d 个外挂字幕/NFO", stats.DeletedSidecars))
		}
		if stats.DeletedDirs > 0 {
			parts = append(parts, fmt.Sprintf("清理 %d 个剧集/分季目录", stats.DeletedDirs))
		}
		return "已从剧集库移除并同步清理磁盘物理文件（" + strings.Join(parts, "，") + "）"
	}
	return "已从剧集库移除（磁盘无已入库物理文件）"
}

func (s *Service) MassEditSeries(input MassEditSeriesInput) (int, error) {
	affected, _, err := s.MassEditSeriesEx(input)
	return affected, err
}

func (s *Service) MassEditSeriesEx(input MassEditSeriesInput) (int, DeleteMediaStats, error) {
	s.mu.Lock()

	var stats DeleteMediaStats
	if len(input.SeriesIDs) == 0 {
		s.mu.Unlock()
		return 0, stats, fmt.Errorf("%w: 请至少选择一部剧集", ErrValidation)
	}
	idSet := make(map[string]bool, len(input.SeriesIDs))
	for _, id := range input.SeriesIDs {
		idSet[id] = true
	}

	var cleanups []*postImportClientCleanup
	affected := 0
	if input.Delete {
		deleteFiles := true
		if input.DeleteFiles != nil {
			deleteFiles = *input.DeleteFiles
		}

		deletedSeries := make([]model.Series, 0, len(input.SeriesIDs))
		nextSeries := make([]model.Series, 0, len(s.state.Workspace.Series))
		for _, ser := range s.state.Workspace.Series {
			if idSet[ser.ID] {
				deletedSeries = append(deletedSeries, ser)
				affected++
				continue
			}
			nextSeries = append(nextSeries, ser)
		}

		if deleteFiles && len(deletedSeries) > 0 {
			delStats, delErr := s.deleteSeriesPhysicalFilesLocked(deletedSeries, nextSeries)
			if delErr != nil {
				s.mu.Unlock()
				return 0, delStats, delErr
			}
			stats = delStats
		}

		nextQueue := make([]model.QueueItem, 0, len(s.state.Workspace.Queue))
		for _, q := range s.state.Workspace.Queue {
			if !idSet[q.SeriesID] {
				nextQueue = append(nextQueue, q)
				continue
			}
			if q.ExternalID != "" || q.InfoHash != "" {
				if dc, ok := resolveClientForQueueItem(s.state.Workspace.DownloadClients, q); ok && dc.Enabled {
					cleanups = append(cleanups, &postImportClientCleanup{
						client:           dc,
						externalID:       q.ExternalID,
						infoHash:         q.InfoHash,
						removeClientTask: true,
						deleteFiles:      deleteFiles || dc.RemoveFailedDownloads || q.Status != "completed",
					})
				}
			}
		}

		s.state.Workspace.Series = nextSeries
		s.state.Workspace.Queue = nextQueue

		if deleteFiles {
			for _, ser := range deletedSeries {
				reclaim := sumSeriesDownloadedSizeGB(ser)
				if reclaim <= 0 {
					continue
				}
				for rfIdx := range s.state.Workspace.RootFolders {
					if s.state.Workspace.RootFolders[rfIdx].Path == ser.RootFolder && s.state.Workspace.RootFolders[rfIdx].IsSimulated {
						s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB = math.Round((s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB+reclaim)*100) / 100
					}
				}
			}
		}
		for i := range s.state.Workspace.RootFolders {
			s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
		}

		nowLabel := FormatLocalTimestamp(time.Now())
		detail := formatSeriesDeletedHistoryDetail(deleteFiles, stats)
		for _, ser := range deletedSeries {
			hist := model.HistoryRecord{
				ID:          security.GenerateID("hist"),
				SeriesID:    ser.ID,
				SeriesTitle: ser.Title,
				EventType:   model.HistoryDeleted,
				SourceTitle: ser.RootFolder,
				Timestamp:   nowLabel,
				Details:     detail,
			}
			s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)
		}
	} else {
		rssBump := false
		for i := range s.state.Workspace.Series {
			if !idSet[s.state.Workspace.Series[i].ID] {
				continue
			}
			if input.Monitored != nil {
				if !s.state.Workspace.Series[i].Monitored && *input.Monitored {
					rssBump = true
				}
				s.state.Workspace.Series[i].Monitored = *input.Monitored
			}
			if input.QualityProfileID != "" {
				if s.state.Workspace.Series[i].QualityProfileID != input.QualityProfileID {
					rssBump = true
				}
				s.state.Workspace.Series[i].QualityProfileID = input.QualityProfileID
			}
			if input.RootFolder != "" {
				s.state.Workspace.Series[i].RootFolder = input.RootFolder
			}
			affected++
		}
		if rssBump {
			s.bumpRssLibraryMonitorVersionLocked()
		}
		if input.RootFolder != "" && s.state.Workspace.Naming.RenameEpisodes && s.state.Workspace.Naming.AutoRenameOnUpdate {
			s.executeRenameLocked(idSet, nil, nil, false, false, "批量变更根目录自动重命名")
		}
		s.ensureEmptySeriesFoldersLocked(idSet)
	}

	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return 0, stats, err
	}
	s.mu.Unlock()

	for _, c := range cleanups {
		c.run()
	}

	s.broadcastState("workspace_updated", map[string]any{
		"massEdit":     affected,
		"deletedFiles": stats.DeletedFiles,
	})
	return affected, stats, nil
}

func (s *Service) DeleteSeries(seriesID string) error {
	_, err := s.DeleteSeriesWithOptions(seriesID, true)
	return err
}

func (s *Service) DeleteSeriesWithOptions(seriesID string, deleteFiles bool) (DeleteMediaStats, error) {
	s.mu.Lock()

	var stats DeleteMediaStats
	var targetSer model.Series
	found := false
	next := make([]model.Series, 0, len(s.state.Workspace.Series))
	for _, ser := range s.state.Workspace.Series {
		if ser.ID == seriesID {
			found = true
			targetSer = ser
			continue
		}
		next = append(next, ser)
	}
	if !found {
		s.mu.Unlock()
		return stats, ErrNotFound
	}

	if deleteFiles {
		delStats, err := s.deleteSeriesPhysicalFilesLocked([]model.Series{targetSer}, next)
		if err != nil {
			s.mu.Unlock()
			return delStats, err
		}
		stats = delStats
	}

	var cleanups []*postImportClientCleanup
	nextQ := make([]model.QueueItem, 0, len(s.state.Workspace.Queue))
	for _, q := range s.state.Workspace.Queue {
		if q.SeriesID != seriesID {
			nextQ = append(nextQ, q)
			continue
		}
		if q.ExternalID != "" || q.InfoHash != "" {
			if dc, ok := resolveClientForQueueItem(s.state.Workspace.DownloadClients, q); ok && dc.Enabled {
				cleanups = append(cleanups, &postImportClientCleanup{
					client:           dc,
					externalID:       q.ExternalID,
					infoHash:         q.InfoHash,
					removeClientTask: true,
					deleteFiles:      deleteFiles || dc.RemoveFailedDownloads || q.Status != "completed",
				})
			}
		}
	}

	s.state.Workspace.Series = next
	s.state.Workspace.Queue = nextQ

	if deleteFiles {
		if reclaim := sumSeriesDownloadedSizeGB(targetSer); reclaim > 0 {
			for rfIdx := range s.state.Workspace.RootFolders {
				if s.state.Workspace.RootFolders[rfIdx].Path == targetSer.RootFolder && s.state.Workspace.RootFolders[rfIdx].IsSimulated {
					s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB = math.Round((s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB+reclaim)*100) / 100
				}
			}
		}
	}
	for i := range s.state.Workspace.RootFolders {
		s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
	}

	hist := model.HistoryRecord{
		ID:          security.GenerateID("hist"),
		SeriesID:    targetSer.ID,
		SeriesTitle: targetSer.Title,
		EventType:   model.HistoryDeleted,
		SourceTitle: targetSer.RootFolder,
		Timestamp:   FormatLocalTimestamp(time.Now()),
		Details:     formatSeriesDeletedHistoryDetail(deleteFiles, stats),
	}
	s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)

	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return stats, err
	}
	s.mu.Unlock()

	for _, c := range cleanups {
		c.run()
	}

	s.broadcastState("workspace_updated", map[string]any{
		"deletedSeriesId": seriesID,
		"deletedFiles":    stats.DeletedFiles,
	})
	return stats, nil
}

func (s *Service) ToggleSeriesMonitor(seriesID string) (model.Series, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID == seriesID {
			s.state.Workspace.Series[i].Monitored = !s.state.Workspace.Series[i].Monitored
			if s.state.Workspace.Series[i].Monitored {
				s.bumpRssLibraryMonitorVersionLocked()
				s.ensureEmptySeriesFoldersLocked(map[string]bool{seriesID: true})
			}
			if err := s.persistLocked(); err != nil {
				return model.Series{}, err
			}
			s.broadcastState("workspace_updated", nil)
			return s.state.Workspace.Series[i], nil
		}
	}
	return model.Series{}, ErrNotFound
}

func (s *Service) ToggleSeasonMonitor(seriesID string, seasonNumber int) (model.Series, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		for j := range s.state.Workspace.Series[i].Seasons {
			season := &s.state.Workspace.Series[i].Seasons[j]
			if season.SeasonNumber == seasonNumber {
				next := !season.Monitored
				season.Monitored = next
				for k := range season.Episodes {
					season.Episodes[k].Monitored = next
				}
				if next {
					s.bumpRssLibraryMonitorVersionLocked()
					s.ensureEmptySeriesFoldersLocked(map[string]bool{seriesID: true})
				}
				if err := s.persistLocked(); err != nil {
					return model.Series{}, err
				}
				s.broadcastState("workspace_updated", nil)
				return s.state.Workspace.Series[i], nil
			}
		}
	}
	return model.Series{}, ErrNotFound
}

func (s *Service) ToggleEpisodeMonitor(seriesID, episodeID string) (model.Series, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				ep := &s.state.Workspace.Series[i].Seasons[j].Episodes[k]
				if ep.ID == episodeID {
					ep.Monitored = !ep.Monitored
					if ep.Monitored {
						s.bumpRssLibraryMonitorVersionLocked()
					}
					if err := s.persistLocked(); err != nil {
						return model.Series{}, err
					}
					s.broadcastState("workspace_updated", nil)
					return s.state.Workspace.Series[i], nil
				}
			}
		}
	}
	return model.Series{}, ErrNotFound
}

// DeleteEpisodeFile removes the physical media file (plus matching sidecars) of an episode from disk and marks it as missing.
func (s *Service) DeleteEpisodeFile(seriesID, episodeID string) (model.Series, error) {
	ser, _, err := s.DeleteEpisodeFileEx(seriesID, episodeID)
	return ser, err
}

// DeleteEpisodeFileEx deletes the physical episode video file & sidecars on disk, prunes empty season folders, and resets episode state to missing.
func (s *Service) DeleteEpisodeFileEx(seriesID, episodeID string) (model.Series, DeleteMediaStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var stats DeleteMediaStats

	stillReferencedFiles := make(map[string]bool)
	mountedRoots := make(map[string]bool, len(s.state.Workspace.RootFolders)+len(s.state.Workspace.Series))
	protectedRoots := make(map[string]bool, len(s.state.Workspace.RootFolders)+len(s.state.Workspace.Series))

	for _, rf := range s.state.Workspace.RootFolders {
		if clean := filepath.Clean(strings.TrimSpace(rf.Path)); clean != "" && strings.HasPrefix(clean, "/") {
			mountedRoots[clean] = true
			protectedRoots[clean] = true
		}
	}
	for _, otherSer := range s.state.Workspace.Series {
		if rawRoot := strings.TrimSpace(otherSer.RootFolder); rawRoot != "" && strings.HasPrefix(rawRoot, "/") {
			cleanRoot := filepath.Clean(rawRoot)
			mountedRoots[cleanRoot] = true
			protectedRoots[cleanRoot] = true
		}
		for _, sea := range otherSer.Seasons {
			for _, otherEp := range sea.Episodes {
				if otherSer.ID == seriesID && otherEp.ID == episodeID {
					continue
				}
				if rawFP := strings.TrimSpace(otherEp.FilePath); rawFP != "" && strings.HasPrefix(rawFP, "/") {
					stillReferencedFiles[filepath.Clean(rawFP)] = true
				}
			}
		}
	}

	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		ser := &s.state.Workspace.Series[i]
		for j := range ser.Seasons {
			for k := range ser.Seasons[j].Episodes {
				ep := &ser.Seasons[j].Episodes[k]
				if ep.ID != episodeID {
					continue
				}
				oldSize := ep.SizeGB
				oldQuality := ep.Quality
				oldPath := strings.TrimSpace(ep.FilePath)

				delStats, sharedWithOther, fileExisted, delErr := s.deleteSingleEpisodePhysicalFileLocked(
					oldPath,
					ser.RootFolder,
					stillReferencedFiles,
					protectedRoots,
					mountedRoots,
				)
				if delErr != nil {
					return model.Series{}, delStats, delErr
				}
				stats = delStats

				nowLabel := FormatLocalTimestamp(time.Now())
				ep.Status = model.EpisodeMissing
				ep.Quality = ""
				ep.SizeGB = 0
				ep.ReleaseGroup = ""
				ep.FilePath = ""
				ep.ManualInPlace = false
				ser.LastRefreshedAt = nowLabel
				if ser.Monitored && ep.Monitored {
					s.bumpRssLibraryMonitorVersionLocked()
				}

				// Reclaim simulated root folder disk space if virtual, and refresh real Statfs disk capacity
				if !sharedWithOther && oldSize > 0 {
					for rfIdx := range s.state.Workspace.RootFolders {
						if s.state.Workspace.RootFolders[rfIdx].Path == ser.RootFolder && s.state.Workspace.RootFolders[rfIdx].IsSimulated {
							s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB = math.Round((s.state.Workspace.RootFolders[rfIdx].FreeSpaceGB+oldSize)*100) / 100
						}
					}
				}
				for rfIdx := range s.state.Workspace.RootFolders {
					s.state.Workspace.RootFolders[rfIdx] = ProbeRootFolder(s.state.Workspace.RootFolders[rfIdx], s.state.Workspace.Series)
				}

				details := "已移除分集入库记录，状态重置为缺失"
				switch {
				case stats.DeletedFiles > 0 && stats.DeletedSidecars > 0:
					details = fmt.Sprintf("已从磁盘删除分集物理视频文件（同步删除 %d 个外挂字幕/NFO），状态重置为缺失", stats.DeletedSidecars)
				case stats.DeletedFiles > 0:
					details = "已从磁盘删除分集物理视频文件，状态重置为缺失"
				case sharedWithOther:
					details = "该物理视频文件仍被其他分集共用，已解除本集关联并重置为缺失"
				case !fileExisted && oldPath != "":
					details = "原磁盘物理文件已不存在，已清理入库记录并重置为缺失"
				}

				hist := model.HistoryRecord{
					ID:            security.GenerateID("hist"),
					SeriesID:      ser.ID,
					SeriesTitle:   ser.Title,
					SeasonNumber:  ep.SeasonNumber,
					EpisodeNumber: ep.EpisodeNumber,
					EpisodeTitle:  ep.Title,
					EventType:     model.HistoryDeleted,
					Quality:       oldQuality,
					SourceTitle:   oldPath,
					Timestamp:     nowLabel,
					Details:       details,
				}
				s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)

				if err := s.persistLocked(); err != nil {
					return model.Series{}, stats, err
				}
				s.broadcastState("workspace_updated", map[string]any{
					"deletedEpisodeFile": episodeID,
					"deletedFiles":       stats.DeletedFiles,
				})
				return *ser, stats, nil
			}
		}
	}
	return model.Series{}, stats, ErrNotFound
}

type linkedSeriesHydrateTarget struct {
	seriesID string
	seed     model.CatalogSeriesItem
}

// hydrateLinkedSeriesBatch fetches live TMDB/Douban metadata outside s.mu.Lock() for either a specific seriesID
// or all monitored non-ended series linked to an enabled external metadata provider.
func (s *Service) hydrateLinkedSeriesBatch(seriesID string) map[string]model.CatalogSeriesItem {
	if s.meta == nil {
		return nil
	}
	s.mu.RLock()
	cfg := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	tmdbReady := cfg.TmdbEnabled && strings.TrimSpace(cfg.TmdbAPIKey) != ""
	doubanReady := cfg.DoubanEnabled
	var targets []linkedSeriesHydrateTarget
	for _, ser := range s.state.Workspace.Series {
		if seriesID != "" {
			if ser.ID != seriesID {
				continue
			}
		} else if !ser.Monitored || ser.Status == model.SeriesEnded {
			continue
		}
		canHydrateTMDB := ser.TmdbID > 0 && tmdbReady
		canHydrateDouban := strings.TrimSpace(ser.DoubanID) != "" && doubanReady
		if !canHydrateTMDB && !canHydrateDouban {
			continue
		}
		targets = append(targets, linkedSeriesHydrateTarget{
			seriesID: ser.ID,
			seed: model.CatalogSeriesItem{
				Source:        ser.Source,
				MediaType:     ser.MediaType,
				Title:         ser.Title,
				OriginalTitle: ser.OriginalTitle,
				Year:          ser.Year,
				TmdbID:        ser.TmdbID,
				DoubanID:      ser.DoubanID,
				ImdbID:        ser.ImdbID,
			},
		})
	}
	s.mu.RUnlock()

	if len(targets) == 0 {
		return nil
	}

	perTimeout := 10 * time.Second
	if len(targets) == 1 {
		perTimeout = 15 * time.Second
	}
	results := make(map[string]model.CatalogSeriesItem, len(targets))
	var resMu sync.Mutex
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		go func(target linkedSeriesHydrateTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(context.Background(), perTimeout)
			if seriesID != "" {
				// Explicit per-series refresh always bypasses read cache to pull latest air dates/episodes
				ctx = metadata.WithBypassCache(ctx)
			}
			defer cancel()
			if hydrated, hErr := s.meta.HydrateDetail(ctx, cfg, target.seed); hErr == nil && hydrated.Title != "" {
				resMu.Lock()
				results[target.seriesID] = hydrated
				resMu.Unlock()
			}
		}(t)
	}
	wg.Wait()
	return results
}

// RefreshSeriesMetadata syncs external TMDB/Douban metadata when linked, flips aired upcoming episodes to missing,
// reconciles on-disk episode files (resetting missing files without fabricating fake local paths), and updates timestamps.
func (s *Service) RefreshSeriesMetadata(seriesID string) (updatedEpisodes int, err error) {
	hydratedMap := s.hydrateLinkedSeriesBatch(seriesID)

	s.mu.Lock()
	defer s.mu.Unlock()

	loc, canonicalTZ := s.primaryLocationLocked()
	nowInTZ := time.Now().In(loc)
	today := FormatTodayISO(nowInTZ)
	nowLabel := FormatLocalTimestamp(nowInTZ)
	found := false
	var scope map[string]bool
	if seriesID != "" {
		scope = map[string]bool{seriesID: true}
	}

	rssBump := false
	for i := range s.state.Workspace.Series {
		if seriesID != "" && s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		found = true
		ser := &s.state.Workspace.Series[i]
		if hydrated, ok := hydratedMap[ser.ID]; ok {
			mergedCnt := mergeExternalMetadataIntoSeries(ser, hydrated, today, false)
			updatedEpisodes += mergedCnt
			if mergedCnt > 0 && ser.Monitored {
				rssBump = true
			}
		}
		normalizeSeriesSlices(ser)
		ser.LastRefreshedAt = nowLabel
		for j := range ser.Seasons {
			for k := range ser.Seasons[j].Episodes {
				ep := &ser.Seasons[j].Episodes[k]
				if ep.Status == model.EpisodeUpcoming && ep.AirDate != "" {
					aired := ep.AirDate <= today
					if slot, ok := ConvertEpisodeAirSlot(*ser, *ep, canonicalTZ); ok {
						aired = slot.LocalDateISO <= today
					}
					if aired {
						ep.Status = model.EpisodeMissing
						updatedEpisodes++
						if ser.Monitored && ser.Seasons[j].Monitored && ep.Monitored {
							rssBump = true
						}
					}
				}
			}
		}
	}
	if seriesID != "" && !found {
		return 0, ErrNotFound
	}
	if rssBump {
		s.bumpRssLibraryMonitorVersionLocked()
	}
	missingReset, sizeUpdated := s.reconcileSeriesDiskFilesLocked(scope, today, canonicalTZ)
	updatedEpisodes += missingReset + sizeUpdated

	if s.state.Workspace.Naming.RenameEpisodes && (s.state.Workspace.Naming.AutoRenameOnUpdate || s.state.Workspace.Naming.AutoRenameOnScan) {
		renameRes := s.executeRenameLocked(scope, nil, nil, s.state.Workspace.Naming.AutoRenameOnScan, false, "同步排期与磁盘自动重命名")
		updatedEpisodes += renameRes.RenamedCount + renameRes.ImportedCount
	}
	s.ensureEmptySeriesFoldersLocked(scope)
	for i := range s.state.Workspace.RootFolders {
		s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
	}
	if err := s.persistLocked(); err != nil {
		return 0, err
	}
	s.broadcastState("workspace_updated", nil)
	return updatedEpisodes, nil
}

// ============================================================================
// Release Search, Grab & Queue / Import Automation
// ============================================================================

func (s *Service) findProfileLocked(id string) *model.QualityProfile {
	for i := range s.state.Workspace.QualityProfiles {
		if s.state.Workspace.QualityProfiles[i].ID == id {
			return &s.state.Workspace.QualityProfiles[i]
		}
	}
	return nil
}

func trimValidationPrefix(msg string) string {
	return strings.TrimPrefix(msg, ErrValidation.Error()+": ")
}

func normalizeReleaseProtocol(protocol string) string {
	if strings.EqualFold(strings.TrimSpace(protocol), "Usenet") {
		return "Usenet"
	}
	return "Torrent"
}

func filterDownloadClientsForProtocol(clients []model.DownloadClient, wantProto string) (enabledAll, protoMatched []model.DownloadClient) {
	for _, raw := range clients {
		if !raw.Enabled {
			continue
		}
		c := NormalizeDownloadClient(raw)
		enabledAll = append(enabledAll, c)
		if wantProto == "" || c.Protocol == wantProto {
			protoMatched = append(protoMatched, c)
		}
	}
	sort.Slice(enabledAll, func(i, j int) bool {
		return enabledAll[i].Priority < enabledAll[j].Priority
	})
	sort.Slice(protoMatched, func(i, j int) bool {
		return protoMatched[i].Priority < protoMatched[j].Priority
	})
	return enabledAll, protoMatched
}

func findIndexerInSliceByName(indexers []model.Indexer, name string) *model.Indexer {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return nil
	}
	for i := range indexers {
		if strings.EqualFold(strings.TrimSpace(indexers[i].Name), clean) {
			cp := NormalizeIndexer(indexers[i])
			return &cp
		}
	}
	return nil
}

func pickPreferredOnlineClient(
	onlinePool []model.DownloadClient,
	indexers []model.Indexer,
	seriesType model.SeriesType,
	indexerName string,
	routingTags ...string,
) model.DownloadClient {
	matchedIx := findIndexerInSliceByName(indexers, indexerName)
	if matchedIx != nil && matchedIx.DownloadClientID != "" {
		for _, c := range onlinePool {
			if c.ID == matchedIx.DownloadClientID {
				return c
			}
		}
	}

	wantTags := make(map[string]bool)
	for _, raw := range routingTags {
		if t := strings.ToLower(strings.TrimSpace(raw)); t != "" {
			wantTags[t] = true
		}
	}
	if matchedIx != nil {
		for _, raw := range matchedIx.Tags {
			if t := strings.ToLower(strings.TrimSpace(raw)); t != "" {
				wantTags[t] = true
			}
		}
	}
	if len(wantTags) > 0 {
		bestIdx := -1
		bestOverlap := 0
		for i, c := range onlinePool {
			overlap := 0
			seenClientTag := make(map[string]bool, len(c.Tags))
			for _, ct := range c.Tags {
				lct := strings.ToLower(strings.TrimSpace(ct))
				if lct != "" && !seenClientTag[lct] && wantTags[lct] {
					seenClientTag[lct] = true
					overlap++
				}
			}
			if overlap > bestOverlap {
				bestOverlap = overlap
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			return onlinePool[bestIdx]
		}
	}

	if seriesType == model.SeriesAnime {
		for _, c := range onlinePool {
			if c.AnimeCategory != "" || strings.Contains(strings.ToLower(c.Category), "anime") {
				return c
			}
		}
	}
	return onlinePool[0]
}

func summarizeDownloadClientFailures(clients []model.DownloadClient) string {
	for _, c := range clients {
		if strings.TrimSpace(c.LastMessage) != "" {
			return fmt.Sprintf("%s：%s", c.Name, c.LastMessage)
		}
	}
	if len(clients) > 0 {
		return fmt.Sprintf("%s 连接未就绪", clients[0].Name)
	}
	return "连接未就绪"
}

func (s *Service) hasOnlineEnabledClientLocked(protocol string) bool {
	wantProto := ""
	if strings.TrimSpace(protocol) != "" {
		wantProto = normalizeReleaseProtocol(protocol)
	}
	_, protoMatched := filterDownloadClientsForProtocol(s.state.Workspace.DownloadClients, wantProto)
	for _, c := range protoMatched {
		if c.Status == "online" {
			return true
		}
	}
	return false
}

func (s *Service) selectOnlineClientLocked(protocol string, seriesType model.SeriesType, indexerName string, routingTags ...string) (chosen model.DownloadClient, toProbe []model.DownloadClient, needsProbe bool, err error) {
	if len(s.state.Workspace.DownloadClients) == 0 {
		return model.DownloadClient{}, nil, false, fmt.Errorf("%w: 尚未配置任何下载器，无法创建下载任务；请前往「系统设置 → 下载客户端」添加并启用下载器", ErrValidation)
	}
	wantProto := ""
	if strings.TrimSpace(protocol) != "" {
		wantProto = normalizeReleaseProtocol(protocol)
	}
	enabledAll, protoMatched := filterDownloadClientsForProtocol(s.state.Workspace.DownloadClients, wantProto)
	if len(enabledAll) == 0 {
		return model.DownloadClient{}, nil, false, fmt.Errorf("%w: 所有下载器均已停用，无法创建下载任务；请前往「系统设置 → 下载客户端」启用至少一个下载器", ErrValidation)
	}
	if len(protoMatched) == 0 {
		return model.DownloadClient{}, nil, false, fmt.Errorf("%w: 当前没有已启用的 %s 协议下载器，无法创建下载任务；请前往「系统设置 → 下载客户端」配置对应下载器", ErrValidation, wantProto)
	}
	onlinePool := make([]model.DownloadClient, 0, len(protoMatched))
	for _, c := range protoMatched {
		if c.Status == "online" {
			onlinePool = append(onlinePool, c)
		}
	}
	if len(onlinePool) == 0 {
		detail := summarizeDownloadClientFailures(protoMatched)
		if wantProto == "" {
			return model.DownloadClient{}, protoMatched, true, fmt.Errorf("%w: 当前没有连通在线的下载器（%s），无法创建下载任务；请前往「系统设置 → 下载客户端」检查连接状态", ErrValidation, detail)
		}
		return model.DownloadClient{}, protoMatched, true, fmt.Errorf("%w: 当前没有连通在线的 %s 下载器（%s），无法创建下载任务；请前往「系统设置 → 下载客户端」测试并确保下载器在线", ErrValidation, wantProto, detail)
	}
	return pickPreferredOnlineClient(onlinePool, s.state.Workspace.Indexers, seriesType, indexerName, routingTags...), nil, false, nil
}

func (s *Service) probeDownloadClientsLiveAndSave(candidates []model.DownloadClient) {
	if len(candidates) == 0 {
		return
	}
	type probeOutcome struct {
		target model.DownloadClient
		ok     bool
		ms     int
		ver    string
		detail string
	}
	outcomes := make([]probeOutcome, len(candidates))
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	for i, c := range candidates {
		wg.Add(1)
		go func(slot int, dc model.DownloadClient) {
			defer wg.Done()
			ok, ms, ver, detail := ProbeDownloadClientLive(ctx, dc)
			outcomes[slot] = probeOutcome{
				target: dc,
				ok:     ok,
				ms:     ms,
				ver:    ver,
				detail: detail,
			}
		}(i, c)
	}
	wg.Wait()

	nowLabel := FormatLocalTimestamp(time.Now())
	s.mu.Lock()
	changed := false
	for _, out := range outcomes {
		for i := range s.state.Workspace.DownloadClients {
			cur := &s.state.Workspace.DownloadClients[i]
			if cur.ID != out.target.ID {
				continue
			}
			normCur := NormalizeDownloadClient(*cur)
			if normCur.Host != out.target.Host || normCur.Port != out.target.Port || normCur.Implementation != out.target.Implementation || normCur.UseSSL != out.target.UseSSL {
				break
			}
			nextStatus := "offline"
			nextVer := ""
			if out.ok {
				nextStatus = "online"
				nextVer = out.ver
			}
			if cur.Status != nextStatus || cur.LastMessage != out.detail || cur.ServerVersion != nextVer {
				changed = true
			}
			cur.Status = nextStatus
			cur.LatencyMs = out.ms
			cur.ServerVersion = nextVer
			cur.LastMessage = out.detail
			cur.LastCheckedAt = nowLabel
			break
		}
	}
	if changed {
		_ = s.persistLocked()
	}
	s.mu.Unlock()
	if changed {
		s.broadcastState("workspace_updated", nil)
	}
}

func (s *Service) ensureOnlineDownloadClient(protocol string, seriesType model.SeriesType, indexerName string, allowProbe bool, routingTags ...string) (model.DownloadClient, error) {
	s.mu.RLock()
	chosen, toProbe, needsProbe, err := s.selectOnlineClientLocked(protocol, seriesType, indexerName, routingTags...)
	s.mu.RUnlock()
	if err == nil {
		return chosen, nil
	}
	if !needsProbe || !allowProbe {
		return model.DownloadClient{}, err
	}
	s.probeDownloadClientsLiveAndSave(toProbe)

	s.mu.RLock()
	chosen, _, _, err = s.selectOnlineClientLocked(protocol, seriesType, indexerName, routingTags...)
	s.mu.RUnlock()
	return chosen, err
}

func (s *Service) ListInteractiveReleases(seriesID, episodeID string) ([]model.ReleaseCandidate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, ser := range s.state.Workspace.Series {
		if ser.ID != seriesID {
			continue
		}
		prof := s.findProfileLocked(ser.QualityProfileID)
		for _, season := range ser.Seasons {
			for _, ep := range season.Episodes {
				if ep.ID == episodeID {
					return GenerateReleaseCandidates(
						ser,
						ep,
						prof,
						s.state.Workspace.Indexers,
						s.state.Workspace.Blocklist,
						s.state.Workspace.Automation.MinSeeders,
						false,
					), nil
				}
			}
		}
	}
	return nil, ErrNotFound
}

func (s *Service) grabReleaseLocked(
	seriesIdx, seasonIdx, epIdx int,
	rel model.ReleaseCandidate,
	client model.DownloadClient,
	submitted SubmittedDownloadTask,
) model.QueueItem {
	ser := &s.state.Workspace.Series[seriesIdx]
	ep := &ser.Seasons[seasonIdx].Episodes[epIdx]

	nowLabel := FormatLocalTimestamp(time.Now())
	qStatus := submitted.Status
	if qStatus == "" {
		if client.InitialState == "paused" {
			qStatus = "paused"
		} else {
			qStatus = "downloading"
		}
	}
	sizeGB := submitted.SizeGB
	if sizeGB <= 0 {
		sizeGB = rel.SizeGB
	}
	infoHash := NormalizeInfoHash(submitted.InfoHash)
	if infoHash == "" {
		infoHash = NormalizeInfoHash(rel.InfoHash)
	}
	extID := strings.TrimSpace(submitted.ExternalID)
	if extID == "" {
		extID = infoHash
	}

	qItem := model.QueueItem{
		ID:               security.GenerateID("q"),
		SeriesID:         ser.ID,
		SeriesTitle:      ser.Title,
		EpisodeID:        ep.ID,
		SeasonNumber:     ep.SeasonNumber,
		EpisodeNumber:    ep.EpisodeNumber,
		EpisodeTitle:     ep.Title,
		ReleaseTitle:     rel.Title,
		Quality:          rel.Quality,
		Protocol:         normalizeReleaseProtocol(rel.Protocol),
		Indexer:          rel.Indexer,
		DownloadClient:   client.Name,
		DownloadClientID: client.ID,
		ExternalID:       extID,
		InfoHash:         infoHash,
		MagnetURL:        strings.TrimSpace(rel.MagnetURL),
		DownloadURL:      strings.TrimSpace(rel.DownloadURL),
		ClientTaskName:   strings.TrimSpace(submitted.Name),
		TaskFiles:        append([]string(nil), submitted.Files...),
		ContentPath:      strings.TrimSpace(submitted.ContentPath),
		SavePath:         strings.TrimSpace(submitted.SavePath),
		ClientState:      strings.TrimSpace(submitted.ClientState),
		SizeGB:           sizeGB,
		Progress:         submitted.Progress,
		SpeedMBps:        submitted.SpeedMBps,
		EtaMinutes:       submitted.EtaMinutes,
		Status:           qStatus,
		AddedAt:          nowLabel,
	}

	// Replace any existing queue item for the same episode
	filteredQ := make([]model.QueueItem, 0, len(s.state.Workspace.Queue)+1)
	filteredQ = append(filteredQ, qItem)
	for _, existing := range s.state.Workspace.Queue {
		if existing.EpisodeID != ep.ID {
			filteredQ = append(filteredQ, existing)
		}
	}
	s.state.Workspace.Queue = filteredQ
	ep.Status = model.EpisodeDownloading

	detail := fmt.Sprintf("从 %s 抓取资源并真实推送至 %s", rel.Indexer, client.Name)
	if extID != "" {
		shortID := extID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		detail = fmt.Sprintf("从 %s 抓取资源并真实推送至 %s (任务标识 %s)", rel.Indexer, client.Name, shortID)
	}

	hist := model.HistoryRecord{
		ID:             security.GenerateID("hist"),
		SeriesID:       ser.ID,
		SeriesTitle:    ser.Title,
		SeasonNumber:   ep.SeasonNumber,
		EpisodeNumber:  ep.EpisodeNumber,
		EpisodeTitle:   ep.Title,
		EventType:      model.HistoryGrabbed,
		Quality:        rel.Quality,
		SourceTitle:    rel.Title,
		Indexer:        rel.Indexer,
		DownloadClient: client.Name,
		Timestamp:      nowLabel,
		Details:        detail,
	}
	s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)

	code := FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber)
	s.pushNotificationLocked(
		"grab",
		fmt.Sprintf("已抓取《%s》%s", ser.Title, code),
		fmt.Sprintf("%s (%s) 已通过 RPC 推送至 %s", rel.Title, rel.Quality, client.Name),
		ser.ID,
	)
	return qItem
}

func (s *Service) GrabRelease(seriesID, episodeID string, rel model.ReleaseCandidate) (model.QueueItem, error) {
	s.mu.RLock()
	found := false
	var seriesType model.SeriesType
	var seriesTags []string
	matchedIdx := findIndexerInSliceByName(s.state.Workspace.Indexers, rel.Indexer)
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		seriesType = s.state.Workspace.Series[i].SeriesType
		seriesTags = append([]string(nil), s.state.Workspace.Series[i].Tags...)
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				if s.state.Workspace.Series[i].Seasons[j].Episodes[k].ID == episodeID {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		break
	}
	s.mu.RUnlock()
	if !found {
		return model.QueueItem{}, ErrNotFound
	}

	client, err := s.ensureOnlineDownloadClient(rel.Protocol, seriesType, rel.Indexer, true, seriesTags...)
	if err != nil {
		return model.QueueItem{}, err
	}

	submitCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	submitted, err := SubmitDownloadTask(submitCtx, client, rel, seriesType, DownloadSubmitOptions{
		Indexer:    matchedIdx,
		SeriesTags: seriesTags,
	})
	cancel()
	if err != nil {
		return model.QueueItem{}, err
	}

	var postCleanup *postImportClientCleanup
	s.mu.Lock()
	var createdQ model.QueueItem
	recorded := false
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				if s.state.Workspace.Series[i].Seasons[j].Episodes[k].ID == episodeID {
					createdQ = s.grabReleaseLocked(i, j, k, rel, client, submitted)
					recorded = true
					if createdQ.Status == "completed" && s.state.Workspace.Automation.AutoImportCompleted {
						if cleanup, _, impErr := s.importQueueItemPhysicalLocked(createdQ.ID); impErr == nil {
							postCleanup = cleanup
						}
					}
					break
				}
			}
			if recorded {
				break
			}
		}
		break
	}
	if !recorded {
		s.mu.Unlock()
		return model.QueueItem{}, ErrNotFound
	}
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.QueueItem{}, err
	}
	s.mu.Unlock()

	if postCleanup != nil {
		postCleanup.run()
	}
	s.broadcastState("workspace_updated", map[string]any{"grabbed": createdQ.ID})
	return createdQ, nil
}

type episodeSearchTarget struct {
	seriesID  string
	episodeID string
}

func (s *Service) autoSearchSingleTarget(target episodeSearchTarget, probedProto map[string]bool) (grabbed bool, releaseTitle string, clientErr error, found bool) {
	s.mu.RLock()
	var (
		serCopy    model.Series
		epCopy     model.Episode
		profCopy   *model.QualityProfile
		idxCopy    []model.Indexer
		blkCopy    []model.BlocklistItem
		minSeeders int
	)
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != target.seriesID {
			continue
		}
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				if s.state.Workspace.Series[i].Seasons[j].Episodes[k].ID == target.episodeID {
					found = true
					serCopy = s.state.Workspace.Series[i]
					epCopy = s.state.Workspace.Series[i].Seasons[j].Episodes[k]
					if p := s.findProfileLocked(serCopy.QualityProfileID); p != nil {
						cp := *p
						profCopy = &cp
					}
					idxCopy = append([]model.Indexer(nil), s.state.Workspace.Indexers...)
					blkCopy = append([]model.BlocklistItem(nil), s.state.Workspace.Blocklist...)
					minSeeders = s.state.Workspace.Automation.MinSeeders
					break
				}
			}
			if found {
				break
			}
		}
		break
	}
	s.mu.RUnlock()

	if !found || epCopy.Status == model.EpisodeUpcoming || epCopy.Status == model.EpisodeDownloading {
		return false, "", nil, found
	}

	candidates := GenerateReleaseCandidates(
		serCopy,
		epCopy,
		profCopy,
		idxCopy,
		blkCopy,
		minSeeders,
		true,
	)

	var lastClientErr error
	for _, c := range candidates {
		if len(c.Rejections) > 0 {
			continue
		}
		proto := normalizeReleaseProtocol(c.Protocol)
		allowProbe := !probedProto[proto]
		probedProto[proto] = true
		client, err := s.ensureOnlineDownloadClient(c.Protocol, serCopy.SeriesType, c.Indexer, allowProbe, serCopy.Tags...)
		if err != nil {
			lastClientErr = err
			continue
		}

		matchedIdx := findIndexerInSliceByName(idxCopy, c.Indexer)
		submitCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		submitted, submitErr := SubmitDownloadTask(submitCtx, client, c, serCopy.SeriesType, DownloadSubmitOptions{
			Indexer:    matchedIdx,
			SeriesTags: serCopy.Tags,
		})
		cancel()
		if submitErr != nil {
			lastClientErr = submitErr
			continue
		}

		var postCleanup *postImportClientCleanup
		s.mu.Lock()
		grabbedNow := false
		for i := range s.state.Workspace.Series {
			if s.state.Workspace.Series[i].ID != target.seriesID {
				continue
			}
			for j := range s.state.Workspace.Series[i].Seasons {
				for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
					ep := &s.state.Workspace.Series[i].Seasons[j].Episodes[k]
					if ep.ID == target.episodeID && ep.Status != model.EpisodeUpcoming && ep.Status != model.EpisodeDownloading {
						q := s.grabReleaseLocked(i, j, k, c, client, submitted)
						grabbedNow = true
						if q.Status == "completed" && s.state.Workspace.Automation.AutoImportCompleted {
							if cleanup, _, impErr := s.importQueueItemPhysicalLocked(q.ID); impErr == nil {
								postCleanup = cleanup
							}
						}
						break
					}
				}
				if grabbedNow {
					break
				}
			}
			break
		}
		if grabbedNow {
			if err := s.persistLocked(); err != nil {
				s.mu.Unlock()
				return false, "", err, true
			}
		}
		s.mu.Unlock()
		if postCleanup != nil {
			postCleanup.run()
		}
		if grabbedNow {
			return true, c.Title, nil, true
		}
		return false, "", nil, true
	}

	return false, "", lastClientErr, true
}

func (s *Service) AutoSearchEpisode(seriesID, episodeID string) (bool, string, error) {
	s.mu.RLock()
	found := false
	eligible := false
	var seriesType model.SeriesType
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != seriesID {
			continue
		}
		seriesType = s.state.Workspace.Series[i].SeriesType
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				if s.state.Workspace.Series[i].Seasons[j].Episodes[k].ID == episodeID {
					found = true
					st := s.state.Workspace.Series[i].Seasons[j].Episodes[k].Status
					eligible = st != model.EpisodeUpcoming && st != model.EpisodeDownloading
					break
				}
			}
			if found {
				break
			}
		}
		break
	}
	s.mu.RUnlock()

	if !found {
		return false, "", ErrNotFound
	}
	if !eligible {
		return false, "", nil
	}

	if _, err := s.ensureOnlineDownloadClient("", seriesType, "", true); err != nil {
		return false, "", err
	}

	probedProto := make(map[string]bool)
	grabbed, title, err, _ := s.autoSearchSingleTarget(episodeSearchTarget{
		seriesID:  seriesID,
		episodeID: episodeID,
	}, probedProto)
	if err != nil {
		return false, "", err
	}
	if grabbed {
		s.broadcastState("workspace_updated", nil)
	}
	return grabbed, title, nil
}

func (s *Service) searchAndGrabEpisodes(targets []episodeSearchTarget) (int, error) {
	if _, err := s.ensureOnlineDownloadClient("", "", "", true); err != nil {
		return 0, err
	}
	probedProto := make(map[string]bool)
	queued := 0
	var lastClientErr error
	for _, target := range targets {
		ok, _, err, _ := s.autoSearchSingleTarget(target, probedProto)
		if err != nil {
			if errors.Is(err, ErrValidation) {
				lastClientErr = err
				continue
			}
			return queued, err
		}
		if ok {
			queued++
		}
	}
	if queued > 0 {
		s.broadcastState("workspace_updated", nil)
	} else if lastClientErr != nil {
		return 0, lastClientErr
	}
	return queued, nil
}

func (s *Service) SearchSeriesMissing(seriesID string) (int, error) {
	s.mu.RLock()
	targets := make([]episodeSearchTarget, 0)
	for _, ser := range s.state.Workspace.Series {
		if ser.ID != seriesID {
			continue
		}
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				if ep.Monitored && ep.Status == model.EpisodeMissing {
					targets = append(targets, episodeSearchTarget{seriesID: ser.ID, episodeID: ep.ID})
				}
			}
		}
		break
	}
	s.mu.RUnlock()
	return s.searchAndGrabEpisodes(targets)
}

func (s *Service) SearchSeasonMissing(seriesID string, seasonNumber int) (int, error) {
	s.mu.RLock()
	targets := make([]episodeSearchTarget, 0)
	for _, ser := range s.state.Workspace.Series {
		if ser.ID != seriesID {
			continue
		}
		for _, sea := range ser.Seasons {
			if sea.SeasonNumber != seasonNumber {
				continue
			}
			for _, ep := range sea.Episodes {
				if ep.Monitored && ep.Status == model.EpisodeMissing {
					targets = append(targets, episodeSearchTarget{seriesID: ser.ID, episodeID: ep.ID})
				}
			}
		}
		break
	}
	s.mu.RUnlock()
	return s.searchAndGrabEpisodes(targets)
}

func (s *Service) SearchAllMissing() (int, error) {
	s.mu.RLock()
	targets := make([]episodeSearchTarget, 0)
	for _, ser := range s.state.Workspace.Series {
		if !ser.Monitored {
			continue
		}
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				if ep.Monitored && ep.Status == model.EpisodeMissing {
					targets = append(targets, episodeSearchTarget{seriesID: ser.ID, episodeID: ep.ID})
				}
			}
		}
	}
	s.mu.RUnlock()
	return s.searchAndGrabEpisodes(targets)
}

// SearchAllCutoffUnmet automatically upgrades all monitored episodes whose downloaded quality is below profile cutoff.
func (s *Service) SearchAllCutoffUnmet() (int, error) {
	s.mu.RLock()
	targets := make([]episodeSearchTarget, 0)
	for _, ser := range s.state.Workspace.Series {
		if !ser.Monitored {
			continue
		}
		prof := s.findProfileLocked(ser.QualityProfileID)
		if prof == nil || !prof.UpgradeAllowed {
			continue
		}
		cutoffRank := model.QualityRank[prof.Cutoff]
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				if ep.Monitored && ep.Status == model.EpisodeDownloaded && ep.Quality != "" && model.QualityRank[ep.Quality] < cutoffRank {
					targets = append(targets, episodeSearchTarget{seriesID: ser.ID, episodeID: ep.ID})
				}
			}
		}
	}
	s.mu.RUnlock()
	return s.searchAndGrabEpisodes(targets)
}

func resolveClientForQueueItem(clients []model.DownloadClient, q model.QueueItem) (model.DownloadClient, bool) {
	wantProto := normalizeReleaseProtocol(q.Protocol)
	if q.DownloadClientID != "" {
		for _, raw := range clients {
			if raw.ID == q.DownloadClientID {
				return NormalizeDownloadClient(raw), true
			}
		}
	}
	if q.DownloadClient != "" {
		for _, raw := range clients {
			if strings.EqualFold(strings.TrimSpace(raw.Name), strings.TrimSpace(q.DownloadClient)) {
				return NormalizeDownloadClient(raw), true
			}
		}
	}
	_, protoMatched := filterDownloadClientsForProtocol(clients, wantProto)
	if len(protoMatched) > 0 {
		for _, c := range protoMatched {
			if c.Status == "online" {
				return c, true
			}
		}
		return protoMatched[0], true
	}
	return model.DownloadClient{}, false
}

func effectiveRemoveSource(dc model.DownloadClient) bool {
	if dc.RemoveSourceFiles != nil {
		return *dc.RemoveSourceFiles
	}
	return dc.RemoveCompletedDownloads
}

type localSourceCleanupPlan struct {
	candidateFiles []string
	candidateDirs  []string
	protectedRoots map[string]bool
	stopDirs       []string
	dbPath         string
}

func (p *localSourceCleanupPlan) cleanupParentDirs(startDir string) {
	if p == nil || len(p.stopDirs) == 0 {
		return
	}
	cleanStart := filepath.Clean(strings.TrimSpace(startDir))
	if cleanStart == "" || cleanStart == "." || cleanStart == "/" {
		return
	}
	for _, stopDir := range p.stopDirs {
		if stopDir == "" {
			continue
		}
		if strings.HasPrefix(cleanStart, stopDir+string(os.PathSeparator)) {
			cleanupEmptyParentDirs(cleanStart, stopDir)
		}
	}
}

func (p *localSourceCleanupPlan) isSafeCandidate(cleanPath string) bool {
	if cleanPath == "" || cleanPath == "." || cleanPath == "/" {
		return false
	}
	if isProtectedSystemPath(cleanPath, p.dbPath) {
		return false
	}
	return !hasPathOrDescendantInSet(cleanPath, p.protectedRoots)
}

func (p *localSourceCleanupPlan) execute() int {
	if p == nil {
		return 0
	}
	removed := 0
	for _, cand := range p.candidateFiles {
		if !p.isSafeCandidate(cand) {
			continue
		}
		st, err := os.Stat(cand)
		if err != nil || st.IsDir() {
			continue
		}
		if err := os.Remove(cand); err == nil {
			removed++
			candDir := filepath.Dir(cand)
			for _, sc := range FindSidecarFiles(cand) {
				cleanSC := filepath.Clean(filepath.Join(candDir, sc))
				if p.isSafeCandidate(cleanSC) {
					if scErr := os.Remove(cleanSC); scErr == nil {
						removed++
					}
				}
			}
			p.cleanupParentDirs(filepath.Dir(cand))
		}
	}
	for _, cand := range p.candidateDirs {
		if !p.isSafeCandidate(cand) {
			continue
		}
		st, err := os.Stat(cand)
		if err != nil || !st.IsDir() {
			continue
		}
		if err := os.RemoveAll(cand); err == nil {
			removed++
			p.cleanupParentDirs(filepath.Dir(cand))
		}
	}
	return removed
}

func (s *Service) hasOtherQueueItemForTaskLocked(excludeQueueID string, item model.QueueItem) bool {
	wantExt := strings.ToLower(strings.TrimSpace(item.ExternalID))
	wantHash := NormalizeInfoHash(item.InfoHash)
	wantContent := strings.TrimSpace(item.ContentPath)
	for _, q := range s.state.Workspace.Queue {
		if q.ID == excludeQueueID {
			continue
		}
		if wantExt != "" && strings.EqualFold(strings.TrimSpace(q.ExternalID), wantExt) {
			return true
		}
		if wantHash != "" && NormalizeInfoHash(q.InfoHash) == wantHash {
			return true
		}
		if wantContent != "" && sameCleanSlashPath(q.ContentPath, wantContent) {
			return true
		}
	}
	return false
}

func (s *Service) buildLocalSourceCleanupPlanLocked(
	dc model.DownloadClient,
	hasClient bool,
	item model.QueueItem,
	extraProtectedPaths ...string,
) *localSourceCleanupPlan {
	protectedRoots := make(map[string]bool)
	addProtected := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || trimmed == "." {
			return
		}
		clean := filepath.Clean(trimmed)
		if clean != "" && clean != "." {
			protectedRoots[clean] = true
		}
	}

	seenRoots := make(map[string]bool)
	var libraryRoots []string
	addLibRoot := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || !strings.HasPrefix(trimmed, "/") {
			return
		}
		clean := filepath.Clean(trimmed)
		if clean != "" && clean != "." && !seenRoots[clean] {
			seenRoots[clean] = true
			libraryRoots = append(libraryRoots, clean)
		}
	}

	for _, rf := range s.state.Workspace.RootFolders {
		addProtected(rf.Path)
		addLibRoot(rf.Path)
	}
	for _, ser := range s.state.Workspace.Series {
		addProtected(ser.RootFolder)
		addLibRoot(ser.RootFolder)
		for _, sea := range ser.Seasons {
			for _, ep := range sea.Episodes {
				addProtected(ep.FilePath)
			}
		}
	}
	for _, epPath := range extraProtectedPaths {
		addProtected(epPath)
	}

	stopSeen := make(map[string]bool)
	var stopDirs []string
	addStopDir := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		clean := filepath.Clean(trimmed)
		if clean != "" && clean != "." && clean != "/" && !stopSeen[clean] {
			stopSeen[clean] = true
			stopDirs = append(stopDirs, clean)
		}
		addProtected(clean)
	}

	if hasClient {
		addStopDir(dc.LocalPath)
		addStopDir(dc.SavePath)
		addStopDir(MapDownloadClientPath(dc, dc.SavePath))
		addProtected(dc.RemotePath)
	}
	addStopDir(item.SavePath)
	if hasClient {
		addStopDir(MapDownloadClientPath(dc, item.SavePath))
	}

	baseSaveRaw := strings.TrimSpace(item.SavePath)
	if baseSaveRaw == "" && hasClient {
		baseSaveRaw = strings.TrimSpace(dc.SavePath)
	}

	seenCand := make(map[string]bool)
	var candFiles []string
	var candDirs []string
	addCand := func(cand string) {
		clean := filepath.Clean(strings.TrimSpace(cand))
		if clean == "" || clean == "." || clean == "/" || seenCand[clean] {
			return
		}
		seenCand[clean] = true
		if isProtectedSystemPath(clean, s.store.Path()) || hasPathOrDescendantInSet(clean, protectedRoots) {
			return
		}
		st, err := os.Stat(clean)
		if err != nil {
			return
		}
		if st.IsDir() {
			candDirs = append(candDirs, clean)
		} else {
			candFiles = append(candFiles, clean)
		}
	}

	for _, rawTF := range item.TaskFiles {
		cleanTF := strings.TrimSpace(rawTF)
		if cleanTF == "" {
			continue
		}
		fullRaw := cleanTF
		if !strings.HasPrefix(cleanTF, "/") && !strings.Contains(cleanTF, ":\\") && baseSaveRaw != "" {
			fullRaw = strings.TrimRight(baseSaveRaw, "/\\") + "/" + strings.TrimLeft(cleanTF, "/\\")
		}
		for _, cand := range expandMappedDownloadPaths(dc, fullRaw, baseSaveRaw, libraryRoots) {
			addCand(cand)
		}
	}

	if rawContent := strings.TrimSpace(item.ContentPath); rawContent != "" {
		for _, cand := range expandMappedDownloadPaths(dc, rawContent, baseSaveRaw, libraryRoots) {
			addCand(cand)
		}
	}

	return &localSourceCleanupPlan{
		candidateFiles: candFiles,
		candidateDirs:  candDirs,
		protectedRoots: protectedRoots,
		stopDirs:       stopDirs,
		dbPath:         s.store.Path(),
	}
}

type postImportClientCleanup struct {
	client           model.DownloadClient
	externalID       string
	infoHash         string
	removeClientTask bool
	deleteFiles      bool
	localPlan        *localSourceCleanupPlan
}

func (c *postImportClientCleanup) run() {
	if c == nil {
		return
	}
	if c.removeClientTask && (c.externalID != "" || c.infoHash != "") {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		_ = RemoveDownloadTask(ctx, c.client, c.externalID, c.infoHash, c.deleteFiles)
		cancel()
	}
	if c.deleteFiles && c.localPlan != nil {
		_ = c.localPlan.execute()
	}
}

func (s *Service) buildDownloadResolveContextLocked(dc model.DownloadClient, item model.QueueItem, allowSharedFallback bool) DownloadResolveContext {
	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)

	seenRoots := make(map[string]bool)
	roots := make([]string, 0, len(s.state.Workspace.RootFolders)+4)
	addRoot := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || !strings.HasPrefix(trimmed, "/") {
			return
		}
		clean := filepath.Clean(trimmed)
		if clean != "" && clean != "." && !seenRoots[clean] {
			seenRoots[clean] = true
			roots = append(roots, clean)
		}
	}
	for _, rf := range s.state.Workspace.RootFolders {
		addRoot(rf.Path)
	}
	for _, ser := range s.state.Workspace.Series {
		addRoot(ser.RootFolder)
	}

	downloadRoots := make(map[string]bool)
	for _, rawDL := range []string{item.SavePath, dc.SavePath, dc.LocalPath} {
		if mapped := MapDownloadClientPath(dc, rawDL); mapped != "" && mapped != "/" {
			downloadRoots[filepath.Clean(mapped)] = true
		}
	}

	seenProtected := make(map[string]bool)
	protected := make([]string, 0, len(s.state.Workspace.Series)*2)
	addProtected := func(dir string) {
		clean := filepath.Clean(strings.TrimSpace(dir))
		if clean == "" || clean == "." || clean == "/" || seenRoots[clean] || downloadRoots[clean] || seenProtected[clean] {
			return
		}
		seenProtected[clean] = true
		protected = append(protected, clean)
	}

	bound := make(map[string]string)
	for _, ser := range s.state.Workspace.Series {
		for _, candDir := range candidateDedicatedSeriesDirs(ser, naming) {
			addProtected(candDir)
		}
		for _, sea := range ser.Seasons {
			for _, otherEp := range sea.Episodes {
				rawFP := strings.TrimSpace(otherEp.FilePath)
				if otherEp.Status != model.EpisodeDownloaded || rawFP == "" || !strings.HasPrefix(rawFP, "/") {
					continue
				}
				cleanFP := filepath.Clean(rawFP)
				bound[cleanFP] = otherEp.ID
				epDir := filepath.Dir(cleanFP)
				if isPathInsideAnyDirList(epDir, roots) {
					addProtected(epDir)
				}
			}
		}
	}

	return DownloadResolveContext{
		LibraryRoots:            roots,
		ProtectedSeriesDirs:     protected,
		BoundEpisodeFiles:       bound,
		AllowSharedSaveFallback: allowSharedFallback,
	}
}

// resolveEpisodeImportDestination builds the target library path for a newly downloaded episode.
// If the series already has in-place bound episodes organized in a dedicated series/season folder under ser.RootFolder
// (e.g. /media/动漫/F/FX战士久留美(2026)/Season 01 when RootFolder is /media), it archives new episodes into that
// existing series directory instead of splitting the series across two folders.
func resolveEpisodeImportDestination(
	ser model.Series,
	ep model.Episode,
	qual model.QualityTier,
	grp string,
	srcBaseName string,
	srcExt string,
	naming model.MediaNamingConfig,
) (folderPath string, fileName string, dstFullPath string) {
	folderPath, fileName, dstFullPath = BuildEpisodeFilePathWithExt(
		ser,
		ep,
		qual,
		grp,
		srcBaseName,
		srcExt,
		naming,
	)

	rawRoot := strings.TrimSpace(ser.RootFolder)
	if rawRoot == "" || !strings.HasPrefix(rawRoot, "/") {
		return folderPath, fileName, dstFullPath
	}
	cleanRoot := filepath.Clean(rawRoot)

	// 1. Check same-season existing in-place bound episodes inside ser.RootFolder
	for _, sea := range ser.Seasons {
		if sea.SeasonNumber != ep.SeasonNumber {
			continue
		}
		for _, other := range sea.Episodes {
			if other.ID == ep.ID || other.Status != model.EpisodeDownloaded || !other.ManualInPlace || strings.TrimSpace(other.FilePath) == "" {
				continue
			}
			epDir := filepath.Dir(filepath.Clean(strings.TrimSpace(other.FilePath)))
			if epDir == cleanRoot || !strings.HasPrefix(epDir, cleanRoot+string(os.PathSeparator)) {
				continue
			}
			if st, err := os.Stat(epDir); err != nil || !st.IsDir() {
				continue
			}
			parentDir := filepath.Dir(epDir)
			dirSeason, isSeasonDir := inferSeasonFromDir(epDir)
			if (isSeasonDir && dirSeason == ep.SeasonNumber && filenameMatchesSeriesTitle(filepath.Base(parentDir), ser)) ||
				filenameMatchesSeriesTitle(filepath.Base(epDir), ser) {
				return epDir, fileName, filepath.Join(epDir, fileName)
			}
		}
	}

	// 2. Check other-season existing in-place bound episodes inside ser.RootFolder to anchor the series folder
	seasonDirName := FormatSeasonFolder(naming.SeasonFolderFormat, ep.SeasonNumber, naming.ReplaceIllegalCharacters)
	for _, sea := range ser.Seasons {
		for _, other := range sea.Episodes {
			if other.Status != model.EpisodeDownloaded || !other.ManualInPlace || strings.TrimSpace(other.FilePath) == "" {
				continue
			}
			epDir := filepath.Dir(filepath.Clean(strings.TrimSpace(other.FilePath)))
			if _, isSeasonDir := inferSeasonFromDir(epDir); !isSeasonDir {
				continue
			}
			seriesDirOnDisk := filepath.Dir(epDir)
			if seriesDirOnDisk == cleanRoot || !strings.HasPrefix(seriesDirOnDisk, cleanRoot+string(os.PathSeparator)) {
				continue
			}
			if st, err := os.Stat(seriesDirOnDisk); err == nil && st.IsDir() && filenameMatchesSeriesTitle(filepath.Base(seriesDirOnDisk), ser) {
				targetDir := filepath.Join(seriesDirOnDisk, seasonDirName)
				return targetDir, fileName, filepath.Join(targetDir, fileName)
			}
		}
	}

	return folderPath, fileName, dstFullPath
}

// importQueueItemPhysicalLocked locates the real downloaded video on disk, hardlinks/copies/moves it (plus sidecar subtitles)
// into the series root folder using the configured naming template, and updates library state.
func (s *Service) importQueueItemPhysicalLocked(queueID string) (*postImportClientCleanup, string, error) {
	return s.importQueueItemPhysicalWithOptionsLocked(queueID, nil)
}

func (s *Service) importQueueItemPhysicalWithOptionsLocked(queueID string, removeSourceOverride *bool) (*postImportClientCleanup, string, error) {
	qIdx := -1
	for i, q := range s.state.Workspace.Queue {
		if q.ID == queueID {
			qIdx = i
			break
		}
	}
	if qIdx == -1 {
		return nil, "", ErrNotFound
	}
	item := s.state.Workspace.Queue[qIdx]

	dc, hasClient := resolveClientForQueueItem(s.state.Workspace.DownloadClients, item)

	sIdx, seaIdx, epIdx := -1, -1, -1
	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != item.SeriesID {
			continue
		}
		sIdx = i
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				if s.state.Workspace.Series[i].Seasons[j].Episodes[k].ID == item.EpisodeID {
					seaIdx = j
					epIdx = k
					break
				}
			}
			if seaIdx != -1 {
				break
			}
		}
		break
	}
	if sIdx == -1 || seaIdx == -1 || epIdx == -1 {
		// Orphaned queue item whose series/episode was deleted
		s.state.Workspace.Queue = append(s.state.Workspace.Queue[:qIdx], s.state.Workspace.Queue[qIdx+1:]...)
		return nil, "", nil
	}

	ser := &s.state.Workspace.Series[sIdx]
	ep := &ser.Seasons[seaIdx].Episodes[epIdx]

	if strings.TrimSpace(ser.RootFolder) == "" {
		return nil, "", fmt.Errorf("%w: 剧集《%s》尚未配置媒体库存储根目录，无法归档入库", ErrValidation, ser.Title)
	}

	// Verify download actually completed BEFORE resolving disk files (prevents importing pre-allocated incomplete files)
	if item.Status != "completed" && item.Progress < 99.9 {
		return nil, "", fmt.Errorf("%w: 任务在 %s 中尚未下载完成（当前真实进度 %.1f%%），请等待下载 100%% 完成后再入库", ErrValidation, item.DownloadClient, item.Progress)
	}

	rctx := s.buildDownloadResolveContextLocked(dc, item, true)
	srcVideoPath, resolveErr := ResolveCompletedVideoFileWithContext(dc, item, *ser, *ep, rctx)
	if resolveErr != nil {
		return nil, "", resolveErr
	}

	grp := ExtractReleaseGroup(item.ReleaseTitle)
	if grp == "" || grp == "AUTO" || grp == "WEB" {
		if fileGrp := indexer.ExtractReleaseGroup(filepath.Base(srcVideoPath)); fileGrp != "" && fileGrp != "WEB" {
			grp = fileGrp
		}
	}
	qual := item.Quality
	if qual == "" {
		qual = indexer.ParseQuality(filepath.Base(srcVideoPath))
	}

	naming, _ := NormalizeNamingConfig(s.state.Workspace.Naming, false)
	folderPath, fileName, dstFullPath := resolveEpisodeImportDestination(
		*ser,
		*ep,
		qual,
		grp,
		filepath.Base(srcVideoPath),
		filepath.Ext(srcVideoPath),
		naming,
	)

	moveSource := false
	if removeSourceOverride != nil {
		moveSource = *removeSourceOverride
	} else if hasClient {
		moveSource = effectiveRemoveSource(dc)
	}
	stopCleanupDir := ""
	if hasClient && dc.SavePath != "" {
		stopCleanupDir = MapDownloadClientPath(dc, dc.SavePath)
	} else if item.SavePath != "" {
		stopCleanupDir = MapDownloadClientPath(dc, item.SavePath)
	}

	methodUsed, sidecarsMoved, fileBytes, impErr := ImportCompletedVideoAndSidecars(
		srcVideoPath,
		dstFullPath,
		moveSource,
		naming.RenameSidecarFiles,
		stopCleanupDir,
	)
	if impErr != nil {
		return nil, "", impErr
	}

	oldFilePath := strings.TrimSpace(ep.FilePath)
	isUpgrade := ep.Quality != "" && model.QualityRank[qual] > model.QualityRank[ep.Quality]
	oldQuality := ep.Quality
	if oldFilePath != "" && filepath.Clean(oldFilePath) != filepath.Clean(dstFullPath) {
		_ = os.Remove(oldFilePath)
	}

	realSizeGB := computeFileSizeGB(fileBytes)
	if realSizeGB <= 0 {
		realSizeGB = item.SizeGB
	}

	// Remove completed item from queue
	s.state.Workspace.Queue = append(s.state.Workspace.Queue[:qIdx], s.state.Workspace.Queue[qIdx+1:]...)

	nowLabel := FormatLocalTimestamp(time.Now())
	ep.Status = model.EpisodeDownloaded
	ep.Quality = qual
	ep.SizeGB = realSizeGB
	ep.ReleaseGroup = grp
	ep.FilePath = dstFullPath
	ep.ManualInPlace = false
	ser.LastRefreshedAt = nowLabel

	// Refresh physical Statfs disk capacity on all root folders
	for i := range s.state.Workspace.RootFolders {
		s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
	}

	sidecarNote := ""
	if sidecarsMoved > 0 {
		sidecarNote = fmt.Sprintf("（同步归档 %d 个外挂字幕/NFO）", sidecarsMoved)
	}

	sourceNote := "，已保留下载原文件"
	if moveSource {
		sourceNote = "，已移除下载原文件"
	}

	evtType := model.HistoryImported
	detail := fmt.Sprintf("下载完成，已通过%s重命名为 %s 并归档至 %s%s%s", methodUsed, fileName, folderPath, sidecarNote, sourceNote)
	ntfCat := "import"
	ntfTitle := fmt.Sprintf("《%s》%s 已真实入库", ser.Title, FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber))
	if isUpgrade {
		evtType = model.HistoryUpgraded
		detail = fmt.Sprintf("画质洗版升级 (%s → %s)，已通过%s重命名入库至 %s%s%s", oldQuality, qual, methodUsed, folderPath, sidecarNote, sourceNote)
		ntfCat = "upgrade"
		ntfTitle = fmt.Sprintf("《%s》%s 画质升级完成", ser.Title, FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber))
	}

	hist := model.HistoryRecord{
		ID:             security.GenerateID("hist"),
		SeriesID:       ser.ID,
		SeriesTitle:    ser.Title,
		SeasonNumber:   ep.SeasonNumber,
		EpisodeNumber:  ep.EpisodeNumber,
		EpisodeTitle:   ep.Title,
		EventType:      evtType,
		Quality:        qual,
		SourceTitle:    item.ReleaseTitle,
		Indexer:        item.Indexer,
		DownloadClient: item.DownloadClient,
		Timestamp:      nowLabel,
		Details:        detail,
	}
	s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)
	s.pushNotificationLocked(ntfCat, ntfTitle, detail, ser.ID)

	hasSibling := s.hasOtherQueueItemForTaskLocked(item.ID, item)
	shouldRemoveClientTask := hasClient &&
		(dc.RemoveCompletedDownloads ||
			(removeSourceOverride != nil && *removeSourceOverride) ||
			(dc.RemoveSourceFiles != nil && *dc.RemoveSourceFiles))

	var cleanup *postImportClientCleanup
	if !hasSibling && ((shouldRemoveClientTask && (item.ExternalID != "" || item.InfoHash != "")) || moveSource) {
		var localPlan *localSourceCleanupPlan
		if moveSource {
			localPlan = s.buildLocalSourceCleanupPlanLocked(dc, hasClient, item, dstFullPath)
		}
		cleanup = &postImportClientCleanup{
			client:           dc,
			externalID:       item.ExternalID,
			infoHash:         item.InfoHash,
			removeClientTask: shouldRemoveClientTask && (item.ExternalID != "" || item.InfoHash != ""),
			deleteFiles:      moveSource,
			localPlan:        localPlan,
		}
	}
	return cleanup, dstFullPath, nil
}

func (s *Service) CompleteQueueImport(queueID string) error {
	return s.CompleteQueueImportWithOptions(queueID, nil)
}

func (s *Service) CompleteQueueImportWithOptions(queueID string, removeSourceOverride *bool) error {
	// Poll live download client state first so ContentPath / Progress are up to date
	_, _, _ = s.syncDownloadQueueInternal(false)

	s.mu.Lock()
	// Check if queueID still exists
	exists := false
	for _, q := range s.state.Workspace.Queue {
		if q.ID == queueID {
			exists = true
			break
		}
	}
	if !exists {
		s.mu.Unlock()
		return ErrNotFound
	}

	cleanup, _, err := s.importQueueItemPhysicalWithOptionsLocked(queueID, removeSourceOverride)
	if err != nil {
		// Persist the diagnostic error message onto the queue item for UI visibility
		for i := range s.state.Workspace.Queue {
			if s.state.Workspace.Queue[i].ID == queueID {
				s.state.Workspace.Queue[i].ErrorMessage = trimValidationPrefix(err.Error())
				break
			}
		}
		_ = s.persistLocked()
		s.mu.Unlock()
		s.broadcastState("queue_progress", s.state.Workspace.Queue)
		return err
	}
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()

	if cleanup != nil {
		cleanup.run()
	}
	s.broadcastState("workspace_updated", map[string]any{"imported": queueID})
	return nil
}

func (s *Service) ToggleQueuePause(queueID string) error {
	s.mu.RLock()
	var (
		found      bool
		qCopy      model.QueueItem
		seriesType model.SeriesType
		clients    []model.DownloadClient
	)
	for _, q := range s.state.Workspace.Queue {
		if q.ID == queueID {
			found = true
			qCopy = q
			for _, ser := range s.state.Workspace.Series {
				if ser.ID == q.SeriesID {
					seriesType = ser.SeriesType
					break
				}
			}
			break
		}
	}
	clients = append([]model.DownloadClient(nil), s.state.Workspace.DownloadClients...)
	s.mu.RUnlock()
	if !found {
		return ErrNotFound
	}

	wantResume := qCopy.Status == "paused" || qCopy.Status == "queued"
	var targetClient model.DownloadClient
	if wantResume {
		// Verify an enabled online client is available for this protocol
		onlineClient, err := s.ensureOnlineDownloadClient(qCopy.Protocol, seriesType, qCopy.Indexer, true)
		if err != nil {
			return err
		}
		if bound, ok := resolveClientForQueueItem(clients, qCopy); ok && bound.Enabled && bound.Protocol == normalizeReleaseProtocol(qCopy.Protocol) {
			targetClient = bound
		} else {
			targetClient = onlineClient
		}
	} else {
		bound, ok := resolveClientForQueueItem(clients, qCopy)
		if !ok || !bound.Enabled {
			return fmt.Errorf("%w: 关联的下载客户端未启用或不存在，无法暂停远端任务", ErrValidation)
		}
		targetClient = bound
	}

	if qCopy.ExternalID != "" || qCopy.InfoHash != "" {
		rpcCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		err := SetDownloadTaskPaused(rpcCtx, targetClient, qCopy.ExternalID, qCopy.InfoHash, !wantResume)
		cancel()
		if err != nil {
			return err
		}
	}

	s.mu.Lock()
	for i := range s.state.Workspace.Queue {
		if s.state.Workspace.Queue[i].ID == queueID {
			q := &s.state.Workspace.Queue[i]
			if wantResume {
				q.DownloadClient = targetClient.Name
				q.DownloadClientID = targetClient.ID
				q.Status = "downloading"
				q.ErrorMessage = ""
			} else {
				q.Status = "paused"
				q.SpeedMBps = 0
				q.EtaMinutes = 0
			}
			if err := s.persistLocked(); err != nil {
				s.mu.Unlock()
				return err
			}
			queueSnap := append([]model.QueueItem(nil), s.state.Workspace.Queue...)
			s.mu.Unlock()
			s.broadcastState("queue_progress", queueSnap)
			return nil
		}
	}
	s.mu.Unlock()
	return ErrNotFound
}

func (s *Service) RemoveQueueItem(queueID string, addToBlocklist bool) error {
	return s.RemoveQueueItemWithOptions(queueID, addToBlocklist, nil)
}

func (s *Service) RemoveQueueItemWithOptions(queueID string, addToBlocklist bool, deleteFilesOverride *bool) error {
	s.mu.RLock()
	var (
		found   bool
		qCopy   model.QueueItem
		clients []model.DownloadClient
	)
	for _, q := range s.state.Workspace.Queue {
		if q.ID == queueID {
			found = true
			qCopy = q
			break
		}
	}
	clients = append([]model.DownloadClient(nil), s.state.Workspace.DownloadClients...)
	dc, hasClient := resolveClientForQueueItem(clients, qCopy)
	hasSibling := found && s.hasOtherQueueItemForTaskLocked(queueID, qCopy)

	var shouldDeleteFiles bool
	if found {
		if deleteFilesOverride != nil {
			shouldDeleteFiles = *deleteFilesOverride
		} else {
			shouldDeleteFiles = (hasClient && dc.RemoveFailedDownloads) || addToBlocklist || qCopy.Status != "completed"
		}
	}
	var localPlan *localSourceCleanupPlan
	if found && shouldDeleteFiles && !hasSibling {
		localPlan = s.buildLocalSourceCleanupPlanLocked(dc, hasClient, qCopy)
	}
	s.mu.RUnlock()
	if !found {
		return ErrNotFound
	}

	// Remove task from remote download client over real RPC before purging local queue entry
	if !hasSibling && (qCopy.ExternalID != "" || qCopy.InfoHash != "") {
		if hasClient && dc.Enabled {
			rpcCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			_ = RemoveDownloadTask(rpcCtx, dc, qCopy.ExternalID, qCopy.InfoHash, shouldDeleteFiles)
			cancel()
		}
	}
	if shouldDeleteFiles && !hasSibling && localPlan != nil {
		_ = localPlan.execute()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	qIdx := -1
	for i, q := range s.state.Workspace.Queue {
		if q.ID == queueID {
			qIdx = i
			break
		}
	}
	if qIdx == -1 {
		return ErrNotFound
	}
	item := s.state.Workspace.Queue[qIdx]
	s.state.Workspace.Queue = append(s.state.Workspace.Queue[:qIdx], s.state.Workspace.Queue[qIdx+1:]...)

	nowLabel := FormatLocalTimestamp(time.Now())
	if addToBlocklist {
		blk := model.BlocklistItem{
			ID:          security.GenerateID("blk"),
			SeriesID:    item.SeriesID,
			SeriesTitle: item.SeriesTitle,
			EpisodeCode: FormatEpisodeCode(item.SeasonNumber, item.EpisodeNumber),
			SourceTitle: item.ReleaseTitle,
			Quality:     item.Quality,
			Indexer:     item.Indexer,
			Reason:      "手动取消下载并加入黑名单",
			BlockedAt:   nowLabel,
		}
		s.state.Workspace.Blocklist = append([]model.BlocklistItem{blk}, s.state.Workspace.Blocklist...)
	}

	sourceAction := "已保留磁盘原文件"
	if shouldDeleteFiles {
		sourceAction = "已同时移除下载原文件"
	}
	details := fmt.Sprintf("已取消下载任务并同步通知 %s 移除远端队列（%s）", item.DownloadClient, sourceAction)
	if addToBlocklist {
		details = fmt.Sprintf("已从 %s 移除远端任务并加入黑名单（%s）", item.DownloadClient, sourceAction)
	}
	hist := model.HistoryRecord{
		ID:             security.GenerateID("hist"),
		SeriesID:       item.SeriesID,
		SeriesTitle:    item.SeriesTitle,
		SeasonNumber:   item.SeasonNumber,
		EpisodeNumber:  item.EpisodeNumber,
		EpisodeTitle:   item.EpisodeTitle,
		EventType:      model.HistoryDeleted,
		Quality:        item.Quality,
		SourceTitle:    item.ReleaseTitle,
		DownloadClient: item.DownloadClient,
		Timestamp:      nowLabel,
		Details:        details,
	}
	s.state.Workspace.History = append([]model.HistoryRecord{hist}, s.state.Workspace.History...)

	for i := range s.state.Workspace.Series {
		if s.state.Workspace.Series[i].ID != item.SeriesID {
			continue
		}
		for j := range s.state.Workspace.Series[i].Seasons {
			for k := range s.state.Workspace.Series[i].Seasons[j].Episodes {
				ep := &s.state.Workspace.Series[i].Seasons[j].Episodes[k]
				if ep.ID == item.EpisodeID && ep.Status == model.EpisodeDownloading {
					if ep.FilePath != "" || ep.Quality != "" {
						ep.Status = model.EpisodeDownloaded
					} else {
						ep.Status = model.EpisodeMissing
					}
				}
			}
		}
	}

	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) ClearHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Workspace.History = []model.HistoryRecord{}
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) AddManualBlocklistItem(sourceTitle, indexer, reason string, quality model.QualityTier) (model.BlocklistItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean := strings.TrimSpace(sourceTitle)
	if clean == "" {
		return model.BlocklistItem{}, fmt.Errorf("%w: 资源名称不能为空", ErrValidation)
	}
	if indexer == "" {
		indexer = "手动拦截"
	}
	if reason == "" {
		reason = "管理员手动添加拦截规则"
	}
	if quality == "" {
		quality = model.QualityWEBDL1080p
	}
	blk := model.BlocklistItem{
		ID:          security.GenerateID("blk"),
		SeriesTitle: "全局规则",
		EpisodeCode: "ALL",
		SourceTitle: clean,
		Quality:     quality,
		Indexer:     indexer,
		Reason:      reason,
		BlockedAt:   FormatLocalTimestamp(time.Now()),
	}
	s.state.Workspace.Blocklist = append([]model.BlocklistItem{blk}, s.state.Workspace.Blocklist...)
	if err := s.persistLocked(); err != nil {
		return model.BlocklistItem{}, err
	}
	s.broadcastState("workspace_updated", nil)
	return blk, nil
}

func (s *Service) RemoveBlocklistItem(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]model.BlocklistItem, 0, len(s.state.Workspace.Blocklist))
	found := false
	for _, b := range s.state.Workspace.Blocklist {
		if b.ID == id {
			found = true
			continue
		}
		next = append(next, b)
	}
	if !found {
		return ErrNotFound
	}
	s.state.Workspace.Blocklist = next
	s.bumpRssLibraryMonitorVersionLocked()
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) ClearBlocklist() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Workspace.Blocklist = []model.BlocklistItem{}
	s.bumpRssLibraryMonitorVersionLocked()
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func matchLiveDownloadTask(q model.QueueItem, tasks []LiveDownloadTask) (LiveDownloadTask, bool) {
	wantExt := strings.ToLower(strings.TrimSpace(q.ExternalID))
	wantHash := NormalizeInfoHash(q.InfoHash)
	if wantHash == "" && q.MagnetURL != "" {
		wantHash = NormalizeInfoHash(q.MagnetURL)
	}
	if wantHash == "" && len(wantExt) == 40 {
		wantHash = wantExt
	}

	if wantExt != "" {
		for _, t := range tasks {
			if strings.EqualFold(strings.TrimSpace(t.ExternalID), wantExt) ||
				(t.PreviousExternalID != "" && strings.EqualFold(strings.TrimSpace(t.PreviousExternalID), wantExt)) ||
				(t.InfoHashV2 != "" && strings.HasPrefix(strings.ToLower(t.InfoHashV2), wantExt)) {
				return t, true
			}
		}
	}
	if wantHash != "" {
		for _, t := range tasks {
			if NormalizeInfoHash(t.InfoHash) == wantHash ||
				strings.EqualFold(strings.TrimSpace(t.ExternalID), wantHash) ||
				(t.InfoHashV2 != "" && strings.HasPrefix(strings.ToLower(t.InfoHashV2), wantHash)) {
				return t, true
			}
		}
	}

	for _, rawTitle := range []string{q.ClientTaskName, q.ReleaseTitle} {
		wantTitle := strings.ToLower(strings.TrimSpace(rawTitle))
		if wantTitle == "" {
			continue
		}
		for _, t := range tasks {
			tn := strings.ToLower(strings.TrimSpace(t.Name))
			if tn == "" {
				continue
			}
			if tn == wantTitle || strings.TrimSuffix(tn, filepath.Ext(tn)) == strings.TrimSuffix(wantTitle, filepath.Ext(wantTitle)) {
				return t, true
			}
		}
	}
	return LiveDownloadTask{}, false
}

// SyncDownloadQueue polls all active download clients over real RPC, updates live progress/speed/paths,
// and triggers physical file hardlink/move import when tasks complete and AutoImportCompleted is enabled.
func (s *Service) SyncDownloadQueue() (syncedCount int, importedCount int, err error) {
	return s.syncDownloadQueueInternal(true)
}

func (s *Service) syncDownloadQueueInternal(allowAutoImport bool) (syncedCount int, importedCount int, err error) {
	s.mu.RLock()
	if len(s.state.Workspace.Queue) == 0 {
		s.mu.RUnlock()
		return 0, 0, nil
	}
	queueSnap := append([]model.QueueItem(nil), s.state.Workspace.Queue...)
	clientsSnap := append([]model.DownloadClient(nil), s.state.Workspace.DownloadClients...)
	autoImport := allowAutoImport && s.state.Workspace.Automation.AutoImportCompleted
	s.mu.RUnlock()

	type clientPollGroup struct {
		client model.DownloadClient
		items  []model.QueueItem
	}
	groups := make(map[string]*clientPollGroup)
	for _, q := range queueSnap {
		dc, ok := resolveClientForQueueItem(clientsSnap, q)
		if !ok || !dc.Enabled {
			continue
		}
		key := dc.ID
		if key == "" {
			key = dc.Name
		}
		grp, exists := groups[key]
		if !exists {
			grp = &clientPollGroup{client: dc}
			groups[key] = grp
		}
		grp.items = append(grp.items, q)
	}

	type pollResult struct {
		tasks []LiveDownloadTask
		err   error
	}
	results := make(map[string]pollResult, len(groups))
	if len(groups) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
		var wg sync.WaitGroup
		var resMu sync.Mutex
		for key, grp := range groups {
			wg.Add(1)
			go func(k string, g *clientPollGroup) {
				defer wg.Done()
				tasks, qErr := QueryDownloadClientTasks(ctx, g.client, g.items)
				resMu.Lock()
				results[k] = pollResult{tasks: tasks, err: qErr}
				resMu.Unlock()
			}(key, grp)
		}
		wg.Wait()
		cancel()
	}

	var cleanups []*postImportClientCleanup
	s.mu.Lock()
	changed := false
	statusChanged := false
	toAutoImport := make([]string, 0)

	for i := range s.state.Workspace.Queue {
		q := &s.state.Workspace.Queue[i]
		dc, ok := resolveClientForQueueItem(s.state.Workspace.DownloadClients, *q)
		if !ok || !dc.Enabled {
			if q.Status == "downloading" || q.SpeedMBps != 0 {
				q.Status = "paused"
				q.SpeedMBps = 0
				q.EtaMinutes = 0
				q.ErrorMessage = "关联的下载客户端已停用或被移除"
				changed = true
				statusChanged = true
			}
			continue
		}

		key := dc.ID
		if key == "" {
			key = dc.Name
		}
		pr, polled := results[key]
		if !polled {
			continue
		}
		if pr.err != nil {
			errMsg := fmt.Sprintf("同步 %s 队列失败：%s", dc.Name, trimValidationPrefix(pr.err.Error()))
			if q.Status == "downloading" || q.SpeedMBps != 0 || q.ErrorMessage != errMsg {
				if q.Status == "downloading" {
					q.Status = "paused"
					statusChanged = true
				}
				q.SpeedMBps = 0
				q.EtaMinutes = 0
				q.ErrorMessage = errMsg
				changed = true
			}
			continue
		}

		live, matched := matchLiveDownloadTask(*q, pr.tasks)
		if !matched {
			// Only check disk for auto-removed completed tasks when the task was already marked completed (>=99.9%)
			// OR had an explicit task-specific ContentPath/TaskFiles (never scan shared SavePath on an unmatched task!).
			hasSpecificPath := len(q.TaskFiles) > 0 ||
				(strings.TrimSpace(q.ContentPath) != "" &&
					!sameCleanSlashPath(q.ContentPath, q.SavePath) &&
					!sameCleanSlashPath(q.ContentPath, dc.SavePath))
			if q.Status == "completed" || q.Progress >= 99.9 || (hasSpecificPath && q.Progress >= 95.0) {
				var serMatch *model.Series
				var epMatch *model.Episode
				for si := range s.state.Workspace.Series {
					if s.state.Workspace.Series[si].ID == q.SeriesID {
						serMatch = &s.state.Workspace.Series[si]
						for sj := range serMatch.Seasons {
							for sk := range serMatch.Seasons[sj].Episodes {
								if serMatch.Seasons[sj].Episodes[sk].ID == q.EpisodeID {
									epMatch = &serMatch.Seasons[sj].Episodes[sk]
								}
							}
						}
					}
				}
				if serMatch != nil && epMatch != nil {
					rctx := s.buildDownloadResolveContextLocked(dc, *q, false)
					if _, rErr := ResolveCompletedVideoFileWithContext(dc, *q, *serMatch, *epMatch, rctx); rErr == nil {
						if q.Status != "completed" || q.Progress != 100 {
							q.Status = "completed"
							q.Progress = 100
							q.SpeedMBps = 0
							q.EtaMinutes = 0
							q.ErrorMessage = ""
							changed = true
							statusChanged = true
						}
						if autoImport {
							toAutoImport = append(toAutoImport, q.ID)
						}
						syncedCount++
						continue
					}
				}
			}

			missMsg := fmt.Sprintf("在 %s 队列中未找到该任务（可能已在下载器内被手动移除）", dc.Name)
			if q.Status != "failed" || q.ErrorMessage != missMsg || q.SpeedMBps != 0 {
				q.Status = "failed"
				q.SpeedMBps = 0
				q.EtaMinutes = 0
				q.ErrorMessage = missMsg
				changed = true
				statusChanged = true
			}
			continue
		}

		syncedCount++
		prevStatus := q.Status
		if live.ExternalID != "" && q.ExternalID != live.ExternalID {
			q.ExternalID = live.ExternalID
			changed = true
		}
		if live.InfoHash != "" && q.InfoHash == "" {
			q.InfoHash = live.InfoHash
			changed = true
		}
		if strings.TrimSpace(live.Name) != "" && q.ClientTaskName != strings.TrimSpace(live.Name) {
			q.ClientTaskName = strings.TrimSpace(live.Name)
			changed = true
		}
		if len(live.Files) > 0 && len(live.Files) != len(q.TaskFiles) {
			q.TaskFiles = append([]string(nil), live.Files...)
			changed = true
		}
		if live.SavePath != "" && q.SavePath != live.SavePath {
			q.SavePath = live.SavePath
			changed = true
		}
		if live.ContentPath != "" && q.ContentPath != live.ContentPath {
			q.ContentPath = live.ContentPath
			changed = true
		}
		if live.ClientState != "" && q.ClientState != live.ClientState {
			q.ClientState = live.ClientState
			changed = true
		}
		if live.TotalBytes > 0 {
			liveGB := computeFileSizeGB(live.TotalBytes)
			if liveGB > 0 && math.Abs(q.SizeGB-liveGB) >= 0.01 {
				q.SizeGB = liveGB
				changed = true
			}
		}
		if math.Abs(q.Progress-live.Progress) >= 0.1 {
			q.Progress = live.Progress
			changed = true
		}
		if math.Abs(q.SpeedMBps-live.SpeedMBps) >= 0.05 {
			q.SpeedMBps = live.SpeedMBps
			changed = true
		}
		if q.EtaMinutes != live.EtaMinutes {
			q.EtaMinutes = live.EtaMinutes
			changed = true
		}
		if q.Status != live.Status {
			q.Status = live.Status
			changed = true
			statusChanged = true
		}
		// Preserve import path diagnostic error if already completed, otherwise use client's live error
		if live.Status != "completed" && q.ErrorMessage != live.ErrorMessage {
			q.ErrorMessage = live.ErrorMessage
			changed = true
		}
		if prevStatus != "completed" && live.Status == "completed" {
			q.ErrorMessage = ""
		}

		if q.Status == "completed" && autoImport {
			toAutoImport = append(toAutoImport, q.ID)
		}
	}

	for _, id := range toAutoImport {
		cleanup, _, impErr := s.importQueueItemPhysicalLocked(id)
		if impErr == nil {
			importedCount++
			changed = true
			statusChanged = true
			if cleanup != nil {
				cleanups = append(cleanups, cleanup)
			}
		} else {
			errText := trimValidationPrefix(impErr.Error())
			for i := range s.state.Workspace.Queue {
				if s.state.Workspace.Queue[i].ID == id && s.state.Workspace.Queue[i].ErrorMessage != errText {
					s.state.Workspace.Queue[i].ErrorMessage = errText
					changed = true
					break
				}
			}
		}
	}

	var queueAfter []model.QueueItem
	if changed {
		_ = s.persistLocked()
		queueAfter = cloneNonNilSlice(s.state.Workspace.Queue)
	}
	s.mu.Unlock()

	for _, c := range cleanups {
		c.run()
	}

	if changed {
		if importedCount > 0 || statusChanged {
			s.broadcastState("workspace_updated", map[string]any{"autoImported": importedCount})
		} else {
			s.broadcastState("queue_progress", queueAfter)
		}
	}
	return syncedCount, importedCount, nil
}

// TickQueueSimulation delegates directly to real download client RPC synchronization (retaining method signature for compatibility).
func (s *Service) TickQueueSimulation() {
	_, _, _ = s.SyncDownloadQueue()
}

// ============================================================================
// Settings Management (Profiles, Indexers, Clients, RootFolders, Naming, Automation)
// ============================================================================

func (s *Service) SaveQualityProfile(p model.QualityProfile) (model.QualityProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return model.QualityProfile{}, fmt.Errorf("%w: 画质方案名称不能为空", ErrValidation)
	}
	if p.Cutoff == "" {
		p.Cutoff = model.QualityWEBDL1080p
	}
	if len(p.AllowedQualities) == 0 {
		p.AllowedQualities = []model.QualityTier{p.Cutoff}
	}
	if p.Language == "" {
		p.Language = "中英双语"
	}

	if p.ID == "" {
		p.ID = security.GenerateID("qp")
		s.state.Workspace.QualityProfiles = append(s.state.Workspace.QualityProfiles, p)
	} else {
		updated := false
		for i := range s.state.Workspace.QualityProfiles {
			if s.state.Workspace.QualityProfiles[i].ID == p.ID {
				s.state.Workspace.QualityProfiles[i] = p
				updated = true
				break
			}
		}
		if !updated {
			s.state.Workspace.QualityProfiles = append(s.state.Workspace.QualityProfiles, p)
		}
	}

	if err := s.persistLocked(); err != nil {
		return model.QualityProfile{}, err
	}
	s.broadcastState("workspace_updated", nil)
	return p, nil
}

func (s *Service) DeleteQualityProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.state.Workspace.QualityProfiles) <= 1 {
		return fmt.Errorf("%w: 至少需要保留一个画质配置方案", ErrValidation)
	}
	for _, ser := range s.state.Workspace.Series {
		if ser.QualityProfileID == id {
			return fmt.Errorf("%w: 剧集《%s》正在使用该画质方案，请先切换该剧集的画质配置", ErrValidation, ser.Title)
		}
	}
	next := make([]model.QualityProfile, 0, len(s.state.Workspace.QualityProfiles))
	found := false
	for _, qp := range s.state.Workspace.QualityProfiles {
		if qp.ID == id {
			found = true
			continue
		}
		next = append(next, qp)
	}
	if !found {
		return ErrNotFound
	}
	s.state.Workspace.QualityProfiles = next
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) SaveIndexer(idx model.Indexer) (model.Indexer, error) {
	idx.Name = strings.TrimSpace(idx.Name)
	idx.URL = strings.TrimSpace(idx.URL)
	if idx.Name == "" || idx.URL == "" {
		return model.Indexer{}, fmt.Errorf("%w: 请填写索引器名称与服务器地址", ErrValidation)
	}
	if rawProxy := strings.TrimSpace(idx.HttpProxy); rawProxy != "" {
		_, normProxy, pErr := indexer.NormalizeProxyURL(rawProxy)
		if pErr != nil {
			return model.Indexer{}, fmt.Errorf("%w: %s", ErrValidation, pErr.Error())
		}
		idx.HttpProxy = normProxy
	}

	s.mu.RLock()
	var prev *model.Indexer
	if idx.ID != "" {
		for i := range s.state.Workspace.Indexers {
			if s.state.Workspace.Indexers[i].ID == idx.ID {
				cp := s.state.Workspace.Indexers[i]
				prev = &cp
				break
			}
		}
	}
	s.mu.RUnlock()

	if prev != nil && idx.APIKey == "" && prev.APIKey != "" {
		idx.APIKey = prev.APIKey
	}

	idx = NormalizeIndexer(idx)
	isNabImpl := idx.Implementation == "Torznab" || idx.Implementation == "Newznab" || idx.Implementation == "Prowlarr"
	if isNabImpl && len(idx.Categories) == 0 && len(idx.AnimeCategories) == 0 {
		return model.Indexer{}, fmt.Errorf("%w: 请至少配置一个剧集分类 (5000–5080) 或动漫番剧分类 (5070)", ErrValidation)
	}

	needLiveProbe := prev == nil ||
		prev.Implementation != idx.Implementation ||
		prev.URL != idx.URL ||
		prev.APIPath != idx.APIPath ||
		prev.APIKey != idx.APIKey ||
		prev.HttpProxy != idx.HttpProxy ||
		prev.VerifySsl != idx.VerifySsl ||
		prev.AdditionalParameters != idx.AdditionalParameters

	if needLiveProbe {
		probeCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		ok, ms, detail, _, _ := indexer.TestConnection(probeCtx, idx)
		cancel()
		if ok {
			idx.Status = "online"
		} else {
			idx.Status = "offline"
		}
		idx.LatencyMs = ms
		idx.LastCheckedAt = FormatLocalTimestamp(time.Now())
		idx.LastMessage = detail
	} else if prev != nil {
		idx.Status = prev.Status
		idx.LatencyMs = prev.LatencyMs
		idx.LastCheckedAt = prev.LastCheckedAt
		idx.LastMessage = prev.LastMessage
	}

	s.mu.Lock()
	if idx.ID == "" {
		idx.ID = security.GenerateID("idx")
		s.state.Workspace.Indexers = append(s.state.Workspace.Indexers, idx)
	} else {
		updated := false
		for i := range s.state.Workspace.Indexers {
			if s.state.Workspace.Indexers[i].ID == idx.ID {
				s.state.Workspace.Indexers[i] = idx
				updated = true
				break
			}
		}
		if !updated {
			s.state.Workspace.Indexers = append(s.state.Workspace.Indexers, idx)
		}
	}
	wakeRss := false
	if idx.EnableRss && (prev == nil || !prev.EnableRss || prev.URL != idx.URL) {
		_, hasCursor := s.state.Workspace.RssSync.Cursors[idx.ID]
		if !hasCursor || s.state.Workspace.RssSync.LastReport == nil || s.state.Workspace.RssSync.LastReport.EnabledRssIndexers == 0 {
			wakeRss = true
		}
	}
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.Indexer{}, err
	}
	s.mu.Unlock()
	if wakeRss {
		s.clearScheduledTaskRun("task-rss-sync")
		s.notifyScheduler()
	}
	s.broadcastState("workspace_updated", nil)
	return idx, nil
}

func (s *Service) DeleteIndexer(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]model.Indexer, 0, len(s.state.Workspace.Indexers))
	found := false
	for _, ix := range s.state.Workspace.Indexers {
		if ix.ID == id {
			found = true
			continue
		}
		next = append(next, ix)
	}
	if !found {
		return ErrNotFound
	}
	s.state.Workspace.Indexers = next
	if s.state.Workspace.RssSync.Cursors != nil {
		delete(s.state.Workspace.RssSync.Cursors, id)
	}
	if len(s.state.Workspace.RssSync.SeenItems) > 0 {
		keptSeen := make([]model.RssSeenItem, 0, len(s.state.Workspace.RssSync.SeenItems))
		for _, item := range s.state.Workspace.RssSync.SeenItems {
			if item.IndexerID != id {
				keptSeen = append(keptSeen, item)
			}
		}
		s.state.Workspace.RssSync.SeenItems = keptSeen
		s.state.Workspace.RssSync.SeenItemsCount = len(keptSeen)
	}
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) TestIndexer(id string) (bool, int, string, string, []string, error) {
	s.mu.RLock()
	var target *model.Indexer
	for i := range s.state.Workspace.Indexers {
		if s.state.Workspace.Indexers[i].ID == id {
			cp := s.state.Workspace.Indexers[i]
			target = &cp
			break
		}
	}
	s.mu.RUnlock()
	if target == nil {
		return false, 0, "", "", nil, ErrNotFound
	}

	ok, ms, detail, resolvedURL, caps := TestIndexerConnectivity(*target)

	s.mu.Lock()
	for i := range s.state.Workspace.Indexers {
		if s.state.Workspace.Indexers[i].ID == id {
			if ok {
				s.state.Workspace.Indexers[i].Status = "online"
			} else {
				s.state.Workspace.Indexers[i].Status = "offline"
			}
			s.state.Workspace.Indexers[i].LatencyMs = ms
			s.state.Workspace.Indexers[i].LastCheckedAt = FormatLocalTimestamp(time.Now())
			s.state.Workspace.Indexers[i].LastMessage = detail
			_ = s.persistLocked()
			break
		}
	}
	s.mu.Unlock()
	s.broadcastState("workspace_updated", nil)
	return ok, ms, detail, resolvedURL, caps, nil
}

func (s *Service) SaveDownloadClient(dc model.DownloadClient) (model.DownloadClient, error) {
	s.mu.RLock()
	existingCount := len(s.state.Workspace.DownloadClients)
	var prev *model.DownloadClient
	if dc.ID != "" {
		for i := range s.state.Workspace.DownloadClients {
			if s.state.Workspace.DownloadClients[i].ID == dc.ID {
				cp := s.state.Workspace.DownloadClients[i]
				prev = &cp
				break
			}
		}
	}
	s.mu.RUnlock()

	if dc.Priority <= 0 {
		dc.Priority = existingCount + 1
	}
	dc = NormalizeDownloadClient(dc)
	if dc.Name == "" || dc.Host == "" || dc.Port <= 0 || dc.Port > 65535 {
		return model.DownloadClient{}, fmt.Errorf("%w: 请填写完整的客户端名称、主机地址与有效端口 (1–65535)", ErrValidation)
	}

	needLiveProbe := prev == nil ||
		prev.Implementation != dc.Implementation ||
		prev.Host != dc.Host ||
		prev.Port != dc.Port ||
		prev.UseSSL != dc.UseSSL ||
		prev.SkipCertVerify != dc.SkipCertVerify ||
		prev.URLBase != dc.URLBase ||
		prev.Username != dc.Username ||
		prev.Password != dc.Password ||
		prev.APIKey != dc.APIKey

	if needLiveProbe {
		probeCtx, cancel := context.WithTimeout(context.Background(), 3200*time.Millisecond)
		ok, ms, ver, detail := ProbeDownloadClientLive(probeCtx, dc)
		cancel()
		if ok {
			dc.Status = "online"
			dc.ServerVersion = ver
		} else {
			dc.Status = "offline"
			dc.ServerVersion = ""
		}
		dc.LatencyMs = ms
		dc.LastMessage = detail
		dc.LastCheckedAt = FormatLocalTimestamp(time.Now())
	} else if prev != nil {
		dc.Status = prev.Status
		dc.LatencyMs = prev.LatencyMs
		dc.ServerVersion = prev.ServerVersion
		dc.LastMessage = prev.LastMessage
		dc.LastCheckedAt = prev.LastCheckedAt
	}

	s.mu.Lock()
	if dc.ID == "" {
		dc.ID = security.GenerateID("dc")
		s.state.Workspace.DownloadClients = append(s.state.Workspace.DownloadClients, dc)
	} else {
		updated := false
		for i := range s.state.Workspace.DownloadClients {
			if s.state.Workspace.DownloadClients[i].ID == dc.ID {
				s.state.Workspace.DownloadClients[i] = dc
				updated = true
				break
			}
		}
		if !updated {
			s.state.Workspace.DownloadClients = append(s.state.Workspace.DownloadClients, dc)
		}
	}
	retryDeferredRss := dc.Enabled && dc.Status == "online" &&
		s.state.Workspace.RssSync.LastReport != nil &&
		s.state.Workspace.RssSync.LastReport.SkippedDownloaderReason != ""
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.DownloadClient{}, err
	}
	s.mu.Unlock()
	if retryDeferredRss {
		s.clearScheduledTaskRun("task-rss-sync")
		s.notifyScheduler()
	}
	s.broadcastState("workspace_updated", nil)
	return dc, nil
}

func (s *Service) DeleteDownloadClient(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]model.DownloadClient, 0, len(s.state.Workspace.DownloadClients))
	found := false
	for _, c := range s.state.Workspace.DownloadClients {
		if c.ID == id {
			found = true
			continue
		}
		next = append(next, c)
	}
	if !found {
		return ErrNotFound
	}
	s.state.Workspace.DownloadClients = next
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) TestDownloadClient(id string) (bool, int, string, string, error) {
	s.mu.RLock()
	var target *model.DownloadClient
	for i := range s.state.Workspace.DownloadClients {
		if s.state.Workspace.DownloadClients[i].ID == id {
			cp := s.state.Workspace.DownloadClients[i]
			target = &cp
			break
		}
	}
	s.mu.RUnlock()
	if target == nil {
		return false, 0, "", "", ErrNotFound
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6500*time.Millisecond)
	defer cancel()
	ok, ms, ver, detail := ProbeDownloadClientLive(ctx, *target)

	s.mu.Lock()
	for i := range s.state.Workspace.DownloadClients {
		if s.state.Workspace.DownloadClients[i].ID == id {
			c := &s.state.Workspace.DownloadClients[i]
			if ok {
				c.Status = "online"
				c.ServerVersion = ver
			} else {
				c.Status = "offline"
				c.ServerVersion = ""
			}
			c.LatencyMs = ms
			c.LastMessage = detail
			c.LastCheckedAt = FormatLocalTimestamp(time.Now())
			_ = s.persistLocked()
			break
		}
	}
	s.mu.Unlock()
	s.broadcastState("workspace_updated", nil)
	return ok, ms, ver, detail, nil
}

func (s *Service) AddRootFolder(path string, totalSpaceGB, freeSpaceGB float64) (model.RootFolder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	clean := strings.TrimSpace(path)
	if clean == "" || !strings.HasPrefix(clean, "/") {
		return model.RootFolder{}, fmt.Errorf("%w: 根目录需为以 / 开头的绝对路径", ErrValidation)
	}
	clean = strings.TrimRight(clean, "/")
	if clean == "" {
		clean = "/"
	}
	for _, existing := range s.state.Workspace.RootFolders {
		if existing.Path == clean {
			return model.RootFolder{}, fmt.Errorf("%w: 该根目录路径已存在", ErrValidation)
		}
	}


	if totalSpaceGB <= 0 {
		totalSpaceGB = 8000
	}
	if freeSpaceGB <= 0 || freeSpaceGB > totalSpaceGB {
		freeSpaceGB = math.Round(totalSpaceGB*0.65*10) / 10
	}

	info, statErr := os.Stat(clean)
	if statErr == nil && !info.IsDir() {
		return model.RootFolder{}, fmt.Errorf("%w: 目标路径存在但不是文件夹 (%s)", ErrValidation, clean)
	}
	isSimulated := statErr != nil

	rf := ProbeRootFolder(model.RootFolder{
		ID:           security.GenerateID("rf"),
		Path:         clean,
		TotalSpaceGB: totalSpaceGB,
		FreeSpaceGB:  freeSpaceGB,
		IsSimulated:  isSimulated,
	}, s.state.Workspace.Series)

	s.state.Workspace.RootFolders = append(s.state.Workspace.RootFolders, rf)
	s.ensureEmptySeriesFoldersLocked(nil)
	if err := s.persistLocked(); err != nil {
		return model.RootFolder{}, err
	}
	s.broadcastState("workspace_updated", nil)
	return rf, nil
}

func (s *Service) DeleteRootFolder(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var targetPath string
	for _, rf := range s.state.Workspace.RootFolders {
		if rf.ID == id {
			targetPath = rf.Path
			break
		}
	}
	if targetPath == "" {
		return ErrNotFound
	}
	for _, ser := range s.state.Workspace.Series {
		if ser.RootFolder == targetPath {
			return fmt.Errorf("%w: 剧集《%s》正挂载在该根目录下，请先迁移剧集根目录", ErrValidation, ser.Title)
		}
	}
	next := make([]model.RootFolder, 0, len(s.state.Workspace.RootFolders))
	for _, rf := range s.state.Workspace.RootFolders {
		if rf.ID != id {
			next = append(next, rf)
		}
	}
	s.state.Workspace.RootFolders = next
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) UpdateNamingConfig(cfg model.MediaNamingConfig) (model.MediaNamingConfig, model.RenameExecutionResult, error) {
	normArch, archErr := NormalizeFolderCleanArchiveDir(cfg.CleanArchiveDir)
	if archErr != nil {
		return model.MediaNamingConfig{}, model.RenameExecutionResult{}, archErr
	}
	if strings.HasPrefix(normArch, "/") && isProtectedSystemPath(normArch, s.store.Path()) {
		return model.MediaNamingConfig{}, model.RenameExecutionResult{}, fmt.Errorf("%w: archiver 归档路径受系统保护，禁止写入 (%s)", ErrValidation, normArch)
	}
	cfg.CleanArchiveDir = normArch

	s.mu.Lock()
	normCfg, _ := NormalizeNamingConfig(cfg, false)
	s.state.Workspace.Naming = normCfg
	var renameRes model.RenameExecutionResult
	if normCfg.RenameEpisodes && normCfg.AutoRenameOnUpdate {
		renameRes = s.executeRenameLocked(nil, nil, nil, normCfg.AutoRenameOnScan, false, "命名规则变更自动重命名")
	}
	s.ensureEmptySeriesFoldersLocked(nil)
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.MediaNamingConfig{}, model.RenameExecutionResult{}, err
	}
	s.mu.Unlock()
	s.broadcastState("workspace_updated", map[string]any{"namingUpdated": true, "renamed": renameRes.RenamedCount})
	s.notifyScheduler()
	return normCfg, renameRes, nil
}

func (s *Service) UpdateAutomationConfig(cfg model.AutomationConfig) (model.AutomationConfig, error) {
	s.mu.Lock()
	cfg.RssSyncIntervalMinutes = ClampTaskIntervalMinutes(cfg.RssSyncIntervalMinutes, 15)
	if cfg.HealthCheckIntervalMinutes < MinScheduledIntervalMinutes {
		curHealth := s.state.Workspace.Automation.HealthCheckIntervalMinutes
		if curHealth < MinScheduledIntervalMinutes {
			for _, t := range s.state.Workspace.ScheduledTasks {
				if t.ID == "task-health-check" && t.IntervalMinutes >= MinScheduledIntervalMinutes {
					curHealth = t.IntervalMinutes
					break
				}
			}
		}
		cfg.HealthCheckIntervalMinutes = ClampTaskIntervalMinutes(curHealth, 30)
	} else {
		cfg.HealthCheckIntervalMinutes = ClampTaskIntervalMinutes(cfg.HealthCheckIntervalMinutes, 30)
	}
	if cfg.MinSeeders < 1 {
		cfg.MinSeeders = 1
	}
	s.state.Workspace.Automation = cfg
	ReconcileScheduledTasksLocked(&s.state.Workspace)
	cfg = s.state.Workspace.Automation
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.AutomationConfig{}, err
	}
	s.mu.Unlock()
	s.broadcastState("workspace_updated", map[string]any{
		"automationUpdated":          true,
		"rssSyncIntervalMinutes":     cfg.RssSyncIntervalMinutes,
		"healthCheckIntervalMinutes": cfg.HealthCheckIntervalMinutes,
	})
	s.notifyScheduler()
	return cfg, nil
}

// ============================================================================
// Scheduled Tasks, Notifications, Backup / Restore & Calendar Feed
// ============================================================================

func (s *Service) RunScheduledTask(taskID string) (string, error) {
	now := time.Now()
	nowLabel := FormatLocalTimestamp(now)
	var result string

	if taskID == "task-rss-sync" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, res, err := s.RunRssSync(ctx, RssSyncOptions{Trigger: "manual"})
		return res, err
	}

	if taskID == "task-ai-scan" {
		return s.runScheduledAIScanTask(taskID)
	}

	if taskID == "task-clean-folders" {
		return s.runCleanFoldersTask(taskID, "task")
	}

	if taskID == "task-health-check" {
		report, err := s.RunHealthCheckLive(context.Background())
		if err != nil {
			return "", err
		}
		return report.Summary, nil
	}

	if taskID == "task-notification-digest" {
		s.setScheduledTaskRunning(taskID, true)
		defer s.setScheduledTaskRunning(taskID, false)

		finNow := time.Now()
		nowLabel = FormatLocalTimestamp(finNow)
		_, summary := s.FlushAllConfiguredDigests(finNow)
		s.mu.Lock()
		for i := range s.state.Workspace.ScheduledTasks {
			if s.state.Workspace.ScheduledTasks[i].ID == taskID {
				s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
				s.state.Workspace.ScheduledTasks[i].LastResult = summary
				s.state.Workspace.ScheduledTasks[i].Running = false
				break
			}
		}
		if err := s.persistLocked(); err != nil {
			s.mu.Unlock()
			return "", err
		}
		s.mu.Unlock()
		s.recordScheduledTaskRun(taskID, finNow)
		s.broadcastState("workspace_updated", map[string]any{"task": taskID, "result": summary})
		return summary, nil
	}

	if taskID != "task-auto-rename" && taskID != "task-refresh-series" {
		return "", ErrNotFound
	}

	s.setScheduledTaskRunning(taskID, true)
	defer s.setScheduledTaskRunning(taskID, false)

	var hydratedMap map[string]model.CatalogSeriesItem
	if taskID == "task-refresh-series" {
		hydratedMap = s.hydrateLinkedSeriesBatch("")
	}

	s.mu.Lock()
	switch taskID {
	case "task-auto-rename":
		renameRes := s.executeRenameLocked(nil, nil, nil, true, true, "定时任务自动重命名整理")
		s.ensureEmptySeriesFoldersLocked(nil)
		if renameRes.RenamedCount == 0 && renameRes.ImportedCount == 0 {
			result = "巡检完成：所有入库分集均符合当前命名规则"
		} else {
			result = fmt.Sprintf("自动重命名 %d 集，本地磁盘新识别归档 %d 集", renameRes.RenamedCount, renameRes.ImportedCount)
			if renameRes.SidecarMoves > 0 {
				result += fmt.Sprintf("（含 %d 个外挂字幕/NFO）", renameRes.SidecarMoves)
			}
		}

	case "task-refresh-series":
		loc, canonicalTZ := s.primaryLocationLocked()
		nowInTZ := time.Now().In(loc)
		today := FormatTodayISO(nowInTZ)
		nowLabel = FormatLocalTimestamp(nowInTZ)
		flipped := 0
		metaSynced := 0
		rssBump := false
		for i := range s.state.Workspace.Series {
			ser := &s.state.Workspace.Series[i]
			if hydrated, ok := hydratedMap[ser.ID]; ok {
				if mergedCnt := mergeExternalMetadataIntoSeries(ser, hydrated, today, false); mergedCnt > 0 {
					metaSynced++
					if ser.Monitored {
						rssBump = true
					}
				}
			}
			normalizeSeriesSlices(ser)
			ser.LastRefreshedAt = nowLabel
			for j := range ser.Seasons {
				for k := range ser.Seasons[j].Episodes {
					ep := &ser.Seasons[j].Episodes[k]
					if ep.Status == model.EpisodeUpcoming && ep.AirDate != "" {
						aired := ep.AirDate <= today
						if slot, ok := ConvertEpisodeAirSlot(*ser, *ep, canonicalTZ); ok {
							aired = slot.LocalDateISO <= today
						}
						if aired {
							ep.Status = model.EpisodeMissing
							flipped++
							if ser.Monitored && ser.Seasons[j].Monitored && ep.Monitored {
								rssBump = true
							}
						}
					}
				}
			}
		}
		if rssBump {
			s.bumpRssLibraryMonitorVersionLocked()
		}
		missingReset, _ := s.reconcileSeriesDiskFilesLocked(nil, today, canonicalTZ)
		autoRenamed := 0
		if s.state.Workspace.Naming.RenameEpisodes && s.state.Workspace.Naming.AutoRenameOnScan {
			rRes := s.executeRenameLocked(nil, nil, nil, true, false, "磁盘扫描自动重命名")
			autoRenamed = rRes.RenamedCount + rRes.ImportedCount
		}
		s.ensureEmptySeriesFoldersLocked(nil)
		for i := range s.state.Workspace.RootFolders {
			s.state.Workspace.RootFolders[i] = ProbeRootFolder(s.state.Workspace.RootFolders[i], s.state.Workspace.Series)
		}
		extraParts := make([]string, 0, 3)
		if metaSynced > 0 {
			extraParts = append(extraParts, fmt.Sprintf("更新在线元数据 %d 部", metaSynced))
		}
		if missingReset > 0 {
			extraParts = append(extraParts, fmt.Sprintf("校准缺失磁盘文件 %d 集", missingReset))
		}
		if autoRenamed > 0 {
			extraParts = append(extraParts, fmt.Sprintf("自动重命名整理 %d 集", autoRenamed))
		}
		if len(extraParts) > 0 {
			result = fmt.Sprintf("已同步 %d 部剧集排期（%d 集转待抓），%s", len(s.state.Workspace.Series), flipped, strings.Join(extraParts, "，"))
		} else {
			result = fmt.Sprintf("已同步 %d 部剧集排期（%d 集转入待抓状态）并刷新磁盘余量", len(s.state.Workspace.Series), flipped)
		}
	}

	for i := range s.state.Workspace.ScheduledTasks {
		if s.state.Workspace.ScheduledTasks[i].ID == taskID {
			s.state.Workspace.ScheduledTasks[i].LastRunAt = nowLabel
			s.state.Workspace.ScheduledTasks[i].LastResult = result
			s.state.Workspace.ScheduledTasks[i].Running = false
			break
		}
	}

	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return "", err
	}
	metaSnap := store.NormalizeMetadataConfig(s.state.Workspace.Metadata)
	s.mu.Unlock()
	if taskID == "task-refresh-series" && s.meta != nil {
		s.meta.PruneCache(metaSnap)
	}
	s.recordScheduledTaskRun(taskID, time.Now())
	s.broadcastState("workspace_updated", map[string]any{"task": taskID, "result": result})
	return result, nil
}

func (s *Service) MarkAllNotificationsRead() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Workspace.Notifications {
		s.state.Workspace.Notifications[i].Read = true
	}
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) ClearNotifications() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Workspace.Notifications = []model.NotificationItem{}
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.broadcastState("workspace_updated", nil)
	return nil
}

func (s *Service) SendTestNotification() (model.NotificationItem, error) {
	item, _, _, err := s.SendTestNotificationForUser("", "")
	return item, err
}

func (s *Service) SendTestNotificationForUser(userID, tokenHash string) (model.NotificationItem, model.WebhookTestOutcome, *model.UserProfile, error) {
	s.mu.RLock()
	accIdx := -1
	if userID != "" {
		for i, acc := range s.state.Accounts {
			if acc.Profile.ID == userID {
				accIdx = i
				break
			}
		}
	} else if len(s.state.Accounts) > 0 {
		accIdx = 0
	}
	var webhookURL string
	var freq model.DigestFrequency = model.DigestRealtime
	var tz string = "Asia/Shanghai"
	var targetUserID string
	if accIdx >= 0 {
		acc := s.state.Accounts[accIdx]
		targetUserID = acc.Profile.ID
		webhookURL = strings.TrimSpace(acc.Profile.Notifications.WebhookURL)
		if normF, fErr := NormalizeDigestFrequency(acc.Profile.Notifications.DigestFrequency); fErr == nil {
			freq = normF
		}
		if strings.TrimSpace(acc.Profile.Timezone) != "" {
			tz = acc.Profile.Timezone
		}
	}
	s.mu.RUnlock()

	now := time.Now().In(LoadAccountTimezone(tz))
	nowLabel := FormatLocalTimestamp(now)
	title := "测试通知推送成功"
	msg := "剧脉自动化通知管道连接正常，抓取、入库、洗版与健康巡检事件将按偏好送达。"

	var whOutcome model.WebhookTestOutcome
	if webhookURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		whOutcome = DeliverWebhookLive(ctx, webhookURL, WebhookEventPayload{
			EventType: "test",
			Frequency: freq,
			Title:     title,
			Message:   msg,
			Timestamp: nowLabel,
			SentAt:    now.Format(time.RFC3339),
		})
		cancel()
		if whOutcome.OK {
			msg = fmt.Sprintf("通知中心与外部 %s 均已真实送达 (%d ms)。", whOutcome.Provider, whOutcome.LatencyMs)
		} else {
			title = "站内通知正常 · Webhook 推送异常"
			msg = fmt.Sprintf("站内通知已写入，但外部 Webhook 投递失败：%s", whOutcome.Detail)
		}
	}

	item := model.NotificationItem{
		ID:        security.GenerateID("ntf"),
		Category:  "system",
		Title:     title,
		Message:   msg,
		Timestamp: nowLabel,
		Read:      false,
	}

	var userPtr *model.UserProfile
	s.mu.Lock()
	s.state.Workspace.Notifications = append([]model.NotificationItem{item}, s.state.Workspace.Notifications...)
	if len(s.state.Workspace.Notifications) > 50 {
		s.state.Workspace.Notifications = s.state.Workspace.Notifications[:50]
	}
	if targetUserID != "" {
		for i := range s.state.Accounts {
			if s.state.Accounts[i].Profile.ID != targetUserID {
				continue
			}
			if whOutcome.Attempted && strings.TrimSpace(s.state.Accounts[i].Profile.Notifications.WebhookURL) == webhookURL {
				prefs := &s.state.Accounts[i].Profile.Notifications
				prefs.LastWebhookSentAt = nowLabel
				if whOutcome.OK {
					prefs.LastWebhookStatus = "ok"
				} else {
					prefs.LastWebhookStatus = "error"
				}
				prefs.LastWebhookDetail = whOutcome.Detail
			}
			u := sanitizeUserForSession(s.state.Accounts[i], tokenHash)
			userPtr = &u
			break
		}
	}
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return model.NotificationItem{}, whOutcome, nil, err
	}
	s.mu.Unlock()

	s.broadcastState("workspace_updated", nil)
	return item, whOutcome, userPtr, nil
}

func (s *Service) ExportWorkspaceBackup() model.WorkspaceSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ws := cloneWorkspaceSnapshotForRead(s.state.Workspace)
	ws.RssSync.SeenItems = cloneNonNilSlice(s.state.Workspace.RssSync.SeenItems)
	ws.RssSync.SeenItemsCount = len(ws.RssSync.SeenItems)
	return ws
}

func (s *Service) ImportWorkspaceBackup(snapshot model.WorkspaceSnapshot) error {
	s.mu.Lock()
	if len(snapshot.QualityProfiles) == 0 {
		s.mu.Unlock()
		return fmt.Errorf("%w: 备份文件缺少必要的画质方案配置", ErrValidation)
	}
	normalizeWorkspaceSnapshotSlices(&snapshot)
	for i := range snapshot.Indexers {
		snapshot.Indexers[i] = NormalizeIndexer(snapshot.Indexers[i])
	}
	for i := range snapshot.DownloadClients {
		snapshot.DownloadClients[i] = NormalizeDownloadClient(snapshot.DownloadClients[i])
	}
	snapshot.Metadata = store.NormalizeMetadataConfig(snapshot.Metadata)
	snapshot.AI = store.NormalizeAIConfig(snapshot.AI)
	snapshot.Naming, _ = NormalizeNamingConfig(snapshot.Naming, true)
	snapshot.RssSync.SeenItemsCount = len(snapshot.RssSync.SeenItems)
	ReconcileScheduledTasksLocked(&snapshot)
	s.state.Workspace = snapshot
	s.seedScheduledTaskTimestampsLocked()
	s.meta.ClearCache()
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	s.broadcastState("workspace_updated", map[string]any{"restored": true})
	s.notifyScheduler()
	return nil
}

func (s *Service) GenerateICSFeed(includeUnmonitored bool) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tz, lang := s.primaryUserPrefsLocked()
	return BuildCalendarICSWithPrefs(s.state.Workspace.Series, includeUnmonitored, tz, lang)
}

func (s *Service) GenerateICSFeedForUser(includeUnmonitored bool, timezone, language string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	defTZ, defLang := s.primaryUserPrefsLocked()
	tz := strings.TrimSpace(timezone)
	if tz == "" {
		tz = defTZ
	}
	lang := strings.TrimSpace(language)
	if lang == "" {
		lang = defLang
	}
	return BuildCalendarICSWithPrefs(s.state.Workspace.Series, includeUnmonitored, tz, lang)
}
