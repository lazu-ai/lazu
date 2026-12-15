import { Copy, RefreshCw } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { notify } from '../../components/ui/toast';
import { useSession } from '../../context/User';
import { getExternalAPIBaseURL } from '../../helpers/apiUrl';
import { getSupportEmail } from '../../helpers/brandUrls';
import { copy } from '../../helpers/utils';
import { useTokenAccountLimits } from '../../hooks/tokens/useTokensQuery';
import type { TFunction } from 'i18next';

// The self endpoint describes the viewer. A shared project's Keys page
// renders this only for the paying account.
export function TextCapacityStrip() {
  const { t, i18n } = useTranslation();
  const usage = useTokenAccountLimits();
  const textLimits = usage.data?.text_limits;
  const textStatus = usage.data?.text_status;
  if (!textLimits) return null;
  return (
    <section
      className='tok-capacity'
      aria-label={t('page.console.token.capacity.title')}
    >
      <strong>{t('page.console.token.capacity.title')}</strong>
      <span>
        {t('page.console.token.capacity.limits', {
          concurrency: textLimits.concurrency.toLocaleString(),
          rpm: textLimits.rpm.toLocaleString(),
        })}
      </span>
      {textStatus ? (
        <span>
          {t('page.console.token.capacity.usage', {
            active: textStatus.active,
            waiting: textStatus.waiting,
            started: textStatus.started_this_minute.toLocaleString(),
            time: new Date(usage.dataUpdatedAt).toLocaleTimeString(
              i18n.resolvedLanguage,
            ),
          })}
        </span>
      ) : null}
      <button
        type='button'
        className='tok-addr__copy'
        disabled={usage.isFetching}
        aria-label={t('page.console.token.capacity.refresh')}
        onClick={() => void usage.refetch()}
      >
        <RefreshCw aria-hidden='true' size={14} />
      </button>
      <a
        href={`mailto:${getSupportEmail()}?subject=${encodeURIComponent(t('page.console.token.capacity.contact'))}`}
      >
        {t('page.console.token.capacity.contact')}
      </a>
    </section>
  );
}

export type AccessAddressKind = 'global' | 'cn_direct';

type AccessAddress = { kind: AccessAddressKind; url: string };

const isAccessAddress = (value: unknown): value is AccessAddress => {
  if (typeof value !== 'object' || value === null) return false;
  const record = value as Record<string, unknown>;
  return (
    typeof record.url === 'string' &&
    (record.kind === 'global' || record.kind === 'cn_direct')
  );
};

/** The extra API addresses opened to this account. They come with the
 *  session's own /api/user/self answer, so the card never waits apart from
 *  the page. */
const readAccessAddresses = (user: unknown): AccessAddress[] => {
  if (!user || typeof user !== 'object') return [];
  const list = (user as { access_addresses?: unknown }).access_addresses;
  return Array.isArray(list) ? list.filter(isAccessAddress) : [];
};

export const accessAddressKindLabel = (
  kind: AccessAddressKind,
  t: TFunction,
) =>
  kind === 'cn_direct'
    ? t('page.console.token.address.kind.cnDirect', {
        defaultValue: '国内直连',
      })
    : t('page.console.token.address.kind.global', {
        defaultValue: '全球加速',
      });

/**
 * Where to send requests: one row above the Key list with the address, its
 * copy button and, when given, the docs link. An account an administrator
 * opened an extra address to sees each address in the same row, named.
 */
export function AccessAddressStrip({
  docsHref,
  t,
}: {
  docsHref?: string;
  t: TFunction;
}) {
  const userSession = useSession();
  const extras = useMemo(
    () => readAccessAddresses(userSession.user),
    [userSession.user],
  );
  const addresses = useMemo(() => {
    const fallback = getExternalAPIBaseURL(
      window.location.origin,
      window.location.hostname,
    );
    return [
      { kind: 'global' as const, url: fallback },
      ...extras.filter((item) => item.url !== fallback),
    ];
  }, [extras]);
  const named = addresses.length > 1;
  const label = t('page.console.token.address.label', {
    defaultValue: '接入地址',
  });

  return (
    <section aria-label={label} className='tok-addr'>
      <span className='tok-addr__label'>{label}</span>
      {addresses.map((address) => (
        <span className='tok-addr__item' key={address.url}>
          {named ? (
            <span className='tok-addr__kind'>
              {accessAddressKindLabel(address.kind, t)}
            </span>
          ) : null}
          <code className='tok-addr__url'>{address.url}</code>
          <button
            type='button'
            className='tok-addr__copy'
            aria-label={t('page.console.token.address.copy', {
              defaultValue: '复制 {{url}}',
              url: address.url,
            })}
            onClick={async () => {
              if (await copy(address.url)) {
                notify.success(
                  t('page.console.token.address.copied', {
                    defaultValue: '已复制 {{url}}',
                    url: address.url,
                  }),
                );
              }
            }}
          >
            <Copy aria-hidden='true' size={14} />
          </button>
        </span>
      ))}
      {docsHref ? (
        <a
          className='tok-addr__docs'
          href={docsHref}
          rel='noreferrer'
          target='_blank'
        >
          {t('page.console.token.address.docs', { defaultValue: '接入文档 ↗' })}
        </a>
      ) : null}
    </section>
  );
}
