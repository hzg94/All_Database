package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"jumai/internal/ai"
	"jumai/internal/model"
	"jumai/internal/store"
)

func (s *Service) getAIConfigSnapshot() model.AIConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return store.NormalizeAIConfig(s.state.Workspace.AI)
}

// UpdateAIConfig updates and persists the AI recognition engine configuration.
func (s *Service) UpdateAIConfig(cfg model.AIConfig) (model.AIConfig, error) {
	normalized := store.NormalizeAIConfig(cfg)
	normalized.Enabled = cfg.Enabled
	normalized.APIKey = strings.TrimSpace(cfg.APIKey)
	normalized.HttpProxy = strings.TrimSpace(cfg.HttpProxy)
	normalized.BaseURL = strings.TrimSpace(cfg.BaseURL)
	normalized.Model = strings.TrimSpace(cfg.Model)
	normalized.AutoScanOnSchedule = cfg.AutoScanOnSchedule

	if normalized.BaseURL == "" || normalized.Model == "" {
		normalized = store.NormalizeAIConfig(normalized)
		normalized.APIKey = strings.TrimSpace(cfg.APIKey)
		normalized.HttpProxy = strings.TrimSpace(cfg.HttpProxy)
		normalized.Enabled = cfg.Enabled
		normalized.AutoScanOnSchedule = cfg.AutoScanOnSchedule
	}

	if normalized.Enabled {
		if err := ai.ValidateConfig(normalized, true); err != nil {
			return model.AIConfig{}, fmt.Errorf("%w: %s", ErrValidation, err.Error())
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	prev := store.NormalizeAIConfig(s.state.Workspace.AI)
	if normalized.Enabled &&
		prev.Provider == normalized.Provider &&
		prev.BaseURL == normalized.BaseURL &&
		prev.Model == normalized.Model &&
		strings.TrimSpace(s.state.Workspace.AI.APIKey) == normalized.APIKey &&
		prev.HttpProxy == normalized.HttpProxy {
		normalized.Status = s.state.Workspace.AI.Status
		normalized.LatencyMs = s.state.Workspace.AI.LatencyMs
		normalized.LastMessage = s.state.Workspace.AI.LastMessage
		normalized.LastCheckedAt = s.state.Workspace.AI.LastCheckedAt
	} else {
		normalized.Status = ""
		normalized.LatencyMs = 0
		normalized.LastMessage = ""
		normalized.LastCheckedAt = ""
	}
	s.state.Workspace.AI = normalized
	if err := s.persistBucketsLocked(store.BucketAI); err != nil {
		return model.AIConfig{}, err
	}
	s.broadcastState("workspace_updated", map[string]any{"aiConfigUpdated": true})
	return normalized, nil
}

// TestAIProvider runs a real connectivity & model inference probe against the configured AI endpoint.
func (s *Service) TestAIProvider(ctx context.Context, draft *model.AIConfig) (bool, int, string) {
	cfg := s.getAIConfigSnapshot()
	if draft != nil {
		savedKey := cfg.APIKey
		merged := store.NormalizeAIConfig(*draft)
		merged.APIKey = strings.TrimSpace(draft.APIKey)
		if merged.APIKey == "" {
			merged.APIKey = savedKey
		}
		merged.HttpProxy = strings.TrimSpace(draft.HttpProxy)
		merged.Enabled = true
		cfg = merged
	}
	ok, ms, detail := s.ai.TestConnection(ctx, cfg)

	nowLabel := FormatLocalTimestamp(time.Now())
	s.mu.Lock()
	cur := store.NormalizeAIConfig(s.state.Workspace.AI)
	changed := false
	if cur.Provider == cfg.Provider &&
		cur.BaseURL == cfg.BaseURL &&
		cur.Model == cfg.Model &&
		strings.TrimSpace(s.state.Workspace.AI.APIKey) == strings.TrimSpace(cfg.APIKey) &&
		cur.HttpProxy == cfg.HttpProxy {
		if ok {
			s.state.Workspace.AI.Status = "online"
		} else {
			s.state.Workspace.AI.Status = "offline"
		}
		s.state.Workspace.AI.LatencyMs = ms
		s.state.Workspace.AI.LastMessage = detail
		s.state.Workspace.AI.LastCheckedAt = nowLabel
		_ = s.persistBucketsLocked(store.BucketAI)
		changed = true
	}
	s.mu.Unlock()
	if changed {
		s.broadcastState("workspace_updated", nil)
	}
	return ok, ms, detail
}
