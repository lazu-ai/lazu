import { grossMargin } from './formatters';
import { officialPerMtok } from './ratioPricing';
import type { SellPriceRow } from './sellPrices';

/** Official long-context tier on a catalog model row. */
export type CatalogContextTier = {
  cache_read_per_mtok?: number;
  cache_write_12h_per_mtok?: number;
  cache_write_1h_per_mtok?: number;
  cache_write_30m_per_mtok?: number;
  cache_write_5m_per_mtok?: number;
  input_per_mtok?: number;
  output_per_mtok?: number;
  threshold?: number;
};

/** Catalog record shape returned by `/api/models/search`. */
export type CatalogModelRecord = {
  model_name: string;
  official_cache_read_per_mtok?: number;
  official_cache_write_per_mtok?: number;
  official_context_tier?: CatalogContextTier | null;
  official_input_price?: number;
  official_output_price?: number;
};

/** Official list price resolved in USD per million tokens. */
type OfficialModelPrice = {
  cacheRead: number | null;
  cacheWrite5m: number | null;
  input: number | null;
  output: number | null;
  tierCacheRead: number | null;
  tierCacheWrite1h: number | null;
  tierCacheWrite5m: number | null;
  tierInput: number | null;
  tierOutput: number | null;
  tierThreshold: number;
};

/** Serialized row of `model.ProviderCostPrice` on `/api/channel/`. */
export type ProviderCostRow = Record<string, unknown> & {
  cache_read_per_mtok?: number | null;
  cache_write_1h_per_mtok?: number | null;
  cache_write_5m_per_mtok?: number | null;
  context_tier_cache_read_per_mtok?: number | null;
  context_tier_cache_write_1h_per_mtok?: number | null;
  context_tier_cache_write_5m_per_mtok?: number | null;
  context_tier_input_per_mtok?: number | null;
  context_tier_output_per_mtok?: number | null;
  context_tier_threshold?: number | null;
  input_per_mtok?: number | null;
  model_name?: string;
  output_per_mtok?: number | null;
  request_usd?: number | null;
  second_usd?: number | null;
  source?: string;
};

/** Per-model cost mode in the channel dialog:
 *  - `inherit`: no model-level override row; uses channel default discount.
 *  - `ratio`: model-level percent of official list price (`source: 'ratio'`).
 *  - `fixed`: model-level explicit per-parameter rates (`source: 'manual'`). */
export type ModelCostMode = 'fixed' | 'inherit' | 'ratio';

export type ModelCostDraft = {
  cacheRead: string;
  cacheWrite1h: string;
  cacheWrite5m: string;
  input: string;
  longInput: string;
  longOutput: string;
  mode: ModelCostMode;
  output: string;
  perCall: string;
  perSecond: string;
  percent: string;
};

type EffectiveModelCost = {
  cacheRead: number | null;
  cacheWrite5m: number | null;
  configured: boolean;
  inherited: boolean;
  input: number | null;
  mode: 'fixed' | 'ratio' | 'unset';
  output: number | null;
  perCall: number | null;
  perSecond: number | null;
  percent: number | null;
};

type ResolvedSellPrice = {
  cacheRead: number | null;
  cacheWrite5m: number | null;
  input: number | null;
  output: number | null;
  perCall: number | null;
  perSecond: number | null;
};

type SeriesPrefixGroup = {
  label: string;
  models: string[];
  prefix: string;
};

const DEFAULT_LONG_CONTEXT_THRESHOLD = 200_000;

export const roundCost = (value: number, digits = 6): number =>
  Math.round(value * 10 ** digits) / 10 ** digits;

const positiveOrNull = (value: unknown): number | null => {
  const num = Number(value);
  return Number.isFinite(num) && num > 0 ? num : null;
};

const nonNegativeOrNull = (value: unknown): number | null => {
  if (value === null || value === undefined || value === '') return null;
  const num = Number(String(value).trim());
  return Number.isFinite(num) && num >= 0 ? num : null;
};

const numText = (value: unknown): string => {
  const num = nonNegativeOrNull(value);
  return num == null ? '' : String(roundCost(num, 6));
};

export const emptyCostDraft = (
  mode: ModelCostMode = 'inherit',
): ModelCostDraft => ({
  cacheRead: '',
  cacheWrite1h: '',
  cacheWrite5m: '',
  input: '',
  longInput: '',
  longOutput: '',
  mode,
  output: '',
  perCall: '',
  perSecond: '',
  percent: '',
});

/** Extracts official list prices in USD per million tokens using the same
 *  `< 0.001` unit guard as `ratioPricing.ts` and the Go backend. */
export const officialDetailOf = (
  record: CatalogModelRecord | undefined,
): OfficialModelPrice | null => {
  if (!record) return null;
  const input = officialPerMtok(record.official_input_price);
  const output = officialPerMtok(record.official_output_price);
  const cacheRead = positiveOrNull(record.official_cache_read_per_mtok);
  const cacheWrite5m = positiveOrNull(record.official_cache_write_per_mtok);
  if (
    input == null &&
    output == null &&
    cacheRead == null &&
    cacheWrite5m == null
  ) {
    return null;
  }
  const tier = record.official_context_tier || undefined;
  return {
    cacheRead,
    cacheWrite5m,
    input,
    output,
    tierCacheRead: positiveOrNull(tier?.cache_read_per_mtok),
    tierCacheWrite1h: positiveOrNull(tier?.cache_write_1h_per_mtok),
    tierCacheWrite5m: positiveOrNull(tier?.cache_write_5m_per_mtok),
    tierInput: positiveOrNull(tier?.input_per_mtok),
    tierOutput: positiveOrNull(tier?.output_per_mtok),
    tierThreshold: Number(tier?.threshold) > 0 ? Number(tier?.threshold) : 0,
  };
};

/** Infers a model's editable draft from its persisted channel cost row. */
export const draftFromCostRow = (
  row: ProviderCostRow | undefined,
  official: OfficialModelPrice | null,
): ModelCostDraft => {
  if (!row) return emptyCostDraft('inherit');

  const input = nonNegativeOrNull(row.input_per_mtok);
  const output = nonNegativeOrNull(row.output_per_mtok);
  const ratioFromOfficial = (): number | null => {
    if (official?.input && input != null && input > 0) {
      return roundCost((input / official.input) * 100, 2);
    }
    if (official?.output && output != null && output > 0) {
      return roundCost((output / official.output) * 100, 2);
    }
    return null;
  };

  if (row.source === 'ratio') {
    const pct = ratioFromOfficial();
    if (pct != null && pct > 0) {
      return {
        ...emptyCostDraft('ratio'),
        percent: String(pct),
      };
    }
  }

  const storedRate = (value: unknown): string =>
    nonNegativeOrNull(value)?.toString() ?? '';
  return {
    cacheRead: storedRate(row.cache_read_per_mtok),
    cacheWrite1h: storedRate(row.cache_write_1h_per_mtok),
    cacheWrite5m: storedRate(row.cache_write_5m_per_mtok),
    input: storedRate(row.input_per_mtok),
    longInput: storedRate(row.context_tier_input_per_mtok),
    longOutput: storedRate(row.context_tier_output_per_mtok),
    mode: 'fixed',
    output: storedRate(row.output_per_mtok),
    perCall: storedRate(row.request_usd),
    perSecond: storedRate(row.second_usd),
    percent: ratioFromOfficial() != null ? String(ratioFromOfficial()) : '',
  };
};

/** Converts an inline editor draft cleanly when toggling between `ratio` and `fixed`. */
export const convertDraftMode = (
  draft: ModelCostDraft,
  nextMode: 'fixed' | 'ratio',
  official: OfficialModelPrice | null,
  defaultDiscountPct: number | null,
): ModelCostDraft => {
  if (nextMode === 'ratio') {
    const existingPct = positiveOrNull(draft.percent);
    if (existingPct != null) {
      return { ...draft, mode: 'ratio', percent: String(existingPct) };
    }
    const inputVal = positiveOrNull(draft.input);
    const outputVal = positiveOrNull(draft.output);
    let derived: number | null = null;
    if (official?.input && inputVal != null) {
      derived = roundCost((inputVal / official.input) * 100, 2);
    } else if (official?.output && outputVal != null) {
      derived = roundCost((outputVal / official.output) * 100, 2);
    } else if (defaultDiscountPct != null && defaultDiscountPct > 0) {
      derived = roundCost(defaultDiscountPct, 2);
    }
    return {
      ...draft,
      mode: 'ratio',
      percent: derived != null ? String(derived) : '',
    };
  }

  // Converting into `fixed`: prefill empty price fields from ratio or default discount.
  const hasAnyFixed = Boolean(
    draft.input ||
    draft.output ||
    draft.cacheRead ||
    draft.cacheWrite5m ||
    draft.perCall ||
    draft.perSecond,
  );
  if (draft.mode === 'fixed' || (hasAnyFixed && draft.mode !== 'ratio')) {
    return { ...draft, mode: 'fixed' };
  }
  const pct = positiveOrNull(draft.percent) ?? defaultDiscountPct;
  if (!official || !(pct && pct > 0)) {
    return { ...draft, mode: 'fixed' };
  }
  const factor = pct / 100;
  return {
    ...draft,
    cacheRead:
      official.cacheRead != null
        ? numText(official.cacheRead * factor)
        : draft.cacheRead,
    cacheWrite5m:
      official.cacheWrite5m != null
        ? numText(official.cacheWrite5m * factor)
        : draft.cacheWrite5m,
    input:
      official.input != null ? numText(official.input * factor) : draft.input,
    longInput:
      official.tierInput != null
        ? numText(official.tierInput * factor)
        : draft.longInput,
    longOutput:
      official.tierOutput != null
        ? numText(official.tierOutput * factor)
        : draft.longOutput,
    mode: 'fixed',
    output:
      official.output != null
        ? numText(official.output * factor)
        : draft.output,
  };
};

/** Checks whether a draft has valid, persistable cost input. */
export const isDraftValid = (
  draft: ModelCostDraft,
  official: OfficialModelPrice | null,
): boolean => {
  if (draft.mode === 'inherit') return true;
  if (draft.mode === 'ratio') {
    const pct = positiveOrNull(draft.percent);
    return Boolean(
      pct && pct > 0 && official && (official.input || official.output),
    );
  }
  const fields = [
    draft.input,
    draft.output,
    draft.cacheRead,
    draft.cacheWrite5m,
    draft.cacheWrite1h,
    draft.longInput,
    draft.longOutput,
    draft.perCall,
    draft.perSecond,
  ];
  let hasAtLeastOne = false;
  for (const raw of fields) {
    const trimmed = raw.trim();
    if (!trimmed) continue;
    const parsed = nonNegativeOrNull(trimmed);
    if (parsed == null) return false;
    hasAtLeastOne = true;
  }
  return hasAtLeastOne;
};

/** Builds the `ProviderCostPrice` payload row to send on channel save.
 *  Returns `null` when the model inherits the channel default discount. */
export const costRowFromDraft = (
  modelName: string,
  draft: ModelCostDraft,
  official: OfficialModelPrice | null,
  previous?: ProviderCostRow,
): ProviderCostRow | null => {
  if (draft.mode === 'inherit') return null;

  // Carry over untouched non-token pricing fields (e.g. image/video pricing) from previous row.
  const preserved: ProviderCostRow = {};
  if (previous) {
    for (const key of [
      'provider',
      'image_pricing',
      'video_pricing',
      'audio_input_per_mtok',
      'audio_output_per_mtok',
      'image_input_per_mtok',
      'image_output_per_mtok',
      'cache_write_30m_per_mtok',
      'cache_write_12h_per_mtok',
    ] as const) {
      if (previous[key] !== undefined && previous[key] !== null) {
        preserved[key] = previous[key];
      }
    }
  }

  if (draft.mode === 'ratio') {
    const pct = positiveOrNull(draft.percent);
    if (!pct || !official) return null;
    const factor = pct / 100;
    const row: ProviderCostRow = {
      ...preserved,
      model_name: modelName,
      source: 'ratio',
    };
    if (official.input != null)
      row.input_per_mtok = roundCost(official.input * factor, 6);
    if (official.output != null)
      row.output_per_mtok = roundCost(official.output * factor, 6);
    if (official.cacheRead != null) {
      row.cache_read_per_mtok = roundCost(official.cacheRead * factor, 6);
    }
    if (official.cacheWrite5m != null) {
      row.cache_write_5m_per_mtok = roundCost(
        official.cacheWrite5m * factor,
        6,
      );
    }
    if (official.tierThreshold > 0) {
      let hasTier = false;
      if (official.tierInput != null) {
        row.context_tier_input_per_mtok = roundCost(
          official.tierInput * factor,
          6,
        );
        hasTier = true;
      }
      if (official.tierOutput != null) {
        row.context_tier_output_per_mtok = roundCost(
          official.tierOutput * factor,
          6,
        );
        hasTier = true;
      }
      if (official.tierCacheRead != null) {
        row.context_tier_cache_read_per_mtok = roundCost(
          official.tierCacheRead * factor,
          6,
        );
        hasTier = true;
      }
      if (official.tierCacheWrite5m != null) {
        row.context_tier_cache_write_5m_per_mtok = roundCost(
          official.tierCacheWrite5m * factor,
          6,
        );
        hasTier = true;
      }
      if (official.tierCacheWrite1h != null) {
        row.context_tier_cache_write_1h_per_mtok = roundCost(
          official.tierCacheWrite1h * factor,
          6,
        );
        hasTier = true;
      }
      if (hasTier) row.context_tier_threshold = official.tierThreshold;
    }
    return row;
  }

  const input = nonNegativeOrNull(draft.input);
  const output = nonNegativeOrNull(draft.output);
  const cacheRead = nonNegativeOrNull(draft.cacheRead);
  const cacheWrite5m = nonNegativeOrNull(draft.cacheWrite5m);
  const cacheWrite1h = nonNegativeOrNull(draft.cacheWrite1h);
  const longInput = nonNegativeOrNull(draft.longInput);
  const longOutput = nonNegativeOrNull(draft.longOutput);
  const perCall = nonNegativeOrNull(draft.perCall);
  const perSecond = nonNegativeOrNull(draft.perSecond);

  if (
    input == null &&
    output == null &&
    cacheRead == null &&
    cacheWrite5m == null &&
    cacheWrite1h == null &&
    longInput == null &&
    longOutput == null &&
    perCall == null &&
    perSecond == null
  ) {
    return null;
  }

  const row: ProviderCostRow = {
    ...preserved,
    model_name: modelName,
    source: 'manual',
  };
  if (input != null) row.input_per_mtok = input;
  if (output != null) row.output_per_mtok = output;
  if (cacheRead != null) row.cache_read_per_mtok = cacheRead;
  if (cacheWrite5m != null) row.cache_write_5m_per_mtok = cacheWrite5m;
  if (cacheWrite1h != null) row.cache_write_1h_per_mtok = cacheWrite1h;
  if (perCall != null) row.request_usd = perCall;
  if (perSecond != null) row.second_usd = perSecond;

  const longCacheFields = [
    'context_tier_cache_read_per_mtok',
    'context_tier_cache_write_5m_per_mtok',
    'context_tier_cache_write_30m_per_mtok',
    'context_tier_cache_write_1h_per_mtok',
    'context_tier_cache_write_12h_per_mtok',
  ] as const;
  for (const field of longCacheFields) {
    const value = previous?.[field];
    if (typeof value === 'number') row[field] = value;
  }
  if (
    longInput != null ||
    longOutput != null ||
    longCacheFields.some((field) => row[field] != null)
  ) {
    const prevThreshold = Number(previous?.context_tier_threshold) || 0;
    row.context_tier_threshold =
      prevThreshold > 0
        ? prevThreshold
        : official?.tierThreshold && official.tierThreshold > 0
          ? official.tierThreshold
          : DEFAULT_LONG_CONTEXT_THRESHOLD;
    if (longInput != null) row.context_tier_input_per_mtok = longInput;
    if (longOutput != null) row.context_tier_output_per_mtok = longOutput;
  }

  return row;
};

/** Resolves effective cost figures for table display and margin calculations. */
export const effectiveCostOf = (
  draft: ModelCostDraft,
  official: OfficialModelPrice | null,
  defaultDiscountPct: number | null,
): EffectiveModelCost => {
  if (draft.mode === 'ratio') {
    const pct = positiveOrNull(draft.percent);
    if (
      pct != null &&
      official &&
      (official.input != null || official.output != null)
    ) {
      const factor = pct / 100;
      return {
        cacheRead:
          official.cacheRead != null
            ? roundCost(official.cacheRead * factor, 4)
            : null,
        cacheWrite5m:
          official.cacheWrite5m != null
            ? roundCost(official.cacheWrite5m * factor, 4)
            : null,
        configured: true,
        inherited: false,
        input:
          official.input != null ? roundCost(official.input * factor, 4) : null,
        mode: 'ratio',
        output:
          official.output != null
            ? roundCost(official.output * factor, 4)
            : null,
        perCall: null,
        perSecond: null,
        percent: pct,
      };
    }
    return {
      cacheRead: null,
      cacheWrite5m: null,
      configured: false,
      inherited: false,
      input: null,
      mode: 'unset',
      output: null,
      perCall: null,
      perSecond: null,
      percent: null,
    };
  }

  if (draft.mode === 'fixed') {
    const input = nonNegativeOrNull(draft.input);
    const output = nonNegativeOrNull(draft.output);
    const cacheRead = nonNegativeOrNull(draft.cacheRead);
    const cacheWrite5m = nonNegativeOrNull(draft.cacheWrite5m);
    const perCall = nonNegativeOrNull(draft.perCall);
    const perSecond = nonNegativeOrNull(draft.perSecond);
    const configured =
      input != null ||
      output != null ||
      cacheRead != null ||
      cacheWrite5m != null ||
      perCall != null ||
      perSecond != null;
    return {
      cacheRead,
      cacheWrite5m,
      configured,
      inherited: false,
      input,
      mode: configured ? 'fixed' : 'unset',
      output,
      perCall,
      perSecond,
      percent: null,
    };
  }

  // Inherit channel default discount when configured and official list price exists.
  if (
    defaultDiscountPct != null &&
    defaultDiscountPct > 0 &&
    official &&
    (official.input != null || official.output != null)
  ) {
    const factor = defaultDiscountPct / 100;
    return {
      cacheRead:
        official.cacheRead != null
          ? roundCost(official.cacheRead * factor, 4)
          : null,
      cacheWrite5m:
        official.cacheWrite5m != null
          ? roundCost(official.cacheWrite5m * factor, 4)
          : null,
      configured: true,
      inherited: true,
      input:
        official.input != null ? roundCost(official.input * factor, 4) : null,
      mode: 'ratio',
      output:
        official.output != null ? roundCost(official.output * factor, 4) : null,
      perCall: null,
      perSecond: null,
      percent: defaultDiscountPct,
    };
  }

  return {
    cacheRead: null,
    cacheWrite5m: null,
    configured: false,
    inherited: true,
    input: null,
    mode: 'unset',
    output: null,
    perCall: null,
    perSecond: null,
    percent: null,
  };
};

/** Resolves lane sell prices from `/api/pricing/sell_prices`, falling back to
 *  official list price × lane default ratio when sell-price rows are absent. */
export const sellPriceForModel = (
  sellRow: SellPriceRow | undefined,
  official: OfficialModelPrice | null,
  laneRatio: number,
): ResolvedSellPrice => {
  if (sellRow) {
    const ratio =
      sellRow.follow_official &&
      sellRow.price_ratio != null &&
      sellRow.price_ratio > 0
        ? sellRow.price_ratio
        : laneRatio > 0
          ? laneRatio
          : 100;
    const factor = ratio / 100;
    const pick = (rowVal: number | null | undefined, offVal: number | null) => {
      if (rowVal != null && Number.isFinite(rowVal)) return rowVal;
      if (sellRow.follow_official && offVal != null)
        return roundCost(offVal * factor, 4);
      return null;
    };
    return {
      cacheRead: pick(sellRow.cache_read_per_mtok, official?.cacheRead ?? null),
      cacheWrite5m: pick(
        sellRow.cache_write_5m_per_mtok,
        official?.cacheWrite5m ?? null,
      ),
      input: pick(sellRow.input_per_mtok, official?.input ?? null),
      output: pick(sellRow.output_per_mtok, official?.output ?? null),
      perCall: nonNegativeOrNull(sellRow.request_usd),
      perSecond: nonNegativeOrNull(sellRow.second_usd),
    };
  }
  if (!official) {
    return {
      cacheRead: null,
      cacheWrite5m: null,
      input: null,
      output: null,
      perCall: null,
      perSecond: null,
    };
  }
  const factor = (laneRatio > 0 ? laneRatio : 100) / 100;
  return {
    cacheRead:
      official.cacheRead != null
        ? roundCost(official.cacheRead * factor, 4)
        : null,
    cacheWrite5m:
      official.cacheWrite5m != null
        ? roundCost(official.cacheWrite5m * factor, 4)
        : null,
    input:
      official.input != null ? roundCost(official.input * factor, 4) : null,
    output:
      official.output != null ? roundCost(official.output * factor, 4) : null,
    perCall: null,
    perSecond: null,
  };
};

export const fieldMarginRatio = (
  sell: number | null,
  cost: number | null,
): number | null => {
  if (sell == null || !(sell > 0) || cost == null || !Number.isFinite(cost)) {
    return null;
  }
  return (sell - cost) / sell;
};

export const headlineMarginRatio = (
  sell: ResolvedSellPrice,
  cost: EffectiveModelCost,
): number | null => {
  if (!cost.configured) return null;
  if (cost.input != null || cost.output != null) {
    return grossMargin(sell.input, sell.output, cost.input, cost.output);
  }
  if (cost.perCall != null && sell.perCall != null && sell.perCall > 0) {
    return (sell.perCall - cost.perCall) / sell.perCall;
  }
  if (cost.perSecond != null && sell.perSecond != null && sell.perSecond > 0) {
    return (sell.perSecond - cost.perSecond) / sell.perSecond;
  }
  return null;
};

export const formatUsdShort = (value: number | null | undefined): string => {
  if (value == null || !Number.isFinite(value)) return '—';
  if (value === 0) return '$0';
  if (value < 0.1) {
    return `$${value.toFixed(4).replace(/0+$/, '').replace(/\.$/, '')}`;
  }
  const rounded = Math.round(value * 100) / 100;
  if (Math.abs(rounded - Math.round(rounded)) < 1e-9) {
    return `$${Math.round(rounded)}`;
  }
  return `$${rounded.toFixed(2)}`;
};

export const formatUsdFixed2 = (value: number | null | undefined): string => {
  if (value == null || !Number.isFinite(value)) return '—';
  if (value > 0 && value < 0.01) {
    return `$${value.toFixed(4).replace(/0+$/, '').replace(/\.$/, '')}`;
  }
  return `$${value.toFixed(2)}`;
};

export const formatMarginPct = (ratio: number | null): string => {
  if (ratio == null || !Number.isFinite(ratio)) return '—';
  const pct = ratio * 100;
  if (pct < 0) return `▼ ${pct.toFixed(1)}%`;
  return `+${pct.toFixed(1)}%`;
};

export const marginTone = (
  ratio: number | null,
): 'bad' | 'muted' | 'ok' | 'warn' => {
  if (ratio == null || !Number.isFinite(ratio)) return 'muted';
  if (ratio < 0) return 'bad';
  if (ratio < 0.1) return 'warn';
  return 'ok';
};

export const formatContextThreshold = (threshold: number): string => {
  const effective = threshold > 0 ? threshold : DEFAULT_LONG_CONTEXT_THRESHOLD;
  if (effective >= 1_000_000) {
    return `>${roundCost(effective / 1_000_000, 1)}M`;
  }
  return `>${Math.round(effective / 1_000)}K`;
};

/** Groups enabled models into up to 3 common series prefixes (e.g. `gpt-6*`, `claude-*`)
 *  when at least 2 models share a prefix, for one-click batch selection. */
export const detectSeriesPrefixes = (
  models: readonly string[],
  maxGroups = 3,
): SeriesPrefixGroup[] => {
  const buckets = new Map<string, string[]>();
  for (const name of models) {
    const lower = name.toLowerCase();
    // Match prefix like `gpt-6`, `claude-sonnet`, `gemini-2.5`, or leading family token.
    const match = lower.match(/^([a-z]+-\d+|[a-z]+-[a-z]+|[a-z]+)/);
    const rawPrefix = match?.[1] || '';
    if (!rawPrefix) continue;
    const list = buckets.get(rawPrefix) || [];
    list.push(name);
    buckets.set(rawPrefix, list);
  }
  return [...buckets.entries()]
    .filter(([, list]) => list.length >= 2)
    .sort((a, b) => b[1].length - a[1].length || a[0].localeCompare(b[0]))
    .slice(0, maxGroups)
    .map(([prefix, list]) => ({
      label: `${prefix}*`,
      models: list,
      prefix,
    }));
};
