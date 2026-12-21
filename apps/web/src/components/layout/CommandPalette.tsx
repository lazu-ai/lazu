/* The ⌘K palette (brand/console.md §1.1). A centered dialog on a desktop and
 * a full-height sheet on a phone. Arrow keys move, Enter opens, Esc closes.
 *
 * Every source already exists: the console's own navigation, a fixed list of
 * actions, the model catalog, the reader's API Keys, a pasted request ID
 * looked up in their logs, and a short list of docs pages plus the docs
 * site's own search. Nothing here searches logs or docs in full. A signed-out
 * reader gets pages, models and docs only. */
import { useQuery } from '@tanstack/react-query';
import {
  ArrowLeft,
  ArrowUpRight,
  BookOpen,
  Check,
  CornerDownLeft,
  FileSearch,
  Globe2,
  KeyRound,
  LogOut,
  Moon,
  Plus,
  Search,
  Sun,
  Wallet,
} from 'lucide-react';
import {
  useDeferredValue,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { LANGUAGE_OPTIONS } from './headerbar/ChromeControls';
import { preloadConsoleRoute } from './routePreload';
import { useConsoleNav } from './useConsoleNav';
import { useShellAccount } from './useShellAccount';
import { useSignOut } from './useSignOut';
import { useConsoleScope } from '../../context/ConsoleScope';
import { useSession } from '../../context/User';
import { API } from '../../helpers/api';
import { getDocsPageURL } from '../../helpers/brandUrls';
import { getLucideIcon } from '../../helpers/lucide';
import {
  localizedMarketingPath,
  type MarketingLocale,
} from '../../helpers/marketingLocale';
import {
  type NormalizedUsageLogRecord,
  useUsageLogRequestRowsQuery,
} from '../../hooks/usage-logs/useUsageLogsQuery';
import { unwrap } from '../../lib/api-error';
import { modelDisplayName } from '../../lib/model-display-name';
import { catalogQueryOptions } from '../../pages/Routes/catalog-query';
import { ModalFrame, ModalTitle } from '../ui/modal';
import './command-palette.css';

type GroupKey = 'pages' | 'actions' | 'models' | 'keys' | 'requests' | 'docs';

type Entry = {
  group: GroupKey;
  hint?: ReactNode;
  icon?: ReactNode;
  id: string;
  /** Extra words the entry answers to, beside its label. */
  keywords?: string;
  label: string;
  outbound?: boolean;
  /** Drawn in place of the icon, label and hint. */
  row?: ReactNode;
  /** Return false to keep the palette open (a nested list). */
  run: () => void | false;
};

const GROUP_ORDER: GroupKey[] = [
  'pages',
  'actions',
  'models',
  'keys',
  'requests',
  'docs',
];
const MODEL_LIMIT = 6;
const KEY_LIMIT = 5;
const REQUEST_ID = /^req_[A-Za-z0-9_-]{6,}$/;

const DOCS_PAGES = [
  { key: 'quickstart', page: 'quickstart' },
  { key: 'claudeCode', page: 'integrations/claude-code' },
  { key: 'codex', page: 'integrations/codex' },
  { key: 'api', page: 'api-reference' },
  { key: 'errors', page: 'errors' },
  { key: 'billing', page: 'billing' },
] as const;

/* The public model page lives at /models/<maker>/<id>; the maker part is the
   gateway's MakerSlug: lower-case, anything else a dash, dashes trimmed. */
const makerSlug = (maker?: string) =>
  (maker || '')
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]/g, '-')
    .replace(/^-+|-+$/g, '') || 'other';

const matches = (entry: Entry, needle: string) =>
  !needle ||
  `${entry.label} ${entry.keywords ?? ''}`.toLowerCase().includes(needle);

type CommandPaletteProps = {
  onOpenChange: (open: boolean) => void;
  open: boolean;
};

const CommandPalette = ({ onOpenChange, open }: CommandPaletteProps) => {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const signedIn = Boolean(useSession().user);
  const account = useShellAccount();
  const { sections } = useConsoleNav();
  const { requestSignOut, signOutDialog } = useSignOut();
  const [query, setQuery] = useState('');
  const [mode, setMode] = useState<'root' | 'language'>('root');
  const [active, setActive] = useState(0);
  const listRef = useRef<HTMLDivElement>(null);
  const listId = useId();
  const deferredQuery = useDeferredValue(query.trim());
  const needle = deferredQuery.toLowerCase();
  const locale = account.activeLanguage.value as MarketingLocale;

  useEffect(() => {
    if (open) return;
    setQuery('');
    setMode('root');
    setActive(0);
  }, [open]);

  const close = () => onOpenChange(false);
  const go = (to: string) => {
    preloadConsoleRoute(to.split('?')[0]);
    navigate(to);
  };
  const leave = (href: string, outbound = false) => {
    if (outbound) window.open(href, '_blank', 'noopener');
    else window.location.assign(href);
  };

  const catalog = useQuery({
    ...catalogQueryOptions(signedIn ? 'console' : 'public'),
    enabled: open && needle.length > 0,
    staleTime: 5 * 60_000,
  });

  const keySearch = useQuery({
    enabled: open && signedIn && needle.length > 0,
    queryKey: ['command-palette', 'keys', needle],
    queryFn: async () => {
      const found = unwrap<unknown>(
        await API.get('/api/token/search', {
          params: { keyword: deferredQuery },
          skipErrorHandler: true,
        } as Parameters<typeof API.get>[1]),
      );
      return (Array.isArray(found) ? found : [])
        .map((row) => ({
          id: String((row as { id?: unknown }).id ?? ''),
          name: String((row as { name?: unknown }).name ?? ''),
        }))
        .filter((row) => row.id && row.name)
        .slice(0, KEY_LIMIT);
    },
    staleTime: 30_000,
  });

  const requestId = REQUEST_ID.test(deferredQuery) ? deferredQuery : '';
  /* An operator finds any user's request, as the log page does. */
  const platform = useConsoleScope().availableScopes.some(
    (scope) => scope.plane === 'platform',
  );
  const requestLookup = useUsageLogRequestRowsQuery({
    admin: platform,
    enabled: open && signedIn && Boolean(requestId),
    requestId,
  });
  /* The charge or failure, not its refund: the row the log page opens. */
  const requestFound =
    requestLookup.data?.find((record) => Number(record.type) !== 6) ??
    requestLookup.data?.[0];

  const entries = useMemo<Entry[]>(() => {
    if (mode === 'language') {
      return LANGUAGE_OPTIONS.map((option) => ({
        group: 'actions',
        hint:
          option.value === account.activeLanguage.value ? (
            <Check aria-hidden='true' size={14} />
          ) : undefined,
        icon: <Globe2 aria-hidden='true' size={15} />,
        id: `language:${option.value}`,
        label: option.label,
        run: () => account.changeLanguage(option.value),
      }));
    }

    const list: Entry[] = [];

    if (signedIn) {
      for (const section of sections) {
        for (const item of section.items) {
          if (!item.to) continue;
          const to = item.to;
          list.push({
            group: 'pages',
            hint: section.label,
            icon: getLucideIcon(item.iconKey, false),
            id: `page:${to}`,
            keywords: section.label,
            label: item.label,
            run: () => go(to),
          });
        }
      }
    }
    for (const page of [
      { label: t('nav.home'), href: localizedMarketingPath('/', locale) },
      {
        label: t('nav.models'),
        href: localizedMarketingPath('/models', locale),
      },
      {
        label: t('nav.compare'),
        href: getDocsPageURL('/compare/overview', locale),
        outbound: true,
      },
    ]) {
      list.push({
        group: 'pages',
        hint: t('shell.siteLinks'),
        icon: <ArrowUpRight aria-hidden='true' size={15} />,
        id: `site:${page.href}`,
        label: page.label,
        outbound: page.outbound,
        run: () => leave(page.href, page.outbound),
      });
    }

    if (signedIn) {
      list.push(
        {
          group: 'actions',
          icon: <Plus aria-hidden='true' size={15} />,
          id: 'action:create-key',
          keywords: 'API Key token',
          label: t('shell.action.createKey'),
          run: () => go('/console/token?create=1'),
        },
        ...(account.showWallet
          ? [
              {
                group: 'actions' as const,
                hint: account.balance ?? undefined,
                icon: <Wallet aria-hidden='true' size={15} />,
                id: 'action:top-up',
                keywords: 'wallet balance',
                label: t('shell.topUp'),
                run: () => go('/console/wallet'),
              },
            ]
          : []),
        {
          group: 'actions',
          hint: t(
            account.isDark
              ? 'page.console.personal.theme.dark'
              : 'page.console.personal.theme.light',
          ),
          icon: account.isDark ? (
            <Moon aria-hidden='true' size={15} />
          ) : (
            <Sun aria-hidden='true' size={15} />
          ),
          id: 'action:theme',
          keywords: 'theme dark light',
          label: t('shell.action.toggleTheme'),
          run: () => account.setTheme(account.isDark ? 'light' : 'dark'),
        },
        {
          group: 'actions',
          hint: account.activeLanguage.label,
          icon: <Globe2 aria-hidden='true' size={15} />,
          id: 'action:language',
          keywords: 'language',
          label: t('common.changeLanguage'),
          run: () => {
            setMode('language');
            setQuery('');
            setActive(0);
            return false;
          },
        },
        {
          group: 'actions',
          icon: <LogOut aria-hidden='true' size={15} />,
          id: 'action:sign-out',
          keywords: 'logout sign out',
          label: t('session.confirmLogout', { defaultValue: '退出' }),
          run: requestSignOut,
        },
      );
    }

    if (needle) {
      for (const model of (catalog.data || [])
        .filter((model) =>
          `${model.id} ${model.name ?? ''}`.toLowerCase().includes(needle),
        )
        .slice(0, MODEL_LIMIT)) {
        list.push({
          group: 'models',
          hint: model.maker,
          icon: getLucideIcon('model_market', false),
          id: `model:${model.id}`,
          keywords: model.id,
          label: modelDisplayName(model.id, model.name),
          run: () =>
            signedIn
              ? go(`/console/models?model=${encodeURIComponent(model.id)}`)
              : leave(
                  localizedMarketingPath(
                    `/models/${makerSlug(model.maker)}/${model.id}`,
                    locale,
                  ),
                ),
        });
      }
      for (const key of keySearch.data || []) {
        list.push({
          group: 'keys',
          icon: <KeyRound aria-hidden='true' size={15} />,
          id: `key:${key.id}`,
          keywords: deferredQuery,
          label: key.name,
          run: () => go(`/console/token?q=${encodeURIComponent(key.name)}`),
        });
      }
    }

    if (requestId) {
      const found = requestFound;
      list.push({
        group: 'requests',
        hint: requestLookup.isFetching
          ? t('shell.request.looking')
          : t('shell.request.notFound'),
        icon: <FileSearch aria-hidden='true' size={15} />,
        id: `request:${requestId}`,
        keywords: requestId,
        label: t('shell.request.open', { id: requestId }),
        row: found ? <RequestRow admin={platform} record={found} /> : null,
        run: () =>
          go(
            `/console/usage?tab=logs${platform ? '&scope=platform' : ''}&request_id=${encodeURIComponent(requestId)}`,
          ),
      });
    }

    /* A request ID is not something the docs answer. */
    for (const doc of requestId ? [] : DOCS_PAGES) {
      const href = getDocsPageURL(doc.page, locale);
      list.push({
        group: 'docs',
        icon: <BookOpen aria-hidden='true' size={15} />,
        id: `doc:${doc.page}`,
        keywords: doc.page,
        label: t(`shell.docs.${doc.key}`),
        outbound: true,
        run: () => leave(href, true),
      });
    }
    if (deferredQuery && !requestId) {
      const href = `${getDocsPageURL('', locale)}?q=${encodeURIComponent(deferredQuery)}`;
      list.push({
        group: 'docs',
        icon: <Search aria-hidden='true' size={15} />,
        id: 'doc:search',
        keywords: deferredQuery,
        label: t('shell.docs.searchIn', { query: deferredQuery }),
        outbound: true,
        run: () => leave(href, true),
      });
    }
    return list;
    // `go` and `leave` only close over stable router state.
  }, [
    account,
    catalog.data,
    deferredQuery,
    keySearch.data,
    locale,
    mode,
    needle,
    platform,
    requestFound,
    requestId,
    requestLookup.isFetching,
    requestSignOut,
    sections,
    signedIn,
    t,
  ]);

  /* Local entries filter on the text; fetched ones already answer it. */
  const shown = useMemo(() => {
    const local: GroupKey[] = ['pages', 'actions', 'docs'];
    const filtered = entries.filter(
      (entry) =>
        !local.includes(entry.group) ||
        entry.id === 'doc:search' ||
        (mode === 'language' ? true : matches(entry, needle)),
    );
    return GROUP_ORDER.flatMap((group) =>
      filtered.filter((entry) => entry.group === group),
    );
  }, [entries, mode, needle]);

  useEffect(() => {
    setActive(0);
  }, [needle, mode]);

  useEffect(() => {
    listRef.current
      ?.querySelector<HTMLElement>(`[data-index='${active}']`)
      ?.scrollIntoView({ block: 'nearest' });
  }, [active]);

  const choose = (entry: Entry | undefined) => {
    if (!entry) return;
    if (entry.run() === false) return;
    close();
  };

  const onKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      if (!shown.length) return;
      const step = event.key === 'ArrowDown' ? 1 : -1;
      setActive((index) => (index + step + shown.length) % shown.length);
    } else if (event.key === 'Enter') {
      event.preventDefault();
      choose(shown[active]);
    } else if (event.key === 'Backspace' && !query && mode !== 'root') {
      event.preventDefault();
      setMode('root');
    }
  };

  const groupLabel: Record<GroupKey, string> = {
    actions: t('shell.group.actions'),
    docs: t('shell.group.docs'),
    keys: 'API Keys',
    models: t('shell.group.models'),
    pages: t('shell.group.pages'),
    requests: t('shell.group.requests'),
  };
  const optionId = (index: number) => `${listId}-option-${index}`;

  return (
    <>
      <ModalFrame
        className='cmdk'
        hideClose
        onOpenChange={(next) => onOpenChange(next)}
        open={open}
        sheet='full'
      >
        <ModalTitle className='sr-only'>{t('shell.search.label')}</ModalTitle>
        <div className='cmdk__field'>
          {mode === 'language' ? (
            <button
              aria-label={t('shell.search.back')}
              className='cmdk__back'
              onClick={() => setMode('root')}
              type='button'
            >
              <ArrowLeft aria-hidden='true' size={16} />
            </button>
          ) : (
            <Search aria-hidden='true' size={16} />
          )}
          <input
            aria-activedescendant={shown.length ? optionId(active) : undefined}
            aria-autocomplete='list'
            aria-controls={listId}
            aria-expanded='true'
            aria-label={t('shell.search.label')}
            autoComplete='off'
            onChange={(event) => setQuery(event.target.value)}
            onKeyDown={onKeyDown}
            placeholder={
              mode === 'language'
                ? t('common.changeLanguage')
                : t('shell.search.placeholder')
            }
            role='combobox'
            spellCheck={false}
            type='text'
            value={query}
          />
          <button className='cmdk__esc' onClick={close} type='button'>
            {t('common.close', { defaultValue: '关闭' })}
          </button>
        </div>
        <div className='cmdk__list' id={listId} ref={listRef} role='listbox'>
          {shown.length ? (
            shown.map((entry, index) => {
              const first =
                index === 0 || shown[index - 1].group !== entry.group;
              return (
                <div key={entry.id} role='presentation'>
                  {first && mode === 'root' ? (
                    <div className='cmdk__group' role='presentation'>
                      {groupLabel[entry.group]}
                    </div>
                  ) : null}
                  <div
                    aria-selected={index === active}
                    className='cmdk__item'
                    data-index={index}
                    id={optionId(index)}
                    onClick={() => choose(entry)}
                    onKeyDown={(event) => {
                      if (event.key === 'Enter') choose(entry);
                    }}
                    onMouseMove={() => {
                      if (index !== active) setActive(index);
                    }}
                    role='option'
                    tabIndex={-1}
                  >
                    {entry.row ?? (
                      <>
                        <span className='cmdk__icon'>{entry.icon}</span>
                        <span className='cmdk__label'>{entry.label}</span>
                        {entry.hint ? (
                          <span className='cmdk__hint'>{entry.hint}</span>
                        ) : null}
                      </>
                    )}
                    {entry.outbound ? (
                      <ArrowUpRight
                        aria-hidden='true'
                        className='cmdk__out'
                        size={13}
                      />
                    ) : null}
                  </div>
                </div>
              );
            })
          ) : (
            <p className='cmdk__empty'>{t('shell.search.empty')}</p>
          )}
        </div>
        <div aria-hidden='true' className='cmdk__foot'>
          {shown.length > 1 ? (
            <span>
              <kbd>↑</kbd>
              <kbd>↓</kbd>
              {t('shell.search.move')}
            </span>
          ) : null}
          <span>
            <kbd>
              <CornerDownLeft size={11} />
            </kbd>
            {t('shell.search.open')}
          </span>
          <span>
            <kbd>esc</kbd>
            {t('common.close', { defaultValue: '关闭' })}
          </span>
        </div>
      </ModalFrame>
      {signOutDialog}
    </>
  );
};

/** A found request, as its row in the request log reads: status, time,
 *  user (operators), model and amount. */
function RequestRow({
  admin,
  record,
}: {
  admin: boolean;
  record: NormalizedUsageLogRecord;
}) {
  const type = Number(record.type);
  const other = record.otherParsed ?? {};
  const code =
    Number(other.client_status || other.status_code) || (type === 2 ? 200 : 0);
  const amount = Math.abs(Number(record.amount_microusd) || 0);
  return (
    <>
      <span className='cmdk__req-code' data-bad={type === 5 || undefined}>
        {code || '—'}
      </span>
      <span className='cmdk__req-time'>
        {String(record.timestamp2string ?? '').slice(5, 19)}
      </span>
      {admin && record.username ? (
        <span className='cmdk__req-user'>{String(record.username)}</span>
      ) : null}
      <span className='cmdk__req-model'>
        {String(record.model_name || '—')}
      </span>
      <span className='cmdk__req-amount'>
        {amount ? `$${(amount / 1_000_000).toFixed(4)}` : '$0'}
      </span>
      <kbd aria-hidden='true' className='cmdk__req-kbd'>
        <CornerDownLeft size={11} />
      </kbd>
    </>
  );
}

export default CommandPalette;
