import React, { useEffect, useRef, useState } from 'react';
import {
  Activity,
  Bot,
  CheckCircle2,
  Copy,
  Edit3,
  KeyRound,
  LayoutTemplate,
  Plus,
  Send,
  Trash2,
  Wifi,
  XCircle,
} from 'lucide-react';
import { botConsoleService, chatService, groupService } from '../../services';
import type { BotCommandDef, BotDeliveryLog, Group, GroupBot } from '../../types';
import { copyTextToClipboard, formatTime, safeParseJSON } from '../../utils';
import { Avatar } from '../Avatar';
import { useDialogs } from '../Dialogs';
import { Modal } from '../Modal';
import { BOT_PERMISSION_GROUPS, BotEditorModal } from './BotEditorModal';
import { GroupLLMBotsSection } from './GroupLLMBotsSection';

const PERM_LABEL_MAP: Record<string, string> = Object.fromEntries(
  BOT_PERMISSION_GROUPS.flatMap((g) => g.items.map((it) => [it.key, it.label])),
);

export const GroupBotsTab: React.FC<{
  group: Group;
  isAdmin: boolean;
  isOwner?: boolean;
  botsVersion?: number;
  onToast: (m: string) => void;
  onSendBotTest?: (cmd: string) => void;
}> = ({ group, isAdmin, isOwner = false, botsVersion = 0, onToast, onSendBotTest }) => {
  const [bots, setBots] = useState<GroupBot[]>([]);
  const [editorOpen, setEditorOpen] = useState(false);
  const [editingBot, setEditingBot] = useState<GroupBot | null>(null);
  const [revealedCreds, setRevealedCreds] = useState<{ title: string; token?: string; tokenLabel?: string; secret?: string } | null>(null);
  const [logsBot, setLogsBot] = useState<GroupBot | null>(null);
  const [deliveries, setDeliveries] = useState<BotDeliveryLog[]>([]);
  const [loadingLogs, setLoadingLogs] = useState(false);
  const [busyBotId, setBusyBotId] = useState<number | null>(null);
  const loadSeqRef = useRef(0);
  const dialogs = useDialogs();

  const load = () => {
    const seq = ++loadSeqRef.current;
    groupService
      .listBots(group.id)
      .then((d) => {
        if (loadSeqRef.current === seq) setBots(d.bots || []);
      })
      .catch(() => {});
  };

  useEffect(() => {
    load();
  }, [group.id, botsVersion]);

  const rotateToken = async (b: GroupBot) => {
    const ok = await dialogs.confirm({
      title: '重置机器人 Token',
      message: `确定重置「${b.name}」的 API Token？旧 Token 将立即失效并断开当前 WS 连接。`,
      confirmText: '确认重置',
      danger: true,
    });
    if (!ok) return;
    try {
      const res = await groupService.rotateBotToken(group.id, b.id);
      setRevealedCreds({ title: `${b.name} · 新 API Token（仅显示一次）`, token: res.token });
      onToast('Token 已重置');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const toggle = async (b: GroupBot) => {
    try {
      await groupService.updateBot(group.id, b.id, { enabled: !b.enabled });
      load();
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const remove = async (b: GroupBot) => {
    const ok = await dialogs.confirm({
      title: '删除群机器人',
      message: `确定永久删除机器人「${b.name}」？关联的 KV 数据与派发日志将一并清除。`,
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await groupService.deleteBot(group.id, b.id);
      load();
      onToast('机器人已删除');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const testWebhook = async (b: GroupBot) => {
    setBusyBotId(b.id);
    try {
      const res = await groupService.testBotWebhook(group.id, b.id);
      const d = res.delivery;
      if (d.success) {
        onToast(`Webhook 连通正常（HTTP ${d.status_code} · ${d.latency_ms}ms）`);
      } else {
        onToast(`Webhook 测试失败：${d.error_msg || `HTTP ${d.status_code}`}`);
      }
    } catch (err: any) {
      onToast(err.message || '测试失败');
    } finally {
      setBusyBotId(null);
    }
  };

  const sendTestCard = async (b: GroupBot) => {
    setBusyBotId(b.id);
    try {
      await groupService.sendBotTestCard(group.id, b.id);
      onToast(`已以「${b.name}」身份发送群管互动测试卡片`);
    } catch (err: any) {
      onToast(err.message || '发送失败');
    } finally {
      setBusyBotId(null);
    }
  };

  const generateConsoleKey = async () => {
    const ok = await dialogs.confirm({
      title: '生成 / 重置后台管理密钥',
      message: '将生成新的 /bot-console 管理密钥（pcck_adm_...），旧管理密钥及已登录的控制台会话将立即失效。是否继续？',
      confirmText: '生成密钥',
    });
    if (!ok) return;
    try {
      const res = await botConsoleService.rotateMyAdminKey();
      setRevealedCreds({
        title: '机器人 Web 管理后台 · 专属管理密钥（仅展示一次）',
        token: res.key,
        tokenLabel: '管理后台访问密钥（用于 /bot-console 密钥登录页）：',
      });
      onToast('已生成新的后台管理密钥，可直接用于 /bot-console 登录');
    } catch (err: any) {
      onToast(err.message || '生成密钥失败');
    }
  };

  const openDeliveries = async (b: GroupBot) => {
    setLogsBot(b);
    setDeliveries([]);
    setLoadingLogs(true);
    try {
      const res = await groupService.listBotDeliveries(group.id, b.id);
      setDeliveries(res.deliveries || []);
    } catch (err: any) {
      onToast(err.message || '获取派发日志失败');
    } finally {
      setLoadingLogs(false);
    }
  };

  return (
    <div className="space-y-3.5 text-xs">
      {/* Group Owner LLM Chat Bots entry (also pinned at top of Group Settings tab) */}
      <GroupLLMBotsSection group={group} isOwner={isOwner} onToast={onToast} />

      {/* Built-in helper quick commands */}
      <div className="rounded-xl p-3 border space-y-2" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
        <div className="font-semibold flex items-center gap-1.5">
          <Bot size={14} style={{ color: 'var(--brand)' }} />
          <span>内置指令与快捷测试</span>
        </div>
        <div className="text-[11px]" style={{ color: 'var(--text-muted)' }}>
          群签到、群投票、群抽奖、群模块请使用顶部对应入口；机器人聚焦群管理、自动化回调与互动卡片：
        </div>
        <div className="flex flex-wrap gap-1.5">
          {['/help', '/ping', '/roll 1d100', '/choose 火锅 | 烧烤', '/remind list', '@群小助手 /whoami'].map((cmd) => (
            <button key={cmd} type="button" className="btn-ghost py-1 px-2 text-[11px] font-mono" onClick={() => onSendBotTest?.(cmd)}>
              {cmd.split(' ').slice(0, 2).join(' ')}
            </button>
          ))}
        </div>
      </div>

      {/* One-time Token / Secret banner */}
      {revealedCreds && (
        <div className="rounded-xl p-3 border space-y-2" style={{ background: 'var(--brand-soft)', borderColor: 'var(--brand)' }}>
          <div className="font-semibold">{revealedCreds.title}</div>
          {revealedCreds.token && (
            <div className="space-y-1">
              <div className="text-[10px]" style={{ color: 'var(--text-secondary)' }}>
                {revealedCreds.tokenLabel || 'Bearer Token（API 与 /ws/bot 鉴权凭证）：'}
              </div>
              <code className="block text-[11px] break-all p-1.5 rounded bg-black/10 font-mono">{revealedCreds.token}</code>
              <button
                type="button"
                className="btn-primary py-1 px-2 text-[11px] inline-flex items-center gap-1"
                onClick={() => copyTextToClipboard(revealedCreds.token!).then((ok) => onToast(ok ? '已复制密钥' : '复制失败'))}
              >
                <Copy size={11} />复制密钥
              </button>
            </div>
          )}
          {revealedCreds.secret && (
            <div className="space-y-1 pt-1 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
              <div className="text-[10px]" style={{ color: 'var(--text-secondary)' }}>Webhook Secret（HMAC-SHA256 验签密钥）：</div>
              <code className="block text-[11px] break-all p-1.5 rounded bg-black/10 font-mono">{revealedCreds.secret}</code>
              <button
                type="button"
                className="btn-ghost py-1 px-2 text-[11px] inline-flex items-center gap-1"
                onClick={() => copyTextToClipboard(revealedCreds.secret!).then((ok) => onToast(ok ? '已复制签名密钥' : '复制失败'))}
              >
                <Copy size={11} />复制 Secret
              </button>
            </div>
          )}
          <div className="flex justify-end">
            <button type="button" className="btn-ghost py-0.5 px-2 text-[11px]" onClick={() => setRevealedCreds(null)}>
              我已保存，关闭
            </button>
          </div>
        </div>
      )}

      {/* Header + Add external bot button */}
      <div className="flex items-center justify-between gap-2">
        <span className="font-semibold" style={{ color: 'var(--text-secondary)' }}>
          本群机器人（{bots.length}）
        </span>
        {isAdmin && (
          <button
            type="button"
            className="btn-primary py-1 px-2.5 text-[11px] inline-flex items-center gap-1"
            onClick={() => {
              setEditingBot(null);
              setEditorOpen(true);
            }}
          >
            <Plus size={12} />添加外部 Bot
          </button>
        )}
      </div>

      {/* Bot list */}
      <div className="space-y-2.5">
        {bots.map((b) => {
          const perms = safeParseJSON<string[]>(b.permissions_json) || [];
          const cmds = safeParseJSON<BotCommandDef[]>(b.commands_json) || [];
          const wsOnline = b.ws_online || 0;
          return (
            <div key={b.id} className="rounded-xl p-3 border space-y-2" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
              <div className="flex items-start justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0">
                  <Avatar name={b.name} url={b.avatar_url} size={32} seed={`bot-${b.id}`} isBot />
                  <div className="min-w-0">
                    <div className="font-medium truncate flex items-center gap-1.5 flex-wrap">
                      <span>{b.name}</span>
                      {b.is_builtin && (
                        <span className="text-[10px] px-1 rounded" style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}>
                          内置
                        </span>
                      )}
                      {!b.is_builtin && wsOnline > 0 && (
                        <span className="inline-flex items-center gap-0.5 text-[10px] px-1.5 rounded-full" style={{ background: 'rgba(22,163,74,0.14)', color: '#16a34a' }}>
                          <Wifi size={9} />WS 在线 ({wsOnline})
                        </span>
                      )}
                      {!b.enabled && (
                        <span className="text-[10px] px-1 rounded" style={{ background: 'var(--bg-input)', color: 'var(--text-muted)' }}>
                          已停用
                        </span>
                      )}
                    </div>
                    <div className="text-[10px]" style={{ color: 'var(--text-muted)' }}>
                      触发: {b.trigger_mode} · 限流: {b.rate_limit_per_min ?? 20}/分
                    </div>
                  </div>
                </div>
                {isAdmin && (
                  <div className="flex items-center gap-1 shrink-0">
                    <input type="checkbox" checked={b.enabled} onChange={() => toggle(b)} title="启停机器人" />
                    <button
                      type="button"
                      className="p-1 border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10 rounded"
                      style={{ color: 'var(--text-secondary)' }}
                      title="编辑配置"
                      onClick={() => {
                        setEditingBot(b);
                        setEditorOpen(true);
                      }}
                    >
                      <Edit3 size={13} />
                    </button>
                    {!b.is_builtin && (
                      <>
                        <button
                          type="button"
                          className="p-1 border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10 rounded"
                          style={{ color: 'var(--brand)' }}
                          title="重置 Token"
                          onClick={() => rotateToken(b)}
                        >
                          <KeyRound size={13} />
                        </button>
                        <button
                          type="button"
                          className="p-1 border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10 rounded"
                          style={{ color: 'var(--danger)' }}
                          title="删除机器人"
                          onClick={() => remove(b)}
                        >
                          <Trash2 size={13} />
                        </button>
                      </>
                    )}
                  </div>
                )}
              </div>

              {b.description && (
                <div className="text-[11px] leading-snug" style={{ color: 'var(--text-secondary)' }}>
                  {b.description}
                </div>
              )}

              {!b.is_builtin && perms.length > 0 && (
                <div className="flex flex-wrap gap-1">
                  {perms.slice(0, 6).map((p) => (
                    <span key={p} className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'var(--bg-panel)', color: 'var(--text-secondary)' }}>
                      {PERM_LABEL_MAP[p] || p}
                    </span>
                  ))}
                  {perms.length > 6 && (
                    <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'var(--bg-panel)', color: 'var(--text-muted)' }}>
                      +{perms.length - 6} 项权限
                    </span>
                  )}
                </div>
              )}

              {cmds.length > 0 && (
                <div className="flex flex-wrap gap-1">
                  {cmds.map((c) => (
                    <button
                      key={c.command}
                      type="button"
                      className="btn-ghost py-0.5 px-1.5 text-[10px] font-mono"
                      title={c.description}
                      onClick={() => onSendBotTest?.(c.command)}
                    >
                      {c.command}
                    </button>
                  ))}
                </div>
              )}

              {b.webhook_url && (
                <div className="text-[10px] font-mono break-all" style={{ color: 'var(--text-muted)' }}>
                  Webhook: {b.webhook_url}
                </div>
              )}

              {isAdmin && (
                <div className="flex flex-wrap gap-1.5 pt-1 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
                  <button
                    type="button"
                    disabled={busyBotId === b.id}
                    className="btn-ghost py-0.5 px-2 text-[10px] inline-flex items-center gap-1"
                    onClick={() => sendTestCard(b)}
                  >
                    <LayoutTemplate size={10} />发互动卡片
                  </button>
                  {!b.is_builtin && b.webhook_url && (
                    <button
                      type="button"
                      disabled={busyBotId === b.id}
                      className="btn-ghost py-0.5 px-2 text-[10px] inline-flex items-center gap-1"
                      onClick={() => testWebhook(b)}
                    >
                      <Send size={10} />测 Webhook
                    </button>
                  )}
                  {!b.is_builtin && (
                    <button
                      type="button"
                      className="btn-ghost py-0.5 px-2 text-[10px] inline-flex items-center gap-1"
                      onClick={() => openDeliveries(b)}
                    >
                      <Activity size={10} />派发日志
                    </button>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>

      {/* Developer Quick API Reference */}
      {isAdmin && (
        <div className="rounded-xl p-3 border space-y-2 text-[10px]" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)', color: 'var(--text-muted)' }}>
          <div className="font-semibold text-[11px]" style={{ color: 'var(--text-primary)' }}>
            Bot Open API v1 开放平台（纯密钥登录）
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button"
              className="btn-ghost text-[10.5px] py-1 px-2 inline-flex items-center gap-1 whitespace-nowrap"
              style={{ color: 'var(--brand)' }}
              onClick={generateConsoleKey}
            >
              <KeyRound size={10} />生成后台密钥
            </button>
            <button
              type="button"
              className="btn-ghost text-[10.5px] py-1 px-2 inline-flex items-center gap-1 whitespace-nowrap"
              onClick={() => {
                const raw = chatService.buildAPIURL('/bot-console');
                const full = raw.startsWith('http') ? raw : `${window.location.origin}${raw}`;
                copyTextToClipboard(full).then((ok) => onToast(ok ? `已复制后台地址：${full}` : '复制失败'));
              }}
            >
              <Copy size={10} />复制地址
            </button>
            <button
              type="button"
              className="text-[10.5px] font-semibold px-2.5 py-1 rounded-md border-0 cursor-pointer whitespace-nowrap"
              style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
              onClick={() => {
                const raw = chatService.buildAPIURL('/bot-console');
                const full = raw.startsWith('http') ? raw : `${window.location.origin}${raw}`;
                chatService.openExternalURL(full).then((ok) => {
                  if (!ok) {
                    copyTextToClipboard(full).then(() => onToast(`未能自动唤起浏览器，已复制地址：${full}`));
                  }
                });
              }}
            >
              打开 Web 后台 ↗
            </button>
          </div>
          <div>互动卡片：<code>POST /api/bot/v1/send_card</code> · <code>PATCH /api/bot/v1/cards/&#123;id&#125;</code></div>
          <div>大模型对话：<code>POST /api/bot/v1/llm/chat</code>（需 <code>use_llm</code> 权限）</div>
          <div>群管治理：<code>POST /api/bot/v1/mute|kick|recall_msg</code> · <code>GET /api/bot/v1/join_requests</code></div>
          <div>积分体系：<code>GET /api/bot/v1/points</code> · <code>POST /api/bot/v1/points/&#123;uid&#125;/adjust</code> · <code>/batch-adjust</code></div>
          <div>状态存储：<code>GET/PUT/DELETE /api/bot/v1/kv/&#123;key&#125;</code></div>
          <div className="break-all">双向 WS：<code>{chatService.buildWSURL('/ws/bot?welcome=1&token=...')}</code></div>
        </div>
      )}

      {/* Create / Edit Bot Modal */}
      <BotEditorModal
        open={editorOpen}
        groupId={group.id}
        editing={editingBot}
        onClose={() => setEditorOpen(false)}
        onSaved={(creds) => {
          load();
          if (creds) {
            setRevealedCreds({
              title: `${creds.name} · 机器人凭证（请妥善保存）`,
              token: creds.token,
              secret: creds.secret,
            });
          }
        }}
        onToast={onToast}
      />

      {/* Webhook Delivery Logs Modal */}
      <Modal
        open={Boolean(logsBot)}
        onClose={() => setLogsBot(null)}
        title={`Webhook 派发日志 · ${logsBot?.name || ''}`}
        wide
      >
        <div className="space-y-2 text-xs max-h-[58vh] overflow-y-auto scroller">
          {loadingLogs ? (
            <div className="py-8 text-center" style={{ color: 'var(--text-muted)' }}>正在加载日志…</div>
          ) : deliveries.length === 0 ? (
            <div className="py-8 text-center" style={{ color: 'var(--text-muted)' }}>暂无 Webhook 派发记录</div>
          ) : (
            deliveries.map((d) => (
              <div
                key={d.id}
                className="rounded-xl p-2.5 border space-y-1"
                style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5 font-medium">
                    {d.success ? (
                      <CheckCircle2 size={13} style={{ color: '#16a34a' }} />
                    ) : (
                      <XCircle size={13} style={{ color: 'var(--danger)' }} />
                    )}
                    <code className="font-mono text-[11px]">{d.event}</code>
                    <span className="text-[10px] px-1.5 rounded" style={{ background: 'var(--bg-elevated)', color: d.success ? '#16a34a' : 'var(--danger)' }}>
                      {d.status_code ? `HTTP ${d.status_code}` : '网络失败'}
                    </span>
                    <span className="text-[10px]" style={{ color: 'var(--text-muted)' }}>
                      {d.latency_ms}ms · {d.attempts}次尝试
                    </span>
                  </div>
                  <span className="text-[10px]" style={{ color: 'var(--text-muted)' }}>{formatTime(d.created_at)}</span>
                </div>
                {d.error_msg && (
                  <div className="text-[10px] break-all" style={{ color: 'var(--danger)' }}>
                    {d.error_msg}
                  </div>
                )}
              </div>
            ))
          )}
        </div>
      </Modal>
    </div>
  );
};
