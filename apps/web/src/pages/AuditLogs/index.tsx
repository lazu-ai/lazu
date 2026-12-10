import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { Copy, RefreshCw } from 'lucide-react';
import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router-dom';
import { useDebouncedCallback } from 'use-debounce';
import {
  auditActionSummary,
  auditStatusMeta,
  auditTargetDestination,
  auditTargetTypeLabel,
  buildTargetTypeOptions,
  formatActorOptionLabel,
  formatAuditActor,
  formatAuditFullTime,
  formatAuditShortTime,
} from './audit-format';
import {
  exportAuditLogsCSV,
  fetchAuditLogs,
  parseAuditCategory,
  parseAuditRange,
  type AuditCategory,
  type AuditDiffField,
  type AuditLogItem,
  type AuditRangePreset,
  type AuditStatus,
} from './auditApi';
import { Button } from '../../components/ui/button';
import ConsolePage from '../../components/ui/console-page';
import { ErrorState } from '../../components/ui/error-state';
import { Input } from '../../components/ui/input';
import { Pagination } from '../../components/ui/pagination';
import { PendingValue } from '../../components/ui/pending';
import { Select, SelectItem } from '../../components/ui/select';
import { notify } from '../../components/ui/toast';
import { copy, showError } from '../../helpers/utils';
import { canonicalLane } from '../../lib/lane';
import { queryKeys } from '../../lib/query-keys';
import './audit-logs.css';

const auditValue = (field: string, value: string) =>
  /(?:^|\.)(group|lane|lanes|channel_group)$/.test(field) &&
  /^(direct|cheap|eco)$/.test(value)
    ? canonicalLane(value)
    : value;

const ALL_VALUE = '__all';
const DEFAULT_PAGE_SIZE = 20;
const PAGE_SIZE_OPTIONS = [10, 20, 50, 100];

const RANGE_PRESETS: readonly AuditRangePreset[] = ['24h', '7d', '30d', '90d'];

const STATUS_VALUES: readonly AuditStatus[] = [
  'ok',
  'warning',
  'sensitive',
  'blocked',
];

function diffAfterTone(diff: AuditDiffField, status: AuditStatus): string {
  if (diff.masked) return 'audit-mono audit-diff-mask';
  if (status === 'blocked') return 'audit-mono audit-tone--danger';
  if (status === 'warning') return 'audit-mono audit-tone--warn';
  return 'audit-mono audit-diff-new';
}

function AuditExpandedWell({
  item,
  onCopyId,
}: {
  item: AuditLogItem;
  onCopyId: (auditId: string) => void;
}) {
  const { t } = useTranslation();
  const actor = formatAuditActor(item, t);
  const destination = auditTargetDestination(item, t);

  return (
    <div className='audit-well'>
      <div className='audit-well__col'>
        <div className='audit-well__head'>
          <span className='audit-well__title'>
            {t('page.console.audit.well.diffTitle')}
          </span>
          <span className='audit-well__id'>{item.audit_id}</span>
        </div>
        <div className='audit-diff-wrap'>
          <table className='audit-diff-table'>
            <thead>
              <tr>
                <th className='audit-diff-col-field'>
                  {t('page.console.audit.well.field')}
                </th>
                <th className='audit-diff-col-val'>
                  {t('page.console.audit.well.before')}
                </th>
                <th className='audit-diff-col-val'>
                  {t('page.console.audit.well.after')}
                </th>
              </tr>
            </thead>
            <tbody>
              {item.diffs.length > 0 ? (
                item.diffs.map((diff) => (
                  <tr key={`${item.audit_id}-${diff.field}`}>
                    <td className='audit-mono'>{diff.field}</td>
                    <td>
                      <span
                        className={
                          diff.before === '—' || !diff.before
                            ? 'audit-mono audit-tone--muted'
                            : 'audit-mono audit-diff-old'
                        }
                      >
                        {auditValue(diff.field, diff.before || '—')}
                      </span>
                    </td>
                    <td>
                      <span className={diffAfterTone(diff, item.status)}>
                        {auditValue(diff.field, diff.after || '—')}
                      </span>
                    </td>
                  </tr>
                ))
              ) : (
                <tr>
                  <td colSpan={3} className='audit-diff-empty'>
                    {t('page.console.audit.well.noDiff')}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>

      <div className='audit-well__col'>
        <div className='audit-well__head'>
          <span className='audit-well__title'>
            {t('page.console.audit.well.factsTitle')}
          </span>
          {destination ? (
            <Link className='audit-link-u' to={destination.to}>
              {t('page.console.audit.well.goToTarget', {
                target: destination.label,
              })}{' '}
              →
            </Link>
          ) : null}
        </div>
        <div className='audit-facts'>
          <div>
            <div className='audit-fact-k'>
              {t('page.console.audit.well.actor')}
            </div>
            <div className='audit-fact-v'>
              {actor.name} · {actor.role}
            </div>
          </div>
          <div>
            <div className='audit-fact-k'>
              {t('page.console.audit.well.route')}
            </div>
            <div className='audit-fact-v audit-mono'>{item.route || '—'}</div>
          </div>
          <div>
            <div className='audit-fact-k'>
              {t('page.console.audit.well.targetId')}
            </div>
            <div className='audit-fact-v audit-mono'>
              {item.target_id || '—'}
            </div>
          </div>
          <div>
            <div className='audit-fact-k'>
              {t('page.console.audit.well.auditId')}
            </div>
            <div className='audit-fact-v audit-mono audit-fact-id'>
              <span>{item.audit_id}</span>
              <button
                type='button'
                data-owns-chrome
                className='audit-copy-btn'
                aria-label={t('page.console.audit.well.copyAuditId')}
                onClick={(event) => {
                  event.stopPropagation();
                  onCopyId(item.audit_id);
                }}
              >
                <Copy size={12} aria-hidden='true' />
              </button>
            </div>
          </div>
          <div className='audit-fact-span'>
            <div className='audit-fact-k'>
              {t('page.console.audit.well.userAgent')}
            </div>
            <div className='audit-fact-v audit-fact-v--ua audit-mono'>
              {item.user_agent || '—'}
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function AuditLogsPage() {
  const { t } = useTranslation();
  const [searchParams, setSearchParams] = useSearchParams();
  const [openAuditId, setOpenAuditId] = useState<string>('');
  const [exporting, setExporting] = useState(false);

  const range = parseAuditRange(searchParams.get('range'));
  const category = parseAuditCategory(searchParams.get('category'));
  const targetType = searchParams.get('target_type') || '';
  const actor = searchParams.get('actor') || '';
  const status = searchParams.get('status') || '';
  const q = searchParams.get('q') || '';
  const page = Math.max(1, Number(searchParams.get('p')) || 1);
  const pageSize = PAGE_SIZE_OPTIONS.includes(
    Number(searchParams.get('page_size')),
  )
    ? Number(searchParams.get('page_size'))
    : DEFAULT_PAGE_SIZE;

  const [searchDraft, setSearchDraft] = useState(q);
  useEffect(() => {
    setSearchDraft(q);
  }, [q]);

  const patchParams = useCallback(
    (updates: Record<string, string | null>, resetPage = true) => {
      const next = new URLSearchParams(searchParams);
      for (const [key, value] of Object.entries(updates)) {
        if (!value) next.delete(key);
        else next.set(key, value);
      }
      if (resetPage) next.delete('p');
      setSearchParams(next, { replace: true });
    },
    [searchParams, setSearchParams],
  );

  const commitSearch = useDebouncedCallback((value: string) => {
    const trimmed = value.trim();
    if (trimmed !== q) {
      patchParams({ q: trimmed || null });
    }
  }, 300);

  const queryParams = useMemo(
    () => ({
      actor,
      category,
      page,
      pageSize,
      q,
      range,
      status,
      targetType,
    }),
    [actor, category, page, pageSize, q, range, status, targetType],
  );

  const auditQuery = useQuery({
    placeholderData: keepPreviousData,
    queryFn: () => fetchAuditLogs(queryParams),
    queryKey: queryKeys.console.table('admin-audit-logs', queryParams),
  });

  const data = auditQuery.data;
  const items = useMemo(() => data?.items ?? [], [data?.items]);
  const total = data?.total ?? 0;
  const counts = data?.counts ?? { admin: 0, all: 0, security: 0, system: 0 };
  const facets = data?.facets ?? { actors: [], target_types: [] };

  const targetOptions = useMemo(
    () => buildTargetTypeOptions(facets.target_types, t),
    [facets.target_types, t],
  );

  const actorOptions = useMemo(() => {
    const set = new Set<string>(facets.actors);
    if (actor) set.add(actor);
    return [...set].map((value) => ({
      label: formatActorOptionLabel(value, t),
      value,
    }));
  }, [actor, facets.actors, t]);

  const categoryOptions = useMemo(
    () => [
      {
        count: counts.all,
        label: t('page.console.audit.category.allLong'),
        shortLabel: t('page.console.audit.filter.all'),
        value: 'all' as AuditCategory,
      },
      {
        count: counts.admin,
        label: t('page.console.audit.category.admin'),
        shortLabel: t('page.console.audit.category.admin'),
        value: 'admin' as AuditCategory,
      },
      {
        count: counts.system,
        label: t('page.console.audit.category.system'),
        shortLabel: t('page.console.audit.category.system'),
        value: 'system' as AuditCategory,
      },
      {
        count: counts.security,
        label: t('page.console.audit.category.security'),
        shortLabel: t('page.console.audit.category.security'),
        value: 'security' as AuditCategory,
      },
    ],
    [counts.admin, counts.all, counts.security, counts.system, t],
  );

  const activeCategory =
    categoryOptions.find((option) => option.value === category) ??
    categoryOptions[0];

  const activeTargetLabel = targetType
    ? auditTargetTypeLabel(targetType, t)
    : t('page.console.audit.filter.all');

  const activeActorLabel = actor
    ? formatActorOptionLabel(actor, t)
    : t('page.console.audit.filter.all');

  const activeStatusLabel = status
    ? auditStatusMeta(status as AuditStatus, t).label
    : t('page.console.audit.filter.all');

  const hasActiveFilters = Boolean(
    q || category !== 'all' || targetType || actor || status,
  );

  const clearFilters = () => {
    setSearchDraft('');
    patchParams({
      actor: null,
      category: null,
      q: null,
      status: null,
      target_type: null,
    });
  };

  const widerRange: AuditRangePreset | null =
    range === '24h'
      ? '7d'
      : range === '7d'
        ? '30d'
        : range === '30d'
          ? '90d'
          : null;

  const handleCopyId = (auditId: string) => {
    void copy(auditId).then((ok) => {
      if (ok) {
        notify.success(t('page.console.audit.well.copied'));
      }
    });
  };

  const handleExport = async () => {
    if (exporting) return;
    setExporting(true);
    try {
      const limit = await exportAuditLogsCSV(queryParams);
      if (limit !== null) {
        notify.warning(t('page.console.audit.exportLimited', { count: limit }));
      }
    } catch (error) {
      showError(error, t('page.console.audit.exportFailed'));
    } finally {
      setExporting(false);
    }
  };

  const toggleRow = (auditId: string) => {
    setOpenAuditId((prev) => (prev === auditId ? '' : auditId));
  };

  const rangeStart = total > 0 ? (page - 1) * pageSize + 1 : 0;
  const rangeEnd = Math.min(page * pageSize, total);

  const footerSummary = auditQuery.isLoading ? (
    <PendingValue chars={24} />
  ) : total > 0 ? (
    t('page.console.audit.footer.summary', {
      end: rangeEnd.toLocaleString('en-US'),
      start: rangeStart.toLocaleString('en-US'),
      total: total.toLocaleString('en-US'),
    })
  ) : (
    t('page.console.audit.footer.empty')
  );

  const emptyBlock = auditQuery.isError ? (
    <div className='audit-state'>
      <ErrorState
        error={auditQuery.error}
        action={
          <Button
            size='sm'
            variant='secondary'
            onClick={() => void auditQuery.refetch()}
          >
            {t('common.retry', { defaultValue: '重试' })}
          </Button>
        }
      />
    </div>
  ) : (
    <div className='audit-state'>
      <p className='audit-state__title'>
        {hasActiveFilters
          ? t('page.console.audit.empty.filteredTitle')
          : t('page.console.audit.empty.title', {
              range: t(`page.console.audit.range.${range}`),
            })}
      </p>
      <p className='audit-state__sub'>
        {t('page.console.audit.empty.subtitle')}
      </p>
      {hasActiveFilters || widerRange ? (
        <div className='audit-state__actions'>
          {hasActiveFilters ? (
            <Button size='sm' variant='secondary' onClick={clearFilters}>
              {t('page.console.audit.empty.clearFilters')}
            </Button>
          ) : null}
          {widerRange ? (
            <Button
              size='sm'
              variant='ghost'
              onClick={() => patchParams({ range: widerRange })}
            >
              {t('page.console.audit.empty.widenRange', {
                range: t(`page.console.audit.range.${widerRange}`),
              })}
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  );

  return (
    <ConsolePage
      appearance='review'
      className='audit-page'
      title={t('nav.auditLogs', { defaultValue: '审计日志' })}
      actions={
        <div className='audit-head-actions'>
          <Button
            aria-label={t('page.console.audit.action.refresh')}
            className='audit-refresh-btn'
            size='sm'
            type='button'
            variant='ghost'
            onClick={() => void auditQuery.refetch()}
          >
            <RefreshCw
              size={15}
              aria-hidden='true'
              className={
                auditQuery.isFetching ? 'audit-refresh-spin' : undefined
              }
            />
          </Button>
          <Button
            className='audit-export-btn'
            disabled={exporting}
            size='sm'
            type='button'
            variant='secondary'
            onClick={() => void handleExport()}
          >
            {exporting
              ? t('page.console.audit.action.exporting')
              : t('page.console.audit.action.exportCsv')}
          </Button>
          <div
            className='audit-range-seg'
            role='group'
            aria-label={t('page.console.audit.range.label')}
          >
            {RANGE_PRESETS.map((preset) => (
              <button
                key={preset}
                type='button'
                data-owns-chrome
                className='audit-range-seg__btn'
                data-active={range === preset ? 'true' : undefined}
                aria-pressed={range === preset}
                onClick={() => patchParams({ range: preset })}
              >
                {t(`page.console.audit.range.${preset}`)}
              </button>
            ))}
          </div>
        </div>
      }
    >
      <div className='audit-toolbar'>
        <div className='audit-toolbar__left'>
          <div className='audit-search-wrap'>
            <Input
              aria-label={t('page.console.audit.filter.searchLabel')}
              className='audit-search'
              placeholder={t('page.console.audit.filter.searchPlaceholder')}
              value={searchDraft}
              onChange={(event) => {
                const value = event.target.value;
                setSearchDraft(value);
                commitSearch(value);
              }}
              onKeyDown={(event) => {
                if (event.key === 'Enter') {
                  commitSearch.flush();
                }
              }}
            />
          </div>

          <Select
            aria-label={t('page.console.audit.filter.categoryAria')}
            className='audit-dd-trigger'
            contentClassName='audit-dd-menu'
            value={category}
            onValueChange={(value) =>
              patchParams({ category: value === 'all' ? null : value })
            }
            triggerContent={
              <span className='audit-dd-trigger__copy'>
                <span className='audit-dd-trigger__prefix'>
                  {t('page.console.audit.filter.categoryPrefix')}
                </span>
                <span>{activeCategory.shortLabel}</span>
              </span>
            }
          >
            {categoryOptions.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                <span className='audit-dd-item-row'>
                  <span>{option.label}</span>
                  <span className='audit-dd-item-count'>
                    {option.count.toLocaleString('en-US')}
                  </span>
                </span>
              </SelectItem>
            ))}
          </Select>

          <Select
            aria-label={t('page.console.audit.filter.targetAria')}
            className='audit-dd-trigger'
            contentClassName='audit-dd-menu audit-dd-menu--compact'
            value={targetType || ALL_VALUE}
            onValueChange={(value) =>
              patchParams({ target_type: value === ALL_VALUE ? null : value })
            }
            triggerContent={
              <span className='audit-dd-trigger__copy'>
                <span className='audit-dd-trigger__prefix'>
                  {t('page.console.audit.filter.targetPrefix')}
                </span>
                <span>{activeTargetLabel}</span>
              </span>
            }
          >
            <SelectItem value={ALL_VALUE}>
              {t('page.console.audit.filter.all')}
            </SelectItem>
            {targetOptions.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </Select>

          <Select
            aria-label={t('page.console.audit.filter.actorAria')}
            className='audit-dd-trigger'
            contentClassName='audit-dd-menu audit-dd-menu--compact'
            value={actor || ALL_VALUE}
            onValueChange={(value) =>
              patchParams({ actor: value === ALL_VALUE ? null : value })
            }
            triggerContent={
              <span className='audit-dd-trigger__copy'>
                <span className='audit-dd-trigger__prefix'>
                  {t('page.console.audit.filter.actorPrefix')}
                </span>
                <span>{activeActorLabel}</span>
              </span>
            }
          >
            <SelectItem value={ALL_VALUE}>
              {t('page.console.audit.filter.all')}
            </SelectItem>
            {actorOptions.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </Select>

          <Select
            aria-label={t('page.console.audit.filter.statusAria')}
            className='audit-dd-trigger'
            contentClassName='audit-dd-menu audit-dd-menu--compact'
            value={status || ALL_VALUE}
            onValueChange={(value) =>
              patchParams({ status: value === ALL_VALUE ? null : value })
            }
            triggerContent={
              <span className='audit-dd-trigger__copy'>
                <span className='audit-dd-trigger__prefix'>
                  {t('page.console.audit.filter.statusPrefix')}
                </span>
                <span>{activeStatusLabel}</span>
              </span>
            }
          >
            <SelectItem value={ALL_VALUE}>
              {t('page.console.audit.filter.all')}
            </SelectItem>
            {STATUS_VALUES.map((statusValue) => (
              <SelectItem key={statusValue} value={statusValue}>
                {auditStatusMeta(statusValue, t).label}
              </SelectItem>
            ))}
          </Select>

          {hasActiveFilters ? (
            <button
              type='button'
              data-owns-chrome
              className='audit-reset-btn'
              onClick={clearFilters}
            >
              {t('page.console.audit.filter.reset')}
            </button>
          ) : null}
        </div>

        <div className='audit-toolbar__right'>
          <span className='audit-retention-note'>
            {t('page.console.audit.retentionNote')}
          </span>
        </div>
      </div>

      {/* Desktop flat audit table card */}
      <div className='audit-card audit-desktop-card'>
        {auditQuery.isError || (!auditQuery.isLoading && items.length === 0) ? (
          emptyBlock
        ) : (
          <div className='audit-table-wrap'>
            <table className='audit-table'>
              <thead>
                <tr>
                  <th className='audit-col-time'>
                    {t('page.console.audit.col.time')}
                  </th>
                  <th className='audit-col-actor'>
                    {t('page.console.audit.col.actor')}
                  </th>
                  <th>{t('page.console.audit.col.action')}</th>
                  <th className='audit-col-target'>
                    {t('page.console.audit.col.target')}
                  </th>
                  <th className='audit-col-ip'>
                    {t('page.console.audit.col.sourceIp')}
                  </th>
                  <th className='audit-col-status'>
                    {t('page.console.audit.col.result')}
                  </th>
                </tr>
              </thead>
              <tbody>
                {auditQuery.isLoading
                  ? Array.from({ length: 6 }, (_, index) => (
                      <tr
                        key={`skeleton-${index}`}
                        className='audit-skeleton-row'
                      >
                        <td>
                          <PendingValue chars={14} />
                        </td>
                        <td>
                          <PendingValue chars={10} />
                        </td>
                        <td>
                          <PendingValue chars={26} />
                        </td>
                        <td>
                          <PendingValue chars={16} />
                        </td>
                        <td>
                          <PendingValue chars={12} />
                        </td>
                        <td>
                          <PendingValue chars={6} />
                        </td>
                      </tr>
                    ))
                  : items.map((item) => {
                      const open = openAuditId === item.audit_id;
                      const actorInfo = formatAuditActor(item, t);
                      const statusMeta = auditStatusMeta(item.status, t);
                      const targetLabel = auditTargetTypeLabel(
                        item.target_type,
                        t,
                      );
                      const summary = auditActionSummary(item, t);
                      return (
                        <React.Fragment key={item.audit_id}>
                          <tr
                            className='audit-row'
                            data-open={open ? 'true' : undefined}
                            onClick={() => toggleRow(item.audit_id)}
                          >
                            <td>
                              <button
                                type='button'
                                data-owns-chrome
                                className='audit-row-trigger'
                                aria-expanded={open}
                                title={formatAuditFullTime(item.created_at)}
                                onClick={(event) => {
                                  event.stopPropagation();
                                  toggleRow(item.audit_id);
                                }}
                              >
                                <span
                                  className='audit-caret'
                                  aria-hidden='true'
                                >
                                  {open ? '▾' : '▸'}
                                </span>
                                <span>
                                  {formatAuditShortTime(item.created_at)}
                                </span>
                              </button>
                            </td>
                            <td>
                              <div className='audit-actor'>
                                <span className='audit-actor__name'>
                                  {actorInfo.name}
                                </span>
                                <span className='audit-actor__role'>
                                  {actorInfo.role}
                                </span>
                              </div>
                            </td>
                            <td>
                              <div className='audit-action'>
                                <span className='audit-action__title'>
                                  {summary}
                                </span>
                                <span className='audit-action__slug'>
                                  {item.action}
                                </span>
                              </div>
                            </td>
                            <td>
                              <div className='audit-target'>
                                <span className='audit-badge'>
                                  {targetLabel}
                                </span>
                                <span
                                  className='audit-target__name'
                                  title={item.target_name || item.target_id}
                                >
                                  {item.target_name || item.target_id || '—'}
                                </span>
                              </div>
                            </td>
                            <td>
                              <span
                                className='audit-ip'
                                title={item.source_ip || undefined}
                              >
                                {item.source_ip || '—'}
                              </span>
                            </td>
                            <td>
                              <span className='audit-badge'>
                                <span
                                  className={`audit-dot audit-dot--${statusMeta.dotTone}`}
                                  aria-hidden='true'
                                />
                                <span
                                  className={`audit-tone--${statusMeta.textTone}`}
                                >
                                  {statusMeta.label}
                                </span>
                              </span>
                            </td>
                          </tr>
                          {open ? (
                            <tr className='audit-well-row'>
                              <td colSpan={6}>
                                <AuditExpandedWell
                                  item={item}
                                  onCopyId={handleCopyId}
                                />
                              </td>
                            </tr>
                          ) : null}
                        </React.Fragment>
                      );
                    })}
              </tbody>
            </table>
          </div>
        )}

        <div className='audit-foot'>
          <span className='audit-foot__summary'>{footerSummary}</span>
          {total > 0 ? (
            <Pagination
              currentPage={page}
              pageSize={pageSize}
              pageSizeOpts={PAGE_SIZE_OPTIONS}
              pending={auditQuery.isLoading}
              showSizeChanger
              showTotal={false}
              sizeChangerLast
              total={total}
              onPageChange={(nextPage) =>
                patchParams(
                  { p: nextPage > 1 ? String(nextPage) : null },
                  false,
                )
              }
              onPageSizeChange={(nextSize) =>
                patchParams({
                  page_size:
                    nextSize === DEFAULT_PAGE_SIZE ? null : String(nextSize),
                })
              }
            />
          ) : null}
        </div>
      </div>

      {/* Phone stacked audit cards (< 768px) */}
      <div className='audit-mobile-list'>
        {auditQuery.isError || (!auditQuery.isLoading && items.length === 0) ? (
          <div className='audit-card'>{emptyBlock}</div>
        ) : auditQuery.isLoading ? (
          <div className='audit-card audit-state'>
            <PendingValue chars={24} />
          </div>
        ) : (
          items.map((item) => {
            const open = openAuditId === item.audit_id;
            const actorInfo = formatAuditActor(item, t);
            const statusMeta = auditStatusMeta(item.status, t);
            const targetLabel = auditTargetTypeLabel(item.target_type, t);
            const summary = auditActionSummary(item, t);
            return (
              <div className='audit-pcard' key={`mobile-${item.audit_id}`}>
                <button
                  type='button'
                  data-owns-chrome
                  className='audit-pcard__head'
                  aria-expanded={open}
                  onClick={() => toggleRow(item.audit_id)}
                >
                  <span className='audit-pcard__top'>
                    <span className='audit-pcard__time'>
                      {open ? '▾ ' : '▸ '}
                      {formatAuditShortTime(item.created_at)}
                    </span>
                    <span className='audit-badge'>
                      <span
                        className={`audit-dot audit-dot--${statusMeta.dotTone}`}
                        aria-hidden='true'
                      />
                      <span className={`audit-tone--${statusMeta.textTone}`}>
                        {statusMeta.label}
                      </span>
                    </span>
                  </span>
                  <span className='audit-action__title'>{summary}</span>
                  <span className='audit-action__slug'>{item.action}</span>
                  <span className='audit-pcard__meta'>
                    <span>{actorInfo.name}</span>
                    <span>·</span>
                    <span className='audit-badge'>{targetLabel}</span>
                    <span className='audit-mono'>
                      {item.target_name || item.target_id || '—'}
                    </span>
                  </span>
                </button>
                {open ? (
                  <div className='audit-pcard__well'>
                    <AuditExpandedWell item={item} onCopyId={handleCopyId} />
                  </div>
                ) : null}
              </div>
            );
          })
        )}
        {total > 0 ? (
          <div className='audit-foot audit-mobile-foot'>
            <span className='audit-foot__summary'>{footerSummary}</span>
            <Pagination
              currentPage={page}
              pageSize={pageSize}
              pending={auditQuery.isLoading}
              showTotal={false}
              total={total}
              onPageChange={(nextPage) =>
                patchParams(
                  { p: nextPage > 1 ? String(nextPage) : null },
                  false,
                )
              }
            />
          </div>
        ) : null}
      </div>
    </ConsolePage>
  );
}
