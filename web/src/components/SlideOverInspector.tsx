import { useEffect, useRef, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { MotionPresence, useBodyScrollLock } from '../core/motion';
import { pushEscapeHandler } from '../core/keyboard';

interface SlideOverInspectorProps {
  open: boolean;
  onClose: () => void;
  children: ReactNode;
}

/**
 * L3 Spatial Surface: Right-side slide-over inspector for rich visual inspection
 * (e.g. Global Highlight Still Inspector), full-width slide on mobile.
 */
export function SlideOverInspector({ open, onClose, children }: SlideOverInspectorProps) {
  useBodyScrollLock(open);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    if (!open) return;
    return pushEscapeHandler(() => onCloseRef.current());
  }, [open]);

  if (typeof document === 'undefined') return null;

  return createPortal(
    <>
      <MotionPresence
        present={open}
        variant="scrim"
        exitMs={160}
        style={{ position: 'fixed', inset: 0, zIndex: 'var(--z-inspector-scrim)' }}
      >
        <div className="k-inspector-scrim" style={{ position: 'static', width: '100%', height: '100%' }} onClick={onClose} />
      </MotionPresence>
      <MotionPresence
        present={open}
        variant="inspector"
        exitMs={170}
        style={{
          position: 'fixed',
          top: 0,
          right: 0,
          bottom: 0,
          width: 'min(440px, 100vw)',
          zIndex: 'var(--z-inspector)',
        }}
      >
        <aside className="k-inspector-panel" style={{ position: 'static', width: '100%', height: '100%' }}>
          {children}
        </aside>
      </MotionPresence>
    </>,
    document.body,
  );
}
