/* The door's outline, and the one clock that decides when it shows.
 *
 * Two different things can keep the column empty — the route chunk still
 * arriving, and the sign-in configuration still outstanding — and they happen
 * back to back. Measured from the moment the route was entered, they are one
 * wait, so they share one grace period: whoever draws the outline first anchors
 * the clock, and the second one inherits it instead of restarting it. Without
 * that, a slow load blinked — outline, nothing, outline again — which is the
 * same jitter the page was fixed to remove.
 */
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import TermsNotice from './TermsNotice';
import { Skeleton } from '../ui/skeleton';

const REVEAL_DELAY_MS = 300;

let enteredAt: number | null = null;

/** Called by whatever is waiting; only the first call sets the clock. */
function markDoorEntry() {
  if (enteredAt === null) enteredAt = Date.now();
}

/** Called once the real door is on screen, so the next visit waits afresh. */
export function endDoorEntry() {
  enteredAt = null;
}

/* Nothing paints for the first 300ms: most doors open inside that window, and
 * the best loading state is the one nobody ever saw. */
export function useDoorReveal(active = true) {
  if (active) markDoorEntry();
  const elapsed = active && enteredAt !== null ? Date.now() - enteredAt : 0;
  const remaining = Math.max(0, REVEAL_DELAY_MS - elapsed);
  const [revealed, setRevealed] = useState(active && remaining <= 0);

  useEffect(() => {
    if (!active || revealed) return undefined;
    const timer = setTimeout(() => setRevealed(true), remaining);
    return () => clearTimeout(timer);
  }, [active, remaining, revealed]);

  return active && revealed;
}

type KnownDoor = {
  credential: 'code' | 'password' | null;
  providerCount: number;
  showSwitch: boolean;
};

/* Before configuration arrives, outline the widest likely door. Once it is
   known, a session check can keep waiting while reserving that exact door. */
export default function DoorSkeleton({ layout }: { layout?: KnownDoor }) {
  const providerCount = layout?.providerCount ?? 2;
  const credential = layout?.credential ?? 'code';
  const showSwitch = layout?.showSwitch ?? true;
  const hasForm = layout ? layout.credential !== null : true;
  const { t } = useTranslation();
  return (
    <div
      aria-busy='true'
      aria-live='polite'
      className='auth-skeleton'
      role='status'
    >
      {/* The heading does not depend on the configuration, so it is painted:
          a bar cannot wrap like the real title does in a longer language. */}
      <div aria-hidden='true' className='auth-heading'>
        <p className='auth-eyebrow'>{t('page.public.auth.doorEyebrow')}</p>
        <p className='auth-title'>{t('page.public.auth.doorTitle')}</p>
      </div>
      {providerCount > 0 ? (
        <div className='auth-skeleton__group'>
          {Array.from({ length: providerCount }, (_, index) => (
            <Skeleton height={44} key={index} width='100%' />
          ))}
        </div>
      ) : null}
      {providerCount > 0 && hasForm ? (
        <div className='auth-skeleton__divider'>
          <Skeleton height={10} width='18%' />
        </div>
      ) : null}
      {showSwitch ? <Skeleton height={40} width='100%' /> : null}
      {hasForm ? (
        <div className='auth-skeleton__form'>
          {credential === 'password' ? (
            <>
              {/* The password door names its fields by placeholder alone. */}
              <div className='auth-skeleton__field'>
                <Skeleton height={44} width='100%' />
              </div>
              <div className='auth-skeleton__field'>
                <Skeleton height={44} width='100%' />
                <Skeleton
                  className='auth-skeleton__after'
                  height={12}
                  width='22%'
                />
              </div>
            </>
          ) : (
            <div className='auth-skeleton__field auth-skeleton__field--labelled'>
              <Skeleton height={20.8} width='12%' />
              <Skeleton height={44} width='100%' />
            </div>
          )}
          <Skeleton
            className='auth-skeleton__action'
            height={46}
            width='100%'
          />
        </div>
      ) : null}
      {providerCount > 0 || hasForm ? (
        // A bar cannot wrap like the real sentence, so paint the notice.
        <TermsNotice />
      ) : null}
    </div>
  );
}
