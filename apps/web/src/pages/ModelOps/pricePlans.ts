/* 专属折扣 — price plans: a negotiated discount off the vendor's official
 * price that a set of customers share. Pure helpers only; the queries live in
 * usePricePlans.ts.
 *
 * The rule the server bills by (internal/model/price_plan.go and
 * controller.buildCatalogPlanPricing): one rule prices a request, the most
 * specific that applies — a model exception, then the model's vendor, then the
 * plan default — and the customer pays min(lane price, official × keep) per
 * field. A field with no official price takes the percentage off the lane
 * price instead. */
import type { TFunction } from 'i18next';

export type PlanLanes = 'all' | 'agent' | 'stable';

export type PricePlanRule = {
  id?: number;
  kind: 'model' | 'vendor';
  model_name?: string;
  pct: number;
  /** The vendor's public id, as `/api/pricing` lists vendors. */
  vendor_id?: string;
  vendor_name?: string;
};

export type PricePlan = {
  active: boolean;
  default_pct: number | null;
  ends_at: string | null;
  id: number;
  lanes: PlanLanes;
  member_count: number;
  name: string;
  note: string;
  rules: PricePlanRule[];
  starts_at: string | null;
};

export type PricePlanMember = {
  display_name: string;
  email: string;
  id: number;
  public_id: string;
  username: string;
};

export type PlanStatus = 'expired' | 'live' | 'off' | 'upcoming';

export const planStatus = (
  plan: Pick<PricePlan, 'active' | 'ends_at' | 'starts_at'>,
  now = Date.now(),
): PlanStatus => {
  if (!plan.active) return 'off';
  if (plan.starts_at && Date.parse(plan.starts_at) > now) return 'upcoming';
  if (plan.ends_at && Date.parse(plan.ends_at) <= now) return 'expired';
  return 'live';
};

const trimNumber = (value: number) => String(Number(value.toFixed(2)));

/** 40 → "60%": what a discount leaves of the official price. */
export const keepLabel = (pct: number | null | undefined) =>
  pct == null ? '—' : `${trimNumber(100 - pct)}%`;

/* ---- editor draft ------------------------------------------------------- */

/* The editor types every rate as a share of the official price (官方价的
   90%), the way the 折扣 page reads them; the server stores the discount
   (pct = 100 − share). A share of 100 means "the standard price": a rule
   with pct 0, or no default at all. */

export type VendorRuleDraft = {
  keep: string;
  vendor_id: string;
  vendor_name: string;
};

export type ModelRuleDraft = { keep: string; model_name: string };

export type PlanDraft = {
  active: boolean;
  defaultKeep: string;
  endsAt: string;
  lanes: PlanLanes;
  models: ModelRuleDraft[];
  name: string;
  note: string;
  startsAt: string;
  vendors: VendorRuleDraft[];
};

export const emptyDraft = (): PlanDraft => ({
  active: true,
  defaultKeep: '',
  endsAt: '',
  lanes: 'stable',
  models: [],
  name: '',
  note: '',
  startsAt: '',
  vendors: [],
});

const keepText = (pct: number | null | undefined) =>
  pct == null ? '' : trimNumber(100 - pct);

export const draftFromPlan = (plan: PricePlan): PlanDraft => ({
  active: plan.active,
  defaultKeep: keepText(plan.default_pct),
  endsAt: plan.ends_at ?? '',
  lanes: plan.lanes || 'stable',
  models: plan.rules
    .filter((rule) => rule.kind === 'model')
    .map((rule) => ({
      keep: keepText(rule.pct),
      model_name: rule.model_name ?? '',
    })),
  name: plan.name,
  note: plan.note ?? '',
  startsAt: plan.starts_at ?? '',
  vendors: plan.rules
    .filter((rule) => rule.kind === 'vendor')
    .map((rule) => ({
      keep: keepText(rule.pct),
      vendor_id: rule.vendor_id ?? '',
      vendor_name: rule.vendor_name ?? rule.vendor_id ?? '',
    })),
});

/** A share of the official price the server can store: above 0, at most
 *  100 (the standard price). */
export const parseKeep = (value: string): number | null => {
  const trimmed = value.trim();
  if (!trimmed) return null;
  const number = Number(trimmed);
  return Number.isFinite(number) && number > 0 && number <= 100 ? number : null;
};

/** The discount a share stands for: 官方价的 60% → 40. */
const pctOfKeep = (value: string): number | null => {
  const keep = parseKeep(value);
  return keep == null ? null : Number((100 - keep).toFixed(4));
};

export type DraftProblem =
  | 'dates'
  | 'defaultKeep'
  | 'modelKeep'
  | 'name'
  | 'vendorKeep';

export const draftProblems = (draft: PlanDraft): DraftProblem[] => {
  const problems: DraftProblem[] = [];
  if (!draft.name.trim()) problems.push('name');
  if (draft.defaultKeep.trim() && parseKeep(draft.defaultKeep) == null)
    problems.push('defaultKeep');
  if (draft.vendors.some((rule) => parseKeep(rule.keep) == null))
    problems.push('vendorKeep');
  if (draft.models.some((rule) => parseKeep(rule.keep) == null))
    problems.push('modelKeep');
  if (
    draft.startsAt &&
    draft.endsAt &&
    Date.parse(draft.endsAt) <= Date.parse(draft.startsAt)
  )
    problems.push('dates');
  return problems;
};

export const payloadFromDraft = (draft: PlanDraft) => ({
  active: draft.active,
  // 官方价的 100% is no default at all.
  default_pct: pctOfKeep(draft.defaultKeep) || null,
  ends_at: draft.endsAt || null,
  lanes: draft.lanes,
  name: draft.name.trim(),
  note: draft.note.trim(),
  rules: [
    ...draft.vendors.map((rule) => ({
      kind: 'vendor' as const,
      pct: pctOfKeep(rule.keep) ?? 0,
      vendor_id: rule.vendor_id,
    })),
    ...draft.models.map((rule) => ({
      kind: 'model' as const,
      model_name: rule.model_name,
      pct: pctOfKeep(rule.keep) ?? 0,
    })),
  ],
  starts_at: draft.startsAt || null,
});

const sameDate = (left: string, right: string) =>
  (left ? Date.parse(left) : 0) === (right ? Date.parse(right) : 0);

const sameKeep = (left: string, right: string) =>
  left.trim() === right.trim() ||
  (parseKeep(left) != null && parseKeep(left) === parseKeep(right));

/** How many things the save bar would write: each changed field and each
 *  rule added, removed or re-priced counts once. */
export const countChanges = (draft: PlanDraft, initial: PlanDraft) => {
  let count = 0;
  if (draft.name.trim() !== initial.name.trim()) count += 1;
  if (draft.note.trim() !== initial.note.trim()) count += 1;
  if (!sameDate(draft.startsAt, initial.startsAt)) count += 1;
  if (!sameDate(draft.endsAt, initial.endsAt)) count += 1;
  if (draft.lanes !== initial.lanes) count += 1;
  if (draft.active !== initial.active) count += 1;
  if (!sameKeep(draft.defaultKeep, initial.defaultKeep)) count += 1;
  const diff = <T>(
    next: T[],
    before: T[],
    keyOf: (item: T) => string,
    keepOf: (item: T) => string,
  ) => {
    const was = new Map(before.map((item) => [keyOf(item), keepOf(item)]));
    const now = new Map(next.map((item) => [keyOf(item), keepOf(item)]));
    let changed = 0;
    now.forEach((keep, key) => {
      if (!was.has(key) || !sameKeep(keep, was.get(key) ?? '')) changed += 1;
    });
    was.forEach((_, key) => {
      if (!now.has(key)) changed += 1;
    });
    return changed;
  };
  count += diff(
    draft.vendors,
    initial.vendors,
    (rule) => rule.vendor_id,
    (rule) => rule.keep,
  );
  count += diff(
    draft.models,
    initial.models,
    (rule) => rule.model_name,
    (rule) => rule.keep,
  );
  return count;
};

/* ---- preview ------------------------------------------------------------ */

export type PriceLane = 'agent' | 'stable';

/** One model's prices on one lane, in its own unit: per 1M input tokens, per
 *  request or per second. */
export type LanePrice = {
  /** What the main channel costs us, in the same unit; null when unknown. */
  cost: number | null;
  /** Fields with an official price take official × share; others come off
   *  the lane price. Only per-token input has one. */
  perToken: boolean;
  standard: number;
};

/** A model as the 折扣 pages price it: both lanes' standard prices and the
 *  main channel's cost, from /api/price-plans/standard and /costs. */
export type PriceBookRow = {
  lanes: Partial<Record<PriceLane, LanePrice>>;
  model_name: string;
  official: number | null;
  vendor_id?: string;
  vendor_name?: string;
};

export type RuleHit = {
  kind: 'default' | 'model' | 'vendor';
  pct: number;
  subject: string;
};

/** The one rule of the draft that prices this model, or null. */
export const resolveRule = (
  draft: PlanDraft,
  row: Pick<PriceBookRow, 'model_name' | 'vendor_id'>,
): RuleHit | null => {
  const model = draft.models.find((rule) => rule.model_name === row.model_name);
  const modelPct = model ? pctOfKeep(model.keep) : null;
  if (model && modelPct != null)
    return { kind: 'model', pct: modelPct, subject: model.model_name };
  const vendor = row.vendor_id
    ? draft.vendors.find((rule) => rule.vendor_id === row.vendor_id)
    : undefined;
  const vendorPct = vendor ? pctOfKeep(vendor.keep) : null;
  if (vendor && vendorPct != null)
    return { kind: 'vendor', pct: vendorPct, subject: vendor.vendor_name };
  const fallback = pctOfKeep(draft.defaultKeep);
  if (fallback) return { kind: 'default', pct: fallback, subject: '' };
  return null;
};

const planLanes = (lanes: PlanLanes): PriceLane[] =>
  lanes === 'all' ? ['stable', 'agent'] : [lanes];

/** (price − cost) / price, or null when either is unknown. */
export const marginOf = (price: number | null, cost: number | null) =>
  price != null && price > 0 && cost != null ? (price - cost) / price : null;

export type PreviewRow = {
  cost: number | null;
  hit: RuleHit | null;
  lane: PriceLane;
  margin: number | null;
  /** What a member pays; the standard price when no rule reaches it. */
  mine: number;
  model: string;
  official: number | null;
  standard: number;
};

/** What a member pays on one lane: min(lane, official × share), or the lane
 *  price less the discount where there is no official price. A rule at 0
 *  keeps the standard price. */
export const previewRow = (
  draft: PlanDraft,
  row: PriceBookRow,
  lane: PriceLane,
): PreviewRow | null => {
  const price = row.lanes[lane];
  if (!price) return null;
  const hit = resolveRule(draft, row);
  let mine = price.standard;
  if (hit && hit.pct > 0) {
    const keep = 1 - hit.pct / 100;
    mine =
      price.perToken && row.official != null
        ? Math.min(price.standard, row.official * keep)
        : price.standard * keep;
  }
  return {
    cost: price.cost,
    hit,
    lane,
    margin: marginOf(mine, price.cost),
    mine,
    model: row.model_name,
    official: price.perToken ? row.official : null,
    standard: price.standard,
  };
};

/** Rows worth previewing: models a rule names first, then their vendors'
 *  models, then (with a default) the rest, each on every lane the plan
 *  covers. */
export const previewRows = (
  draft: PlanDraft,
  rows: PriceBookRow[],
  limit = 6,
): { rows: PreviewRow[]; total: number } => {
  const rank = (row: PriceBookRow) => {
    const hit = resolveRule(draft, row);
    if (!hit) return 3;
    return hit.kind === 'model' ? 0 : hit.kind === 'vendor' ? 1 : 2;
  };
  const priced = rows
    .map((row, index) => ({ index, rank: rank(row), row }))
    .sort((a, b) => a.rank - b.rank || a.index - b.index)
    .flatMap(({ row }) =>
      planLanes(draft.lanes).map((lane) => previewRow(draft, row, lane)),
    )
    .filter((row): row is PreviewRow => row != null);
  const hits = priced.filter((row) => row.hit);
  // A row priced under cost leads: that is what the preview is for.
  const shown = (hits.length ? hits : priced)
    .map((row, index) => ({ index, row }))
    .sort((a, b) => {
      const lossA = Math.min(a.row.margin ?? 0, 0);
      const lossB = Math.min(b.row.margin ?? 0, 0);
      return lossA - lossB || a.index - b.index;
    })
    .map(({ row }) => row);
  const models = new Set(shown.map((row) => row.model));
  const listed = shown.slice(0, limit);
  const listedModels = new Set(listed.map((row) => row.model));
  return { rows: listed, total: models.size - listedModels.size };
};

/** The lowest margin a set of prices leaves, and where. */
export type LowestMargin = {
  lane: PriceLane;
  margin: number;
  model: string;
} | null;

const lowest = (rows: (PreviewRow | null)[]): LowestMargin =>
  rows.reduce<LowestMargin>((low, row) => {
    if (!row || row.margin == null) return low;
    return !low || row.margin < low.margin
      ? { lane: row.lane, margin: row.margin, model: row.model }
      : low;
  }, null);

/** A plan's lowest margin over the models it prices, on the lanes it covers. */
export const planLowestMargin = (plan: PricePlan, rows: PriceBookRow[]) => {
  const draft = draftFromPlan(plan);
  return lowest(
    rows.flatMap((row) =>
      resolveRule(draft, row)
        ? planLanes(plan.lanes).map((lane) => previewRow(draft, row, lane))
        : [],
    ),
  );
};

/** A lane's lowest margin at its standard prices. */
export const standardLowestMargin = (lane: PriceLane, rows: PriceBookRow[]) =>
  lowest(rows.map((row) => previewRow(emptyDraft(), row, lane)));

export const formatUsd = (value: number | null) => {
  if (value == null) return '—';
  if (value === 0) return '$0';
  if (value < 0.01) return `$${Number(value.toPrecision(2))}`;
  if (value < 1) {
    // Three significant digits, never fewer than two decimals: $0.975, $0.30.
    const digits = String(Number(value.toPrecision(3))).split('.')[1] ?? '';
    return `$${value.toFixed(Math.max(2, digits.length))}`;
  }
  return `$${value.toFixed(2)}`;
};

/** Models per vendor, keyed by the vendor's public id. */
export const vendorModelCounts = (rows: PriceBookRow[]) => {
  const counts = new Map<string, number>();
  rows.forEach((row) => {
    if (!row.vendor_id) return;
    counts.set(row.vendor_id, (counts.get(row.vendor_id) ?? 0) + 1);
  });
  return counts;
};

/** How many rules of a kind and the shares they leave: "4 条 · 60–80%". */
export const ruleSpan = (
  rules: PricePlanRule[],
  kind: PricePlanRule['kind'],
) => {
  const keeps = rules
    .filter((rule) => rule.kind === kind)
    .map((rule) => 100 - rule.pct);
  if (!keeps.length) return { count: 0, range: '' };
  const min = Math.min(...keeps);
  const max = Math.max(...keeps);
  return {
    count: keeps.length,
    range:
      min === max
        ? `${trimNumber(min)}%`
        : `${trimNumber(min)}–${trimNumber(max)}%`,
  };
};

/** A date input's value (YYYY-MM-DD) to the instant the plan switches:
 *  local midnight of that day. */
export const dateToIso = (date?: Date) =>
  date
    ? new Date(
        date.getFullYear(),
        date.getMonth(),
        date.getDate(),
      ).toISOString()
    : '';

export const isoToDate = (iso: string) => (iso ? new Date(iso) : undefined);

/* A plan ends *before* ends_at, so "至 12-31" is stored as the midnight that
   opens 1 月 1 日 and read back one millisecond earlier. */
export const endDateToIso = (date?: Date) =>
  date
    ? new Date(
        date.getFullYear(),
        date.getMonth(),
        date.getDate() + 1,
      ).toISOString()
    : '';

export const endIsoToDate = (iso: string | null | undefined) =>
  iso ? new Date(Date.parse(iso) - 1) : undefined;

export const formatEndDay = (iso: string | null | undefined) =>
  iso ? formatDay(new Date(Date.parse(iso) - 1).toISOString()) : '';

const formatDay = (iso: string | null | undefined) => {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
};

export const laneLabel = (t: TFunction, lanes: PlanLanes) =>
  lanes === 'all'
    ? t('page.console.modelOps.plans.lanes.all', { defaultValue: '全部线路' })
    : lanes === 'agent'
      ? t('page.console.modelOps.plans.lanes.agent', {
          defaultValue: '仅 Agent 专线',
        })
      : t('page.console.modelOps.plans.lanes.stable', {
          defaultValue: '仅稳定',
        });

/** 稳定线路 / Agent 专线 */
export const laneName = (t: TFunction, lane: PriceLane) =>
  lane === 'stable'
    ? t('page.console.plaza.lane.stableFull', { defaultValue: '稳定线路' })
    : t('page.console.plaza.lane.agentFull', { defaultValue: 'Agent 专线' });
