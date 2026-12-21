/* 用量与日志's search box. Conditions sit inside the box as chips; typing
 * opens grouped suggestions (用户 / 模型 / Key / 渠道) ranked by the shared
 * matcher. ↑ ↓ move, Enter applies the highlighted row: the first row
 * searches every field for what was typed, the others filter by one name.
 * A pasted request ID is looked up instead, and Enter opens that request.
 * × or Backspace twice on an empty box removes a chip. */
import { LoaderCircle, Search, X } from 'lucide-react';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { logMatchScore, logMatchSegments } from './log-match';
import { type LogRecord, renderLogCell } from './log-support';
import {
  LOG_COLUMN_KEYS,
  type UsageLogFacet,
  type UsageLogFilters,
  useUsageLogFacetsQuery,
  useUsageLogRequestRowsQuery,
} from '../../hooks/usage-logs/useUsageLogsQuery';
import type { TFunction } from 'i18next';
import type { KeyboardEvent } from 'react';

const REQUEST_PREFIX = 'req_lazu_';
const REQUEST_ID_LENGTH = REQUEST_PREFIX.length + 26;

/** What the box holds when it is a request ID: a whole one, one still being
 *  typed, or another req_ shape that only an exact lookup can answer. Quotes
 *  and a log_ prefix from a copied log id are dropped. */
export function requestInput(
  text: string,
): { id: string; kind: 'full' | 'other' | 'partial' } | null {
  let value = text.trim().replace(/^["'`]+|["'`]+$/g, '');
  if (value.startsWith('log_req_')) value = value.slice(4);
  if (!value.startsWith('req_')) return null;
  if (REQUEST_PREFIX.startsWith(value) || value.startsWith(REQUEST_PREFIX)) {
    const ulid = value.slice(REQUEST_PREFIX.length);
    if (/^[0-9A-Za-z]{26}$/.test(ulid))
      return { id: REQUEST_PREFIX + ulid.toUpperCase(), kind: 'full' };
    if (/^[0-9A-Za-z]{0,25}$/.test(ulid)) return { id: value, kind: 'partial' };
  }
  return /^req_[\w-]+$/.test(value) ? { id: value, kind: 'other' } : null;
}

/** req_lazu_01ABCDEF…VWXYZ01: both ends, which is what people compare. */
export const shortRequestId = (id: string) =>
  id.length > 26 ? `${id.slice(0, 17)}…${id.slice(-7)}` : id;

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
  /** Mono, for an id. */
  mono?: boolean;
  /** Removes something that is not a filter. */
  onClear?: () => void;
};

type Row =
  | { kind: 'any'; text: string; field: string; apply: () => void }
  | { kind: 'request'; apply: () => void; record: LogRecord }
  | { kind: 'open'; apply: () => void; text: string }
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
  onClearRequest,
  onRequest,
  onSubmit,
  request,
  start,
  t,
}: {
  admin: boolean;
  end: number;
  filters: UsageLogFilters;
  onClearRequest: () => void;
  /** Opens the request with this ID on its own. */
  onRequest: (id: string) => void;
  onSubmit: (next: UsageLogFilters) => void;
  /** The request open on its own; it holds the box as its one chip. */
  request: string;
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
    if (request)
      return [
        {
          clear: {},
          dim: t('page.console.log.search.request'),
          key: 'request',
          label: shortRequestId(request),
          mono: true,
          onClear: onClearRequest,
        },
      ];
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
  }, [admin, filters, facets.data, request, t]);

  useEffect(() => {
    if (armed !== null && armed >= chips.length) setArmed(null);
  }, [armed, chips.length]);

  const prefix = /^([umkc]):\s*/i.exec(text);
  const scope: Dim | null = prefix
    ? (PREFIX[prefix[1].toLowerCase()] ?? null)
    : null;
  const query = (prefix ? text.slice(prefix[0].length) : text).trim();
  const typed = query.length > 0;
  const pasted = scope ? null : requestInput(text);
  const lookup = useUsageLogRequestRowsQuery({
    admin,
    enabled: focused && pasted?.kind === 'full',
    requestId: pasted?.kind === 'full' ? pasted.id : '',
  });
  const fields = scope
    ? dimLabel(scope)
    : admin
      ? t('page.console.log.search.fields')
      : t('page.console.log.search.fieldsSelf');

  const apply = (patch: Partial<UsageLogFilters>) => {
    onSubmit({ ...filters, ...patch });
    setText('');
    setHighlight(0);
    setArmed(null);
  };

  const openRequest = (id: string) => {
    onRequest(id);
    setText('');
    setHighlight(0);
    setArmed(null);
    /* The request is the answer: leave the search, which on a phone is a
       full-screen sheet over the list. */
    inputRef.current?.blur();
  };

  const rows = useMemo<Row[]>(() => {
    if (!typed) return [];
    if (pasted?.kind === 'full')
      return (lookup.data ?? []).slice(0, 3).map((record) => ({
        apply: () => openRequest(pasted.id),
        kind: 'request' as const,
        record: record as LogRecord,
      }));
    if (pasted?.kind === 'other')
      return [
        {
          apply: () => openRequest(pasted.id),
          kind: 'open',
          text: t('shell.request.open', { id: pasted.id }),
        },
      ];
    if (pasted) return [];
    const out: Row[] = [
      {
        apply: () =>
          apply(scope ? { [MATCH_FIELD[scope]]: query } : { q: query }),
        field: fields,
        kind: 'any',
        text: t('page.console.log.search.any', { q: query }),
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
    /* Nothing in the range has the name: searching for it finds nothing. */
    return out.length === 1 && facets.data ? [] : out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    admin,
    facets.data,
    filters,
    lookup.data,
    onRequest,
    pasted?.id,
    pasted?.kind,
    query,
    scope,
    t,
    typed,
  ]);

  const actions = rows.filter((row) => row.kind !== 'head') as Array<
    Exclude<Row, { kind: 'head' }>
  >;
  const open = focused && typed;
  const activeIndex = Math.min(highlight, Math.max(actions.length - 1, 0));

  const removeChip = (chip: Chip) => {
    if (chip.onClear) {
      chip.onClear();
      setArmed(null);
    } else apply(chip.clear);
  };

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
      if (open && actions.length) actions[activeIndex]?.apply();
      // A whole ID opens before its lookup answers; the page waits for it.
      else if (pasted?.kind === 'full' && lookup.isFetching)
        openRequest(pasted.id);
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
      if (armed === last) removeChip(chips[last]);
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
              {chip.mono ? (
                <span className='logv2-search__chip-id' title={request}>
                  {chip.label}
                </span>
              ) : (
                chip.label
              )}
              <button
                data-owns-chrome
                aria-label={t('page.console.log.filter.removeChip', {
                  label: `${chip.dim} ${chip.mono ? request : chip.label}`,
                })}
                onClick={() => removeChip(chip)}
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
          {text ? null : (
            <kbd className='logv2-search__kbd' aria-hidden='true'>
              /
            </kbd>
          )}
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
          {pasted ? (
            <div className='logv2-search__group' role='presentation'>
              <span>
                {pasted.kind === 'partial'
                  ? t('page.console.log.search.requestIdGroup')
                  : t('page.console.log.search.request')}
              </span>
            </div>
          ) : null}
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
                data-request={row.kind === 'request' || undefined}
                key={
                  row.kind === 'item'
                    ? `${row.dim}-${row.facet.id}-${index}`
                    : row.kind === 'request'
                      ? String(row.record.key)
                      : row.kind
                }
                onMouseDown={(event) => {
                  event.preventDefault();
                  row.apply();
                }}
                onMouseEnter={() => setHighlight(at)}
                role='option'
                tabIndex={-1}
              >
                {row.kind === 'request' ? (
                  <RequestOption admin={admin} record={row.record} t={t} />
                ) : row.kind === 'open' ? (
                  <span className='logv2-search__any'>{row.text}</span>
                ) : row.kind === 'any' ? (
                  <>
                    <span className='logv2-search__any'>{row.text}</span>
                    <span className='logv2-search__scope'>{row.field}</span>
                  </>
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
          {pasted?.kind === 'partial' ? (
            <div className='logv2-search__none'>
              {t('page.console.log.search.requestLength', {
                length: pasted.id.length,
                total: REQUEST_ID_LENGTH,
              })}
            </div>
          ) : pasted?.kind === 'full' && !rows.length ? (
            <div className='logv2-search__none'>
              {lookup.isFetching || !lookup.data ? (
                <>
                  <LoaderCircle
                    aria-hidden='true'
                    className='logv2-search__spin'
                    size={14}
                  />
                  {t('page.console.log.search.requestLooking')}
                </>
              ) : (
                t('page.console.log.search.requestMissing')
              )}
            </div>
          ) : !pasted && !rows.length ? (
            <div className='logv2-search__none'>
              {t('page.console.log.search.none', { field: fields })}
            </div>
          ) : null}
          <div className='logv2-search__keys' aria-hidden='true'>
            {pasted || !actions.length ? null : (
              <span>
                <kbd className='logv2-search__kbd'>↑</kbd>{' '}
                <kbd className='logv2-search__kbd'>↓</kbd>{' '}
                {t('page.console.log.search.hintMove')}
              </span>
            )}
            {actions.length ? (
              <span>
                <kbd className='logv2-search__kbd'>↵</kbd>{' '}
                {pasted
                  ? t('page.console.log.search.hintOpen')
                  : t('page.console.log.search.hintPick')}
              </span>
            ) : null}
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

/** A request found by its ID: status, time, user, model and amount, as its
 *  row in the list reads. */
function RequestOption({
  admin,
  record,
  t,
}: {
  admin: boolean;
  record: LogRecord;
  t: TFunction;
}) {
  const ctx = {
    copyText: () => undefined,
    isAdminUser: admin,
    onOpen: () => undefined,
    showUserInfo: () => undefined,
    t,
  };
  return (
    <>
      {/* Two lines on a phone; one row on a desktop, the amount last. */}
      <span className='logv2-search__req-line'>
        <span className='logv2-search__req-code'>
          {renderLogCell(LOG_COLUMN_KEYS.TYPE, record, ctx)}
        </span>
        <span className='logv2-search__req-time'>
          {String(record.timestamp2string ?? '').slice(5, 19)}
        </span>
        <span className='logv2-search__num'>
          {renderLogCell(LOG_COLUMN_KEYS.COST, record, ctx)}
        </span>
      </span>
      <span className='logv2-search__req-line'>
        {admin && record.username ? (
          <span className='logv2-search__req-user'>
            {String(record.username)}
          </span>
        ) : null}
        <span className='logv2-search__name'>
          {String(record.model_name || '—')}
        </span>
      </span>
    </>
  );
}
