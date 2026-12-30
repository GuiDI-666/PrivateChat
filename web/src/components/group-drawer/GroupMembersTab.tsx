import React, { useEffect, useRef, useState } from 'react';
import { MessageCircle, Search, Shield, UserMinus, UserPlus, VolumeX } from 'lucide-react';
import { groupService } from '../../services';
import type { FriendEntry, Group, GroupJoinRequest, GroupMember } from '../../types';
import { formatTime, roleLabel, statusLabel } from '../../utils';
import { Avatar } from '../Avatar';
import { useDialogs } from '../Dialogs';
import { Modal } from '../Modal';
import type { ProfileModalTarget } from '../UserProfileModal';

export const GroupMembersTab: React.FC<{
  group: Group;
  isAdmin: boolean;
  isOwner: boolean;
  currentUserId: number;
  friends: FriendEntry[];
  membersVersion?: number;
  onGroupUpdated: () => void;
  onToast: (m: string) => void;
  onOpenDM?: (userId: number) => void;
  onSendFriendRequest?: (userId: number) => void;
  onViewUserProfile?: (target: ProfileModalTarget) => void;
}> = ({
  group,
  isAdmin,
  isOwner,
  currentUserId,
  friends,
  membersVersion = 0,
  onGroupUpdated,
  onToast,
  onOpenDM,
  onSendFriendRequest,
  onViewUserProfile,
}) => {
  const [members, setMembers] = useState<GroupMember[]>([]);
  const [requests, setRequests] = useState<GroupJoinRequest[]>([]);
  const [filterText, setFilterText] = useState('');
  const [showInviteFriend, setShowInviteFriend] = useState(false);
  const [editTarget, setEditTarget] = useState<{ member: GroupMember; field: 'card_name' | 'title'; value: string } | null>(null);
  const [kickTarget, setKickTarget] = useState<{ member: GroupMember; ban: boolean } | null>(null);
  const loadSeqRef = useRef(0);
  const dialogs = useDialogs();

  const load = () => {
    const seq = ++loadSeqRef.current;
    groupService.listMembers(group.id).then((d) => {
      if (loadSeqRef.current === seq) setMembers(d.members || []);
    }).catch(() => {});
    if (isAdmin) {
      groupService.listJoinRequests(group.id).then((d) => {
        if (loadSeqRef.current === seq) setRequests(d.requests || []);
      }).catch(() => {});
    } else {
      setRequests([]);
    }
  };

  useEffect(() => {
    load();
  }, [group.id, group.updated_at, membersVersion, isAdmin]);

  const inviteFriend = async (uid: number) => {
    try {
      await groupService.addMember(group.id, uid);
      load();
      onGroupUpdated();
      onToast('已邀请好友入群');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const handleReq = async (rid: number, accept: boolean) => {
    try {
      await groupService.handleJoinRequest(group.id, rid, accept);
      load();
      onGroupUpdated();
      onToast(accept ? '已同意入群' : '已拒绝申请');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const setMute = async (m: GroupMember, mins: number) => {
    try {
      await groupService.updateMember(group.id, m.user_id, { mute_mins: mins });
      load();
      onToast(
        mins > 0
          ? `已禁言 ${m.nickname} ${mins >= 1440 ? `${Math.round(mins / 1440)}天` : mins >= 60 ? `${Math.round(mins / 60)}小时` : `${mins}分钟`}`
          : `已解除 ${m.nickname} 的禁言`,
      );
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const unmuteAll = async () => {
    try {
      await groupService.unmuteAll(group.id);
      load();
      onGroupUpdated();
      onToast('已解除全群及所有成员禁言');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const setMemberRole = async (m: GroupMember, role: 'admin' | 'member') => {
    try {
      await groupService.updateMember(group.id, m.user_id, { role });
      load();
      onToast('成员角色已更新');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const transferOwner = async (m: GroupMember) => {
    const ok = await dialogs.confirm({
      title: '转让群主',
      message: `确定将群主转让给「${m.nickname}」？转让后你将变为普通成员。`,
      confirmText: '确认转让',
      danger: true,
    });
    if (!ok) return;
    try {
      await groupService.transferOwner(group.id, m.user_id);
      onGroupUpdated();
      onToast(`已转让群主给 ${m.nickname}`);
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const editCardOrTitle = (m: GroupMember, field: 'card_name' | 'title') => {
    setEditTarget({ member: m, field, value: m[field] || '' });
  };

  const submitEditCardOrTitle = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editTarget) return;
    const label = editTarget.field === 'card_name' ? '群名片' : '专属头衔';
    try {
      await groupService.updateMember(group.id, editTarget.member.user_id, {
        [editTarget.field]: editTarget.value.trim(),
      });
      setEditTarget(null);
      load();
      onToast(`${label}已更新`);
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const kick = (m: GroupMember) => {
    setKickTarget({ member: m, ban: false });
  };

  const confirmKick = async () => {
    if (!kickTarget) return;
    const { member, ban } = kickTarget;
    try {
      await groupService.kickMember(group.id, member.user_id, ban);
      setKickTarget(null);
      load();
      onGroupUpdated();
      onToast(ban ? '已移出并拉黑' : '已移出成员');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const nowSec = Math.floor(Date.now() / 1000);
  const mutedCount = members.filter((m) => m.mute_until > nowSec).length;
  const onlineCount = members.filter((m) => m.online).length;
  const visible = members.filter((m) => {
    const q = filterText.trim().toLowerCase();
    if (!q) return true;
    return (
      m.nickname.toLowerCase().includes(q) ||
      (m.card_name || '').toLowerCase().includes(q) ||
      (m.title || '').toLowerCase().includes(q)
    );
  });
  const invitableFriends = friends.filter((f) => !members.some((m) => m.user_id === f.user_id));

  return (
    <div className="space-y-3 text-xs">
      <div className="flex items-center justify-between gap-2">
        <span style={{ color: 'var(--text-secondary)' }}>
          在线 <strong>{onlineCount}</strong> / {members.length} 人
          {mutedCount > 0 && <span style={{ color: 'var(--danger)' }}> · {mutedCount} 人禁言中</span>}
        </span>
        <div className="flex gap-1">
          {isAdmin && (mutedCount > 0 || group.mute_all) && (
            <button type="button" className="btn-ghost py-0.5 px-2 text-[11px]" style={{ color: 'var(--ok)' }} onClick={unmuteAll}>
              一键解禁
            </button>
          )}
          <button
            type="button"
            onClick={() => setShowInviteFriend((v) => !v)}
            className="btn-primary py-0.5 px-2 text-[11px] flex items-center gap-1"
          >
            <UserPlus size={11} />拉人
          </button>
        </div>
      </div>

      <div className="relative">
        <Search size={13} className="absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" style={{ color: 'var(--text-muted)' }} />
        <input
          className="pc-input pl-8 py-1.5 text-xs"
          placeholder="搜索群成员 / 群名片 / 头衔"
          value={filterText}
          onChange={(e) => setFilterText(e.target.value)}
        />
      </div>

      {showInviteFriend && (
        <div className="p-2.5 rounded-xl border space-y-1.5" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="font-semibold text-[11px]">邀请好友入群</div>
          {invitableFriends.length === 0 ? (
            <div className="text-[11px]" style={{ color: 'var(--text-muted)' }}>没有可邀请的新好友</div>
          ) : (
            invitableFriends.map((f) => (
              <div key={f.user_id} className="flex items-center justify-between text-[11px]">
                <span className="truncate">{f.remark || f.nickname}</span>
                <button type="button" className="btn-primary py-0.5 px-2 text-[10px]" onClick={() => inviteFriend(f.user_id)}>
                  邀请
                </button>
              </div>
            ))
          )}
        </div>
      )}

      {isAdmin && requests.length > 0 && (
        <div className="rounded-xl p-3 border space-y-2" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--brand)' }}>
          <div className="font-semibold">入群审批（{requests.length}）</div>
          {requests.map((r) => (
            <div key={r.id} className="flex items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="font-medium truncate">{r.user.nickname}</div>
                <div className="text-[10px]" style={{ color: 'var(--text-muted)' }}>{r.reason || '申请加入'}</div>
              </div>
              <div className="flex gap-1 shrink-0">
                <button type="button" className="btn-primary py-1 px-2 text-[10px]" onClick={() => handleReq(r.id, true)}>同意</button>
                <button type="button" className="btn-ghost py-1 px-2 text-[10px]" onClick={() => handleReq(r.id, false)}>拒绝</button>
              </div>
            </div>
          ))}
        </div>
      )}

      <div className="space-y-2">
        {visible.map((m) => {
          const isMuted = m.mute_until > nowSec;
          const isSelf = m.user_id === currentUserId;
          const isFriend = !isSelf && friends.some((f) => f.user_id === m.user_id);
          const openProfile = () => {
            if (isSelf || !onViewUserProfile) return;
            onViewUserProfile({
              userId: m.user_id,
              fallbackName: m.nickname,
              fallbackAvatar: m.avatar_url,
              groupRole: m.role,
              groupTitle: m.title,
              groupCardName: m.card_name,
              canMention: true,
            });
          };
          return (
            <div
              key={m.user_id}
              className="rounded-xl p-2.5 border flex flex-col gap-1.5"
              style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
            >
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  disabled={isSelf}
                  onClick={openProfile}
                  className="border-0 bg-transparent p-0 shrink-0 cursor-pointer disabled:cursor-default"
                  title={isSelf ? undefined : `查看 ${m.card_name || m.nickname} 资料`}
                >
                  <Avatar name={m.nickname} url={m.avatar_url} size={32} seed={m.user_id} status={m.status} showStatus />
                </button>
                <div
                  className={`min-w-0 flex-1 ${!isSelf && onViewUserProfile ? 'cursor-pointer' : ''}`}
                  onClick={openProfile}
                >
                  <div className="flex items-center gap-1 flex-wrap">
                    <span className="font-medium truncate max-w-[120px]">{m.card_name || m.nickname}</span>
                    <span
                      className="text-[10px] px-1 rounded"
                      style={{
                        background: m.role === 'owner' ? 'var(--brand-soft)' : 'var(--bg-input)',
                        color: m.role === 'owner' ? 'var(--brand)' : 'var(--text-secondary)',
                      }}
                    >
                      {roleLabel(m.role)}
                    </span>
                    {m.title && (
                      <span className="text-[10px] px-1 rounded" style={{ background: 'rgba(217,119,6,0.14)', color: 'var(--warn)' }}>
                        {m.title}
                      </span>
                    )}
                    {isMuted && <VolumeX size={11} style={{ color: 'var(--danger)' }} />}
                  </div>
                  <div className="text-[10px]" style={{ color: 'var(--text-muted)' }}>
                    {statusLabel(m.status)}
                    {isMuted ? ` · 禁言至 ${formatTime(m.mute_until)}` : m.signature ? ` · ${m.signature}` : ''}
                  </div>
                </div>
                {!isSelf && (
                  isFriend ? (
                    <button
                      type="button"
                      className="btn-ghost py-1 px-2 text-[10px] inline-flex items-center gap-1 shrink-0"
                      onClick={() => onOpenDM?.(m.user_id)}
                      title="发送私信"
                    >
                      <MessageCircle size={11} />私信
                    </button>
                  ) : (
                    <button
                      type="button"
                      className="btn-primary py-1 px-2 text-[10px] inline-flex items-center gap-1 shrink-0"
                      onClick={() => onSendFriendRequest?.(m.user_id)}
                      title="发送好友申请"
                    >
                      <UserPlus size={11} />加好友
                    </button>
                  )
                )}
              </div>

              {(() => {
                const canManageTarget = isAdmin && !isSelf && (isOwner || m.role === 'member');
                const canEditCard = isSelf || canManageTarget;
                const canEditTitle = isAdmin && (isSelf || isOwner || m.role === 'member');
                if (!canEditCard && !canEditTitle) return null;
                return (
                <div className="flex items-center gap-1 flex-wrap pt-1 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
                  {canEditCard && (
                    <button type="button" className="btn-ghost py-0.5 px-1.5 text-[10px]" onClick={() => editCardOrTitle(m, 'card_name')}>
                      改名片
                    </button>
                  )}
                  {canEditTitle && (
                    <button type="button" className="btn-ghost py-0.5 px-1.5 text-[10px]" onClick={() => editCardOrTitle(m, 'title')}>
                      设头衔
                    </button>
                  )}
                  {isOwner && m.role !== 'owner' && (
                    <>
                      <button
                        type="button"
                        className="btn-ghost py-0.5 px-1.5 text-[10px] flex items-center gap-0.5"
                        style={m.role === 'admin' ? { color: 'var(--brand)' } : undefined}
                        onClick={() => setMemberRole(m, m.role === 'admin' ? 'member' : 'admin')}
                      >
                        <Shield size={10} />
                        {m.role === 'admin' ? '卸任管理' : '设为管理'}
                      </button>
                      <button
                        type="button"
                        className="btn-ghost py-0.5 px-1.5 text-[10px]"
                        style={{ color: 'var(--warn)' }}
                        onClick={() => transferOwner(m)}
                      >
                        转让群主
                      </button>
                    </>
                  )}
                  {canManageTarget && (
                    <>
                      <select
                        className="pc-input py-0.5 px-1 text-[10px] w-auto"
                        defaultValue=""
                        onChange={(e) => {
                          if (e.target.value !== '') {
                            setMute(m, Number(e.target.value));
                            e.target.value = '';
                          }
                        }}
                      >
                        <option value="">{isMuted ? '管理禁言' : '禁言…'}</option>
                        <option value="10">禁言 10分钟</option>
                        <option value="60">禁言 1小时</option>
                        <option value="1440">禁言 1天</option>
                        <option value="10080">禁言 7天</option>
                        {isMuted && <option value="0">解除禁言</option>}
                      </select>
                      <button
                        type="button"
                        className="btn-ghost py-0.5 px-1.5 text-[10px] ml-auto flex items-center gap-0.5"
                        style={{ color: 'var(--danger)' }}
                        onClick={() => kick(m)}
                      >
                        <UserMinus size={10} />踢出
                      </button>
                    </>
                  )}
                </div>
                );
              })()}
            </div>
          );
        })}
      </div>

      <Modal
        open={Boolean(editTarget)}
        onClose={() => setEditTarget(null)}
        title={editTarget ? `设置 ${editTarget.member.nickname} 的${editTarget.field === 'card_name' ? '群名片' : '专属头衔'}` : ''}
      >
        {editTarget && (
          <form onSubmit={submitEditCardOrTitle} className="space-y-3">
            <input
              className="pc-input"
              value={editTarget.value}
              onChange={(e) => setEditTarget({ ...editTarget, value: e.target.value })}
              placeholder={editTarget.field === 'card_name' ? '输入群内备注名（留空还原）' : '如：大佬 / 指挥官（留空清除）'}
              maxLength={24}
              autoFocus
            />
            <div className="flex justify-end gap-2">
              <button type="button" className="btn-ghost" onClick={() => setEditTarget(null)}>取消</button>
              <button type="submit" className="btn-primary">保存</button>
            </div>
          </form>
        )}
      </Modal>

      <Modal open={Boolean(kickTarget)} onClose={() => setKickTarget(null)} title="移出群成员">
        {kickTarget && (
          <div className="space-y-4 text-xs">
            <p className="m-0 text-sm">
              确定将 <strong>{kickTarget.member.nickname}</strong> 移出本群？
            </p>
            <label className="flex items-center gap-2 cursor-pointer" style={{ color: 'var(--text-secondary)' }}>
              <input
                type="checkbox"
                checked={kickTarget.ban}
                onChange={(e) => setKickTarget({ ...kickTarget, ban: e.target.checked })}
              />
              <span>同时加入群黑名单，防止重新入群</span>
            </label>
            <div className="flex justify-end gap-2">
              <button type="button" className="btn-ghost" onClick={() => setKickTarget(null)}>取消</button>
              <button type="button" className="btn-primary" style={{ background: 'var(--danger)' }} onClick={confirmKick}>
                {kickTarget.ban ? '移出并拉黑' : '确认移出'}
              </button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
};
