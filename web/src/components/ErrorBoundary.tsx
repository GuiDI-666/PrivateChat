import React from 'react';
import { AlertTriangle, RefreshCw } from 'lucide-react';

interface State {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends React.Component<{ children: React.ReactNode }, State> {
  state: State = { hasError: false, message: '' };

  static getDerivedStateFromError(error: Error): State {
    return {
      hasError: true,
      message: error?.message || '界面渲染遇到意外错误',
    };
  }

  componentDidCatch(error: Error) {
    // Keep error visible in dev tools without crashing the host shell
    console.error('[PrivateChat ErrorBoundary]', error);
  }

  render() {
    if (!this.state.hasError) return this.props.children;
    return (
      <div
        className="h-full w-full flex items-center justify-center p-6"
        style={{ background: 'var(--bg-rail)', color: 'var(--text-primary)' }}
      >
        <div
          className="max-w-md w-full rounded-2xl border p-6 space-y-4 text-center"
          style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
        >
          <div
            className="w-12 h-12 rounded-2xl mx-auto flex items-center justify-center"
            style={{ background: 'rgba(220,38,38,0.12)', color: 'var(--danger)' }}
          >
            <AlertTriangle size={24} />
          </div>
          <div className="space-y-1">
            <h1 className="text-base font-semibold m-0">界面遇到了一点小问题</h1>
            <p className="text-xs m-0 leading-relaxed" style={{ color: 'var(--text-secondary)' }}>
              聊天记录与本地配置均已安全保留，点击下方按钮即可快速恢复。
            </p>
            <div
              className="text-[11px] font-mono px-3 py-1.5 rounded-lg mt-2 break-all"
              style={{ background: 'var(--bg-panel)', color: 'var(--text-muted)' }}
            >
              {this.state.message}
            </div>
          </div>
          <div className="flex items-center justify-center gap-2 pt-1">
            <button
              type="button"
              className="btn-ghost text-xs py-1.5 px-3"
              onClick={() => this.setState({ hasError: false, message: '' })}
            >
              尝试继续
            </button>
            <button
              type="button"
              className="btn-primary text-xs py-1.5 px-4 inline-flex items-center gap-1.5"
              onClick={() => window.location.reload()}
            >
              <RefreshCw size={13} />重新加载界面
            </button>
          </div>
        </div>
      </div>
    );
  }
}
