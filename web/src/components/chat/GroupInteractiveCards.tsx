import React, { useState } from 'react';
import { CalendarCheck2, Gift, Trophy } from 'lucide-react';
import type { CheckinCardData, GroupRaffle, Poll } from '../../types';
import { Avatar } from '../Avatar';

export const PollMessageCard: React.FC<{
  poll: Poll;
  currentUserId: number;
  onVote: (optionIndex: number) => void;
}> = React.memo(({ poll, currentUserId, onVote }) => {
  const total = poll.options.reduce((a, o) => a + (o.votes?.length || 0), 0);
  return (
    <div className="min-w-[235px] space-y-2">
      <div className="flex items-center justify-between gap-2">
        <div className="font-semibold text-xs">📊 {poll.question}</div>
        <span
          className="text-[10px] px-1.5 py-0.5 rounded shrink-0"
          style={{ background: 'rgba(13,148,136,0.14)', color: 'var(--brand)' }}
        >
          {poll.closed ? '已结束' : poll.multi_select ? '多选' : '单选'}
        </span>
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
              onClick={() => onVote(opt.index)}
              className="w-full text-left px-2.5 py-1.5 rounded-lg border text-xs cursor-pointer relative overflow-hidden disabled:cursor-default"
              style={{
                borderColor: voted ? 'var(--brand)' : 'var(--border-subtle)',
                background: 'var(--bg-elevated)',
                color: 'var(--text-primary)',
              }}
            >
              <div
                className="absolute inset-y-0 left-0 opacity-20"
                style={{ width: `${pct}%`, background: 'var(--brand)' }}
              />
              <div className="relative flex justify-between gap-2">
                <span>
                  {voted ? '✓ ' : ''}
                  {opt.text}
                </span>
                <span style={{ color: 'var(--text-muted)' }}>
                  {cnt}票 ({pct}%)
                </span>
              </div>
            </button>
          );
        })}
      </div>
      <div className="text-[10px]" style={{ color: 'var(--text-muted)' }}>
        {poll.total_voters ?? 0} 人已投{poll.anonymous ? ' · 匿名投票' : ''}
      </div>
    </div>
  );
});

export const RaffleMessageCard: React.FC<{
  raffle: GroupRaffle;
  currentUserId: number;
  isGroupAdmin: boolean;
  busy: boolean;
  onJoin: () => void;
  onDraw: () => void;
}> = React.memo(({ raffle, currentUserId, isGroupAdmin, busy, onJoin, onDraw }) => (
  <div className="min-w-[240px] space-y-2">
    <div className="flex items-center justify-between gap-2">
      <div className="font-semibold text-xs flex items-center gap-1">
        <Gift size={14} style={{ color: raffle.status === 'drawn' ? 'var(--warn)' : 'var(--brand)' }} />
        <span>{raffle.title}</span>
      </div>
      <span
        className="text-[10px] px-1.5 py-0.5 rounded shrink-0"
        style={{
          background: raffle.status === 'open' ? 'var(--brand-soft)' : 'rgba(217,119,6,0.16)',
          color: raffle.status === 'open' ? 'var(--brand)' : 'var(--warn)',
        }}
      >
        {raffle.status === 'open' ? '进行中' : raffle.status === 'drawn' ? '已开奖' : '已取消'}
      </span>
    </div>
    <div className="text-[11px]" style={{ color: 'var(--text-secondary)' }}>
      奖品：<strong>{raffle.prize}</strong> · 抽 {raffle.winner_count} 名 · {raffle.entry_count} 人参与
    </div>
    {raffle.status === 'drawn' && raffle.winners?.length > 0 && (
      <div className="p-2 rounded-lg text-[11px]" style={{ background: 'rgba(217,119,6,0.12)' }}>
        🎉 中奖：{raffle.winners.map((w) => w.nickname).join('、')}
      </div>
    )}
    {raffle.status === 'open' && (
      <div className="flex gap-1.5">
        {raffle.participants?.some((p) => p.user_id === currentUserId) ? (
          <span
            className="text-[11px] px-2.5 py-1 rounded-lg flex-1 text-center"
            style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
          >
            已参与抽奖 ✓
          </span>
        ) : (
          <button type="button" className="btn-primary flex-1 py-1 text-xs" disabled={busy} onClick={onJoin}>
            立即参与抽奖
          </button>
        )}
        {(raffle.creator_id === currentUserId || isGroupAdmin) && (
          <button
            type="button"
            className="btn-ghost py-1 px-2 text-xs"
            style={{ color: 'var(--warn)' }}
            disabled={raffle.entry_count === 0 || busy}
            onClick={onDraw}
          >
            开奖
          </button>
        )}
      </div>
    )}
  </div>
));

export const CheckinMessageCard: React.FC<{
  checkinCard: CheckinCardData;
  currentUserId: number;
  groupMemberCount: number;
  busy: boolean;
  onSubmit: (note: string) => void;
  onOpenLeaderboard: () => void;
}> = React.memo(({ checkinCard, currentUserId, groupMemberCount, busy, onSubmit, onOpenLeaderboard }) => {
  const [note, setNote] = useState('');
  const ids = checkinCard.checked_in_user_ids || [];
  const checkedIn = ids.includes(currentUserId);
  const myEntry = (checkinCard.recent_users || []).find((u) => u.user_id === currentUserId);
  const memberTotal = Math.max(checkinCard.total_members || 0, groupMemberCount || 0, checkinCard.checked_in_count || 0);
  const now = new Date();
  const todayNow = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`;
  const isPastDay = Boolean(checkinCard.date && checkinCard.date < todayNow);

  const handleSubmit = () => {
    const trimmed = note.trim();
    onSubmit(trimmed);
    setNote('');
  };

  return (
    <div className="min-w-[260px] max-w-[330px] space-y-2.5">
      <div className="flex items-center justify-between gap-2">
        <div className="font-semibold text-xs flex items-center gap-1.5">
          <CalendarCheck2 size={15} style={{ color: 'var(--brand)' }} />
          <span>每日群签到</span>
          <span
            className="text-[10px] font-normal px-1.5 py-0.5 rounded"
            style={{ background: 'var(--bg-elevated)', color: 'var(--text-muted)' }}
          >
            {checkinCard.date}
          </span>
        </div>
        <span
          className="text-[10px] px-1.5 py-0.5 rounded shrink-0 font-medium"
          style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
        >
          {checkinCard.checked_in_count}
          {memberTotal > 0 ? `/${memberTotal}` : ''} 已签
        </span>
      </div>

      <div className="text-[11px]" style={{ color: 'var(--text-secondary)' }}>
        {(checkinCard.recent_users?.length || 0) === 0 ? (
          <span>抢沙发成为今天第一位签到成员吧！连续签到享积分加成</span>
        ) : (
          <div className="flex flex-wrap gap-1.5">
            {checkinCard.recent_users.slice(0, 6).map((u) => (
              <span
                key={u.user_id}
                className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-full text-[10px] border"
                style={{
                  background: 'var(--bg-elevated)',
                  borderColor: 'var(--border-subtle)',
                  color: 'var(--text-primary)',
                }}
                title={u.note ? `${u.nickname}：${u.note}` : `${u.nickname} 连签 ${u.streak} 天`}
              >
                <Avatar name={u.nickname} url={u.avatar_url} size={14} seed={u.user_id} />
                <span className="max-w-[72px] truncate">{u.nickname}</span>
                <span style={{ color: 'var(--brand)' }}>+{u.earned_points}</span>
              </span>
            ))}
            {checkinCard.checked_in_count > 6 && (
              <span className="text-[10px] self-center" style={{ color: 'var(--text-muted)' }}>
                等 {checkinCard.checked_in_count} 人
              </span>
            )}
          </div>
        )}
      </div>

      {isPastDay ? (
        <div className="flex items-center gap-1.5">
          <span
            className="text-[11px] px-2.5 py-1 rounded-lg flex-1 text-center"
            style={{ background: 'var(--bg-elevated)', color: 'var(--text-muted)' }}
          >
            {checkedIn ? '昨日已签到 ✓' : '签到已结束'}
          </span>
          <button
            type="button"
            className="btn-ghost py-1 px-2 text-[11px] flex items-center gap-1"
            onClick={onOpenLeaderboard}
          >
            <Trophy size={12} />榜单
          </button>
        </div>
      ) : checkedIn ? (
        <div className="flex items-center gap-1.5">
          <span
            className="text-[11px] px-2.5 py-1.5 rounded-lg flex-1 text-center font-medium"
            style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
          >
            今日已签到 ✓{myEntry ? ` · 连签 ${myEntry.streak} 天 (+${myEntry.earned_points})` : ''}
          </span>
          <button
            type="button"
            className="btn-ghost py-1.5 px-2 text-[11px] flex items-center gap-1 shrink-0"
            onClick={onOpenLeaderboard}
          >
            <Trophy size={12} style={{ color: 'var(--warn)' }} />榜单
          </button>
        </div>
      ) : (
        <div className="flex items-center gap-1.5">
          <input
            className="pc-input py-1 px-2 text-[11px] flex-1 min-w-0"
            placeholder="打卡心情（可选）"
            maxLength={40}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return;
              if (e.key === 'Enter') {
                e.preventDefault();
                handleSubmit();
              }
            }}
          />
          <button
            type="button"
            className="btn-primary py-1.5 px-3 text-[11px] shrink-0"
            disabled={busy}
            onClick={handleSubmit}
          >
            {busy ? '签到中…' : '立即签到'}
          </button>
        </div>
      )}
    </div>
  );
});
