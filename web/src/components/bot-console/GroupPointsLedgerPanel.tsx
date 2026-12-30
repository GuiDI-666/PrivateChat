import React, { useEffect, useMemo, useState } from 'react';
import { Award, PlusCircle, RefreshCw, Trophy } from 'lucide-react';
import { botConsoleService } from '../../services';
import type { GroupPointsOverview, MemberPointsItem } from '../../types';
import { formatTime } from '../../utils';
import { Avatar } from '../Avatar';
import { Modal } from '../Modal';

interface GroupPointsLedgerPanelProps {
  groupId: number;
  groupName: string;
  onToast: (msg: string) => void;
}

export const GroupPointsLedgerPanel: React.FC<GroupPointsLedgerPanelProps> = ({
  groupId,
  groupName,
  onToast,
}) => {
  const [data, setData] = useState<GroupPointsOverview | null>(null);
  const [loading, setLoading] = useState(false);
  const [sourceFilter, setSourceFilter] = useState<'all' | 'checkin' | 'bot' | 'admin'>('all');

  const [adjustTarget, setAdjustTarget] = useState<MemberPointsItem | null>(null);
  const [delta, setDelta] = useState('20');
  const [reason, setReason] = useState('');
  const [allowNegative, setAllowNegative] = useState(false);
  const [submitting, setSubmitting] = useState(false);

  const load = async () => {
    setLoading(true);
    try {
      const res = await botConsoleService.getGroupPoints(groupId, 100);
      setData(res);
    } catch (err: any) {
      onToast(err.message || '加载群积分台账失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, [groupId]);

  const filteredLogs = useMemo(() => {
    const list = data?.logs || [];
    if (sourceFilter === 'all') return list;
    return list.filter((l) => l.source === sourceFilter);
  }, [data, sourceFilter]);

  const submitAdjust = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!adjustTarget) return;
    const d = parseInt(delta, 10);
    if (!Number.isFinite(d) || d === 0) {
      onToast('请输入非零整数变动值（正数加分、负数扣分）');
      return;
    }
    setSubmitting(true);
    try {
      const res = await botConsoleService.adjustMemberPoints(groupId, adjustTarget.user_id, {
        delta: d,
        reason: reason.trim() || (d > 0 ? '控制台管理员奖励积分' : '控制台管理员扣除积分'),
        allow_negative: allowNegative,
      });
      onToast(`已调整 ${adjustTarget.nickname} 积分 ${d > 0 ? `+${d}` : d}（最新余额 ${res.points} 分）`);
      setAdjustTarget(null);
      setReason('');
      await load();
    } catch (err: any) {
      onToast(err.message || '调整积分失败');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="space-y-4">
      {/* Summary Header */}
      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <div className="rounded-2xl border p-4" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="text-xs" style={{ color: 'var(--text-muted)' }}>当前群聊（统一积分账本）</div>
          <div className="text-base font-bold mt-1 truncate">{groupName}</div>
        </div>
        <div className="rounded-2xl border p-4" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="text-xs" style={{ color: 'var(--text-muted)' }}>全群累计总积分</div>
          <div className="text-xl font-bold mt-1 font-mono" style={{ color: 'var(--brand)' }}>
            {data?.total_points ?? 0}
          </div>
        </div>
        <div className="rounded-2xl border p-4 flex items-center justify-between" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div>
            <div className="text-xs" style={{ color: 'var(--text-muted)' }}>成员数 / 有分成员</div>
            <div className="text-xl font-bold mt-1 font-mono">
              {data?.total_members ?? 0} <span className="text-xs font-normal" style={{ color: 'var(--text-muted)' }}>/ {data?.active_members ?? 0}</span>
            </div>
          </div>
          <button type="button" className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1" disabled={loading} onClick={load}>
            <RefreshCw size={12} />刷新
          </button>
        </div>
      </div>

      {/* Two-Column Leaderboard + Logs */}
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-4 items-start">
        <div className="xl:col-span-6 rounded-2xl border p-4 space-y-3" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <h3 className="text-sm font-semibold m-0 flex items-center gap-1.5">
            <Trophy size={14} style={{ color: 'var(--warn)' }} />
            群成员积分榜（与每日群签到实时共用）
          </h3>
          <div tabIndex={0} role="region" aria-label="群积分排行榜表" className="overflow-auto max-h-[55vh] rounded-xl border scroller" style={{ borderColor: 'var(--border-subtle)' }}>
            <table className="w-full text-xs border-collapse">
              <thead style={{ position: 'sticky', top: 0, zIndex: 1, background: 'var(--bg-panel)' }}>
                <tr className="text-left border-b" style={{ borderColor: 'var(--border-subtle)', color: 'var(--text-secondary)' }}>
                  <th className="py-2 px-3 w-12">排名</th>
                  <th className="py-2 px-3">成员</th>
                  <th className="py-2 px-3">当前积分</th>
                  <th className="py-2 px-3">签到</th>
                  <th className="py-2 px-3 text-right">管理</th>
                </tr>
              </thead>
              <tbody>
                {(data?.leaderboard || []).map((m) => (
                  <tr key={m.user_id} className="border-b" style={{ borderColor: 'var(--border-subtle)' }}>
                    <td className="py-2 px-3 font-mono font-bold" style={{ color: m.rank <= 3 ? 'var(--warn)' : 'var(--text-muted)' }}>
                      #{m.rank}
                    </td>
                    <td className="py-2 px-3">
                      <div className="flex items-center gap-2">
                        <Avatar name={m.nickname} url={m.avatar_url} size={24} seed={m.user_id} />
                        <div className="min-w-0">
                          <div className="font-medium truncate">{m.card_name || m.nickname}</div>
                          <div className="text-[10px] font-mono" style={{ color: 'var(--text-muted)' }}>UID:{m.user_id}</div>
                        </div>
                      </div>
                    </td>
                    <td className="py-2 px-3 font-mono font-bold" style={{ color: 'var(--brand)' }}>{m.points}</td>
                    <td className="py-2 px-3" style={{ color: 'var(--text-secondary)' }}>
                      {m.total_checkin_days}天 / 连{m.checkin_streak}天
                    </td>
                    <td className="py-2 px-3 text-right">
                      {data?.can_adjust !== false && (
                        <button
                          type="button"
                          className="btn-ghost text-[11px] py-1 px-2 inline-flex items-center gap-1"
                          onClick={() => {
                            setAdjustTarget(m);
                            setDelta('20');
                            setReason('');
                            setAllowNegative(false);
                          }}
                        >
                          <PlusCircle size={11} />调分
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>

        <div className="xl:col-span-6 rounded-2xl border p-4 space-y-3" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-semibold m-0 flex items-center gap-1.5">
              <Award size={14} style={{ color: 'var(--brand)' }} />
              积分变动审计流水
            </h3>
            <div className="flex items-center gap-1">
              {([
                ['all', '全部'],
                ['bot', '机器人'],
                ['checkin', '签到'],
                ['admin', '管理员'],
              ] as const).map(([key, label]) => (
                <button
                  key={key}
                  type="button"
                  className={sourceFilter === key ? 'btn-primary text-[11px] py-0.5 px-2' : 'btn-ghost text-[11px] py-0.5 px-2'}
                  onClick={() => setSourceFilter(key)}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>

          <div tabIndex={0} role="region" aria-label="积分变动流水表" className="overflow-auto max-h-[55vh] rounded-xl border scroller" style={{ borderColor: 'var(--border-subtle)' }}>
            <table className="w-full text-xs border-collapse">
              <thead style={{ position: 'sticky', top: 0, zIndex: 1, background: 'var(--bg-panel)' }}>
                <tr className="text-left border-b" style={{ borderColor: 'var(--border-subtle)', color: 'var(--text-secondary)' }}>
                  <th className="py-2 px-3">成员</th>
                  <th className="py-2 px-3">变动</th>
                  <th className="py-2 px-3">余额</th>
                  <th className="py-2 px-3">来源 / 原因</th>
                  <th className="py-2 px-3">时间</th>
                </tr>
              </thead>
              <tbody>
                {filteredLogs.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="py-8 text-center" style={{ color: 'var(--text-muted)' }}>暂无符合条件的积分流水</td>
                  </tr>
                ) : (
                  filteredLogs.map((l) => (
                    <tr key={l.id} className="border-b" style={{ borderColor: 'var(--border-subtle)' }}>
                      <td className="py-2 px-3 font-medium">{l.nickname}</td>
                      <td className="py-2 px-3 font-mono font-bold" style={{ color: l.delta >= 0 ? '#16a34a' : 'var(--danger)' }}>
                        {l.delta >= 0 ? `+${l.delta}` : l.delta}
                      </td>
                      <td className="py-2 px-3 font-mono">{l.balance_after}</td>
                      <td className="py-2 px-3">
                        <span className="text-[10px] px-1.5 py-0.5 rounded mr-1" style={{ background: 'var(--bg-panel)', color: 'var(--text-muted)' }}>
                          {l.source === 'checkin' ? '签到' : l.source === 'admin' ? '管理员' : '机器人'}
                        </span>
                        <span style={{ color: 'var(--text-secondary)' }}>{l.reason || l.operator_name}</span>
                      </td>
                      <td className="py-2 px-3" style={{ color: 'var(--text-muted)' }}>{formatTime(l.created_at)}</td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      {/* Admin Quick Adjust Modal */}
      <Modal
        open={Boolean(adjustTarget)}
        onClose={() => setAdjustTarget(null)}
        title={`调整成员积分 · ${adjustTarget?.nickname || ''}`}
      >
        <form onSubmit={submitAdjust} className="space-y-3 text-xs">
          <div style={{ color: 'var(--text-secondary)' }}>
            当前余额：<strong className="font-mono">{adjustTarget?.points ?? 0}</strong> 分（UID: {adjustTarget?.user_id}）
          </div>
          <div>
            <label htmlFor="pts-adj-delta" className="block font-medium mb-1">变动值（正数加分，负数扣分）</label>
            <input
              id="pts-adj-delta"
              type="number"
              required
              className="pc-input text-xs py-1.5 font-mono"
              value={delta}
              onChange={(e) => setDelta(e.target.value)}
            />
          </div>
          <div>
            <label htmlFor="pts-adj-reason" className="block font-medium mb-1">变更原因</label>
            <input
              id="pts-adj-reason"
              className="pc-input text-xs py-1.5"
              maxLength={120}
              placeholder="例如：群活动获奖 / 违规扣分"
              value={reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </div>
          <label className="flex items-center gap-2 cursor-pointer">
            <input type="checkbox" checked={allowNegative} onChange={(e) => setAllowNegative(e.target.checked)} />
            <span>允许余额扣为负数</span>
          </label>
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" className="btn-ghost text-xs py-1.5 px-3" onClick={() => setAdjustTarget(null)}>取消</button>
            <button type="submit" className="btn-primary text-xs py-1.5 px-4" disabled={submitting}>{submitting ? '提交中…' : '确认调分'}</button>
          </div>
        </form>
      </Modal>
    </div>
  );
};
