/* 9E3 empty state (brand/BRAND.md §4.1): a dot-grid card, one title, an
 * optional line and the first action. With an action it carries the K2 crest;
 * read-only or filtered results get no crest and no promise of an action
 * (a filter with no matches offers 清空筛选). Loading and failures use
 * loading-state / error-state, never this.
 */
import React from 'react';
import { LazuMark } from '../../brand/LazuMark';
import { cn } from '../../lib/cn';
import type { LucideIcon } from 'lucide-react';

type EmptyStateIcon = LucideIcon | React.ReactElement;

type EmptyStateProps = Omit<React.HTMLAttributes<HTMLDivElement>, 'title'> & {
  action?: React.ReactNode;
  description?: React.ReactNode;
  /* Accepted from existing call sites and not rendered: the crest is the
     only figure. */
  icon?: EmptyStateIcon;
  title?: React.ReactNode;
};

export function EmptyState({
  action,
  className,
  description,
  icon: _icon,
  title = 'No data',
  ...props
}: EmptyStateProps) {
  const content = (
    <>
      <div className='lazu-state-title'>{title}</div>
      {description ? (
        <div className='lazu-state-description'>{description}</div>
      ) : null}
      {action ? <div className='lazu-state-actions'>{action}</div> : null}
    </>
  );

  return (
    <div className={cn('lazu-empty', className)} {...props}>
      {action ? (
        <div className='lazu-empty__slot'>
          <span className='lazu-empty__crest' aria-hidden='true'>
            <LazuMark size={18} />
          </span>
          {content}
        </div>
      ) : (
        <div className='lazu-empty__plain'>{content}</div>
      )}
    </div>
  );
}
