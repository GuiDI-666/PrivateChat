import React, { useEffect, useState } from 'react';
import { Ban, CheckCircle2, Copy, Crown, KeyRound, LogOut, Plus, Shield, Trash2, UserPlus, Users } from 'lucide-react';
import { adminService } from '../services';
import type { AdminUserView } from '../types';
import { copyTextToClipboard, formatTime } from '../utils';
import { Avatar } from './Avatar';
import { useDialogs } from './Dialogs';
import { Modal } from './Modal';

interface AccountAdminPanelProps {
  currentUserId: number;
  isServerOwner?: boolean;
  onOwnerTransferred?: () => void;
  onToast: (msg: string) => void;
}

export const AccountAdminPanel: React.FC<AccountAdminPanelProps> = ({
  currentUserId,
  isServerOwner = false,
  onOwnerTransferred,
  onToast,
}) => {
  const [users, setUsers] = useState<AdminUserView[]>([]);
  const [filter, setFilter] = useState<'all' | 'online' | 'banned' | 'admin'>('all');
  const [search, setSearch] = useState('');
  const [showAdd, setShowAdd] = useState(false);
  const [newAccount, setNewAccount] = useState('');
  const [newNickname, setNewNickname] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [newRole, setNewRole] = useState<'user' | 'superadmin'>('user');
  const [mustChange, setMustChange] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [credModal, setCredModal] = useState<{
    title: string;
    account: string;
    password?: string;
    recoveryKey?: string;
    tip: string;
  } | null>(null);
  const dialogs = useDialogs();

  const load = () => {
    adminService.listUsers()
      .then((d) => setUsers(d.users || []))
      .catch(() => {});
  };

  useEffect(() => {
    load();
  }, []);

  const createUser = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newAccount.trim()) return;
    setSubmitting(true);
    try {
      const res = await adminService.createUser({
        account: newAccount.trim(),
        nickname: newNickname.trim(),
        password: newPassword,
        role: newRole,
        must_change_password: mustChange,
      });
      setNewAccount('');
      setNewNickname('');
      setNewPassword('');
      setNewRole('user');
      setShowAdd(false);
      load();
      setCredModal({
        title: '账号创建成功（请复制给成员）',
        account: res.user.account,
        password: res.temp_password,
        recoveryKey: res.recovery_key,
        tip: mustChange ? '成员首次登录后会被提示修改为自己的密码。' : '请提醒成员及时保存恢复密钥并修改密码。',
      });
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setSubmitting(false);
    }
  };

  const resetUserPassword = async (u: AdminUserView) => {
    const ok = await dialogs.confirm({
      title: '重置用户密码',
      message: `确定为「${u.nickname} (@${u.account})」生成临时新密码并强制下线其当前会话？`,
      confirmText: '确认重置',
    });
    if (!ok) return;
    try {
      const res = await adminService.resetUserPassword(u.id, true);
      load();
      setCredModal({
        title: '密码已重置',
        account: u.account,
        password: res.temp_password,
        tip: '原会话已全部踢下线，成员使用临时密码登录后需立即修改密码。',
      });
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const toggleBan = async (u: AdminUserView) => {
    const ok = await dialogs.confirm({
      title: u.is_banned ? '解封账号' : '封禁账号',
      message: u.is_banned ? `确定解封「${u.nickname}」？` : `确定封禁「${u.nickname}」并强制下线其所有会话？`,
      confirmText: u.is_banned ? '解封' : '确认封禁',
      danger: !u.is_banned,
    });
    if (!ok) return;
    try {
      await adminService.updateUser(u.id, { is_banned: !u.is_banned });
      load();
      onToast(u.is_banned ? '已解封账号' : '已封禁并下线该账号');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const toggleRole = async (u: AdminUserView) => {
    const nextRole = u.role === 'superadmin' ? 'user' : 'superadmin';
    const ok = await dialogs.confirm({
      title: '变更账号角色',
      message: `确定将「${u.nickname}」变更为 ${nextRole === 'superadmin' ? '超级管理员' : '普通用户'}？`,
      confirmText: '确认变更',
    });
    if (!ok) return;
    try {
      await adminService.updateUser(u.id, { role: nextRole });
      load();
      onToast('角色已更新');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const kickUser = async (u: AdminUserView) => {
    try {
      await adminService.kickUser(u.id);
      load();
      onToast(`已强制下线 ${u.nickname}`);
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const transferServerOwner = async (u: AdminUserView) => {
    const ok = await dialogs.confirm({
      title: '转让服主身份',
      message: `确定将服务器最高权限（服主）转让给「${u.nickname} (@${u.account})」？对方将自动成为服主。`,
      confirmText: '确认转让',
      danger: true,
    });
    if (!ok) return;
    try {
      await adminService.transferServerOwner(u.id);
      load();
      onOwnerTransferred?.();
      onToast(`已将服主身份转让给 ${u.nickname}`);
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const deleteUser = async (u: AdminUserView) => {
    const ok = await dialogs.confirm({
      title: '删除账号',
      message: `确定永久删除账号「${u.nickname} (@${u.account})」？此操作不可撤销。`,
      confirmText: '永久删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await adminService.deleteUser(u.id);
      load();
      onToast('已删除账号');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const q = search.trim().toLowerCase();
  const visible = users.filter((u) => {
    if (filter === 'online' && !u.online) return false;
    if (filter === 'banned' && !u.is_banned) return false;
    if (filter === 'admin' && u.role !== 'superadmin') return false;
    if (!q) return true;
    return u.account.toLowerCase().includes(q) || u.nickname.toLowerCase().includes(q);
  });

  const copyText = (text: string, label: string) => {
    copyTextToClipboard(text).then((ok) => onToast(ok ? `已复制${label}` : '复制失败'));
  };

  return (
    <div className="rounded-2xl border p-5 space-y-4" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
      <div className="flex items-center justify-between gap-2 flex-wrap">
        <div className="flex items-center gap-2">
          <Users size={16} style={{ color: 'var(--brand)' }} />
          <span className="text-sm font-semibold">账户管理系统（{users.length}）</span>
        </div>
        <button type="button" className="btn-primary text-xs py-1.5 px-3 inline-flex items-center gap-1" onClick={() => setShowAdd((v) => !v)}>
          <UserPlus size={13} />{showAdd ? '收起表单' : '添加账号'}
        </button>
      </div>

      {showAdd && (
        <form onSubmit={createUser} className="rounded-xl p-4 border space-y-2.5 text-xs" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
          <div className="grid sm:grid-cols-2 gap-2">
            <input className="pc-input py-1.5 text-xs" placeholder="账号（3–24 位字母/数字/下划线）" value={newAccount} onChange={(e) => setNewAccount(e.target.value)} required />
            <input className="pc-input py-1.5 text-xs" placeholder="昵称（可选）" value={newNickname} onChange={(e) => setNewNickname(e.target.value)} />
            <input className="pc-input py-1.5 text-xs" placeholder="初始密码（留空自动生成 10 位）" value={newPassword} onChange={(e) => setNewPassword(e.target.value)} />
            <select className="pc-input py-1.5 text-xs" value={newRole} onChange={(e) => setNewRole(e.target.value as 'user' | 'superadmin')}>
              <option value="user">普通用户</option>
              <option value="superadmin">超级管理员</option>
            </select>
          </div>
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <label className="flex items-center gap-1.5 cursor-pointer text-[11px]" style={{ color: 'var(--text-secondary)' }}>
              <input type="checkbox" checked={mustChange} onChange={(e) => setMustChange(e.target.checked)} />
              首次登录提示修改密码
            </label>
            <button type="submit" className="btn-primary py-1.5 px-4 text-xs inline-flex items-center gap-1" disabled={submitting}>
              <Plus size={13} />{submitting ? '创建中…' : '创建账号'}
            </button>
          </div>
        </form>
      )}

      <div className="flex items-center gap-2 flex-wrap text-xs">
        <input className="pc-input py-1.5 text-xs flex-1 min-w-[160px]" placeholder="搜索账号或昵称…" value={search} onChange={(e) => setSearch(e.target.value)} />
        <div className="flex gap-1">
          {([['all', '全部'], ['online', '在线'], ['admin', '管理员'], ['banned', '已封禁']] as const).map(([k, lbl]) => (
            <button
              key={k}
              type="button"
              onClick={() => setFilter(k)}
              className="px-2.5 py-1 rounded-md border-0 cursor-pointer text-[11px]"
              style={{
                background: filter === k ? 'var(--bg-active)' : 'var(--bg-panel)',
                color: filter === k ? 'var(--brand)' : 'var(--text-secondary)',
              }}
            >
              {lbl}
            </button>
          ))}
        </div>
      </div>

      <div className="space-y-2 max-h-96 overflow-y-auto scroller">
        {visible.length === 0 ? (
          <div className="text-center py-6 text-xs" style={{ color: 'var(--text-muted)' }}>没有符合条件的账号</div>
        ) : (
          visible.map((u) => (
            <div
              key={u.id}
              className="rounded-xl p-3 border flex items-center justify-between gap-3 flex-wrap text-xs"
              style={{ background: 'var(--bg-panel)', borderColor: u.is_banned ? 'rgba(220,38,38,0.4)' : 'var(--border-subtle)' }}
            >
              <div className="flex items-center gap-2.5 min-w-0 flex-1">
                <Avatar name={u.nickname} url={u.avatar_url} size={32} seed={u.id} status={u.online ? 'online' : 'offline'} showStatus />
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5 flex-wrap">
                    <span className="font-semibold truncate">{u.nickname}</span>
                    <span className="text-[11px]" style={{ color: 'var(--text-muted)' }}>@{u.account}</span>
                    {u.is_server_owner ? (
                      <span className="text-[10px] px-1.5 py-0.5 rounded inline-flex items-center gap-0.5 font-semibold" style={{ background: 'rgba(217,119,6,0.18)', color: 'var(--warn)' }}>
                        <Crown size={10} />服主
                      </span>
                    ) : u.role === 'superadmin' ? (
                      <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}>管理员</span>
                    ) : null}
                    {u.is_banned && (
                      <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'rgba(220,38,38,0.14)', color: 'var(--danger)' }}>已封禁</span>
                    )}
                    {u.must_change_password && (
                      <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'rgba(217,119,6,0.16)', color: 'var(--warn)' }}>待改密</span>
                    )}
                  </div>
                  <div className="text-[10px] mt-0.5" style={{ color: 'var(--text-muted)' }}>
                    会话 {u.session_count} · 恢复密钥 {u.has_recovery_key ? '已设' : '未设'}
                    {u.last_login_at ? ` · 上次登录 ${formatTime(u.last_login_at)}${u.last_login_ip ? ` (${u.last_login_ip})` : ''}` : ' · 从未登录'}
                  </div>
                </div>
              </div>

              <div className="flex items-center gap-1 shrink-0 flex-wrap">
                {(!u.is_server_owner || u.id === currentUserId) && (
                  <button type="button" className="btn-ghost py-1 px-2 text-[11px] inline-flex items-center gap-1" onClick={() => resetUserPassword(u)} title="重置密码">
                    <KeyRound size={12} />重置密码
                  </button>
                )}
                {u.session_count > 0 && u.id !== currentUserId && !u.is_server_owner && (
                  <button type="button" className="btn-ghost py-1 px-2 text-[11px] inline-flex items-center gap-1" onClick={() => kickUser(u)} title="强制下线">
                    <LogOut size={12} />下线
                  </button>
                )}
                {u.id !== currentUserId && !u.is_server_owner && (
                  <>
                    {isServerOwner && !u.is_banned && (
                      <button type="button" className="btn-ghost py-1 px-2 text-[11px] inline-flex items-center gap-1" style={{ color: 'var(--warn)' }} onClick={() => transferServerOwner(u)} title="转让服主身份">
                        <Crown size={12} />转服主
                      </button>
                    )}
                    <button type="button" className="btn-ghost py-1 px-2 text-[11px] inline-flex items-center gap-1" onClick={() => toggleRole(u)} title="切换角色">
                      <Shield size={12} />{u.role === 'superadmin' ? '降级' : '设为管理'}
                    </button>
                    <button type="button" className="btn-ghost py-1 px-2 text-[11px] inline-flex items-center gap-1" style={{ color: u.is_banned ? 'var(--ok)' : 'var(--warn)' }} onClick={() => toggleBan(u)}>
                      {u.is_banned ? <><CheckCircle2 size={12} />解封</> : <><Ban size={12} />封禁</>}
                    </button>
                    <button type="button" className="btn-ghost py-1 px-2 text-[11px]" style={{ color: 'var(--danger)' }} onClick={() => deleteUser(u)} title="删除账号">
                      <Trash2 size={12} />
                    </button>
                  </>
                )}
              </div>
            </div>
          ))
        )}
      </div>

      <Modal open={Boolean(credModal)} onClose={() => setCredModal(null)} title={credModal?.title || '凭据信息'}>
        {credModal && (
          <div className="space-y-3 text-xs">
            <div className="rounded-xl p-3 space-y-2 border" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
              <div className="flex items-center justify-between gap-2">
                <span>账号：<strong>{credModal.account}</strong></span>
                <button type="button" className="btn-ghost py-0.5 px-2 text-[11px]" onClick={() => copyText(credModal.account, '账号')}>
                  <Copy size={11} />
                </button>
              </div>
              {credModal.password && (
                <div className="flex items-center justify-between gap-2">
                  <span>临时密码：<code className="font-mono font-semibold" style={{ color: 'var(--brand)' }}>{credModal.password}</code></span>
                  <button type="button" className="btn-ghost py-0.5 px-2 text-[11px]" onClick={() => copyText(credModal.password!, '密码')}>
                    <Copy size={11} />
                  </button>
                </div>
              )}
              {credModal.recoveryKey && (
                <div className="flex items-center justify-between gap-2">
                  <span>恢复密钥：<code className="font-mono font-semibold" style={{ color: 'var(--warn)' }}>{credModal.recoveryKey}</code></span>
                  <button type="button" className="btn-ghost py-0.5 px-2 text-[11px]" onClick={() => copyText(credModal.recoveryKey!, '恢复密钥')}>
                    <Copy size={11} />
                  </button>
                </div>
              )}
            </div>
            <p className="text-[11px] m-0" style={{ color: 'var(--text-secondary)' }}>{credModal.tip} 以上信息仅展示一次，关闭后无法再查看明文。</p>
            <div className="flex justify-end">
              <button type="button" className="btn-primary text-xs py-1.5 px-4" onClick={() => setCredModal(null)}>我已保存</button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
};
