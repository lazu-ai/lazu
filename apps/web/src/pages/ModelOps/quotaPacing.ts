import type { TFunction } from 'i18next';

export type QuotaPacingSource =
  | 'status_url'
  | 'response_header'
  | 'budget_window';

export type QuotaPacingState = 'normal' | 'paced' | 'trickle' | 'paused';

export type PoolPolicy = {
  revision?: number;
  previous?: Omit<PoolPolicy, 'previous'>;
  agent_only_pool?: boolean;
  trial?: {
    percent: number;
    borrow: boolean;
    flight: number[];
    rpm: number[];
  };
  enabled: boolean;
  borrow: boolean;
  tiers: { models: string[]; flight: number; rpm: number }[];
};
export type QuotaPacingConfig = {
  pool?: PoolPolicy;
  enabled: boolean;
  source: QuotaPacingSource;
  sync_upstream_limits: boolean;
  status_url: string;
  status_token: string;
  status_token_configured: boolean;
  clear_status_token: boolean;
  poll_interval_seconds: number;
  header_used_percent: string;
  header_reset_at: string;
  budget_window_days: number;
  budget_limit_usd: number;
  paced_threshold_pct: number;
  trickle_threshold_pct: number;
  paused_threshold_pct: number;
  recovery_buffer_pct: number;
  paced_share_pct: number;
  paced_rate_pct: number;
  trickle_share_pct: number;
  trickle_max_in_flight: number;
  trickle_max_rpm: number;
  trickle_min_interval_sec: number;
  trickle_tpm_scale_pct: number;
  skip_when_throttled: boolean;
};

export type QuotaRuntimeSummary = {
  shared_limit_group?: string;
  in_flight: number;
  effective_max_in_flight: number;
  current_rpm: number;
  effective_max_rpm: number;
  current_tpm: number;
  effective_max_tpm: number;
  pacing_enabled: boolean;
  pacing_state?: QuotaPacingState | '';
  used_percent?: number | null;
  reset_at?: number | null;
  fallback_count_24h?: number;
  fallback_rate_24h?: number;
  status_stale?: boolean;
  status_error?: string;
  cooldown_until?: number;
};

export type QuotaStatusTestResult = {
  ok: boolean;
  latency_ms: number;
  used_percent?: number | null;
  max_in_flight?: number;
  max_rpm?: number;
  max_tpm?: number;
  reset_at?: number;
  pacing_state?: QuotaPacingState | '';
  error?: string;
};

export type QuotaMonitorRange = '1h' | '24h' | '7d';

export type QuotaMonitorBucket = {
  label: string;
  hits: number;
  fallbacks: number;
};

export type QuotaMonitorReason = {
  key: 'concurrency' | 'rpm' | 'tpm' | 'quota_pacing' | 'upstream_429' | string;
  count: number;
  pct: number;
};

export type QuotaFallbackEvent = {
  timestamp: number;
  model: string;
  lane: string;
  trigger: string;
  target_channel_id: number;
  target_channel_name: string;
  switch_ms: number;
};

export type QuotaMonitorReport = {
  tier_metrics?: Record<string, number>;
  window_pressure?: number;
  wait?: {
    total: number;
    admitted: number;
    timed_out: number;
    canceled: number;
    full: number;
    rejected: number;
    average_ms: number;
    p95_ms: number;
    success_pct: number;
  };
  channel_id: number;
  channel_name: string;
  shared_limit_group?: string;
  range: QuotaMonitorRange;
  runtime: QuotaRuntimeSummary;
  peak_in_flight: number;
  p95_in_flight: number;
  p95_rpm: number;
  peak_rpm: number;
  p95_tpm: number;
  peak_tpm?: number;
  fallback_total: number;
  fallback_rate_pct: number;
  buckets: QuotaMonitorBucket[];
  reasons: QuotaMonitorReason[];
  recent_events: QuotaFallbackEvent[];
};

export const DEFAULT_QUOTA_PACING: QuotaPacingConfig = {
  enabled: false,
  source: 'status_url',
  sync_upstream_limits: true,
  status_url: '',
  status_token: '',
  status_token_configured: false,
  clear_status_token: false,
  poll_interval_seconds: 30,
  header_used_percent: 'X-Quota-Used-Percent',
  header_reset_at: 'X-Quota-Reset-At',
  budget_window_days: 7,
  budget_limit_usd: 500,
  paced_threshold_pct: 60,
  trickle_threshold_pct: 90,
  paused_threshold_pct: 99,
  recovery_buffer_pct: 5,
  paced_share_pct: 15,
  paced_rate_pct: 50,
  trickle_share_pct: 3,
  trickle_max_in_flight: 1,
  trickle_max_rpm: 3,
  trickle_min_interval_sec: 20,
  trickle_tpm_scale_pct: 20,
  skip_when_throttled: false,
};

const num = (value: unknown, fallback: number): number => {
  const parsed = Number(value);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback;
};

const numZeroOk = (value: unknown, fallback: number): number => {
  if (value === undefined || value === null || value === '') return fallback;
  const parsed = Number(value);
  return Number.isFinite(parsed) && parsed >= 0 ? parsed : fallback;
};

export function normalizeQuotaPacing(raw: unknown): QuotaPacingConfig {
  const obj =
    raw && typeof raw === 'object' && !Array.isArray(raw)
      ? (raw as Record<string, unknown>)
      : {};
  const src = String(obj.source || DEFAULT_QUOTA_PACING.source);
  const source: QuotaPacingSource =
    src === 'response_header' || src === 'budget_window' ? src : 'status_url';
  return {
    enabled: obj.enabled === true,
    pool: obj.pool as PoolPolicy | undefined,
    source,
    sync_upstream_limits:
      obj.sync_upstream_limits === undefined
        ? DEFAULT_QUOTA_PACING.sync_upstream_limits
        : obj.sync_upstream_limits === true,
    status_url: String(obj.status_url || ''),
    status_token: String(obj.status_token || ''),
    status_token_configured: obj.status_token_configured === true,
    clear_status_token: obj.clear_status_token === true,
    poll_interval_seconds: num(
      obj.poll_interval_seconds,
      DEFAULT_QUOTA_PACING.poll_interval_seconds,
    ),
    header_used_percent: String(
      obj.header_used_percent || DEFAULT_QUOTA_PACING.header_used_percent,
    ),
    header_reset_at: String(
      obj.header_reset_at || DEFAULT_QUOTA_PACING.header_reset_at,
    ),
    budget_window_days: num(
      obj.budget_window_days,
      DEFAULT_QUOTA_PACING.budget_window_days,
    ),
    budget_limit_usd: numZeroOk(
      obj.budget_limit_usd,
      DEFAULT_QUOTA_PACING.budget_limit_usd,
    ),
    paced_threshold_pct: num(
      obj.paced_threshold_pct,
      DEFAULT_QUOTA_PACING.paced_threshold_pct,
    ),
    trickle_threshold_pct: num(
      obj.trickle_threshold_pct,
      DEFAULT_QUOTA_PACING.trickle_threshold_pct,
    ),
    paused_threshold_pct: num(
      obj.paused_threshold_pct,
      DEFAULT_QUOTA_PACING.paused_threshold_pct,
    ),
    recovery_buffer_pct: numZeroOk(
      obj.recovery_buffer_pct,
      DEFAULT_QUOTA_PACING.recovery_buffer_pct,
    ),
    paced_share_pct: numZeroOk(
      obj.paced_share_pct,
      DEFAULT_QUOTA_PACING.paced_share_pct,
    ),
    paced_rate_pct: num(
      obj.paced_rate_pct,
      DEFAULT_QUOTA_PACING.paced_rate_pct,
    ),
    trickle_share_pct: numZeroOk(
      obj.trickle_share_pct,
      DEFAULT_QUOTA_PACING.trickle_share_pct,
    ),
    trickle_max_in_flight: num(
      obj.trickle_max_in_flight,
      DEFAULT_QUOTA_PACING.trickle_max_in_flight,
    ),
    trickle_max_rpm: num(
      obj.trickle_max_rpm,
      DEFAULT_QUOTA_PACING.trickle_max_rpm,
    ),
    trickle_min_interval_sec: numZeroOk(
      obj.trickle_min_interval_sec,
      DEFAULT_QUOTA_PACING.trickle_min_interval_sec,
    ),
    trickle_tpm_scale_pct: num(
      obj.trickle_tpm_scale_pct,
      DEFAULT_QUOTA_PACING.trickle_tpm_scale_pct,
    ),
    skip_when_throttled: obj.skip_when_throttled === true,
  };
}

export function serializeQuotaPacing(
  cfg: QuotaPacingConfig,
): Record<string, unknown> | undefined {
  if (
    !cfg.pool &&
    !cfg.enabled &&
    !cfg.status_url.trim() &&
    !cfg.status_token_configured
  ) {
    return undefined;
  }
  const out: Record<string, unknown> = {
    enabled: cfg.enabled,
    ...(cfg.pool ? { pool: cfg.pool } : {}),
    source: cfg.source,
    sync_upstream_limits: cfg.sync_upstream_limits,
    status_url: cfg.status_url.trim(),
    poll_interval_seconds: Math.max(
      10,
      Math.min(300, Math.round(cfg.poll_interval_seconds || 30)),
    ),
    header_used_percent:
      cfg.header_used_percent.trim() || 'X-Quota-Used-Percent',
    header_reset_at: cfg.header_reset_at.trim() || 'X-Quota-Reset-At',
    budget_window_days: Math.max(
      1,
      Math.min(90, Math.round(cfg.budget_window_days || 7)),
    ),
    budget_limit_usd: Math.max(0, Number(cfg.budget_limit_usd) || 0),
    paced_threshold_pct: Math.round(cfg.paced_threshold_pct || 60),
    trickle_threshold_pct: Math.round(cfg.trickle_threshold_pct || 90),
    paused_threshold_pct: Math.round(cfg.paused_threshold_pct || 99),
    recovery_buffer_pct: Math.max(
      0,
      Math.min(25, Math.round(cfg.recovery_buffer_pct ?? 5)),
    ),
    paced_share_pct: Math.max(
      0,
      Math.min(100, Math.round(cfg.paced_share_pct ?? 15)),
    ),
    paced_rate_pct: Math.max(
      1,
      Math.min(100, Math.round(cfg.paced_rate_pct || 50)),
    ),
    trickle_share_pct: Math.max(
      0,
      Math.min(100, Math.round(cfg.trickle_share_pct ?? 3)),
    ),
    trickle_max_in_flight: Math.max(
      1,
      Math.round(cfg.trickle_max_in_flight || 1),
    ),
    trickle_max_rpm: Math.max(1, Math.round(cfg.trickle_max_rpm || 3)),
    trickle_min_interval_sec: Math.max(
      0,
      Math.round(cfg.trickle_min_interval_sec ?? 20),
    ),
    trickle_tpm_scale_pct: Math.max(
      1,
      Math.min(100, Math.round(cfg.trickle_tpm_scale_pct || 20)),
    ),
    skip_when_throttled: cfg.skip_when_throttled,
  };
  if (cfg.status_token.trim()) {
    out.status_token = cfg.status_token.trim();
  } else if (cfg.clear_status_token) {
    out.clear_status_token = true;
  }
  return out;
}

export function pacingStateForPercent(
  pct: number,
  cfg: QuotaPacingConfig,
): QuotaPacingState {
  if (pct >= cfg.paused_threshold_pct) return 'paused';
  if (pct >= cfg.trickle_threshold_pct) return 'trickle';
  if (pct >= cfg.paced_threshold_pct) return 'paced';
  return 'normal';
}

export function pacingStateLabel(
  state: QuotaPacingState | string | undefined,
  t: TFunction,
): string {
  const ns = 'page.console.modelOps.supply.quota';
  switch (state) {
    case 'paced':
      return t(`${ns}.state.paced`, { defaultValue: '降速' });
    case 'trickle':
      return t(`${ns}.state.trickle`, { defaultValue: '低速' });
    case 'paused':
      return t(`${ns}.state.paused`, { defaultValue: '暂停' });
    default:
      return t(`${ns}.state.normal`, { defaultValue: '正常' });
  }
}

export function pacingStateTone(
  state: QuotaPacingState | string | undefined,
): 'ok' | 'warn' | 'bad' | 'muted' {
  switch (state) {
    case 'paced':
      return 'warn';
    case 'trickle':
      return 'bad';
    case 'paused':
      return 'muted';
    default:
      return 'ok';
  }
}

export function formatShortTokens(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return '0';
  if (value >= 1_000_000) {
    const m = value / 1_000_000;
    return `${m % 1 === 0 ? m.toFixed(0) : m.toFixed(1)}M`;
  }
  if (value >= 1_000) {
    const k = value / 1_000;
    return `${k % 1 === 0 ? k.toFixed(0) : k.toFixed(0)}k`;
  }
  return String(Math.round(value));
}

export function formatRuntimeRates(
  rt: QuotaRuntimeSummary | undefined,
  unlimitedLabel = '不限',
): string {
  if (!rt) return '—';
  const parts: string[] = [];
  if (rt.effective_max_in_flight > 0 || rt.in_flight > 0) {
    parts.push(
      rt.effective_max_in_flight > 0
        ? `${rt.in_flight}/${rt.effective_max_in_flight}`
        : `${rt.in_flight}/${unlimitedLabel}`,
    );
  }
  if (rt.effective_max_rpm > 0) {
    parts.push(`${rt.current_rpm}/${rt.effective_max_rpm}`);
  }
  if (rt.current_tpm > 0) {
    parts.push(`${formatShortTokens(rt.current_tpm)} TPM`);
  }
  return parts.length ? parts.join(' · ') : '—';
}

export function hasConfiguredLimits(rt?: QuotaRuntimeSummary): boolean {
  if (!rt) return false;
  return Boolean(
    rt.pacing_enabled ||
    rt.shared_limit_group ||
    rt.effective_max_in_flight > 0 ||
    rt.effective_max_rpm > 0,
  );
}
