import React, { useEffect, useState } from 'react';
import {
  Check,
  Copy,
  KeyRound,
  LayoutTemplate,
  Plus,
  RefreshCw,
  Save,
  Send,
  Shield,
  Trash2,
  Upload,
} from 'lucide-react';
import { botConsoleService, chatService } from '../../services';
import type { BotCommandDef, BotConsoleSessionInfo, GroupBot } from '../../types';
import { copyTextToClipboard, safeParseJSON } from '../../utils';
import { Avatar } from '../Avatar';
import { useDialogs } from '../Dialogs';
import { BOT_EVENT_OPTIONS, BOT_PERMISSION_GROUPS } from '../group-drawer/BotEditorModal';

interface BotOverviewPanelProps {
  groupId: number;
  groupName: string;
  bot: GroupBot;
  sessionScope: BotConsoleSessionInfo['scope'];
  allowExternalHook: boolean;
  onUpdated: () => void;
  onDeleted: () => void;
  onRevealCreds: (creds: { title: string; token?: string; secret?: string; botId: number }) => void;
  onToast: (msg: string) => void;
}

export const BotOverviewPanel: React.FC<BotOverviewPanelProps> = ({
  groupId,
  groupName,
  bot,
  sessionScope,
  allowExternalHook,
  onUpdated,
  onDeleted,
  onRevealCreds,
  onToast,
}) => {
  const isAdminKey = sessionScope === 'server' || sessionScope === 'admin';
  const dialogs = useDialogs();
  const [name, setName] = useState(bot.name);
  const [description, setDescription] = useState(bot.description || '');
  const [avatarUrl, setAvatarUrl] = useState(bot.avatar_url || '');
  const [webhookURL, setWebhookURL] = useState(bot.webhook_url || '');
  const [triggerMode, setTriggerMode] = useState<'mention_or_slash' | 'slash_only' | 'all'>(
    bot.trigger_mode || 'mention_or_slash',
  );
  const [rateLimit, setRateLimit] = useState(bot.rate_limit_per_min || 20);
  const [perms, setPerms] = useState<string[]>([]);
  const [events, setEvents] = useState<string[]>([]);
  const [commands, setCommands] = useState<BotCommandDef[]>([]);
  const [newCmd, setNewCmd] = useState('');
  const [newCmdDesc, setNewCmdDesc] = useState('');
  const [secret, setSecret] = useState(bot.secret || '');
  const [saving, setSaving] = useState(false);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [uploadingAvatar, setUploadingAvatar] = useState(false);

  useEffect(() => {
    setName(bot.name);
    setDescription(bot.description || '');
    setAvatarUrl(bot.avatar_url || '');
    setWebhookURL(bot.webhook_url || '');
    setTriggerMode(bot.trigger_mode || 'mention_or_slash');
    setRateLimit(bot.rate_limit_per_min || 20);
    setPerms(safeParseJSON<string[]>(bot.permissions_json) || ['send_msg']);
    setEvents(safeParseJSON<string[]>(bot.events_json) || ['group.message', 'card.action']);
    setCommands(safeParseJSON<BotCommandDef[]>(bot.commands_json) || []);
    setSecret(bot.secret || '');
    setNewCmd('');
    setNewCmdDesc('');
  }, [bot.id, bot.name, bot.description, bot.avatar_url, bot.webhook_url, bot.trigger_mode, bot.rate_limit_per_min, bot.permissions_json, bot.events_json, bot.commands_json, bot.secret]);

  const toggleItem = (
    list: string[],
    setter: React.Dispatch<React.SetStateAction<string[]>>,
    key: string,
  ) => {
    setter(list.includes(key) ? list.filter((x) => x !== key) : [...list, key]);
  };

  const handleUploadAvatar = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    setUploadingAvatar(true);
    try {
      const rec = await botConsoleService.uploadBotAvatar(groupId, file);
      setAvatarUrl(rec.url);
      onToast('机器人头像已上传，保存配置后生效');
    } catch (err: any) {
      onToast(err.message || '头像上传失败');
    } finally {
      setUploadingAvatar(false);
      e.target.value = '';
    }
  };

  const addCommand = () => {
    let cmd = newCmd.trim();
    if (!cmd) return;
    if (!cmd.startsWith('/')) cmd = `/${cmd}`;
    if (commands.some((c) => c.command.toLowerCase() === cmd.toLowerCase())) {
      onToast('该指令已存在');
      return;
    }
    setCommands((prev) => [...prev, { command: cmd, description: newCmdDesc.trim() || '自定义机器人指令' }]);
    setNewCmd('');
    setNewCmdDesc('');
  };

  const saveConfig = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) {
      onToast('请输入机器人名称');
      return;
    }
    setSaving(true);
    try {
      await botConsoleService.updateBot(groupId, bot.id, {
        name: name.trim(),
        description: description.trim(),
        avatar_url: isAdminKey ? avatarUrl : undefined,
        webhook_url: bot.is_builtin || !isAdminKey ? undefined : webhookURL.trim(),
        trigger_mode: isAdminKey ? triggerMode : undefined,
        rate_limit_per_min: isAdminKey ? Math.max(1, Math.min(120, Number(rateLimit) || 20)) : undefined,
        permissions: bot.is_builtin || !isAdminKey ? undefined : perms,
        events: bot.is_builtin || !isAdminKey ? undefined : events,
        commands: bot.is_builtin ? undefined : commands,
      });
      onToast('机器人配置已保存');
      onUpdated();
    } catch (err: any) {
      onToast(err.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const toggleEnabled = async () => {
    setBusyAction('toggle');
    try {
      await botConsoleService.updateBot(groupId, bot.id, { enabled: !bot.enabled });
      onToast(bot.enabled ? '已停用该机器人' : '已启用该机器人');
      onUpdated();
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setBusyAction(null);
    }
  };

  const rotateToken = async () => {
    const ok = await dialogs.confirm({
      title: '重置 Bot Token',
      message: `确认重置「${bot.name}」的 API Token？旧 Token 与当前 WS 连接将立即失效。`,
      confirmText: '确认重置',
      danger: true,
    });
    if (!ok) return;
    setBusyAction('token');
    try {
      const res = await botConsoleService.rotateBotToken(groupId, bot.id);
      onRevealCreds({
        title: `${bot.name} · 新 API Token（仅展示一次）`,
        token: res.token,
        botId: bot.id,
      });
      onUpdated();
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setBusyAction(null);
    }
  };

  const rotateSecret = async () => {
    const ok = await dialogs.confirm({
      title: '重置 Webhook 签名密钥',
      message: '重置后旧 Secret 将立即失效，请同步更新机器人后端的 HMAC 验签配置。',
      confirmText: '确认重置',
      danger: true,
    });
    if (!ok) return;
    setBusyAction('secret');
    try {
      const res = await botConsoleService.rotateBotSecret(groupId, bot.id);
      setSecret(res.secret);
      onRevealCreds({
        title: `${bot.name} · 新 Webhook Secret`,
        secret: res.secret,
        botId: bot.id,
      });
      onUpdated();
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setBusyAction(null);
    }
  };

  const testWebhook = async () => {
    setBusyAction('webhook');
    try {
      const res = await botConsoleService.testBotWebhook(groupId, bot.id);
      if (res.delivery.success) {
        onToast(`Webhook 连通正常（HTTP ${res.delivery.status_code} · ${res.delivery.latency_ms}ms）`);
      } else {
        onToast(`Webhook 探测失败：${res.delivery.error_msg || `HTTP ${res.delivery.status_code}`}`);
      }
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setBusyAction(null);
    }
  };

  const sendDiagnosticCard = async () => {
    setBusyAction('diag');
    try {
      await botConsoleService.sendTestCard(groupId, bot.id);
      onToast(`已向「${groupName}」发送协议诊断卡片`);
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setBusyAction(null);
    }
  };

  const deleteBot = async () => {
    const ok = await dialogs.confirm({
      title: '删除机器人',
      message: `确认永久删除「${bot.name}」？其 Token、Webhook 与 KV 状态将一并清除。`,
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    setBusyAction('delete');
    try {
      await botConsoleService.deleteBot(groupId, bot.id);
      onToast('机器人已删除');
      onDeleted();
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setBusyAction(null);
    }
  };

  const wsEndpoint = chatService.buildWSURL('/ws/bot?welcome=1&token=<BOT_TOKEN>');

  return (
    <div className="space-y-4">
      {/* Status & Quick Operations Strip */}
      <div
        className="rounded-2xl border p-4 flex flex-wrap items-center justify-between gap-3"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="flex items-center gap-3 min-w-0">
          <Avatar name={name || bot.name} url={avatarUrl} size={46} seed={bot.id + 400} />
          <div className="min-w-0">
            <div className="flex items-center gap-2 flex-wrap">
              <h2 className="text-base font-bold m-0 truncate">{bot.name}</h2>
              <span className="text-[11px] font-mono px-1.5 py-0.5 rounded" style={{ background: 'var(--bg-panel)', color: 'var(--text-muted)' }}>
                Bot #{bot.id}
              </span>
              {bot.is_builtin ? (
                <span className="text-[11px] px-2 py-0.5 rounded-full" style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}>
                  内置群助手
                </span>
              ) : (bot.ws_online || 0) > 0 ? (
                <span className="inline-flex items-center gap-1 text-[11px] px-2 py-0.5 rounded-full font-medium" style={{ background: 'rgba(22,163,74,0.12)', color: '#16a34a' }}>
                  <span className="w-1.5 h-1.5 rounded-full bg-current" />
                  WS 在线 ({bot.ws_online})
                </span>
              ) : (
                <span className="text-[11px] px-2 py-0.5 rounded-full" style={{ background: 'var(--bg-panel)', color: 'var(--text-muted)' }}>
                  WS 离线
                </span>
              )}
              <span
                className="text-[11px] px-2 py-0.5 rounded-full font-medium"
                style={{
                  background: bot.enabled ? 'rgba(22,163,74,0.1)' : 'rgba(220,38,38,0.1)',
                  color: bot.enabled ? '#16a34a' : 'var(--danger)',
                }}
              >
                {bot.enabled ? '运行中' : '已停用'}
              </span>
            </div>
            <div className="text-xs mt-1 font-mono break-all" style={{ color: 'var(--text-muted)' }}>
              WS 网关：{wsEndpoint}
            </div>
          </div>
        </div>

        <div className="flex items-center flex-wrap gap-2">
          {isAdminKey && (
            <button type="button" className="btn-ghost text-xs py-1.5 px-3" disabled={busyAction !== null} onClick={toggleEnabled}>
              {bot.enabled ? '停用' : '启用'}
            </button>
          )}
          <button type="button" className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1" disabled={busyAction !== null} onClick={sendDiagnosticCard}>
            <LayoutTemplate size={13} />发协议诊断卡
          </button>
          {!bot.is_builtin && bot.webhook_url && (
            <button type="button" className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1" disabled={busyAction !== null} onClick={testWebhook}>
              <Send size={13} />测 Webhook
            </button>
          )}
          {!bot.is_builtin && isAdminKey && (
            <button type="button" className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1" style={{ color: 'var(--brand)' }} disabled={busyAction !== null} onClick={rotateToken}>
              <KeyRound size={13} />重置 Token
            </button>
          )}
          {!bot.is_builtin && isAdminKey && (
            <button type="button" className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1" style={{ color: 'var(--danger)' }} disabled={busyAction !== null} onClick={deleteBot}>
              <Trash2 size={13} />删除
            </button>
          )}
        </div>
      </div>

      {/* Main Editable Config Form */}
      <form
        onSubmit={saveConfig}
        aria-label="机器人配置表单"
        className="rounded-2xl border p-5 space-y-5"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <label htmlFor="bc-bot-name" className="block text-xs font-medium mb-1">
              机器人名称 <span style={{ color: 'var(--danger)' }}>*</span>
            </label>
            <input
              id="bc-bot-name"
              name="name"
              className="pc-input text-xs py-2"
              value={name}
              maxLength={32}
              required
              onChange={(e) => setName(e.target.value)}
            />
          </div>

          <div>
            <label className="block text-xs font-medium mb-1">
              机器人头像{!isAdminKey ? '（仅管理密钥可更换）' : ''}
            </label>
            <div className="flex items-center gap-2">
              {isAdminKey ? (
                <>
                  <label className="btn-ghost text-xs py-2 px-3 inline-flex items-center gap-1.5 cursor-pointer">
                    <Upload size={13} />
                    {uploadingAvatar ? '上传中…' : '上传头像图片'}
                    <input type="file" accept="image/*" className="hidden" onChange={handleUploadAvatar} disabled={uploadingAvatar} />
                  </label>
                  {avatarUrl && (
                    <button type="button" className="btn-ghost text-xs py-2 px-2.5" onClick={() => setAvatarUrl('')}>
                      恢复默认
                    </button>
                  )}
                </>
              ) : (
                <span className="text-[11px]" style={{ color: 'var(--text-muted)' }}>
                  机器人密钥会话只读，请联系群管理员通过管理密钥修改
                </span>
              )}
            </div>
          </div>

          <div className="md:col-span-2">
            <label htmlFor="bc-bot-desc" className="block text-xs font-medium mb-1">功能简介（展示在群成员机器人面板）</label>
            <input
              id="bc-bot-desc"
              name="description"
              className="pc-input text-xs py-2"
              value={description}
              maxLength={200}
              placeholder="例如：群管理风控、积分玩法、战绩查询与自定义互动卡片服务"
              onChange={(e) => setDescription(e.target.value)}
            />
          </div>

          {!bot.is_builtin && (
            <div className="md:col-span-2">
              <label htmlFor="bc-bot-webhook" className="block text-xs font-medium mb-1">
                Webhook 回调 URL（可选，不填也可使用 /ws/bot 双向长连接{!isAdminKey ? ' · 机器人密钥仅可查看' : ''}）
              </label>
              <input
                id="bc-bot-webhook"
                name="webhook_url"
                type="url"
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                disabled={!isAdminKey}
                className="pc-input text-xs py-2 font-mono"
                value={webhookURL}
                placeholder="https://your-bot.example.com/webhook"
                onChange={(e) => setWebhookURL(e.target.value)}
              />
              {!allowExternalHook && (
                <div className="text-[11px] mt-1" style={{ color: 'var(--warn)' }}>
                  提示：当前服务器未开启 allow_external_webhook，Webhook 回调不会外发，请改用 /ws/bot 长连接。
                </div>
              )}
            </div>
          )}

          <div>
            <label htmlFor="bc-trigger-mode" className="block text-xs font-medium mb-1">
              群消息触发策略{!isAdminKey ? '（仅管理密钥可改）' : ''}
            </label>
            <select
              id="bc-trigger-mode"
              name="trigger_mode"
              disabled={!isAdminKey}
              className="pc-input text-xs py-2"
              value={triggerMode}
              onChange={(e) => setTriggerMode(e.target.value as any)}
            >
              <option value="mention_or_slash">@机器人 或 /指令（推荐）</option>
              <option value="slash_only">仅 /斜杠指令</option>
              <option value="all">接收全部群消息（适合自动风控/关键词检测）</option>
            </select>
          </div>

          <div>
            <label htmlFor="bc-rate-limit" className="block text-xs font-medium mb-1">API 调用限流（次/分钟，1–120）</label>
            <input
              id="bc-rate-limit"
              name="rate_limit"
              type="number"
              min={1}
              max={120}
              disabled={!isAdminKey}
              className="pc-input text-xs py-2"
              value={rateLimit}
              onChange={(e) => setRateLimit(Number(e.target.value))}
            />
          </div>
        </div>

        {/* Webhook Secret */}
        {!bot.is_builtin && secret && (
          <div className="rounded-xl p-3 border space-y-1.5" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold flex items-center gap-1.5">
                <Shield size={13} style={{ color: 'var(--brand)' }} />
                Webhook HMAC-SHA256 签名密钥（V1 & V2 防重放）
              </span>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  className="btn-ghost text-[11px] py-1 px-2 inline-flex items-center gap-1"
                  onClick={async () => {
                    if (await copyTextToClipboard(secret)) onToast('已复制 Webhook 签名密钥');
                  }}
                >
                  <Copy size={11} />复制
                </button>
                {isAdminKey && (
                  <button
                    type="button"
                    className="btn-ghost text-[11px] py-1 px-2 inline-flex items-center gap-1"
                    style={{ color: 'var(--danger)' }}
                    disabled={busyAction !== null}
                    onClick={rotateSecret}
                  >
                    <RefreshCw size={11} />轮换密钥
                  </button>
                )}
              </div>
            </div>
            <div className="font-mono text-[11px] break-all select-all" style={{ color: 'var(--text-secondary)' }}>
              {secret}
            </div>
          </div>
        )}

        {/* Fine-Grained Permissions */}
        {!bot.is_builtin && (
          <fieldset className="border-0 p-0 m-0 space-y-2.5" disabled={!isAdminKey}>
            <legend className="text-xs font-semibold mb-1">
              开放接口权限 Scope（单群强隔离 · 永不对群主/管理员生效{!isAdminKey ? ' · 机器人密钥仅可查看' : ''}）
            </legend>
            <div className="grid grid-cols-1 lg:grid-cols-3 gap-3">
              {BOT_PERMISSION_GROUPS.map((grp) => (
                <div
                  key={grp.title}
                  className="rounded-xl p-3 border space-y-1.5"
                  style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
                >
                  <div className="text-[11px] font-semibold" style={{ color: 'var(--brand)' }}>
                    {grp.title}
                  </div>
                  <div className="space-y-1.5">
                    {grp.items.map((item) => (
                      <label key={item.key} className="flex items-center gap-2 text-xs cursor-pointer">
                        <input
                          type="checkbox"
                          checked={perms.includes(item.key)}
                          onChange={() => toggleItem(perms, setPerms, item.key)}
                        />
                        <span>{item.label}</span>
                      </label>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </fieldset>
        )}

        {/* Subscribed Events */}
        {!bot.is_builtin && (
          <fieldset className="border-0 p-0 m-0 space-y-2" disabled={!isAdminKey}>
            <legend className="text-xs font-semibold mb-1">
              订阅推送事件（Webhook & /ws/bot 同步生效{!isAdminKey ? ' · 机器人密钥仅可查看' : ''}）
            </legend>
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2 rounded-xl p-3 border" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
              {BOT_EVENT_OPTIONS.map((ev) => (
                <label key={ev.key} className="flex items-center gap-2 text-xs cursor-pointer">
                  <input
                    type="checkbox"
                    checked={events.includes(ev.key)}
                    onChange={() => toggleItem(events, setEvents, ev.key)}
                  />
                  <span>{ev.label}</span>
                </label>
              ))}
            </div>
          </fieldset>
        )}

        {/* Slash Commands */}
        {!bot.is_builtin && (
          <div className="space-y-2">
            <div className="text-xs font-semibold">自定义 /斜杠指令（群聊输入 / 自动补全提示）</div>
            <div className="flex flex-wrap gap-2">
              <input
                className="pc-input text-xs py-1.5 w-36 font-mono"
                autoCorrect="off"
                spellCheck={false}
                placeholder="/team"
                value={newCmd}
                onChange={(e) => setNewCmd(e.target.value)}
              />
              <input
                className="pc-input text-xs py-1.5 flex-1 min-w-[200px]"
                placeholder="指令功能说明，例如：发起组队报名进度卡片"
                value={newCmdDesc}
                onChange={(e) => setNewCmdDesc(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                    e.preventDefault();
                    addCommand();
                  }
                }}
              />
              <button type="button" className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1" onClick={addCommand}>
                <Plus size={13} />添加指令
              </button>
            </div>
            {commands.length > 0 && (
              <div className="flex flex-wrap gap-2 pt-1">
                {commands.map((c) => (
                  <span
                    key={c.command}
                    className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border text-xs"
                    style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
                  >
                    <code className="font-mono font-semibold" style={{ color: 'var(--brand)' }}>{c.command}</code>
                    <span style={{ color: 'var(--text-secondary)' }}>{c.description}</span>
                    <button
                      type="button"
                      className="border-0 bg-transparent cursor-pointer p-0.5"
                      style={{ color: 'var(--danger)' }}
                      aria-label={`移除指令 ${c.command}`}
                      onClick={() => setCommands((prev) => prev.filter((x) => x.command !== c.command))}
                    >
                      <Trash2 size={12} />
                    </button>
                  </span>
                ))}
              </div>
            )}
          </div>
        )}

        <div className="flex items-center justify-end gap-2 pt-3 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
          <button type="submit" className="btn-primary text-xs py-2 px-5 inline-flex items-center gap-1.5" disabled={saving}>
            {saving ? <Check size={13} /> : <Save size={13} />}
            {saving ? '保存中…' : '保存机器人配置'}
          </button>
        </div>
      </form>
    </div>
  );
};
