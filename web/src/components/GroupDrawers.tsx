import React from 'react';
import { X } from 'lucide-react';
import type { FriendEntry, Group } from '../types';
import { GroupActivitiesTab } from './GroupActivitiesTab';
import { GroupBotsTab } from './group-drawer/GroupBotsTab';
import { GroupFilesTab } from './group-drawer/GroupFilesTab';
import { GroupMembersTab } from './group-drawer/GroupMembersTab';
import { GroupModulesTab } from './group-drawer/GroupModulesTab';
import { GroupNoticeTab } from './group-drawer/GroupNoticeTab';
import { GroupSettingsTab } from './group-drawer/GroupSettingsTab';
import type { ProfileModalTarget } from './UserProfileModal';

export type DrawerTab = 'notice' | 'activities' | 'modules' | 'members' | 'settings' | 'files' | 'bots';

interface DrawerProps {
  group: Group;
  currentUserId: number;
  friends: FriendEntry[];
  tab: DrawerTab;
  width: number;
  overlay?: boolean;
  filesVersion?: number;
  activitiesVersion?: number;
  announcementsVersion?: number;
  membersVersion?: number;
  modulesVersion?: number;
  botsVersion?: number;
  onTabChange: (tab: DrawerTab) => void;
  onClose: () => void;
  onGroupUpdated: (updated?: Group) => void;
  onToast: (msg: string) => void;
  onSendBotTest?: (cmd: string) => void;
  onOpenDM?: (userId: number) => void;
  onSendFriendRequest?: (userId: number) => void;
  onViewUserProfile?: (target: ProfileModalTarget) => void;
}

export const GroupDrawer: React.FC<DrawerProps> = ({
  group,
  currentUserId,
  friends,
  tab,
  width,
  overlay = false,
  filesVersion = 0,
  activitiesVersion = 0,
  announcementsVersion = 0,
  membersVersion = 0,
  modulesVersion = 0,
  botsVersion = 0,
  onTabChange,
  onClose,
  onGroupUpdated,
  onToast,
  onSendBotTest,
  onOpenDM,
  onSendFriendRequest,
  onViewUserProfile,
}) => {
  const isAdmin = group.my_role === 'owner' || group.my_role === 'admin';
  const isOwner = group.my_role === 'owner';
  const pendingCount = isAdmin ? group.pending_requests_count || 0 : 0;

  return (
    <>
      {overlay && (
        <div
          className="absolute inset-0 z-30 bg-black/25 backdrop-blur-[1px]"
          onClick={onClose}
          aria-hidden="true"
        />
      )}
      <aside
        className={
          overlay
            ? 'absolute top-0 right-0 bottom-0 z-40 border-l flex flex-col shadow-2xl max-w-full'
            : 'shrink-0 border-l flex flex-col h-full min-w-0'
        }
        style={{
          width: overlay ? `min(${width}px, calc(100% - 24px))` : width,
          background: 'var(--bg-panel)',
          borderColor: 'var(--border-subtle)',
        }}
      >
        <div
          className="flex items-start justify-between px-2.5 py-2 border-b shrink-0 gap-1.5"
          style={{ borderColor: 'var(--border-subtle)' }}
        >
          <div className="flex flex-wrap gap-1 min-w-0 flex-1">
            {(
              [
                ['notice', '公告'],
                ['activities', '互动'],
                ['modules', '模块'],
                ['members', '成员'],
                ['settings', '管理'],
                ['files', '文件'],
                ['bots', '机器人'],
              ] as const
            ).map(([k, label]) => (
              <button
                key={k}
                type="button"
                onClick={() => onTabChange(k)}
                className="relative px-2.5 py-1 rounded-lg text-xs font-medium border-0 cursor-pointer transition whitespace-nowrap"
                style={{
                  background: tab === k ? 'var(--bg-active)' : 'transparent',
                  color: tab === k ? 'var(--brand)' : 'var(--text-secondary)',
                }}
              >
                {label}
                {k === 'members' && pendingCount > 0 && (
                  <span
                    className="ml-1 inline-flex items-center justify-center min-w-[15px] h-[15px] px-1 rounded-full text-[9px] font-bold text-white align-middle"
                    style={{ background: 'var(--danger)' }}
                  >
                    {pendingCount > 99 ? '99+' : pendingCount}
                  </span>
                )}
              </button>
            ))}
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭面板"
            className="p-1.5 rounded-lg border-0 bg-transparent cursor-pointer text-inherit hover:bg-black/5 dark:hover:bg-white/10 shrink-0"
          >
            <X size={16} />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto scroller p-3.5">
          {tab === 'notice' && (
            <GroupNoticeTab
              group={group}
              isAdmin={isAdmin}
              announcementsVersion={announcementsVersion}
              onGroupUpdated={onGroupUpdated}
              onToast={onToast}
            />
          )}
          {tab === 'activities' && (
            <GroupActivitiesTab
              group={group}
              currentUserId={currentUserId}
              isAdmin={isAdmin}
              activitiesVersion={activitiesVersion}
              onToast={onToast}
            />
          )}
          {tab === 'modules' && (
            <GroupModulesTab group={group} isAdmin={isAdmin} modulesVersion={modulesVersion} onToast={onToast} />
          )}
          {tab === 'members' && (
            <GroupMembersTab
              group={group}
              isAdmin={isAdmin}
              isOwner={isOwner}
              currentUserId={currentUserId}
              friends={friends}
              membersVersion={membersVersion}
              onGroupUpdated={onGroupUpdated}
              onToast={onToast}
              onOpenDM={onOpenDM}
              onSendFriendRequest={onSendFriendRequest}
              onViewUserProfile={onViewUserProfile}
            />
          )}
          {tab === 'settings' && (
            <GroupSettingsTab
              group={group}
              isAdmin={isAdmin}
              isOwner={isOwner}
              onGroupUpdated={onGroupUpdated}
              onToast={onToast}
            />
          )}
          {tab === 'files' && (
            <GroupFilesTab
              group={group}
              isAdmin={isAdmin}
              currentUserId={currentUserId}
              filesVersion={filesVersion}
              onToast={onToast}
            />
          )}
          {tab === 'bots' && (
            <GroupBotsTab
              group={group}
              isAdmin={isAdmin}
              isOwner={isOwner}
              botsVersion={botsVersion}
              onToast={onToast}
              onSendBotTest={onSendBotTest}
            />
          )}
        </div>
      </aside>
    </>
  );
};
