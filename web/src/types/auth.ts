export type UserRole = 'admin' | 'curator' | 'viewer';
export type DigestFrequency = 'realtime' | 'daily' | 'weekly';

export const ROLE_LABELS: Record<UserRole, string> = {
  admin: '系统管理员',
  curator: '媒体库策展',
  viewer: '只读成员',
};

export interface NotificationPrefs {
  onGrab: boolean;
  onImport: boolean;
  onUpgrade: boolean;
  onHealthIssue: boolean;
  digestFrequency: DigestFrequency;
  webhookUrl?: string;
  pendingDigestCount?: number;
  lastDigestSentAt?: string;
  lastWebhookSentAt?: string;
  lastWebhookStatus?: 'ok' | 'error' | string;
  lastWebhookDetail?: string;
}

export interface WebhookTestOutcome {
  attempted: boolean;
  ok: boolean;
  provider?: string;
  statusCode?: number;
  latencyMs?: number;
  detail: string;
}

export interface DigestFlushOutcome {
  flushedAccounts: number;
  bufferedEventsCount: number;
  frequency: DigestFrequency;
  summaryTitle: string;
  summaryMessage: string;
  webhook: WebhookTestOutcome;
}

export interface UserSessionDevice {
  id: string;
  device: string;
  client: string;
  location: string;
  ip: string;
  createdAt?: string;
  lastActive: string;
  current: boolean;
}

export type ThemeMode = 'light' | 'dark' | 'system';
export type AccentTheme =
  | 'sky'
  | 'indigo'
  | 'violet'
  | 'emerald'
  | 'amber'
  | 'rose';

export interface UserProfile {
  id: string;
  username: string;
  displayName: string;
  email: string;
  role: UserRole;
  bio: string;
  timezone: string;
  language: string;
  themeMode?: ThemeMode;
  accentTheme?: AccentTheme;
  defaultQualityProfileId: string;
  avatarInitials: string;
  avatarHue: string;
  createdAt: string;
  lastLoginAt: string;
  twoFactorEnabled: boolean;
  apiKey: string;
  apiKeyCreatedAt: string;
  notifications: NotificationPrefs;
  sessions: UserSessionDevice[];
}


export interface SetupOwnerPayload {
  username: string;
  displayName: string;
  email: string;
  password: string;
  confirmPassword: string;
}

export interface TOTPSetupPayload {
  secret: string;
  otpAuthUri: string;
  sampleCode: string;
}

