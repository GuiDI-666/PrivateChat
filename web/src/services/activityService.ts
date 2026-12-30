import { api } from '../api';
import type { CheckinOverview, GroupPointsOverview, GroupRaffle, Message, Poll } from '../types';

export const activityService = {
  // Check-in & Unified Points
  ensureDailyCheckinCard: (groupId: number) =>
    api<{ created: boolean; message?: Message | null }>(`/api/groups/${groupId}/checkin/ensure`, {
      method: 'POST',
    }),

  getCheckinOverview: (groupId: number) =>
    api<CheckinOverview>(`/api/groups/${groupId}/checkin`),

  getGroupPoints: (groupId: number, limit = 50) =>
    api<GroupPointsOverview>(`/api/groups/${groupId}/points?limit=${limit}`),

  adjustMemberPoints: (
    groupId: number,
    userId: number,
    payload: { delta: number; reason?: string; allow_negative?: boolean },
  ) =>
    api<{ ok: boolean; points: number }>(`/api/groups/${groupId}/points/${userId}/adjust`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  doCheckin: (groupId: number, note = '') =>
    api<{ entry: { streak: number; earned_points: number } }>(`/api/groups/${groupId}/checkin`, {
      method: 'POST',
      body: JSON.stringify({ note }),
    }),

  // Polls
  listPolls: (groupId: number) => api<{ polls: Poll[] }>(`/api/groups/${groupId}/polls`),

  createPoll: (
    groupId: number,
    payload: {
      question: string;
      options: string[];
      multi_select: boolean;
      anonymous: boolean;
      expires_hours?: number;
    },
  ) =>
    api(`/api/groups/${groupId}/polls`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  voteGroupPoll: (groupId: number, pollId: string, optionIndices: number[]) =>
    api(`/api/groups/${groupId}/polls/${pollId}/vote`, {
      method: 'POST',
      body: JSON.stringify({ option_indices: optionIndices }),
    }),

  voteLegacyPoll: (
    pollId: string,
    payload: { option_index: number; message_id: number; group_id: number },
  ) =>
    api(`/api/polls/${pollId}/vote`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  closePoll: (groupId: number, pollId: string) =>
    api(`/api/groups/${groupId}/polls/${pollId}/close`, { method: 'POST' }),

  // Raffles
  listRaffles: (groupId: number) =>
    api<{ raffles: GroupRaffle[] }>(`/api/groups/${groupId}/raffles`),

  createRaffle: (
    groupId: number,
    payload: {
      title: string;
      prize: string;
      winner_count: number;
    },
  ) =>
    api(`/api/groups/${groupId}/raffles`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  joinRaffle: (groupId: number, raffleId: string) =>
    api(`/api/groups/${groupId}/raffles/${raffleId}/join`, { method: 'POST' }),

  drawRaffle: (groupId: number, raffleId: string) =>
    api(`/api/groups/${groupId}/raffles/${raffleId}/draw`, { method: 'POST' }),

  cancelRaffle: (groupId: number, raffleId: string) =>
    api(`/api/groups/${groupId}/raffles/${raffleId}/cancel`, { method: 'POST' }),
};
