import { Plus, Search } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Navigate, useNavigate } from 'react-router-dom';
import ModelOpsNav from './ModelOpsNav';
import { PlanStatusBadge } from './PlanStatusBadge';
import {
  formatEndDay,
  keepLabel,
  laneLabel,
  laneName,
  planLowestMargin,
  planStatus,
  ruleSpan,
  standardLowestMargin,
  type LowestMargin,
  type PriceLane,
  type PricePlan,
} from './pricePlans';
import {
  usePriceBookQuery,
  usePricePlansQuery,
  useStandardPricesQuery,
  type StandardPrices,
} from './usePricePlans';
import { Badge } from '../../components/ui/badge';
import { Button } from '../../components/ui/button';
import ConsolePage from '../../components/ui/console-page';
import { ErrorState } from '../../components/ui/error-state';
import { Input } from '../../components/ui/input';
import { PendingBlock, PendingValue } from '../../components/ui/pending';
import { StatusDot } from '../../components/ui/status-dot';
import { Tabs, TabsList, TabsTrigger } from '../../components/ui/tabs';
import { useUndoPending } from '../../components/ui/undo-toast';
import { isRoot } from '../../helpers/utils';
import { useChannelLanesQuery } from '../../hooks/models/useModelOpsDimensions';
import type { TFunction } from 'i18next';
import type { ReactNode } from 'react';
import './model-ops.css';
import './ledger.css';
import './price-plans.css';

const ns = 'page.console.modelOps.plans';
const LANES: PriceLane[] = ['stable', 'agent'];

type Filter = 'all' | 'plans' | 'standard';

const pctText = (value: number) => `${Math.round(value * 100)}%`;

function Two({ main, sub }: { main: ReactNode; sub?: ReactNode }) {
  return (
    <span className='dc-two'>
      <span>{main}</span>
      {sub ? <small>{sub}</small> : null}
    </span>
  );
}

function MarginCell({
  low,
  pending,
  t,
}: {
  low: LowestMargin;
  pending: boolean;
  t: TFunction;
}) {
  if (pending) return <PendingValue chars={3} />;
  if (!low) return <span className='dc-faint'>—</span>;
  if (low.margin >= 0)
    return <span className='dc-mono'>{pctText(low.margin)}</span>;
  return (
    <Two
      main={
        <StatusDot tone='warning'>
          <span className='dc-mono'>−{pctText(-low.margin)}</span>
        </StatusDot>
      }
      sub={`${low.model} ${t(`page.console.plaza.lane.${low.lane}`, {
        defaultValue: low.lane === 'stable' ? '稳定' : 'Agent',
      })}`}
    />
  );
}

/** 模型与供应 › 折扣: the two lanes' standard prices, which everyone pays,
 *  then the 专属折扣 named customers get on top. Every rate is a share of
 *  the official price; 最低毛利 is against each model's main channel. */
export default function PricePlansPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const root = isRoot();
  const plans = usePricePlansQuery(root);
  const stable = useStandardPricesQuery('stable', root);
  const agent = useStandardPricesQuery('agent', root);
  const book = usePriceBookQuery(root);
  const lanes = useChannelLanesQuery().data ?? [];
  const undoPending = useUndoPending();
  const [filter, setFilter] = useState<Filter>('all');
  const [search, setSearch] = useState('');

  const standards: { lane: PriceLane; data?: StandardPrices }[] = [
    { data: stable.data, lane: 'stable' },
    { data: agent.data, lane: 'agent' },
  ];
  const margins = useMemo(() => {
    const rows = book.data ?? [];
    return {
      plans: new Map(
        (plans.data ?? []).map((plan) => [
          plan.id,
          planLowestMargin(plan, rows),
        ]),
      ),
      standard: new Map(
        LANES.map((lane) => [lane, standardLowestMargin(lane, rows)]),
      ),
    };
  }, [book.data, plans.data]);

  if (!root) return <Navigate replace to='/console' />;

  const query = search.trim().toLowerCase();
  const matches = (...values: (string | undefined)[]) =>
    !query || values.some((value) => value?.toLowerCase().includes(query));
  const shownStandards = standards.filter(
    ({ data, lane }) =>
      filter !== 'plans' &&
      matches(
        laneName(t, lane),
        ...(data?.models ?? [])
          .filter((model) => model.mode === 'own' || model.peak_multiplier)
          .map((model) => model.model_name),
      ),
  );
  const shownPlans = (plans.data ?? []).filter(
    (plan) =>
      filter !== 'standard' &&
      matches(
        plan.name,
        plan.note,
        ...plan.rules.map((rule) => rule.model_name || rule.vendor_name),
      ),
  );
  const planCount = plans.data?.length ?? 0;
  const total = planCount + LANES.length;
  const cols = 10;

  const untilText = (plan: PricePlan) => {
    const status = planStatus(plan);
    if (!plan.ends_at) return t(`${ns}.forever`, { defaultValue: '长期' });
    return status === 'expired'
      ? t(`${ns}.endedOn`, {
          date: formatEndDay(plan.ends_at),
          defaultValue: '已于 {{date}} 结束',
        })
      : t(`${ns}.until`, {
          date: formatEndDay(plan.ends_at),
          defaultValue: '至 {{date}}',
        });
  };

  const editButton = (to: string) => (
    <Button
      size='sm'
      variant='secondary'
      onClick={(event) => {
        event.stopPropagation();
        navigate(to);
      }}
    >
      {t(`${ns}.edit.open`, { defaultValue: '编辑' })}
    </Button>
  );

  const span = (plan: PricePlan, kind: 'model' | 'vendor') => {
    const { count, range } = ruleSpan(plan.rules, kind);
    if (!count) return <span className='dc-faint'>—</span>;
    return (
      <Two
        main={
          <span className='dc-mono'>
            {kind === 'vendor'
              ? t(`${ns}.ruleCount`, { count, defaultValue: '{{count}} 条' })
              : t(`${ns}.modelCount`, { count, defaultValue: '{{count}} 个' })}
          </span>
        }
        sub={range}
      />
    );
  };

  return (
    <ConsolePage
      appearance='review'
      className='model-ops-page--compact dc-page'
      title={t('page.console.modelOps.title', { defaultValue: '模型与供应' })}
      tabs={<ModelOpsNav t={t} />}
      actions={
        <Button
          variant='primary'
          onClick={() => navigate('/console/model-ops/discounts/new')}
        >
          <Plus size={15} aria-hidden='true' />
          {t(`${ns}.create`, { defaultValue: '新建方案' })}
        </Button>
      }
    >
      <div className='dc-toolbar'>
        <Tabs
          value={filter}
          onValueChange={(value) => setFilter(value as Filter)}
        >
          <TabsList>
            <TabsTrigger value='all'>
              {t(`${ns}.filter.all`, {
                count: total,
                defaultValue: '全部 {{count}}',
              })}
            </TabsTrigger>
            <TabsTrigger value='standard'>
              {t(`${ns}.filter.standard`, {
                count: LANES.length,
                defaultValue: '标准价 {{count}}',
              })}
            </TabsTrigger>
            <TabsTrigger value='plans'>
              {t(`${ns}.filter.plans`, {
                count: planCount,
                defaultValue: '专属折扣 {{count}}',
              })}
            </TabsTrigger>
          </TabsList>
        </Tabs>
        <div className='dc-search'>
          <Search aria-hidden='true' size={15} />
          <Input
            aria-label={t(`${ns}.search`, { defaultValue: '搜索方案或模型' })}
            placeholder={t(`${ns}.search`, { defaultValue: '搜索方案或模型' })}
            type='search'
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
        <span className='dc-rule'>
          {t(`${ns}.precedence`, {
            defaultValue:
              '按官方价的百分比 · 优先级：模型 › 厂商 › 全场 · 标准价和专属折扣取低',
          })}
        </span>
      </div>

      {plans.isError ? (
        <ErrorState
          title={t(`${ns}.loadFailed`, { defaultValue: '方案加载失败' })}
          action={
            <Button variant='ghost' onClick={() => plans.refetch()}>
              {t('common.retry', { defaultValue: '重试' })}
            </Button>
          }
        />
      ) : (
        <section className='dc-card'>
          <div className='dc-scroll'>
            <table className='dc-table dc-table--list'>
              <thead>
                <tr>
                  <th>{t(`${ns}.col.name`, { defaultValue: '名称' })}</th>
                  <th>{t(`${ns}.col.who`, { defaultValue: '给谁' })}</th>
                  <th>{t(`${ns}.col.lanes`, { defaultValue: '线路' })}</th>
                  <th className='r'>
                    {t(`${ns}.col.default`, { defaultValue: '全场默认' })}
                  </th>
                  <th className='r'>
                    {t(`${ns}.col.vendors`, { defaultValue: '厂商规则' })}
                  </th>
                  <th className='r'>
                    {t(`${ns}.col.models`, { defaultValue: '模型例外' })}
                  </th>
                  <th>{t(`${ns}.col.until`, { defaultValue: '有效期' })}</th>
                  <th>{t(`${ns}.col.status`, { defaultValue: '状态' })}</th>
                  <th className='r'>
                    {t(`${ns}.col.margin`, { defaultValue: '最低毛利' })}
                  </th>
                  <th
                    aria-label={t('common.actions', { defaultValue: '操作' })}
                  />
                </tr>
              </thead>
              <tbody>
                {filter !== 'plans' ? (
                  <tr className='dc-group'>
                    <th colSpan={cols} scope='rowgroup'>
                      {t(`${ns}.group.standard`, {
                        defaultValue: '标准价 · 所有用户',
                      })}
                      <span className='dc-count'>{LANES.length}</span>
                    </th>
                  </tr>
                ) : null}
                {shownStandards.map(({ data, lane }) => {
                  const own = (data?.models ?? []).filter(
                    (model) => model.mode === 'own',
                  );
                  const peaks = (data?.models ?? []).filter(
                    (model) => model.peak_multiplier != null,
                  ).length;
                  const ratios = own.map((model) => model.ratio_pct ?? 0);
                  const range = ratios.length
                    ? Math.min(...ratios) === Math.max(...ratios)
                      ? `${Math.round(ratios[0])}%`
                      : `${Math.round(Math.min(...ratios))}–${Math.round(Math.max(...ratios))}%`
                    : '';
                  const registry = lanes.find((item) => item.slug === lane);
                  const to = `/console/model-ops/discounts/standard/${lane}`;
                  return (
                    <tr
                      className='dc-row'
                      key={lane}
                      onClick={() => navigate(to)}
                    >
                      <th scope='row'>
                        <Two
                          main={<b>{laneName(t, lane)}</b>}
                          sub={registry?.note}
                        />
                      </th>
                      <td>
                        {t(`${ns}.everyone`, { defaultValue: '所有用户' })}
                      </td>
                      <td>
                        {lane === 'stable'
                          ? t(`${ns}.lanes.stableOnly`, {
                              defaultValue: '稳定',
                            })
                          : t('page.console.plaza.lane.agentFull', {
                              defaultValue: 'Agent 专线',
                            })}
                      </td>
                      <td className='r dc-mono'>
                        {data ? (
                          `${Math.round(data.ratio_pct * 100) / 100}%`
                        ) : (
                          <PendingValue chars={3} />
                        )}
                      </td>
                      <td className='r'>
                        <span className='dc-faint'>—</span>
                      </td>
                      <td className='r'>
                        {own.length || peaks ? (
                          <Two
                            main={
                              <span className='dc-mono'>
                                {own.length
                                  ? t(`${ns}.modelCount`, {
                                      count: own.length,
                                      defaultValue: '{{count}} 个',
                                    })
                                  : '—'}
                              </span>
                            }
                            sub={[
                              range,
                              peaks
                                ? t(`${ns}.peakCount`, {
                                    count: peaks,
                                    defaultValue: '峰时 {{count}} 个',
                                  })
                                : '',
                            ]
                              .filter(Boolean)
                              .join(' · ')}
                          />
                        ) : (
                          <span className='dc-faint'>—</span>
                        )}
                      </td>
                      <td>{t(`${ns}.forever`, { defaultValue: '长期' })}</td>
                      <td>
                        <PlanStatusBadge status='live' t={t} />
                      </td>
                      <td className='r'>
                        <MarginCell
                          low={margins.standard.get(lane) ?? null}
                          pending={book.isPending}
                          t={t}
                        />
                      </td>
                      <td className='r'>{editButton(to)}</td>
                    </tr>
                  );
                })}
                {filter !== 'standard' ? (
                  <tr className='dc-group'>
                    <th colSpan={cols} scope='rowgroup'>
                      {t('page.console.plaza.discount.title', {
                        defaultValue: '专属折扣',
                      })}
                      <span className='dc-count'>{planCount}</span>
                    </th>
                  </tr>
                ) : null}
                {filter !== 'standard' && plans.isPending
                  ? [0, 1].map((index) => (
                      <tr key={index}>
                        <td colSpan={cols}>
                          <PendingBlock height={18} />
                        </td>
                      </tr>
                    ))
                  : null}
                {filter !== 'standard' && plans.data?.length === 0 ? (
                  <tr>
                    <td className='dc-faint' colSpan={cols}>
                      {t(`${ns}.empty`, { defaultValue: '暂无方案' })}
                    </td>
                  </tr>
                ) : null}
                {shownPlans.map((plan) => {
                  const deleting = undoPending.has(`price-plan:${plan.id}`);
                  const status = planStatus(plan);
                  const to = `/console/model-ops/discounts/${plan.id}`;
                  return (
                    <tr
                      className={`dc-row${deleting ? ' is-undo-pending' : ''}`}
                      key={plan.id}
                      onClick={deleting ? undefined : () => navigate(to)}
                    >
                      <th scope='row'>
                        <Two main={<b>{plan.name}</b>} sub={plan.note} />
                      </th>
                      <td
                        className={plan.member_count ? undefined : 'dc-faint'}
                      >
                        {t(`${ns}.members`, {
                          count: plan.member_count,
                          defaultValue: '{{count}} 人',
                        })}
                      </td>
                      <td>{laneLabel(t, plan.lanes)}</td>
                      <td className='r dc-mono'>
                        {plan.default_pct ? (
                          keepLabel(plan.default_pct)
                        ) : (
                          <span className='dc-faint'>—</span>
                        )}
                      </td>
                      <td className='r'>{span(plan, 'vendor')}</td>
                      <td className='r'>{span(plan, 'model')}</td>
                      <td>{untilText(plan)}</td>
                      <td>
                        {deleting ? (
                          <Badge variant='neutral'>
                            {t('undo.deleting', { defaultValue: '删除中' })}
                          </Badge>
                        ) : (
                          <PlanStatusBadge status={status} t={t} />
                        )}
                      </td>
                      <td className='r'>
                        {status === 'live' ? (
                          <MarginCell
                            low={margins.plans.get(plan.id) ?? null}
                            pending={book.isPending}
                            t={t}
                          />
                        ) : (
                          <span className='dc-faint'>—</span>
                        )}
                      </td>
                      <td className='r'>{deleting ? null : editButton(to)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <div className='dc-foot'>
            {t(`${ns}.footer`, {
              count: total,
              defaultValue: '共 {{count}} 个方案 · 成本按各模型主渠道',
            })}
          </div>
        </section>
      )}
    </ConsolePage>
  );
}
