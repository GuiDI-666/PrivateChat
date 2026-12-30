import React, { useEffect, useState } from 'react';
import { Download, RefreshCw, ShieldCheck, Sparkles } from 'lucide-react';
import {
  chatService,
  downloadAndInstallUpdate,
  isTauri,
  onUpdateProgress,
  type UpdateProgressEvent,
} from '../services';
import type { AppRelease } from '../types';
import { formatBytes, formatTime } from '../utils';
import { Modal } from './Modal';

function renderInlineMarkdown(text: string): React.ReactNode {
  const parts = text.split(/(\*\*[^*]+\*\*|`[^`]+`)/g);
  return parts.map((part, i) => {
    if (part.startsWith('**') && part.endsWith('**') && part.length > 4) {
      return <strong key={i}>{part.slice(2, -2)}</strong>;
    }
    if (part.startsWith('`') && part.endsWith('`') && part.length > 2) {
      return (
        <code
          key={i}
          className="px-1 py-0.5 rounded font-mono text-[11px]"
          style={{ background: 'var(--bg-input)', color: 'var(--brand)' }}
        >
          {part.slice(1, -1)}
        </code>
      );
    }
    return part;
  });
}

export function renderReleaseNotes(notes: string): React.ReactNode {
  const lines = (notes || '').split(/\r?\n/);
  const items: React.ReactNode[] = [];
  let bullets: string[] = [];

  const flushBullets = (key: number) => {
    if (bullets.length === 0) return;
    items.push(
      <ul key={`ul-${key}`} className="list-disc pl-5 my-1.5 space-y-1 text-xs leading-relaxed">
        {bullets.map((b, i) => (
          <li key={i}>{renderInlineMarkdown(b)}</li>
        ))}
      </ul>,
    );
    bullets = [];
  };

  lines.forEach((raw, idx) => {
    const line = raw.trim();
    if (!line) {
      flushBullets(idx);
      return;
    }
    if (line.startsWith('- ') || line.startsWith('* ') || line.startsWith('• ')) {
      bullets.push(line.slice(2).trim());
      return;
    }
    flushBullets(idx);
    if (line.startsWith('### ') || line.startsWith('## ')) {
      items.push(
        <div key={idx} className="font-semibold text-xs mt-2.5 mb-1" style={{ color: 'var(--brand)' }}>
          {line.replace(/^#{2,3}\s+/, '')}
        </div>,
      );
    } else {
      items.push(
        <p key={idx} className="text-xs leading-relaxed my-1">
          {renderInlineMarkdown(line)}
        </p>,
      );
    }
  });
  flushBullets(lines.length);
  return items.length > 0 ? items : <p className="text-xs" style={{ color: 'var(--text-muted)' }}>暂无更新说明</p>;
}

interface UpdateModalProps {
  open: boolean;
  currentVersion: string;
  release: AppRelease | null;
  onClose: () => void;
  onSkip: (version: string) => void;
  onToast: (msg: string) => void;
}

export const UpdateModal: React.FC<UpdateModalProps> = ({
  open,
  currentVersion,
  release,
  onClose,
  onSkip,
  onToast,
}) => {
  const [installing, setInstalling] = useState(false);
  const [progress, setProgress] = useState<UpdateProgressEvent | null>(null);
  const [errMsg, setErrMsg] = useState('');

  useEffect(() => {
    setErrMsg('');
    setProgress(null);
  }, [open, release?.version]);

  useEffect(() => {
    if (!open) return;
    let active = true;
    let unlisten: (() => void) | null = null;
    onUpdateProgress((p) => {
      if (active) setProgress(p);
    }).then((fn) => {
      if (active) unlisten = fn;
      else fn();
    });
    return () => {
      active = false;
      unlisten?.();
    };
  }, [open]);

  if (!release) return null;

  const dlUrl = chatService.buildAPIURL(release.download_url);
  const pct =
    progress && progress.total > 0
      ? Math.min(100, Math.round((progress.downloaded / progress.total) * 100))
      : 0;

  const handleInstall = async () => {
    setErrMsg('');
    if (!isTauri()) {
      window.open(dlUrl, '_blank', 'noopener,noreferrer');
      return;
    }
    setInstalling(true);
    setProgress({ stage: 'downloading', downloaded: 0, total: release.size_bytes });
    try {
      await downloadAndInstallUpdate({
        url: dlUrl,
        filename: release.filename,
        expectedSha256: release.sha256,
        totalBytes: release.size_bytes,
      });
      onToast('校验通过，正在启动安装向导完成更新…');
    } catch (err: any) {
      setErrMsg(err?.message || '自动更新失败，请尝试手动下载安装包');
      setInstalling(false);
      setProgress(null);
    }
  };

  return (
    <Modal
      open={open}
      onClose={() => {
        if (!installing) onClose();
      }}
      title={release.mandatory ? '发现必选版本更新' : '发现新版本'}
    >
      <div className="space-y-4">
        <div
          className="rounded-xl p-3.5 border flex items-start justify-between gap-3"
          style={{ background: 'var(--brand-soft)', borderColor: 'var(--border-subtle)' }}
        >
          <div className="space-y-1 min-w-0">
            <div className="flex items-center gap-2 flex-wrap">
              <Sparkles size={15} style={{ color: 'var(--brand)' }} />
              <span className="text-sm font-semibold">{release.title}</span>
              {release.mandatory && (
                <span
                  className="text-[10px] px-1.5 py-0.5 rounded font-medium"
                  style={{ background: 'rgba(217,119,6,0.2)', color: 'var(--warn)' }}
                >
                  强制更新
                </span>
              )}
            </div>
            <div className="text-[11px]" style={{ color: 'var(--text-secondary)' }}>
              当前 V{currentVersion} → 最新 <strong>V{release.version}</strong> · {formatBytes(release.size_bytes)} · 发布于 {formatTime(release.created_at)}
            </div>
          </div>
        </div>

        <div
          className="rounded-xl p-3.5 border space-y-1 max-h-56 overflow-y-auto scroller"
          style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
        >
          <div className="text-[11px] font-semibold mb-1" style={{ color: 'var(--text-secondary)' }}>
            版本更新内容简介
          </div>
          {renderReleaseNotes(release.notes)}
        </div>

        <div className="flex items-center gap-1.5 text-[10px] font-mono break-all" style={{ color: 'var(--text-muted)' }}>
          <ShieldCheck size={13} className="shrink-0" style={{ color: 'var(--brand)' }} />
          <span>SHA-256: {release.sha256 ? `${release.sha256.slice(0, 24)}…` : '无'}</span>
        </div>

        {installing && progress && (
          <div className="space-y-1.5">
            <div className="flex items-center justify-between text-[11px]" style={{ color: 'var(--text-secondary)' }}>
              <span>
                {progress.stage === 'verifying'
                  ? '正在校验 SHA-256 完整性…'
                  : progress.stage === 'launching'
                  ? '校验通过，正在启动安装向导…'
                  : `正在下载更新包（${formatBytes(progress.downloaded)} / ${formatBytes(progress.total || release.size_bytes)}）`}
              </span>
              <span className="font-mono font-semibold" style={{ color: 'var(--brand)' }}>
                {progress.stage === 'downloading' ? `${pct}%` : '100%'}
              </span>
            </div>
            <div className="h-2 rounded-full overflow-hidden" style={{ background: 'var(--bg-input)' }}>
              <div
                className="h-full rounded-full transition-all duration-200"
                style={{
                  width: `${progress.stage === 'downloading' ? Math.max(4, pct) : 100}%`,
                  background: 'var(--brand-solid)',
                }}
              />
            </div>
          </div>
        )}

        {errMsg && (
          <div className="text-xs px-3 py-2 rounded-lg" style={{ background: 'rgba(220,38,38,0.12)', color: 'var(--danger)' }}>
            {errMsg}
          </div>
        )}

        <div className="flex items-center justify-end gap-2 pt-1 flex-wrap">
          {!release.mandatory && (
            <button
              type="button"
              className="btn-ghost text-xs py-1.5 px-3"
              disabled={installing}
              onClick={() => {
                onSkip(release.version);
                onClose();
              }}
            >
              稍后提醒
            </button>
          )}
          <a
            href={dlUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1 no-underline"
            style={{ color: 'var(--text-secondary)' }}
          >
            <Download size={13} />手动下载
          </a>
          <button
            type="button"
            className="btn-primary text-xs py-1.5 px-4 inline-flex items-center gap-1.5"
            disabled={installing}
            onClick={handleInstall}
          >
            <RefreshCw size={13} className={installing ? 'animate-spin' : ''} />
            {installing ? '正在下载并校验…' : isTauri() ? '立即下载并更新' : '下载安装包'}
          </button>
        </div>
      </div>
    </Modal>
  );
};
