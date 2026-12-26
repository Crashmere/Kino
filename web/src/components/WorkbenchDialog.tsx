import { useEffect, useRef, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { MotionPresence, useBodyScrollLock } from '../core/motion';
import { pushEscapeHandler } from '../core/keyboard';

interface WorkbenchDialogProps {
  open: boolean;
  onClose: () => void;
  wide?: boolean;
  topAligned?: boolean;
  children: ReactNode;
}

/**
 * L4 Spatial Surface: Reserved strictly for high-focus bespoke workbenches
 * (Command Palette, 5-Frame Filmstrip Capture, Dialogue Stitcher, Roll Reveal, Merge Person, Batch Release Confirm).
 */
export function WorkbenchDialog({
  open,
  onClose,
  wide = false,
  topAligned = false,
  children,
}: WorkbenchDialogProps) {
  useBodyScrollLock(open);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    if (!open) return;
    return pushEscapeHandler(() => onCloseRef.current());
  }, [open]);

  if (typeof document === 'undefined') return null;

  return createPortal(
    <MotionPresence
      present={open}
      variant="scrim"
      exitMs={160}
      style={{ position: 'fixed', inset: 0, zIndex: 'var(--z-dialog)' }}
    >
      <div
        className={`k-dialog-backdrop ${topAligned ? 'is-top' : ''}`}
        style={{ position: 'static', width: '100%', height: '100%' }}
        onClick={(e) => {
          if (e.target === e.currentTarget) onClose();
        }}
      >
        <MotionPresence present={open} variant="dialog" exitMs={150} style={{ width: '100%', display: 'flex', justifyContent: 'center' }}>
          <div className={`k-dialog-card ${wide ? 'is-wide' : ''}`}>{children}</div>
        </MotionPresence>
      </div>
    </MotionPresence>,
    document.body,
  );
}
