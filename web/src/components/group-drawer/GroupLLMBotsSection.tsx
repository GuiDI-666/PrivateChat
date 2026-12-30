import React, { useEffect, useId, useRef, useState } from 'react';
import {
  AlertTriangle,
  Bot,
  CheckCircle2,
  Edit3,
  Eye,
  EyeOff,
  Plug,
  Plus,
  Trash2,
} from 'lucide-react';
import { groupService } from '../../services';
import type { Group, GroupLLMBot, GroupLLMBotTestResult, LLMProvider } from '../../types';
import { Avatar } from '../Avatar';
import { useDialogs } from '../Dialogs';
import { Modal } from '../Modal';

interface LLMPreset {
  id: string;
  label: string;
  provider: LLMProvider;
  base_url: string;
  model: string;
  trigger_prefix: string;
  bot_name: string;
}

const LLM_PRESETS: LLMPreset[] = [
  {
    id: 'deepseek',
    label: 'DeepSeek',
    provider: 'openai_compat',
    base_url: 'https://api.deepseek.com/v1',
    model: 'deepseek-chat',
    trigger_prefix: '/ds',
    bot_name: 'DeepSeek 助手',
  },
  {
    id: 'qwen',
    label: '通义千问',
    provider: 'openai_compat',
    base_url: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    model: 'qwen-plus',
    trigger_prefix: '/qwen',
    bot_name: '千问助手',
  },
  {
    id: 'glm',
    label: '智谱 GLM',
    provider: 'openai_compat',
    base_url: 'https://open.bigmodel.cn/api/paas/v4',
    model: 'glm-4-flash',
    trigger_prefix: '/glm',
    bot_name: '智谱助手',
  },
  {
    id: 'kimi',
    label: 'Kimi',
    provider: 'openai_compat',
    base_url: 'https://api.moonshot.cn/v1',
    model: 'moonshot-v1-8k',
    trigger_prefix: '/kimi',
    bot_name: 'Kimi 助手',
  },
  {
    id: 'openai',
    label: 'OpenAI',
    provider: 'openai_compat',
    base_url: 'https://api.openai.com/v1',
    model: 'gpt-4o-mini',
    trigger_prefix: '/ai',
    bot_name: 'AI 助手',
  },
  {
    id: 'anthropic',
    label: 'Claude',
    provider: 'anthropic',
    base_url: 'https://api.anthropic.com',
    model: 'claude-3-5-sonnet-latest',
    trigger_prefix: '/claude',
    bot_name: 'Claude 助手',
  },
  {
    id: 'gemini',
    label: 'Gemini',
    provider: 'gemini',
    base_url: 'https://generativelanguage.googleapis.com',
    model: 'gemini-2.0-flash',
    trigger_prefix: '/gemini',
    bot_name: 'Gemini 助手',
  },
  {
    id: 'ollama',
    label: 'Ollama 本地',
    provider: 'openai_compat',
    base_url: 'http://127.0.0.1:11434/v1',
    model: 'qwen2.5:7b',
    trigger_prefix: '/ollama',
    bot_name: '本地大模型',
  },
];

const PROVIDER_LABELS: Record<LLMProvider, string> = {
  openai_compat: 'OpenAI 兼容接口',
  anthropic: 'Anthropic Claude',
  gemini: 'Google Gemini',
};

const TRIGGER_LABELS: Record<GroupLLMBot['trigger_mode'], string> = {
  mention_or_slash: '@机器人 / 回复 / 指令前缀',
  slash_only: '仅指令前缀触发',
  all: '响应群内全部文本消息',
};

export const GroupLLMBotsSection: React.FC<{
  group: Group;
  isOwner: boolean;
  onToast: (msg: string) => void;
}> = ({ group, isOwner, onToast }) => {
  const [items, setItems] = useState<GroupLLMBot[]>([]);
  const [loading, setLoading] = useState(false);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<GroupLLMBot | null>(null);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<GroupLLMBotTestResult | null>(null);
  const [showKey, setShowKey] = useState(false);

  // Form state
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [provider, setProvider] = useState<LLMProvider>('openai_compat');
  const [baseURL, setBaseURL] = useState('https://api.deepseek.com/v1');
  const [apiKey, setApiKey] = useState('');
  const [clearApiKey, setClearApiKey] = useState(false);
  const [model, setModel] = useState('deepseek-chat');
  const [systemPrompt, setSystemPrompt] = useState('');
  const [triggerMode, setTriggerMode] = useState<GroupLLMBot['trigger_mode']>('mention_or_slash');
  const [triggerPrefix, setTriggerPrefix] = useState('/ai');
  const [temperature, setTemperature] = useState(0.7);
  const [maxTokens, setMaxTokens] = useState(1024);
  const [contextMessages, setContextMessages] = useState(10);
  const [dailyLimit, setDailyLimit] = useState(200);
  const [rateLimit, setRateLimit] = useState(15);

  const loadSeqRef = useRef(0);
  const dialogs = useDialogs();
  const uid = useId();

  const load = () => {
    const seq = ++loadSeqRef.current;
    setLoading(true);
    groupService
      .listLLMBots(group.id)
      .then((res) => {
        if (loadSeqRef.current === seq) setItems(res.llm_bots || []);
      })
      .catch(() => {})
      .finally(() => {
        if (loadSeqRef.current === seq) setLoading(false);
      });
  };

  useEffect(() => {
    load();
  }, [group.id]);

  const openCreate = () => {
    const def = LLM_PRESETS[0];
    setEditing(null);
    setName(def.bot_name);
    setDescription('');
    setProvider(def.provider);
    setBaseURL(def.base_url);
    setApiKey('');
    setClearApiKey(false);
    setModel(def.model);
    setSystemPrompt('');
    setTriggerMode('mention_or_slash');
    setTriggerPrefix('/ai');
    setTemperature(0.7);
    setMaxTokens(1024);
    setContextMessages(10);
    setDailyLimit(200);
    setRateLimit(15);
    setShowKey(false);
    setTestResult(null);
    setModalOpen(true);
  };

  const openEdit = (bot: GroupLLMBot) => {
    setEditing(bot);
    setName(bot.name);
    setDescription(bot.description || '');
    setProvider(bot.provider || 'openai_compat');
    setBaseURL(bot.base_url || '');
    setApiKey('');
    setClearApiKey(false);
    setModel(bot.model || '');
    setSystemPrompt(bot.system_prompt || '');
    setTriggerMode(bot.trigger_mode || 'mention_or_slash');
    setTriggerPrefix(bot.trigger_prefix || '');
    setTemperature(typeof bot.temperature === 'number' ? bot.temperature : 0.7);
    setMaxTokens(bot.max_tokens || 1024);
    setContextMessages(typeof bot.context_messages === 'number' ? bot.context_messages : 10);
    setDailyLimit(typeof bot.daily_limit === 'number' ? bot.daily_limit : 200);
    setRateLimit(bot.rate_limit_per_min || 15);
    setShowKey(false);
    setTestResult(null);
    setModalOpen(true);
  };

  const applyPreset = (p: LLMPreset) => {
    setProvider(p.provider);
    setBaseURL(p.base_url);
    setModel(p.model);
    if (!editing) {
      setName(p.bot_name);
      setTriggerPrefix(p.trigger_prefix);
    }
    setTestResult(null);
  };

  const runTest = async () => {
    if (testing) return;
    setTesting(true);
    setTestResult(null);
    try {
      const res = await groupService.testLLMBot(group.id, {
        bot_id: editing?.bot_id || 0,
        provider,
        base_url: baseURL.trim(),
        api_key: apiKey.trim(),
        model: model.trim(),
        system_prompt: systemPrompt.trim(),
      });
      setTestResult(res);
      if (res.ok) {
        onToast(`模型连通正常（${res.latency_ms ?? 0}ms）`);
      } else {
        onToast(res.error || '连接测试失败');
      }
    } catch (err: any) {
      const msg = err?.message || '连接测试失败';
      setTestResult({ ok: false, error: msg });
      onToast(msg);
    } finally {
      setTesting(false);
    }
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (saving) return;
    setSaving(true);
    try {
      if (editing) {
        const patch: Record<string, unknown> = {
          name: name.trim(),
          description: description.trim(),
          provider,
          base_url: baseURL.trim(),
          model: model.trim(),
          system_prompt: systemPrompt.trim(),
          trigger_mode: triggerMode,
          trigger_prefix: triggerPrefix.trim(),
          temperature: Number(temperature),
          max_tokens: Number(maxTokens),
          context_messages: Number(contextMessages),
          daily_limit: Number(dailyLimit),
          rate_limit_per_min: Number(rateLimit),
        };
        if (clearApiKey) {
          patch.clear_api_key = true;
        } else if (apiKey.trim()) {
          patch.api_key = apiKey.trim();
        }
        await groupService.updateLLMBot(group.id, editing.bot_id, patch);
        onToast('大模型机器人配置已更新');
      } else {
        await groupService.createLLMBot(group.id, {
          name: name.trim(),
          description: description.trim(),
          provider,
          base_url: baseURL.trim(),
          api_key: apiKey.trim(),
          model: model.trim(),
          system_prompt: systemPrompt.trim(),
          trigger_mode: triggerMode,
          trigger_prefix: triggerPrefix.trim(),
          temperature: Number(temperature),
          max_tokens: Number(maxTokens),
          context_messages: Number(contextMessages),
          daily_limit: Number(dailyLimit),
          rate_limit_per_min: Number(rateLimit),
        });
        onToast('已添加群大模型机器人，群成员现在可以 @它 或用指令提问');
      }
      setModalOpen(false);
      load();
    } catch (err: any) {
      onToast(err?.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const toggleEnabled = async (bot: GroupLLMBot) => {
    try {
      await groupService.updateLLMBot(group.id, bot.bot_id, { enabled: !bot.enabled });
      onToast(bot.enabled ? `已停用「${bot.name}」` : `已启用「${bot.name}」`);
      load();
    } catch (err: any) {
      onToast(err?.message || '操作失败');
    }
  };

  const removeBot = async (bot: GroupLLMBot) => {
    const ok = await dialogs.confirm({
      title: '移除大模型机器人',
      message: `确定删除大模型机器人「${bot.name}」及其加密保存的 API 配置？此操作不可撤销。`,
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await groupService.deleteLLMBot(group.id, bot.bot_id);
      onToast('已移除大模型机器人');
      load();
    } catch (err: any) {
      onToast(err?.message || '删除失败');
    }
  };

  if (!isOwner && items.length === 0) {
    return null;
  }

  return (
    <div
      className="rounded-xl p-3 border space-y-2.5"
      style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 min-w-0">
          <Bot size={14} style={{ color: 'var(--brand)' }} className="shrink-0" />
          <span className="font-semibold truncate">群大模型聊天机器人</span>
          {items.length > 0 && (
            <span className="text-[10px] px-1.5 py-0.5 rounded-full" style={{ background: 'var(--bg-panel)', color: 'var(--text-muted)' }}>
              {items.length}
            </span>
          )}
        </div>
        {isOwner && (
          <button
            type="button"
            className="btn-primary py-1 px-2.5 text-[11px] inline-flex items-center gap-1 shrink-0"
            onClick={openCreate}
          >
            <Plus size={12} />
            添加大模型
          </button>
        )}
      </div>

      <p className="text-[11px] leading-relaxed" style={{ color: 'var(--text-muted)' }}>
        {isOwner
          ? '支持接入 DeepSeek / 通义千问 / 智谱 / Kimi / OpenAI / Claude / Gemini 及自托管 Ollama。API Key 采用 AES-256 加密存储，仅群主可配置与测试。'
          : '本群已启用以下大模型聊天助手，可在群聊中 @机器人、回复其消息或使用触发指令发起对话。'}
      </p>

      {loading && items.length === 0 ? (
        <div className="text-[11px] py-2" style={{ color: 'var(--text-muted)' }}>加载中…</div>
      ) : items.length === 0 ? (
        <div
          className="rounded-lg p-3 border border-dashed text-center space-y-1.5"
          style={{ borderColor: 'var(--border-subtle)', color: 'var(--text-muted)' }}
        >
          <div className="text-[11px]">尚未接入大模型机器人</div>
          <div className="text-[10.5px]">点击右上角「添加大模型」，填入接口地址、API Key 与模型名即可在群内 @对话。</div>
        </div>
      ) : (
        <div className="space-y-2">
          {items.map((item) => (
            <div
              key={item.bot_id}
              className="rounded-lg p-2.5 border space-y-1.5"
              style={{
                background: 'var(--bg-panel)',
                borderColor: 'var(--border-subtle)',
                opacity: item.enabled ? 1 : 0.65,
              }}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0">
                  <Avatar name={item.name} url={item.avatar_url} size={30} seed={`bot-${item.bot_id}`} isBot />
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5 flex-wrap">
                      <span className="font-semibold text-xs truncate">{item.name}</span>
                      <span
                        className="text-[10px] px-1.5 py-0.5 rounded font-mono"
                        style={{ background: 'var(--bg-elevated)', color: 'var(--brand)' }}
                      >
                        {item.model}
                      </span>
                      {!item.enabled && (
                        <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'var(--bg-elevated)', color: 'var(--text-muted)' }}>
                          已停用
                        </span>
                      )}
                    </div>
                    <div className="text-[10.5px] truncate" style={{ color: 'var(--text-muted)' }}>
                      {PROVIDER_LABELS[item.provider] || item.provider}
                      {item.trigger_prefix ? ` · 指令 ${item.trigger_prefix}` : ''}
                      {' · '}
                      {item.daily_limit > 0 ? `今日 ${item.used_today}/${item.daily_limit}` : `今日 ${item.used_today} 次`}
                    </div>
                  </div>
                </div>
                {isOwner && (
                  <div className="flex items-center gap-1 shrink-0">
                    <label className="inline-flex items-center cursor-pointer mr-1" title={item.enabled ? '停用机器人' : '启用机器人'}>
                      <input
                        type="checkbox"
                        checked={item.enabled}
                        onChange={() => toggleEnabled(item)}
                        aria-label={`启用 ${item.name}`}
                      />
                    </label>
                    <button
                      type="button"
                      className="btn-ghost py-1 px-1.5 text-[10px]"
                      onClick={() => openEdit(item)}
                      title="编辑配置"
                      aria-label={`编辑 ${item.name}`}
                    >
                      <Edit3 size={11} />
                    </button>
                    <button
                      type="button"
                      className="btn-ghost py-1 px-1.5 text-[10px]"
                      style={{ color: 'var(--danger)' }}
                      onClick={() => removeBot(item)}
                      title="删除机器人"
                      aria-label={`删除 ${item.name}`}
                    >
                      <Trash2 size={11} />
                    </button>
                  </div>
                )}
              </div>

              <div className="text-[10.5px] flex flex-wrap gap-x-3 gap-y-0.5" style={{ color: 'var(--text-secondary)' }}>
                <span>触发：@{item.name}{item.trigger_prefix ? ` 或 ${item.trigger_prefix}` : ''}（{TRIGGER_LABELS[item.trigger_mode]}）</span>
                {isOwner && item.api_key_masked && (
                  <span className="font-mono" style={{ color: 'var(--text-muted)' }}>Key: {item.api_key_masked}</span>
                )}
              </div>

              {isOwner && item.last_error && (
                <div className="text-[10.5px] flex items-start gap-1 pt-0.5" style={{ color: 'var(--warn)' }}>
                  <AlertTriangle size={12} className="shrink-0 mt-0.5" />
                  <span className="break-all">最近异常：{item.last_error}</span>
                </div>
              )}
            </div>
          ))}
        </div>
      )}

      {/* Owner Create / Edit Modal */}
      <Modal
        open={modalOpen}
        onClose={() => setModalOpen(false)}
        title={editing ? `编辑大模型机器人 · ${editing.name}` : '添加群大模型聊天机器人'}
        wide
      >
        <form method="POST" onSubmit={submit} className="space-y-3.5 text-xs max-h-[72vh] overflow-y-auto scroller pr-1">
          {/* Quick vendor presets */}
          <div className="space-y-1.5">
            <div className="text-[11px] font-medium" style={{ color: 'var(--text-secondary)' }}>快速填充常用平台</div>
            <div className="flex flex-wrap gap-1.5">
              {LLM_PRESETS.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  className="btn-ghost py-1 px-2 text-[11px]"
                  onClick={() => applyPreset(p)}
                >
                  {p.label}
                </button>
              ))}
            </div>
          </div>

          <fieldset className="rounded-xl p-3 border space-y-2.5" style={{ borderColor: 'var(--border-subtle)', background: 'var(--bg-panel)' }}>
            <legend className="text-[11px] font-semibold px-1">模型接口与凭证</legend>

            <div className="grid sm:grid-cols-2 gap-2.5">
              <div>
                <label htmlFor={`${uid}-name`} className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  机器人名称 <span aria-hidden="true">*</span>
                </label>
                <input
                  id={`${uid}-name`}
                  name="name"
                  className="pc-input py-1.5 text-xs"
                  maxLength={32}
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="例如：DeepSeek 助手"
                />
              </div>

              <div>
                <label htmlFor={`${uid}-provider`} className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  接口协议类型 <span aria-hidden="true">*</span>
                </label>
                <select
                  id={`${uid}-provider`}
                  name="provider"
                  className="pc-input py-1.5 text-xs"
                  value={provider}
                  onChange={(e) => setProvider(e.target.value as LLMProvider)}
                >
                  <option value="openai_compat">OpenAI 兼容（DeepSeek / 千问 / 智谱 / Kimi / Ollama 等）</option>
                  <option value="anthropic">Anthropic Claude（/v1/messages）</option>
                  <option value="gemini">Google Gemini（generateContent）</option>
                </select>
              </div>

              <div className="sm:col-span-2">
                <label htmlFor={`${uid}-url`} className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  API Base URL <span aria-hidden="true">*</span>
                </label>
                <input
                  id={`${uid}-url`}
                  name="base_url"
                  type="url"
                  autoCorrect="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  required
                  className="pc-input py-1.5 text-xs font-mono"
                  value={baseURL}
                  onChange={(e) => setBaseURL(e.target.value)}
                  placeholder="https://api.deepseek.com/v1"
                />
                <div className="text-[10.5px] mt-1" style={{ color: 'var(--text-muted)' }}>
                  若接入本机 Ollama/vLLM，需服主在服务端 config.yaml 的 llm_allow_hosts 中放行对应 host:port。
                </div>
              </div>

              <div>
                <label htmlFor={`${uid}-model`} className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  模型名称（Model ID） <span aria-hidden="true">*</span>
                </label>
                <input
                  id={`${uid}-model`}
                  name="model"
                  autoCorrect="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  required
                  maxLength={128}
                  className="pc-input py-1.5 text-xs font-mono"
                  value={model}
                  onChange={(e) => setModel(e.target.value)}
                  placeholder="deepseek-chat / qwen-plus / gpt-4o-mini"
                />
              </div>

              <div>
                <label htmlFor={`${uid}-key`} className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  API Key（服务端加密保存，本地模型可留空）
                </label>
                <div className="flex items-center gap-1">
                  <input
                    id={`${uid}-key`}
                    name="api_key"
                    type={showKey ? 'text' : 'password'}
                    autoComplete="new-password"
                    autoCorrect="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    className="pc-input py-1.5 text-xs font-mono flex-1"
                    value={apiKey}
                    onChange={(e) => {
                      setApiKey(e.target.value);
                      if (e.target.value) setClearApiKey(false);
                    }}
                    placeholder={
                      editing?.has_api_key
                        ? `已保存 (${editing.api_key_masked || '****'})，留空保持不变`
                        : 'sk-...'
                    }
                  />
                  <button
                    type="button"
                    className="btn-ghost p-1.5 shrink-0"
                    aria-label={showKey ? '隐藏 API Key' : '显示 API Key'}
                    aria-pressed={showKey}
                    onClick={() => setShowKey((v) => !v)}
                  >
                    {showKey ? <EyeOff size={13} /> : <Eye size={13} />}
                  </button>
                </div>
                {editing?.has_api_key && (
                  <label className="inline-flex items-center gap-1.5 mt-1 cursor-pointer text-[10.5px]" style={{ color: 'var(--text-muted)' }}>
                    <input
                      type="checkbox"
                      checked={clearApiKey}
                      onChange={(e) => {
                        setClearApiKey(e.target.checked);
                        if (e.target.checked) setApiKey('');
                      }}
                    />
                    <span>清空已保存的 API Key</span>
                  </label>
                )}
              </div>
            </div>

            <div className="flex items-center justify-between gap-2 pt-1">
              <button
                type="button"
                className="btn-ghost py-1 px-2.5 text-[11px] inline-flex items-center gap-1.5"
                onClick={runTest}
                disabled={testing}
              >
                <Plug size={12} />
                {testing ? '测试连接中…' : '测试接口连通性'}
              </button>
              <div role="status" aria-live="polite" className="text-[11px] min-w-0 flex-1 text-right">
                {testResult && (
                  testResult.ok ? (
                    <span className="inline-flex items-center gap-1" style={{ color: 'var(--brand)' }}>
                      <CheckCircle2 size={12} className="shrink-0" />
                      <span className="truncate">
                        连通成功（{testResult.latency_ms}ms）：{testResult.reply_preview || 'OK'}
                      </span>
                    </span>
                  ) : (
                    <span className="inline-flex items-center gap-1" style={{ color: 'var(--danger)' }}>
                      <AlertTriangle size={12} className="shrink-0" />
                      <span className="break-all">{testResult.error}</span>
                    </span>
                  )
                )}
              </div>
            </div>
          </fieldset>

          <fieldset className="rounded-xl p-3 border space-y-2.5" style={{ borderColor: 'var(--border-subtle)', background: 'var(--bg-panel)' }}>
            <legend className="text-[11px] font-semibold px-1">人设、触发方式与费用保护</legend>

            <div>
              <label htmlFor={`${uid}-desc`} className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                简介说明（选填）
              </label>
              <input
                id={`${uid}-desc`}
                name="description"
                maxLength={200}
                className="pc-input py-1.5 text-xs"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder="例如：群内答疑、翻译与总结小助手"
              />
            </div>

            <div>
              <div className="flex items-center justify-between mb-1">
                <label htmlFor={`${uid}-sys`} className="block text-[11px]" style={{ color: 'var(--text-secondary)' }}>
                  系统提示词（System Prompt，定义人设与回答风格）
                </label>
                <span className="text-[10px]" style={{ color: 'var(--text-muted)' }}>{systemPrompt.length}/4000</span>
              </div>
              <textarea
                id={`${uid}-sys`}
                name="system_prompt"
                rows={3}
                maxLength={4000}
                className="pc-input resize-y text-xs leading-relaxed"
                value={systemPrompt}
                onChange={(e) => setSystemPrompt(e.target.value)}
                placeholder="留空将使用默认简体中文群聊助手提示词…"
              />
            </div>

            <div className="grid sm:grid-cols-2 gap-2.5">
              <div>
                <label htmlFor={`${uid}-tmode`} className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  群聊触发方式
                </label>
                <select
                  id={`${uid}-tmode`}
                  name="trigger_mode"
                  className="pc-input py-1.5 text-xs"
                  value={triggerMode}
                  onChange={(e) => setTriggerMode(e.target.value as GroupLLMBot['trigger_mode'])}
                >
                  <option value="mention_or_slash">@机器人 / 引用回复 / 指令前缀（推荐）</option>
                  <option value="slash_only">仅指令前缀触发</option>
                  <option value="all">响应群内全部文本消息</option>
                </select>
              </div>

              <div>
                <label htmlFor={`${uid}-tprefix`} className="block text-[11px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  快捷触发指令前缀（选填，如 /ai）
                </label>
                <input
                  id={`${uid}-tprefix`}
                  name="trigger_prefix"
                  autoCorrect="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  maxLength={25}
                  className="pc-input py-1.5 text-xs font-mono"
                  value={triggerPrefix}
                  onChange={(e) => setTriggerPrefix(e.target.value)}
                  placeholder="/ai"
                />
              </div>
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-5 gap-2">
              <div>
                <label htmlFor={`${uid}-ctx`} className="block text-[10.5px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  上下文条数
                </label>
                <input
                  id={`${uid}-ctx`}
                  name="context_messages"
                  type="number"
                  min={0}
                  max={30}
                  className="pc-input py-1 px-2 text-xs"
                  value={contextMessages}
                  onChange={(e) => setContextMessages(Number(e.target.value))}
                />
              </div>
              <div>
                <label htmlFor={`${uid}-temp`} className="block text-[10.5px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  Temperature
                </label>
                <input
                  id={`${uid}-temp`}
                  name="temperature"
                  type="number"
                  min={0}
                  max={2}
                  step={0.1}
                  className="pc-input py-1 px-2 text-xs"
                  value={temperature}
                  onChange={(e) => setTemperature(Number(e.target.value))}
                />
              </div>
              <div>
                <label htmlFor={`${uid}-maxt`} className="block text-[10.5px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  最大 Tokens
                </label>
                <input
                  id={`${uid}-maxt`}
                  name="max_tokens"
                  type="number"
                  min={64}
                  max={4096}
                  className="pc-input py-1 px-2 text-xs"
                  value={maxTokens}
                  onChange={(e) => setMaxTokens(Number(e.target.value))}
                />
              </div>
              <div>
                <label htmlFor={`${uid}-daily`} className="block text-[10.5px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  每日限额
                </label>
                <input
                  id={`${uid}-daily`}
                  name="daily_limit"
                  type="number"
                  min={0}
                  max={5000}
                  className="pc-input py-1 px-2 text-xs"
                  value={dailyLimit}
                  onChange={(e) => setDailyLimit(Number(e.target.value))}
                />
              </div>
              <div>
                <label htmlFor={`${uid}-rpm`} className="block text-[10.5px] mb-1" style={{ color: 'var(--text-secondary)' }}>
                  每分限流
                </label>
                <input
                  id={`${uid}-rpm`}
                  name="rate_limit_per_min"
                  type="number"
                  min={1}
                  max={60}
                  className="pc-input py-1 px-2 text-xs"
                  value={rateLimit}
                  onChange={(e) => setRateLimit(Number(e.target.value))}
                />
              </div>
            </div>
          </fieldset>

          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
            <button type="button" className="btn-ghost py-1.5 px-3 text-xs" onClick={() => setModalOpen(false)}>
              取消
            </button>
            <button type="submit" className="btn-primary py-1.5 px-4 text-xs" disabled={saving}>
              {saving ? '保存中…' : editing ? '保存配置' : '添加大模型机器人'}
            </button>
          </div>
        </form>
      </Modal>
    </div>
  );
};
