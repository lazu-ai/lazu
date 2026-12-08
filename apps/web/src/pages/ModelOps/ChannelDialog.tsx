import { useQuery } from '@tanstack/react-query';
import { useEffect, useId, useMemo, useState } from 'react';
import { routeRoleLabel } from './sourceStatus';
import { Button } from '../../components/ui/button';
import { Checkbox } from '../../components/ui/checkbox';
import { Input } from '../../components/ui/input';
import { Modal } from '../../components/ui/modal';
import { Select } from '../../components/ui/select';
import { API } from '../../helpers/api';
import {
  getDefaultChannelFormValues,
  useChannelDetailQuery,
  type ChannelFormValues,
  type useChannelsQuery,
} from '../../hooks/channels/useChannelsQuery';
import {
  useModelOpsPoolsQuery,
  type ModelOpsSource,
} from '../../hooks/models/useModelOpsQuery';
import { unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';
import type { ChannelLane } from '../../hooks/models/useModelOpsDimensions';

const ns = 'page.console.modelOps.supply.dialog';

type Channels = ReturnType<typeof useChannelsQuery>;
type CostMode = 'fixed' | 'ratio';
type CatalogModel = {
  model_name: string;
  official_input_price?: number;
  official_output_price?: number;
};
type CostRow = Record<string, unknown> & { model_name?: string };
type Row = { cost: string; model: string; on: boolean; upstream: string };

/* The four kinds the dialog offers. A channel saved under an older kind
   (云厂商, 聚合, 未分类) keeps it as a fifth choice until someone picks. */
const KINDS = ['official', 'reverse', 'account_pool', 'self_hosted'] as const;
const KIND_DEFAULTS: Record<string, string> = {
  account_pool: '号池',
  aggregator: '聚合',
  cloud: '云厂商',
  official: '官方',
  reverse: '非官方',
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
const VISIBLE_ROWS = 6;

const readJson = <T,>(text: string | undefined, fallback: T): T => {
  if (!text?.trim()) return fallback;
  try {
    return JSON.parse(text) as T;
  } catch {
    return fallback;
  }
};

const perMtok = (perToken: number | undefined) =>
  perToken && perToken > 0 ? perToken * 1_000_000 : 0;

const round = (value: number, digits = 4) =>
  Math.round(value * 10 ** digits) / 10 ** digits;

/** A cost row as the dialog writes it: a percent of the official price, or a
 *  fixed "input/output" per million tokens, or one number per request. */
const costRowFor = (
  model: string,
  text: string,
  mode: CostMode,
  official: CatalogModel | undefined,
): CostRow | null => {
  const trimmed = text.trim().replace(/[%$\s]/g, '');
  if (!trimmed) return null;
  if (mode === 'ratio') {
    const percent = Number(trimmed);
    const input = perMtok(official?.official_input_price);
    const output = perMtok(official?.official_output_price);
    if (!(percent > 0) || !(input > 0 || output > 0)) return null;
    return {
      input_per_mtok: round((input * percent) / 100),
      model_name: model,
      output_per_mtok: round((output * percent) / 100),
      source: 'manual',
    };
  }
  const [first, second] = trimmed.split('/').map(Number);
  if (!Number.isFinite(first) || first < 0) return null;
  if (second === undefined) {
    return { model_name: model, request_usd: first, source: 'manual' };
  }
  if (!Number.isFinite(second) || second < 0) return null;
  return {
    input_per_mtok: first,
    model_name: model,
    output_per_mtok: second,
    source: 'manual',
  };
};

/** The text the cost box shows for a stored row. */
const costTextFor = (
  row: CostRow | undefined,
  mode: CostMode,
  official: CatalogModel | undefined,
) => {
  if (!row) return '';
  const input = Number(row.input_per_mtok);
  if (mode === 'ratio') {
    const base = perMtok(official?.official_input_price);
    return base > 0 && input > 0
      ? String(Math.round((input / base) * 100))
      : '';
  }
  if (row.request_usd != null) return String(row.request_usd);
  return `${Number(row.input_per_mtok) || 0}/${Number(row.output_per_mtok) || 0}`;
};

function Segmented<T extends string>({
  label,
  onChange,
  options,
  value,
}: {
  label: string;
  onChange: (value: T) => void;
  options: Array<[T, string]>;
  value: T;
}) {
  return (
    <div aria-label={label} className='cd-seg' role='radiogroup'>
      {options.map(([key, text]) => (
        <button
          aria-checked={value === key}
          className={`cd-seg__item${value === key ? ' is-on' : ''}`}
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
 * 新建 / 编辑 / 复制渠道: one channel, one key. Everything the dialog does not
 * show is loaded with the channel and sent back unchanged; 全部设置 opens the
 * full form for those fields.
 */
export default function ChannelDialog({
  channels,
  copyOf,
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
  lanes: ChannelLane[];
  onClose: () => void;
  onDeleted: (source: ModelOpsSource) => void;
  onFullForm: () => void;
  onSaved: () => void;
  source: ModelOpsSource | null;
  sourceId: string | null;
  sources: ModelOpsSource[];
}) {
  const { t } = channels;
  const loadId = sourceId || copyOf;
  const detailQuery = useChannelDetailQuery(loadId, Boolean(loadId));
  const catalogQuery = useQuery({
    queryKey: queryKeys.console.table('supply-catalog', {}),
    queryFn: async () => {
      const data = unwrap<{ items?: CatalogModel[] }>(
        await API.get('/api/models/search?p=1&page_size=1000'),
      );
      return data?.items || [];
    },
    staleTime: 60 * 1000,
  });
  const catalog = useMemo(() => {
    const map = new Map<string, CatalogModel>();
    for (const item of catalogQuery.data || []) map.set(item.model_name, item);
    return map;
  }, [catalogQuery.data]);

  const [base, setBase] = useState<ChannelFormValues | null>(null);
  const [tag, setTag] = useState('');
  const [name, setName] = useState('');
  const [kind, setKind] = useState('official');
  const [lane, setLane] = useState('direct');
  const [type, setType] = useState(14);
  const [baseUrl, setBaseUrl] = useState('');
  const [key, setKey] = useState('');
  const keyId = useId();
  const [costMode, setCostMode] = useState<CostMode>('ratio');
  const [percent, setPercent] = useState('');
  const [rows, setRows] = useState<Row[]>([]);
  const [search, setSearch] = useState('');
  const [showAll, setShowAll] = useState(false);
  const [saving, setSaving] = useState(false);

  /* Fill the form once: from the channel being edited or copied, else from
     the defaults a new channel starts with. */
  useEffect(() => {
    if (base) return;
    if (loadId && !detailQuery.data) return;
    if (loadId && !catalogQuery.data) return;
    const loaded = detailQuery.data || getDefaultChannelFormValues();
    const settings = readJson<Record<string, unknown>>(loaded.settings, {});
    const costRows = readJson<CostRow[]>(loaded.provider_cost_prices, []);
    const mapping = readJson<Record<string, string>>(loaded.model_mapping, {});
    const multiplier = Number(settings.cost_multiplier) || 0;
    const mode: CostMode =
      multiplier > 0 || !costRows.length ? 'ratio' : 'fixed';
    setBase(loaded);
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
    setLane((loaded.groups || [])[0] || 'direct');
    setType(Number(loaded.type) || 14);
    setBaseUrl(String(loaded.base_url || ''));
    setCostMode(mode);
    setPercent(multiplier > 0 ? String(round(multiplier * 100, 2)) : '');
    setRows(
      (loaded.models || []).map((model) => ({
        cost: costTextFor(
          costRows.find((row) => row.model_name === model),
          mode,
          catalog.get(model),
        ),
        model,
        on: true,
        upstream:
          mapping[model] && mapping[model] !== model ? mapping[model] : '',
      })),
    );
  }, [base, catalog, catalogQuery.data, copyOf, detailQuery.data, loadId, t]);

  const stored = useMemo(() => new Set(base?.models || []), [base?.models]);
  const poolNames = useMemo(
    () => (sourceId ? [...stored] : []),
    [sourceId, stored],
  );
  const pools = useModelOpsPoolsQuery(poolNames).data;
  const observeNew =
    readJson<Record<string, unknown>>(base?.settings, {}).observe_new_routes ===
    true;

  const upstreams = useMemo(
    () =>
      [
        ...new Set(
          sources.map((item) => item.tag?.trim() || '').filter(Boolean),
        ),
      ].sort(),
    [sources],
  );
  const kindOptions: Array<[string, string]> = [
    ...((KINDS as readonly string[]).includes(kind)
      ? []
      : [[kind, kind] as [string, string]]),
    ...KINDS.map((value) => [value, value] as [string, string]),
  ].map(([value]) => [
    value,
    t(`page.console.modelOps.sourceType.${value}`, {
      defaultValue: KIND_DEFAULTS[value] || value,
    }),
  ]);
  const laneOptions: Array<[string, string]> = (
    lanes.length ? lanes.map((item) => item.slug) : ['direct', 'cheap']
  ).map((slug) => [
    slug,
    slug === 'direct'
      ? t('page.console.modelOps.supply.lane.direct', { defaultValue: '稳定' })
      : slug === 'cheap'
        ? t('page.console.modelOps.supply.lane.cheap', {
            defaultValue: 'Agent',
          })
        : lanes.find((item) => item.slug === slug)?.name || slug,
  ]);

  const pickKind = (next: string) => {
    setKind(next);
    if (AGENT_KINDS.has(next) && laneOptions.some(([slug]) => slug === 'cheap'))
      setLane('cheap');
  };

  const detect = async () => {
    const names = await channels.fetchUpstreamModelsMutation.mutateAsync({
      editingChannel: sourceId ? { id: sourceId } : null,
      values: {
        ...(base || getDefaultChannelFormValues()),
        base_url: baseUrl,
        key,
        type,
      },
    });
    setRows((current) => {
      const seen = new Set(current.map((row) => row.model));
      return [
        ...current,
        ...names
          .filter((model) => !seen.has(model))
          .map((model) => ({ cost: '', model, on: false, upstream: '' })),
      ];
    });
  };

  const needle = search.trim().toLowerCase();
  const filtered = rows.filter((row) =>
    needle ? row.model.toLowerCase().includes(needle) : true,
  );
  const visible =
    showAll || needle ? filtered : filtered.slice(0, VISIBLE_ROWS);
  const chosen = rows.filter((row) => row.on);
  const setRow = (model: string, patch: Partial<Row>) =>
    setRows((current) =>
      current.map((row) => (row.model === model ? { ...row, ...patch } : row)),
    );

  const noteFor = (row: Row) => {
    if (!catalog.has(row.model) && !stored.has(row.model)) {
      return t(`${ns}.notInCatalog`, { defaultValue: '不在模型目录' });
    }
    if (!row.on) return t(`${ns}.notChosen`, { defaultValue: '未选' });
    if (!stored.has(row.model) || copyOf) {
      return observeNew || !base
        ? t(`${ns}.newObserved`, { defaultValue: '新 · 保存后进入观察中' })
        : t(`${ns}.newRow`, { defaultValue: '新' });
    }
    const entries = pools?.[row.model]?.[lane as 'cheap' | 'direct'] || [];
    const entry = entries.find(
      (item) => String(item.channel_id) === String(sourceId),
    );
    return entry ? routeRoleLabel(entries, entry, t) : '';
  };

  /* Switching between a percent and a fixed price rewrites each row's text in
     the new unit, so a "72" (percent) is never read as $72 a request. */
  const switchCostMode = (next: CostMode) => {
    setRows((current) =>
      current.map((row) => {
        const official = catalog.get(row.model);
        const parsed = costRowFor(row.model, row.cost, costMode, official);
        return {
          ...row,
          cost: costTextFor(parsed || undefined, next, official),
        };
      }),
    );
    setCostMode(next);
  };

  const warn = AGENT_KINDS.has(kind) && lane === 'direct';
  const keyRequired = !sourceId;
  const canSave =
    Boolean(base) &&
    name.trim().length > 0 &&
    chosen.length > 0 &&
    (!keyRequired || key.trim().length > 0);

  const save = async () => {
    if (!base) return;
    setSaving(true);
    try {
      const settings = readJson<Record<string, unknown>>(base.settings, {});
      const pct = Number(percent);
      if (costMode === 'ratio' && pct > 0) settings.cost_multiplier = pct / 100;
      else delete settings.cost_multiplier;

      const storedRows = readJson<CostRow[]>(base.provider_cost_prices, []);
      const costRows: CostRow[] = [];
      for (const row of chosen) {
        const previous = storedRows.find(
          (item) => item.model_name === row.model,
        );
        const official = catalog.get(row.model);
        if (
          previous &&
          !copyOf &&
          costTextFor(previous, costMode, official) === row.cost
        ) {
          costRows.push(previous);
          continue;
        }
        const next = costRowFor(row.model, row.cost, costMode, official);
        if (next) costRows.push(next);
      }

      const mapping: Record<string, string> = {};
      for (const row of chosen) {
        if (row.upstream.trim() && row.upstream.trim() !== row.model)
          mapping[row.model] = row.upstream.trim();
      }

      const values: ChannelFormValues = {
        ...base,
        base_url: baseUrl,
        groups: [lane],
        key: key.trim(),
        model_mapping: JSON.stringify(mapping),
        models: chosen.map((row) => row.model),
        name: name.trim(),
        provider_cost_prices: JSON.stringify(costRows),
        settings: JSON.stringify(settings),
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
    ? [source?.tag ?? base?.tag, source?.name ?? base?.name]
        .filter(Boolean)
        .join(' · ')
    : '';

  return (
    <Modal
      busy={saving}
      className='cd-dialog lazu-modal-content--xwide'
      open
      title={
        <span className='cd-title'>
          {title}
          {subtitle ? <span className='cd-title__meta'>{subtitle}</span> : null}
        </span>
      }
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      body={
        loading ? (
          <div className='cd-loading'>
            {t(`${ns}.loading`, { defaultValue: '正在读取渠道' })}
          </div>
        ) : (
          <div className='cd-body'>
            <div className='cd-grid cd-grid--2'>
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
            </div>

            <div className='cd-row'>
              <div className='cd-field'>
                <span className='cd-label'>
                  {t(`${ns}.kind`, { defaultValue: '货源' })}
                </span>
                <Segmented
                  label={t(`${ns}.kind`, { defaultValue: '货源' })}
                  options={kindOptions}
                  value={kind}
                  onChange={pickKind}
                />
              </div>
              <div className='cd-field'>
                <span className='cd-label'>
                  {t(`${ns}.lane`, { defaultValue: '线路' })}
                </span>
                <Segmented
                  label={t(`${ns}.lane`, { defaultValue: '线路' })}
                  options={laneOptions}
                  value={lane}
                  onChange={setLane}
                />
              </div>
            </div>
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

            <div className='cd-grid cd-grid--proto'>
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
            </div>

            <label className='cd-field' htmlFor={keyId}>
              <span className='cd-label'>API Key</span>
              <Input
                autoComplete='off'
                id={keyId}
                className='cd-mono'
                placeholder={
                  source?.key_fingerprint
                    ? `sk-••••••••••••••••${source.key_fingerprint}`
                    : ''
                }
                value={key}
                onChange={(event) => setKey(event.target.value)}
              />
            </label>

            <div className='cd-row cd-row--end'>
              <div className='cd-field'>
                <span className='cd-label'>
                  {t(`${ns}.cost`, { defaultValue: '成本' })}
                </span>
                <Segmented<CostMode>
                  label={t(`${ns}.cost`, { defaultValue: '成本' })}
                  options={[
                    [
                      'ratio',
                      t(`${ns}.costRatio`, { defaultValue: '按官价折扣' }),
                    ],
                    [
                      'fixed',
                      t(`${ns}.costFixed`, { defaultValue: '固定单价' }),
                    ],
                  ]}
                  value={costMode}
                  onChange={switchCostMode}
                />
              </div>
              {costMode === 'ratio' ? (
                <label className='cd-field cd-field--pct'>
                  <span className='cd-label'>
                    {t(`${ns}.defaultDiscount`, { defaultValue: '默认折扣' })}
                  </span>
                  <span className='cd-affix'>
                    <Input
                      className='cd-mono'
                      inputMode='decimal'
                      value={percent}
                      onChange={(event) => setPercent(event.target.value)}
                    />
                    <span aria-hidden='true'>%</span>
                  </span>
                </label>
              ) : null}
            </div>

            <section className='cd-models'>
              <div className='cd-models__bar'>
                <b>{t(`${ns}.models`, { defaultValue: '模型' })}</b>
                <span className='cd-mono cd-muted'>
                  {t(`${ns}.modelCount`, {
                    chosen: chosen.length,
                    defaultValue: '已选 {{chosen}} / 检测到 {{total}}',
                    total: rows.length,
                  })}
                </span>
                <span className='cd-hint'>
                  {costMode === 'ratio'
                    ? t(`${ns}.blankHint`, {
                        defaultValue: '留空 = 同名 / 默认折扣',
                      })
                    : t(`${ns}.blankHintFixed`, {
                        defaultValue: '成本填 输入/输出（每百万）',
                      })}
                </span>
                <span className='cd-grow' />
                <input
                  aria-label={t(`${ns}.search`, { defaultValue: '搜索' })}
                  className='cd-search'
                  placeholder={t(`${ns}.search`, { defaultValue: '搜索' })}
                  type='search'
                  value={search}
                  onChange={(event) => setSearch(event.target.value)}
                />
                <Button
                  size='sm'
                  variant='secondary'
                  onClick={() =>
                    setRows((current) =>
                      current.map((row) =>
                        filtered.includes(row) &&
                        (catalog.has(row.model) || stored.has(row.model))
                          ? { ...row, on: true }
                          : row,
                      ),
                    )
                  }
                >
                  {t(`${ns}.selectAll`, { defaultValue: '全选' })}
                </Button>
                <Button
                  loading={channels.fetchUpstreamModelsMutation.isPending}
                  size='sm'
                  variant='secondary'
                  onClick={() => void detect()}
                >
                  {t(`${ns}.detect`, { defaultValue: '检测模型' })}
                </Button>
              </div>
              <table className='cd-table'>
                <tbody>
                  {visible.map((row) => {
                    const locked =
                      !catalog.has(row.model) && !stored.has(row.model);
                    return (
                      <tr key={row.model}>
                        <td className='cd-check'>
                          <Checkbox
                            aria-label={row.model}
                            checked={row.on}
                            disabled={locked}
                            onCheckedChange={(checked: boolean) =>
                              setRow(row.model, { on: checked })
                            }
                          />
                        </td>
                        <td
                          className={`cd-mono${locked ? ' cd-faint' : ' cd-ink'}`}
                        >
                          {row.model}
                        </td>
                        <td>
                          <input
                            aria-label={t(`${ns}.upstreamModel`, {
                              defaultValue: '上游模型名',
                            })}
                            className='cd-cell cd-cell--name'
                            placeholder={row.model}
                            value={row.upstream}
                            onChange={(event) =>
                              setRow(row.model, {
                                upstream: event.target.value,
                              })
                            }
                          />
                        </td>
                        <td>
                          <span
                            className={`cd-cellwrap${costMode === 'ratio' ? ' is-pct' : ''}`}
                          >
                            <input
                              aria-label={t(`${ns}.modelCost`, {
                                defaultValue: '这个模型的成本',
                              })}
                              className='cd-cell cd-cell--cost'
                              inputMode='decimal'
                              placeholder={costMode === 'ratio' ? percent : ''}
                              value={row.cost}
                              onChange={(event) =>
                                setRow(row.model, { cost: event.target.value })
                              }
                            />
                          </span>
                        </td>
                        <td className='cd-note'>{noteFor(row)}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
              {!needle && filtered.length > VISIBLE_ROWS ? (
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
                        count: filtered.length - VISIBLE_ROWS,
                        defaultValue: '··· 展开其余 {{count}} 个',
                      })}
                </button>
              ) : null}
            </section>
          </div>
        )
      }
      footer={
        <div className='cd-foot'>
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
      }
    />
  );
}
