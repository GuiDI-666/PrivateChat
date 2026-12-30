import Dexie, { type Table } from 'dexie';
import type { Message } from './types';

export interface LocalMessageRecord {
  key: string; // `${scopeKey}:${convKey}:${client_msg_id}`
  scope_key: string; // `${serverInstanceId}:u${ownerId}`
  owner_id: number;
  conv_key: string; // `dm:<peerId>` | `group:<groupId>`
  server_id: number;
  client_msg_id: string;
  target_type: 'dm' | 'group';
  target_id: number;
  sender_id: number;
  sender_kind: 'user' | 'bot' | 'system';
  sender_name: string;
  sender_avatar: string;
  sender_title: string;
  kind: 'text' | 'image' | 'voice' | 'file' | 'system' | 'poll' | 'raffle' | 'checkin' | 'dice' | 'rps' | 'card';
  body: string;
  meta_json: string;
  reply_to_id?: number | null;
  recalled: boolean;
  created_at: number;
  expires_at: number;
  status?: 'sending' | 'sent' | 'failed';
}

export interface StickerRecord {
  id: string;
  scope_key: string;
  name: string;
  data_url: string;
  created_at: number;
}

class PrivateChatDB extends Dexie {
  messages!: Table<LocalMessageRecord, string>;
  stickers!: Table<StickerRecord, string>;

  constructor() {
    super('privatechat_local_v3');
    this.version(1).stores({
      messages: 'key, scope_key, owner_id, conv_key, server_id, created_at, [scope_key+conv_key+created_at]',
      stickers: 'id, scope_key, created_at, [scope_key+created_at]',
    });
  }
}

// Purge legacy un-scoped v2 IndexedDB so records from previous local/test servers never bleed into new servers/groups
Dexie.delete('privatechat_local_v2').catch(() => {});

export const localDB = new PrivateChatDB();

export function makeLocalScope(serverInstanceId: string, ownerId: number): string {
  const srv = (serverInstanceId || '').trim() || 'default';
  return `${srv}:u${ownerId}`;
}

export function convKeyFor(ownerId: number, m: Pick<Message, 'target_type' | 'target_id' | 'sender_id'>): string {
  if (m.target_type === 'group') return `group:${m.target_id}`;
  const peer = m.sender_id === ownerId ? m.target_id : m.sender_id;
  return `dm:${peer}`;
}

export async function saveMessagesLocally(scopeKey: string, ownerId: number, msgs: Message[]) {
  if (!scopeKey || !ownerId || msgs.length === 0) return;
  const recs: LocalMessageRecord[] = msgs.map((m) => {
    const ck = convKeyFor(ownerId, m);
    return {
      key: `${scopeKey}:${ck}:${m.client_msg_id || m.id}`,
      scope_key: scopeKey,
      owner_id: ownerId,
      conv_key: ck,
      server_id: m.id,
      client_msg_id: m.client_msg_id || String(m.id),
      target_type: m.target_type,
      target_id: m.target_id,
      sender_id: m.sender_id,
      sender_kind: m.sender_kind,
      sender_name: m.sender_name || '',
      sender_avatar: m.sender_avatar || '',
      sender_title: m.sender_title || '',
      kind: m.kind,
      body: m.body,
      meta_json: m.meta_json || '{}',
      reply_to_id: m.reply_to_id ?? null,
      recalled: Boolean(m.recalled),
      created_at: m.created_at,
      expires_at: m.expires_at,
      status: m.id > 0 ? 'sent' : 'sending',
    };
  });
  await localDB.messages.bulkPut(recs).catch(() => {});
}

export async function getLocalMessages(
  scopeKey: string,
  convKey: string,
  minCreatedAt = 0,
  limit = 250,
  beforeCreatedAt?: number,
): Promise<{ messages: Message[]; hasMoreLocal: boolean }> {
  if (!scopeKey) return { messages: [], hasMoreLocal: false };
  try {
    const lower = minCreatedAt > 0 ? minCreatedAt : 0;
    const upper = beforeCreatedAt && beforeCreatedAt > 0 ? beforeCreatedAt : Number.MAX_SAFE_INTEGER;
    const take = limit > 0 ? limit + 1 : 0;
    let coll = localDB.messages
      .where('[scope_key+conv_key+created_at]')
      .between([scopeKey, convKey, lower], [scopeKey, convKey, upper], true, !beforeCreatedAt);
    if (take > 0) {
      coll = coll.reverse().limit(take);
    }
    const raw = await coll.toArray();
    const hasMoreLocal = take > 0 && raw.length > limit;
    const rows = hasMoreLocal ? raw.slice(0, limit) : raw;
    rows.sort((a, b) => a.created_at - b.created_at || a.server_id - b.server_id);
    return {
      hasMoreLocal,
      messages: rows.map((r) => ({
        id: r.server_id,
        client_msg_id: r.client_msg_id,
        target_type: r.target_type,
        target_id: r.target_id,
        sender_id: r.sender_id,
        sender_kind: r.sender_kind,
        kind: r.kind,
        body: r.body,
        meta_json: r.meta_json,
        reply_to_id: r.reply_to_id,
        recalled: r.recalled,
        created_at: r.created_at,
        expires_at: r.expires_at,
        sender_name: r.sender_name,
        sender_avatar: r.sender_avatar,
        sender_title: r.sender_title,
      })),
    };
  } catch {
    return { messages: [], hasMoreLocal: false };
  }
}

export async function searchLocalMessages(scopeKey: string, convKey: string, query: string): Promise<Message[]> {
  const q = query.trim().toLowerCase();
  if (!scopeKey || !q) return [];
  const { messages: all } = await getLocalMessages(scopeKey, convKey, 0, 0);
  return all.filter((m) => !m.recalled && m.body.toLowerCase().includes(q));
}

export interface GlobalLocalSearchHit {
  conv_key: string;
  target_type: 'dm' | 'group';
  peer_id: number;
  message: Message;
}

export async function searchAllLocalMessages(
  scopeKey: string,
  query: string,
  limit = 20,
): Promise<GlobalLocalSearchHit[]> {
  const q = query.trim().toLowerCase();
  if (!scopeKey || !q) return [];
  try {
    const rows = await localDB.messages
      .where('scope_key')
      .equals(scopeKey)
      .filter((r) => !r.recalled && r.kind !== 'system' && Boolean(r.body) && r.body.toLowerCase().includes(q))
      .toArray();
    rows.sort((a, b) => b.created_at - a.created_at || b.server_id - a.server_id);
    return rows.slice(0, limit).map((r) => {
      const parts = r.conv_key.split(':');
      const peerId = Number(parts[1]) || r.target_id;
      return {
        conv_key: r.conv_key,
        target_type: r.target_type,
        peer_id: peerId,
        message: {
          id: r.server_id,
          client_msg_id: r.client_msg_id,
          target_type: r.target_type,
          target_id: r.target_id,
          sender_id: r.sender_id,
          sender_kind: r.sender_kind,
          kind: r.kind,
          body: r.body,
          meta_json: r.meta_json,
          reply_to_id: r.reply_to_id,
          recalled: r.recalled,
          created_at: r.created_at,
          expires_at: r.expires_at,
          sender_name: r.sender_name,
          sender_avatar: r.sender_avatar,
          sender_title: r.sender_title,
        },
      };
    });
  } catch {
    return [];
  }
}

export async function markLocalRecalled(scopeKey: string, serverId: number) {
  if (!scopeKey || !serverId) return;
  try {
    await localDB.messages
      .where('server_id')
      .equals(serverId)
      .filter((r) => r.scope_key === scopeKey)
      .modify({ recalled: true, body: '', meta_json: '{}' });
  } catch {
    // ignore
  }
}

export async function updateLocalMessageMeta(scopeKey: string, serverId: number, metaJSON: string, body?: string) {
  if (!scopeKey || !serverId) return;
  try {
    const patch: { meta_json: string; body?: string } = { meta_json: metaJSON };
    if (body !== undefined && body !== '') {
      patch.body = body;
    }
    await localDB.messages
      .where('server_id')
      .equals(serverId)
      .filter((r) => r.scope_key === scopeKey)
      .modify(patch);
  } catch {
    // ignore
  }
}

export async function countLocalMessages(scopeKey: string): Promise<number> {
  if (!scopeKey) return 0;
  try {
    return await localDB.messages.where('scope_key').equals(scopeKey).count();
  } catch {
    return 0;
  }
}

export async function clearLocalMessages(scopeKey: string) {
  if (!scopeKey) return;
  await localDB.messages.where('scope_key').equals(scopeKey).delete();
}

export async function clearConversationLocalMessages(scopeKey: string, convKey: string) {
  if (!scopeKey || !convKey) return;
  try {
    await localDB.messages
      .where('[scope_key+conv_key+created_at]')
      .between([scopeKey, convKey, 0], [scopeKey, convKey, Number.MAX_SAFE_INTEGER])
      .delete();
  } catch {
    // ignore
  }
}

export async function deleteSingleLocalMessage(scopeKey: string, clientMsgId: string) {
  if (!scopeKey || !clientMsgId) return;
  await localDB.messages
    .where('scope_key')
    .equals(scopeKey)
    .filter((r) => r.client_msg_id === clientMsgId)
    .delete();
}

// Web Crypto AES-GCM encrypted export/import
async function deriveKey(password: string, salt: Uint8Array): Promise<CryptoKey> {
  const enc = new TextEncoder();
  const baseKey = await crypto.subtle.importKey('raw', enc.encode(password), 'PBKDF2', false, ['deriveKey']);
  return crypto.subtle.deriveKey(
    { name: 'PBKDF2', salt: salt as BufferSource, iterations: 100000, hash: 'SHA-256' },
    baseKey,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt'],
  );
}

export function bytesToB64(b: Uint8Array): string {
  const chunk = 0x8000;
  const parts: string[] = [];
  for (let i = 0; i < b.length; i += chunk) {
    parts.push(String.fromCharCode(...b.subarray(i, Math.min(i + chunk, b.length))));
  }
  return btoa(parts.join(''));
}

export function b64ToBytes(b64: string): Uint8Array {
  const s = atob(b64);
  const out = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
  return out;
}

export async function exportLocalBackup(scopeKey: string, password?: string): Promise<string> {
  const messages = await localDB.messages.where('scope_key').equals(scopeKey).toArray();
  const stickers = await localDB.stickers.where('scope_key').equals(scopeKey).toArray();
  const raw = JSON.stringify({
    format: 'privatechat-backup-v3',
    exported_at: Math.floor(Date.now() / 1000),
    messages,
    stickers,
  });
  if (!password) return raw;
  const salt = crypto.getRandomValues(new Uint8Array(16));
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const key = await deriveKey(password, salt);
  const cipher = await crypto.subtle.encrypt(
    { name: 'AES-GCM', iv },
    key,
    new TextEncoder().encode(raw),
  );
  return JSON.stringify({
    format: 'privatechat-backup-v3-encrypted',
    salt: bytesToB64(salt),
    iv: bytesToB64(iv),
    ciphertext: bytesToB64(new Uint8Array(cipher)),
  });
}

export async function importLocalBackup(
  scopeKey: string,
  ownerId: number,
  content: string,
  password?: string,
): Promise<number> {
  const parsed = JSON.parse(content);
  if (!parsed || typeof parsed !== 'object' || typeof parsed.format !== 'string' || !parsed.format.startsWith('privatechat-backup-')) {
    throw new Error('无效的 PrivateChat 备份文件格式');
  }
  let data = parsed;
  if (parsed.format === 'privatechat-backup-v3-encrypted' || parsed.format === 'privatechat-backup-v2-encrypted') {
    if (!password) throw new Error('此备份已加密，请输入解密口令');
    const key = await deriveKey(password, b64ToBytes(parsed.salt));
    const plain = await crypto.subtle.decrypt(
      { name: 'AES-GCM', iv: b64ToBytes(parsed.iv) as BufferSource },
      key,
      b64ToBytes(parsed.ciphertext) as BufferSource,
    );
    data = JSON.parse(new TextDecoder().decode(plain));
  }
  if (!Array.isArray(data.messages)) {
    throw new Error('备份文件内容损坏：缺少消息列表');
  }
  const validKinds = new Set(['text', 'image', 'voice', 'file', 'system', 'poll', 'raffle', 'checkin', 'dice', 'rps', 'card']);
  const msgs: LocalMessageRecord[] = data.messages
    .filter((m: any) => m && typeof m === 'object' && typeof m.conv_key === 'string' && /^(dm|group):\d+$/.test(m.conv_key) && (m.client_msg_id || m.server_id))
    .map((m: any): LocalMessageRecord => {
      const cid = String(m.client_msg_id || m.server_id).slice(0, 64);
      const kind = validKinds.has(m.kind) ? m.kind : 'text';
      let body = typeof m.body === 'string' ? m.body.slice(0, 16384) : '';
      if ((kind === 'image' || kind === 'voice') && !body.startsWith('/api/files/')) {
        body = '';
      }
      return {
        key: `${scopeKey}:${m.conv_key}:${cid}`,
        scope_key: scopeKey,
        owner_id: ownerId,
        conv_key: m.conv_key,
        server_id: Number(m.server_id) || 0,
        client_msg_id: cid,
        target_type: m.target_type === 'dm' ? 'dm' : 'group',
        target_id: Number(m.target_id) || 0,
        sender_id: Number(m.sender_id) || 0,
        sender_kind: m.sender_kind === 'bot' || m.sender_kind === 'system' ? m.sender_kind : 'user',
        sender_name: typeof m.sender_name === 'string' ? m.sender_name.slice(0, 64) : '',
        sender_avatar: typeof m.sender_avatar === 'string' && m.sender_avatar.startsWith('/api/files/') ? m.sender_avatar : '',
        sender_title: typeof m.sender_title === 'string' ? m.sender_title.slice(0, 32) : '',
        kind,
        body,
        meta_json: typeof m.meta_json === 'string' && m.meta_json.length <= 32768 ? m.meta_json : '{}',
        reply_to_id: typeof m.reply_to_id === 'number' ? m.reply_to_id : null,
        recalled: Boolean(m.recalled),
        created_at: Number(m.created_at) || 0,
        expires_at: Number(m.expires_at) || 0,
        status: 'sent',
      };
    });
  if (msgs.length > 0) await localDB.messages.bulkPut(msgs);
  const safeStickerDataUrl = /^data:image\/(png|jpe?g|gif|webp);base64,[A-Za-z0-9+/=]+$/i;
  if (Array.isArray(data.stickers) && data.stickers.length > 0) {
    const stks: StickerRecord[] = data.stickers
      .filter((s: any) => s && typeof s.id === 'string' && typeof s.data_url === 'string' && safeStickerDataUrl.test(s.data_url))
      .slice(0, 200)
      .map((s: any): StickerRecord => ({
        id: scopeStickerId(scopeKey, s.id),
        scope_key: scopeKey,
        name: typeof s.name === 'string' ? s.name.slice(0, 40) : '表情',
        data_url: s.data_url,
        created_at: Number(s.created_at) || Date.now(),
      }));
    if (stks.length > 0) await localDB.stickers.bulkPut(stks);
  }
  return msgs.length;
}

export function formatConversationMarkdown(title: string, msgs: Message[]): string {
  const lines: string[] = [
    `# ${title} - 聊天记录导出`,
    ``,
    `- 导出时间：${new Date().toLocaleString()}`,
    `- 消息总数：${msgs.length} 条`,
    ``,
    `---`,
    ``,
  ];
  for (const m of msgs) {
    const dt = new Date(m.created_at * 1000);
    const ts = `${dt.getFullYear()}-${String(dt.getMonth() + 1).padStart(2, '0')}-${String(dt.getDate()).padStart(2, '0')} ${String(dt.getHours()).padStart(2, '0')}:${String(dt.getMinutes()).padStart(2, '0')}:${String(dt.getSeconds()).padStart(2, '0')}`;
    const sender = m.sender_kind === 'system' ? '系统' : (m.sender_name || '成员');
    let content = m.body;
    if (m.recalled) content = '*[消息已撤回]*';
    else if (m.kind === 'image') content = `[图片] ${m.body}`;
    else if (m.kind === 'voice') content = `[语音消息]`;
    else if (m.kind === 'file') content = `[文件] ${m.body}`;
    else if (m.kind === 'poll') content = `[群投票] ${m.body}`;
    else if (m.kind === 'raffle') content = `[群抽奖] ${m.body}`;
    else if (m.kind === 'checkin') content = `[每日群签到] ${m.body}`;
    else if (m.kind === 'dice') content = `[掷骰子] ${m.body}`;
    else if (m.kind === 'rps') content = `[剪刀石头布] ${m.body}`;
    else if (m.kind === 'card') content = `[互动卡片] ${m.body}`;
    lines.push(`### ${sender}  \`${ts}\``);
    lines.push(content);
    lines.push('');
  }
  return lines.join('\n');
}

export function scopeStickerId(scopeKey: string, rawId: string): string {
  const clean = String(rawId || '').trim();
  const prefix = `${scopeKey}:`;
  if (clean.startsWith(prefix)) return clean.slice(0, 128);
  const baseIdx = clean.lastIndexOf(':stk_');
  const base = (baseIdx >= 0 ? clean.slice(baseIdx + 1) : clean).slice(0, 64) || `stk_${Date.now()}`;
  return `${prefix}${base}`.slice(0, 128);
}

// Custom favorite stickers (isolated per account & server instance)
export async function listStickers(scopeKey: string): Promise<StickerRecord[]> {
  if (!scopeKey) return [];
  return localDB.stickers
    .where('[scope_key+created_at]')
    .between([scopeKey, 0], [scopeKey, Number.MAX_SAFE_INTEGER])
    .reverse()
    .toArray();
}

export async function addSticker(scopeKey: string, name: string, dataUrl: string): Promise<StickerRecord> {
  const rec: StickerRecord = {
    id: scopeStickerId(scopeKey, `stk_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`),
    scope_key: scopeKey,
    name,
    data_url: dataUrl,
    created_at: Date.now(),
  };
  await localDB.stickers.put(rec);
  return rec;
}

export async function removeSticker(id: string) {
  await localDB.stickers.delete(id);
}

// Client-side image compression to WebP (with fallback & timeout for legacy WebViews)
export async function compressImageToWebP(file: File, maxDim = 1600, quality = 0.82): Promise<Blob> {
  if (file.type === 'image/gif') return file;
  return new Promise((resolve) => {
    let settled = false;
    const img = new Image();
    const url = URL.createObjectURL(file);
    const done = (out: Blob) => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      URL.revokeObjectURL(url);
      resolve(out);
    };
    const timer = window.setTimeout(() => done(file), 8000);
    img.onload = () => {
      try {
        let { width, height } = img;
        if (width <= 0 || height <= 0) {
          done(file);
          return;
        }
        if (width > maxDim || height > maxDim) {
          const ratio = Math.min(maxDim / width, maxDim / height);
          width = Math.max(1, Math.round(width * ratio));
          height = Math.max(1, Math.round(height * ratio));
        }
        const canvas = document.createElement('canvas');
        canvas.width = width;
        canvas.height = height;
        const ctx = canvas.getContext('2d');
        if (!ctx) {
          done(file);
          return;
        }
        ctx.drawImage(img, 0, 0, width, height);
        canvas.toBlob(
          (blob) => {
            if (blob && blob.type === 'image/webp' && blob.size > 0 && blob.size < file.size) {
              done(blob);
            } else {
              done(file);
            }
          },
          'image/webp',
          quality,
        );
      } catch {
        done(file);
      }
    };
    img.onerror = () => done(file);
    img.src = url;
  });
}
