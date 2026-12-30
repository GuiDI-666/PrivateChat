import React, { useEffect, useMemo, useState } from 'react';
import { Code2, Copy, Eye, EyeOff, KeyRound, Play, Terminal } from 'lucide-react';
import { botConsoleService } from '../../services';
import type { BotOpenAPIResponse } from '../../services/botConsoleService';
import type { GroupBot } from '../../types';
import { copyTextToClipboard } from '../../utils';

interface ApiEndpointDef {
  id: string;
  category: string;
  method: 'GET' | 'POST' | 'PATCH' | 'PUT' | 'DELETE';
  path: string;
  title: string;
  perm?: string;
  sampleBody?: Record<string, unknown>;
}

const API_CATALOG: ApiEndpointDef[] = [
  // 基础与群资料
  { id: 'me', category: '基础与群资料', method: 'GET', path: '/api/bot/v1/me', title: '获取当前 Bot 身份与权限' },
  { id: 'group_get', category: '基础与群资料', method: 'GET', path: '/api/bot/v1/group', title: '获取所属群信息' },
  { id: 'group_patch', category: '基础与群资料', method: 'PATCH', path: '/api/bot/v1/group', title: '修改群简介/欢迎语/全员禁言', perm: 'manage_group', sampleBody: { welcome_msg: '欢迎新成员加入！', mute_all: false } },
  // 群积分体系
  { id: 'pts_lb', category: '群积分体系（统一账本）', method: 'GET', path: '/api/bot/v1/points?limit=20', title: '群积分排行榜与汇总', perm: 'manage_points / read_members' },
  { id: 'pts_user', category: '群积分体系（统一账本）', method: 'GET', path: '/api/bot/v1/points/2?logs_limit=10', title: '查询指定成员积分与流水', perm: 'manage_points / read_members' },
  { id: 'pts_adjust', category: '群积分体系（统一账本）', method: 'POST', path: '/api/bot/v1/points/2/adjust', title: '原子增减指定成员积分（含幂等去重）', perm: 'manage_points', sampleBody: { delta: 20, reason: '周末活动奖励', allow_negative: false, idempotency_key: 'demo_reward_01', notify: false } },
  { id: 'pts_set', category: '群积分体系（统一账本）', method: 'PUT', path: '/api/bot/v1/points/2', title: '直接设置成员积分余额', perm: 'manage_points', sampleBody: { points: 100, reason: '新赛季基线重置' } },
  { id: 'pts_batch', category: '群积分体系（统一账本）', method: 'POST', path: '/api/bot/v1/points/batch-adjust', title: '批量发放/扣除成员积分', perm: 'manage_points', sampleBody: { user_ids: [1, 2], delta: 10, reason: '全群节日福利', idempotency_key: 'batch_01' } },
  { id: 'pts_logs', category: '群积分体系（统一账本）', method: 'GET', path: '/api/bot/v1/points/logs?limit=20', title: '查询本群积分变更流水', perm: 'manage_points / read_members' },
  // 消息与互动卡片
  { id: 'send_msg', category: '消息与互动卡片', method: 'POST', path: '/api/bot/v1/send_msg', title: '发送文本/骰子/猜拳消息', perm: 'send_msg', sampleBody: { kind: 'text', message: '来自 Open API v1 调试台的问候！' } },
  { id: 'send_card', category: '消息与互动卡片', method: 'POST', path: '/api/bot/v1/send_card', title: '发送交互式消息卡片', perm: 'send_msg', sampleBody: { title: '调试台发送的卡片', theme: 'info', header_tag: 'API Explorer', progress: { label: '示例进度', value: 2, max: 5, show_percent: true }, actions: [{ id: 'ok', label: '确认', style: 'primary', type: 'callback', value: 'ok' }] } },
  { id: 'upd_card', category: '消息与互动卡片', method: 'PATCH', path: '/api/bot/v1/cards/1', title: '原地更新已发送的卡片', perm: 'send_msg', sampleBody: { title: '卡片已更新', theme: 'success', status_text: '通过 PATCH 接口实时刷新', disabled: true } },
  { id: 'list_msgs', category: '消息与互动卡片', method: 'GET', path: '/api/bot/v1/messages?limit=20', title: '拉取近期 24h 群消息上下文', perm: 'read_messages' },
  { id: 'recall_msg', category: '消息与互动卡片', method: 'POST', path: '/api/bot/v1/recall_msg', title: '撤回指定消息', perm: 'recall_msg', sampleBody: { message_id: 1 } },
  { id: 'llm_chat', category: '消息与互动卡片', method: 'POST', path: '/api/bot/v1/llm/chat', title: '调用本群大模型对话接口', perm: 'use_llm', sampleBody: { prompt: '请用一句话总结当前群聊讨论的重点', include_group_context: true, context_limit: 8 } },
  // 群治理与风控
  { id: 'members', category: '群治理与风控', method: 'GET', path: '/api/bot/v1/group_members', title: '获取成员列表与实时在线状态', perm: 'read_members' },
  { id: 'mute', category: '群治理与风控', method: 'POST', path: '/api/bot/v1/mute', title: '禁言或解除禁言普通成员', perm: 'mute', sampleBody: { user_id: 2, mute_mins: 10, reason: '刷屏提醒' } },
  { id: 'kick', category: '群治理与风控', method: 'POST', path: '/api/bot/v1/kick', title: '踢出普通成员（可选拉黑）', perm: 'kick', sampleBody: { user_id: 2, ban: false, reason: '违反群规' } },
  { id: 'bans', category: '群治理与风控', method: 'GET', path: '/api/bot/v1/bans', title: '查看群黑名单列表', perm: 'kick' },
  { id: 'member_patch', category: '群治理与风控', method: 'PATCH', path: '/api/bot/v1/member', title: '修改普通成员群名片/头衔', perm: 'manage_members', sampleBody: { user_id: 2, card_name: '荣誉车手', title: 'MVP' } },
  { id: 'join_reqs', category: '群治理与风控', method: 'GET', path: '/api/bot/v1/join_requests', title: '查看待审批入群申请', perm: 'manage_requests' },
  { id: 'anns', category: '群治理与风控', method: 'GET', path: '/api/bot/v1/announcements', title: '获取群公告列表' },
  { id: 'files', category: '群治理与风控', method: 'GET', path: '/api/bot/v1/files', title: '获取群文件列表与配额占用' },
  // 群活动与 Bot KV
  { id: 'checkin', category: '活动与 Bot KV 存储', method: 'GET', path: '/api/bot/v1/checkin', title: '获取每日群签到概况' },
  { id: 'kv_list', category: '活动与 Bot KV 存储', method: 'GET', path: '/api/bot/v1/kv?limit=50', title: '列出 Bot KV 所有键值' },
  { id: 'kv_set', category: '活动与 Bot KV 存储', method: 'PUT', path: '/api/bot/v1/kv/demo_key', title: '写入/更新 Bot KV 键值', sampleBody: { value: { count: 1, tag: 'test' } } },
  { id: 'kv_del', category: '活动与 Bot KV 存储', method: 'DELETE', path: '/api/bot/v1/kv/demo_key', title: '删除指定 Bot KV 键' },
];

const METHOD_COLOR: Record<string, string> = {
  GET: '#16a34a',
  POST: '#2563eb',
  PATCH: '#d97706',
  PUT: '#7c3aed',
  DELETE: '#dc2626',
};

interface ApiExplorerPanelProps {
  bot: GroupBot;
  onToast: (msg: string) => void;
}

export const ApiExplorerPanel: React.FC<ApiExplorerPanelProps> = ({ bot, onToast }) => {
  const [selectedId, setSelectedId] = useState(API_CATALOG[0].id);
  const [token, setToken] = useState(() => botConsoleService.getSessionBotToken(bot.id));
  const [showToken, setShowToken] = useState(false);
  const [method, setMethod] = useState<ApiEndpointDef['method']>(API_CATALOG[0].method);
  const [path, setPath] = useState(API_CATALOG[0].path);
  const [body, setBody] = useState('');
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<BotOpenAPIResponse | null>(null);
  const [codeLang, setCodeLang] = useState<'curl' | 'python' | 'node'>('curl');

  useEffect(() => {
    setToken(botConsoleService.getSessionBotToken(bot.id));
    setResult(null);
  }, [bot.id]);

  const categories = useMemo(() => {
    const map = new Map<string, ApiEndpointDef[]>();
    for (const ep of API_CATALOG) {
      const list = map.get(ep.category) || [];
      list.push(ep);
      map.set(ep.category, list);
    }
    return Array.from(map.entries());
  }, []);

  const pickEndpoint = (ep: ApiEndpointDef) => {
    setSelectedId(ep.id);
    setMethod(ep.method);
    setPath(ep.path);
    setBody(ep.sampleBody ? JSON.stringify(ep.sampleBody, null, 2) : '');
    setResult(null);
  };

  const runRequest = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!token.trim()) {
      onToast('请先填入当前机器人的 Bearer Token（可在「总览与配置」重置获取）');
      return;
    }
    botConsoleService.setSessionBotToken(bot.id, token);
    setRunning(true);
    try {
      const res = await botConsoleService.invokeBotOpenAPI({ token, method, path, body });
      setResult(res);
    } catch (err: any) {
      onToast(err.message || '请求失败');
    } finally {
      setRunning(false);
    }
  };

  const snippet = useMemo(
    () =>
      botConsoleService.buildCodeSnippet({
        lang: codeLang,
        method,
        path,
        body,
        origin: window.location.origin,
      }),
    [codeLang, method, path, body],
  );

  return (
    <div className="grid grid-cols-1 xl:grid-cols-12 gap-4 items-start">
      {/* Left Endpoint Catalog */}
      <div
        className="xl:col-span-4 rounded-2xl border p-3 space-y-3 max-h-[75vh] overflow-y-auto scroller"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="text-xs font-semibold px-1 flex items-center gap-1.5">
          <Terminal size={13} style={{ color: 'var(--brand)' }} />
          Open API v1 端点目录（{API_CATALOG.length}）
        </div>
        {categories.map(([cat, list]) => (
          <div key={cat} className="space-y-1">
            <div className="text-[11px] font-semibold px-1.5 pt-1" style={{ color: 'var(--text-muted)' }}>
              {cat}
            </div>
            {list.map((ep) => {
              const active = ep.id === selectedId;
              return (
                <button
                  key={ep.id}
                  type="button"
                  onClick={() => pickEndpoint(ep)}
                  className="w-full text-left px-2.5 py-2 rounded-xl border transition cursor-pointer flex items-start gap-2"
                  style={{
                    background: active ? 'var(--brand-soft)' : 'transparent',
                    borderColor: active ? 'var(--brand)' : 'transparent',
                  }}
                >
                  <span
                    className="font-mono text-[10px] font-bold px-1.5 py-0.5 rounded shrink-0 mt-0.5"
                    style={{ background: 'var(--bg-panel)', color: METHOD_COLOR[ep.method] || 'var(--brand)' }}
                  >
                    {ep.method}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="text-xs font-medium truncate">{ep.title}</div>
                    <div className="text-[10.5px] font-mono truncate" style={{ color: 'var(--text-muted)' }}>
                      {ep.path}
                    </div>
                  </div>
                </button>
              );
            })}
          </div>
        ))}
      </div>

      {/* Right Runner & Code Generator */}
      <div className="xl:col-span-8 space-y-4">
        <form
          onSubmit={runRequest}
          className="rounded-2xl border p-4 space-y-3"
          style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
        >
          {/* Bearer Token Input */}
          <div>
            <label htmlFor="api-exp-token" className="block text-xs font-medium mb-1">
              <KeyRound size={12} className="inline mr-1" />
              Bot Bearer Token（仅缓存在当前浏览器标签页，关闭即清）
            </label>
            <div className="flex items-center gap-1.5">
              <input
                id="api-exp-token"
                type={showToken ? 'text' : 'password'}
                autoCorrect="off"
                spellCheck={false}
                className="pc-input text-xs py-1.5 font-mono flex-1"
                placeholder="粘贴该机器人的 API Token（新建或重置后将自动填入）"
                value={token}
                onChange={(e) => {
                  setToken(e.target.value);
                  botConsoleService.setSessionBotToken(bot.id, e.target.value);
                }}
              />
              <button
                type="button"
                className="btn-ghost p-2"
                aria-label={showToken ? '隐藏 Token' : '显示 Token'}
                aria-pressed={showToken}
                onClick={() => setShowToken((v) => !v)}
              >
                {showToken ? <EyeOff size={14} /> : <Eye size={14} />}
              </button>
            </div>
          </div>

          {/* Method + Path + Send */}
          <div className="flex flex-wrap gap-2">
            <select
              aria-label="HTTP Method"
              className="pc-input text-xs py-1.5 font-mono w-24 font-bold"
              value={method}
              onChange={(e) => setMethod(e.target.value as any)}
            >
              <option value="GET">GET</option>
              <option value="POST">POST</option>
              <option value="PATCH">PATCH</option>
              <option value="PUT">PUT</option>
              <option value="DELETE">DELETE</option>
            </select>
            <input
              aria-label="API Path"
              autoCorrect="off"
              spellCheck={false}
              className="pc-input text-xs py-1.5 font-mono flex-1 min-w-[220px]"
              value={path}
              onChange={(e) => setPath(e.target.value)}
            />
            <button type="submit" className="btn-primary text-xs py-1.5 px-4 inline-flex items-center gap-1.5" disabled={running}>
              <Play size={12} />
              {running ? '请求中…' : '发送真实请求'}
            </button>
          </div>

          {method !== 'GET' && method !== 'DELETE' && (
            <div>
              <label htmlFor="api-exp-body" className="block text-xs font-medium mb-1">Request JSON Body</label>
              <textarea
                id="api-exp-body"
                rows={7}
                spellCheck={false}
                className="pc-input text-xs font-mono resize-y"
                value={body}
                onChange={(e) => setBody(e.target.value)}
              />
            </div>
          )}

          {/* Response Viewer */}
          {result && (
            <div className="space-y-1.5 pt-1">
              <div className="flex items-center justify-between text-xs">
                <span className="font-semibold">响应结果</span>
                <div className="flex items-center gap-2">
                  <span
                    className="font-mono font-bold px-2 py-0.5 rounded"
                    style={{
                      background: result.ok ? 'rgba(22,163,74,0.12)' : 'rgba(220,38,38,0.12)',
                      color: result.ok ? '#16a34a' : 'var(--danger)',
                    }}
                  >
                    HTTP {result.status}
                  </span>
                  <span className="font-mono text-[11px]" style={{ color: 'var(--text-muted)' }}>
                    {result.latencyMs} ms
                  </span>
                </div>
              </div>
              <pre
                className="text-xs font-mono p-3 rounded-xl border overflow-x-auto max-h-72 scroller m-0"
                style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
              >
                {typeof result.data === 'string' ? result.data : JSON.stringify(result.data, null, 2)}
              </pre>
            </div>
          )}
        </form>

        {/* Code Snippet Generator */}
        <div
          className="rounded-2xl border p-4 space-y-2.5"
          style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
        >
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <span className="text-xs font-semibold inline-flex items-center gap-1.5">
              <Code2 size={13} style={{ color: 'var(--brand)' }} />调用代码示例
            </span>
            <div className="flex items-center gap-1.5">
              {(['curl', 'python', 'node'] as const).map((lang) => (
                <button
                  key={lang}
                  type="button"
                  className={codeLang === lang ? 'btn-primary text-[11px] py-0.5 px-2' : 'btn-ghost text-[11px] py-0.5 px-2'}
                  onClick={() => setCodeLang(lang)}
                >
                  {lang === 'curl' ? 'cURL' : lang === 'python' ? 'Python 3' : 'Node.js'}
                </button>
              ))}
              <button
                type="button"
                className="btn-ghost text-[11px] py-0.5 px-2 inline-flex items-center gap-1"
                onClick={async () => {
                  if (await copyTextToClipboard(snippet)) onToast('已复制示例代码');
                }}
              >
                <Copy size={11} />复制
              </button>
            </div>
          </div>
          <pre
            className="text-[11px] font-mono p-3 rounded-xl border overflow-x-auto m-0"
            style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)', color: 'var(--text-secondary)' }}
          >
            {snippet}
          </pre>
        </div>
      </div>
    </div>
  );
};
