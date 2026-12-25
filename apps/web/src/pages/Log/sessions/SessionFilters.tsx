/* The session list's filter row: time, search, then 用户 (operators), Agent,
 * Key and 状态. What is set lives in the address, so coming back from a
 * session finds the list as it was. */
import { Search, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { SK } from './session-format';
import { SESSION_PARAMS } from './session-params';
import { agentName } from '../../../components/ui/agent-badge';
import {
  NO_CLIENT,
  type AgentSessionRange,
  useAgentSessionFacetsQuery,
} from '../../../hooks/usage-logs/useAgentSessions';
import { UsageRangePanel } from '../../Usage/UsageRangePanel';
import { FilterPill } from '../FilterPill';
import type { TFunction } from 'i18next';

type Param = keyof typeof SESSION_PARAMS;

const STATES = ['last', 'some', 'none'] as const;
type State = (typeof STATES)[number];

export function useSessionListState() {
  const [params, setParams] = useSearchParams();
  const read = (name: Param) => params.get(SESSION_PARAMS[name]) ?? '';
  const write = (patch: Partial<Record<Param, string>>) =>
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        /* A changed filter starts from the first page with no row open. */
        const all: typeof patch =
          'page' in patch || 'open' in patch
            ? patch
            : { ...patch, open: '', page: '' };
        for (const [name, value] of Object.entries(all)) {
          const key = SESSION_PARAMS[name as Param];
          if (value) next.set(key, value);
          else next.delete(key);
        }
        return next;
      },
      { replace: true },
    );
  const state = STATES.find((item) => item === read('state')) ?? '';
  return {
    client: read('agent'),
    keyword: read('search'),
    open: read('open'),
    page: Math.max(1, Math.floor(Number(read('page'))) || 1),
    state: state as State | '',
    tokenName: read('key'),
    userId: /^\d+$/.test(read('user')) ? read('user') : '',
    write,
  };
}

type SessionListState = ReturnType<typeof useSessionListState>;

/** The state filter in the list endpoint's terms. */
export const stateQuery = (state: State | '') => ({
  failed: state === 'last' || undefined,
  result:
    state === 'some'
      ? ('failed' as const)
      : state === 'none'
        ? ('ok' as const)
        : undefined,
});

export function SessionFilters({
  admin,
  narrow,
  query,
  state,
  t,
}: {
  admin: boolean;
  narrow: boolean;
  query: {
    endTimestamp?: number;
    range: AgentSessionRange;
    startTimestamp?: number;
  };
  state: SessionListState;
  t: TFunction;
}) {
  const { client, keyword, tokenName, userId, write } = state;
  const input = useRef<HTMLInputElement>(null);
  const [draft, setDraft] = useState(keyword);
  const sent = useRef(keyword);
  /* The box leads; the address follows once typing rests. A keyword that
     changed elsewhere (清除, Back) is taken over. */
  useEffect(() => {
    if (keyword !== sent.current) {
      sent.current = keyword;
      setDraft(keyword);
    }
  }, [keyword]);
  useEffect(() => {
    const next = draft.trim();
    if (next === sent.current) return undefined;
    const timer = setTimeout(() => {
      sent.current = next;
      write({ search: next });
    }, 300);
    return () => clearTimeout(timer);
    // write is rebuilt on every render and only sets the address.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [draft]);
  useEffect(() => {
    const onSlash = (event: KeyboardEvent) => {
      if (event.key !== '/' || event.metaKey || event.ctrlKey) return;
      const target = event.target as HTMLElement | null;
      if (
        target?.isContentEditable ||
        ['INPUT', 'TEXTAREA', 'SELECT'].includes(target?.tagName ?? '')
      )
        return;
      event.preventDefault();
      input.current?.focus();
    };
    document.addEventListener('keydown', onSlash);
    return () => document.removeEventListener('keydown', onSlash);
  }, []);

  /* The choices are read when someone reaches for the row; a user picked in
     an earlier visit needs a name at once. */
  const [wanted, setWanted] = useState(false);
  const facets = useAgentSessionFacetsQuery({
    admin,
    client,
    enabled: wanted || Boolean(userId),
    keyword,
    ...query,
    ...stateQuery(state.state),
    tokenName,
    userId: userId || undefined,
  });
  const data = facets.data;
  const clientLabel = (name: string) =>
    name === NO_CLIENT || !name ? t(`${SK}.list.noClient`) : agentName(name);
  const common = {
    loading: facets.isPending && !facets.isError,
    menuClass: 'ags-menu',
    sheet: narrow,
  };
  const filtered = Boolean(
    client || tokenName || userId || state.state || keyword || draft,
  );

  return (
    <div
      className='logv3-filters ags-filters'
      onFocus={() => setWanted(true)}
      onPointerDown={() => setWanted(true)}
      onPointerEnter={() => setWanted(true)}
    >
      <UsageRangePanel />
      <label className='ags-search'>
        <Search aria-hidden='true' size={15} />
        <input
          aria-label={t(`${SK}.list.searchAria`)}
          onChange={(event) => setDraft(event.target.value)}
          placeholder={t(`${SK}.list.searchPlaceholder`)}
          ref={input}
          type='search'
          value={draft}
        />
        {draft ? (
          <button
            aria-label={t(`${SK}.list.clearSearch`)}
            className='ags-search__clear'
            data-owns-chrome
            onClick={() => {
              setDraft('');
              input.current?.focus();
            }}
            type='button'
          >
            <X aria-hidden='true' size={14} />
          </button>
        ) : (
          <kbd aria-hidden='true'>/</kbd>
        )}
      </label>
      {admin ? (
        <FilterPill
          {...common}
          all={{ count: data?.users.total }}
          label={t('page.console.log.pill.user')}
          onClear={() => write({ user: '' })}
          onPick={(user) => write({ user })}
          options={(data?.users.items ?? [])
            .map((item) => ({
              count: item.count,
              label: item.name || `#${item.id}`,
              value: String(item.id),
            }))
            .sort((a, b) => a.label.localeCompare(b.label))}
          value={userId}
          valueLabel={
            data?.users.items.find((item) => String(item.id) === userId)
              ?.name || `#${userId}`
          }
        />
      ) : null}
      <FilterPill
        {...common}
        all={{ count: data?.clients.total }}
        label='Agent'
        onClear={() => write({ agent: '' })}
        onPick={(agent) => write({ agent })}
        options={(data?.clients.items ?? []).map((item) => ({
          count: item.count,
          label: clientLabel(item.name),
          value: item.name || NO_CLIENT,
        }))}
        value={client}
        valueLabel={clientLabel(client)}
      />
      <FilterPill
        {...common}
        all={{ count: data?.keys.total }}
        label='Key'
        onClear={() => write({ key: '' })}
        onPick={(key) => write({ key })}
        options={(data?.keys.items ?? []).map((item) => ({
          count: item.count,
          label: item.name,
          value: item.name,
        }))}
        value={tokenName}
        valueLabel={tokenName}
      />
      <FilterPill
        {...common}
        all={{ count: data?.results.total }}
        label={t(`${SK}.list.col.status`)}
        onClear={() => write({ state: '' })}
        onPick={(next) => write({ state: next })}
        options={STATES.map((item) => ({
          count: {
            last: data?.results.last_failed,
            none: data?.results.ok,
            some: data?.results.failed,
          }[item],
          label: t(`${SK}.state.${item}`),
          value: item,
        }))}
        value={state.state}
        valueLabel={state.state ? t(`${SK}.state.${state.state}`) : ''}
      />
      {filtered ? (
        <button
          className='logv3-clear'
          data-owns-chrome
          onClick={() => clearFilters(state)}
          type='button'
        >
          {t('page.console.log.filter.clear')}
        </button>
      ) : null}
    </div>
  );
}

export const clearFilters = (state: SessionListState) =>
  state.write({ agent: '', key: '', search: '', state: '', user: '' });
