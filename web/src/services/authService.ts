import {
  api,
  clearToken,
  getDefaultDesktopServer,
  getServerBase,
  getToken,
  isCustomServerAllowed,
  resetServerBase,
  setServerBase,
  setToken,
  setUnauthorizedHandler,
} from '../api';
import { isTauri, startLocalServer } from '../desktop';
import type {
  AppRelease,
  AppUpdateInfo,
  BootstrapInfo,
  DeviceSession,
  PublicUser,
  User,
  UserProfileDetail,
} from '../types';

export const authService = {
  getToken,
  setToken,
  clearToken,
  setUnauthorizedHandler,
  getServerBase,
  setServerBase,
  resetServerBase,
  getDefaultDesktopServer,
  isCustomServerAllowed,
  startLocalServer,
  isDesktop: isTauri,

  bootstrap: () => api<BootstrapInfo>('/api/auth/bootstrap'),

  login: (payload: { account: string; password: string; device_name?: string }) =>
    api<{
      token: string;
      user: User;
      server_instance_id?: string;
      kicked_previous?: boolean;
      recovery_key?: string;
    }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  register: (payload: {
    account: string;
    password: string;
    nickname?: string;
    invite_code?: string;
    recovery_key?: string;
    device_name?: string;
  }) =>
    api<{
      token: string;
      user: User;
      recovery_key?: string;
      server_instance_id?: string;
      kicked_previous?: boolean;
    }>('/api/auth/register', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  resetPassword: (payload: { account: string; recovery_key: string; new_password: string }) =>
    api<{ ok: boolean; new_recovery_key: string }>('/api/auth/reset-password', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  logout: () => api('/api/auth/logout', { method: 'POST' }),

  me: () => api<{ user: User; server_instance_id?: string }>('/api/auth/me'),

  updateMe: (
    patch: Partial<Pick<User, 'nickname' | 'signature' | 'avatar_url' | 'status_pref' | 'settings_json'>>,
  ) =>
    api<{ user: User }>('/api/users/me', {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  changePassword: (oldPassword: string, newPassword: string) =>
    api<{ user: User }>('/api/auth/change-password', {
      method: 'POST',
      body: JSON.stringify({ old_password: oldPassword, new_password: newPassword }),
    }),

  resetRecoveryKey: (password: string) =>
    api<{ recovery_key: string }>('/api/auth/recovery-key/reset', {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),

  deleteSelfAccount: (password: string) =>
    api('/api/auth/delete-account', {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),

  listSessions: () => api<{ sessions: DeviceSession[] }>('/api/auth/sessions'),

  revokeSession: (id: string) =>
    api(`/api/auth/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  revokeOtherSessions: () =>
    api<{ revoked: number }>('/api/auth/sessions/revoke-others', { method: 'POST' }),

  searchUsers: (q: string) =>
    api<{ users: PublicUser[] }>(`/api/users/search?q=${encodeURIComponent(q)}`),

  getUserProfile: (userId: number) =>
    api<UserProfileDetail>(`/api/users/${userId}`),

  checkUpdate: (currentVersion: string, platform = 'windows-x64') =>
    api<AppUpdateInfo>(
      `/api/app/update?current=${encodeURIComponent(currentVersion)}&platform=${encodeURIComponent(platform)}`,
    ),

  listReleases: (platform = 'windows-x64') =>
    api<{ releases: AppRelease[] }>(`/api/app/releases?platform=${encodeURIComponent(platform)}`),
};
