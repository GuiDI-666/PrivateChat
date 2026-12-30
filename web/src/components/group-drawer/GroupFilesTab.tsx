import React, { useEffect, useRef, useState } from 'react';
import { Download, Eye, FileText, Folder, Pin, PinOff, Search, Trash2, Upload } from 'lucide-react';
import { chatService, groupService } from '../../services';
import type { FileRecord, Group } from '../../types';
import { formatBytes, formatCountdown } from '../../utils';
import { useDialogs } from '../Dialogs';
import { Modal } from '../Modal';

export const GroupFilesTab: React.FC<{
  group: Group;
  isAdmin: boolean;
  currentUserId: number;
  filesVersion: number;
  onToast: (m: string) => void;
}> = ({ group, isAdmin, currentUserId, filesVersion, onToast }) => {
  const [files, setFiles] = useState<FileRecord[]>([]);
  const [usage, setUsage] = useState(0);
  const [quota, setQuota] = useState(group.file_quota_bytes);
  const [ttlDays, setTtlDays] = useState(group.file_ttl_days || 7);
  const [uploading, setUploading] = useState(false);
  const [uploadPct, setUploadPct] = useState(0);
  const [folderFilter, setFolderFilter] = useState('ALL');
  const [fileQuery, setFileQuery] = useState('');
  const [uploadFolder, setUploadFolder] = useState('/');
  const [previewFile, setPreviewFile] = useState<FileRecord | null>(null);
  const [previewText, setPreviewText] = useState('');
  const loadSeqRef = useRef(0);
  const previewSeqRef = useRef(0);
  const groupIdRef = useRef(group.id);
  groupIdRef.current = group.id;
  const dialogs = useDialogs();

  const load = () => {
    const seq = ++loadSeqRef.current;
    groupService
      .listFiles(group.id)
      .then((d) => {
        if (loadSeqRef.current !== seq) return;
        setFiles(d.files || []);
        setUsage(d.usage_bytes || 0);
        setQuota(d.quota_bytes || group.file_quota_bytes);
        setTtlDays(d.ttl_days || 7);
      })
      .catch(() => {});
  };

  useEffect(() => {
    setFolderFilter('ALL');
    setFileQuery('');
  }, [group.id]);

  useEffect(() => {
    load();
  }, [group.id, filesVersion]);

  const folders = Array.from(new Set(['/', ...files.map((f) => f.folder || '/')]));
  const fq = fileQuery.trim().toLowerCase();
  const visible = files.filter((f) => {
    if (folderFilter !== 'ALL' && (f.folder || '/') !== folderFilter) return false;
    if (!fq) return true;
    return f.filename.toLowerCase().includes(fq) || (f.uploader_name || '').toLowerCase().includes(fq);
  });

  const handleUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    if (!f) return;
    const targetGroupId = group.id;
    setUploading(true);
    setUploadPct(0);
    try {
      await chatService.uploadFile({
        file: f,
        filename: f.name,
        scope: 'group_file',
        target_type: 'group',
        target_id: targetGroupId,
        folder: uploadFolder.trim() || '/',
        onProgress: (pct) => {
          if (groupIdRef.current === targetGroupId) setUploadPct(pct);
        },
      });
      onToast(`已上传「${f.name}」（默认 ${ttlDays} 天后自动删除）`);
      if (groupIdRef.current === targetGroupId) load();
    } catch (err: any) {
      onToast(err.message || '上传失败');
    } finally {
      setUploading(false);
      setUploadPct(0);
      e.target.value = '';
    }
  };

  const canPreview = (f: FileRecord) => {
    const m = f.mime_type.toLowerCase();
    const ext = f.filename.toLowerCase();
    if (
      ext.endsWith('.svg') ||
      ext.endsWith('.html') ||
      ext.endsWith('.htm') ||
      ext.endsWith('.xml') ||
      m.includes('svg') ||
      m.includes('html') ||
      m.includes('xml')
    ) {
      return false;
    }
    return (
      m.startsWith('image/') ||
      m === 'application/pdf' ||
      m.startsWith('text/plain') ||
      m === 'application/json' ||
      ext.endsWith('.txt') ||
      ext.endsWith('.md') ||
      ext.endsWith('.log')
    );
  };

  const openPreview = async (f: FileRecord) => {
    const seq = ++previewSeqRef.current;
    setPreviewFile(f);
    setPreviewText('');
    const ext = f.filename.toLowerCase();
    if (
      f.mime_type.includes('text/plain') ||
      f.mime_type.includes('json') ||
      ext.endsWith('.txt') ||
      ext.endsWith('.md') ||
      ext.endsWith('.log')
    ) {
      try {
        const txt = await chatService.fetchTextFilePreview(f.url);
        if (previewSeqRef.current === seq) setPreviewText(txt);
      } catch {
        if (previewSeqRef.current === seq) setPreviewText('预览加载失败，请检查网络连接');
      }
    }
  };

  const moveFolder = async (rec: FileRecord) => {
    const next = await dialogs.prompt({
      title: '修改文件分类目录',
      message: `文件：${rec.filename}`,
      defaultValue: rec.folder || '/',
      placeholder: '例如 /资料 或 /安装包',
      confirmText: '保存路径',
    });
    if (next === null) return;
    try {
      await groupService.moveFileFolder(rec.id, next.trim() || '/');
      load();
      onToast('已更新文件夹分类');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const togglePin = async (rec: FileRecord) => {
    try {
      await groupService.pinFile(rec.id, !rec.pinned);
      load();
      onToast(!rec.pinned ? '已置顶（免自动过期删除）' : '已取消置顶');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const remove = async (rec: FileRecord) => {
    const ok = await dialogs.confirm({
      title: '删除群文件',
      message: `确定从服务端永久删除「${rec.filename}」？`,
      confirmText: '删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await groupService.deleteFile(rec.id);
      load();
      onToast('文件已删除');
    } catch (err: any) {
      onToast(err.message);
    }
  };

  const pct = quota > 0 ? Math.min(100, Math.round((usage / quota) * 100)) : 0;

  return (
    <div className="space-y-3.5">
      <div className="rounded-xl p-3 border text-xs space-y-2" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
        <div className="flex items-center justify-between">
          <span className="font-medium">群共享空间（{ttlDays} 天自删）</span>
          <span style={{ color: 'var(--text-secondary)' }}>{formatBytes(usage)} / {formatBytes(quota)}</span>
        </div>
        <div className="h-1.5 rounded-full overflow-hidden" style={{ background: 'var(--bg-input)' }}>
          <div className="h-full transition-all" style={{ width: `${pct}%`, background: 'var(--brand-solid)' }} />
        </div>
        <div className="flex gap-1.5 pt-1">
          <input className="pc-input text-[11px] py-1 flex-1" value={uploadFolder} onChange={(e) => setUploadFolder(e.target.value)} placeholder="分类路径，如 /资料" />
          <label className="btn-primary flex items-center justify-center gap-1 py-1 px-3 cursor-pointer shrink-0">
            <Upload size={13} />
            <span>{uploading ? `${uploadPct}%` : '上传'}</span>
            <input type="file" className="hidden" onChange={handleUpload} disabled={uploading} />
          </label>
        </div>
        {uploading && (
          <div className="space-y-1 pt-0.5">
            <div className="flex items-center justify-between text-[10px]" style={{ color: 'var(--brand)' }}>
              <span>正在上传到群共享空间…</span>
              <span className="font-mono">{uploadPct}%</span>
            </div>
            <div className="h-1 rounded-full overflow-hidden" style={{ background: 'var(--bg-input)' }}>
              <div className="h-full transition-all duration-150" style={{ width: `${uploadPct}%`, background: 'var(--brand-solid)' }} />
            </div>
          </div>
        )}
      </div>

      <div className="relative">
        <Search size={13} className="absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" style={{ color: 'var(--text-muted)' }} />
        <input className="pc-input pl-8 py-1.5 text-xs" value={fileQuery} onChange={(e) => setFileQuery(e.target.value)} placeholder="搜索群文件名或上传者…" />
      </div>

      {folders.length > 1 && (
        <div className="flex gap-1 flex-wrap">
          <button
            type="button"
            onClick={() => setFolderFilter('ALL')}
            className="px-2 py-0.5 rounded-md text-[11px] border-0 cursor-pointer"
            style={{ background: folderFilter === 'ALL' ? 'var(--bg-active)' : 'var(--bg-input)', color: folderFilter === 'ALL' ? 'var(--brand)' : 'var(--text-secondary)' }}
          >
            全部 ({files.length})
          </button>
          {folders.map((fo) => (
            <button
              key={fo}
              type="button"
              onClick={() => setFolderFilter(fo)}
              className="px-2 py-0.5 rounded-md text-[11px] border-0 cursor-pointer flex items-center gap-1"
              style={{ background: folderFilter === fo ? 'var(--bg-active)' : 'var(--bg-input)', color: folderFilter === fo ? 'var(--brand)' : 'var(--text-secondary)' }}
            >
              <Folder size={10} />{fo}
            </button>
          ))}
        </div>
      )}

      {visible.length === 0 ? (
        <div className="text-center py-10 text-xs" style={{ color: 'var(--text-muted)' }}>当前分类暂无群文件</div>
      ) : (
        <div className="space-y-2">
          {visible.map((f) => (
            <div key={f.id} className="rounded-xl p-3 border flex flex-col gap-1.5" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
              <div className="flex items-start gap-2.5">
                <FileText size={18} className="shrink-0 mt-0.5" style={{ color: 'var(--brand)' }} />
                <div className="min-w-0 flex-1">
                  <div className="text-xs font-medium break-all flex items-center gap-1">
                    {f.pinned && <Pin size={11} style={{ color: 'var(--warn)' }} />}
                    <span>{f.filename}</span>
                  </div>
                  <div className="text-[10px] mt-0.5" style={{ color: 'var(--text-muted)' }}>
                    {formatBytes(f.size_bytes)} · {f.uploader_name || '成员'} · {f.downloads} 次下载 · 目录 {f.folder || '/'}
                  </div>
                  <div className="text-[10px] font-mono opacity-60 truncate">SHA256: {f.sha256.slice(0, 16)}…</div>
                </div>
              </div>
              <div className="flex items-center justify-between pt-1">
                <span className="text-[10px]" style={{ color: f.pinned ? 'var(--ok)' : 'var(--warn)' }}>
                  {f.pinned ? '已置顶 · 免自动删除' : formatCountdown(f.expires_at)}
                </span>
                <div className="flex items-center gap-0.5">
                  {canPreview(f) && (
                    <button type="button" onClick={() => openPreview(f)} className="p-1.5 rounded-md border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10" style={{ color: 'var(--brand)' }} title="在线预览"><Eye size={13} /></button>
                  )}
                  <a href={chatService.authFileURL(f.url, true)} className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10" style={{ color: 'var(--text-primary)' }} title="下载"><Download size={13} /></a>
                  {(isAdmin || f.uploader_id === currentUserId) && (
                    <button type="button" onClick={() => moveFolder(f)} className="p-1.5 rounded-md border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10" style={{ color: 'var(--text-secondary)' }} title="移动目录"><Folder size={13} /></button>
                  )}
                  {isAdmin && (
                    <button type="button" onClick={() => togglePin(f)} className="p-1.5 rounded-md border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10" style={{ color: 'var(--text-secondary)' }} title={f.pinned ? '取消置顶' : '置顶免过期'}>{f.pinned ? <PinOff size={13} /> : <Pin size={13} />}</button>
                  )}
                  {(isAdmin || f.uploader_id === currentUserId) && (
                    <button type="button" onClick={() => remove(f)} className="p-1.5 rounded-md border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10" style={{ color: 'var(--danger)' }} title="删除"><Trash2 size={13} /></button>
                  )}
                </div>
              </div>
            </div>
          ))}
        </div>
      )}

      <Modal open={Boolean(previewFile)} onClose={() => setPreviewFile(null)} title={previewFile?.filename || '文件预览'} wide>
        {previewFile &&
          (previewFile.mime_type.startsWith('image/') && !previewFile.mime_type.toLowerCase().includes('svg') ? (
            <img src={chatService.authFileURL(previewFile.url)} alt={previewFile.filename} className="max-w-full max-h-[65vh] mx-auto block rounded-lg" />
          ) : previewFile.mime_type === 'application/pdf' ? (
            <iframe src={chatService.authFileURL(previewFile.url)} title={previewFile.filename} className="w-full h-[65vh] rounded-lg border-0" />
          ) : (
            <pre className="text-xs whitespace-pre-wrap break-words font-mono p-3 rounded-lg m-0" style={{ background: 'var(--bg-panel)' }}>
              {previewText || '加载中…'}
            </pre>
          ))}
      </Modal>
    </div>
  );
};
