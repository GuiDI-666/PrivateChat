import type { User } from './types';

export interface SavedAccount {
  user_id?: number;
  server_instance_id?: string;
  account: string;
  nickname: string;
  avatar_url?: string;
  role?: 'superadmin' | 'user';
  is_server_owner?: boolean;
  token?: string;
  last_used: number;
}

const SAVED_ACCOUNTS_KEY = 'pc_saved_accounts';
const LEGACY_RECENT_KEY = 'pc_recent_accounts';

function writeSavedAccounts(list: SavedAccount[]): SavedAccount[] {
  const trimmed = [...list]
    .sort((a, b) => (b.last_used || 0) - (a.last_used || 0))
    .slice(0, 8);
  try {
    localStorage.setItem(SAVED_ACCOUNTS_KEY, JSON.stringify(trimmed));
  } catch {
    // ignore quota errors
  }
  return trimmed;
}

export function loadSavedAccounts(serverInstanceId?: string): SavedAccount[] {
  const filterByServer = (items: SavedAccount[]): SavedAccount[] => {
    const sid = (serverInstanceId || '').trim();
    if (!sid) return items;
    return items.filter((x) => !x.server_instance_id || x.server_instance_id === sid);
  };
  try {
    const raw = localStorage.getItem(SAVED_ACCOUNTS_KEY);
    if (raw) {
      const arr = JSON.parse(raw);
      if (Array.isArray(arr)) {
        return filterByServer(
          arr
            .filter((x) => x && typeof x.account === 'string' && x.account.trim() !== '')
            .sort((a, b) => (b.last_used || 0) - (a.last_used || 0))
            .slice(0, 8),
        );
      }
    }
    // Migrate legacy pc_recent_accounts if present
    const legacyRaw = localStorage.getItem(LEGACY_RECENT_KEY);
    if (legacyRaw) {
      const arr = JSON.parse(legacyRaw);
      if (Array.isArray(arr)) {
        const migrated: SavedAccount[] = arr
          .filter((x) => x && typeof x.account === 'string' && x.account.trim() !== '')
          .map((x, idx) => ({
            account: x.account,
            nickname: x.nickname || x.account,
            avatar_url: x.avatar_url || '',
            last_used: Date.now() - idx * 1000,
          }));
        localStorage.removeItem(LEGACY_RECENT_KEY);
        return filterByServer(writeSavedAccounts(migrated));
      }
    }
  } catch {
    // ignore malformed storage
  }
  return [];
}

export function upsertSavedAccount(
  u: Pick<User, 'id' | 'account' | 'nickname' | 'avatar_url' | 'role' | 'is_server_owner'>,
  token?: string,
  serverInstanceId?: string,
): SavedAccount[] {
  const list = loadSavedAccounts();
  const sid = (serverInstanceId || '').trim();
  const existing = list.find((x) => x.account === u.account && (!sid || !x.server_instance_id || x.server_instance_id === sid));
  const nextItem: SavedAccount = {
    user_id: u.id,
    server_instance_id: sid || existing?.server_instance_id,
    account: u.account,
    nickname: u.nickname || u.account,
    avatar_url: u.avatar_url || '',
    role: u.role,
    is_server_owner: Boolean(u.is_server_owner),
    token: token !== undefined ? token : existing?.token,
    last_used: Date.now(),
  };
  const rest = list.filter((x) => !(x.account === u.account && (!sid || !x.server_instance_id || x.server_instance_id === sid)));
  const written = writeSavedAccounts([nextItem, ...rest]);
  return sid ? written.filter((x) => !x.server_instance_id || x.server_instance_id === sid) : written;
}

export function clearSavedAccountToken(account: string, serverInstanceId?: string): SavedAccount[] {
  const sid = (serverInstanceId || '').trim();
  if (!account) return loadSavedAccounts(sid);
  const list = loadSavedAccounts().map((x) =>
    x.account === account && (!sid || !x.server_instance_id || x.server_instance_id === sid)
      ? { ...x, token: undefined }
      : x,
  );
  const written = writeSavedAccounts(list);
  return sid ? written.filter((x) => !x.server_instance_id || x.server_instance_id === sid) : written;
}

export function removeSavedAccount(account: string, serverInstanceId?: string): SavedAccount[] {
  const sid = (serverInstanceId || '').trim();
  const list = loadSavedAccounts().filter(
    (x) => !(x.account === account && (!sid || !x.server_instance_id || x.server_instance_id === sid)),
  );
  const written = writeSavedAccounts(list);
  return sid ? written.filter((x) => !x.server_instance_id || x.server_instance_id === sid) : written;
}
