import { api } from '../api';
import type {
  AuditLog,
  BotCard,
  BotCardPrivateModal,
  BotCommandDef,
  BotDeliveryLog,
  FileRecord,
  Group,
  GroupAnnouncement,
  GroupBot,
  GroupJoinRequest,
  GroupLLMBot,
  GroupLLMBotTestResult,
  GroupMember,
  GroupModuleItem,
  Message,
  PublicUser,
} from '../types';

export const groupService = {
  list: () => api<{ groups: Group[] }>('/api/groups'),

  getDetail: (groupId: number) => api<{ group: Group }>(`/api/groups/${groupId}`),

  create: (name: string, description: string) =>
    api<{ group: Group }>('/api/groups', {
      method: 'POST',
      body: JSON.stringify({ name, description }),
    }),

  join: (payload: { invite_code?: string; group_no?: string; reason?: string }) =>
    api<{ status: string; group?: Group }>('/api/groups/join', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  update: (groupId: number, patch: Record<string, unknown>) =>
    api<{ group: Group }>(`/api/groups/${groupId}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  leave: (groupId: number) => api(`/api/groups/${groupId}/leave`, { method: 'POST' }),

  dissolve: (groupId: number) => api(`/api/groups/${groupId}`, { method: 'DELETE' }),

  clearMessages: (groupId: number) =>
    api<{ deleted: number }>(`/api/groups/${groupId}/messages`, { method: 'DELETE' }),

  resetInviteCode: (groupId: number) =>
    api<{ invite_code: string }>(`/api/groups/${groupId}/invite/reset`, { method: 'POST' }),

  transferOwner: (groupId: number, toUserId: number) =>
    api(`/api/groups/${groupId}/transfer`, {
      method: 'POST',
      body: JSON.stringify({ to_user_id: toUserId }),
    }),

  // Members & requests & bans & audit
  listMembers: (groupId: number) =>
    api<{ members: GroupMember[] }>(`/api/groups/${groupId}/members`),

  addMember: (groupId: number, userId: number) =>
    api(`/api/groups/${groupId}/members`, {
      method: 'POST',
      body: JSON.stringify({ user_id: userId }),
    }),

  updateMember: (groupId: number, userId: number, patch: Record<string, unknown>) =>
    api(`/api/groups/${groupId}/members/${userId}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  unmuteAll: (groupId: number) =>
    api(`/api/groups/${groupId}/unmute-all`, { method: 'POST' }),

  kickMember: (groupId: number, userId: number, ban = false) =>
    api(`/api/groups/${groupId}/members/${userId}${ban ? '?ban=1' : ''}`, { method: 'DELETE' }),

  listJoinRequests: (groupId: number) =>
    api<{ requests: GroupJoinRequest[] }>(`/api/groups/${groupId}/requests`),

  listMyPendingRequests: () =>
    api<{ requests: GroupJoinRequest[] }>('/api/groups/requests/pending'),

  handleJoinRequest: (groupId: number, reqId: number, accept: boolean) =>
    api(`/api/groups/${groupId}/requests/${reqId}/handle`, {
      method: 'POST',
      body: JSON.stringify({ accept }),
    }),

  listBans: (groupId: number) => api<{ bans: PublicUser[] }>(`/api/groups/${groupId}/bans`),

  unbanMember: (groupId: number, userId: number) =>
    api(`/api/groups/${groupId}/bans/${userId}`, { method: 'DELETE' }),

  listAuditLogs: (groupId: number) =>
    api<{ logs: AuditLog[] }>(`/api/groups/${groupId}/audit`),

  // Group multi-announcements
  listAnnouncements: (groupId: number) =>
    api<{ announcements: GroupAnnouncement[] }>(`/api/groups/${groupId}/announcements`),

  createAnnouncement: (
    groupId: number,
    payload: { title?: string; content: string; pinned?: boolean },
  ) =>
    api<{ announcement: GroupAnnouncement; group?: Group }>(`/api/groups/${groupId}/announcements`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateAnnouncement: (
    groupId: number,
    annId: number,
    patch: { title?: string; content?: string; pinned?: boolean },
  ) =>
    api<{ announcement: GroupAnnouncement; group?: Group }>(
      `/api/groups/${groupId}/announcements/${annId}`,
      {
        method: 'PATCH',
        body: JSON.stringify(patch),
      },
    ),

  deleteAnnouncement: (groupId: number, annId: number) =>
    api<{ ok: boolean; group?: Group }>(`/api/groups/${groupId}/announcements/${annId}`, {
      method: 'DELETE',
    }),

  // Group files
  listFiles: (groupId: number) =>
    api<{ files: FileRecord[]; usage_bytes: number; quota_bytes: number; ttl_days: number }>(
      `/api/groups/${groupId}/files`,
    ),

  moveFileFolder: (fileId: string, folder: string) =>
    api(`/api/files/${fileId}/folder`, {
      method: 'PATCH',
      body: JSON.stringify({ folder }),
    }),

  pinFile: (fileId: string, pinned: boolean) =>
    api(`/api/files/${fileId}/pin`, {
      method: 'PATCH',
      body: JSON.stringify({ pinned }),
    }),

  deleteFile: (fileId: string) => api(`/api/files/${fileId}`, { method: 'DELETE' }),

  // Group bots & interactive card actions
  listBots: (groupId: number) => api<{ bots: GroupBot[] }>(`/api/groups/${groupId}/bots`),

  createBot: (
    groupId: number,
    payload: {
      name: string;
      description?: string;
      avatar_url?: string;
      webhook_url: string;
      trigger_mode: 'mention_or_slash' | 'slash_only' | 'all';
      permissions: string[];
      events?: string[];
      commands?: BotCommandDef[];
      rate_limit_per_min?: number;
    },
  ) =>
    api<{ bot: GroupBot; token: string; secret: string }>(`/api/groups/${groupId}/bots`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  rotateBotToken: (groupId: number, botId: number) =>
    api<{ token: string }>(`/api/groups/${groupId}/bots/${botId}/rotate`, { method: 'POST' }),

  rotateBotSecret: (groupId: number, botId: number) =>
    api<{ secret: string }>(`/api/groups/${groupId}/bots/${botId}/rotate-secret`, { method: 'POST' }),

  testBotWebhook: (groupId: number, botId: number) =>
    api<{
      delivery: {
        delivery_id: string;
        event: string;
        status_code: number;
        latency_ms: number;
        success: boolean;
        error_msg: string;
      };
    }>(`/api/groups/${groupId}/bots/${botId}/test-webhook`, { method: 'POST' }),

  listBotDeliveries: (groupId: number, botId: number) =>
    api<{ deliveries: BotDeliveryLog[] }>(`/api/groups/${groupId}/bots/${botId}/deliveries`),

  sendBotTestCard: (groupId: number, botId: number) =>
    api<{ message: Message; card: BotCard }>(`/api/groups/${groupId}/bots/${botId}/send-test-card`, {
      method: 'POST',
    }),

  updateBot: (groupId: number, botId: number, patch: Record<string, unknown>) =>
    api<{ bot: GroupBot }>(`/api/groups/${groupId}/bots/${botId}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  deleteBot: (groupId: number, botId: number) =>
    api(`/api/groups/${groupId}/bots/${botId}`, { method: 'DELETE' }),

  // Group Owner LLM Chat Bots
  listLLMBots: (groupId: number) =>
    api<{ llm_bots: GroupLLMBot[]; is_owner: boolean }>(`/api/groups/${groupId}/llm-bots`),

  createLLMBot: (groupId: number, payload: Record<string, unknown>) =>
    api<{ llm_bot: GroupLLMBot }>(`/api/groups/${groupId}/llm-bots`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateLLMBot: (groupId: number, botId: number, patch: Record<string, unknown>) =>
    api<{ llm_bot: GroupLLMBot }>(`/api/groups/${groupId}/llm-bots/${botId}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  deleteLLMBot: (groupId: number, botId: number, unbindOnly = false) =>
    api<{ ok: boolean }>(`/api/groups/${groupId}/llm-bots/${botId}${unbindOnly ? '?unbind_only=1' : ''}`, {
      method: 'DELETE',
    }),

  testLLMBot: (groupId: number, payload: Record<string, unknown>) =>
    api<GroupLLMBotTestResult>(`/api/groups/${groupId}/llm-bots/test`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  triggerCardAction: (
    groupId: number,
    messageId: number,
    actionId: string,
    inputs: Record<string, string>,
  ) =>
    api<{ ok: boolean; toast?: string; card?: BotCard; private_modal?: BotCardPrivateModal }>(
      `/api/groups/${groupId}/messages/${messageId}/card-action`,
      {
        method: 'POST',
        body: JSON.stringify({ action_id: actionId, inputs }),
      },
    ),

  // Group extensible modules
  listModules: (groupId: number) =>
    api<{ modules: GroupModuleItem[] }>(`/api/groups/${groupId}/modules`),

  addModule: (groupId: number, moduleKey: string, config: Record<string, unknown>) =>
    api(`/api/groups/${groupId}/modules`, {
      method: 'POST',
      body: JSON.stringify({ module_key: moduleKey, config }),
    }),

  updateModule: (
    groupId: number,
    moduleKey: string,
    patch: { enabled?: boolean; config?: Record<string, unknown> },
  ) =>
    api(`/api/groups/${groupId}/modules/${encodeURIComponent(moduleKey)}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  deleteModule: (groupId: number, moduleKey: string) =>
    api(`/api/groups/${groupId}/modules/${encodeURIComponent(moduleKey)}`, { method: 'DELETE' }),

  pushLatestModule: (groupId: number, moduleKey: string) =>
    api(`/api/groups/${groupId}/modules/${encodeURIComponent(moduleKey)}/push-latest`, {
      method: 'POST',
    }),
};
