import { ChevronRight } from 'lucide-react';
import { cn } from '../../lib/cn';
import '../../styles/settings-surface.css';

/* Shared V3-C settings card and row primitives used by Personal Settings and
 * Project Settings. Borderless header, optional quiet footer, 32x32 linear
 * icon tile, full-row click target via stretched accessible trigger button. */
export function SettingsCard({
  badge,
  children,
  className,
  description,
  footer,
  headerRight,
  stretch = false,
  title,
}: {
  badge?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
  description?: React.ReactNode;
  footer?: React.ReactNode;
  headerRight?: React.ReactNode;
  stretch?: boolean;
  title?: React.ReactNode;
}) {
  return (
    <section
      className={cn('set-card', stretch && 'set-card--stretch', className)}
    >
      <div className='set-card__main'>
        {title ? (
          <div className='set-card__hd'>
            <div className='set-card__copy'>
              <p className='set-card__t'>
                {title}
                {badge}
              </p>
              {description ? (
                <p className='set-card__d'>{description}</p>
              ) : null}
            </div>
            {headerRight ? (
              <div className='set-card__act'>{headerRight}</div>
            ) : null}
          </div>
        ) : null}
        <div className='set-card__body'>{children}</div>
      </div>
      {footer ? <div className='set-card__ft'>{footer}</div> : null}
    </section>
  );
}

export function SettingsRow({
  actionIcon,
  actionLabel,
  actions,
  children,
  className,
  danger = false,
  disabled = false,
  hint,
  icon,
  id,
  inlineHint = false,
  label,
  monoValue = false,
  onClick,
  open,
  prefixActions,
  triggerClassName,
  value,
}: {
  actionIcon?: React.ReactNode;
  /** Accessible name on the full-row button trigger when different from value. */
  actionLabel?: string;
  actions?: React.ReactNode;
  /** Rendered after the row's cells, e.g. the row's editor dialog. */
  children?: React.ReactNode;
  className?: string;
  danger?: boolean;
  disabled?: boolean;
  hint?: React.ReactNode;
  icon?: React.ReactNode;
  id?: string;
  inlineHint?: boolean;
  label: React.ReactNode;
  monoValue?: boolean;
  onClick?: () => void;
  open?: boolean;
  /** Non-button decorative pills rendered before the trigger on the right. */
  prefixActions?: React.ReactNode;
  triggerClassName?: string;
  value?: React.ReactNode;
}) {
  const interactive = Boolean(onClick);
  const chevron = actionIcon ?? (
    <ChevronRight aria-hidden='true' className='set-row__chev' size={14} />
  );

  return (
    <div
      className={cn(
        'set-row',
        interactive && 'set-row--action',
        danger && 'set-row--danger',
        open && 'is-open',
        className,
      )}
      id={id}
    >
      <div className='set-row__left'>
        {icon ? (
          <span aria-hidden='true' className='set-row__icon'>
            {icon}
          </span>
        ) : null}
        <div
          className={cn('set-row__copy', inlineHint && 'set-row__copy--inline')}
        >
          <span className='set-row__lb'>{label}</span>
          {hint ? <span className='set-row__hint'>{hint}</span> : null}
        </div>
      </div>
      <span className='set-row__vv'>
        {prefixActions}
        {interactive ? (
          <button
            aria-label={actionLabel}
            className={cn('set-row__trigger', triggerClassName)}
            disabled={disabled}
            onClick={onClick}
            type='button'
          >
            {value !== undefined && value !== null ? (
              <span
                className={cn('set-row__vl', monoValue && 'set-row__vl--mono')}
              >
                {value}
              </span>
            ) : null}
            {chevron}
          </button>
        ) : (
          <>
            {value !== undefined && value !== null ? (
              <span
                className={cn('set-row__vl', monoValue && 'set-row__vl--mono')}
              >
                {value}
              </span>
            ) : null}
            {actions}
          </>
        )}
      </span>
      {children}
    </div>
  );
}
