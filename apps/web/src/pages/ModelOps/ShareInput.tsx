import { Input } from '../../components/ui/input';

/** [ N ] % 官方价 — how every rate on the 折扣 pages is typed: a share of
 *  the official price, or (with a × suffix) a peak multiplier. */
export function ShareInput({
  invalid,
  label,
  onChange,
  placeholder,
  size = 'sm',
  suffix,
  value,
}: {
  invalid?: boolean;
  label: string;
  onChange: (value: string) => void;
  placeholder?: string;
  size?: 'md' | 'sm' | 'xs';
  suffix: string;
  value: string;
}) {
  return (
    <span className={`pp-pct pp-pct--${size}`}>
      <Input
        aria-invalid={invalid || undefined}
        aria-label={label}
        inputMode='decimal'
        placeholder={placeholder}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
      <span aria-hidden='true'>{suffix}</span>
    </span>
  );
}
