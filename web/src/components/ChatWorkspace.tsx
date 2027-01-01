import React, { Suspense, lazy, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  Bot,
  Check,
  CheckCheck,
  Clock,
  Copy,
  CornerUpLeft,
  Dices,
  Download,
  FileText,
  FolderOpen,
  Gift,
  Hand,
  Image as ImageIcon,
  Megaphone,
  Mic,
  Paperclip,
  Phone,
  RotateCcw,
  Search,
  Send,
  Settings,
  Smile,
  Square,
  Trash2,
  Undo2,
  Upload,
  Users,
  X,
} from 'lucide-react';
import { useChatScroll } from '../hooks/useChatScroll';
import {
  activityService,
  addSticker,
  chatService,
  compressImageToWebP,
  convKeyFor,
  deleteSingleLocalMessage,
  formatConversationMarkdown,
  getLocalMessages,
  groupService,
  listStickers,
  removeSticker,
  searchLocalMessages,
  wsClient,
  type StickerRecord,
} from '../services';
import type {
  BotCard,
  BotCardPrivateModal,
  BotCommandDef,
  CheckinCardData,
  ConversationSummary,
  FriendEntry,
  Group,
  GroupAnnouncement,
  GroupBot,
  GroupMember,
  GroupRaffle,
  Message,
  Poll,
  User,
  UserPrefs,
  VoicePeer,
} from '../types';
import {
  copyTextToClipboard,
  formatBytes,
  formatCountdown,
  formatTime,
  makeClientMsgID,
  QUICK_EMOJIS,
  roleLabel,
  safeParseJSON,
} from '../utils';
import { Avatar } from './Avatar';
import { BotCardMessage } from './chat/BotCardMessage';
import { GameMessageCard } from './chat/GameMessageCard';
import { GroupAnnouncementsModal } from './chat/GroupAnnouncementsModal';
import { CheckinMessageCard, PollMessageCard, RaffleMessageCard } from './chat/GroupInteractiveCards';
import { ImageLightboxModal } from './chat/ImageLightboxModal';
import {
  ChatImageBubble,
  ChatVoiceBubble,
  HighlightText,
  renderRichText,
} from './chat/MessageContent';
import { useDialogs } from './Dialogs';
import type { DrawerTab } from './GroupDrawers';
import { Modal } from './Modal';
import { UserProfileModal, type ProfileModalTarget } from './UserProfileModal';

const GroupDrawer = lazy(() => import('./GroupDrawers').then((m) => ({ default: m.GroupDrawer })));

interface ChatWorkspaceProps {
  currentUser: User;
  localScope: string;
  prefs: UserPrefs;
  friends: FriendEntry[];
  conversation: ConversationSummary;
  groupDetail: Group | null;
  messages: Message[];
  typingText: string;
  voicePeers: VoicePeer[];
  inVoice: boolean;
  onJoinVoice: () => void;
  onLeaveVoice: () => void;
  onGroupUpdated: (updated?: Group) => void;
  onLoadOlder: () => void;
  hasMore: boolean;
  onToast: (msg: string) => void;
  onMessageOptimistic: (m: Message) => void;
  onMessageRetry?: (clientMsgId: string) => void;
  onLocalMessageRemoved: (clientMsgId: string) => void;
  draft: string;
  onDraftChange: (val: string) => void;
  onOpenDM?: (userId: number) => void;
  onSendFriendRequest?: (userId: number) => void;
  filesVersion?: number;
  activitiesVersion?: number;
  announcementsVersion?: number;
  membersVersion?: number;
  modulesVersion?: number;
  botsVersion?: number;
  openUnreadCount?: number;
  jumpTarget?: { seq: number; serverId?: number; clientMsgId?: string } | null;
  drawerTab: DrawerTab | null;
  onDrawerTabChange: (t: DrawerTab | null) => void;
}

export const ChatWorkspace: React.FC<ChatWorkspaceProps> = ({
  currentUser,
  localScope,
  prefs,
  friends,
  conversation,
  groupDetail,
  messages,
  typingText,
  voicePeers,
  inVoice,
  onJoinVoice,
  onLeaveVoice,
  onGroupUpdated,
  onLoadOlder,
  hasMore,
  onToast,
  onMessageOptimistic,
  onMessageRetry,
  onLocalMessageRemoved,
  draft,
  onDraftChange,
  onOpenDM,
  onSendFriendRequest,
  filesVersion = 0,
  activitiesVersion = 0,
  announcementsVersion = 0,
  membersVersion = 0,
  modulesVersion = 0,
  botsVersion = 0,
  openUnreadCount = 0,
  jumpTarget = null,
  drawerTab,
  onDrawerTabChange,
}) => {
  const [replyTo, setReplyTo] = useState<Message | null>(null);
  const [profileTarget, setProfileTarget] = useState<ProfileModalTarget | null>(null);
  const [showEmoji, setShowEmoji] = useState(false);
  const [emojiTab, setEmojiTab] = useState<'emoji' | 'sticker'>('emoji');
  const [stickers, setStickers] = useState<StickerRecord[]>([]);
  const [recording, setRecording] = useState(false);
  const [recordSecs, setRecordSecs] = useState(0);
  const [previewImage, setPreviewImage] = useState<string | null>(null);
  const [privateModal, setPrivateModal] = useState<BotCardPrivateModal | null>(null);
  const [showUnreadJump, setShowUnreadJump] = useState(false);
  const [showAnnouncement, setShowAnnouncement] = useState(false);
  const [announcementList, setAnnouncementList] = useState<GroupAnnouncement[]>([]);
  const [loadingAnnouncements, setLoadingAnnouncements] = useState(false);
  const [showSearch, setShowSearch] = useState(false);
  const [searchTerm, setSearchTerm] = useState('');
  const [searchRes, setSearchRes] = useState<Message[]>([]);
  const [uploading, setUploading] = useState(false);
  const [uploadProgress, setUploadProgress] = useState<{ label: string; pct: number } | null>(null);
  const [groupMembers, setGroupMembers] = useState<GroupMember[]>([]);
  const [groupBots, setGroupBots] = useState<GroupBot[]>([]);
  const [mentionQuery, setMentionQuery] = useState<string | null>(null);
  const [mentionIndex, setMentionIndex] = useState(0);
  const [slashQuery, setSlashQuery] = useState<string | null>(null);
  const [slashIndex, setSlashIndex] = useState(0);
  const [msgCtx, setMsgCtx] = useState<{ x: number; y: number; msg: Message } | null>(null);
  const [checkinBusy, setCheckinBusy] = useState<Record<number, boolean>>({});
  const [raffleBusy, setRaffleBusy] = useState<Record<string, boolean>>({});
  const dialogs = useDialogs();
  const [highlightedKey, setHighlightedKey] = useState<string>('');
  const [dragOver, setDragOver] = useState(false);

  // Resizable drawer width & composer height persisted in localStorage
  const [drawerWidth, setDrawerWidth] = useState<number>(() => {
    const v = Number(localStorage.getItem('pc_drawer_w'));
    return v >= 290 && v <= 540 ? v : 350;
  });
  const [composerHeight, setComposerHeight] = useState<number>(() => {
    const v = Number(localStorage.getItem('pc_composer_h'));
    return v >= 96 && v <= 360 ? v : 142;
  });
  const [draggingDrawer, setDraggingDrawer] = useState(false);
  const [draggingComposer, setDraggingComposer] = useState(false);
  const [isNarrow, setIsNarrow] = useState(() => window.innerWidth < 1140);

  useEffect(() => {
    const onResize = () => setIsNarrow(window.innerWidth < 1140);
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  useEffect(() => {
    if (!msgCtx) return;
    const close = () => {
      setMsgCtx(null);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setMsgCtx(null);
      }
    };
    window.addEventListener('click', close);
    window.addEventListener('blur', close);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('click', close);
      window.removeEventListener('blur', close);
      window.removeEventListener('keydown', onKey);
    };
  }, [msgCtx]);

  const dragCleanupRef = useRef<(() => void) | null>(null);

  const startDrawerDrag = (e: React.MouseEvent) => {
    e.preventDefault();
    dragCleanupRef.current?.();
    const startX = e.clientX;
    const startW = drawerWidth;
    let latest = startW;
    setDraggingDrawer(true);
    const onMove = (ev: MouseEvent) => {
      latest = Math.max(290, Math.min(540, startW + (startX - ev.clientX)));
      setDrawerWidth(latest);
    };
    const cleanup = () => {
      setDraggingDrawer(false);
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
      if (dragCleanupRef.current === cleanup) dragCleanupRef.current = null;
    };
    const onUp = () => {
      localStorage.setItem('pc_drawer_w', String(latest));
      cleanup();
    };
    dragCleanupRef.current = cleanup;
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  };

  const startComposerDrag = (e: React.MouseEvent) => {
    e.preventDefault();
    dragCleanupRef.current?.();
    const startY = e.clientY;
    const startH = composerHeight;
    let latest = startH;
    setDraggingComposer(true);
    const onMove = (ev: MouseEvent) => {
      latest = Math.max(96, Math.min(360, startH + (startY - ev.clientY)));
      setComposerHeight(latest);
    };
    const cleanup = () => {
      setDraggingComposer(false);
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
      if (dragCleanupRef.current === cleanup) dragCleanupRef.current = null;
    };
    const onUp = () => {
      localStorage.setItem('pc_composer_h', String(latest));
      cleanup();
    };
    dragCleanupRef.current = cleanup;
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  };

  const mountedRef = useRef(true);
  const convKeyRef = useRef('');
  const startingRecordRef = useRef(false);
  const unreadDividerRef = useRef<HTMLDivElement>(null);
  const handledJumpSeqRef = useRef(0);
  const dragDepthRef = useRef(0);
  const cancelRecordRef = useRef(false);
  const highlightTimerRef = useRef<number | null>(null);
  const searchTimerRef = useRef<number | null>(null);
  const searchSeqRef = useRef(0);
  const typingCooldownRef = useRef(0);
  const gameCooldownRef = useRef(0);
  const recorderRef = useRef<MediaRecorder | null>(null);
  const recChunksRef = useRef<Blob[]>([]);
  const recTimerRef = useRef<number | null>(null);
  const recStartRef = useRef(0);
  const inputRef = useRef<HTMLTextAreaElement>(null);

  const stopRecordingSilently = () => {
    cancelRecordRef.current = true;
    if (recTimerRef.current) {
      window.clearInterval(recTimerRef.current);
      recTimerRef.current = null;
    }
    if (recorderRef.current && recorderRef.current.state !== 'inactive') {
      try {
        recorderRef.current.stop();
      } catch {
        // ignore
      }
    }
    recorderRef.current = null;
    setRecording(false);
    setRecordSecs(0);
  };

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      dragCleanupRef.current?.();
      stopRecordingSilently();
      if (highlightTimerRef.current) window.clearTimeout(highlightTimerRef.current);
      if (searchTimerRef.current) window.clearTimeout(searchTimerRef.current);
    };
  }, []);

  const convKey = `${conversation.target_type}:${conversation.target_id}`;
  convKeyRef.current = convKey;

  useEffect(() => {
    if (!showAnnouncement || conversation.target_type !== 'group') return;
    let alive = true;
    setLoadingAnnouncements(true);
    groupService
      .listAnnouncements(conversation.target_id)
      .then((res) => {
        if (alive) setAnnouncementList(res.announcements || []);
      })
      .catch(() => {})
      .finally(() => {
        if (alive) setLoadingAnnouncements(false);
      });
    return () => {
      alive = false;
    };
  }, [showAnnouncement, conversation.target_type, conversation.target_id, announcementsVersion]);

  const {
    listContainerRef,
    listContentRef,
    listEndRef,
    nearBottomRef,
    showScrollBottom,
    newBelowCount,
    handleListScroll,
    scrollToBottom,
    resetScrollState,
  } = useChatScroll({
    convKey,
    messages,
    currentUserId: currentUser.id,
    jumpTarget,
    handledJumpSeqRef,
  });

  useEffect(() => {
    stopRecordingSilently();
    setReplyTo(null);
    setShowEmoji(false);
    setShowSearch(false);
    setSearchTerm('');
    setSearchRes([]);
    setMentionQuery(null);
    setMentionIndex(0);
    setSlashQuery(null);
    setSlashIndex(0);
    resetScrollState();
    setHighlightedKey('');
    setProfileTarget(null);
    setDragOver(false);
    setPreviewImage(null);
    setShowUnreadJump(openUnreadCount >= 6);
    dragDepthRef.current = 0;
  }, [conversation.target_type, conversation.target_id]);

  useEffect(() => {
    if (conversation.target_type !== 'group') {
      setGroupMembers([]);
      return;
    }
    let alive = true;
    groupService
      .listMembers(conversation.target_id)
      .then((d) => {
        if (alive) setGroupMembers(d.members || []);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [conversation.target_type, conversation.target_id, membersVersion]);

  useEffect(() => {
    if (conversation.target_type !== 'group') {
      setGroupBots([]);
      return;
    }
    let alive = true;
    groupService
      .listBots(conversation.target_id)
      .then((d) => {
        if (alive) setGroupBots(d.bots || []);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [conversation.target_type, conversation.target_id, botsVersion]);

  useEffect(() => {
    setShowUnreadJump(openUnreadCount >= 6);
  }, [openUnreadCount, conversation.target_type, conversation.target_id]);

  const openImagePreview = (url: string) => {
    setPreviewImage(url);
  };

  // First unread message key when opening a conversation with unread messages
  const firstUnreadKey = useMemo(() => {
    if (!openUnreadCount || openUnreadCount <= 0 || messages.length === 0) return '';
    const incoming = messages.filter(
      (m) => !m.recalled && m.kind !== 'system' && !(m.sender_kind === 'user' && m.sender_id === currentUser.id),
    );
    if (incoming.length === 0) return '';
    const idx = Math.max(0, incoming.length - openUnreadCount);
    const target = incoming[idx];
    return target ? target.client_msg_id || String(target.id) : '';
  }, [openUnreadCount, messages, currentUser.id]);

  useEffect(() => {
    listStickers(localScope).then(setStickers).catch(() => {});
  }, [localScope]);

  const jumpToMessage = (serverId?: number, clientMsgId?: string) => {
    const container = listContainerRef.current;
    if (!container) return;
    let targetEl: HTMLElement | null = null;
    if (serverId && serverId > 0) {
      targetEl = container.querySelector(`[data-msg-id="${serverId}"]`);
    }
    if (!targetEl && clientMsgId) {
      targetEl = container.querySelector(`[data-client-id="${CSS.escape(clientMsgId)}"]`);
    }
    if (!targetEl) {
      onToast('该条消息尚未在当前列表加载，可点击顶部「加载更早的消息」查看');
      return;
    }
    nearBottomRef.current = false;
    targetEl.scrollIntoView({ behavior: 'smooth', block: 'center' });
    const hKey = targetEl.getAttribute('data-client-id') || String(serverId || '');
    setHighlightedKey(hKey);
    if (highlightTimerRef.current) window.clearTimeout(highlightTimerRef.current);
    highlightTimerRef.current = window.setTimeout(() => setHighlightedKey(''), 1800);
  };

  // Handle cross-conversation search jump once target conversation messages render
  useEffect(() => {
    if (!jumpTarget || jumpTarget.seq === handledJumpSeqRef.current || messages.length === 0) return;
    const exists = messages.some(
      (m) =>
        (jumpTarget.serverId && jumpTarget.serverId > 0 && m.id === jumpTarget.serverId) ||
        (jumpTarget.clientMsgId && m.client_msg_id === jumpTarget.clientMsgId),
    );
    if (!exists) return;
    handledJumpSeqRef.current = jumpTarget.seq;
    const raf = window.requestAnimationFrame(() => {
      jumpToMessage(jumpTarget.serverId, jumpTarget.clientMsgId);
    });
    return () => window.cancelAnimationFrame(raf);
  }, [jumpTarget, messages]);

  const sendMessagePacket = (
    kind: 'text' | 'image' | 'voice' | 'file' | 'dice' | 'rps',
    body: string,
    metaObj: Record<string, any> = {},
    targetOverride?: { targetType: 'dm' | 'group'; targetId: number },
  ) => {
    const tType = targetOverride?.targetType ?? conversation.target_type;
    const tId = targetOverride?.targetId ?? conversation.target_id;
    const sameConv = convKeyRef.current === `${tType}:${tId}`;
    const activeReply = sameConv ? replyTo : null;
    const clientMsgID = makeClientMsgID();
    const meta: Record<string, any> = { ...metaObj };
    if (activeReply) {
      meta.reply_snippet = {
        id: activeReply.id,
        sender_name: activeReply.sender_name || '成员',
        body:
          activeReply.kind === 'text' || activeReply.kind === 'dice' || activeReply.kind === 'rps'
            ? activeReply.body.slice(0, 60)
            : activeReply.kind === 'image'
            ? '[图片]'
            : activeReply.kind === 'voice'
            ? '[语音]'
            : activeReply.kind === 'poll'
            ? '[投票]'
            : activeReply.kind === 'raffle'
            ? '[抽奖]'
            : activeReply.kind === 'checkin'
            ? '[每日群签到]'
            : activeReply.kind === 'card'
            ? `[互动卡片] ${activeReply.body.slice(0, 40)}`
            : '[文件]',
      };
    }
    const metaStr = JSON.stringify(meta);
    const ok = wsClient.send(
      'msg.send',
      {
        client_msg_id: clientMsgID,
        target_type: tType,
        target_id: tId,
        kind,
        body,
        meta_json: metaStr,
        reply_to_id: activeReply?.id ?? null,
      },
      clientMsgID,
    );
    if (!ok) {
      onToast('当前连接断开，消息已保留，重连后可点击重发');
    }
    onMessageOptimistic({
      id: -Date.now(),
      client_msg_id: clientMsgID,
      target_type: tType,
      target_id: tId,
      sender_id: currentUser.id,
      sender_kind: 'user',
      kind,
      body,
      meta_json: metaStr,
      reply_to_id: activeReply?.id ?? null,
      recalled: false,
      created_at: Math.floor(Date.now() / 1000),
      expires_at: Math.floor(Date.now() / 1000) + 86400,
      sender_name: currentUser.nickname,
      sender_avatar: currentUser.avatar_url,
      send_failed: !ok,
      send_error: !ok ? '连接已断开，点击重发' : undefined,
    });
    if (sameConv && mountedRef.current) setReplyTo(null);
  };

  const retryFailedMessage = (m: Message) => {
    onMessageRetry?.(m.client_msg_id);
    const ok = wsClient.send(
      'msg.send',
      {
        client_msg_id: m.client_msg_id,
        target_type: m.target_type,
        target_id: m.target_id,
        kind: m.kind,
        body: m.body,
        meta_json: m.meta_json || '{}',
        reply_to_id: m.reply_to_id ?? null,
      },
      m.client_msg_id,
    );
    if (!ok) {
      onToast('连接尚未恢复，请稍后再试');
    }
  };

  const handleSendGame = (kind: 'dice' | 'rps') => {
    const now = Date.now();
    if (now - gameCooldownRef.current < 450) return;
    gameCooldownRef.current = now;
    sendMessagePacket(kind, kind === 'dice' ? '🎲 掷骰子…' : '✊ 剪刀石头布…');
    setShowEmoji(false);
  };

  const handleSendText = (custom?: string) => {
    const content = (custom ?? draft).trim();
    if (!content) return;
    const lower = content.toLowerCase();
    if (lower === '/dice' || content === '/骰子' || content === '/掷骰子') {
      sendMessagePacket('dice', '🎲 掷骰子…');
    } else if (lower === '/rps' || content === '/猜拳' || content === '/剪刀石头布') {
      sendMessagePacket('rps', '✊ 剪刀石头布…');
    } else {
      sendMessagePacket('text', content);
    }
    if (custom === undefined) onDraftChange('');
    setShowEmoji(false);
    setMentionQuery(null);
    setSlashQuery(null);
    inputRef.current?.focus();
  };

  const handleInputChange = (val: string) => {
    onDraftChange(val);
    // Check @mention autocomplete in groups
    if (conversation.target_type === 'group') {
      const m = val.match(/@([^\s@]*)$/);
      setMentionQuery(m ? m[1] : null);
      setMentionIndex(0);
      const sm = val.match(/^\/([^\s]*)$/);
      setSlashQuery(sm ? sm[1] : null);
      setSlashIndex(0);
    }
    const now = Date.now();
    if (now - typingCooldownRef.current > 2500 && val.trim()) {
      typingCooldownRef.current = now;
      wsClient.send('chat.typing', {
        target_type: conversation.target_type,
        target_id: conversation.target_id,
      });
    }
  };

  const insertMention = (label: string) => {
    onDraftChange(draft.replace(/@([^\s@]*)$/, `@${label} `));
    setMentionQuery(null);
    setMentionIndex(0);
    setSlashQuery(null);
    setSlashIndex(0);
    inputRef.current?.focus();
  };

  const insertSlashCommand = (cmd: string) => {
    onDraftChange(`${cmd} `);
    setSlashQuery(null);
    setSlashIndex(0);
    inputRef.current?.focus();
  };

  const handleBotCardAction = async (msgId: number, actionId: string, inputs: Record<string, string>) => {
    if (conversation.target_type !== 'group') return;
    try {
      const res = await groupService.triggerCardAction(conversation.target_id, msgId, actionId, inputs);
      if (res.private_modal) {
        setPrivateModal(res.private_modal);
      } else if (res.toast) {
        onToast(res.toast);
      }
    } catch (err: any) {
      onToast(err?.message || '卡片操作失败');
    }
  };

  const handleUploadImage = async (file: File, batchLabel = '') => {
    const targetType = conversation.target_type;
    const targetId = conversation.target_id;
    setUploading(true);
    setUploadProgress({ label: `${batchLabel}${file.name || '图片'}`, pct: 0 });
    try {
      const blob = prefs.compress_images ? await compressImageToWebP(file) : file;
      const ext = blob.type === 'image/webp' ? '.webp' : '';
      const fname = ext && !file.name.endsWith('.webp') ? file.name.replace(/\.[^.]+$/, '') + ext : file.name || `img-${Date.now()}.png`;
      const rec = await chatService.uploadFile({
        file: blob,
        filename: fname,
        scope: 'chat_media',
        target_type: targetType,
        target_id: targetId,
        onProgress: (pct) => {
          if (mountedRef.current) setUploadProgress({ label: `${batchLabel}${fname}`, pct });
        },
      });
      sendMessagePacket(
        'image',
        rec.url,
        {
          file_id: rec.id,
          filename: rec.filename,
          size_bytes: rec.size_bytes,
        },
        { targetType, targetId },
      );
    } catch (err: any) {
      onToast(err.message || '图片上传失败');
    } finally {
      if (mountedRef.current) {
        setUploading(false);
        setUploadProgress(null);
      }
    }
  };

  const handleUploadBatch = async (files: File[], kindHint: 'auto' | 'image' | 'file' = 'auto') => {
    if (files.length === 0) return;
    const limit = kindHint === 'file' ? 5 : 9;
    const queue = files.slice(0, limit);
    if (files.length > limit) {
      onToast(`单次最多同时发送 ${limit} 个项目，已自动选取前 ${limit} 个`);
    }
    for (let i = 0; i < queue.length; i++) {
      const f = queue[i];
      const prefix = queue.length > 1 ? `[${i + 1}/${queue.length}] ` : '';
      const isImg = kindHint === 'image' || (kindHint === 'auto' && f.type.startsWith('image/'));
      if (isImg) await handleUploadImage(f, prefix);
      else await handleUploadFileMsg(f, prefix);
    }
  };

  const handleAddSticker = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    if (!f) return;
    try {
      const compressed = await compressImageToWebP(f, 320, 0.8);
      const reader = new FileReader();
      reader.onload = async () => {
        const rec = await addSticker(localScope, f.name, String(reader.result));
        setStickers((prev) => [rec, ...prev]);
        onToast('已收藏到表情包');
      };
      reader.readAsDataURL(compressed);
    } catch {
      onToast('添加表情失败');
    } finally {
      e.target.value = '';
    }
  };

  const sendSticker = async (stk: StickerRecord) => {
    setShowEmoji(false);
    try {
      const blob = await chatService.fetchDataUrlAsBlob(stk.data_url);
      const file = new File([blob], stk.name || 'sticker.webp', { type: blob.type || 'image/webp' });
      handleUploadImage(file);
    } catch {
      onToast('发送表情失败');
    }
  };

  const handleUploadFileMsg = async (file: File, batchLabel = '') => {
    const targetType = conversation.target_type;
    const targetId = conversation.target_id;
    setUploading(true);
    setUploadProgress({ label: `${batchLabel}${file.name}`, pct: 0 });
    try {
      const isGroup = targetType === 'group';
      const rec = await chatService.uploadFile({
        file,
        filename: file.name,
        scope: isGroup ? 'group_file' : 'chat_media',
        target_type: targetType,
        target_id: targetId,
        onProgress: (pct) => {
          if (mountedRef.current) setUploadProgress({ label: `${batchLabel}${file.name}`, pct });
        },
      });
      sendMessagePacket(
        'file',
        rec.filename,
        {
          file_id: rec.id,
          url: rec.url,
          filename: rec.filename,
          size_bytes: rec.size_bytes,
          expires_at: rec.expires_at,
        },
        { targetType, targetId },
      );
      onToast(isGroup ? '文件已存入群文件（7 天后自删）' : '文件已发送（24h 后自删）');
    } catch (err: any) {
      onToast(err.message || '文件上传失败');
    } finally {
      if (mountedRef.current) {
        setUploading(false);
        setUploadProgress(null);
      }
    }
  };

  const toggleRecording = async () => {
    if (recording) {
      recorderRef.current?.stop();
      setRecording(false);
      if (recTimerRef.current) window.clearInterval(recTimerRef.current);
      recTimerRef.current = null;
      return;
    }
    if (startingRecordRef.current) return;
    startingRecordRef.current = true;
    const startConvKey = convKeyRef.current;
    const targetType = conversation.target_type;
    const targetId = conversation.target_id;
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      if (!mountedRef.current || convKeyRef.current !== startConvKey) {
        stream.getTracks().forEach((t) => t.stop());
        return;
      }
      const mr = new MediaRecorder(stream);
      cancelRecordRef.current = false;
      recChunksRef.current = [];
      recStartRef.current = Date.now();
      setRecordSecs(0);
      mr.ondataavailable = (e) => { if (e.data.size > 0) recChunksRef.current.push(e.data); };
      mr.onstop = async () => {
        stream.getTracks().forEach((t) => t.stop());
        if (cancelRecordRef.current) return;
        const duration = Math.max(1, Math.round((Date.now() - recStartRef.current) / 1000));
        const blob = new Blob(recChunksRef.current, { type: mr.mimeType || 'audio/webm' });
        if (blob.size < 200) {
          onToast('录音时间太短');
          return;
        }
        if (mountedRef.current) setUploading(true);
        try {
          const ext = blob.type.includes('ogg') ? 'ogg' : 'webm';
          const rec = await chatService.uploadFile({
            file: blob,
            filename: `voice-${Date.now()}.${ext}`,
            scope: 'chat_media',
            target_type: targetType,
            target_id: targetId,
          });
          sendMessagePacket(
            'voice',
            rec.url,
            { file_id: rec.id, duration, size_bytes: rec.size_bytes },
            { targetType, targetId },
          );
        } catch (err: any) {
          onToast(err.message || '语音发送失败');
        } finally {
          if (mountedRef.current) setUploading(false);
        }
      };
      recorderRef.current = mr;
      mr.start();
      setRecording(true);
      recTimerRef.current = window.setInterval(() => {
        const s = Math.floor((Date.now() - recStartRef.current) / 1000);
        setRecordSecs(s);
        if (s >= 60) {
          if (recTimerRef.current) {
            window.clearInterval(recTimerRef.current);
            recTimerRef.current = null;
          }
          setRecording(false);
          if (mr.state !== 'inactive') {
            try {
              mr.stop();
            } catch {
              // ignore
            }
          }
        }
      }, 300);
    } catch {
      onToast('无法访问麦克风，请检查浏览器或系统权限');
    } finally {
      startingRecordRef.current = false;
    }
  };

  const runSearch = (q: string) => {
    setSearchTerm(q);
    if (searchTimerRef.current) {
      window.clearTimeout(searchTimerRef.current);
      searchTimerRef.current = null;
    }
    const seq = ++searchSeqRef.current;
    const trimmed = q.trim();
    if (!trimmed) {
      setSearchRes([]);
      return;
    }
    const targetType = conversation.target_type;
    const targetId = conversation.target_id;
    searchTimerRef.current = window.setTimeout(async () => {
      const ck = convKeyFor(currentUser.id, {
        target_type: targetType,
        target_id: targetId,
        sender_id: targetId,
      });
      const local = await searchLocalMessages(localScope, ck, trimmed);
      if (searchSeqRef.current !== seq) return;
      setSearchRes(local);
      try {
        const remote = await chatService.searchMessages(targetType, targetId, trimmed);
        if (searchSeqRef.current !== seq) return;
        const merged = new Map<string, Message>();
        [...local, ...(remote.messages || [])].forEach((m) => merged.set(m.client_msg_id || String(m.id), m));
        setSearchRes(Array.from(merged.values()));
      } catch {
        // ignore
      }
    }, 180);
  };

  const handlePaste = (e: React.ClipboardEvent) => {
    const pastedFiles: File[] = [];
    const items = e.clipboardData.items;
    for (let i = 0; i < items.length; i++) {
      if (items[i].kind === 'file') {
        const f = items[i].getAsFile();
        if (f) pastedFiles.push(f);
      }
    }
    if (pastedFiles.length > 0) {
      e.preventDefault();
      handleUploadBatch(pastedFiles, 'auto');
    }
  };

  const handleDragEnter = (e: React.DragEvent) => {
    e.preventDefault();
    if (e.dataTransfer.types?.includes('Files')) {
      dragDepthRef.current += 1;
      setDragOver(true);
    }
  };

  const handleDragLeave = (e: React.DragEvent) => {
    e.preventDefault();
    dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
    if (dragDepthRef.current === 0) setDragOver(false);
  };

  const handleDrop = (e: React.DragEvent) => {
    e.preventDefault();
    dragDepthRef.current = 0;
    setDragOver(false);
    const files = Array.from(e.dataTransfer.files || []);
    if (files.length === 0) return;
    handleUploadBatch(files, 'auto');
  };

  const handleRecall = (m: Message) => wsClient.send('msg.recall', { message_id: m.id });

  const exportConversationMD = async () => {
    const ck = `${conversation.target_type}:${conversation.target_id}`;
    const minTs = groupDetail?.created_at ? Math.max(0, groupDetail.created_at - 60) : 0;
    const { messages: localList } = await getLocalMessages(localScope, ck, minTs, 0);
    const list = localList.length >= messages.length ? localList : messages;
    if (list.length === 0) {
      onToast('当前会话暂无可导出的聊天记录');
      return;
    }
    const md = formatConversationMarkdown(conversation.title, list);
    const blob = new Blob([md], { type: 'text/markdown;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    const safeTitle = conversation.title.replace(/[\\/:*?"<>|]/g, '_').slice(0, 40) || 'chat';
    a.href = url;
    a.download = `PrivateChat-${safeTitle}.md`;
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    onToast(`已导出 ${list.length} 条聊天记录为 Markdown`);
  };

  const handleDeleteLocal = async (m: Message) => {
    await deleteSingleLocalMessage(localScope, m.client_msg_id);
    onLocalMessageRemoved(m.client_msg_id);
    onToast('已从本机移除该条记录');
  };

  const votePoll = async (m: Message, poll: Poll, optionIndex: number) => {
    if (poll.closed) return;
    try {
      if (conversation.target_type === 'group') {
        let next: number[];
        if (poll.multi_select) {
          const mine = poll.options.filter((o) => o.votes?.includes(currentUser.id)).map((o) => o.index);
          next = mine.includes(optionIndex) ? mine.filter((x) => x !== optionIndex) : [...mine, optionIndex];
          if (next.length === 0) return;
        } else {
          next = [optionIndex];
        }
        await activityService.voteGroupPoll(conversation.target_id, poll.id, next);
      } else {
        await activityService.voteLegacyPoll(poll.id, {
          option_index: optionIndex,
          message_id: m.id,
          group_id: conversation.target_id,
        });
      }
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const joinRaffleCard = async (raffleId: string) => {
    if (raffleBusy[raffleId]) return;
    setRaffleBusy((p) => ({ ...p, [raffleId]: true }));
    try {
      await activityService.joinRaffle(conversation.target_id, raffleId);
      onToast('参与成功，祝你好运！');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setRaffleBusy((p) => ({ ...p, [raffleId]: false }));
    }
  };

  const drawRaffleCard = async (raffle: GroupRaffle) => {
    if (raffleBusy[raffle.id]) return;
    const ok = await dialogs.confirm({
      title: '确认立即开奖',
      message: `确定对「${raffle.title}」（当前 ${raffle.entry_count} 人参与，抽取 ${raffle.winner_count} 名）执行加密随机开奖？`,
      confirmText: '立即开奖',
    });
    if (!ok) return;
    setRaffleBusy((p) => ({ ...p, [raffle.id]: true }));
    try {
      await activityService.drawRaffle(conversation.target_id, raffle.id);
      onToast('开奖完成！');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setRaffleBusy((p) => ({ ...p, [raffle.id]: false }));
    }
  };

  const submitCheckinCard = async (messageId: number, note: string) => {
    if (checkinBusy[messageId]) return;
    setCheckinBusy((prev) => ({ ...prev, [messageId]: true }));
    try {
      const res = await activityService.doCheckin(conversation.target_id, note);
      onToast(`签到成功！连续 ${res.entry.streak} 天，获得 +${res.entry.earned_points} 积分`);
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setCheckinBusy((prev) => ({ ...prev, [messageId]: false }));
    }
  };

  const canRecall = (m: Message) => {
    if (m.recalled || m.id <= 0 || m.sender_kind === 'system') return false;
    const myRole = conversation.target_type === 'group' ? groupDetail?.my_role : undefined;
    const isAdmin = myRole === 'owner' || myRole === 'admin';
    if (m.sender_kind === 'user' && m.sender_id === currentUser.id) {
      return isAdmin || Math.floor(Date.now() / 1000) - m.created_at <= 120;
    }
    if (conversation.target_type !== 'group' || !isAdmin) return false;
    if (myRole === 'owner' || m.sender_kind !== 'user') return true;
    const senderMem = groupMembers.find((gm) => gm.user_id === m.sender_id);
    return !senderMem || senderMem.role === 'member';
  };

  const mentionCandidates =
    mentionQuery !== null && conversation.target_type === 'group'
      ? [
          ...(groupDetail?.my_role === 'owner' || groupDetail?.my_role === 'admin'
            ? [{ id: 0, label: '全体成员', sub: '提醒所有群成员' }]
            : []),
          ...groupBots
            .filter((b) => b.enabled)
            .map((b) => ({ id: -1000 - b.id, label: b.name, sub: b.is_builtin ? '内置指令机器人' : '群机器人' })),
          ...groupMembers
            .filter((m) => m.user_id !== currentUser.id)
            .map((m) => ({ id: m.user_id, label: m.card_name || m.nickname, sub: m.title || roleLabel(m.role) })),
        ].filter((c) => c.label.toLowerCase().includes(mentionQuery.toLowerCase()))
      : [];

  const slashCandidates = useMemo(() => {
    if (slashQuery === null || conversation.target_type !== 'group') return [];
    const base: { command: string; description: string; source: string }[] = [
      { command: '/help', description: '查看群小助手指令帮助', source: '群小助手' },
      { command: '/ping', description: '检测服务连通性与留存策略', source: '群小助手' },
      { command: '/roll', description: '多面跑团骰子（如 /roll 2d6）', source: '群小助手' },
      { command: '/choose', description: '随机做决定（如 /choose 火锅 | 烧烤）', source: '群小助手' },
      { command: '/remind', description: '群内定时提醒（支持 list / clear）', source: '群小助手' },
      { command: '/whoami', description: '查看当前触发者与群 ID', source: '群小助手' },
    ];
    for (const b of groupBots) {
      if (!b.enabled || b.is_builtin) continue;
      const cmds = safeParseJSON<BotCommandDef[]>(b.commands_json) || [];
      for (const c of cmds) {
        if (c?.command) {
          base.push({ command: c.command, description: c.description || '自定义机器人指令', source: b.name });
        }
      }
    }
    const q = slashQuery.toLowerCase();
    return base.filter((it) => it.command.slice(1).toLowerCase().includes(q) || it.description.toLowerCase().includes(q));
  }, [slashQuery, conversation.target_type, groupBots]);

  return (
    <div className="flex-1 flex h-full min-w-0 relative overflow-hidden">
      <div
        className="flex-1 flex flex-col h-full min-w-0 relative"
        onDragEnter={handleDragEnter}
        onDragLeave={handleDragLeave}
        onDragOver={(e) => e.preventDefault()}
        onDrop={handleDrop}
      >
        {dragOver && (
          <div
            className="absolute inset-3 z-40 rounded-2xl border-2 border-dashed flex flex-col items-center justify-center gap-2 pointer-events-none backdrop-blur-[2px]"
            style={{ background: 'rgba(13,148,136,0.12)', borderColor: 'var(--brand)', color: 'var(--brand)' }}
          >
            <Upload size={28} />
            <div className="text-sm font-semibold">松开鼠标发送到「{conversation.title}」</div>
            <div className="text-xs opacity-80">图片自动发送聊天图，其他文件自动上传保存</div>
          </div>
        )}
        {/* Header */}
        <header
          className="h-14 px-4 border-b flex items-center justify-between gap-3 shrink-0"
          style={{ background: 'var(--bg-main)', borderColor: 'var(--border-subtle)' }}
        >
          <div className="flex items-center gap-2.5 min-w-0">
            <button
              type="button"
              disabled={conversation.target_type !== 'dm'}
              onClick={() => {
                if (conversation.target_type === 'dm') {
                  setProfileTarget({
                    userId: conversation.target_id,
                    fallbackName: conversation.title,
                    fallbackAvatar: conversation.avatar_url,
                  });
                }
              }}
              className="border-0 bg-transparent p-0 shrink-0 cursor-pointer disabled:cursor-default"
              title={conversation.target_type === 'dm' ? '查看好友资料' : undefined}
            >
              <Avatar
                name={conversation.title}
                url={conversation.avatar_url}
                size={34}
                seed={conversation.target_type + conversation.target_id}
                isGroup={conversation.target_type === 'group'}
                status={conversation.target_type === 'dm' ? conversation.status : undefined}
                showStatus={conversation.target_type === 'dm'}
              />
            </button>
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <h2 className="text-sm font-semibold m-0 truncate">{conversation.title}</h2>
                {conversation.target_type === 'group' && (
                  <span className="text-[11px] flex items-center gap-0.5 shrink-0" style={{ color: 'var(--text-muted)' }}>
                    <Users size={11} />
                    {groupDetail?.member_count ?? conversation.member_count ?? 1}
                  </span>
                )}
              </div>
              <div className="text-[11px] flex items-center gap-1.5 truncate" style={{ color: 'var(--text-muted)' }}>
                {typingText ? (
                  <span style={{ color: 'var(--brand)' }}>{typingText}</span>
                ) : (
                  <>
                    <Clock size={10} />
                    <span>服务端 24h 自删 · 本机已留存</span>
                    {conversation.target_type === 'group' && <span>· 群文件 {groupDetail?.file_ttl_days ?? 7} 天自删</span>}
                  </>
                )}
              </div>
            </div>
          </div>

          <div className="flex items-center gap-1 shrink-0">
            <button
              type="button"
              onClick={() => setShowSearch((v) => !v)}
              className="btn-ghost p-1.5"
              style={showSearch ? { color: 'var(--brand)' } : undefined}
              title="搜索聊天记录（本机 + 服务端 24h）"
            >
              <Search size={15} />
            </button>

            <button
              type="button"
              onClick={exportConversationMD}
              className="btn-ghost p-1.5"
              title="导出本会话聊天记录为 Markdown"
            >
              <Download size={15} />
            </button>

            <button
              type="button"
              onClick={inVoice ? onLeaveVoice : onJoinVoice}
              className="btn-ghost py-1.5 px-2.5 text-xs flex items-center gap-1"
              style={inVoice || voicePeers.length > 0 ? { color: 'var(--ok)', borderColor: 'var(--ok)' } : undefined}
              title={inVoice ? '挂断语音' : voicePeers.length > 0 ? '加入当前语音频道' : '发起语音通话'}
            >
              <Phone size={14} />
              <span className="hidden sm:inline">
                {inVoice
                  ? '通话中'
                  : voicePeers.length > 0
                  ? conversation.target_type === 'dm'
                    ? '接听语音'
                    : `加入(${voicePeers.length})`
                  : '语音'}
              </span>
            </button>

            {conversation.target_type === 'group' && (
              <>
                <button type="button" onClick={() => onDrawerTabChange(drawerTab === 'activities' ? null : 'activities')} className="btn-ghost p-1.5" style={drawerTab === 'activities' ? { color: 'var(--brand)' } : undefined} title="群签到 / 投票 / 抽奖">
                  <Gift size={15} />
                </button>
                <button type="button" onClick={() => onDrawerTabChange(drawerTab === 'notice' ? null : 'notice')} className="btn-ghost p-1.5" style={drawerTab === 'notice' ? { color: 'var(--brand)' } : undefined} title="群公告">
                  <Megaphone size={15} />
                </button>
                <button type="button" onClick={() => onDrawerTabChange(drawerTab === 'files' ? null : 'files')} className="btn-ghost p-1.5" style={drawerTab === 'files' ? { color: 'var(--brand)' } : undefined} title="群文件">
                  <FolderOpen size={15} />
                </button>
                <button type="button" onClick={() => onDrawerTabChange(drawerTab === 'bots' ? null : 'bots')} className="btn-ghost p-1.5" style={drawerTab === 'bots' ? { color: 'var(--brand)' } : undefined} title="群机器人">
                  <Bot size={15} />
                </button>
                <button
                  type="button"
                  onClick={() =>
                    onDrawerTabChange(
                      drawerTab === 'settings' || drawerTab === 'members'
                        ? null
                        : (groupDetail?.pending_requests_count || 0) > 0
                        ? 'members'
                        : 'settings',
                    )
                  }
                  className="btn-ghost p-1.5 relative"
                  style={drawerTab === 'settings' || drawerTab === 'members' ? { color: 'var(--brand)' } : undefined}
                  title={
                    (groupDetail?.pending_requests_count || 0) > 0
                      ? `群成员与管理（有 ${groupDetail?.pending_requests_count} 条待审批入群申请）`
                      : '群成员与管理'
                  }
                >
                  <Settings size={15} />
                  {(groupDetail?.pending_requests_count || 0) > 0 && (
                    <span
                      className="absolute -top-1 -right-1 min-w-[15px] h-[15px] px-1 rounded-full text-[9px] font-bold text-white flex items-center justify-center"
                      style={{ background: 'var(--danger)' }}
                    >
                      {(groupDetail?.pending_requests_count || 0) > 99 ? '99+' : groupDetail?.pending_requests_count}
                    </span>
                  )}
                </button>
              </>
            )}
          </div>
        </header>

        {/* Search bar */}
        {showSearch && (
          <div className="px-4 py-2 border-b space-y-2" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
            <div className="flex gap-2">
              <input
                className="pc-input text-xs py-1.5"
                placeholder="输入关键词搜索本机历史 + 服务端近 24h 消息…"
                value={searchTerm}
                onChange={(e) => runSearch(e.target.value)}
                autoFocus
              />
              <button type="button" className="btn-ghost text-xs py-1 px-2" onClick={() => setShowSearch(false)}>关闭</button>
            </div>
            {searchTerm && (
              <div className="max-h-40 overflow-y-auto scroller space-y-1 text-xs">
                {searchRes.length === 0 ? (
                  <div style={{ color: 'var(--text-muted)' }}>未找到匹配消息</div>
                ) : (
                  searchRes.map((r) => (
                    <button
                      key={r.client_msg_id || r.id}
                      type="button"
                      onClick={() => jumpToMessage(r.id, r.client_msg_id)}
                      className="w-full text-left px-2.5 py-1.5 rounded-lg border-0 cursor-pointer transition hover:opacity-90"
                      style={{ background: 'var(--bg-elevated)', color: 'var(--text-primary)' }}
                      title="点击定位到该条消息"
                    >
                      <span className="font-medium">{r.sender_name}</span>{' '}
                      <span className="text-[10px]" style={{ color: 'var(--text-muted)' }}>{formatTime(r.created_at)}</span>
                      <div className="truncate"><HighlightText text={r.body} query={searchTerm} /></div>
                    </button>
                  ))
                )}
              </div>
            )}
          </div>
        )}

        {/* Announcement banner */}
        {conversation.target_type === 'group' && (groupDetail?.announcement || (groupDetail?.announcement_count || 0) > 0) && (
          <div
            className="px-4 py-2 text-xs border-b flex items-center gap-2 shrink-0"
            style={{ background: 'var(--brand-soft)', borderColor: 'var(--border-subtle)', color: 'var(--text-primary)' }}
          >
            <Megaphone size={14} className="shrink-0" style={{ color: 'var(--brand)' }} />
            <span className="font-semibold shrink-0" style={{ color: 'var(--brand)' }}>
              群公告{(groupDetail?.announcement_count || 0) > 1 ? ` (${groupDetail?.announcement_count})` : ''}
            </span>
            <button
              type="button"
              onClick={() => setShowAnnouncement(true)}
              className="truncate flex-1 text-left border-0 bg-transparent p-0 cursor-pointer text-inherit hover:underline"
              title="点击查看全部群公告"
            >
              {groupDetail?.announcement || '点击查看全部群公告'}
            </button>
            <button
              type="button"
              onClick={() => onDrawerTabChange('notice')}
              className="btn-ghost py-0.5 px-2 text-[11px] shrink-0"
              style={{ background: 'var(--bg-elevated)' }}
            >
              全部 / 管理
            </button>
          </div>
        )}

        {/* Messages timeline */}
        <div className="flex-1 relative min-h-0 flex flex-col">
        {showUnreadJump && firstUnreadKey && (
          <button
            type="button"
            onClick={() => {
              nearBottomRef.current = false;
              unreadDividerRef.current?.scrollIntoView({ behavior: 'smooth', block: 'center' });
              setShowUnreadJump(false);
            }}
            className="absolute top-2.5 right-4 z-10 px-3 py-1.5 rounded-full text-[11px] font-medium shadow-md border cursor-pointer inline-flex items-center gap-1 transition hover:opacity-95"
            style={{ background: 'var(--bg-elevated)', borderColor: 'var(--brand)', color: 'var(--brand)' }}
          >
            <ArrowUp size={12} />定位到 {openUnreadCount} 条未读消息
          </button>
        )}
        <div
          ref={listContainerRef}
          onScroll={handleListScroll}
          className="flex-1 overflow-y-auto scroller px-4 py-4"
        >
          <div ref={listContentRef} className="space-y-3">
          {hasMore && (
            <div className="text-center">
              <button type="button" onClick={onLoadOlder} className="btn-ghost text-xs py-1 px-3">加载更早的消息</button>
            </div>
          )}

          {messages.length === 0 && (
            <div className="h-full flex flex-col items-center justify-center text-center gap-2 py-16">
              <div className="text-xs px-3 py-1.5 rounded-full" style={{ background: 'var(--bg-panel)', color: 'var(--text-muted)' }}>
                {conversation.target_type === 'group'
                  ? '暂无消息 · 试试发送 /help 或 @群小助手'
                  : '暂无消息 · 打个招呼吧（云端消息 24h 自删，本机自动留存）'}
              </div>
            </div>
          )}

          {messages.map((m, idx) => {
            const prev = messages[idx - 1];
            const showTimeDivider = !prev || m.created_at - prev.created_at > 300;
            const isMe = m.sender_kind === 'user' && m.sender_id === currentUser.id;
            const meta = safeParseJSON<any>(m.meta_json) || {};
            const poll: Poll | null = meta.poll || null;
            const raffle: GroupRaffle | null = meta.raffle || null;
            const checkinCard: CheckinCardData | null = meta.checkin || null;
            const botCard: BotCard | null = meta.card || null;
            const isPeerRead = conversation.target_type === 'dm' && isMe && m.id > 0 && (conversation.peer_read_id || 0) >= m.id;
            const msgKey = m.client_msg_id || String(m.id);
            const isHighlighted = highlightedKey !== '' && (highlightedKey === msgKey || highlightedKey === String(m.id));

            return (
              <React.Fragment key={msgKey}>
                {showTimeDivider && (
                  <div className="flex justify-center my-1">
                    <span className="text-[10px] px-2 py-0.5 rounded-full" style={{ color: 'var(--text-muted)' }}>
                      {formatTime(m.created_at)}
                    </span>
                  </div>
                )}

                {firstUnreadKey === msgKey && (
                  <div ref={unreadDividerRef} className="flex items-center gap-2.5 my-2 px-2">
                    <div className="flex-1 h-px" style={{ background: 'var(--brand)', opacity: 0.35 }} />
                    <span
                      className="text-[11px] font-medium px-2.5 py-0.5 rounded-full shrink-0"
                      style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
                    >
                      以下为新消息（{openUnreadCount} 条未读）
                    </span>
                    <div className="flex-1 h-px" style={{ background: 'var(--brand)', opacity: 0.35 }} />
                  </div>
                )}

                {m.kind === 'system' ? (
                  <div className="flex justify-center">
                    <span className="text-[11px] px-3 py-1 rounded-full max-w-[85%] text-center" style={{ background: 'var(--bg-panel)', color: 'var(--text-muted)' }}>
                      {m.body}
                    </span>
                  </div>
                ) : m.recalled ? (
                  <div className="flex justify-center">
                    <span className="text-[11px] px-2.5 py-0.5 rounded-full" style={{ color: 'var(--text-muted)' }}>
                      {m.sender_name || '成员'} 撤回了一条消息
                    </span>
                  </div>
                ) : (
                  <div
                    data-msg-id={m.id > 0 ? m.id : undefined}
                    data-client-id={msgKey}
                    className={`group flex gap-2.5 rounded-xl px-1.5 py-1 -mx-1.5 transition-all duration-300 ${isMe ? 'flex-row-reverse' : 'flex-row'}`}
                    style={isHighlighted ? { background: 'var(--brand-soft)', boxShadow: '0 0 0 1.5px var(--brand)' } : undefined}
                  >
                    <button
                      type="button"
                      disabled={isMe || m.sender_kind === 'bot' || m.sender_id <= 0}
                      onClick={(e) => {
                        e.stopPropagation();
                        if (!isMe && m.sender_kind !== 'bot' && m.sender_id > 0) {
                          const gm = conversation.target_type === 'group'
                            ? groupMembers.find((x) => x.user_id === m.sender_id)
                            : undefined;
                          setProfileTarget({
                            userId: m.sender_id,
                            fallbackName: m.sender_name || conversation.title,
                            fallbackAvatar: m.sender_avatar || (conversation.target_type === 'dm' ? conversation.avatar_url : ''),
                            groupRole: gm?.role,
                            groupTitle: gm?.title || m.sender_title,
                            groupCardName: gm?.card_name,
                            canMention: conversation.target_type === 'group',
                          });
                        }
                      }}
                      className="border-0 bg-transparent p-0 self-start shrink-0 cursor-pointer disabled:cursor-default"
                      title={!isMe && m.sender_kind !== 'bot' && m.sender_id > 0 ? `查看 ${m.sender_name || '对方'} 资料` : undefined}
                    >
                      <Avatar
                        name={m.sender_name || '成员'}
                        url={m.sender_avatar}
                        size={34}
                        seed={m.sender_kind === 'bot' ? 'bot' : m.sender_id}
                        isBot={m.sender_kind === 'bot'}
                      />
                    </button>
                    <div className={`max-w-[74%] flex flex-col ${isMe ? 'items-end' : 'items-start'}`}>
                      <div className="flex items-center gap-1.5 mb-1 text-[11px]" style={{ color: 'var(--text-muted)' }}>
                        {!isMe && <span className="font-medium" style={{ color: 'var(--text-secondary)' }}>{m.sender_name}</span>}
                        {m.sender_title && (
                          <span
                            className="text-[10px] px-1 rounded"
                            style={{
                              background: m.sender_kind === 'bot' ? 'var(--brand-soft)' : 'rgba(217,119,6,0.14)',
                              color: m.sender_kind === 'bot' ? 'var(--brand)' : 'var(--warn)',
                            }}
                          >
                            {m.sender_title}
                          </span>
                        )}
                        {isMe && isPeerRead && (
                          <span className="flex items-center gap-0.5 text-[10px]" style={{ color: 'var(--brand)' }} title="对方已读">
                            <CheckCheck size={12} />已读
                          </span>
                        )}
                      </div>

                      <div className={`flex items-end gap-1.5 ${isMe ? 'flex-row-reverse' : 'flex-row'}`}>
                        <div
                          onContextMenu={(e) => {
                            e.preventDefault();
                            e.stopPropagation();
                            setMsgCtx({
                              x: Math.min(e.clientX, window.innerWidth - 170),
                              y: Math.min(e.clientY, window.innerHeight - 170),
                              msg: m,
                            });
                          }}
                          className="rounded-2xl px-3.5 py-2 text-[13px] leading-relaxed break-words select-text"
                          style={
                            m.kind === 'image' || m.kind === 'dice' || m.kind === 'rps' || m.kind === 'card'
                              ? { padding: m.kind === 'image' ? 4 : 0, background: 'transparent' }
                              : isMe
                              ? { background: 'var(--bg-bubble-me)', color: '#fff', borderTopRightRadius: 4 }
                              : { background: 'var(--bg-bubble-other)', color: 'var(--text-primary)', borderTopLeftRadius: 4 }
                          }
                        >
                          {meta.reply_snippet && (
                            <button
                              type="button"
                              onClick={() => jumpToMessage(meta.reply_snippet.id)}
                              className="block text-left text-[11px] mb-1.5 pl-2 border-0 border-l-2 bg-transparent cursor-pointer opacity-85 hover:opacity-100 truncate max-w-[260px]"
                              style={{ borderColor: isMe && m.kind !== 'dice' && m.kind !== 'rps' ? 'rgba(255,255,255,0.65)' : 'var(--brand)', color: m.kind === 'dice' || m.kind === 'rps' ? 'var(--text-secondary)' : 'inherit' }}
                              title="点击定位到原消息"
                            >
                              {meta.reply_snippet.sender_name}: {meta.reply_snippet.body}
                            </button>
                          )}

                          {m.kind === 'text' && renderRichText(m.body, isMe, currentUser.nickname)}

                          {(m.kind === 'dice' || m.kind === 'rps') && (
                            <GameMessageCard
                              kind={m.kind}
                              body={m.body}
                              meta={meta}
                              pending={m.id < 0 && !m.send_failed}
                              createdAt={m.created_at}
                            />
                          )}

                          {m.kind === 'image' && (
                            <ChatImageBubble
                              url={m.body}
                              filename={meta.filename}
                              sizeBytes={meta.size_bytes}
                              expiresAt={meta.expires_at || m.expires_at}
                              onPreview={openImagePreview}
                            />
                          )}

                          {m.kind === 'voice' && (
                            <ChatVoiceBubble
                              url={m.body}
                              duration={meta.duration}
                              expiresAt={meta.expires_at || m.expires_at}
                            />
                          )}

                          {m.kind === 'file' && (() => {
                            const fileExpired = Boolean(meta.expires_at && meta.expires_at <= Math.floor(Date.now() / 1000));
                            const fileHref = chatService.authFileURL(meta.url || (meta.file_id ? `/api/files/${meta.file_id}` : ''), true);
                            return (
                              <div className="flex items-center gap-2.5 min-w-[210px]" style={fileExpired ? { opacity: 0.7 } : undefined}>
                                <FileText size={22} className="shrink-0" />
                                <div className="min-w-0 flex-1">
                                  <div className="text-xs font-medium break-all">{meta.filename || m.body}</div>
                                  <div className="text-[10px] opacity-80 mt-0.5">
                                    {formatBytes(meta.size_bytes || 0)} · {fileExpired ? '已超过留存期并自动清理' : formatCountdown(meta.expires_at)}
                                  </div>
                                </div>
                                {!fileExpired && fileHref && (
                                  <a
                                    href={fileHref}
                                    className="p-1.5 rounded-lg bg-black/10 hover:bg-black/20 shrink-0"
                                    style={{ color: 'inherit' }}
                                    title="下载"
                                  >
                                    <Download size={14} />
                                  </a>
                                )}
                              </div>
                            );
                          })()}

                          {m.kind === 'poll' && poll && (
                            <PollMessageCard
                              poll={poll}
                              currentUserId={currentUser.id}
                              onVote={(optIdx) => votePoll(m, poll, optIdx)}
                            />
                          )}

                          {m.kind === 'raffle' && raffle && (
                            <RaffleMessageCard
                              raffle={raffle}
                              currentUserId={currentUser.id}
                              isGroupAdmin={groupDetail?.my_role === 'owner' || groupDetail?.my_role === 'admin'}
                              busy={Boolean(raffleBusy[raffle.id])}
                              onJoin={() => joinRaffleCard(raffle.id)}
                              onDraw={() => drawRaffleCard(raffle)}
                            />
                          )}

                          {m.kind === 'checkin' && checkinCard && (
                            <CheckinMessageCard
                              checkinCard={checkinCard}
                              currentUserId={currentUser.id}
                              groupMemberCount={groupDetail?.member_count || 0}
                              busy={Boolean(checkinBusy[m.id])}
                              onSubmit={(note) => submitCheckinCard(m.id, note)}
                              onOpenLeaderboard={() => onDrawerTabChange('activities')}
                            />
                          )}

                          {m.kind === 'card' && botCard && (
                            <BotCardMessage
                              card={botCard}
                              isGroupAdmin={groupDetail?.my_role === 'owner' || groupDetail?.my_role === 'admin'}
                              groupMembers={groupMembers}
                              onAction={(actionId, inputs) => handleBotCardAction(m.id, actionId, inputs)}
                              onRunCommand={(cmd) => handleSendText(cmd)}
                              onPreviewImage={openImagePreview}
                            />
                          )}
                        </div>

                        {/* Failed delivery indicator + 1-click retry */}
                        {m.send_failed && (
                          <button
                            type="button"
                            onClick={() => retryFailedMessage(m)}
                            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg border-0 cursor-pointer text-[11px] font-medium shrink-0"
                            style={{ background: 'rgba(220,38,38,0.12)', color: 'var(--danger)' }}
                            title={m.send_error || '发送失败，点击重发'}
                          >
                            <AlertCircle size={12} />
                            <RotateCcw size={11} />
                            <span>重发</span>
                          </button>
                        )}

                        {/* Message actions */}
                        <div className="flex items-center gap-0.5 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition shrink-0">
                          {m.kind === 'text' && (
                            <button
                              type="button"
                              onClick={() => copyTextToClipboard(m.body).then((ok) => onToast(ok ? '已复制' : '复制失败'))}
                              className="p-1 rounded border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
                              style={{ color: 'var(--text-muted)' }}
                              title="复制"
                            >
                              <Copy size={12} />
                            </button>
                          )}
                          {m.id > 0 && (
                            <button
                              type="button"
                              onClick={() => setReplyTo(m)}
                              className="p-1 rounded border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
                              style={{ color: 'var(--text-muted)' }}
                              title="引用回复"
                            >
                              <CornerUpLeft size={12} />
                            </button>
                          )}
                          {canRecall(m) && (
                            <button
                              type="button"
                              onClick={() => handleRecall(m)}
                              className="p-1 rounded border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
                              style={{ color: 'var(--text-muted)' }}
                              title="撤回"
                            >
                              <Undo2 size={12} />
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={() => handleDeleteLocal(m)}
                            className="p-1 rounded border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
                            style={{ color: 'var(--text-muted)' }}
                            title="仅删除本机记录"
                          >
                            <Trash2 size={12} />
                          </button>
                        </div>
                      </div>
                    </div>
                  </div>
                )}
              </React.Fragment>
            );
          })}
          <div ref={listEndRef} />
          </div>
        </div>
        {showScrollBottom && (
          <button
            type="button"
            onClick={scrollToBottom}
            className="absolute right-4 bottom-3 z-20 inline-flex items-center gap-1 px-3 py-1.5 rounded-full text-xs font-medium border shadow-md cursor-pointer transition"
            style={{
              background: newBelowCount > 0 ? 'var(--brand-solid)' : 'var(--bg-elevated)',
              color: newBelowCount > 0 ? '#fff' : 'var(--text-primary)',
              borderColor: newBelowCount > 0 ? 'transparent' : 'var(--border-subtle)',
            }}
          >
            <ArrowDown size={13} />
            <span>{newBelowCount > 0 ? `${newBelowCount} 条新消息` : '回到底部'}</span>
          </button>
        )}
        </div>

        {/* Reply banner */}
        {replyTo && (
          <div className="px-4 py-1.5 border-t flex items-center justify-between gap-2 text-xs" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
            <span className="truncate" style={{ color: 'var(--text-secondary)' }}>
              引用 <strong>{replyTo.sender_name}</strong>：{replyTo.kind === 'text' || replyTo.kind === 'dice' || replyTo.kind === 'rps' ? replyTo.body : `[${replyTo.kind}]`}
            </span>
            <button type="button" onClick={() => setReplyTo(null)} className="p-0.5 border-0 bg-transparent cursor-pointer text-inherit"><X size={14} /></button>
          </div>
        )}

        {/* Horizontal drag handle to resize composer height */}
        <div
          className={`resizer-y ${draggingComposer ? 'dragging' : ''}`}
          onMouseDown={startComposerDrag}
          onDoubleClick={() => {
            setComposerHeight(142);
            localStorage.setItem('pc_composer_h', '142');
          }}
          title="拖动调整输入框高度（双击还原）"
        />

        {/* Composer */}
        <footer
          className="px-3 py-2 shrink-0 relative flex flex-col"
          style={{ background: 'var(--bg-main)', height: composerHeight }}
        >
          {/* @mention autocomplete */}
          {mentionCandidates.length > 0 && (
            <div
              role="listbox"
              aria-label="提及群成员"
              className="absolute bottom-full left-3 mb-2 w-64 max-h-52 overflow-y-auto scroller rounded-xl border p-1 shadow-lg z-30"
              style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
            >
              {mentionCandidates.map((c, idx) => {
                const activeIdx = Math.min(mentionIndex, mentionCandidates.length - 1);
                const selected = idx === activeIdx;
                return (
                  <button
                    key={c.id}
                    type="button"
                    role="option"
                    aria-selected={selected}
                    onMouseEnter={() => setMentionIndex(idx)}
                    onClick={() => insertMention(c.label)}
                    className="w-full text-left px-2.5 py-1.5 rounded-lg border-0 cursor-pointer flex items-center justify-between text-xs"
                    style={{
                      background: selected ? 'var(--bg-active)' : 'transparent',
                      color: selected ? 'var(--brand)' : 'var(--text-primary)',
                    }}
                  >
                    <span className="font-medium truncate">@{c.label}</span>
                    <span className="text-[10px] shrink-0 ml-2" style={{ color: 'var(--text-muted)' }}>{c.sub}</span>
                  </button>
                );
              })}
              <div className="px-2 py-1 text-[10px] border-t mt-0.5" style={{ borderColor: 'var(--border-subtle)', color: 'var(--text-muted)' }}>
                ↑↓ 选择 · Enter / Tab 确认 · Esc 关闭
              </div>
            </div>
          )}

          {/* Slash command autocomplete popup for group bots */}
          {mentionCandidates.length === 0 && slashCandidates.length > 0 && (
            <div
              role="listbox"
              aria-label="机器人指令建议"
              className="absolute bottom-full left-3 mb-2 w-80 max-h-56 overflow-y-auto scroller rounded-xl border shadow-lg z-20 p-1"
              style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
            >
              {slashCandidates.map((c, idx) => {
                const activeIdx = Math.min(slashIndex, slashCandidates.length - 1);
                const selected = idx === activeIdx;
                return (
                  <button
                    key={`${c.source}:${c.command}`}
                    type="button"
                    role="option"
                    aria-selected={selected}
                    onMouseEnter={() => setSlashIndex(idx)}
                    onClick={() => insertSlashCommand(c.command)}
                    className="w-full text-left px-2.5 py-1.5 rounded-lg border-0 cursor-pointer flex items-center justify-between gap-2 text-xs"
                    style={{
                      background: selected ? 'var(--bg-active)' : 'transparent',
                      color: selected ? 'var(--brand)' : 'var(--text-primary)',
                    }}
                  >
                    <div className="min-w-0 truncate">
                      <code className="font-mono font-semibold">{c.command}</code>
                      <span className="ml-2 text-[11px]" style={{ color: 'var(--text-secondary)' }}>{c.description}</span>
                    </div>
                    <span className="text-[10px] shrink-0" style={{ color: 'var(--text-muted)' }}>{c.source}</span>
                  </button>
                );
              })}
              <div className="px-2 py-1 text-[10px] border-t mt-0.5" style={{ borderColor: 'var(--border-subtle)', color: 'var(--text-muted)' }}>
                ↑↓ 选择指令 · Enter / Tab 补全 · Esc 关闭
              </div>
            </div>
          )}

          {/* Emoji & Custom Stickers Picker */}
          {showEmoji && (
            <div
              className="absolute bottom-full left-3 mb-2 w-[310px] rounded-xl border shadow-lg z-20 overflow-hidden"
              style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
            >
              <div className="flex border-b text-xs" style={{ borderColor: 'var(--border-subtle)' }}>
                <button
                  type="button"
                  className="flex-1 py-2 border-0 cursor-pointer"
                  style={{ background: emojiTab === 'emoji' ? 'var(--bg-active)' : 'transparent', color: emojiTab === 'emoji' ? 'var(--brand)' : 'var(--text-secondary)' }}
                  onClick={() => setEmojiTab('emoji')}
                >
                  表情
                </button>
                <button
                  type="button"
                  className="flex-1 py-2 border-0 cursor-pointer"
                  style={{ background: emojiTab === 'sticker' ? 'var(--bg-active)' : 'transparent', color: emojiTab === 'sticker' ? 'var(--brand)' : 'var(--text-secondary)' }}
                  onClick={() => setEmojiTab('sticker')}
                >
                  收藏表情 ({stickers.length})
                </button>
              </div>
              {emojiTab === 'emoji' ? (
                <div className="p-2.5 grid grid-cols-8 gap-1">
                  {QUICK_EMOJIS.map((em) => (
                    <button key={em} type="button" className="w-8 h-8 rounded-lg border-0 bg-transparent cursor-pointer text-lg hover:bg-black/5 dark:hover:bg-white/10" onClick={() => onDraftChange(draft + em)}>
                      {em}
                    </button>
                  ))}
                </div>
              ) : (
                <div className="p-2.5 space-y-2 max-h-52 overflow-y-auto scroller">
                  <label className="btn-ghost w-full text-center text-xs py-1 block cursor-pointer">
                    + 添加本地收藏表情
                    <input type="file" accept="image/*" className="hidden" onChange={handleAddSticker} />
                  </label>
                  <div className="grid grid-cols-4 gap-2">
                    {stickers.map((s) => (
                      <div key={s.id} className="relative group">
                        <img src={s.data_url} alt={s.name} className="w-full h-14 object-cover rounded-lg cursor-pointer border" style={{ borderColor: 'var(--border-subtle)' }} onClick={() => sendSticker(s)} />
                        <button
                          type="button"
                          onClick={async () => { await removeSticker(s.id); setStickers((p) => p.filter((x) => x.id !== s.id)); }}
                          className="absolute -top-1 -right-1 w-4 h-4 rounded-full bg-red-600 text-white border-0 text-[10px] hidden group-hover:flex items-center justify-center cursor-pointer"
                        >
                          ×
                        </button>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}

          <div className="flex items-center gap-1 mb-2">
            <button type="button" onClick={() => setShowEmoji((v) => !v)} className="p-1.5 rounded-lg border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10" style={{ color: 'var(--text-secondary)' }} title="表情与收藏">
              <Smile size={18} />
            </button>

            <label className="p-1.5 rounded-lg cursor-pointer hover:bg-black/5 dark:hover:bg-white/10" style={{ color: 'var(--text-secondary)' }} title={prefs.compress_images ? '发送图片（支持多选，自动压缩 WebP）' : '发送原图（支持多选）'}>
              <ImageIcon size={18} />
              <input
                type="file"
                accept="image/*"
                multiple
                className="hidden"
                onChange={(e) => {
                  const files = Array.from(e.target.files || []);
                  if (files.length > 0) handleUploadBatch(files, 'image');
                  e.target.value = '';
                }}
              />
            </label>

            <label className="p-1.5 rounded-lg cursor-pointer hover:bg-black/5 dark:hover:bg-white/10" style={{ color: 'var(--text-secondary)' }} title={conversation.target_type === 'group' ? '发送群文件（支持多选，7 天自删）' : '发送文件（支持多选，24h 自删）'}>
              <Paperclip size={18} />
              <input
                type="file"
                multiple
                className="hidden"
                onChange={(e) => {
                  const files = Array.from(e.target.files || []);
                  if (files.length > 0) handleUploadBatch(files, 'file');
                  e.target.value = '';
                }}
              />
            </label>

            <button
              type="button"
              onClick={toggleRecording}
              className="px-2 py-1 rounded-lg border-0 cursor-pointer flex items-center gap-1 text-xs"
              style={{ background: recording ? 'rgba(220,38,38,0.12)' : 'transparent', color: recording ? 'var(--danger)' : 'var(--text-secondary)' }}
              title="录制语音消息"
            >
              {recording ? <Square size={14} /> : <Mic size={17} />}
              {recording && <span>{recordSecs}s 点击发送</span>}
            </button>

            <span className="w-px h-4 mx-0.5 shrink-0" style={{ background: 'var(--border-subtle)' }} aria-hidden="true" />

            <button
              type="button"
              onClick={() => handleSendGame('dice')}
              className="p-1.5 rounded-lg border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
              style={{ color: 'var(--text-secondary)' }}
              title="掷骰子（服务端随机 1–6 点，私聊/群聊可用）"
              aria-label="掷骰子"
            >
              <Dices size={18} />
            </button>

            <button
              type="button"
              onClick={() => handleSendGame('rps')}
              className="p-1.5 rounded-lg border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
              style={{ color: 'var(--text-secondary)' }}
              title="剪刀石头布（服务端随机出拳，私聊/群聊可用）"
              aria-label="剪刀石头布"
            >
              <Hand size={17} />
            </button>

            {uploading && (
              <div className="ml-2 flex items-center gap-2 min-w-0 max-w-[260px]">
                <span className="text-[11px] truncate" style={{ color: 'var(--brand)' }}>
                  {uploadProgress ? `上传 ${uploadProgress.label} (${uploadProgress.pct}%)` : '上传中…'}
                </span>
                {uploadProgress && (
                  <div className="w-16 h-1.5 rounded-full overflow-hidden shrink-0" style={{ background: 'var(--bg-input)' }}>
                    <div className="h-full transition-all duration-150" style={{ width: `${uploadProgress.pct}%`, background: 'var(--brand-solid)' }} />
                  </div>
                )}
              </div>
            )}
          </div>

          <div className="flex-1 flex flex-col min-h-0 gap-1.5">
            <textarea
              ref={inputRef}
              value={draft}
              onChange={(e) => handleInputChange(e.target.value)}
              onPaste={handlePaste}
              onKeyDown={(e) => {
                // Respect Chinese/CJK IME composition so pressing Enter to commit characters never sends premature messages
                if (e.nativeEvent.isComposing || e.keyCode === 229) return;
                if (mentionCandidates.length > 0) {
                  if (e.key === 'ArrowDown') {
                    e.preventDefault();
                    setMentionIndex((i) => (i + 1) % mentionCandidates.length);
                    return;
                  }
                  if (e.key === 'ArrowUp') {
                    e.preventDefault();
                    setMentionIndex((i) => (i - 1 + mentionCandidates.length) % mentionCandidates.length);
                    return;
                  }
                  if (e.key === 'Enter' || e.key === 'Tab') {
                    e.preventDefault();
                    const pick = mentionCandidates[Math.min(mentionIndex, mentionCandidates.length - 1)];
                    if (pick) insertMention(pick.label);
                    return;
                  }
                  if (e.key === 'Escape') {
                    e.preventDefault();
                    setMentionQuery(null);
                    setMentionIndex(0);
                    return;
                  }
                }
                if (slashCandidates.length > 0) {
                  if (e.key === 'ArrowDown') {
                    e.preventDefault();
                    setSlashIndex((i) => (i + 1) % slashCandidates.length);
                    return;
                  }
                  if (e.key === 'ArrowUp') {
                    e.preventDefault();
                    setSlashIndex((i) => (i - 1 + slashCandidates.length) % slashCandidates.length);
                    return;
                  }
                  if (e.key === 'Tab' || (e.key === 'Enter' && draft.trim() === '/')) {
                    e.preventDefault();
                    const pick = slashCandidates[Math.min(slashIndex, slashCandidates.length - 1)];
                    if (pick) insertSlashCommand(pick.command);
                    return;
                  }
                  if (e.key === 'Escape') {
                    e.preventDefault();
                    setSlashQuery(null);
                    setSlashIndex(0);
                    return;
                  }
                }
                if (e.key === 'Escape') {
                  if (showEmoji) { setShowEmoji(false); return; }
                  if (replyTo) { setReplyTo(null); return; }
                  if (showSearch) { setShowSearch(false); return; }
                }
                if (prefs.send_shortcut === 'ctrl_enter') {
                  if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
                    e.preventDefault();
                    handleSendText();
                  }
                } else if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault();
                  handleSendText();
                }
              }}
              placeholder={conversation.target_type === 'group' ? '输入消息，@提醒成员，或 /help 调用群小助手…' : '输入消息…'}
              className="pc-input resize-none flex-1 min-h-0 py-2 text-[13px] leading-relaxed"
            />
            <div className="flex items-center justify-end gap-2 shrink-0">
              <span className="text-[11px] mr-auto hidden sm:inline" style={{ color: 'var(--text-muted)' }}>
                {prefs.send_shortcut === 'ctrl_enter' ? 'Ctrl+Enter 发送 · Enter 换行' : 'Enter 发送 · Shift+Enter 换行'}
              </span>
              <button type="button" onClick={() => handleSendText()} disabled={!draft.trim()} className="btn-primary py-1.5 px-5 flex items-center gap-1.5 shrink-0">
                <Send size={14} /><span>发送</span>
              </button>
            </div>
          </div>
        </footer>
      </div>

      {/* Group drawer with draggable splitter on wide viewports */}
      {conversation.target_type === 'group' && groupDetail && drawerTab && (
        <>
          {!isNarrow && (
            <div
              className={`resizer-x ${draggingDrawer ? 'dragging' : ''}`}
              onMouseDown={startDrawerDrag}
              onDoubleClick={() => {
                setDrawerWidth(350);
                localStorage.setItem('pc_drawer_w', '350');
              }}
              title="拖动调整右侧面板宽度（双击还原）"
            />
          )}
          <Suspense fallback={null}>
            <GroupDrawer
              group={groupDetail}
              currentUserId={currentUser.id}
              friends={friends}
              tab={drawerTab}
              width={drawerWidth}
              overlay={isNarrow}
              filesVersion={filesVersion}
              activitiesVersion={activitiesVersion}
              announcementsVersion={announcementsVersion}
              membersVersion={membersVersion}
              modulesVersion={modulesVersion}
              botsVersion={botsVersion}
              onTabChange={onDrawerTabChange}
              onClose={() => onDrawerTabChange(null)}
              onGroupUpdated={onGroupUpdated}
              onToast={onToast}
              onSendBotTest={(cmd) => handleSendText(cmd)}
              onOpenDM={onOpenDM}
              onSendFriendRequest={onSendFriendRequest}
              onViewUserProfile={(t) => setProfileTarget(t)}
            />
          </Suspense>
        </>
      )}

      {/* Full user profile modal (view signature/status, add friend, send DM, @mention) */}
      <UserProfileModal
        target={profileTarget}
        onClose={() => setProfileTarget(null)}
        onOpenDM={
          conversation.target_type === 'dm' && profileTarget?.userId === conversation.target_id
            ? undefined
            : (uid) => onOpenDM?.(uid)
        }
        onMention={(displayName) => {
          onDraftChange(`${draft}${draft && !draft.endsWith(' ') ? ' ' : ''}@${displayName} `);
          inputRef.current?.focus();
        }}
        onToast={onToast}
      />

      {/* Custom message right-click menu */}
      {msgCtx && (
        <div className="ctx-menu" style={{ left: msgCtx.x, top: msgCtx.y }} onClick={(e) => e.stopPropagation()}>
          {msgCtx.msg.kind === 'image' && (
            <a
              href={chatService.authFileURL(msgCtx.msg.body, true)}
              download
              className="ctx-item no-underline"
              onClick={() => setMsgCtx(null)}
            >
              <Download size={13} />保存图片
            </a>
          )}
          {msgCtx.msg.kind === 'text' && (
            <button
              type="button"
              className="ctx-item"
              onClick={() => {
                copyTextToClipboard(msgCtx.msg.body).then((ok) => onToast(ok ? '已复制消息' : '复制失败'));
                setMsgCtx(null);
              }}
            >
              <Copy size={13} />复制文本
            </button>
          )}
          {msgCtx.msg.id > 0 && (
            <button
              type="button"
              className="ctx-item"
              onClick={() => {
                setReplyTo(msgCtx.msg);
                setMsgCtx(null);
              }}
            >
              <CornerUpLeft size={13} />引用回复
            </button>
          )}
          {canRecall(msgCtx.msg) && (
            <button
              type="button"
              className="ctx-item"
              onClick={() => {
                handleRecall(msgCtx.msg);
                setMsgCtx(null);
              }}
            >
              <Undo2 size={13} />撤回消息
            </button>
          )}
          <div className="ctx-sep" />
          <button
            type="button"
            className="ctx-item danger"
            onClick={() => {
              handleDeleteLocal(msgCtx.msg);
              setMsgCtx(null);
            }}
          >
            <Trash2 size={13} />仅从本机删除
          </button>
        </div>
      )}

      {/* Image preview gallery modal with zoom, rotate, and ←/→ navigation */}
      <ImageLightboxModal
        messages={messages}
        previewImage={previewImage}
        onChangePreview={setPreviewImage}
      />

      {/* Group Announcements modal (all announcements) */}
      <GroupAnnouncementsModal
        open={showAnnouncement}
        loading={loadingAnnouncements}
        announcements={announcementList}
        fallbackAnnouncement={groupDetail?.announcement}
        isAdmin={groupDetail?.my_role === 'owner' || groupDetail?.my_role === 'admin'}
        onClose={() => setShowAnnouncement(false)}
        onManage={() => {
          setShowAnnouncement(false);
          onDrawerTabChange('notice');
        }}
        onToast={onToast}
      />
      {/* Ephemeral actor-only Bot Card private modal (never persisted or broadcast) */}
      <Modal
        open={Boolean(privateModal)}
        onClose={() => setPrivateModal(null)}
        title={privateModal?.title || '仅自己可见'}
      >
        {privateModal && (
          <div className="space-y-4">
            <div
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-[11px] font-medium"
              style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
            >
              仅自己可见 · 不会写入群聊记录
            </div>
            <pre
              className="m-0 p-3.5 rounded-xl border text-xs leading-relaxed whitespace-pre-wrap break-words font-mono select-text"
              style={{
                background: 'var(--bg-panel)',
                borderColor: 'var(--border-subtle)',
                color: 'var(--text-primary)',
              }}
            >
              {privateModal.content}
            </pre>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                className="btn-ghost inline-flex items-center gap-1.5"
                onClick={() => {
                  const textToCopy = privateModal.copy_text || privateModal.content;
                  copyTextToClipboard(textToCopy).then((ok) =>
                    onToast(ok ? '已复制到剪贴板' : '复制失败，请手动选中复制'),
                  );
                }}
              >
                <Copy size={13} />
                {privateModal.copy_text ? '复制关键信息' : '复制全部'}
              </button>
              <button
                type="button"
                className="btn-primary"
                autoFocus
                onClick={() => setPrivateModal(null)}
              >
                我知道了
              </button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
};
