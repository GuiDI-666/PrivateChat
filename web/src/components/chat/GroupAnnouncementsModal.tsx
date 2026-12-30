import React from 'react';
import type { GroupAnnouncement } from '../../types';
import { copyTextToClipboard, formatTime } from '../../utils';
import { Modal } from '../Modal';

interface GroupAnnouncementsModalProps {
  open: boolean;
  loading: boolean;
  announcements: GroupAnnouncement[];
  fallbackAnnouncement?: string;
  isAdmin: boolean;
  onClose: () => void;
  onManage: () => void;
  onToast: (msg: string) => void;
}

export const GroupAnnouncementsModal: React.FC<GroupAnnouncementsModalProps> = ({
  open,
  loading,
  announcements,
  fallbackAnnouncement,
  isAdmin,
  onClose,
  onManage,
  onToast,
}) => (
  <Modal
    open={open}
    onClose={onClose}
    title={`群公告${announcements.length > 0 ? `（共 ${announcements.length} 条）` : ''}`}
    wide
  >
    <div className="space-y-3">
      {loading ? (
        <div className="py-8 text-center text-xs" style={{ color: 'var(--text-muted)' }}>
          正在加载群公告…
        </div>
      ) : announcements.length === 0 ? (
        <div className="text-sm whitespace-pre-wrap leading-relaxed break-words max-h-[55vh] overflow-y-auto scroller">
          {fallbackAnnouncement || '暂无群公告'}
        </div>
      ) : (
        <div className="space-y-3 max-h-[58vh] overflow-y-auto scroller pr-1">
          {announcements.map((ann) => (
            <div
              key={ann.id}
              className="rounded-xl p-3.5 border space-y-2"
              style={{
                background: ann.pinned ? 'var(--brand-soft)' : 'var(--bg-panel)',
                borderColor: ann.pinned ? 'var(--brand)' : 'var(--border-subtle)',
              }}
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5 flex-wrap min-w-0">
                  {ann.pinned && (
                    <span
                      className="text-[10px] font-semibold px-1.5 py-0.5 rounded shrink-0"
                      style={{ background: 'var(--brand-solid)', color: '#fff' }}
                    >
                      置顶
                    </span>
                  )}
                  {ann.title && <span className="font-semibold text-sm">{ann.title}</span>}
                </div>
                <button
                  type="button"
                  className="btn-ghost py-0.5 px-2 text-[11px] shrink-0"
                  onClick={() => {
                    const txt = ann.title ? `【${ann.title}】\n${ann.content}` : ann.content;
                    copyTextToClipboard(txt).then((ok) => onToast(ok ? '已复制群公告' : '复制失败'));
                  }}
                >
                  复制
                </button>
              </div>
              <div className="text-[13px] whitespace-pre-wrap leading-relaxed break-words">
                {ann.content}
              </div>
              <div className="flex items-center justify-between text-[11px]" style={{ color: 'var(--text-muted)' }}>
                <span>发布人：{ann.creator_name || '管理员'}</span>
                <span>{formatTime(ann.updated_at)}</span>
              </div>
            </div>
          ))}
        </div>
      )}
      <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
        <button type="button" className="btn-ghost text-xs py-1.5 px-3" onClick={onClose}>
          关闭
        </button>
        {isAdmin && (
          <button type="button" className="btn-primary text-xs py-1.5 px-3.5" onClick={onManage}>
            管理 / 发布新公告
          </button>
        )}
      </div>
    </div>
  </Modal>
);
