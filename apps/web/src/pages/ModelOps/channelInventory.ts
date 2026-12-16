import { healthTone, routeServes } from './formatters';
import {
  formatShortTokens,
  hasConfiguredLimits,
  pacingStateLabel,
} from './quotaPacing';
import {
  resolveProviderBrand,
  type ProviderBrand,
} from '../../components/ui/provider-brands';
import type { QuotaRuntimeSummary } from './quotaPacing';
import type {
  ModelOpsSource,
  ModelOpsPoolEntry,
} from '../../hooks/models/useModelOpsQuery';
import type { TFunction } from 'i18next';

export function logChannelId(text: string) {
  const value = text.trim();
  return (
    value.match(/^#?(\d+)$/)?.[1] ??
    value.match(
      /(?:\bchannel[_ -]?id\b|渠道\s*ID)["']?\s*[:=：]\s*["']?#?(\d+)\b/i,
    )?.[1]
  );
}

export function matchesChannel(s: ModelOpsSource, query: string) {
  const id = logChannelId(query);
  if (id) return String(s.internal_id) === id;
  const term = query.trim().toLowerCase();
  return (
    !term ||
    [s.id, s.name, s.tag, ...(s.model_names ?? [])].some((v) =>
      v?.toLowerCase().includes(term),
    )
  );
}

export function channelState(s: ModelOpsSource) {
  if (s.status === 3) return 'bypass';
  if (s.status !== 1) return 'off';
  return healthTone(s.health);
}

export const channelStates = (t: TFunction) => ({
  ok: t('page.console.modelOps.supply.inventory.normal'),
  warn: t('page.console.modelOps.supply.inventory.unstable'),
  bad: t('page.console.modelOps.supply.inventory.fault'),
  idle: t('page.console.modelOps.supply.inventory.idle'),
  bypass: t('page.console.modelOps.supply.inventory.autoOff'),
  off: t('page.console.modelOps.supply.issue.off'),
});

export function limited(rt?: QuotaRuntimeSummary) {
  return hasConfiguredLimits(rt);
}

export function usageLines(rt: QuotaRuntimeSummary | undefined, t: TFunction) {
  if (!rt) return [];
  const lines: string[] = [];
  if (rt.cooldown_until && rt.cooldown_until > Date.now() / 1000)
    lines.push(t('page.console.modelOps.supply.inventory.cooldown'));
  if (rt.status_stale || rt.status_error)
    lines.push(t('page.console.modelOps.supply.inventory.stale'));
  if (rt.pacing_enabled)
    lines.push(
      [
        pacingStateLabel(rt.pacing_state || 'normal', t),
        rt.used_percent == null ? '—' : Math.round(rt.used_percent) + '%',
      ].join(' '),
    );
  if (rt.effective_max_in_flight > 0)
    lines.push(
      t('page.console.modelOps.supply.inventory.concurrency') +
        ' ' +
        rt.in_flight +
        '/' +
        rt.effective_max_in_flight,
    );
  if (rt.effective_max_rpm > 0)
    lines.push('RPM ' + rt.current_rpm + '/' + rt.effective_max_rpm);
  // The gateway records token throughput but does not enforce a TPM cap.
  if (rt.current_tpm > 0 && limited(rt))
    lines.push('TPM ' + formatShortTokens(rt.current_tpm));
  if (rt.shared_limit_group) lines.push(rt.shared_limit_group);
  return lines;
}

// Keep small per-token prices significant without exposing float noise.
const decimal = (v: number) => Number(v.toPrecision(10)).toString();
export function channelCostLabel(s: ModelOpsSource) {
  if (s.cost_multiplier && s.cost_multiplier > 0)
    return decimal(s.cost_multiplier * 100) + '%';
  if (s.cost_request_usd != null) return '$' + decimal(s.cost_request_usd);
  if (s.cost_second_usd != null) return '$' + decimal(s.cost_second_usd) + '/s';
  const pair = [s.cost_input_per_mtok, s.cost_output_per_mtok];
  return pair.every((v) => v == null)
    ? '—'
    : pair.map((v) => (v == null ? '—' : '$' + decimal(v))).join(' / ');
}

export function available(entry: ModelOpsPoolEntry) {
  const rt = entry.quota_runtime;
  return (
    routeServes(entry) &&
    rt?.pacing_state !== 'paused' &&
    !(rt?.cooldown_until && rt.cooldown_until > Date.now() / 1000)
  );
}

// Estimate configured coverage, not the result of a live routing request.
export function coverage(pool: ModelOpsPoolEntry[], excluded: string[]) {
  const candidates = pool.filter(
    (e) => !excluded.includes(String(e.channel_id)) && available(e),
  );
  return candidates.some((e) => e.role !== 'backup')
    ? 'primary'
    : candidates.length
      ? 'backup'
      : 'none';
}

export function usagePressure(rt?: QuotaRuntimeSummary) {
  if (!rt || !limited(rt)) return null;
  if (
    rt.pacing_state === 'paused' ||
    (rt.cooldown_until && rt.cooldown_until > Date.now() / 1000)
  )
    return Infinity;
  return Math.max(
    (rt.used_percent ?? 0) / 100,
    rt.effective_max_in_flight ? rt.in_flight / rt.effective_max_in_flight : 0,
    rt.effective_max_rpm ? rt.current_rpm / rt.effective_max_rpm : 0,
  );
}

type ModelBrandGroup = {
  brand: ProviderBrand;
  count: number;
};

/** Group a channel's models by model author/brand so wide channels render as
 *  compact single-line logo pills instead of overflowing tags. */
export function summarizeModelBrands(
  modelNames: string[] | undefined,
  fallbackCount = 0,
): { groups: ModelBrandGroup[]; unknownCount: number; total: number } {
  const names = modelNames ?? [];
  const total = names.length || fallbackCount;
  if (!names.length) return { groups: [], unknownCount: total, total };
  const byId = new Map<string, ModelBrandGroup>();
  let unknownCount = 0;
  for (const name of names) {
    const brand = resolveProviderBrand({ id: name });
    if (!brand.logoSrc) {
      unknownCount += 1;
      continue;
    }
    const existing = byId.get(brand.id);
    if (existing) existing.count += 1;
    else byId.set(brand.id, { brand, count: 1 });
  }
  const groups = [...byId.values()].sort(
    (a, b) =>
      b.count - a.count ||
      a.brand.companyName.localeCompare(b.brand.companyName),
  );
  return { groups, unknownCount, total };
}
