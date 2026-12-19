import type {
  BootstrapPayload,
  SetupOwnerPayload,
  TOTPSetupPayload,
  UserProfile,
  UserRole,
} from '@/types';
import { request } from './http';

export const authApi = {
  getAuthStatus: () =>
    request<{ initialized: boolean; user?: UserProfile }>('/api/v3/auth/status'),

  setupOwner: (payload: SetupOwnerPayload & { rememberMe: boolean }) =>
    request<{ ok: boolean; user: UserProfile; token: string }>(
      '/api/v3/auth/setup',
      { method: 'POST', body: JSON.stringify(payload) }
    ),

  login: (payload: {
    identifier: string;
    password: string;
    totpCode?: string;
    rememberMe: boolean;
  }) =>
    request<{ ok: boolean; user: UserProfile; token: string }>(
      '/api/v3/auth/login',
      { method: 'POST', body: JSON.stringify(payload) }
    ),

  logout: () =>
    request<{ ok: boolean }>('/api/v3/auth/logout', { method: 'POST' }),

  updateProfile: (updates: Partial<UserProfile>) =>
    request<{ ok: boolean; user: UserProfile }>('/api/v3/auth/profile', {
      method: 'PATCH',
      body: JSON.stringify(updates),
    }),

  changePassword: (payload: {
    currentPassword: string;
    newPassword: string;
    confirmPassword: string;
  }) =>
    request<{ ok: boolean }>('/api/v3/auth/password', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  beginTotpSetup: () =>
    request<{ ok: boolean; setup: TOTPSetupPayload }>(
      '/api/v3/auth/totp/setup',
      { method: 'POST' }
    ),

  verifyTotp: (code: string) =>
    request<{ ok: boolean; user: UserProfile }>('/api/v3/auth/totp/verify', {
      method: 'POST',
      body: JSON.stringify({ code }),
    }),

  disableTotp: (payload: { password?: string; code?: string }) =>
    request<{ ok: boolean; user: UserProfile }>('/api/v3/auth/totp/disable', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  rotateApiKey: () =>
    request<{ ok: boolean; user: UserProfile }>('/api/v3/auth/apikey/rotate', {
      method: 'POST',
    }),

  revokeSession: (sessionId: string) =>
    request<{ ok: boolean; user: UserProfile }>(
      `/api/v3/auth/sessions/${encodeURIComponent(sessionId)}`,
      { method: 'DELETE' }
    ),

  resetInstance: () =>
    request<{ ok: boolean }>('/api/v3/auth/reset-instance', { method: 'POST' }),

  listMembers: () =>
    request<{ ok: boolean; members: UserProfile[] }>('/api/v3/members'),

  createMember: (payload: {
    username: string;
    displayName: string;
    email: string;
    password: string;
    role: UserRole;
  }) =>
    request<{ ok: boolean; member: UserProfile; members: UserProfile[] }>(
      '/api/v3/members',
      { method: 'POST', body: JSON.stringify(payload) }
    ),

  updateMember: (
    id: string,
    payload: {
      role?: UserRole;
      displayName?: string;
      email?: string;
    }
  ) =>
    request<{
      ok: boolean;
      member: UserProfile;
      members: UserProfile[];
      currentUser?: UserProfile;
    }>(`/api/v3/members/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  resetMemberPassword: (
    id: string,
    payload: {
      newPassword: string;
      confirmPassword: string;
      revokeSessions?: boolean;
      resetTotp?: boolean;
    }
  ) =>
    request<{
      ok: boolean;
      member: UserProfile;
      members: UserProfile[];
      currentUser?: UserProfile;
    }>(`/api/v3/members/${encodeURIComponent(id)}/password`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  deleteMember: (id: string) =>
    request<{ ok: boolean; members: UserProfile[] }>(
      `/api/v3/members/${encodeURIComponent(id)}`,
      { method: 'DELETE' }
    ),

};
