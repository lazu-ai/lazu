import { useQuery } from '@tanstack/react-query';
import {
  Activity,
  Ban,
  Check,
  Copy,
  Gauge,
  LayoutGrid,
  List,
  Search,
  Table2,
  Terminal,
  Workflow,
} from 'lucide-react';
import { memo, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router-dom';
import {
  applyLanePeak,
  contextLengthOf,
  formatContextLength,
  heroPriceOf,
  officialHeroPrice,
  formatTierThreshold,
  healthTone,
  laneContextTier,
  laneListPrice,
  modelPrimaryContextTier,
  releaseDateOf,
  resolveLanes,
  type CatalogModel,
  type CatalogPricing,
  type ContextTier,
  type Lane,
} from './catalog';
import { catalogQueryOptions } from './catalog-query';
import {
  buildSnippet,
  endpointLabel,
  highlightSnippet,
  SAMPLE_LANGUAGES,
  type SampleLanguage,
} from './code-samples';
import { LaneBlock, LaneHealthLegend } from './lane-block';
import {
  formatSeconds,
  formatTps,
  formatUptime,
  LaneCharts,
  type ChartLane,
} from './lane-charts';
import { DetailSection, ModelFacts, money } from './model-facts';
import { Badge } from '../../components/ui/badge';
import { Button } from '../../components/ui/button';
import ConsolePage from '../../components/ui/console-page';
import { EmptyState } from '../../components/ui/empty-state';
import { ErrorState } from '../../components/ui/error-state';
import { Input } from '../../components/ui/input';
import { LoadingState } from '../../components/ui/loading-state';
import { Modal } from '../../components/ui/modal';
import { ProviderLogo } from '../../components/ui/provider-icons';
import { Select } from '../../components/ui/select';
import { StatusDot } from '../../components/ui/status-dot';
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '../../components/ui/tabs';
import { getExternalAPIBaseURL } from '../../helpers/apiUrl';
import {
  modelDisplayName,
  prettyModelName,
} from '../../lib/model-display-name';
import {
  groupByMaker,
  makerBrand,
  makerLabel,
  makerOf,
} from '../../lib/model-makers';
import './model-plaza.css';

const apiBaseURL = () =>
  getExternalAPIBaseURL(window.location.origin, window.location.hostname);

function CopyButton({
  className,
  iconOnly = false,
  label,
  value,
}: {
  className?: string;
  iconOnly?: boolean;
  label: string;
  value: string;
}) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  return (
    <button
      className={className ? `plaza-copy ${className}` : 'plaza-copy'}
      type='button'
      aria-label={label}
      title={iconOnly ? label : undefined}
      onClick={() => {
        navigator.clipboard?.writeText(value).then(() => {
          setCopied(true);
          window.setTimeout(() => setCopied(false), 1600);
        });
      }}
    >
      {copied ? <Check size={13} /> : <Copy size={13} />}
      {iconOnly
        ? null
        : copied
          ? t('page.console.plaza.detail.copied', { defaultValue: '已复制' })
          : label}
    </button>
  );
}

const priceOf = (
  p: CatalogPricing | undefined,
  key: 'input' | 'output' | 'cache_read',
) => {
  if (!p) return undefined;
  if (key === 'input') return p.input_per_million ?? p.input;
  if (key === 'output') return p.output_per_million ?? p.output;
  return p.cache_read_per_million ?? p.cache_read;
};

const laneOffPercent = (lane: Lane, model: CatalogModel) => {
  const list = laneListPrice(lane, model).input;
  const mine = priceOf(lane.your_price, 'input');
  if (list == null || mine == null || list <= 0 || mine >= list) return 0;
  return Math.round((1 - mine / list) * 100);
};

const EXTRA_DIMS: {
  key: string;
  label: string;
  pick: (p?: CatalogPricing) => number | undefined;
  unit?: string;
}[] = [
  { key: 'imageInput', label: '图像输入', pick: (p) => p?.image_input },
  { key: 'imageOutput', label: '图像输出', pick: (p) => p?.image_output },
  { key: 'audioInput', label: '音频输入', pick: (p) => p?.audio_input },
  { key: 'audioOutput', label: '音频输出', pick: (p) => p?.audio_output },
];

function ExtraPriceChips({
  lanes,
  model,
}: {
  lanes: Lane[];
  model: CatalogModel;
}) {
  const { t } = useTranslation();
  const chips = lanes.flatMap((lane) =>
    EXTRA_DIMS.map((dim) => ({
      ...dim,
      lane,
      value: applyLanePeak(
        dim.pick(lane.your_price) ??
          dim.pick(lane.pricing) ??
          (lane.key === 'stable'
            ? (dim.pick(model.your_price) ?? dim.pick(model.pricing))
            : undefined),
        lane,
      ),
    })).filter((dim) => dim.value != null),
  );
  if (!chips.length) return null;
  return (
    <div className='plaza-xchips'>
      <span className='plaza-xchips__label'>
        {t('page.console.plaza.detail.extraDims', {
          defaultValue: '其他计费维度',
        })}
      </span>
      {chips.map((chip) => (
        <span key={`${chip.lane.key}-${chip.key}`} className='plaza-xchip'>
          <small>
            {chip.lane.key === 'stable'
              ? t('page.console.plaza.lane.stable', { defaultValue: '稳定' })
              : t('page.console.plaza.lane.agent', { defaultValue: 'Agent' })}
          </small>
          {t(`page.console.plaza.detail.price.${chip.key}`, {
            defaultValue: chip.label,
          })}
          <b>{money(chip.value)}</b>
          <small>
            {chip.unit ||
              t('page.console.plaza.detail.unit.perMtokShort', {
                defaultValue: '/M',
              })}
          </small>
        </span>
      ))}
    </div>
  );
}

/** Long-context prices, lane by lane: the base column is what most requests
 *  pay, the right column is what a request pays once its input passes the
 *  threshold. Shown only when a lane is priced by input length. */
function ContextTierTable({
  lanes,
  model,
}: {
  lanes: Lane[];
  model: CatalogModel;
}) {
  const { t } = useTranslation();
  const tiered = lanes
    .filter((lane) => lane.available !== false)
    .map((lane) => ({ lane, tier: laneContextTier(lane) }))
    .filter((entry): entry is { lane: Lane; tier: ContextTier } =>
      Boolean(entry.tier),
    );
  if (!tiered.length) return null;
  const threshold = formatTierThreshold(tiered[0].tier.threshold);
  const laneLabel = (lane: Lane) =>
    lane.key === 'stable'
      ? t('page.console.plaza.lane.stableFull', { defaultValue: '稳定线路' })
      : t('page.console.plaza.lane.agentFull', { defaultValue: 'Agent 专线' });
  const base = (lane: Lane, key: 'input' | 'output' | 'cache_read') =>
    applyLanePeak(
      priceOf(lane.your_price, key) ??
        (key === 'cache_read'
          ? (priceOf(lane.pricing, 'cache_read') ??
            (lane.key === 'stable'
              ? priceOf(model.pricing, 'cache_read')
              : undefined))
          : laneListPrice(lane, model)[key]),
      lane,
    );
  const baseWrite = (
    lane: Lane,
    key:
      | 'cache_write_5m'
      | 'cache_write_1h'
      | 'cache_write_30m'
      | 'cache_write_12h',
  ) =>
    applyLanePeak(
      lane.your_price?.[`${key}_per_million`] ??
        lane.your_price?.[key] ??
        lane.pricing?.[`${key}_per_million`] ??
        lane.pricing?.[key],
      lane,
    );
  const allRows: Array<{
    key: string;
    label: string;
    base: (lane: Lane) => number | undefined;
    tier: (tier: ContextTier) => number | undefined;
  }> = [
    {
      key: 'input',
      label: t('page.console.plaza.tier.input', { defaultValue: '输入' }),
      base: (lane) => base(lane, 'input'),
      tier: (tier) => tier.input,
    },
    {
      key: 'output',
      label: t('page.console.plaza.tier.output', { defaultValue: '输出' }),
      base: (lane) => base(lane, 'output'),
      tier: (tier) => tier.output,
    },
    {
      key: 'cacheRead',
      label: t('page.console.plaza.tier.cacheRead', { defaultValue: '缓存读' }),
      base: (lane) => base(lane, 'cache_read'),
      tier: (tier) => tier.cache_read,
    },
    {
      key: 'cacheWrite5m',
      label: t('page.console.plaza.detail.price.cacheWrite5m', {
        defaultValue: '缓存写入 5m',
      }),
      base: (lane) => baseWrite(lane, 'cache_write_5m'),
      tier: (tier) => tier.cache_write_5m,
    },
    {
      key: 'cacheWrite30m',
      label: t('page.console.plaza.detail.price.cacheWrite30m', {
        defaultValue: '缓存写入 30m',
      }),
      base: (lane) => baseWrite(lane, 'cache_write_30m'),
      tier: (tier) => tier.cache_write_30m,
    },
    {
      key: 'cacheWrite12h',
      label: t('page.console.plaza.detail.price.cacheWrite12h', {
        defaultValue: '缓存写入 12h',
      }),
      base: (lane) => baseWrite(lane, 'cache_write_12h'),
      tier: (tier) => tier.cache_write_12h,
    },
    {
      key: 'cacheWrite1h',
      label: t('page.console.plaza.detail.price.cacheWrite1h', {
        defaultValue: '缓存写入 1h',
      }),
      base: (lane) => baseWrite(lane, 'cache_write_1h'),
      tier: (tier) => tier.cache_write_1h,
    },
  ];
  const rows = allRows.filter((row) =>
    tiered.some(
      ({ lane, tier }) => row.base(lane) != null || row.tier(tier) != null,
    ),
  );

  return (
    <div className='plaza-tier'>
      <div className='plaza-tier__head'>
        <b>
          {t('page.console.plaza.tier.title', {
            defaultValue: '价格 · 每百万 token',
          })}
        </b>
        <span>
          {t('page.console.plaza.tier.subtitle', {
            defaultValue: '按输入长度分两段',
          })}
        </span>
      </div>
      <div className='plaza-lanetable__wrap'>
        <table className='plaza-lanetable plaza-tier__table'>
          <thead>
            <tr className='plaza-tier__lanes'>
              <th />
              {tiered.map(({ lane }) => (
                <th colSpan={2} key={lane.key}>
                  {laneLabel(lane)}
                </th>
              ))}
            </tr>
            <tr>
              <th />
              {tiered.map(({ lane, tier }) => [
                <th key={`${lane.key}-base`}>
                  {t('page.console.plaza.tier.below', {
                    defaultValue: '≤ {{threshold}} 输入',
                    threshold: formatTierThreshold(tier.threshold),
                  })}
                </th>,
                <th key={`${lane.key}-long`}>
                  {t('page.console.plaza.tier.above', {
                    defaultValue: '> {{threshold}} 输入',
                    threshold: formatTierThreshold(tier.threshold),
                  })}
                </th>,
              ])}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr key={row.key}>
                <td>{row.label}</td>
                {tiered.map(({ lane, tier }) => [
                  <td className='plaza-tier__base' key={`${lane.key}-base`}>
                    <b>{money(row.base(lane)) ?? '—'}</b>
                  </td>,
                  <td className='plaza-tier__long' key={`${lane.key}-long`}>
                    {money(row.tier(tier) ?? row.base(lane)) ?? '—'}
                  </td>,
                ])}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className='plaza-tier__rule'>
        {t('page.console.plaza.tier.rule', {
          defaultValue:
            '按一次请求的输入 token 数判定，缓存命中的部分也算在内。超过 {{threshold}} 时，这次请求的输入和输出都按高段价计；没超过就按左边的价格，大多数请求都在这一段。',
          threshold,
        })}
      </p>
    </div>
  );
}

function CodeSamples({ model }: { model: CatalogModel }) {
  const { t } = useTranslation();
  const endpoints = (model.supported_endpoints || []).filter(
    (endpoint) => endpoint.path,
  );
  const fallback = endpoints.length
    ? endpoints
    : [{ type: 'openai', path: '/v1/chat/completions', method: 'POST' }];
  const [endpointIdx, setEndpointIdx] = useState(0);
  const [language, setLanguage] = useState<SampleLanguage>('curl');
  const endpointPanel = (endpoint: (typeof fallback)[number]) => {
    const activeCode = buildSnippet(language, endpoint, model.id, apiBaseURL());
    return (
      <Tabs
        className='plaza-code__language-tabs'
        value={language}
        onValueChange={(value) => setLanguage(value as SampleLanguage)}
      >
        <div className='plaza-code__panel'>
          <div className='plaza-code__bar'>
            <TabsList className='plaza-code__langs'>
              {SAMPLE_LANGUAGES.map((lang) => (
                <TabsTrigger key={lang.key} value={lang.key}>
                  {lang.label}
                </TabsTrigger>
              ))}
            </TabsList>
            <span className='plaza-code__ep'>
              <b>{String(endpoint.method || 'POST').toUpperCase()}</b>
              {endpoint.path}
              {endpoint.mode ? (
                <small>
                  {' · '}
                  {endpoint.mode === 'native'
                    ? t('page.console.plaza.detail.endpoint.native', {
                        defaultValue: '原生',
                      })
                    : t('page.console.plaza.detail.endpoint.bridged', {
                        defaultValue: '转换',
                      })}
                </small>
              ) : null}
            </span>
            <CopyButton
              className='plaza-copy--dark'
              label={t('page.console.plaza.detail.copy', {
                defaultValue: '复制',
              })}
              value={activeCode}
            />
          </div>
          {SAMPLE_LANGUAGES.map((lang) => {
            const code = buildSnippet(
              lang.key,
              endpoint,
              model.id,
              apiBaseURL(),
            );
            return (
              <TabsContent
                key={lang.key}
                className='plaza-code__language-panel'
                value={lang.key}
              >
                <pre>{highlightSnippet(code, lang.key)}</pre>
              </TabsContent>
            );
          })}
        </div>
      </Tabs>
    );
  };

  if (fallback.length === 1) {
    return <div className='plaza-code'>{endpointPanel(fallback[0])}</div>;
  }

  return (
    <Tabs
      className='plaza-code'
      value={String(endpointIdx)}
      onValueChange={(value) => setEndpointIdx(Number(value))}
    >
      <TabsList className='plaza-code__eptabs'>
        {fallback.map((endpoint, index) => (
          <TabsTrigger
            key={`${endpoint.type}-${endpoint.path}`}
            value={String(index)}
          >
            {endpointLabel(endpoint.type)}
          </TabsTrigger>
        ))}
      </TabsList>
      {fallback.map((endpoint, index) => (
        <TabsContent
          key={`${endpoint.type}-${endpoint.path}`}
          className='plaza-code__endpoint-panel'
          value={String(index)}
        >
          {endpointPanel(endpoint)}
        </TabsContent>
      ))}
    </Tabs>
  );
}

function ModelDetail({ model }: { model: CatalogModel }) {
  const { t } = useTranslation();
  const lanes = resolveLanes(model);
  const efforts = model.reasoning_options?.efforts || [];
  const canSwitchOffThinking = Boolean(model.reasoning_options?.toggle);
  const unsupported = model.unsupported_params || [];

  // Best (lowest) effective in/out price across lanes, for the hero card;
  // the off% is the steepest lane discount so the header matches the table.
  const bestPrice = (key: 'input' | 'output') => {
    const values = lanes
      .filter((lane) => lane.available !== false)
      .map((lane) =>
        applyLanePeak(
          priceOf(lane.your_price, key) ?? laneListPrice(lane, model)[key],
          lane,
        ),
      )
      .filter((value): value is number => value != null);
    return values.length ? Math.min(...values) : undefined;
  };
  const bestOff = Math.max(
    0,
    ...lanes.map((lane) => laneOffPercent(lane, model)),
  );
  const heroIn = bestPrice('input');
  const heroOut = bestPrice('output');

  return (
    <div className='plaza-detail'>
      <ModelFacts
        model={model}
        price={{ input: heroIn, off: bestOff, output: heroOut }}
      >
        <DetailSection
          icon={Workflow}
          title={t('page.console.plaza.detail.lanes', { defaultValue: '线路' })}
        >
          <div className='plaza-detail__lanes-head'>
            <LaneHealthLegend className='plaza-detail__legend' />
          </div>
          <div className='plaza-detail__lanes'>
            {lanes.map((lane) => (
              <LaneBlock
                key={lane.key}
                lane={lane}
                model={model}
                variant='detail'
              />
            ))}
          </div>
          <ExtraPriceChips lanes={lanes} model={model} />
          <ContextTierTable lanes={lanes} model={model} />
        </DetailSection>
      </ModelFacts>

      <DetailSection
        icon={Activity}
        title={t('page.console.plaza.detail.performance', {
          defaultValue: '近 72 小时',
        })}
      >
        <LaneCharts
          lanes={chartLanesOf(model, t)}
          textModel={kindOf(model) === 'text'}
        />
      </DetailSection>

      {efforts.length || canSwitchOffThinking ? (
        <DetailSection
          icon={Gauge}
          title={t('page.console.plaza.detail.thinking', {
            defaultValue: '思考深度',
          })}
        >
          <p className='plaza-detail__hint'>
            {t('page.console.plaza.detail.thinkingHint', {
              defaultValue: 'reasoning.effort 可选值，从低到高',
            })}
          </p>
          <div className='plaza-detail__levels'>
            {canSwitchOffThinking ? (
              <span className='plaza-cap'>
                {t('page.console.plaza.detail.thinkingToggle', {
                  defaultValue: '可关闭',
                })}
              </span>
            ) : null}
            {efforts.map((level) => (
              <code key={level} className='plaza-level'>
                {level}
              </code>
            ))}
          </div>
        </DetailSection>
      ) : null}

      {unsupported.length ? (
        <DetailSection
          icon={Ban}
          title={t('page.console.plaza.detail.unsupported', {
            defaultValue: '不支持的参数',
          })}
        >
          <div className='plaza-detail__levels'>
            {unsupported.map((param) => (
              <code key={param} className='plaza-param-off'>
                {param}
              </code>
            ))}
            <span className='plaza-detail__hint'>
              {unsupported.includes('temperature')
                ? t('page.console.plaza.detail.unsupportedTemperature', {
                    defaultValue: '这个模型固定采样，请求里别带这个参数',
                  })
                : t('page.console.plaza.detail.unsupportedHint', {
                    defaultValue: '请求里别带这些参数',
                  })}
            </span>
          </div>
        </DetailSection>
      ) : null}

      <DetailSection
        icon={Terminal}
        title={t('page.console.plaza.detail.example', {
          defaultValue: '代码示例',
        })}
      >
        <CodeSamples model={model} />
      </DetailSection>

      {model.deprecation_date ? (
        <p className='plaza-detail__meta'>
          {t('page.console.plaza.detail.deprecation', {
            defaultValue: '弃用日期 {{date}}',
            date: model.deprecation_date,
          })}
        </p>
      ) : null}
    </div>
  );
}

/** Every open lane is measurably down. Worth a card-level badge: it is the one
 *  thing a reader scanning the grid must not have to open a card to learn.
 *  Lanes with no evidence at all stay silent — "no data" is not "down". */
const lanesAreDown = (lanes: Lane[]) => {
  const open = lanes.filter((lane) => lane.available !== false);
  return (
    open.length > 0 &&
    open.every(
      (lane) => lane.health != null && healthTone(lane.health) === 'bad',
    )
  );
};

type ModelPlazaMode = 'public' | 'console';

export function ModelCatalogPlaza({
  mode = 'console',
}: {
  mode?: ModelPlazaMode;
}) {
  const { t } = useTranslation();
  const [search, setSearch] = useState('');
  const [activeProvider, setActiveProvider] = useState('all');
  const [selected, setSelected] = useState<CatalogModel | null>(null);
  const [lane, setLane] = useState<PlazaLane>('agent');
  const [sort, setSort] = useState<PlazaSort>('newest');
  const [kind, setKind] = useState<PlazaKind>('');
  const [view, setView] = useState<PlazaView>(readPlazaView);
  const isPublic = mode === 'public';
  const changeView = (next: PlazaView) => {
    setView(next);
    try {
      window.localStorage.setItem(PLAZA_VIEW_KEY, next);
    } catch {
      // Private mode: the choice lasts for this visit only.
    }
  };

  const catalog = useQuery(catalogQueryOptions(mode));

  /* The ⌘K palette links here with ?model=<id>: open that model's detail
     once the catalog has it, then drop the parameter. */
  const [searchParams, setSearchParams] = useSearchParams();
  const requestedModel = isPublic ? '' : searchParams.get('model') || '';
  useEffect(() => {
    if (!requestedModel || !catalog.data) return;
    const found = catalog.data.find((model) => model.id === requestedModel);
    if (found) setSelected(found);
    setSearchParams(
      (current) => {
        const next = new URLSearchParams(current);
        next.delete('model');
        return next;
      },
      { replace: true },
    );
  }, [catalog.data, requestedModel]);

  // A background refresh that fails keeps the directory already on screen;
  // only a load with nothing to show becomes an error.
  const catalogFailed = catalog.isError && !catalog.data;

  // A viewer on a price plan sees one line saying so; the per-lane marks
  // carry the figures.
  const viewerOnPlan =
    !isPublic &&
    (catalog.data || []).some((model) =>
      (model.lanes || []).some((lane) => (lane.plan_discount_pct ?? 0) > 0),
    );

  // The catalog arrives in display order — the operator's maker order, then
  // newest release first — so grouping keeps both orders as sent.
  const makerGroups = useMemo(
    () =>
      groupByMaker(
        catalog.data || [],
        (model) =>
          makerOf(model.maker, {
            id: model.id,
            name: model.name,
            owned_by: model.owned_by,
          }),
        (model) => model.maker_rank,
      ).map(({ maker, rows }) => ({
        brand: makerBrand(maker, {
          id: rows[0]?.id,
          name: rows[0]?.name,
          owned_by: rows[0]?.owned_by,
        }),
        label: makerLabel(maker, t),
        maker: maker || 'other',
        models: rows,
      })),
    [catalog.data, t],
  );

  const providerOptions = useMemo(
    () =>
      makerGroups.map(({ brand, label, maker, models }) => ({
        brand,
        count: models.length,
        label,
        maker,
      })),
    [makerGroups],
  );

  useEffect(() => {
    if (
      activeProvider !== 'all' &&
      !providerOptions.some(({ maker }) => maker === activeProvider)
    ) {
      setActiveProvider('all');
    }
  }, [activeProvider, providerOptions]);

  const kindCounts = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const model of catalog.data || []) {
      const key = kindOf(model);
      counts[key] = (counts[key] || 0) + 1;
    }
    return counts;
  }, [catalog.data]);

  // The maker chips only show above the cards, so they only filter there.
  const providerFilter = view === 'cards' ? activeProvider : 'all';
  const groups = useMemo(() => {
    const query = search.trim().toLowerCase();
    return makerGroups
      .filter(
        ({ maker }) => providerFilter === 'all' || maker === providerFilter,
      )
      .map((group) => ({
        ...group,
        models: group.models.filter(
          (model) =>
            (!kind || kindOf(model) === kind) &&
            (query
              ? `${model.id} ${model.family || ''} ${modelDisplayName(model.id, model.name)} ${group.label} ${group.brand.companyName}`
                  .toLowerCase()
                  .includes(query)
              : true),
        ),
      }))
      .filter((group) => group.models.length > 0);
  }, [providerFilter, kind, makerGroups, search]);

  const brandByModel = useMemo(() => {
    const brands = new Map<
      string,
      { brand: ReturnType<typeof makerBrand>; label: string }
    >();
    for (const { brand, label, models } of makerGroups) {
      for (const model of models) brands.set(model.id, { brand, label });
    }
    return brands;
  }, [makerGroups]);

  const totalModels = catalog.data?.length || 0;

  const allProvidersLabel = t('page.console.plaza.provider.all', {
    defaultValue: '全部',
  });
  const selectedBrand = selected
    ? makerBrand(selected.maker, {
        id: selected.id,
        name: selected.name,
        owned_by: selected.owned_by,
      })
    : null;

  return (
    <ConsolePage
      className={isPublic ? 'plaza-page plaza-public' : 'plaza-page'}
      badge='MODELS'
      title={t('page.console.plaza.title', { defaultValue: '模型广场' })}
      description={
        totalModels
          ? t('page.console.plaza.descriptionCounted', {
              count: totalModels,
              defaultValue: '{{count}} 个模型',
            })
          : undefined
      }
      actions={
        isPublic ? undefined : (
          <Button render={<Link to='/console/token' />} variant='primary'>
            {t('page.console.plaza.createKey', {
              defaultValue: '创建 API Key',
            })}
          </Button>
        )
      }
    >
      {viewerOnPlan ? (
        <div className='plaza-discbar'>
          <b>
            {t('page.console.plaza.discount.title', {
              defaultValue: '专属折扣',
            })}
          </b>
          <Link className='plaza-discbar__link' to='/console/personal'>
            {t('page.console.plaza.discount.details', {
              defaultValue: '明细',
            })}
          </Link>
        </div>
      ) : null}

      <div className='plaza-tools'>
        <div className='plaza-tools__search'>
          <Search aria-hidden='true' size={15} />
          <Input
            aria-label={t('page.console.plaza.search', {
              defaultValue: '搜索模型',
            })}
            placeholder={t('page.console.plaza.search', {
              defaultValue: '搜索模型',
            })}
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
        <Tabs
          value={lane}
          onValueChange={(value) => setLane(value as PlazaLane)}
        >
          <TabsList
            aria-label={t('page.console.plaza.lane', { defaultValue: '线路' })}
          >
            <TabsTrigger value='agent'>
              {t('page.console.plaza.lanePrice.agent', {
                defaultValue: 'Agent 专线价',
              })}
            </TabsTrigger>
            <TabsTrigger value='stable'>
              {t('page.console.plaza.lanePrice.stable', {
                defaultValue: '稳定线路价',
              })}
            </TabsTrigger>
          </TabsList>
        </Tabs>
        <Select
          aria-label={t('page.console.plaza.sort.label', {
            defaultValue: '排序',
          })}
          className='plaza-tools__sort'
          onValueChange={(value) => setSort(value as PlazaSort)}
          options={(
            ['newest', 'price', 'uptime', 'speed', 'ttft'] as const
          ).map((value) => ({
            label: t(`page.console.plaza.sort.${value}`),
            value,
          }))}
          value={sort}
        />
        <Tabs
          value={view}
          onValueChange={(value) => changeView(value as PlazaView)}
        >
          <TabsList
            aria-label={t('page.console.plaza.view.label', {
              defaultValue: '视图',
            })}
          >
            <TabsTrigger data-plaza-view='cards' value='cards'>
              <List aria-hidden='true' size={14} />
              {t('page.console.plaza.view.cards', { defaultValue: '列表' })}
            </TabsTrigger>
            <TabsTrigger data-plaza-view='table' value='table'>
              <Table2 aria-hidden='true' size={14} />
              {t('page.console.plaza.view.table', { defaultValue: '表格' })}
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </div>

      {catalog.data ? (
        <Tabs
          value={kind}
          onValueChange={(value) => setKind(value as PlazaKind)}
        >
          <TabsList className='plaza-kinds' variant='line'>
            <TabsTrigger value=''>
              {t('page.console.plaza.kind.all', { defaultValue: '全部' })}
              <span className='plaza-kinds__count'>{totalModels}</span>
            </TabsTrigger>
            {PLAZA_KINDS.filter((key) => kindCounts[key]).map((key) => (
              <TabsTrigger key={key} value={key}>
                {t(`page.console.plaza.kind.${key}`)}
                <span className='plaza-kinds__count'>{kindCounts[key]}</span>
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      ) : null}

      {view === 'cards' &&
      !catalog.isLoading &&
      catalog.data &&
      providerOptions.length ? (
        <nav
          aria-label={t('page.console.plaza.provider.filterLabel', {
            defaultValue: '按厂商筛选模型',
          })}
          className='plaza-provider-nav'
        >
          <button
            aria-label={t('page.console.plaza.provider.optionLabel', {
              company: allProvidersLabel,
              count: catalog.data?.length || 0,
              defaultValue: '{{company}}，{{count}} 个模型',
            })}
            aria-pressed={activeProvider === 'all'}
            className='plaza-provider-chip'
            onClick={() => setActiveProvider('all')}
            type='button'
          >
            <span className='plaza-provider-chip__all' aria-hidden='true'>
              <LayoutGrid size={15} />
            </span>
            <span>{allProvidersLabel}</span>
            <span className='plaza-provider-chip__count' aria-hidden='true'>
              {catalog.data?.length || 0}
            </span>
          </button>
          {providerOptions.map(({ brand, count, label, maker }) => (
            <button
              aria-label={t('page.console.plaza.provider.optionLabel', {
                company: label,
                count,
                defaultValue: '{{company}}，{{count}} 个模型',
              })}
              aria-pressed={activeProvider === maker}
              className='plaza-provider-chip'
              key={maker}
              onClick={() => setActiveProvider(maker)}
              type='button'
            >
              <ProviderLogo brand={brand} decorative size={25} />
              <span>{label}</span>
              <span className='plaza-provider-chip__count' aria-hidden='true'>
                {count}
              </span>
            </button>
          ))}
        </nav>
      ) : null}

      {catalog.isLoading ? <LoadingState /> : null}

      {catalogFailed ? (
        <ErrorState
          action={
            <Button onClick={() => catalog.refetch()} variant='ghost'>
              {t('legacy.i18n.retry.e2d53a6d3a')}
            </Button>
          }
          title={t('page.console.plaza.error.title', {
            defaultValue: '模型目录加载失败',
          })}
          error={catalog.error}
        />
      ) : null}

      {!catalog.isLoading && !catalogFailed && !groups.length ? (
        <EmptyState
          title={t('page.console.plaza.empty.title', {
            defaultValue: '没有可用模型',
          })}
          description={t('page.console.plaza.empty.description', {
            defaultValue: '当前的模型策略没有匹配到任何模型。',
          })}
        />
      ) : null}

      {/* The key to the bars on every card; it names no figure, so it paints
          with the frame instead of waiting for the catalog. */}
      {catalogFailed || view !== 'cards' ? null : (
        <LaneHealthLegend className='plaza-legend' />
      )}

      {/* One continuous grid. Grouping by maker left a row with one card and
          two empty slots for every small maker; the maker now rides on each
          card and in the filter above, and the grid keeps the catalog's own
          order (maker order, then newest release first). */}
      {groups.length && view === 'table' ? (
        <CatalogTable
          brandOf={(model) =>
            brandByModel.get(model.id) || {
              brand: makerBrand(model.maker, model),
              label: makerLabel(model.maker || '', t),
            }
          }
          lane={lane}
          models={groups.flatMap(({ models }) => models)}
          onSelect={setSelected}
          sort={sort}
        />
      ) : null}

      {groups.length && view === 'cards' ? (
        <div className='plaza-grid'>
          {groups.flatMap(({ brand, label, models }) =>
            models.map((model) => (
              <CatalogCard
                key={model.id}
                model={model}
                isPublic={isPublic}
                onSelect={setSelected}
                maker={{ brand, label }}
              />
            )),
          )}
        </div>
      ) : null}

      <Modal
        className='lazu-modal-content--wide'
        open={Boolean(selected)}
        title={
          selected ? (
            <span className='plaza-detail__title'>
              {selectedBrand ? (
                <ProviderLogo brand={selectedBrand} decorative size={28} />
              ) : null}
              <span className='plaza-detail__title-id'>
                {modelDisplayName(selected.id, selected.name)}
              </span>
              <CopyButton
                className='plaza-copy--title'
                label={t('page.console.plaza.detail.copyId', {
                  defaultValue: '复制模型 ID',
                })}
                value={selected.id}
              />
              {selected.accessible === false ? (
                <Badge variant='warning'>
                  {t('page.console.plaza.unavailable', {
                    defaultValue: '不可用',
                  })}
                </Badge>
              ) : (
                <Badge variant='success'>
                  {t('page.console.plaza.available', { defaultValue: '可用' })}
                </Badge>
              )}
              {selected.is_new_release ? (
                <Badge variant='info'>
                  {t('page.console.plaza.newRelease', {
                    defaultValue: '新发布',
                  })}
                </Badge>
              ) : null}
              {selected.open_source ? (
                <Badge>
                  {t('page.console.plaza.detail.openSource', {
                    defaultValue: '开源',
                  })}
                </Badge>
              ) : null}
            </span>
          ) : null
        }
        description={
          selected && selectedBrand
            ? [selectedBrand.companyName, selected.family]
                .filter(Boolean)
                .filter((value, index, all) => all.indexOf(value) === index)
                .join(' · ')
            : undefined
        }
        onOpenChange={(open) => {
          if (!open) setSelected(null);
        }}
        footer={
          selected ? (
            <Button variant='ghost' onClick={() => setSelected(null)}>
              {t('page.console.plaza.close', { defaultValue: '关闭' })}
            </Button>
          ) : null
        }
        body={
          selected ? <ModelDetail key={selected.id} model={selected} /> : null
        }
      />
    </ConsolePage>
  );
}

export default ModelCatalogPlaza;

const CatalogCard = memo(function CatalogCard({
  model,
  isPublic,
  onSelect,
  maker,
}: {
  model: CatalogModel;
  isPublic: boolean;
  onSelect: (model: CatalogModel) => void;
  maker?: { brand: ReturnType<typeof makerBrand>; label: string };
}) {
  const { t } = useTranslation();
  const context = contextLengthOf(model);
  const lanes = resolveLanes(model);
  const released = releaseDateOf(model);
  const allDown = lanesAreDown(lanes);
  const primaryTier = modelPrimaryContextTier(model, lanes);
  const statusBadge =
    model.accessible === false ||
    !lanes.some((lane) => lane.available !== false) ? (
      <Badge variant='warning'>
        {t('page.console.plaza.unavailable', {
          defaultValue: '不可用',
        })}
      </Badge>
    ) : allDown ? (
      <Badge variant='danger'>
        {t('page.console.plaza.health.unavailable', {
          defaultValue: '当前不可用',
        })}
      </Badge>
    ) : model.is_new_release ? (
      <Badge variant='info'>
        {t('page.console.plaza.newRelease', {
          defaultValue: '新发布',
        })}
      </Badge>
    ) : null;
  const metaText = [
    released
      ? t('page.console.plaza.releasedOn', {
          date: released,
          defaultValue: '{{date}} 发布',
        })
      : null,
    context
      ? t('page.console.plaza.contextWindow', {
          defaultValue: '{{size}} 上下文',
          size: formatContextLength(context),
        })
      : null,
  ]
    .filter(Boolean)
    .join(' · ');
  return (
    <article key={model.id} className='plaza-card'>
      <button
        aria-label={model.id}
        className='plaza-card__open'
        onClick={() => onSelect(model)}
        type='button'
      />
      <span className='plaza-card__top'>
        <b>{modelDisplayName(model.id, model.name)}</b>
        <CopyButton
          className='plaza-copy--card'
          iconOnly
          label={t('page.console.plaza.detail.copyId', {
            defaultValue: '复制模型 ID',
          })}
          value={model.id}
        />
        {maker ? (
          <span className='plaza-card__maker'>
            <ProviderLogo brand={maker.brand} decorative size={18} />
            {maker.label}
          </span>
        ) : null}
      </span>
      {metaText || statusBadge || primaryTier ? (
        <span className='plaza-card__meta'>
          {metaText ? (
            <span className='plaza-card__meta-text'>{metaText}</span>
          ) : null}
          {statusBadge || primaryTier ? (
            <span className='plaza-card__badges'>
              {/* Only exceptions earn a badge. Every card carrying a green
                  "可用" chip made the word carry no information at all —
                  54 of them said the same thing. */}
              {statusBadge}
              {primaryTier ? (
                <span className='plaza-tier-chip'>
                  <span className='plaza-tier-chip__dot' aria-hidden='true' />
                  &gt;{formatTierThreshold(primaryTier.threshold)}
                  {primaryTier.compactRatio
                    ? ` ${primaryTier.compactRatio}`
                    : ''}
                </span>
              ) : null}
            </span>
          ) : null}
        </span>
      ) : null}
      <span className='plaza-card__lanes'>
        {lanes.map((lane) => (
          <LaneBlock
            key={lane.key}
            lane={lane}
            model={model}
            // The badge above already says every lane is down;
            // each lane repeating it would say it three times.
            quietStatus={allDown}
            variant='card'
          />
        ))}
      </span>
      {!isPublic ? (
        <span className='plaza-card__facts'>
          {isPublic ? null : (
            <Link
              className='plaza-card__usage'
              to={`/console/usage?model=${encodeURIComponent(model.id)}`}
            >
              {t('page.console.plaza.viewUsage', {
                defaultValue: '查看用量 →',
              })}
            </Link>
          )}
        </span>
      ) : null}
    </article>
  );
});

type PlazaLane = 'agent' | 'stable';
type PlazaView = 'table' | 'cards';
const PLAZA_VIEW_KEY = 'lazu.plaza.view';
const PLAZA_KINDS = [
  'text',
  'image',
  'video',
  'embedding',
  'decision',
] as const;
function readPlazaView(): PlazaView {
  try {
    return window.localStorage.getItem(PLAZA_VIEW_KEY) === 'cards'
      ? 'cards'
      : 'table';
  } catch {
    return 'table';
  }
}
type PlazaKind = '' | 'text' | 'image' | 'video' | 'embedding' | 'decision';
type PlazaSort = 'newest' | 'price' | 'uptime' | 'speed' | 'ttft';

/** What a model produces, for the plaza's tabs (publicsite ModelKind). */
const kindOf = (model: CatalogModel): Exclude<PlazaKind, ''> => {
  for (const modality of model.output_modalities || []) {
    if (
      modality === 'video' ||
      modality === 'image' ||
      modality === 'embedding' ||
      modality === 'decision'
    )
      return modality;
  }
  return 'text';
};

const pickLane = (model: CatalogModel, key: PlazaLane) => {
  const lanes = resolveLanes(model).filter((lane) => lane.available !== false);
  return lanes.find((lane) => lane.key === key) || lanes[0];
};

/** publicsite MoneyShort: two to five decimals, trailing zeros dropped. */
const usd = (value?: number) => {
  if (value == null) return '—';
  if (value >= 1) return `$${value.toFixed(2)}`;
  const text = String(Number(value.toFixed(5)));
  const decimals = text.split('.')[1]?.length ?? 0;
  return decimals < 2 ? `$${value.toFixed(2)}` : `$${text}`;
};

const laneFigures = (
  model: CatalogModel,
  key: PlazaLane,
  t: (key: string, options?: Record<string, unknown>) => string,
) => {
  const lane = pickLane(model, key);
  const hero = lane ? heroPriceOf(lane, model) : null;
  const health = lane?.health;
  const text = kindOf(model) === 'text';
  const price = (list?: number, mine?: number) => mine ?? list;
  let input = '—';
  let output = '—';
  let sortPrice: number | undefined;
  // The chip and the cell read the same number: the price shown against
  // the model's official price for that billing unit.
  const shown = hero ? price(hero.list, hero.mine) : undefined;
  const official = hero ? officialHeroPrice(model, hero.kind) : undefined;
  const save =
    shown != null &&
    official != null &&
    official > 0 &&
    shown / official < 0.995
      ? Math.round((1 - shown / official) * 100)
      : undefined;
  if (hero?.kind === 'input' || hero?.kind === 'output') {
    const inValue =
      hero.kind === 'input' ? price(hero.list, hero.mine) : undefined;
    input = usd(inValue);
    output = usd(
      hero.kind === 'input'
        ? price(hero.listOut, hero.mineOut)
        : price(hero.list, hero.mine),
    );
    sortPrice = inValue;
  } else if (hero?.kind === 'perCall') {
    output = `${usd(price(hero.list, hero.mine))}${t('page.console.plaza.table.perCall', { defaultValue: '/次' })}`;
  } else if (hero?.kind === 'perSecond') {
    output = t('page.console.plaza.table.from', {
      defaultValue: '{{price}} 起',
      price: `${usd(price(hero.list, hero.mine))}/s`,
    });
  }
  const measured = health?.observed_window !== 'none';
  const ttft =
    measured && health?.ttft_p50_ms && health.ttft_p50_ms > 0
      ? health.ttft_p50_ms
      : undefined;
  return {
    save,
    input,
    output,
    sortPrice,
    ttft: formatSeconds(ttft),
    sortTtft: ttft,
    tps: text && measured ? formatTps(health?.output_tps) : '—',
    sortTps: text && measured ? health?.output_tps : undefined,
    uptime: measured ? formatUptime(health?.availability) : '—',
    sortUptime: measured ? health?.availability : undefined,
    tone: measured ? TONE[healthTone(health)] : 'neutral',
  };
};

const TONE = {
  bad: 'danger',
  neutral: 'neutral',
  ok: 'success',
  warn: 'warning',
} as const;

export const chartLanesOf = (
  model: CatalogModel,
  t: (key: string, options?: Record<string, unknown>) => string,
): ChartLane[] =>
  resolveLanes(model)
    .filter((lane) => lane.available !== false && lane.health)
    .map((lane) => ({
      key: lane.key,
      label:
        lane.key === 'agent'
          ? t('page.console.plaza.table.agent', { defaultValue: 'Agent 专线' })
          : t('page.console.plaza.table.stable', { defaultValue: '稳定线路' }),
      buckets: lane.health?.buckets || [],
      uptime: lane.health?.availability,
      ttft: lane.health?.ttft_p50_ms,
      tps: lane.health?.output_tps,
    }));

function CatalogTable({
  models,
  lane,
  sort,
  brandOf,
  onSelect,
}: {
  models: CatalogModel[];
  lane: PlazaLane;
  sort: PlazaSort;
  brandOf: (model: CatalogModel) => {
    brand: ReturnType<typeof makerBrand>;
    label: string;
  };
  onSelect: (model: CatalogModel) => void;
}) {
  const { t } = useTranslation();
  const rows = useMemo(() => {
    const figured = models.map((model) => ({
      model,
      figures: laneFigures(model, lane, t),
      released: releaseDateOf(model) || '',
    }));
    const by = (
      pick: (row: (typeof figured)[number]) => number | undefined,
      ascending: boolean,
    ) =>
      figured.sort((a, b) => {
        const left = pick(a);
        const right = pick(b);
        if (left == null) return right == null ? 0 : 1;
        if (right == null) return -1;
        return ascending ? left - right : right - left;
      });
    switch (sort) {
      case 'price':
        return by((row) => row.figures.sortPrice, true);
      case 'uptime':
        return by((row) => row.figures.sortUptime, false);
      case 'speed':
        return by((row) => row.figures.sortTps, false);
      case 'ttft':
        return by((row) => row.figures.sortTtft, true);
      default:
        return figured.sort((a, b) => b.released.localeCompare(a.released));
    }
  }, [models, lane, sort, t]);
  return (
    <div className='plaza-table'>
      <table>
        <thead>
          <tr>
            <th className='plaza-table__name'>
              {t('page.console.plaza.table.name', { defaultValue: '模型名称' })}
            </th>
            <th className='r'>
              {t('page.console.plaza.table.input', { defaultValue: '输入 /M' })}
            </th>
            <th className='r'>
              {t('page.console.plaza.table.output', {
                defaultValue: '输出 /M',
              })}
            </th>
            <th className='r'>
              {t('page.console.plaza.table.context', {
                defaultValue: '上下文',
              })}
            </th>
            <th className='r'>
              {t('page.console.plaza.table.ttft', { defaultValue: '首字' })}
            </th>
            <th className='r'>
              {t('page.console.plaza.table.speed', {
                defaultValue: '输出速度',
              })}
            </th>
            <th className='r'>
              {t('page.console.plaza.table.uptime', {
                defaultValue: '7 日可用率',
              })}
            </th>
            <th className='r'>
              {t('page.console.plaza.table.action', { defaultValue: '操作' })}
            </th>
          </tr>
        </thead>
        <tbody>
          {rows.map(({ model, figures }) => {
            const { brand, label } = brandOf(model);
            const save = figures.save;
            const context = contextLengthOf(model);
            const kind = kindOf(model);
            return (
              <tr key={model.id} onClick={() => onSelect(model)}>
                <td>
                  <span className='plaza-table__model'>
                    <ProviderLogo brand={brand} decorative size={18} />
                    <button
                      className='plaza-table__link'
                      onClick={(event) => {
                        event.stopPropagation();
                        onSelect(model);
                      }}
                      type='button'
                    >
                      {label}: {prettyModelName(model.id, model.name)}
                    </button>
                    {save ? <span className='plaza-save'>-{save}%</span> : null}
                  </span>
                </td>
                <td className='num'>{figures.input}</td>
                <td className='num'>{figures.output}</td>
                <td className='num soft'>
                  {context && kind !== 'image' && kind !== 'video'
                    ? formatContextLength(context)
                    : '—'}
                </td>
                <td className='num soft'>{figures.ttft}</td>
                <td className='num soft'>{figures.tps}</td>
                <td className='num'>
                  <StatusDot tone={figures.tone}>{figures.uptime}</StatusDot>
                </td>
                <td className='r'>
                  <button
                    className='plaza-table__action'
                    onClick={(event) => {
                      event.stopPropagation();
                      onSelect(model);
                    }}
                    type='button'
                  >
                    {t('page.console.plaza.table.connect', {
                      defaultValue: '接入 →',
                    })}
                  </button>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
