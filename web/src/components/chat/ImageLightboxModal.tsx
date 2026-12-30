import React, { useEffect, useMemo, useState } from 'react';
import { ChevronLeft, ChevronRight, Download, RotateCw, ZoomIn, ZoomOut } from 'lucide-react';
import { chatService } from '../../services';
import type { Message } from '../../types';
import { formatTime, safeParseJSON } from '../../utils';
import { Modal } from '../Modal';

interface ImageLightboxModalProps {
  messages: Message[];
  previewImage: string | null;
  onChangePreview: (src: string | null) => void;
}

export const ImageLightboxModal: React.FC<ImageLightboxModalProps> = ({
  messages,
  previewImage,
  onChangePreview,
}) => {
  const [previewZoom, setPreviewZoom] = useState(1);
  const [previewRotate, setPreviewRotate] = useState(0);

  useEffect(() => {
    setPreviewZoom(1);
    setPreviewRotate(0);
  }, [previewImage]);

  const imageGallery = useMemo(() => {
    return messages
      .filter((m) => m.kind === 'image' && !m.recalled && Boolean(m.body))
      .map((m) => {
        const meta = safeParseJSON<any>(m.meta_json) || {};
        const src = chatService.authFileURL(m.body);
        const isDataUrl = m.body.startsWith('data:');
        return {
          key: m.client_msg_id || String(m.id),
          src,
          downloadUrl: isDataUrl ? m.body : chatService.authFileURL(m.body, true),
          filename: (meta.filename as string) || '图片.png',
          senderName: m.sender_name || '成员',
          createdAt: m.created_at,
        };
      });
  }, [messages]);

  const previewIndex = useMemo(() => {
    if (!previewImage) return -1;
    return imageGallery.findIndex((it) => it.src === previewImage);
  }, [previewImage, imageGallery]);

  const activePreviewItem = useMemo(() => {
    if (!previewImage) return null;
    if (previewIndex >= 0) return imageGallery[previewIndex];
    const isDataUrl = previewImage.startsWith('data:');
    return {
      key: previewImage,
      src: previewImage,
      downloadUrl: isDataUrl
        ? previewImage
        : previewImage.includes('download=1')
        ? previewImage
        : previewImage.includes('?')
        ? `${previewImage}&download=1`
        : `${previewImage}?download=1`,
      filename: '图片.png',
      senderName: '',
      createdAt: 0,
    };
  }, [previewImage, previewIndex, imageGallery]);

  useEffect(() => {
    if (!previewImage) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft' && previewIndex > 0) {
        e.preventDefault();
        onChangePreview(imageGallery[previewIndex - 1].src);
      } else if (e.key === 'ArrowRight' && previewIndex >= 0 && previewIndex < imageGallery.length - 1) {
        e.preventDefault();
        onChangePreview(imageGallery[previewIndex + 1].src);
      } else if (e.key === '+' || e.key === '=') {
        setPreviewZoom((z) => Math.min(3, +(z + 0.25).toFixed(2)));
      } else if (e.key === '-') {
        setPreviewZoom((z) => Math.max(0.5, +(z - 0.25).toFixed(2)));
      } else if (e.key === '0') {
        setPreviewZoom(1);
        setPreviewRotate(0);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [previewImage, previewIndex, imageGallery, onChangePreview]);

  return (
    <Modal
      open={Boolean(activePreviewItem)}
      onClose={() => onChangePreview(null)}
      title={
        activePreviewItem
          ? previewIndex >= 0 && imageGallery.length > 1
            ? `图片预览 (${previewIndex + 1} / ${imageGallery.length})`
            : '图片预览'
          : '图片预览'
      }
      wide
    >
      {activePreviewItem && (
        <div className="space-y-3">
          {(activePreviewItem.senderName || activePreviewItem.filename) && (
            <div className="flex items-center justify-between gap-2 text-[11px]" style={{ color: 'var(--text-muted)' }}>
              <span className="truncate font-medium" style={{ color: 'var(--text-secondary)' }}>
                {activePreviewItem.filename}
              </span>
              {activePreviewItem.senderName && (
                <span className="shrink-0">
                  {activePreviewItem.senderName}
                  {activePreviewItem.createdAt ? ` · ${formatTime(activePreviewItem.createdAt)}` : ''}
                </span>
              )}
            </div>
          )}
          <div
            className="relative flex items-center justify-center overflow-auto rounded-xl border min-h-[260px] max-h-[62vh] p-2"
            style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
            onWheel={(e) => {
              e.preventDefault();
              setPreviewZoom((z) => {
                const next = e.deltaY < 0 ? z + 0.15 : z - 0.15;
                return Math.max(0.5, Math.min(3, +next.toFixed(2)));
              });
            }}
          >
            {previewIndex > 0 && (
              <button
                type="button"
                onClick={() => onChangePreview(imageGallery[previewIndex - 1].src)}
                aria-label="上一张图片"
                title="上一张 (←)"
                className="absolute left-2 top-1/2 -translate-y-1/2 z-10 w-8 h-8 rounded-full border-0 cursor-pointer flex items-center justify-center text-white shadow"
                style={{ background: 'rgba(15, 23, 42, 0.6)' }}
              >
                <ChevronLeft size={18} />
              </button>
            )}
            <img
              src={activePreviewItem.src}
              alt={activePreviewItem.filename}
              className="max-w-full max-h-[58vh] block rounded-lg transition-transform duration-150 select-none"
              style={{ transform: `scale(${previewZoom}) rotate(${previewRotate}deg)` }}
            />
            {previewIndex >= 0 && previewIndex < imageGallery.length - 1 && (
              <button
                type="button"
                onClick={() => onChangePreview(imageGallery[previewIndex + 1].src)}
                aria-label="下一张图片"
                title="下一张 (→)"
                className="absolute right-2 top-1/2 -translate-y-1/2 z-10 w-8 h-8 rounded-full border-0 cursor-pointer flex items-center justify-center text-white shadow"
                style={{ background: 'rgba(15, 23, 42, 0.6)' }}
              >
                <ChevronRight size={18} />
              </button>
            )}
          </div>
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <div className="flex items-center gap-1">
              <button
                type="button"
                className="btn-ghost p-1.5"
                title="缩小 (-)"
                onClick={() => setPreviewZoom((z) => Math.max(0.5, +(z - 0.25).toFixed(2)))}
              >
                <ZoomOut size={14} />
              </button>
              <button
                type="button"
                className="btn-ghost py-1 px-2 text-[11px] font-mono"
                title="重置缩放与旋转 (0)"
                onClick={() => {
                  setPreviewZoom(1);
                  setPreviewRotate(0);
                }}
              >
                {Math.round(previewZoom * 100)}%
              </button>
              <button
                type="button"
                className="btn-ghost p-1.5"
                title="放大 (+)"
                onClick={() => setPreviewZoom((z) => Math.min(3, +(z + 0.25).toFixed(2)))}
              >
                <ZoomIn size={14} />
              </button>
              <button
                type="button"
                className="btn-ghost p-1.5"
                title="顺时针旋转 90°"
                onClick={() => setPreviewRotate((r) => (r + 90) % 360)}
              >
                <RotateCw size={14} />
              </button>
            </div>
            <a
              href={activePreviewItem.downloadUrl}
              download={activePreviewItem.filename}
              className="btn-primary text-xs py-1.5 px-3.5 inline-flex items-center gap-1.5 no-underline"
            >
              <Download size={13} />保存图片
            </a>
          </div>
        </div>
      )}
    </Modal>
  );
};
