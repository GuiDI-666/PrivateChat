import React, { useEffect, useState } from 'react';
import {
  Copy,
  Crown,
  Database,
  Download,
  KeyRound,
  Plus,
  RefreshCw,
  Server,
  Sparkles,
  Trash2,
  Upload,
  Users,
} from 'lucide-react';
import { adminService, chatService } from '../services';
import type { AppRelease, InviteCode, ServerSettings, SystemStatus, User } from '../types';
import { copyTextToClipboard, formatBytes, formatCountdown, formatTime } from '../utils';
import { AccountAdminPanel } from './AccountAdminPanel';
import { useDialogs } from './Dialogs';
import { renderReleaseNotes } from './UpdateModal';

interface ServerAdminCenterProps {
  user: User;
  onRefreshMe: () => void;
  onToast: (msg: string) => void;
}

type AdminTab = 'overview' | 'accounts' | 'invites' | 'releases';

export const ServerAdminCenter: React.FC<ServerAdminCenterProps> = ({ user, onRefreshMe, onToast }) => {
  const [tab, setTab] = useState<AdminTab>('overview');
  const [sysStatus, setSysStatus] = useState<SystemStatus | null>(null);
  const [settings, setSettings] = useState<ServerSettings | null>(null);
  const [savingSettings, setSavingSettings] = useState(false);

  // Invites
  const [invites, setInvites] = useState<InviteCode[]>([]);
  const [invNote, setInvNote] = useState('');
  const [invMaxUses, setInvMaxUses] = useState(1);
  const [invExpiresDays, setInvExpiresDays] = useState(7);

  // Releases
  const [releases, setReleases] = useState<AppRelease[]>([]);
  const [relVersion, setRelVersion] = useState('');
  const [relTitle, setRelTitle] = useState('');
  const [relNotes, setRelNotes] = useState('');
  const [relMandatory, setRelMandatory] = useState(false);
  const [relFile, setRelFile] = useState<File | null>(null);
  const [publishing, setPublishing] = useState(false);
  const [publishPct, setPublishPct] = useState(0);

  const dialogs = useDialogs();

  const loadAll = () => {
    adminService.getSystemStatus().then(setSysStatus).catch(() => {});
    adminService.getServerSettings()
      .then((d) => setSettings(d.settings))
      .catch(() => {});
    adminService.listInvites()
      .then((d) => setInvites(d.invites || []))
      .catch(() => {});
    adminService.listReleases('windows-x64')
      .then((d) => setReleases(d.releases || []))
      .catch(() => {});
  };

  useEffect(() => {
    loadAll();
  }, []);

  const saveSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!settings) return;
    setSavingSettings(true);
    try {
      const res = await adminService.updateServerSettings(settings);
      setSettings(res.settings);
      loadAll();
      onToast('服务器设置已保存并立即生效');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setSavingSettings(false);
    }
  };

  const runCleanup = async () => {
    try {
      const res = await adminService.triggerManualCleanup();
      const r = res.result;
      const rc = res.releases_cleaned;
      const extra = rc && (rc.deleted_releases + rc.deleted_orphans + rc.deleted_temps > 0)
        ? `；清理版本残留 ${rc.deleted_releases + rc.deleted_orphans + rc.deleted_temps} 项`
        : '';
      onToast(`已清理过期消息 ${r.deleted_messages} 条、文件 ${r.deleted_files} 个（释放 ${formatBytes(r.freed_bytes)}）${extra}`);
      loadAll();
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const createInvite = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const res = await adminService.createInvite({
        max_uses: Number(invMaxUses) || 1,
        expires_days: Number(invExpiresDays) || 0,
        note: invNote.trim(),
      });
      setInvNote('');
      loadAll();
      const copied = await copyTextToClipboard(res.invite.code);
      onToast(copied ? `邀请码 ${res.invite.code} 已生成并复制到剪贴板` : `邀请码 ${res.invite.code} 已生成`);
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const deleteInvite = async (code: string) => {
    const ok = await dialogs.confirm({
      title: '作废邀请码',
      message: `确定删除邀请码「${code}」？删除后将无法再用于注册。`,
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await adminService.deleteInvite(code);
      loadAll();
      onToast('邀请码已删除');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const publishRelease = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!relVersion.trim() || !relFile) {
      onToast('请填写版本号并选择 .exe / .msi 安装包');
      return;
    }
    setPublishing(true);
    setPublishPct(0);
    try {
      const data = await adminService.publishRelease({
        version: relVersion.trim(),
        title: relTitle.trim(),
        notes: relNotes.trim(),
        platform: 'windows-x64',
        mandatory: relMandatory,
        file: relFile,
        onProgress: setPublishPct,
      });
      setRelVersion('');
      setRelTitle('');
      setRelNotes('');
      setRelMandatory(false);
      setRelFile(null);
      loadAll();
      onToast(`已发布 V${data.release.version} 并推送给 ${data.pushed ?? 0} 位在线用户`);
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setPublishing(false);
      setPublishPct(0);
    }
  };

  const deleteRelease = async (rel: AppRelease) => {
    const ok = await dialogs.confirm({
      title: '删除版本安装包',
      message: `确定删除 V${rel.version}（${rel.filename}）及其服务端安装包文件？`,
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await adminService.deleteRelease(rel.id);
      loadAll();
      onToast(`已删除 V${rel.version}`);
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const nowSec = Math.floor(Date.now() / 1000);

  return (
    <div className="flex-1 h-full overflow-y-auto scroller p-6">
      <div className="max-w-4xl mx-auto space-y-5">
        <div className="flex items-center justify-between gap-3 flex-wrap">
          <div className="flex items-center gap-2.5">
            <div
              className="w-9 h-9 rounded-xl flex items-center justify-center shrink-0"
              style={{ background: 'rgba(217,119,6,0.16)', color: 'var(--warn)' }}
            >
              <Crown size={18} />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <h1 className="text-lg font-semibold m-0">服主管理中心</h1>
                <span
                  className="text-[11px] px-2 py-0.5 rounded-full font-medium"
                  style={{
                    background: user.is_server_owner ? 'rgba(217,119,6,0.16)' : 'var(--brand-soft)',
                    color: user.is_server_owner ? 'var(--warn)' : 'var(--brand)',
                  }}
                >
                  {user.is_server_owner ? '服主' : '管理员'}
                </span>
              </div>
              <p className="text-xs m-0 mt-0.5" style={{ color: 'var(--text-secondary)' }}>
                集中管理服务器配置、注册邀请码、成员账号与客户端版本推送
              </p>
            </div>
          </div>
          <button type="button" className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1" onClick={loadAll}>
            <RefreshCw size={13} />刷新状态
          </button>
        </div>

        {/* Unified Navigation Tabs */}
        <div className="flex gap-1.5 p-1 rounded-xl border flex-wrap" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
          {(
            [
              ['overview', '服务器配置与状态', Server],
              ['accounts', '账号管理', Users],
              ['invites', `邀请码管理 (${invites.length})`, KeyRound],
              ['releases', `版本发布与推送 (${releases.length})`, Sparkles],
            ] as const
          ).map(([k, label, Icon]) => (
            <button
              key={k}
              type="button"
              onClick={() => setTab(k)}
              className="flex-1 min-w-[120px] py-2 px-3 rounded-lg border-0 cursor-pointer flex items-center justify-center gap-1.5 text-xs font-medium transition"
              style={{
                background: tab === k ? 'var(--bg-elevated)' : 'transparent',
                color: tab === k ? 'var(--brand)' : 'var(--text-secondary)',
                boxShadow: tab === k ? '0 1px 3px rgba(0,0,0,0.06)' : 'none',
              }}
            >
              <Icon size={14} />
              <span>{label}</span>
            </button>
          ))}
        </div>

        {tab === 'overview' && (
          <div className="space-y-4">
            {sysStatus && (
              <div className="rounded-2xl border p-5 space-y-4" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
                <div className="flex items-center justify-between flex-wrap gap-2">
                  <div className="flex items-center gap-2">
                    <Database size={16} style={{ color: 'var(--brand)' }} />
                    <span className="text-sm font-semibold">实时运行与存储状态（服务端 V{sysStatus.version}）</span>
                  </div>
                  <button type="button" className="btn-primary text-xs py-1.5 px-3 inline-flex items-center gap-1" onClick={runCleanup}>
                    <Trash2 size={13} />立即清理过期项与版本残留
                  </button>
                </div>
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs">
                  <StatBox label="当前在线" value={`${sysStatus.online_users} 人`} sub={`总用户 ${sysStatus.stats.user_count} · 群聊 ${sysStatus.stats.group_count}`} />
                  <StatBox label="磁盘消息" value={`${sysStatus.stats.message_count} 条`} sub={`${sysStatus.retention.msg_ttl_hours}h 自动删除`} />
                  <StatBox label="群文件" value={`${sysStatus.stats.group_file_count} 个`} sub={formatBytes(sysStatus.stats.group_file_bytes)} />
                  <StatBox label="数据库体积" value={formatBytes(sysStatus.db_size_bytes)} sub={`每 ${sysStatus.retention.cleanup_interval_secs}s 扫描`} />
                </div>
                <div className="text-xs space-y-1" style={{ color: 'var(--text-secondary)' }}>
                  <div>聊天图片/语音缓存：{sysStatus.stats.chat_media_count} 个（{formatBytes(sysStatus.stats.chat_media_bytes)}，{sysStatus.retention.media_ttl_hours}h 自删）</div>
                  {sysStatus.stats.oldest_msg_expires && <div>最早过期消息：{formatCountdown(sysStatus.stats.oldest_msg_expires)}</div>}
                  {sysStatus.stats.oldest_file_expires && <div>最早过期文件：{formatCountdown(sysStatus.stats.oldest_file_expires)}</div>}
                </div>
              </div>
            )}

            {settings && (
              <form onSubmit={saveSettings} className="rounded-2xl border p-5 space-y-4 text-xs" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
                <div className="text-sm font-semibold">服务器核心策略配置（保存后立即生效，重启自动保留）</div>
                <div className="grid sm:grid-cols-2 gap-3.5">
                  <div>
                    <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>服务器显示名称</label>
                    <input
                      className="pc-input"
                      value={settings.server_name}
                      onChange={(e) => setSettings({ ...settings, server_name: e.target.value })}
                      maxLength={32}
                    />
                  </div>
                  <div>
                    <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>新用户注册策略</label>
                    <select
                      className="pc-input"
                      value={settings.registration_mode}
                      onChange={(e) => setSettings({ ...settings, registration_mode: e.target.value as any })}
                    >
                      <option value="invite">仅邀请码注册（推荐，小圈子私有）</option>
                      <option value="open">允许公开注册（邀请码选填）</option>
                      <option value="closed">暂停新用户注册（仅限服主手动添加账号）</option>
                    </select>
                  </div>
                  <div>
                    <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>服务端聊天消息留存（小时）</label>
                    <input
                      type="number"
                      min={1}
                      max={720}
                      className="pc-input"
                      value={settings.msg_ttl_hours}
                      onChange={(e) => setSettings({ ...settings, msg_ttl_hours: Number(e.target.value) })}
                    />
                  </div>
                  <div>
                    <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>聊天图片/语音留存（小时）</label>
                    <input
                      type="number"
                      min={1}
                      max={720}
                      className="pc-input"
                      value={settings.media_ttl_hours}
                      onChange={(e) => setSettings({ ...settings, media_ttl_hours: Number(e.target.value) })}
                    />
                  </div>
                  <div>
                    <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>默认群文件留存（天）</label>
                    <input
                      type="number"
                      min={1}
                      max={365}
                      className="pc-input"
                      value={settings.group_file_ttl_days}
                      onChange={(e) => setSettings({ ...settings, group_file_ttl_days: Number(e.target.value) })}
                    />
                  </div>
                  <div>
                    <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>历史安装包保留数量（自动清理旧包）</label>
                    <input
                      type="number"
                      min={1}
                      max={20}
                      className="pc-input"
                      value={settings.keep_releases}
                      onChange={(e) => setSettings({ ...settings, keep_releases: Number(e.target.value) })}
                    />
                  </div>
                  <div>
                    <label className="block mb-1" style={{ color: 'var(--text-secondary)' }}>最大同时在线人数</label>
                    <input
                      type="number"
                      min={5}
                      max={2000}
                      className="pc-input"
                      value={settings.max_online_users}
                      onChange={(e) => setSettings({ ...settings, max_online_users: Number(e.target.value) })}
                    />
                  </div>
                </div>

                <div className="space-y-2.5 pt-2 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
                  <label className="flex items-center justify-between cursor-pointer">
                    <div>
                      <div className="font-medium">单端互斥登录（防止单账号重复登录）</div>
                      <div className="text-[11px]" style={{ color: 'var(--text-muted)' }}>开启后，同一账号在新设备登录会自动挤下线旧会话</div>
                    </div>
                    <input
                      type="checkbox"
                      checked={settings.single_session}
                      onChange={(e) => setSettings({ ...settings, single_session: e.target.checked })}
                    />
                  </label>
                  <label className="flex items-center justify-between cursor-pointer">
                    <div>
                      <div className="font-medium">允许聊天网页端访问</div>
                      <div className="text-[11px]" style={{ color: 'var(--text-muted)' }}>关闭后直接打开服务器地址返回 403，仅允许 PC 桌面客户端接入</div>
                    </div>
                    <input
                      type="checkbox"
                      checked={settings.enable_web_client}
                      onChange={(e) => setSettings({ ...settings, enable_web_client: e.target.checked })}
                    />
                  </label>
                  <label className="flex items-center justify-between cursor-pointer">
                    <div>
                      <div className="font-medium">启用独立机器人开放平台后台（/bot-console）</div>
                      <div className="text-[11px]" style={{ color: 'var(--text-muted)' }}>开启后群主与管理员可通过浏览器访问 /bot-console 管理机器人、搭建互动卡片与调试 API（不受聊天网页端关闭影响）</div>
                    </div>
                    <input
                      type="checkbox"
                      checked={settings.enable_bot_console !== false}
                      onChange={(e) => setSettings({ ...settings, enable_bot_console: e.target.checked })}
                    />
                  </label>
                </div>

                <div className="flex justify-end">
                  <button type="submit" className="btn-primary py-2 px-5 text-xs" disabled={savingSettings}>
                    {savingSettings ? '保存中…' : '保存服务器配置'}
                  </button>
                </div>
              </form>
            )}
          </div>
        )}

        {tab === 'accounts' && (
          <AccountAdminPanel
            currentUserId={user.id}
            isServerOwner={Boolean(user.is_server_owner)}
            onOwnerTransferred={() => {
              onRefreshMe();
              loadAll();
            }}
            onToast={onToast}
          />
        )}

        {tab === 'invites' && (
          <div className="rounded-2xl border p-5 space-y-4 text-xs" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
            <div className="flex items-center justify-between flex-wrap gap-2">
              <div>
                <div className="text-sm font-semibold">注册邀请码管理</div>
                <div className="text-[11px] mt-0.5" style={{ color: 'var(--text-secondary)' }}>
                  当前注册策略：<strong>{settings?.registration_mode === 'invite' ? '仅邀请码注册' : settings?.registration_mode === 'closed' ? '已暂停注册' : '公开注册（邀请码选填）'}</strong>
                  {settings?.registration_mode !== 'invite' && (
                    <button
                      type="button"
                      className="ml-2 border-0 bg-transparent cursor-pointer underline p-0 text-[11px]"
                      style={{ color: 'var(--brand)' }}
                      onClick={() => setTab('overview')}
                    >
                      去切换为仅邀请码注册
                    </button>
                  )}
                </div>
              </div>
            </div>

            <form onSubmit={createInvite} className="rounded-xl p-4 border space-y-2.5" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
              <div className="font-semibold">生成新邀请码</div>
              <div className="grid sm:grid-cols-3 gap-2">
                <input
                  className="pc-input py-1.5 text-xs"
                  placeholder="备注用途（可选，如：给朋友张三）"
                  value={invNote}
                  onChange={(e) => setInvNote(e.target.value)}
                  maxLength={60}
                />
                <label className="flex items-center gap-2 px-2.5 py-1 rounded-lg border" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
                  <span className="shrink-0" style={{ color: 'var(--text-secondary)' }}>可用次数</span>
                  <input
                    type="number"
                    min={1}
                    max={999}
                    className="w-full bg-transparent border-0 outline-none text-xs text-inherit"
                    value={invMaxUses}
                    onChange={(e) => setInvMaxUses(Number(e.target.value))}
                  />
                </label>
                <select className="pc-input py-1.5 text-xs" value={invExpiresDays} onChange={(e) => setInvExpiresDays(Number(e.target.value))}>
                  <option value={1}>有效期 1 天</option>
                  <option value={7}>有效期 7 天</option>
                  <option value={30}>有效期 30 天</option>
                  <option value={0}>永久有效</option>
                </select>
              </div>
              <div className="flex justify-end">
                <button type="submit" className="btn-primary py-1.5 px-4 text-xs inline-flex items-center gap-1">
                  <Plus size={13} />生成邀请码
                </button>
              </div>
            </form>

            <div className="space-y-2">
              {invites.length === 0 ? (
                <div className="text-center py-6" style={{ color: 'var(--text-muted)' }}>暂无邀请码，点击上方按钮生成一个吧</div>
              ) : (
                invites.map((inv) => {
                  const expired = Boolean(inv.expires_at && inv.expires_at <= nowSec);
                  const exhausted = inv.used_count >= inv.max_uses;
                  const inactive = expired || exhausted;
                  return (
                    <div
                      key={inv.code}
                      className="flex items-center justify-between gap-3 px-3.5 py-2.5 rounded-xl border flex-wrap"
                      style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)', opacity: inactive ? 0.65 : 1 }}
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-2 flex-wrap">
                          <code className="font-mono font-semibold text-sm" style={{ color: inactive ? 'var(--text-muted)' : 'var(--brand)' }}>{inv.code}</code>
                          {inv.note && <span className="text-xs">{inv.note}</span>}
                          <span
                            className="text-[10px] px-1.5 py-0.5 rounded"
                            style={{
                              background: inactive ? 'var(--bg-input)' : 'var(--brand-soft)',
                              color: inactive ? 'var(--text-muted)' : 'var(--brand)',
                            }}
                          >
                            {exhausted ? '已用完' : expired ? '已过期' : '有效'}
                          </span>
                        </div>
                        <div className="text-[10px] mt-0.5" style={{ color: 'var(--text-muted)' }}>
                          已用 {inv.used_count}/{inv.max_uses} · {inv.expires_at ? `过期时间 ${formatTime(inv.expires_at)}` : '永久有效'} · 创建于 {formatTime(inv.created_at)}
                        </div>
                      </div>
                      <div className="flex items-center gap-1.5 shrink-0">
                        <button
                          type="button"
                          className="btn-ghost py-1 px-2 text-[11px] inline-flex items-center gap-1"
                          onClick={() => copyTextToClipboard(inv.code).then((ok) => onToast(ok ? '已复制邀请码' : '复制失败'))}
                        >
                          <Copy size={11} />复制
                        </button>
                        <button
                          type="button"
                          className="btn-ghost py-1 px-2 text-[11px]"
                          style={{ color: 'var(--danger)' }}
                          onClick={() => deleteInvite(inv.code)}
                          title="作废并删除"
                        >
                          <Trash2 size={12} />
                        </button>
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </div>
        )}

        {tab === 'releases' && (
          <div className="rounded-2xl border p-5 space-y-4 text-xs" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
            <form onSubmit={publishRelease} className="rounded-xl p-4 border space-y-2.5" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
              <div className="font-semibold">上传新客户端安装包并实时推送全员</div>
              <div className="grid sm:grid-cols-2 gap-2">
                <input className="pc-input py-1.5 text-xs" placeholder="版本号，如 3.0.1" value={relVersion} onChange={(e) => setRelVersion(e.target.value)} required />
                <input className="pc-input py-1.5 text-xs" placeholder="更新标题，如：体验优化与问题修复" value={relTitle} onChange={(e) => setRelTitle(e.target.value)} />
              </div>
              <textarea
                className="pc-input py-2 text-xs min-h-[110px] resize-y"
                placeholder={'版本更新内容简介（支持 - 列表与 ## 小标题），例如：\n- 新增某某功能\n- 优化交互细节'}
                value={relNotes}
                onChange={(e) => setRelNotes(e.target.value)}
              />
              <div className="flex items-center justify-between gap-2 flex-wrap">
                <label className="btn-ghost py-1.5 px-3 text-xs cursor-pointer inline-flex items-center gap-1.5">
                  <Upload size={13} />
                  <span className="truncate max-w-[220px]">{relFile ? relFile.name : '选择 .exe / .msi 安装包'}</span>
                  <input
                    type="file"
                    accept=".exe,.msi"
                    className="hidden"
                    onChange={(e) => {
                      setRelFile(e.target.files?.[0] || null);
                      e.target.value = '';
                    }}
                  />
                </label>
                <label className="flex items-center gap-1.5 cursor-pointer text-[11px]" style={{ color: 'var(--text-secondary)' }}>
                  <input type="checkbox" checked={relMandatory} onChange={(e) => setRelMandatory(e.target.checked)} />
                  标记为强制更新
                </label>
                <button type="submit" className="btn-primary py-1.5 px-4 text-xs" disabled={publishing || !relFile}>
                  {publishing ? `上传推送中 ${publishPct}%…` : '上传并推送全员'}
                </button>
              </div>
              {publishing && (
                <div className="space-y-1">
                  <div className="flex items-center justify-between text-[10px]" style={{ color: 'var(--brand)' }}>
                    <span>{publishPct >= 99 ? '服务端正在计算 SHA-256 并广播推送…' : '正在上传安装包…'}</span>
                    <span className="font-mono">{publishPct}%</span>
                  </div>
                  <div className="h-1.5 rounded-full overflow-hidden" style={{ background: 'var(--bg-input)' }}>
                    <div className="h-full transition-all duration-150" style={{ width: `${publishPct}%`, background: 'var(--brand-solid)' }} />
                  </div>
                </div>
              )}
            </form>

            <div className="space-y-2">
              <div className="font-semibold" style={{ color: 'var(--text-secondary)' }}>
                已发布版本（保留最新 {settings?.keep_releases ?? 3} 个，旧包自动清理）
              </div>
              {releases.length === 0 ? (
                <div className="text-center py-6" style={{ color: 'var(--text-muted)' }}>暂未发布任何历史安装包</div>
              ) : (
                releases.map((rel) => (
                  <div key={rel.id} className="rounded-xl p-3.5 border space-y-1.5" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
                    <div className="flex items-center justify-between gap-2 flex-wrap">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="font-semibold">V{rel.version} · {rel.title}</span>
                        {rel.is_latest && <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}>最新</span>}
                        {rel.mandatory && <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'rgba(217,119,6,0.16)', color: 'var(--warn)' }}>强制</span>}
                      </div>
                      <div className="flex items-center gap-2 text-[10px]" style={{ color: 'var(--text-muted)' }}>
                        <span>{formatBytes(rel.size_bytes)} · {formatTime(rel.created_at)}</span>
                        <a href={chatService.buildAPIURL(rel.download_url)} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-0.5 no-underline" style={{ color: 'var(--brand)' }}>
                          <Download size={12} />下载
                        </a>
                        <button type="button" className="border-0 bg-transparent cursor-pointer p-0.5" style={{ color: 'var(--danger)' }} onClick={() => deleteRelease(rel)} title="删除该版本">
                          <Trash2 size={12} />
                        </button>
                      </div>
                    </div>
                    <div className="pt-0.5">{renderReleaseNotes(rel.notes)}</div>
                  </div>
                ))
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  );
};

const StatBox: React.FC<{ label: string; value: string; sub?: string }> = ({ label, value, sub }) => (
  <div className="rounded-xl p-3" style={{ background: 'var(--bg-panel)' }}>
    <div className="text-[11px]" style={{ color: 'var(--text-muted)' }}>{label}</div>
    <div className="text-base font-semibold mt-0.5">{value}</div>
    {sub && <div className="text-[10px] mt-0.5" style={{ color: 'var(--text-secondary)' }}>{sub}</div>}
  </div>
);
