import React, { useEffect, useRef, useState } from 'react';
import { BarChart3, CalendarCheck2, Gift, Plus, Trash2, Trophy } from 'lucide-react';
import { activityService } from '../services';
import type { CheckinOverview, Group, GroupPointsOverview, GroupRaffle, Poll } from '../types';
import { formatTime } from '../utils';
import { Avatar } from './Avatar';
import { useDialogs } from './Dialogs';

interface GroupActivitiesTabProps {
  group: Group;
  currentUserId: number;
  isAdmin: boolean;
  activitiesVersion?: number;
  onToast: (msg: string) => void;
}

export const GroupActivitiesTab: React.FC<GroupActivitiesTabProps> = ({
  group,
  currentUserId,
  isAdmin,
  activitiesVersion = 0,
  onToast,
}) => {
  const [sub, setSub] = useState<'checkin' | 'polls' | 'raffles'>('checkin');

  return (
    <div className="space-y-3 text-xs">
      <div className="flex p-1 rounded-lg" style={{ background: 'var(--bg-input)' }}>
        {(
          [
            ['checkin', '群签到', CalendarCheck2],
            ['polls', '群投票', BarChart3],
            ['raffles', '群抽奖', Gift],
          ] as const
        ).map(([k, label, Icon]) => (
          <button
            key={k}
            type="button"
            onClick={() => setSub(k)}
            className="flex-1 py-1.5 rounded-md border-0 cursor-pointer flex items-center justify-center gap-1 font-medium"
            style={{
              background: sub === k ? 'var(--bg-elevated)' : 'transparent',
              color: sub === k ? 'var(--brand)' : 'var(--text-secondary)',
            }}
          >
            <Icon size={13} />
            <span>{label}</span>
          </button>
        ))}
      </div>

      {sub === 'checkin' && (
        <CheckinPanel groupId={group.id} version={activitiesVersion} onToast={onToast} />
      )}
      {sub === 'polls' && (
        <PollsPanel
          groupId={group.id}
          currentUserId={currentUserId}
          isAdmin={isAdmin}
          version={activitiesVersion}
          onToast={onToast}
        />
      )}
      {sub === 'raffles' && (
        <RafflesPanel
          groupId={group.id}
          currentUserId={currentUserId}
          isAdmin={isAdmin}
          version={activitiesVersion}
          onToast={onToast}
        />
      )}
    </div>
  );
};

/* ---------------- Check-in ---------------- */
const CheckinPanel: React.FC<{
  groupId: number;
  version: number;
  onToast: (m: string) => void;
}> = ({ groupId, version, onToast }) => {
  const [ov, setOv] = useState<CheckinOverview | null>(null);
  const [ptsOv, setPtsOv] = useState<GroupPointsOverview | null>(null);
  const [note, setNote] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const loadSeqRef = useRef(0);

  const load = () => {
    const seq = ++loadSeqRef.current;
    Promise.all([
      activityService.getCheckinOverview(groupId),
      activityService.getGroupPoints(groupId, 20).catch(() => null),
    ])
      .then(([res, pts]) => {
        if (loadSeqRef.current === seq) {
          setOv(res);
          if (pts) setPtsOv(pts);
        }
      })
      .catch(() => {});
  };

  useEffect(() => {
    load();
  }, [groupId, version]);

  const doCheckin = async () => {
    setSubmitting(true);
    try {
      const res = await activityService.doCheckin(groupId, note.trim());
      setNote('');
      load();
      onToast(`签到成功！连续 ${res.entry.streak} 天，获得 +${res.entry.earned_points} 积分`);
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="space-y-3">
      <div
        className="rounded-xl p-3.5 border space-y-2.5"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="flex items-center justify-between">
          <span className="font-semibold flex items-center gap-1.5">
            <CalendarCheck2 size={14} style={{ color: 'var(--brand)' }} />
            今日打卡 · {ov?.today || ''}
          </span>
          {ov?.my_stats && (
            <span className="text-[11px]" style={{ color: 'var(--brand)' }}>
              {ov.my_stats.points} 积分
            </span>
          )}
        </div>
        {ov?.my_stats && (
          <div className="text-[11px]" style={{ color: 'var(--text-secondary)' }}>
            累计签到 <strong>{ov.my_stats.total_days}</strong> 天 · 当前连续 <strong>{ov.my_stats.streak}</strong> 天
          </div>
        )}
        {ov?.checked_in ? (
          <div
            className="text-center py-2 rounded-lg text-xs font-medium"
            style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
          >
            今日已签到 ✓
          </div>
        ) : (
          <form
            className="space-y-2"
            onSubmit={(e) => {
              e.preventDefault();
              if (!submitting) doCheckin();
            }}
          >
            <input
              className="pc-input py-1.5 text-xs"
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="附一句打卡心情（可选，按 Enter 直接签到）"
              maxLength={40}
            />
            <button type="submit" className="btn-primary w-full" disabled={submitting}>
              {submitting ? '签到中…' : '立即签到'}
            </button>
          </form>
        )}
      </div>

      <div
        className="rounded-xl p-3 border space-y-2"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="font-semibold">今日已签到（{ov?.today_list.length || 0}）</div>
        {!ov || ov.today_list.length === 0 ? (
          <div className="text-[11px] py-2" style={{ color: 'var(--text-muted)' }}>抢沙发成为今天第一位签到成员吧！</div>
        ) : (
          <div className="space-y-1.5">
            {ov.today_list.map((e, i) => (
              <div key={e.user_id} className="flex items-center gap-2 text-[11px]">
                <span className="w-4 text-center font-mono" style={{ color: 'var(--text-muted)' }}>{i + 1}</span>
                <Avatar name={e.nickname} url={e.avatar_url} size={22} seed={e.user_id} />
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium">
                    {e.nickname} <span style={{ color: 'var(--brand)' }}>+{e.earned_points}</span>
                  </div>
                  {e.note && <div className="truncate text-[10px]" style={{ color: 'var(--text-muted)' }}>{e.note}</div>}
                </div>
                <span className="text-[10px] shrink-0" style={{ color: 'var(--text-muted)' }}>连签{e.streak}天</span>
              </div>
            ))}
          </div>
        )}
      </div>

      <div
        className="rounded-xl p-3 border space-y-2"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="font-semibold flex items-center justify-between gap-1.5">
          <span className="flex items-center gap-1.5">
            <Trophy size={13} style={{ color: 'var(--warn)' }} />
            群积分排行榜
          </span>
          {ptsOv && (
            <span className="text-[10px] font-normal" style={{ color: 'var(--text-muted)' }}>
              全群累计 {ptsOv.total_points} 分
            </span>
          )}
        </div>
        {!ov || ov.leaderboard.length === 0 ? (
          <div className="text-[11px] py-2" style={{ color: 'var(--text-muted)' }}>暂无排行数据</div>
        ) : (
          <div className="space-y-1.5">
            {ov.leaderboard.map((item, i) => (
              <div key={item.user_id} className="flex items-center justify-between gap-2 text-[11px]">
                <div className="flex items-center gap-2 min-w-0">
                  <span
                    className="w-4 text-center font-semibold"
                    style={{ color: i < 3 ? 'var(--warn)' : 'var(--text-muted)' }}
                  >
                    {i + 1}
                  </span>
                  <span className="truncate">{item.nickname}</span>
                </div>
                <span className="shrink-0" style={{ color: 'var(--text-secondary)' }}>
                  {item.points} 分{item.total_days > 0 ? ` · 签${item.total_days}天` : ''}
                </span>
              </div>
            ))}
          </div>
        )}
      </div>

      {ptsOv && ptsOv.logs.length > 0 && (
        <div
          className="rounded-xl p-3 border space-y-2"
          style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
        >
          <div className="font-semibold text-[11px]">最近积分变动流水</div>
          <div className="space-y-1.5 max-h-48 overflow-y-auto scroller">
            {ptsOv.logs.slice(0, 15).map((log) => (
              <div
                key={log.id}
                className="flex items-start justify-between gap-2 text-[10px] pb-1.5 border-b last:border-b-0 last:pb-0"
                style={{ borderColor: 'var(--border-subtle)' }}
              >
                <div className="min-w-0">
                  <div className="truncate font-medium" style={{ color: 'var(--text-primary)' }}>
                    {log.nickname}
                    <span className="ml-1 px-1 py-0.5 rounded text-[9px]" style={{ background: 'var(--bg-panel)', color: 'var(--text-muted)' }}>
                      {log.source === 'checkin' ? '签到' : log.source === 'admin' ? '管理员' : '机器人'}
                    </span>
                  </div>
                  <div className="truncate" style={{ color: 'var(--text-muted)' }}>
                    {log.reason || log.operator_name} · 余额 {log.balance_after}
                  </div>
                </div>
                <span
                  className="shrink-0 font-semibold font-mono"
                  style={{ color: log.delta >= 0 ? 'var(--success)' : 'var(--danger)' }}
                >
                  {log.delta >= 0 ? `+${log.delta}` : log.delta}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
};

/* ---------------- Persistent Polls ---------------- */
const PollsPanel: React.FC<{
  groupId: number;
  currentUserId: number;
  isAdmin: boolean;
  version: number;
  onToast: (m: string) => void;
}> = ({ groupId, currentUserId, isAdmin, version, onToast }) => {
  const [polls, setPolls] = useState<Poll[]>([]);
  const [showForm, setShowForm] = useState(false);
  const [question, setQuestion] = useState('');
  const [opts, setOpts] = useState<string[]>(['', '']);
  const [multi, setMulti] = useState(false);
  const [anon, setAnon] = useState(false);
  const [expiresHours, setExpiresHours] = useState(24);
  const [creating, setCreating] = useState(false);
  const loadSeqRef = useRef(0);
  const dialogs = useDialogs();

  const load = () => {
    const seq = ++loadSeqRef.current;
    activityService.listPolls(groupId)
      .then((d) => {
        if (loadSeqRef.current === seq) setPolls(d.polls || []);
      })
      .catch(() => {});
  };

  useEffect(() => {
    load();
  }, [groupId, version]);

  const createPoll = async (e: React.FormEvent) => {
    e.preventDefault();
    if (creating) return;
    const cleanOpts = opts.map((s) => s.trim()).filter(Boolean);
    if (!question.trim() || cleanOpts.length < 2) {
      onToast('请填写主题和至少 2 个选项');
      return;
    }
    setCreating(true);
    try {
      await activityService.createPoll(groupId, {
        question: question.trim(),
        options: cleanOpts,
        multi_select: multi,
        anonymous: anon,
        expires_hours: Number(expiresHours),
      });
      setQuestion('');
      setOpts(['', '']);
      setShowForm(false);
      load();
      onToast('群投票已发布到群聊');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setCreating(false);
    }
  };

  const vote = async (poll: Poll, optIdx: number) => {
    if (poll.closed) return;
    let next: number[];
    if (poll.multi_select) {
      const currentMine = poll.options
        .filter((o) => o.votes?.includes(currentUserId))
        .map((o) => o.index);
      next = currentMine.includes(optIdx)
        ? currentMine.filter((x) => x !== optIdx)
        : [...currentMine, optIdx];
      if (next.length === 0) return;
    } else {
      next = [optIdx];
    }
    try {
      await activityService.voteGroupPoll(groupId, poll.id, next);
      load();
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const closePoll = async (poll: Poll) => {
    const ok = await dialogs.confirm({
      title: '结束投票',
      message: `确定提前结束投票「${poll.question}」？`,
      confirmText: '结束投票',
    });
    if (!ok) return;
    try {
      await activityService.closePoll(groupId, poll.id);
      load();
      onToast('投票已结束');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  return (
    <div className="space-y-3">
      <button type="button" className="btn-primary w-full flex items-center justify-center gap-1" onClick={() => setShowForm((v) => !v)}>
        <Plus size={14} />{showForm ? '收起表单' : '发起群投票'}
      </button>

      {showForm && (
        <form
          onSubmit={createPoll}
          className="rounded-xl p-3 border space-y-2.5"
          style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
        >
          <input className="pc-input" placeholder="投票主题，如：周末团建去哪？" value={question} onChange={(e) => setQuestion(e.target.value)} required />
          <div className="space-y-1.5">
            {opts.map((v, i) => (
              <div key={i} className="flex gap-1">
                <input
                  className="pc-input py-1.5 text-xs flex-1"
                  placeholder={`选项 ${i + 1}`}
                  value={v}
                  onChange={(e) => setOpts((p) => p.map((x, idx) => (idx === i ? e.target.value : x)))}
                />
                {opts.length > 2 && (
                  <button
                    type="button"
                    className="btn-ghost p-1.5"
                    style={{ color: 'var(--danger)' }}
                    onClick={() => setOpts((p) => p.filter((_, idx) => idx !== i))}
                  >
                    <Trash2 size={12} />
                  </button>
                )}
              </div>
            ))}
            {opts.length < 10 && (
              <button type="button" className="btn-ghost w-full py-1 text-[11px]" onClick={() => setOpts((p) => [...p, ''])}>
                + 添加选项
              </button>
            )}
          </div>
          <div className="flex items-center justify-between gap-2 text-[11px] flex-wrap">
            <label className="flex items-center gap-1 cursor-pointer">
              <input type="checkbox" checked={multi} onChange={(e) => setMulti(e.target.checked)} />多选
            </label>
            <label className="flex items-center gap-1 cursor-pointer">
              <input type="checkbox" checked={anon} onChange={(e) => setAnon(e.target.checked)} />匿名
            </label>
            <select className="pc-input py-0.5 px-1.5 text-[11px] w-auto" value={expiresHours} onChange={(e) => setExpiresHours(Number(e.target.value))}>
              <option value={1}>1 小时</option>
              <option value={24}>24 小时</option>
              <option value={168}>7 天</option>
              <option value={0}>不限时</option>
            </select>
          </div>
          <button type="submit" className="btn-primary w-full" disabled={creating}>
            {creating ? '发布中…' : '发布投票'}
          </button>
        </form>
      )}

      {polls.length === 0 ? (
        <div className="text-center py-8 text-xs" style={{ color: 'var(--text-muted)' }}>暂无群投票</div>
      ) : (
        polls.map((poll) => {
          const total = poll.options.reduce((a, o) => a + (o.votes?.length || 0), 0);
          return (
            <div
              key={poll.id}
              className="rounded-xl p-3 border space-y-2"
              style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="font-semibold leading-snug">{poll.question}</div>
                <span
                  className="text-[10px] px-1.5 py-0.5 rounded shrink-0"
                  style={{
                    background: poll.closed ? 'var(--bg-input)' : 'var(--brand-soft)',
                    color: poll.closed ? 'var(--text-muted)' : 'var(--brand)',
                  }}
                >
                  {poll.closed ? '已结束' : poll.multi_select ? '多选' : '单选'}
                </span>
              </div>
              <div className="text-[10px]" style={{ color: 'var(--text-muted)' }}>
                {poll.creator_name} 发起 · {poll.total_voters ?? 0} 人参与{poll.anonymous ? ' · 匿名' : ''}
              </div>
              <div className="space-y-1.5">
                {poll.options.map((opt) => {
                  const cnt = opt.votes?.length || 0;
                  const pct = total > 0 ? Math.round((cnt / total) * 100) : 0;
                  const voted = opt.votes?.includes(currentUserId);
                  return (
                    <button
                      key={opt.index}
                      type="button"
                      disabled={poll.closed}
                      onClick={() => vote(poll, opt.index)}
                      className="w-full text-left px-2.5 py-1.5 rounded-lg border text-xs cursor-pointer relative overflow-hidden disabled:cursor-default"
                      style={{
                        borderColor: voted ? 'var(--brand)' : 'var(--border-subtle)',
                        background: 'var(--bg-main)',
                        color: 'var(--text-primary)',
                      }}
                    >
                      <div className="absolute inset-y-0 left-0 opacity-20" style={{ width: `${pct}%`, background: 'var(--brand)' }} />
                      <div className="relative flex justify-between gap-2">
                        <span>{voted ? '✓ ' : ''}{opt.text}</span>
                        <span style={{ color: 'var(--text-muted)' }}>{cnt} ({pct}%)</span>
                      </div>
                      {!poll.anonymous && opt.voter_names && opt.voter_names.length > 0 && (
                        <div className="relative text-[10px] mt-0.5 truncate" style={{ color: 'var(--text-muted)' }}>
                          {opt.voter_names.join('、')}
                        </div>
                      )}
                    </button>
                  );
                })}
              </div>
              {!poll.closed && (isAdmin || poll.creator_id === currentUserId) && (
                <button type="button" className="btn-ghost w-full py-1 text-[11px]" onClick={() => closePoll(poll)}>
                  结束投票
                </button>
              )}
            </div>
          );
        })
      )}
    </div>
  );
};

/* ---------------- Group Raffles ---------------- */
const RafflesPanel: React.FC<{
  groupId: number;
  currentUserId: number;
  isAdmin: boolean;
  version: number;
  onToast: (m: string) => void;
}> = ({ groupId, currentUserId, isAdmin, version, onToast }) => {
  const [raffles, setRaffles] = useState<GroupRaffle[]>([]);
  const [showForm, setShowForm] = useState(false);
  const [title, setTitle] = useState('');
  const [prize, setPrize] = useState('');
  const [winnerCount, setWinnerCount] = useState(1);
  const [creating, setCreating] = useState(false);
  const loadSeqRef = useRef(0);
  const dialogs = useDialogs();

  const load = () => {
    const seq = ++loadSeqRef.current;
    activityService.listRaffles(groupId)
      .then((d) => {
        if (loadSeqRef.current === seq) setRaffles(d.raffles || []);
      })
      .catch(() => {});
  };

  useEffect(() => {
    load();
  }, [groupId, version]);

  const createRaffle = async (e: React.FormEvent) => {
    e.preventDefault();
    if (creating) return;
    if (!title.trim() || !prize.trim()) {
      onToast('请填写标题和奖品说明');
      return;
    }
    setCreating(true);
    try {
      await activityService.createRaffle(groupId, {
        title: title.trim(),
        prize: prize.trim(),
        winner_count: Number(winnerCount),
      });
      setTitle('');
      setPrize('');
      setWinnerCount(1);
      setShowForm(false);
      load();
      onToast('群抽奖已发布到群聊');
    } catch (err: any) {
      onToast(err.message);
    } finally {
      setCreating(false);
    }
  };

  const joinRaffle = async (r: GroupRaffle) => {
    try {
      await activityService.joinRaffle(groupId, r.id);
      load();
      onToast('参与成功，祝你好运！');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const drawRaffle = async (r: GroupRaffle) => {
    const ok = await dialogs.confirm({
      title: '立即开奖',
      message: `确定对「${r.title}」（当前 ${r.entry_count} 人参与，抽取 ${r.winner_count} 名）执行加密随机开奖？`,
      confirmText: '立即开奖',
    });
    if (!ok) return;
    try {
      await activityService.drawRaffle(groupId, r.id);
      load();
      onToast('开奖完成！结果已同步至群聊');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const cancelRaffle = async (r: GroupRaffle) => {
    const ok = await dialogs.confirm({
      title: '取消抽奖',
      message: `确定取消抽奖「${r.title}」？`,
      confirmText: '取消活动',
      danger: true,
    });
    if (!ok) return;
    try {
      await activityService.cancelRaffle(groupId, r.id);
      load();
      onToast('已取消抽奖');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  return (
    <div className="space-y-3">
      <button type="button" className="btn-primary w-full flex items-center justify-center gap-1" onClick={() => setShowForm((v) => !v)}>
        <Plus size={14} />{showForm ? '收起表单' : '发起群抽奖'}
      </button>

      {showForm && (
        <form
          onSubmit={createRaffle}
          className="rounded-xl p-3 border space-y-2.5"
          style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
        >
          <input className="pc-input" placeholder="抽奖标题，如：周五福利局" value={title} onChange={(e) => setTitle(e.target.value)} required />
          <input className="pc-input" placeholder="奖品说明，如：奶茶券 × 2" value={prize} onChange={(e) => setPrize(e.target.value)} required />
          <label className="flex items-center justify-between text-[11px]">
            <span>中奖人数（1–20）</span>
            <input
              type="number"
              min={1}
              max={20}
              className="pc-input py-1 px-2 w-20 text-xs"
              value={winnerCount}
              onChange={(e) => setWinnerCount(Number(e.target.value))}
            />
          </label>
          <button type="submit" className="btn-primary w-full" disabled={creating}>
            {creating ? '发布中…' : '发布抽奖'}
          </button>
        </form>
      )}

      {raffles.length === 0 ? (
        <div className="text-center py-8 text-xs" style={{ color: 'var(--text-muted)' }}>暂无群抽奖活动</div>
      ) : (
        raffles.map((r) => {
          const joined = r.participants.some((p) => p.user_id === currentUserId);
          return (
            <div
              key={r.id}
              className="rounded-xl p-3 border space-y-2"
              style={{ background: 'var(--bg-elevated)', borderColor: r.status === 'drawn' ? 'var(--warn)' : 'var(--border-subtle)' }}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="font-semibold flex items-center gap-1.5">
                  <Gift size={14} style={{ color: r.status === 'drawn' ? 'var(--warn)' : 'var(--brand)' }} />
                  <span>{r.title}</span>
                </div>
                <span
                  className="text-[10px] px-1.5 py-0.5 rounded shrink-0"
                  style={{
                    background: r.status === 'open' ? 'var(--brand-soft)' : r.status === 'drawn' ? 'rgba(217,119,6,0.16)' : 'var(--bg-input)',
                    color: r.status === 'open' ? 'var(--brand)' : r.status === 'drawn' ? 'var(--warn)' : 'var(--text-muted)',
                  }}
                >
                  {r.status === 'open' ? '进行中' : r.status === 'drawn' ? '已开奖' : '已取消'}
                </span>
              </div>
              <div className="text-[11px]" style={{ color: 'var(--text-secondary)' }}>
                奖品：<strong>{r.prize}</strong> · 抽 {r.winner_count} 人 · {r.entry_count} 人已参与
              </div>

              {r.status === 'open' && r.participants.length > 0 && (
                <div className="flex flex-wrap gap-1">
                  {r.participants.slice(0, 10).map((p) => (
                    <span
                      key={p.user_id}
                      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-full text-[10px] border"
                      style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)', color: 'var(--text-secondary)' }}
                    >
                      <Avatar name={p.nickname} url={p.avatar_url} size={13} seed={p.user_id} />
                      <span className="max-w-[68px] truncate">{p.nickname}</span>
                    </span>
                  ))}
                  {r.participants.length > 10 && (
                    <span className="text-[10px] self-center" style={{ color: 'var(--text-muted)' }}>
                      +{r.participants.length - 10} 人
                    </span>
                  )}
                </div>
              )}

              {r.status === 'drawn' && (
                <div className="p-2 rounded-lg text-[11px] space-y-1" style={{ background: 'rgba(217,119,6,0.12)' }}>
                  <div className="font-semibold" style={{ color: 'var(--warn)' }}>
                    中奖名单（{formatTime(r.drawn_at || r.created_at)}）
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {r.winners.map((w) => (
                      <span key={w.user_id} className="px-2 py-0.5 rounded-full font-medium" style={{ background: 'var(--bg-elevated)' }}>
                        🎉 {w.nickname}
                      </span>
                    ))}
                  </div>
                </div>
              )}

              {r.status === 'open' && (
                <div className="flex gap-1.5 flex-wrap pt-1">
                  {joined ? (
                    <span className="text-[11px] px-2.5 py-1 rounded-lg flex-1 text-center" style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}>
                      已参与 ✓
                    </span>
                  ) : (
                    <button type="button" className="btn-primary flex-1 py-1 text-[11px]" onClick={() => joinRaffle(r)}>
                      参与抽奖
                    </button>
                  )}
                  {(isAdmin || r.creator_id === currentUserId) && (
                    <>
                      <button type="button" className="btn-ghost py-1 px-2 text-[11px]" style={{ color: 'var(--warn)' }} disabled={r.entry_count === 0} onClick={() => drawRaffle(r)}>
                        开奖
                      </button>
                      <button type="button" className="btn-ghost py-1 px-2 text-[11px]" style={{ color: 'var(--danger)' }} onClick={() => cancelRaffle(r)}>
                        取消
                      </button>
                    </>
                  )}
                </div>
              )}
            </div>
          );
        })
      )}
    </div>
  );
};
