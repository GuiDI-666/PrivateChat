import React, { useEffect, useRef, useState } from 'react';
import { Check, Copy, Image as ImageIcon, Mic, RefreshCw } from 'lucide-react';
import { chatService } from '../../services';
import { copyTextToClipboard, formatBytes } from '../../utils';

export const HighlightText: React.FC<{ text: string; query: string }> = React.memo(({ text, query }) => {
  const q = query.trim();
  if (!q) return <>{text}</>;
  const escaped = q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const parts = text.split(new RegExp(`(${escaped})`, 'gi'));
  return (
    <>
      {parts.map((p, i) =>
        p.toLowerCase() === q.toLowerCase() ? (
          <mark
            key={i}
            className="px-0.5 rounded"
            style={{ background: 'rgba(217,119,6,0.28)', color: 'inherit' }}
          >
            {p}
          </mark>
        ) : (
          p
        ),
      )}
    </>
  );
});

export const ChatImageBubble: React.FC<{
  url: string;
  filename?: string;
  sizeBytes?: number;
  expiresAt?: number;
  onPreview: (fullUrl: string) => void;
}> = React.memo(({ url, filename, sizeBytes, expiresAt, onPreview }) => {
  const [failed, setFailed] = useState(false);
  const [retrySeq, setRetrySeq] = useState(0);

  useEffect(() => {
    setFailed(false);
    setRetrySeq(0);
  }, [url]);

  const baseUrl = chatService.authFileURL(url);
  const fullUrl = retrySeq > 0 ? `${baseUrl}${baseUrl.includes('?') ? '&' : '?'}r=${retrySeq}` : baseUrl;
  const isExpired = Boolean(expiresAt && expiresAt > 0 && expiresAt <= Math.floor(Date.now() / 1000));

  if (failed || isExpired) {
    return (
      <div
        className="flex items-center gap-2 px-3 py-2.5 rounded-xl border text-xs min-w-[200px]"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)', color: 'var(--text-muted)' }}
      >
        <ImageIcon size={16} className="shrink-0 opacity-60" />
        <div className="min-w-0 flex-1">
          <div className="font-medium truncate">{filename || (isExpired ? '图片已过期' : '图片加载失败')}</div>
          <div className="text-[10px]">
            {isExpired ? '图片已超过服务端 24h 留存期并自动清理' : '网络波动或媒体暂不可用'}
          </div>
          {sizeBytes ? <div className="text-[10px] opacity-70">{formatBytes(sizeBytes)}</div> : null}
        </div>
        {!isExpired && (
          <button
            type="button"
            className="btn-ghost py-1 px-2 text-[10px] inline-flex items-center gap-1 shrink-0"
            onClick={() => {
              setFailed(false);
              setRetrySeq((n) => n + 1);
            }}
          >
            <RefreshCw size={10} />重试
          </button>
        )}
      </div>
    );
  }
  return (
    <img
      src={fullUrl}
      alt={filename || '图片'}
      loading="lazy"
      decoding="async"
      onError={() => setFailed(true)}
      className="max-w-[260px] max-h-[260px] rounded-xl object-cover cursor-zoom-in block border"
      style={{ borderColor: 'var(--border-subtle)' }}
      onClick={() => onPreview(baseUrl)}
    />
  );
});

export const ChatVoiceBubble: React.FC<{ url: string; duration?: number; expiresAt?: number }> = React.memo(
  ({ url, duration, expiresAt }) => {
    const [failed, setFailed] = useState(false);
    const [retrySeq, setRetrySeq] = useState(0);

    useEffect(() => {
      setFailed(false);
      setRetrySeq(0);
    }, [url]);

    const baseUrl = chatService.authFileURL(url);
    const fullUrl = retrySeq > 0 ? `${baseUrl}${baseUrl.includes('?') ? '&' : '?'}r=${retrySeq}` : baseUrl;
    const isExpired = Boolean(expiresAt && expiresAt > 0 && expiresAt <= Math.floor(Date.now() / 1000));

    if (failed || isExpired) {
      return (
        <div className="flex items-center gap-1.5 text-xs opacity-85">
          <Mic size={14} className="shrink-0" />
          <span>
            {isExpired ? '语音已超过服务端 24h 留存期并自动清理' : '语音加载失败'}
            {duration ? ` (${duration}")` : ''}
          </span>
          {!isExpired && (
            <button
              type="button"
              className="btn-ghost py-0.5 px-1.5 text-[10px] inline-flex items-center gap-1 shrink-0"
              onClick={() => {
                setFailed(false);
                setRetrySeq((n) => n + 1);
              }}
            >
              <RefreshCw size={10} />重试
            </button>
          )}
        </div>
      );
    }
    return (
      <div className="flex items-center gap-2 min-w-[180px]">
        <audio
          key={retrySeq}
          controls
          preload="none"
          src={fullUrl}
          onError={() => setFailed(true)}
          className="h-8 max-w-[210px]"
        />
        {duration && <span className="text-[11px] opacity-80 shrink-0">{duration}"</span>}
      </div>
    );
  },
);

export const CodeBlock: React.FC<{ code: string; lang: string; isMe: boolean }> = React.memo(({ code, lang, isMe }) => {
  const [status, setStatus] = useState<'idle' | 'copied' | 'failed'>('idle');
  const timerRef = useRef<number | null>(null);

  useEffect(
    () => () => {
      if (timerRef.current) window.clearTimeout(timerRef.current);
    },
    [],
  );

  const handleCopy = async () => {
    if (timerRef.current) window.clearTimeout(timerRef.current);
    const ok = await copyTextToClipboard(code);
    setStatus(ok ? 'copied' : 'failed');
    timerRef.current = window.setTimeout(() => setStatus('idle'), 1800);
  };

  return (
    <div
      className="group/code relative my-1 rounded-lg overflow-hidden"
      style={{ background: isMe ? 'rgba(0,0,0,0.22)' : 'var(--bg-elevated)', color: isMe ? '#fff' : 'var(--text-primary)' }}
    >
      <div
        className="flex items-center justify-between px-2.5 py-1 text-[10px] border-b"
        style={{
          borderColor: isMe ? 'rgba(255,255,255,0.12)' : 'var(--border-subtle)',
          color: isMe ? 'rgba(255,255,255,0.72)' : 'var(--text-muted)',
        }}
      >
        <span className="font-mono">{lang || 'code'}</span>
        <div className="flex items-center gap-1.5">
          <span role="status" className="text-[10px]">
            {status === 'copied' ? '已复制' : status === 'failed' ? '复制失败' : ''}
          </span>
          <button
            type="button"
            onClick={handleCopy}
            aria-label="复制代码块"
            className="min-w-[24px] min-h-[24px] px-1.5 py-0.5 rounded border-0 bg-transparent cursor-pointer inline-flex items-center gap-1 text-[10px] text-inherit opacity-80 hover:opacity-100 focus-visible:opacity-100"
            style={{ background: isMe ? 'rgba(255,255,255,0.12)' : 'var(--bg-input)' }}
          >
            {status === 'copied' ? <Check size={11} aria-hidden="true" /> : <Copy size={11} aria-hidden="true" />}
            <span>{status === 'copied' ? '已复制' : '复制'}</span>
          </button>
        </div>
      </div>
      <pre className="m-0 p-2 text-[11px] font-mono overflow-x-auto">
        <code>{code}</code>
      </pre>
    </div>
  );
});

const TRAILING_URL_PUNCT_RE = /[\u3000-\u303F\uFF00-\uFFEF,.)\]】》」'";；，。！？]+$/;

function splitSafeHttpToken(raw: string): { href: string; trailing: string } | null {
  const cleaned = raw.replace(TRAILING_URL_PUNCT_RE, '');
  if (!cleaned) return null;
  try {
    const parsed = new URL(cleaned);
    if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || !parsed.hostname) {
      return null;
    }
    return { href: cleaned, trailing: raw.slice(cleaned.length) };
  } catch {
    return null;
  }
}

// Safely render plain text with Markdown fenced code blocks, URLs, and @mentions
export function renderRichText(text: string, isMe: boolean, myNick: string): React.ReactNode {
  const parts = text.split(/(```[\s\S]*?```)/g);
  return parts.map((seg, idx) => {
    if (seg.startsWith('```') && seg.endsWith('```')) {
      const raw = seg.slice(3, -3);
      const langMatch = raw.match(/^([a-zA-Z0-9_+#.-]+)\n/);
      const lang = langMatch ? langMatch[1] : '';
      const inner = langMatch ? raw.slice(langMatch[0].length) : raw.replace(/^\n/, '');
      return <CodeBlock key={idx} code={inner} lang={lang} isMe={isMe} />;
    }
    const tokens = seg.split(/(https?:\/\/[^\s]+|@[^\s@]{1,20})/g);
    return (
      <span key={idx} className="whitespace-pre-wrap">
        {tokens.map((t, i) => {
          if (/^https?:\/\//.test(t)) {
            const safe = splitSafeHttpToken(t);
            if (!safe) return t;
            return (
              <React.Fragment key={i}>
                <a
                  href={safe.href}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="underline break-all"
                  style={{ color: isMe ? '#ccfbf1' : 'var(--brand)' }}
                >
                  {safe.href}
                </a>
                {safe.trailing}
              </React.Fragment>
            );
          }
          if (t.startsWith('@') && t.length > 1) {
            const isAtMe = t === `@${myNick}` || t === '@全体成员';
            return (
              <span
                key={i}
                className="px-1 rounded font-medium"
                style={{
                  background: isAtMe ? (isMe ? 'rgba(255,255,255,0.25)' : 'var(--brand-soft)') : 'transparent',
                  color: isAtMe ? (isMe ? '#fff' : 'var(--brand)') : 'inherit',
                }}
              >
                {t}
              </span>
            );
          }
          return t;
        })}
      </span>
    );
  });
}
