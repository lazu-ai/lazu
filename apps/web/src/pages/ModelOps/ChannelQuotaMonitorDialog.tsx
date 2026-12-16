import { useQuery } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  formatShortTokens,
  pacingStateLabel,
  pacingStateTone,
  type QuotaMonitorRange,
  type QuotaMonitorReport,
} from './quotaPacing';
import { Button } from '../../components/ui/button';
import { IconButton } from '../../components/ui/icon-button';
import { ModalFrame, ModalTitle } from '../../components/ui/modal';
import { PendingBlock } from '../../components/ui/pending';
import { API } from '../../helpers/api';
import { unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';
import type { ModelOpsSource } from '../../hooks/models/useModelOpsQuery';
import './quota-pacing.css';

const ns = 'page.console.modelOps.supply.quota';

type Props = {
  source: ModelOpsSource | null;
  onClose: () => void;
  sources?: ModelOpsSource[];
  onEdit?: (source: ModelOpsSource) => void;
  onLocate?: (source: ModelOpsSource) => void;
};

const formatEventTime = (ts: number): string => {
  if (!ts) return '—';
  const d = new Date(ts * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
};

export function ChannelQuotaMonitorDialog({
  source,
  onClose,
  sources,
  onEdit,
  onLocate,
}: Props) {
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  const [range, setRange] = useState<QuotaMonitorRange>('24h');

  const query = useQuery({
    enabled: Boolean(source?.id),
    queryKey: [
      ...queryKeys.console.detail('model-ops-quota-monitor', source?.id || ''),
      range,
    ],
    queryFn: async () => {
      const response = await API.get(
        `/api/model_ops/sources/${encodeURIComponent(String(source?.id))}/quota_monitor?range=${range}`,
      );
      return unwrap<QuotaMonitorReport>(response);
    },
    refetchInterval: 15_000,
  });

  if (!source) return null;

  const data = query.data;
  const rt = data?.runtime ?? source.quota_runtime;
  const state = rt?.pacing_state || 'normal';
  const tone = pacingStateTone(state);
  const stateText = pacingStateLabel(state, t);
  const pctText =
    rt?.used_percent != null ? `${Math.round(rt.used_percent)}%` : '—';
  const unlimited = t(`${ns}.unlimited`, { defaultValue: '不限' });

  const buckets = data?.buckets ?? [];
  const maxTotal = Math.max(
    1,
    ...buckets.map((b) => (b.hits || 0) + (b.fallbacks || 0)),
  );

  const reasonLabel = (key: string) => {
    switch (key) {
      case 'rpm':
        return t(`${ns}.reason.rpm`, { defaultValue: 'RPM 达限' });
      case 'concurrency':
        return t(`${ns}.reason.concurrency`, { defaultValue: '并发达限' });
      case 'tpm':
        return t(`${ns}.reason.tpm`, { defaultValue: 'TPM 达限' });
      case 'quota_pacing':
        return t(`${ns}.reason.quotaPacing`, {
          defaultValue: '配额调速（降速/低速）',
        });
      case 'upstream_429':
        return t(`${ns}.reason.upstream429`, {
          defaultValue: '上游 429 冷却',
        });
      default:
        return key;
    }
  };

  const ranges: Array<[QuotaMonitorRange, string]> = [
    ['1h', t(`${ns}.range.1h`, { defaultValue: '近 1 小时' })],
    ['24h', t(`${ns}.range.24h`, { defaultValue: '近 24 小时' })],
    ['7d', t(`${ns}.range.7d`, { defaultValue: '近 7 天' })],
  ];

  const laneLabel = (lane: string) =>
    lane === 'agent'
      ? t('page.console.modelOps.supply.lane.agentShort', {
          defaultValue: 'Agent',
        })
      : lane !== 'stable'
        ? lane
        : t('page.console.modelOps.supply.lane.stable', {
            defaultValue: '稳定',
          });

  return (
    <ModalFrame
      className='lazu-modal-content--stack lazu-modal-content--xwide qp-mon-dialog'
      hideClose
      open
      sheet='full'
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <div className='qp-mon-head'>
        <div className='qp-mon-head__l'>
          <ModalTitle style={{ fontSize: 15, fontWeight: 600, margin: 0 }}>
            {t(`${ns}.monitorTitle`, {
              defaultValue: '限额与用量 · {{name}}',
              name: source.name + ' #' + source.internal_id,
            })}
          </ModalTitle>
          {rt?.shared_limit_group ? (
            <span className='sp-chip qp-mono'>{rt.shared_limit_group}</span>
          ) : null}
          {rt?.pacing_enabled ? (
            <span className='qp-badge'>
              <span className={`qp-dot qp-dot--${tone}`} />
              {stateText} {pctText}
            </span>
          ) : null}
          {rt?.status_stale ? (
            <span className='qp-badge' title={rt.status_error || undefined}>
              <span className='qp-dot qp-dot--bad' />
              {t(`${ns}.statusStale`, { defaultValue: '状态源失联' })}
            </span>
          ) : null}
          {rt?.cooldown_until && rt.cooldown_until * 1000 > Date.now() ? (
            <span className='qp-badge'>
              <span className='qp-dot qp-dot--warn' />
              {t(`${ns}.cooldownActive`, { defaultValue: '429 冷却中' })}
            </span>
          ) : null}
        </div>
        <div className='qp-mon-head__r'>
          <div className='qp-seg' role='tablist'>
            {ranges.map(([key, label]) => (
              <button
                key={key}
                aria-selected={range === key}
                className={`qp-seg__btn${range === key ? ' is-active' : ''}`}
                role='tab'
                type='button'
                onClick={() => setRange(key)}
              >
                {label}
              </button>
            ))}
          </div>
          <IconButton
            aria-label={t('common.close', { defaultValue: '关闭' })}
            size='sm'
            variant='secondary'
            onClick={onClose}
          >
            <X size={16} />
          </IconButton>
        </div>
      </div>

      <div className='qp-mon-body'>
        {onEdit && (
          <div className='sp-flex'>
            {rt?.shared_limit_group &&
              sources
                ?.filter(
                  (s) =>
                    s.id !== source.id &&
                    s.quota_runtime?.shared_limit_group ===
                      rt.shared_limit_group,
                )
                .map((s) => (
                  <Button
                    key={s.id}
                    variant='link'
                    size='sm'
                    onClick={() => onLocate?.(s)}
                  >
                    #{s.internal_id} {s.name}
                  </Button>
                ))}
            <span className='sp-grow' />
            <Button
              size='sm'
              variant='secondary'
              onClick={() => onEdit(source)}
            >
              {t('page.console.modelOps.supply.inventory.editLimits')}
            </Button>
          </div>
        )}
        {query.isError && (
          <Button variant='secondary' onClick={() => void query.refetch()}>
            {t('common.retry')}
          </Button>
        )}
        {query.isError && !data ? null : query.isPending && !data ? (
          <PendingBlock height={240} />
        ) : (
          <>
            <div className='qp-mon-kpis'>
              <div className='qp-mon-kpi'>
                <span className='qp-kpi-card__label'>
                  {t(`${ns}.kpi.conc`, { defaultValue: '并发（实时 / 上限）' })}
                </span>
                <span className='qp-kpi-card__val qp-mono'>
                  {rt?.in_flight ?? 0} /{' '}
                  {rt?.effective_max_in_flight
                    ? rt.effective_max_in_flight
                    : unlimited}
                </span>
                <span className='qp-kpi-card__sub qp-mono'>
                  {t(`${ns}.kpi.concSub`, {
                    defaultValue: '峰值 {{peak}} · P95 {{p95}}',
                    p95: data?.p95_in_flight ?? 0,
                    peak: data?.peak_in_flight ?? 0,
                  })}
                </span>
              </div>

              <div className='qp-mon-kpi'>
                <span className='qp-kpi-card__label'>
                  {t(`${ns}.kpi.rpm`, { defaultValue: 'RPM（实时 / 上限）' })}
                </span>
                <span className='qp-kpi-card__val qp-mono'>
                  {rt?.current_rpm ?? 0} /{' '}
                  {rt?.effective_max_rpm ? rt.effective_max_rpm : unlimited}
                </span>
                <span className='qp-kpi-card__sub qp-mono'>
                  {t(`${ns}.kpi.rpmSub`, {
                    defaultValue: 'P95 {{p95}} · 峰值 {{peak}}',
                    p95: data?.p95_rpm ?? 0,
                    peak: data?.peak_rpm ?? 0,
                  })}
                </span>
              </div>

              <div className='qp-mon-kpi'>
                <span className='qp-kpi-card__label'>
                  {t(`${ns}.kpi.tpm`, { defaultValue: 'TPM（实时）' })}
                </span>
                <span className='qp-kpi-card__val qp-mono'>
                  {formatShortTokens(rt?.current_tpm ?? 0)}
                </span>
                <span className='qp-kpi-card__sub qp-mono'>
                  {t(`${ns}.kpi.tpmSub`, {
                    defaultValue: 'P95 {{p95}} · 峰值 {{peak}}',
                    p95: formatShortTokens(data?.p95_tpm ?? 0),
                    peak: formatShortTokens(data?.peak_tpm ?? 0),
                  })}
                </span>
              </div>

              <div className='qp-mon-kpi'>
                <span className='qp-kpi-card__label'>
                  {t(`${ns}.kpi.fallback`, { defaultValue: '限流转备用' })}
                </span>
                <span className='qp-kpi-card__val qp-mono'>
                  {data?.fallback_total ?? 0}
                </span>
                <span className='qp-kpi-card__sub qp-mono'>
                  {t(`${ns}.kpi.fallbackSub`, {
                    defaultValue: '占比 {{rate}}%',
                    rate: (data?.fallback_rate_pct ?? 0).toFixed(1),
                  })}
                </span>
              </div>
            </div>

            {data?.tier_metrics && (
              <section className='qp-block'>
                <h3 className='qp-title'>{t(`${ns}.pool.title`)}</h3>
                <span className='qp-muted'>
                  {t(`${ns}.pool.pressure`, {
                    n: (data.window_pressure ?? 0).toFixed(1),
                  })}
                </span>
                {!!data.tier_metrics.tier_compare && (
                  <p className='qp-muted'>
                    {t(`${ns}.pool.compare`, {
                      n: data.tier_metrics.tier_compare,
                      gain: data.tier_metrics.tier_gain ?? 0,
                      loss: data.tier_metrics.tier_loss ?? 0,
                    })}
                  </p>
                )}
                <table className='qp-table'>
                  <thead>
                    <tr>
                      <th>{t(`${ns}.pool.level`)}</th>
                      <th>{t(`${ns}.pool.hits`)}</th>
                      <th>{t(`${ns}.pool.lent`)}</th>
                      <th>{t(`${ns}.pool.denied`)}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {[1, 2, 3, 4].map((rank) => {
                      const count = (k: string) =>
                        data.tier_metrics?.[`tier${rank}_${k}`] ?? 0;
                      return (
                        <tr key={rank}>
                          <td>P{rank - 1}</td>
                          <td>{count('normal') + count('borrow')}</td>
                          <td>{count('borrow')}</td>
                          <td>{count('protected')}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </section>
            )}
            {data?.wait && (
              <div className='qp-mon-kpis'>
                <div className='qp-mon-kpi'>
                  <span className='qp-kpi-card__label'>
                    {t(`${ns}.wait.queued`)}
                  </span>
                  <span className='qp-kpi-card__val qp-mono'>
                    {data.wait.total}
                  </span>
                  <span className='qp-kpi-card__sub qp-mono'>
                    {t(`${ns}.wait.admitted`, { n: data.wait.admitted })}
                  </span>
                </div>
                <div className='qp-mon-kpi'>
                  <span className='qp-kpi-card__label'>
                    {t(`${ns}.wait.rate`)}
                  </span>
                  <span className='qp-kpi-card__val qp-mono'>
                    {data.wait.success_pct.toFixed(1)}%
                  </span>
                  <span className='qp-kpi-card__sub qp-mono'>
                    {t(`${ns}.wait.timeout`, { n: data.wait.timed_out })}
                  </span>
                </div>
                <div className='qp-mon-kpi'>
                  <span className='qp-kpi-card__label'>
                    {t(`${ns}.wait.average`)}
                  </span>
                  <span className='qp-kpi-card__val qp-mono'>
                    {data.wait.average_ms} ms
                  </span>
                  <span className='qp-kpi-card__sub qp-mono'>
                    {t(`${ns}.wait.p95`, { ms: data.wait.p95_ms })}
                  </span>
                </div>
                <div className='qp-mon-kpi'>
                  <span className='qp-kpi-card__label'>
                    {t(`${ns}.wait.full`)}
                  </span>
                  <span className='qp-kpi-card__val qp-mono'>
                    {data.wait.full}
                  </span>
                  <span className='qp-kpi-card__sub qp-mono'>
                    {t(`${ns}.wait.other`, {
                      cancel: data.wait.canceled,
                      reject: data.wait.rejected,
                    })}
                  </span>
                </div>
              </div>
            )}

            <div className='qp-mon-charts'>
              <div className='qp-mon-card'>
                <div className='qp-row-between'>
                  <span className='qp-title'>
                    {t(`${ns}.trendTitle`, {
                      defaultValue: '主用命中 vs 转备用',
                    })}
                  </span>
                  <span className='qp-legend'>
                    <span className='qp-legend__item'>
                      <span className='qp-legend__swatch qp-legend__swatch--hit' />
                      {t(`${ns}.legendHit`, { defaultValue: '主用命中' })}
                    </span>
                    <span className='qp-legend__item'>
                      <span className='qp-legend__swatch qp-legend__swatch--spill' />
                      {t(`${ns}.legendFallback`, {
                        defaultValue: '限流转备用',
                      })}
                    </span>
                  </span>
                </div>
                <div className='qp-bars'>
                  {buckets.map((bucket) => {
                    const hitPx = Math.round((bucket.hits / maxTotal) * 86);
                    const spillPx = Math.round(
                      (bucket.fallbacks / maxTotal) * 86,
                    );
                    return (
                      <div
                        key={bucket.label}
                        className='qp-bar-col'
                        title={`${bucket.label}: ${bucket.hits} / ${bucket.fallbacks}`}
                      >
                        <div className='qp-bar-stack'>
                          {bucket.fallbacks > 0 ? (
                            <div
                              className='qp-bar-spill'
                              style={{ height: `${Math.max(3, spillPx)}px` }}
                            />
                          ) : null}
                          {bucket.hits > 0 ? (
                            <div
                              className='qp-bar-hit'
                              style={{ height: `${Math.max(3, hitPx)}px` }}
                            />
                          ) : null}
                        </div>
                        <span className='qp-bar-label qp-mono'>
                          {bucket.label}
                        </span>
                      </div>
                    );
                  })}
                </div>
              </div>

              <div className='qp-mon-card'>
                <div className='qp-row-between'>
                  <span className='qp-title'>
                    {t(`${ns}.reasonTitle`, { defaultValue: '转备用触发原因' })}
                  </span>
                  <span className='qp-hint qp-mono'>
                    {data?.fallback_total ?? 0}
                  </span>
                </div>
                <div className='qp-reasons'>
                  {(data?.reasons ?? []).map((reason) => (
                    <div key={reason.key} className='qp-reason'>
                      <div className='qp-reason__top'>
                        <span>{reasonLabel(reason.key)}</span>
                        <span className='qp-mono'>
                          {reason.count}{' '}
                          <span className='qp-muted'>
                            ({Math.round(reason.pct)}%)
                          </span>
                        </span>
                      </div>
                      <div className='qp-progress'>
                        <div
                          className={`qp-progress__fill${reason.pct >= 40 ? ' qp-progress__fill--ink' : ''}`}
                          style={{ width: `${Math.min(100, reason.pct)}%` }}
                        />
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            </div>

            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div className='qp-row-between'>
                <span className='qp-title'>
                  {t(`${ns}.recentTitle`, { defaultValue: '最近转备用记录' })}
                </span>
                <span className='qp-hint'>
                  {t(`${ns}.noHealthPenalty`, { defaultValue: '不计入故障率' })}
                </span>
              </div>
              <div className='qp-table-wrap'>
                <table className='qp-table'>
                  <thead>
                    <tr>
                      <th>{t(`${ns}.col.time`, { defaultValue: '时间' })}</th>
                      <th>{t(`${ns}.col.model`, { defaultValue: '模型' })}</th>
                      <th>{t(`${ns}.col.lane`, { defaultValue: '线路' })}</th>
                      <th>
                        {t(`${ns}.col.trigger`, { defaultValue: '触发条件' })}
                      </th>
                      <th>
                        {t(`${ns}.col.target`, { defaultValue: '接管渠道' })}
                      </th>
                      <th style={{ textAlign: 'right' }}>
                        {t(`${ns}.col.switchMs`, { defaultValue: '耗时' })}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {(data?.recent_events ?? []).length ? (
                      (data?.recent_events ?? []).map((ev, idx) => (
                        <tr key={`${ev.timestamp}-${ev.model}-${idx}`}>
                          <td className='qp-mono qp-muted'>
                            {formatEventTime(ev.timestamp)}
                          </td>
                          <td className='qp-mono'>{ev.model}</td>
                          <td>
                            <span className='sp-chip'>
                              {laneLabel(ev.lane)}
                            </span>
                          </td>
                          <td>{reasonLabel(ev.trigger)}</td>
                          <td>{ev.target_channel_name || '—'}</td>
                          <td
                            className='qp-mono'
                            style={{ textAlign: 'right' }}
                          >
                            {ev.switch_ms}ms
                          </td>
                        </tr>
                      ))
                    ) : (
                      <tr>
                        <td
                          className='qp-muted'
                          colSpan={6}
                          style={{ textAlign: 'center', padding: '18px 12px' }}
                        >
                          {t(`${ns}.emptyEvents`, {
                            defaultValue: '当前时间窗内暂无限流转备用记录',
                          })}
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          </>
        )}
      </div>
    </ModalFrame>
  );
}
