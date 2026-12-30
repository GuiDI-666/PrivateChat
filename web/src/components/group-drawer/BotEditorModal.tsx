import React, { useEffect, useState } from 'react';
import { Copy, Plus, RefreshCw, Shield, Trash2, Upload } from 'lucide-react';
import { botConsoleService, chatService, groupService } from '../../services';
import type { BotCommandDef, GroupBot } from '../../types';
import { copyTextToClipboard, safeParseJSON } from '../../utils';
import { Avatar } from '../Avatar';
import { Modal } from '../Modal';

export const BOT_PERMISSION_GROUPS = [
  {
    title: '群治理管理（核心）',
    items: [
      { key: 'read_members', label: '读成员与在线状态' },
      { key: 'mute', label: '禁言 / 解禁成员' },
      { key: 'kick', label: '踢人 / 黑名单管理' },
      { key: 'manage_members', label: '改成员名片与头衔' },
      { key: 'recall_msg', label: '撤回成员违规消息' },
      { key: 'manage_requests', label: '审批入群申请' },
      { key: 'manage_group', label: '改群简介/欢迎语/全员禁言' },
      { key: 'manage_announcements', label: '发布 / 删除群公告' },
      { key: 'manage_files', label: '上传 / 置顶 / 删除群文件' },
    ],
  },
  {
    title: '消息与卡片互动',
    items: [
      { key: 'send_msg', label: '发文本/图片/文件/互动卡片' },
      { key: 'upload_temp_media', label: '上传临时图片与媒体' },
      { key: 'read_messages', label: '拉取近期 24h 消息上下文' },
    ],
  },
  {
    title: '群活动与积分运营',
    items: [
      { key: 'manage_activities', label: '查签到 / 发投票 / 发抽奖' },
      { key: 'manage_points', label: '群积分增减 / 设置 / 批量发分' },
      { key: 'use_llm', label: '调用群大模型对话接口（仅群主可授）' },
    ],
  },
] as const;

export const BOT_EVENT_OPTIONS = [
  { key: 'group.message', label: '群消息（文本/图片/文件）' },
  { key: 'card.action', label: '互动卡片按钮回调' },
  { key: 'join_request.created', label: '新入群申请（自动审批）' },
  { key: 'member.joined', label: '新成员入群' },
  { key: 'member.left', label: '成员退群 / 被踢' },
  { key: 'message.recalled', label: '消息被撤回' },
  { key: 'file.uploaded', label: '新群文件上传' },
  { key: 'announcement.updated', label: '群公告变更' },
  { key: 'points.updated', label: '群成员积分变动' },
] as const;

interface BotEditorModalProps {
  open: boolean;
  groupId: number;
  editing: GroupBot | null; // null = create new external bot
  useConsoleAuth?: boolean;
  onClose: () => void;
  onSaved: (createdCreds?: { token: string; secret: string; name: string; botId?: number }) => void;
  onToast: (msg: string) => void;
}

export const BotEditorModal: React.FC<BotEditorModalProps> = ({
  open,
  groupId,
  editing,
  useConsoleAuth = false,
  onClose,
  onSaved,
  onToast,
}) => {
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [avatarUrl, setAvatarUrl] = useState('');
  const [webhookURL, setWebhookURL] = useState('');
  const [triggerMode, setTriggerMode] = useState<'mention_or_slash' | 'slash_only' | 'all'>('mention_or_slash');
  const [rateLimit, setRateLimit] = useState(20);
  const [perms, setPerms] = useState<string[]>(['send_msg', 'read_members']);
  const [events, setEvents] = useState<string[]>(['group.message', 'card.action']);
  const [commands, setCommands] = useState<BotCommandDef[]>([]);
  const [newCmd, setNewCmd] = useState('');
  const [newCmdDesc, setNewCmdDesc] = useState('');
  const [secret, setSecret] = useState('');
  const [uploadingAvatar, setUploadingAvatar] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!open) return;
    if (editing) {
      setName(editing.name);
      setDescription(editing.description || '');
      setAvatarUrl(editing.avatar_url || '');
      setWebhookURL(editing.webhook_url || '');
      setTriggerMode(editing.trigger_mode || 'mention_or_slash');
      setRateLimit(editing.rate_limit_per_min || 20);
      setPerms(safeParseJSON<string[]>(editing.permissions_json) || ['send_msg']);
      setEvents(safeParseJSON<string[]>(editing.events_json) || ['group.message', 'card.action']);
      setCommands(safeParseJSON<BotCommandDef[]>(editing.commands_json) || []);
      setSecret(editing.secret || '');
    } else {
      setName('');
      setDescription('');
      setAvatarUrl('');
      setWebhookURL('');
      setTriggerMode('mention_or_slash');
      setRateLimit(30);
      setPerms(['send_msg', 'read_members', 'mute', 'recall_msg']);
      setEvents(['group.message', 'card.action', 'join_request.created', 'member.joined']);
      setCommands([]);
      setSecret('');
    }
    setNewCmd('');
    setNewCmdDesc('');
  }, [open, editing]);

  const toggleItem = (list: string[], setter: React.Dispatch<React.SetStateAction<string[]>>, key: string) => {
    setter(list.includes(key) ? list.filter((x) => x !== key) : [...list, key]);
  };

  const uploadAvatar = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    if (!f) return;
    setUploadingAvatar(true);
    try {
      const rec = useConsoleAuth
        ? await botConsoleService.uploadBotAvatar(groupId, f)
        : await chatService.uploadFile({
            file: f,
            filename: f.name,
            scope: 'bot_avatar',
            target_type: 'group',
            target_id: groupId,
          });
      setAvatarUrl(rec.url);
      onToast('头像已上传，保存后生效');
    } catch (err: any) {
      onToast(err?.message || '头像上传失败');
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
    setCommands([...commands, { command: cmd, description: newCmdDesc.trim() || '自定义机器人指令' }]);
    setNewCmd('');
    setNewCmdDesc('');
  };

  const rotateSecret = async () => {
    if (!editing) return;
    try {
      const res = useConsoleAuth
        ? await botConsoleService.rotateBotSecret(groupId, editing.id)
        : await groupService.rotateBotSecret(groupId, editing.id);
      setSecret(res.secret);
      onToast('Webhook 签名密钥已重置');
    } catch (err: any) {
      onToast(err?.message || '重置失败');
    }
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim() || saving) return;
    setSaving(true);
    try {
      if (editing) {
        const patch: Record<string, unknown> = {
          name: name.trim(),
          description: description.trim(),
          avatar_url: avatarUrl,
        };
        if (!editing.is_builtin) {
          patch.webhook_url = webhookURL.trim();
          patch.trigger_mode = triggerMode;
          patch.rate_limit_per_min = Math.max(1, Math.min(120, Number(rateLimit) || 20));
          patch.permissions = perms.length ? perms : ['send_msg'];
          patch.events = events;
          patch.commands = commands;
        }
        if (useConsoleAuth) {
          await botConsoleService.updateBot(groupId, editing.id, patch);
        } else {
          await groupService.updateBot(groupId, editing.id, patch);
        }
        onToast('机器人配置已保存');
        onSaved();
        onClose();
      } else {
        const payload = {
          name: name.trim(),
          description: description.trim(),
          avatar_url: avatarUrl,
          webhook_url: webhookURL.trim(),
          trigger_mode: triggerMode,
          rate_limit_per_min: Math.max(1, Math.min(120, Number(rateLimit) || 20)),
          permissions: perms.length ? perms : ['send_msg'],
          events,
          commands,
        };
        const res = useConsoleAuth
          ? await botConsoleService.createBot(groupId, payload)
          : await groupService.createBot(groupId, payload);
        onToast('机器人创建成功，请立即保存 Token 与签名密钥');
        onSaved({ token: res.token, secret: res.secret, name: res.bot.name, botId: res.bot.id });
        onClose();
      }
    } catch (err: any) {
      onToast(err?.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const isBuiltin = Boolean(editing?.is_builtin);

  return (
    <Modal open={open} onClose={onClose} title={editing ? `编辑机器人 · ${editing.name}` : '添加外部群管理机器人'} wide>
      <form onSubmit={submit} className="space-y-4 text-xs max-h-[70vh] overflow-y-auto scroller pr-1">
        {/* Identity & Avatar */}
        <div className="flex items-start gap-3">
          <div className="flex flex-col items-center gap-1.5 shrink-0">
            <Avatar name={name || 'Bot'} url={avatarUrl} size={48} seed={editing ? `bot-${editing.id}` : 'new-bot'} isBot />
            <label className="text-[10px] cursor-pointer inline-flex items-center gap-1" style={{ color: 'var(--brand)' }}>
              <Upload size={10} />
              <span>{uploadingAvatar ? '上传中…' : '设头像'}</span>
              <input type="file" accept="image/*" className="hidden" onChange={uploadAvatar} disabled={uploadingAvatar} />
            </label>
          </div>
          <div className="flex-1 space-y-2 min-w-0">
            <div>
              <label className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>机器人名称 *</label>
              <input className="pc-input py-1.5 text-xs" maxLength={32} value={name} onChange={(e) => setName(e.target.value)} placeholder="如：群管哨兵 / 入群审批官" required />
            </div>
            <div>
              <label className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>职责说明（选填）</label>
              <input className="pc-input py-1.5 text-xs" maxLength={200} value={description} onChange={(e) => setDescription(e.target.value)} placeholder="如：自动审核入群、拦截广告消息、下发违规处置卡片" />
            </div>
          </div>
        </div>

        {!isBuiltin && (
          <>
            {/* Connection & Rate limit */}
            <div className="grid sm:grid-cols-2 gap-2.5">
              <div className="sm:col-span-2">
                <label className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>Webhook 回调地址（可选；也可仅使用 /ws/bot 长连接）</label>
                <input className="pc-input py-1.5 text-xs font-mono" value={webhookURL} onChange={(e) => setWebhookURL(e.target.value)} placeholder="https://your-bot.example.com/privatechat/hook" />
              </div>
              <div>
                <label className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>消息触发模式</label>
                <select className="pc-input py-1.5 text-xs" value={triggerMode} onChange={(e) => setTriggerMode(e.target.value as any)}>
                  <option value="mention_or_slash">@机器人 或 /指令触发</option>
                  <option value="slash_only">仅 /指令触发</option>
                  <option value="all">接收全群消息（适合反垃圾/审核）</option>
                </select>
              </div>
              <div>
                <label className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>调用限流（次/分钟，1–120）</label>
                <input type="number" min={1} max={120} className="pc-input py-1.5 text-xs" value={rateLimit} onChange={(e) => setRateLimit(Number(e.target.value))} />
              </div>
            </div>

            {/* Webhook HMAC Secret (edit mode) */}
            {editing && secret && (
              <div className="rounded-xl p-2.5 border space-y-1.5" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold text-[11px]">Webhook HMAC-SHA256 签名密钥</span>
                  <div className="flex items-center gap-1">
                    <button type="button" className="btn-ghost py-0.5 px-2 text-[10px] inline-flex items-center gap-1" onClick={() => copyTextToClipboard(secret).then((ok) => onToast(ok ? '已复制签名密钥' : '复制失败'))}>
                      <Copy size={10} />复制
                    </button>
                    <button type="button" className="btn-ghost py-0.5 px-2 text-[10px] inline-flex items-center gap-1" onClick={rotateSecret}>
                      <RefreshCw size={10} />重置
                    </button>
                  </div>
                </div>
                <code className="block text-[10px] font-mono break-all opacity-80">{secret}</code>
              </div>
            )}

            {/* Fine-grained Permissions */}
            <div className="space-y-2.5 rounded-xl p-3 border" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
              <div className="font-semibold flex items-center gap-1.5">
                <Shield size={13} style={{ color: 'var(--brand)' }} />
                <span>API 权限范围（最小权限原则，严禁操作群主与管理员）</span>
              </div>
              {BOT_PERMISSION_GROUPS.map((grp) => (
                <div key={grp.title} className="space-y-1">
                  <div className="text-[10px] font-semibold" style={{ color: 'var(--text-muted)' }}>{grp.title}</div>
                  <div className="flex flex-wrap gap-x-3 gap-y-1.5">
                    {grp.items.map((item) => (
                      <label key={item.key} className="inline-flex items-center gap-1.5 cursor-pointer text-[11px]">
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

            {/* Subscribed Events */}
            <div className="space-y-1.5 rounded-xl p-3 border" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
              <div className="font-semibold">订阅群事件（WS 与 Webhook 同步推送）</div>
              <div className="flex flex-wrap gap-x-3 gap-y-1.5">
                {BOT_EVENT_OPTIONS.map((ev) => (
                  <label key={ev.key} className="inline-flex items-center gap-1.5 cursor-pointer text-[11px]">
                    <input
                      type="checkbox"
                      checked={events.includes(ev.key)}
                      onChange={() => toggleItem(events, setEvents, ev.key)}
                    />
                    <span>{ev.label}</span>
                  </label>
                ))}
              </div>
            </div>

            {/* Registered Slash Commands */}
            <div className="space-y-2 rounded-xl p-3 border" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
              <div className="font-semibold">注册斜杠指令（群聊输入 / 时自动联想提示）</div>
              {commands.length > 0 && (
                <div className="space-y-1">
                  {commands.map((c, idx) => (
                    <div key={c.command} className="flex items-center justify-between gap-2 px-2 py-1 rounded-lg" style={{ background: 'var(--bg-elevated)' }}>
                      <div className="min-w-0 truncate">
                        <code className="font-mono font-semibold" style={{ color: 'var(--brand)' }}>{c.command}</code>
                        <span className="ml-2" style={{ color: 'var(--text-secondary)' }}>{c.description}</span>
                      </div>
                      <button type="button" className="p-0.5 border-0 bg-transparent cursor-pointer" style={{ color: 'var(--danger)' }} onClick={() => setCommands(commands.filter((_, i) => i !== idx))}>
                        <Trash2 size={11} />
                      </button>
                    </div>
                  ))}
                </div>
              )}
              <div className="flex gap-1.5">
                <input className="pc-input py-1 text-xs w-28 font-mono" value={newCmd} onChange={(e) => setNewCmd(e.target.value)} placeholder="/warn" />
                <input className="pc-input py-1 text-xs flex-1" value={newCmdDesc} onChange={(e) => setNewCmdDesc(e.target.value)} placeholder="指令说明，如：警告并记录违规次数" />
                <button type="button" className="btn-ghost py-1 px-2 text-[11px] inline-flex items-center gap-0.5 shrink-0" onClick={addCommand}>
                  <Plus size={11} />添加
                </button>
              </div>
            </div>
          </>
        )}

        <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
          <button type="button" className="btn-ghost py-1.5 px-3 text-xs" onClick={onClose}>取消</button>
          <button type="submit" className="btn-primary py-1.5 px-4 text-xs" disabled={saving}>
            {saving ? '保存中…' : editing ? '保存配置' : '立即创建'}
          </button>
        </div>
      </form>
    </Modal>
  );
};
