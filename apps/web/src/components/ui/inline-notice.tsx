import { AlertTriangle, CheckCircle2, CircleAlert, Info } from 'lucide-react';
import React from 'react';
import { cn } from '../../lib/cn';

export type InlineNoticeTone = 'danger' | 'info' | 'success' | 'warning';

export type InlineNoticeProps = Omit<
  React.HTMLAttributes<HTMLDivElement>,
  'title'
> & {
  actions?: React.ReactNode;
  description?: React.ReactNode;
  icon?: React.ReactNode;
  /** A short mono marker such as `402`, `48h` or `STOP`, shown in place of
      the icon. */
  prefix?: React.ReactNode;
  title: React.ReactNode;
  tone?: InlineNoticeTone;
};

const NOTICE_ICON: Record<InlineNoticeTone, typeof Info> = {
  danger: CircleAlert,
  info: Info,
  success: CheckCircle2,
  warning: AlertTriangle,
};

/**
 * The in-page notice (7C, brand/BRAND.md §3.3). The icon or prefix and the
 * title carry the state alongside colour, so it survives grayscale and
 * colour-blind reading. Copy runs fact → impact → one action.
 */
export function InlineNotice({
  actions,
  className,
  description,
  icon,
  prefix,
  title,
  tone = 'info',
  ...props
}: InlineNoticeProps) {
  const ToneIcon = NOTICE_ICON[tone];

  return (
    <div
      className={cn(
        'lazu-inline-notice',
        `lazu-inline-notice--${tone}`,
        className,
      )}
      role={tone === 'danger' || tone === 'warning' ? 'alert' : 'status'}
      {...props}
    >
      {prefix ? (
        <span className='lazu-inline-notice__prefix'>{prefix}</span>
      ) : (
        <span className='lazu-inline-notice__icon'>
          {icon ?? <ToneIcon aria-hidden='true' size={16} />}
        </span>
      )}
      <span className='lazu-inline-notice__copy'>
        <strong>{title}</strong>
        {description ? <span>{description}</span> : null}
      </span>
      {actions ? (
        <span className='lazu-inline-notice__actions'>{actions}</span>
      ) : null}
    </div>
  );
}
