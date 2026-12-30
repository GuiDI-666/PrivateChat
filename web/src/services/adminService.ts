import { api, buildAPIURL, getToken } from '../api';
import type {
  AdminUserView,
  AppRelease,
  InviteCode,
  ServerSettings,
  SystemStatus,
} from '../types';

export const adminService = {
  buildAPIURL,

  getSystemStatus: () => api<SystemStatus>('/api/system/status'),

  getServerSettings: () => api<{ settings: ServerSettings }>('/api/admin/settings'),

  updateServerSettings: (patch: Partial<ServerSettings>) =>
    api<{ settings: ServerSettings }>('/api/admin/settings', {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  triggerManualCleanup: () =>
    api<{
      result: { deleted_messages: number; deleted_files: number; freed_bytes: number };
      releases_cleaned?: { deleted_releases: number; deleted_orphans: number; deleted_temps: number };
    }>('/api/admin/cleanup', { method: 'POST' }),

  // Invites
  listInvites: () => api<{ invites: InviteCode[] }>('/api/admin/invites'),

  createInvite: (payload: { max_uses: number; expires_days: number; note: string }) =>
    api<{ invite: InviteCode }>('/api/admin/invites', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  deleteInvite: (code: string) =>
    api(`/api/admin/invites/${encodeURIComponent(code)}`, { method: 'DELETE' }),

  // Releases
  listReleases: (platform = 'windows-x64') =>
    api<{ releases: AppRelease[] }>(`/api/app/releases?platform=${encodeURIComponent(platform)}`),

  publishRelease: (params: {
    version: string;
    title: string;
    notes: string;
    platform?: string;
    mandatory: boolean;
    file: File;
    onProgress?: (pct: number) => void;
  }): Promise<{ release: AppRelease; pushed?: number }> => {
    const fd = new FormData();
    fd.append('version', params.version);
    fd.append('title', params.title);
    fd.append('notes', params.notes);
    fd.append('platform', params.platform || 'windows-x64');
    fd.append('mandatory', params.mandatory ? 'true' : 'false');
    fd.append('installer', params.file, params.file.name);
    const tok = getToken();
    return new Promise((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open('POST', buildAPIURL('/api/admin/releases'), true);
      if (tok) xhr.setRequestHeader('Authorization', `Bearer ${tok}`);
      xhr.upload.onprogress = (ev) => {
        if (ev.lengthComputable && ev.total > 0) {
          params.onProgress?.(Math.min(99, Math.round((ev.loaded / ev.total) * 100)));
        }
      };
      xhr.onerror = () => reject(new Error('网络错误，安装包上传失败'));
      xhr.onload = () => {
        let parsed: any = null;
        try {
          parsed = xhr.responseText ? JSON.parse(xhr.responseText) : null;
        } catch {
          parsed = null;
        }
        if (xhr.status >= 200 && xhr.status < 300 && parsed) {
          params.onProgress?.(100);
          resolve(parsed);
        } else {
          reject(new Error(parsed?.message || `发布失败 (${xhr.status})`));
        }
      };
      xhr.send(fd);
    });
  },

  deleteRelease: (id: number) => api(`/api/admin/releases/${id}`, { method: 'DELETE' }),

  // Users
  listUsers: () => api<{ users: AdminUserView[] }>('/api/admin/users'),

  createUser: (payload: {
    account: string;
    nickname: string;
    password?: string;
    role: 'user' | 'superadmin';
    must_change_password?: boolean;
  }) =>
    api<{ user: AdminUserView; temp_password: string; recovery_key: string }>('/api/admin/users', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  resetUserPassword: (userId: number, mustChangePassword = true) =>
    api<{ temp_password: string }>(`/api/admin/users/${userId}/reset-password`, {
      method: 'POST',
      body: JSON.stringify({ must_change_password: mustChangePassword }),
    }),

  updateUser: (userId: number, patch: { role?: 'user' | 'superadmin'; is_banned?: boolean }) =>
    api(`/api/admin/users/${userId}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  kickUser: (userId: number) => api(`/api/admin/users/${userId}/kick`, { method: 'POST' }),

  transferServerOwner: (toUserId: number) =>
    api('/api/admin/owner/transfer', {
      method: 'POST',
      body: JSON.stringify({ to_user_id: toUserId }),
    }),

  deleteUser: (userId: number) => api(`/api/admin/users/${userId}`, { method: 'DELETE' }),
};
