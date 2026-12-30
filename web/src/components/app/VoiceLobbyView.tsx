import React from 'react';
import type { Group, VoicePeer } from '../../types';
import { Avatar } from '../Avatar';

export interface ActiveDMVoiceEntry {
  rid: string;
  peers: VoicePeer[];
  meta: { type: 'group' | 'dm'; id: number; title: string };
}

interface VoiceLobbyViewProps {
  groups: Group[];
  voiceRooms: Record<string, VoicePeer[]>;
  activeDMVoiceEntries: ActiveDMVoiceEntry[];
  joinedRoomId: string | null;
  onJoinRoom: (type: 'dm' | 'group', targetId: number, roomId: string) => void;
}

export const VoiceLobbyView: React.FC<VoiceLobbyViewProps> = React.memo(({
  groups,
  voiceRooms,
  activeDMVoiceEntries,
  joinedRoomId,
  onJoinRoom,
}) => (
  <main className="flex-1 overflow-y-auto scroller p-6">
    <div className="max-w-3xl mx-auto space-y-5">
      <div>
        <h1 className="text-lg font-semibold m-0">语音频道大厅</h1>
        <p className="text-xs m-0 mt-1" style={{ color: 'var(--text-secondary)' }}>
          切换聊天窗口不会中断当前语音；点击任意私聊呼叫或群聊即可一键加入同一语音频道。
        </p>
      </div>
      {activeDMVoiceEntries.length > 0 && (
        <div className="space-y-2.5">
          <div className="text-xs font-semibold" style={{ color: 'var(--ok)' }}>
            进行中的私聊语音（{activeDMVoiceEntries.length}）
          </div>
          <div className="grid sm:grid-cols-2 gap-3">
            {activeDMVoiceEntries.map(({ rid, peers, meta }) => (
              <div
                key={rid}
                className="rounded-2xl border p-4 space-y-2.5"
                style={{ background: 'var(--bg-elevated)', borderColor: 'var(--ok)' }}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="text-sm font-semibold truncate">{meta.title}</div>
                    <div className="text-[11px]" style={{ color: 'var(--ok)' }}>
                      {peers.length} 人正在通话中
                    </div>
                  </div>
                  <button
                    type="button"
                    className={joinedRoomId === rid ? 'btn-ghost text-xs' : 'btn-primary text-xs'}
                    onClick={() => onJoinRoom('dm', meta.id, rid)}
                  >
                    {joinedRoomId === rid ? '回到私聊' : '接听 / 加入'}
                  </button>
                </div>
                <div className="flex gap-1.5 flex-wrap">
                  {peers.map((p) => (
                    <span
                      key={p.user_id}
                      className="text-[11px] px-2 py-0.5 rounded-full"
                      style={{
                        background: 'var(--bg-panel)',
                        boxShadow: p.speaking ? '0 0 0 1.5px #22c55e' : 'none',
                      }}
                    >
                      {p.nickname}
                    </span>
                  ))}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
      <div className="grid sm:grid-cols-2 gap-3">
        {groups.map((g) => {
          const rid = `group:${g.id}`;
          const peers = voiceRooms[rid] || [];
          return (
            <div
              key={g.id}
              className="rounded-2xl border p-4 space-y-3"
              style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2.5 min-w-0">
                  <Avatar name={g.name} url={g.avatar_url} size={38} seed={'group' + g.id} isGroup />
                  <div className="min-w-0">
                    <div className="text-sm font-semibold truncate">{g.name}</div>
                    <div className="text-[11px]" style={{ color: peers.length ? 'var(--ok)' : 'var(--text-muted)' }}>
                      {peers.length ? `${peers.length} 人在麦上` : '当前空闲'}
                    </div>
                  </div>
                </div>
                <button
                  type="button"
                  className={joinedRoomId === rid ? 'btn-ghost text-xs' : 'btn-primary text-xs'}
                  onClick={() => onJoinRoom('group', g.id, rid)}
                >
                  {joinedRoomId === rid ? '回到频道' : '进入语音'}
                </button>
              </div>
              {peers.length > 0 && (
                <div className="flex gap-1.5 flex-wrap">
                  {peers.map((p) => (
                    <span
                      key={p.user_id}
                      className="text-[11px] px-2 py-0.5 rounded-full"
                      style={{
                        background: 'var(--bg-panel)',
                        boxShadow: p.speaking ? '0 0 0 1.5px #22c55e' : 'none',
                      }}
                    >
                      {p.nickname}
                    </span>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  </main>
));
