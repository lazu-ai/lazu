/* Status page (10N3) — the full-screen states a reader lands on instead of
 * the page they asked for: 404, 403, a crash, a feature that is switched off,
 * and the one-shot outcomes (an invite, a payment, a removal).
 *
 * Every one is the same object, centred: the full Lazu lockup, a mono status
 * line (the HTTP code, or one English word), one title, one sentence, at most
 * one pill of context, at most two actions, and up to three direct links so
 * the page is a way on rather than a dead end. Inside the console it renders
 * under the normal top bar.
 *
 * Card-scale states (loading, empty, an error inside a surface) are a
 * different object; see loading-state / empty-state / error-state. Waiting
 * never gets a status page.
 */
import { Link } from 'react-router-dom';
import ThemedBrandLogo from '../../brand/ThemedBrandLogo';
import { cn } from '../../lib/cn';
import type { ReactNode } from 'react';

type StatusPageProps = {
  /* Primary way out. */
  action?: ReactNode;
  className?: string;
  description: ReactNode;
  /* Standalone routes paint the page ground themselves; states rendered
     inside the console shell inherit the ground it already paints. */
  ground?: boolean;
  /* One line under the actions, e.g. "Did you mean Models?". Leave it out
     unless it helps; an empty hint is noise. */
  hint?: ReactNode;
  /* A sheet that replaces the current view without a navigation — the crash
     boundary — must announce itself, because no route change will. */
  live?: boolean;
  /* Up to three direct links under the actions. */
  links?: Array<{ label: ReactNode; to: string }>;
  /* HTTP code, or one English word. */
  mark: string;
  /* The one fact that lets the reader match this page to what they did: the
     address, a trade number, a project. */
  pill?: ReactNode;
  secondaryAction?: ReactNode;
  title: ReactNode;
};

export function StatusPage({
  action,
  className,
  description,
  ground = false,
  hint,
  links,
  live = false,
  mark,
  pill,
  secondaryAction,
  title,
}: StatusPageProps) {
  const isCode = /^\d+$/.test(mark);
  return (
    <div
      className={cn(
        'lazu-status-page',
        ground && 'lazu-status-page--ground',
        className,
      )}
    >
      <section
        className='lazu-status-page__body'
        role={live ? 'alert' : undefined}
      >
        <div className='lazu-status-page__logo'>
          <ThemedBrandLogo alt='Lazu' size='inline' />
        </div>
        <div
          aria-hidden='true'
          className={cn(
            'lazu-status-page__mark',
            !isCode && 'lazu-status-page__mark--word',
          )}
        >
          {isCode ? `HTTP ${mark}` : mark}
        </div>
        <h1 className='lazu-status-page__title'>{title}</h1>
        <p className='lazu-status-page__description'>{description}</p>
        {pill ? <div className='lazu-status-page__pill'>{pill}</div> : null}
        {action || secondaryAction ? (
          <div className='lazu-status-page__actions'>
            {action}
            {secondaryAction}
          </div>
        ) : null}
        {hint ? <div className='lazu-status-page__hint'>{hint}</div> : null}
        {links?.length ? (
          <nav className='lazu-status-page__links'>
            {links.slice(0, 3).map((link) =>
              /^https?:|^\/docs/.test(link.to) ? (
                <a
                  className='lazu-status-page__link'
                  href={link.to}
                  key={link.to}
                >
                  <strong>{link.label}</strong>
                  <span>{link.to} →</span>
                </a>
              ) : (
                <Link
                  className='lazu-status-page__link'
                  key={link.to}
                  to={link.to}
                >
                  <strong>{link.label}</strong>
                  <span>{link.to} →</span>
                </Link>
              ),
            )}
          </nav>
        ) : null}
      </section>
    </div>
  );
}
