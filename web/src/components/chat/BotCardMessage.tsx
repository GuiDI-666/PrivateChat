import React, { useEffect, useId, useState } from 'react';
import { Bot, CheckCircle2, ExternalLink, Eye, EyeOff, Loader2, Lock, Shield, Terminal } from 'lucide-react';
import { chatService } from '../../services';
import type { BotCard, BotCardAction, GroupMember } from '../../types';
import { useDialogs } from '../Dialogs';

const THEME_STYLES: Record<
  NonNullable<BotCard['theme']>,
  { accent: string; softBg: string; tagColor: string }
> = {
  brand: { accent: 'var(--brand)', softBg: 'var(--brand-soft)', tagColor: 'var(--brand)' },
  info: { accent: '#2563eb', softBg: 'rgba(37,99,235,0.1)', tagColor: '#2563eb' },
  success: { accent: '#16a34a', softBg: 'rgba(22,163,74,0.12)', tagColor: '#16a34a' },
  warn: { accent: '#d97706', softBg: 'rgba(217,119,6,0.14)', tagColor: '#d97706' },
  danger: { accent: '#dc2626', softBg: 'rgba(220,38,38,0.12)', tagColor: '#dc2626' },
  neutral: { accent: '#64748b', softBg: 'rgba(100,116,139,0.12)', tagColor: '#64748b' },
};

function isSafeHttpLink(raw?: string): string {
  if (!raw) return '';
  try {
    const u = new URL(raw);
    if ((u.protocol === 'http:' || u.protocol === 'https:') && u.hostname) {
      return raw;
    }
  } catch {
    // ignore
  }
  return '';
}

function renderCardMarkdown(text: string): React.ReactNode {
  const lines = text.split(/\r?\n/);
  return lines.map((line, lineIdx) => {
    const parts = line.split(/(\*\*[^*]+\*\*|`[^`]+`)/g);
    const rendered = parts.map((p, idx) => {
      if (p.startsWith('**') && p.endsWith('**') && p.length > 4) {
        return <strong key={idx}>{p.slice(2, -2)}</strong>;
      }
      if (p.startsWith('`') && p.endsWith('`') && p.length > 2) {
        return (
          <code
            key={idx}
            className="px-1 py-0.5 rounded font-mono text-[11px]"
            style={{ background: 'var(--bg-input)', color: 'var(--brand)' }}
          >
            {p.slice(1, -1)}
          </code>
        );
      }
      return p;
    });
    return (
      <div key={lineIdx} className={lineIdx > 0 ? 'mt-0.5' : undefined}>
        {rendered.length > 0 ? rendered : '\u00A0'}
      </div>
    );
  });
}

function initInputValues(card: BotCard): Record<string, string> {
  const init: Record<string, string> = {};
  (card.inputs || []).forEach((inp) => {
    if (inp.type === 'password') {
      init[inp.name] = '';
    } else if (inp.type === 'checkbox') {
      init[inp.name] = inp.default_value === 'true' || inp.default_value === '1' ? 'true' : 'false';
    } else if (inp.type === 'select') {
      init[inp.name] = inp.default_value || inp.options?.[0]?.value || '';
    } else {
      init[inp.name] = inp.default_value || '';
    }
  });
  return init;
}

interface BotCardMessageProps {
  card: BotCard;
  isGroupAdmin: boolean;
  groupMembers?: GroupMember[];
  resolveImageURL?: (url: string) => string;
  onAction: (actionId: string, inputs: Record<string, string>) => Promise<boolean | void>;
  onRunCommand?: (cmd: string) => void;
  onPreviewImage?: (fullUrl: string) => void;
}

export const BotCardMessage: React.FC<BotCardMessageProps> = React.memo(
  ({ card, isGroupAdmin, groupMembers = [], resolveImageURL, onAction, onRunCommand, onPreviewImage }) => {
    const dialogs = useDialogs();
    const idPrefix = useId();
    const [busyActionId, setBusyActionId] = useState<string | null>(null);
    const [imgBroken, setImgBroken] = useState(false);
    const [values, setValues] = useState<Record<string, string>>(() => initInputValues(card));
    const [revealedPasswords, setRevealedPasswords] = useState<Record<string, boolean>>({});

    const inputsSchemaKey = (card.inputs || [])
      .map((inp) => `${inp.name}:${inp.type}:${inp.default_value || ''}:${(inp.options || []).map((o) => o.value).join(',')}`)
      .join('|');

    useEffect(() => {
      setImgBroken(false);
    }, [card.image_url]);

    // Reconcile inputs cleanly whenever card ID, version, or input schema updates (drops stale keys & invalid select values)
    useEffect(() => {
      const defaults = initInputValues(card);
      const activePasswordNames = new Set(
        (card.inputs || []).filter((inp) => inp.type === 'password').map((inp) => inp.name),
      );
      setValues((prev) => {
        const next: Record<string, string> = {};
        (card.inputs || []).forEach((inp) => {
          const prevVal = prev[inp.name];
          if (inp.type === 'select') {
            const opts = inp.options || [];
            const validPrev = prevVal !== undefined && opts.some((o) => o.value === prevVal);
            next[inp.name] = validPrev ? prevVal : defaults[inp.name];
          } else if (prevVal !== undefined) {
            next[inp.name] = prevVal;
          } else {
            next[inp.name] = defaults[inp.name];
          }
        });
        return next;
      });
      setRevealedPasswords((prev) => {
        const next: Record<string, boolean> = {};
        activePasswordNames.forEach((name) => {
          if (prev[name]) next[name] = true;
        });
        return next;
      });
    }, [card.id, card.version, inputsSchemaKey]);

    const theme = THEME_STYLES[card.theme || 'brand'] || THEME_STYLES.brand;
    const authImg = card.image_url
      ? (resolveImageURL ? resolveImageURL(card.image_url) : chatService.authFileURL(card.image_url))
      : '';
    const prog = card.progress;
    const progPct = prog && prog.max > 0 ? Math.min(100, Math.max(0, Math.round((prog.value / prog.max) * 100))) : 0;
    const progTheme = prog ? THEME_STYLES[prog.tone || card.theme || 'brand'] || THEME_STYLES.brand : theme;

    const handleButtonClick = async (act: BotCardAction) => {
      if (card.disabled || act.disabled || busyActionId) return;
      if (act.role_limit === 'admin' && !isGroupAdmin) return;
      if (act.confirm) {
        const ok = await dialogs.confirm({
          title: act.label,
          message: act.confirm,
          confirmText: '确认执行',
          danger: act.style === 'danger',
        });
        if (!ok) return;
      }
      if (act.type === 'command') {
        if (act.value) onRunCommand?.(act.value);
        return;
      }
      if (act.type === 'callback') {
        setBusyActionId(act.id);
        try {
          const ok = await onAction(act.id, values);
          if (ok !== false) {
            const pwdNames = (card.inputs || []).filter((i) => i.type === 'password').map((i) => i.name);
            if (pwdNames.length > 0) {
              setValues((prev) => {
                const next = { ...prev };
                pwdNames.forEach((k) => {
                  next[k] = '';
                });
                return next;
              });
              setRevealedPasswords({});
            }
          }
        } finally {
          setBusyActionId(null);
        }
      }
    };

    const actionBtnStyle = (style?: BotCardAction['style'], disabled?: boolean): React.CSSProperties => {
      if (disabled) {
        return {
          background: 'var(--bg-input)',
          color: 'var(--text-muted)',
          borderColor: 'var(--border-subtle)',
          opacity: 0.65,
          cursor: 'not-allowed',
        };
      }
      switch (style) {
        case 'primary':
          return { background: 'var(--brand-solid)', color: '#fff', borderColor: 'transparent' };
        case 'success':
          return { background: '#16a34a', color: '#fff', borderColor: 'transparent' };
        case 'danger':
          return { background: '#dc2626', color: '#fff', borderColor: 'transparent' };
        default:
          return {
            background: 'var(--bg-panel)',
            color: 'var(--text-primary)',
            borderColor: 'var(--border-subtle)',
          };
      }
    };

    return (
      <div
        className="w-[348px] max-w-full rounded-2xl border overflow-hidden shadow-sm text-xs"
        style={{
          background: 'var(--bg-elevated)',
          borderColor: 'var(--border-subtle)',
          color: 'var(--text-primary)',
        }}
      >
        {/* Top theme bar */}
        <div className="h-1 w-full" style={{ background: theme.accent }} />

        <div className="p-3.5 space-y-2.5">
          {/* Header + badges */}
          <div className="flex items-start justify-between gap-2">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5 flex-wrap">
                {card.header_tag && (
                  <span
                    className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-semibold shrink-0"
                    style={{ background: theme.softBg, color: theme.tagColor }}
                  >
                    <Bot size={10} />
                    {card.header_tag}
                  </span>
                )}
                {(card.badges || []).map((b, idx) => {
                  const bt = THEME_STYLES[b.tone || 'neutral'] || THEME_STYLES.neutral;
                  return (
                    <span
                      key={idx}
                      className="inline-flex items-center px-1.5 py-0.5 rounded text-[10px] font-medium shrink-0"
                      style={{ background: bt.softBg, color: bt.tagColor }}
                    >
                      {b.text}
                    </span>
                  );
                })}
                {card.disabled && (
                  <span
                    className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded text-[10px] font-medium shrink-0"
                    style={{ background: 'var(--bg-input)', color: 'var(--text-muted)' }}
                  >
                    <Lock size={9} />已锁定
                  </span>
                )}
              </div>
              <div className="text-[13.5px] font-bold mt-1 leading-snug break-words">{card.title}</div>
              {card.subtitle && (
                <div className="text-[11px] mt-0.5 leading-snug break-words" style={{ color: 'var(--text-secondary)' }}>
                  {card.subtitle}
                </div>
              )}
            </div>
          </div>

          {/* Optional authenticated card image */}
          {authImg && !imgBroken && (
            <img
              src={authImg}
              alt={card.title}
              loading="lazy"
              onError={() => setImgBroken(true)}
              className="w-full max-h-44 object-cover rounded-xl border cursor-zoom-in block"
              style={{ borderColor: 'var(--border-subtle)' }}
              onClick={() => onPreviewImage?.(authImg)}
            />
          )}

          {/* Markdown body */}
          {card.markdown && (
            <div
              className="text-[12px] leading-relaxed break-words"
              style={{ color: 'var(--text-primary)' }}
            >
              {renderCardMarkdown(card.markdown)}
            </div>
          )}

          {/* Generic progress primitive */}
          {prog && prog.max > 0 && (
            <div className="space-y-1">
              <div className="flex items-center justify-between gap-2 text-[11px]">
                <span className="truncate font-medium" style={{ color: 'var(--text-secondary)' }}>
                  {prog.label || '当前进度'}
                </span>
                <span className="shrink-0 font-mono text-[10.5px]" style={{ color: progTheme.tagColor }}>
                  {prog.value} / {prog.max}
                  {prog.show_percent ? ` (${progPct}%)` : ''}
                </span>
              </div>
              <div
                role="progressbar"
                aria-valuenow={prog.value}
                aria-valuemin={0}
                aria-valuemax={prog.max}
                aria-label={prog.label || '进度'}
                className="h-2 w-full rounded-full overflow-hidden"
                style={{ background: 'var(--bg-input)' }}
              >
                <div
                  className="h-full rounded-full transition-all duration-300"
                  style={{ width: `${progPct}%`, background: progTheme.accent }}
                />
              </div>
            </div>
          )}

          {/* Structured key-value fields */}
          {card.fields && card.fields.length > 0 && (
            <div
              className="grid grid-cols-2 gap-2 rounded-xl p-2.5 border"
              style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
            >
              {card.fields.map((f, idx) => (
                <div key={idx} className={f.short ? 'col-span-1 min-w-0' : 'col-span-2 min-w-0'}>
                  <div className="text-[10px]" style={{ color: 'var(--text-muted)' }}>
                    {f.label}
                  </div>
                  <div className="text-[11.5px] font-medium break-words mt-0.5">{f.value}</div>
                </div>
              ))}
            </div>
          )}

          {/* Generic interactive form inputs */}
          {card.inputs && card.inputs.length > 0 && !card.disabled && (
            <div className="space-y-2 pt-0.5">
              {card.inputs.map((inp) => {
                const inputId = `${idPrefix}-${inp.name}`;
                if (inp.type === 'checkbox') {
                  const checked = values[inp.name] === 'true';
                  return (
                    <div key={inp.name} className="flex items-center gap-2 pt-0.5">
                      <input
                        id={inputId}
                        name={inp.name}
                        type="checkbox"
                        checked={checked}
                        required={inp.required}
                        onChange={(e) =>
                          setValues((p) => ({ ...p, [inp.name]: e.target.checked ? 'true' : 'false' }))
                        }
                      />
                      <label htmlFor={inputId} className="text-[11.5px] cursor-pointer select-none">
                        {inp.label || inp.name}
                        {inp.required && <span style={{ color: 'var(--danger)' }}> *</span>}
                      </label>
                    </div>
                  );
                }
                return (
                  <div key={inp.name} className="space-y-1">
                    {inp.label && (
                      <label htmlFor={inputId} className="block text-[11px] font-medium" style={{ color: 'var(--text-secondary)' }}>
                        {inp.label}
                        {inp.required && <span style={{ color: 'var(--danger)' }}> *</span>}
                      </label>
                    )}
                    {inp.type === 'select' ? (
                      <select
                        id={inputId}
                        name={inp.name}
                        className="pc-input py-1.5 text-xs"
                        value={values[inp.name] ?? ''}
                        required={inp.required}
                        onChange={(e) => setValues((p) => ({ ...p, [inp.name]: e.target.value }))}
                      >
                        {(inp.options || []).map((opt) => (
                          <option key={opt.value} value={opt.value}>
                            {opt.label}
                          </option>
                        ))}
                      </select>
                    ) : inp.type === 'member_select' ? (
                      <select
                        id={inputId}
                        name={inp.name}
                        className="pc-input py-1.5 text-xs"
                        value={values[inp.name] ?? ''}
                        required={inp.required}
                        onChange={(e) => setValues((p) => ({ ...p, [inp.name]: e.target.value }))}
                      >
                        <option value="">{inp.placeholder || '请选择群成员…'}</option>
                        {groupMembers.map((m) => {
                          const display = m.card_name
                            ? `${m.card_name}（${m.nickname}）`
                            : m.nickname;
                          const roleTag = m.role === 'owner' ? ' [群主]' : m.role === 'admin' ? ' [管理]' : '';
                          return (
                            <option key={m.user_id} value={String(m.user_id)}>
                              {display}{roleTag} (UID:{m.user_id})
                            </option>
                          );
                        })}
                      </select>
                    ) : inp.type === 'textarea' ? (
                      <textarea
                        id={inputId}
                        name={inp.name}
                        rows={2}
                        className="pc-input py-1.5 text-xs resize-y"
                        value={values[inp.name] ?? ''}
                        maxLength={inp.max_length || 300}
                        placeholder={inp.placeholder || ''}
                        required={inp.required}
                        onChange={(e) => setValues((p) => ({ ...p, [inp.name]: e.target.value }))}
                      />
                    ) : inp.type === 'number' ? (
                      <input
                        id={inputId}
                        name={inp.name}
                        type="number"
                        inputMode="numeric"
                        className="pc-input py-1.5 text-xs"
                        value={values[inp.name] ?? ''}
                        min={inp.min}
                        max={inp.max}
                        step={inp.step || 1}
                        placeholder={inp.placeholder || ''}
                        required={inp.required}
                        onChange={(e) => setValues((p) => ({ ...p, [inp.name]: e.target.value }))}
                      />
                    ) : inp.type === 'password' ? (
                      <div className="relative flex items-center">
                        <input
                          id={inputId}
                          name={inp.name}
                          type={revealedPasswords[inp.name] ? 'text' : 'password'}
                          autoComplete="off"
                          autoCorrect="off"
                          autoCapitalize="none"
                          spellCheck={false}
                          className="pc-input py-1.5 pr-8 text-xs"
                          value={values[inp.name] ?? ''}
                          maxLength={inp.max_length || 120}
                          placeholder={inp.placeholder || ''}
                          required={inp.required}
                          onChange={(e) => setValues((p) => ({ ...p, [inp.name]: e.target.value }))}
                        />
                        <button
                          type="button"
                          aria-pressed={Boolean(revealedPasswords[inp.name])}
                          aria-label={revealedPasswords[inp.name] ? '隐藏密码' : '显示密码'}
                          onClick={() =>
                            setRevealedPasswords((p) => ({ ...p, [inp.name]: !p[inp.name] }))
                          }
                          className="absolute right-2 p-1 rounded border-0 bg-transparent cursor-pointer"
                          style={{ color: 'var(--text-muted)' }}
                        >
                          {revealedPasswords[inp.name] ? <EyeOff size={13} /> : <Eye size={13} />}
                        </button>
                      </div>
                    ) : (
                      <input
                        id={inputId}
                        name={inp.name}
                        type="text"
                        className="pc-input py-1.5 text-xs"
                        value={values[inp.name] ?? ''}
                        maxLength={inp.max_length || 120}
                        placeholder={inp.placeholder || ''}
                        required={inp.required}
                        onChange={(e) => setValues((p) => ({ ...p, [inp.name]: e.target.value }))}
                      />
                    )}
                  </div>
                );
              })}
            </div>
          )}

          {/* Live status banner */}
          {card.status_text && (
            <div
              role="status"
              aria-live="polite"
              className="flex items-start gap-1.5 px-2.5 py-1.5 rounded-lg text-[11px] font-medium break-words"
              style={{ background: theme.softBg, color: theme.tagColor }}
            >
              <CheckCircle2 size={13} className="shrink-0 mt-0.5" />
              <span>{card.status_text}</span>
            </div>
          )}

          {/* Interactive actions */}
          {card.actions && card.actions.length > 0 && (
            <div className="flex flex-wrap gap-1.5 pt-0.5">
              {card.actions.map((act) => {
                const roleBlocked = act.role_limit === 'admin' && !isGroupAdmin;
                const isDisabled = Boolean(card.disabled || act.disabled || roleBlocked || busyActionId);
                if (act.type === 'link') {
                  const href = isSafeHttpLink(act.url);
                  if (!href) return null;
                  return (
                    <a
                      key={act.id}
                      href={href}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex items-center justify-center gap-1 px-2.5 py-1.5 rounded-lg border text-[11px] font-medium no-underline transition hover:opacity-90"
                      style={actionBtnStyle(act.style, false)}
                    >
                      <span>{act.label}</span>
                      <ExternalLink size={11} />
                    </a>
                  );
                }
                const isBusy = busyActionId === act.id;
                return (
                  <button
                    key={act.id}
                    type="button"
                    disabled={isDisabled}
                    title={roleBlocked ? '仅群主或管理员可点击该管理按钮' : act.label}
                    onClick={() => handleButtonClick(act)}
                    className="inline-flex items-center justify-center gap-1 px-2.5 py-1.5 rounded-lg border text-[11px] font-medium cursor-pointer transition hover:opacity-90"
                    style={actionBtnStyle(act.style, isDisabled)}
                  >
                    {isBusy ? (
                      <Loader2 size={11} className="animate-spin" />
                    ) : act.role_limit === 'admin' ? (
                      <Shield size={11} />
                    ) : act.type === 'command' ? (
                      <Terminal size={11} />
                    ) : null}
                    <span>{act.label}</span>
                  </button>
                );
              })}
            </div>
          )}

          {/* Footer */}
          {card.footer && (
            <div
              className="pt-2 border-t text-[10px] leading-snug break-words"
              style={{ borderColor: 'var(--border-subtle)', color: 'var(--text-muted)' }}
            >
              {card.footer}
            </div>
          )}
        </div>
      </div>
    );
  },
);
