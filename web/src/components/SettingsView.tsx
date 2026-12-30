import React, { useEffect, useState } from 'react';
import {
  ArrowLeftRight,
  Copy,
  Crown,
  Download,
  HardDrive,
  KeyRound,
  Laptop,
  Lock,
  LogOut,
  Monitor,
  Moon,
  RefreshCw,
  ShieldAlert,
  Sparkles,
  Sun,
  Upload,
} from 'lucide-react';
import {
  authService,
  chatService,
  clearLocalMessages,
  countLocalMessages,
  exportLocalBackup,
  importLocalBackup,
} from '../services';
import type { AppRelease, DeviceSession, User, UserPrefs } from '../types';
import { copyTextToClipboard, formatBytes, formatTime } from '../utils';
import { Avatar } from './Avatar';
import { useDialogs } from './Dialogs';
import { Modal } from './Modal';
import { renderReleaseNotes } from './UpdateModal';

interface SettingsViewProps {
  user: User;
  localScope: string;
  prefs: UserPrefs;
  onPrefsChange: (p: UserPrefs) => void;
  theme: 'system' | 'light' | 'dark';
  onThemeChange: (t: 'system' | 'light' | 'dark') => void;
  onUserUpdated: (u: User) => void;
  onLogout: () => void;
  onOpenAccountSwitcher?: () => void;
  onOpenAdminCenter?: () => void;
  onToast: (msg: string) => void;
  appVersion: string;
  availableUpdate: AppRelease | null;
  onCheckUpdate: () => void;
  onOpenUpdateModal: () => void;
}

export const SettingsView: React.FC<SettingsViewProps> = ({
  user,
  localScope,
  prefs,
  onPrefsChange,
  theme,
  onThemeChange,
  onUserUpdated,
  onLogout,
  onOpenAccountSwitcher,
  onOpenAdminCenter,
  onToast,
  appVersion,
  availableUpdate,
  onCheckUpdate,
  onOpenUpdateModal,
}) => {
  const [nickname, setNickname] = useState(user.nickname);
  const [signature, setSignature] = useState(user.signature);
  const [statusPref, setStatusPref] = useState(user.status_pref);
  const [sessions, setSessions] = useState<DeviceSession[]>([]);
  const [localCount, setLocalCount] = useState(0);
  const [backupPwd, setBackupPwd] = useState('');
  const [releases, setReleases] = useState<AppRelease[]>([]);
  const [oldPwd, setOldPwd] = useState('');
  const [newPwd, setNewPwd] = useState('');
  const [confirmNewPwd, setConfirmNewPwd] = useState('');
  const [changingPwd, setChangingPwd] = useState(false);
  const [recPwd, setRecPwd] = useState('');
  const [generatedRecKey, setGeneratedRecKey] = useState('');
  const [delPwd, setDelPwd] = useState('');
  const [showDelModal, setShowDelModal] = useState(false);
  const dialogs = useDialogs();

  useEffect(() => {
    setNickname(user.nickname);
    setSignature(user.signature);
    setStatusPref(user.status_pref);
  }, [user.nickname, user.signature, user.status_pref]);

  const loadAll = () => {
    authService.listSessions()
      .then((d) => setSessions(d.sessions || []))
      .catch(() => {});
    authService.listReleases('windows-x64')
      .then((d) => setReleases(d.releases || []))
      .catch(() => {});
    countLocalMessages(localScope).then(setLocalCount).catch(() => {});
  };

  useEffect(() => {
    loadAll();
  }, [user.id, localScope]);

  const changePassword = async (e: React.FormEvent) => {
    e.preventDefault();
    if (newPwd !== confirmNewPwd) {
      onToast('两次输入的新密码不一致');
      return;
    }
    setChangingPwd(true);
    try {
      const res = await authService.changePassword(oldPwd, newPwd);
      setOldPwd('');
      setNewPwd('');
      setConfirmNewPwd('');
      if (res.user) onUserUpdated(res.user);
      loadAll();
      onToast('密码修改成功，其他设备已下线');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setChangingPwd(false);
    }
  };

  const regenerateRecoveryKey = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!recPwd) return;
    try {
      const res = await authService.resetRecoveryKey(recPwd);
      setRecPwd('');
      setGeneratedRecKey(res.recovery_key);
      onUserUpdated({ ...user, has_recovery_key: true });
      onToast('已生成新的恢复密钥，请妥善保存');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const deleteSelfAccount = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      await authService.deleteSelfAccount(delPwd);
      setShowDelModal(false);
      onToast('账号已永久注销');
      onLogout();
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const updatePrefsInstant = async (next: UserPrefs) => {
    onPrefsChange(next);
    try {
      const res = await authService.updateMe({ settings_json: JSON.stringify(next) });
      onUserUpdated(res.user);
    } catch {
      // Keep local change in memory; user can still retry via Save button
    }
  };

  const saveProfile = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const res = await authService.updateMe({
        nickname,
        signature,
        status_pref: statusPref,
        settings_json: JSON.stringify(prefs),
      });
      onUserUpdated(res.user);
      onToast('个人资料与偏好已保存');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const handleAvatar = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    if (!f) return;
    try {
      const rec = await chatService.uploadFile({ file: f, filename: f.name, scope: 'avatar' });
      onUserUpdated({ ...user, avatar_url: rec.url });
      onToast('头像已更新');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      e.target.value = '';
    }
  };

  const revokeSession = async (id: string) => {
    try {
      await authService.revokeSession(id);
      loadAll();
      onToast('已踢出该设备');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const revokeOthers = async () => {
    try {
      const res = await authService.revokeOtherSessions();
      loadAll();
      onToast(`已踢出 ${res.revoked} 个其他设备`);
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const doExport = async () => {
    try {
      const payload = await exportLocalBackup(localScope, backupPwd.trim() || undefined);
      const blob = new Blob([payload], { type: 'application/json' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `privatechat-backup-${user.account}.pcbak`;
      a.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      onToast(backupPwd.trim() ? '已导出加密聊天备份' : '已导出聊天备份');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const doImport = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    if (!f) return;
    try {
      const txt = await f.text();
      const count = await importLocalBackup(localScope, user.id, txt, backupPwd.trim() || undefined);
      loadAll();
      onToast(`已导入 ${count} 条本地聊天记录`);
    } catch (err: any) {
      onToast(err.message || '导入失败，请确认解密口令');
    } finally {
      e.target.value = '';
    }
  };

  const clearLocal = async () => {
    const ok = await dialogs.confirm({
      title: '清空本机聊天记录',
      message: '确定清空本机保存的所有历史聊天记录？不影响云端 24h 内未过期消息。',
      confirmText: '清空本机',
      danger: true,
    });
    if (!ok) return;
    await clearLocalMessages(localScope);
    loadAll();
    onToast('已清空本机聊天记录');
  };

  return (
    <div className="flex-1 overflow-y-auto scroller p-6">
      <div className="max-w-3xl mx-auto space-y-5">
        <div className="flex items-center justify-between gap-3 flex-wrap">
          <div>
            <h1 className="text-lg font-semibold m-0">个人设置与账号安全</h1>
            <p className="text-xs m-0 mt-1" style={{ color: 'var(--text-secondary)' }}>
              管理个人资料、偏好、密码与本机聊天备份
            </p>
          </div>
          <div className="flex items-center gap-2">
            {user.role === 'superadmin' && onOpenAdminCenter && (
              <button
                type="button"
                onClick={onOpenAdminCenter}
                className="btn-ghost flex items-center gap-1.5 text-xs"
                style={{ color: '#d97706', borderColor: 'rgba(217,119,6,0.35)' }}
              >
                <Crown size={14} />服主管理中心
              </button>
            )}
            {onOpenAccountSwitcher && (
              <button
                type="button"
                onClick={onOpenAccountSwitcher}
                className="btn-ghost flex items-center gap-1.5 text-xs"
              >
                <ArrowLeftRight size={14} />快速切换账号
              </button>
            )}
            <button
              type="button"
              onClick={onLogout}
              className="btn-ghost flex items-center gap-1.5 text-xs"
              style={{ color: 'var(--danger)' }}
            >
              <LogOut size={14} />退出登录
            </button>
          </div>
        </div>

        {/* Profile & Prefs */}
        <form onSubmit={saveProfile} className="rounded-2xl border p-5 space-y-4" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="flex items-center gap-4">
            <Avatar name={user.nickname} url={user.avatar_url} size={56} seed={user.id} />
            <div>
              <div className="flex items-center gap-2 flex-wrap">
                <span className="text-sm font-semibold">{user.nickname}</span>
                <span className="text-xs font-normal" style={{ color: 'var(--text-muted)' }}>@{user.account}</span>
                {user.is_server_owner ? (
                  <span
                    className="inline-flex items-center gap-0.5 text-[10px] px-1.5 py-0.5 rounded font-medium"
                    style={{ background: 'rgba(217,119,6,0.16)', color: '#d97706' }}
                  >
                    <Crown size={10} />服主
                  </span>
                ) : user.role === 'superadmin' ? (
                  <span
                    className="text-[10px] px-1.5 py-0.5 rounded font-medium"
                    style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
                  >
                    管理员
                  </span>
                ) : (
                  <span
                    className="text-[10px] px-1.5 py-0.5 rounded"
                    style={{ background: 'var(--bg-panel)', color: 'var(--text-secondary)' }}
                  >
                    普通成员
                  </span>
                )}
              </div>
              <label className="btn-ghost py-1 px-2.5 text-xs inline-flex items-center gap-1 mt-2 cursor-pointer">
                <Upload size={12} />更换头像
                <input type="file" accept="image/*" className="hidden" onChange={handleAvatar} />
              </label>
            </div>
          </div>

          <div className="grid sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs mb-1" style={{ color: 'var(--text-secondary)' }}>昵称</label>
              <input className="pc-input" value={nickname} onChange={(e) => setNickname(e.target.value)} maxLength={24} />
            </div>
            <div>
              <label className="block text-xs mb-1" style={{ color: 'var(--text-secondary)' }}>在线状态</label>
              <select className="pc-input" value={statusPref} onChange={(e) => setStatusPref(e.target.value as any)}>
                <option value="online">在线</option>
                <option value="busy">忙碌</option>
                <option value="away">离开</option>
                <option value="invisible">隐身</option>
              </select>
            </div>
          </div>
          <div>
            <div className="flex items-center justify-between mb-1">
              <label className="block text-xs" style={{ color: 'var(--text-secondary)' }}>个性签名</label>
              <span className="text-[10px]" style={{ color: 'var(--text-muted)' }}>{signature.length}/120</span>
            </div>
            <textarea
              className="pc-input resize-y min-h-[76px] leading-relaxed"
              rows={3}
              maxLength={120}
              value={signature}
              onChange={(e) => setSignature(e.target.value)}
              placeholder="介绍一下你自己，支持多行输入…"
            />
          </div>

          <div className="grid sm:grid-cols-2 gap-3 pt-2 border-t text-xs" style={{ borderColor: 'var(--border-subtle)' }}>
            <label className="flex items-center justify-between cursor-pointer">
              <span>发送快捷键</span>
              <select
                className="pc-input w-auto py-1 px-2 text-xs"
                value={prefs.send_shortcut}
                onChange={(e) => updatePrefsInstant({ ...prefs, send_shortcut: e.target.value as any })}
              >
                <option value="enter">Enter 发送</option>
                <option value="ctrl_enter">Ctrl+Enter 发送</option>
              </select>
            </label>
            <label className="flex items-center justify-between cursor-pointer">
              <span>消息提示音</span>
              <input type="checkbox" checked={prefs.sound_enabled} onChange={(e) => updatePrefsInstant({ ...prefs, sound_enabled: e.target.checked })} />
            </label>
            <label className="flex items-center justify-between cursor-pointer">
              <span>系统桌面通知</span>
              <input type="checkbox" checked={prefs.desktop_notify} onChange={(e) => updatePrefsInstant({ ...prefs, desktop_notify: e.target.checked })} />
            </label>
            <label className="flex items-center justify-between cursor-pointer">
              <span>图片自动压缩省流量</span>
              <input type="checkbox" checked={prefs.compress_images} onChange={(e) => updatePrefsInstant({ ...prefs, compress_images: e.target.checked })} />
            </label>
          </div>

          <div className="flex justify-end">
            <button type="submit" className="btn-primary">保存资料与偏好</button>
          </div>
        </form>

        {/* Theme */}
        <div className="rounded-2xl border p-5 flex items-center justify-between flex-wrap gap-3" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div>
            <div className="text-sm font-semibold">界面主题</div>
            <div className="text-xs mt-0.5" style={{ color: 'var(--text-secondary)' }}>默认跟随系统外观</div>
          </div>
          <div className="flex gap-1.5 p-1 rounded-lg" style={{ background: 'var(--bg-input)' }}>
            {([['system', '跟随系统', Monitor], ['light', '浅色', Sun], ['dark', '深色', Moon]] as const).map(([k, label, Icon]) => (
              <button
                key={k}
                type="button"
                onClick={() => onThemeChange(k)}
                className="px-2.5 py-1.5 rounded-md text-xs border-0 cursor-pointer flex items-center gap-1"
                style={{
                  background: theme === k ? 'var(--bg-elevated)' : 'transparent',
                  color: theme === k ? 'var(--brand)' : 'var(--text-secondary)',
                }}
              >
                <Icon size={13} />{label}
              </button>
            ))}
          </div>
        </div>

        {/* Account Security */}
        <div className="rounded-2xl border p-5 space-y-4" style={{ background: 'var(--bg-elevated)', borderColor: user.must_change_password ? 'var(--warn)' : 'var(--border-subtle)' }}>
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <div className="flex items-center gap-2">
              <Lock size={16} style={{ color: 'var(--brand)' }} />
              <span className="text-sm font-semibold">账号安全与密码找回</span>
              <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: user.has_recovery_key ? 'var(--brand-soft)' : 'rgba(217,119,6,0.16)', color: user.has_recovery_key ? 'var(--brand)' : 'var(--warn)' }}>
                {user.has_recovery_key ? '已设恢复密钥' : '未设恢复密钥'}
              </span>
            </div>
            {user.last_login_at ? (
              <span className="text-[11px]" style={{ color: 'var(--text-muted)' }}>
                上次登录 {formatTime(user.last_login_at)}{user.last_login_ip ? ` (${user.last_login_ip})` : ''}
              </span>
            ) : null}
          </div>

          {user.must_change_password && (
            <div className="flex items-center gap-2 text-xs px-3 py-2 rounded-lg" style={{ background: 'rgba(217,119,6,0.14)', color: 'var(--warn)' }}>
              <ShieldAlert size={14} className="shrink-0" />
              <span>当前密码为管理员临时密码，请立即修改为你自己的密码。</span>
            </div>
          )}

          <form onSubmit={changePassword} className="grid sm:grid-cols-3 gap-2 text-xs">
            <input type="password" className="pc-input py-1.5 text-xs" placeholder="当前密码" value={oldPwd} onChange={(e) => setOldPwd(e.target.value)} required />
            <input type="password" className="pc-input py-1.5 text-xs" placeholder="新密码（6–72 位）" value={newPwd} onChange={(e) => setNewPwd(e.target.value)} required />
            <input type="password" className="pc-input py-1.5 text-xs" placeholder="确认新密码" value={confirmNewPwd} onChange={(e) => setConfirmNewPwd(e.target.value)} required />
            <div className="sm:col-span-3 flex justify-end">
              <button type="submit" className="btn-primary py-1.5 px-4 text-xs" disabled={changingPwd}>
                {changingPwd ? '修改中…' : '修改密码'}
              </button>
            </div>
          </form>

          <div className="border-t pt-3 space-y-2 text-xs" style={{ borderColor: 'var(--border-subtle)' }}>
            <div className="font-medium flex items-center gap-1.5">
              <KeyRound size={14} style={{ color: 'var(--brand)' }} />
              账户恢复密钥（忘记密码时用于自助找回）
            </div>
            <form onSubmit={regenerateRecoveryKey} className="flex gap-2 flex-wrap">
              <input type="password" className="pc-input py-1.5 text-xs flex-1 min-w-[160px]" placeholder="输入当前密码以重置并生成新恢复密钥" value={recPwd} onChange={(e) => setRecPwd(e.target.value)} required />
              <button type="submit" className="btn-ghost py-1.5 px-3 text-xs shrink-0">重新生成密钥</button>
            </form>
            {generatedRecKey && (
              <div className="flex items-center justify-between gap-2 px-3 py-2 rounded-lg" style={{ background: 'var(--brand-soft)' }}>
                <div>
                  <div className="text-[10px]" style={{ color: 'var(--text-secondary)' }}>仅显示一次，请立即复制保存：</div>
                  <code className="font-mono font-semibold text-xs" style={{ color: 'var(--brand)' }}>{generatedRecKey}</code>
                </div>
                <button type="button" className="btn-ghost py-1 px-2 text-xs inline-flex items-center gap-1" onClick={() => copyTextToClipboard(generatedRecKey).then((ok) => onToast(ok ? '已复制恢复密钥' : '复制失败'))}>
                  <Copy size={12} />复制
                </button>
              </div>
            )}
          </div>

          <div className="border-t pt-3 flex items-center justify-between gap-2 text-xs" style={{ borderColor: 'var(--border-subtle)' }}>
            <span style={{ color: 'var(--text-muted)' }}>
              {user.is_server_owner
                ? '服主账号受保护，如需注销请先在「服主管理中心 → 账号管理」中转让服主身份。'
                : '注销后将永久删除账号、好友关系与群成员身份（需先转让名下群主）。'}
            </span>
            {!user.is_server_owner && (
              <button type="button" className="btn-ghost py-1 px-3 text-xs shrink-0" style={{ color: 'var(--danger)' }} onClick={() => { setDelPwd(''); setShowDelModal(true); }}>
                注销账号
              </button>
            )}
          </div>
        </div>

        {/* Device Sessions */}
        <div className="rounded-2xl border p-5 space-y-3" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2">
              <Laptop size={16} style={{ color: 'var(--brand)' }} />
              <span className="text-sm font-semibold">已登录设备（{sessions.length}）</span>
            </div>
            {sessions.length > 1 && (
              <button type="button" className="btn-ghost text-xs py-1" onClick={revokeOthers}>踢出其他全部设备</button>
            )}
          </div>
          <div className="space-y-1.5 text-xs">
            {sessions.map((s) => (
              <div key={s.id} className="flex items-center justify-between gap-2 px-3 py-2 rounded-lg" style={{ background: 'var(--bg-panel)' }}>
                <div className="min-w-0">
                  <div className="font-medium truncate flex items-center gap-1.5">
                    <span className="truncate">{s.device_name || (s.client_type === 'mobile' ? '手机设备' : '桌面设备')}</span>
                    <span
                      className="text-[10px] px-1.5 py-0.5 rounded shrink-0"
                      style={{ background: 'var(--bg-input)', color: 'var(--text-secondary)' }}
                    >
                      {s.client_type === 'mobile' ? '手机端' : '电脑端'}
                    </span>
                    {s.current && <span className="text-[10px] px-1.5 py-0.5 rounded shrink-0" style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}>当前设备</span>}
                  </div>
                  <div className="text-[10px]" style={{ color: 'var(--text-muted)' }}>登录时间 {formatTime(s.created_at)}</div>
                </div>
                {!s.current && (
                  <button type="button" className="btn-ghost text-[11px] py-0.5 px-2" style={{ color: 'var(--danger)' }} onClick={() => revokeSession(s.id)}>
                    踢出
                  </button>
                )}
              </div>
            ))}
          </div>
        </div>

        {/* Local Chat Backup */}
        <div className="rounded-2xl border p-5 space-y-3" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="flex items-center justify-between flex-wrap gap-2">
            <div className="flex items-center gap-2">
              <HardDrive size={16} style={{ color: 'var(--brand)' }} />
              <span className="text-sm font-semibold">本机聊天记录与加密备份</span>
            </div>
            <span className="text-xs" style={{ color: 'var(--text-secondary)' }}>本机已缓存 {localCount} 条消息</span>
          </div>
          <div className="flex gap-2 flex-wrap">
            <input
              type="password"
              className="pc-input flex-1 min-w-[180px]"
              placeholder="备份加密/解密口令（可选，留空明文导出）"
              value={backupPwd}
              onChange={(e) => setBackupPwd(e.target.value)}
            />
            <button type="button" className="btn-primary text-xs flex items-center gap-1" onClick={doExport}>
              <Download size={13} />导出备份
            </button>
            <label className="btn-ghost text-xs flex items-center gap-1 cursor-pointer">
              <Upload size={13} />导入备份
              <input type="file" accept=".pcbak,.json" className="hidden" onChange={doImport} />
            </label>
            <button type="button" className="btn-ghost text-xs" style={{ color: 'var(--danger)' }} onClick={clearLocal}>
              清空本机
            </button>
          </div>
        </div>

        {/* Software Updates & Changelog (read-only) */}
        <div className="rounded-2xl border p-5 space-y-4" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <div className="flex items-center gap-2">
              <Sparkles size={16} style={{ color: 'var(--brand)' }} />
              <span className="text-sm font-semibold">软件版本与更新记录</span>
              <span className="text-[11px] px-2 py-0.5 rounded-full" style={{ background: 'var(--bg-panel)', color: 'var(--text-secondary)' }}>
                当前 V{appVersion}
              </span>
              {availableUpdate && (
                <span className="text-[10px] px-1.5 py-0.5 rounded font-medium" style={{ background: 'rgba(217,119,6,0.16)', color: 'var(--warn)' }}>
                  有新版本 V{availableUpdate.version}
                </span>
              )}
            </div>
            <div className="flex gap-2">
              {availableUpdate && (
                <button type="button" className="btn-primary text-xs py-1.5 px-3" onClick={onOpenUpdateModal}>
                  查看并更新
                </button>
              )}
              <button type="button" className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1" onClick={onCheckUpdate}>
                <RefreshCw size={13} />检查更新
              </button>
            </div>
          </div>

          <div className="space-y-2">
            {releases.length === 0 ? (
              <div className="text-xs py-2" style={{ color: 'var(--text-muted)' }}>当前版本 V{appVersion}，暂无更多历史发布记录</div>
            ) : (
              releases.slice(0, 5).map((rel) => (
                <div key={rel.id} className="rounded-xl p-3 border space-y-1.5 text-xs" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
                  <div className="flex items-center justify-between gap-2 flex-wrap">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="font-semibold">V{rel.version} · {rel.title}</span>
                      {rel.is_latest && (
                        <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}>最新</span>
                      )}
                      {rel.mandatory && (
                        <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'rgba(217,119,6,0.16)', color: 'var(--warn)' }}>强制</span>
                      )}
                    </div>
                    <div className="flex items-center gap-2 text-[10px]" style={{ color: 'var(--text-muted)' }}>
                      <span>{formatBytes(rel.size_bytes)} · {formatTime(rel.created_at)}</span>
                      <a
                        href={chatService.buildAPIURL(rel.download_url)}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex items-center gap-0.5 no-underline"
                        style={{ color: 'var(--brand)' }}
                      >
                        <Download size={12} />下载
                      </a>
                    </div>
                  </div>
                  <div className="pt-0.5">{renderReleaseNotes(rel.notes)}</div>
                </div>
              ))
            )}
          </div>
        </div>
      </div>

      <Modal open={showDelModal} onClose={() => setShowDelModal(false)} title="确认注销账号">
        <form onSubmit={deleteSelfAccount} className="space-y-3 text-xs">
          <p className="m-0 leading-relaxed" style={{ color: 'var(--text-secondary)' }}>
            此操作不可撤销，账号及云端资料将被永久删除。请输入当前登录密码确认：
          </p>
          <input type="password" className="pc-input" placeholder="当前登录密码" value={delPwd} onChange={(e) => setDelPwd(e.target.value)} required autoFocus />
          <div className="flex justify-end gap-2">
            <button type="button" className="btn-ghost text-xs py-1.5 px-3" onClick={() => setShowDelModal(false)}>取消</button>
            <button type="submit" className="btn-primary text-xs py-1.5 px-4" style={{ background: 'var(--danger)' }}>永久注销</button>
          </div>
        </form>
      </Modal>
    </div>
  );
};
