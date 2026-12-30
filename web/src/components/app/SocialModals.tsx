import React, { useEffect, useRef, useState } from 'react';
import { authService, chatService, groupService } from '../../services';
import type { FriendEntry, PublicUser } from '../../types';
import { copyTextToClipboard, statusLabel } from '../../utils';
import { Avatar } from '../Avatar';
import { useDialogs } from '../Dialogs';
import { Modal } from '../Modal';

export const AddFriendModal: React.FC<{
  open: boolean;
  friends: FriendEntry[];
  onClose: () => void;
  onSendFriendRequest: (toUserId: number) => Promise<void>;
}> = ({ open, friends, onClose, onSendFriendRequest }) => {
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<PublicUser[]>([]);
  const [searching, setSearching] = useState(false);
  const seqRef = useRef(0);

  useEffect(() => {
    if (!open) {
      setQuery('');
      setResults([]);
      setSearching(false);
      return;
    }
    const seq = ++seqRef.current;
    const tid = window.setTimeout(async () => {
      setSearching(true);
      try {
        const res = await authService.searchUsers(query.trim());
        if (seqRef.current === seq) setResults(res.users || []);
      } catch {
        if (seqRef.current === seq) setResults([]);
      } finally {
        if (seqRef.current === seq) setSearching(false);
      }
    }, query ? 180 : 0);
    return () => window.clearTimeout(tid);
  }, [open, query]);

  return (
    <Modal open={open} onClose={onClose} title="添加好友">
      <div className="space-y-3">
        <input
          className="pc-input"
          placeholder="输入好友昵称搜索…"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          autoFocus
        />
        <div className="space-y-2">
          {searching && results.length === 0 ? (
            <div className="text-xs text-center py-6" style={{ color: 'var(--text-muted)' }}>
              正在搜索…
            </div>
          ) : results.length === 0 ? (
            <div className="text-xs text-center py-6" style={{ color: 'var(--text-muted)' }}>
              暂未搜到其他用户
            </div>
          ) : (
            results.map((u) => {
              const isFriend = friends.some((f) => f.user_id === u.id);
              return (
                <div
                  key={u.id}
                  className="flex items-center justify-between gap-2 p-2.5 rounded-xl"
                  style={{ background: 'var(--bg-panel)' }}
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    <Avatar name={u.nickname} url={u.avatar_url} size={34} seed={u.id} status={u.status} showStatus />
                    <div className="min-w-0">
                      <div className="text-xs font-medium truncate">{u.nickname}</div>
                      <div className="text-[11px] truncate" style={{ color: 'var(--text-muted)' }}>
                        {u.signature || statusLabel(u.status)}
                      </div>
                    </div>
                  </div>
                  {isFriend ? (
                    <span className="text-[11px]" style={{ color: 'var(--text-muted)' }}>
                      已是好友
                    </span>
                  ) : (
                    <button
                      type="button"
                      className="btn-primary py-1 px-2.5 text-xs"
                      onClick={() => onSendFriendRequest(u.id)}
                    >
                      加好友
                    </button>
                  )}
                </div>
              );
            })
          )}
        </div>
      </div>
    </Modal>
  );
};

export const EditFriendModal: React.FC<{
  friend: FriendEntry | null;
  onClose: () => void;
  onRefresh: () => void;
  onFriendDeleted: (userId: number) => void;
  onToast: (msg: string) => void;
}> = ({ friend, onClose, onRefresh, onFriendDeleted, onToast }) => {
  const [remark, setRemark] = useState('');
  const [groupName, setGroupName] = useState('默认好友');
  const [saving, setSaving] = useState(false);
  const dialogs = useDialogs();

  useEffect(() => {
    if (friend) {
      setRemark(friend.remark || '');
      setGroupName(friend.group_name || '默认好友');
    }
  }, [friend?.user_id]);

  const handleSave = async () => {
    if (!friend || saving) return;
    setSaving(true);
    try {
      await chatService.updateFriend(friend.user_id, {
        remark: remark.trim(),
        group_name: groupName.trim() || '默认好友',
      });
      onClose();
      onRefresh();
      onToast('好友备注与分组已更新');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setSaving(false);
    }
  };

  const handleToggleBlock = async () => {
    if (!friend || saving) return;
    setSaving(true);
    try {
      await chatService.updateFriend(friend.user_id, { is_blocked: !friend.is_blocked });
      onClose();
      onRefresh();
      onToast(!friend.is_blocked ? '已拉黑该好友' : '已解除拉黑');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async () => {
    if (!friend || saving) return;
    const ok = await dialogs.confirm({
      title: '删除好友',
      message: `确定删除好友「${friend.remark || friend.nickname}」？`,
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    setSaving(true);
    try {
      await chatService.deleteFriend(friend.user_id);
      onClose();
      onFriendDeleted(friend.user_id);
      onRefresh();
      onToast('已删除好友');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal open={Boolean(friend)} onClose={onClose} title="好友管理">
      {friend && (
        <div className="space-y-3 text-xs">
          <div className="flex items-center gap-3 pb-2 border-b" style={{ borderColor: 'var(--border-subtle)' }}>
            <Avatar
              name={friend.nickname}
              url={friend.avatar_url}
              size={42}
              seed={friend.user_id}
              status={friend.status}
              showStatus
            />
            <div>
              <div className="font-semibold text-sm">{friend.nickname}</div>
              <div style={{ color: 'var(--text-muted)' }}>
                {statusLabel(friend.status)} · {friend.signature || '暂无签名'}
              </div>
            </div>
          </div>
          <div>
            <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>
              备注名
            </label>
            <input
              className="pc-input"
              value={remark}
              onChange={(e) => setRemark(e.target.value)}
              placeholder="留空使用对方昵称"
            />
          </div>
          <div>
            <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>
              好友分组（例如：游戏开黑 / 常用）
            </label>
            <input
              className="pc-input"
              value={groupName}
              onChange={(e) => setGroupName(e.target.value)}
              placeholder="默认好友"
            />
          </div>
          <div className="flex gap-2 pt-2">
            <button type="button" disabled={saving} className="btn-primary flex-1" onClick={handleSave}>
              保存修改
            </button>
            <button type="button" disabled={saving} className="btn-ghost" onClick={handleToggleBlock}>
              {friend.is_blocked ? '解除拉黑' : '拉黑'}
            </button>
            <button
              type="button"
              disabled={saving}
              className="btn-ghost"
              style={{ color: 'var(--danger)' }}
              onClick={handleDelete}
            >
              删除
            </button>
          </div>
        </div>
      )}
    </Modal>
  );
};

export const GroupJoinCreateModal: React.FC<{
  open: boolean;
  onClose: () => void;
  onRefresh: () => Promise<void>;
  onOpenGroup: (groupId: number) => void;
  onToast: (msg: string) => void;
}> = ({ open, onClose, onRefresh, onOpenGroup, onToast }) => {
  const [newGroupName, setNewGroupName] = useState('');
  const [newGroupDesc, setNewGroupDesc] = useState('');
  const [joinCode, setJoinCode] = useState('');
  const [joinReason, setJoinReason] = useState('');
  const [busy, setBusy] = useState(false);

  const createGroup = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newGroupName.trim() || busy) return;
    setBusy(true);
    try {
      const res = await groupService.create(newGroupName.trim(), newGroupDesc.trim());
      setNewGroupName('');
      setNewGroupDesc('');
      onClose();
      await onRefresh();
      onOpenGroup(res.group.id);
      onToast(`已创建群聊「${res.group.name}」`);
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setBusy(false);
    }
  };

  const joinGroup = async (e: React.FormEvent) => {
    e.preventDefault();
    const val = joinCode.trim();
    if (!val || busy) return;
    const isNumeric = /^\d+$/.test(val);
    setBusy(true);
    try {
      const res = await groupService.join(
        isNumeric
          ? { group_no: val, reason: joinReason.trim() || undefined }
          : { invite_code: val, reason: joinReason.trim() || undefined },
      );
      setJoinCode('');
      setJoinReason('');
      onClose();
      await onRefresh();
      if (res.group && (res.status === 'joined' || res.status === 'already_member')) {
        onOpenGroup(res.group.id);
        onToast(res.status === 'joined' ? '已加入群聊' : '你已在该群中');
      } else {
        onToast('入群申请已提交，等待群主或管理员审批');
      }
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title="创建或加入群聊">
      <div className="space-y-5">
        <form onSubmit={createGroup} className="space-y-2.5">
          <div className="text-xs font-semibold">创建新群聊</div>
          <input
            className="pc-input"
            placeholder="群名称，如：周末开黑小队"
            value={newGroupName}
            onChange={(e) => setNewGroupName(e.target.value)}
            maxLength={40}
            required
          />
          <div>
            <div className="flex items-center justify-between text-[11px] mb-1" style={{ color: 'var(--text-muted)' }}>
              <span>群简介（可选）</span>
              <span>{newGroupDesc.length}/300</span>
            </div>
            <textarea
              className="pc-input resize-y min-h-[76px] leading-relaxed"
              rows={3}
              maxLength={300}
              placeholder="介绍一下群聊主题、日常活动或群规…"
              value={newGroupDesc}
              onChange={(e) => setNewGroupDesc(e.target.value)}
            />
          </div>
          <button type="submit" disabled={busy} className="btn-primary w-full">
            {busy ? '处理中…' : '立即创建'}
          </button>
        </form>
        <hr style={{ border: 0, borderTop: '1px solid var(--border-subtle)' }} />
        <form onSubmit={joinGroup} className="space-y-2.5">
          <div className="text-xs font-semibold">通过群号或邀请码加入</div>
          <input
            className="pc-input"
            placeholder="输入 7 位群号 或 8 位邀请码"
            value={joinCode}
            onChange={(e) => setJoinCode(e.target.value)}
            required
          />
          <input
            className="pc-input"
            placeholder="验证理由（需审批的群选填）"
            value={joinReason}
            onChange={(e) => setJoinReason(e.target.value)}
            maxLength={60}
          />
          <button type="submit" disabled={busy} className="btn-ghost w-full">
            {busy ? '处理中…' : '加入群聊'}
          </button>
        </form>
      </div>
    </Modal>
  );
};

export const RecoveryKeyModal: React.FC<{
  recoveryKey: string;
  onClose: () => void;
  onToast: (msg: string) => void;
}> = ({ recoveryKey, onClose, onToast }) => (
  <Modal open={Boolean(recoveryKey)} onClose={onClose} title="请保存你的账户恢复密钥">
    <div className="space-y-3 text-xs">
      <p className="m-0 leading-relaxed" style={{ color: 'var(--text-secondary)' }}>
        PrivateChat 为私有部署软件，不绑定手机或邮箱。
        <strong>恢复密钥是忘记密码时自助找回账号的唯一凭证</strong>，仅显示这一次：
      </p>
      <div
        className="flex items-center justify-between gap-2 px-3 py-2.5 rounded-xl border"
        style={{ background: 'var(--brand-soft)', borderColor: 'var(--border-subtle)' }}
      >
        <code className="font-mono font-semibold text-sm" style={{ color: 'var(--brand)' }}>
          {recoveryKey}
        </code>
        <button
          type="button"
          className="btn-ghost py-1 px-2.5 text-xs"
          onClick={() => copyTextToClipboard(recoveryKey).then((ok) => onToast(ok ? '已复制恢复密钥' : '复制失败'))}
        >
          复制
        </button>
      </div>
      <div className="flex justify-end">
        <button type="button" className="btn-primary text-xs py-1.5 px-4" onClick={onClose}>
          我已妥善保存
        </button>
      </div>
    </div>
  </Modal>
);
