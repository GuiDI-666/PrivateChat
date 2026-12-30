import React, { useEffect, useRef, useState } from 'react';
import { Copy, RefreshCw } from 'lucide-react';
import { chatService, groupService } from '../../services';
import type { AuditLog, Group, PublicUser } from '../../types';
import { auditActionLabel, copyTextToClipboard, formatTime, safeParseJSON } from '../../utils';
import { Avatar } from '../Avatar';
import { useDialogs } from '../Dialogs';
import { GroupLLMBotsSection } from './GroupLLMBotsSection';

export const GroupSettingsTab: React.FC<{
  group: Group;
  isAdmin: boolean;
  isOwner: boolean;
  onGroupUpdated: (updated?: Group) => void;
  onToast: (m: string) => void;
}> = ({ group, isAdmin, isOwner, onGroupUpdated, onToast }) => {
  const [name, setName] = useState(group.name);
  const [desc, setDesc] = useState(group.description);
  const [welcome, setWelcome] = useState(group.welcome_msg);
  const [joinMode, setJoinMode] = useState(group.join_mode);
  const [ttlDays, setTtlDays] = useState(group.file_ttl_days || 7);
  const [quotaMB, setQuotaMB] = useState(Math.round((group.file_quota_bytes || 2147483648) / (1024 * 1024)));
  const [bans, setBans] = useState<PublicUser[]>([]);
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [inviteCode, setInviteCode] = useState(group.invite_code);
  const metaSeqRef = useRef(0);
  const dialogs = useDialogs();

  const parsedSettings = safeParseJSON<Record<string, boolean>>(group.settings_json) || {};
  const [perms, setPerms] = useState({
    allow_member_invite: parsedSettings.allow_member_invite ?? true,
    allow_at_all: parsedSettings.allow_at_all ?? false,
    allow_member_file_upload: parsedSettings.allow_member_file_upload ?? true,
    allow_member_file_delete_any: parsedSettings.allow_member_file_delete_any ?? false,
  });

  const loadMeta = () => {
    if (!isAdmin) return;
    const seq = ++metaSeqRef.current;
    groupService
      .getDetail(group.id)
      .then((d) => {
        if (metaSeqRef.current === seq) setInviteCode(d.group.invite_code);
      })
      .catch(() => {});
    groupService
      .listBans(group.id)
      .then((d) => {
        if (metaSeqRef.current === seq) setBans(d.bans || []);
      })
      .catch(() => {});
    groupService
      .listAuditLogs(group.id)
      .then((d) => {
        if (metaSeqRef.current === seq) setLogs(d.logs || []);
      })
      .catch(() => {});
  };

  useEffect(() => {
    setName(group.name);
    setDesc(group.description);
    setWelcome(group.welcome_msg);
    setJoinMode(group.join_mode);
    setTtlDays(group.file_ttl_days || 7);
    setQuotaMB(Math.round((group.file_quota_bytes || 2147483648) / (1024 * 1024)));
    setInviteCode(group.invite_code);
    const s = safeParseJSON<Record<string, boolean>>(group.settings_json) || {};
    setPerms({
      allow_member_invite: s.allow_member_invite ?? true,
      allow_at_all: s.allow_at_all ?? false,
      allow_member_file_upload: s.allow_member_file_upload ?? true,
      allow_member_file_delete_any: s.allow_member_file_delete_any ?? false,
    });
    loadMeta();
  }, [group.id, group.updated_at]);

  const uploadGroupAvatar = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    if (!f) return;
    try {
      const rec = await chatService.uploadFile({
        file: f,
        filename: f.name,
        scope: 'group_avatar',
        target_type: 'group',
        target_id: group.id,
      });
      const res = await groupService.update(group.id, { avatar_url: rec.url });
      onGroupUpdated(res.group);
      onToast('群头像已更新');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      e.target.value = '';
    }
  };

  const saveBasicInfo = async () => {
    const patch: Record<string, any> = {};
    if (name.trim() && name.trim() !== group.name) patch.name = name.trim();
    if (desc !== group.description) patch.description = desc;
    if (welcome !== group.welcome_msg) patch.welcome_msg = welcome;
    if (joinMode !== group.join_mode) patch.join_mode = joinMode;
    if (Number(ttlDays) !== (group.file_ttl_days || 7)) patch.file_ttl_days = Number(ttlDays);
    const newQuota = Math.max(10, Number(quotaMB)) * 1024 * 1024;
    if (newQuota !== group.file_quota_bytes) patch.file_quota_bytes = newQuota;
    if (Object.keys(patch).length === 0) {
      onToast('没有需要保存的改动');
      return;
    }
    try {
      const res = await groupService.update(group.id, patch);
      onToast('群资料已保存');
      onGroupUpdated(res.group);
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const toggleMuteAll = async (next: boolean) => {
    try {
      await groupService.update(group.id, { mute_all: next });
      onGroupUpdated();
      onToast(next ? '已开启全员禁言' : '已解除全员禁言');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const toggleGroupPerm = async (key: keyof typeof perms) => {
    const prev = perms;
    const next = { ...perms, [key]: !perms[key] };
    setPerms(next);
    try {
      await groupService.update(group.id, { settings_json: JSON.stringify(next) });
      onGroupUpdated();
      onToast('群权限开关已更新');
    } catch (err: any) {
      setPerms(prev);
      onToast(err.message);
    }
  };

  const resetInvite = async () => {
    try {
      const res = await groupService.resetInviteCode(group.id);
      setInviteCode(res.invite_code);
      onToast('邀请码已重置');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const unban = async (uid: number) => {
    try {
      await groupService.unbanMember(group.id, uid);
      loadMeta();
      onToast('已移出黑名单');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const clearMessages = async () => {
    const ok = await dialogs.confirm({
      title: '清空群聊天记录',
      message: '确定清空服务端本群所有未过期（24h 内）聊天消息？此操作不可撤销。',
      confirmText: '清空记录',
      danger: true,
    });
    if (!ok) return;
    try {
      const res = await groupService.clearMessages(group.id);
      onToast(`已清空 ${res.deleted} 条服务端群消息`);
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const leave = async () => {
    const ok = await dialogs.confirm({
      title: '退出群聊',
      message: `确定退出群聊「${group.name}」？`,
      confirmText: '退出',
      danger: true,
    });
    if (!ok) return;
    try {
      await groupService.leave(group.id);
      onGroupUpdated();
      onToast('已退出群聊');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const dissolve = async () => {
    const ok = await dialogs.confirm({
      title: '解散群聊',
      message: `危险操作：确定永久解散群聊「${group.name}」？所有群文件与聊天记录将被同步物理删除。`,
      confirmText: '永久解散',
      danger: true,
    });
    if (!ok) return;
    try {
      await groupService.dissolve(group.id);
      onGroupUpdated();
      onToast('群聊已解散');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const copy = (txt: string, label: string) => {
    copyTextToClipboard(txt).then((ok) => onToast(ok ? `已复制${label}` : '复制失败'));
  };

  return (
    <div className="space-y-3.5 text-xs">
      <GroupLLMBotsSection group={group} isOwner={isOwner} onToast={onToast} />

      <div className="rounded-xl p-3 border space-y-2.5" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
        <div className="flex items-center gap-3">
          <Avatar name={group.name} url={group.avatar_url} size={44} seed={'group' + group.id} isGroup />
          <div className="min-w-0 flex-1">
            <div className="font-semibold flex items-center gap-2">
              <span>群号：{group.group_no}</span>
              <button type="button" onClick={() => copy(group.group_no, '群号')} className="btn-ghost py-0.5 px-1.5 text-[10px]">
                <Copy size={10} />
              </button>
            </div>
            {isAdmin && (
              <label className="text-[11px] cursor-pointer inline-block mt-1" style={{ color: 'var(--brand)' }}>
                更换群头像
                <input type="file" accept="image/*" className="hidden" onChange={uploadGroupAvatar} />
              </label>
            )}
          </div>
        </div>

        {isAdmin && inviteCode && (
          <div className="flex items-center justify-between pt-1">
            <span style={{ color: 'var(--text-secondary)' }}>
              邀请码：<strong className="font-mono" style={{ color: 'var(--brand)' }}>{inviteCode}</strong>
            </span>
            <div className="flex gap-1">
              <button type="button" onClick={() => copy(inviteCode, '邀请码')} className="btn-ghost py-0.5 px-2 text-[11px]">复制</button>
              <button type="button" onClick={resetInvite} className="btn-ghost py-0.5 px-1.5" title="重置邀请码"><RefreshCw size={11} /></button>
            </div>
          </div>
        )}

        <div>
          <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>群名称</label>
          <input className="pc-input" value={name} onChange={(e) => setName(e.target.value)} maxLength={40} disabled={!isAdmin} />
        </div>
        <div>
          <div className="flex items-center justify-between mb-1">
            <label className="block" style={{ color: 'var(--text-secondary)' }}>群简介</label>
            <span className="text-[10px]" style={{ color: 'var(--text-muted)' }}>{desc.length}/300</span>
          </div>
          <textarea
            className="pc-input resize-y min-h-[92px] leading-relaxed"
            rows={4}
            maxLength={300}
            value={desc}
            onChange={(e) => setDesc(e.target.value)}
            placeholder="介绍一下群聊定位、日常活动或交流规范…"
            disabled={!isAdmin}
          />
        </div>
        {isAdmin && (
          <>
            <div>
              <div className="flex items-center justify-between mb-1">
                <label className="block" style={{ color: 'var(--text-secondary)' }}>入群欢迎词</label>
                <span className="text-[10px]" style={{ color: 'var(--text-muted)' }}>{welcome.length}/300</span>
              </div>
              <textarea
                className="pc-input resize-y min-h-[76px] leading-relaxed"
                rows={3}
                maxLength={300}
                value={welcome}
                onChange={(e) => setWelcome(e.target.value)}
                placeholder="新成员加入时自动展示的欢迎语（留空不发送）…"
              />
            </div>
            <div className="grid grid-cols-3 gap-2">
              <div>
                <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>入群方式</label>
                <select className="pc-input px-2" value={joinMode} onChange={(e) => setJoinMode(e.target.value as any)}>
                  <option value="invite">邀请码</option>
                  <option value="approval">审批</option>
                  <option value="open">自由</option>
                </select>
              </div>
              <div>
                <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>文件TTL(天)</label>
                <input type="number" min={1} max={365} className="pc-input px-2" value={ttlDays} onChange={(e) => setTtlDays(Number(e.target.value))} />
              </div>
              <div>
                <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>配额(MB)</label>
                <input type="number" min={10} max={2048} className="pc-input px-2" value={quotaMB} onChange={(e) => setQuotaMB(Number(e.target.value))} />
              </div>
            </div>
            <button type="button" className="btn-primary w-full" onClick={saveBasicInfo}>保存群资料</button>
          </>
        )}
      </div>

      {isAdmin && (
        <div className="rounded-xl p-3 border space-y-2.5" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="font-semibold">群权限与管控（即改即生效）</div>
          <label className="flex items-center justify-between cursor-pointer">
            <span>全员禁言（仅管理员可发言）</span>
            <input type="checkbox" checked={group.mute_all} onChange={(e) => toggleMuteAll(e.target.checked)} />
          </label>
          <label className="flex items-center justify-between cursor-pointer">
            <span>允许普通成员邀请好友入群</span>
            <input type="checkbox" checked={perms.allow_member_invite} onChange={() => toggleGroupPerm('allow_member_invite')} />
          </label>
          <label className="flex items-center justify-between cursor-pointer">
            <span>允许普通成员 @全体成员</span>
            <input type="checkbox" checked={perms.allow_at_all} onChange={() => toggleGroupPerm('allow_at_all')} />
          </label>
          <label className="flex items-center justify-between cursor-pointer">
            <span>允许普通成员上传群文件</span>
            <input type="checkbox" checked={perms.allow_member_file_upload} onChange={() => toggleGroupPerm('allow_member_file_upload')} />
          </label>
          <label className="flex items-center justify-between cursor-pointer">
            <span>允许普通成员删除任意群文件</span>
            <input type="checkbox" checked={perms.allow_member_file_delete_any} onChange={() => toggleGroupPerm('allow_member_file_delete_any')} />
          </label>
        </div>
      )}

      {isAdmin && (
        <div className="rounded-xl p-3 border space-y-2" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="font-semibold">群黑名单（{bans.length}）</div>
          {bans.length === 0 ? (
            <div className="text-[11px]" style={{ color: 'var(--text-muted)' }}>暂无被拉黑用户</div>
          ) : (
            bans.map((b) => (
              <div key={b.id} className="flex items-center justify-between text-[11px]">
                <span>{b.nickname}</span>
                <button type="button" className="btn-ghost py-0.5 px-2 text-[10px]" onClick={() => unban(b.id)}>解封</button>
              </div>
            ))
          )}
        </div>
      )}

      {isAdmin && logs.length > 0 && (
        <div className="rounded-xl p-3 border space-y-1.5" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="font-semibold">管理审计日志（不含聊天正文）</div>
          {logs.slice(0, 12).map((l) => (
            <div key={l.id} className="text-[11px] flex justify-between gap-2" style={{ color: 'var(--text-muted)' }}>
              <span className="truncate">{l.actor_name} · {auditActionLabel(l.action)}</span>
              <span className="shrink-0">{formatTime(l.created_at)}</span>
            </div>
          ))}
        </div>
      )}

      <div className="space-y-2">
        {isOwner && (
          <button type="button" onClick={clearMessages} className="btn-ghost w-full" style={{ color: 'var(--warn)', borderColor: 'var(--warn)' }}>
            清空服务端本群聊天记录（24h 内）
          </button>
        )}
        {isOwner ? (
          <button type="button" onClick={dissolve} className="btn-ghost w-full" style={{ color: 'var(--danger)', borderColor: 'var(--danger)' }}>
            解散群聊
          </button>
        ) : (
          <button type="button" onClick={leave} className="btn-ghost w-full" style={{ color: 'var(--danger)', borderColor: 'var(--danger)' }}>
            退出群聊
          </button>
        )}
      </div>
    </div>
  );
};
