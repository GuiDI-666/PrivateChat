import React, { useMemo } from 'react';

export interface GameMetaPayload {
  type?: 'dice' | 'rps';
  value?: number;
  choice?: 'rock' | 'scissors' | 'paper';
  label?: string;
  emoji?: string;
}

interface GameMessageCardProps {
  kind: 'dice' | 'rps';
  body: string;
  meta: Record<string, any>;
  pending?: boolean;
  createdAt: number;
}

const DICE_PIPS: Record<number, Array<[number, number]>> = {
  1: [[50, 50]],
  2: [
    [28, 28],
    [72, 72],
  ],
  3: [
    [28, 28],
    [50, 50],
    [72, 72],
  ],
  4: [
    [28, 28],
    [72, 28],
    [28, 72],
    [72, 72],
  ],
  5: [
    [28, 28],
    [72, 28],
    [50, 50],
    [28, 72],
    [72, 72],
  ],
  6: [
    [28, 25],
    [72, 25],
    [28, 50],
    [72, 50],
    [28, 75],
    [72, 75],
  ],
};

function parseDiceValue(meta: Record<string, any>, body: string): number {
  const g = meta?.game as GameMetaPayload | undefined;
  if (g && typeof g.value === 'number' && g.value >= 1 && g.value <= 6) {
    return Math.round(g.value);
  }
  const m = body.match(/([1-6])/);
  return m ? Number(m[1]) : 1;
}

function parseRpsChoice(meta: Record<string, any>, body: string): {
  choice: 'rock' | 'scissors' | 'paper';
  label: string;
  emoji: string;
} {
  const g = meta?.game as GameMetaPayload | undefined;
  if (g && (g.choice === 'rock' || g.choice === 'scissors' || g.choice === 'paper')) {
    return {
      choice: g.choice,
      label: g.label || (g.choice === 'rock' ? '石头' : g.choice === 'scissors' ? '剪刀' : '布'),
      emoji: g.emoji || (g.choice === 'rock' ? '✊' : g.choice === 'scissors' ? '✌️' : '🖐️'),
    };
  }
  if (body.includes('剪刀') || body.includes('✌')) {
    return { choice: 'scissors', label: '剪刀', emoji: '✌️' };
  }
  if (body.includes('布') || body.includes('🖐') || body.includes('✋')) {
    return { choice: 'paper', label: '布', emoji: '🖐️' };
  }
  return { choice: 'rock', label: '石头', emoji: '✊' };
}

const RPS_ACCENT: Record<'rock' | 'scissors' | 'paper', { bg: string; border: string; badge: string }> = {
  rock: {
    bg: 'rgba(217, 119, 6, 0.12)',
    border: 'rgba(217, 119, 6, 0.36)',
    badge: '#d97706',
  },
  scissors: {
    bg: 'rgba(13, 148, 136, 0.12)',
    border: 'rgba(13, 148, 136, 0.38)',
    badge: '#0d9488',
  },
  paper: {
    bg: 'rgba(37, 99, 235, 0.12)',
    border: 'rgba(37, 99, 235, 0.36)',
    badge: '#2563eb',
  },
};

export const GameMessageCard: React.FC<GameMessageCardProps> = React.memo(
  ({ kind, body, meta, pending = false, createdAt }) => {
    const isFresh = useMemo(() => Math.abs(Math.floor(Date.now() / 1000) - createdAt) <= 8, [createdAt]);

    if (kind === 'dice') {
      const val = parseDiceValue(meta, body);
      const pips = DICE_PIPS[val] || DICE_PIPS[1];
      const isRedFace = val === 1 || val === 4;
      return (
        <div
          role="img"
          aria-label={pending ? '正在掷骰子' : `掷骰子结果：${val} 点`}
          className={`inline-flex flex-col items-center gap-1.5 px-3.5 py-2.5 rounded-2xl border select-none ${
            pending ? 'pc-game-pending' : isFresh ? 'pc-dice-land' : ''
          }`}
          style={{
            background: 'var(--bg-elevated)',
            borderColor: 'var(--border-subtle)',
            boxShadow: '0 4px 14px rgba(0,0,0,0.08)',
            minWidth: 96,
          }}
        >
          <svg
            width="58"
            height="58"
            viewBox="0 0 100 100"
            className="block drop-shadow-sm"
            aria-hidden="true"
          >
            <defs>
              <linearGradient id="pcDiceBg" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stopColor="#ffffff" />
                <stop offset="100%" stopColor="#e2e8f0" />
              </linearGradient>
            </defs>
            <rect
              x="6"
              y="6"
              width="88"
              height="88"
              rx="20"
              fill="url(#pcDiceBg)"
              stroke="#cbd5e1"
              strokeWidth="3"
            />
            {pending ? (
              <text
                x="50"
                y="62"
                textAnchor="middle"
                fontSize="38"
                fontWeight="700"
                fill="#0f766e"
              >
                ?
              </text>
            ) : (
              pips.map(([cx, cy], idx) => (
                <circle
                  key={idx}
                  cx={cx}
                  cy={cy}
                  r={val === 1 ? 13 : 9.5}
                  fill={isRedFace ? '#dc2626' : '#1e293b'}
                />
              ))
            )}
          </svg>
          <span
            className="text-[11px] font-semibold px-2 py-0.5 rounded-full"
            style={{
              background: isRedFace && !pending ? 'rgba(220,38,38,0.12)' : 'var(--brand-soft)',
              color: isRedFace && !pending ? '#dc2626' : 'var(--brand)',
            }}
          >
            {pending ? '掷骰中…' : `${val} 点`}
          </span>
        </div>
      );
    }

    const rps = parseRpsChoice(meta, body);
    const accent = RPS_ACCENT[rps.choice];
    return (
      <div
        role="img"
        aria-label={pending ? '正在出拳' : `剪刀石头布结果：${rps.label}`}
        className={`inline-flex items-center gap-3 px-3.5 py-2.5 rounded-2xl border select-none ${
          pending ? 'pc-game-pending' : isFresh ? 'pc-rps-land' : ''
        }`}
        style={{
          background: 'var(--bg-elevated)',
          borderColor: pending ? 'var(--border-subtle)' : accent.border,
          boxShadow: '0 4px 14px rgba(0,0,0,0.08)',
          minWidth: 132,
        }}
      >
        <div
          className="w-12 h-12 rounded-xl flex items-center justify-center text-[30px] leading-none shrink-0"
          style={{ background: pending ? 'var(--bg-input)' : accent.bg }}
          aria-hidden="true"
        >
          {pending ? '✊' : rps.emoji}
        </div>
        <div className="min-w-0">
          <div
            className="text-[15px] font-bold leading-tight"
            style={{ color: pending ? 'var(--text-secondary)' : accent.badge }}
          >
            {pending ? '出拳中…' : rps.label}
          </div>
          <div className="text-[10.5px] mt-0.5" style={{ color: 'var(--text-muted)' }}>
            剪刀石头布
          </div>
        </div>
      </div>
    );
  },
);
