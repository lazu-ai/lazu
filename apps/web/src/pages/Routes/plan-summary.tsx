import { useTranslation } from 'react-i18next';
import {
  heroPriceOf,
  officialHeroPrice,
  priceChipOf,
  resolveLanes,
  type CatalogModel,
  type LaneKey,
  type PriceChip,
} from './catalog';
import { Badge } from '../../components/ui/badge';
import { useSelfQuery } from '../../hooks/common/useSelfQuery';
import { prettyModelName } from '../../lib/model-display-name';
import type { TFunction } from 'i18next';
import type { ReactNode } from 'react';
import './model-plaza.css';

/* The viewer's own 专属折扣, as /api/user/self reports it, and the few ways
   the console sums it up: the chip beside a price, the line above the model
   list and the vendor grid on 个人设置 and 折扣明细. Prices themselves always
   come from the catalog, which the server has already priced for the viewer. */

type MyPlanRule = {
  kind: 'model' | 'vendor';
  model_name?: string;
  pct: number;
  vendor_id?: string;
  vendor_name?: string;
};

type MyPricePlan = {
  default_pct?: number | null;
  ends_at?: string | null;
  lanes: 'all' | 'agent' | 'stable';
  live: boolean;
  name: string;
  rules: MyPlanRule[];
  starts_at?: string | null;
};

/** The viewer's plan while it is in force; null otherwise. */
export function useMyPricePlan(enabled = true): MyPricePlan | null {
  const self = useSelfQuery(enabled);
  const plan = (self.data as { price_plan?: MyPricePlan | null } | undefined)
    ?.price_plan;
  return plan?.live ? plan : null;
}

/** 40% off → 6, 12.5% off → 8.75. */
const zheOfPct = (pct: number) => Math.round((100 - pct) * 10) / 100;

/** 0.65 of the official price → 6.5. */
const zheOfRatio = (ratio: number) => Math.round(ratio * 100) / 10;

export const zheLabel = (t: TFunction, zhe: number) =>
  t('page.console.plaza.discount.off', {
    defaultValue: '{{zhe}}折',
    off: Math.round(100 - zhe * 10),
    zhe,
  });

/** 全部线路 · 长期 / 仅稳定 · 至 2027-03-31 */
export const planScopeLabel = (t: TFunction, plan: MyPricePlan) => {
  const lanes = t(`page.console.discounts.lanes.${plan.lanes}`, {
    defaultValue: { all: '全部线路', agent: '仅 Agent 专线', stable: '仅稳定' }[
      plan.lanes
    ],
  });
  const until = plan.ends_at
    ? t('page.console.discounts.until', {
        date: formatDay(new Date(Date.parse(plan.ends_at) - 1)),
        defaultValue: '至 {{date}}',
      })
    : t('page.console.personal.plan.forever', { defaultValue: '长期' });
  return `${lanes} · ${until}`;
};

const formatDay = (date: Date) => {
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
};

/** The price the viewer pays on a lane as a share of the official price. */
const paidRatio = (model: CatalogModel, key: LaneKey) => {
  const lane = resolveLanes(model).find(
    (item) => item.key === key && item.available !== false,
  );
  if (!lane) return undefined;
  const hero = heroPriceOf(lane, model);
  if (!hero) return undefined;
  const official = officialHeroPrice(model, hero.kind);
  const paid = hero.mine ?? hero.list;
  return official != null && official > 0 ? paid / official : undefined;
};

/** How one excepted model reads beside its vendor: its own 折 when the plan
 *  discounts it, else its standard price against the official one. */
const exceptionWord = (
  t: TFunction,
  rule: MyPlanRule,
  model: CatalogModel | undefined,
) => {
  if (rule.pct > 0) return zheLabel(t, zheOfPct(rule.pct));
  const ratio = model ? paidRatio(model, 'stable') : undefined;
  if (ratio != null && Math.abs(ratio - 1) < 0.005)
    return t('page.console.plaza.discount.list', { defaultValue: '官方价' });
  if (ratio != null && ratio < 1) return zheLabel(t, zheOfRatio(ratio));
  return t('page.console.discounts.standard', { defaultValue: '标准价' });
};

type PlanCell = {
  key: string;
  label: string;
  note: string;
  value: string;
};

/** One cell per vendor rule, then 其他厂商 for the default: the rate and
 *  either the exceptions under it or how many models it covers. */
const planVendorCells = (
  t: TFunction,
  plan: MyPricePlan,
  models: CatalogModel[],
): PlanCell[] => {
  const byId = new Map(models.map((model) => [model.id, model]));
  const vendorRules = plan.rules.filter((rule) => rule.kind === 'vendor');
  const modelRules = plan.rules.filter((rule) => rule.kind === 'model');
  const ruled = new Set(vendorRules.map((rule) => rule.vendor_id));
  const exceptionNote = (rules: MyPlanRule[]) =>
    rules
      .map((rule) => {
        const model = byId.get(rule.model_name ?? '');
        const name = model
          ? prettyModelName(model.id, model.name)
          : (rule.model_name ?? '');
        return `${name} ${exceptionWord(t, rule, model)}`;
      })
      .join(' · ');
  const countNote = (count: number) =>
    t('page.console.discounts.modelCount', {
      count,
      defaultValue: '{{count}} 个模型',
    });
  const cells: PlanCell[] = vendorRules.map((rule) => {
    const own = models.filter((model) => model.vendor_id === rule.vendor_id);
    const excepted = modelRules.filter(
      (item) => byId.get(item.model_name ?? '')?.vendor_id === rule.vendor_id,
    );
    return {
      key: `vendor:${rule.vendor_id}`,
      label: rule.vendor_name || rule.vendor_id || '',
      note: excepted.length ? exceptionNote(excepted) : countNote(own.length),
      value:
        rule.pct > 0
          ? zheLabel(t, zheOfPct(rule.pct))
          : t('page.console.discounts.standard', { defaultValue: '标准价' }),
    };
  });
  const loose = modelRules.filter(
    (rule) => !ruled.has(byId.get(rule.model_name ?? '')?.vendor_id),
  );
  if (plan.default_pct) {
    const rest = models.filter((model) => !ruled.has(model.vendor_id));
    cells.push({
      key: 'default',
      label: t('page.console.discounts.otherVendors', {
        defaultValue: '其他厂商',
      }),
      note: loose.length ? exceptionNote(loose) : countNote(rest.length),
      value: zheLabel(t, zheOfPct(plan.default_pct)),
    });
  } else {
    loose.forEach((rule) => {
      const model = byId.get(rule.model_name ?? '');
      cells.push({
        key: `model:${rule.model_name}`,
        label: model
          ? prettyModelName(model.id, model.name)
          : (rule.model_name ?? ''),
        note: model?.owned_by ?? '',
        value: exceptionWord(t, rule, model),
      });
    });
  }
  return cells;
};

/** The line above the model list: each vendor rule with the lowest rate the
 *  plan itself gives among that vendor's models, then the default for the
 *  rest. A lane already cheaper than the plan is the lane's own discount, so
 *  it does not count here. */
export const planBarItems = (
  t: TFunction,
  plan: MyPricePlan,
  models: CatalogModel[],
): { key: string; label: string; value: string }[] => {
  const items = plan.rules
    .filter((rule) => rule.kind === 'vendor')
    .map((rule) => {
      const ratios = models
        .filter((model) => model.vendor_id === rule.vendor_id)
        .flatMap((model) => planRatios(model));
      const low = ratios.length ? Math.min(...ratios) : undefined;
      return {
        key: `vendor:${rule.vendor_id}`,
        label: rule.vendor_name || rule.vendor_id || '',
        value:
          low != null
            ? t('page.console.discounts.lowest', {
                defaultValue: '最低 {{zhe}}',
                zhe: zheLabel(t, zheOfRatio(low)),
              })
            : rule.pct > 0
              ? zheLabel(t, zheOfPct(rule.pct))
              : t('page.console.discounts.standard', {
                  defaultValue: '标准价',
                }),
      };
    });
  if (plan.default_pct)
    items.push({
      key: 'default',
      label: t('page.console.personal.plan.others', { defaultValue: '其他' }),
      value: zheLabel(t, zheOfPct(plan.default_pct)),
    });
  return items;
};

/** What the plan charges against the official price on each lane where it
 *  sets the price. */
const planRatios = (model: CatalogModel) =>
  resolveLanes(model)
    .filter((lane) => lane.available !== false)
    .filter((lane) => priceChipOf(lane, model)?.kind === 'plan')
    .map((lane) => paidRatio(model, lane.key))
    .filter((ratio): ratio is number => ratio != null);

/** The chip beside a price, and 峰时 ×N when the surcharge applies now. */
export function PriceChips({
  chip,
  peak,
}: {
  chip: PriceChip | null;
  peak?: number | null;
}) {
  const { t } = useTranslation();
  if (!chip && !peak) return null;
  return (
    <>
      {chip ? (
        <span className='price-chip'>
          {chip.kind === 'plan'
            ? t('page.console.plaza.discount.plan', {
                defaultValue: '专属 {{zhe}}折',
                off: Math.round(100 - chip.zhe * 10),
                zhe: chip.zhe,
              })
            : zheLabel(t, chip.zhe)}
        </span>
      ) : null}
      {peak ? (
        <span className='price-chip price-chip--line'>
          {t('page.console.plaza.price.peakNow', {
            defaultValue: '峰时 ×{{times}}',
            times: peak,
          })}
        </span>
      ) : null}
    </>
  );
}

/** The 专属折扣 card of 个人设置 and 折扣明细: status, scope and one cell
 *  per vendor rule. */
export function PlanSummaryCard({
  action,
  models,
  plan,
}: {
  action?: ReactNode;
  models: CatalogModel[];
  plan: MyPricePlan;
}) {
  const { t } = useTranslation();
  return (
    <section className='plan-card'>
      <header className='plan-card__head'>
        <h2>
          {t('page.console.plaza.discount.title', {
            defaultValue: '专属折扣',
          })}
        </h2>
        <Badge variant='success'>
          {t('page.console.modelOps.plans.status.live', {
            defaultValue: '生效中',
          })}
        </Badge>
        <span className='plan-card__scope'>{planScopeLabel(t, plan)}</span>
        {action ? <span className='plan-card__action'>{action}</span> : null}
      </header>
      <PlanVendorGrid cells={planVendorCells(t, plan, models)} />
    </section>
  );
}

function PlanVendorGrid({ cells }: { cells: PlanCell[] }) {
  return (
    <div className='plan-grid'>
      {cells.map((cell) => (
        <div className='plan-grid__cell' key={cell.key}>
          <span className='plan-grid__label'>{cell.label}</span>
          <span className='plan-grid__value'>{cell.value}</span>
          {cell.note ? (
            <span className='plan-grid__note'>{cell.note}</span>
          ) : null}
        </div>
      ))}
    </div>
  );
}
