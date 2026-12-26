import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from 'react';
import { createPortal } from 'react-dom';
import { MotionPresence, useBodyScrollLock, useIsMobile } from '../core/motion';
import { pushEscapeHandler } from '../core/keyboard';

interface AnchoredPopoverProps {
  open: boolean;
  onClose: () => void;
  anchorRef: RefObject<HTMLElement | null>;
  align?: 'left' | 'right' | 'center';
  placement?: 'bottom' | 'top';
  width?: number;
  sheetTitle?: string;
  children: ReactNode;
}

/**
 * L2 Spatial Surface:
 * - Desktop: lightweight anchored popover springing from its trigger with ZERO full-screen black backdrop.
 * - Mobile (<= 768px): tactile native Bottom Sheet with top drag handle & safe-area padding.
 */
export function AnchoredPopover({
  open,
  onClose,
  anchorRef,
  align = 'right',
  placement = 'bottom',
  width = 300,
  sheetTitle,
  children,
}: AnchoredPopoverProps) {
  const isMobile = useIsMobile(768);
  useBodyScrollLock(open && isMobile);
  const panelRef = useRef<HTMLDivElement>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const [coords, setCoords] = useState<{ top: number; left: number; origin: string }>({
    top: 0,
    left: 0,
    origin: placement === 'top' ? `bottom ${align}` : `top ${align}`,
  });

  useEffect(() => {
    if (!open) return;
    return pushEscapeHandler(() => onCloseRef.current());
  }, [open]);

  useEffect(() => {
    if (!open || isMobile) return;
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target as Node;
      if (panelRef.current?.contains(target)) return;
      if (anchorRef.current?.contains(target)) return;
      onCloseRef.current();
    };
    window.addEventListener('pointerdown', onPointerDown, true);
    return () => window.removeEventListener('pointerdown', onPointerDown, true);
  }, [open, isMobile, anchorRef]);

  useLayoutEffect(() => {
    if (!open || isMobile) return;

    const compute = () => {
      const anchor = anchorRef.current;
      if (!anchor) return;
      const rect = anchor.getBoundingClientRect();
      const panelW = panelRef.current?.offsetWidth || width;
      const panelH = panelRef.current?.offsetHeight || 220;
      const gap = 10;
      const vw = window.innerWidth;
      const vh = window.innerHeight;

      let left = rect.left;
      if (align === 'right') left = rect.right - panelW;
      else if (align === 'center') left = rect.left + rect.width / 2 - panelW / 2;
      left = Math.max(12, Math.min(vw - panelW - 12, left));

      let useTop = placement === 'top';
      if (!useTop && rect.bottom + gap + panelH > vh - 12 && rect.top - gap - panelH > 12) {
        useTop = true;
      } else if (useTop && rect.top - gap - panelH < 12 && rect.bottom + gap + panelH < vh - 12) {
        useTop = false;
      }

      const top = useTop
        ? Math.max(12, rect.top - gap - panelH)
        : Math.min(vh - panelH - 12, rect.bottom + gap);

      setCoords({
        top,
        left,
        origin: `${useTop ? 'bottom' : 'top'} ${align}`,
      });
    };

    compute();
    const raf = requestAnimationFrame(compute);
    window.addEventListener('resize', compute);
    window.addEventListener('scroll', compute, true);
    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener('resize', compute);
      window.removeEventListener('scroll', compute, true);
    };
  }, [open, isMobile, anchorRef, align, placement, width]);

  if (typeof document === 'undefined') return null;

  if (isMobile) {
    return createPortal(
      <MotionPresence
        present={open}
        variant="scrim"
        exitMs={135}
        style={{ position: 'fixed', inset: 0, zIndex: 'var(--z-popover)' }}
      >
        <div
          className="k-sheet-backdrop"
          style={{ position: 'static', width: '100%', height: '100%' }}
          onClick={(e) => {
            if (e.target === e.currentTarget) onClose();
          }}
        >
          <MotionPresence present={open} variant="sheet" exitMs={135} style={{ width: '100%' }}>
            <div className="k-sheet-surface">
              <div className="k-sheet-handle" />
              {sheetTitle && (
                <div style={{ fontSize: 15, fontWeight: 600, marginBottom: 14, color: 'var(--k-text)' }}>
                  {sheetTitle}
                </div>
              )}
              {children}
            </div>
          </MotionPresence>
        </div>
      </MotionPresence>,
      document.body,
    );
  }

  return createPortal(
    <MotionPresence
      present={open}
      variant="popover"
      exitMs={150}
      style={
        {
          position: 'fixed',
          top: coords.top,
          left: coords.left,
          zIndex: 'var(--z-popover)',
          '--popover-origin': coords.origin,
        } as React.CSSProperties
      }
    >
      <div
        ref={panelRef}
        className="k-popover-panel"
        style={{ position: 'static', width }}
      >
        {children}
      </div>
    </MotionPresence>,
    document.body,
  );
}
