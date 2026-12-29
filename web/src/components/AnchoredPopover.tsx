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
  gap?: number;
  sheetTitle?: string;
  children: ReactNode;
}

function usePortalContainer(): Element | null {
  const [target, setTarget] = useState<Element | null>(() =>
    typeof document !== 'undefined' ? (document.fullscreenElement ?? document.body) : null,
  );
  useEffect(() => {
    const sync = () => setTarget(document.fullscreenElement ?? document.body);
    sync();
    document.addEventListener('fullscreenchange', sync);
    return () => document.removeEventListener('fullscreenchange', sync);
  }, []);
  return target;
}

/**
 * L2 Spatial Surface:
 * - Desktop: lightweight anchored popover springing from its trigger, bounded within viewport & visible inside native Fullscreen.
 * - Mobile (<= 768px): tactile native Bottom Sheet with top drag handle & safe-area padding.
 */
export function AnchoredPopover({
  open,
  onClose,
  anchorRef,
  align = 'right',
  placement = 'bottom',
  width = 300,
  gap = 10,
  sheetTitle,
  children,
}: AnchoredPopoverProps) {
  const isMobile = useIsMobile(768);
  const portalRoot = usePortalContainer();
  useBodyScrollLock(open && isMobile);
  const panelRef = useRef<HTMLDivElement>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const [coords, setCoords] = useState<{ top: number; left: number; maxH: number; origin: string }>({
    top: 0,
    left: 0,
    maxH: 540,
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
      const vw = window.innerWidth;
      const vh = window.innerHeight;
      const panelW = Math.min(panelRef.current?.offsetWidth || width, vw - 24);
      const availAbove = Math.max(180, rect.top - gap - 14);
      const availBelow = Math.max(180, vh - rect.bottom - gap - 14);

      let useTop = placement === 'top';
      if (!useTop && availBelow < 260 && availAbove > availBelow) {
        useTop = true;
      } else if (useTop && availAbove < 220 && availBelow > availAbove) {
        useTop = false;
      }

      const maxH = Math.min(540, useTop ? availAbove : availBelow);
      const panelH = Math.min(panelRef.current?.scrollHeight || panelRef.current?.offsetHeight || 220, maxH);

      let left = rect.left;
      if (align === 'right') left = rect.right - panelW;
      else if (align === 'center') left = rect.left + rect.width / 2 - panelW / 2;
      left = Math.max(12, Math.min(vw - panelW - 12, left));

      const rawTop = useTop ? rect.top - gap - panelH : rect.bottom + gap;
      const top = Math.max(12, Math.min(vh - panelH - 12, rawTop));

      setCoords({
        top,
        left,
        maxH,
        origin: `${useTop ? 'bottom' : 'top'} ${align}`,
      });
    };

    compute();
    const raf = requestAnimationFrame(compute);
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(compute) : null;
    if (ro && panelRef.current) ro.observe(panelRef.current);
    window.addEventListener('resize', compute);
    window.addEventListener('scroll', compute, true);
    return () => {
      cancelAnimationFrame(raf);
      ro?.disconnect();
      window.removeEventListener('resize', compute);
      window.removeEventListener('scroll', compute, true);
    };
  }, [open, isMobile, anchorRef, align, placement, width, gap]);

  if (!portalRoot) return null;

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
          onPointerDown={(e) => e.stopPropagation()}
          onPointerUp={(e) => e.stopPropagation()}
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
      portalRoot,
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
        style={{ position: 'static', width, maxHeight: coords.maxH }}
        onPointerDown={(e) => e.stopPropagation()}
        onPointerUp={(e) => e.stopPropagation()}
      >
        {children}
      </div>
    </MotionPresence>,
    portalRoot,
  );
}
