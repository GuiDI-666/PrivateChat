import React, { useEffect, useState } from 'react';
import { AtSign, MessageCircle, Shield, UserPlus } from 'lucide-react';
import { authService, chatService } from '../services';
import type { UserProfileDetail } from '../types';
import { roleLabel, statusLabel } from '../utils';
import { Avatar } from './Avatar';
import { Modal } from './Modal';

export interface ProfileModalTarget {
  userId: number;
  fallbackName?: string;
  fallbackAvatar?: string;
  groupRole?: string;
  groupTitle?: string;
  groupCardName?: string;
  canMention?: boolean;
}

interface UserProfileModalProps {
  target: ProfileModalTarget | null;
  onClose: () => void;
  onOpenDM?: (userId: number) => void;
  onMention?: (displayName: string) => void;
  onToast: (msg: string) => void;
}

export const UserProfileModal: React.FC<UserProfileModalProps> = ({
  target,
  onClose,
  onOpenDM,
  onMention,
  onToast,
}) => {
  const [detail, setDetail] = useState<UserProfileDetail | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadFailed, setLoadFailed] = useState(false);
  const [greeting, setGreeting] = useState('');
  const [sendingReq, setSendingReq] = useState(false);
  const [reqSent, setReqSent] = useState(false);

  useEffect(() => {
    if (!target) {
      setDetail(null);
      setLoadFailed(false);
      setGreeting('');
      setReqSent(false);
      return;
    }
    let alive = true;
    setLoading(true);
    setLoadFailed(false);
    setGreeting('');
    setReqSent(false);
    authService
      .getUserProfile(target.userId)
      .then((res) => {
        if (alive) setDetail(res);
      })
      .catch(() => {
        if (alive) {
          setDetail(null);
          setLoadFailed(true);
        }
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [target?.userId]);

  const sendFriendRequest = async () => {
    if (!target || sendingReq) return;
    setSendingReq(true);
    try {
      await chatService.sendFriendRequest(target.userId, greeting.trim() || '你好，请求添加你为好友');
      setReqSent(true);
      onToast('好友申请已发送');
    } catch (err: any) {
      onToast(err?.message || '发送好友申请失败');
    } finally {
      setSendingReq(false);
    }
  };

  const displayName =
    detail?.friend_remark ||
    detail?.user.nickname ||
    target?.groupCardName ||
    target?.fallbackName ||
    '用户';
  const avatarUrl = detail?.user.avatar_url || target?.fallbackAvatar || '';
  const status = detail?.user.status || 'offline';
  const signature = detail?.user.signature || '';

  return (
    <Modal open={Boolean(target)} onClose={onClose} title="用户资料">
      {target && (
        <div className="space-y-4 text-xs">
          <div className="flex items-center gap-3.5 pb-3 border-b" style={{ borderColor: 'var(--border-subtle)' }}>
            <Avatar
              name={displayName}
              url={avatarUrl}
              size={56}
              seed={target.userId}
              status={status}
              showStatus
            />
            <div className="min-w-0 flex-1 space-y-1">
              <div className="flex items-center gap-1.5 flex-wrap">
                <span className="text-base font-bold truncate">{displayName}</span>
                {target.groupRole && (
                  <span
                    className="text-[10px] px-1.5 py-0.5 rounded inline-flex items-center gap-0.5"
                    style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
                  >
                    {target.groupRole !== 'member' && <Shield size={10} />}
                    {roleLabel(target.groupRole)}
                  </span>
                )}
                {target.groupTitle && (
                  <span
                    className="text-[10px] px-1.5 py-0.5 rounded"
                    style={{ background: 'rgba(217,119,6,0.14)', color: 'var(--warn)' }}
                  >
                    {target.groupTitle}
                  </span>
                )}
              </div>
              {target.groupCardName && detail?.user.nickname && target.groupCardName !== detail.user.nickname && (
                <div className="text-[11px]" style={{ color: 'var(--text-secondary)' }}>
                  昵称：{detail.user.nickname} · 群名片：{target.groupCardName}
                </div>
              )}
              <div className="text-[11px]" style={{ color: 'var(--text-muted)' }}>
                当前状态：{loading ? '加载中…' : statusLabel(status)}
              </div>
            </div>
          </div>

          <div
            className="rounded-xl p-3 border space-y-1"
            style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
          >
            <div className="text-[11px] font-semibold" style={{ color: 'var(--text-muted)' }}>个性签名</div>
            <div className="text-[12.5px] leading-relaxed break-words" style={{ color: 'var(--text-primary)' }}>
              {loading ? '正在加载资料…' : signature || '这个人很懒，还没有填写个性签名'}
            </div>
          </div>

          {!loading && detail && !detail.is_self && !detail.is_friend && !reqSent && (
            <div className="space-y-1.5">
              <label className="block text-[11px]" style={{ color: 'var(--text-secondary)' }}>
                验证消息（选填）
              </label>
              <input
                className="pc-input text-xs py-1.5"
                maxLength={60}
                value={greeting}
                onChange={(e) => setGreeting(e.target.value)}
                placeholder="你好，请求添加你为好友"
              />
            </div>
          )}

          <div className="flex items-center gap-2 pt-1">
            {target.canMention && onMention && (
              <button
                type="button"
                className="btn-ghost py-2 px-3 flex items-center gap-1.5"
                onClick={() => {
                  onMention(target.groupCardName || detail?.user.nickname || displayName);
                  onClose();
                }}
              >
                <AtSign size={14} />
                <span>提及TA</span>
              </button>
            )}
            {!loading && loadFailed ? (
              <div
                className="flex-1 py-2 rounded-xl text-center"
                style={{ background: 'var(--bg-panel)', color: 'var(--text-muted)' }}
              >
                加载资料失败，请稍后重试
              </div>
            ) : !loading && detail && !detail.is_self && (
              detail.is_friend ? (
                onOpenDM ? (
                  <button
                    type="button"
                    className="btn-primary flex-1 py-2 flex items-center justify-center gap-1.5"
                    onClick={() => {
                      onOpenDM(target.userId);
                      onClose();
                    }}
                  >
                    <MessageCircle size={14} />
                    <span>发私信</span>
                  </button>
                ) : (
                  <div
                    className="flex-1 py-2 rounded-xl text-center font-medium"
                    style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
                  >
                    已是好友
                  </div>
                )
              ) : reqSent ? (
                <div
                  className="flex-1 py-2 rounded-xl text-center font-medium"
                  style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
                >
                  好友申请已发送，等待对方同意
                </div>
              ) : (
                <button
                  type="button"
                  disabled={sendingReq}
                  className="btn-primary flex-1 py-2 flex items-center justify-center gap-1.5"
                  onClick={sendFriendRequest}
                >
                  <UserPlus size={14} />
                  <span>{sendingReq ? '发送中…' : '添加好友'}</span>
                </button>
              )
            )}
          </div>
        </div>
      )}
    </Modal>
  );
};
