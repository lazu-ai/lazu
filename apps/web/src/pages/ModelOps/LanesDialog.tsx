import { Plus, SlidersVertical } from 'lucide-react';
import { useState } from 'react';
import { useDispatchSummary } from './DispatchDialog';
import { laneNamesOf, laneShortName, laneTitle } from './formatters';
import LaneForm from './LaneForm';
import { Badge } from '../../components/ui/badge';
import { Button } from '../../components/ui/button';
import { IconButton } from '../../components/ui/icon-button';
import { Input } from '../../components/ui/input';
import { Modal } from '../../components/ui/modal';
import { PendingBlock } from '../../components/ui/pending';
import { deferUndoable, useUndoPending } from '../../components/ui/undo-toast';
import { API } from '../../helpers/api';
import { isRoot } from '../../helpers/utils';
import {
  useChannelLanesQuery,
  useModelOpsDimensionMutations,
  type ChannelLane,
} from '../../hooks/models/useModelOpsDimensions';
import { unwrap } from '../../lib/api-error';
import type { TFunction } from 'i18next';

const ns = 'page.console.modelOps';

type View = { kind: 'list' } | { kind: 'lane'; slug: string } | { kind: 'new' };

/**
 * 线路: each lane's default price as a percent of the official price, and
 * the lanes themselves. Models follow their lane's ratio unless they set
 * their own, so changing one number here reprices every model that follows.
 */
export default function LanesDialog({
  onOpenChange,
  open: openProp,
  t,
  trigger = 'button',
}: {
  /** With `open`, the dialog is opened from elsewhere (a menu) and draws no
   *  trigger of its own. */
  onOpenChange?: (open: boolean) => void;
  open?: boolean;
  t: TFunction;
  /** "icon": a settings button beside the lane switch it configures. */
  trigger?: 'button' | 'icon' | 'none';
}) {
  const [openState, setOpenState] = useState(false);
  const open = openProp ?? openState;
  const setOpen = (next: boolean) => {
    setOpenState(next);
    onOpenChange?.(next);
  };
  const [view, setView] = useState<View>({ kind: 'list' });
  const [ratios, setRatios] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const summary = useDispatchSummary(open && isRoot());
  const lanesQuery = useChannelLanesQuery();
  const mutations = useModelOpsDimensionMutations(t);
  const lanes = lanesQuery.data ?? [];
  const laneNames = laneNamesOf(lanes);
  const labelOf = (lane: ChannelLane) =>
    lane.slug === 'agent'
      ? laneTitle(lane.slug, laneNames, t)
      : laneShortName(lane.slug, laneNames, t);
  const selected =
    view.kind === 'lane'
      ? (lanes.find((lane) => lane.slug === view.slug) ?? null)
      : null;
  const back = () => setView({ kind: 'list' });
  const ratioOf = (slug: string) =>
    Number(lanes.find((lane) => lane.slug === slug)?.price_ratio) || 100;
  const changed = lanes.filter((lane) => {
    const raw = ratios[lane.slug];
    return (
      raw !== undefined &&
      raw.trim() !== '' &&
      Number(raw) !== ratioOf(lane.slug)
    );
  });
  const invalid = changed.some((lane) => {
    const value = Number(ratios[lane.slug]);
    return !Number.isFinite(value) || value <= 0 || value > 1000;
  });

  /* 删除 runs at once and offers a 10-second undo instead of a dialog;
     the lane reads 删除中 until the request actually goes out. */
  const undoPending = useUndoPending();
  const isUndoPending = (lane: ChannelLane) =>
    undoPending.has(`lane:${lane.slug}`);
  const deleteNow = (lane: ChannelLane) => {
    const name = lane.name || lane.slug;
    const path = `/api/model_ops/lanes/${encodeURIComponent(lane.slug)}`;
    deferUndoable({
      keys: [`lane:${lane.slug}`],
      message: t('undo.lane.deleted', {
        defaultValue: '已删除 {{name}}',
        name,
      }),
      restored: t('undo.lane.restored', {
        defaultValue: '已恢复 {{name}}',
        name,
      }),
      failed: t('undo.lane.failed', {
        defaultValue: '没删成，{{name}} 已放回',
        name,
      }),
      // The undo toast reports a failure itself, with 重试.
      commit: async () =>
        unwrap(await API.delete(path, { skipErrorHandler: true })),
      keepalive: { method: 'DELETE', path },
      onCommitted: mutations.refreshLanes,
    });
    back();
  };

  const close = () => {
    setOpen(false);
    setRatios({});
    back();
  };

  const saveRatios = async () => {
    setSaving(true);
    try {
      for (const lane of changed) {
        await mutations.saveLane.mutateAsync({
          ...lane,
          price_ratio: Number(ratios[lane.slug]),
        });
      }
      setRatios({});
    } catch {
      /* Reported by the mutation; the edits stay for a retry. */
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      busy={saving}
      className='mo-lanes-dialog'
      open={open}
      onOpenChange={(next) => {
        if (next) setOpen(true);
        else close();
      }}
      title={t(`${ns}.lanes.title`, { defaultValue: '线路' })}
      description={
        view.kind === 'list'
          ? t(`${ns}.lanes.ratioHint`, {
              defaultValue: '模型默认按线路比例定价。',
            })
          : undefined
      }
      body={
        view.kind === 'list' ? (
          lanesQuery.isPending ? (
            <PendingBlock height={132} />
          ) : (
            <div className='mo-lanedlg'>
              <div className='mo-lanedlg__row mo-lanedlg__row--head'>
                <span>
                  {t(`${ns}.lanes.colLane`, { defaultValue: '线路' })}
                </span>
                <span>
                  {t(`${ns}.price.colRatio`, { defaultValue: '官方价的' })}
                </span>
                <span>
                  {t(`${ns}.lanes.colModels`, { defaultValue: '模型' })}
                </span>
              </div>
              {lanes.map((lane) => {
                const pending = isUndoPending(lane);
                return (
                  <div
                    className={`mo-lanedlg__row${pending ? ' is-undo-pending' : ''}`}
                    key={lane.slug}
                  >
                    <span className='mo-lanedlg__lane'>
                      {pending ? (
                        <span>
                          {labelOf(lane)}{' '}
                          <Badge variant='neutral'>
                            {t('undo.deleting', { defaultValue: '删除中' })}
                          </Badge>
                        </span>
                      ) : (
                        <Button
                          size='sm'
                          variant='link'
                          onClick={() =>
                            setView({ kind: 'lane', slug: lane.slug })
                          }
                        >
                          {labelOf(lane)}
                        </Button>
                      )}
                      <span className='mo-sub'>
                        {t(`${ns}.lanes.sources`, {
                          count: lane.sources,
                          defaultValue: '{{count}} 个渠道',
                        })}
                        {!lane.enabled
                          ? ` · ${t(`${ns}.lanes.stopped`, { defaultValue: '已停用' })}`
                          : ''}
                      </span>
                      {summary.data?.[lane.slug] ? (
                        <span className='mo-sub'>
                          {t('page.console.modelOps.dispatch.summary', {
                            n: summary.data[lane.slug],
                          })}
                        </span>
                      ) : null}
                    </span>
                    <span className='mo-lanedlg__ratio'>
                      <Input
                        aria-label={t(`${ns}.lanes.ratioFor`, {
                          defaultValue: '{{name}}默认比例',
                          name: labelOf(lane),
                        })}
                        disabled={!isRoot() || pending}
                        inputMode='decimal'
                        value={ratios[lane.slug] ?? String(ratioOf(lane.slug))}
                        onChange={(event) =>
                          setRatios((current) => ({
                            ...current,
                            [lane.slug]: event.target.value,
                          }))
                        }
                      />
                      <span className='mo-lanedlg__unit'>%</span>
                    </span>
                    <span className='mo-sub'>
                      {t(`${ns}.lanes.modes`, {
                        defaultValue: '{{following}} 跟随 · {{fixed}} 固定',
                        fixed: lane.fixed ?? 0,
                        following: lane.following ?? 0,
                      })}
                    </span>
                  </div>
                );
              })}
              {changed.map((lane) => (
                <p className='mo-notice mo-notice--warn' key={lane.slug}>
                  {t(`${ns}.lanes.repriceNote`, {
                    count: lane.following ?? 0,
                    defaultValue:
                      '{{name}} {{from}}% → {{to}}%，影响 {{count}} 个模型。',
                    from: ratioOf(lane.slug),
                    name: labelOf(lane),
                    to: ratios[lane.slug],
                  })}
                </p>
              ))}
              {isRoot() ? (
                <div>
                  <Button
                    size='sm'
                    variant='secondary'
                    onClick={() => setView({ kind: 'new' })}
                  >
                    <Plus size={14} />
                    {t(`${ns}.lanes.add`, { defaultValue: '新线路' })}
                  </Button>
                </div>
              ) : null}
            </div>
          )
        ) : (
          <LaneForm
            busy={mutations.saveLane.isPending}
            canEdit={isRoot()}
            isNew={view.kind === 'new'}
            key={view.kind === 'lane' ? view.slug : 'new'}
            lane={selected}
            onCancel={back}
            onDelete={() => {
              if (selected) deleteNow(selected);
            }}
            onSave={(next) => {
              mutations.saveLane.mutate(
                {
                  ...next,
                  builtin: selected?.builtin,
                  ever_enabled: selected?.ever_enabled,
                  sort: selected?.sort,
                },
                { onSuccess: back },
              );
            }}
            onToggleEnabled={(enabled) => {
              if (!selected) return;
              mutations.setLaneEnabled.mutate({ enabled, slug: selected.slug });
            }}
            t={t}
          />
        )
      }
      footer={
        view.kind === 'list' && isRoot() ? (
          <>
            <Button disabled={saving} variant='secondary' onClick={close}>
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button
              disabled={!changed.length || invalid}
              loading={saving}
              variant='primary'
              onClick={() => void saveRatios()}
            >
              {t('common.save', { defaultValue: '保存' })}
            </Button>
          </>
        ) : undefined
      }
    >
      {trigger === 'none' || openProp !== undefined ? null : trigger ===
        'icon' ? (
        <IconButton
          aria-label={t(`${ns}.lanes.settings`, { defaultValue: '线路设置' })}
          className='mo-lane-settings'
          size='sm'
          title={t(`${ns}.lanes.settings`, { defaultValue: '线路设置' })}
          variant='secondary'
          onClick={() => setOpen(true)}
        >
          <SlidersVertical size={14} />
        </IconButton>
      ) : (
        <Button size='sm' variant='secondary' onClick={() => setOpen(true)}>
          {t(`${ns}.lanes.title`, { defaultValue: '线路' })}
        </Button>
      )}
    </Modal>
  );
}
