package engine

import (
	"fmt"
	"math"
	"strings"
	"time"

	"jumai/internal/model"
	"jumai/internal/security"
	"jumai/internal/store"
)

type loginFailureRecord struct {
	count       int
	windowStart time.Time
	lockedUntil time.Time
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
	if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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

	if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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
		return s.persistBucketsLocked(store.BucketAccounts)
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

	if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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
		return s.persistBucketsLocked(store.BucketAccounts)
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
		if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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
		if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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
		if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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
		if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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
		if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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
