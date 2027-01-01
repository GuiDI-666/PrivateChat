export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

export function formatTime(unixSec: number): string {
  if (!unixSec) return '';
  const d = new Date(unixSec * 1000);
  const now = new Date();
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  if (sameDay) return `${hh}:${mm}`;
  const mo = String(d.getMonth() + 1).padStart(2, '0');
  const da = String(d.getDate()).padStart(2, '0');
  return `${mo}-${da} ${hh}:${mm}`;
}

export function localDateStr(d = new Date()): string {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
}

export function formatCountdown(expiresAt?: number | null): string {
  if (!expiresAt) return '永久保留';
  const diff = expiresAt - Math.floor(Date.now() / 1000);
  if (diff <= 0) return '即将清理';
  const days = Math.floor(diff / 86400);
  const hours = Math.floor((diff % 86400) / 3600);
  const mins = Math.floor((diff % 3600) / 60);
  if (days > 0) return `${days}天${hours}小时后删除`;
  if (hours > 0) return `${hours}小时${mins}分后删除`;
  return `${Math.max(1, mins)}分钟后删除`;
}

export function initials(name: string): string {
  const s = (name || '?').trim();
  return Array.from(s).slice(0, 1).join('').toUpperCase();
}

const AVATAR_PALETTE = [
  '#0d9488', '#0284c7', '#2563eb', '#059669',
  '#d97706', '#dc2626', '#4f46e5', '#0f766e',
];

export function avatarColor(seed: string | number): string {
  const str = String(seed);
  let h = 0;
  for (let i = 0; i < str.length; i++) {
    h = (h * 31 + str.charCodeAt(i)) >>> 0;
  }
  return AVATAR_PALETTE[h % AVATAR_PALETTE.length];
}

export function safeParseJSON<T = any>(s?: string): T | null {
  if (!s) return null;
  try {
    return JSON.parse(s) as T;
  } catch {
    return null;
  }
}

export function makeClientMsgID(): string {
  return `cm_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
}

export const QUICK_EMOJIS = [
  '😀', '😂', '🥹', '😍', '😎', '🤔', '😅', '😭',
  '👍', '👏', '🤝', '🎉', '🔥', '❤️', '💯', '🙏',
  '👀', '✨', '🎲', '🚀', '☕', '🍜', '💤', '⚡',
  '👌', '🫡', '🥳', '🤯', '😇', '🤡', '💪', '🌟',
];

export function statusLabel(s?: string): string {
  switch (s) {
    case 'online': return '在线';
    case 'busy': return '忙碌';
    case 'away': return '离开';
    case 'invisible': return '隐身';
    default: return '离线';
  }
}

export function roleLabel(r?: string): string {
  switch (r) {
    case 'owner': return '群主';
    case 'admin': return '管理员';
    default: return '成员';
  }
}

export function auditActionLabel(action: string): string {
  switch (action) {
    case 'create_group': return '创建了群聊';
    case 'update_group': return '修改了群设置';
    case 'reset_invite_code': return '重置了入群邀请码';
    case 'transfer_owner': return '转让了群主';
    case 'kick_member': return '移出了成员';
    case 'unban_member': return '解封了黑名单成员';
    case 'mute_member': return '禁言了成员';
    case 'unmute_member': return '解除了成员禁言';
    case 'unmute_all': return '解除了全员禁言';
    case 'clear_messages': return '清空了群聊天记录';
    case 'create_bot': return '添加了群机器人';
    case 'update_bot': return '更新了群机器人';
    case 'delete_bot': return '移除了群机器人';
    case 'rotate_bot_token': return '重置了机器人 Token';
    case 'rotate_bot_secret': return '重置了机器人签名密钥';
    case 'create_llm_bot': return '添加了群大模型机器人';
    case 'update_llm_bot': return '修改了群大模型机器人';
    case 'delete_llm_bot': return '移除了群大模型机器人';
    case 'add_group_module': return '添加了群模块';
    case 'update_group_module': return '更新了群模块配置';
    case 'delete_group_module': return '移除了群模块';
    case 'create_announcement': return '发布了群公告';
    case 'update_announcement': return '修改了群公告';
    case 'delete_announcement': return '删除了群公告';
    default: return action;
  }
}

export function compareSemver(a: string, b: string): number {
  const parse = (s: string) => {
    const m = s.trim().match(/^[vV]?(\d+)\.(\d+)\.(\d+)$/);
    return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null;
  };
  const pa = parse(a);
  const pb = parse(b);
  if (!pa && !pb) return 0;
  if (!pa) return -1;
  if (!pb) return 1;
  for (let i = 0; i < 3; i++) {
    if (pa[i] > pb[i]) return 1;
    if (pa[i] < pb[i]) return -1;
  }
  return 0;
}

/** 按 (created_at, id) 稳定顺序插入或更新消息，防止并发拉取（如每日签到卡片与历史列表竞态）导致乱序。 */
export function upsertOrderedMessage<T extends { id: number; client_msg_id?: string; created_at: number }>(
  prev: T[],
  msg: T,
): T[] {
  const idx = prev.findIndex(
    (x) => (x.id > 0 && x.id === msg.id) || (Boolean(msg.client_msg_id) && x.client_msg_id === msg.client_msg_id),
  );
  if (idx >= 0) {
    const copy = [...prev];
    copy[idx] = msg;
    return copy;
  }
  const next = [...prev, msg];
  if (prev.length > 0 && msg.id > 0) {
    const tail = prev[prev.length - 1];
    if (tail.id > 0 && (msg.created_at < tail.created_at || (msg.created_at === tail.created_at && msg.id < tail.id))) {
      next.sort((a, b) => a.created_at - b.created_at || a.id - b.id);
    }
  }
  return next;
}

const SAFE_DATA_IMAGE_RE = /^data:image\/(png|jpe?g|gif|webp);base64,[A-Za-z0-9+/=]+$/i;
const SAFE_FILE_PATH_RE = /^\/api\/files\/[A-Za-z0-9_.-]+$/;

/**
 * 严格校验文件 URL 边界：仅允许安全图片 data URI 或同源规范 `/api/files/<id>` 路径，
 * 防止外链 Token 泄漏、目录遍历与查询参数注入。
 */
export function buildSafeAuthFileURL(
  url: string,
  serverBase: string,
  token: string,
  download = false,
  previewText = false,
): string {
  const raw = (url || '').trim();
  if (!raw) return '';
  if (SAFE_DATA_IMAGE_RE.test(raw)) return raw;
  let pathPart = raw;
  const base = (serverBase || '').trim().replace(/\/+$/, '');
  if (base && raw.startsWith(`${base}/api/files/`)) {
    pathPart = raw.slice(base.length);
  }
  if (!SAFE_FILE_PATH_RE.test(pathPart) || pathPart.includes('..')) {
    return '';
  }
  const full = `${base}${pathPart}`;
  const dl = download ? '&download=1' : '';
  const pv = previewText ? '&preview=text' : '';
  return `${full}?token=${encodeURIComponent(token)}${dl}${pv}`;
}

export interface PollLike {
  anonymous?: boolean;
  options: { index: number; votes?: number[]; [key: string]: any }[];
  [key: string]: any;
}

/**
 * 合并匿名投票实时推送：当他人投票时服务端向其余成员下发脱敏后的 -1 票数组，
 * 本函数在不泄露任何他人身份的前提下，保留当前用户在本地已知的自选选项高亮与多选切换状态。
 */
export function mergeAnonymousPollVotes<T extends PollLike>(
  prevMetaJSON: string | undefined,
  incoming: T,
  currentUserId: number,
): T {
  if (!incoming?.anonymous || !currentUserId || !Array.isArray(incoming.options)) {
    return incoming;
  }
  const incomingHasSelf = incoming.options.some((o) => Array.isArray(o.votes) && o.votes.includes(currentUserId));
  if (incomingHasSelf) return incoming;
  const prevMeta = safeParseJSON<{ poll?: PollLike }>(prevMetaJSON);
  const prevPoll = prevMeta?.poll;
  if (!prevPoll || !Array.isArray(prevPoll.options)) return incoming;
  const prevMine = new Set<number>();
  for (const o of prevPoll.options) {
    if (Array.isArray(o.votes) && o.votes.includes(currentUserId)) {
      prevMine.add(o.index);
    }
  }
  if (prevMine.size === 0) return incoming;
  return {
    ...incoming,
    options: incoming.options.map((opt) => {
      if (!prevMine.has(opt.index) || !Array.isArray(opt.votes) || opt.votes.length === 0) {
        return opt;
      }
      const nextVotes = [...opt.votes];
      const maskedIdx = nextVotes.indexOf(-1);
      if (maskedIdx >= 0) {
        nextVotes[maskedIdx] = currentUserId;
      }
      return { ...opt, votes: nextVotes };
    }),
  };
}

/** 跨环境安全复制文本（优先 Clipboard API，非 HTTPS 局域网或受限 WebView 自动降级 execCommand）。 */
export function encodeBotKVKey(key: string): string {
  return key
    .split('/')
    .map((seg) => encodeURIComponent(seg))
    .join('/');
}

export function clearPrefixedStorageKeys(storage: Storage | undefined | null, prefix: string): number {
  if (!storage || !prefix) return 0;
  try {
    const toRemove: string[] = [];
    for (let i = 0; i < storage.length; i++) {
      const k = storage.key(i);
      if (k && k.startsWith(prefix)) {
        toRemove.push(k);
      }
    }
    toRemove.forEach((k) => storage.removeItem(k));
    return toRemove.length;
  } catch {
    return 0;
  }
}

export function buildBotCodeSnippet(params: {
  lang: 'curl' | 'python' | 'node';
  method: string;
  fullUrl: string;
  body?: string;
}): string {
  const hasBody = params.method !== 'GET' && params.method !== 'DELETE' && Boolean(params.body?.trim());
  const trimmedBody = (params.body || '').trim();
  if (params.lang === 'curl') {
    return `curl -X ${params.method} "${params.fullUrl}" \\\n  -H "Authorization: Bearer <YOUR_BOT_TOKEN>"${
      hasBody ? ` \\\n  -H "Content-Type: application/json" \\\n  -d '${trimmedBody.replace(/'/g, "'\\''")}'` : ''
    }`;
  }
  if (params.lang === 'python') {
    const escapedPyJson = JSON.stringify(trimmedBody);
    return `import urllib.request\n${hasBody ? `\npayload = ${escapedPyJson}.encode("utf-8")\n` : '\n'}req = urllib.request.Request(\n    "${params.fullUrl}",\n    method="${params.method}",\n    headers={"Authorization": "Bearer <YOUR_BOT_TOKEN>", "Content-Type": "application/json"},${
      hasBody ? `\n    data=payload,` : ''
    }\n)\nwith urllib.request.urlopen(req) as resp:\n    print(resp.status, resp.read().decode("utf-8"))`;
  }
  return `const res = await fetch("${params.fullUrl}", {\n  method: "${params.method}",\n  headers: { Authorization: "Bearer <YOUR_BOT_TOKEN>", "Content-Type": "application/json" },${
    hasBody ? `\n  body: JSON.stringify(${trimmedBody}),` : ''
  }\n});\nconsole.log(res.status, await res.json());`;
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  if (typeof navigator !== 'undefined' && navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fallback below for non-secure LAN HTTP origins or restricted webviews
    }
  }
  if (typeof document === 'undefined' || !document.body) return false;
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.top = '-9999px';
    ta.style.left = '-9999px';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    ta.setSelectionRange(0, text.length);
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

export function resolveAllowCustomServer(envFlag: unknown, isDev: boolean): boolean {
  const raw = String(envFlag ?? '').trim().toLowerCase();
  if (raw === 'true' || raw === '1') return true;
  if (raw === 'false' || raw === '0') return false;
  // 仅本地 dev 模式默认允许切换测试服务器；正式生产构建默认隐藏并锁定服务器地址
  return Boolean(isDev);
}

export type BotPrivateModalTone = 'brand' | 'info' | 'success' | 'warn' | 'danger' | 'neutral';

export function resolveBotPrivateModalView(modal: {
  title?: string;
  content?: string;
  copy_text?: string;
  tone?: string;
}): {
  title: string;
  content: string;
  hasContent: boolean;
  copyPayload: string;
  copyButtonLabel: string;
  tone: BotPrivateModalTone;
} {
  const rawTone = String(modal.tone || '').trim().toLowerCase();
  const tone: BotPrivateModalTone =
    rawTone === 'info' || rawTone === 'success' || rawTone === 'warn' || rawTone === 'danger' || rawTone === 'neutral'
      ? rawTone
      : 'brand';
  const rawContent = modal.content || '';
  const trimmedContent = rawContent.trim();
  const copyText = (modal.copy_text || '').trim();
  const copyPayload = copyText || trimmedContent;
  return {
    title: (modal.title || '').trim() || '仅自己可见',
    content: rawContent,
    hasContent: trimmedContent.length > 0,
    copyPayload,
    copyButtonLabel: copyText ? '复制关键信息' : '复制全部',
    tone,
  };
}
