import React, { useEffect, useState } from 'react';
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Copy,
  Info,
  Lock,
  ShieldAlert,
} from 'lucide-react';
import type { BotCardPrivateModal as BotCardPrivateModalData } from '../../types';
import { copyTextToClipboard, resolveBotPrivateModalView, type BotPrivateModalTone } from '../../utils';
import { Modal } from '../Modal';

const TONE_STYLES: Record<
  BotPrivateModalTone,
  { accent: string; softBg: string; border: string; label: string }
> = {
  brand: {
    accent: 'var(--brand)',
    softBg: 'var(--brand-soft)',
    border: 'rgba(13,148,136,0.28)',
    label: '私密回执',
  },
  info: {
    accent: '#2563eb',
    softBg: 'rgba(37,99,235,0.1)',
    border: 'rgba(37,99,235,0.28)',
    label: '提示信息',
  },
  success: {
    accent: '#16a34a',
    softBg: 'rgba(22,163,74,0.12)',
    border: 'rgba(22,163,74,0.3)',
    label: '操作成功',
  },
  warn: {
    accent: '#d97706',
    softBg: 'rgba(217,119,6,0.14)',
    border: 'rgba(217,119,6,0.32)',
    label: '注意事项',
  },
  danger: {
    accent: '#dc2626',
    softBg: 'rgba(220,38,38,0.12)',
    border: 'rgba(220,38,38,0.32)',
    label: '操作失败',
  },
  neutral: {
    accent: '#64748b',
    softBg: 'rgba(100,116,139,0.12)',
    border: 'rgba(100,116,139,0.28)',
    label: '系统回执',
  },
};

function renderToneIcon(tone: NonNullable<BotCardPrivateModalData['tone']>) {
  switch (tone) {
    case 'success':
      return <CheckCircle2 size={13} aria-hidden="true" />;
    case 'warn':
      return <AlertTriangle size={13} aria-hidden="true" />;
    case 'danger':
      return <ShieldAlert size={13} aria-hidden="true" />;
    case 'info':
      return <Info size={13} aria-hidden="true" />;
    default:
      return <Lock size={12} aria-hidden="true" />;
  }
}

interface BotCardPrivateModalProps {
  modal: BotCardPrivateModalData | null;
  onClose: () => void;
  onToast: (msg: string) => void;
}

export const BotCardPrivateModal: React.FC<BotCardPrivateModalProps> = ({
  modal,
  onClose,
  onToast,
}) => {
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    setCopied(false);
  }, [modal]);

  const view = modal ? resolveBotPrivateModalView(modal) : null;
  const toneKey: BotPrivateModalTone = view?.tone || 'brand';
  const style = TONE_STYLES[toneKey];

  return (
    <Modal
      open={Boolean(view)}
      onClose={onClose}
      title={view?.title || '仅自己可见'}
    >
      {view && (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-2">
            <span
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-[11px] font-semibold"
              style={{ background: style.softBg, color: style.accent }}
            >
              {renderToneIcon(toneKey)}
              {style.label} · 仅自己可见 · 不会写入群聊记录
            </span>
          </div>

          {view.hasContent && (
            <pre
              className="m-0 p-3.5 rounded-xl border text-xs leading-relaxed whitespace-pre-wrap break-words font-mono select-text"
              style={{
                background: 'var(--bg-panel)',
                borderColor: style.border,
                color: 'var(--text-primary)',
              }}
            >
              {view.content}
            </pre>
          )}

          <div className="flex justify-end gap-2">
            {view.copyPayload && (
              <button
                type="button"
                className="btn-ghost inline-flex items-center gap-1.5"
                onClick={() => {
                  copyTextToClipboard(view.copyPayload).then((ok) => {
                    if (ok) {
                      setCopied(true);
                      onToast('已复制到剪贴板');
                    } else {
                      onToast('复制失败，请手动选中复制');
                    }
                  });
                }}
              >
                {copied ? <Check size={13} /> : <Copy size={13} />}
                {copied ? '已复制' : view.copyButtonLabel}
              </button>
            )}
            <button
              type="button"
              className="btn-primary"
              autoFocus
              onClick={onClose}
            >
              我知道了
            </button>
          </div>
        </div>
      )}
    </Modal>
  );
};
