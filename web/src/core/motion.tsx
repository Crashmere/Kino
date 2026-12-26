import {
  createContext,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  useSyncExternalStore,
  type CSSProperties,
  type ComponentPropsWithRef,
  type ReactNode,
  type RefObject,
} from 'react';

const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';
const PresenceContext = createContext(true);

type MotionStyle = CSSProperties & Record<`--${string}`, string | number>;

export function useReducedMotion(): boolean {
  return useSyncExternalStore(
    (cb) => {
      const q = window.matchMedia(REDUCED_MOTION_QUERY);
      q.addEventListener('change', cb);
      return () => q.removeEventListener('change', cb);
    },
    () => window.matchMedia(REDUCED_MOTION_QUERY).matches,
    () => true,
  );
}

export function useIsMobile(breakpoint = 768): boolean {
  const query = `(max-width: ${breakpoint}px)`;
  return useSyncExternalStore(
    (cb) => {
      const mql = window.matchMedia(query);
      mql.addEventListener('change', cb);
      return () => mql.removeEventListener('change', cb);
    },
    () => window.matchMedia(query).matches,
    () => false,
  );
}

export function MotionPresence({
  present,
  children,
  variant = 'popover',
  exitMs = 160,
  className = '',
  style,
}: {
  present: boolean;
  children: ReactNode;
  variant?: 'popover' | 'sheet' | 'scrim' | 'inspector' | 'dialog' | 'dock';
  exitMs?: number;
  className?: string;
  style?: CSSProperties;
}) {
  const parentPresent = useContext(PresenceContext);
  const reduced = useReducedMotion();
  const [retained, setRetained] = useState<ReactNode>(present ? children : null);
  const [state, setState] = useState({ present, epoch: 0 });

  if (present !== state.present) {
    setState({ present, epoch: state.epoch + (present ? 1 : 0) });
  }

  useLayoutEffect(() => {
    if (present) setRetained(children);
  }, [present, children]);

  useEffect(() => {
    if (present) return;
    if (reduced) {
      setRetained(null);
      return;
    }
    const id = window.setTimeout(() => setRetained(null), exitMs);
    return () => window.clearTimeout(id);
  }, [present, reduced, exitMs]);

  if (!present && (reduced || retained === null)) return null;
  const active = parentPresent && present;

  return (
    <PresenceContext.Provider value={active}>
      <div
        key={state.epoch}
        className={`motion-presence ${className}`.trim()}
        data-presence={present ? 'present' : 'exiting'}
        data-motion={variant}
        style={{ ...style, '--motion-exit-duration': `${exitMs}ms` } as MotionStyle}
        inert={!active || undefined}
        aria-hidden={!active || undefined}
      >
        {present ? children : retained}
      </div>
    </PresenceContext.Provider>
  );
}

export function CollapsibleRegion({
  open,
  children,
  className = '',
  ...props
}: ComponentPropsWithRef<'div'> & { open: boolean; children: ReactNode }) {
  const active = useContext(PresenceContext) && open;
  return (
    <div {...props} className={`motion-collapse ${open ? 'is-open' : ''} ${className}`.trim()}>
      <PresenceContext.Provider value={active}>
        <div className="motion-collapse-inner" inert={!active || undefined} aria-hidden={!active || undefined}>
          {children}
        </div>
      </PresenceContext.Provider>
    </div>
  );
}

export function BlurSwap({ swapKey, children }: { swapKey: string | number; children: ReactNode }) {
  const [state, setState] = useState({ key: swapKey, changed: false });
  if (swapKey !== state.key) {
    setState({ key: swapKey, changed: true });
  }
  return (
    <span key={swapKey} className={state.changed ? 'motion-blur-in' : undefined}>
      {children}
    </span>
  );
}

const DIGITS = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9];

/**
 * Mechanical vertical rolling counter with right-to-left digit slots
 * so 9 -> 10 introduces the tens slot smoothly without jarring layout shift.
 */
export function RollingNumber({ value, className = '' }: { value: string | number; className?: string }) {
  const str = String(value);
  const chars = [...str];
  let digitSlot = chars.filter((c) => c >= '0' && c <= '9').length;
  return (
    <span className={`motion-number ${className}`.trim()} aria-label={str}>
      {chars.map((ch, idx) => {
        if (ch < '0' || ch > '9') {
          return (
            <span key={`s-${idx}`} aria-hidden="true">
              {ch}
            </span>
          );
        }
        const slot = --digitSlot;
        return (
          <span key={`d-${slot}`} className="motion-digit-window" aria-hidden="true">
            <span className="motion-digit-track" style={{ '--digit': Number(ch) } as MotionStyle}>
              {DIGITS.map((d) => (
                <span key={d}>{d}</span>
              ))}
            </span>
          </span>
        );
      })}
    </span>
  );
}

let scrollLockCount = 0;
let savedOverflow = '';

/**
 * Ref-counted body scroll lock for modals, inspectors, and mobile bottom sheets.
 */
export function useBodyScrollLock(locked: boolean) {
  useEffect(() => {
    if (!locked) return;
    if (scrollLockCount === 0) {
      savedOverflow = document.body.style.overflow;
      document.body.style.overflow = 'hidden';
    }
    scrollLockCount += 1;
    return () => {
      scrollLockCount = Math.max(0, scrollLockCount - 1);
      if (scrollLockCount === 0) {
        document.body.style.overflow = savedOverflow;
      }
    };
  }, [locked]);
}

/**
 * Shared 60fps sliding indicator hook.
 * Measures via offsetLeft/offsetTop chain (immune to :active scale transforms),
 * keeps duration at 0ms until first valid measurement, then glides smoothly at 220ms.
 */
export function useSlidingIndicator(
  containerRef: RefObject<HTMLElement | null>,
  activeKey: string | number | null | undefined,
  activeSelector = '.is-active',
) {
  const initializedRef = useRef(false);

  useLayoutEffect(() => {
    const container = containerRef.current;
    if (!container) return;

    const measure = (instant = false) => {
      const target = container.querySelector<HTMLElement>(activeSelector);
      if (!target || target.offsetWidth === 0) {
        container.style.setProperty('--motion-indicator-visible', '0');
        return;
      }
      let x = 0;
      let y = 0;
      let node: HTMLElement | null = target;
      while (node && node !== container) {
        x += node.offsetLeft;
        y += node.offsetTop;
        node = node.offsetParent as HTMLElement | null;
      }
      const dur = !initializedRef.current || instant ? '0ms' : '220ms';
      container.style.setProperty('--motion-indicator-duration', dur);
      container.style.setProperty('--motion-indicator-x', `${x}px`);
      container.style.setProperty('--motion-indicator-y', `${y}px`);
      container.style.setProperty('--motion-indicator-width', `${target.offsetWidth}px`);
      container.style.setProperty('--motion-indicator-height', `${target.offsetHeight}px`);
      container.style.setProperty('--motion-indicator-visible', '1');
      if (!initializedRef.current) {
        requestAnimationFrame(() => {
          initializedRef.current = true;
        });
      }
    };

    measure(!initializedRef.current);

    let cancelled = false;
    document.fonts?.ready?.then(() => {
      if (!cancelled) measure(true);
    });

    let lastW = container.offsetWidth;
    let lastH = container.offsetHeight;
    const ro = new ResizeObserver(() => {
      const nextW = container.offsetWidth;
      const nextH = container.offsetHeight;
      if (nextW !== lastW || nextH !== lastH) {
        lastW = nextW;
        lastH = nextH;
        measure(true);
      }
    });
    ro.observe(container);
    return () => {
      cancelled = true;
      ro.disconnect();
    };
  }, [containerRef, activeKey, activeSelector]);
}
