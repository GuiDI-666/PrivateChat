import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Activity,
  Award,
  Bot,
  Copy,
  Database,
  KeyRound,
  LayoutTemplate,
  LogOut,
  Moon,
  Plus,
  RefreshCw,
  Settings2,
  Sun,
  Terminal,
} from 'lucide-react';
import { botConsoleService } from '../../services';
import type { BotConsoleOverview, BotConsoleSessionInfo, GroupMember } from '../../types';
import { copyTextToClipboard } from '../../utils';
import { Avatar } from '../Avatar';
import { BotEditorModal } from '../group-drawer/BotEditorModal';
import { Modal } from '../Modal';
import { ApiExplorerPanel } from './ApiExplorerPanel';
import { BotConsoleKeyLogin } from './BotConsoleKeyLogin';
import { BotKVPanel } from './BotKVPanel';
import { BotOverviewPanel } from './BotOverviewPanel';
import { CardBuilderPanel } from './CardBuilderPanel';
import { GroupPointsLedgerPanel } from './GroupPointsLedgerPanel';
import { WebhookLogsPanel } from './WebhookLogsPanel';

type ConsoleTab = 'overview' | 'card-builder' | 'api-explorer' | 'webhooks' | 'kv' | 'points';

const TABS: { id: ConsoleTab; label: string; icon: React.ComponentType<{ size?: number }> }[] = [
  { id: 'overview', label: '总览与配置', icon: Settings2 },
  { id: 'card-builder', label: '互动卡片搭建器', icon: LayoutTemplate },
  { id: 'api-explorer', label: 'API 调试台', icon: Terminal },
  { id: 'webhooks', label: 'Webhook 日志', icon: Activity },
  { id: 'kv', label: 'KV 状态存储', icon: Database },
  { id: 'points', label: '群积分台账', icon: Award },
];

const SCOPE_BADGE: Record<BotConsoleSessionInfo['scope'], { label: string; bg: string; color: string }> = {
  server: { label: '服务器管理密钥', bg: 'rgba(124,58,237,0.12)', color: '#7c3aed' },
  admin: { label: '群管理密钥', bg: 'var(--brand-soft)', color: 'var(--brand)' },
  bot: { label: '单机器人密钥', bg: 'rgba(37,99,235,0.12)', color: '#2563eb' },
};

export const BotConsoleApp: React.FC = () => {
  const [session, setSession] = useState<BotConsoleSessionInfo | null>(null);
  const [checkingAuth, setCheckingAuth] = useState(true);
  const [dark, setDark] = useState(() => localStorage.getItem('pc_theme') === 'dark');
  const [overview, setOverview] = useState<BotConsoleOverview | null>(null);
  const [loadingOverview, setLoadingOverview] = useState(false);

  const [selectedGroupId, setSelectedGroupId] = useState<number>(0);
  const [selectedBotId, setSelectedBotId] = useState<number>(0);
  const [groupMembers, setGroupMembers] = useState<GroupMember[]>([]);
  const [activeTab, setActiveTab] = useState<ConsoleTab>('overview');
  const [createForGroupId, setCreateForGroupId] = useState<number | null>(null);
  const [revealedCreds, setRevealedCreds] = useState<{
    title: string;
    token?: string;
    secret?: string;
  } | null>(null);
  const [toast, setToast] = useState('');

  const showToast = useCallback((msg: string) => {
    setToast(msg);
  }, []);

  useEffect(() => {
    if (!toast) return;
    const t = window.setTimeout(() => setToast(''), 3200);
    return () => window.clearTimeout(t);
  }, [toast]);

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
    localStorage.setItem('pc_theme', dark ? 'dark' : 'light');
  }, [dark]);

  const loadOverview = useCallback(async () => {
    setLoadingOverview(true);
    try {
      const ov = await botConsoleService.getOverview();
      setOverview(ov);
      if (ov.session) setSession(ov.session);
      const groups = ov.managed_groups || [];
      if (groups.length > 0) {
        setSelectedGroupId((prevGid) => {
          const validGroup = groups.find((g) => g.id === prevGid) || groups[0];
          setSelectedBotId((prevBid) => {
            if (validGroup.bots.some((b) => b.id === prevBid)) return prevBid;
            const ext = validGroup.bots.find((b) => !b.is_builtin);
            return (ext || validGroup.bots[0])?.id || 0;
          });
          return validGroup.id;
        });
      } else {
        setSelectedGroupId(0);
        setSelectedBotId(0);
      }
    } catch (err: any) {
      showToast(err.message || '加载机器人控制台数据失败');
    } finally {
      setLoadingOverview(false);
    }
  }, [showToast]);

  useEffect(() => {
    botConsoleService.setUnauthorizedHandler(() => {
      setSession(null);
      setOverview(null);
    });
    const tok = botConsoleService.getConsoleToken();
    if (!tok) {
      setCheckingAuth(false);
      return;
    }
    botConsoleService
      .getOverview()
      .then((ov) => {
        setOverview(ov);
        setSession(ov.session);
        const groups = ov.managed_groups || [];
        if (groups.length > 0) {
          const g0 = groups[0];
          setSelectedGroupId(g0.id);
          const ext = g0.bots.find((b) => !b.is_builtin);
          setSelectedBotId((ext || g0.bots[0])?.id || 0);
        }
      })
      .catch(() => {
        botConsoleService.clearConsoleToken();
        setSession(null);
      })
      .finally(() => setCheckingAuth(false));
  }, []);

  useEffect(() => {
    if (!session || !selectedGroupId) {
      setGroupMembers([]);
      return;
    }
    botConsoleService
      .listMembers(selectedGroupId)
      .then((res) => setGroupMembers(res.members || []))
      .catch(() => setGroupMembers([]));
  }, [session, selectedGroupId]);

  const currentGroup = useMemo(
    () => (overview?.managed_groups || []).find((g) => g.id === selectedGroupId) || null,
    [overview, selectedGroupId],
  );
  const currentBot = useMemo(
    () => currentGroup?.bots.find((b) => b.id === selectedBotId) || currentGroup?.bots[0] || null,
    [currentGroup, selectedBotId],
  );

  const canManageGroupBots = session?.scope === 'server' || session?.scope === 'admin';
  const scopeMeta = session ? SCOPE_BADGE[session.scope] || SCOPE_BADGE.admin : SCOPE_BADGE.admin;

  const handleLogout = async () => {
    await botConsoleService.logout();
    setSession(null);
    setOverview(null);
  };

  if (checkingAuth) {
    return (
      <div className="h-screen w-screen flex items-center justify-center text-sm" style={{ background: 'var(--bg-rail)', color: 'var(--text-secondary)' }}>
        正在验证控制台密钥会话…
      </div>
    );
  }

  if (!session) {
    return (
      <BotConsoleKeyLogin
        dark={dark}
        onToggleDark={() => setDark((d) => !d)}
        onAuthenticated={(sess) => {
          setSession(sess);
          loadOverview();
        }}
      />
    );
  }

  return (
    <div className="h-screen w-screen flex flex-col overflow-hidden" style={{ background: 'var(--bg-rail)', color: 'var(--text-primary)' }}>
      {/* Top Bar */}
      <header
        className="h-14 shrink-0 border-b px-4 flex items-center justify-between gap-3"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="flex items-center gap-3 min-w-0">
          <img src="/bot-console/logo.svg" alt="PrivateChat" className="w-8 h-8 rounded-lg shrink-0 block" />
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h1 className="text-sm font-bold m-0 truncate">PrivateChat 机器人管理后台</h1>
              <span className="text-[10px] font-mono px-1.5 py-0.5 rounded hidden sm:inline-block" style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}>
                Open API v1
              </span>
            </div>
            <div className="text-[11px] truncate" style={{ color: 'var(--text-muted)' }}>
              {overview?.server_name || 'PrivateChat'}{overview?.version ? ` · V${overview.version}` : ''} · 密钥鉴权隔离控制台
            </div>
          </div>
        </div>

        {/* Summary Counters */}
        {overview && (
          <div className="hidden lg:flex items-center gap-2 text-xs">
            <span className="px-2.5 py-1 rounded-lg border" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
              群聊 <strong>{overview.summary.group_count}</strong>
            </span>
            <span className="px-2.5 py-1 rounded-lg border" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
              外部 Bot <strong>{overview.summary.external_bots}</strong>
            </span>
            <span className="px-2.5 py-1 rounded-lg border" style={{ background: 'rgba(22,163,74,0.08)', borderColor: 'rgba(22,163,74,0.22)', color: '#16a34a' }}>
              WS 在线 <strong>{overview.summary.ws_online_bots}</strong>
            </span>
          </div>
        )}

        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            className="btn-ghost p-2"
            title="刷新全部状态"
            aria-label="刷新全部状态"
            disabled={loadingOverview}
            onClick={loadOverview}
          >
            <RefreshCw size={15} className={loadingOverview ? 'animate-spin' : undefined} />
          </button>
          <button
            type="button"
            className="btn-ghost p-2"
            title={dark ? '切换到浅色模式' : '切换到深色模式'}
            aria-label="切换深浅主题"
            onClick={() => setDark((d) => !d)}
          >
            {dark ? <Sun size={15} /> : <Moon size={15} />}
          </button>
          <div className="flex items-center gap-2 pl-2 border-l" style={{ borderColor: 'var(--border-subtle)' }}>
            <span
              className="hidden sm:inline-flex items-center gap-1 text-[11px] font-medium px-2 py-1 rounded-lg"
              style={{ background: scopeMeta.bg, color: scopeMeta.color }}
              title={session.label}
            >
              <KeyRound size={12} />
              <span className="max-w-[140px] truncate">{session.label || scopeMeta.label}</span>
            </span>
            <button
              type="button"
              className="btn-ghost text-xs py-1 px-2 inline-flex items-center gap-1"
              onClick={handleLogout}
              title="注销密钥会话"
            >
              <LogOut size={13} />
              <span className="hidden sm:inline">退出</span>
            </button>
          </div>
        </div>
      </header>

      {/* Main Split Body */}
      <div className="flex-1 min-h-0 flex overflow-hidden">
        {/* Left Navigation Sidebar */}
        <aside
          aria-label="可管理的群聊与机器人列表"
          className="w-64 shrink-0 border-r overflow-y-auto scroller p-3 space-y-3 hidden md:block"
          style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
        >
          {!overview || overview.managed_groups.length === 0 ? (
            <div className="text-xs p-3 rounded-xl border text-center" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)', color: 'var(--text-muted)' }}>
              当前密钥下暂无可管理的群聊。
            </div>
          ) : (
            overview.managed_groups.map((g) => (
              <div key={g.id} className="space-y-1.5">
                <div className="flex items-center justify-between gap-1 px-1.5">
                  <div className="min-w-0">
                    <div className="text-xs font-bold truncate">{g.name}</div>
                    <div className="text-[10px] font-mono" style={{ color: 'var(--text-muted)' }}>
                      群号 {g.group_no} · {g.member_count} 人
                    </div>
                  </div>
                  {canManageGroupBots && (
                    <button
                      type="button"
                      className="btn-ghost p-1 shrink-0"
                      title={`在「${g.name}」新建外部机器人`}
                      aria-label={`在 ${g.name} 新建机器人`}
                      onClick={() => setCreateForGroupId(g.id)}
                    >
                      <Plus size={13} />
                    </button>
                  )}
                </div>

                <div className="space-y-1">
                  {g.bots.map((b) => {
                    const active = g.id === selectedGroupId && b.id === currentBot?.id;
                    return (
                      <button
                        key={b.id}
                        type="button"
                        onClick={() => {
                          setSelectedGroupId(g.id);
                          setSelectedBotId(b.id);
                        }}
                        className="w-full text-left px-2.5 py-2 rounded-xl border transition cursor-pointer flex items-center gap-2"
                        style={{
                          background: active ? 'var(--brand-soft)' : 'transparent',
                          borderColor: active ? 'var(--brand)' : 'transparent',
                        }}
                      >
                        <Avatar name={b.name} url={b.avatar_url} size={28} seed={b.id + 400} />
                        <div className="min-w-0 flex-1">
                          <div className="text-xs font-medium truncate flex items-center gap-1">
                            <span className="truncate">{b.name}</span>
                            {!b.enabled && (
                              <span className="text-[9px] px-1 rounded" style={{ background: 'rgba(220,38,38,0.12)', color: 'var(--danger)' }}>停</span>
                            )}
                          </div>
                          <div className="text-[10px] flex items-center gap-1.5" style={{ color: 'var(--text-muted)' }}>
                            {b.is_builtin ? (
                              <span>内置</span>
                            ) : (b.ws_online || 0) > 0 ? (
                              <span style={{ color: '#16a34a' }}>● WS 在线</span>
                            ) : b.webhook_url ? (
                              <span>Webhook</span>
                            ) : (
                              <span>离线</span>
                            )}
                          </div>
                        </div>
                      </button>
                    );
                  })}
                </div>
              </div>
            ))
          )}
        </aside>

        {/* Right Workspace */}
        <main className="flex-1 min-w-0 flex flex-col overflow-hidden">
          {!currentGroup || !currentBot ? (
            <div className="flex-1 flex flex-col items-center justify-center p-8 text-center space-y-2">
              <Bot size={40} style={{ color: 'var(--brand)' }} />
              <div className="text-base font-bold">当前密钥暂无可管理的群机器人</div>
              <div className="text-xs max-w-md" style={{ color: 'var(--text-secondary)' }}>
                请先在客户端建群，或使用具备管理权限的密钥重新登录。
              </div>
            </div>
          ) : (
            <>
              {/* Compact mobile/tablet group & bot selector */}
              {overview && overview.managed_groups.length > 0 && (
                <div
                  className="md:hidden shrink-0 border-b px-3 py-2 flex items-center gap-2"
                  style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
                >
                  <select
                    aria-label="选择群聊"
                    className="pc-input text-xs py-1 flex-1"
                    value={String(currentGroup.id)}
                    onChange={(e) => {
                      const gid = Number(e.target.value);
                      setSelectedGroupId(gid);
                      const grp = overview.managed_groups.find((g) => g.id === gid);
                      const firstBot = grp?.bots.find((b) => !b.is_builtin) || grp?.bots[0];
                      setSelectedBotId(firstBot?.id || 0);
                    }}
                  >
                    {overview.managed_groups.map((g) => (
                      <option key={g.id} value={String(g.id)}>{g.name}</option>
                    ))}
                  </select>
                  <select
                    aria-label="选择机器人"
                    className="pc-input text-xs py-1 flex-1"
                    value={String(currentBot.id)}
                    onChange={(e) => setSelectedBotId(Number(e.target.value))}
                  >
                    {currentGroup.bots.map((b) => (
                      <option key={b.id} value={String(b.id)}>{b.name}</option>
                    ))}
                  </select>
                  {canManageGroupBots && (
                    <button
                      type="button"
                      className="btn-ghost p-1.5 shrink-0"
                      aria-label="新建机器人"
                      onClick={() => setCreateForGroupId(currentGroup.id)}
                    >
                      <Plus size={14} />
                    </button>
                  )}
                </div>
              )}

              {/* Single-row Accessible Tab Navigation */}
              <div
                className="shrink-0 border-b px-4 flex items-center gap-1 overflow-x-auto scroller"
                role="tablist"
                aria-label="机器人控制台功能导航"
                style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
              >
                {TABS.map((t) => {
                  const Icon = t.icon;
                  const selected = activeTab === t.id;
                  return (
                    <button
                      key={t.id}
                      type="button"
                      role="tab"
                      id={`bc-tab-${t.id}`}
                      aria-selected={selected}
                      onClick={() => setActiveTab(t.id)}
                      className="relative shrink-0 px-3.5 py-3 text-xs font-medium border-0 bg-transparent cursor-pointer inline-flex items-center gap-1.5 transition"
                      style={{ color: selected ? 'var(--brand)' : 'var(--text-secondary)' }}
                    >
                      <Icon size={14} />
                      <span>{t.label}</span>
                      {selected && (
                        <span
                          aria-hidden="true"
                          className="absolute left-2 right-2 bottom-0"
                          style={{ borderBottom: '2.5px solid var(--brand)' }}
                        />
                      )}
                    </button>
                  );
                })}
              </div>

              {/* Active Panel */}
              <div
                role="tabpanel"
                aria-labelledby={`bc-tab-${activeTab}`}
                className="flex-1 overflow-y-auto scroller p-4 lg:p-6"
              >
                <div className="max-w-6xl mx-auto">
                  {activeTab === 'overview' && (
                    <BotOverviewPanel
                      groupId={currentGroup.id}
                      groupName={currentGroup.name}
                      bot={currentBot}
                      sessionScope={session.scope}
                      allowExternalHook={Boolean(overview?.allow_external_hook)}
                      onUpdated={loadOverview}
                      onDeleted={loadOverview}
                      onRevealCreds={(creds) => {
                        if (creds.token) botConsoleService.setSessionBotToken(creds.botId, creds.token);
                        setRevealedCreds({ title: creds.title, token: creds.token, secret: creds.secret });
                      }}
                      onToast={showToast}
                    />
                  )}
                  {activeTab === 'card-builder' && (
                    <CardBuilderPanel
                      groupId={currentGroup.id}
                      groupName={currentGroup.name}
                      groupMembers={groupMembers}
                      bot={currentBot}
                      onToast={showToast}
                    />
                  )}
                  {activeTab === 'api-explorer' && (
                    <ApiExplorerPanel bot={currentBot} onToast={showToast} />
                  )}
                  {activeTab === 'webhooks' && (
                    <WebhookLogsPanel groupId={currentGroup.id} bot={currentBot} onToast={showToast} />
                  )}
                  {activeTab === 'kv' && (
                    <BotKVPanel groupId={currentGroup.id} bot={currentBot} onToast={showToast} />
                  )}
                  {activeTab === 'points' && (
                    <GroupPointsLedgerPanel groupId={currentGroup.id} groupName={currentGroup.name} onToast={showToast} />
                  )}
                </div>
              </div>
            </>
          )}
        </main>
      </div>

      {/* Create New External Bot Modal (Admin / Server Key only) */}
      {createForGroupId !== null && canManageGroupBots && (
        <BotEditorModal
          open={true}
          groupId={createForGroupId}
          editing={null}
          useConsoleAuth={true}
          onClose={() => setCreateForGroupId(null)}
          onSaved={(creds) => {
            loadOverview();
            if (creds) {
              if (creds.botId && creds.token) {
                botConsoleService.setSessionBotToken(creds.botId, creds.token);
              }
              setRevealedCreds({
                title: `${creds.name} · 机器人凭证（请妥善保存）`,
                token: creds.token,
                secret: creds.secret,
              });
            }
          }}
          onToast={showToast}
        />
      )}

      {/* One-time Credentials Reveal Modal */}
      <Modal
        open={Boolean(revealedCreds)}
        onClose={() => setRevealedCreds(null)}
        title={revealedCreds?.title || '机器人凭证'}
      >
        {revealedCreds && (
          <div className="space-y-3 text-xs">
            {revealedCreds.token && (
              <div className="rounded-xl p-3 border space-y-1.5" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
                <div className="flex items-center justify-between">
                  <span className="font-semibold">API Bearer Token（仅展示一次，已自动填入本页 API 调试台）</span>
                  <button
                    type="button"
                    className="btn-ghost text-[11px] py-0.5 px-2 inline-flex items-center gap-1"
                    onClick={async () => {
                      if (await copyTextToClipboard(revealedCreds.token!)) showToast('已复制 API Token');
                    }}
                  >
                    <Copy size={11} />复制
                  </button>
                </div>
                <div className="font-mono break-all select-all" style={{ color: 'var(--brand)' }}>
                  {revealedCreds.token}
                </div>
              </div>
            )}
            {revealedCreds.secret && (
              <div className="rounded-xl p-3 border space-y-1.5" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
                <div className="flex items-center justify-between">
                  <span className="font-semibold">Webhook HMAC-SHA256 Secret</span>
                  <button
                    type="button"
                    className="btn-ghost text-[11px] py-0.5 px-2 inline-flex items-center gap-1"
                    onClick={async () => {
                      if (await copyTextToClipboard(revealedCreds.secret!)) showToast('已复制 Webhook Secret');
                    }}
                  >
                    <Copy size={11} />复制
                  </button>
                </div>
                <div className="font-mono break-all select-all" style={{ color: 'var(--text-secondary)' }}>
                  {revealedCreds.secret}
                </div>
              </div>
            )}
            <div className="flex justify-end">
              <button type="button" className="btn-primary text-xs py-1.5 px-4" onClick={() => setRevealedCreds(null)}>
                我已保存
              </button>
            </div>
          </div>
        )}
      </Modal>

      {/* Accessible Live Toast */}
      {toast && (
        <div
          role="status"
          aria-live="polite"
          className="fixed bottom-5 left-1/2 -translate-x-1/2 z-50 px-4 py-2 rounded-xl shadow-lg text-xs font-medium"
          style={{ background: 'var(--text-primary)', color: 'var(--bg-elevated)' }}
        >
          {toast}
        </div>
      )}
    </div>
  );
};
