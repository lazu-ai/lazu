/* The usage page head's right end: 平台全局 / 仅我自己, and refresh. */
import { RefreshCw } from 'lucide-react';
import { useContext } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { UsageHeadSlotContext } from '../Usage/headSlot';

export function LogHeadTools({
  admin,
  isFetching,
  onRefresh,
  onScope,
  scopeChoice,
}: {
  admin: boolean;
  isFetching: boolean;
  onRefresh: () => void;
  onScope: (plane: 'platform' | 'self') => void;
  /* Offered only to an operator who also has a customer account. */
  scopeChoice: boolean;
}) {
  const { t } = useTranslation();
  const headSlot = useContext(UsageHeadSlotContext);
  if (!headSlot) return null;
  return createPortal(
    <div className='logv3-headtools'>
      {scopeChoice ? (
        <span
          aria-label={t('page.console.log.scope.label')}
          className='logv2-seg logv3-seg'
          role='group'
        >
          {(['platform', 'self'] as const).map((plane) => {
            const active = (plane === 'platform') === admin;
            return (
              <button
                aria-pressed={active}
                className='logv2-seg__button'
                data-active={active ? 'true' : undefined}
                data-owns-chrome
                key={plane}
                onClick={() => onScope(plane)}
                type='button'
              >
                {t(`page.console.log.scope.${plane}`)}
              </button>
            );
          })}
        </span>
      ) : null}
      <button
        aria-label={t('page.console.log.action.refresh')}
        className='logv2-toolbar__refresh logv3-refresh'
        data-busy={isFetching || undefined}
        data-owns-chrome
        onClick={onRefresh}
        type='button'
      >
        <RefreshCw aria-hidden='true' size={15} />
      </button>
    </div>,
    headSlot,
  );
}
