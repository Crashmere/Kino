import { useRef, useState } from 'react';
import { Check, ChevronDown } from 'lucide-react';
import { AnchoredPopover } from './AnchoredPopover';

export interface SelectOption<T extends string | number> {
  value: T;
  label: string;
}

interface KinoSelectProps<T extends string | number> {
  value: T;
  options: SelectOption<T>[];
  onChange: (value: T) => void;
  ariaLabel: string;
  sheetTitle?: string;
  variant?: 'pill' | 'field';
  align?: 'left' | 'right';
  width?: number;
  className?: string;
  textColor?: string;
}

export function KinoSelect<T extends string | number>({
  value,
  options,
  onChange,
  ariaLabel,
  sheetTitle,
  variant = 'pill',
  align = 'left',
  width = 220,
  className = '',
  textColor,
}: KinoSelectProps<T>) {
  const [open, setOpen] = useState(false);
  const btnRef = useRef<HTMLButtonElement>(null);
  const selected = options.find((o) => o.value === value) ?? options[0];

  const baseClass = variant === 'field' ? 'k-select-field' : 'k-select-trigger';

  return (
    <>
      <button
        ref={btnRef}
        type="button"
        aria-label={ariaLabel}
        aria-expanded={open}
        className={`${baseClass} motion-press ${open ? 'is-open' : ''} ${className}`.trim()}
        onClick={() => setOpen((o) => !o)}
      >
        <span className="k-truncate" style={textColor ? { color: textColor } : undefined}>
          {selected?.label}
        </span>
        <ChevronDown
          size={14}
          color="var(--k-text-3)"
          style={{
            flexShrink: 0,
            transform: open ? 'rotate(180deg)' : 'none',
            transition: 'transform 160ms var(--k-ease)',
          }}
        />
      </button>

      <AnchoredPopover
        open={open}
        onClose={() => setOpen(false)}
        anchorRef={btnRef}
        align={align}
        width={width}
        sheetTitle={sheetTitle ?? ariaLabel}
      >
        <div className="k-menu-list">
          {options.map((opt) => {
            const active = opt.value === value;
            return (
              <button
                key={String(opt.value)}
                type="button"
                className="k-menu-item"
                style={active ? { background: 'var(--k-accent-soft)', color: '#fff', fontWeight: 600 } : undefined}
                onClick={() => {
                  onChange(opt.value);
                  setOpen(false);
                }}
              >
                <span style={textColor && !active ? { color: textColor } : undefined}>{opt.label}</span>
                {active && <Check size={14} color="var(--k-gold)" />}
              </button>
            );
          })}
        </div>
      </AnchoredPopover>
    </>
  );
}
