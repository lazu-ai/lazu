import { cn } from '../lib/cn';

type LazuMarkProps = {
  className?: string;
  /** Pixel size of the square mark. */
  size?: number;
  title?: string;
};

/* The K2 mark drawn inline, so its three tones follow the theme through
   --lazu-mark-* (brand/BRAND.md §5). Geometry is fixed; never restyle it. */
export function LazuMark({ className, size = 16, title }: LazuMarkProps) {
  return (
    <svg
      aria-hidden={title ? undefined : true}
      aria-label={title}
      className={cn('lazu-mark', className)}
      fill='none'
      height={size}
      role={title ? 'img' : undefined}
      viewBox='0 0 64 64'
      width={size}
    >
      <rect
        x='8.5'
        y='8.5'
        width='13'
        height='13'
        fill='var(--lazu-mark-ink)'
      />
      <rect
        x='8.5'
        y='25.5'
        width='13'
        height='13'
        fill='var(--lazu-mark-ink)'
      />
      <rect
        x='8.5'
        y='42.5'
        width='13'
        height='13'
        fill='var(--lazu-mark-ink)'
      />
      <rect
        x='25.5'
        y='42.5'
        width='13'
        height='13'
        fill='var(--lazu-mark-ink)'
      />
      <rect
        x='42.5'
        y='42.5'
        width='13'
        height='13'
        fill='var(--lazu-mark-ink)'
      />
      <rect
        x='25.5'
        y='25.5'
        width='13'
        height='13'
        fill='var(--lazu-mark-echo)'
      />
      <rect
        x='42.5'
        y='8.5'
        width='13'
        height='13'
        fill='var(--lazu-mark-signal)'
      />
    </svg>
  );
}
