import React, { useEffect, useMemo, useState } from 'react';
import { Code2, Copy, Eye, Plus, Send, Sliders, Sparkles, Trash2 } from 'lucide-react';
import { botConsoleService, chatService } from '../../services';
import type { BotCard, BotCardAction, BotCardBadge, BotCardField, BotCardInput, GroupBot, GroupMember } from '../../types';
import { copyTextToClipboard } from '../../utils';
import { BotCardMessage } from '../chat/BotCardMessage';

const STARTER_TEMPLATES: { id: string; label: string; desc: string; card: Partial<BotCard> }[] = [
  {
    id: 'team_progress',
    label: '进度条 + 徽章（组队/报名）',
    desc: '展示 badges、progress 进度条、多列字段与动态回调按钮',
    card: {
      title: '周末排位车队报名',
      subtitle: '满 5 人自动锁定发车 · 由外部机器人通过 Bot KV 维护名单',
      theme: 'brand',
      header_tag: '活动报名',
      badges: [
        { text: '报名中', tone: 'success' },
        { text: '缺 3 人', tone: 'warn' },
      ],
      markdown: '集合时间：**今晚 20:30**\n语音房间：`1 号语音厅`，欢迎车友报名上车！',
      progress: { label: '当前报名人数', value: 2, max: 5, tone: 'brand', show_percent: true },
      fields: [
        { label: '发起人', value: '群主管理员', short: true },
        { label: '已上车成员', value: '群主管理员、测试成员小王', short: true },
      ],
      inputs: [
        { name: 'role', label: '擅长位置', type: 'select', default_value: '竞速', options: [{ label: '竞速主跑', value: '竞速' }, { label: '道具辅助', value: '道具' }, { label: '替补位', value: '替补' }] },
      ],
      actions: [
        { id: 'team_join', label: '我要上车', style: 'primary', type: 'callback', value: 'join' },
        { id: 'team_leave', label: '取消报名', style: 'default', type: 'callback', value: 'leave' },
        { id: 'team_lock', label: '锁定发车', style: 'success', type: 'callback', value: 'lock', role_limit: 'admin', confirm: '确认锁定车队并结束报名？' },
      ],
      footer: '点击按钮触发 card.action，机器人调用 PATCH /api/bot/v1/cards/{id} 原地刷新进度条',
    },
  },
  {
    id: 'member_form',
    label: '选人 + 数字表单（积分赏罚/指派）',
    desc: '展示 member_select 选成员、number 数值范围、textarea 与 checkbox',
    card: {
      title: '管理员选人赏罚积分单',
      subtitle: '通过 member_select 精确指定目标成员，不再误发给自己',
      theme: 'info',
      header_tag: '表单原语',
      badges: [{ text: '统一积分账本', tone: 'info' }],
      markdown: '选择目标群成员并输入积分变动值（正数奖励、负数扣除），提交后机器人将调用 `POST /api/bot/v1/points/{user_id}/adjust`。',
      inputs: [
        { name: 'target_uid', label: '目标群成员', type: 'member_select', placeholder: '请选择要发放/扣除积分的成员…', required: true },
        { name: 'delta', label: '积分变动值（-500 ~ 500）', type: 'number', default_value: '20', min: -500, max: 500, step: 5, required: true },
        { name: 'reason', label: '变动说明', type: 'textarea', placeholder: '例如：周末水友赛第一名奖励', max_length: 120, required: true },
        { name: 'notify', label: '同时在群内播报结果', type: 'checkbox', default_value: 'true' },
      ],
      actions: [
        { id: 'pts_submit', label: '确认执行赏罚', style: 'primary', type: 'callback', value: 'adjust', role_limit: 'admin', confirm: '确认对所选成员执行本次积分变动？' },
      ],
      footer: '仅群主与管理员可提交 · 服务端自动校验目标成员属于本群',
    },
  },
  {
    id: 'blank',
    label: '最简空白模板',
    desc: '仅含标题、Markdown 与单回调按钮',
    card: {
      title: '自定义互动卡片标题',
      subtitle: '卡片副标题说明',
      theme: 'brand',
      header_tag: '开发者卡片',
      markdown: '支持 **加粗** 与 `行内代码` 格式化。',
      fields: [{ label: '字段 A', value: '示例值', short: true }],
      actions: [{ id: 'btn_1', label: '触发回调', style: 'primary', type: 'callback', value: 'payload_1' }],
      footer: '底部说明文案',
    },
  },
];

interface CardBuilderPanelProps {
  groupId: number;
  groupName: string;
  groupMembers: GroupMember[];
  bot: GroupBot;
  onToast: (msg: string) => void;
}

export const CardBuilderPanel: React.FC<CardBuilderPanelProps> = ({
  groupId,
  groupName,
  groupMembers,
  bot,
  onToast,
}) => {
  const [mode, setMode] = useState<'visual' | 'json'>('visual');
  const [draft, setDraft] = useState<Partial<BotCard>>(() => structuredClone(STARTER_TEMPLATES[0].card));
  const [jsonText, setJsonText] = useState(() => JSON.stringify(STARTER_TEMPLATES[0].card, null, 2));
  const [jsonError, setJsonError] = useState('');
  const [previewAsAdmin, setPreviewAsAdmin] = useState(true);
  const [lastCallbackPreview, setLastCallbackPreview] = useState<string>('');
  const [sending, setSending] = useState(false);

  useEffect(() => {
    if (mode === 'visual') {
      setJsonText(JSON.stringify(draft, null, 2));
      setJsonError('');
    }
  }, [draft, mode]);

  const previewCard: BotCard = useMemo(
    () => ({
      id: 'preview_card',
      bot_id: bot.id,
      title: draft.title || '未命名卡片',
      subtitle: draft.subtitle,
      theme: draft.theme || 'brand',
      header_tag: draft.header_tag,
      badges: draft.badges,
      image_url: draft.image_url,
      markdown: draft.markdown,
      progress: draft.progress,
      fields: draft.fields,
      inputs: draft.inputs,
      actions: draft.actions,
      footer: draft.footer,
      status_text: draft.status_text,
      disabled: draft.disabled,
      version: 1,
      updated_at: Math.floor(Date.now() / 1000),
    }),
    [draft, bot.id],
  );

  const loadTemplate = (tpl: Partial<BotCard>) => {
    const cloned = structuredClone(tpl);
    setDraft(cloned);
    setJsonText(JSON.stringify(cloned, null, 2));
    setJsonError('');
    setLastCallbackPreview('');
  };

  const onJsonChange = (raw: string) => {
    setJsonText(raw);
    try {
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === 'object') {
        setDraft(parsed);
        setJsonError('');
      } else {
        setJsonError('顶层必须是 JSON 对象');
      }
    } catch (err: any) {
      setJsonError(err.message || 'JSON 语法错误');
    }
  };

  const pushToGroup = async () => {
    if (jsonError) {
      onToast('请先修正 JSON 语法错误');
      return;
    }
    setSending(true);
    try {
      const res = await botConsoleService.sendCustomCard(groupId, bot.id, draft);
      onToast(`已推送到「${groupName}」（消息 ID: #${res.message.id}）`);
    } catch (err: any) {
      onToast(err.message || '推送失败');
    } finally {
      setSending(false);
    }
  };

  const copyCurl = async () => {
    const url = chatService.buildAPIURL('/api/bot/v1/send_card');
    const fullUrl = url.startsWith('http') ? url : `${window.location.origin}${url}`;
    const payload = JSON.stringify(draft, null, 2);
    const snippet = `curl -X POST "${fullUrl}" \\\n  -H "Authorization: Bearer <YOUR_BOT_TOKEN>" \\\n  -H "Content-Type: application/json" \\\n  -d '${payload.replace(/'/g, "'\\''")}'`;
    if (await copyTextToClipboard(snippet)) {
      onToast('已复制 send_card curl 命令');
    }
  };

  const updateField = (idx: number, patch: Partial<BotCardField>) => {
    const next = [...(draft.fields || [])];
    next[idx] = { ...next[idx], ...patch };
    setDraft({ ...draft, fields: next });
  };

  const updateInput = (idx: number, patch: Partial<BotCardInput>) => {
    const next = [...(draft.inputs || [])];
    next[idx] = { ...next[idx], ...patch };
    setDraft({ ...draft, inputs: next });
  };

  const updateAction = (idx: number, patch: Partial<BotCardAction>) => {
    const next = [...(draft.actions || [])];
    next[idx] = { ...next[idx], ...patch };
    setDraft({ ...draft, actions: next });
  };

  const updateBadge = (idx: number, patch: Partial<BotCardBadge>) => {
    const next = [...(draft.badges || [])];
    next[idx] = { ...next[idx], ...patch };
    setDraft({ ...draft, badges: next });
  };

  return (
    <div className="space-y-4">
      {/* Starter Templates Bar */}
      <div
        className="rounded-2xl border p-3.5 flex flex-wrap items-center justify-between gap-2"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="flex items-center gap-2 flex-wrap">
          <span className="text-xs font-semibold inline-flex items-center gap-1" style={{ color: 'var(--brand)' }}>
            <Sparkles size={13} />组件模板：
          </span>
          {STARTER_TEMPLATES.map((t) => (
            <button
              key={t.id}
              type="button"
              className="btn-ghost text-xs py-1 px-2.5"
              title={t.desc}
              onClick={() => loadTemplate(t.card)}
            >
              {t.label}
            </button>
          ))}
        </div>
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            className={mode === 'visual' ? 'btn-primary text-xs py-1 px-2.5 inline-flex items-center gap-1' : 'btn-ghost text-xs py-1 px-2.5 inline-flex items-center gap-1'}
            onClick={() => setMode('visual')}
          >
            <Sliders size={12} />可视化搭建
          </button>
          <button
            type="button"
            className={mode === 'json' ? 'btn-primary text-xs py-1 px-2.5 inline-flex items-center gap-1' : 'btn-ghost text-xs py-1 px-2.5 inline-flex items-center gap-1'}
            onClick={() => setMode('json')}
          >
            <Code2 size={12} />JSON 源码
          </button>
        </div>
      </div>

      {/* Split Builder + Live Preview */}
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-4 items-start">
        {/* Left Editor Column */}
        <div
          className="xl:col-span-7 rounded-2xl border p-4 space-y-4"
          style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
        >
          {mode === 'json' ? (
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <label htmlFor="cb-json" className="text-xs font-semibold">Card JSON 载荷（与 POST /api/bot/v1/send_card 完全一致）</label>
                {jsonError && <span className="text-xs" style={{ color: 'var(--danger)' }}>{jsonError}</span>}
              </div>
              <textarea
                id="cb-json"
                rows={22}
                spellCheck={false}
                className="pc-input text-xs font-mono leading-relaxed resize-y"
                value={jsonText}
                onChange={(e) => onJsonChange(e.target.value)}
              />
            </div>
          ) : (
            <div className="space-y-4 text-xs">
              {/* Basic Card Header */}
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="cb-title" className="block font-medium mb-1">卡片标题 *</label>
                  <input id="cb-title" className="pc-input py-1.5 text-xs" value={draft.title || ''} onChange={(e) => setDraft({ ...draft, title: e.target.value })} />
                </div>
                <div>
                  <label htmlFor="cb-tag" className="block font-medium mb-1">顶部标签（header_tag）</label>
                  <input id="cb-tag" className="pc-input py-1.5 text-xs" value={draft.header_tag || ''} onChange={(e) => setDraft({ ...draft, header_tag: e.target.value })} />
                </div>
                <div className="sm:col-span-2">
                  <label htmlFor="cb-sub" className="block font-medium mb-1">副标题</label>
                  <input id="cb-sub" className="pc-input py-1.5 text-xs" value={draft.subtitle || ''} onChange={(e) => setDraft({ ...draft, subtitle: e.target.value })} />
                </div>
                <div>
                  <label htmlFor="cb-theme" className="block font-medium mb-1">主题色（theme）</label>
                  <select id="cb-theme" className="pc-input py-1.5 text-xs" value={draft.theme || 'brand'} onChange={(e) => setDraft({ ...draft, theme: e.target.value as any })}>
                    <option value="brand">brand（主青绿）</option>
                    <option value="info">info（信息蓝）</option>
                    <option value="success">success（成功绿）</option>
                    <option value="warn">warn（告警琥珀）</option>
                    <option value="danger">danger（危险红）</option>
                    <option value="neutral">neutral（中性灰）</option>
                  </select>
                </div>
                <div>
                  <label htmlFor="cb-footer" className="block font-medium mb-1">底部说明（footer）</label>
                  <input id="cb-footer" className="pc-input py-1.5 text-xs" value={draft.footer || ''} onChange={(e) => setDraft({ ...draft, footer: e.target.value })} />
                </div>
                <div className="sm:col-span-2">
                  <label htmlFor="cb-img" className="block font-medium mb-1">配图路径（image_url，仅允许本群 /api/files/... 文件）</label>
                  <input
                    id="cb-img"
                    autoCorrect="off"
                    spellCheck={false}
                    className="pc-input py-1.5 text-xs font-mono"
                    placeholder="/api/files/f_xxx（选填，留空则不显示配图）"
                    value={draft.image_url || ''}
                    onChange={(e) => setDraft({ ...draft, image_url: e.target.value.trim() || undefined })}
                  />
                </div>
                <div className="sm:col-span-2">
                  <label htmlFor="cb-md" className="block font-medium mb-1">正文 Markdown（支持 **加粗** 与 `代码`）</label>
                  <textarea id="cb-md" rows={2} className="pc-input py-1.5 text-xs resize-y" value={draft.markdown || ''} onChange={(e) => setDraft({ ...draft, markdown: e.target.value })} />
                </div>
              </div>

              {/* Badges & Progress */}
              <div className="rounded-xl p-3 border space-y-2.5" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
                <div className="flex items-center justify-between">
                  <span className="font-semibold">状态徽章（badges）与进度条（progress）</span>
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      className="btn-ghost text-[11px] py-0.5 px-2 inline-flex items-center gap-1"
                      onClick={() => setDraft({ ...draft, badges: [...(draft.badges || []), { text: '新标签', tone: 'info' }] })}
                    >
                      <Plus size={11} />加徽章
                    </button>
                    <button
                      type="button"
                      className="btn-ghost text-[11px] py-0.5 px-2"
                      onClick={() =>
                        setDraft({
                          ...draft,
                          progress: draft.progress
                            ? undefined
                            : { label: '进度示例', value: 3, max: 5, tone: 'brand', show_percent: true },
                        })
                      }
                    >
                      {draft.progress ? '移除进度条' : '+ 添加进度条'}
                    </button>
                  </div>
                </div>
                {(draft.badges || []).map((b, i) => (
                  <div key={i} className="flex items-center gap-1.5">
                    <input className="pc-input py-1 text-xs flex-1" value={b.text} onChange={(e) => updateBadge(i, { text: e.target.value })} />
                    <select className="pc-input py-1 text-xs w-28" value={b.tone || 'neutral'} onChange={(e) => updateBadge(i, { tone: e.target.value as any })}>
                      <option value="brand">brand</option>
                      <option value="info">info</option>
                      <option value="success">success</option>
                      <option value="warn">warn</option>
                      <option value="danger">danger</option>
                      <option value="neutral">neutral</option>
                    </select>
                    <button type="button" className="btn-ghost p-1" style={{ color: 'var(--danger)' }} onClick={() => setDraft({ ...draft, badges: (draft.badges || []).filter((_, idx) => idx !== i) })}>
                      <Trash2 size={12} />
                    </button>
                  </div>
                ))}
                {draft.progress && (
                  <div className="grid grid-cols-3 gap-2 pt-1">
                    <input className="pc-input py-1 text-xs col-span-3 sm:col-span-1" placeholder="进度标签" value={draft.progress.label || ''} onChange={(e) => setDraft({ ...draft, progress: { ...draft.progress!, label: e.target.value } })} />
                    <input type="number" className="pc-input py-1 text-xs" min={0} value={draft.progress.value} onChange={(e) => setDraft({ ...draft, progress: { ...draft.progress!, value: Number(e.target.value) || 0 } })} />
                    <input type="number" className="pc-input py-1 text-xs" min={1} value={draft.progress.max} onChange={(e) => setDraft({ ...draft, progress: { ...draft.progress!, max: Math.max(1, Number(e.target.value) || 1) } })} />
                  </div>
                )}
              </div>

              {/* Structured Fields */}
              <div className="rounded-xl p-3 border space-y-2" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
                <div className="flex items-center justify-between">
                  <span className="font-semibold">结构化字段（fields，最多 12 项）</span>
                  <button
                    type="button"
                    className="btn-ghost text-[11px] py-0.5 px-2 inline-flex items-center gap-1"
                    onClick={() => setDraft({ ...draft, fields: [...(draft.fields || []), { label: '字段名', value: '字段值', short: true }] })}
                  >
                    <Plus size={11} />添加字段
                  </button>
                </div>
                {(draft.fields || []).map((f, i) => (
                  <div key={i} className="flex items-center gap-1.5">
                    <input className="pc-input py-1 text-xs w-28" placeholder="标签" value={f.label} onChange={(e) => updateField(i, { label: e.target.value })} />
                    <input className="pc-input py-1 text-xs flex-1" placeholder="值" value={f.value} onChange={(e) => updateField(i, { value: e.target.value })} />
                    <label className="inline-flex items-center gap-1 text-[11px] shrink-0">
                      <input type="checkbox" checked={Boolean(f.short)} onChange={(e) => updateField(i, { short: e.target.checked })} />半行
                    </label>
                    <button type="button" className="btn-ghost p-1" style={{ color: 'var(--danger)' }} onClick={() => setDraft({ ...draft, fields: (draft.fields || []).filter((_, idx) => idx !== i) })}>
                      <Trash2 size={12} />
                    </button>
                  </div>
                ))}
              </div>

              {/* Form Inputs */}
              <div className="rounded-xl p-3 border space-y-2" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
                <div className="flex items-center justify-between">
                  <span className="font-semibold">表单输入组件（inputs，支持 7 种类型）</span>
                  <button
                    type="button"
                    className="btn-ghost text-[11px] py-0.5 px-2 inline-flex items-center gap-1"
                    onClick={() =>
                      setDraft({
                        ...draft,
                        inputs: [
                          ...(draft.inputs || []),
                          { name: `field_${(draft.inputs?.length || 0) + 1}`, label: '新输入项', type: 'text', placeholder: '请输入…' },
                        ],
                      })
                    }
                  >
                    <Plus size={11} />添加输入项
                  </button>
                </div>
                {(draft.inputs || []).map((inp, i) => (
                  <div key={i} className="space-y-1.5 rounded-lg p-2 border" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
                    <div className="grid grid-cols-12 gap-1.5 items-center">
                      <input className="pc-input py-1 text-xs font-mono col-span-3" placeholder="name" value={inp.name} onChange={(e) => updateInput(i, { name: e.target.value })} />
                      <input className="pc-input py-1 text-xs col-span-3" placeholder="显示标签" value={inp.label} onChange={(e) => updateInput(i, { label: e.target.value })} />
                      <select
                        className="pc-input py-1 text-xs col-span-3"
                        value={inp.type}
                        onChange={(e) => {
                          const t = e.target.value as BotCardInput['type'];
                          updateInput(i, {
                            type: t,
                            options: t === 'select' && !inp.options?.length ? [{ label: '选项 A', value: 'a' }, { label: '选项 B', value: 'b' }] : inp.options,
                          });
                        }}
                      >
                        <option value="text">text（单行文本）</option>
                        <option value="textarea">textarea（多行文本）</option>
                        <option value="number">number（整数）</option>
                        <option value="password">password（密码掩码）</option>
                        <option value="select">select（下拉选项）</option>
                        <option value="member_select">member_select（选群成员）</option>
                        <option value="checkbox">checkbox（勾选框）</option>
                      </select>
                      <label className="col-span-2 inline-flex items-center gap-1 text-[11px]">
                        <input type="checkbox" checked={Boolean(inp.required)} onChange={(e) => updateInput(i, { required: e.target.checked })} />必填
                      </label>
                      <button type="button" className="btn-ghost p-1 col-span-1" style={{ color: 'var(--danger)' }} aria-label="移除输入项" onClick={() => setDraft({ ...draft, inputs: (draft.inputs || []).filter((_, idx) => idx !== i) })}>
                        <Trash2 size={12} />
                      </button>
                    </div>
                    {inp.type === 'select' && (
                      <input
                        className="pc-input py-1 text-[11px]"
                        placeholder="下拉选项（用逗号分隔，例如：竞速主跑,道具辅助,替补位）"
                        value={(inp.options || []).map((o) => o.label).join(', ')}
                        onChange={(e) => {
                          const opts = e.target.value
                            .split(/[,，]/)
                            .map((s) => s.trim())
                            .filter(Boolean)
                            .map((s) => ({ label: s, value: s }));
                          updateInput(i, { options: opts });
                        }}
                      />
                    )}
                    {inp.type === 'number' && (
                      <div className="grid grid-cols-3 gap-1.5">
                        <input
                          type="number"
                          className="pc-input py-1 text-[11px]"
                          placeholder="最小值 min"
                          value={inp.min ?? ''}
                          onChange={(e) => updateInput(i, { min: e.target.value === '' ? undefined : Number(e.target.value) })}
                        />
                        <input
                          type="number"
                          className="pc-input py-1 text-[11px]"
                          placeholder="最大值 max"
                          value={inp.max ?? ''}
                          onChange={(e) => updateInput(i, { max: e.target.value === '' ? undefined : Number(e.target.value) })}
                        />
                        <input
                          type="number"
                          className="pc-input py-1 text-[11px]"
                          placeholder="步长 step"
                          min={1}
                          value={inp.step ?? ''}
                          onChange={(e) => updateInput(i, { step: e.target.value === '' ? undefined : Math.max(1, Number(e.target.value)) })}
                        />
                      </div>
                    )}
                  </div>
                ))}
              </div>

              {/* Action Buttons */}
              <div className="rounded-xl p-3 border space-y-2" style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}>
                <div className="flex items-center justify-between">
                  <span className="font-semibold">交互按钮（actions，最多 10 个）</span>
                  <button
                    type="button"
                    className="btn-ghost text-[11px] py-0.5 px-2 inline-flex items-center gap-1"
                    onClick={() =>
                      setDraft({
                        ...draft,
                        actions: [
                          ...(draft.actions || []),
                          { id: `act_${(draft.actions?.length || 0) + 1}`, label: '新按钮', style: 'primary', type: 'callback', value: 'val' },
                        ],
                      })
                    }
                  >
                    <Plus size={11} />添加按钮
                  </button>
                </div>
                {(draft.actions || []).map((act, i) => (
                  <div key={i} className="space-y-1.5 rounded-lg p-2 border" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
                    <div className="grid grid-cols-12 gap-1.5 items-center">
                      <input className="pc-input py-1 text-xs font-mono col-span-2" placeholder="id" value={act.id} onChange={(e) => updateAction(i, { id: e.target.value })} />
                      <input className="pc-input py-1 text-xs col-span-3" placeholder="按钮文案" value={act.label} onChange={(e) => updateAction(i, { label: e.target.value })} />
                      <select className="pc-input py-1 text-xs col-span-2" value={act.style || 'default'} onChange={(e) => updateAction(i, { style: e.target.value as any })}>
                        <option value="primary">primary</option>
                        <option value="success">success</option>
                        <option value="danger">danger</option>
                        <option value="default">default</option>
                      </select>
                      <select
                        className="pc-input py-1 text-xs col-span-2"
                        value={act.type}
                        onChange={(e) => {
                          const t = e.target.value as BotCardAction['type'];
                          updateAction(i, {
                            type: t,
                            url: t === 'link' ? act.url || 'https://example.com' : '',
                            value: t === 'command' ? act.value || '/help' : act.value,
                          });
                        }}
                      >
                        <option value="callback">callback</option>
                        <option value="command">command</option>
                        <option value="link">link</option>
                      </select>
                      <label className="col-span-2 inline-flex items-center gap-1 text-[11px]" title="仅群主/管理员可点击">
                        <input type="checkbox" checked={act.role_limit === 'admin'} onChange={(e) => updateAction(i, { role_limit: e.target.checked ? 'admin' : '' })} />仅管理
                      </label>
                      <button type="button" className="btn-ghost p-1 col-span-1" style={{ color: 'var(--danger)' }} aria-label="移除按钮" onClick={() => setDraft({ ...draft, actions: (draft.actions || []).filter((_, idx) => idx !== i) })}>
                        <Trash2 size={12} />
                      </button>
                    </div>
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5">
                      {act.type === 'link' ? (
                        <input
                          type="url"
                          autoCorrect="off"
                          spellCheck={false}
                          className="pc-input py-1 text-[11px] font-mono sm:col-span-2"
                          placeholder="外链 URL（必须为 http:// 或 https://）"
                          value={act.url || ''}
                          onChange={(e) => updateAction(i, { url: e.target.value })}
                        />
                      ) : (
                        <>
                          <input
                            className="pc-input py-1 text-[11px] font-mono"
                            placeholder={act.type === 'command' ? '发送的斜杠指令（如 /help）' : '回调透传参数 value'}
                            value={act.value || ''}
                            onChange={(e) => updateAction(i, { value: e.target.value })}
                          />
                          <input
                            className="pc-input py-1 text-[11px]"
                            placeholder="二次确认弹窗文案 confirm（选填）"
                            value={act.confirm || ''}
                            onChange={(e) => updateAction(i, { confirm: e.target.value })}
                          />
                        </>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>

        {/* Right Live Preview Column */}
        <div
          className="xl:col-span-5 rounded-2xl border p-4 space-y-3 xl:sticky xl:top-4"
          style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold inline-flex items-center gap-1.5">
              <Eye size={13} style={{ color: 'var(--brand)' }} />实时渲染预览（与聊天窗口 1:1 一致）
            </span>
            <label className="inline-flex items-center gap-1.5 text-[11px] cursor-pointer">
              <input type="checkbox" checked={previewAsAdmin} onChange={(e) => setPreviewAsAdmin(e.target.checked)} />
              模拟管理员视角
            </label>
          </div>

          <div
            className="rounded-xl p-4 flex justify-center border"
            style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
          >
            <BotCardMessage
              card={previewCard}
              isGroupAdmin={previewAsAdmin}
              groupMembers={groupMembers}
              resolveImageURL={botConsoleService.authConsoleFileURL}
              onAction={async (actionId, inputs) => {
                const simulated = {
                  event: 'card.action',
                  group_id: groupId,
                  bot_id: bot.id,
                  action_id: actionId,
                  inputs,
                  ts: Math.floor(Date.now() / 1000),
                };
                setLastCallbackPreview(JSON.stringify(simulated, null, 2));
                onToast(`预览模拟：已捕获回调 ${actionId}`);
              }}
              onRunCommand={(cmd) => onToast(`预览模拟：点击了指令按钮 ${cmd}`)}
            />
          </div>

          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              className="btn-primary text-xs py-2 px-3.5 inline-flex items-center gap-1.5 flex-1 justify-center"
              disabled={sending || Boolean(jsonError)}
              onClick={pushToGroup}
            >
              <Send size={13} />
              {sending ? '推送中…' : `推送到「${groupName}」`}
            </button>
            <button
              type="button"
              className="btn-ghost text-xs py-2 px-3 inline-flex items-center gap-1"
              onClick={async () => {
                if (await copyTextToClipboard(JSON.stringify(draft, null, 2))) onToast('已复制 Card JSON');
              }}
            >
              <Copy size={12} />复制 JSON
            </button>
            <button type="button" className="btn-ghost text-xs py-2 px-3 inline-flex items-center gap-1" onClick={copyCurl}>
              <Code2 size={12} />curl
            </button>
          </div>

          {lastCallbackPreview && (
            <div className="space-y-1">
              <div className="text-[11px] font-semibold" style={{ color: 'var(--brand)' }}>
                最近一次预览点击产生的 card.action 回调载荷：
              </div>
              <pre
                className="text-[11px] font-mono p-2.5 rounded-xl border overflow-x-auto m-0"
                style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)', color: 'var(--text-secondary)' }}
              >
                {lastCallbackPreview}
              </pre>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
