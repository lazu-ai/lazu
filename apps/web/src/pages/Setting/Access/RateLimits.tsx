import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronRight, Clock, Shield, Zap } from 'lucide-react';
import { useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import {
  RATE_LIMIT_OPTION_KEYS,
  RATE_LIMIT_QUERY_KEY,
  formatLimit,
  useRateLimitOptionsQuery,
  type RateLimitOptions,
} from './rateLimitOptions';
import { Button } from '../../../components/ui/button';
import { ErrorState } from '../../../components/ui/error-state';
import { Input } from '../../../components/ui/input';
import { PendingBlock, PendingValue } from '../../../components/ui/pending';
import { Switch } from '../../../components/ui/switch';
import { coerceItemsPayload } from '../../../components/ui/table-tools';
import { notify } from '../../../components/ui/toast';
import { API } from '../../../helpers/api';
import { apiErrorHandler, unwrap } from '../../../lib/api-error';
import { queryKeys } from '../../../lib/query-keys';
import '../../../styles/settings-surface.css';
import './rate-limits.css';

const ns = 'page.console.settingV2.access.rateLimits';

type Draft = Record<Exclude<keyof RateLimitOptions, 'enabled'>, string> & {
  enabled: boolean;
};

const toDraft = (options: RateLimitOptions): Draft => ({
  defaultRpm: String(options.defaultRpm),
  defaultTpm: String(options.defaultTpm),
  enabled: options.enabled,
  unpaidRpm: String(options.unpaidRpm),
  unpaidTpm: String(options.unpaidTpm),
});

const LIMIT_FIELDS = [
  'defaultRpm',
  'defaultTpm',
  'unpaidRpm',
  'unpaidTpm',
] as const;

const parseLimit = (value: string) => {
  const trimmed = value.replace(/,/g, '').trim();
  if (!trimmed) return 0;
  const number = Number(trimmed);
  return Number.isSafeInteger(number) && number >= 0 ? number : null;
};

type OverrideAccount = {
  id: string;
  internal_id: number;
  name: string;
  remark: string;
  rpm: number;
  tpm: number;
};

/** 设置 › 速率限制 — unified with the V3-C 960px settings cards. */
export default function RateLimits() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const options = useRateLimitOptionsQuery();
  const [draft, setDraft] = useState<Draft | null>(null);

  useEffect(() => {
    if (options.data) setDraft(toDraft(options.data));
  }, [options.data]);

  const overrides = useQuery({
    queryKey: queryKeys.console.table('rate-limit-overrides', {}),
    queryFn: async () => {
      const response = await API.get('/api/user/', {
        params: {
          exclude_deleted: 'true',
          filter: 'rate_limit_override',
          p: 1,
          page_size: 100,
        },
      });
      unwrap(response);
      const page = coerceItemsPayload<Record<string, unknown>>(
        response.data,
        1,
        100,
      );
      return {
        items: page.items.map(
          (row): OverrideAccount => ({
            id: String(row.id || ''),
            internal_id: Number(row.internal_id) || 0,
            name: String(row.display_name || row.username || row.email || ''),
            remark: String(row.remark || ''),
            rpm: Number(row.rpm_limit) || 0,
            tpm: Number(row.tpm_limit) || 0,
          }),
        ),
        total: page.total,
      };
    },
  });

  const baseline = options.data ? toDraft(options.data) : null;
  const changed = (
    Object.keys(RATE_LIMIT_OPTION_KEYS) as Array<keyof Draft>
  ).filter((key) =>
    draft && baseline
      ? key === 'enabled'
        ? draft.enabled !== baseline.enabled
        : parseLimit(draft[key]) !== parseLimit(baseline[key])
      : false,
  );
  const invalid = draft
    ? LIMIT_FIELDS.filter((key) => parseLimit(draft[key]) == null)
    : [];

  const save = useMutation({
    mutationFn: async () => {
      if (!draft) return;
      for (const key of changed) {
        const value =
          key === 'enabled'
            ? String(draft.enabled)
            : String(parseLimit(draft[key]) ?? 0);
        unwrap(
          await API.put('/api/option/', {
            key: RATE_LIMIT_OPTION_KEYS[key],
            value,
          }),
        );
      }
    },
    onSuccess: () => {
      notify.success(t('common.saved', { defaultValue: '已保存' }));
      void queryClient.invalidateQueries({ queryKey: RATE_LIMIT_QUERY_KEY });
      void queryClient.invalidateQueries({
        queryKey: [...queryKeys.console.root, 'settings'],
      });
      void queryClient.invalidateQueries({ queryKey: queryKeys.status });
    },
    onError: apiErrorHandler,
  });

  const unlimited = t(`${ns}.unlimited`, { defaultValue: '不限' });
  const patch = (next: Partial<Draft>) =>
    setDraft((current) => (current ? { ...current, ...next } : current));

  const limitPair = (
    icon: ReactNode,
    label: string,
    hint: string,
    rpmKey: (typeof LIMIT_FIELDS)[number],
    tpmKey: (typeof LIMIT_FIELDS)[number],
  ) => (
    <div className='set-row'>
      <div className='set-row__left'>
        <span aria-hidden='true' className='set-row__icon'>
          {icon}
        </span>
        <div className='set-row__copy'>
          <span className='set-row__lb'>{label}</span>
          <span className='set-row__hint'>{hint}</span>
        </div>
      </div>
      <span className='set-row__vv'>
        <span className='set-pair'>
          {[
            [rpmKey, 'RPM'],
            [tpmKey, 'TPM'],
          ].map(([key, unit]) => {
            const field = key as (typeof LIMIT_FIELDS)[number];
            return (
              <span
                className='set-num set-num--token set-num--numeric'
                key={field}
              >
                {draft ? (
                  <Input
                    aria-invalid={invalid.includes(field) || undefined}
                    aria-label={`${label} ${unit}`}
                    className='set-num__in'
                    inputMode='numeric'
                    placeholder={unlimited}
                    value={draft[field] === '0' ? '' : draft[field]}
                    onChange={(event) => patch({ [field]: event.target.value })}
                  />
                ) : (
                  <span className='rl-limit__pending'>
                    <PendingValue chars={6} />
                  </span>
                )}
                <span className='set-num__u pm-mono'>{unit}</span>
              </span>
            );
          })}
        </span>
      </span>
    </div>
  );

  if (options.isError) {
    return (
      <ErrorState
        title={t(`${ns}.loadFailed`, { defaultValue: '加载失败' })}
        action={
          <Button variant='ghost' onClick={() => options.refetch()}>
            {t('common.retry', { defaultValue: '重试' })}
          </Button>
        }
      />
    );
  }

  return (
    <div className='rl-page'>
      <section className='set-card'>
        <div className='set-card__hd'>
          <h2 className='set-card__t'>
            {t(`${ns}.globalRules`, { defaultValue: '全局规则' })}
          </h2>
          <span className='set-card__meta'>
            {draft == null ? (
              <PendingValue chars={4} />
            ) : draft.enabled ? (
              t(`${ns}.on`, { defaultValue: '已开启' })
            ) : (
              t(`${ns}.off`, { defaultValue: '当前关闭' })
            )}
          </span>
        </div>
        <div className='set-card__body'>
          <div className='set-row'>
            <div className='set-row__left'>
              <span aria-hidden='true' className='set-row__icon'>
                <Zap size={15} />
              </span>
              <div className='set-row__copy'>
                <span className='set-row__lb'>
                  {t(`${ns}.switch`, { defaultValue: '启用速率限制' })}
                </span>
                <span className='set-row__hint'>
                  {t(`${ns}.switchHint`, {
                    defaultValue: '按账户校验 RPM / TPM',
                  })}
                </span>
              </div>
            </div>
            <span className='set-row__vv'>
              <Switch
                aria-label={t(`${ns}.switch`, { defaultValue: '启用速率限制' })}
                checked={draft?.enabled ?? false}
                disabled={!draft}
                onChange={(enabled) => patch({ enabled })}
              />
            </span>
          </div>
          {limitPair(
            <Clock size={15} />,
            t(`${ns}.default`, { defaultValue: '全站默认' }),
            t(`${ns}.defaultHint`, { defaultValue: '已充值账户默认上限' }),
            'defaultRpm',
            'defaultTpm',
          )}
          {limitPair(
            <Shield size={15} />,
            t(`${ns}.unpaid`, { defaultValue: '未充值账户' }),
            t(`${ns}.unpaidHint`, { defaultValue: '首充前默认上限' }),
            'unpaidRpm',
            'unpaidTpm',
          )}
        </div>
        <div className='set-card__ft'>
          {invalid.length ? (
            <span className='rl-error'>
              {t(`${ns}.invalid`, { defaultValue: '填非负整数' })}
            </span>
          ) : (
            <span>
              {t(`${ns}.emptyMeansUnlimited`, {
                defaultValue: '留空或 0 为不限',
              })}
            </span>
          )}
          <span className='set-card__ft-actions'>
            <Button
              variant='secondary'
              size='sm'
              disabled={!changed.length || save.isPending}
              onClick={() => options.data && setDraft(toDraft(options.data))}
            >
              {t(`${ns}.revert`, { defaultValue: '撤销' })}
            </Button>
            <Button
              variant='primary'
              size='sm'
              disabled={!changed.length || invalid.length > 0}
              loading={save.isPending}
              onClick={() => save.mutate()}
            >
              {t(`${ns}.save`, { defaultValue: '保存' })}
            </Button>
          </span>
        </div>
      </section>

      <section className='set-card'>
        <div className='set-card__hd'>
          <h2 className='set-card__t'>
            {t(`${ns}.overrides`, { defaultValue: '单独设置的账户' })}
          </h2>
          {overrides.data ? (
            <span className='set-card__meta pm-mono'>
              {t(`${ns}.overrideCount`, {
                count: overrides.data.total,
                defaultValue: '{{count}} 户',
              })}
            </span>
          ) : null}
        </div>
        <div className='rl-trow rl-trow--head'>
          <span>{t(`${ns}.account`, { defaultValue: '账户' })}</span>
          <span className='rl-num'>RPM</span>
          <span className='rl-num'>TPM</span>
          <span>{t(`${ns}.remark`, { defaultValue: '备注' })}</span>
          <span className='rl-open-head'>
            {t(`${ns}.action`, { defaultValue: '操作' })}
          </span>
        </div>
        {overrides.isPending ? (
          <div className='rl-pending'>
            <PendingBlock height={48} />
          </div>
        ) : overrides.isError ? (
          <div className='rl-none'>
            {t(`${ns}.overridesFailed`, { defaultValue: '加载失败' })}{' '}
            <Button
              size='xs'
              variant='ghost'
              onClick={() => overrides.refetch()}
            >
              {t('common.retry', { defaultValue: '重试' })}
            </Button>
          </div>
        ) : overrides.data.items.length === 0 ? (
          <div className='rl-none'>
            {t(`${ns}.none`, { defaultValue: '暂无' })}
          </div>
        ) : (
          overrides.data.items.map((account) => (
            <div className='rl-trow rl-trow--data' key={account.id}>
              <span className='rl-who'>
                <span className='rl-who__name'>{account.name}</span>
                <small className='pm-mono'>#{account.internal_id}</small>
              </span>
              <span className='rl-num'>
                {account.rpm
                  ? formatLimit(account.rpm, unlimited)
                  : t(`${ns}.inherit`, { defaultValue: '默认' })}
              </span>
              <span className='rl-num'>
                {account.tpm
                  ? formatLimit(account.tpm, unlimited)
                  : t(`${ns}.inherit`, { defaultValue: '默认' })}
              </span>
              <span className='rl-remark'>{account.remark}</span>
              <Link
                className='rl-open'
                to={`/console/organizations?account=${encodeURIComponent(account.id)}`}
              >
                {t(`${ns}.open`, { defaultValue: '打开' })}
                <ChevronRight aria-hidden='true' size={13} />
              </Link>
            </div>
          ))
        )}
        <div className='set-card__ft'>
          <span>
            {t(`${ns}.overrideFooterLeft`, {
              defaultValue: '在「客户」档案中单独覆写',
            })}
          </span>
          <span>
            {t(`${ns}.overrideFooterRight`, { defaultValue: '实时生效' })}
          </span>
        </div>
      </section>
    </div>
  );
}
