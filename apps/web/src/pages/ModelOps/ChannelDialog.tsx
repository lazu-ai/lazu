import { useQuery } from '@tanstack/react-query';
import { useEffect, useId, useRef, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  convertDraftMode,
  costRowFromDraft,
  detectSeriesPrefixes,
  draftFromCostRow,
  effectiveCostOf,
  emptyCostDraft,
  fieldMarginRatio,
  formatContextThreshold,
  formatMarginPct,
  formatUsdFixed2,
  formatUsdShort,
  headlineMarginRatio,
  isDraftValid,
  marginTone,
  officialDetailOf,
  roundCost,
  sellPriceForModel,
  type CatalogModelRecord,
  type ModelCostDraft,
  type ProviderCostRow,
} from './channelCost';
import {
  ChannelQuotaPacingSection,
  type ChannelLimitDraft,
} from './ChannelQuotaPacingSection';
import { indexSellPrices } from './formatters';
import {
  DEFAULT_QUOTA_PACING,
  normalizeQuotaPacing,
  serializeQuotaPacing,
  type QuotaPacingConfig,
} from './quotaPacing';
import { Button } from '../../components/ui/button';
import { Checkbox } from '../../components/ui/checkbox';
import { Input } from '../../components/ui/input';
import { ModalFrame, ModalTitle } from '../../components/ui/modal';
import { Select } from '../../components/ui/select';
import { API } from '../../helpers/api';
import { isRoot } from '../../helpers/utils';
import {
  videoMaxMiB,
  setVideoMaxMiB,
} from '../../hooks/channels/source-overrides';
import {
  getDefaultChannelFormValues,
  useChannelDetailQuery,
  type ChannelFormValues,
  type useChannelsQuery,
} from '../../hooks/channels/useChannelsQuery';
import {
  useModelOpsSellPricesQuery,
  type ModelOpsSource,
} from '../../hooks/models/useModelOpsQuery';
import { unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';
import type { ChannelLane } from '../../hooks/models/useModelOpsDimensions';

const ns = 'page.console.modelOps.supply.dialog';
const prNs = 'pricing';

type Channels = ReturnType<typeof useChannelsQuery>;

type ModelRow = {
  draft: ModelCostDraft;
  model: string;
  on: boolean;
  previousCost?: ProviderCostRow;
  selected: boolean;
  touched: boolean;
  upstream: string;
};

/* The four kinds the dialog offers. A channel saved under an older kind
   (云平台, 聚合, 未分类) keeps it as a fifth choice until someone picks. */
const KINDS = ['official', 'reverse', 'account_pool', 'self_hosted'] as const;
const KIND_DEFAULTS: Record<string, string> = {
  account_pool: '号池',
  aggregator: '聚合',
  cloud: '云平台',
  official: '官方',
  reverse: '转售',
  self_hosted: '自建算力',
  unclassified: '未分类',
};
/* Kinds whose traffic should not reach 稳定 unless someone means it. */
const AGENT_KINDS = new Set(['reverse', 'account_pool']);
const PROTOCOLS: Array<[number, string]> = [
  [14, 'Anthropic'],
  [1, 'OpenAI'],
  [24, 'Gemini'],
  [48, 'xAI'],
  [8, 'Custom'],
];
const PRESET_PCTS = ['55', '58', '70'] as const;
const VISIBLE_ROWS = 8;

const readJson = <T,>(text: string | undefined, fallback: T): T => {
  if (!text?.trim()) return fallback;
  try {
    return JSON.parse(text) as T;
  } catch {
    return fallback;
  }
};

const parsePositive = (raw: string): number | null => {
  const num = Number(raw.trim());
  return Number.isFinite(num) && num > 0 ? num : null;
};

const parseNonNegative = (raw: string): number | null => {
  if (!raw.trim()) return null;
  const num = Number(raw.trim());
  return Number.isFinite(num) && num >= 0 ? num : null;
};

function ModeSegmented({
  dark = false,
  label,
  onChange,
  options,
  value,
}: {
  dark?: boolean;
  label: string;
  onChange: (value: 'fixed' | 'ratio') => void;
  options: Array<['fixed' | 'ratio', string]>;
  value: 'fixed' | 'ratio';
}) {
  return (
    <div
      aria-label={label}
      className={dark ? 'cd-dseg' : 'cd-seg cd-seg--sm'}
      role='radiogroup'
    >
      {options.map(([key, text]) => (
        <button
          aria-checked={value === key}
          className={
            dark
              ? `cd-dseg__item${value === key ? ' is-on' : ''}`
              : `cd-seg__item${value === key ? ' is-on' : ''}`
          }
          data-owns-chrome=''
          key={key}
          role='radio'
          type='button'
          onClick={() => onChange(key)}
        >
          {text}
        </button>
      ))}
    </div>
  );
}

/**
 * 新建 / 编辑 / 复制渠道: compact channel identity + dual-mode per-model cost
 * editor (list discount % or per-parameter fixed rate) + batch cost bar.
 * Fields this dialog does not show are preserved unchanged; 全部设置 opens
 * the full form for advanced parameters.
 */
export default function ChannelDialog({
  channels,
  copyOf,
  focusSection,
  lanes,
  onClose,
  onDeleted,
  onFullForm,
  onSaved,
  source,
  sourceId,
  sources,
}: {
  channels: Channels;
  copyOf: string | null;
  focusSection?: string | null;
  lanes: ChannelLane[];
  onClose: () => void;
  onDeleted: (source: ModelOpsSource) => void;
  onFullForm: () => void;
  onSaved: () => void;
  source: ModelOpsSource | null;
  sourceId: string | null;
  sources: ModelOpsSource[];
}) {
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  const loadId = sourceId || copyOf;
  const detailQuery = useChannelDetailQuery(loadId, Boolean(loadId));
  const catalogQuery = useQuery({
    queryKey: queryKeys.console.table('supply-catalog', {}),
    queryFn: async () => {
      const data = unwrap<{ items?: CatalogModelRecord[] }>(
        await API.get('/api/models/search?p=1&page_size=1000'),
      );
      return data?.items || [];
    },
    staleTime: 60 * 1000,
  });
  const sellPricesQuery = useModelOpsSellPricesQuery(isRoot());

  const catalog = useMemo(() => {
    const map = new Map<string, CatalogModelRecord>();
    for (const item of catalogQuery.data || []) map.set(item.model_name, item);
    return map;
  }, [catalogQuery.data]);

  const sellIndex = useMemo(
    () => indexSellPrices(sellPricesQuery.data || []),
    [sellPricesQuery.data],
  );

  const [base, setBase] = useState<ChannelFormValues | null>(null);
  const [tag, setTag] = useState('');
  const [name, setName] = useState('');
  const [kind, setKind] = useState('official');
  const [lane, setLane] = useState('stable');
  const [type, setType] = useState(14);
  const [baseUrl, setBaseUrl] = useState('');
  const [key, setKey] = useState('');
  const keyId = useId();
  const [percent, setPercent] = useState('');
  const [remark, setRemark] = useState('');
  const [limits, setLimits] = useState<ChannelLimitDraft>({
    max_in_flight: '',
    max_rpm: '',
    shared_limit_group: '',
  });
  const [quotaPacing, setQuotaPacing] =
    useState<QuotaPacingConfig>(DEFAULT_QUOTA_PACING);
  const [rows, setRows] = useState<ModelRow[]>([]);
  const [search, setSearch] = useState('');
  const [showAll, setShowAll] = useState(false);
  const [saving, setSaving] = useState(false);

  // Single-model inline editor state
  const [editingModel, setEditingModel] = useState<string | null>(null);
  const [editorDraft, setEditorDraft] = useState<ModelCostDraft>(
    emptyCostDraft('ratio'),
  );
  const [editorUpstream, setEditorUpstream] = useState('');
  const [showMorePrices, setShowMorePrices] = useState(false);

  // Bottom dark batch bar state
  const [batchMode, setBatchMode] = useState<'fixed' | 'ratio'>('ratio');
  const [batchPct, setBatchPct] = useState('58');
  const [batchIn, setBatchIn] = useState('');
  const [batchOut, setBatchOut] = useState('');
  const [batchCR, setBatchCR] = useState('');
  const [batchCW, setBatchCW] = useState('');

  /* Hydrate once from the channel being edited or copied, or defaults for new. */
  useEffect(() => {
    if (base) return;
    if (loadId && !detailQuery.data) return;
    if (loadId && !catalogQuery.data) return;
    const loaded = detailQuery.data || getDefaultChannelFormValues();
    const settings = readJson<Record<string, unknown>>(loaded.settings, {});
    const costRows = readJson<ProviderCostRow[]>(
      loaded.provider_cost_prices,
      [],
    );
    const mapping = readJson<Record<string, string>>(loaded.model_mapping, {});
    const multiplier = Number(settings.cost_multiplier) || 0;
    const defaultPctText =
      multiplier > 0 ? String(roundCost(multiplier * 100, 2)) : '';
    setBase(
      copyOf
        ? {
            ...getDefaultChannelFormValues(),
            protocol_dialect: loaded.protocol_dialect,
            weight: loaded.weight,
            priority: loaded.priority,
            max_in_flight: loaded.max_in_flight,
            max_rpm: loaded.max_rpm,
            shared_max_in_flight: loaded.shared_max_in_flight,
            shared_max_rpm: loaded.shared_max_rpm,
            shared_limit_group: loaded.shared_limit_group,
            max_tpm: loaded.max_tpm,
            shared_max_tpm: loaded.shared_max_tpm,
            max_rps: loaded.max_rps,
            shared_max_rps: loaded.shared_max_rps,
          }
        : loaded,
    );
    setTag(String(loaded.tag || ''));
    setName(
      copyOf && loaded.name
        ? t(`${ns}.copyName`, {
            defaultValue: '{{name}} 副本',
            name: loaded.name,
          })
        : String(loaded.name || ''),
    );
    setKind(
      loaded.source_type === 'unclassified' && !loadId
        ? 'official'
        : loaded.source_type,
    );
    setLane((loaded.groups || [])[0] || 'stable');
    setType(Number(loaded.type) || 14);
    setBaseUrl(String(loaded.base_url || ''));
    setPercent(defaultPctText);
    if (defaultPctText) setBatchPct(defaultPctText);
    setRemark(String(loaded.remark || ''));
    const group = String(loaded.shared_limit_group || '');
    const effConc = group
      ? Number(loaded.shared_max_in_flight) || Number(loaded.max_in_flight) || 0
      : Number(loaded.max_in_flight) || 0;
    const effRpm = group
      ? Number(loaded.shared_max_rpm) || Number(loaded.max_rpm) || 0
      : Number(loaded.max_rpm) || 0;
    setLimits({
      max_in_flight: effConc > 0 ? String(effConc) : '',
      max_rpm: effRpm > 0 ? String(effRpm) : '',
      shared_limit_group: group,
    });
    if (!copyOf) setQuotaPacing(normalizeQuotaPacing(settings.quota_pacing));
    setRows(
      (loaded.models || []).map((model) => {
        const previousCost = costRows.find((row) => row.model_name === model);
        const official = officialDetailOf(catalog.get(model));
        return {
          draft: draftFromCostRow(previousCost, official),
          model,
          on: true,
          previousCost,
          selected: false,
          touched: false,
          upstream:
            mapping[model] && mapping[model] !== model ? mapping[model] : '',
        };
      }),
    );
  }, [base, catalog, catalogQuery.data, copyOf, detailQuery.data, loadId, t]);

  const stored = useMemo(() => new Set(base?.models || []), [base?.models]);
  const defaultDiscountPct = useMemo(() => parsePositive(percent), [percent]);
  const laneRatio = useMemo(() => {
    const matched = lanes.find((item) => item.slug === lane);
    return Number(matched?.price_ratio) || 100;
  }, [lane, lanes]);

  const upstreams = useMemo(
    () =>
      [
        ...new Set(
          sources.map((item) => item.tag?.trim() || '').filter(Boolean),
        ),
      ].sort(),
    [sources],
  );

  const kindOptions = useMemo(
    () =>
      [
        ...((KINDS as readonly string[]).includes(kind)
          ? []
          : [[kind, kind] as [string, string]]),
        ...KINDS.map((value) => [value, value] as [string, string]),
      ].map(([value]) => ({
        label: t(`page.console.modelOps.sourceType.${value}`, {
          defaultValue: KIND_DEFAULTS[value] || value,
        }),
        value,
      })),
    [kind, t],
  );

  const laneOptions = useMemo(
    () =>
      (lanes.length ? lanes.map((item) => item.slug) : ['stable', 'agent']).map(
        (slug) => ({
          label:
            slug === 'stable'
              ? t('page.console.modelOps.supply.lane.stable', {
                  defaultValue: '稳定',
                })
              : slug === 'agent'
                ? t('page.console.modelOps.supply.lane.agent', {
                    defaultValue: 'Agent',
                  })
                : lanes.find((item) => item.slug === slug)?.name || slug,
          value: slug,
        }),
      ),
    [lanes, t],
  );

  const pickKind = (next: string) => {
    setKind(next);
    if (
      AGENT_KINDS.has(next) &&
      laneOptions.some((option) => option.value === 'agent')
    ) {
      setLane('agent');
    }
  };

  const [detected, setDetected] = useState<string[] | null>(null);
  const focused = useRef(false);
  const bodyRef = useRef<HTMLDivElement>(null);
  const detect = () => {
    setDetected(null);
    channels.fetchUpstreamModelsMutation.mutate(
      {
        editingChannel: sourceId ? { id: sourceId } : null,
        values: {
          ...(base || getDefaultChannelFormValues()),
          base_url: baseUrl,
          key,
          type,
        },
      },
      {
        onSuccess: (names) => {
          setDetected(names);
          setRows((current) => {
            const existing = current.filter(
              (row) =>
                row.on ||
                row.previousCost ||
                row.touched ||
                base?.models.includes(row.model),
            );
            const seen = new Set(
              existing.flatMap((row) => [row.model, row.upstream]),
            );
            const added = [...new Set(names)]
              .filter((model) => !seen.has(model))
              .map(
                (model): ModelRow => ({
                  draft: emptyCostDraft('inherit'),
                  model,
                  on: false,
                  selected: false,
                  touched: false,
                  upstream: '',
                }),
              );
            return [...existing, ...added];
          });
        },
      },
    );
  };
  useEffect(() => {
    if (!base || !sourceId || !focusSection || focused.current) return;
    focused.current = true;
    bodyRef.current
      ?.querySelector(
        focusSection === 'limits' ? '.qp-block' : '.cd-models-wrap',
      )
      ?.scrollIntoView({ block: 'start' });
    if (focusSection === 'detect') detect();
  });
  const missing = detected
    ? rows.filter(
        (row) => row.on && !detected.includes(row.upstream || row.model),
      )
    : [];

  const activeRows = useMemo(() => rows.filter((row) => row.on), [rows]);
  const detectedNew = useMemo(() => rows.filter((row) => !row.on), [rows]);

  const seriesGroups = useMemo(
    () => detectSeriesPrefixes(activeRows.map((row) => row.model)),
    [activeRows],
  );

  const missingModels = useMemo(() => {
    const set = new Set<string>();
    for (const row of activeRows) {
      const official = officialDetailOf(catalog.get(row.model));
      const eff = effectiveCostOf(row.draft, official, defaultDiscountPct);
      if (!eff.configured) set.add(row.model);
    }
    return set;
  }, [activeRows, catalog, defaultDiscountPct]);

  const needle = search.trim().toLowerCase();
  const filteredActive = useMemo(
    () =>
      activeRows.filter((row) =>
        needle ? row.model.toLowerCase().includes(needle) : true,
      ),
    [activeRows, needle],
  );
  const visibleActive =
    showAll || needle ? filteredActive : filteredActive.slice(0, VISIBLE_ROWS);

  const selectedRows = useMemo(
    () => activeRows.filter((row) => row.selected),
    [activeRows],
  );
  const allFilteredSelected =
    filteredActive.length > 0 && filteredActive.every((row) => row.selected);

  const toggleSelected = (model: string, next?: boolean) =>
    setRows((current) =>
      current.map((row) =>
        row.model === model ? { ...row, selected: next ?? !row.selected } : row,
      ),
    );

  const toggleGroupSelection = (targetModels: readonly string[]) => {
    const targetSet = new Set(targetModels);
    const matching = activeRows.filter((row) => targetSet.has(row.model));
    const allSelected =
      matching.length > 0 && matching.every((row) => row.selected);
    setRows((current) =>
      current.map((row) =>
        row.on && targetSet.has(row.model)
          ? { ...row, selected: !allSelected }
          : row,
      ),
    );
  };

  const clearSelection = () =>
    setRows((current) =>
      current.map((row) => (row.selected ? { ...row, selected: false } : row)),
    );

  const enableDetected = (modelsToAdd: readonly string[]) => {
    const addSet = new Set(modelsToAdd);
    setRows((current) =>
      current.map((row) =>
        addSet.has(row.model) ? { ...row, on: true } : row,
      ),
    );
  };

  const openInlineEditor = (row: ModelRow) => {
    if (editingModel === row.model) {
      setEditingModel(null);
      return;
    }
    const official = officialDetailOf(catalog.get(row.model));
    let initial: ModelCostDraft;
    if (row.draft.mode === 'fixed') {
      initial = { ...row.draft };
    } else if (row.draft.mode === 'ratio') {
      initial = { ...row.draft };
    } else if (official && (official.input || official.output)) {
      initial = {
        ...emptyCostDraft('ratio'),
        percent:
          defaultDiscountPct != null
            ? String(roundCost(defaultDiscountPct, 2))
            : '58',
      };
    } else {
      initial = emptyCostDraft('fixed');
    }
    setEditingModel(row.model);
    setEditorDraft(initial);
    setEditorUpstream(row.upstream);
    setShowMorePrices(
      Boolean(
        initial.cacheWrite1h ||
        initial.longInput ||
        initial.longOutput ||
        initial.perCall ||
        initial.perSecond ||
        row.upstream,
      ),
    );
  };

  const commitInlineEditor = (targetModel: string, draft: ModelCostDraft) => {
    setRows((current) =>
      current.map((row) =>
        row.model === targetModel
          ? {
              ...row,
              draft,
              touched: true,
              upstream: editorUpstream.trim(),
            }
          : row,
      ),
    );
    setEditingModel(null);
  };

  const resetRowToDefault = (targetModel: string) => {
    setRows((current) =>
      current.map((row) =>
        row.model === targetModel
          ? {
              ...row,
              draft: emptyCostDraft('inherit'),
              touched: true,
              upstream: editorUpstream.trim(),
            }
          : row,
      ),
    );
    setEditingModel(null);
  };

  const removeRowFromChannel = (targetModel: string) => {
    setRows((current) =>
      current.map((row) =>
        row.model === targetModel
          ? { ...row, on: false, selected: false }
          : row,
      ),
    );
    if (editingModel === targetModel) setEditingModel(null);
  };

  const applyBatch = () => {
    if (!selectedRows.length) return;
    if (batchMode === 'ratio') {
      const pct = parsePositive(batchPct);
      if (!pct) return;
      const pctText = String(roundCost(pct, 2));
      setRows((current) =>
        current.map((row) => {
          if (!row.on || !row.selected) return row;
          const official = officialDetailOf(catalog.get(row.model));
          if (!official || !(official.input || official.output)) {
            return { ...row, selected: false };
          }
          return {
            ...row,
            draft: { ...emptyCostDraft('ratio'), percent: pctText },
            selected: false,
            touched: true,
          };
        }),
      );
      if (editingModel && selectedRows.some((r) => r.model === editingModel)) {
        setEditingModel(null);
      }
      return;
    }

    const inNum = parseNonNegative(batchIn);
    const outNum = parseNonNegative(batchOut);
    const crNum = parseNonNegative(batchCR);
    const cwNum = parseNonNegative(batchCW);
    if (inNum == null && outNum == null && crNum == null && cwNum == null) {
      return;
    }
    setRows((current) =>
      current.map((row) => {
        if (!row.on || !row.selected) return row;
        const official = officialDetailOf(catalog.get(row.model));
        const previous = row.touched
          ? costRowFromDraft(row.model, row.draft, official, row.previousCost)
          : row.previousCost;
        const fixed = previous
          ? draftFromCostRow({ ...previous, source: 'manual' }, official)
          : convertDraftMode(row.draft, 'fixed', official, defaultDiscountPct);
        return {
          ...row,
          draft: {
            ...fixed,
            cacheRead: crNum != null ? String(crNum) : fixed.cacheRead,
            cacheWrite5m: cwNum != null ? String(cwNum) : fixed.cacheWrite5m,
            input: inNum != null ? String(inNum) : fixed.input,
            output: outNum != null ? String(outNum) : fixed.output,
          },
          previousCost: previous ?? undefined,
          selected: false,
          touched: true,
        };
      }),
    );
    if (editingModel && selectedRows.some((r) => r.model === editingModel)) {
      setEditingModel(null);
    }
  };

  // Projected batch margin preview for ratio mode across selected models.
  const batchMarginText = useMemo(() => {
    if (batchMode === 'fixed') {
      return t(`${ns}.unitPerMtok`, { defaultValue: '单位 $/M' });
    }
    const pct = parsePositive(batchPct);
    if (!pct) return '';
    const ratios: number[] = [];
    for (const row of selectedRows) {
      const official = officialDetailOf(catalog.get(row.model));
      const sell = sellPriceForModel(
        sellIndex.get(`${row.model}:${lane}`),
        official,
        laneRatio,
      );
      const eff = effectiveCostOf(
        { ...emptyCostDraft('ratio'), percent: String(pct) },
        official,
        defaultDiscountPct,
      );
      const margin = headlineMarginRatio(sell, eff);
      if (margin != null) ratios.push(margin);
    }
    const avg = ratios.length
      ? ratios.reduce((sum, val) => sum + val, 0) / ratios.length
      : (100 - pct) / 100;
    return `${t(`${ns}.colMargin`, { defaultValue: '牌价毛利' })} ${formatMarginPct(avg)}`;
  }, [
    batchMode,
    batchPct,
    catalog,
    defaultDiscountPct,
    lane,
    laneRatio,
    selectedRows,
    sellIndex,
    t,
  ]);

  const warn = AGENT_KINDS.has(kind) && lane === 'stable';
  const keyRequired = !sourceId;
  const canSave =
    Boolean(base) &&
    name.trim().length > 0 &&
    activeRows.length > 0 &&
    (!keyRequired || key.trim().length > 0);

  const save = async () => {
    if (!base) return;
    setSaving(true);
    try {
      // Auto-commit an open valid inline edit so clicking Save never drops it.
      const finalRows = rows.map((row) => {
        if (row.model !== editingModel) return row;
        const official = officialDetailOf(catalog.get(row.model));
        if (!isDraftValid(editorDraft, official)) return row;
        return {
          ...row,
          draft: editorDraft,
          touched: true,
          upstream: editorUpstream.trim(),
        };
      });

      const settings = readJson<Record<string, unknown>>(base.settings, {});
      const pct = parsePositive(percent);
      if (pct != null) settings.cost_multiplier = roundCost(pct / 100, 6);
      else delete settings.cost_multiplier;
      const serializedPacing = serializeQuotaPacing(quotaPacing);
      if (serializedPacing) settings.quota_pacing = serializedPacing;
      else delete settings.quota_pacing;

      const trimmedGroup = limits.shared_limit_group.trim();
      const limConc = Math.max(
        0,
        Math.round(Number(limits.max_in_flight) || 0),
      );
      const limRpm = Math.max(0, Math.round(Number(limits.max_rpm) || 0));

      // An existing group can also have per-channel limits. Editing an
      // unrelated field must leave both scopes intact.
      const oldGroup = base.shared_limit_group?.trim() || '';
      const changedGroup = oldGroup !== trimmedGroup;
      const changeConc =
        changedGroup ||
        limConc !==
          ((oldGroup && base.shared_max_in_flight) || base.max_in_flight || 0);
      const changeRpm =
        changedGroup ||
        limRpm !== ((oldGroup && base.shared_max_rpm) || base.max_rpm || 0);
      const enabled = finalRows.filter((row) => row.on);
      const costRows: ProviderCostRow[] = [];
      for (const row of enabled) {
        if (!row.touched && !copyOf) {
          if (row.previousCost) costRows.push(row.previousCost);
          continue;
        }
        const official = officialDetailOf(catalog.get(row.model));
        const next = costRowFromDraft(
          row.model,
          row.draft,
          official,
          row.previousCost,
        );
        if (next) costRows.push(next);
      }

      const mapping: Record<string, string> = {};
      for (const row of enabled) {
        if (row.upstream.trim() && row.upstream.trim() !== row.model) {
          mapping[row.model] = row.upstream.trim();
        }
      }

      const values: ChannelFormValues = {
        ...base,
        base_url: baseUrl,
        groups: [lane],
        key: key.trim(),
        ...(changeConc
          ? {
              max_in_flight: trimmedGroup
                ? oldGroup
                  ? base.max_in_flight
                  : 0
                : limConc,
              shared_max_in_flight: trimmedGroup ? limConc : 0,
            }
          : {}),
        ...(changeRpm
          ? {
              max_rpm: trimmedGroup ? (oldGroup ? base.max_rpm : 0) : limRpm,
              shared_max_rpm: trimmedGroup ? limRpm : 0,
            }
          : {}),
        ...(oldGroup && !trimmedGroup
          ? { shared_max_tpm: 0, shared_max_rps: 0 }
          : {}),
        model_mapping: JSON.stringify(mapping),
        models: enabled.map((row) => row.model),
        name: name.trim(),
        provider_cost_prices: JSON.stringify(costRows),
        remark: remark.trim(),
        settings: JSON.stringify(settings),
        shared_limit_group: trimmedGroup,

        source_type: kind,
        tag: tag.trim(),
        type,
      };
      await channels.saveChannelMutation.mutateAsync({
        editingChannel: sourceId ? { id: sourceId } : null,
        values,
      });
      onSaved();
    } finally {
      setSaving(false);
    }
  };

  const title = sourceId
    ? t(`${ns}.editTitle`, { defaultValue: '编辑渠道' })
    : copyOf
      ? t(`${ns}.copyTitle`, { defaultValue: '复制渠道' })
      : t(`${ns}.createTitle`, { defaultValue: '新建渠道' });
  const loading = Boolean(loadId) && !base;

  const subtitle = sourceId
    ? [tag || source?.tag || base?.tag, name || source?.name || base?.name]
        .filter(Boolean)
        .join(' · ')
    : '';

  const modeOptions: Array<['fixed' | 'ratio', string]> = [
    ['ratio', t(`${ns}.costRatio`, { defaultValue: '按官价折扣' })],
    ['fixed', t(`${ns}.costFixed`, { defaultValue: '固定单价' })],
  ];

  const batchCanApply =
    batchMode === 'ratio'
      ? parsePositive(batchPct) != null
      : parseNonNegative(batchIn) != null ||
        parseNonNegative(batchOut) != null ||
        parseNonNegative(batchCR) != null ||
        parseNonNegative(batchCW) != null;

  const catalogReadyDetected = detectedNew.filter(
    (row) => catalog.has(row.model) || stored.has(row.model),
  );

  return (
    <ModalFrame
      busy={saving}
      className='lazu-modal-content--stack lazu-modal-content--xwide cd-dialog'
      open
      sheet='full'
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <div className='lazu-modal-header cd-head'>
        <ModalTitle className='lazu-modal-title cd-title'>
          <span>
            {title}
            {source ? ' #' + source.internal_id : ''}
          </span>
          {subtitle ? <span className='cd-title__meta'>{subtitle}</span> : null}
        </ModalTitle>
        {!loading ? (
          <div className='cd-head__badges'>
            <Select
              aria-label={t(`${ns}.kind`, { defaultValue: '类型' })}
              className='cd-hchip'
              options={kindOptions}
              size='sm'
              value={kind}
              onValueChange={pickKind}
            />
            <Select
              aria-label={t(`${ns}.lane`, { defaultValue: '线路' })}
              className={`cd-hchip${lane === 'stable' ? ' cd-hchip--ink' : ''}`}
              options={laneOptions}
              size='sm'
              value={lane}
              onValueChange={setLane}
            />
          </div>
        ) : null}
      </div>

      <div className='lazu-modal-body cd-scroll' ref={bodyRef}>
        {loading ? (
          <div className='cd-loading'>
            {t(`${ns}.loading`, { defaultValue: '正在读取渠道' })}
          </div>
        ) : (
          <div className='cd-body'>
            {copyOf && (
              <div className='sp-sub'>
                {t('page.console.modelOps.supply.inventory.copyHint')}
              </div>
            )}
            {warn ? (
              <div className='cd-warn' role='status'>
                <span aria-hidden='true'>⚠</span>
                {t(`${ns}.laneWarn`, {
                  defaultValue: '{{kind}}进稳定线路',
                  kind: t(`page.console.modelOps.sourceType.${kind}`, {
                    defaultValue: KIND_DEFAULTS[kind],
                  }),
                })}
              </div>
            ) : null}

            <div className='cd-form1'>
              <label className='cd-field'>
                <span className='cd-label'>
                  {t(`${ns}.upstream`, { defaultValue: '上游' })}
                </span>
                <Input
                  list='cd-upstreams'
                  value={tag}
                  onChange={(event) => setTag(event.target.value)}
                />
                <datalist id='cd-upstreams'>
                  {upstreams.map((item) => (
                    <option key={item} value={item} />
                  ))}
                </datalist>
              </label>

              <label className='cd-field'>
                <span className='cd-label'>
                  {t(`${ns}.name`, { defaultValue: '名称' })}
                </span>
                <Input
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                />
              </label>

              <label className='cd-field'>
                <span className='cd-label'>
                  {t(`${ns}.protocol`, { defaultValue: '协议' })}
                </span>
                <Select
                  aria-label={t(`${ns}.protocol`, { defaultValue: '协议' })}
                  options={[
                    ...PROTOCOLS,
                    ...(PROTOCOLS.some(([value]) => value === type)
                      ? []
                      : [
                          [type, source?.type_name || String(type)] as [
                            number,
                            string,
                          ],
                        ]),
                  ].map(([value, label]) => ({ label, value: String(value) }))}
                  size='sm'
                  value={String(type)}
                  onValueChange={(value) => setType(Number(value))}
                />
              </label>

              <label className='cd-field'>
                <span className='cd-label'>
                  {t(`${ns}.address`, { defaultValue: '地址' })}
                </span>
                <Input
                  className='cd-mono'
                  value={baseUrl}
                  onChange={(event) => setBaseUrl(event.target.value)}
                />
              </label>

              <label className='cd-field' htmlFor={keyId}>
                <span className='cd-label'>API Key</span>
                <Input
                  autoComplete='off'
                  className='cd-mono'
                  id={keyId}
                  placeholder={
                    source?.key_fingerprint
                      ? `sk-••••${source.key_fingerprint}`
                      : ''
                  }
                  value={key}
                  onChange={(event) => setKey(event.target.value)}
                />
              </label>
            </div>

            <div className='cd-form2'>
              <label className='cd-field'>
                <span className='cd-label'>
                  {t(`${ns}.defaultDiscount`, { defaultValue: '默认折扣' })}
                </span>
                <span className='cd-pct-row'>
                  <Input
                    className='cd-mono cd-pct-input'
                    inputMode='decimal'
                    placeholder={t(`${ns}.unset`, { defaultValue: '未配置' })}
                    value={percent}
                    onChange={(event) => setPercent(event.target.value)}
                  />
                  <span className='cd-mono cd-muted cd-pct-unit'>
                    {t('page.console.modelOps.supply.model.ofList', {
                      defaultValue: '% 官价',
                    })}
                  </span>
                </span>
              </label>

              <label className='cd-field'>
                <span className='cd-label'>
                  {t('page.console.channel.form.field.video_max_bytes', {
                    ns: 'translation',
                  })}
                </span>
                <Input
                  disabled={!base || saving}
                  inputMode='numeric'
                  min='0'
                  step='1'
                  type='number'
                  placeholder='0'
                  value={videoMaxMiB(base?.settings)}
                  onChange={(event) => {
                    const settings = setVideoMaxMiB(
                      base?.settings,
                      event.target.value,
                    );
                    if (base && settings !== null)
                      setBase({ ...base, settings });
                  }}
                />
              </label>
              <label className='cd-field'>
                <span className='cd-label'>
                  {t(`${ns}.channelNote`, { defaultValue: '渠道备注' })}
                </span>
                <Input
                  maxLength={255}
                  placeholder={t(`${ns}.channelNotePlaceholder`, {
                    defaultValue: '预付方式、阶梯返点或结算条款',
                  })}
                  value={remark}
                  onChange={(event) => setRemark(event.target.value)}
                />
              </label>
            </div>

            <ChannelQuotaPacingSection
              channelId={sourceId}
              disabled={saving}
              limits={limits}
              pacing={quotaPacing}
              onLimitsChange={setLimits}
              onPacingChange={setQuotaPacing}
            />

            <section className='cd-models-wrap'>
              <div className='cd-mbar'>
                <div className='cd-mbar__l'>
                  <b className='cd-mbar__title'>
                    {t(`${ns}.models`, { defaultValue: '模型' })}
                  </b>
                  <span className='cd-mono cd-muted cd-mbar__count'>
                    {activeRows.length}
                  </span>

                  {seriesGroups.map((group) => {
                    const allOn = group.models.every((modelName) =>
                      activeRows.some(
                        (r) => r.model === modelName && r.selected,
                      ),
                    );
                    return (
                      <button
                        className={`cd-chip cd-mono${allOn ? ' is-on' : ''}`}
                        data-owns-chrome=''
                        key={group.prefix}
                        type='button'
                        onClick={() => toggleGroupSelection(group.models)}
                      >
                        {group.label} ({group.models.length})
                      </button>
                    );
                  })}

                  {missingModels.size > 0 ? (
                    <button
                      className={`cd-chip${
                        [...missingModels].every((modelName) =>
                          activeRows.some(
                            (r) => r.model === modelName && r.selected,
                          ),
                        )
                          ? ' is-on'
                          : ''
                      }`}
                      data-owns-chrome=''
                      type='button'
                      onClick={() => toggleGroupSelection([...missingModels])}
                    >
                      {t(`${ns}.missingCost`, { defaultValue: '缺少成本' })} (
                      {missingModels.size})
                    </button>
                  ) : null}

                  {selectedRows.length > 0 ? (
                    <button
                      className='cd-link'
                      type='button'
                      onClick={clearSelection}
                    >
                      {t(`${ns}.clearSelection`, { defaultValue: '取消选择' })}
                    </button>
                  ) : null}
                </div>

                <div className='cd-mbar__r'>
                  <input
                    aria-label={t(`${ns}.searchModels`, {
                      defaultValue: '搜索模型',
                    })}
                    className='cd-search'
                    placeholder={t(`${ns}.searchModels`, {
                      defaultValue: '搜索模型',
                    })}
                    type='search'
                    value={search}
                    onChange={(event) => setSearch(event.target.value)}
                  />
                  <Button
                    loading={channels.fetchUpstreamModelsMutation.isPending}
                    size='sm'
                    variant='secondary'
                    onClick={() => void detect()}
                  >
                    {t(`${ns}.detect`, { defaultValue: '检测模型' })}
                  </Button>
                </div>
              </div>

              {detected && (
                <div className='sp-sub' role='status'>
                  {t('page.console.modelOps.supply.inventory.detected')}{' '}
                  {detected.length}
                  {missing.length > 0 && (
                    <div>
                      {t('page.console.modelOps.supply.inventory.missing')}{' '}
                      {missing.map((r) => r.model).join(', ')}
                    </div>
                  )}
                </div>
              )}
              {detectedNew.length > 0 ? (
                <div className='cd-detected'>
                  <div className='cd-detected__head'>
                    <span>
                      {t(`${ns}.detectedNew`, {
                        count: detectedNew.length,
                        defaultValue: '检测到 {{count}} 个新模型',
                      })}
                    </span>
                    {catalogReadyDetected.length > 0 ? (
                      <button
                        className='cd-link'
                        type='button'
                        onClick={() =>
                          enableDetected(
                            catalogReadyDetected.map((row) => row.model),
                          )
                        }
                      >
                        {t(`${ns}.addAll`, { defaultValue: '全部加入' })}
                      </button>
                    ) : null}
                  </div>
                  <div className='cd-detected__list'>
                    {detectedNew.map((row) => {
                      const inCatalog =
                        catalog.has(row.model) || stored.has(row.model);
                      return (
                        <button
                          className={`cd-chip cd-mono${inCatalog ? '' : ' is-disabled'}`}
                          data-owns-chrome=''
                          disabled={!inCatalog}
                          key={row.model}
                          title={
                            inCatalog
                              ? row.model
                              : t(`${ns}.notInCatalog`, {
                                  defaultValue: '不在模型目录',
                                })
                          }
                          type='button'
                          onClick={() => enableDetected([row.model])}
                        >
                          + {row.model}
                        </button>
                      );
                    })}
                  </div>
                </div>
              ) : null}

              <div className='cd-tcard'>
                <div className='cd-thead'>
                  <span className='cd-chk-cell'>
                    <Checkbox
                      aria-label={t(`${ns}.selectAll`, {
                        defaultValue: '全选',
                      })}
                      checked={allFilteredSelected}
                      disabled={filteredActive.length === 0}
                      onCheckedChange={(checked: boolean) =>
                        setRows((current) => {
                          const visibleSet = new Set(
                            filteredActive.map((item) => item.model),
                          );
                          return current.map((item) =>
                            visibleSet.has(item.model)
                              ? { ...item, selected: checked }
                              : item,
                          );
                        })
                      }
                    />
                  </span>
                  <span>{t(`${ns}.models`, { defaultValue: '模型' })}</span>
                  <span>{t(`${ns}.cost`, { defaultValue: '成本' })}</span>
                  <span className='cd-r'>
                    {t(`${ns}.colPrice`, { defaultValue: '售价' })}
                  </span>
                  <span className='cd-r'>
                    {t(`${ns}.colMargin`, { defaultValue: '牌价毛利' })}
                  </span>
                </div>

                {visibleActive.length === 0 ? (
                  <div className='cd-empty'>
                    {activeRows.length === 0
                      ? t(`${ns}.emptyModels`, {
                          defaultValue: '点击「检测模型」获取上游模型列表',
                        })
                      : t(`${ns}.noMatches`, {
                          defaultValue: '没有匹配的模型',
                        })}
                  </div>
                ) : (
                  visibleActive.map((row) => {
                    const official = officialDetailOf(catalog.get(row.model));
                    const sell = sellPriceForModel(
                      sellIndex.get(`${row.model}:${lane}`),
                      official,
                      laneRatio,
                    );
                    const eff = effectiveCostOf(
                      row.draft,
                      official,
                      defaultDiscountPct,
                    );
                    const margin = headlineMarginRatio(sell, eff);
                    const mTone = marginTone(margin);
                    const isOpen = editingModel === row.model;

                    const costTag = !eff.configured
                      ? t(`${ns}.unset`, { defaultValue: '未配置' })
                      : eff.mode === 'ratio'
                        ? `${roundCost(eff.percent || 0, 2)}%`
                        : t(`${ns}.costFixed`, { defaultValue: '固定单价' });

                    const costSub = !eff.configured
                      ? ''
                      : eff.input != null || eff.output != null
                        ? `${formatUsdShort(eff.input)}/${formatUsdShort(eff.output)}`
                        : eff.perCall != null
                          ? `${formatUsdShort(eff.perCall)}/${t(`${ns}.perCallUnit`, { defaultValue: '次' })}`
                          : eff.perSecond != null
                            ? `${formatUsdShort(eff.perSecond)}/s`
                            : '';

                    const sellText =
                      sell.input != null || sell.output != null
                        ? `${formatUsdShort(sell.input)} / ${formatUsdShort(sell.output)}`
                        : sell.perCall != null
                          ? `${formatUsdShort(sell.perCall)}/${t(`${ns}.perCallUnit`, { defaultValue: '次' })}`
                          : sell.perSecond != null
                            ? `${formatUsdShort(sell.perSecond)}/s`
                            : '—';

                    // Live inline editor calculations when this row is expanded
                    const edEff = isOpen
                      ? effectiveCostOf(
                          editorDraft,
                          official,
                          defaultDiscountPct,
                        )
                      : null;
                    const edMargin = edEff
                      ? headlineMarginRatio(sell, edEff)
                      : null;
                    const edTone = marginTone(edMargin);
                    const edPctNum = parsePositive(editorDraft.percent) || 0;
                    const edValid = isOpen
                      ? isDraftValid(editorDraft, official)
                      : false;

                    const mIn = isOpen
                      ? fieldMarginRatio(
                          sell.input,
                          parseNonNegative(editorDraft.input),
                        )
                      : null;
                    const mOut = isOpen
                      ? fieldMarginRatio(
                          sell.output,
                          parseNonNegative(editorDraft.output),
                        )
                      : null;
                    const mCr = isOpen
                      ? fieldMarginRatio(
                          sell.cacheRead,
                          parseNonNegative(editorDraft.cacheRead),
                        )
                      : null;
                    const mCw = isOpen
                      ? fieldMarginRatio(
                          sell.cacheWrite5m,
                          parseNonNegative(editorDraft.cacheWrite5m),
                        )
                      : null;

                    return (
                      <div className='cd-rowgroup' key={row.model}>
                        <div
                          className={`cd-trow${
                            isOpen ? ' is-open' : row.selected ? ' is-chk' : ''
                          }`}
                        >
                          <span className='cd-chk-cell'>
                            <Checkbox
                              aria-label={row.model}
                              checked={row.selected}
                              onCheckedChange={(checked: boolean) =>
                                toggleSelected(row.model, checked)
                              }
                            />
                          </span>
                          <div className='cd-model-cell'>
                            <span className='cd-mono cd-ink cd-model-name'>
                              {row.model}
                            </span>
                            {row.upstream && row.upstream !== row.model ? (
                              <span className='cd-mono cd-faint cd-model-alias'>
                                → {row.upstream}
                              </span>
                            ) : null}
                          </div>
                          <div>
                            <button
                              aria-expanded={isOpen}
                              className={`cd-cbtn${
                                !eff.configured ? ' is-miss' : ''
                              }${isOpen ? ' is-active' : ''}`}
                              data-owns-chrome=''
                              type='button'
                              onClick={() => openInlineEditor(row)}
                            >
                              <span className='cd-mono cd-cbtn__tag'>
                                {costTag}
                              </span>
                              {costSub ? (
                                <span className='cd-mono cd-muted cd-cbtn__sub'>
                                  {costSub}
                                </span>
                              ) : null}
                            </button>
                          </div>
                          <span className='cd-r cd-mono cd-ink cd-nowrap'>
                            {sellText}
                          </span>
                          <span
                            className={`cd-r cd-mono cd-mg cd-mg--${mTone} cd-nowrap`}
                          >
                            {formatMarginPct(margin)}
                          </span>
                        </div>

                        {isOpen ? (
                          <div className='cd-ed'>
                            <div className='cd-ed__top'>
                              <div className='cd-ed__mode'>
                                <ModeSegmented
                                  label={t(`${ns}.cost`, {
                                    defaultValue: '成本',
                                  })}
                                  options={modeOptions}
                                  value={
                                    editorDraft.mode === 'fixed'
                                      ? 'fixed'
                                      : 'ratio'
                                  }
                                  onChange={(next) =>
                                    setEditorDraft((prev) =>
                                      convertDraftMode(
                                        prev,
                                        next,
                                        official,
                                        defaultDiscountPct,
                                      ),
                                    )
                                  }
                                />
                                <span
                                  className={`cd-mono cd-mg cd-mg--${edTone}`}
                                >
                                  {t(`${ns}.colMargin`, {
                                    defaultValue: '牌价毛利',
                                  })}{' '}
                                  {formatMarginPct(edMargin)}
                                </span>
                              </div>
                              {editorDraft.mode === 'fixed' ? (
                                <button
                                  className='cd-link'
                                  type='button'
                                  onClick={() =>
                                    setShowMorePrices((prev) => !prev)
                                  }
                                >
                                  {showMorePrices
                                    ? t(
                                        'page.console.modelOps.supply.collapse',
                                        { defaultValue: '收起' },
                                      )
                                    : t(
                                        'page.console.modelOps.supply.model.morePrices',
                                        { defaultValue: '更多价格' },
                                      )}
                                </button>
                              ) : null}
                            </div>

                            {editorDraft.mode !== 'fixed' ? (
                              <div className='cd-ratio-line'>
                                <div className='cd-ratio-line__l'>
                                  <input
                                    aria-label={t(`${ns}.costRatio`, {
                                      defaultValue: '按官价折扣',
                                    })}
                                    className='cd-cell cd-cell--pct cd-mono'
                                    inputMode='decimal'
                                    type='text'
                                    value={editorDraft.percent}
                                    onChange={(event) =>
                                      setEditorDraft((prev) => ({
                                        ...prev,
                                        mode: 'ratio',
                                        percent: event.target.value,
                                      }))
                                    }
                                  />
                                  <span className='cd-mono cd-muted cd-ratio-unit'>
                                    {t(
                                      'page.console.modelOps.supply.model.ofList',
                                      { defaultValue: '% 官价' },
                                    )}
                                  </span>
                                  {PRESET_PCTS.map((preset) => (
                                    <button
                                      className={`cd-chip cd-mono${
                                        editorDraft.percent === preset
                                          ? ' is-on'
                                          : ''
                                      }`}
                                      data-owns-chrome=''
                                      key={preset}
                                      type='button'
                                      onClick={() =>
                                        setEditorDraft((prev) => ({
                                          ...prev,
                                          mode: 'ratio',
                                          percent: preset,
                                        }))
                                      }
                                    >
                                      {preset}%
                                    </button>
                                  ))}
                                </div>
                                <span className='cd-mono cd-muted cd-ratio-preview'>
                                  {official &&
                                  (official.input != null ||
                                    official.output != null) ? (
                                    <>
                                      {t(`${prNs}.input`, {
                                        defaultValue: '输入',
                                      })}{' '}
                                      {formatUsdFixed2(
                                        official.input != null
                                          ? (official.input * edPctNum) / 100
                                          : null,
                                      )}
                                      {' · '}
                                      {t(`${prNs}.output`, {
                                        defaultValue: '输出',
                                      })}{' '}
                                      {formatUsdFixed2(
                                        official.output != null
                                          ? (official.output * edPctNum) / 100
                                          : null,
                                      )}
                                      {official.cacheRead != null
                                        ? ` · ${t(`${prNs}.cacheRead`, {
                                            defaultValue: '缓存读取',
                                          })} ${formatUsdFixed2(
                                            (official.cacheRead * edPctNum) /
                                              100,
                                          )}`
                                        : ''}
                                      {official.cacheWrite5m != null
                                        ? ` · ${t(`${ns}.cacheWriteShort`, {
                                            defaultValue: '缓存写入',
                                          })} ${formatUsdFixed2(
                                            (official.cacheWrite5m * edPctNum) /
                                              100,
                                          )}`
                                        : ''}
                                    </>
                                  ) : (
                                    t(`${ns}.noListPrice`, {
                                      defaultValue:
                                        '无官方牌价，请切换到固定单价',
                                    })
                                  )}
                                </span>
                              </div>
                            ) : (
                              <>
                                <div className='cd-pgrid'>
                                  <div className='cd-pitem'>
                                    <div className='cd-pitem__k'>
                                      <span>
                                        {t(`${prNs}.input`, {
                                          defaultValue: '输入',
                                        })}
                                      </span>
                                      <span className='cd-mono'>
                                        {official?.input != null
                                          ? `${t('page.console.modelOps.supply.official', { defaultValue: '官价' })} ${formatUsdFixed2(official.input)}`
                                          : '$/M'}
                                      </span>
                                    </div>
                                    <div className='cd-pitem__inp'>
                                      <span className='cd-mono cd-muted'>
                                        $
                                      </span>
                                      <input
                                        aria-label={t(`${prNs}.input`, {
                                          defaultValue: '输入',
                                        })}
                                        className='cd-cell cd-cell--full cd-mono'
                                        inputMode='decimal'
                                        placeholder='—'
                                        type='text'
                                        value={editorDraft.input}
                                        onChange={(event) =>
                                          setEditorDraft((prev) => ({
                                            ...prev,
                                            input: event.target.value,
                                          }))
                                        }
                                      />
                                    </div>
                                    <div className='cd-pitem__m'>
                                      <span>
                                        {t(`${ns}.colPrice`, {
                                          defaultValue: '售价',
                                        })}{' '}
                                        {formatUsdFixed2(sell.input)}
                                      </span>
                                      <b
                                        className={`cd-mono cd-mg--${marginTone(mIn)}`}
                                      >
                                        {formatMarginPct(mIn)}
                                      </b>
                                    </div>
                                  </div>

                                  <div className='cd-pitem'>
                                    <div className='cd-pitem__k'>
                                      <span>
                                        {t(`${prNs}.output`, {
                                          defaultValue: '输出',
                                        })}
                                      </span>
                                      <span className='cd-mono'>
                                        {official?.output != null
                                          ? `${t('page.console.modelOps.supply.official', { defaultValue: '官价' })} ${formatUsdFixed2(official.output)}`
                                          : '$/M'}
                                      </span>
                                    </div>
                                    <div className='cd-pitem__inp'>
                                      <span className='cd-mono cd-muted'>
                                        $
                                      </span>
                                      <input
                                        aria-label={t(`${prNs}.output`, {
                                          defaultValue: '输出',
                                        })}
                                        className='cd-cell cd-cell--full cd-mono'
                                        inputMode='decimal'
                                        placeholder='—'
                                        type='text'
                                        value={editorDraft.output}
                                        onChange={(event) =>
                                          setEditorDraft((prev) => ({
                                            ...prev,
                                            output: event.target.value,
                                          }))
                                        }
                                      />
                                    </div>
                                    <div className='cd-pitem__m'>
                                      <span>
                                        {t(`${ns}.colPrice`, {
                                          defaultValue: '售价',
                                        })}{' '}
                                        {formatUsdFixed2(sell.output)}
                                      </span>
                                      <b
                                        className={`cd-mono cd-mg--${marginTone(mOut)}`}
                                      >
                                        {formatMarginPct(mOut)}
                                      </b>
                                    </div>
                                  </div>

                                  <div className='cd-pitem'>
                                    <div className='cd-pitem__k'>
                                      <span>
                                        {t(`${prNs}.cacheRead`, {
                                          defaultValue: '缓存读取',
                                        })}
                                      </span>
                                      <span className='cd-mono'>
                                        {official?.cacheRead != null
                                          ? `${t('page.console.modelOps.supply.official', { defaultValue: '官价' })} ${formatUsdFixed2(official.cacheRead)}`
                                          : '$/M'}
                                      </span>
                                    </div>
                                    <div className='cd-pitem__inp'>
                                      <span className='cd-mono cd-muted'>
                                        $
                                      </span>
                                      <input
                                        aria-label={t(`${prNs}.cacheRead`, {
                                          defaultValue: '缓存读取',
                                        })}
                                        className='cd-cell cd-cell--full cd-mono'
                                        inputMode='decimal'
                                        placeholder='—'
                                        type='text'
                                        value={editorDraft.cacheRead}
                                        onChange={(event) =>
                                          setEditorDraft((prev) => ({
                                            ...prev,
                                            cacheRead: event.target.value,
                                          }))
                                        }
                                      />
                                    </div>
                                    <div className='cd-pitem__m'>
                                      <span>
                                        {t(`${ns}.colPrice`, {
                                          defaultValue: '售价',
                                        })}{' '}
                                        {formatUsdFixed2(sell.cacheRead)}
                                      </span>
                                      <b
                                        className={`cd-mono cd-mg--${marginTone(mCr)}`}
                                      >
                                        {formatMarginPct(mCr)}
                                      </b>
                                    </div>
                                  </div>

                                  <div className='cd-pitem'>
                                    <div className='cd-pitem__k'>
                                      <span>
                                        {t(`${prNs}.cacheWrite5m`, {
                                          defaultValue: '缓存写入 · 5 分钟',
                                        })}
                                      </span>
                                      <span className='cd-mono'>
                                        {official?.cacheWrite5m != null
                                          ? `${t('page.console.modelOps.supply.official', { defaultValue: '官价' })} ${formatUsdFixed2(official.cacheWrite5m)}`
                                          : '$/M'}
                                      </span>
                                    </div>
                                    <div className='cd-pitem__inp'>
                                      <span className='cd-mono cd-muted'>
                                        $
                                      </span>
                                      <input
                                        aria-label={t(`${prNs}.cacheWrite5m`, {
                                          defaultValue: '缓存写入 · 5 分钟',
                                        })}
                                        className='cd-cell cd-cell--full cd-mono'
                                        inputMode='decimal'
                                        placeholder='—'
                                        type='text'
                                        value={editorDraft.cacheWrite5m}
                                        onChange={(event) =>
                                          setEditorDraft((prev) => ({
                                            ...prev,
                                            cacheWrite5m: event.target.value,
                                          }))
                                        }
                                      />
                                    </div>
                                    <div className='cd-pitem__m'>
                                      <span>
                                        {t(`${ns}.colPrice`, {
                                          defaultValue: '售价',
                                        })}{' '}
                                        {formatUsdFixed2(sell.cacheWrite5m)}
                                      </span>
                                      <b
                                        className={`cd-mono cd-mg--${marginTone(mCw)}`}
                                      >
                                        {formatMarginPct(mCw)}
                                      </b>
                                    </div>
                                  </div>
                                </div>

                                {showMorePrices ? (
                                  <>
                                    <div className='cd-pgrid'>
                                      <div className='cd-pitem'>
                                        <div className='cd-pitem__k'>
                                          <span>
                                            {t(`${prNs}.cacheWrite1h`, {
                                              defaultValue: '缓存写入 · 1 小时',
                                            })}
                                          </span>
                                          <span className='cd-mono'>$/M</span>
                                        </div>
                                        <div className='cd-pitem__inp'>
                                          <span className='cd-mono cd-muted'>
                                            $
                                          </span>
                                          <input
                                            aria-label={t(
                                              `${prNs}.cacheWrite1h`,
                                              {
                                                defaultValue:
                                                  '缓存写入 · 1 小时',
                                              },
                                            )}
                                            className='cd-cell cd-cell--full cd-mono'
                                            inputMode='decimal'
                                            placeholder='—'
                                            type='text'
                                            value={editorDraft.cacheWrite1h}
                                            onChange={(event) =>
                                              setEditorDraft((prev) => ({
                                                ...prev,
                                                cacheWrite1h:
                                                  event.target.value,
                                              }))
                                            }
                                          />
                                        </div>
                                      </div>

                                      <div className='cd-pitem'>
                                        <div className='cd-pitem__k'>
                                          <span>
                                            {t(`${ns}.longInput`, {
                                              defaultValue: '长上下文 · 输入',
                                            })}
                                          </span>
                                          <span className='cd-mono'>
                                            {formatContextThreshold(
                                              official?.tierThreshold || 0,
                                            )}
                                          </span>
                                        </div>
                                        <div className='cd-pitem__inp'>
                                          <span className='cd-mono cd-muted'>
                                            $
                                          </span>
                                          <input
                                            aria-label={t(`${ns}.longInput`, {
                                              defaultValue: '长上下文 · 输入',
                                            })}
                                            className='cd-cell cd-cell--full cd-mono'
                                            inputMode='decimal'
                                            placeholder='—'
                                            type='text'
                                            value={editorDraft.longInput}
                                            onChange={(event) =>
                                              setEditorDraft((prev) => ({
                                                ...prev,
                                                longInput: event.target.value,
                                              }))
                                            }
                                          />
                                        </div>
                                      </div>

                                      <div className='cd-pitem'>
                                        <div className='cd-pitem__k'>
                                          <span>
                                            {t(`${ns}.longOutput`, {
                                              defaultValue: '长上下文 · 输出',
                                            })}
                                          </span>
                                          <span className='cd-mono'>
                                            {formatContextThreshold(
                                              official?.tierThreshold || 0,
                                            )}
                                          </span>
                                        </div>
                                        <div className='cd-pitem__inp'>
                                          <span className='cd-mono cd-muted'>
                                            $
                                          </span>
                                          <input
                                            aria-label={t(`${ns}.longOutput`, {
                                              defaultValue: '长上下文 · 输出',
                                            })}
                                            className='cd-cell cd-cell--full cd-mono'
                                            inputMode='decimal'
                                            placeholder='—'
                                            type='text'
                                            value={editorDraft.longOutput}
                                            onChange={(event) =>
                                              setEditorDraft((prev) => ({
                                                ...prev,
                                                longOutput: event.target.value,
                                              }))
                                            }
                                          />
                                        </div>
                                      </div>

                                      <div className='cd-pitem'>
                                        <div className='cd-pitem__k'>
                                          <span>
                                            {t(`${ns}.perCall`, {
                                              defaultValue: '按次',
                                            })}
                                          </span>
                                          <span className='cd-mono'>USD</span>
                                        </div>
                                        <div className='cd-pitem__inp'>
                                          <span className='cd-mono cd-muted'>
                                            $
                                          </span>
                                          <input
                                            aria-label={t(`${ns}.perCall`, {
                                              defaultValue: '按次',
                                            })}
                                            className='cd-cell cd-cell--full cd-mono'
                                            inputMode='decimal'
                                            placeholder='—'
                                            type='text'
                                            value={editorDraft.perCall}
                                            onChange={(event) =>
                                              setEditorDraft((prev) => ({
                                                ...prev,
                                                perCall: event.target.value,
                                              }))
                                            }
                                          />
                                        </div>
                                      </div>
                                    </div>

                                    <div className='cd-pgrid cd-pgrid--2'>
                                      <div className='cd-pitem'>
                                        <div className='cd-pitem__k'>
                                          <span>
                                            {t(`${ns}.perSecond`, {
                                              defaultValue: '按秒',
                                            })}
                                          </span>
                                          <span className='cd-mono'>USD/s</span>
                                        </div>
                                        <div className='cd-pitem__inp'>
                                          <span className='cd-mono cd-muted'>
                                            $
                                          </span>
                                          <input
                                            aria-label={t(`${ns}.perSecond`, {
                                              defaultValue: '按秒',
                                            })}
                                            className='cd-cell cd-cell--full cd-mono'
                                            inputMode='decimal'
                                            placeholder='—'
                                            type='text'
                                            value={editorDraft.perSecond}
                                            onChange={(event) =>
                                              setEditorDraft((prev) => ({
                                                ...prev,
                                                perSecond: event.target.value,
                                              }))
                                            }
                                          />
                                        </div>
                                      </div>

                                      <div className='cd-pitem'>
                                        <div className='cd-pitem__k'>
                                          <span>
                                            {t(`${ns}.upstreamModel`, {
                                              defaultValue: '上游模型名',
                                            })}
                                          </span>
                                          <span className='cd-mono'>
                                            {t(`${ns}.optional`, {
                                              defaultValue: '选填',
                                            })}
                                          </span>
                                        </div>
                                        <input
                                          aria-label={t(`${ns}.upstreamModel`, {
                                            defaultValue: '上游模型名',
                                          })}
                                          className='cd-cell cd-cell--full cd-mono'
                                          placeholder={row.model}
                                          type='text'
                                          value={editorUpstream}
                                          onChange={(event) =>
                                            setEditorUpstream(
                                              event.target.value,
                                            )
                                          }
                                        />
                                      </div>
                                    </div>
                                  </>
                                ) : null}
                              </>
                            )}

                            <div className='cd-ed__foot'>
                              <div className='cd-ed__foot-l'>
                                <button
                                  className='cd-link cd-link--muted'
                                  type='button'
                                  onClick={() => resetRowToDefault(row.model)}
                                >
                                  {t(`${ns}.resetDefault`, {
                                    defaultValue: '恢复默认折扣',
                                  })}
                                </button>
                                {activeRows.length > 1 ? (
                                  <button
                                    className='cd-link cd-link--danger'
                                    type='button'
                                    onClick={() =>
                                      removeRowFromChannel(row.model)
                                    }
                                  >
                                    {t(`${ns}.removeModel`, {
                                      defaultValue: '移出渠道',
                                    })}
                                  </button>
                                ) : null}
                              </div>
                              <div className='cd-ed__foot-r'>
                                <Button
                                  size='sm'
                                  variant='secondary'
                                  onClick={() => setEditingModel(null)}
                                >
                                  {t('common.cancel', { defaultValue: '取消' })}
                                </Button>
                                <Button
                                  disabled={!edValid}
                                  size='sm'
                                  variant='primary'
                                  onClick={() =>
                                    commitInlineEditor(row.model, editorDraft)
                                  }
                                >
                                  {t(`${ns}.confirm`, { defaultValue: '确定' })}
                                </Button>
                              </div>
                            </div>
                          </div>
                        ) : null}
                      </div>
                    );
                  })
                )}

                {!needle && filteredActive.length > VISIBLE_ROWS ? (
                  <button
                    className='cd-more'
                    type='button'
                    onClick={() => setShowAll((value) => !value)}
                  >
                    {showAll
                      ? t('page.console.modelOps.supply.collapse', {
                          defaultValue: '收起',
                        })
                      : t(`${ns}.expand`, {
                          count: filteredActive.length - VISIBLE_ROWS,
                          defaultValue: '··· 展开其余 {{count}} 个',
                        })}
                  </button>
                ) : null}
              </div>

              {selectedRows.length > 0 ? (
                <div className='cd-batch'>
                  <div className='cd-batch__row'>
                    <div className='cd-batch__l'>
                      <span className='cd-batch__count'>
                        {t(`${ns}.selectedCount`, {
                          count: selectedRows.length,
                          defaultValue: '已选 {{count}} 项',
                        })}
                      </span>
                      <ModeSegmented
                        dark
                        label={t(`${ns}.batchPricing`, {
                          defaultValue: '批量计价方式',
                        })}
                        options={modeOptions}
                        value={batchMode}
                        onChange={setBatchMode}
                      />
                      {batchMode === 'ratio' ? (
                        <span className='cd-batch__pct'>
                          <input
                            aria-label={t(`${ns}.costRatio`, {
                              defaultValue: '按官价折扣',
                            })}
                            className='cd-dinp cd-dinp--pct cd-mono'
                            inputMode='decimal'
                            type='text'
                            value={batchPct}
                            onChange={(event) =>
                              setBatchPct(event.target.value)
                            }
                          />
                          <span className='cd-mono cd-batch__unit'>
                            {t('page.console.modelOps.supply.model.ofList', {
                              defaultValue: '% 官价',
                            })}
                          </span>
                        </span>
                      ) : null}
                    </div>
                    <div className='cd-batch__r'>
                      {batchMarginText ? (
                        <span
                          className={`cd-mono cd-batch__meta${
                            batchMode === 'ratio' ? ' is-accent' : ''
                          }`}
                        >
                          {batchMarginText}
                        </span>
                      ) : null}
                      <button
                        className='cd-dbtn'
                        data-owns-chrome=''
                        disabled={!batchCanApply}
                        type='button'
                        onClick={applyBatch}
                      >
                        {t(`${ns}.apply`, { defaultValue: '应用' })}
                      </button>
                    </div>
                  </div>

                  {batchMode === 'fixed' ? (
                    <div className='cd-batch__grid4'>
                      <label className='cd-df'>
                        <span>
                          {t(`${prNs}.input`, { defaultValue: '输入' })} ($/M)
                        </span>
                        <span className='cd-df__inp'>
                          <span className='cd-mono cd-df__cur'>$</span>
                          <input
                            className='cd-dinp cd-dinp--full cd-mono'
                            inputMode='decimal'
                            placeholder='—'
                            type='text'
                            value={batchIn}
                            onChange={(event) => setBatchIn(event.target.value)}
                          />
                        </span>
                      </label>
                      <label className='cd-df'>
                        <span>
                          {t(`${prNs}.output`, { defaultValue: '输出' })} ($/M)
                        </span>
                        <span className='cd-df__inp'>
                          <span className='cd-mono cd-df__cur'>$</span>
                          <input
                            className='cd-dinp cd-dinp--full cd-mono'
                            inputMode='decimal'
                            placeholder='—'
                            type='text'
                            value={batchOut}
                            onChange={(event) =>
                              setBatchOut(event.target.value)
                            }
                          />
                        </span>
                      </label>
                      <label className='cd-df'>
                        <span>
                          {t(`${prNs}.cacheRead`, { defaultValue: '缓存读取' })}{' '}
                          ($/M)
                        </span>
                        <span className='cd-df__inp'>
                          <span className='cd-mono cd-df__cur'>$</span>
                          <input
                            className='cd-dinp cd-dinp--full cd-mono'
                            inputMode='decimal'
                            placeholder='—'
                            type='text'
                            value={batchCR}
                            onChange={(event) => setBatchCR(event.target.value)}
                          />
                        </span>
                      </label>
                      <label className='cd-df'>
                        <span>
                          {t(`${prNs}.cacheWrite5m`, {
                            defaultValue: '缓存写入 · 5 分钟',
                          })}{' '}
                          ($/M)
                        </span>
                        <span className='cd-df__inp'>
                          <span className='cd-mono cd-df__cur'>$</span>
                          <input
                            className='cd-dinp cd-dinp--full cd-mono'
                            inputMode='decimal'
                            placeholder='—'
                            type='text'
                            value={batchCW}
                            onChange={(event) => setBatchCW(event.target.value)}
                          />
                        </span>
                      </label>
                    </div>
                  ) : null}
                </div>
              ) : null}
            </section>
          </div>
        )}
      </div>

      <div className='lazu-modal-footer cd-foot'>
        {source ? (
          <>
            <Button
              size='md'
              variant='ghost-danger'
              onClick={() => onDeleted(source)}
            >
              {t(`${ns}.delete`, { defaultValue: '删除渠道' })}
            </Button>
            <Button size='md' variant='link' onClick={onFullForm}>
              {t(`${ns}.fullForm`, { defaultValue: '全部设置' })}
            </Button>
          </>
        ) : null}
        <span className='cd-grow' />
        <Button size='md' variant='secondary' onClick={onClose}>
          {t('common.cancel', { defaultValue: '取消' })}
        </Button>
        <Button
          disabled={!canSave}
          loading={saving}
          size='md'
          variant='primary'
          onClick={() => void save()}
        >
          {t('common.save', { defaultValue: '保存' })}
        </Button>
      </div>
    </ModalFrame>
  );
}
