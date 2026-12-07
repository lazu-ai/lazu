/* The Key list's cells (brand/console.md, API Keys): plain text for scope,
 * expiry and last use, and one 已用 / 额度 cell that reads the period cap
 * first, then a total budget, then 不限. Shared by the table and the phone
 * cards. */
import { tokenStatusCode } from './tokenStatusCode';
import { asMicroUSD, microUSDToUSD } from '../../helpers/money';
import { cn } from '../../lib/cn';
import type { TokenRecord } from '../../hooks/tokens/useTokensQuery';
import type { TFunction } from 'i18next';

const pad = (n: number) => String(n).padStart(2, '0');

const dateOf = (seconds: number) => {
  const d = new Date(seconds * 1000);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
};

const timeOf = (seconds: number) => {
  const d = new Date(seconds * 1000);
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
};

const usd = (value: number, short: boolean) =>
  `$${new Intl.NumberFormat('en-US', {
    maximumFractionDigits: 2,
    minimumFractionDigits: short && Number.isInteger(value) ? 0 : 2,
  }).format(value)}`;

/** Disabled and expired Keys read faint and struck through. */
export const isOffKey = (record: TokenRecord) => {
  const code = tokenStatusCode(record);
  return code === 2 || code === 3;
};

export function scopeLabel(
  record: TokenRecord,
  vendorNames: Map<string, string>,
  t: TFunction,
): { label: string; title?: string } {
  const models = String(record.model_limits || '')
    .split(',')
    .filter(Boolean);
  const vendors = (
    Array.isArray(record.model_scope_vendors) ? record.model_scope_vendors : []
  ).map(String);
  const all = t('page.console.token.form.allModels', {
    defaultValue: '全部模型',
  });
  // A Key scoped to a vendor alone stores no model names, so the names are
  // not what decides whether it is scoped.
  if (!record.model_limits_enabled || (!models.length && !vendors.length)) {
    return { label: all };
  }
  /* "*,-a,-b": everything but a and b. */
  if (models.includes('*')) {
    const left = models
      .filter((model) => model.startsWith('-'))
      .map((model) => model.slice(1));
    return left.length
      ? {
          label: t('page.console.token.scope.exceptChip', {
            count: left.length,
            defaultValue: '全部，除了 {{count}} 个',
          }),
          title: left.join(', '),
        }
      : { label: all };
  }
  const vendorLabels = vendors.map((id) =>
    t('page.console.token.scope.vendorChip', {
      defaultValue: '{{vendor}} · 全部',
      vendor: vendorNames.get(id) || id,
    }),
  );
  const title = [...vendorLabels, ...models].join(', ');
  if (vendors.length === 1 && !models.length) return { label: vendorLabels[0] };
  if (!vendors.length && models.length === 1) return { label: models[0] };
  if (!vendors.length) {
    return {
      label: t('page.console.token.scope.modelCount', {
        count: models.length,
        defaultValue: '{{count}} 个模型',
      }),
      title,
    };
  }
  return {
    label: `${vendorLabels[0]}${vendors.length + models.length > 1 ? ` +${vendors.length + models.length - 1}` : ''}`,
    title,
  };
}

export function ExpiryText({
  record,
  t,
}: {
  record: TokenRecord;
  t: TFunction;
}) {
  const expires = Number(record.expired_time);
  if (!Number.isFinite(expires) || expires <= 0) {
    return (
      <span className='tok-cell'>
        {t('page.console.token.expiry.never', { defaultValue: '不过期' })}
      </span>
    );
  }
  const past = expires <= Date.now() / 1000;
  return (
    <span className='tok-cell tok-cell--mono'>
      {dateOf(expires)}
      {past ? (
        <span className='tok-cell__aside'>
          {' · '}
          {t('page.console.token.expiry.expired', { defaultValue: '已过期' })}
        </span>
      ) : null}
    </span>
  );
}

/** "2026-12-06 09:42"; on a phone, "最近 09:42" for today. */
export function LastUsedText({
  compact = false,
  record,
  t,
}: {
  compact?: boolean;
  record: TokenRecord;
  t: TFunction;
}) {
  const at = Number(record.last_used_at ?? record.accessed_time);
  if (!Number.isFinite(at) || at <= 0) {
    return (
      <span className='tok-cell tok-cell--faint'>
        {t('page.console.token.lastUsed.never', { defaultValue: '未使用' })}
      </span>
    );
  }
  if (compact) {
    const today = dateOf(Date.now() / 1000) === dateOf(at);
    return (
      <span className='tok-cell tok-cell--mono'>
        {t('page.console.token.lastUsed.recent', {
          defaultValue: '最近 {{when}}',
          when: today ? timeOf(at) : dateOf(at),
        })}
      </span>
    );
  }
  return (
    <span className='tok-cell tok-cell--mono'>
      {dateOf(at)} {timeOf(at)}
    </span>
  );
}

type PeriodCap = { period?: string; limit_usd?: number; spent_usd?: number };

/** What the 已用 / 额度 cell shows: the figures, its pill and the bar's share. */
export function quotaView(record: TokenRecord, t: TFunction) {
  const cap = record.period_cap as PeriodCap | null | undefined;
  const limit = Number(cap?.limit_usd) || 0;
  const unlimitedLabel = t('page.console.token.create.unlimited', {
    defaultValue: '不限',
  });
  const reached = t('page.console.token.quota.reached', {
    defaultValue: '已达上限',
  });
  if ((cap?.period === 'day' || cap?.period === 'month') && limit > 0) {
    const spent = Number(cap.spent_usd) || 0;
    return {
      used: usd(spent, false),
      total: usd(limit, true),
      reached: spent >= limit,
      pill:
        spent >= limit
          ? reached
          : cap.period === 'day'
            ? t('page.console.token.quota.daily', { defaultValue: '每天' })
            : t('page.console.token.quota.monthly', { defaultValue: '每月' }),
      share: Math.min(1, spent / limit),
    };
  }
  const usedMicro = Number(asMicroUSD(record.used_quota)) || 0;
  if (record.unlimited_quota) {
    return {
      used: usd(microUSDToUSD(asMicroUSD(usedMicro)), false),
      total: unlimitedLabel,
      reached: false,
      pill: '',
      share: null,
    };
  }
  const remainMicro = Math.max(0, Number(asMicroUSD(record.remain_quota)) || 0);
  const totalMicro = usedMicro + remainMicro;
  return {
    used: usd(microUSDToUSD(asMicroUSD(usedMicro)), false),
    total: usd(microUSDToUSD(asMicroUSD(totalMicro)), true),
    reached: remainMicro <= 0,
    pill:
      remainMicro <= 0
        ? reached
        : t('page.console.token.quota.total', { defaultValue: '总额' }),
    share: totalMicro > 0 ? Math.min(1, usedMicro / totalMicro) : 1,
  };
}

export function QuotaCell({
  pill = true,
  record,
  t,
}: {
  pill?: boolean;
  record: TokenRecord;
  t: TFunction;
}) {
  const view = quotaView(record, t);
  return (
    <div
      className={cn('tok-q', view.share === null && 'tok-q--open')}
      data-reached={view.reached ? 'true' : undefined}
    >
      <div className='tok-q__line'>
        <span className='tok-q__used'>{view.used}</span>
        <span className='tok-q__total'> / {view.total}</span>
        {pill && view.pill ? (
          <span className='tok-pill'>{view.pill}</span>
        ) : null}
      </div>
      {view.share !== null ? (
        <span className='tok-q__bar' aria-hidden='true'>
          <i style={{ width: `${view.share * 100}%` }} />
        </span>
      ) : null}
    </div>
  );
}
