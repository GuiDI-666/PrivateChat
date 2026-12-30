import { api, buildAPIURL, getServerBase } from '../api';
import {
  buildBotCodeSnippet,
  buildSafeAuthFileURL,
  clearPrefixedStorageKeys,
  encodeBotKVKey,
} from '../utils';
import type {
  BotCard,
  BotCommandDef,
  BotConsoleOverview,
  BotConsoleSessionInfo,
  BotDeliveryLog,
  BotKVItem,
  FileRecord,
  GroupBot,
  GroupMember,
  GroupPointsOverview,
  Message,
} from '../types';

const CONSOLE_SESSION_KEY = 'pc_bot_console_session_token';
const BOT_TOKEN_SESSION_PREFIX = 'pc_bot_console_tok_';

let consoleUnauthorizedHandler: (() => void) | null = null;

export interface BotOpenAPIResponse {
  status: number;
  ok: boolean;
  latencyMs: number;
  data: unknown;
  rawText: string;
}

function getConsoleToken(): string {
  try {
    return sessionStorage.getItem(CONSOLE_SESSION_KEY) || '';
  } catch {
    return '';
  }
}

function clearAllSessionBotTokens() {
  try {
    clearPrefixedStorageKeys(sessionStorage, BOT_TOKEN_SESSION_PREFIX);
  } catch {
    // ignore storage errors
  }
}

function setConsoleToken(token: string) {
  try {
    if (token.trim()) sessionStorage.setItem(CONSOLE_SESSION_KEY, token.trim());
    else {
      sessionStorage.removeItem(CONSOLE_SESSION_KEY);
      clearAllSessionBotTokens();
    }
  } catch {
    // ignore storage errors
  }
}

async function consoleApi<T = unknown>(path: string, options: RequestInit = {}): Promise<T> {
  const headers = new Headers(options.headers || {});
  const tok = getConsoleToken();
  if (tok && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${tok}`);
  }
  if (options.body && !(options.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const resp = await fetch(buildAPIURL(path), {
    ...options,
    headers,
    credentials: 'omit',
  });
  const text = await resp.text();
  let data: any = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = null;
  }
  if (!resp.ok) {
    if (resp.status === 401 && path !== '/api/bot-console/auth' && consoleUnauthorizedHandler) {
      setConsoleToken('');
      consoleUnauthorizedHandler();
    }
    throw new Error(data?.message || `请求失败 (${resp.status})`);
  }
  return data as T;
}

export const botConsoleService = {
  // Public info & pure key-only console session lifecycle
  getInfo: () =>
    consoleApi<{ server_name: string; version: string; enable_bot_console: boolean }>(
      '/api/bot-console/info',
    ),

  getConsoleToken,
  clearConsoleToken: () => setConsoleToken(''),
  clearAllSessionBotTokens,
  authConsoleFileURL: (url: string) => buildSafeAuthFileURL(url, getServerBase(), getConsoleToken()),
  setUnauthorizedHandler: (fn: (() => void) | null) => {
    consoleUnauthorizedHandler = fn;
  },

  loginWithKey: async (key: string) => {
    const trimmed = key.trim();
    const res = await consoleApi<BotConsoleSessionInfo & { console_token: string }>(
      '/api/bot-console/auth',
      {
        method: 'POST',
        body: JSON.stringify({ key: trimmed }),
      },
    );
    setConsoleToken(res.console_token);
    // If signed in directly with an external Bot API Token, prefill API Explorer for this tab
    if (res.scope === 'bot' && res.bot_id) {
      botConsoleService.setSessionBotToken(res.bot_id, trimmed);
    }
    return res;
  },

  logout: async () => {
    try {
      await consoleApi('/api/bot-console/logout', { method: 'POST' });
    } catch {
      // ignore network error on logout
    } finally {
      setConsoleToken('');
    }
  },

  // In-app (chat session authenticated) admin key generation
  getMyAdminKeyMeta: () =>
    api<{ has_key: boolean; created_at: number; last_used_at: number }>('/api/bot-console/key'),

  rotateMyAdminKey: () =>
    api<{ key: string; created_at: number }>('/api/bot-console/key/rotate', {
      method: 'POST',
    }),

  // Scoped Bot Console Management Endpoints (authenticated strictly by console_token)
  getOverview: () => consoleApi<BotConsoleOverview>('/api/bot-console/overview'),

  listMembers: (groupId: number) =>
    consoleApi<{ members: GroupMember[] }>(`/api/bot-console/groups/${groupId}/members`),

  uploadBotAvatar: (groupId: number, file: File) => {
    const fd = new FormData();
    fd.append('file', file, file.name);
    return consoleApi<FileRecord>(`/api/bot-console/groups/${groupId}/avatar`, {
      method: 'POST',
      body: fd,
    });
  },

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
    consoleApi<{ bot: GroupBot; token: string; secret: string }>(
      `/api/bot-console/groups/${groupId}/bots`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    ),

  updateBot: (
    groupId: number,
    botId: number,
    payload: {
      name?: string;
      description?: string;
      avatar_url?: string;
      webhook_url?: string;
      trigger_mode?: 'mention_or_slash' | 'slash_only' | 'all';
      enabled?: boolean;
      permissions?: string[];
      events?: string[];
      commands?: BotCommandDef[];
      rate_limit_per_min?: number;
    },
  ) =>
    consoleApi<{ bot: GroupBot }>(`/api/bot-console/groups/${groupId}/bots/${botId}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteBot: (groupId: number, botId: number) =>
    consoleApi<{ ok: boolean }>(`/api/bot-console/groups/${groupId}/bots/${botId}`, {
      method: 'DELETE',
    }),

  rotateBotToken: (groupId: number, botId: number) =>
    consoleApi<{ token: string }>(`/api/bot-console/groups/${groupId}/bots/${botId}/rotate`, {
      method: 'POST',
    }),

  rotateBotSecret: (groupId: number, botId: number) =>
    consoleApi<{ secret: string }>(
      `/api/bot-console/groups/${groupId}/bots/${botId}/rotate-secret`,
      { method: 'POST' },
    ),

  testBotWebhook: (groupId: number, botId: number) =>
    consoleApi<{
      delivery: {
        delivery_id: string;
        status_code: number;
        latency_ms: number;
        success: boolean;
        error_msg: string;
      };
      response_preview?: string;
    }>(`/api/bot-console/groups/${groupId}/bots/${botId}/test-webhook`, {
      method: 'POST',
    }),

  listBotDeliveries: (groupId: number, botId: number, limit = 50) =>
    consoleApi<{ deliveries: BotDeliveryLog[] }>(
      `/api/bot-console/groups/${groupId}/bots/${botId}/deliveries?limit=${limit}`,
    ),

  replayDelivery: (groupId: number, botId: number, deliveryRowId: number) =>
    consoleApi<{
      delivery: {
        delivery_id: string;
        event: string;
        status_code: number;
        latency_ms: number;
        success: boolean;
        error_msg: string;
      };
      response_preview?: string;
    }>(`/api/bot-console/groups/${groupId}/bots/${botId}/deliveries/${deliveryRowId}/replay`, {
      method: 'POST',
    }),

  sendTestCard: (groupId: number, botId: number) =>
    consoleApi<{ message: Message; card: BotCard }>(
      `/api/bot-console/groups/${groupId}/bots/${botId}/send-test-card`,
      { method: 'POST' },
    ),

  sendCustomCard: (groupId: number, botId: number, card: Partial<BotCard>) =>
    consoleApi<{ message: Message; card: BotCard }>(
      `/api/bot-console/groups/${groupId}/bots/${botId}/send-card`,
      {
        method: 'POST',
        body: JSON.stringify({ card }),
      },
    ),

  listBotKV: (groupId: number, botId: number, prefix = '') => {
    const q = prefix.trim() ? `?prefix=${encodeURIComponent(prefix.trim())}` : '';
    return consoleApi<{ items: BotKVItem[]; max_keys: number }>(
      `/api/bot-console/groups/${groupId}/bots/${botId}/kv${q}`,
    );
  },

  setBotKV: (groupId: number, botId: number, key: string, value: unknown) =>
    consoleApi<BotKVItem>(
      `/api/bot-console/groups/${groupId}/bots/${botId}/kv/${encodeBotKVKey(key)}`,
      {
        method: 'PUT',
        body: JSON.stringify({ value }),
      },
    ),

  deleteBotKV: (groupId: number, botId: number, key: string) =>
    consoleApi<{ ok: boolean }>(
      `/api/bot-console/groups/${groupId}/bots/${botId}/kv/${encodeBotKVKey(key)}`,
      { method: 'DELETE' },
    ),

  getGroupPoints: (groupId: number, limit = 100) =>
    consoleApi<GroupPointsOverview>(
      `/api/bot-console/groups/${groupId}/points?limit=${limit}`,
    ),

  adjustMemberPoints: (
    groupId: number,
    userId: number,
    payload: { delta: number; reason?: string; allow_negative?: boolean },
  ) =>
    consoleApi<{ ok: boolean; points: number }>(
      `/api/bot-console/groups/${groupId}/points/${userId}/adjust`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    ),

  getSessionBotToken: (botId: number): string => {
    try {
      return sessionStorage.getItem(`${BOT_TOKEN_SESSION_PREFIX}${botId}`) || '';
    } catch {
      return '';
    }
  },

  setSessionBotToken: (botId: number, token: string) => {
    try {
      const key = `${BOT_TOKEN_SESSION_PREFIX}${botId}`;
      if (token.trim()) sessionStorage.setItem(key, token.trim());
      else sessionStorage.removeItem(key);
    } catch {
      // ignore storage errors
    }
  },

  invokeBotOpenAPI: async (params: {
    token: string;
    method: 'GET' | 'POST' | 'PATCH' | 'PUT' | 'DELETE';
    path: string;
    body?: string;
  }): Promise<BotOpenAPIResponse> => {
    const cleanPath = params.path.startsWith('/') ? params.path : `/${params.path}`;
    if (!cleanPath.startsWith('/api/bot/v1/')) {
      throw new Error('调试台仅允许调用 /api/bot/v1/* 开放接口');
    }
    const headers: Record<string, string> = {
      Authorization: `Bearer ${params.token.trim()}`,
    };
    let reqBody: string | undefined;
    if (params.method !== 'GET' && params.method !== 'DELETE' && params.body?.trim()) {
      headers['Content-Type'] = 'application/json';
      reqBody = params.body;
    }
    const started = performance.now();
    const resp = await fetch(buildAPIURL(cleanPath), {
      method: params.method,
      headers,
      body: reqBody,
      credentials: 'omit',
    });
    const latencyMs = Math.round(performance.now() - started);
    const rawText = await resp.text();
    let data: unknown = rawText;
    try {
      data = rawText ? JSON.parse(rawText) : {};
    } catch {
      data = rawText;
    }
    return {
      status: resp.status,
      ok: resp.ok,
      latencyMs,
      data,
      rawText,
    };
  },

  buildCodeSnippet: (params: {
    lang: 'curl' | 'python' | 'node';
    method: string;
    path: string;
    body?: string;
    origin?: string;
  }): string => {
    const rawUrl = buildAPIURL(params.path);
    const fullUrl = rawUrl.startsWith('http') ? rawUrl : `${params.origin || ''}${rawUrl}`;
    return buildBotCodeSnippet({
      lang: params.lang,
      method: params.method,
      fullUrl,
      body: params.body,
    });
  },
};
