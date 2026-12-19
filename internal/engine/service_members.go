package engine

import (
	"fmt"
	"strings"
	"time"

	"jumai/internal/model"
	"jumai/internal/security"
	"jumai/internal/store"
)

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
	if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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

	if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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

	if err := s.persistBucketsLocked(store.BucketAccounts); err != nil {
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
	return s.persistBucketsLocked(store.BucketAccounts)
}
