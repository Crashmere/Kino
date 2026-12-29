import { useEffect, useRef, useState, type ReactNode } from 'react';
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
 * Automatically portals into document.fullscreenElement when native fullscreen is active.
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

  const [portalRoot, setPortalRoot] = useState<Element | null>(() =>
    typeof document !== 'undefined' ? (document.fullscreenElement ?? document.body) : null,
  );

  useEffect(() => {
    const sync = () => setPortalRoot(document.fullscreenElement ?? document.body);
    sync();
    document.addEventListener('fullscreenchange', sync);
    return () => document.removeEventListener('fullscreenchange', sync);
  }, []);

  useEffect(() => {
    if (!open) return;
    return pushEscapeHandler(() => onCloseRef.current());
  }, [open]);

  if (!portalRoot) return null;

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
        onPointerDown={(e) => e.stopPropagation()}
        onPointerUp={(e) => e.stopPropagation()}
        onClick={(e) => {
          if (e.target === e.currentTarget) onClose();
        }}
      >
        <MotionPresence present={open} variant="dialog" exitMs={150} style={{ width: '100%', display: 'flex', justifyContent: 'center' }}>
          <div className={`k-dialog-card ${wide ? 'is-wide' : ''}`} role="dialog" aria-modal="true">
            {children}
          </div>
        </MotionPresence>
      </div>
    </MotionPresence>,
    portalRoot,
  );
}
