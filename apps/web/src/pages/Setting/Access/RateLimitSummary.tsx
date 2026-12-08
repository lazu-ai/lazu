import { ChevronRight, Zap } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { formatLimit, useRateLimitOptionsQuery } from './rateLimitOptions';
import { PendingValue } from '../../../components/ui/pending';

/* Single clickable summary row inside Access › Rate limits. Clicking navigates
   to the dedicated Rate Limits subpage unless unsaved edits block navigation. */
export default function RateLimitSummary({
  navigationBlocked = false,
}: {
  navigationBlocked?: boolean;
}) {
  const { t } = useTranslation();
  const query = useRateLimitOptionsQuery();
  const unlimited = t('page.console.settingV2.access.rateLimits.unlimited', {
    defaultValue: '不限',
  });
  const data = query.data;
  const fmt = (figure?: number) =>
    figure == null ? '--' : formatLimit(figure, unlimited);

  return (
    <div className='set-card__body'>
      <div className='set-row set-row--action'>
        <div className='set-row__left'>
          <span aria-hidden='true' className='set-row__icon'>
            <Zap size={15} />
          </span>
          <div className='set-row__copy'>
            <span className='set-row__lb'>
              {t('page.console.settingV2.access.rateLimits.summaryTitle', {
                defaultValue: '全站与未充值上限',
              })}
              <span className='set-badge'>
                {query.isPending ? (
                  <PendingValue chars={3} />
                ) : data?.enabled ? (
                  t('page.console.settingV2.access.rateLimits.on', {
                    defaultValue: '已开启',
                  })
                ) : (
                  t('page.console.settingV2.access.rateLimits.off', {
                    defaultValue: '当前关闭',
                  })
                )}
              </span>
            </span>
            <span className='set-row__hint pm-mono'>
              {query.isPending ? (
                <PendingValue chars={28} />
              ) : (
                t('page.console.settingV2.access.rateLimits.summaryLine', {
                  defaultValue:
                    '默认 {{defaultRpm}} RPM / {{defaultTpm}} TPM · 未充值 {{unpaidRpm}} RPM / {{unpaidTpm}} TPM',
                  defaultRpm: fmt(data?.defaultRpm),
                  defaultTpm: fmt(data?.defaultTpm),
                  unpaidRpm: fmt(data?.unpaidRpm),
                  unpaidTpm: fmt(data?.unpaidTpm),
                })
              )}
            </span>
          </div>
        </div>
        <span className='set-row__vv'>
          <Link
            aria-disabled={navigationBlocked || undefined}
            className='set-row__trigger'
            onClick={(event) => {
              if (navigationBlocked) event.preventDefault();
            }}
            to='/console/setting?tab=rate-limits'
          >
            <span className='set-row__vl'>
              {t('page.console.settingV2.access.rateLimits.edit', {
                defaultValue: '编辑',
              })}
            </span>
            <ChevronRight
              aria-hidden='true'
              className='set-row__chev'
              size={14}
            />
          </Link>
        </span>
      </div>
    </div>
  );
}
