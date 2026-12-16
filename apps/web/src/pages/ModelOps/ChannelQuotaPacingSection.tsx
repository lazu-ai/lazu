import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  pacingStateForPercent,
  pacingStateLabel,
  pacingStateTone,
  type PoolPolicy,
  type QuotaPacingConfig,
  type QuotaPacingSource,
  type QuotaStatusTestResult,
} from './quotaPacing';
import { Button } from '../../components/ui/button';
import { Checkbox } from '../../components/ui/checkbox';
import { Input } from '../../components/ui/input';
import { Switch } from '../../components/ui/switch';
import { API } from '../../helpers/api';
import { unwrap } from '../../lib/api-error';
import './quota-pacing.css';

const ns = 'page.console.modelOps.supply.quota';

export type ChannelLimitDraft = {
  shared_limit_group: string;
  max_in_flight: string;
  max_rpm: string;
};

type Props = {
  channelId?: string | null;
  disabled?: boolean;
  limits: ChannelLimitDraft;
  onLimitsChange: (next: ChannelLimitDraft) => void;
  pacing: QuotaPacingConfig;
  onPacingChange: (next: QuotaPacingConfig) => void;
};

const toPositiveInt = (raw: string): number => {
  const n = Number(raw.trim());
  return Number.isFinite(n) && n > 0 ? Math.round(n) : 0;
};

export function ChannelQuotaPacingSection({
  channelId = null,
  disabled = false,
  limits,
  onLimitsChange,
  pacing,
  onPacingChange,
}: Props) {
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  const [simPct, setSimPct] = useState(19);
  const [testingStatus, setTestingStatus] = useState(false);
  const [testResult, setTestResult] = useState<QuotaStatusTestResult | null>(
    null,
  );

  const patchPacing = (patch: Partial<QuotaPacingConfig>) => {
    if ('status_url' in patch || 'status_token' in patch || 'source' in patch) {
      setTestResult(null);
    }
    onPacingChange({ ...pacing, ...patch });
  };

  const pool: PoolPolicy = pacing.pool ?? {
    enabled: false,
    borrow: true,
    tiers: [100, 87.5, 75, 50].map((flight, i) => ({
      flight,
      rpm: [100, 85, 65, 40][i],
      models: [] as string[],
    })),
  };
  const trial = pool.trial;
  const prior = pool.previous;
  const stageLabel = (n: number) => (n ? n + '%' : t(`${ns}.pool.shadow`));
  const runStatusTest = async () => {
    const url = pacing.status_url.trim();
    if (!url || testingStatus) return;
    setTestingStatus(true);
    setTestResult(null);
    try {
      const response = await API.post(
        '/api/model_ops/sources/test_quota_status',
        {
          channel_id: channelId || undefined,
          paced_threshold_pct: pacing.paced_threshold_pct,
          paused_threshold_pct: pacing.paused_threshold_pct,
          recovery_buffer_pct: pacing.recovery_buffer_pct,
          status_token: pacing.status_token.trim() || undefined,
          status_url: url,
          trickle_threshold_pct: pacing.trickle_threshold_pct,
        },
        { skipErrorHandler: true },
      );
      const data = unwrap<QuotaStatusTestResult>(response);
      setTestResult(data);
      if (data.ok && data.used_percent != null) {
        setSimPct(Math.min(100, Math.max(0, Math.round(data.used_percent))));
      }
    } catch (error) {
      setTestResult({
        error:
          error instanceof Error
            ? error.message
            : t(`${ns}.testFailed`, { defaultValue: '连接失败' }),
        latency_ms: 0,
        ok: false,
      });
    } finally {
      setTestingStatus(false);
    }
  };

  const baseConc = toPositiveInt(limits.max_in_flight);
  const baseRpm = toPositiveInt(limits.max_rpm);

  const pacedConc =
    baseConc > 0
      ? Math.max(1, Math.round((baseConc * pacing.paced_rate_pct) / 100))
      : 0;
  const pacedRpm =
    baseRpm > 0
      ? Math.max(1, Math.round((baseRpm * pacing.paced_rate_pct) / 100))
      : 0;

  const activeState = pacingStateForPercent(simPct, pacing);
  const activeTone = pacingStateTone(activeState);
  const activeLabel = pacingStateLabel(activeState, t);

  const fmtRate = (c: number, r: number) => {
    const parts: string[] = [];
    if (c > 0)
      parts.push(
        t(`${ns}.summaryConc`, { count: c, defaultValue: '{{count}} 并发' }),
      );
    if (r > 0) parts.push(`${r} RPM`);
    return parts.join(' · ');
  };

  const activeSummary = (() => {
    if (activeState === 'paused') {
      return t(`${ns}.summaryPaused`, { defaultValue: '0% · 等待重置' });
    }
    if (activeState === 'trickle') {
      if (pacing.skip_when_throttled) {
        return t(`${ns}.summarySkipped`, { defaultValue: '已跳过 · 0%' });
      }
      const rates = fmtRate(
        pacing.trickle_max_in_flight,
        pacing.trickle_max_rpm,
      );
      return t(`${ns}.summaryShare`, {
        defaultValue: '占比 {{share}}% · {{rates}}',
        rates,
        share: pacing.trickle_share_pct,
      });
    }
    if (activeState === 'paced') {
      if (pacing.skip_when_throttled) {
        return t(`${ns}.summarySkipped`, { defaultValue: '已跳过 · 0%' });
      }
      const rates = fmtRate(pacedConc, pacedRpm);
      return t(`${ns}.summaryShare`, {
        defaultValue: '占比 {{share}}% · {{rates}}',
        rates: rates || t(`${ns}.unlimited`, { defaultValue: '不限' }),
        share: pacing.paced_share_pct,
      });
    }
    const rates = fmtRate(baseConc, baseRpm);
    return t(`${ns}.summaryNormal`, {
      defaultValue: '优先 100%{{sep}}{{rates}}',
      rates,
      sep: rates ? ' · ' : '',
    });
  })();

  const sources: Array<[QuotaPacingSource, string]> = [
    ['status_url', t(`${ns}.source.statusUrl`, { defaultValue: '状态接口' })],
    [
      'response_header',
      t(`${ns}.source.responseHeader`, { defaultValue: '响应头' }),
    ],
    [
      'budget_window',
      t(`${ns}.source.budgetWindow`, { defaultValue: '周期预算' }),
    ],
  ];

  const unlimited = t(`${ns}.unlimited`, { defaultValue: '不限' });

  return (
    <>
      <section className='qp-block'>
        <div className='qp-head'>
          <h3 className='qp-title'>
            {t(`${ns}.rateLimits`, { defaultValue: '限流' })}
          </h3>
          <span className='qp-hint'>
            {t(`${ns}.rateLimitsHint`, {
              defaultValue: '达限时自动转备用 · 留空不限',
            })}
          </span>
        </div>

        <div className='qp-limits-grid'>
          <label className='qp-field'>
            <span className='qp-field__label'>
              {t(`${ns}.sharedGroup`, { defaultValue: '共享限流组' })}
            </span>
            <Input
              className='qp-mono'
              disabled={disabled}
              placeholder={t(`${ns}.sharedGroupPlaceholder`, {
                defaultValue: '同池渠道填同名',
              })}
              value={limits.shared_limit_group}
              onChange={(e) =>
                onLimitsChange({
                  ...limits,
                  shared_limit_group: e.target.value,
                })
              }
            />
          </label>
          <label className='qp-field'>
            <span className='qp-field__label'>
              {t(`${ns}.maxConcurrent`, { defaultValue: '并发上限' })}
            </span>
            <Input
              className='qp-mono'
              disabled={disabled}
              inputMode='numeric'
              min={0}
              placeholder={unlimited}
              type='number'
              value={limits.max_in_flight}
              onChange={(e) =>
                onLimitsChange({ ...limits, max_in_flight: e.target.value })
              }
            />
          </label>
          <label className='qp-field'>
            <span className='qp-field__label'>
              {t(`${ns}.maxRpm`, { defaultValue: 'RPM 上限' })}
            </span>
            <Input
              className='qp-mono'
              disabled={disabled}
              inputMode='numeric'
              min={0}
              placeholder={unlimited}
              type='number'
              value={limits.max_rpm}
              onChange={(e) =>
                onLimitsChange({ ...limits, max_rpm: e.target.value })
              }
            />
          </label>
        </div>
      </section>

      <section className='qp-block'>
        <div className='qp-head'>
          <h3 className='qp-title'>
            {t(`${ns}.title`, { defaultValue: '配额调速' })}
          </h3>
          <Switch
            aria-label={t(`${ns}.title`, { defaultValue: '配额调速' })}
            checked={pacing.enabled}
            disabled={disabled}
            onCheckedChange={(checked) => patchPacing({ enabled: checked })}
          />
        </div>

        {pacing.enabled ? (
          <>
            <div className='qp-row-between'>
              <div className='qp-seg' role='tablist'>
                {sources.map(([key, label]) => (
                  <button
                    key={key}
                    aria-selected={pacing.source === key}
                    className={`qp-seg__btn${pacing.source === key ? ' is-active' : ''}`}
                    disabled={disabled}
                    role='tab'
                    type='button'
                    onClick={() => patchPacing({ source: key })}
                  >
                    {label}
                  </button>
                ))}
              </div>

              {pacing.source === 'status_url' ? (
                <label
                  className='qp-inline-group'
                  style={{ cursor: 'pointer' }}
                >
                  <Checkbox
                    checked={pacing.sync_upstream_limits}
                    disabled={disabled}
                    onCheckedChange={(checked) =>
                      patchPacing({ sync_upstream_limits: checked === true })
                    }
                  />
                  <span className='qp-field__label'>
                    {t(`${ns}.syncUpstream`, {
                      defaultValue: '同步上游实时上限',
                    })}
                  </span>
                </label>
              ) : null}
            </div>

            {pacing.source === 'status_url' ? (
              <>
                <div className='qp-source-grid'>
                  <label className='qp-field'>
                    <span className='qp-field__label'>
                      {t(`${ns}.statusUrl`, { defaultValue: '状态 URL' })}
                    </span>
                    <Input
                      className='qp-mono'
                      disabled={disabled}
                      placeholder='https://api.example.com/quota'
                      value={pacing.status_url}
                      onChange={(e) =>
                        patchPacing({ status_url: e.target.value })
                      }
                    />
                  </label>
                  <label className='qp-field'>
                    <span className='qp-field__label'>
                      {t(`${ns}.statusToken`, {
                        defaultValue: 'Bearer Token（选填）',
                      })}
                    </span>
                    <Input
                      autoComplete='off'
                      className='qp-mono'
                      disabled={disabled}
                      placeholder={
                        pacing.status_token_configured &&
                        !pacing.clear_status_token
                          ? t(`${ns}.tokenSaved`, {
                              defaultValue: '已配置（留空保持不变）',
                            })
                          : t(`${ns}.tokenOptional`, {
                              defaultValue: '留空不鉴权',
                            })
                      }
                      type='password'
                      value={pacing.status_token}
                      onChange={(e) =>
                        patchPacing({
                          clear_status_token: false,
                          status_token: e.target.value,
                        })
                      }
                    />
                  </label>
                  <label className='qp-field'>
                    <span className='qp-field__label'>
                      {t(`${ns}.pollSeconds`, { defaultValue: '轮询（秒）' })}
                    </span>
                    <Input
                      className='qp-mono'
                      disabled={disabled}
                      inputMode='numeric'
                      max={300}
                      min={10}
                      type='number'
                      value={pacing.poll_interval_seconds}
                      onChange={(e) =>
                        patchPacing({
                          poll_interval_seconds: Number(e.target.value) || 30,
                        })
                      }
                    />
                  </label>
                </div>

                <div className='qp-test-row'>
                  <Button
                    disabled={
                      disabled || testingStatus || !pacing.status_url.trim()
                    }
                    size='sm'
                    variant='soft'
                    onClick={() => void runStatusTest()}
                  >
                    {testingStatus
                      ? t(`${ns}.testingStatus`, { defaultValue: '测试中…' })
                      : t(`${ns}.testStatus`, { defaultValue: '测试连接' })}
                  </Button>
                  {testResult ? (
                    testResult.ok ? (
                      <span className='qp-test-result qp-mono'>
                        <span
                          className={`qp-dot qp-dot--${pacingStateTone(testResult.pacing_state)}`}
                        />
                        <span>
                          {pacingStateLabel(testResult.pacing_state, t)}{' '}
                          {testResult.used_percent != null
                            ? `${Math.round(testResult.used_percent)}%`
                            : '—'}
                        </span>
                        {testResult.max_in_flight || testResult.max_rpm ? (
                          <span className='qp-muted'>
                            ·{' '}
                            {fmtRate(
                              testResult.max_in_flight || 0,
                              testResult.max_rpm || 0,
                            )}
                          </span>
                        ) : null}
                        <span className='qp-muted'>
                          · {testResult.latency_ms}ms
                        </span>
                      </span>
                    ) : (
                      <span className='qp-test-result qp-test-result--err'>
                        <span className='qp-dot qp-dot--bad' />
                        <span>
                          {testResult.error ||
                            t(`${ns}.testFailed`, { defaultValue: '连接失败' })}
                        </span>
                      </span>
                    )
                  ) : null}
                </div>
              </>
            ) : null}

            {pacing.source === 'response_header' ? (
              <div className='qp-source-grid qp-source-grid--2'>
                <label className='qp-field'>
                  <span className='qp-field__label'>
                    {t(`${ns}.headerUsed`, { defaultValue: '配额用量 Header' })}
                  </span>
                  <Input
                    className='qp-mono'
                    disabled={disabled}
                    value={pacing.header_used_percent}
                    onChange={(e) =>
                      patchPacing({ header_used_percent: e.target.value })
                    }
                  />
                </label>
                <label className='qp-field'>
                  <span className='qp-field__label'>
                    {t(`${ns}.headerReset`, {
                      defaultValue: '重置时间 Header',
                    })}
                  </span>
                  <Input
                    className='qp-mono'
                    disabled={disabled}
                    value={pacing.header_reset_at}
                    onChange={(e) =>
                      patchPacing({ header_reset_at: e.target.value })
                    }
                  />
                </label>
              </div>
            ) : null}

            {pacing.source === 'budget_window' ? (
              <div className='qp-source-grid qp-source-grid--2'>
                <label className='qp-field'>
                  <span className='qp-field__label'>
                    {t(`${ns}.budgetDays`, { defaultValue: '统计窗口（天）' })}
                  </span>
                  <Input
                    className='qp-mono'
                    disabled={disabled}
                    inputMode='numeric'
                    max={90}
                    min={1}
                    type='number'
                    value={pacing.budget_window_days}
                    onChange={(e) =>
                      patchPacing({
                        budget_window_days: Number(e.target.value) || 7,
                      })
                    }
                  />
                </label>
                <label className='qp-field'>
                  <span className='qp-field__label'>
                    {t(`${ns}.budgetUsd`, { defaultValue: '周期上限（USD）' })}
                  </span>
                  <Input
                    className='qp-mono'
                    disabled={disabled}
                    inputMode='decimal'
                    min={0}
                    type='number'
                    value={pacing.budget_limit_usd}
                    onChange={(e) =>
                      patchPacing({
                        budget_limit_usd: Number(e.target.value) || 0,
                      })
                    }
                  />
                </label>
              </div>
            ) : null}

            <div className='qp-preview'>
              <div className='qp-row-between'>
                <div className='qp-inline-group'>
                  <span className='qp-badge qp-badge--surface'>
                    <span className={`qp-dot qp-dot--${activeTone}`} />
                    {activeLabel}
                  </span>
                  <span className='qp-mono' style={{ fontWeight: 600 }}>
                    {simPct}%
                  </span>
                </div>
                <span className='qp-mono qp-muted'>{activeSummary}</span>
              </div>
              <div className='qp-preview__bar'>
                <input
                  aria-label={t(`${ns}.simUsage`, {
                    defaultValue: '模拟配额用量',
                  })}
                  className='qp-range'
                  max={100}
                  min={0}
                  type='range'
                  value={simPct}
                  onChange={(e) => setSimPct(Number(e.target.value))}
                />
                <span className='qp-jumps'>
                  {[19, 72, 94, 99].map((v) => (
                    <button
                      key={v}
                      className='qp-jump'
                      type='button'
                      onClick={() => setSimPct(v)}
                    >
                      {v}%
                    </button>
                  ))}
                </span>
              </div>
            </div>

            <div className='qp-table-wrap'>
              <table className='qp-table'>
                <thead>
                  <tr>
                    <th>{t(`${ns}.col.state`, { defaultValue: '状态' })}</th>
                    <th>
                      {t(`${ns}.col.usage`, { defaultValue: '配额用量' })}
                    </th>
                    <th>{t(`${ns}.col.share`, { defaultValue: '占比' })}</th>
                    <th>{t(`${ns}.col.conc`, { defaultValue: '并发' })}</th>
                    <th>{t(`${ns}.col.rpm`, { defaultValue: 'RPM' })}</th>
                    <th>
                      {t(`${ns}.col.intervalRecover`, {
                        defaultValue: '间隔 / 恢复',
                      })}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  <tr className={activeState === 'normal' ? 'is-active' : ''}>
                    <td>
                      <span className='qp-cell-state'>
                        <span className='qp-dot qp-dot--ok' />
                        {pacingStateLabel('normal', t)}
                      </span>
                    </td>
                    <td className='qp-mono'>
                      0% – {pacing.paced_threshold_pct}%
                    </td>
                    <td className='qp-mono'>
                      {t(`${ns}.fullPriority`, { defaultValue: '100% 优先' })}
                    </td>
                    <td className='qp-mono'>
                      {baseConc > 0 ? `100% (${baseConc})` : unlimited}
                    </td>
                    <td className='qp-mono'>
                      {baseRpm > 0 ? `${baseRpm}/m` : unlimited}
                    </td>
                    <td className='qp-mono qp-muted'>—</td>
                  </tr>

                  <tr className={activeState === 'paced' ? 'is-active' : ''}>
                    <td>
                      <span className='qp-cell-state'>
                        <span className='qp-dot qp-dot--warn' />
                        {pacingStateLabel('paced', t)}
                      </span>
                    </td>
                    <td>
                      <span className='qp-inline-group qp-mono'>
                        <input
                          aria-label={t(`${ns}.pacedThreshold`, {
                            defaultValue: '降速阈值',
                          })}
                          className='qp-inline-num'
                          disabled={disabled}
                          max={98}
                          min={1}
                          type='number'
                          value={pacing.paced_threshold_pct}
                          onChange={(e) =>
                            patchPacing({
                              paced_threshold_pct: Number(e.target.value) || 60,
                            })
                          }
                        />
                        <span>% – {pacing.trickle_threshold_pct}%</span>
                      </span>
                    </td>
                    <td>
                      <span className='qp-inline-group qp-mono'>
                        <input
                          aria-label={t(`${ns}.pacedShare`, {
                            defaultValue: '降速占比',
                          })}
                          className='qp-inline-num'
                          disabled={disabled}
                          max={100}
                          min={0}
                          type='number'
                          value={pacing.paced_share_pct}
                          onChange={(e) =>
                            patchPacing({
                              paced_share_pct: Number(e.target.value) || 0,
                            })
                          }
                        />
                        <span>%</span>
                      </span>
                    </td>
                    <td>
                      <span className='qp-inline-group qp-mono'>
                        <input
                          aria-label={t(`${ns}.pacedRate`, {
                            defaultValue: '降速倍率',
                          })}
                          className='qp-inline-num'
                          disabled={disabled}
                          max={100}
                          min={1}
                          type='number'
                          value={pacing.paced_rate_pct}
                          onChange={(e) =>
                            patchPacing({
                              paced_rate_pct: Number(e.target.value) || 50,
                            })
                          }
                        />
                        <span>%{pacedConc > 0 ? ` (${pacedConc})` : ''}</span>
                      </span>
                    </td>
                    <td className='qp-mono'>
                      {pacedRpm > 0 ? `${pacedRpm}/m` : unlimited}
                    </td>
                    <td className='qp-mono qp-muted'>—</td>
                  </tr>

                  <tr className={activeState === 'trickle' ? 'is-active' : ''}>
                    <td>
                      <span className='qp-cell-state'>
                        <span className='qp-dot qp-dot--bad' />
                        {pacingStateLabel('trickle', t)}
                      </span>
                    </td>
                    <td>
                      <span className='qp-inline-group qp-mono'>
                        <input
                          aria-label={t(`${ns}.trickleThreshold`, {
                            defaultValue: '低速阈值',
                          })}
                          className='qp-inline-num'
                          disabled={disabled}
                          max={99}
                          min={2}
                          type='number'
                          value={pacing.trickle_threshold_pct}
                          onChange={(e) =>
                            patchPacing({
                              trickle_threshold_pct:
                                Number(e.target.value) || 90,
                            })
                          }
                        />
                        <span>% – {pacing.paused_threshold_pct}%</span>
                      </span>
                    </td>
                    <td>
                      <span className='qp-inline-group qp-mono'>
                        <input
                          aria-label={t(`${ns}.trickleShare`, {
                            defaultValue: '低速占比',
                          })}
                          className='qp-inline-num'
                          disabled={disabled}
                          max={100}
                          min={0}
                          type='number'
                          value={pacing.trickle_share_pct}
                          onChange={(e) =>
                            patchPacing({
                              trickle_share_pct: Number(e.target.value) || 0,
                            })
                          }
                        />
                        <span>%</span>
                      </span>
                    </td>
                    <td>
                      <input
                        aria-label={t(`${ns}.trickleConc`, {
                          defaultValue: '低速并发',
                        })}
                        className='qp-inline-num'
                        disabled={disabled}
                        max={20}
                        min={1}
                        type='number'
                        value={pacing.trickle_max_in_flight}
                        onChange={(e) =>
                          patchPacing({
                            trickle_max_in_flight: Number(e.target.value) || 1,
                          })
                        }
                      />
                    </td>
                    <td>
                      <span className='qp-inline-group qp-mono'>
                        <input
                          aria-label={t(`${ns}.trickleRpm`, {
                            defaultValue: '低速 RPM',
                          })}
                          className='qp-inline-num'
                          disabled={disabled}
                          max={60}
                          min={1}
                          type='number'
                          value={pacing.trickle_max_rpm}
                          onChange={(e) =>
                            patchPacing({
                              trickle_max_rpm: Number(e.target.value) || 3,
                            })
                          }
                        />
                        <span>/m</span>
                      </span>
                    </td>
                    <td>
                      <span className='qp-inline-group qp-mono qp-muted'>
                        ≥
                        <input
                          aria-label={t(`${ns}.trickleInterval`, {
                            defaultValue: '低速最小间隔',
                          })}
                          className='qp-inline-num'
                          disabled={disabled}
                          max={300}
                          min={0}
                          type='number'
                          value={pacing.trickle_min_interval_sec}
                          onChange={(e) =>
                            patchPacing({
                              trickle_min_interval_sec:
                                Number(e.target.value) || 0,
                            })
                          }
                        />
                        <span>s</span>
                      </span>
                    </td>
                  </tr>

                  <tr className={activeState === 'paused' ? 'is-active' : ''}>
                    <td>
                      <span className='qp-cell-state'>
                        <span className='qp-dot qp-dot--muted' />
                        {pacingStateLabel('paused', t)}
                      </span>
                    </td>
                    <td>
                      <span className='qp-inline-group qp-mono'>
                        <span>≥</span>
                        <input
                          aria-label={t(`${ns}.pausedThreshold`, {
                            defaultValue: '暂停阈值',
                          })}
                          className='qp-inline-num'
                          disabled={disabled}
                          max={100}
                          min={3}
                          type='number'
                          value={pacing.paused_threshold_pct}
                          onChange={(e) =>
                            patchPacing({
                              paused_threshold_pct:
                                Number(e.target.value) || 99,
                            })
                          }
                        />
                        <span>%</span>
                      </span>
                    </td>
                    <td className='qp-mono'>0%</td>
                    <td className='qp-mono'>0</td>
                    <td className='qp-mono'>0</td>
                    <td className='qp-mono qp-muted'>
                      {t(`${ns}.autoResume`, { defaultValue: '重置自动恢复' })}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>

            <div className='qp-row-between'>
              <label className='qp-inline-group'>
                <span className='qp-field__label'>
                  {t(`${ns}.recoveryBuffer`, { defaultValue: '恢复缓冲' })}
                </span>
                <input
                  className='qp-inline-num'
                  disabled={disabled}
                  max={25}
                  min={0}
                  type='number'
                  value={pacing.recovery_buffer_pct}
                  onChange={(e) =>
                    patchPacing({
                      recovery_buffer_pct: Number(e.target.value) || 0,
                    })
                  }
                />
                <span className='qp-mono qp-muted'>%</span>
              </label>

              <label className='qp-inline-group'>
                <span className='qp-field__label'>
                  {t(`${ns}.skipWhenThrottled`, {
                    defaultValue: '降速 / 低速时跳过此渠道',
                  })}
                </span>
                <Switch
                  aria-label={t(`${ns}.skipWhenThrottled`, {
                    defaultValue: '降速 / 低速时跳过此渠道',
                  })}
                  checked={pacing.skip_when_throttled}
                  disabled={disabled}
                  onCheckedChange={(checked) =>
                    patchPacing({ skip_when_throttled: checked })
                  }
                />
              </label>
            </div>
            {limits.shared_limit_group.trim() &&
              pacing.source === 'status_url' &&
              pacing.sync_upstream_limits && (
                <>
                  <div className='qp-head'>
                    <h3 className='qp-title'>{t(`${ns}.pool.title`)}</h3>
                    <Switch
                      aria-label={t(`${ns}.pool.title`)}
                      disabled={disabled}
                      checked={pool.enabled}
                      onCheckedChange={(enabled) =>
                        patchPacing({ pool: { ...pool, enabled } })
                      }
                    />
                  </div>
                  {prior && (
                    <details>
                      <summary>
                        {t(`${ns}.pool.history`, {
                          n: pool.revision,
                          old: prior.revision ?? 0,
                        })}
                      </summary>
                      <p className='qp-muted'>{t(`${ns}.pool.restoreHint`)}</p>
                      {[prior, pool].map((version, k) => (
                        <div key={k}>
                          <b>
                            v{version.revision ?? 0} ·{' '}
                            {version.enabled
                              ? version.trial
                                ? stageLabel(version.trial.percent)
                                : t(`${ns}.pool.base`)
                              : t(`${ns}.pool.off`)}
                          </b>
                          {version.enabled && (
                            <>
                              <p>
                                {version.agent_only_pool &&
                                  t(`${ns}.pool.agent`)}{' '}
                                {version.borrow && t(`${ns}.pool.borrow`)}{' '}
                                {version.trial?.borrow &&
                                  t(`${ns}.pool.trialBorrow`)}
                              </p>
                              {version.tiers.map((tier, i) => (
                                <div className='qp-muted' key={i}>
                                  P{i} · {tier.models?.join(', ')} ·{' '}
                                  {tier.flight}% / {tier.rpm}%{' '}
                                  {version.trial &&
                                    ' → ' +
                                      version.trial.flight[i] +
                                      '% / ' +
                                      version.trial.rpm[i] +
                                      '%'}
                                </div>
                              ))}
                            </>
                          )}
                        </div>
                      ))}
                      <Button
                        type='button'
                        variant='soft'
                        disabled={disabled}
                        onClick={() =>
                          patchPacing({
                            pool: {
                              ...prior,
                              revision: pool.revision,
                              previous: prior,
                            },
                          })
                        }
                      >
                        {t(`${ns}.pool.restore`)}
                      </Button>
                    </details>
                  )}
                  {pool.enabled && (
                    <>
                      <p className='qp-muted'>{t(`${ns}.pool.hint`)}</p>
                      <label className='qp-inline-group'>
                        <Switch
                          aria-label={t(`${ns}.pool.borrow`)}
                          disabled={disabled}
                          checked={pool.borrow}
                          onCheckedChange={(borrow) =>
                            patchPacing({ pool: { ...pool, borrow } })
                          }
                        />
                        {t(`${ns}.pool.borrow`)}
                      </label>
                      <label className='qp-inline-group'>
                        <Switch
                          disabled={disabled}
                          checked={!!pool.agent_only_pool}
                          onCheckedChange={(agent_only_pool) =>
                            patchPacing({ pool: { ...pool, agent_only_pool } })
                          }
                        />
                        {t(`${ns}.pool.agent`)}
                      </label>
                      {pool.tiers.map((tier, i) => (
                        <div key={i} className='qp-limits-grid'>
                          <label className='qp-field'>
                            <span className='qp-field__label'>
                              P{i} · {t(`${ns}.pool.models`)}
                            </span>
                            <Input
                              disabled={disabled}
                              value={(tier.models ?? []).join(',')}
                              onChange={(e) =>
                                patchPacing({
                                  pool: {
                                    ...pool,
                                    tiers: pool.tiers.map((row, j) =>
                                      j === i
                                        ? {
                                            ...row,
                                            models: e.target.value
                                              ? e.target.value.split(',')
                                              : [],
                                          }
                                        : row,
                                    ),
                                  },
                                })
                              }
                            />
                          </label>
                          {(['flight', 'rpm'] as const).map((key) => (
                            <label key={key} className='qp-field'>
                              <span className='qp-field__label'>
                                {key === 'flight'
                                  ? t(`${ns}.pool.flight`)
                                  : 'RPM'}{' '}
                                %
                              </span>
                              <Input
                                type='number'
                                min={1}
                                max={100}
                                step='0.1'
                                disabled={disabled || i === 0}
                                value={tier[key]}
                                onChange={(e) =>
                                  patchPacing({
                                    pool: {
                                      ...pool,
                                      tiers: pool.tiers.map((row, j) =>
                                        j === i
                                          ? {
                                              ...row,
                                              [key]: Number(e.target.value),
                                            }
                                          : row,
                                      ),
                                    },
                                  })
                                }
                              />
                            </label>
                          ))}
                        </div>
                      ))}
                      <div className='qp-head'>
                        <h3 className='qp-title'>{t(`${ns}.pool.trial`)}</h3>
                        <Switch
                          disabled={disabled}
                          aria-label={t(`${ns}.pool.trial`)}
                          checked={!!trial}
                          onCheckedChange={(enabled) =>
                            patchPacing({
                              pool: {
                                ...pool,
                                trial: enabled
                                  ? {
                                      percent: 0,
                                      borrow: pool.borrow,
                                      flight: pool.tiers.map((v) => v.flight),
                                      rpm: pool.tiers.map((v) => v.rpm),
                                    }
                                  : undefined,
                              },
                            })
                          }
                        />
                      </div>
                      {trial && (
                        <>
                          <p className='qp-muted'>
                            {t(`${ns}.pool.trialHint`)}
                          </p>
                          <div
                            className='qp-seg'
                            role='group'
                            aria-label={t(`${ns}.pool.trial`)}
                          >
                            {[0, 1, 5, 25, 100].map((percent) => (
                              <button
                                key={percent}
                                type='button'
                                aria-pressed={percent === trial.percent}
                                disabled={disabled}
                                className={`qp-seg__btn${percent === trial.percent ? ' is-active' : ''}`}
                                onClick={() =>
                                  patchPacing({
                                    pool: {
                                      ...pool,
                                      trial: { ...trial, percent },
                                    },
                                  })
                                }
                              >
                                {stageLabel(percent)}
                              </button>
                            ))}
                          </div>
                          <label className='qp-inline-group'>
                            <Switch
                              disabled={disabled}
                              checked={trial.borrow}
                              onCheckedChange={(borrow) =>
                                patchPacing({
                                  pool: {
                                    ...pool,
                                    trial: { ...trial, borrow },
                                  },
                                })
                              }
                            />
                            {t(`${ns}.pool.trialBorrow`)}
                          </label>
                          {pool.tiers.map((tier, i) =>
                            i === 0 ? null : (
                              <div key={i} className='qp-limits-grid'>
                                <span className='qp-muted'>
                                  P{i} · {tier.models?.join(', ')}
                                </span>
                                {(['flight', 'rpm'] as const).map((key) => (
                                  <label className='qp-field' key={key}>
                                    <span className='qp-field__label'>
                                      {key === 'flight'
                                        ? t(`${ns}.pool.flight`)
                                        : 'RPM'}{' '}
                                      · {tier[key]}% → {trial[key][i]}%
                                    </span>
                                    <Input
                                      type='number'
                                      min={1}
                                      max={100}
                                      step='0.1'
                                      disabled={disabled}
                                      value={trial[key][i]}
                                      onChange={(e) =>
                                        patchPacing({
                                          pool: {
                                            ...pool,
                                            trial: {
                                              ...trial,
                                              [key]: trial[key].map((v, j) =>
                                                i === j
                                                  ? Number(e.target.value)
                                                  : v,
                                              ),
                                            },
                                          },
                                        })
                                      }
                                    />
                                  </label>
                                ))}
                              </div>
                            ),
                          )}
                        </>
                      )}
                    </>
                  )}
                </>
              )}
          </>
        ) : null}
      </section>
    </>
  );
}
