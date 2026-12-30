import React from 'react';
import { Phone, PhoneIncoming, PhoneOff } from 'lucide-react';
import type { IncomingVoiceInvite } from '../../types';
import { Avatar } from '../Avatar';

interface IncomingCallOverlayProps {
  invite: IncomingVoiceInvite | null;
  onAccept: () => void;
  onReject: () => void;
}

export const IncomingCallOverlay: React.FC<IncomingCallOverlayProps> = ({
  invite,
  onAccept,
  onReject,
}) => {
  if (!invite) return null;

  return (
    <div
      role="alertdialog"
      aria-live="assertive"
      aria-label="语音通话来电提醒"
      className="fixed bottom-6 right-6 z-50 w-[332px] max-w-[calc(100vw-32px)] rounded-2xl border-2 p-4 shadow-2xl space-y-4"
      style={{
        background: 'var(--bg-elevated)',
        borderColor: '#16a34a',
        boxShadow: '0 20px 50px rgba(0,0,0,0.28), 0 0 0 4px rgba(22,163,74,0.16)',
      }}
    >
      <div className="flex items-center gap-3">
        <div className="relative shrink-0">
          <span
            className="absolute -inset-1.5 rounded-full animate-ping pointer-events-none"
            style={{ background: 'rgba(22,163,74,0.28)' }}
          />
          <div className="relative rounded-full ring-2 ring-green-500">
            <Avatar
              name={invite.from_user.nickname}
              url={invite.from_user.avatar_url}
              size={48}
              seed={invite.from_user.id}
            />
          </div>
        </div>
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-1.5 text-[11px] font-semibold" style={{ color: '#16a34a' }}>
            <PhoneIncoming size={13} />
            <span>语音通话来电</span>
          </div>
          <div className="text-sm font-bold truncate mt-0.5">{invite.from_user.nickname}</div>
          <div className="text-[11px] mt-0.5" style={{ color: 'var(--text-secondary)' }}>
            邀请你加入私聊实时语音…
          </div>
        </div>
      </div>

      <div className="flex items-center gap-2.5">
        <button
          type="button"
          onClick={onReject}
          className="flex-1 flex items-center justify-center gap-1.5 py-2.5 px-3 rounded-xl text-xs font-semibold text-white border-0 cursor-pointer transition hover:opacity-95"
          style={{ background: 'var(--danger)' }}
        >
          <PhoneOff size={15} />
          <span>拒接</span>
        </button>
        <button
          type="button"
          onClick={onAccept}
          className="flex-1 flex items-center justify-center gap-1.5 py-2.5 px-3 rounded-xl text-xs font-semibold text-white border-0 cursor-pointer transition hover:opacity-95"
          style={{ background: '#16a34a' }}
        >
          <Phone size={15} />
          <span>立即接听</span>
        </button>
      </div>
    </div>
  );
};
