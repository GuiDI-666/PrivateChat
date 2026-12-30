import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Copy, Edit3, Maximize2, Megaphone, Pin, PinOff, Plus, Trash2 } from 'lucide-react';
import { groupService } from '../../services';
import type { Group, GroupAnnouncement } from '../../types';
import { copyTextToClipboard, formatTime } from '../../utils';
import { useDialogs } from '../Dialogs';
import { Modal } from '../Modal';

export const GroupNoticeTab: React.FC<{
  group: Group;
  isAdmin: boolean;
  announcementsVersion?: number;
  onGroupUpdated: () => void;
  onToast: (m: string) => void;
}> = ({ group, isAdmin, announcementsVersion = 0, onGroupUpdated, onToast }) => {
  const [announcements, setAnnouncements] = useState<GroupAnnouncement[]>([]);
  const [loading, setLoading] = useState(true);
  const [editorMode, setEditorMode] = useState<'closed' | 'create' | 'edit'>('closed');
  const [editingId, setEditingId] = useState<number | null>(null);
  const [expandedEdit, setExpandedEdit] = useState(false);
  const [titleDraft, setTitleDraft] = useState('');
  const [contentDraft, setContentDraft] = useState('');
  const [pinnedDraft, setPinnedDraft] = useState(false);
  const [saving, setSaving] = useState(false);
  const loadSeqRef = useRef(0);
  const dialogs = useDialogs();

  const loadAnnouncements = useCallback(async () => {
    const seq = ++loadSeqRef.current;
    try {
      const res = await groupService.listAnnouncements(group.id);
      if (loadSeqRef.current === seq) setAnnouncements(res.announcements || []);
    } catch {
      // keep existing list
    } finally {
      if (loadSeqRef.current === seq) setLoading(false);
    }
  }, [group.id]);

  useEffect(() => {
    setLoading(true);
    setEditorMode('closed');
    setEditingId(null);
    setExpandedEdit(false);
    loadAnnouncements();
  }, [group.id, loadAnnouncements]);

  useEffect(() => {
    if (announcementsVersion > 0) loadAnnouncements();
  }, [announcementsVersion, loadAnnouncements]);

  const openCreate = (large = false) => {
    setEditorMode('create');
    setEditingId(null);
    setTitleDraft('');
    setContentDraft('');
    setPinnedDraft(announcements.length === 0);
    setExpandedEdit(large);
  };

  const openEdit = (ann: GroupAnnouncement, large = false) => {
    setEditorMode('edit');
    setEditingId(ann.id);
    setTitleDraft(ann.title || '');
    setContentDraft(ann.content || '');
    setPinnedDraft(Boolean(ann.pinned));
    setExpandedEdit(large);
  };

  const closeEditor = () => {
    setEditorMode('closed');
    setEditingId(null);
    setExpandedEdit(false);
  };

  const submitAnnouncement = async () => {
    const content = contentDraft.trim();
    const title = titleDraft.trim();
    if (!content) {
      onToast('请输入公告内容');
      return;
    }
    setSaving(true);
    try {
      if (editorMode === 'edit' && editingId) {
        await groupService.updateAnnouncement(group.id, editingId, {
          title,
          content,
          pinned: pinnedDraft,
        });
        onToast('群公告已更新');
      } else {
        await groupService.createAnnouncement(group.id, {
          title,
          content,
          pinned: pinnedDraft,
        });
        onToast('新群公告已发布');
      }
      closeEditor();
      await loadAnnouncements();
      onGroupUpdated();
    } catch (err: any) {
      onToast(err.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const togglePin = async (ann: GroupAnnouncement) => {
    try {
      await groupService.updateAnnouncement(group.id, ann.id, { pinned: !ann.pinned });
      await loadAnnouncements();
      onGroupUpdated();
      onToast(!ann.pinned ? '已置顶该公告' : '已取消置顶');
    } catch (err: any) {
      onToast(err.message || '操作失败');
    }
  };

  const removeAnnouncement = async (ann: GroupAnnouncement) => {
    const ok = await dialogs.confirm({
      title: '删除群公告',
      message: `确定删除${ann.title ? `「${ann.title}」` : '这条群公告'}？删除后无法恢复。`,
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await groupService.deleteAnnouncement(group.id, ann.id);
      if (editingId === ann.id) closeEditor();
      await loadAnnouncements();
      onGroupUpdated();
      onToast('已删除群公告');
    } catch (err: any) {
      onToast(err.message || '删除失败');
    }
  };

  return (
    <div className="space-y-3.5 text-xs">
      <div
        className="rounded-xl p-3.5 border space-y-3"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 font-semibold" style={{ color: 'var(--brand)' }}>
            <Megaphone size={14} />
            <span>群公告（{announcements.length}）</span>
          </div>
          {isAdmin && editorMode === 'closed' && (
            <div className="flex items-center gap-1">
              <button
                type="button"
                className="btn-primary py-1 px-2.5 text-[11px] inline-flex items-center gap-1"
                onClick={() => openCreate(false)}
              >
                <Plus size={12} />发布新公告
              </button>
              <button
                type="button"
                className="btn-ghost py-1 px-2 text-[11px]"
                onClick={() => openCreate(true)}
                title="在大窗口中起草长公告"
              >
                <Maximize2 size={11} />
              </button>
            </div>
          )}
        </div>

        {editorMode !== 'closed' && !expandedEdit && (
          <div
            className="rounded-xl p-3 border space-y-2"
            style={{ background: 'var(--bg-panel)', borderColor: 'var(--brand)' }}
          >
            <div className="flex items-center justify-between text-[11px] font-medium">
              <span>{editorMode === 'edit' ? '编辑公告' : '发布新公告'}</span>
              <span style={{ color: 'var(--text-muted)' }}>{contentDraft.length}/2000</span>
            </div>
            <input
              className="pc-input text-xs py-1.5"
              maxLength={60}
              value={titleDraft}
              onChange={(e) => setTitleDraft(e.target.value)}
              placeholder="公告标题（可选，如：活动通知 / 群规说明）"
            />
            <textarea
              className="pc-input resize-y min-h-[120px] leading-relaxed"
              rows={5}
              maxLength={2000}
              value={contentDraft}
              onChange={(e) => setContentDraft(e.target.value)}
              placeholder="输入群公告内容，支持多行分段排版…"
              autoFocus
            />
            <div className="flex items-center justify-between gap-2 flex-wrap">
              <label className="flex items-center gap-1.5 text-[11px] cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={pinnedDraft}
                  onChange={(e) => setPinnedDraft(e.target.checked)}
                />
                <span>置顶显示在最前</span>
              </label>
              <button
                type="button"
                className="btn-ghost py-0.5 px-2 text-[11px] inline-flex items-center gap-1"
                onClick={() => setExpandedEdit(true)}
              >
                <Maximize2 size={11} />大窗口
              </button>
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <button type="button" className="btn-ghost py-1 px-3 text-xs" onClick={closeEditor}>
                取消
              </button>
              <button
                type="button"
                className="btn-primary py-1 px-3.5 text-xs"
                disabled={saving || !contentDraft.trim()}
                onClick={submitAnnouncement}
              >
                {saving ? '保存中…' : editorMode === 'edit' ? '保存修改' : '立即发布'}
              </button>
            </div>
          </div>
        )}

        {loading ? (
          <div className="py-6 text-center" style={{ color: 'var(--text-muted)' }}>
            加载群公告中…
          </div>
        ) : announcements.length === 0 ? (
          <div className="py-6 text-center space-y-1" style={{ color: 'var(--text-muted)' }}>
            <div>暂无群公告</div>
            {isAdmin && <div className="text-[11px]">支持发布多条群公告并按需置顶管理</div>}
          </div>
        ) : (
          <div className="space-y-2.5">
            {announcements.map((ann) => (
              <div
                key={ann.id}
                className="rounded-xl p-3 border space-y-2"
                style={{
                  background: ann.pinned ? 'var(--brand-soft)' : 'var(--bg-panel)',
                  borderColor: ann.pinned ? 'var(--brand)' : 'var(--border-subtle)',
                }}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="flex items-center gap-1.5 flex-wrap min-w-0">
                    {ann.pinned && (
                      <span
                        className="text-[10px] font-semibold px-1.5 py-0.5 rounded shrink-0"
                        style={{ background: 'var(--brand-solid)', color: '#fff' }}
                      >
                        置顶
                      </span>
                    )}
                    {ann.title && (
                      <span className="font-semibold text-[13px] break-words" style={{ color: 'var(--text-primary)' }}>
                        {ann.title}
                      </span>
                    )}
                  </div>
                  <div className="flex items-center gap-0.5 shrink-0">
                    <button
                      type="button"
                      className="p-1 rounded border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
                      style={{ color: 'var(--text-muted)' }}
                      title="复制公告"
                      onClick={() => {
                        const text = ann.title ? `【${ann.title}】\n${ann.content}` : ann.content;
                        copyTextToClipboard(text).then((ok) => onToast(ok ? '已复制公告内容' : '复制失败'));
                      }}
                    >
                      <Copy size={12} />
                    </button>
                    {isAdmin && (
                      <>
                        <button
                          type="button"
                          className="p-1 rounded border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
                          style={{ color: ann.pinned ? 'var(--brand)' : 'var(--text-muted)' }}
                          title={ann.pinned ? '取消置顶' : '置顶公告'}
                          onClick={() => togglePin(ann)}
                        >
                          {ann.pinned ? <PinOff size={12} /> : <Pin size={12} />}
                        </button>
                        <button
                          type="button"
                          className="p-1 rounded border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
                          style={{ color: 'var(--text-muted)' }}
                          title="编辑公告"
                          onClick={() => openEdit(ann, false)}
                        >
                          <Edit3 size={12} />
                        </button>
                        <button
                          type="button"
                          className="p-1 rounded border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
                          style={{ color: 'var(--danger)' }}
                          title="删除公告"
                          onClick={() => removeAnnouncement(ann)}
                        >
                          <Trash2 size={12} />
                        </button>
                      </>
                    )}
                  </div>
                </div>

                <div
                  className="text-[12.5px] whitespace-pre-wrap leading-relaxed break-words"
                  style={{ color: 'var(--text-primary)' }}
                >
                  {ann.content}
                </div>

                <div
                  className="flex items-center justify-between text-[10px] pt-1 border-t"
                  style={{ borderColor: 'var(--border-subtle)', color: 'var(--text-muted)' }}
                >
                  <span>发布人：{ann.creator_name || '管理员'}</span>
                  <span>{formatTime(ann.updated_at)}</span>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      <div
        className="rounded-xl p-3.5 border space-y-1.5"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="font-semibold">群简介</div>
        <div className="whitespace-pre-wrap leading-relaxed break-words" style={{ color: 'var(--text-secondary)' }}>
          {group.description || '暂无简介'}
        </div>
        <div className="text-[11px] pt-1" style={{ color: 'var(--text-muted)' }}>
          群号：{group.group_no} · 成员 {group.member_count} 人 · 群文件 {group.file_ttl_days || 7} 天自删
        </div>
      </div>

      <Modal
        open={expandedEdit}
        onClose={() => setExpandedEdit(false)}
        title={editorMode === 'edit' ? '编辑群公告' : '发布新群公告'}
        wide
      >
        <div className="space-y-3 text-xs">
          <input
            className="pc-input text-xs"
            maxLength={60}
            value={titleDraft}
            onChange={(e) => setTitleDraft(e.target.value)}
            placeholder="公告标题（可选，最多 60 字）"
          />
          <div className="flex items-center justify-between" style={{ color: 'var(--text-muted)' }}>
            <span>可分段编写详细群公告，支持多条公告并存</span>
            <span>{contentDraft.length}/2000</span>
          </div>
          <textarea
            className="pc-input resize-y min-h-[260px] text-[13px] leading-relaxed"
            rows={11}
            maxLength={2000}
            value={contentDraft}
            onChange={(e) => setContentDraft(e.target.value)}
            placeholder="输入完整群公告内容…"
            autoFocus
          />
          <div className="flex items-center justify-between gap-2 pt-1">
            <label className="flex items-center gap-1.5 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={pinnedDraft}
                onChange={(e) => setPinnedDraft(e.target.checked)}
              />
              <span>置顶显示在最前</span>
            </label>
            <div className="flex gap-2">
              <button type="button" className="btn-ghost py-1.5 px-4 text-xs" onClick={() => setExpandedEdit(false)}>
                收起
              </button>
              <button
                type="button"
                className="btn-primary py-1.5 px-5 text-xs"
                disabled={saving || !contentDraft.trim()}
                onClick={submitAnnouncement}
              >
                {saving ? '保存中…' : editorMode === 'edit' ? '保存修改' : '发布群公告'}
              </button>
            </div>
          </div>
        </div>
      </Modal>
    </div>
  );
};
