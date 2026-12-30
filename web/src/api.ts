import { isTauri } from './desktop';
import { buildSafeAuthFileURL, resolveAllowCustomServer } from './utils';

const TOKEN_KEY = 'pc_token';
const SERVER_URL_KEY = 'pc_custom_server_url_v2';
const DEFAULT_DESKTOP_SERVER = ((import.meta as any).env?.VITE_SERVER_URL || 'http://127.0.0.1:8090').trim().replace(/\/+$/, '');

let unauthorizedHandler: (() => void) | null = null;
export function setUnauthorizedHandler(fn: (() => void) | null) {
  unauthorizedHandler = fn;
}

export function getDefaultDesktopServer(): string {
  return DEFAULT_DESKTOP_SERVER;
}

export function isCustomServerAllowed(): boolean {
  const env = (import.meta as any).env;
  return resolveAllowCustomServer(env?.VITE_ALLOW_CUSTOM_SERVER, Boolean(env?.DEV));
}

export function normalizeServerURL(raw: string): string {
  const trimmed = (raw || '').trim().replace(/\/+$/, '');
  if (!trimmed) return '';
  try {
    const u = new URL(trimmed);
    if (u.protocol !== 'http:' && u.protocol !== 'https:') return '';
    return u.origin;
  } catch {
    return '';
  }
}

export function getServerBase(): string {
  if (!isTauri()) return '';
  if (!isCustomServerAllowed()) return DEFAULT_DESKTOP_SERVER;
  try {
    const saved = localStorage.getItem(SERVER_URL_KEY) || '';
    const clean = normalizeServerURL(saved);
    if (clean) return clean;
  } catch {
    // ignore storage errors
  }
  return DEFAULT_DESKTOP_SERVER;
}

export function setServerBase(raw: string): string {
  if (!isCustomServerAllowed()) {
    throw new Error('当前正式版客户端已锁定服务器地址');
  }
  const clean = normalizeServerURL(raw);
  if (!clean) {
    throw new Error('请输入合法的服务器地址（如 https://chat.example.com 或 http://127.0.0.1:8090）');
  }
  localStorage.setItem(SERVER_URL_KEY, clean);
  return clean;
}

export function resetServerBase(): string {
  localStorage.removeItem(SERVER_URL_KEY);
  return DEFAULT_DESKTOP_SERVER;
}

export function buildAPIURL(path: string): string {
  if (/^https?:\/\//i.test(path)) return path;
  const base = getServerBase();
  return `${base}${path}`;
}

export function buildWSURL(path: string): string {
  const base = getServerBase();
  if (base) {
    const wsBase = base.replace(/^http/i, 'ws');
    return `${wsBase}${path}`;
  }
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${location.host}${path}`;
}

// Use sessionStorage first so two tabs/windows can test different accounts simultaneously.
// Pin any persisted localStorage token into sessionStorage so kicking one tab won't wipe another.
export function getToken(): string {
  const ses = sessionStorage.getItem(TOKEN_KEY);
  if (ses) return ses;
  const loc = localStorage.getItem(TOKEN_KEY) || '';
  if (loc) sessionStorage.setItem(TOKEN_KEY, loc);
  return loc;
}

export function setToken(token: string, persist = false) {
  sessionStorage.setItem(TOKEN_KEY, token);
  if (persist) localStorage.setItem(TOKEN_KEY, token);
}

export function clearToken(expectedToken?: string) {
  sessionStorage.removeItem(TOKEN_KEY);
  if (!expectedToken || localStorage.getItem(TOKEN_KEY) === expectedToken) {
    localStorage.removeItem(TOKEN_KEY);
  }
}

export function authFileURL(url: string, download = false, previewText = false): string {
  return buildSafeAuthFileURL(url, getServerBase(), getToken(), download, previewText);
}

export async function api<T = unknown>(
  path: string,
  options: RequestInit = {},
  timeoutMs = 20_000,
): Promise<T> {
  const headers = new Headers(options.headers || {});
  const tok = getToken();
  if (tok && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${tok}`);
  }
  if (isTauri() && !headers.has('X-Client-Type')) {
    headers.set('X-Client-Type', 'desktop');
  }
  if (options.body && !(options.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const ctrl = new AbortController();
  let timedOut = false;
  const tid = timeoutMs > 0 ? window.setTimeout(() => {
    timedOut = true;
    ctrl.abort();
  }, timeoutMs) : null;
  const extSignal = options.signal;
  const onExtAbort = () => ctrl.abort();
  if (extSignal) {
    if (extSignal.aborted) ctrl.abort();
    else extSignal.addEventListener('abort', onExtAbort, { once: true });
  }
  let resp: Response;
  try {
    resp = await fetch(buildAPIURL(path), {
      ...options,
      headers,
      signal: ctrl.signal,
      credentials: getServerBase() ? 'omit' : 'same-origin',
    });
  } catch (err: any) {
    if (timedOut) {
      throw new Error('网络请求超时，请检查网络连接');
    }
    throw err;
  } finally {
    if (tid !== null) window.clearTimeout(tid);
    if (extSignal) extSignal.removeEventListener('abort', onExtAbort);
  }
  const text = await resp.text();
  let data: any = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = null;
  }
  if (!resp.ok) {
    const isPasswordCheckEndpoint =
      path.startsWith('/api/auth/login') ||
      path.startsWith('/api/auth/register') ||
      path.startsWith('/api/auth/change-password') ||
      path.startsWith('/api/auth/recovery-key/reset') ||
      path.startsWith('/api/auth/delete-account') ||
      path.startsWith('/api/auth/reset-password');
    const isCredentialError =
      data?.error === 'INVALID_PASSWORD' ||
      data?.error === 'WRONG_PASSWORD' ||
      data?.error === 'INVALID_RECOVERY' ||
      data?.error === 'INVALID_RECOVERY_KEY' ||
      data?.error === 'INVALID_CREDENTIALS';
    if (resp.status === 401 && !isPasswordCheckEndpoint && !isCredentialError && unauthorizedHandler) {
      unauthorizedHandler();
    }
    throw new Error(data?.message || `请求失败 (${resp.status})`);
  }
  return data as T;
}

export async function uploadFile(params: {
  file: Blob | File;
  filename: string;
  scope: 'chat_media' | 'group_file' | 'avatar' | 'group_avatar' | 'bot_avatar';
  target_type?: 'dm' | 'group' | 'user';
  target_id?: number;
  folder?: string;
  onProgress?: (pct: number) => void;
}) {
  const fd = new FormData();
  fd.append('file', params.file, params.filename);
  fd.append('scope', params.scope);
  if (params.target_type) fd.append('target_type', params.target_type);
  if (params.target_id !== undefined) fd.append('target_id', String(params.target_id));
  if (params.folder) fd.append('folder', params.folder);

  if (params.onProgress) {
    const onProgress = params.onProgress;
    return new Promise<import('./types').FileRecord>((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open('POST', buildAPIURL('/api/files/upload'), true);
      xhr.withCredentials = !getServerBase();
      const tok = getToken();
      if (tok) xhr.setRequestHeader('Authorization', `Bearer ${tok}`);
      if (isTauri()) xhr.setRequestHeader('X-Client-Type', 'desktop');
      xhr.upload.onprogress = (ev) => {
        if (ev.lengthComputable && ev.total > 0) {
          onProgress(Math.min(99, Math.round((ev.loaded / ev.total) * 100)));
        }
      };
      xhr.timeout = 300_000;
      xhr.ontimeout = () => reject(new Error('文件上传超时，请检查网络连接'));
      xhr.onerror = () => reject(new Error('网络错误，上传失败'));
      xhr.onabort = () => reject(new Error('上传已取消'));
      xhr.onload = () => {
        let data: any = null;
        try {
          data = xhr.responseText ? JSON.parse(xhr.responseText) : null;
        } catch {
          data = null;
        }
        if (xhr.status >= 200 && xhr.status < 300 && data?.file) {
          onProgress(100);
          resolve(data.file);
          return;
        }
        if (xhr.status === 401 && unauthorizedHandler) {
          unauthorizedHandler();
        }
        reject(new Error(data?.message || `上传失败 (${xhr.status})`));
      };
      xhr.send(fd);
    });
  }

  const res = await api<{ file: import('./types').FileRecord }>('/api/files/upload', {
    method: 'POST',
    body: fd,
  }, 300_000);
  return res.file;
}
