import { Search } from 'lucide-react';
import { useMemo, useState } from 'react';
import { Checkbox } from '../../components/ui/checkbox';
import { cn } from '../../lib/cn';
import { groupByMaker, makerLabel, makerOf } from '../../lib/model-makers';
import type { TokenModelFact } from '../../hooks/tokens/useTokensQuery';
import type { TFunction } from 'i18next';

/* A Key's model scope as model_limits stores it:
   - off: every model, including ones added later;
   - "a,b": only these;
   - "*,-a,-b": every model but these, including ones added later. */
export type ScopeMode = 'all' | 'except' | 'only';

const EXCLUDE_ALL = '*';

export const scopeModeOf = (enabled: boolean, limits: string[]): ScopeMode =>
  !enabled ? 'all' : limits.includes(EXCLUDE_ALL) ? 'except' : 'only';

/** The names a scope ticks: the allowed ones, or the excluded ones. */
export const scopeNames = (limits: string[]) =>
  limits.includes(EXCLUDE_ALL)
    ? limits
        .filter((name) => name.startsWith('-'))
        .map((name) => name.slice(1))
        .filter(Boolean)
    : limits.filter((name) => name && name !== EXCLUDE_ALL);

export const scopeLimits = (mode: ScopeMode, names: string[]) =>
  mode === 'except'
    ? [EXCLUDE_ALL, ...names.map((name) => `-${name}`)]
    : mode === 'only'
      ? names
      : [];

/** How many models a scope leaves usable. Exclusions keep every model that is
 *  not named; an allowlist keeps the named ones and whole vendors. */
export function scopeReach(
  mode: Exclude<ScopeMode, 'all'>,
  limits: string[],
  vendors: string[],
  models: Array<{ value: string }>,
  facts: TokenModelFact[],
) {
  const named = new Set(scopeNames(limits));
  if (mode === 'except') {
    return models.filter((option) => !named.has(String(option.value))).length;
  }
  const vendorSet = new Set(vendors);
  const vendorOf = new Map(
    facts.map((fact) => [
      fact.model,
      fact.vendorID ? String(fact.vendorID) : '',
    ]),
  );
  return models.filter((option) => {
    const name = String(option.value);
    const vendor = vendorOf.get(name) ?? '';
    return named.has(name) || (vendor !== '' && vendorSet.has(vendor));
  }).length;
}

const trimPrice = (value: number) => `$${Number(value.toFixed(4)).toString()}`;

const priceOf = (fact: TokenModelFact | undefined, useAgent: boolean) => {
  if (!fact) return '';
  const lane = useAgent
    ? fact.lanes?.find((item) => item.key === 'agent' && item.available)
    : undefined;
  const inp = lane?.inputPerMtok ?? fact.inputPerMtok;
  const out = lane?.outputPerMtok ?? fact.outputPerMtok;
  if (inp === undefined) return '';
  if (out === undefined || out === 0) return trimPrice(inp);
  return `${trimPrice(inp)} / ${trimPrice(out)}`;
};

const contextOf = (fact?: TokenModelFact) => {
  const tokens = fact?.contextLength;
  if (!tokens) return '';
  if (tokens >= 1_000_000) {
    return `${Number((tokens / 1_000_000).toFixed(1))}M`;
  }
  return `${Math.round(tokens / 1000)}K`;
};

type ModelScopeTableProps = {
  agentMakers?: ReadonlySet<string>;
  facts: TokenModelFact[];
  invalid?: boolean;
  limits: string[];
  mode: ScopeMode;
  models: Array<{ label: string; value: string }>;
  onChange: (next: {
    limits: string[];
    mode: ScopeMode;
    vendors: string[];
  }) => void;
  t: TFunction;
  /** Vendors taken whole, an older shape of the scope that still works. */
  vendors: string[];
  /** Without the 全部 / 只允许 / 全部除了 row (the create dialog's switch
   *  already chose). */
  hideModes?: boolean;
};

/** 模型范围 (brand/console.md, Key dialogs): a head with the three modes, the
 *  count and a filter, then makers on the left and the chosen maker's models
 *  on the right, each ticked while it is usable. "Every model but these"
 *  keeps models added later usable; "only these" does not. */
export default function ModelScopeTable({
  agentMakers,
  facts,
  hideModes = false,
  invalid,
  limits,
  mode,
  models,
  onChange,
  t,
  vendors,
}: ModelScopeTableProps) {
  const [query, setQuery] = useState('');
  const [activeMaker, setActiveMaker] = useState<string | null>(null);

  const factOf = useMemo(
    () => new Map(facts.map((fact) => [fact.model, fact])),
    [facts],
  );
  const rows = useMemo(
    () =>
      models.map((option) => {
        const name = String(option.value);
        const fact = factOf.get(name);
        return {
          fact,
          maker: makerOf(fact?.maker, { name }),
          makerRank: fact?.makerRank,
          name,
          vendorID: fact?.vendorID ? String(fact.vendorID) : '',
        };
      }),
    [factOf, models],
  );
  type Row = (typeof rows)[number];

  const names = scopeNames(limits);
  const named = new Set(names);
  const excluding = mode === 'except';
  const vendorSet = new Set(mode === 'only' ? vendors : []);
  /** A box is ticked while its model is usable. */
  const isTicked = (row: Row) =>
    mode === 'all'
      ? true
      : excluding
        ? !named.has(row.name)
        : named.has(row.name) ||
          (row.vendorID !== '' && vendorSet.has(row.vendorID));

  const groups = useMemo(
    () =>
      groupByMaker(
        rows,
        (row) => row.maker,
        (row) => row.makerRank,
      ),
    [rows],
  );
  const current =
    groups.find((group) => group.maker === activeMaker) ?? groups[0];
  const needle = query.trim().toLowerCase();
  const shown = needle
    ? rows.filter(
        (row) =>
          row.name.toLowerCase().includes(needle) ||
          makerLabel(row.maker, t).toLowerCase().includes(needle),
      )
    : (current?.rows ?? []);

  const reach = rows.filter(isTicked).length;
  const picked = mode === 'except' ? names.length : reach;

  const write = (
    nextNames: string[],
    nextVendors = vendors,
    nextMode: ScopeMode = mode,
  ) =>
    onChange({
      limits: scopeLimits(nextMode, [...new Set(nextNames)]),
      mode: nextMode,
      vendors: nextMode === 'only' ? nextVendors : [],
    });

  /* Switching keeps what is usable: "only" lists today's usable models,
     "every model but" excludes the rest. From 全部 a new list starts empty. */
  const switchMode = (next: ScopeMode) => {
    if (next === mode) return;
    if (next === 'all') {
      onChange({ limits, mode: 'all', vendors });
      return;
    }
    if (mode === 'all') {
      write([], [], next);
      return;
    }
    const usable = rows.filter(isTicked).map((row) => row.name);
    write(
      next === 'only'
        ? usable
        : rows.filter((row) => !isTicked(row)).map((row) => row.name),
      [],
      next,
    );
  };

  const toggle = (targets: Row[], on: boolean) => {
    if (excluding) {
      const out = new Set(names);
      for (const row of targets) {
        if (on) out.delete(row.name);
        else out.add(row.name);
      }
      write([...out]);
      return;
    }
    let nextNames = [...names];
    let nextVendors = [...vendors];
    for (const row of targets) {
      if (on) {
        if (!isTicked(row)) nextNames.push(row.name);
        continue;
      }
      if (row.vendorID && vendorSet.has(row.vendorID)) {
        nextVendors = nextVendors.filter((id) => id !== row.vendorID);
        nextNames.push(
          ...rows
            .filter((other) => other.vendorID === row.vendorID)
            .map((other) => other.name),
        );
      }
      nextNames = nextNames.filter((name) => name !== row.name);
    }
    write(nextNames, nextVendors);
  };

  const modes: Array<[ScopeMode, string]> = [
    ['all', t('page.console.token.scope.modeAll', { defaultValue: '全部' })],
    [
      'only',
      t('page.console.token.scope.modeOnly', { defaultValue: '只允许' }),
    ],
    [
      'except',
      t('page.console.token.scope.modeExcept', { defaultValue: '全部除了' }),
    ],
  ];

  return (
    <div className={cn('tok-scope3', mode === 'all' && 'is-all')}>
      <div className='tok-scope3__head'>
        <b className='tok-scope3__title'>
          {t('page.console.token.column.modelScope', {
            defaultValue: '模型范围',
          })}
        </b>
        {hideModes ? null : (
          <div
            className='tokv2-seg tok-scope3__modes'
            role='radiogroup'
            aria-label={t('page.console.token.column.modelScope', {
              defaultValue: '模型范围',
            })}
          >
            {modes.map(([value, label]) => (
              <button
                key={value}
                type='button'
                role='radio'
                aria-checked={mode === value}
                data-owns-chrome='true'
                className={cn('tokv2-seg__btn', mode === value && 'is-on')}
                onClick={() => switchMode(value)}
              >
                {label}
              </button>
            ))}
          </div>
        )}
        {mode === 'all' ? null : (
          <span className='tok-scope3__picked'>
            {mode === 'except'
              ? t('page.console.token.scope.excludedCount', {
                  count: picked,
                  defaultValue: '已排除 {{count}}',
                })
              : t('page.console.token.scope.pickedCount', {
                  count: picked,
                  defaultValue: '已选 {{count}}',
                })}
          </span>
        )}
        {mode === 'all' ? null : (
          <label className='tok-scope3__search'>
            <Search aria-hidden='true' size={14} />
            <input
              aria-label={t('page.console.token.scope.searchShort', {
                defaultValue: '搜索模型',
              })}
              placeholder={t('page.console.token.scope.filterPlaceholder', {
                defaultValue: '筛选模型或厂商…',
              })}
              type='search'
              value={query}
              onChange={(event) => setQuery(event.target.value)}
            />
          </label>
        )}
      </div>

      {mode === 'all' ? null : (
        <div className='tok-scope3__body'>
          <div className='tok-scope3__makers' role='tablist'>
            {groups.map((group) => {
              const on = !needle && group.maker === current?.maker;
              return (
                <button
                  key={group.maker || '__other__'}
                  type='button'
                  role='tab'
                  aria-selected={on}
                  data-owns-chrome='true'
                  className={cn('tok-scope3__maker', on && 'is-on')}
                  onClick={() => {
                    setQuery('');
                    setActiveMaker(group.maker);
                  }}
                >
                  <span>{makerLabel(group.maker, t)}</span>
                  <span className='tok-scope3__mono'>
                    {`${group.rows.filter(isTicked).length} / ${group.rows.length}`}
                  </span>
                </button>
              );
            })}
          </div>
          <div className='tok-scope3__models'>
            {shown.length === 0 ? (
              <div className='tok-scope3__empty'>
                {t('page.console.token.scope.noMatch', {
                  defaultValue: '无匹配模型',
                })}
              </div>
            ) : (
              shown.map((row) => {
                const isAgent = Boolean(agentMakers?.has(row.maker));
                const meta = [contextOf(row.fact), priceOf(row.fact, isAgent)]
                  .filter(Boolean)
                  .join(' · ');
                return (
                  <label className='tok-scope3__model' key={row.name}>
                    <Checkbox
                      aria-label={row.name}
                      checked={isTicked(row)}
                      onCheckedChange={(checked: boolean) =>
                        toggle([row], checked)
                      }
                    />
                    <span className='tok-scope3__name'>{row.name}</span>
                    {meta ? (
                      <span className='tok-scope3__mono tok-scope3__meta'>
                        {meta}
                      </span>
                    ) : null}
                  </label>
                );
              })
            )}
          </div>
        </div>
      )}

      {invalid && mode !== 'all' && reach === 0 ? (
        <span className='tok-scope3__error' role='alert'>
          {t('page.console.token.scope.emptyOnly', {
            defaultValue: '至少保留一个模型',
          })}
        </span>
      ) : null}
    </div>
  );
}
