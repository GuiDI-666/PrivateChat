import React, { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { Modal } from './Modal';

interface ConfirmOptions {
  title: string;
  message: string;
  confirmText?: string;
  cancelText?: string;
  danger?: boolean;
}

interface PromptOptions {
  title: string;
  message?: string;
  defaultValue?: string;
  placeholder?: string;
  confirmText?: string;
}

interface DialogContextValue {
  confirm: (opts: ConfirmOptions) => Promise<boolean>;
  prompt: (opts: PromptOptions) => Promise<string | null>;
}

const DialogContext = createContext<DialogContextValue | null>(null);

export const useDialogs = (): DialogContextValue => {
  const ctx = useContext(DialogContext);
  if (!ctx) throw new Error('useDialogs must be used inside DialogProvider');
  return ctx;
};

export const DialogProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [confirmState, setConfirmState] = useState<{
    opts: ConfirmOptions;
    resolve: (v: boolean) => void;
  } | null>(null);

  const [promptState, setPromptState] = useState<{
    opts: PromptOptions;
    value: string;
    resolve: (v: string | null) => void;
  } | null>(null);

  const confirmRef = useRef(confirmState);
  confirmRef.current = confirmState;
  const promptRef = useRef(promptState);
  promptRef.current = promptState;

  useEffect(
    () => () => {
      confirmRef.current?.resolve(false);
      promptRef.current?.resolve(null);
    },
    [],
  );

  const confirm = useCallback((opts: ConfirmOptions) => {
    return new Promise<boolean>((resolve) => {
      setConfirmState((prev) => {
        prev?.resolve(false);
        return { opts, resolve };
      });
    });
  }, []);

  const prompt = useCallback((opts: PromptOptions) => {
    return new Promise<string | null>((resolve) => {
      setPromptState((prev) => {
        prev?.resolve(null);
        return { opts, value: opts.defaultValue || '', resolve };
      });
    });
  }, []);

  const closeConfirm = (result: boolean) => {
    if (!confirmState) return;
    const r = confirmState.resolve;
    setConfirmState(null);
    r(result);
  };

  const closePrompt = (result: string | null) => {
    if (!promptState) return;
    const r = promptState.resolve;
    setPromptState(null);
    r(result);
  };

  return (
    <DialogContext.Provider value={{ confirm, prompt }}>
      {children}

      <Modal
        open={Boolean(confirmState)}
        onClose={() => closeConfirm(false)}
        title={confirmState?.opts.title || '确认操作'}
      >
        {confirmState && (
          <div className="space-y-4">
            <p className="m-0 text-sm leading-relaxed" style={{ color: 'var(--text-primary)' }}>
              {confirmState.opts.message}
            </p>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                className="btn-ghost"
                autoFocus={confirmState.opts.danger}
                onClick={() => closeConfirm(false)}
              >
                {confirmState.opts.cancelText || '取消'}
              </button>
              <button
                type="button"
                className="btn-primary"
                autoFocus={!confirmState.opts.danger}
                style={confirmState.opts.danger ? { background: 'var(--danger)' } : undefined}
                onClick={() => closeConfirm(true)}
              >
                {confirmState.opts.confirmText || '确认'}
              </button>
            </div>
          </div>
        )}
      </Modal>

      <Modal
        open={Boolean(promptState)}
        onClose={() => closePrompt(null)}
        title={promptState?.opts.title || '输入内容'}
      >
        {promptState && (
          <form
            className="space-y-3"
            onSubmit={(e) => {
              e.preventDefault();
              closePrompt(promptState.value);
            }}
          >
            {promptState.opts.message && (
              <p className="m-0 text-xs" style={{ color: 'var(--text-secondary)' }}>
                {promptState.opts.message}
              </p>
            )}
            <input
              className="pc-input"
              value={promptState.value}
              onChange={(e) => setPromptState({ ...promptState, value: e.target.value })}
              placeholder={promptState.opts.placeholder}
              autoFocus
            />
            <div className="flex justify-end gap-2">
              <button type="button" className="btn-ghost" onClick={() => closePrompt(null)}>
                取消
              </button>
              <button type="submit" className="btn-primary">
                {promptState.opts.confirmText || '确定'}
              </button>
            </div>
          </form>
        )}
      </Modal>
    </DialogContext.Provider>
  );
};
