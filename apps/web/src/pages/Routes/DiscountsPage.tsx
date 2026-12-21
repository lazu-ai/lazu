import { useQuery } from '@tanstack/react-query';
import { ArrowLeft, Search } from 'lucide-react';
import { Fragment, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import {
  heroPriceOf,
  officialPriceOf,
  peakChipOf,
  priceChipOf,
  resolveLanes,
  type CatalogModel,
  type LaneKey,
  type PriceChip,
} from './catalog';
import { catalogQueryOptions } from './catalog-query';
import {
  PlanSummaryCard,
  PriceChips,
  useMyPricePlan,
  zheLabel,
} from './plan-summary';
import { Button } from '../../components/ui/button';
import ConsolePage from '../../components/ui/console-page';
import { ErrorState } from '../../components/ui/error-state';
import { Input } from '../../components/ui/input';
import { LoadingState } from '../../components/ui/loading-state';
import { ProviderLogo } from '../../components/ui/provider-icons';
import { Select } from '../../components/ui/select';
import { Tabs, TabsList, TabsTrigger } from '../../components/ui/tabs';
import {
  groupByMaker,
  makerBrand,
  makerLabel,
  makerOf,
} from '../../lib/model-makers';
import type { TFunction } from 'i18next';
import './model-plaza.css';

const ns = 'page.console.discounts';
const LANES: LaneKey[] = ['stable', 'agent'];

/** $4.80, $0.975, $0.06: cents from a dollar up, three places under it. */
const usd = (value: number) => {
  if (value >= 1) return `$${value.toFixed(2)}`;
  const text = String(Number(value.toFixed(3)));
  const decimals = text.split('.')[1]?.length ?? 0;
  return decimals < 2 ? `$${value.toFixed(2)}` : `$${text}`;
};

type LaneCell = {
  chip: PriceChip | null;
  peak: number | null;
  /** The price paid against the official one, when it is a discount. */
  ratio: number | null;
  text: string;
};

type Row = {
  lanes: Record<LaneKey, LaneCell | null>;
  model: CatalogModel;
  official: string;
};

const embeddingOnly = (model: CatalogModel) =>
  (model.output_modalities || []).includes('embedding');

const laneCell = (
  model: CatalogModel,
  key: LaneKey,
  t: TFunction,
): LaneCell | null => {
  const lane = resolveLanes(model).find(
    (item) => item.key === key && item.available !== false,
  );
  if (!lane) return null;
  const hero = heroPriceOf(lane, model);
  if (!hero) return null;
  const paid = hero.mine ?? hero.list;
  const paidOut = hero.mine != null ? hero.mineOut : hero.listOut;
  let text = usd(paid);
  if (hero.kind === 'perCall')
    text += ` ${t(`${ns}.perCall`, { defaultValue: '/次' })}`;
  else if (hero.kind === 'perSecond')
    text += ` ${t(`${ns}.perSecond`, { defaultValue: '/秒 起' })}`;
  else if (paidOut != null && paidOut > 0 && !embeddingOnly(model))
    text += ` / ${usd(paidOut)}`;
  const official = officialPriceOf(model)[hero.kind];
  const ratio =
    official != null && official > 0 && paid / official < 0.995
      ? paid / official
      : null;
  return {
    chip: priceChipOf(lane, model),
    peak: peakChipOf(lane, model),
    ratio,
    text,
  };
};

const officialText = (model: CatalogModel) => {
  const official = officialPriceOf(model);
  if (official.input == null) return '—';
  return official.output != null && official.output > 0 && !embeddingOnly(model)
    ? `${usd(official.input)} / ${usd(official.output)}`
    : usd(official.input);
};

const discounted = (row: Row) =>
  LANES.some((key) => row.lanes[key]?.chip != null);

type Filter = 'all' | 'discounted' | 'list';

/** 折扣明细: every model the viewer can call, grouped by vendor, with the
 *  official price and what they pay on each lane. */
export default function DiscountsPage() {
  const { t } = useTranslation();
  const catalog = useQuery(catalogQueryOptions('console'));
  const plan = useMyPricePlan();
  const [filter, setFilter] = useState<Filter>('all');
  const [search, setSearch] = useState('');
  const [maker, setMaker] = useState('');

  const groups = useMemo(
    () =>
      groupByMaker(
        catalog.data || [],
        (model) => makerOf(model.maker, model),
        (model) => model.maker_rank,
      ).map(({ maker: key, rows }) => ({
        brand: makerBrand(key, rows[0] ?? {}),
        key: key || 'other',
        label: makerLabel(key, t),
        rows: rows.map(
          (model): Row => ({
            lanes: {
              agent: laneCell(model, 'agent', t),
              stable: laneCell(model, 'stable', t),
            },
            model,
            official: officialText(model),
          }),
        ),
      })),
    [catalog.data, t],
  );

  const all = groups.flatMap((group) => group.rows);
  const discountedCount = all.filter(discounted).length;
  const query = search.trim().toLowerCase();
  const shown = groups
    .filter((group) => !maker || group.key === maker)
    .map((group) => ({
      ...group,
      rows: group.rows.filter(
        (row) =>
          (filter === 'all' || (filter === 'discounted') === discounted(row)) &&
          (!query || row.model.id.toLowerCase().includes(query)),
      ),
    }))
    .filter((group) => group.rows.length > 0);

  const exportCsv = () => {
    const cell = (value: string) => `"${value.replaceAll('"', '""')}"`;
    const chipText = (lane: LaneCell | null) =>
      lane?.chip
        ? lane.chip.kind === 'plan'
          ? t('page.console.plaza.discount.plan', {
              defaultValue: '专属 {{zhe}}折',
              off: Math.round(100 - lane.chip.zhe * 10),
              zhe: lane.chip.zhe,
            })
          : zheLabel(t, lane.chip.zhe)
        : '';
    const head = [
      t(`${ns}.col.model`, { defaultValue: '模型' }),
      t(`${ns}.col.vendor`, { defaultValue: '厂商' }),
      t(`${ns}.col.official`, { defaultValue: '官方价 入 / 出' }),
      t(`${ns}.col.stable`, { defaultValue: '稳定线路' }),
      '',
      t(`${ns}.col.agent`, { defaultValue: 'Agent 专线' }),
      '',
    ];
    const lines = groups.flatMap((group) =>
      group.rows.map((row) => [
        row.model.id,
        group.label,
        row.official,
        row.lanes.stable?.text ?? '',
        chipText(row.lanes.stable),
        row.lanes.agent?.text ?? '',
        chipText(row.lanes.agent),
      ]),
    );
    const csv = [head, ...lines]
      .map((line) => line.map(cell).join(','))
      .join('\n');
    const url = URL.createObjectURL(
      new Blob([`\uFEFF${csv}`], { type: 'text/csv;charset=utf-8' }),
    );
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = 'model-prices.csv';
    anchor.click();
    URL.revokeObjectURL(url);
  };

  return (
    <ConsolePage
      className='plaza-page discounts-page'
      title={t(`${ns}.title`, { defaultValue: '折扣明细' })}
      description={
        <span className='discounts-head'>
          {catalog.data ? (
            <span>
              {t(`${ns}.description`, {
                count: all.length,
                defaultValue: '{{count}} 个模型 · USD / 1M token',
              })}
            </span>
          ) : null}
          <Link className='discounts-back' to='/console/models'>
            <ArrowLeft aria-hidden='true' size={13} />
            {t('page.console.plaza.title', { defaultValue: '模型广场' })}
          </Link>
        </span>
      }
      actions={
        <Button
          disabled={!catalog.data}
          onClick={exportCsv}
          variant='secondary'
        >
          {t(`${ns}.export`, { defaultValue: '导出 CSV' })}
        </Button>
      }
    >
      {plan ? (
        <PlanSummaryCard models={catalog.data || []} plan={plan} />
      ) : null}

      <div className='plaza-tools discounts-tools'>
        <Tabs
          value={filter}
          onValueChange={(value) => setFilter(value as Filter)}
        >
          <TabsList aria-label={t(`${ns}.filter`, { defaultValue: '筛选' })}>
            <TabsTrigger value='all'>
              {t(`${ns}.all`, {
                count: all.length,
                defaultValue: '全部 {{count}}',
              })}
            </TabsTrigger>
            <TabsTrigger value='discounted'>
              {t(`${ns}.discounted`, {
                count: discountedCount,
                defaultValue: '有折扣 {{count}}',
              })}
            </TabsTrigger>
            <TabsTrigger value='list'>
              {t(`${ns}.undiscounted`, {
                count: all.length - discountedCount,
                defaultValue: '无折扣 {{count}}',
              })}
            </TabsTrigger>
          </TabsList>
        </Tabs>
        <div className='plaza-tools__search discounts-tools__search'>
          <Search aria-hidden='true' size={15} />
          <Input
            aria-label={t('page.console.plaza.search', {
              defaultValue: '搜索模型',
            })}
            onChange={(event) => setSearch(event.target.value)}
            placeholder={t('page.console.plaza.search', {
              defaultValue: '搜索模型',
            })}
            value={search}
          />
        </div>
        <Select
          aria-label={t(`${ns}.vendor`, { defaultValue: '厂商' })}
          className='discounts-tools__vendor'
          onValueChange={(value) => setMaker(value === 'all' ? '' : value)}
          options={[
            {
              label: t(`${ns}.allVendors`, { defaultValue: '全部厂商' }),
              value: 'all',
            },
            ...groups.map((group) => ({
              label: group.label,
              value: group.key,
            })),
          ]}
          value={maker || 'all'}
        />
      </div>

      {catalog.isLoading ? <LoadingState /> : null}
      {catalog.isError && !catalog.data ? (
        <ErrorState
          action={
            <Button onClick={() => catalog.refetch()} variant='ghost'>
              {t('common.retry', { defaultValue: '重试' })}
            </Button>
          }
          error={catalog.error}
          title={t('page.console.plaza.error.title', {
            defaultValue: '模型目录加载失败',
          })}
        />
      ) : null}

      {catalog.data ? (
        <div className='plaza-table discounts-table'>
          <table>
            <thead>
              <tr>
                <th className='plaza-table__name'>
                  {t(`${ns}.col.model`, { defaultValue: '模型' })}
                </th>
                <th className='r'>
                  {t(`${ns}.col.official`, { defaultValue: '官方价 入 / 出' })}
                </th>
                <th className='r'>
                  {t(`${ns}.col.stable`, { defaultValue: '稳定线路' })}
                </th>
                <th className='r'>
                  {t(`${ns}.col.agent`, { defaultValue: 'Agent 专线' })}
                </th>
              </tr>
            </thead>
            <tbody>
              {shown.map((group) => {
                const ratios = group.rows.flatMap((row) =>
                  LANES.map((key) => row.lanes[key]?.ratio).filter(
                    (ratio): ratio is number => ratio != null,
                  ),
                );
                const low = ratios.length ? Math.min(...ratios) : null;
                return (
                  <Fragment key={group.key}>
                    <tr className='discounts-table__group'>
                      <th colSpan={4} scope='rowgroup'>
                        <span className='discounts-table__vendor'>
                          <ProviderLogo
                            brand={group.brand}
                            decorative
                            size={18}
                          />
                          {group.label}
                          <span className='discounts-table__count'>
                            {group.rows.length}
                          </span>
                          {low != null ? (
                            <span className='discounts-table__low'>
                              {t(`${ns}.lowest`, {
                                defaultValue: '最低 {{zhe}}',
                                zhe: zheLabel(t, Math.round(low * 100) / 10),
                              })}
                            </span>
                          ) : null}
                        </span>
                      </th>
                    </tr>
                    {group.rows.map((row) => (
                      <tr key={row.model.id}>
                        <th className='discounts-table__id' scope='row'>
                          {row.model.id}
                        </th>
                        <td className='num soft'>{row.official}</td>
                        {LANES.map((key) => {
                          const lane = row.lanes[key];
                          return (
                            <td className='num' key={key}>
                              {lane ? (
                                <span className='discounts-table__price'>
                                  <PriceChips
                                    chip={lane.chip}
                                    peak={lane.peak}
                                  />
                                  <b>{lane.text}</b>
                                </span>
                              ) : (
                                <span className='soft'>—</span>
                              )}
                            </td>
                          );
                        })}
                      </tr>
                    ))}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>
      ) : null}
    </ConsolePage>
  );
}
