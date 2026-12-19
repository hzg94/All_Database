package engine

import (
	"fmt"
	"strings"

	"jumai/internal/model"
	"jumai/internal/store"
)

var legacyDefaultRootFolderIDs = map[string]bool{
	"rf-tv":    true,
	"rf-anime": true,
	"rf-4k":    true,
}

var legacyDefaultQueueIDs = map[string]bool{
	"q-1": true,
	"q-2": true,
}

func reconcileStartupState(loaded *model.FullDatabaseState) bool {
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
	return migrated
}
