import { useQuery } from '@tanstack/react-query';
import { Plus, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { laneNamesOf, laneTitle } from './formatters';
import { Badge } from '../../components/ui/badge';
import { Button } from '../../components/ui/button';
import { Field, Label } from '../../components/ui/field';
import { IconButton } from '../../components/ui/icon-button';
import { Input } from '../../components/ui/input';
import { Modal } from '../../components/ui/modal';
import { PendingBlock } from '../../components/ui/pending';
import { Select } from '../../components/ui/select';
import { Switch } from '../../components/ui/switch';
import { notify } from '../../components/ui/toast';
import { API } from '../../helpers/api';
import { useChannelLanesQuery } from '../../hooks/models/useModelOpsDimensions';
import { useModelOpsSourcesQuery } from '../../hooks/models/useModelOpsQuery';
import { errorMessage, unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';
import type { TFunction } from 'i18next';

const ns = 'page.console.modelOps.dispatch';
const endpoint = '/api/model_ops/dispatch';
type Pool = {
  name: string;
  channels: string[];
  max_in_flight?: number;
  max_rpm?: number;
  rolling_rpm?: boolean;
  max_rps?: number;
  burst?: number;
  capacity_percent?: number;
  queue_factor?: number;
  per_key?: number;
  per_project?: number;
  recovery_seconds?: number;
  require_fresh?: boolean;
  adaptive?: boolean;
  drain?: boolean;
  freeze_recovery?: boolean;
};
type Policy = {
  allow_tools?: boolean;
  allow_vision?: boolean;
  max_input_tokens?: number;
  name: string;
  preferred: string[];
  backups?: string[];
  wait_ms?: number;
  soft_concurrency?: number;
  soft_rpm?: number;
  retry_percent?: number;
};
type Binding = {
  lane: string;
  model: string;
  policy: string;
  mode: string;
  percent?: number;
  session_rollout?: boolean;
};
type Config = {
  revision: number;
  pools: Pool[];
  policies: Policy[];
  bindings: Binding[];
};
type Preview = {
  preferred: string[];
  backups: string[];
  inactive: string[];
  reasons?: Record<string, string>;
};
type UsageWindow = { samples: number; used_percent: number; reset_at: number };
type PoolStats = {
  in_flight: number;
  held: number;
  peak: number;
  rps: number;
  burst: number;
  remaining: number;
  probing: boolean;
  limit: number;
  current_rpm: number;
  rolling_rpm: number;
  rpm: number;
  queued: number;
  paused: boolean;
  stale: boolean;
  observed_at?: number;
  cooldown_until: number;
  rejections: number;
  pool?: {
    available: number;
    unknown: number;
    unavailable: number;
    exhausted: number;
    primary?: UsageWindow;
    secondary?: UsageWindow;
    mixed_windows?: boolean;
  };
};
type Snapshot = {
  config: Config;
  previous: Config | null;
  runtime: {
    since: number;
    pools: Record<string, PoolStats>;
    counts: Record<string, number>[];
  } | null;
};
type Option = { value: string; label: string };
type Tab = 'monitor' | 'pools' | 'policies' | 'bindings';

function clean(cfg: Config): Config {
  return {
    ...cfg,
    pools: cfg.pools ?? [],
    policies: cfg.policies ?? [],
    bindings: cfg.bindings ?? [],
  };
}

export function useDispatchSummary(enabled: boolean) {
  return useQuery({
    enabled,
    queryKey: queryKeys.console.table('dispatch-summary', {}),
    queryFn: async () =>
      unwrap<Record<string, number>>(
        await API.get(endpoint + '?summary=lanes', { skipErrorHandler: true }),
      ),
    retry: false,
  });
}

function NumberField({
  label,
  value,
  placeholder = 0,
  onChange,
  max,
}: {
  label: string;
  value?: number;
  placeholder?: number;
  onChange: (n?: number) => void;
  max?: number;
}) {
  return (
    <Field>
      <Label>{label}</Label>
      <Input
        aria-label={label}
        type='number'
        inputMode='numeric'
        min={0}
        max={max}
        step={1}
        placeholder={String(placeholder)}
        value={value ?? ''}
        onChange={(e) =>
          onChange(e.target.value === '' ? undefined : Number(e.target.value))
        }
      />
    </Field>
  );
}

function Pick({
  label,
  value,
  onChange,
  options,
  placeholder,
}: {
  label: string;
  value?: string;
  onChange: (s: string) => void;
  options: Option[];
  placeholder?: string;
}) {
  return (
    <Field>
      <Label>{label}</Label>
      <Select
        aria-label={label}
        className='w-full'
        value={value || null}
        onValueChange={onChange}
        options={
          value && !options.some((o) => o.value === value)
            ? [{ label: value, value }, ...options]
            : options
        }
        placeholder={placeholder ?? '—'}
      />
    </Field>
  );
}

function Order({
  label,
  values,
  options,
  onChange,
}: {
  label: string;
  values: string[];
  options: Option[];
  onChange: (v: string[]) => void;
}) {
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  return (
    <div className='mo-form-sect'>
      <Pick
        label={label}
        options={options.filter((o) => !values.includes(o.value))}
        placeholder={t(`${ns}.add`)}
        onChange={(v) => onChange([...values, v])}
      />
      <div className='flex flex-wrap gap-2'>
        {values.map((v, i) => (
          <span
            key={v}
            className='inline-flex items-center gap-1 break-all rounded-md bg-[var(--lazu-surface-selected)] pl-2'
          >
            {i + 1} · {options.find((o) => o.value === v)?.label ?? v}
            <IconButton
              size='sm'
              variant='ghost'
              aria-label={t(`${ns}.remove`) + ' ' + v}
              onClick={() => onChange(values.filter((item) => item !== v))}
            >
              <X />
            </IconButton>
          </span>
        ))}
      </div>
    </div>
  );
}

function modeLabel(t: TFunction, mode: string) {
  return mode === 'active'
    ? t(`${ns}.active`)
    : mode === 'shadow'
      ? t(`${ns}.shadow`)
      : t(`${ns}.off`);
}
function rolloutLabel(t: TFunction, b: Binding) {
  if (b.mode !== 'active') return '';
  const values = { percent: b.percent };
  return b.session_rollout
    ? t(`${ns}.sessionPercent`, values)
    : t(`${ns}.projectPercent`, values);
}
const optionsOf = (list: string[]) =>
  list.map((value) => ({ value, label: value }));
const timeOf = (seconds: number) => new Date(seconds * 1000).toLocaleString();

// Bindings are identified by lane + model. Changing a name shows both
// removal and addition, so a disappearing binding is never hidden.
function changes(
  before: Config,
  after: Config,
  t: TFunction,
  names: (ids: string[]) => string,
) {
  const labels: Record<string, string> = {
    channels: t(`${ns}.channels`),
    max_in_flight: t(`${ns}.maxFlight`),
    max_rpm: t(`${ns}.maxRPM`),
    rolling_rpm: t(`${ns}.rollingRPM`),
    max_rps: t(`${ns}.maxRPS`),
    burst: t(`${ns}.burst`),
    capacity_percent: t(`${ns}.scale`),
    queue_factor: t(`${ns}.queueFactor`),
    per_key: t(`${ns}.perKey`),
    per_project: t(`${ns}.perProject`),
    recovery_seconds: t(`${ns}.recovery`),
    require_fresh: t(`${ns}.fresh`),
    adaptive: t(`${ns}.adaptive`),
    drain: t(`${ns}.drain`),
    freeze_recovery: t(`${ns}.freeze`),
    preferred: t(`${ns}.preferred`),
    backups: t(`${ns}.backups`),
    soft_concurrency: t(`${ns}.softFlight`),
    soft_rpm: t(`${ns}.softRPM`),
    retry_percent: t(`${ns}.retry`),
    allow_tools: t(`${ns}.toolGate`),
    allow_vision: t(`${ns}.imageGate`),
    max_input_tokens: t(`${ns}.inputLimit`),
    wait_ms: t(`${ns}.wait`),
    lane: t(`${ns}.lane`),
    mode: t(`${ns}.mode`),
    model: t(`${ns}.model`),
    policy: t(`${ns}.policy`),
    percent: t(`${ns}.rollout`),
    session_rollout: t(`${ns}.sessionRollout`),
  };
  const format = (field: string, value: unknown) => {
    if (typeof value === 'boolean')
      return value ? t(`${ns}.active`) : t(`${ns}.off`);
    if (field === 'mode' && typeof value === 'string')
      return modeLabel(t, value);
    if (Array.isArray(value) && ['channels', 'backups'].includes(field))
      return names(value);
    return String(value ?? '—');
  };
  const lines: string[] = [];
  for (const key of ['pools', 'policies', 'bindings'] as const) {
    const title =
      key === 'pools'
        ? t(`${ns}.pools`)
        : key === 'policies'
          ? t(`${ns}.policies`)
          : t(`${ns}.bindings`);
    const byID = (c: Config) =>
      new Map(
        c[key].map(
          (row) =>
            [
              'name' in row ? row.name : row.lane + ' · ' + row.model,
              row,
            ] as const,
        ),
      );
    const a = byID(before),
      b = byID(after);
    for (const name of new Set([...a.keys(), ...b.keys()])) {
      const old = a.get(name),
        next = b.get(name);
      if (JSON.stringify(old) === JSON.stringify(next)) continue;
      const prefix = [
        title,
        name,
        !old
          ? t(`${ns}.added`)
          : !next
            ? t(`${ns}.removed`)
            : t(`${ns}.modified`),
      ].join(' · ');
      const fields = new Set([
        ...Object.keys(old ?? {}),
        ...Object.keys(next ?? {}),
      ]);
      const detail = Array.from(fields).flatMap((f) => {
        const get = (row: typeof old) =>
          row ? Object.entries(row).find(([key]) => key === f)?.[1] : undefined;
        const from = get(old),
          to = get(next);
        return JSON.stringify(from) === JSON.stringify(to)
          ? []
          : f === 'name'
            ? []
            : [labels[f] + ' ' + format(f, from) + ' → ' + format(f, to)];
      });
      lines.push(prefix + '\n' + detail.join(' · '));
    }
  }
  return lines;
}

function Monitor({
  snapshot,
  laneLabel,
}: {
  snapshot: Snapshot;
  laneLabel: (lane: string) => string;
}) {
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  const { config, runtime } = snapshot;
  if (!config.pools.length && !config.bindings.length)
    return (
      <>
        <p>{t(`${ns}.empty`)}</p>
        <p className='mo-sub'>{t(`${ns}.hint`)}</p>
      </>
    );
  if (!runtime) return <p role='status'>{t(`${ns}.noRuntime`)}</p>;
  return (
    <>
      {config.pools.map((p) => {
        const m = runtime.pools[p.name];
        if (!m)
          return (
            <p key={p.name}>
              {p.name} · {t(`${ns}.noRuntime`)}
            </p>
          );
        const cooling = m.cooldown_until > Date.now() / 1000;
        return (
          <section key={p.name} className='mo-form-sect'>
            <div className='flex flex-wrap items-center gap-2'>
              <strong className='break-all'>{p.name}</strong>
              {m.stale && <Badge variant='warning'>{t(`${ns}.expired`)}</Badge>}
              {m.paused && <Badge variant='warning'>{t(`${ns}.paused`)}</Badge>}
              {m.probing && (
                <Badge variant='warning'>{t(`${ns}.probing`)}</Badge>
              )}
              {cooling && !m.probing && (
                <Badge variant='warning'>
                  {t(`${ns}.cooling`, {
                    time: timeOf(m.cooldown_until),
                  })}
                </Badge>
              )}
              {m.observed_at ? (
                <span className='mo-sub'>
                  {t(`${ns}.dataAt`, {
                    time: timeOf(m.observed_at),
                  })}
                </span>
              ) : null}
            </div>
            <dl className='grid grid-cols-2 gap-3 sm:grid-cols-4'>
              {[
                [t(`${ns}.capacity`), m.in_flight + ' / ' + m.limit],
                [
                  'RPM',
                  m.current_rpm + ' / ' + (m.rpm || (m.paused ? 0 : '—')),
                ],
                [t(`${ns}.queue`), m.queued],
                [t(`${ns}.rejects`), m.rejections],
                [t(`${ns}.held`), m.held],
                [t(`${ns}.peak`), m.peak],
                ['RPS', m.rps || (m.paused ? 0 : '—')],
                [
                  t(`${ns}.availableBurst`),
                  m.burst ? m.remaining + ' / ' + m.burst : '—',
                ],
              ].map(([k, v]) => (
                <div key={k}>
                  <dt className='mo-sub'>{k}</dt>
                  <dd className='sp-mono'>{v}</dd>
                </div>
              ))}
            </dl>
            {p.rolling_rpm && (
              <p className='mo-sub'>
                {t(`${ns}.rollingUsage`, {
                  count: m.rolling_rpm,
                  limit: m.rpm || (m.paused ? 0 : '—'),
                })}
              </p>
            )}
            <p className='mo-sub'>
              {m.pool ? t(`${ns}.accounts`, { ...m.pool }) : t(`${ns}.legacy`)}
            </p>
            {m.pool?.mixed_windows && (
              <p className='mo-sub'>{t(`${ns}.mixed`)}</p>
            )}
            {[m.pool?.primary, m.pool?.secondary].map((w, index) =>
              w ? (
                <p className='mo-sub' key={index}>
                  {t(`${ns}.windowUsage`, {
                    name:
                      index === 0
                        ? t(`${ns}.primaryWindow`)
                        : t(`${ns}.secondaryWindow`),
                    percent: w.used_percent,
                    n: w.samples,
                  })}
                  {w.reset_at > 0 &&
                    ' · ' + t(`${ns}.resetAt`, { time: timeOf(w.reset_at) })}
                </p>
              ) : null,
            )}
          </section>
        );
      })}
      <p className='mo-form-sect__title'>
        {t(`${ns}.since`, {
          time: timeOf(runtime.since),
        })}
      </p>
      {config.bindings.map((b, i) => {
        const counts = runtime.counts[i] ?? {};
        const count = (...keys: string[]) =>
          keys.map((k) => counts[k] ?? 0).join(' / ');
        const p95 = (key: string) =>
          counts[key]
            ? counts[key] + ' ms'
            : counts.ttft_samples
              ? '> 300 s'
              : '—';
        return (
          <section className='mo-form-sect' key={i}>
            <div className='flex flex-wrap items-center gap-2'>
              <strong className='break-all'>{b.model}</strong>
              <Badge variant='neutral'>{laneLabel(b.lane)}</Badge>
              <span>
                {b.policy} · {modeLabel(t, b.mode)} {rolloutLabel(t, b)}
              </span>
            </div>
            {!Object.keys(counts).length ? (
              <span className='mo-sub'>{t(`${ns}.noData`)}</span>
            ) : (
              <dl className='grid grid-cols-2 gap-3 sm:grid-cols-3'>
                {[
                  [
                    t(`${ns}.prediction`),
                    count('shadow_preferred', 'shadow_overflow', 'shadow_busy'),
                  ],
                  [t(`${ns}.sent`), count('preferred', 'overflow', 'replay')],
                  [t(`${ns}.outcome`), count('ok', 'failed')],
                  [
                    t(`${ns}.waitResult`),
                    count('queued_ok', 'timeout', 'canceled'),
                  ],
                  [t(`${ns}.full`), count('queue_full', 'interrupted')],
                  [t(`${ns}.endTime`), p95('end_p95_ms')],
                  [t(`${ns}.sendTime`), p95('attempt_p95_ms')],
                  [
                    t(`${ns}.p95`),
                    counts.p95_upper_ms ? counts.p95_upper_ms + ' ms' : '—',
                  ],
                ].map(([k, v]) => (
                  <div key={k}>
                    <dt className='mo-sub'>{k}</dt>
                    <dd className='sp-mono'>{v}</dd>
                  </div>
                ))}
              </dl>
            )}
          </section>
        );
      })}
    </>
  );
}

export default function DispatchDialog({
  model,
  onClose,
}: {
  model: string;
  onClose: () => void;
}) {
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  const [tab, setTab] = useState<Tab>(model ? 'bindings' : 'monitor');
  const [edit, setEdit] = useState<Config | null>(null);
  const [review, setReview] = useState<Preview[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [index, setIndex] = useState(-1);
  const sourceQuery = useModelOpsSourcesQuery();
  const lanes = useChannelLanesQuery().data ?? [];
  const laneNames = laneNamesOf(lanes);
  const laneLabel = (s: string) => laneTitle(s, laneNames, t);
  const query = useQuery({
    queryKey: queryKeys.console.table('dispatch', {}),
    queryFn: async () => {
      const value = unwrap<Snapshot>(
        await API.get(endpoint, { skipErrorHandler: true }),
      );
      return { ...value, config: clean(value.config) };
    },
    retry: false,
    refetchOnWindowFocus: false,
    gcTime: 0,
  });
  const snapshot = query.data;
  const sources = sourceQuery.data?.items ?? [];
  const current = snapshot?.config ?? {
    revision: 0,
    pools: [],
    policies: [],
    bindings: [],
  };
  const cfg = edit ?? current;
  const stale = Boolean(edit && current.revision !== edit.revision);
  const draft = { ...cfg, revision: cfg.revision + 1 };
  const groups = Array.from(
    new Set(
      sources
        .map((s) => s.quota_runtime?.shared_limit_group || '')
        .filter(Boolean),
    ),
  );
  const channelOptions = sources.map((s) => ({
    value: s.id,
    label: s.name + ' · ' + laneLabel(s.lane),
  }));
  const names = (ids: string[]) =>
    ids
      .map((id) => channelOptions.find((s) => s.value === id)?.label ?? id)
      .join(' + ');
  const entries = tab === 'monitor' ? [] : cfg[tab];
  const focused =
    tab === 'bindings' && model
      ? entries.findIndex((row) => 'model' in row && row.model === model)
      : -1;
  const selected =
    index === -1
      ? Math.max(0, focused)
      : Math.min(index, Math.max(0, entries.length - 1));
  const pool = cfg.pools[selected],
    policy = cfg.policies[selected],
    binding = cfg.bindings[selected];
  const updatePool = (v: Partial<Pool>) =>
    setEdit({
      ...cfg,
      pools: cfg.pools.map((p, i) => (i === selected ? { ...p, ...v } : p)),
    });
  const updatePolicy = (v: Partial<Policy>) =>
    setEdit({
      ...cfg,
      policies: cfg.policies.map((p, i) =>
        i === selected ? { ...p, ...v } : p,
      ),
    });
  const updateBinding = (v: Partial<Binding>) =>
    setEdit({
      ...cfg,
      bindings: cfg.bindings.map((b, i) =>
        i === selected ? { ...b, ...v } : b,
      ),
    });
  const remove = () => {
    if (tab === 'monitor') return;
    setEdit({ ...cfg, [tab]: entries.filter((_, i) => i !== selected) });
    setIndex(Math.max(0, selected - 1));
  };
  const add = () => {
    setIndex(entries.length);
    if (tab === 'pools') {
      const name =
        groups.find((g) => !cfg.pools.some((p) => p.name === g)) ?? '';
      setEdit({
        ...cfg,
        pools: [
          ...cfg.pools,
          { name, channels: [], require_fresh: true, adaptive: true },
        ],
      });
    }
    if (tab === 'policies')
      setEdit({
        ...cfg,
        policies: [
          ...cfg.policies,
          {
            name: '',
            preferred: cfg.pools.length ? [cfg.pools[0].name] : [],
            soft_concurrency: 90,
            soft_rpm: 95,
            wait_ms: 2000,
          },
        ],
      });
    if (tab === 'bindings')
      setEdit({
        ...cfg,
        bindings: [
          ...cfg.bindings,
          {
            lane: 'stable',
            model,
            policy: cfg.policies[0]?.name ?? '',
            mode: 'shadow',
          },
        ],
      });
  };
  const submit = async () => {
    setBusy(true);
    setError('');
    try {
      const options = { skipErrorHandler: true };
      if (!review) {
        setReview(
          unwrap<Preview[]>(
            await API.post('/api/model_ops/dispatch/preview', draft, options),
          ),
        );
        return;
      }
      unwrap(await API.put(endpoint, draft, options));
      notify.success(t(`${ns}.published`));
      onClose();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  const blocked = review?.some(
    (route, i) =>
      cfg.bindings[i].mode === 'active' &&
      !route.preferred.length &&
      !route.backups.length,
  );
  const tabs: [Tab, string][] = [
    ['monitor', t(`${ns}.monitor`)],
    ['pools', t(`${ns}.pools`)],
    ['policies', t(`${ns}.policies`)],
    ['bindings', t(`${ns}.bindings`)],
  ];

  const body = !snapshot ? (
    query.isError ? (
      <div role='alert'>
        {t(`${ns}.loadError`)}{' '}
        <Button variant='secondary' onClick={() => query.refetch()}>
          {t(`${ns}.refresh`)}
        </Button>
      </div>
    ) : (
      <PendingBlock height={132} />
    )
  ) : (
    <div className='mo-form break-words'>
      {review ? (
        <>
          <p className='mo-form-sect__title'>
            {t(`${ns}.preview`)} ·{' '}
            {t(`${ns}.version`, {
              revision: current.revision,
            })}{' '}
            → {draft.revision}
          </p>
          {changes(current, cfg, t, names).map((line, i) => (
            <div key={i} className='whitespace-pre-line break-all'>
              {line}
            </div>
          ))}
          <p className='mo-sub'>{t(`${ns}.reviewHint`)}</p>
          {review.map((r, i) => {
            const b = cfg.bindings[i];
            return (
              <div key={i} className='mo-form-sect'>
                <strong>
                  {b.model} · {laneLabel(b.lane)} · {b.policy} ·{' '}
                  {modeLabel(t, b.mode)} {rolloutLabel(t, b)}
                </strong>
                {b.mode === 'off' ? (
                  <p>{t(`${ns}.disabled`)}</p>
                ) : (
                  <>
                    <p>
                      {r.preferred.length ? (
                        <>
                          {names(r.preferred)} →{' '}
                          {names(r.backups) || t(`${ns}.single`)}
                        </>
                      ) : (
                        names(r.backups) || '—'
                      )}
                    </p>
                    {r.inactive.map((id) => {
                      const reason = r.reasons?.[id];
                      const text =
                        reason === 'disabled'
                          ? t(`${ns}.disabledSource`)
                          : reason === 'unavailable'
                            ? t(`${ns}.noRoute`)
                            : reason === 'incompatible'
                              ? t(`${ns}.incompatible`)
                              : t(`${ns}.inactive`);
                      return (
                        <p className='mo-sub' key={id}>
                          {text} · {names([id])}
                        </p>
                      );
                    })}
                    {!r.preferred.length && !r.backups.length && (
                      <Badge variant='warning'>{t(`${ns}.none`)}</Badge>
                    )}
                  </>
                )}
              </div>
            );
          })}
          <p className='mo-notice mo-notice--warn'>{t(`${ns}.impact`)}</p>
        </>
      ) : (
        <>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div
              className='mo-seg flex-wrap'
              role='group'
              aria-label={t(`${ns}.title`)}
            >
              {tabs.map(([key, label]) => (
                <button
                  type='button'
                  key={key}
                  aria-pressed={key === tab}
                  className={'mo-seg__item' + (tab === key ? ' is-on' : '')}
                  onClick={() => {
                    setTab(key);
                    setIndex(-1);
                    setError('');
                  }}
                >
                  {label}
                </button>
              ))}
            </div>
            {tab === 'monitor' ? (
              <Button
                size='sm'
                variant='secondary'
                loading={query.isFetching}
                onClick={() => query.refetch()}
              >
                {t(`${ns}.refresh`)}
              </Button>
            ) : null}
          </div>
          {tab === 'monitor' ? (
            <Monitor snapshot={snapshot} laneLabel={laneLabel} />
          ) : (
            <>
              <div className='flex flex-wrap items-center gap-2'>
                {entries.length > 0 && (
                  <Select
                    className='min-w-0 flex-1'
                    aria-label={t(`${ns}.select`)}
                    options={entries.map((row, i) => ({
                      value: String(i),
                      label:
                        i +
                        1 +
                        ' · ' +
                        ('name' in row
                          ? row.name
                          : row.model + ' · ' + laneLabel(row.lane)),
                    }))}
                    value={String(selected)}
                    onValueChange={(value) => setIndex(Number(value))}
                  />
                )}
                <Button
                  variant='secondary'
                  size='sm'
                  onClick={add}
                  disabled={
                    (tab === 'pools' &&
                      !groups.some(
                        (g) => !cfg.pools.some((p) => p.name === g),
                      )) ||
                    (tab === 'bindings' && !cfg.policies.length)
                  }
                >
                  <Plus />
                  {tab === 'pools'
                    ? t(`${ns}.newPool`)
                    : tab === 'policies'
                      ? t(`${ns}.newPolicy`)
                      : model
                        ? t(`${ns}.addHere`, { model })
                        : t(`${ns}.newBinding`)}
                </Button>
                {entries.length > 0 && (
                  <Button variant='ghost-danger' size='sm' onClick={remove}>
                    {t(`${ns}.remove`)}
                  </Button>
                )}
              </div>
              {!entries.length && (
                <p className='mo-sub'>
                  {tab === 'pools' && !groups.length
                    ? t(`${ns}.noGroups`)
                    : t(`${ns}.hint`)}
                </p>
              )}
              {tab === 'pools' && pool && (
                <>
                  <div className='mo-form__grid'>
                    <Pick
                      label={t(`${ns}.pool`)}
                      value={pool.name}
                      onChange={(name) => updatePool({ name, channels: [] })}
                      options={optionsOf(
                        groups.filter(
                          (g) =>
                            g === pool.name ||
                            !cfg.pools.some((p) => p.name === g),
                        ),
                      )}
                    />
                    <Order
                      label={t(`${ns}.channels`)}
                      values={pool.channels}
                      options={channelOptions.filter(
                        (_, i) =>
                          sources[i].quota_runtime?.shared_limit_group ===
                          pool.name,
                      )}
                      onChange={(channels) => updatePool({ channels })}
                    />
                  </div>
                  <p className='mo-sub'>{t(`${ns}.poolHint`)}</p>
                  <div className='mo-form__grid mo-form__grid--3'>
                    <NumberField
                      label={t(`${ns}.maxFlight`)}
                      value={pool.max_in_flight}
                      onChange={(max_in_flight) =>
                        updatePool({ max_in_flight })
                      }
                    />
                    <NumberField
                      label={t(`${ns}.maxRPM`)}
                      value={pool.max_rpm}
                      onChange={(max_rpm) => updatePool({ max_rpm })}
                    />
                    <NumberField
                      label={t(`${ns}.maxRPS`)}
                      value={pool.max_rps}
                      onChange={(max_rps) => updatePool({ max_rps })}
                    />
                    <NumberField
                      label={t(`${ns}.burst`)}
                      value={pool.burst}
                      onChange={(burst) => updatePool({ burst })}
                    />
                    <NumberField
                      label={t(`${ns}.scale`)}
                      placeholder={100}
                      max={100}
                      value={pool.capacity_percent}
                      onChange={(capacity_percent) =>
                        updatePool({ capacity_percent })
                      }
                    />
                    <NumberField
                      label={t(`${ns}.recovery`)}
                      placeholder={30}
                      max={3600}
                      value={pool.recovery_seconds}
                      onChange={(recovery_seconds) =>
                        updatePool({ recovery_seconds })
                      }
                    />
                    <NumberField
                      label={t(`${ns}.queueFactor`)}
                      placeholder={2}
                      max={8}
                      value={pool.queue_factor}
                      onChange={(queue_factor) => updatePool({ queue_factor })}
                    />
                    <NumberField
                      label={t(`${ns}.perKey`)}
                      placeholder={5}
                      max={128}
                      value={pool.per_key}
                      onChange={(per_key) => updatePool({ per_key })}
                    />
                    <NumberField
                      label={t(`${ns}.perProject`)}
                      placeholder={10}
                      max={128}
                      value={pool.per_project}
                      onChange={(per_project) => updatePool({ per_project })}
                    />
                  </div>
                  <div className='mo-form__switches'>
                    <Switch
                      checked={!!pool.require_fresh}
                      onChange={(require_fresh) =>
                        updatePool({ require_fresh })
                      }
                    >
                      {t(`${ns}.fresh`)}
                    </Switch>
                    <Switch
                      checked={!!pool.rolling_rpm}
                      onChange={(rolling_rpm) => updatePool({ rolling_rpm })}
                    >
                      {t(`${ns}.rollingRPM`)}
                    </Switch>
                    <Switch
                      checked={!!pool.adaptive}
                      onChange={(adaptive) => updatePool({ adaptive })}
                    >
                      {t(`${ns}.adaptive`)}
                    </Switch>
                    <Switch
                      checked={!!pool.freeze_recovery}
                      onChange={(freeze_recovery) =>
                        updatePool({ freeze_recovery })
                      }
                    >
                      {t(`${ns}.freeze`)}
                    </Switch>
                    <Switch
                      checked={!!pool.drain}
                      onChange={(drain) => updatePool({ drain })}
                    >
                      {t(`${ns}.drain`)}
                    </Switch>
                  </div>
                </>
              )}
              {tab === 'policies' && policy && (
                <>
                  <Field>
                    <Label>{t(`${ns}.policy`)}</Label>
                    <Input
                      aria-label={t(`${ns}.policy`)}
                      value={policy.name}
                      onChange={(e) => updatePolicy({ name: e.target.value })}
                    />
                  </Field>
                  <div className='mo-form__grid'>
                    <Order
                      label={t(`${ns}.preferred`)}
                      values={policy.preferred ?? []}
                      options={optionsOf(cfg.pools.map((p) => p.name))}
                      onChange={(preferred) => updatePolicy({ preferred })}
                    />
                    <Order
                      label={t(`${ns}.backups`)}
                      values={policy.backups ?? []}
                      options={channelOptions.filter(
                        (s) =>
                          !cfg.pools.some((p) => p.channels.includes(s.value)),
                      )}
                      onChange={(backups) => updatePolicy({ backups })}
                    />
                    <NumberField
                      label={t(`${ns}.softFlight`)}
                      placeholder={100}
                      max={100}
                      value={policy.soft_concurrency}
                      onChange={(soft_concurrency) =>
                        updatePolicy({ soft_concurrency })
                      }
                    />
                    <NumberField
                      label={t(`${ns}.softRPM`)}
                      placeholder={100}
                      max={100}
                      value={policy.soft_rpm}
                      onChange={(soft_rpm) => updatePolicy({ soft_rpm })}
                    />
                    <NumberField
                      label={t(`${ns}.wait`)}
                      max={10000}
                      value={policy.wait_ms}
                      onChange={(wait_ms) => updatePolicy({ wait_ms })}
                    />
                    <NumberField
                      label={t(`${ns}.retry`)}
                      max={100}
                      value={policy.retry_percent}
                      onChange={(retry_percent) =>
                        updatePolicy({ retry_percent })
                      }
                    />
                  </div>
                  <div className='mo-form__grid'>
                    <NumberField
                      label={t(`${ns}.inputLimit`)}
                      placeholder={32768}
                      max={10000000}
                      value={policy.max_input_tokens}
                      onChange={(max_input_tokens) =>
                        updatePolicy({ max_input_tokens })
                      }
                    />
                    <div className='mo-form-sect'>
                      <Switch
                        checked={!!policy.allow_tools}
                        onChange={(allow_tools) =>
                          updatePolicy({ allow_tools })
                        }
                      >
                        {t(`${ns}.toolGate`)}
                      </Switch>
                      <Switch
                        checked={!!policy.allow_vision}
                        onChange={(allow_vision) =>
                          updatePolicy({ allow_vision })
                        }
                      >
                        {t(`${ns}.imageGate`)}
                      </Switch>
                    </div>
                  </div>
                  <p className='mo-sub'>{t(`${ns}.scopeHint`)}</p>
                  <p className='mo-sub'>{t(`${ns}.policyHint`)}</p>
                </>
              )}
              {tab === 'bindings' && binding && (
                <>
                  <div className='mo-form__grid'>
                    <Field>
                      <Label>{t(`${ns}.model`)}</Label>
                      <Input
                        aria-label={t(`${ns}.model`)}
                        value={binding.model}
                        onChange={(e) =>
                          updateBinding({ model: e.target.value })
                        }
                      />
                    </Field>
                    <Pick
                      label={t(`${ns}.lane`)}
                      value={binding.lane}
                      options={lanes.map((l) => ({
                        value: l.slug,
                        label: laneLabel(l.slug),
                      }))}
                      onChange={(lane) => updateBinding({ lane })}
                    />
                    <Pick
                      label={t(`${ns}.policy`)}
                      value={binding.policy}
                      options={optionsOf(cfg.policies.map((p) => p.name))}
                      onChange={(policy) => updateBinding({ policy })}
                    />
                    <Pick
                      label={t(`${ns}.mode`)}
                      value={binding.mode}
                      options={['off', 'shadow', 'active'].map((value) => ({
                        label: modeLabel(t, value),
                        value,
                      }))}
                      onChange={(mode) =>
                        updateBinding({
                          mode,
                          percent: mode === 'active' ? 1 : undefined,
                        })
                      }
                    />
                    {binding.mode === 'active' && (
                      <NumberField
                        label={t(`${ns}.rollout`)}
                        max={100}
                        value={binding.percent}
                        onChange={(percent) => updateBinding({ percent })}
                      />
                    )}
                  </div>
                  <Switch
                    checked={!!binding.session_rollout}
                    onChange={(session_rollout) =>
                      updateBinding({ session_rollout })
                    }
                  >
                    {t(`${ns}.sessionRollout`)}
                  </Switch>
                  <p className='mo-sub'>{t(`${ns}.bindingHint`)}</p>
                </>
              )}
            </>
          )}
        </>
      )}
      {(error || stale) && (
        <p className='mo-notice mo-notice--warn' role='alert'>
          {stale ? t(`${ns}.stale`) : error}
        </p>
      )}
    </div>
  );
  return (
    <Modal
      sheet='full'
      open
      busy={busy}
      className='lazu-modal-content--wide'
      title={
        t(`${ns}.title`) +
        ' · ' +
        t(`${ns}.version`, {
          revision: current.revision,
        })
      }
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      body={
        <fieldset disabled={busy} className='min-w-0'>
          {body}
        </fieldset>
      }
      footer={
        <>
          <Button
            size='sm'
            variant='secondary'
            disabled={busy}
            onClick={() => {
              if (review) {
                setReview(null);
                setError('');
              } else onClose();
            }}
          >
            {review ? t(`${ns}.back`) : t(`${ns}.close`)}
          </Button>
          {!review && snapshot?.previous && !edit && (
            <Button
              variant='ghost'
              size='sm'
              onClick={() => {
                if (snapshot.previous) {
                  setEdit({
                    ...clean(snapshot.previous),
                    revision: current.revision,
                  });
                  setTab('bindings');
                  setIndex(-1);
                }
              }}
            >
              {t(`${ns}.rollback`, {
                revision: snapshot.previous.revision,
              })}
            </Button>
          )}
          <span className='sp-grow' />
          <Button
            size='sm'
            variant='primary'
            disabled={!edit || stale || blocked || busy}
            loading={busy}
            onClick={submit}
          >
            {review
              ? t(`${ns}.publish`, {
                  revision: draft.revision,
                })
              : t(`${ns}.preview`)}
          </Button>
        </>
      }
    />
  );
}
