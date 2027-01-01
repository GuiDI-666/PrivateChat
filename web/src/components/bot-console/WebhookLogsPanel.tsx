import React, { useEffect, useState } from 'react';
import { Activity, ChevronDown, ChevronRight, RefreshCw, RotateCcw, Send } from 'lucide-react';
import { botConsoleService } from '../../services';
import type { BotDeliveryLog, GroupBot } from '../../types';
import { formatTime } from '../../utils';

interface WebhookLogsPanelProps {
  groupId: number;
  bot: GroupBot;
  onToast: (msg: string) => void;
}

export const WebhookLogsPanel: React.FC<WebhookLogsPanelProps> = ({ groupId, bot, onToast }) => {
  const [logs, setLogs] = useState<BotDeliveryLog[]>([]);
  const [loading, setLoading] = useState(false);
  const [expandedId, setExpandedId] = useState<number | null>(null);
  const [busyId, setBusyId] = useState<number | 'ping' | null>(null);

  const load = async () => {
    if (bot.is_builtin) {
      setLogs([]);
      return;
    }
    setLoading(true);
    try {
      const res = await botConsoleService.listBotDeliveries(groupId, bot.id, 50);
      setLogs(res.deliveries || []);
    } catch (err: any) {
      onToast(err.message || '加载投递日志失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, [groupId, bot.id]);

  const sendPing = async () => {
    setBusyId('ping');
    try {
      const res = await botConsoleService.testBotWebhook(groupId, bot.id);
      if (res.delivery.success) {
        onToast(`Ping 成功：HTTP ${res.delivery.status_code} · ${res.delivery.latency_ms}ms`);
      } else {
        onToast(`Ping 失败：${res.delivery.error_msg || `HTTP ${res.delivery.status_code}`}`);
      }
      await load();
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setBusyId(null);
    }
  };

  const replay = async (log: BotDeliveryLog) => {
    setBusyId(log.id);
    try {
      const res = await botConsoleService.replayDelivery(groupId, bot.id, log.id);
      if (res.delivery.success) {
        onToast(`重放成功：HTTP ${res.delivery.status_code} · ${res.delivery.latency_ms}ms`);
      } else {
        onToast(`重放失败：${res.delivery.error_msg || `HTTP ${res.delivery.status_code}`}`);
      }
      await load();
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setBusyId(null);
    }
  };

  if (bot.is_builtin) {
    return (
      <div className="rounded-2xl border p-8 text-center text-xs" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)', color: 'var(--text-muted)' }}>
        内置群小助手在服务端本地运行，不产生外部 Webhook 投递记录。请切换到任意外部机器人查看。
      </div>
    );
  }

  return (
    <div className="rounded-2xl border p-4 space-y-3" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-sm font-semibold m-0 flex items-center gap-1.5">
            <Activity size={14} style={{ color: 'var(--brand)' }} />
            Webhook 投递日志（保留最近 50 条）
          </h3>
          <div className="text-[11px] font-mono mt-0.5" style={{ color: 'var(--text-muted)' }}>
            目标地址：{bot.webhook_url || '未配置（当前仅使用 /ws/bot 长连接）'}
          </div>
        </div>
        <div className="flex items-center gap-2">
          {bot.webhook_url && (
            <button type="button" className="btn-primary text-xs py-1.5 px-3 inline-flex items-center gap-1" disabled={busyId !== null} onClick={sendPing}>
              <Send size={12} />{busyId === 'ping' ? '探测中…' : '发送 Ping 测试'}
            </button>
          )}
          <button type="button" className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1" disabled={loading} onClick={load}>
            <RefreshCw size={12} />刷新
          </button>
        </div>
      </div>

      <div
        tabIndex={0}
        role="region"
        aria-label="Webhook 投递日志表"
        className="overflow-auto max-h-[60vh] rounded-xl border scroller"
        style={{ borderColor: 'var(--border-subtle)' }}
      >
        <table className="w-full text-xs border-collapse">
          <thead style={{ position: 'sticky', top: 0, zIndex: 1, background: 'var(--bg-panel)' }}>
            <tr className="text-left border-b" style={{ borderColor: 'var(--border-subtle)', color: 'var(--text-secondary)' }}>
              <th className="py-2 px-3 w-8" aria-label="展开载荷" />
              <th className="py-2 px-3">事件类型</th>
              <th className="py-2 px-3">结果</th>
              <th className="py-2 px-3">耗时 / 尝试</th>
              <th className="py-2 px-3">时间</th>
              <th className="py-2 px-3">备注 / 错误</th>
              <th className="py-2 px-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            {loading ? (
              <tr>
                <td colSpan={7} className="py-8 text-center" style={{ color: 'var(--text-muted)' }}>正在加载投递日志…</td>
              </tr>
            ) : logs.length === 0 ? (
              <tr>
                <td colSpan={7} className="py-8 text-center" style={{ color: 'var(--text-muted)' }}>暂无投递记录</td>
              </tr>
            ) : (
              logs.map((d) => {
                const expanded = expandedId === d.id;
                let prettyPayload = d.payload_json || '';
                if (expanded && prettyPayload) {
                  try {
                    prettyPayload = JSON.stringify(JSON.parse(prettyPayload), null, 2);
                  } catch {
                    // keep raw
                  }
                }
                return (
                  <React.Fragment key={d.id}>
                    <tr className="border-b" style={{ borderColor: 'var(--border-subtle)' }}>
                      <td className="py-2 px-2">
                        <button
                          type="button"
                          className="p-1 border-0 bg-transparent cursor-pointer"
                          style={{ color: 'var(--text-muted)' }}
                          aria-expanded={expanded}
                          aria-label="查看请求载荷"
                          onClick={() => setExpandedId(expanded ? null : d.id)}
                        >
                          {expanded ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                        </button>
                      </td>
                      <td className="py-2 px-3 font-mono font-semibold">{d.event}</td>
                      <td className="py-2 px-3">
                        <span
                          className="font-mono text-[11px] font-semibold px-1.5 py-0.5 rounded"
                          style={{
                            background: d.success ? 'rgba(22,163,74,0.12)' : 'rgba(220,38,38,0.12)',
                            color: d.success ? '#16a34a' : 'var(--danger)',
                          }}
                        >
                          {d.status_code > 0 ? `HTTP ${d.status_code}` : '网络错误'}
                        </span>
                      </td>
                      <td className="py-2 px-3 font-mono" style={{ color: 'var(--text-secondary)' }}>
                        {d.latency_ms}ms · {d.attempts}次
                      </td>
                      <td className="py-2 px-3" style={{ color: 'var(--text-muted)' }}>{formatTime(d.created_at)}</td>
                      <td className="py-2 px-3 max-w-[240px] truncate" style={{ color: d.error_msg ? 'var(--danger)' : 'var(--text-muted)' }} title={d.error_msg}>
                        {d.error_msg || d.delivery_id}
                      </td>
                      <td className="py-2 px-3 text-right">
                        {bot.webhook_url && (
                          d.event === 'card.action' ? (
                            <span
                              className="inline-block text-[10.5px] px-2 py-0.5 rounded"
                              style={{ background: 'var(--bg-input)', color: 'var(--text-muted)' }}
                              title="互动卡片回调涉及点击者隐私与脱敏口令，禁止从控制台重放"
                            >
                              隐私保护禁重放
                            </span>
                          ) : (
                            <button
                              type="button"
                              className="btn-ghost text-[11px] py-1 px-2 inline-flex items-center gap-1"
                              disabled={busyId !== null}
                              onClick={() => replay(d)}
                            >
                              <RotateCcw size={11} />
                              {busyId === d.id ? '重放中…' : '重放'}
                            </button>
                          )
                        )}
                      </td>
                    </tr>
                    {expanded && (
                      <tr style={{ background: 'var(--bg-panel)' }}>
                        <td colSpan={7} className="p-3">
                          <div className="text-[11px] font-semibold mb-1" style={{ color: 'var(--text-secondary)' }}>
                            投递载荷（Delivery ID: <code>{d.delivery_id}</code> · URL: <code>{d.target_url}</code>）
                          </div>
                          <pre className="text-[11px] font-mono p-2.5 rounded-lg border overflow-x-auto max-h-60 scroller m-0" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
                            {prettyPayload || '（旧版本日志未记录原始载荷）'}
                          </pre>
                        </td>
                      </tr>
                    )}
                  </React.Fragment>
                );
              })
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
};
