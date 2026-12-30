import React, { useEffect, useId, useRef } from 'react';
import { X } from 'lucide-react';

interface ModalProps {
  open: boolean;
  onClose: () => void;
  title: string;
  wide?: boolean;
  children: React.ReactNode;
}

// Native <dialog> modal adhering to Modern Web Guidance
export const Modal: React.FC<ModalProps> = ({ open, onClose, title, wide, children }) => {
  const ref = useRef<HTMLDialogElement>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const titleId = useId();

  useEffect(() => {
    const dlg = ref.current;
    if (!dlg) return;
    if (open) {
      if (!dlg.open) dlg.showModal();
    } else if (dlg.open) {
      dlg.close();
    }
  }, [open]);

  useEffect(() => {
    const dlg = ref.current;
    if (!dlg) return;
    const handleClose = () => {
      dlg.returnValue = '';
      onCloseRef.current();
    };
    dlg.addEventListener('close', handleClose);

    // Fallback light dismiss where closedby="any" is unsupported
    let pressedOutside = false;
    const isOutside = (e: PointerEvent) => {
      const r = dlg.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    const onPointerDown = (e: PointerEvent) => {
      pressedOutside = isOutside(e);
    };
    const onPointerUp = (e: PointerEvent) => {
      if (!('closedBy' in HTMLDialogElement.prototype) && pressedOutside && isOutside(e)) {
        dlg.close();
      }
      pressedOutside = false;
    };
    dlg.addEventListener('pointerdown', onPointerDown);
    dlg.addEventListener('pointerup', onPointerUp);

    return () => {
      dlg.removeEventListener('close', handleClose);
      dlg.removeEventListener('pointerdown', onPointerDown);
      dlg.removeEventListener('pointerup', onPointerUp);
    };
  }, []);

  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      className={`pc-dialog ${wide ? 'wide' : ''}`}
      {...({ closedby: 'any' } as any)}
    >
      <div
        className="flex items-center justify-between px-5 py-3.5 border-b"
        style={{ borderColor: 'var(--border-subtle)' }}
      >
        <h2 id={titleId} className="text-sm font-semibold m-0">
          {title}
        </h2>
        <button
          type="button"
          onClick={() => ref.current?.close()}
          aria-label="关闭"
          className="p-1 rounded-md hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer border-0 bg-transparent text-inherit"
        >
          <X size={16} />
        </button>
      </div>
      <div className="p-5 overflow-y-auto scroller max-h-[75vh]">{children}</div>
    </dialog>
  );
};
