import { normalizeLaneSlug } from './sellPrices';
import type { LaneKey, LanePrice, SellPriceRow } from './sellPrices';
import type {
  ModelOpsHealth,
  ModelOpsLane,
  ModelOpsPoolEntry,
  ModelOpsSourceType,
} from '../../hooks/models/useModelOpsQuery';
import type { TFunction } from 'i18next';

const ns = 'page.console.modelOps';

/** Shared read-only derivations for the 模型运营 page. Everything here reduces a
 *  real backend field to something displayable — none of it invents values. */

export type HealthTone = 'bad' | 'idle' | 'ok' | 'warn';

/** Thresholds mirror internal/controller/observability.go (0.99 degraded,
 *  0.95 outage) so the console and /api/admin/health cannot disagree. */
export const HEALTH_DEGRADED = 0.99;
export const HEALTH_OUTAGE = 0.95;

export const healthTone = (
  health: ModelOpsHealth | undefined,
  channelStatus?: number,
): HealthTone => {
  if (channelStatus !== undefined && channelStatus !== 1) return 'bad';
  if (!health || health.request_count <= 0 || health.success_rate === null) {
    return 'idle';
  }
  if (health.success_rate >= HEALTH_DEGRADED) return 'ok';
  if (health.success_rate >= HEALTH_OUTAGE) return 'warn';
  return 'bad';
};

export const bucketTone = (successRate: number | null): HealthTone => {
  if (successRate === null) return 'idle';
  if (successRate >= HEALTH_DEGRADED) return 'ok';
  if (successRate >= HEALTH_OUTAGE) return 'warn';
  return 'bad';
};

export const laneToKey = (lane: ModelOpsLane): LaneKey =>
  lane === 'cheap' ? 'agent' : 'stable';

export const keyToLane = (key: LaneKey): ModelOpsLane =>
  key === 'agent' ? 'cheap' : 'direct';

export const LANE_ORDER: ModelOpsLane[] = ['direct', 'cheap'];

/** Display order. 未分类 leads because it is the state that needs action. */
export const SOURCE_TYPES: ModelOpsSourceType[] = [
  'unclassified',
  'official',
  'cloud',
  'aggregator',
  'reverse',
  'account_pool',
  'self_hosted',
];

export const formatUsd = (value: number | null | undefined, digits = 2) => {
  if (value === null || value === undefined || !Number.isFinite(value)) {
    return '—';
  }
  return `$${value.toFixed(digits)}`;
};

/** Price-per-Mtok values span four orders of magnitude ($0.14 → $75.00); a fixed
 *  2dp would render cheap models as $0.00. */
/** Money in the ledgers: whole dollars from $100, cents below. */
export const formatSpend = (value: number | null | undefined) => {
  if (value === null || value === undefined || !Number.isFinite(value)) {
    return '—';
  }
  const digits = Math.abs(value) >= 100 ? 0 : 2;
  return `$${value.toLocaleString('en-US', {
    maximumFractionDigits: digits,
    minimumFractionDigits: digits,
  })}`;
};

export const formatPerMtok = (value: number | null | undefined) => {
  if (value === null || value === undefined || !Number.isFinite(value)) {
    return '—';
  }
  if (value === 0) return '0';
  return value < 1 ? value.toFixed(4).replace(/0+$/, '') : value.toFixed(2);
};

export const formatLatency = (ms: number | null | undefined) => {
  if (ms === null || ms === undefined || !Number.isFinite(ms) || ms <= 0) {
    return '—';
  }
  return ms >= 1000 ? `${(ms / 1000).toFixed(1)}s` : `${Math.round(ms)}ms`;
};

export const formatRate = (rate: number | null | undefined) => {
  if (rate === null || rate === undefined || !Number.isFinite(rate)) return '—';
  return `${(rate * 100).toFixed(1)}%`;
};

/** A lane is on sale when an active sell-price row carries any price at all. */
export const laneHasAnyPrice = (lane: LanePrice | undefined) =>
  Boolean(
    lane &&
    (lane.input_per_million != null ||
      lane.output_per_million != null ||
      lane.per_call != null ||
      lane.per_second != null),
  );

/** Roll a pool up into one health summary. Rates are weighted by request count,
 *  because a source with three requests must not drag a busy pool's number. */
export const aggregatePoolHealth = (
  entries: ModelOpsPoolEntry[] | undefined,
): ModelOpsHealth => {
  const empty: ModelOpsHealth = {
    avg_latency_ms: null,
    error_count: 0,
    last_outcome_at: null,
    request_count: 0,
    success_rate: null,
  };
  if (!entries?.length) return empty;
  let requests = 0;
  let errors = 0;
  let latencyWeighted = 0;
  entries.forEach((entry) => {
    requests += entry.health?.request_count || 0;
    errors += entry.health?.error_count || 0;
    if (entry.health?.avg_latency_ms && entry.health.request_count > 0) {
      latencyWeighted +=
        entry.health.avg_latency_ms * entry.health.request_count;
    }
  });
  if (requests <= 0) return empty;
  return {
    avg_latency_ms: latencyWeighted > 0 ? latencyWeighted / requests : null,
    error_count: errors,
    last_outcome_at: null,
    request_count: requests,
    success_rate: Math.max(0, (requests - errors) / requests),
  };
};

/** Blended cost basis for a pool, weighted by the routing weight actually in
 *  effect. Null when no source in the pool has a cost row — the tier card then
 *  shows "—" instead of a fabricated margin. */
export const poolCostBasis = (entries: ModelOpsPoolEntry[] | undefined) => {
  if (!entries?.length) {
    return { input: null, output: null, request: null, second: null };
  }
  const reduce = (
    field:
      | 'cost_input_per_mtok'
      | 'cost_output_per_mtok'
      | 'cost_request_usd'
      | 'cost_second_usd',
  ) => {
    let weightSum = 0;
    let valueSum = 0;
    entries.forEach((entry) => {
      if (!entry.enabled || entry.channel_status !== 1) return;
      const value = entry[field];
      if (value === null || value === undefined) return;
      // Match getRandomSatisfiedChannel exactly: it smooths every source by
      // +10 before the weighted random pick, including zero-weight sources.
      const weight = Math.max(0, entry.weight) + 10;
      weightSum += weight;
      valueSum += value * weight;
    });
    return weightSum > 0 ? valueSum / weightSum : null;
  };
  return {
    input: reduce('cost_input_per_mtok'),
    output: reduce('cost_output_per_mtok'),
    request: reduce('cost_request_usd'),
    second: reduce('cost_second_usd'),
  };
};

/** Gross margin against the blended cost basis, using output price weighted 1:1
 *  with input — the pool has no token-mix data, so this is an unweighted pair
 *  average and is labelled as an estimate in the UI. */
export const grossMargin = (
  sellInput: number | null | undefined,
  sellOutput: number | null | undefined,
  costInput: number | null,
  costOutput: number | null,
): number | null => {
  const pairs: Array<[number, number]> = [];
  if (sellInput != null && costInput != null)
    pairs.push([sellInput, costInput]);
  if (sellOutput != null && costOutput != null) {
    pairs.push([sellOutput, costOutput]);
  }
  if (!pairs.length) return null;
  const revenue = pairs.reduce((sum, [sell]) => sum + sell, 0);
  const cost = pairs.reduce((sum, [, value]) => sum + value, 0);
  if (revenue <= 0) return null;
  return (revenue - cost) / revenue;
};

export const marginClass = (margin: number) => {
  if (margin < 0) return 'model-ops__margin--negative';
  if (margin < 0.1) return 'model-ops__margin--thin';
  return '';
};

/** Newest active row per (model, lane); the sell-price table is append-only and
 *  versioned, so the first match in the API's ordering wins. */
/** Index sell prices by model and lane.
 *
 *  The lane is read as written, not folded onto 稳定. Lanes are a registry an
 *  operator adds to now, and the old `=== 'cheap' ? 'cheap' : 'direct'` shape
 *  filed every other lane's row under `direct` — so a third lane's price could
 *  be displayed as the stable price, and become the baseline a stable-price
 *  edit starts from. A lane this page does not render is simply absent. */
export const indexSellPrices = (rows: SellPriceRow[]) => {
  const map = new Map<string, SellPriceRow>();
  rows.forEach((row) => {
    const lane = normalizeLaneSlug(row.channel_group);
    const key = `${row.model_name}:${lane}`;
    if (!map.has(key)) map.set(key, row);
  });
  return map;
};

/** Lane slug → the name set in 线路设置. Empty until the registry loads. */
export type LaneNames = Record<string, string>;

export const laneNamesOf = (
  lanes: readonly { name?: string; slug: string }[],
): LaneNames =>
  Object.fromEntries(
    lanes
      .filter((lane) => lane.name?.trim())
      .map((lane) => [lane.slug, String(lane.name).trim()]),
  );

/* A registry name that already says "lane" (Agent 专线) is used as it is;
   any other (稳定) gets the locale's "{{name}}线路". */
const NAMES_A_LANE = /线|線|lane|レーン/i;

/** A lane as a heading reads it: 稳定线路, Agent 专线. */
export function laneTitle(slug: string, names: LaneNames, t: TFunction) {
  const name = names[slug];
  if (name) {
    return NAMES_A_LANE.test(name)
      ? name
      : t(`${ns}.price.laneName`, { defaultValue: '{{name}}线路', name });
  }
  if (slug === 'direct') {
    return t(`${ns}.price.stableLane`, { defaultValue: '稳定线路' });
  }
  if (slug === 'cheap') {
    return t(`${ns}.price.agentLane`, { defaultValue: 'Agent 专线' });
  }
  return t(`${ns}.price.laneName`, {
    defaultValue: '{{name}}线路',
    name: slug,
  });
}

/** A lane as a row label reads it: the registry name alone. */
export function laneShortName(slug: string, names: LaneNames, t: TFunction) {
  if (names[slug]) return names[slug];
  if (slug === 'direct')
    return t(`${ns}.tier.stable`, { defaultValue: '稳定' });
  if (slug === 'cheap') return t(`${ns}.tier.cheap`, { defaultValue: 'Agent' });
  return slug;
}

/* The router adds 10 to every weight before its weighted pick (ability.go and
   relay/router/priority.go), so a primary's real share of traffic is
   (weight + 10) over the sum of (weight + 10). The console shows and edits
   that share, never the raw weight. */
const ROUTER_WEIGHT_FLOOR = 10;

type Weighted = { weight: number };

/** A primary's share of its lane's traffic, 0..1. */
export const primaryShare = (primaries: Weighted[], entry: Weighted) => {
  const total = primaries.reduce(
    (sum, item) => sum + Math.max(0, item.weight) + ROUTER_WEIGHT_FLOOR,
    0,
  );
  return total > 0
    ? (Math.max(0, entry.weight) + ROUTER_WEIGHT_FLOOR) / total
    : 0;
};

/** Weights that make the router split traffic by these percentages. */
export const weightsForShares = (percents: number[]): number[] => {
  const shares = percents.map((value) => Math.max(1, value));
  const smallest = Math.min(...shares);
  const scale = Math.max(1, ROUTER_WEIGHT_FLOOR / smallest);
  return shares.map((value) =>
    Math.max(0, Math.round(value * scale) - ROUTER_WEIGHT_FLOOR),
  );
};

/** Even percentages that add up to 100. */
export const evenShares = (count: number): number[] => {
  if (count <= 0) return [];
  const base = Math.floor(100 / count);
  return Array.from({ length: count }, (_, index) =>
    index < 100 - base * count ? base + 1 : base,
  );
};
