/* API Keys (brand/console.md): the page head with 创建 Key, one 接入地址 row,
 * a search box and the list. Each row ends in a ⋯ menu; disabled and
 * expired Keys read faint. A phone gets one card per Key. */
import {
  BarChart3,
  Copy,
  Link2,
  MoreHorizontal,
  Pencil,
  Power,
  RefreshCw,
  Search,
  Trash2,
  X,
} from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useDebouncedCallback } from 'use-debounce';
import { AccessAddressStrip, TextCapacityStrip } from './access-addresses';
import { ConnectModal } from './connect/ConnectModal';
import { type ConnectToolId } from './connect/tools';
import {
  ExpiryText,
  LastUsedText,
  QuotaCell,
  isOffKey,
  quotaView,
  scopeLabel,
} from './token-list-cells';
import {
  FluentPrefillModal,
  TokenFormDrawer,
  TokenKeyCell,
  isLegacyKey,
  type TokenColumn,
} from './token-support';
import { TokenUsagePanel } from './token-usage-panel';
import {
  areAllSelectableTokensSelected,
  getSelectableTokenIds,
  retainVisibleTokenIds,
} from './tokenSelection';
import { tokenStatusCode } from './tokenStatusCode';
import { useConsoleNav } from '../../components/layout/useConsoleNav';
import { Button } from '../../components/ui/button';
import { Checkbox } from '../../components/ui/checkbox';
import { ControlAppearanceContext } from '../../components/ui/control-appearance';
import { DataTableShell } from '../../components/ui/data-table-shell';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu';
import { EmptyState } from '../../components/ui/empty-state';
import { ErrorState } from '../../components/ui/error-state';
import { Input } from '../../components/ui/input';
import { Modal } from '../../components/ui/modal';
import { ConsoleTableFrame } from '../../components/ui/table-tools';
import { notify } from '../../components/ui/toast';
import { deferUndoable, useUndoPending } from '../../components/ui/undo-toast';
import {
  KeyAudienceModal,
  shouldAskKeyAudience,
} from '../../features/projects/components/KeyAudienceModal';
import { useProject } from '../../features/projects/ProjectContext';
import { API } from '../../helpers/api';
import { copyLater } from '../../helpers/clipboard';
import { showError, showSuccess } from '../../helpers/utils';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import {
  useTokensQuery,
  type CreatedSecret,
  type TokenRecord,
} from '../../hooks/tokens/useTokensQuery';
import { unwrap } from '../../lib/api-error';
import { cn } from '../../lib/cn';
import './rate-limit-slider.css';
import './token-page.css';

/** How long a revealed Key stays visible in the list. */
const REVEAL_MS = 60_000;

type ConnectTarget = {
  record: TokenRecord;
  secret?: string;
  tool?: ConnectToolId;
};

const Token = () => {
  const [editingToken, setEditingToken] = useState<TokenRecord | null>(null);
  const [formOpen, setFormOpen] = useState(false);
  const project = useProject();
  const [audienceOpen, setAudienceOpen] = useState(false);
  /* A solo owner is asked once who the key is for; everyone else, and every
     later key, goes straight to the drawer. */
  const openCreate = () => {
    setEditingToken(null);
    if (project.isSoloOwner && shouldAskKeyAudience(project.viewerId)) {
      setAudienceOpen(true);
      return;
    }
    setFormOpen(true);
  };
  const [connectTarget, setConnectTarget] = useState<ConnectTarget | null>(
    null,
  );
  const [connectOpen, setConnectOpen] = useState(false);
  const [rotateTarget, setRotateTarget] = useState<TokenRecord | null>(null);
  const [usageTarget, setUsageTarget] = useState<TokenRecord | null>(null);
  // One key per opened confirmation, so pressing the button again after a
  // timeout asks the server to finish the same rotation, not a new one.
  const rotateOperation = useMemo(
    () =>
      `rotate-${String(rotateTarget?.id ?? '')}-${Date.now().toString(36)}-${Math.random()
        .toString(36)
        .slice(2, 10)}`,
    [rotateTarget?.id],
  );
  const [rotating, setRotating] = useState(false);
  const [revealed, setRevealed] = useState<{ id: string; key: string } | null>(
    null,
  );
  const revealTimer = useRef<number | undefined>(undefined);
  const [fluentOpen, setFluentOpen] = useState(false);
  const [fluentKey, setFluentKey] = useState('');
  const fluentContainerPresentRef = useRef(false);
  const tokens = useTokensQuery((key) => {
    setFluentKey(key || '');
    setFluentOpen(true);
  }, 'all');
  /* The ⌘K palette links here with ?create=1 (open the create dialog) or
     ?q=<name> (show that key). Each is read once, then dropped from the
     address. */
  const [searchParams, setSearchParams] = useSearchParams();
  useEffect(() => {
    const create = searchParams.get('create') === '1';
    const keyword = searchParams.get('q');
    if (!create && keyword === null) return;
    if (create) openCreate();
    if (keyword !== null) {
      const next = { keyword, token: '' };
      tokens.setDraftFilters(next);
      tokens.setFilters(next);
    }
    setSearchParams(
      (current) => {
        const next = new URLSearchParams(current);
        next.delete('create');
        next.delete('q');
        return next;
      },
      { replace: true },
    );
  }, [searchParams]);
  /* 删除 runs at once and offers a 10-second undo instead of a dialog;
     the row reads 删除中 until the request actually goes out. */
  const undoPending = useUndoPending();
  // The undo toast reports a failure itself, with 重试.
  const quiet = { skipErrorHandler: true } as const;
  const isUndoPending = (record: TokenRecord) =>
    undoPending.has(`token:${String(record.id)}`);
  const deleteNow = (record: TokenRecord) => {
    if (record.id === undefined) return;
    const name = String(record.name || '');
    deferUndoable({
      keys: [`token:${String(record.id)}`],
      message: t('undo.token.deleted', {
        defaultValue: '已删除 {{name}}',
        name,
      }),
      restored: t('undo.token.restored', {
        defaultValue: '已恢复 {{name}}',
        name,
      }),
      failed: t('undo.token.failed', {
        defaultValue: '没删成，{{name}} 已放回',
        name,
      }),
      commit: async () =>
        unwrap(await API.delete(`/api/token/${record.id}/`, quiet)),
      keepalive: { method: 'DELETE', path: `/api/token/${record.id}/` },
      onCommitted: tokens.refresh,
    });
  };
  const deleteSelected = () => {
    const ids = tokens.selectedRows
      .map((record) => record.id)
      .filter((id) => id !== undefined);
    if (!ids.length) return;
    const count = ids.length;
    deferUndoable({
      keys: ids.map((id) => `token:${String(id)}`),
      message: t('undo.token.deletedMany', {
        defaultValue: '已删除 {{count}} 把密钥',
        count,
      }),
      restored: t('undo.token.restoredMany', {
        defaultValue: '已恢复 {{count}} 把密钥',
        count,
      }),
      failed: t('undo.token.failedMany', {
        defaultValue: '没删成，{{count}} 把密钥已放回',
        count,
      }),
      commit: async () =>
        unwrap(await API.post('/api/token/batch', { ids }, quiet)),
      keepalive: { method: 'POST', path: '/api/token/batch', body: { ids } },
      onCommitted: tokens.refresh,
    });
    tokens.setSelectedIds([]);
  };
  const vendorNames = useMemo(
    () =>
      new Map(
        tokens.vendorOptions.vendors.map((vendor) => [
          String(vendor.id),
          String(vendor.name || vendor.id),
        ]),
      ),
    [tokens.vendorOptions.vendors],
  );

  /* Typing is the search. 300ms is long enough that a burst of keystrokes
     makes one request and short enough that the list feels live. */
  const runSearch = useDebouncedCallback((value: string) => {
    tokens.setDraftFilters((current) => ({ ...current, keyword: value }));
    tokens.submitFilters();
  }, 300);
  const { t } = tokens;

  useEffect(() => () => window.clearTimeout(revealTimer.current), []);

  const hideRevealed = () => {
    window.clearTimeout(revealTimer.current);
    setRevealed(null);
  };

  const revealNow = (record: TokenRecord, key: string) => {
    window.clearTimeout(revealTimer.current);
    setRevealed({ id: String(record.id), key });
    revealTimer.current = window.setTimeout(() => setRevealed(null), REVEAL_MS);
  };

  /** Copying a masked row has to fetch the value first, and a browser may by
   *  then consider the click too old to allow a clipboard write. Rather than
   *  report a copy that did not happen, the row falls back to showing the
   *  Key, which the next click can copy without any fetch in between. */
  const copyKey = async (record: TokenRecord) => {
    if (record.id === undefined) return false;
    try {
      const known = revealed?.id === String(record.id) ? revealed.key : '';
      /* The write starts inside the click; the value follows. */
      const pending = known
        ? Promise.resolve(known)
        : tokens.revealKey(record.id);
      const ok = await copyLater(pending);
      if (ok) return true;
      const key = await pending;
      if (known) {
        showError(t('page.console.tables.copyFailed'));
        return false;
      }
      revealNow(record, key);
      showError(
        t('page.console.token.copyNeedsSecondClick', {
          defaultValue:
            '浏览器拦下了这次复制，密钥已显示出来，再点一次即可复制',
        }),
      );
      return false;
    } catch (error) {
      showError(error);
      return false;
    }
  };

  const openConnect = (target: ConnectTarget) => {
    setConnectTarget(target);
    setConnectOpen(true);
  };

  // A new Key lands in the connect dialog, where the tool is chosen; the
  // list row (and its copy button) is there for later. Batch creation has no
  // single Key to connect, so it only gets the toast.
  const handleCreated = (secrets: CreatedSecret[]) => {
    const [only] = secrets;
    if (!only) return;
    if (secrets.length === 1 && only.id !== undefined) {
      openConnect({
        record: { ...(only.token || {}), id: only.id, name: only.name },
        secret: only.key,
      });
      return;
    }
    showSuccess(
      secrets.length === 1
        ? t('page.console.token.toast.created', {
            defaultValue: '已创建 {{name}}，可在列表中复制',
            name: only.name,
          })
        : t('page.console.token.toast.createdMany', {
            defaultValue: '已创建 {{count}} 把密钥',
            count: secrets.length,
          }),
    );
  };

  const rotate = async () => {
    if (rotateTarget?.id === undefined) return;
    const wasRevealed = revealed?.id === String(rotateTarget.id);
    setRotating(true);
    try {
      const key = await tokens.rotateKey(rotateTarget.id, rotateOperation);
      // The row keeps its id, so a value revealed a moment ago would sit
      // there looking current while being the one this rotation just killed
      // — and the copy button prefers it. Show the new value if the old one
      // was on screen, and otherwise show nothing.
      if (wasRevealed) revealNow(rotateTarget, key);
      else hideRevealed();
      notify.success(
        t('page.console.token.toast.rotated', {
          defaultValue: '已重新生成 {{name}}，旧值已失效',
          name: String(rotateTarget.name || ''),
        }),
      );
      setRotateTarget(null);
    } catch (error) {
      showError(error);
    } finally {
      setRotating(false);
    }
  };

  useEffect(() => {
    const selector = '#fluent-lazu-container';
    const onFirstAppeared = () => {
      setFluentKey('');
      setFluentOpen(true);
    };

    const syncContainerPresence = () => {
      const isPresent = Boolean(document.querySelector(selector));
      if (isPresent && !fluentContainerPresentRef.current) {
        fluentContainerPresentRef.current = true;
        onFirstAppeared();
        return;
      }
      if (!isPresent) {
        fluentContainerPresentRef.current = false;
      }
    };

    syncContainerPresence();
    const observer = new MutationObserver(syncContainerPresence);
    observer.observe(document.body || document.documentElement, {
      childList: true,
      subtree: true,
    });
    return () => observer.disconnect();
  }, []);

  const narrow = useIsMobile();
  const { docsHref } = useConsoleNav();
  const hasFilters = Boolean(tokens.filters.keyword);
  const selectedCount = tokens.selectedIds.length;
  const visibleTokens = tokens.tokens;
  /* The first enabled Key on this page that has hit its cap. */
  const capped = visibleTokens.find(
    (record) => tokenStatusCode(record) === 1 && quotaView(record, t).reached,
  );
  /* No Key at all, and nothing typed: the list gives way to the first-Key
     panel, and the head offers the docs instead of 创建. */
  const firstKey =
    !tokens.isLoading && !tokens.listError && !hasFilters && tokens.total === 0;

  useEffect(() => {
    tokens.setSelectedIds((current) =>
      retainVisibleTokenIds(current, visibleTokens),
    );
  }, [tokens.setSelectedIds, visibleTokens]);

  const selectedIdSet = useMemo(
    () => new Set(tokens.selectedIds.map(String)),
    [tokens.selectedIds],
  );
  const allPageSelected = areAllSelectableTokensSelected(
    visibleTokens,
    tokens.selectedIds,
  );

  const editKey = (record: TokenRecord) => {
    setEditingToken(record);
    setFormOpen(true);
  };

  const rowMenu = (record: TokenRecord) => {
    if (isUndoPending(record)) return null;
    const legacy = isLegacyKey(record);
    const capabilities = (record.capabilities || {}) as {
      can_delete?: boolean;
      can_rotate?: boolean;
      can_update?: boolean;
    };
    const name = String(record.name || '');
    const enabled = tokenStatusCode(record) === 1;
    return (
      <DropdownMenu>
        <DropdownMenuTrigger>
          <button
            type='button'
            className='tok-rowmore'
            data-owns-chrome='true'
            aria-label={t('page.console.token.action.more', {
              defaultValue: '{{name}} 的更多操作',
              name,
            })}
            onClick={(event) => event.stopPropagation()}
          >
            <MoreHorizontal aria-hidden='true' size={16} />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align='end'>
          {legacy ? null : (
            <DropdownMenuItem onSelect={() => openConnect({ record })}>
              <Link2 aria-hidden='true' size={14} />
              {t('page.console.token.action.connect', { defaultValue: '接入' })}
            </DropdownMenuItem>
          )}
          <DropdownMenuItem onSelect={() => setUsageTarget(record)}>
            <BarChart3 aria-hidden='true' size={14} />
            {t('page.console.token.action.usage', { defaultValue: '查看用量' })}
          </DropdownMenuItem>
          {capabilities.can_update !== false ? (
            <DropdownMenuItem onSelect={() => editKey(record)}>
              <Pencil aria-hidden='true' size={14} />
              {t('legacy.i18n.edit.a7f814c0a4')}
            </DropdownMenuItem>
          ) : null}
          {capabilities.can_rotate !== false ? (
            <DropdownMenuItem onSelect={() => setRotateTarget(record)}>
              <RefreshCw aria-hidden='true' size={14} />
              {t('page.console.token.action.regenerate', {
                defaultValue: '重新生成',
              })}
            </DropdownMenuItem>
          ) : null}
          {capabilities.can_update !== false && record.id !== undefined ? (
            <DropdownMenuItem
              onSelect={() =>
                tokens.manageTokenMutation.mutate({
                  action: enabled ? 'disable' : 'enable',
                  id: record.id as number,
                })
              }
            >
              <Power aria-hidden='true' size={14} />
              {enabled
                ? t('page.console.tables.disable')
                : t('page.console.token.action.enable', {
                    defaultValue: '启用',
                  })}
            </DropdownMenuItem>
          ) : null}
          {capabilities.can_delete !== false ? (
            <DropdownMenuItem
              className='lazu-dropdown-item--danger'
              onSelect={() => deleteNow(record)}
            >
              <Trash2 aria-hidden='true' size={14} />
              {t('page.console.tables.delete')}
            </DropdownMenuItem>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
    );
  };

  const keyCell = (record: TokenRecord) => (
    <TokenKeyCell
      record={record}
      onCopy={copyKey}
      revealed={revealed?.id === String(record.id) ? revealed.key : undefined}
    />
  );

  const columns = useMemo<TokenColumn[]>(() => {
    const togglePage = (checked: boolean) => {
      tokens.setSelectedIds(
        checked ? getSelectableTokenIds(visibleTokens) : [],
      );
    };
    const toggleRow = (record: TokenRecord, checked: boolean) => {
      tokens.setSelectedIds((current) => {
        const next = new Set(current.map(String));
        if (checked) next.add(String(record.id));
        else next.delete(String(record.id));
        return Array.from(next);
      });
    };
    return [
      {
        id: 'select',
        header: () => (
          <Checkbox
            checked={allPageSelected}
            aria-label={t('page.console.token.action.selectPage')}
            onCheckedChange={togglePage}
          />
        ),
        cell: ({ row }) => (
          <Checkbox
            checked={selectedIdSet.has(String(row.original.id))}
            aria-label={t('page.console.token.action.selectRow')}
            onCheckedChange={(checked) => toggleRow(row.original, checked)}
          />
        ),
      },
      {
        id: 'name',
        accessorKey: 'name',
        header: t('page.console.token.column.name'),
        cell: ({ row }) => (
          <span className='tok-keyname'>
            <span className='tok-keyname__text'>{row.original.name}</span>
            {isUndoPending(row.original) ? (
              <span className='tok-pill'>
                {t('undo.deleting', { defaultValue: '删除中' })}
              </span>
            ) : tokenStatusCode(row.original) === 2 ? (
              <span className='tok-pill'>
                {t('page.console.token.status.disabledShort', {
                  defaultValue: '已停用',
                })}
              </span>
            ) : null}
          </span>
        ),
      },
      {
        id: 'key',
        accessorKey: 'key',
        header: t('page.console.token.column.key'),
        cell: ({ row }) => keyCell(row.original),
      },
      {
        id: 'models',
        accessorKey: 'model_limits',
        header: t('page.console.token.column.modelScope', {
          defaultValue: '模型范围',
        }),
        cell: ({ row }) => {
          const scope = scopeLabel(row.original, vendorNames, t);
          return (
            <span className='tok-cell' title={scope.title}>
              {scope.label}
            </span>
          );
        },
      },
      {
        id: 'expires',
        accessorKey: 'expired_time',
        header: t('page.console.token.column.expires'),
        cell: ({ row }) => <ExpiryText record={row.original} t={t} />,
      },
      {
        id: 'lastUsed',
        accessorKey: 'last_used_at',
        header: t('page.console.token.column.lastUsed', {
          defaultValue: '最近使用',
        }),
        cell: ({ row }) => <LastUsedText record={row.original} t={t} />,
      },
      {
        id: 'quota',
        accessorKey: 'remain_quota',
        header: t('page.console.token.column.usedOfLimit', {
          defaultValue: '已用 / 额度',
        }),
        cell: ({ row }) => <QuotaCell record={row.original} t={t} />,
      },
      {
        id: 'actions',
        header: () => (
          <span className='sr-only'>{t('page.console.tables.actions')}</span>
        ),
        cell: ({ row }) => rowMenu(row.original),
      },
    ];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    allPageSelected,
    revealed,
    selectedIdSet,
    t,
    tokens,
    undoPending,
    vendorNames,
    visibleTokens,
  ]);

  const createButton = (
    <Button variant='primary' className='tok-create-cta' onClick={openCreate}>
      {t('page.console.token.action.create', { defaultValue: '+ 创建 Key' })}
    </Button>
  );

  const searchBox = (
    <label className='tokv2-search'>
      <Search aria-hidden='true' className='tokv2-search__icon' size={15} />
      <Input
        aria-label={t('page.console.token.filter.keyword')}
        className='tokv2-search__input'
        placeholder={
          narrow
            ? t('page.console.token.filter.placeholderShort', {
                defaultValue: '按名称搜索，或粘贴 Key',
              })
            : t('page.console.token.filter.placeholder', {
                defaultValue: '按名称搜索，或粘贴一把 Key',
              })
        }
        value={tokens.draftFilters.keyword}
        onChange={(event) => {
          const next = event.target.value;
          tokens.setDraftFilters((current) => ({
            ...current,
            keyword: next,
            token: '',
          }));
          runSearch(next);
        }}
      />
      {tokens.draftFilters.keyword ? (
        <button
          aria-label={t('page.console.tables.reset')}
          className='tokv2-search__clear'
          onClick={() => {
            runSearch.cancel();
            tokens.resetFilters();
          }}
          type='button'
        >
          <X aria-hidden='true' size={14} />
        </button>
      ) : null}
    </label>
  );

  const selectionBar = (
    /* Batch work is rare, so its controls only exist while rows are
       ticked — no permanently greyed-out menu in the header. */
    <div className='tokv2-toolbar tok-selection'>
      <Checkbox
        checked
        aria-label={t('page.console.token.action.clearSelection', {
          defaultValue: '取消选择',
        })}
        onCheckedChange={() => tokens.setSelectedIds([])}
      />
      <b className='tok-selection__count'>
        {t('page.console.token.selection.count', {
          count: selectedCount,
          defaultValue: '已选 {{count}} 把',
        })}
      </b>
      <Button
        size='sm'
        variant='secondary'
        onClick={() => void tokens.copySelected()}
      >
        <Copy size={14} />
        {t('page.console.token.selection.copyNames', {
          defaultValue: '复制名称',
        })}
      </Button>
      <Button
        size='sm'
        variant='secondary'
        loading={tokens.batchDisableMutation.isPending}
        onClick={() => tokens.batchDisableMutation.mutate()}
      >
        <Power size={14} />
        {t('page.console.tables.disable')}
      </Button>
      <Button size='sm' variant='soft-danger' onClick={deleteSelected}>
        <Trash2 size={14} />
        {t('page.console.tables.delete')}
      </Button>
      <button
        type='button'
        className='tokv2-editlink tok-selection__clear'
        onClick={() => tokens.setSelectedIds([])}
      >
        {t('page.console.token.action.clearSelection', {
          defaultValue: '取消选择',
        })}
      </button>
    </div>
  );

  const countLine = (
    <div className='tok-count'>
      {t('page.console.token.count', {
        count: tokens.total,
        defaultValue: '{{count}} 把 Key',
      })}
    </div>
  );
  const paged = tokens.total > tokens.pageSize;

  const filteredEmpty = (
    <EmptyState
      title={t('legacy.i18n.no_results_found.3f5746269e')}
      description={t('page.console.token.emptyDescription')}
    />
  );

  const phoneList = (
    <div className='tok-cards'>
      {visibleTokens.length
        ? visibleTokens.map((record) => {
            const scope = scopeLabel(record, vendorNames, t);
            const view = quotaView(record, t);
            const expired = tokenStatusCode(record) === 3;
            return (
              <article
                className={cn('tok-card', isOffKey(record) && 'is-off')}
                key={String(record.id)}
              >
                <div className='tok-card__head'>
                  <div className='tok-card__id'>
                    <strong className='tok-keyname__text'>{record.name}</strong>
                    {keyCell(record)}
                  </div>
                  {expired ? (
                    <span className='tok-pill'>
                      {t('page.console.token.expiry.expired', {
                        defaultValue: '已过期',
                      })}
                    </span>
                  ) : tokenStatusCode(record) === 2 ? (
                    <span className='tok-pill'>
                      {t('page.console.token.status.disabledShort', {
                        defaultValue: '已停用',
                      })}
                    </span>
                  ) : view.pill ? (
                    <span
                      className='tok-pill'
                      data-reached={view.reached ? 'true' : undefined}
                    >
                      {view.pill}
                    </span>
                  ) : null}
                  {rowMenu(record)}
                </div>
                <div className='tok-card__row'>
                  <span title={scope.title}>{scope.label}</span>
                  <ExpiryText record={record} t={t} />
                </div>
                <div className='tok-card__row'>
                  <QuotaCell pill={false} record={record} t={t} />
                  <LastUsedText compact record={record} t={t} />
                </div>
              </article>
            );
          })
        : hasFilters && !tokens.isLoading
          ? filteredEmpty
          : null}
    </div>
  );

  return (
    <ControlAppearanceContext.Provider value='review'>
      <ConsoleTableFrame
        showRefresh={false}
        compact
        className={cn(
          'token-page-table console-review',
          firstKey && 'is-first-key',
        )}
        t={t}
        title={t('page.console.token.title')}
        isFetching={tokens.isFetching}
        onRefresh={tokens.refresh}
        actions={
          firstKey ? (
            <Button
              variant='secondary'
              render={
                <a
                  aria-label={t('page.console.token.address.docs', {
                    defaultValue: '接入文档 ↗',
                  })}
                  href={docsHref}
                  rel='noreferrer'
                  target='_blank'
                />
              }
            >
              {t('page.console.token.address.docs', {
                defaultValue: '接入文档 ↗',
              })}
            </Button>
          ) : (
            createButton
          )
        }
        summary={
          <>
            <AccessAddressStrip
              docsHref={firstKey ? undefined : docsHref}
              t={t}
            />
            {(!project.enabled || project.isOwner) && <TextCapacityStrip />}
            {capped ? (
              <div className='tok-cap-notice' role='status'>
                <span className='tok-cap-notice__tag'>402</span>
                <span>
                  {t('page.console.token.capNotice', {
                    defaultValue:
                      '{{name}} 已达到额度上限，后续请求返回 402 且不重试，其余密钥不受影响',
                    name: capped.name,
                  })}
                </span>
                <button
                  data-owns-chrome
                  className='tok-cap-notice__edit'
                  onClick={() => editKey(capped)}
                  type='button'
                >
                  {t('page.console.token.capAdjust', {
                    defaultValue: '调整上限 →',
                  })}
                </button>
              </div>
            ) : null}
          </>
        }
        toolbar={firstKey ? null : selectedCount ? selectionBar : searchBox}
        pagination={
          paged && !firstKey
            ? {
                page: tokens.page,
                pageSize: tokens.pageSize,
                total: tokens.total,
                onPageChange: tokens.setPage,
                onPageSizeChange: tokens.setPageSize,
              }
            : undefined
        }
      >
        {tokens.listError ? (
          <ErrorState
            action={
              <Button onClick={tokens.retryList} size='sm' variant='secondary'>
                {t('common.retry', { defaultValue: '重试' })}
              </Button>
            }
            error={tokens.listError}
          />
        ) : firstKey ? (
          <EmptyState
            className='tok-first'
            title={t('page.console.token.empty.title', {
              defaultValue: '还没有 API Key',
            })}
            action={
              <Button variant='primary' onClick={openCreate}>
                {t('page.console.token.empty.create', {
                  defaultValue: '+ 创建第一把 Key',
                })}
              </Button>
            }
          />
        ) : narrow ? (
          phoneList
        ) : (
          <>
            <DataTableShell
              data={visibleTokens}
              columns={columns}
              loading={tokens.isLoading}
              rowKey='id'
              rowClassName={(record) =>
                cn(
                  isUndoPending(record) && 'is-undo-pending',
                  isOffKey(record) && 'is-off',
                ) || undefined
              }
              empty={filteredEmpty}
            />
            {paged || !visibleTokens.length ? null : countLine}
          </>
        )}
      </ConsoleTableFrame>
      <TokenFormDrawer
        editingToken={editingToken}
        open={formOpen}
        onOpenChange={setFormOpen}
        tokens={tokens}
        onSecretsCreated={handleCreated}
        onDelete={deleteNow}
      />
      <KeyAudienceModal
        onOpenChange={setAudienceOpen}
        onSelf={() => setFormOpen(true)}
        open={audienceOpen}
      />
      <ConnectModal
        onEditKey={(record) => {
          setEditingToken(record);
          setFormOpen(true);
        }}
        open={connectOpen}
        onOpenChange={(open) => {
          setConnectOpen(open);
          if (!open) setConnectTarget(null);
        }}
        record={connectTarget?.record ?? null}
        initialSecret={connectTarget?.secret}
        initialTool={connectTarget?.tool}
        tokens={tokens}
      />
      <Modal
        open={rotateTarget !== null}
        onOpenChange={(open) => {
          if (!open) setRotateTarget(null);
        }}
        busy={rotating}
        title={t('page.console.token.rotate.title', {
          defaultValue: '重新生成 {{name}}？',
          name: String(rotateTarget?.name || ''),
        })}
        body={
          <p>
            {t('page.console.token.rotate.body', {
              defaultValue:
                '旧值立即失效，用它的应用需要换成新值。额度、模型范围和其他设置保持不变。',
            })}
          </p>
        }
        footer={
          <>
            <Button
              variant='secondary'
              disabled={rotating}
              onClick={() => setRotateTarget(null)}
            >
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button variant='primary' loading={rotating} onClick={rotate}>
              {t('page.console.token.action.regenerate', {
                defaultValue: '重新生成',
              })}
            </Button>
          </>
        }
      />
      <Modal
        open={usageTarget !== null}
        onOpenChange={(next) => {
          if (!next) setUsageTarget(null);
        }}
        className='tok-usage-modal'
        title={t('page.console.token.usage.title', {
          defaultValue: '{{name}} 的用量',
          name: String(usageTarget?.name || ''),
        })}
        body={usageTarget ? <TokenUsagePanel record={usageTarget} /> : null}
      />
      <FluentPrefillModal
        open={fluentOpen}
        onOpenChange={setFluentOpen}
        prefillKey={fluentKey}
        tokens={tokens}
      />
    </ControlAppearanceContext.Provider>
  );
};

export default Token;
