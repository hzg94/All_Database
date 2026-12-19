import { useEffect, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import type {
  AIConfig,
  AutomationConfig,
  BootstrapPayload,
  DownloadClient,
  Indexer,
  MediaNamingConfig,
  MetadataConfig,
  QualityProfile,
  RootFolder,
  RssSyncState,
  SystemStatus,
  WorkspaceSnapshot,
} from '@/types';
import { useSlidingIndicator } from '@/hooks/useSlidingIndicator';
import { useI18n } from '@/i18n/context';
import { DownloadClientModal } from './DownloadClientModal';
import { IndexerLivePreviewModal } from './IndexerLivePreviewModal';
import { IndexerModal } from './IndexerModal';
import { PublicIndexerPresetsModal } from './PublicIndexerPresetsModal';
import { MetadataSettingsPanel } from './MetadataSettingsPanel';
import { AISettingsPanel } from './AISettingsPanel';
import { QualityProfilesTab } from './settings/QualityProfilesTab';
import { IndexersTab } from './settings/IndexersTab';
import { DownloadClientsTab } from './settings/DownloadClientsTab';
import { NamingAndStorageTab } from './settings/NamingAndStorageTab';
import { SystemMaintenanceTab } from './settings/SystemMaintenanceTab';

interface SettingsViewProps {
  qualityProfiles: QualityProfile[];
  indexers: Indexer[];
  downloadClients: DownloadClient[];
  rootFolders: RootFolder[];
  naming: MediaNamingConfig;
  automation: AutomationConfig;
  metadata?: MetadataConfig;
  ai?: AIConfig;
  rssSync?: RssSyncState;
  initialTab?: SettingsTab;
  systemStatus: SystemStatus;
  isAdmin: boolean;
  canEdit: boolean;
  onSaveProfile: (profile: Partial<QualityProfile> & { name: string }) => Promise<void>;
  onDeleteProfile: (id: string) => Promise<void>;
  onSaveIndexer: (indexer: Partial<Indexer> & { name: string; url: string }) => Promise<void>;
  onDeleteIndexer: (id: string) => Promise<void>;
  onTestIndexer: (id: string, name: string) => Promise<void>;
  onSaveClient: (client: Partial<DownloadClient> & { name: string; host: string; port: number }) => Promise<void>;
  onDeleteClient: (id: string) => Promise<void>;
  onTestClient: (id: string, name: string) => Promise<void>;
  onOpenAddRootFolder: () => void;
  onOpenFileManager?: (initialPath?: string) => void;
  onDeleteRootFolder: (id: string) => Promise<void>;
  onSaveNaming: (naming: MediaNamingConfig) => Promise<void>;
  onOpenGlobalRenamePreview?: () => void;
  onOpenFolderCleanup?: (paths?: string[]) => void;
  onSaveAutomation: (automation: AutomationConfig) => Promise<void>;
  onSaveMetadata?: (config: MetadataConfig) => Promise<void>;
  onTestMetadata?: (
    target: 'tmdb' | 'douban' | 'omdb' | 'bangumi' | 'anilist' | 'mangadex' | 'all',
    config: MetadataConfig
  ) => Promise<{ ok: boolean; latencyMs: number; detail: string }>;
  onSaveAI?: (config: AIConfig) => Promise<void>;
  onTestAI?: (
    config: AIConfig
  ) => Promise<{ ok: boolean; latencyMs: number; detail: string }>;
  onOpenAIScan?: (paths?: string[]) => void;
  onRunTask: (taskId: string) => Promise<void>;
  onNavigateActivity?: () => void;
  onExportBackup: () => Promise<void>;
  onImportBackup: (snapshot: WorkspaceSnapshot) => Promise<void>;
  onBootstrapUpdated?: (bootstrap: BootstrapPayload) => void;
  onNotify: (message: string) => void;
}

export type SettingsTab =
  | 'profiles'
  | 'metadata'
  | 'ai'
  | 'indexers'
  | 'clients'
  | 'naming'
  | 'system';

export const SETTINGS_TAB_ORDER: SettingsTab[] = [
  'profiles',
  'metadata',
  'ai',
  'indexers',
  'clients',
  'naming',
  'system',
];

export function SettingsView({
  qualityProfiles,
  indexers,
  downloadClients,
  rootFolders,
  naming,
  automation,
  metadata,
  ai,
  rssSync,
  initialTab,
  systemStatus,
  isAdmin,
  canEdit,
  onSaveProfile,
  onDeleteProfile,
  onSaveIndexer,
  onDeleteIndexer,
  onTestIndexer,
  onSaveClient,
  onDeleteClient,
  onTestClient,
  onOpenAddRootFolder,
  onOpenFileManager,
  onDeleteRootFolder,
  onSaveNaming,
  onOpenGlobalRenamePreview,
  onOpenFolderCleanup,
  onSaveAutomation,
  onSaveMetadata,
  onTestMetadata,
  onSaveAI,
  onTestAI,
  onOpenAIScan,
  onRunTask,
  onNavigateActivity,
  onExportBackup,
  onImportBackup,
  onBootstrapUpdated,
  onNotify,
}: SettingsViewProps) {
  const { tr } = useI18n();
  const [tab, setTab] = useState<SettingsTab>(initialTab ?? 'profiles');
  const [tabDirection, setTabDirection] = useState<1 | -1>(1);
  const [hasSwitched, setHasSwitched] = useState(false);
  const [bindSettingsTabs, tabRect, tabAnimate] = useSlidingIndicator(tab);

  useEffect(() => {
    if (initialTab) {
      setTab(initialTab);
    }
  }, [initialTab]);

  const [indexerModalOpen, setIndexerModalOpen] = useState(false);
  const [editingIndexer, setEditingIndexer] = useState<Indexer | null>(null);
  const [previewingIndexer, setPreviewingIndexer] = useState<Indexer | null>(null);
  const [publicPresetsModalOpen, setPublicPresetsModalOpen] = useState(false);

  const [clientModalOpen, setClientModalOpen] = useState(false);
  const [editingClient, setEditingClient] = useState<DownloadClient | null>(null);

  const handleSelectTab = (next: SettingsTab) => {
    setTabDirection(
      SETTINGS_TAB_ORDER.indexOf(next) >= SETTINGS_TAB_ORDER.indexOf(tab)
        ? 1
        : -1
    );
    setHasSwitched(true);
    setTab(next);
  };

  return (
    <div className="space-y-6">
      <div
        ref={bindSettingsTabs}
        role="tablist"
        aria-label={tr('系统设置模块', 'System settings tabs')}
        className="glass-control relative inline-flex flex-wrap items-center gap-1 rounded-xl p-1"
      >
        {tabRect.ready && (
          <motion.div
            aria-hidden="true"
            initial={false}
            animate={{
              x: tabRect.left,
              y: tabRect.top - 4,
              width: tabRect.width,
              height: tabRect.height,
            }}
            transition={
              tabAnimate
                ? { type: 'spring', stiffness: 400, damping: 32, mass: 0.8 }
                : { duration: 0 }
            }
            className="glass-active-pill pointer-events-none absolute top-1 left-0 rounded-lg"
          />
        )}
        {(
          [
            ['profiles', tr('画质配置', 'Quality Profiles')],
            ['metadata', tr('影视元数据', 'Metadata')],
            ['ai', tr('AI 智能扫描', 'AI Scanner')],
            ['indexers', tr('索引器', 'Indexers')],
            ['clients', tr('下载客户端', 'Download Clients')],
            ['naming', tr('媒体命名与存储', 'Naming & Storage')],
            ['system', tr('系统巡检与任务', 'System & Tasks')],
          ] as const
        ).map(([id, label]) => {
          const active = tab === id;
          return (
            <button
              key={id}
              data-indicator-key={id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => handleSelectTab(id)}
              className={`relative z-10 px-3.5 py-1.5 text-xs font-medium rounded-lg transition-colors whitespace-nowrap ${
                active
                  ? 'text-slate-900 font-semibold'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              {label}
            </button>
          );
        })}
      </div>

      <div className="overflow-x-clip">
        <motion.div
          key={tab}
          initial={hasSwitched ? { x: tabDirection * 72 } : false}
          animate={{ x: 0 }}
          transition={{ type: 'spring', stiffness: 360, damping: 34, mass: 0.85 }}
        >
          {tab === 'profiles' && (
            <QualityProfilesTab
              qualityProfiles={qualityProfiles}
              isAdmin={isAdmin}
              onSaveProfile={onSaveProfile}
              onDeleteProfile={onDeleteProfile}
              onNotify={onNotify}
            />
          )}

          {tab === 'indexers' && (
            <IndexersTab
              indexers={indexers}
              downloadClients={downloadClients}
              isAdmin={isAdmin}
              canEdit={canEdit}
              onOpenCreate={() => {
                setEditingIndexer(null);
                setIndexerModalOpen(true);
              }}
              onOpenEdit={(idx) => {
                setEditingIndexer(idx);
                setIndexerModalOpen(true);
              }}
              onOpenPublicPresets={() => setPublicPresetsModalOpen(true)}
              onPreview={setPreviewingIndexer}
              onSaveIndexer={onSaveIndexer}
              onDeleteIndexer={onDeleteIndexer}
              onTestIndexer={onTestIndexer}
              onBootstrapUpdated={onBootstrapUpdated}
              onNotify={onNotify}
            />
          )}

          {tab === 'clients' && (
            <DownloadClientsTab
              downloadClients={downloadClients}
              isAdmin={isAdmin}
              canEdit={canEdit}
              onOpenCreate={() => {
                setEditingClient(null);
                setClientModalOpen(true);
              }}
              onOpenEdit={(cli) => {
                setEditingClient(cli);
                setClientModalOpen(true);
              }}
              onSaveClient={onSaveClient}
              onDeleteClient={onDeleteClient}
              onTestClient={onTestClient}
            />
          )}

          {tab === 'naming' && (
            <NamingAndStorageTab
              naming={naming}
              rootFolders={rootFolders}
              isAdmin={isAdmin}
              canEdit={canEdit}
              onSaveNaming={onSaveNaming}
              onOpenAddRootFolder={onOpenAddRootFolder}
              onOpenFileManager={onOpenFileManager}
              onDeleteRootFolder={onDeleteRootFolder}
              onOpenGlobalRenamePreview={onOpenGlobalRenamePreview}
              onOpenFolderCleanup={onOpenFolderCleanup}
              onOpenAIScan={onOpenAIScan}
            />
          )}

          {tab === 'system' && (
            <SystemMaintenanceTab
              automation={automation}
              rssSync={rssSync}
              systemStatus={systemStatus}
              isAdmin={isAdmin}
              canEdit={canEdit}
              onSaveAutomation={onSaveAutomation}
              onRunTask={onRunTask}
              onNavigateActivity={onNavigateActivity}
              onSelectTab={handleSelectTab}
              onExportBackup={onExportBackup}
              onImportBackup={onImportBackup}
              onBootstrapUpdated={onBootstrapUpdated}
              onNotify={onNotify}
            />
          )}

          {/* Tab: TMDB & Douban Metadata */}
          {tab === 'metadata' && onSaveMetadata && onTestMetadata && (
            <MetadataSettingsPanel
              metadata={metadata}
              initialCacheStats={systemStatus.metadataCache}
              isAdmin={isAdmin}
              canEdit={canEdit}
              onSave={onSaveMetadata}
              onTest={onTestMetadata}
              onBootstrapUpdated={onBootstrapUpdated}
              onNotify={onNotify}
            />
          )}

          {/* Tab: AI Media Scanner & Recognition */}
          {tab === 'ai' && onSaveAI && onTestAI && (
            <AISettingsPanel
              ai={ai}
              isAdmin={isAdmin}
              canEdit={canEdit}
              onSave={onSaveAI}
              onTest={onTestAI}
              onOpenAIScan={onOpenAIScan ? () => onOpenAIScan() : undefined}
            />
          )}
        </motion.div>
      </div>

      <AnimatePresence>
        {indexerModalOpen && (
          <IndexerModal
            key={editingIndexer?.id ?? 'new-indexer'}
            initialIndexer={editingIndexer}
            downloadClients={downloadClients}
            onClose={() => {
              setIndexerModalOpen(false);
              setEditingIndexer(null);
            }}
            onSave={onSaveIndexer}
          />
        )}
      </AnimatePresence>

      <AnimatePresence>
        {publicPresetsModalOpen && (
          <PublicIndexerPresetsModal
            key="public-indexer-presets-modal"
            existingIndexers={indexers}
            defaultHttpProxy={metadata?.httpProxy || ai?.httpProxy}
            onClose={() => setPublicPresetsModalOpen(false)}
            onBootstrapUpdated={onBootstrapUpdated}
            onNotify={onNotify}
          />
        )}
      </AnimatePresence>

      <AnimatePresence>
        {previewingIndexer && (
          <IndexerLivePreviewModal
            key={`preview-${previewingIndexer.id}`}
            indexer={previewingIndexer}
            onClose={() => setPreviewingIndexer(null)}
            onBootstrapUpdated={onBootstrapUpdated}
            onNotify={onNotify}
          />
        )}
      </AnimatePresence>

      <AnimatePresence>
        {clientModalOpen && (
          <DownloadClientModal
            key={editingClient?.id ?? 'new-download-client'}
            initialClient={editingClient}
            existingCount={downloadClients.length}
            onClose={() => {
              setClientModalOpen(false);
              setEditingClient(null);
            }}
            onSave={onSaveClient}
          />
        )}
      </AnimatePresence>
    </div>
  );
}
