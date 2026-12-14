import { useQueryClient } from '@tanstack/react-query';
import { Ellipsis, Plus, Search } from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import DispatchDialog from './DispatchDialog';
import { laneNamesOf } from './formatters';
import LanesDialog from './LanesDialog';
import MakerOrderDialog from './MakerOrderDialog';
import ModelInspector, {
  type InspectorTab,
  type SaveTierRequest,
} from './ModelInspector';
import ModelLedger, { modelNeedsWork } from './ModelLedger';
import ModelOpsNav from './ModelOpsNav';
import { buildModelViews, type ModelRecord, type ModelView } from './modelView';
import { findSellPriceRow, normalizeLaneSlug } from './sellPrices';
import SyncDialog, { timeOf } from './SyncDialog';
import ModelUpdates from './UpdatesPage';
import { pendingRows, useUpstreamCheck } from './upstreamCheck';
import { Button } from '../../components/ui/button';
import ConsolePage from '../../components/ui/console-page';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu';
import { Input } from '../../components/ui/input';
import { Pagination } from '../../components/ui/pagination';
import { notify } from '../../components/ui/toast';
import { deferUndoable, useUndoPending } from '../../components/ui/undo-toast';
import { API } from '../../helpers/api';
import { isRoot, showError } from '../../helpers/utils';
import { useModelInfoReviewsQuery } from '../../hooks/models/useModelInfoQuery';
import { useChannelLanesQuery } from '../../hooks/models/useModelOpsDimensions';
import {
  useModelOpsMutations,
  useModelOpsPoolsQuery,
  useModelOpsSellPricesQuery,
  useModelOpsSourcesQuery,
  useModelOpsSpendQuery,
  type ModelOpsLane,
} from '../../hooks/models/useModelOpsQuery';
import {
  useModelDetailQuery,
  useModelsQuery,
} from '../../hooks/models/useModelsQuery';
import { unwrap } from '../../lib/api-error';
import type { ApiRecord } from './apiRecord';
import type ModelMetaForm from './ModelMetaForm';
import type { ComponentProps } from 'react';
import './model-ops.css';
import './ledger.css';
import './source-pages.css';

const ns = 'page.console.modelOps';
const WINDOW_HOURS = 48;

/**
 * 模型运营 · 模型 — the ledger of what we sell.
 *
 * A row opens one centred dialog with the model's price and sources (定价与
 * 来源) and its facts (资料). Each lane is priced as a percent of the official
 * price. 待处理 is a view of this page: what the daily models.dev sync left
 * for a person.
 */
export default function ModelOpsPage() {
  const [dispatch, setDispatch] = useState(false);
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const models = useModelsQuery(
    Boolean(searchParams.get('model')),
  ) as unknown as ApiRecord;
  const { t } = models;

  const [savingTier, setSavingTier] = useState(false);
  const [makersOpen, setMakersOpen] = useState(false);
  const [lanesOpen, setLanesOpen] = useState(false);
  const [syncOpen, setSyncOpen] = useState(false);
  const [needsWork, setNeedsWork] = useState(false);
  const upstreamCheck = useUpstreamCheck();
  const upstreamPending = pendingRows(upstreamCheck);
  const sourcesQuery = useModelOpsSourcesQuery('', WINDOW_HOURS, syncOpen);
  const reviewsQuery = useModelInfoReviewsQuery();
  const pendingView = searchParams.get('view') === 'pending';
  const pendingCount = reviewsQuery.data?.pending_count;
  const inspectorOpenedFromLedger = useRef(false);

  const canEditPrice = isRoot();
  const lanesQuery = useChannelLanesQuery();
  const lanes = useMemo(() => lanesQuery.data ?? [], [lanesQuery.data]);
  const laneSlugs = useMemo(
    () => lanes.filter((lane) => lane.enabled).map((lane) => lane.slug),
    [lanes],
  );
  const laneNames = useMemo(() => laneNamesOf(lanes), [lanes]);
  const laneRatios = useMemo(
    () =>
      Object.fromEntries(
        lanes.map((lane) => [lane.slug, Number(lane.price_ratio) || 100]),
      ),
    [lanes],
  );

  /* The open row lives in the URL so a link to one model is shareable and the
     browser's back button closes the inspector. */
  const selectedId = searchParams.get('model');
  // A shared inspector link may point at a row on another page (or outside the
  // current filter). Resolve that record directly instead of clearing the URL
  // merely because it is not in the ledger slice currently on screen.
  /* `model=new` is 新增模型: the dialog opens on 资料 with no row behind it.
     The dialog's page is in the URL too (`panel=info`). */
  const isNew = selectedId === 'new';
  const panelTab = ((): InspectorTab => {
    const raw = searchParams.get('panel');
    return raw === 'meta' || raw === 'info'
      ? 'info'
      : isNew
        ? 'info'
        : 'pricing';
  })();
  const selectedDetailQuery = useModelDetailQuery(
    isNew ? null : selectedId,
    Boolean(selectedId) && !isNew,
  );
  const setSelectedId = useCallback(
    (next: string | null, replace = false, tab?: InspectorTab) => {
      const params = new URLSearchParams(searchParams);
      if (next) params.set('model', next);
      else params.delete('model');
      // The models.dev prefill belongs to one registration only.
      if (next !== 'new') params.delete('prefill');
      if (!next || !tab || tab === 'pricing') params.delete('panel');
      else params.set('panel', tab);
      setSearchParams(params, {
        replace: replace || Boolean(searchParams.get('model')),
      });
    },
    [searchParams, setSearchParams],
  );
  const setPanelTab = useCallback(
    (tab: InspectorTab) => {
      const params = new URLSearchParams(searchParams);
      if (tab === 'pricing') params.delete('panel');
      else params.set('panel', tab);
      setSearchParams(params, { replace: true });
    },
    [searchParams, setSearchParams],
  );

  /* ?tab=sources / ?tab=adjustments are bookmarked from when this page had
     tabs; send them to the pages that replaced them. */
  const legacyTab = searchParams.get('tab');
  useEffect(() => {
    if (legacyTab === 'sources')
      navigate('/console/model-ops/sources', { replace: true });
    else if (legacyTab === 'adjustments') {
      navigate('/console/price-plans', { replace: true });
    }
  }, [legacyTab, navigate]);

  const modelNames = useMemo(() => {
    const names = new Set(
      ((models.models || []) as ModelRecord[])
        .map((record) => String(record.model_name || ''))
        .filter(Boolean),
    );
    const selectedName = String(selectedDetailQuery.data?.model_name || '');
    if (selectedName) names.add(selectedName);
    return [...names];
  }, [models.models, selectedDetailQuery.data]);

  const poolsQuery = useModelOpsPoolsQuery(modelNames);
  const spendQuery = useModelOpsSpendQuery(modelNames, 7);
  const sellPricesQuery = useModelOpsSellPricesQuery(canEditPrice);
  const ops = useModelOpsMutations(t);

  const views = useMemo(
    () =>
      buildModelViews({
        laneNames,
        lanes: laneSlugs,
        pools: poolsQuery.data || {},
        poolsLoading: poolsQuery.isLoading,
        records: (models.models || []) as ModelRecord[],
        sellPrices: sellPricesQuery.data || [],
        spend: {},
        t,
        vendorMap: models.vendorMap,
      }),
    [
      laneNames,
      laneSlugs,
      models.models,
      models.vendorMap,
      poolsQuery.data,
      poolsQuery.isLoading,
      sellPricesQuery.data,
      t,
    ],
  );

  const selectedIndex = views.findIndex(
    (view) => String(view.id) === selectedId,
  );
  const selectedDetail = useMemo(() => {
    if (!selectedDetailQuery.data) return null;
    return (
      buildModelViews({
        laneNames,
        lanes: laneSlugs,
        pools: poolsQuery.data || {},
        poolsLoading: poolsQuery.isLoading,
        records: [selectedDetailQuery.data as ModelRecord],
        sellPrices: sellPricesQuery.data || [],
        spend: {},
        t,
        vendorMap: models.vendorMap,
      })[0] || null
    );
  }, [
    laneNames,
    laneSlugs,
    models.vendorMap,
    poolsQuery.data,
    poolsQuery.isLoading,
    selectedDetailQuery.data,
    sellPricesQuery.data,
    t,
  ]);
  const newView = useMemo<ModelView>(
    () => ({
      blockReason: null,
      agent: undefined,
      description: '',
      stable: undefined,
      id: 'new',
      lanePools: {},
      lanePrices: {},
      listed: false,
      name: '',
      neitherPriced: true,
      offender: undefined,
      pool: [],
      record: { id: 'new' } as ModelRecord,
      spend: undefined,
      vendorName: '',
    }),
    [],
  );
  const selected = isNew
    ? newView
    : selectedIndex >= 0
      ? views[selectedIndex]
      : selectedDetail;

  /* Only clear a stale link after the detail endpoint has confirmed it no
     longer resolves. Selections outside the current page stay inspectable. */
  useEffect(() => {
    if (
      selectedId &&
      !models.isLoading &&
      selectedIndex < 0 &&
      selectedDetailQuery.isError
    ) {
      setSelectedId(null, true);
    }
  }, [
    models.isLoading,
    selectedDetailQuery.isError,
    selectedId,
    selectedIndex,
    setSelectedId,
  ]);

  const closeInspector = useCallback(() => {
    if (inspectorOpenedFromLedger.current) {
      navigate(-1);
      return;
    }
    setSelectedId(null, true);
  }, [navigate, setSelectedId]);

  /* 删除 runs at once and offers a 10-second undo instead of a dialog;
     the row reads 删除中 until the request actually goes out. */
  const undoPending = useUndoPending();
  // The undo toast reports a failure itself, with 重试.
  const quiet = { skipErrorHandler: true } as const;
  const isUndoPending = (view: ModelView) =>
    undoPending.has(`model:${String(view.id)}`);
  const deleteNow = (view: ModelView) => {
    const name = view.name;
    const path = `/api/models/${view.id}`;
    deferUndoable({
      keys: [`model:${String(view.id)}`],
      message: t('undo.model.deleted', {
        defaultValue: '已删除 {{name}}',
        name,
      }),
      restored: t('undo.model.restored', {
        defaultValue: '已恢复 {{name}}',
        name,
      }),
      failed: t('undo.model.failed', {
        defaultValue: '没删成，{{name}} 已放回',
        name,
      }),
      commit: async () => unwrap(await API.delete(path, quiet)),
      keepalive: { method: 'DELETE', path },
      onCommitted: models.refresh,
    });
    if (String(view.id) === selectedId) closeInspector();
    models.setSelectedModels((current: ModelRecord[]) =>
      current.filter((item) => String(item.id) !== String(view.id)),
    );
  };
  const pricingOwners = useMemo(() => {
    const result = new Map<string, string>();
    const records = [...((models.models || []) as ModelRecord[])];
    const selectedRecord = selectedDetailQuery.data as ModelRecord | undefined;
    if (
      selectedRecord &&
      !records.some((record) => record.id === selectedRecord.id)
    ) {
      records.push(selectedRecord);
    }
    for (const record of records) {
      const modelName = String(record.model_name || '');
      for (const rawLane of (record.lanes || []) as Array<ApiRecord>) {
        const lane = normalizeLaneSlug(String(rawLane.channel_group ?? ''));
        const owner = String(rawLane.model_name || '');
        if (modelName && owner) result.set(`${modelName}:${lane}`, owner);
      }
    }
    return result;
  }, [models.models, selectedDetailQuery.data]);

  const currentRow = (modelName: string) => (lane: string) =>
    findSellPriceRow(
      sellPricesQuery.data || [],
      modelName,
      lane as ModelOpsLane,
      pricingOwners.get(`${modelName}:${lane}`),
    );

  const handleSaveTiers = async (modelName: string, tiers: SaveTierRequest) => {
    setSavingTier(true);
    try {
      unwrap(
        await API.put('/api/model_ops/models/tier_config', {
          model: modelName,
          tiers: tiers.map((tier) => ({
            lane: tier.lane,
            price: canEditPrice ? tier.price : undefined,
            weights: tier.weights,
          })),
        }),
      );
      queryClient.invalidateQueries({ queryKey: ['console'] });
      notify.success(t(`${ns}.models.saved`, { defaultValue: '已保存' }));
    } catch (error) {
      showError(error);
      throw error;
    } finally {
      setSavingTier(false);
    }
  };

  const setPendingView = (on: boolean) => {
    const params = new URLSearchParams(searchParams);
    if (on) params.set('view', 'pending');
    else params.delete('view');
    setSearchParams(params);
  };

  const issueViews = useMemo(
    () =>
      views.filter((view) =>
        modelNeedsWork(view, spendQuery.data?.[view.name], t),
      ),
    [spendQuery.data, t, views],
  );
  const searching = Boolean(String(models.draftFilters.keyword || '').trim());
  const catalogNames = useMemo(
    () => new Set(modelNames.filter(Boolean)),
    [modelNames],
  );
  const lastCheck = upstreamCheck ? timeOf(upstreamCheck.at) : '';

  return (
    <ConsolePage
      appearance='review'
      className='model-ops-page--compact sp-page'
      title={t(`${ns}.title`, { defaultValue: '模型与供应' })}
      tabs={<ModelOpsNav t={t} />}
      actions={
        <>
          <DropdownMenu>
            <DropdownMenuTrigger>
              <Button
                aria-label={t(`${ns}.supply.more`, { defaultValue: '更多' })}
                size='sm'
                variant='secondary'
              >
                <Ellipsis aria-hidden='true' size={14} />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align='end'>
              <DropdownMenuItem onSelect={() => setLanesOpen(true)}>
                {t(`${ns}.lanes.title`, { defaultValue: '线路' })}
              </DropdownMenuItem>
              {canEditPrice && (
                <DropdownMenuItem onSelect={() => setDispatch(true)}>
                  {t('page.console.modelOps.dispatch.title')}
                </DropdownMenuItem>
              )}
              <DropdownMenuItem onSelect={() => setMakersOpen(true)}>
                {t(`${ns}.makers.open`, { defaultValue: '厂商顺序' })}
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => setSelectedId('new', false, 'info')}
              >
                {t(`${ns}.action.addModel`, { defaultValue: '新增模型' })}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
          <Button
            size='sm'
            variant='primary'
            onClick={() => navigate('/console/model-ops/sources/new')}
          >
            <Plus size={14} />
            {t(`${ns}.supply.create`, { defaultValue: '新建渠道' })}
          </Button>
        </>
      }
    >
      <div className='mo-sync'>
        {upstreamCheck && upstreamPending.total ? (
          <>
            <span className='sp-ink sp-strong'>
              {t(`${ns}.supply.sync.changed`, {
                defaultValue: '上游模型有变化',
              })}
            </span>
            <span>
              {t(`${ns}.supply.sync.added`, { defaultValue: '新出现' })}{' '}
              <b className='sp-mono'>{upstreamPending.added.length}</b>
            </span>
            <span>
              {t(`${ns}.supply.sync.gone`, { defaultValue: '不再提供' })}{' '}
              <b className='sp-mono is-bad'>{upstreamPending.gone.length}</b>
            </span>
            {upstreamCheck.failed.length ? (
              <span>
                {t(`${ns}.supply.sync.failedCount`, {
                  count: upstreamCheck.failed.length,
                  defaultValue: '{{count}} 个渠道检查失败',
                })}
              </span>
            ) : null}
          </>
        ) : upstreamCheck?.failed.length ? (
          <>
            <span className='sp-ink sp-strong'>
              {t(`${ns}.supply.sync.checkFailed`, {
                defaultValue: '上游检查未完成',
              })}
            </span>
            <span className='mo-sync__bad'>
              {t(`${ns}.supply.sync.failedCount`, {
                count: upstreamCheck.failed.length,
                defaultValue: '{{count}} 个渠道检查失败',
              })}
            </span>
          </>
        ) : (
          <span className='sp-ink sp-strong'>
            {upstreamCheck
              ? t(`${ns}.supply.sync.unchanged`, {
                  defaultValue: '上游模型没有变化',
                })
              : t(`${ns}.supply.sync.upstreamModels`, {
                  defaultValue: '上游模型',
                })}
          </span>
        )}
        <span className='mo-sync__when'>
          {upstreamCheck
            ? t(`${ns}.supply.sync.lastAt`, {
                defaultValue: '上次检查 {{time}}',
                time: lastCheck,
              })
            : t(`${ns}.supply.sync.never`, { defaultValue: '还没检查过' })}
        </span>
        <span className='sp-grow' />
        <Button size='sm' variant='secondary' onClick={() => setSyncOpen(true)}>
          {upstreamCheck && upstreamPending.total
            ? t(`${ns}.supply.sync.view`, {
                count: upstreamPending.total,
                defaultValue: '查看 {{count}} 项',
              })
            : upstreamCheck?.failed.length
              ? t(`${ns}.supply.sync.viewFailed`, { defaultValue: '查看失败' })
              : t(`${ns}.supply.sync.check`, { defaultValue: '检查' })}
        </Button>
      </div>

      <div className='mo-filterbar'>
        <div
          aria-label={t(`${ns}.models.view`, { defaultValue: '视图' })}
          className='mo-seg'
          role='group'
        >
          {(
            [
              [
                'all',
                `${t(`${ns}.models.chipAll`, { defaultValue: '全部' })} ${models.total ?? ''}`,
                !pendingView && !needsWork,
                () => {
                  setPendingView(false);
                  setNeedsWork(false);
                },
              ],
              [
                'issue',
                `${t(`${ns}.supply.needsWork`, { defaultValue: '需要处理' })} ${issueViews.length}`,
                !pendingView && needsWork,
                () => {
                  setPendingView(false);
                  setNeedsWork(true);
                },
              ],
              ...(pendingCount || pendingView
                ? [
                    [
                      'pending',
                      `${t(`${ns}.supply.infoPending`, { defaultValue: '资料待处理' })} ${pendingCount || ''}`,
                      pendingView,
                      () => setPendingView(true),
                    ] as const,
                  ]
                : []),
            ] as Array<readonly [string, string, boolean, () => void]>
          ).map(([key, label, active, onClick]) => (
            <button
              aria-pressed={active}
              className={`mo-seg__item${active ? ' is-on' : ''}`}
              key={key}
              type='button'
              onClick={onClick}
            >
              {label.trim()}
            </button>
          ))}
        </div>
        <span className='lazu-input-affix mo-filterbar__search'>
          <span className='lazu-input-affix__prefix'>
            <Search aria-hidden='true' size={14} />
          </span>
          <Input
            aria-label={t(`${ns}.models.searchLabel`, {
              defaultValue: '搜索模型',
            })}
            disabled={pendingView}
            placeholder={t(`${ns}.models.searchLabel`, {
              defaultValue: '搜索模型',
            })}
            type='search'
            value={models.draftFilters.keyword}
            onChange={(event) =>
              models.setDraftFilters((current: Record<string, string>) => ({
                ...current,
                keyword: event.target.value,
              }))
            }
            onBlur={() => models.submitFilters()}
            onKeyDown={(event) => {
              if (event.key === 'Enter') models.submitFilters();
            }}
          />
        </span>
        <span className='sp-grow' />
        <span className='mo-filterbar__hint'>
          {t(`${ns}.supply.legend`, {
            defaultValue:
              '售价 = 官价的百分比 · 路由 = 主用 / 备用 / 观察中 数量',
          })}
        </span>
      </div>

      {pendingView ? (
        <ModelUpdates />
      ) : (
        <>
          {models.isLoading ? (
            <div className='sp-card'>
              <div className='sp-empty'>
                <span className='mo-state'>
                  <span aria-hidden='true' className='mo-state__spinner' />
                  {t(`${ns}.models.loading`, {
                    defaultValue: '正在读取模型目录',
                  })}
                </span>
              </div>
            </div>
          ) : (needsWork ? issueViews : views).length === 0 ? (
            <div className='sp-card'>
              <div className='sp-empty'>
                {needsWork
                  ? t(`${ns}.supply.nothingToDo`, {
                      defaultValue: '没有需要处理的模型',
                    })
                  : t(`${ns}.models.emptyTitle`, {
                      defaultValue: '没有符合条件的模型',
                    })}
              </div>
            </div>
          ) : (
            <ModelLedger
              expandAll={needsWork || searching}
              isUndoPending={isUndoPending}
              laneRatios={laneRatios}
              poolsLoading={poolsQuery.isLoading}
              spend={spendQuery.data || {}}
              spendUnavailable={spendQuery.isError}
              t={t}
              views={needsWork ? issueViews : views}
              onSelect={(id) => {
                inspectorOpenedFromLedger.current = true;
                setSelectedId(id);
              }}
            />
          )}

          {!models.isLoading && models.total > models.pageSize ? (
            <Pagination
              currentPage={models.page}
              pageSize={models.pageSize}
              showSizeChanger
              showTotal
              total={models.total}
              onPageChange={models.setPage}
              onPageSizeChange={models.setPageSize}
            />
          ) : null}
        </>
      )}

      {/* The dialog opens at once from the ledger row; its lanes wait for
          the prices (seeded early, a priced lane would read as 未开). */}
      {selected ? (
        <ModelInspector
          canEditPrice={canEditPrice}
          pricesReady={!canEditPrice || sellPricesQuery.isSuccess}
          currentRow={currentRow(selected.name)}
          isNew={isNew}
          isSavingTier={savingTier}
          metaForm={{
            createVendor: async (name: string) =>
              ops.createVendorMutation.mutateAsync(name),
            creatingVendor: ops.createVendorMutation.isPending,
            models: models as unknown as ComponentProps<
              typeof ModelMetaForm
            >['models'],
          }}
          prefillModel={searchParams.get('prefill') || undefined}
          t={t}
          tab={panelTab}
          spend={spendQuery.data?.[selected.name]}
          view={selected}
          onClose={closeInspector}
          onDelete={deleteNow}
          onMetaSaved={() => {
            queryClient.invalidateQueries({ queryKey: ['console'] });
            if (isNew) closeInspector();
          }}
          onSaveTiers={handleSaveTiers}
          onTabChange={setPanelTab}
        />
      ) : null}

      <MakerOrderDialog open={makersOpen} t={t} onOpenChange={setMakersOpen} />
      {canEditPrice && dispatch && (
        <DispatchDialog model='' onClose={() => setDispatch(false)} />
      )}
      <LanesDialog open={lanesOpen} t={t} onOpenChange={setLanesOpen} />
      {syncOpen ? (
        <SyncDialog
          catalog={catalogNames}
          check={upstreamCheck}
          sources={sourcesQuery.data?.items || []}
          t={t}
          onClose={() => setSyncOpen(false)}
        />
      ) : null}
    </ConsolePage>
  );
}
