import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { Message } from '../types';

interface UseChatScrollOptions {
  convKey: string;
  messages: Message[];
  currentUserId: number;
  jumpTarget?: { seq: number; serverId?: number; clientMsgId?: string } | null;
  handledJumpSeqRef: React.MutableRefObject<number>;
}

/**
 * 聊天消息列表吸底锚定、历史前插保位与 ResizeObserver 防顶出状态机。
 */
export function useChatScroll({
  convKey,
  messages,
  currentUserId,
  jumpTarget,
  handledJumpSeqRef,
}: UseChatScrollOptions) {
  const [showScrollBottom, setShowScrollBottom] = useState(false);
  const [newBelowCount, setNewBelowCount] = useState(0);

  const listContainerRef = useRef<HTMLDivElement>(null);
  const listContentRef = useRef<HTMLDivElement>(null);
  const listEndRef = useRef<HTMLDivElement>(null);

  const prevConvKeyRef = useRef('');
  const prevLenRef = useRef(0);
  const prevFirstKeyRef = useRef('');
  const prevLastKeyRef = useRef('');
  const prevScrollHeightRef = useRef(0);
  const prevClientHeightRef = useRef(0);
  const lastScrollTopRef = useRef(0);
  const autoScrollUntilRef = useRef(0);
  const nearBottomRef = useRef(true);

  useLayoutEffect(() => {
    const el = listContainerRef.current;
    const hasPendingJump = Boolean(jumpTarget && jumpTarget.seq !== handledJumpSeqRef.current);
    const firstKey = messages.length > 0 ? (messages[0].client_msg_id || String(messages[0].id)) : '';
    const lastKey =
      messages.length > 0
        ? (messages[messages.length - 1].client_msg_id || String(messages[messages.length - 1].id))
        : '';

    const pinToBottom = (smooth = false) => {
      if (!el) return;
      if (smooth) {
        autoScrollUntilRef.current = Date.now() + 450;
        el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
      } else {
        autoScrollUntilRef.current = 0;
        el.scrollTop = el.scrollHeight;
      }
      lastScrollTopRef.current = el.scrollTop;
      prevScrollHeightRef.current = el.scrollHeight;
      prevClientHeightRef.current = el.clientHeight;
      nearBottomRef.current = true;
    };

    if (prevConvKeyRef.current !== convKey) {
      prevConvKeyRef.current = convKey;
      prevLenRef.current = messages.length;
      prevFirstKeyRef.current = firstKey;
      prevLastKeyRef.current = lastKey;
      nearBottomRef.current = true;
      autoScrollUntilRef.current = 0;
      setShowScrollBottom(false);
      setNewBelowCount(0);
      if (messages.length > 0 && !hasPendingJump) {
        pinToBottom(false);
      } else if (el) {
        prevScrollHeightRef.current = el.scrollHeight;
        prevClientHeightRef.current = el.clientHeight;
        lastScrollTopRef.current = el.scrollTop;
      }
      return;
    }

    if (prevLenRef.current === 0 && messages.length > 0) {
      if (!hasPendingJump) pinToBottom(false);
      setShowScrollBottom(false);
      setNewBelowCount(0);
    } else if (
      messages.length > prevLenRef.current &&
      firstKey !== prevFirstKeyRef.current &&
      lastKey === prevLastKeyRef.current
    ) {
      // 顶部插入更早历史：严格保持阅读位置，不误增底部未读计数
      if (el) {
        const delta = el.scrollHeight - prevScrollHeightRef.current;
        if (delta > 0) {
          el.scrollTop += delta;
          lastScrollTopRef.current = el.scrollTop;
        }
      }
    } else if (lastKey !== prevLastKeyRef.current && messages.length > 0) {
      const lastMsg = messages[messages.length - 1];
      const sentByMe = lastMsg?.sender_kind === 'user' && lastMsg.sender_id === currentUserId;
      const added = Math.max(1, messages.length - prevLenRef.current);
      if (nearBottomRef.current || sentByMe) {
        if (!hasPendingJump) pinToBottom(added <= 2 && prevLenRef.current > 0);
        setNewBelowCount(0);
        setShowScrollBottom(false);
      } else {
        setNewBelowCount((c) => c + added);
        setShowScrollBottom(true);
      }
    } else if (nearBottomRef.current && !hasPendingJump && messages.length > 0) {
      // 卡片/元数据原地增高时保持吸底
      pinToBottom(false);
    }

    prevLenRef.current = messages.length;
    prevFirstKeyRef.current = firstKey;
    prevLastKeyRef.current = lastKey;
    if (el) {
      prevScrollHeightRef.current = el.scrollHeight;
      prevClientHeightRef.current = el.clientHeight;
    }
  }, [convKey, messages, currentUserId, jumpTarget, handledJumpSeqRef]);

  useEffect(() => {
    const container = listContainerRef.current;
    const content = listContentRef.current;
    if (!container || !content || typeof ResizeObserver === 'undefined') return;
    const syncBottom = () => {
      if (nearBottomRef.current) {
        container.scrollTop = container.scrollHeight;
        lastScrollTopRef.current = container.scrollTop;
      }
      prevScrollHeightRef.current = container.scrollHeight;
      prevClientHeightRef.current = container.clientHeight;
    };
    const ro = new ResizeObserver(syncBottom);
    ro.observe(container);
    ro.observe(content);
    return () => ro.disconnect();
  }, [convKey]);

  const handleListScroll = () => {
    const el = listContainerRef.current;
    if (!el) return;
    const dist = el.scrollHeight - el.scrollTop - el.clientHeight;
    const near = dist < 110;
    const scrolledUp = el.scrollTop < lastScrollTopRef.current - 2;
    const contentGrew = el.scrollHeight > prevScrollHeightRef.current + 2;
    const viewportShrank = el.clientHeight < prevClientHeightRef.current - 2;

    if (scrolledUp) {
      autoScrollUntilRef.current = 0;
    } else if (nearBottomRef.current && !near && (contentGrew || viewportShrank)) {
      el.scrollTop = el.scrollHeight;
      lastScrollTopRef.current = el.scrollTop;
      prevScrollHeightRef.current = el.scrollHeight;
      prevClientHeightRef.current = el.clientHeight;
      return;
    } else if (!near && Date.now() < autoScrollUntilRef.current) {
      lastScrollTopRef.current = el.scrollTop;
      prevScrollHeightRef.current = el.scrollHeight;
      prevClientHeightRef.current = el.clientHeight;
      return;
    }

    if (near) autoScrollUntilRef.current = 0;
    lastScrollTopRef.current = el.scrollTop;
    prevScrollHeightRef.current = el.scrollHeight;
    prevClientHeightRef.current = el.clientHeight;
    nearBottomRef.current = near;
    setShowScrollBottom(!near);
    if (near) setNewBelowCount(0);
  };

  const scrollToBottom = () => {
    const el = listContainerRef.current;
    if (el) {
      autoScrollUntilRef.current = Date.now() + 450;
      el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
      lastScrollTopRef.current = el.scrollTop;
      prevScrollHeightRef.current = el.scrollHeight;
      prevClientHeightRef.current = el.clientHeight;
    } else {
      listEndRef.current?.scrollIntoView({ behavior: 'smooth' });
    }
    nearBottomRef.current = true;
    setShowScrollBottom(false);
    setNewBelowCount(0);
  };

  const resetScrollState = () => {
    setShowScrollBottom(false);
    setNewBelowCount(0);
    nearBottomRef.current = true;
  };

  return {
    listContainerRef,
    listContentRef,
    listEndRef,
    nearBottomRef,
    showScrollBottom,
    newBelowCount,
    handleListScroll,
    scrollToBottom,
    resetScrollState,
  };
}
