import React, { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowLeftRight,
  Bell,
  BellOff,
  CheckCheck,
  ChevronDown,
  ChevronRight,
  Crown,
  Keyboard,
  LogOut,
  MessageCircle,
  Minus,
  Moon,
  Phone,
  Pin,
  Plus,
  Radio,
  RefreshCw,
  Search,
  Settings,
  Square,
  Sun,
  Trash2,
  UserPlus,
  Users,
  WifiOff,
  X,
  Zap,
} from 'lucide-react';
import {
  AccountSwitcherModal,
  QuickJumpModal,
  ShortcutsModal,
} from './components/app/AppOverlays';
import { IncomingCallOverlay } from './components/app/IncomingCallOverlay';
import {
  AddFriendModal,
  EditFriendModal,
  GroupJoinCreateModal,
  RecoveryKeyModal,
} from './components/app/SocialModals';
import { VoiceLobbyView } from './components/app/VoiceLobbyView';
import { Avatar } from './components/Avatar';
import { AuthView } from './components/AuthView';
import { ChatWorkspace } from './components/ChatWorkspace';
import type { DrawerTab } from './components/GroupDrawers';
import { UpdateModal } from './components/UpdateModal';
import {
  activityService,
  authService,
  chatService,
  clearConversationLocalMessages,
  clearSavedAccountToken,
  getAppVersion,
  getLocalMessages,
  groupService,
  hideToTray,
  isTauri,
  loadSavedAccounts,
  makeLocalScope,
  markLocalRecalled,
  minimizeWindow,
  playPingSound,
  playRingtonePulse,
  removeSavedAccount,
  saveMessagesLocally,
  searchAllLocalMessages,
  sendDesktopNotification,
  setDesktopUnreadState,
  toggleMaximizeWindow,
  updateLocalMessageMeta,
  upsertSavedAccount,
  wsClient,
  type GlobalLocalSearchHit,
  type SavedAccount,
  type WSPacket,
} from './services';

const ServerAdminCenter = lazy(() =>
  import('./components/ServerAdminCenter').then((m) => ({ default: m.ServerAdminCenter })),
);
const SettingsView = lazy(() =>
  import('./components/SettingsView').then((m) => ({ default: m.SettingsView })),
);
const VoiceBar = lazy(() =>
  import('./components/VoiceBar').then((m) => ({ default: m.VoiceBar })),
);
import type {
  AppRelease,
  ConversationSummary,
  FriendEntry,
  FriendRequest,
  Group,
  GroupJoinRequest,
  IncomingVoiceInvite,
  Message,
  User,
  UserPrefs,
  VoicePeer,
} from './types';
import { compareSemver, formatTime, localDateStr, mergeAnonymousPollVotes, safeParseJSON, statusLabel, upsertOrderedMessage } from './utils';

type NavSection = 'chats' | 'contacts' | 'voice' | 'admin' | 'settings';
type ChatFilter = 'all' | 'unread' | 'group' | 'dm';

const DEFAULT_PREFS: UserPrefs = {
  send_shortcut: 'enter',
  sound_enabled: true,
  desktop_notify: true,
  compress_images: true,
};

export function App() {
  const [user, setUser] = useState<User | null>(null);
  const [authNotice, setAuthNotice] = useState('');
  const [booting, setBooting] = useState(true);
  const [wsConnected, setWsConnected] = useState(false);
  const [showOfflineBanner, setShowOfflineBanner] = useState(false);
  const [nav, setNav] = useState<NavSection>('chats');
  const [chatFilter, setChatFilter] = useState<ChatFilter>('all');
  const [prefs, setPrefs] = useState<UserPrefs>(DEFAULT_PREFS);
  const [theme, setTheme] = useState<'system' | 'light' | 'dark'>(() => {
    return (localStorage.getItem('pc_theme') as any) || 'system';
  });

  const [conversations, setConversations] = useState<ConversationSummary[]>([]);
  const [friends, setFriends] = useState<FriendEntry[]>([]);
  const [friendRequests, setFriendRequests] = useState<FriendRequest[]>([]);
  const [pendingGroupRequests, setPendingGroupRequests] = useState<GroupJoinRequest[]>([]);
  const [groups, setGroups] = useState<Group[]>([]);
  const [searchQuery, setSearchQuery] = useState('');
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({});

  const [active, setActive] = useState<{ type: 'dm' | 'group'; id: number } | null>(null);
  const [activeGroup, setActiveGroup] = useState<Group | null>(null);
  const [messages, setMessages] = useState<Message[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [drawerTab, setDrawerTab] = useState<DrawerTab | null>(null);
  const [typingMap, setTypingMap] = useState<Record<string, string>>({});
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const pendingTimersRef = useRef<Map<string, number>>(new Map());

  // Resizable left conversation sidebar width (persisted)
  const [sidebarWidth, setSidebarWidth] = useState<number>(() => {
    const v = Number(localStorage.getItem('pc_sidebar_w'));
    return v >= 210 && v <= 440 ? v : 274;
  });
  const [draggingSidebar, setDraggingSidebar] = useState(false);
  const [convCtx, setConvCtx] = useState<{ x: number; y: number; conv: ConversationSummary } | null>(null);

  const [voiceRooms, setVoiceRooms] = useState<Record<string, VoicePeer[]>>({});
  const [joinedRoomId, setJoinedRoomId] = useState<string | null>(null);
  const [incomingInvite, setIncomingInvite] = useState<IncomingVoiceInvite | null>(null);

  const [toast, setToast] = useState<string | null>(null);
  const toastTimerRef = useRef<number | null>(null);
  const sidebarDragCleanupRef = useRef<(() => void) | null>(null);
  const refreshInFlightRef = useRef(false);
  const refreshQueuedRef = useRef(false);
  const [filesVersion, setFilesVersion] = useState(0);
  const [activitiesVersion, setActivitiesVersion] = useState(0);
  const [announcementsVersion, setAnnouncementsVersion] = useState(0);
  const [membersVersion, setMembersVersion] = useState(0);
  const [modulesVersion, setModulesVersion] = useState(0);
  const [botsVersion, setBotsVersion] = useState(0);
  const [appVersion, setAppVersion] = useState('3.16.0');
  const [serverInstanceId, setServerInstanceId] = useState<string>(() => localStorage.getItem('pc_server_instance_id') || '');
  const [availableUpdate, setAvailableUpdate] = useState<AppRelease | null>(null);
  const [showUpdateModal, setShowUpdateModal] = useState(false);
  const [regRecoveryKey, setRegRecoveryKey] = useState('');
  const [showAccountSwitcher, setShowAccountSwitcher] = useState(false);
  const [savedAccounts, setSavedAccounts] = useState<SavedAccount[]>(() => loadSavedAccounts());
  const [switchingAccount, setSwitchingAccount] = useState('');
  const [prefillAccount, setPrefillAccount] = useState('');
  const loggingOutRef = useRef(false);

  // Modals
  const [showAddFriend, setShowAddFriend] = useState(false);
  const [showGroupModal, setShowGroupModal] = useState(false);
  const [showQuickJump, setShowQuickJump] = useState(false);
  const [showShortcuts, setShowShortcuts] = useState(false);
  const [quickJumpQuery, setQuickJumpQuery] = useState('');
  const [quickJumpIndex, setQuickJumpIndex] = useState(0);
  const [quickJumpMsgHits, setQuickJumpMsgHits] = useState<GlobalLocalSearchHit[]>([]);
  const [openUnreadCount, setOpenUnreadCount] = useState(0);
  const [jumpTarget, setJumpTarget] = useState<{ seq: number; serverId?: number; clientMsgId?: string } | null>(null);
  const [contactsOnlineOnly, setContactsOnlineOnly] = useState(false);
  const [editingFriend, setEditingFriend] = useState<FriendEntry | null>(null);

  const activeRef = useRef(active);
  activeRef.current = active;
  const userRef = useRef(user);
  userRef.current = user;
  const joinedRoomIdRef = useRef(joinedRoomId);
  joinedRoomIdRef.current = joinedRoomId;
  const incomingInviteRef = useRef(incomingInvite);
  incomingInviteRef.current = incomingInvite;
  const groupsRef = useRef(groups);
  groupsRef.current = groups;
  const conversationsRef = useRef(conversations);
  conversationsRef.current = conversations;
  const serverInstanceIdRef = useRef(serverInstanceId);
  serverInstanceIdRef.current = serverInstanceId;
  const localScope = user ? makeLocalScope(serverInstanceId, user.id) : '';
  const localScopeRef = useRef(localScope);
  localScopeRef.current = localScope;
  const prefsRef = useRef(prefs);
  prefsRef.current = prefs;
  const ensuredCheckinRef = useRef<{ groupId: number; localDay: string }>({ groupId: 0, localDay: '' });
  const typingTimersRef = useRef<Map<string, number>>(new Map());
  const appVersionRef = useRef(appVersion);
  appVersionRef.current = appVersion;

  const rememberServerInstance = useCallback((sid?: string) => {
    const clean = (sid || '').trim();
    if (!clean) return;
    setServerInstanceId(clean);
    localStorage.setItem('pc_server_instance_id', clean);
    if (userRef.current) {
      localScopeRef.current = makeLocalScope(clean, userRef.current.id);
    }
  }, []);

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    if (toastTimerRef.current) window.clearTimeout(toastTimerRef.current);
    toastTimerRef.current = window.setTimeout(() => setToast(null), 3200);
  }, []);

  const checkForUpdates = useCallback(async (manual = false) => {
    try {
      const ver = await getAppVersion(appVersionRef.current);
      setAppVersion(ver);
      const res = await authService.checkUpdate(ver, 'windows-x64');
      if (res.has_update && res.release) {
        setAvailableUpdate(res.release);
        const skipped = localStorage.getItem('pc_skipped_update_ver');
        if (manual || res.release.mandatory || skipped !== res.release.version) {
          setShowUpdateModal(true);
        }
      } else {
        setAvailableUpdate(null);
        if (manual) showToast(`当前已是最新版本（V${ver}）`);
      }
    } catch {
      if (manual) showToast('检查更新失败，请确认服务端可连通');
    }
  }, [showToast]);

  useEffect(() => {
    checkForUpdates(false);
  }, [checkForUpdates]);

  // Suppress native browser right-click menu outside editable fields (real PC desktop feel)
  useEffect(() => {
    const onCtx = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || target?.isContentEditable) return;
      e.preventDefault();
    };
    const closeMenus = () => setConvCtx(null);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setConvCtx(null);
        setShowQuickJump(false);
        setShowShortcuts(false);
      }
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k' && userRef.current) {
        e.preventDefault();
        setShowShortcuts(false);
        setQuickJumpQuery('');
        setQuickJumpIndex(0);
        setShowQuickJump((v) => !v);
      }
      if ((e.ctrlKey || e.metaKey) && e.key === '/' && userRef.current) {
        e.preventDefault();
        setShowQuickJump(false);
        setShowShortcuts((v) => !v);
      }
    };
    window.addEventListener('contextmenu', onCtx);
    window.addEventListener('click', closeMenus);
    window.addEventListener('blur', closeMenus);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('contextmenu', onCtx);
      window.removeEventListener('click', closeMenus);
      window.removeEventListener('blur', closeMenus);
      window.removeEventListener('keydown', onKey);
    };
  }, []);

  useEffect(() => {
    return () => {
      sidebarDragCleanupRef.current?.();
      sidebarDragCleanupRef.current = null;
    };
  }, []);

  const startSidebarDrag = (e: React.MouseEvent) => {
    e.preventDefault();
    sidebarDragCleanupRef.current?.();
    const startX = e.clientX;
    const startW = sidebarWidth;
    let latest = startW;
    setDraggingSidebar(true);
    const onMove = (ev: MouseEvent) => {
      latest = Math.max(210, Math.min(440, startW + (ev.clientX - startX)));
      setSidebarWidth(latest);
    };
    const cleanup = () => {
      setDraggingSidebar(false);
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
      if (sidebarDragCleanupRef.current === cleanup) sidebarDragCleanupRef.current = null;
    };
    const onUp = () => {
      localStorage.setItem('pc_sidebar_w', String(latest));
      cleanup();
    };
    sidebarDragCleanupRef.current = cleanup;
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  };

  useEffect(() => {
    const root = document.documentElement;
    if (theme === 'system') root.removeAttribute('data-theme');
    else root.setAttribute('data-theme', theme);
    localStorage.setItem('pc_theme', theme);
  }, [theme]);

  useEffect(() => {
    const onExpired = () => {
      if (loggingOutRef.current) return;
      const curTok = authService.getToken();
      const curAcc = userRef.current?.account || '';
      if (curAcc) setSavedAccounts(clearSavedAccountToken(curAcc, serverInstanceIdRef.current));
      wsClient.disconnect();
      authService.clearToken(curTok);
      setShowAccountSwitcher(false);
      setUser(null);
      setActive(null);
      setActiveGroup(null);
      setJoinedRoomId(null);
      setIncomingInvite(null);
      setConversations([]);
      setFriends([]);
      setGroups([]);
      const msg = '登录已过期或账号已在其他设备登录，请重新登录';
      setAuthNotice(msg);
      showToast(msg);
    };
    authService.setUnauthorizedHandler(onExpired);
    return () => authService.setUnauthorizedHandler(null);
  }, [showToast]);

  useEffect(() => {
    const tok = authService.getToken();
    if (!tok) {
      setBooting(false);
      return;
    }
    authService.me()
      .then((d) => {
        loggingOutRef.current = false;
        if (d.server_instance_id) rememberServerInstance(d.server_instance_id);
        setUser(d.user);
        setSavedAccounts(upsertSavedAccount(d.user, tok, d.server_instance_id || serverInstanceId));
        const p = safeParseJSON<Partial<UserPrefs>>(d.user.settings_json);
        if (p) setPrefs({ ...DEFAULT_PREFS, ...p });
      })
      .catch(() => authService.clearToken())
      .finally(() => setBooting(false));
  }, [rememberServerInstance]);

  const refreshAll = useCallback(async () => {
    const startUid = userRef.current?.id;
    const startScope = localScopeRef.current;
    if (!startUid) return;
    if (refreshInFlightRef.current) {
      refreshQueuedRef.current = true;
      return;
    }
    refreshInFlightRef.current = true;
    try {
      const [conv, fr, reqs, gr, rooms, grpReqs] = await Promise.all([
        chatService.listConversations(),
        chatService.listFriends(),
        chatService.listFriendRequests(),
        groupService.list(),
        chatService.listVoiceRooms(),
        groupService.listMyPendingRequests().catch(() => ({ requests: [] })),
      ]);
      if (userRef.current?.id !== startUid || localScopeRef.current !== startScope) return;
      setConversations(conv.conversations || []);
      setFriends(fr.friends || []);
      setFriendRequests(reqs.requests || []);
      setGroups(gr.groups || []);
      setVoiceRooms(rooms.rooms || {});
      setPendingGroupRequests(grpReqs.requests || []);
    } catch {
      // ignore transient errors
    } finally {
      refreshInFlightRef.current = false;
      if (refreshQueuedRef.current && userRef.current) {
        refreshQueuedRef.current = false;
        void refreshAll();
      }
    }
  }, []);

  const loadGroupDetail = useCallback(async (gid: number) => {
    try {
      const res = await groupService.getDetail(gid);
      if (activeRef.current?.type !== 'group' || activeRef.current?.id !== gid) return;
      setActiveGroup(res.group);
    } catch {
      if (activeRef.current?.type !== 'group' || activeRef.current?.id !== gid) return;
      setActiveGroup(null);
    }
  }, []);

  const ensureDailyCheckinCard = useCallback(async (gid: number) => {
    const curUser = userRef.current;
    if (!curUser) return;
    ensuredCheckinRef.current = { groupId: gid, localDay: localDateStr() };
    try {
      const res = await activityService.ensureDailyCheckinCard(gid);
      const msg = res?.message;
      if (res?.created && msg && msg.id > 0) {
        await saveMessagesLocally(localScopeRef.current, curUser.id, [msg]);
        if (activeRef.current?.type === 'group' && activeRef.current?.id === gid) {
          setMessages((prev) => upsertOrderedMessage(prev, msg));
        }
      }
    } catch {
      // ignore transient network errors when entering group
    }
  }, []);

  const mergePreservingUnsent = (prev: Message[], incoming: Message[]) => {
    const map = new Map<string, Message>();
    incoming.forEach((m) => map.set(m.client_msg_id || String(m.id), m));
    prev.forEach((m) => {
      if (m.id < 0) {
        const k = m.client_msg_id || String(m.id);
        if (!map.has(k)) map.set(k, m);
      }
    });
    return Array.from(map.values()).sort((a, b) => a.created_at - b.created_at || a.id - b.id);
  };

  const loadMessages = useCallback(async (targetType: 'dm' | 'group', targetId: number, beforeId = 0, beforeCreatedAt = 0) => {
    const curUser = userRef.current;
    const scope = localScopeRef.current;
    if (!curUser || !scope) return;
    const ck = `${targetType}:${targetId}`;
    const grp = targetType === 'group' ? groupsRef.current.find((g) => g.id === targetId) : undefined;
    const minTs = grp?.created_at ? Math.max(0, grp.created_at - 60) : 0;
    // Immediately render latest bounded IndexedDB slice scoped strictly by (server_instance_id, user_id, conv_key)
    let localHasMore = false;
    if (beforeId === 0 && beforeCreatedAt === 0) {
      const cached = await getLocalMessages(scope, ck, minTs, 250);
      if (activeRef.current?.type !== targetType || activeRef.current?.id !== targetId) return;
      localHasMore = cached.hasMoreLocal;
      if (cached.messages.length > 0) {
        setMessages((prev) => mergePreservingUnsent(prev, cached.messages));
        setHasMore(localHasMore);
      }
    }
    try {
      const serverList = beforeId > 0 || beforeCreatedAt === 0
        ? (await chatService.listMessages(targetType, targetId, 50, beforeId)).messages || []
        : [];
      // Guard against fast conversation switching race condition
      if (activeRef.current?.type !== targetType || activeRef.current?.id !== targetId) return;
      if (serverList.length > 0) await saveMessagesLocally(scope, curUser.id, serverList);
      if (activeRef.current?.type !== targetType || activeRef.current?.id !== targetId) return;

      if (beforeId > 0 || beforeCreatedAt > 0) {
        const olderLocal = beforeCreatedAt > 0
          ? await getLocalMessages(scope, ck, minTs, 100, beforeCreatedAt)
          : { messages: [], hasMoreLocal: false };
        if (activeRef.current?.type !== targetType || activeRef.current?.id !== targetId) return;
        setHasMore(serverList.length >= 50 || olderLocal.hasMoreLocal);
        setMessages((prev) => {
          const map = new Map<string, Message>();
          [...olderLocal.messages, ...serverList, ...prev].forEach((m) => map.set(m.client_msg_id || String(m.id), m));
          return Array.from(map.values()).sort((a, b) => a.created_at - b.created_at || a.id - b.id);
        });
      } else {
        const merged = await getLocalMessages(scope, ck, minTs, 250);
        if (activeRef.current?.type !== targetType || activeRef.current?.id !== targetId) return;
        setHasMore(serverList.length >= 50 || merged.hasMoreLocal);
        setMessages((prev) => mergePreservingUnsent(prev, merged.messages.length ? merged.messages : serverList));
        if (serverList.length > 0) {
          const lastId = serverList[serverList.length - 1].id;
          chatService.markRead(targetType, targetId, lastId).catch(() => {});
          setConversations((prev) =>
            prev.map((c) => (c.target_type === targetType && c.target_id === targetId ? { ...c, unread_count: 0 } : c)),
          );
        }
      }
    } catch {
      // Offline fallback: still allow paging older local IndexedDB history
      if (beforeCreatedAt > 0) {
        const olderLocal = await getLocalMessages(scope, ck, minTs, 100, beforeCreatedAt);
        if (activeRef.current?.type !== targetType || activeRef.current?.id !== targetId) return;
        setHasMore(olderLocal.hasMoreLocal);
        if (olderLocal.messages.length > 0) {
          setMessages((prev) => {
            const map = new Map<string, Message>();
            [...olderLocal.messages, ...prev].forEach((m) => map.set(m.client_msg_id || String(m.id), m));
            return Array.from(map.values()).sort((a, b) => a.created_at - b.created_at || a.id - b.id);
          });
        }
      }
    }
  }, []);

  useEffect(() => {
    if (!user) return;
    let wsHasWelcomed = false;
    refreshAll();
    const unsubStatus = wsClient.onStatus(setWsConnected);
    const unsubPkt = wsClient.onPacket((pkt: WSPacket) => {
      const curActive = activeRef.current;
      const curUser = userRef.current;
      if (!curUser) return;

      switch (pkt.type) {
        case 'sys.welcome': {
          if (pkt.payload?.active_voice_rooms) setVoiceRooms(pkt.payload.active_voice_rooms);
          if (wsHasWelcomed) {
            // Reconnected after disconnect: silently resync conversations, missed messages, and group state
            refreshAll();
            if (curActive) {
              loadMessages(curActive.type, curActive.id, 0).catch(() => {});
              if (curActive.type === 'group') loadGroupDetail(curActive.id);
            }
          }
          wsHasWelcomed = true;
          break;
        }
        case 'msg.ack': {
          const m: Message = pkt.payload?.message;
          if (!m) break;
          const pt = pendingTimersRef.current.get(m.client_msg_id);
          if (pt) {
            window.clearTimeout(pt);
            pendingTimersRef.current.delete(m.client_msg_id);
          }
          saveMessagesLocally(localScopeRef.current, curUser.id, [m]);
          setMessages((prev) => {
            const idx = prev.findIndex((x) => x.client_msg_id === m.client_msg_id);
            if (idx >= 0) {
              const copy = [...prev];
              copy[idx] = { ...m, send_failed: false, send_error: undefined };
              return copy;
            }
            return prev;
          });
          break;
        }
        case 'msg.deliver': {
          const m: Message = pkt.payload;
          if (!m) break;
          saveMessagesLocally(localScopeRef.current, curUser.id, [m]);
          const convKey =
            m.target_type === 'group'
              ? { type: 'group' as const, id: m.target_id }
              : { type: 'dm' as const, id: m.sender_id === curUser.id ? m.target_id : m.sender_id };
          const isOpen = curActive && curActive.type === convKey.type && curActive.id === convKey.id;
          const isFromOther = !(m.sender_kind === 'user' && m.sender_id === curUser.id);

          if (isOpen) {
            setMessages((prev) => upsertOrderedMessage(prev, m));
            chatService.markRead(convKey.type, convKey.id, m.id).catch(() => {});
          }

          setConversations((prev) => {
            const idx = prev.findIndex((c) => c.target_type === convKey.type && c.target_id === convKey.id);
            if (idx === -1) {
              refreshAll();
              return prev;
            }
            const targetConv = prev[idx];
            const updated = [...prev];
            const item = { ...targetConv, last_message: m };
            if (!isOpen && isFromOther) item.unread_count = (item.unread_count || 0) + 1;
            updated.splice(idx, 1);
            updated.unshift(item);
            if (isFromOther && !targetConv.muted) {
              const nextTotal = updated.reduce((s, c) => s + (c.muted ? 0 : c.unread_count || 0), 0);
              if (!isOpen || document.hidden || !document.hasFocus()) {
                setDesktopUnreadState(nextTotal, true);
              }
              if (prefsRef.current.sound_enabled && (!isOpen || document.hidden)) playPingSound();
              if (prefsRef.current.desktop_notify && (document.hidden || !isOpen)) {
                sendDesktopNotification(
                  m.sender_name || targetConv.title,
                  m.kind === 'text' || m.kind === 'dice' || m.kind === 'rps'
                    ? m.body
                    : m.kind === 'checkin'
                    ? '每日群签到'
                    : m.kind === 'poll'
                    ? '群投票'
                    : m.kind === 'raffle'
                    ? '群抽奖'
                    : m.kind === 'card'
                    ? `[互动卡片] ${m.body}`
                    : `[${m.kind}]`,
                );
              }
            }
            return updated;
          });
          break;
        }
        case 'chat.read': {
          const { target_type, target_id, last_read_msg_id } = pkt.payload || {};
          if (target_type === 'dm') {
            setConversations((prev) =>
              prev.map((c) => (c.target_type === 'dm' && c.target_id === target_id ? { ...c, peer_read_id: Math.max(c.peer_read_id || 0, last_read_msg_id || 0) } : c)),
            );
          }
          break;
        }
        case 'self.read': {
          const { target_type, target_id } = pkt.payload || {};
          if (target_type && target_id) {
            setConversations((prev) =>
              prev.map((c) => (c.target_type === target_type && c.target_id === target_id ? { ...c, unread_count: 0 } : c)),
            );
          }
          break;
        }
        case 'msg.recalled': {
          const mid = Number(pkt.payload?.message_id || 0);
          if (mid > 0) {
            markLocalRecalled(localScopeRef.current, mid);
            setMessages((prev) => prev.map((m) => (m.id === mid ? { ...m, recalled: true, body: '', meta_json: '{}' } : m)));
            setConversations((prev) =>
              prev.map((c) => {
                if (c.last_message?.id !== mid) return c;
                const isOpen = curActive?.type === c.target_type && curActive.id === c.target_id;
                const fromOther = !(c.last_message.sender_kind === 'user' && c.last_message.sender_id === curUser.id);
                return {
                  ...c,
                  last_message: { ...c.last_message, recalled: true, body: '', meta_json: '{}' },
                  unread_count: !isOpen && fromOther ? Math.max(0, (c.unread_count || 0) - 1) : c.unread_count,
                };
              }),
            );
          }
          break;
        }
        case 'poll.updated': {
          const { message_id, poll } = pkt.payload || {};
          setActivitiesVersion((v) => v + 1);
          if (!poll) break;
          if (message_id) {
            let finalMeta = JSON.stringify({ poll });
            setMessages((prev) =>
              prev.map((m) => {
                if (m.id !== message_id) return m;
                const merged = mergeAnonymousPollVotes(m.meta_json, poll, curUser.id);
                finalMeta = JSON.stringify({ poll: merged });
                return { ...m, meta_json: finalMeta };
              }),
            );
            updateLocalMessageMeta(localScopeRef.current, message_id, finalMeta);
          }
          break;
        }
        case 'raffle.updated': {
          const { message_id, raffle } = pkt.payload || {};
          setActivitiesVersion((v) => v + 1);
          if (!raffle) break;
          const metaStr = JSON.stringify({ raffle });
          if (message_id) updateLocalMessageMeta(localScopeRef.current, message_id, metaStr);
          setMessages((prev) => prev.map((m) => (m.id === message_id ? { ...m, meta_json: metaStr } : m)));
          break;
        }
        case 'checkin.updated': {
          const { message_id, card } = pkt.payload || {};
          setActivitiesVersion((v) => v + 1);
          if (card && message_id) {
            const metaStr = JSON.stringify({ checkin: card });
            updateLocalMessageMeta(localScopeRef.current, message_id, metaStr);
            setMessages((prev) => prev.map((m) => (m.id === message_id ? { ...m, meta_json: metaStr } : m)));
          }
          break;
        }
        case 'card.updated': {
          const { message_id, card } = pkt.payload || {};
          if (card && message_id) {
            const metaStr = JSON.stringify({ card });
            const nextTitle = card.title || '';
            updateLocalMessageMeta(localScopeRef.current, message_id, metaStr, nextTitle || undefined);
            setMessages((prev) =>
              prev.map((m) => (m.id === message_id ? { ...m, body: nextTitle || m.body, meta_json: metaStr } : m)),
            );
            setConversations((prev) =>
              prev.map((c) =>
                c.last_message && c.last_message.id === message_id
                  ? { ...c, last_message: { ...c.last_message, body: nextTitle || c.last_message.body, meta_json: metaStr } }
                  : c,
              ),
            );
          }
          break;
        }
        case 'chat.typing': {
          const p = pkt.payload;
          if (!p) break;
          const k = `${p.target_type}:${p.target_id}`;
          setTypingMap((prev) => ({ ...prev, [k]: `${p.nickname} 正在输入…` }));
          const prevTid = typingTimersRef.current.get(k);
          if (prevTid) window.clearTimeout(prevTid);
          const tid = window.setTimeout(() => {
            typingTimersRef.current.delete(k);
            setTypingMap((prev) => {
              const cp = { ...prev };
              delete cp[k];
              return cp;
            });
          }, 3000);
          typingTimersRef.current.set(k, tid);
          break;
        }
        case 'presence.update': {
          const { user_id, online, status } = pkt.payload || {};
          setFriends((prev) => prev.map((f) => (f.user_id === user_id ? { ...f, online, status } : f)));
          setConversations((prev) => prev.map((c) => (c.target_type === 'dm' && c.target_id === user_id ? { ...c, online, status } : c)));
          break;
        }
        case 'friend.request': {
          showToast('收到新的好友申请');
          if (prefsRef.current.sound_enabled) playPingSound();
          refreshAll();
          break;
        }
        case 'friend.updated': {
          const remId = Number(pkt.payload?.removed_id || 0);
          const curUid = userRef.current?.id || 0;
          if (remId > 0 && curUid > 0) {
            const dmRoom = `dm:${Math.min(curUid, remId)}-${Math.max(curUid, remId)}`;
            setJoinedRoomId((prev) => (prev === dmRoom ? null : prev));
          }
          refreshAll();
          break;
        }
        case 'group.event': {
          const p = pkt.payload || {};
          if (p.kind === 'updated' && p.group && p.group_id) {
            const ug = p.group as Partial<Group>;
            setGroups((prev) =>
              prev.map((g) =>
                g.id === p.group_id
                  ? { ...g, ...ug, my_role: g.my_role, invite_code: g.invite_code }
                  : g,
              ),
            );
            setConversations((prev) =>
              prev.map((c) =>
                c.target_type === 'group' && c.target_id === p.group_id
                  ? {
                      ...c,
                      title: ug.name ?? c.title,
                      avatar_url: ug.avatar_url ?? c.avatar_url,
                      subtitle: ug.description ?? c.subtitle,
                      member_count: ug.member_count ?? c.member_count,
                    }
                  : c,
              ),
            );
            if (curActive?.type === 'group' && curActive.id === p.group_id) {
              setActiveGroup((prev) =>
                prev && prev.id === p.group_id
                  ? { ...prev, ...ug, my_role: prev.my_role, invite_code: prev.invite_code }
                  : prev,
              );
            }
          }
          refreshAll();
          if (
            p.kind === 'join_request' ||
            p.kind === 'join_requests_updated' ||
            p.kind === 'members_updated' ||
            p.kind === 'member_joined' ||
            p.kind === 'member_left'
          ) {
            setMembersVersion((v) => v + 1);
          }
          if (p.kind === 'join_request') {
            const msg = `${p.applicant_name || '有新用户'} 申请加入群聊「${p.group_name || ''}」`;
            showToast(msg);
            if (prefsRef.current.sound_enabled) playPingSound();
            if (prefsRef.current.desktop_notify) {
              sendDesktopNotification('新的入群审批', msg);
            }
          } else if (p.kind === 'join_request_handled') {
            showToast(
              p.accepted
                ? `你的入群申请已通过，已加入「${p.group_name || '群聊'}」`
                : `加入「${p.group_name || '群聊'}」的申请未被通过`,
            );
          }
          if (p.group_id && (p.kind === 'dissolved' || p.kind === 'kicked' || p.kind === 'left')) {
            setJoinedRoomId((prev) => (prev === `group:${p.group_id}` ? null : prev));
          }
          if (p.group_id && (p.kind === 'dissolved' || p.kind === 'kicked' || p.kind === 'left' || p.kind === 'messages_cleared')) {
            clearConversationLocalMessages(localScopeRef.current, `group:${p.group_id}`);
          }
          if (p.kind === 'modules_updated') {
            setModulesVersion((v) => v + 1);
          }
          if (p.kind === 'bots_updated') {
            setBotsVersion((v) => v + 1);
          }
          if (p.kind === 'points_updated') {
            setActivitiesVersion((v) => v + 1);
          }
          if (curActive?.type === 'group' && curActive.id === p.group_id) {
            if (p.kind === 'dissolved' || p.kind === 'kicked' || p.kind === 'left') {
              setActive(null);
              setActiveGroup(null);
              setDrawerTab(null);
              showToast(p.kind === 'dissolved' ? '该群已被解散' : p.kind === 'kicked' ? '你已被移出群聊' : '已退出该群聊');
            } else if (p.kind === 'files_updated') {
              setFilesVersion((v) => v + 1);
            } else if (p.kind === 'announcements_updated') {
              setAnnouncementsVersion((v) => v + 1);
              loadGroupDetail(p.group_id);
            } else if (p.kind === 'messages_cleared') {
              setMessages([]);
              showToast('群主已清空本群聊天记录');
            } else if (p.kind !== 'modules_updated' && p.kind !== 'bots_updated' && p.kind !== 'points_updated') {
              loadGroupDetail(p.group_id);
            }
          } else if (p.kind === 'announcements_updated') {
            setAnnouncementsVersion((v) => v + 1);
          }
          break;
        }
        case 'rtc.room_state': {
          const { room_id, peers } = pkt.payload || {};
          if (!room_id) break;
          setVoiceRooms((prev) => {
            const cp = { ...prev };
            if (!peers || peers.length === 0) delete cp[room_id];
            else cp[room_id] = peers;
            return cp;
          });
          if ((!peers || peers.length === 0) && incomingInviteRef.current?.room_id === room_id) {
            setIncomingInvite(null);
          }
          break;
        }
        case 'rtc.invite': {
          const inv = pkt.payload as IncomingVoiceInvite | undefined;
          if (!inv?.room_id || !inv.from_user) break;
          if (joinedRoomIdRef.current === inv.room_id) break;
          setIncomingInvite(inv);
          setDesktopUnreadState(1, true);
          if (prefsRef.current.desktop_notify) {
            sendDesktopNotification('语音通话来电', `${inv.from_user.nickname} 邀请你进行语音通话`);
          }
          break;
        }
        case 'rtc.invite_dismiss': {
          const rid = pkt.payload?.room_id;
          if (rid && incomingInviteRef.current?.room_id === rid) {
            setIncomingInvite(null);
          }
          break;
        }
        case 'rtc.reject': {
          const { room_id, from_name } = pkt.payload || {};
          if (room_id && joinedRoomIdRef.current === room_id) {
            setJoinedRoomId(null);
            showToast(`${from_name || '对方'} 拒绝了语音通话`);
          }
          break;
        }
        case 'sys.kick': {
          if (loggingOutRef.current) break;
          const curTok = authService.getToken();
          const curAcc = userRef.current?.account || '';
          if (curAcc) setSavedAccounts(clearSavedAccountToken(curAcc, serverInstanceIdRef.current));
          const msg = pkt.payload?.message || '账号已在其他设备或窗口登录，当前会话已下线';
          wsClient.disconnect();
          authService.clearToken(curTok);
          setShowAccountSwitcher(false);
          setUser(null);
          setActive(null);
          setActiveGroup(null);
          setJoinedRoomId(null);
          setIncomingInvite(null);
          setConversations([]);
          setFriends([]);
          setGroups([]);
          setAuthNotice(msg);
          showToast(msg);
          break;
        }
        case 'app.update': {
          const rel: AppRelease | undefined = pkt.payload?.release;
          if (!rel || !rel.version) break;
          if (compareSemver(rel.version, appVersionRef.current) > 0) {
            setAvailableUpdate(rel);
            const skipped = localStorage.getItem('pc_skipped_update_ver');
            if (rel.mandatory || skipped !== rel.version) {
              setShowUpdateModal(true);
              if (prefsRef.current.sound_enabled) playPingSound();
              if (prefsRef.current.desktop_notify && document.hidden) {
                sendDesktopNotification(`发现新版本 V${rel.version}`, rel.title);
              }
              showToast(`发现新版本 V${rel.version}：${rel.title}`);
            }
          }
          break;
        }
        case 'sys.error': {
          const errText = pkt.payload?.message || '发送失败';
          if (pkt.id) {
            const pt = pendingTimersRef.current.get(pkt.id);
            if (pt) {
              window.clearTimeout(pt);
              pendingTimersRef.current.delete(pkt.id);
            }
            setMessages((prev) =>
              prev.map((m) =>
                m.client_msg_id === pkt.id && m.id < 0
                  ? { ...m, send_failed: true, send_error: errText }
                  : m,
              ),
            );
          }
          if (pkt.payload?.message) showToast(pkt.payload.message);
          break;
        }
      }
    });
    wsClient.connect();
    const onOnline = () => wsClient.reconnectNow();
    const onWake = () => {
      if (!document.hidden) wsClient.checkAlive();
    };
    window.addEventListener('online', onOnline);
    window.addEventListener('focus', onWake);
    document.addEventListener('visibilitychange', onWake);
    return () => {
      window.removeEventListener('online', onOnline);
      window.removeEventListener('focus', onWake);
      document.removeEventListener('visibilitychange', onWake);
      typingTimersRef.current.forEach((t) => window.clearTimeout(t));
      typingTimersRef.current.clear();
      unsubStatus();
      unsubPkt();
      wsClient.disconnect();
    };
  }, [user?.id, refreshAll, loadMessages, loadGroupDetail, showToast]);

  const openConversation = useCallback(
    (type: 'dm' | 'group', id: number, targetMsg?: { serverId?: number; clientMsgId?: string }) => {
      const existing = conversationsRef.current.find((c) => c.target_type === type && c.target_id === id);
      const isSame = activeRef.current?.type === type && activeRef.current?.id === id;
      setNav('chats');
      if (!isSame) {
        setOpenUnreadCount(existing?.unread_count || 0);
        setActive({ type, id });
        setDrawerTab(null);
        setMessages([]);
        loadMessages(type, id, 0);
        if (type === 'group') {
          loadGroupDetail(id);
          ensureDailyCheckinCard(id);
        } else {
          setActiveGroup(null);
        }
      }
      if (targetMsg) {
        setJumpTarget({ seq: Date.now() + Math.random(), serverId: targetMsg.serverId, clientMsgId: targetMsg.clientMsgId });
      }
    },
    [loadMessages, loadGroupDetail, ensureDailyCheckinCard],
  );

  // If user keeps a group open across midnight, auto-send the new day's check-in card
  useEffect(() => {
    if (!user || active?.type !== 'group') return;
    const gid = active.id;
    const checkRollover = () => {
      const today = localDateStr();
      if (ensuredCheckinRef.current.groupId !== gid || ensuredCheckinRef.current.localDay !== today) {
        ensureDailyCheckinCard(gid);
      }
    };
    const timer = window.setInterval(checkRollover, 60_000);
    window.addEventListener('focus', checkRollover);
    document.addEventListener('visibilitychange', checkRollover);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener('focus', checkRollover);
      document.removeEventListener('visibilitychange', checkRollover);
    };
  }, [user, active?.type, active?.id, ensureDailyCheckinCard]);

  const toggleConvMeta = async (c: ConversationSummary, field: 'pinned' | 'muted') => {
    const val = !c[field];
    try {
      await chatService.updateConversationMeta({ target_type: c.target_type, target_id: c.target_id, [field]: val });
      setConversations((prev) =>
        prev.map((x) => (x.target_type === c.target_type && x.target_id === c.target_id ? { ...x, [field]: val } : x)),
      );
      showToast(field === 'pinned' ? (val ? '已置顶会话' : '已取消置顶') : val ? '已开启免打扰' : '已恢复提醒');
    } catch (err: any) {
      showToast(err.message);
    }
  };

  const resetSessionUIState = () => {
    pendingTimersRef.current.forEach((t) => window.clearTimeout(t));
    pendingTimersRef.current.clear();
    typingTimersRef.current.forEach((t) => window.clearTimeout(t));
    typingTimersRef.current.clear();
    setActive(null);
    setActiveGroup(null);
    setMessages([]);
    setHasMore(false);
    setOpenUnreadCount(0);
    setJumpTarget(null);
    setJoinedRoomId(null);
    setIncomingInvite(null);
    setDrawerTab(null);
    setVoiceRooms({});
    setTypingMap({});
    setDrafts({});
    setNav('chats');
    setConversations([]);
    setFriends([]);
    setFriendRequests([]);
    setPendingGroupRequests([]);
    setGroups([]);
    ensuredCheckinRef.current = { groupId: 0, localDay: '' };
  };

  const scheduleSendTimeout = useCallback((clientMsgId: string) => {
    const prevTimer = pendingTimersRef.current.get(clientMsgId);
    if (prevTimer) window.clearTimeout(prevTimer);
    const tid = window.setTimeout(() => {
      pendingTimersRef.current.delete(clientMsgId);
      setMessages((prev) =>
        prev.map((m) =>
          m.client_msg_id === clientMsgId && m.id < 0
            ? { ...m, send_failed: true, send_error: '发送超时，点击重发' }
            : m,
        ),
      );
    }, 8000);
    pendingTimersRef.current.set(clientMsgId, tid);
  }, []);

  const handleLogout = async () => {
    loggingOutRef.current = true;
    const curTok = authService.getToken();
    const curAcc = userRef.current?.account || '';
    // Disconnect WebSocket BEFORE calling /api/auth/logout so server KickBySessionHash never triggers false kick banner
    wsClient.disconnect();
    try {
      await authService.logout();
    } catch {
      // ignore network error on logout
    }
    if (curAcc) setSavedAccounts(clearSavedAccountToken(curAcc));
    authService.clearToken(curTok);
    setShowAccountSwitcher(false);
    setAuthNotice('');
    setPrefillAccount('');
    setUser(null);
    resetSessionUIState();
  };

  // Keep current account's session token in local vault so user can switch back in 1 click
  const openAddAccountLogin = () => {
    loggingOutRef.current = true;
    const curTok = authService.getToken();
    if (userRef.current && curTok) {
      setSavedAccounts(upsertSavedAccount(userRef.current, curTok, serverInstanceIdRef.current));
    }
    wsClient.disconnect();
    authService.clearToken();
    setShowAccountSwitcher(false);
    setAuthNotice('');
    setPrefillAccount('');
    setUser(null);
    resetSessionUIState();
  };

  const quickSwitchToSavedAccount = async (target: SavedAccount) => {
    if (userRef.current && target.account === userRef.current.account) {
      setShowAccountSwitcher(false);
      return;
    }
    // Preserve current account token in vault before switching away
    const prevTok = authService.getToken();
    if (userRef.current && prevTok) {
      setSavedAccounts(upsertSavedAccount(userRef.current, prevTok, serverInstanceIdRef.current));
    }
    if (!target.token) {
      loggingOutRef.current = true;
      wsClient.disconnect();
      authService.clearToken();
      setShowAccountSwitcher(false);
      setAuthNotice('');
      setPrefillAccount(target.account);
      setUser(null);
      resetSessionUIState();
      return;
    }

    setSwitchingAccount(target.account);
    loggingOutRef.current = true;
    wsClient.disconnect();
    authService.setToken(target.token, isTauri());
    try {
      const res = await authService.me();
      const sid = res.server_instance_id || serverInstanceIdRef.current;
      if (res.server_instance_id) rememberServerInstance(res.server_instance_id);
      resetSessionUIState();
      setShowAccountSwitcher(false);
      setAuthNotice('');
      setPrefillAccount('');
      setSavedAccounts(upsertSavedAccount(res.user, target.token, sid));
      const p = safeParseJSON<Partial<UserPrefs>>(res.user.settings_json);
      setPrefs(p ? { ...DEFAULT_PREFS, ...p } : DEFAULT_PREFS);
      loggingOutRef.current = false;
      setUser(res.user);
      showToast(`已快速切换至 ${res.user.nickname}`);
    } catch {
      setSavedAccounts(clearSavedAccountToken(target.account, serverInstanceIdRef.current));
      authService.clearToken(target.token);
      setShowAccountSwitcher(false);
      setPrefillAccount(target.account);
      setUser(null);
      resetSessionUIState();
      setAuthNotice(`账号 @${target.account} 的快捷凭证已失效，请重新输入密码登录`);
    } finally {
      setSwitchingAccount('');
    }
  };

  const openAccountSwitcher = () => {
    setSavedAccounts(loadSavedAccounts(serverInstanceId));
    setShowAccountSwitcher(true);
  };

  const refreshMe = useCallback(async () => {
    try {
      const res = await authService.me();
      setUser(res.user);
      setSavedAccounts(upsertSavedAccount(res.user, authService.getToken() || undefined, serverInstanceIdRef.current));
      if (res.user.role !== 'superadmin' && nav === 'admin') {
        setNav('chats');
      }
    } catch {
      // ignore
    }
  }, [nav]);

  const activeConv = useMemo<ConversationSummary | null>(() => {
    if (!active) return null;
    const found = conversations.find((c) => c.target_type === active.type && c.target_id === active.id);
    if (found) return found;
    if (active.type === 'group' && activeGroup) {
      return {
        target_type: 'group',
        target_id: activeGroup.id,
        title: activeGroup.name,
        avatar_url: activeGroup.avatar_url,
        subtitle: activeGroup.description,
        unread_count: 0,
        member_count: activeGroup.member_count,
        group_no: activeGroup.group_no,
      };
    }
    return null;
  }, [active, conversations, activeGroup]);

  const filteredConversations = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return [...conversations]
      .filter((c) => {
        if (chatFilter === 'unread' && !(c.unread_count > 0)) return false;
        if (chatFilter === 'group' && c.target_type !== 'group') return false;
        if (chatFilter === 'dm' && c.target_type !== 'dm') return false;
        if (!q) return true;
        return (
          c.title.toLowerCase().includes(q) ||
          (c.group_no && c.group_no.includes(q))
        );
      })
      .sort((a, b) => {
        if (Boolean(a.pinned) !== Boolean(b.pinned)) return a.pinned ? -1 : 1;
        return (b.last_message?.created_at || 0) - (a.last_message?.created_at || 0);
      });
  }, [conversations, searchQuery, chatFilter]);

  const groupedFriends = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    const map = new Map<string, FriendEntry[]>();
    friends.forEach((f) => {
      if (contactsOnlineOnly && !f.online) return;
      if (q) {
        const match =
          f.nickname.toLowerCase().includes(q) ||
          (f.remark && f.remark.toLowerCase().includes(q));
        if (!match) return;
      }
      const gn = f.group_name || '默认好友';
      if (!map.has(gn)) map.set(gn, []);
      map.get(gn)!.push(f);
    });
    return Array.from(map.entries());
  }, [friends, searchQuery, contactsOnlineOnly]);

  const filteredContactGroups = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return groups;
    return groups.filter((g) => g.name.toLowerCase().includes(q) || g.group_no.includes(q));
  }, [groups, searchQuery]);

  const totalOnlineFriends = useMemo(() => friends.filter((f) => f.online).length, [friends]);

  // Global cross-conversation local message search inside Ctrl+K palette
  useEffect(() => {
    if (!showQuickJump || !localScope) {
      setQuickJumpMsgHits([]);
      return;
    }
    const q = quickJumpQuery.trim();
    if (!q) {
      setQuickJumpMsgHits([]);
      return;
    }
    let alive = true;
    const tid = window.setTimeout(() => {
      searchAllLocalMessages(localScope, q, 12)
        .then((hits) => {
          if (alive) setQuickJumpMsgHits(hits);
        })
        .catch(() => {
          if (alive) setQuickJumpMsgHits([]);
        });
    }, 100);
    return () => {
      alive = false;
      window.clearTimeout(tid);
    };
  }, [showQuickJump, quickJumpQuery, localScope]);

  const convTitleMap = useMemo(() => {
    const m = new Map<string, { title: string; avatar_url: string }>();
    groups.forEach((g) => m.set(`group:${g.id}`, { title: g.name, avatar_url: g.avatar_url }));
    friends.forEach((f) => m.set(`dm:${f.user_id}`, { title: f.remark || f.nickname, avatar_url: f.avatar_url }));
    conversations.forEach((c) => {
      const k = `${c.target_type}:${c.target_id}`;
      if (!m.has(k)) m.set(k, { title: c.title, avatar_url: c.avatar_url });
    });
    return m;
  }, [groups, friends, conversations]);

  const quickJumpItems = useMemo(() => {
    const q = quickJumpQuery.trim().toLowerCase();
    const list: { key: string; type: 'dm' | 'group'; id: number; title: string; sub: string; avatar_url: string; seed: string | number }[] = [];
    groups.forEach((g) => {
      list.push({
        key: `group:${g.id}`,
        type: 'group',
        id: g.id,
        title: g.name,
        sub: `群聊 · 群号 ${g.group_no} · ${g.member_count} 人`,
        avatar_url: g.avatar_url,
        seed: 'group' + g.id,
      });
    });
    friends.forEach((f) => {
      list.push({
        key: `dm:${f.user_id}`,
        type: 'dm',
        id: f.user_id,
        title: f.remark || f.nickname,
        sub: f.signature ? `好友 · ${f.signature}` : `好友 · ${statusLabel(f.status)}`,
        avatar_url: f.avatar_url,
        seed: f.user_id,
      });
    });
    if (!q) return list.slice(0, 12);
    return list.filter((it) => it.title.toLowerCase().includes(q) || it.sub.toLowerCase().includes(q)).slice(0, 12);
  }, [groups, friends, quickJumpQuery]);

  const totalUnread = conversations.reduce((sum, c) => sum + (c.muted ? 0 : c.unread_count || 0), 0);
  const totalUnreadRef = useRef(totalUnread);
  totalUnreadRef.current = totalUnread;
  const totalVoicePeers = Object.values(voiceRooms).reduce((sum, arr) => sum + arr.length, 0);

  useEffect(() => {
    document.title = totalUnread > 0 ? `(${totalUnread > 99 ? '99+' : totalUnread}) PrivateChat` : 'PrivateChat';
    setDesktopUnreadState(totalUnread, false);
  }, [totalUnread]);

  useEffect(() => {
    if (!user || wsConnected) {
      setShowOfflineBanner(false);
      return;
    }
    const tid = window.setTimeout(() => setShowOfflineBanner(true), 1800);
    return () => window.clearTimeout(tid);
  }, [user, wsConnected]);

  // Continuous ringtone & taskbar attention while an incoming DM voice call is ringing
  useEffect(() => {
    if (!incomingInvite) return;
    if (prefsRef.current.sound_enabled) {
      playRingtonePulse();
    }
    const tid = window.setInterval(() => {
      if (prefsRef.current.sound_enabled) {
        playRingtonePulse();
      }
      setDesktopUnreadState(Math.max(1, totalUnreadRef.current), true);
    }, 2200);
    return () => window.clearInterval(tid);
  }, [incomingInvite]);

  const markAllConversationsRead = useCallback(async () => {
    const unreadConvs = conversations.filter((c) => c.unread_count > 0 && c.last_message?.id && c.last_message.id > 0);
    setConversations((prev) => prev.map((c) => ({ ...c, unread_count: 0 })));
    await Promise.all(
      unreadConvs.map((c) => chatService.markRead(c.target_type, c.target_id, c.last_message!.id).catch(() => {})),
    );
    showToast('已将全部未读会话标为已读');
  }, [conversations, showToast]);

  const activeRoomId = active
    ? active.type === 'group'
      ? `group:${active.id}`
      : user
      ? `dm:${Math.min(user.id, active.id)}-${Math.max(user.id, active.id)}`
      : ''
    : '';

  const parseVoiceRoomTarget = useCallback(
    (rid: string): { type: 'group' | 'dm'; id: number; title: string } | null => {
      if (rid.startsWith('group:')) {
        const gid = Number(rid.slice(6));
        if (!gid) return null;
        const g = groups.find((x) => x.id === gid);
        return { type: 'group', id: gid, title: g?.name || `群聊 #${gid}` };
      }
      if (rid.startsWith('dm:') && user) {
        const parts = rid.slice(3).split('-').map(Number);
        if (parts.length !== 2 || !parts[0] || !parts[1]) return null;
        const peerId = parts[0] === user.id ? parts[1] : parts[0];
        const f = friends.find((x) => x.user_id === peerId);
        const conv = conversations.find((c) => c.target_type === 'dm' && c.target_id === peerId);
        return { type: 'dm', id: peerId, title: f?.remark || f?.nickname || conv?.title || `用户 #${peerId}` };
      }
      return null;
    },
    [groups, friends, conversations, user],
  );

  const joinedRoomMeta = useMemo(
    () => (joinedRoomId ? parseVoiceRoomTarget(joinedRoomId) : null),
    [joinedRoomId, parseVoiceRoomTarget],
  );

  const activeDMVoiceEntries = useMemo(() => {
    return Object.entries(voiceRooms)
      .filter(([rid, peers]) => rid.startsWith('dm:') && peers.length > 0)
      .map(([rid, peers]) => ({ rid, peers, meta: parseVoiceRoomTarget(rid) }))
      .filter((item): item is { rid: string; peers: VoicePeer[]; meta: { type: 'group' | 'dm'; id: number; title: string } } => Boolean(item.meta));
  }, [voiceRooms, parseVoiceRoomTarget]);

  const acceptIncomingInvite = () => {
    if (!incomingInvite) return;
    const inv = incomingInvite;
    setIncomingInvite(null);
    openConversation('dm', inv.from_user.id);
    setJoinedRoomId(inv.room_id);
  };

  const rejectIncomingInvite = () => {
    if (!incomingInvite) return;
    const rid = incomingInvite.room_id;
    setIncomingInvite(null);
    wsClient.send('rtc.reject', { room_id: rid, reason: 'declined' });
  };

  const sendFriendRequest = async (toUserId: number) => {
    try {
      await chatService.sendFriendRequest(toUserId, '你好，请求添加你为好友');
      showToast('好友申请已发送');
    } catch (err: any) {
      showToast(err.message);
    }
  };

  const respondFriendReq = async (id: number, accept: boolean) => {
    try {
      await chatService.respondFriendRequest(id, accept);
      refreshAll();
      showToast(accept ? '已同意好友申请' : '已拒绝申请');
    } catch (err: any) {
      showToast(err.message);
    }
  };

  const respondGroupJoinReq = async (req: GroupJoinRequest, accept: boolean) => {
    try {
      await groupService.handleJoinRequest(req.group_id, req.id, accept);
      setMembersVersion((v) => v + 1);
      await refreshAll();
      if (activeRef.current?.type === 'group' && activeRef.current.id === req.group_id) {
        loadGroupDetail(req.group_id);
      }
      showToast(accept ? `已同意 ${req.user.nickname} 加入「${req.group_name || '群聊'}」` : `已拒绝 ${req.user.nickname} 的入群申请`);
    } catch (err: any) {
      showToast(err.message);
    }
  };

  const tauriChrome = isTauri() ? (
    <div
      data-tauri-drag-region
      className="h-8 shrink-0 flex items-center justify-between px-3 select-none border-b text-[11px]"
      style={{ background: 'var(--bg-rail)', borderColor: 'var(--border-subtle)', color: 'var(--text-secondary)' }}
    >
      <div data-tauri-drag-region className="flex items-center gap-2 font-medium">
        <img data-tauri-drag-region src="/logo.svg" alt="" className="w-4 h-4 rounded-[4px] shrink-0 block" />
        <span className="w-1.5 h-1.5 rounded-full" style={{ background: user ? (wsConnected ? '#22c55e' : '#ef4444') : 'var(--brand)' }} />
        <span>PrivateChat PC · V{appVersion}</span>
      </div>
      <div className="flex items-center">
        <button type="button" onClick={minimizeWindow} className="w-8 h-6 flex items-center justify-center border-0 bg-transparent cursor-pointer hover:bg-black/10 dark:hover:bg-white/10 text-inherit" title="最小化">
          <Minus size={13} />
        </button>
        <button type="button" onClick={toggleMaximizeWindow} className="w-8 h-6 flex items-center justify-center border-0 bg-transparent cursor-pointer hover:bg-black/10 dark:hover:bg-white/10 text-inherit" title="最大化/还原">
          <Square size={10} />
        </button>
        <button type="button" onClick={hideToTray} className="w-8 h-6 flex items-center justify-center border-0 bg-transparent cursor-pointer hover:bg-red-500 hover:text-white text-inherit" title="最小化到系统托盘">
          <X size={13} />
        </button>
      </div>
    </div>
  ) : null;

  if (booting) {
    return (
      <div className="h-full w-full flex flex-col">
        {tauriChrome}
        <div className="flex-1 flex items-center justify-center text-sm" style={{ color: 'var(--text-secondary)' }}>正在连接 PrivateChat…</div>
      </div>
    );
  }

  if (!user) {
    return (
      <div className="h-full w-full flex flex-col">
        {tauriChrome}
        <div className="flex-1 min-h-0">
          <AuthView
            appVersion={appVersion}
            initialAccount={prefillAccount}
            notice={authNotice}
            onDismissNotice={() => setAuthNotice('')}
            onQuickSwitch={quickSwitchToSavedAccount}
            onSuccess={(u, meta) => {
              loggingOutRef.current = false;
              const sid = meta?.serverInstanceId || serverInstanceIdRef.current;
              if (meta?.serverInstanceId) rememberServerInstance(meta.serverInstanceId);
              setAuthNotice('');
              setPrefillAccount('');
              setUser(u);
              setSavedAccounts(upsertSavedAccount(u, meta?.token || authService.getToken() || undefined, sid));
              const p = safeParseJSON<Partial<UserPrefs>>(u.settings_json);
              setPrefs(p ? { ...DEFAULT_PREFS, ...p } : DEFAULT_PREFS);
              if (meta?.recoveryKey && !meta?.userSetRecoveryKey) {
                setRegRecoveryKey(meta.recoveryKey);
              }
              if (u.must_change_password) {
                setNav('settings');
                showToast('管理员已重置密码，请立即修改为你自己的密码');
              } else if (u.is_server_owner && meta?.userSetRecoveryKey) {
                showToast('注册成功！你已成为本服务器服主，可在左侧皇冠进入管理中心');
              } else if (meta?.kickedPrevious) {
                showToast('登录成功，已自动下线该账号的其他在线会话');
              }
            }}
          />
        </div>
        <UpdateModal
          open={showUpdateModal}
          currentVersion={appVersion}
          release={availableUpdate}
          onClose={() => setShowUpdateModal(false)}
          onSkip={(v) => localStorage.setItem('pc_skipped_update_ver', v)}
          onToast={showToast}
        />
      </div>
    );
  }

  return (
    <div className="h-full w-full flex flex-col overflow-hidden">
      {tauriChrome}
      {showOfflineBanner && (
        <div
          className="px-3 py-1.5 border-b flex items-center justify-center gap-2 text-xs shrink-0"
          style={{ background: 'rgba(239,68,68,0.1)', borderColor: 'rgba(239,68,68,0.22)', color: 'var(--danger)' }}
        >
          <WifiOff size={13} />
          <span>实时消息连接已断开，正在自动重连…</span>
          <button
            type="button"
            onClick={() => wsClient.reconnectNow()}
            className="px-2 py-0.5 rounded-md border text-[11px] font-medium cursor-pointer inline-flex items-center gap-1"
            style={{ background: 'var(--bg-elevated)', borderColor: 'rgba(239,68,68,0.3)', color: 'var(--danger)' }}
          >
            <RefreshCw size={11} />立即重连
          </button>
        </div>
      )}
      {joinedRoomId && (
        <Suspense fallback={null}>
          <VoiceBar
            roomId={joinedRoomId}
            roomTitle={joinedRoomMeta?.title || '语音频道'}
            currentUser={user}
            peers={voiceRooms[joinedRoomId] || []}
            onLeave={() => setJoinedRoomId(null)}
            onJumpToRoom={
              joinedRoomMeta
                ? () => openConversation(joinedRoomMeta.type, joinedRoomMeta.id)
                : undefined
            }
          />
        </Suspense>
      )}
      <div className="flex-1 flex min-h-0 overflow-hidden">
        {/* Left Navigation Rail */}
        <nav className="w-[62px] shrink-0 flex flex-col items-center py-3 gap-2 border-r" style={{ background: 'var(--bg-rail)', borderColor: 'var(--border-subtle)' }}>
          <button type="button" onClick={() => setNav('settings')} className="border-0 bg-transparent p-0 cursor-pointer mb-2" title={`${user.nickname} (${statusLabel(user.status_pref)})`}>
            <Avatar name={user.nickname} url={user.avatar_url} size={38} seed={user.id} status={user.status_pref === 'invisible' ? 'offline' : user.status_pref} showStatus />
          </button>

          <RailBtn active={nav === 'chats'} badge={totalUnread} title="消息" onClick={() => setNav('chats')}>
            <MessageCircle size={20} />
          </RailBtn>
          <RailBtn active={nav === 'contacts'} badge={friendRequests.length + pendingGroupRequests.length} title="联系人与群组" onClick={() => setNav('contacts')}>
            <Users size={20} />
          </RailBtn>
          <RailBtn active={nav === 'voice'} badge={totalVoicePeers} title="语音频道大厅" onClick={() => setNav('voice')}>
            <Radio size={20} />
          </RailBtn>
          {user.role === 'superadmin' && (
            <RailBtn active={nav === 'admin'} title="服主管理中心" onClick={() => setNav('admin')}>
              <Crown size={20} style={nav === 'admin' ? undefined : { color: '#d97706' }} />
            </RailBtn>
          )}

          <div className="mt-auto flex flex-col items-center gap-2">
            <button
              type="button"
              onClick={() => setShowShortcuts(true)}
              className="w-10 h-10 rounded-xl border-0 bg-transparent cursor-pointer flex items-center justify-center hover:bg-black/5 dark:hover:bg-white/10"
              style={{ color: 'var(--text-secondary)' }}
              title="键盘快捷键 (Ctrl+/)"
              aria-label="键盘快捷键"
            >
              <Keyboard size={18} />
            </button>
            <button type="button" onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))} className="w-10 h-10 rounded-xl border-0 bg-transparent cursor-pointer flex items-center justify-center hover:bg-black/5 dark:hover:bg-white/10" style={{ color: 'var(--text-secondary)' }} title="切换浅色/深色主题">
              {theme === 'dark' ? <Sun size={18} /> : <Moon size={18} />}
            </button>
            <RailBtn active={nav === 'settings'} badge={availableUpdate ? 1 : 0} title="个人设置" onClick={() => setNav('settings')}>
              <Settings size={20} />
            </RailBtn>
            <button
              type="button"
              onClick={openAccountSwitcher}
              className="w-10 h-10 rounded-xl border-0 bg-transparent cursor-pointer flex items-center justify-center hover:bg-black/5 dark:hover:bg-white/10"
              style={{ color: 'var(--text-secondary)' }}
              title="快速切换账号"
            >
              <ArrowLeftRight size={17} />
            </button>
            <span className="w-2 h-2 rounded-full mt-1" style={{ background: wsConnected ? '#22c55e' : '#ef4444' }} title={wsConnected ? '实时连接正常' : '连接断开，重连中'} />
          </div>
        </nav>

        {/* Main Panel */}
        {nav === 'admin' && user.role === 'superadmin' ? (
          <Suspense fallback={<div className="flex-1 flex items-center justify-center text-xs" style={{ color: 'var(--text-muted)' }}>加载服主管理中心…</div>}>
            <ServerAdminCenter
              user={user}
              onRefreshMe={refreshMe}
              onToast={showToast}
            />
          </Suspense>
        ) : nav === 'settings' ? (
          <Suspense fallback={<div className="flex-1 flex items-center justify-center text-xs" style={{ color: 'var(--text-muted)' }}>加载个人设置…</div>}>
            <SettingsView
              user={user}
              localScope={localScope}
              prefs={prefs}
              onPrefsChange={setPrefs}
              theme={theme}
              onThemeChange={setTheme}
              onUserUpdated={(u) => { setUser(u); setSavedAccounts(upsertSavedAccount(u, authService.getToken() || undefined, serverInstanceId)); }}
              onLogout={handleLogout}
              onOpenAccountSwitcher={openAccountSwitcher}
              onOpenAdminCenter={user.role === 'superadmin' ? () => setNav('admin') : undefined}
              onToast={showToast}
              appVersion={appVersion}
              availableUpdate={availableUpdate}
              onCheckUpdate={() => checkForUpdates(true)}
              onOpenUpdateModal={() => setShowUpdateModal(true)}
            />
          </Suspense>
        ) : nav === 'voice' ? (
          <VoiceLobbyView
            groups={groups}
            voiceRooms={voiceRooms}
            activeDMVoiceEntries={activeDMVoiceEntries}
            joinedRoomId={joinedRoomId}
            onJoinRoom={(type, id, rid) => {
              openConversation(type, id);
              setJoinedRoomId(rid);
            }}
          />
        ) : (
          <>
            <aside
              className="shrink-0 flex flex-col h-full min-w-0"
              style={{ width: sidebarWidth, background: 'var(--bg-panel)' }}
            >
              <div className="p-3 pb-2 flex items-center gap-1.5 shrink-0">
                <div className="relative flex-1">
                  <Search size={14} className="absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" style={{ color: 'var(--text-muted)' }} />
                  <input className="pc-input pl-8 py-1.5 text-xs" placeholder="搜索会话 / 群号 (Ctrl+K)" value={searchQuery} onChange={(e) => setSearchQuery(e.target.value)} />
                </div>
                <button type="button" onClick={() => setShowAddFriend(true)} className="p-1.5 rounded-lg border cursor-pointer" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)', color: 'var(--text-primary)' }} title="添加好友">
                  <UserPlus size={15} />
                </button>
                <button type="button" onClick={() => setShowGroupModal(true)} className="p-1.5 rounded-lg border cursor-pointer" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)', color: 'var(--text-primary)' }} title="建群 / 加群">
                  <Plus size={15} />
                </button>
              </div>

              {nav === 'chats' && (
                <div className="px-3 pb-2 flex items-center gap-1 text-[11px]">
                  {([['all', '全部'], ['unread', '未读'], ['group', '群聊'], ['dm', '好友']] as const).map(([k, lbl]) => (
                    <button
                      key={k}
                      type="button"
                      onClick={() => setChatFilter(k)}
                      className="px-2 py-0.5 rounded-md border-0 cursor-pointer"
                      style={{
                        background: chatFilter === k ? 'var(--bg-active)' : 'transparent',
                        color: chatFilter === k ? 'var(--brand)' : 'var(--text-secondary)',
                      }}
                    >
                      {lbl}
                    </button>
                  ))}
                  {totalUnread > 0 && (
                    <button
                      type="button"
                      onClick={markAllConversationsRead}
                      className="ml-auto p-1 rounded-md border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
                      style={{ color: 'var(--text-muted)' }}
                      title="全部标为已读"
                      aria-label="全部标为已读"
                    >
                      <CheckCheck size={13} />
                    </button>
                  )}
                </div>
              )}

              <div className="flex-1 overflow-y-auto scroller px-2 pb-3 space-y-0.5">
                {nav === 'chats' ? (
                  filteredConversations.length === 0 ? (
                    <div className="text-center py-12 px-4 text-xs space-y-2" style={{ color: 'var(--text-muted)' }}>
                      <div>暂无会话</div>
                      <div>点击右上角「+」建群或添加好友开始聊天</div>
                    </div>
                  ) : (
                    filteredConversations.map((c) => {
                      const isSel = active?.type === c.target_type && active?.id === c.target_id;
                      const convRoomId =
                        c.target_type === 'group'
                          ? `group:${c.target_id}`
                          : `dm:${Math.min(user.id, c.target_id)}-${Math.max(user.id, c.target_id)}`;
                      const convVoiceCount = voiceRooms[convRoomId]?.length || 0;
                      const convDraft = (drafts[`${localScope}:${c.target_type}:${c.target_id}`] || '').trim();
                      const lm = c.last_message;
                      const preview = !lm
                        ? c.target_type === 'group' ? `群号 ${c.group_no}` : c.subtitle || '点击开始聊天'
                        : lm.recalled ? '消息已撤回'
                        : lm.kind === 'image' ? '[图片]'
                        : lm.kind === 'voice' ? '[语音]'
                        : lm.kind === 'file' ? `[文件] ${lm.body}`
                        : lm.kind === 'poll' ? `[投票] ${lm.body}`
                        : lm.kind === 'raffle' ? `[抽奖] ${lm.body}`
                        : lm.kind === 'checkin' ? `[签到] ${lm.body}`
                        : lm.kind === 'card' ? `[卡片] ${lm.body}`
                        : lm.kind === 'dice' || lm.kind === 'rps' ? lm.body
                        : lm.body;
                      return (
                        <div
                          key={`${c.target_type}:${c.target_id}`}
                          className="group relative flex items-center gap-2.5 p-2.5 rounded-xl cursor-pointer transition"
                          style={{ background: isSel ? 'var(--bg-active)' : 'transparent', color: 'var(--text-primary)' }}
                          onClick={() => openConversation(c.target_type, c.target_id)}
                          onContextMenu={(e) => {
                            e.preventDefault();
                            e.stopPropagation();
                            setConvCtx({
                              x: Math.min(e.clientX, window.innerWidth - 170),
                              y: Math.min(e.clientY, window.innerHeight - 150),
                              conv: c,
                            });
                          }}
                        >
                          <Avatar name={c.title} url={c.avatar_url} size={40} seed={c.target_type + c.target_id} isGroup={c.target_type === 'group'} status={c.target_type === 'dm' ? c.status : undefined} showStatus={c.target_type === 'dm'} />
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center justify-between gap-1">
                              <span className="text-xs font-semibold truncate flex items-center gap-1">
                                {c.pinned && <Pin size={10} style={{ color: 'var(--brand)' }} />}
                                {c.title}
                                {convVoiceCount > 0 && (
                                  <span
                                    className="inline-flex items-center gap-0.5 px-1.5 py-0.2 rounded-full text-[9px] font-medium shrink-0"
                                    style={{ background: 'rgba(22,163,74,0.14)', color: '#16a34a' }}
                                    title="当前会话有正在进行的语音频道"
                                  >
                                    <Phone size={9} />{convVoiceCount}
                                  </span>
                                )}
                              </span>
                              {lm && <span className="text-[10px] shrink-0" style={{ color: 'var(--text-muted)' }}>{formatTime(lm.created_at)}</span>}
                            </div>
                            <div className="flex items-center justify-between gap-1 mt-0.5">
                              <span className="text-[11px] truncate flex items-center gap-1" style={{ color: 'var(--text-secondary)' }}>
                                {c.muted && <BellOff size={10} />}
                                {!isSel && convDraft ? (
                                  <>
                                    <span style={{ color: 'var(--danger)', fontWeight: 600 }}>[草稿]</span>
                                    <span>{convDraft}</span>
                                  </>
                                ) : (
                                  preview
                                )}
                              </span>
                              {c.unread_count > 0 && (
                                <span
                                  className="min-w-[18px] h-[18px] px-1 rounded-full text-[10px] font-semibold text-white flex items-center justify-center shrink-0"
                                  style={{ background: c.muted ? '#94a3b8' : 'var(--danger)' }}
                                >
                                  {c.unread_count > 99 ? '99+' : c.unread_count}
                                </span>
                              )}
                            </div>
                          </div>
                          <div className="hidden group-hover:flex absolute right-1.5 bottom-1.5 gap-0.5 rounded px-0.5" style={{ background: 'var(--bg-elevated)' }} onClick={(e) => e.stopPropagation()}>
                            <button type="button" className="p-0.5 border-0 bg-transparent cursor-pointer" style={{ color: c.pinned ? 'var(--brand)' : 'var(--text-muted)' }} title={c.pinned ? '取消置顶' : '置顶'} onClick={() => toggleConvMeta(c, 'pinned')}>
                              <Pin size={11} />
                            </button>
                            <button type="button" className="p-0.5 border-0 bg-transparent cursor-pointer" style={{ color: c.muted ? 'var(--warn)' : 'var(--text-muted)' }} title={c.muted ? '取消免打扰' : '免打扰'} onClick={() => toggleConvMeta(c, 'muted')}>
                              <BellOff size={11} />
                            </button>
                          </div>
                        </div>
                      );
                    })
                  )
                ) : (
                  <div className="space-y-4 px-1">
                    {pendingGroupRequests.length > 0 && (
                      <div className="space-y-1.5">
                        <div className="text-[11px] font-semibold px-1.5 flex items-center gap-1" style={{ color: 'var(--warn)' }}>
                          <Bell size={12} />待处理入群审批（{pendingGroupRequests.length}）
                        </div>
                        {pendingGroupRequests.map((r) => (
                          <div key={r.id} className="p-2.5 rounded-xl border text-xs space-y-2" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--warn)' }}>
                            <div className="flex items-center gap-2">
                              <Avatar name={r.user.nickname} url={r.user.avatar_url} size={30} seed={r.user.id} />
                              <div className="min-w-0 flex-1">
                                <div className="font-medium truncate">{r.user.nickname}</div>
                                <div className="text-[10px] truncate" style={{ color: 'var(--brand)' }}>
                                  申请加入：{r.group_name || `群聊 #${r.group_id}`}
                                </div>
                                {r.reason && (
                                  <div className="text-[10px] truncate" style={{ color: 'var(--text-muted)' }}>
                                    理由：{r.reason}
                                  </div>
                                )}
                              </div>
                            </div>
                            <div className="flex gap-1.5">
                              <button type="button" className="btn-primary flex-1 py-1 text-[11px]" onClick={() => respondGroupJoinReq(r, true)}>同意</button>
                              <button type="button" className="btn-ghost flex-1 py-1 text-[11px]" onClick={() => respondGroupJoinReq(r, false)}>拒绝</button>
                            </div>
                          </div>
                        ))}
                      </div>
                    )}

                    {friendRequests.length > 0 && (
                      <div className="space-y-1.5">
                        <div className="text-[11px] font-semibold px-1.5 flex items-center gap-1" style={{ color: 'var(--brand)' }}>
                          <Bell size={12} />新的好友申请（{friendRequests.length}）
                        </div>
                        {friendRequests.map((r) => (
                          <div key={r.id} className="p-2.5 rounded-xl border text-xs space-y-2" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
                            <div className="flex items-center gap-2">
                              <Avatar name={r.from_user.nickname} url={r.from_user.avatar_url} size={30} seed={r.from_user.id} />
                              <div className="min-w-0">
                                <div className="font-medium truncate">{r.from_user.nickname}</div>
                                <div className="text-[10px] truncate" style={{ color: 'var(--text-muted)' }}>{r.greeting}</div>
                              </div>
                            </div>
                            <div className="flex gap-1.5">
                              <button type="button" className="btn-primary flex-1 py-1 text-[11px]" onClick={() => respondFriendReq(r.id, true)}>同意</button>
                              <button type="button" className="btn-ghost flex-1 py-1 text-[11px]" onClick={() => respondFriendReq(r.id, false)}>拒绝</button>
                            </div>
                          </div>
                        ))}
                      </div>
                    )}

                    <div className="flex items-center justify-between gap-1 px-1.5 text-[11px]">
                      <span style={{ color: 'var(--text-muted)' }}>
                        在线好友 {totalOnlineFriends}/{friends.length}
                      </span>
                      <div className="flex items-center gap-1">
                        <button
                          type="button"
                          onClick={() => setContactsOnlineOnly(false)}
                          className="px-2 py-0.5 rounded-md border-0 cursor-pointer"
                          style={{
                            background: !contactsOnlineOnly ? 'var(--bg-active)' : 'transparent',
                            color: !contactsOnlineOnly ? 'var(--brand)' : 'var(--text-secondary)',
                          }}
                        >
                          全部
                        </button>
                        <button
                          type="button"
                          onClick={() => setContactsOnlineOnly(true)}
                          className="px-2 py-0.5 rounded-md border-0 cursor-pointer"
                          style={{
                            background: contactsOnlineOnly ? 'var(--bg-active)' : 'transparent',
                            color: contactsOnlineOnly ? 'var(--brand)' : 'var(--text-secondary)',
                          }}
                        >
                          仅在线
                        </button>
                      </div>
                    </div>

                    <div className="space-y-1">
                      <div className="text-[11px] font-semibold px-1.5" style={{ color: 'var(--text-muted)' }}>我的群聊（{filteredContactGroups.length}）</div>
                      {filteredContactGroups.map((g) => (
                        <button key={g.id} type="button" onClick={() => openConversation('group', g.id)} className="w-full text-left flex items-center gap-2.5 p-2 rounded-xl border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10" style={{ color: 'var(--text-primary)' }}>
                          <Avatar name={g.name} url={g.avatar_url} size={34} seed={'group' + g.id} isGroup />
                          <div className="min-w-0">
                            <div className="text-xs font-medium truncate">{g.name}</div>
                            <div className="text-[10px]" style={{ color: 'var(--text-muted)' }}>{g.member_count} 人 · 群号 {g.group_no}</div>
                          </div>
                        </button>
                      ))}
                    </div>

                    <div className="space-y-2">
                      {groupedFriends.map(([groupName, items]) => {
                        const collapsed = collapsedGroups[groupName];
                        const onlineCnt = items.filter((f) => f.online).length;
                        return (
                          <div key={groupName} className="space-y-0.5">
                            <button
                              type="button"
                              onClick={() => setCollapsedGroups((p) => ({ ...p, [groupName]: !p[groupName] }))}
                              className="w-full flex items-center gap-1 px-1.5 py-1 text-[11px] font-semibold border-0 bg-transparent cursor-pointer"
                              style={{ color: 'var(--text-muted)' }}
                            >
                              {collapsed ? <ChevronRight size={13} /> : <ChevronDown size={13} />}
                              <span>{groupName}</span>
                              <span className="ml-auto font-normal">{onlineCnt}/{items.length}</span>
                            </button>
                            {!collapsed && items.map((f) => (
                              <div key={f.user_id} className="group flex items-center gap-2.5 p-2 rounded-xl cursor-pointer hover:bg-black/5 dark:hover:bg-white/10" onClick={() => openConversation('dm', f.user_id)}>
                                <Avatar name={f.remark || f.nickname} url={f.avatar_url} size={34} seed={f.user_id} status={f.status} showStatus />
                                <div className="min-w-0 flex-1">
                                  <div className="text-xs font-medium truncate">
                                    {f.remark || f.nickname} {f.is_blocked && <span className="text-[10px]" style={{ color: 'var(--danger)' }}>[拉黑]</span>}
                                  </div>
                                  <div className="text-[10px] truncate" style={{ color: 'var(--text-muted)' }}>
                                    {statusLabel(f.status)}{f.signature ? ` · ${f.signature}` : ''}
                                  </div>
                                </div>
                                <button
                                  type="button"
                                  className="opacity-0 group-hover:opacity-100 btn-ghost py-0.5 px-1.5 text-[10px]"
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    setEditingFriend(f);
                                  }}
                                >
                                  管理
                                </button>
                              </div>
                            ))}
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )}
              </div>
            </aside>

            {/* Draggable splitter between sidebar and chat workspace */}
            <div
              className={`resizer-x ${draggingSidebar ? 'dragging' : ''}`}
              onMouseDown={startSidebarDrag}
              onDoubleClick={() => {
                setSidebarWidth(274);
                localStorage.setItem('pc_sidebar_w', '274');
              }}
              title="拖动调整列表宽度（双击还原）"
            />

            {activeConv ? (
              <ChatWorkspace
                currentUser={user}
                localScope={localScope}
                prefs={prefs}
                friends={friends}
                conversation={activeConv}
                groupDetail={activeGroup}
                messages={messages}
                typingText={typingMap[`${activeConv.target_type}:${activeConv.target_id}`] || ''}
                voicePeers={voiceRooms[activeRoomId] || []}
                inVoice={joinedRoomId === activeRoomId}
                onJoinVoice={() => setJoinedRoomId(activeRoomId)}
                onLeaveVoice={() => setJoinedRoomId(null)}
                onGroupUpdated={(updated?: Group) => {
                  if (updated) {
                    setGroups((prev) =>
                      prev.map((g) =>
                        g.id === updated.id
                          ? { ...g, ...updated, my_role: g.my_role || updated.my_role, invite_code: updated.invite_code || g.invite_code }
                          : g,
                      ),
                    );
                    setConversations((prev) =>
                      prev.map((c) =>
                        c.target_type === 'group' && c.target_id === updated.id
                          ? {
                              ...c,
                              title: updated.name ?? c.title,
                              avatar_url: updated.avatar_url ?? c.avatar_url,
                              subtitle: updated.description ?? c.subtitle,
                              member_count: updated.member_count ?? c.member_count,
                            }
                          : c,
                      ),
                    );
                    if (activeRef.current?.type === 'group' && activeRef.current.id === updated.id) {
                      setActiveGroup((prev) =>
                        prev && prev.id === updated.id
                          ? { ...prev, ...updated, my_role: prev.my_role || updated.my_role, invite_code: updated.invite_code || prev.invite_code }
                          : updated,
                      );
                    }
                  }
                  refreshAll();
                  if (activeConv.target_type === 'group') loadGroupDetail(activeConv.target_id);
                }}
                onLoadOlder={() => {
                  if (messages.length > 0) {
                    const oldest = messages[0];
                    loadMessages(activeConv.target_type, activeConv.target_id, oldest.id > 0 ? oldest.id : 0, oldest.created_at);
                  }
                }}
                hasMore={hasMore}
                onToast={showToast}
                onMessageOptimistic={(m) => {
                  if (activeRef.current?.type === m.target_type && activeRef.current?.id === m.target_id) {
                    setMessages((prev) => upsertOrderedMessage(prev, m));
                  }
                  if (!m.send_failed) scheduleSendTimeout(m.client_msg_id);
                }}
                onMessageRetry={(cid) => {
                  setMessages((prev) =>
                    prev.map((m) => (m.client_msg_id === cid ? { ...m, send_failed: false, send_error: undefined } : m)),
                  );
                  scheduleSendTimeout(cid);
                }}
                onLocalMessageRemoved={(cid) => setMessages((prev) => prev.filter((x) => x.client_msg_id !== cid))}
                draft={drafts[`${localScope}:${activeConv.target_type}:${activeConv.target_id}`] || ''}
                onDraftChange={(val) => {
                  const key = `${localScope}:${activeConv.target_type}:${activeConv.target_id}`;
                  setDrafts((prev) => {
                    if (!val) {
                      if (!(key in prev)) return prev;
                      const cp = { ...prev };
                      delete cp[key];
                      return cp;
                    }
                    return { ...prev, [key]: val };
                  });
                }}
                onOpenDM={(uid) => openConversation('dm', uid)}
                onSendFriendRequest={sendFriendRequest}
                filesVersion={filesVersion}
                activitiesVersion={activitiesVersion}
                announcementsVersion={announcementsVersion}
                membersVersion={membersVersion}
                modulesVersion={modulesVersion}
                botsVersion={botsVersion}
                openUnreadCount={openUnreadCount}
                jumpTarget={jumpTarget}
                drawerTab={drawerTab}
                onDrawerTabChange={setDrawerTab}
              />
            ) : (
              <main className="flex-1 flex flex-col items-center justify-center p-6 text-center gap-3">
                <div className="w-16 h-16 rounded-2xl flex items-center justify-center" style={{ background: 'var(--bg-panel)', color: 'var(--brand)' }}>
                  <MessageCircle size={30} />
                </div>
                <div className="text-sm font-semibold">选择一个会话开始聊天</div>
                <p className="text-xs max-w-sm m-0 leading-relaxed" style={{ color: 'var(--text-secondary)' }}>
                  云端消息 24h 后自动清除，群文件 7 天自删；本机自动留存聊天记录并支持加密备份。支持多人实时语音、群签到、群投票与群抽奖。
                </p>
                <div className="flex gap-2 mt-2">
                  <button type="button" className="btn-primary" onClick={() => setShowGroupModal(true)}>创建 / 加入群聊</button>
                  <button type="button" className="btn-ghost" onClick={() => setShowAddFriend(true)}>添加好友</button>
                </div>
              </main>
            )}
          </>
        )}
      </div>

      <AddFriendModal
        open={showAddFriend}
        friends={friends}
        onClose={() => setShowAddFriend(false)}
        onSendFriendRequest={sendFriendRequest}
      />

      <EditFriendModal
        friend={editingFriend}
        onClose={() => setEditingFriend(null)}
        onRefresh={refreshAll}
        onFriendDeleted={(uid) => {
          if (active?.type === 'dm' && active.id === uid) setActive(null);
        }}
        onToast={showToast}
      />

      <GroupJoinCreateModal
        open={showGroupModal}
        onClose={() => setShowGroupModal(false)}
        onRefresh={refreshAll}
        onOpenGroup={(gid) => openConversation('group', gid)}
        onToast={showToast}
      />

      {/* Custom conversation context menu */}
      {convCtx && (
        <div className="ctx-menu" style={{ left: convCtx.x, top: convCtx.y }} onClick={(e) => e.stopPropagation()}>
          <button
            type="button"
            className="ctx-item"
            onClick={() => {
              toggleConvMeta(convCtx.conv, 'pinned');
              setConvCtx(null);
            }}
          >
            <Pin size={13} />
            {convCtx.conv.pinned ? '取消置顶' : '置顶会话'}
          </button>
          <button
            type="button"
            className="ctx-item"
            onClick={() => {
              toggleConvMeta(convCtx.conv, 'muted');
              setConvCtx(null);
            }}
          >
            <BellOff size={13} />
            {convCtx.conv.muted ? '恢复消息提醒' : '开启免打扰'}
          </button>
          {convCtx.conv.unread_count > 0 && (
            <button
              type="button"
              className="ctx-item"
              onClick={() => {
                const lastId = convCtx.conv.last_message?.id || 0;
                if (lastId > 0) {
                  chatService.markRead(convCtx.conv.target_type, convCtx.conv.target_id, lastId).catch(() => {});
                }
                setConversations((prev) =>
                  prev.map((x) =>
                    x.target_type === convCtx.conv.target_type && x.target_id === convCtx.conv.target_id
                      ? { ...x, unread_count: 0 }
                      : x,
                  ),
                );
                setConvCtx(null);
              }}
            >
              <MessageCircle size={13} />标记已读
            </button>
          )}
        </div>
      )}

      <QuickJumpModal
        open={showQuickJump}
        query={quickJumpQuery}
        selectedIndex={quickJumpIndex}
        items={quickJumpItems}
        msgHits={quickJumpMsgHits}
        convTitleMap={convTitleMap}
        onClose={() => setShowQuickJump(false)}
        onQueryChange={setQuickJumpQuery}
        onSelectIndex={setQuickJumpIndex}
        onOpenConversation={openConversation}
      />

      <AccountSwitcherModal
        open={showAccountSwitcher}
        user={user}
        savedAccounts={savedAccounts}
        switchingAccount={switchingAccount}
        onClose={() => setShowAccountSwitcher(false)}
        onSwitch={quickSwitchToSavedAccount}
        onRemoveSaved={(acc) => setSavedAccounts(removeSavedAccount(acc, serverInstanceIdRef.current))}
        onAddAccount={openAddAccountLogin}
        onLogout={handleLogout}
      />

      <ShortcutsModal open={showShortcuts} onClose={() => setShowShortcuts(false)} />

      <UpdateModal
        open={showUpdateModal}
        currentVersion={appVersion}
        release={availableUpdate}
        onClose={() => setShowUpdateModal(false)}
        onSkip={(v) => localStorage.setItem('pc_skipped_update_ver', v)}
        onToast={showToast}
      />

      <RecoveryKeyModal
        recoveryKey={regRecoveryKey}
        onClose={() => setRegRecoveryKey('')}
        onToast={showToast}
      />

      <IncomingCallOverlay
        invite={incomingInvite}
        onAccept={acceptIncomingInvite}
        onReject={rejectIncomingInvite}
      />

      {toast && (
        <div
          role="status"
          aria-live="polite"
          className="fixed bottom-5 left-1/2 -translate-x-1/2 px-4 py-2 rounded-xl text-xs font-medium text-white shadow-lg z-50"
          style={{ background: '#1e293b' }}
        >
          {toast}
        </div>
      )}
    </div>
  );
}

const RailBtn: React.FC<{ active?: boolean; badge?: number; title: string; onClick: () => void; children: React.ReactNode }> = ({
  active,
  badge,
  title,
  onClick,
  children,
}) => (
  <button
    type="button"
    onClick={onClick}
    title={title}
    className="relative w-10 h-10 rounded-xl border-0 cursor-pointer flex items-center justify-center transition"
    style={{ background: active ? 'var(--bg-active)' : 'transparent', color: active ? 'var(--brand)' : 'var(--text-secondary)' }}
  >
    {children}
    {badge && badge > 0 ? (
      <span className="absolute -top-0.5 -right-0.5 min-w-[16px] h-[16px] px-1 rounded-full text-[10px] font-semibold text-white flex items-center justify-center" style={{ background: 'var(--danger)' }}>
        {badge > 99 ? '99+' : badge}
      </span>
    ) : null}
  </button>
);
