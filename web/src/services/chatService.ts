import { api, authFileURL, buildAPIURL, buildWSURL, uploadFile } from '../api';
import { installDesktopExternalLinkHandler, openExternalURL } from '../desktop';
import type {
  ConversationSummary,
  FriendEntry,
  FriendRequest,
  Message,
  VoicePeer,
} from '../types';

export const chatService = {
  authFileURL,
  buildAPIURL,
  buildWSURL,
  uploadFile,
  openExternalURL,
  installDesktopExternalLinkHandler,

  listConversations: () => api<{ conversations: ConversationSummary[] }>('/api/conversations'),

  updateConversationMeta: (payload: {
    target_type: 'dm' | 'group';
    target_id: number;
    pinned?: boolean;
    muted?: boolean;
  }) =>
    api('/api/conversations/meta', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listMessages: (targetType: 'dm' | 'group', targetId: number, limit = 50, beforeId = 0) => {
    const q = `/api/messages?target_type=${targetType}&target_id=${targetId}&limit=${limit}${beforeId ? `&before_id=${beforeId}` : ''}`;
    return api<{ messages: Message[] }>(q);
  },

  searchMessages: (targetType: 'dm' | 'group', targetId: number, q: string) =>
    api<{ messages: Message[] }>(
      `/api/messages/search?target_type=${targetType}&target_id=${targetId}&q=${encodeURIComponent(q)}`,
    ),

  markRead: (targetType: 'dm' | 'group', targetId: number, lastReadMsgId: number) =>
    api('/api/messages/read', {
      method: 'POST',
      body: JSON.stringify({
        target_type: targetType,
        target_id: targetId,
        last_read_msg_id: lastReadMsgId,
      }),
    }),

  // Friends
  listFriends: () => api<{ friends: FriendEntry[] }>('/api/friends'),

  listFriendRequests: () => api<{ requests: FriendRequest[] }>('/api/friends/requests'),

  sendFriendRequest: (toUserId: number, greeting = '') =>
    api('/api/friends/requests', {
      method: 'POST',
      body: JSON.stringify({ to_user_id: toUserId, greeting }),
    }),

  respondFriendRequest: (requestId: number, accept: boolean) =>
    api(`/api/friends/requests/${requestId}/handle`, {
      method: 'POST',
      body: JSON.stringify({ accept }),
    }),

  updateFriend: (
    friendUserId: number,
    patch: { remark?: string; group_name?: string; is_blocked?: boolean },
  ) =>
    api(`/api/friends/${friendUserId}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  deleteFriend: (friendUserId: number) =>
    api(`/api/friends/${friendUserId}`, { method: 'DELETE' }),

  // RTC
  listVoiceRooms: () => api<{ rooms: Record<string, VoicePeer[]> }>('/api/rtc/rooms'),

  getRTCConfig: () => api<{ mode: 'sfu' | 'mesh'; ice_servers: RTCIceServer[] }>('/api/rtc/config'),

  // Safe authenticated text/blob helpers (keeps raw fetch out of UI components)
  fetchDataUrlAsBlob: async (dataUrl: string): Promise<Blob> => {
    const res = await fetch(dataUrl);
    return res.blob();
  },

  fetchTextFilePreview: async (fileUrl: string, maxChars = 60000): Promise<string> => {
    const res = await fetch(authFileURL(fileUrl, false, true));
    if (!res.ok) {
      let errMsg = `预览加载失败 (${res.status})`;
      try {
        const j = await res.json();
        if (j?.message) errMsg = j.message;
      } catch {
        // ignore
      }
      return errMsg;
    }
    return (await res.text()).slice(0, maxChars);
  },
};
