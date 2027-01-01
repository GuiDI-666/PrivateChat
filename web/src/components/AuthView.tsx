import React, { useEffect, useRef, useState } from 'react';
import {
  AlertCircle,
  Check,
  Clock,
  Copy,
  Crown,
  FolderClock,
  KeyRound,
  RefreshCw,
  Server,
  Ticket,
  X,
  Zap,
} from 'lucide-react';
import {
  authService,
  isTauri,
  loadSavedAccounts,
  removeSavedAccount,
  upsertSavedAccount,
  type SavedAccount,
} from '../services';
import type { BootstrapInfo, User } from '../types';
import { copyTextToClipboard } from '../utils';
import { Avatar } from './Avatar';

function generateClientRecoveryKey(): string {
  const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789';
  const bytes = new Uint8Array(16);
  if (typeof crypto !== 'undefined' && crypto.getRandomValues) {
    crypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < bytes.length; i++) bytes[i] = Math.floor(Math.random() * 256);
  }
  const chars = Array.from(bytes, (b) => alphabet[b % alphabet.length]);
  return `${chars.slice(0, 4).join('')}-${chars.slice(4, 8).join('')}-${chars.slice(8, 12).join('')}-${chars.slice(12, 16).join('')}`;
}

interface AuthViewProps {
  appVersion?: string;
  initialAccount?: string;
  notice?: string;
  onDismissNotice?: () => void;
  onQuickSwitch?: (acc: SavedAccount) => Promise<void>;
  onSuccess: (user: User, meta?: { token?: string; serverInstanceId?: string; kickedPrevious?: boolean; recoveryKey?: string; userSetRecoveryKey?: boolean }) => void;
}

export const AuthView: React.FC<AuthViewProps> = ({
  appVersion = '3.16.4',
  initialAccount = '',
  notice,
  onDismissNotice,
  onQuickSwitch,
  onSuccess,
}) => {
  const [mode, setMode] = useState<'login' | 'register' | 'recover'>('login');
  const [info, setInfo] = useState<BootstrapInfo | null>(null);
  const [connStatus, setConnStatus] = useState<'checking' | 'ok' | 'err'>('checking');
  const [account, setAccount] = useState(initialAccount);
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [recoveryKey, setRecoveryKey] = useState('');
  const [regRecoveryKey, setRegRecoveryKey] = useState(() => generateClientRecoveryKey());
  const [copiedRegKey, setCopiedRegKey] = useState(false);
  const [copiedNewRecKey, setCopiedNewRecKey] = useState(false);
  const [newRecoveryKey, setNewRecoveryKey] = useState('');
  const [nickname, setNickname] = useState('');
  const [inviteCode, setInviteCode] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [switchingAccount, setSwitchingAccount] = useState('');
  const [savedAccounts, setSavedAccounts] = useState<SavedAccount[]>(() => loadSavedAccounts());
  const allowCustomServer = isTauri() && authService.isCustomServerAllowed();
  const [serverEditorOpen, setServerEditorOpen] = useState(false);
  const [serverInput, setServerInput] = useState(() => authService.getServerBase());
  const [startingLocal, setStartingLocal] = useState(false);
  const passwordInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (initialAccount) {
      setAccount(initialAccount);
      setMode('login');
      window.setTimeout(() => passwordInputRef.current?.focus(), 30);
    }
  }, [initialAccount]);

  const probe = () => {
    setConnStatus('checking');
    authService.bootstrap()
      .then((d) => {
        setInfo(d);
        setConnStatus('ok');
        if (d.server_instance_id) {
          setSavedAccounts(loadSavedAccounts(d.server_instance_id));
        }
        if (d.is_first_user) setMode('register');
      })
      .catch(() => {
        setConnStatus('err');
      });
  };

  useEffect(() => {
    probe();
  }, []);

  const saveServerAddr = () => {
    setError('');
    try {
      const next = authService.setServerBase(serverInput);
      setServerInput(next);
      setServerEditorOpen(false);
      probe();
    } catch (err: any) {
      setError(err?.message || '服务器地址无效');
    }
  };

  const resetServerAddr = () => {
    const def = authService.resetServerBase();
    setServerInput(def);
    setServerEditorOpen(false);
    probe();
  };

  const launchLocalServer = async () => {
    if (startingLocal) return;
    setStartingLocal(true);
    setError('');
    try {
      await authService.startLocalServer();
      authService.setServerBase('http://127.0.0.1:8090');
      setServerInput('http://127.0.0.1:8090');
      window.setTimeout(() => probe(), 900);
    } catch (err: any) {
      setError(err?.message || '启动本机服务端失败，请确认同目录存在 privatechat-server.exe');
    } finally {
      setStartingLocal(false);
    }
  };

  const regMode = info?.registration_mode || (info?.allow_public_register ? 'open' : 'invite');
  const registrationClosed = Boolean(info && !info.is_first_user && regMode === 'closed');
  const inviteRequired = Boolean(info && !info.is_first_user && regMode === 'invite');
  const showInviteInput = Boolean(info && !info.is_first_user && regMode !== 'closed');

  const handleRemoveSaved = (acc: string) => {
    setSavedAccounts(removeSavedAccount(acc, info?.server_instance_id));
  };

  const handleSavedClick = async (ra: SavedAccount) => {
    setError('');
    if (ra.token && onQuickSwitch) {
      setSwitchingAccount(ra.account);
      try {
        await onQuickSwitch(ra);
      } finally {
        setSwitchingAccount('');
        setSavedAccounts(loadSavedAccounts(info?.server_instance_id));
      }
      return;
    }
    setAccount(ra.account);
    setPassword('');
    window.setTimeout(() => passwordInputRef.current?.focus(), 0);
  };

  const copyRegRecoveryKey = () => {
    if (!regRecoveryKey.trim()) return;
    copyTextToClipboard(regRecoveryKey.trim()).then((ok) => {
      if (!ok) return;
      setCopiedRegKey(true);
      window.setTimeout(() => setCopiedRegKey(false), 1800);
    });
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    setNewRecoveryKey('');
    if (mode === 'register' && registrationClosed) {
      setError('当前服务器已暂停新用户注册');
      return;
    }
    if ((mode === 'register' || mode === 'recover') && password !== confirmPassword) {
      setError('两次输入的密码不一致');
      return;
    }
    if (mode === 'register') {
      if (inviteRequired && !inviteCode.trim()) {
        setError('请输入邀请码');
        return;
      }
      if (regRecoveryKey.trim().length < 8) {
        setError('账户恢复密钥至少需要 8 位字符');
        return;
      }
    }
    setLoading(true);
    try {
      if (mode === 'recover') {
        const res = await authService.resetPassword({
          account: account.trim(),
          recovery_key: recoveryKey.trim(),
          new_password: password,
        });
        setNewRecoveryKey(res.new_recovery_key || '');
        setPassword('');
        setConfirmPassword('');
        setRecoveryKey('');
        return;
      }
      const res =
        mode === 'login'
          ? await authService.login({ account: account.trim(), password })
          : await authService.register({
              account: account.trim(),
              password,
              nickname: nickname.trim() || account.trim(),
              invite_code: inviteCode.trim(),
              recovery_key: regRecoveryKey.trim(),
            });
      authService.setToken(res.token, isTauri());
      const sid = res.server_instance_id || info?.server_instance_id || '';
      upsertSavedAccount(res.user, res.token, sid);
      onDismissNotice?.();
      onSuccess(res.user, {
        token: res.token,
        serverInstanceId: sid,
        kickedPrevious: Boolean(res.kicked_previous),
        recoveryKey: res.recovery_key,
        userSetRecoveryKey: mode === 'register',
      });
    } catch (err: any) {
      setError(err.message || '网络异常，请稍后重试');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div
      className="h-full w-full flex items-center justify-center p-4 overflow-y-auto scroller"
      style={{ background: 'var(--bg-rail)' }}
    >
      <div
        className="w-full max-w-[440px] rounded-2xl border p-7"
        style={{
          background: 'var(--bg-elevated)',
          borderColor: 'var(--border-subtle)',
          boxShadow: '0 14px 42px rgba(0,0,0,0.09)',
        }}
      >
        <div className="flex items-center justify-between gap-3 mb-5">
          <div className="flex items-center gap-3 min-w-0">
            <img
              src="/logo.svg"
              alt="PrivateChat Logo"
              className="w-11 h-11 rounded-xl shrink-0 block"
            />
            <div className="min-w-0">
              <h1 className="text-lg font-semibold m-0 leading-tight truncate">{info?.server_name || 'PrivateChat'}</h1>
              <p className="text-xs m-0 mt-0.5" style={{ color: 'var(--text-secondary)' }}>
                {isTauri()
                  ? `Windows PC 桌面客户端 · V${appVersion}`
                  : `私有安全聊天 · V${appVersion}`}
              </p>
            </div>
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            {allowCustomServer && (
              <button
                type="button"
                onClick={() => {
                  setServerInput(authService.getServerBase());
                  setServerEditorOpen((v) => !v);
                }}
                className="btn-ghost p-1.5"
                title={`本地测试切换服务器（当前：${authService.getServerBase()}）`}
                aria-label="切换测试服务器地址"
                aria-expanded={serverEditorOpen}
              >
                <Server size={14} />
              </button>
            )}
            <span
              className="inline-flex items-center gap-1 text-[11px] px-2 py-0.5 rounded-full"
              style={{
                background: 'var(--bg-panel)',
                color:
                  connStatus === 'ok'
                    ? 'var(--ok)'
                    : connStatus === 'err'
                    ? 'var(--danger)'
                    : 'var(--text-muted)',
              }}
            >
              <span
                className="w-1.5 h-1.5 rounded-full"
                style={{
                  background:
                    connStatus === 'ok'
                      ? 'var(--ok)'
                      : connStatus === 'err'
                      ? 'var(--danger)'
                      : 'var(--text-muted)',
                }}
              />
              {connStatus === 'ok' ? '已连接' : connStatus === 'err' ? '连接失败' : '连接中'}
            </span>
          </div>
        </div>

        {allowCustomServer && serverEditorOpen && (
          <div
            className="rounded-xl p-3 mb-4 border space-y-2 text-xs"
            style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
          >
            <label htmlFor="auth-server-url" className="block font-medium">
              本地测试服务器地址（仅开发/测试模式可用）
            </label>
            <input
              id="auth-server-url"
              type="url"
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              className="pc-input py-1.5 text-xs font-mono"
              value={serverInput}
              onChange={(e) => setServerInput(e.target.value)}
              placeholder="https://chat.example.com 或 http://127.0.0.1:8090"
            />
            <div className="flex items-center justify-between gap-2">
              <button type="button" className="btn-ghost py-1 px-2 text-[11px]" onClick={resetServerAddr}>
                恢复默认
              </button>
              <div className="flex items-center gap-1.5">
                <button type="button" className="btn-ghost py-1 px-2.5 text-[11px]" onClick={() => setServerEditorOpen(false)}>
                  取消
                </button>
                <button type="button" className="btn-primary py-1 px-3 text-[11px]" onClick={saveServerAddr}>
                  连接服务器
                </button>
              </div>
            </div>
          </div>
        )}

        {connStatus === 'err' && (
          <div
            className="space-y-2 text-xs px-3 py-2.5 rounded-xl mb-4 border"
            style={{ background: 'rgba(220,38,38,0.08)', borderColor: 'rgba(220,38,38,0.25)', color: 'var(--danger)' }}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="flex items-center gap-1.5">
                <AlertCircle size={14} className="shrink-0" />
                无法连接到服务器{allowCustomServer ? `（${authService.getServerBase()}）` : '，请检查网络后重试'}
              </span>
              <button type="button" onClick={probe} className="btn-ghost py-0.5 px-2 text-[11px] shrink-0">
                重试
              </button>
            </div>
            {allowCustomServer && (
              <div className="flex flex-wrap gap-1.5">
                <button
                  type="button"
                  onClick={() => {
                    setServerInput(authService.getServerBase());
                    setServerEditorOpen(true);
                  }}
                  className="btn-ghost py-1 px-2.5 text-[11px]"
                >
                  填写其他服务器地址
                </button>
                <button
                  type="button"
                  onClick={launchLocalServer}
                  disabled={startingLocal}
                  className="btn-primary py-1 px-2.5 text-[11px]"
                >
                  {startingLocal ? '启动本机服务中…' : '一键启动本机服务端'}
                </button>
              </div>
            )}
          </div>
        )}

        <div
          className="grid grid-cols-2 gap-2 p-2.5 rounded-xl mb-5 text-xs"
          style={{ background: 'var(--bg-panel)', color: 'var(--text-secondary)' }}
        >
          <div className="flex items-center gap-1.5">
            <Clock size={14} style={{ color: 'var(--brand)' }} />
            <span>云端消息 {info?.msg_ttl_hours ?? 24}h 自删</span>
          </div>
          <div className="flex items-center gap-1.5">
            <FolderClock size={14} style={{ color: 'var(--brand)' }} />
            <span>群文件 {info?.group_file_ttl_days ?? 7} 天自删</span>
          </div>
        </div>

        {notice && (
          <div
            className="flex items-start justify-between gap-2 text-xs px-3 py-2.5 rounded-lg mb-4 border"
            style={{ background: 'rgba(217,119,6,0.12)', borderColor: 'rgba(217,119,6,0.35)', color: 'var(--text-primary)' }}
          >
            <span>{notice}</span>
            {onDismissNotice && (
              <button
                type="button"
                onClick={onDismissNotice}
                className="border-0 bg-transparent cursor-pointer text-xs leading-none p-0.5 opacity-70 hover:opacity-100"
                style={{ color: 'inherit' }}
                aria-label="关闭提示"
              >
                ×
              </button>
            )}
          </div>
        )}

        <div className="flex p-1 rounded-lg mb-4" style={{ background: 'var(--bg-input)' }}>
          <button
            type="button"
            onClick={() => { setMode('login'); setError(''); setNewRecoveryKey(''); }}
            className="flex-1 py-1.5 text-xs font-medium rounded-md border-0 cursor-pointer transition"
            style={{
              background: mode === 'login' ? 'var(--bg-elevated)' : 'transparent',
              color: mode === 'login' ? 'var(--text-primary)' : 'var(--text-secondary)',
            }}
          >
            登录账号
          </button>
          <button
            type="button"
            onClick={() => { setMode('register'); setError(''); setNewRecoveryKey(''); }}
            className="flex-1 py-1.5 text-xs font-medium rounded-md border-0 cursor-pointer transition"
            style={{
              background: mode === 'register' ? 'var(--bg-elevated)' : 'transparent',
              color: mode === 'register' ? 'var(--text-primary)' : 'var(--text-secondary)',
            }}
          >
            注册新号
          </button>
          <button
            type="button"
            onClick={() => { setMode('recover'); setError(''); setNewRecoveryKey(''); }}
            className="flex-1 py-1.5 text-xs font-medium rounded-md border-0 cursor-pointer transition"
            style={{
              background: mode === 'recover' ? 'var(--bg-elevated)' : 'transparent',
              color: mode === 'recover' ? 'var(--text-primary)' : 'var(--text-secondary)',
            }}
          >
            找回密码
          </button>
        </div>

        {/* Quick switch saved accounts in login mode */}
        {mode === 'login' && savedAccounts.length > 0 && (
          <div className="mb-4 space-y-1.5">
            <div className="text-[11px]" style={{ color: 'var(--text-muted)' }}>
              已登录账号（有闪电标识的可一键免密进入）
            </div>
            <div className="flex flex-wrap gap-1.5">
              {savedAccounts.map((ra) => {
                const selected = account.trim() === ra.account;
                const busy = switchingAccount === ra.account;
                return (
                  <div
                    key={ra.account}
                    className="inline-flex items-center gap-1.5 pl-1.5 pr-1 py-1 rounded-full border text-xs transition"
                    style={{
                      background: selected || ra.token ? 'var(--brand-soft)' : 'var(--bg-panel)',
                      borderColor: selected ? 'var(--brand)' : 'var(--border-subtle)',
                    }}
                  >
                    <button
                      type="button"
                      disabled={Boolean(switchingAccount)}
                      className="inline-flex items-center gap-1.5 border-0 bg-transparent p-0 cursor-pointer text-inherit"
                      onClick={() => handleSavedClick(ra)}
                      title={ra.token ? '点击一键免密登录' : '点击填入账号'}
                    >
                      <Avatar name={ra.nickname} url={ra.avatar_url} size={20} seed={ra.account} />
                      <span className="font-medium max-w-[90px] truncate">
                        {busy ? '进入中…' : ra.nickname}
                      </span>
                      {ra.token && !busy && (
                        <Zap size={11} style={{ color: 'var(--brand)' }} />
                      )}
                    </button>
                    <button
                      type="button"
                      onClick={() => handleRemoveSaved(ra.account)}
                      className="w-4 h-4 rounded-full border-0 bg-transparent cursor-pointer flex items-center justify-center opacity-50 hover:opacity-100"
                      style={{ color: 'var(--text-muted)' }}
                      title="移除此快捷记录"
                    >
                      <X size={11} />
                    </button>
                  </div>
                );
              })}
            </div>
          </div>
        )}

        {info?.is_first_user && mode === 'register' && (
          <div
            className="flex items-center gap-2 text-xs px-3 py-2.5 rounded-xl mb-4 border"
            style={{ background: 'rgba(217,119,6,0.1)', borderColor: 'rgba(217,119,6,0.28)', color: 'var(--text-primary)' }}
          >
            <Crown size={15} className="shrink-0" style={{ color: '#d97706' }} />
            <span>首次启动：首个注册账号将自动成为<strong>服主</strong>，拥有全部服务器管理权限。</span>
          </div>
        )}

        {registrationClosed && mode === 'register' && (
          <div
            className="flex items-center gap-2 text-xs px-3 py-2.5 rounded-xl mb-4 border"
            style={{ background: 'rgba(220,38,38,0.08)', borderColor: 'rgba(220,38,38,0.25)', color: 'var(--danger)' }}
          >
            <AlertCircle size={15} className="shrink-0" />
            <span>当前服务器已暂停新用户注册，请联系服主或管理员。</span>
          </div>
        )}

        {newRecoveryKey && (
          <div className="rounded-xl p-3 mb-4 border text-xs space-y-2" style={{ background: 'var(--brand-soft)', borderColor: 'var(--border-subtle)' }}>
            <div className="font-semibold" style={{ color: 'var(--brand)' }}>密码已重置成功！</div>
            <div>新的恢复密钥（旧密钥已失效，请复制保存）：</div>
            <div className="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg" style={{ background: 'var(--bg-elevated)' }}>
              <code className="font-mono font-semibold">{newRecoveryKey}</code>
              <button
                type="button"
                className="btn-ghost py-0.5 px-2 text-[11px] inline-flex items-center gap-1"
                style={copiedNewRecKey ? { color: 'var(--ok)' } : undefined}
                onClick={() => {
                  copyTextToClipboard(newRecoveryKey).then((ok) => {
                    if (!ok) return;
                    setCopiedNewRecKey(true);
                    window.setTimeout(() => setCopiedNewRecKey(false), 1800);
                  });
                }}
              >
                {copiedNewRecKey ? <Check size={11} /> : <Copy size={11} />}
                {copiedNewRecKey ? '已复制' : '复制'}
              </button>
            </div>
            <button type="button" className="btn-primary w-full py-1.5 text-xs" onClick={() => { setMode('login'); setNewRecoveryKey(''); }}>
              返回登录
            </button>
          </div>
        )}

        <form onSubmit={submit} className="space-y-3">
          <div>
            <label className="block text-xs mb-1" style={{ color: 'var(--text-secondary)' }}>
              账号（3–24 位字母/数字/下划线）
            </label>
            <input
              className="pc-input"
              value={account}
              onChange={(e) => setAccount(e.target.value)}
              placeholder="例如 alice"
              required
              autoFocus
            />
          </div>

          {mode === 'register' && (
            <div>
              <label className="block text-xs mb-1" style={{ color: 'var(--text-secondary)' }}>
                昵称
              </label>
              <input
                className="pc-input"
                value={nickname}
                onChange={(e) => setNickname(e.target.value)}
                placeholder="聊天时显示的名字"
              />
            </div>
          )}

          {mode === 'recover' && (
            <div>
              <label className="block text-xs mb-1" style={{ color: 'var(--text-secondary)' }}>
                账户恢复密钥
              </label>
              <input
                className="pc-input font-mono"
                value={recoveryKey}
                onChange={(e) => setRecoveryKey(e.target.value)}
                placeholder="输入注册时或设置中保存的恢复密钥"
                required
              />
            </div>
          )}

          <div>
            <div className="flex items-center justify-between mb-1">
              <label className="block text-xs" style={{ color: 'var(--text-secondary)' }}>
                {mode === 'recover' ? '新密码' : '密码'}
              </label>
              {mode === 'login' && (
                <button
                  type="button"
                  onClick={() => { setMode('recover'); setError(''); }}
                  className="text-[11px] border-0 bg-transparent cursor-pointer p-0"
                  style={{ color: 'var(--brand)' }}
                >
                  忘记密码？
                </button>
              )}
            </div>
            <input
              ref={passwordInputRef}
              type="password"
              className="pc-input"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="至少 6 位"
              required
            />
          </div>

          {(mode === 'register' || mode === 'recover') && (
            <div>
              <label className="block text-xs mb-1" style={{ color: 'var(--text-secondary)' }}>
                确认密码
              </label>
              <input
                type="password"
                className="pc-input"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                placeholder="再次输入密码"
                required
              />
            </div>
          )}

          {mode === 'register' && showInviteInput && (
            <div>
              <label className="flex items-center gap-1 text-xs mb-1" style={{ color: 'var(--text-secondary)' }}>
                <Ticket size={12} style={{ color: 'var(--brand)' }} />
                <span>{inviteRequired ? '注册邀请码（必填）' : '注册邀请码（可选）'}</span>
              </label>
              <input
                className="pc-input font-mono uppercase"
                value={inviteCode}
                onChange={(e) => setInviteCode(e.target.value)}
                placeholder={inviteRequired ? '请输入服主发放的邀请码' : '如有邀请码可填写，无则留空'}
                required={inviteRequired}
              />
            </div>
          )}

          {mode === 'register' && (
            <div
              className="rounded-xl p-3 border space-y-2"
              style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
            >
              <div className="flex items-center justify-between gap-2">
                <label className="flex items-center gap-1 text-xs font-medium" style={{ color: 'var(--text-primary)' }}>
                  <KeyRound size={12} style={{ color: 'var(--brand)' }} />
                  账户恢复密钥（必填）
                </label>
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() => { setRegRecoveryKey(generateClientRecoveryKey()); setCopiedRegKey(false); }}
                    className="btn-ghost py-0.5 px-2 text-[11px] inline-flex items-center gap-1"
                    title="重新生成随机密钥"
                  >
                    <RefreshCw size={11} />换一个
                  </button>
                  <button
                    type="button"
                    onClick={copyRegRecoveryKey}
                    className="btn-ghost py-0.5 px-2 text-[11px] inline-flex items-center gap-1"
                    style={copiedRegKey ? { color: 'var(--ok)' } : undefined}
                  >
                    {copiedRegKey ? <Check size={11} /> : <Copy size={11} />}
                    {copiedRegKey ? '已复制' : '复制'}
                  </button>
                </div>
              </div>
              <input
                className="pc-input font-mono text-xs py-1.5"
                value={regRecoveryKey}
                onChange={(e) => { setRegRecoveryKey(e.target.value); setCopiedRegKey(false); }}
                placeholder="至少 8 位，可使用系统推荐密钥或自定义安全口令"
                required
              />
              <div className="text-[11px] leading-relaxed" style={{ color: 'var(--text-muted)' }}>
                本软件不绑定手机或邮箱，<strong>忘记密码时需凭此密钥自助找回</strong>，请点击「复制」并妥善留存。
              </div>
            </div>
          )}

          {mode === 'recover' && (
            <div className="text-[11px] leading-relaxed" style={{ color: 'var(--text-muted)' }}>
              若忘记恢复密钥，请联系服主或管理员在「服主管理中心 → 账号管理」中协助重置临时密码。
            </div>
          )}

          {error && (
            <div className="text-xs px-3 py-2 rounded-lg" style={{ background: 'rgba(220,38,38,0.1)', color: 'var(--danger)' }}>
              {error}
            </div>
          )}

          <button
            type="submit"
            className="btn-primary w-full py-2.5"
            disabled={loading || (mode === 'register' && registrationClosed)}
          >
            {loading
              ? '提交中…'
              : mode === 'login'
              ? '进入聊天'
              : mode === 'register'
              ? info?.is_first_user
                ? '注册并成为服主'
                : '注册并进入'
              : '验证密钥并重置密码'}
          </button>
        </form>

        <p className="text-[11px] text-center mt-4 mb-0 leading-relaxed" style={{ color: 'var(--text-muted)' }}>
          聊天记录自动保存在本机，云端消息 24h 后自动清除，本机仍可随时搜索与加密备份。
        </p>
      </div>
    </div>
  );
};
