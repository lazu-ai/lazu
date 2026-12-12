/* 用量与日志's search box. Conditions sit inside the box as chips; typing
 * opens grouped suggestions (用户 / 模型 / Key / 渠道) ranked by the shared
 * matcher. ↑ ↓ move, Enter applies the highlighted row: the first row
 * searches every field for what was typed, the others filter by one name.
 * × or Backspace twice on an empty box removes a chip. */
import { Search, X } from 'lucide-react';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { logMatchScore, logMatchSegments } from './log-match';
import {
  type UsageLogFacet,
  type UsageLogFilters,
  useUsageLogFacetsQuery,
} from '../../hooks/usage-logs/useUsageLogsQuery';
import type { TFunction } from 'i18next';
import type { KeyboardEvent } from 'react';

type Dim = 'user' | 'model' | 'key' | 'channel';

/* A prefix narrows the box to one kind: u:ali, m:cs, k:ci, c:47. */
const PREFIX: Record<string, Dim> = {
  u: 'user',
  m: 'model',
  k: 'key',
  c: 'channel',
};

const MATCH_FIELD: Record<Dim, keyof UsageLogFilters> = {
  channel: 'channel_match',
  key: 'token_match',
  model: 'model_match',
  user: 'user_match',
};

type Chip = {
  clear: Partial<UsageLogFilters>;
  dim: string;
  key: string;
  label: string;
};

type Row =
  | { kind: 'any'; text: string; apply: () => void }
  | { kind: 'head'; dim: Dim; total: number }
  | {
      kind: 'item';
      apply: () => void;
      count: number;
      dim: Dim;
      facet: UsageLogFacet;
    };

const countFormat = new Intl.NumberFormat('en-US');

export function LogSearchBox({
  admin,
  end,
  filters,
  onRequest,
  onSubmit,
  start,
  t,
}: {
  admin: boolean;
  end: number;
  filters: UsageLogFilters;
  /* A customer can paste a request ID (req_…) to open that request. */
  onRequest?: (id: string) => void;
  onSubmit: (next: UsageLogFilters) => void;
  start: number;
  t: TFunction;
}) {
  const listId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const [text, setText] = useState('');
  const [highlight, setHighlight] = useState(0);
  const [armed, setArmed] = useState<number | null>(null);
  const [focused, setFocused] = useState(false);
  const [used, setUsed] = useState(false);
  const facets = useUsageLogFacetsQuery(admin, start, end, used);

  const dimLabel = (dim: Dim | 'any') =>
    dim === 'any'
      ? t('page.console.log.search.anyDim')
      : dim === 'user'
        ? t('page.console.log.column.user')
        : dim === 'model'
          ? t('page.console.log.filter.model')
          : dim === 'key'
            ? t('page.console.log.column.key')
            : t('page.console.log.column.channel');

  const channelName = (id: string) => {
    const facet = facets.data?.channels?.find((item) => item.id === id);
    return facet ? `#${id} ${facet.name}` : `#${id}`;
  };

  const chips = useMemo<Chip[]>(() => {
    const out: Chip[] = [];
    const matchLabel = (value: string) =>
      t('page.console.log.search.anyChip', { q: value });
    if (filters.username || filters.user_id)
      out.push({
        clear: { user_id: '', username: '' },
        dim: dimLabel('user'),
        key: 'user',
        label: filters.username || `#${filters.user_id}`,
      });
    if (filters.user_match)
      out.push({
        clear: { user_match: '' },
        dim: dimLabel('user'),
        key: 'user_match',
        label: matchLabel(filters.user_match),
      });
    if (filters.model_name)
      out.push({
        clear: { model_name: '' },
        dim: dimLabel('model'),
        key: 'model',
        label: filters.model_name,
      });
    if (filters.model_match)
      out.push({
        clear: { model_match: '' },
        dim: dimLabel('model'),
        key: 'model_match',
        label: matchLabel(filters.model_match),
      });
    if (filters.token_name)
      out.push({
        clear: { token_name: '' },
        dim: dimLabel('key'),
        key: 'key',
        label: filters.token_name,
      });
    if (filters.token_match)
      out.push({
        clear: { token_match: '' },
        dim: dimLabel('key'),
        key: 'token_match',
        label: matchLabel(filters.token_match),
      });
    if (admin && filters.channel)
      out.push({
        clear: { channel: '' },
        dim: dimLabel('channel'),
        key: 'channel',
        label: channelName(filters.channel),
      });
    if (admin && filters.channel_match)
      out.push({
        clear: { channel_match: '' },
        dim: dimLabel('channel'),
        key: 'channel_match',
        label: matchLabel(filters.channel_match),
      });
    if (filters.q)
      out.push({
        clear: { q: '' },
        dim: dimLabel('any'),
        key: 'q',
        label: matchLabel(filters.q),
      });
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [admin, filters, facets.data, t]);

  useEffect(() => {
    if (armed !== null && armed >= chips.length) setArmed(null);
  }, [armed, chips.length]);

  const prefix = /^([umkc]):\s*/i.exec(text);
  const scope: Dim | null = prefix
    ? (PREFIX[prefix[1].toLowerCase()] ?? null)
    : null;
  const query = (prefix ? text.slice(prefix[0].length) : text).trim();
  const typed = query.length > 0;

  const apply = (patch: Partial<UsageLogFilters>) => {
    onSubmit({ ...filters, ...patch });
    setText('');
    setHighlight(0);
    setArmed(null);
  };

  const rows = useMemo<Row[]>(() => {
    if (!typed) return [];
    const out: Row[] = [
      {
        apply: () => {
          if (onRequest && query.startsWith('req_')) {
            onRequest(query);
            setText('');
            return;
          }
          apply(scope ? { [MATCH_FIELD[scope]]: query } : { q: query });
        },
        kind: 'any',
        text: t('page.console.log.search.any', {
          field: scope
            ? dimLabel(scope)
            : t('page.console.log.search.anyField'),
          q: query,
        }),
      },
    ];
    const groups: Array<[Dim, UsageLogFacet[] | null | undefined]> = admin
      ? [
          ['user', facets.data?.users],
          ['model', facets.data?.models],
          ['key', facets.data?.keys],
          ['channel', facets.data?.channels],
        ]
      : [
          ['model', facets.data?.models],
          ['key', facets.data?.keys],
        ];
    for (const [dim, list] of groups) {
      if (scope && dim !== scope) continue;
      const ranked = (list ?? [])
        .map((facet) => ({
          facet,
          score: Math.max(
            logMatchScore(query, facet.name),
            dim === 'channel'
              ? logMatchScore(query.replace(/^#/, ''), facet.id)
              : 0,
          ),
        }))
        .filter((item) => item.score > 0)
        .sort((a, b) => b.score - a.score || b.facet.count - a.facet.count);
      if (!ranked.length) continue;
      out.push({ dim, kind: 'head', total: ranked.length });
      for (const { facet } of ranked.slice(0, 3)) {
        const patch: Partial<UsageLogFilters> =
          dim === 'user'
            ? { user_id: facet.id, user_match: '', username: facet.name }
            : dim === 'model'
              ? { model_match: '', model_name: facet.name }
              : dim === 'key'
                ? { token_match: '', token_name: facet.name }
                : { channel: facet.id, channel_match: '' };
        out.push({
          apply: () => apply(patch),
          count: facet.count,
          dim,
          facet,
          kind: 'item',
        });
      }
    }
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [admin, facets.data, filters, onRequest, query, scope, t, typed]);

  const actions = rows.filter((row) => row.kind !== 'head') as Array<
    Exclude<Row, { kind: 'head' }>
  >;
  const open = focused && typed;
  const activeIndex = Math.min(highlight, Math.max(actions.length - 1, 0));

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'ArrowDown' && open) {
      event.preventDefault();
      setHighlight(Math.min(activeIndex + 1, actions.length - 1));
      return;
    }
    if (event.key === 'ArrowUp' && open) {
      event.preventDefault();
      setHighlight(Math.max(activeIndex - 1, 0));
      return;
    }
    if (event.key === 'Enter') {
      event.preventDefault();
      if (open) actions[activeIndex]?.apply();
      return;
    }
    if (event.key === 'Escape') {
      if (text) {
        event.preventDefault();
        setText('');
        setHighlight(0);
      }
      return;
    }
    if (event.key === 'Backspace' && text === '' && chips.length) {
      event.preventDefault();
      const last = chips.length - 1;
      if (armed === last) apply(chips[last].clear);
      else setArmed(last);
      return;
    }
    if (armed !== null) setArmed(null);
  };

  /* / focuses the box from anywhere on the page. */
  useEffect(() => {
    const onSlash = (event: globalThis.KeyboardEvent) => {
      if (event.key !== '/' || event.metaKey || event.ctrlKey) return;
      const target = event.target as HTMLElement | null;
      if (
        target &&
        (target.isContentEditable ||
          ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName))
      )
        return;
      event.preventDefault();
      inputRef.current?.focus();
    };
    document.addEventListener('keydown', onSlash);
    return () => document.removeEventListener('keydown', onSlash);
  }, []);

  let actionCursor = -1;
  const placeholder = chips.length
    ? ''
    : admin
      ? t('page.console.log.search.placeholder')
      : t('page.console.log.search.placeholderSelf');

  return (
    <div className='logv2-search' data-focused={focused || undefined}>
      <div className='logv2-search__head'>
        {/* A click anywhere in the box lands in the input. */}
        <label
          className='logv2-search__box'
          data-focused={focused || undefined}
          htmlFor={`${listId}-input`}
        >
          <Search aria-hidden='true' className='logv2-search__icon' size={15} />
          {chips.map((chip, index) => (
            <span
              className='logv2-search__chip'
              data-armed={armed === index || undefined}
              key={chip.key}
            >
              <span className='logv2-search__chip-dim'>{chip.dim}</span>
              {chip.label}
              <button
                data-owns-chrome
                aria-label={t('page.console.log.filter.removeChip', {
                  label: `${chip.dim} ${chip.label}`,
                })}
                onClick={() => apply(chip.clear)}
                type='button'
              >
                <X aria-hidden='true' size={12} />
              </button>
            </span>
          ))}
          <input
            aria-activedescendant={
              open && actions.length ? `${listId}-${activeIndex}` : undefined
            }
            aria-autocomplete='list'
            aria-controls={listId}
            aria-expanded={open}
            aria-label={t('page.console.log.search.label')}
            autoComplete='off'
            className='logv2-search__input'
            id={`${listId}-input`}
            onBlur={() => {
              setFocused(false);
              setArmed(null);
            }}
            onChange={(event) => {
              setText(event.target.value);
              setHighlight(0);
              setArmed(null);
              setUsed(true);
            }}
            onFocus={() => {
              setFocused(true);
              setUsed(true);
            }}
            onKeyDown={onKeyDown}
            placeholder={placeholder}
            ref={inputRef}
            role='combobox'
            spellCheck={false}
            type='text'
            value={text}
          />
          <kbd className='logv2-search__kbd' aria-hidden='true'>
            /
          </kbd>
        </label>
        {/* Phones only: leaves the full-screen search. */}
        <button
          data-owns-chrome
          className='logv2-search__cancel'
          onMouseDown={(event) => event.preventDefault()}
          onClick={() => {
            setText('');
            inputRef.current?.blur();
          }}
          type='button'
        >
          {t('common.cancel')}
        </button>
      </div>
      {open ? (
        <div className='logv2-search__pop' id={listId} role='listbox'>
          {rows.map((row, index) => {
            if (row.kind === 'head')
              return (
                <div
                  className='logv2-search__group'
                  key={`head-${row.dim}`}
                  role='presentation'
                >
                  <span>{dimLabel(row.dim)}</span>
                  <span className='logv2-search__num'>
                    {countFormat.format(row.total)}
                  </span>
                </div>
              );
            actionCursor += 1;
            const at = actionCursor;
            const active = at === activeIndex;
            return (
              <div
                aria-selected={active}
                className='logv2-search__opt'
                data-active={active || undefined}
                id={`${listId}-${at}`}
                key={
                  row.kind === 'any'
                    ? 'any'
                    : `${row.dim}-${row.facet.id}-${index}`
                }
                onMouseDown={(event) => {
                  event.preventDefault();
                  row.apply();
                }}
                onMouseEnter={() => setHighlight(at)}
                role='option'
                tabIndex={-1}
              >
                {row.kind === 'any' ? (
                  <span className='logv2-search__any'>{row.text}</span>
                ) : (
                  <>
                    <span className='logv2-search__name'>
                      {row.dim === 'channel' ? `#${row.facet.id} ` : ''}
                      {logMatchSegments(query, row.facet.name).map(
                        (segment, k) =>
                          segment.hit ? (
                            <b key={k}>{segment.text}</b>
                          ) : (
                            <span key={k}>{segment.text}</span>
                          ),
                      )}
                    </span>
                    <span className='logv2-search__num'>
                      {countFormat.format(row.count)}
                    </span>
                  </>
                )}
                <kbd
                  aria-hidden='true'
                  className='logv2-search__kbd'
                  data-hidden={!active || undefined}
                >
                  ↵
                </kbd>
              </div>
            );
          })}
          {rows.length === 1 && !facets.isLoading ? (
            <div className='logv2-search__none'>
              {t('page.console.log.search.none')}
            </div>
          ) : null}
          <div className='logv2-search__keys' aria-hidden='true'>
            <span>
              <kbd className='logv2-search__kbd'>↑</kbd>{' '}
              <kbd className='logv2-search__kbd'>↓</kbd>{' '}
              {t('page.console.log.search.hintMove')}
            </span>
            <span>
              <kbd className='logv2-search__kbd'>↵</kbd>{' '}
              {t('page.console.log.search.hintPick')}
            </span>
            <span>
              <kbd className='logv2-search__kbd'>esc</kbd>{' '}
              {t('page.console.log.search.hintClose')}
            </span>
          </div>
        </div>
      ) : null}
    </div>
  );
}
