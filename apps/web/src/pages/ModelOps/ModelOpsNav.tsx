import { NavLink } from 'react-router-dom';
import { pendingRows, useUpstreamCheck } from './upstreamCheck';
import { usePricePlansQuery } from './usePricePlans';
import { PendingValue } from '../../components/ui/pending';
import { isRoot } from '../../helpers/utils';
import { useDelayedReveal } from '../../hooks/common/useDelayedReveal';
import {
  useModelOpsModelCountQuery,
  useModelOpsSourceCountQuery,
} from '../../hooks/models/useModelOpsQuery';
import type { TFunction } from 'i18next';

const ns = 'page.console.modelOps';

/**
 * 渠道 / 模型 / 折扣 — the pages of 模型与供应, with the count each holds.
 * 折扣 counts the two lanes' standard prices and every 专属折扣.
 */
export default function ModelOpsNav({ t }: { t: TFunction }) {
  const sourcesQuery = useModelOpsSourceCountQuery();
  const modelsQuery = useModelOpsModelCountQuery(true);
  const plansQuery = usePricePlansQuery(isRoot());
  const upstreamPending = pendingRows(useUpstreamCheck()).total;
  const revealPending = useDelayedReveal(
    modelsQuery.isPending || sourcesQuery.isPending,
  );
  const items = [
    {
      count: sourcesQuery.data,
      failed: sourcesQuery.isError,
      label: t(`${ns}.nav.channels`, { defaultValue: '渠道' }),
      pending: sourcesQuery.isPending,
      syncCount: 0,
      to: '/console/model-ops/sources',
    },
    {
      count: modelsQuery.data,
      failed: modelsQuery.isError,
      label: t(`${ns}.nav.models`, { defaultValue: '模型' }),
      pending: modelsQuery.isPending,
      syncCount: upstreamPending,
      to: '/console/model-ops',
    },
    {
      count: plansQuery.data ? plansQuery.data.length + 2 : undefined,
      failed: plansQuery.isError,
      label: t(`${ns}.nav.discounts`, { defaultValue: '折扣' }),
      pending: plansQuery.isPending,
      syncCount: 0,
      to: '/console/model-ops/discounts',
    },
  ];

  return (
    <nav
      aria-label={t(`${ns}.nav.label`, { defaultValue: '模型与供应页面' })}
      className='mo-pagenav'
    >
      {items.map((item) => (
        <NavLink
          className={({ isActive }) =>
            `mo-pagenav__item${isActive ? ' is-active' : ''}`
          }
          end={item.to === '/console/model-ops'}
          key={item.to}
          to={item.to}
        >
          {item.label}
          <span className='mo-pagenav__count'>
            {item.failed ? (
              <span
                aria-label={t('common.status.error')}
                title={t('common.status.error')}
              >
                —
              </span>
            ) : item.pending ? (
              <span
                style={{ visibility: revealPending ? 'visible' : 'hidden' }}
              >
                <PendingValue chars={2} />
              </span>
            ) : (
              item.count
            )}
          </span>
          {item.syncCount > 0 ? (
            <>
              <span aria-hidden='true' className='mo-pagenav__sep'>
                ·
              </span>
              <span>
                {t(`${ns}.supply.sync.title`, { defaultValue: '待同步' })}
              </span>
              <span className='mo-pagenav__count'>{item.syncCount}</span>
            </>
          ) : null}
        </NavLink>
      ))}
    </nav>
  );
}
