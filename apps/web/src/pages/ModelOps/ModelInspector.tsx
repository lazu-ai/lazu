import { TriangleAlert, X } from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import DispatchDialog from './DispatchDialog';
import {
  formatPerMtok,
  laneNamesOf,
  laneTitle,
  primaryShare,
  editablePrimary,
} from './formatters';
import ModelEditForm from './ModelEditForm';
import ModelMetaForm from './ModelMetaForm';
import ModelPricingPanel from './ModelPricingPanel';
import './model-detail.css';
import './source-pages.css';
import { GoLiveDialog } from './observation';
import {
  derivedPrice,
  draftFromRow,
  effectiveRatio,
  lanePayload,
  CONTEXT_PRICE_FIELDS,
  contextPriceKeys,
  lanePriceChanged,
  officialOf,
  validateDraft,
  type LaneDraft,
} from './ratioPricing';
import { Button } from '../../components/ui/button';
import { IconButton } from '../../components/ui/icon-button';
import { Modal, ModalFrame, ModalTitle } from '../../components/ui/modal';
import { Skeleton } from '../../components/ui/skeleton';
import { useChannelLanesQuery } from '../../hooks/models/useModelOpsDimensions';
import {
  useModelOpsMutations,
  type ModelOpsLane,
  type ModelOpsModelSpend,
  type ModelOpsPoolEntry,
} from '../../hooks/models/useModelOpsQuery';
import { makerFullLabel } from '../../lib/model-makers';
import type { ModelView } from './modelView';
import type { SellPriceRow } from './sellPrices';
import type { TFunction } from 'i18next';
import type { ComponentProps } from 'react';

const ns = 'page.console.modelOps';

/** `pricing` is the page as it opens; `info` (and the older `meta`) opens
 *  it with 编辑资料 already in place of the overview. */
export type InspectorTab = 'info' | 'meta' | 'pricing';

export type SaveTierRequest = Array<{
  lane: string;
  price?: Record<string, unknown>;
  weights: Array<{ channel_id: string; weight: number }>;
}>;

type ModelInspectorProps = {
  canEditPrice: boolean;
  /** What the model sold and cost over the last 7 days. */
  spend?: ModelOpsModelSpend;
  /** The active sell-price row a lane carries now. */
  currentRow: (lane: string) => SellPriceRow | undefined;
  /** `true` for 新增模型: no row behind the dialog, only the 资料 page. */
  isNew?: boolean;
  isSavingTier: boolean;
  metaForm: Pick<
    ComponentProps<typeof ModelMetaForm>,
    'createVendor' | 'creatingVendor' | 'models'
  >;
  onClose: () => void;
  onDelete: (view: ModelView) => void;
  onMetaSaved: () => void;
  onSaveTiers: (modelName: string, tiers: SaveTierRequest) => Promise<void>;
  onTabChange: (tab: InspectorTab) => void;
  /** False until the sell prices have loaded: the lanes show as grey blocks
   *  and their drafts are not seeded yet. */
  pricesReady?: boolean;
  /** A model id to look up on models.dev when registering a new model. */
  prefillModel?: string;
  t: TFunction;
  tab: InspectorTab;
  view: ModelView;
};

/** One model, centred over the ledger it was opened from. */
export default function ModelInspector({
  canEditPrice,
  currentRow,
  isNew = false,
  isSavingTier,
  metaForm,
  onClose,
  onDelete,
  onMetaSaved,
  onSaveTiers,
  onTabChange,
  prefillModel,
  pricesReady = true,
  spend,
  t,
  tab,
  view,
}: ModelInspectorProps) {
  const editingInfo = isNew || tab !== 'pricing';
  const lanesQuery = useChannelLanesQuery();
  const lanes = useMemo(() => lanesQuery.data ?? [], [lanesQuery.data]);
  const laneSlugs = useMemo(() => {
    const enabled = lanes.filter((lane) => lane.enabled).map((l) => l.slug);
    // 稳定 leads and is always present: the router falls back to it.
    return ['stable', ...enabled.filter((slug) => slug !== 'stable')];
  }, [lanes]);
  const laneNames = useMemo(() => laneNamesOf(lanes), [lanes]);
  const laneName = (slug: string) => laneTitle(slug, laneNames, t);
  const laneLabel = (slug: string) =>
    slug === 'stable' || slug === 'agent'
      ? t(`${ns}.supply.lane.${slug}`, {
          defaultValue: slug === 'stable' ? '稳定' : 'Agent',
        })
      : laneTitle(slug, laneNames, t);
  const laneRatio = (slug: string) =>
    Number(lanes.find((item) => item.slug === slug)?.price_ratio) || 100;

  const record = view.record as Record<string, unknown>;
  const official = useMemo(() => officialOf(record), [record]);
  const ops = useModelOpsMutations(t);

  const [dispatch, setDispatch] = useState(false);
  const [drafts, setDrafts] = useState<Record<string, LaneDraft>>({});
  const [initial, setInitial] = useState<Record<string, LaneDraft>>({});
  const [problem, setProblem] = useState('');
  const [preview, setPreview] = useState<{
    changes: Array<{ after: string; before: string; label: string }>;
    tiers: SaveTierRequest;
  } | null>(null);
  /* The confirmation keeps its rows while it animates closed. */
  const shownPreview = useRef(preview);
  if (preview) shownPreview.current = preview;
  const [goLive, setGoLive] = useState<{
    entry: ModelOpsPoolEntry;
    lane: string;
  } | null>(null);
  const [promote, setPromote] = useState<{
    entry: ModelOpsPoolEntry;
    lane: string;
  } | null>(null);

  const seed = (slugs: string[]) =>
    Object.fromEntries(
      slugs.map((slug) => {
        const weights: Record<string, string> = {};
        (view.lanePools[slug] ?? []).forEach((entry) => {
          weights[entry.channel_id] = String(entry.weight);
        });
        return [slug, draftFromRow(currentRow(slug), weights, official)];
      }),
    );

  /* Drafts belong to the open model: moving to the next one must never carry
     an unsaved price across. */
  useEffect(() => {
    setProblem('');
    setPreview(null);
    if (!pricesReady) {
      setDrafts({});
      setInitial({});
      return;
    }
    const next = seed(laneSlugs);
    setDrafts(next);
    setInitial(structuredClone(next));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view.id, pricesReady]);

  // The lane registry can arrive after the dialog opens.
  useEffect(() => {
    if (!pricesReady) return;
    const missing = laneSlugs.filter((slug) => !drafts[slug]);
    if (!missing.length) return;
    const additions = seed(missing);
    setDrafts((current) => ({ ...current, ...additions }));
    setInitial((current) => ({ ...current, ...structuredClone(additions) }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [drafts, laneSlugs, pricesReady]);

  const patch = (lane: string, next: Partial<LaneDraft>) =>
    setDrafts((current) => ({
      ...current,
      [lane]: { ...current[lane], ...next },
    }));

  const describe = (draft: LaneDraft, lane: string) => {
    if (!draft.exists)
      return t(`${ns}.price.laneOff`, { defaultValue: '未开' });
    if (draft.mode === 'follow' && official) {
      return t(`${ns}.price.ratioText`, {
        defaultValue: '官方价的 {{ratio}}%',
        ratio: effectiveRatio(draft, laneRatio(lane)),
      });
    }
    return t(`${ns}.price.fixed`, { defaultValue: '固定价' });
  };

  const buildPreview = () => {
    setProblem('');
    const tiers: SaveTierRequest = [];
    const changes: Array<{ after: string; before: string; label: string }> = [];
    for (const lane of laneSlugs) {
      const draft = drafts[lane];
      const before = initial[lane];
      if (!draft || !before) continue;
      const issue = validateDraft(draft);
      if (issue) {
        setProblem(
          issue === 'ratio'
            ? t(`${ns}.price.badRatio`, {
                defaultValue: '比例要在 0 到 1000 之间。',
              })
            : issue === 'weight'
              ? t(`${ns}.models.invalidWeight`, {
                  defaultValue: '渠道分流值必须是大于或等于 0 的整数。',
                })
              : t(`${ns}.price.badPrice`, {
                  defaultValue: '价格必须是非负数字。',
                }),
        );
        return;
      }
      const name = laneName(lane);
      const priceChanged = canEditPrice && lanePriceChanged(before, draft);
      if (priceChanged) {
        const was = describe(before, lane);
        const now = describe(draft, lane);
        if (was !== now) changes.push({ after: now, before: was, label: name });
        const a = derivedPrice(
          before,
          official,
          laneRatio(lane),
          currentRow(lane),
        );
        const b = derivedPrice(
          draft,
          official,
          laneRatio(lane),
          currentRow(lane),
        );
        (['input', 'output', 'cache_read', 'cache_write_5m'] as const).forEach(
          (key) => {
            if (!before.exists || a[key] !== b[key]) {
              changes.push({
                after: formatPerMtok(b[key]),
                before: before.exists ? formatPerMtok(a[key]) : '—',
                label: `${name} · ${
                  {
                    cache_read: t('pricing.cacheRead', {
                      defaultValue: '缓存读取',
                    }),
                    cache_write_5m: t(`${ns}.price.cacheWrite`, {
                      defaultValue: '缓存写入',
                    }),
                    input: t('pricing.input', { defaultValue: '输入' }),
                    output: t('pricing.output', { defaultValue: '输出' }),
                  }[key]
                }`,
              });
            }
          },
        );
        const tierSummary = (value: LaneDraft) =>
          value.keepTierPin
            ? value.contextThreshold ||
              t('page.console.modelOps.supply.model.contextOff')
            : value.mode === 'follow'
              ? t('page.console.modelOps.supply.model.longFollows')
              : t('page.console.modelOps.supply.model.contextOff');
        const beforeTier = tierSummary(before);
        const afterTier = tierSummary(draft);
        if (beforeTier !== afterTier)
          changes.push({
            before: beforeTier,
            after: afterTier,
            label: `${name} · ${t('page.console.log.contextTier.tag')}`,
          });
        for (const key of contextPriceKeys) {
          const a =
            before.keepTierPin && before.contextThreshold
              ? before.contextPrices[key]
              : undefined;
          const b =
            draft.keepTierPin && draft.contextThreshold
              ? draft.contextPrices[key]
              : undefined;
          if ((a || '') !== (b || ''))
            changes.push({
              before: a || '—',
              after: b || '—',
              label: `${name} · ${t('page.console.log.contextTier.tag')} · ${t(CONTEXT_PRICE_FIELDS[key])}`,
            });
        }
        if (draft.mode === 'fixed' && draft.billingMode !== 'per_token') {
          const unit =
            draft.billingMode === 'per_call'
              ? [before.perCall, draft.perCall]
              : [before.perSecond, draft.perSecond];
          if (unit[0] !== unit[1]) {
            changes.push({
              after: unit[1] || '—',
              before: unit[0] || '—',
              label: name,
            });
          }
        }
      }
      /* The dialog edits primaries' shares; the confirmation says them the
         same way, before and after. */
      const primaries = (view.lanePools[lane] ?? []).filter(editablePrimary);
      const shareText = (
        entry: ModelOpsPoolEntry,
        weightOf: (item: ModelOpsPoolEntry) => number,
      ) => {
        if (!primaries.includes(entry)) return String(weightOf(entry));
        const weighted = primaries
          .filter((item) => item.priority === entry.priority)
          .map((item) => ({ weight: weightOf(item) }));
        return `${Math.round(primaryShare(weighted, { weight: weightOf(entry) }) * 100)}%`;
      };
      const weights = (view.lanePools[lane] ?? [])
        .filter(
          (entry) =>
            (draft.weights[entry.channel_id] ?? String(entry.weight)) !==
            String(entry.weight),
        )
        .map((entry) => {
          const shared = primaries.includes(entry);
          changes.push({
            after: shareText(
              entry,
              (item) =>
                Number(draft.weights[item.channel_id] ?? item.weight) || 0,
            ),
            before: shareText(entry, (item) => item.weight),
            label: `${name} · ${entry.name} ${
              shared
                ? t(`${ns}.supply.model.shareShort`, { defaultValue: '占比' })
                : t(`${ns}.tier.weight`, { defaultValue: '分流占比' })
            }`,
          });
          return {
            channel_id: entry.channel_id,
            weight: Number(draft.weights[entry.channel_id]),
          };
        });
      if (priceChanged || weights.length) {
        tiers.push({
          lane,
          price: priceChanged
            ? lanePayload(draft, currentRow(lane), lane, view.name)
            : undefined,
          weights,
        });
      }
    }
    if (!tiers.length) {
      setProblem(t('pricing.noChanges', { defaultValue: '尚未修改任何设置' }));
      return;
    }
    setPreview({ changes, tiers });
  };

  const makerKey = String(record.maker || record.maker_resolved || '');
  const maker = makerKey ? makerFullLabel(makerKey, t) : view.vendorName;

  const metaFormProps = {
    createVendor: metaForm.createVendor,
    creatingVendor: metaForm.creatingVendor,
    models: metaForm.models,
  };

  if (dispatch && canEditPrice)
    return (
      <DispatchDialog model={view.name} onClose={() => setDispatch(false)} />
    );
  return (
    <ModalFrame
      busy={isSavingTier}
      className='mo-dialog mdl-dialog md-dialog lazu-modal-content--xwide'
      hideClose
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <div className='md-head'>
        <ModalTitle
          className={isNew ? 'md-head__title' : 'md-head__title sp-mono'}
        >
          {isNew
            ? t(`${ns}.action.addModel`, { defaultValue: '新增模型' })
            : view.name}
        </ModalTitle>
        {!isNew ? (
          <span className='md-head__meta'>
            {[
              maker,
              official
                ? `${t(`${ns}.supply.official`, { defaultValue: '官价' })} $${Number((official.input ?? 0).toFixed(4))} / $${Number((official.output ?? 0).toFixed(4))}`
                : '',
            ]
              .filter(Boolean)
              .join(' · ')}
          </span>
        ) : null}
        <span className='sp-grow' />
        {canEditPrice && !editingInfo && (
          <Button
            size='sm'
            variant='secondary'
            disabled={isSavingTier}
            onClick={() => setDispatch(true)}
          >
            {t('page.console.modelOps.dispatch.title')}
          </Button>
        )}
        <IconButton
          aria-label={t('common.close', { defaultValue: '关闭' })}
          className='md-head__close'
          size='sm'
          title={t('common.close', { defaultValue: '关闭' })}
          variant='secondary'
          onClick={onClose}
        >
          <X size={16} />
        </IconButton>
      </div>

      {isNew ? (
        <ModelMetaForm
          {...metaFormProps}
          editingModel={null}
          key='new'
          onCancel={onClose}
          onSaved={onMetaSaved}
          prefillModel={prefillModel}
        />
      ) : editingInfo ? (
        <ModelEditForm
          createVendor={metaForm.createVendor}
          creatingVendor={metaForm.creatingVendor}
          key={String(view.id)}
          models={metaForm.models}
          t={t}
          view={view}
          onCancel={() => onTabChange('pricing')}
          onDelete={() => onDelete(view)}
          onSaved={() => {
            onMetaSaved();
            onTabChange('pricing');
          }}
        />
      ) : (
        <>
          <div className='md-scroll'>
            {view.listed && view.blockReason ? (
              <div className='mo-notice mo-notice--warn'>
                <TriangleAlert aria-hidden='true' size={14} />
                <span>{view.blockReason}</span>
              </div>
            ) : null}
            {pricesReady ? (
              <ModelPricingPanel
                canEditPrice={canEditPrice}
                currentRow={currentRow}
                drafts={drafts}
                laneLabel={laneLabel}
                laneRatio={laneRatio}
                lanes={laneSlugs}
                official={official}
                spend={spend}
                t={t}
                view={view}
                onEditInfo={() => onTabChange('info')}
                onGoLive={(lane, entry) => setGoLive({ entry, lane })}
                onListedChange={(listed) =>
                  ops.batchStatusMutation.mutate({
                    ids: [view.id],
                    status: listed ? 1 : 0,
                  })
                }
                onPatch={patch}
                onPromote={(lane, entry) => setPromote({ entry, lane })}
              />
            ) : (
              <div className='md-prices md-prices--loading'>
                <Skeleton height={132} />
                <Skeleton height={132} />
              </div>
            )}
            {problem ? (
              <div className='mo-notice mo-notice--bad' role='alert'>
                <TriangleAlert aria-hidden='true' size={14} />
                <span>{problem}</span>
              </div>
            ) : null}
          </div>
          <div className='md-foot'>
            <span className='sp-grow' />
            <Button variant='secondary' onClick={onClose}>
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button
              disabled={!pricesReady}
              loading={isSavingTier}
              variant='primary'
              onClick={buildPreview}
            >
              {t('common.save', { defaultValue: '保存' })}
            </Button>
          </div>
        </>
      )}

      <Modal
        busy={isSavingTier}
        open={preview !== null}
        title={t(`${ns}.price.confirmTitle`, { defaultValue: '确认改动' })}
        body={
          <div className='lazu-table-wrap'>
            <p className='mo-name'>{view.name}</p>
            <table className='lazu-table'>
              <thead>
                <tr>
                  <th />
                  <th>{t('pricing.before', { defaultValue: '当前' })}</th>
                  <th>{t('pricing.after', { defaultValue: '修改后' })}</th>
                </tr>
              </thead>
              <tbody>
                {shownPreview.current?.changes.map((change) => (
                  <tr key={change.label}>
                    <td>{change.label}</td>
                    <td>{change.before}</td>
                    <td>{change.after}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        }
        footer={
          <>
            <Button
              disabled={isSavingTier}
              variant='secondary'
              onClick={() => setPreview(null)}
            >
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button
              variant='primary'
              loading={isSavingTier}
              onClick={async () => {
                if (!preview) return;
                try {
                  await onSaveTiers(view.name, preview.tiers);
                  setInitial(structuredClone(drafts));
                  setPreview(null);
                } catch {
                  /* The page reports the API error; keep the diff for a retry. */
                }
              }}
            >
              {t('pricing.confirmSave', { defaultValue: '确认保存' })}
            </Button>
          </>
        }
        onOpenChange={(open: boolean) => {
          if (!open) setPreview(null);
        }}
      />

      <Modal
        busy={ops.promoteRouteMutation.isPending}
        className='mo-golive-dialog'
        closeLabel={t('common.close', { defaultValue: '关闭' })}
        open={Boolean(promote)}
        title={t(`${ns}.tier.promoteTitle`, {
          defaultValue: '让 {{name}} 升为主用',
          name: promote?.entry.name || '',
        })}
        description={t(`${ns}.tier.promoteBody`, {
          defaultValue:
            '在 {{model}} 的{{lane}}上，它将和其他主用一起按权重分担流量。',
          lane: promote ? laneName(promote.lane) : '',
          model: view.name,
        })}
        footer={
          <>
            <Button
              disabled={ops.promoteRouteMutation.isPending}
              variant='secondary'
              onClick={() => setPromote(null)}
            >
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button
              loading={ops.promoteRouteMutation.isPending}
              variant='primary'
              onClick={async () => {
                if (!promote) return;
                try {
                  await ops.promoteRouteMutation.mutateAsync({
                    entry: promote.entry,
                    lane: promote.lane as ModelOpsLane,
                    model: view.name,
                  });
                  setPromote(null);
                } catch {
                  /* Reported by the mutation; the dialog stays for a retry. */
                }
              }}
            >
              {t(`${ns}.tier.promoteConfirm`, { defaultValue: '确认升为主用' })}
            </Button>
          </>
        }
        onOpenChange={(open: boolean) => {
          if (!open && !ops.promoteRouteMutation.isPending) setPromote(null);
        }}
      />

      <GoLiveDialog
        busy={ops.goLiveRouteMutation.isPending}
        laneName={goLive ? laneName(goLive.lane) : ''}
        modelName={view.name}
        name={goLive?.entry.name || ''}
        observation={goLive?.entry.observation ?? null}
        open={Boolean(goLive?.entry.observation)}
        t={t}
        onConfirm={async () => {
          if (!goLive) return;
          try {
            await ops.goLiveRouteMutation.mutateAsync({
              entry: goLive.entry,
              lane: goLive.lane as ModelOpsLane,
              model: view.name,
            });
            setGoLive(null);
          } catch {
            /* Reported by the mutation; the dialog stays for a retry. */
          }
        }}
        onOpenChange={(open) => {
          if (!open && !ops.goLiveRouteMutation.isPending) setGoLive(null);
        }}
      />
    </ModalFrame>
  );
}
