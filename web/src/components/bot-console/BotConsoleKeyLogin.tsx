import React, { useEffect, useState } from 'react';
import { Eye, EyeOff, KeyRound, Lock, Moon, ShieldCheck, Sun } from 'lucide-react';
import { botConsoleService } from '../../services';
import type { BotConsoleSessionInfo } from '../../types';

interface BotConsoleKeyLoginProps {
  dark: boolean;
  onToggleDark: () => void;
  onAuthenticated: (session: BotConsoleSessionInfo) => void;
}

export const BotConsoleKeyLogin: React.FC<BotConsoleKeyLoginProps> = ({
  dark,
  onToggleDark,
  onAuthenticated,
}) => {
  const [serverName, setServerName] = useState('PrivateChat');
  const [version, setVersion] = useState('');
  const [keyInput, setKeyInput] = useState('');
  const [showKey, setShowKey] = useState(false);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    botConsoleService
      .getInfo()
      .then((info) => {
        if (info.server_name) setServerName(info.server_name);
        if (info.version) setVersion(info.version);
      })
      .catch(() => {});
  }, []);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = keyInput.trim();
    if (!trimmed) {
      setError('请输入管理密钥或机器人 API Token');
      return;
    }
    setError('');
    setLoading(true);
    try {
      const res = await botConsoleService.loginWithKey(trimmed);
      onAuthenticated({
        scope: res.scope,
        label: res.label,
        bot_id: res.bot_id,
        group_id: res.group_id,
        expires_at: res.expires_at,
      });
    } catch (err: any) {
      setError(err.message || '密钥验证失败，请检查后重试');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div
      className="min-h-screen w-full flex flex-col items-center justify-center p-4"
      style={{ background: 'var(--bg-rail)', color: 'var(--text-primary)' }}
    >
      <div
        className="w-full max-w-[440px] rounded-2xl border p-7 space-y-5"
        style={{
          background: 'var(--bg-elevated)',
          borderColor: 'var(--border-subtle)',
          boxShadow: '0 14px 42px rgba(0,0,0,0.09)',
        }}
      >
        {/* Header */}
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-3 min-w-0">
            <img
              src="/bot-console/logo.svg"
              alt="PrivateChat"
              className="w-11 h-11 rounded-xl shrink-0 block"
            />
            <div className="min-w-0">
              <h1 className="text-base font-bold m-0 leading-snug">机器人开放平台管理后台</h1>
              <p className="text-xs m-0 mt-0.5 truncate" style={{ color: 'var(--text-secondary)' }}>
                {serverName}{version ? ` · V${version}` : ''}
              </p>
            </div>
          </div>
          <button
            type="button"
            className="btn-ghost p-2 shrink-0"
            aria-label="切换深浅主题"
            onClick={onToggleDark}
          >
            {dark ? <Sun size={15} /> : <Moon size={15} />}
          </button>
        </div>

        {/* Security Banner */}
        <div
          className="rounded-xl px-3.5 py-2.5 border flex items-center gap-2 text-xs"
          style={{
            background: 'var(--brand-soft)',
            borderColor: 'var(--border-subtle)',
            color: 'var(--brand)',
          }}
        >
          <ShieldCheck size={15} className="shrink-0" />
          <span>仅限密钥鉴权进入 · 不提供公开注册与账号密码入口</span>
        </div>

        {/* Pure Key-Only Form */}
        <form onSubmit={submit} className="space-y-4" aria-label="机器人后台密钥登录">
          <div className="space-y-1.5">
            <label htmlFor="bc-access-key" className="block text-xs font-semibold">
              访问密钥 <span style={{ color: 'var(--danger)' }}>*</span>
            </label>
            <div className="relative flex items-center">
              <KeyRound
                size={15}
                className="absolute left-3 pointer-events-none"
                style={{ color: 'var(--text-muted)' }}
              />
              <input
                id="bc-access-key"
                name="key"
                type={showKey ? 'text' : 'password'}
                autoComplete="off"
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                required
                autoFocus
                placeholder="粘贴管理密钥（pcck_...）或机器人 Token（pcbot_...）"
                className="pc-input text-xs py-2.5 pl-9 pr-10 font-mono w-full"
                value={keyInput}
                onChange={(e) => {
                  setKeyInput(e.target.value);
                  if (error) setError('');
                }}
              />
              <button
                type="button"
                className="absolute right-2 p-1.5 border-0 bg-transparent cursor-pointer rounded"
                style={{ color: 'var(--text-muted)' }}
                aria-label={showKey ? '隐藏密钥' : '显示密钥'}
                aria-pressed={showKey}
                onClick={() => setShowKey((v) => !v)}
              >
                {showKey ? <EyeOff size={15} /> : <Eye size={15} />}
              </button>
            </div>
          </div>

          {error && (
            <div
              role="alert"
              className="rounded-xl px-3 py-2 text-xs font-medium"
              style={{ background: 'rgba(220,38,38,0.1)', color: 'var(--danger)' }}
            >
              {error}
            </div>
          )}

          <button
            type="submit"
            disabled={loading}
            className="btn-primary w-full py-2.5 text-xs font-semibold inline-flex items-center justify-center gap-1.5"
          >
            <Lock size={14} />
            {loading ? '正在校验密钥…' : '验证密钥并进入后台'}
          </button>
        </form>

        {/* Key Types Help */}
        <div
          className="rounded-xl p-3 border space-y-1.5 text-[11px] leading-relaxed"
          style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)', color: 'var(--text-secondary)' }}
        >
          <div>
            <strong style={{ color: 'var(--text-primary)' }}>1. 管理密钥（pcck_...）：</strong>
            群主/管理员在客户端「群面板 → 机器人」生成，或由服主使用服务端 <code>data/.bot-console-key</code>，可新建机器人、分配权限与管理全部面板。
          </div>
          <div>
            <strong style={{ color: 'var(--text-primary)' }}>2. 机器人密钥（pcbot_...）：</strong>
            单个外部机器人的 API Token，登录后仅隔离管理该机器人自身配置、卡片搭建、API 调试、Webhook 日志与 KV。
          </div>
        </div>
      </div>
    </div>
  );
};
