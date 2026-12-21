import { describe, expect, it } from 'vitest';
import {
  countChanges,
  draftFromPlan,
  draftProblems,
  emptyDraft,
  endDateToIso,
  formatEndDay,
  keepLabel,
  payloadFromDraft,
  planLowestMargin,
  planStatus,
  previewRow,
  previewRows,
  resolveRule,
  ruleSpan,
  standardLowestMargin,
  type PlanDraft,
  type PriceBookRow,
  type PricePlan,
} from './pricePlans';

const plan: PricePlan = {
  active: true,
  default_pct: null,
  ends_at: null,
  id: 1,
  lanes: 'stable',
  member_count: 2,
  name: '合作方案 A',
  note: '',
  rules: [
    { kind: 'vendor', pct: 40, vendor_id: 'v_openai', vendor_name: 'OpenAI' },
    { kind: 'model', model_name: 'gpt-mini', pct: 10 },
  ],
  starts_at: null,
};

const row = (
  model_name: string,
  vendor_id: string,
  standard: number,
  official: number | null,
  cost: number | null = null,
): PriceBookRow => ({
  lanes: {
    stable: { cost, perToken: true, standard },
  },
  model_name,
  official,
  vendor_id,
});

describe('price plan helpers', () => {
  it('reads a discount as the share of the official price it leaves', () => {
    expect(keepLabel(40)).toBe('60%');
    expect(keepLabel(5)).toBe('95%');
    expect(keepLabel(12.5)).toBe('87.5%');
    expect(keepLabel(null)).toBe('—');
  });

  it('keeps shares in the draft and sends discounts', () => {
    const draft = draftFromPlan(plan);
    expect(draft.vendors[0].keep).toBe('60');
    expect(draft.models[0].keep).toBe('90');
    expect(draft.defaultKeep).toBe('');
    expect(payloadFromDraft(draft)).toMatchObject({
      default_pct: null,
      ends_at: null,
      rules: [
        { kind: 'vendor', pct: 40, vendor_id: 'v_openai' },
        { kind: 'model', model_name: 'gpt-mini', pct: 10 },
      ],
    });
    // 100% of the official price is no discount: the default goes as null.
    expect(
      payloadFromDraft({ ...draft, defaultKeep: '100' }).default_pct,
    ).toBeNull();
    expect(payloadFromDraft({ ...draft, defaultKeep: '90' }).default_pct).toBe(
      10,
    );
  });

  it('resolves model before vendor before default', () => {
    const draft: PlanDraft = { ...draftFromPlan(plan), defaultKeep: '95' };
    expect(
      resolveRule(draft, { model_name: 'gpt-mini', vendor_id: 'v_openai' }),
    ).toMatchObject({ kind: 'model', pct: 10 });
    expect(
      resolveRule(draft, { model_name: 'gpt-big', vendor_id: 'v_openai' }),
    ).toMatchObject({ kind: 'vendor', pct: 40, subject: 'OpenAI' });
    expect(
      resolveRule(draft, { model_name: 'kimi', vendor_id: 'v_moon' }),
    ).toMatchObject({ kind: 'default', pct: 5 });
    expect(
      resolveRule(draftFromPlan(plan), { model_name: 'kimi', vendor_id: 'x' }),
    ).toBeNull();
  });

  it('prices min(lane, official × share) and never above the lane price', () => {
    const draft = draftFromPlan(plan);
    expect(
      previewRow(draft, row('gpt-big', 'v_openai', 2, 2.5, 1), 'stable'),
    ).toMatchObject({ margin: 1 / 3, mine: 1.5, official: 2.5, standard: 2 });
    // A lane already cheaper than the plan price keeps its own price.
    expect(
      previewRow(draft, row('gpt-big', 'v_openai', 1, 2.5), 'stable')?.mine,
    ).toBe(1);
    // No official price: the discount comes off the lane price.
    expect(
      previewRow(draft, row('gpt-big', 'v_openai', 2, null), 'stable')?.mine,
    ).toBeCloseTo(1.2);
    // A lane the model is not on has nothing to preview.
    expect(
      previewRow(draft, row('gpt-big', 'v_openai', 2, 2.5), 'agent'),
    ).toBeNull();
  });

  it('a 100% rule keeps the standard price and blocks the vendor rule', () => {
    const draft: PlanDraft = {
      ...emptyDraft(),
      models: [{ keep: '100', model_name: 'excluded' }],
      name: 'Exclusions',
      vendors: [{ keep: '60', vendor_id: 'v', vendor_name: 'V' }],
    };
    expect(draftProblems(draft)).toEqual([]);
    expect(
      previewRow(draft, row('excluded', 'v', 12, 10), 'stable'),
    ).toMatchObject({ hit: { kind: 'model', pct: 0 }, mine: 12 });
  });

  it('previews rule hits first and counts the models left over', () => {
    const draft = draftFromPlan(plan);
    const rows = [
      row('kimi', 'v_moon', 1, 1),
      row('gpt-big', 'v_openai', 2, 2.5),
      row('gpt-mini', 'v_openai', 1, 1),
    ];
    const preview = previewRows(draft, rows, 1);
    expect(preview.rows.map((item) => item.model)).toEqual(['gpt-mini']);
    // gpt-big is the other model a rule reaches; kimi is not priced.
    expect(preview.total).toBe(1);
  });

  it('finds the lowest margin, below zero when a price is under cost', () => {
    const rows = [
      row('gpt-big', 'v_openai', 2, 2.5, 1.6),
      row('gpt-mini', 'v_openai', 1, 1, 0.5),
      row('kimi', 'v_moon', 1, 1, 0.9),
    ];
    // gpt-big: 2.5 × 60% = 1.5 against a cost of 1.6.
    expect(planLowestMargin(plan, rows)).toMatchObject({
      lane: 'stable',
      model: 'gpt-big',
    });
    expect(planLowestMargin(plan, rows)?.margin).toBeCloseTo(-0.1 / 1.5);
    // At standard prices kimi is the thinnest.
    expect(standardLowestMargin('stable', rows)?.model).toBe('kimi');
  });

  it('counts each changed field and rule once', () => {
    const initial = draftFromPlan(plan);
    expect(countChanges(initial, initial)).toBe(0);
    const next: PlanDraft = {
      ...initial,
      lanes: 'all',
      models: [],
      vendors: [
        { ...initial.vendors[0], keep: '70' },
        { keep: '80', vendor_id: 'v_g', vendor_name: 'Google' },
      ],
    };
    // lanes + openai re-priced + google added + model removed
    expect(countChanges(next, initial)).toBe(4);
  });

  it('validates what the server rejects', () => {
    const draft: PlanDraft = {
      ...emptyDraft(),
      defaultKeep: '0',
      endsAt: '2026-01-01T00:00:00.000Z',
      models: [{ keep: '120', model_name: 'm' }],
      startsAt: '2026-02-01T00:00:00.000Z',
      vendors: [{ keep: '', vendor_id: 'v', vendor_name: 'V' }],
    };
    expect(draftProblems(draft).sort()).toEqual(
      ['dates', 'defaultKeep', 'modelKeep', 'name', 'vendorKeep'].sort(),
    );
  });

  it('stores an end day as the midnight after it', () => {
    const iso = endDateToIso(new Date(2026, 11, 31));
    expect(new Date(iso).getDate()).toBe(1);
    expect(formatEndDay(iso)).toBe('2026-12-31');
  });

  it('reads status and the rule span', () => {
    const now = Date.parse('2026-06-01T00:00:00Z');
    expect(planStatus(plan, now)).toBe('live');
    expect(planStatus({ ...plan, active: false }, now)).toBe('off');
    expect(
      planStatus({ ...plan, starts_at: '2026-07-01T00:00:00Z' }, now),
    ).toBe('upcoming');
    expect(planStatus({ ...plan, ends_at: '2026-05-01T00:00:00Z' }, now)).toBe(
      'expired',
    );
    expect(
      ruleSpan(
        [...plan.rules, { kind: 'vendor', pct: 5, vendor_id: 'm' }],
        'vendor',
      ),
    ).toEqual({ count: 2, range: '60–95%' });
    expect(ruleSpan(plan.rules, 'model')).toEqual({ count: 1, range: '90%' });
  });
});
