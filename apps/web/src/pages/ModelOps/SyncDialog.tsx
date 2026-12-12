import { useQueryClient } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useMemo, useState } from 'react';
import { routeRoleLabel } from './sourceStatus';
import {
  addedKey,
  applyUpstreamRows,
  goneKey,
  pendingRows,
  runUpstreamCheck,
  saveUpstreamCheck,
  type UpstreamCheck,
} from './upstreamCheck';
import { Button } from '../../components/ui/button';
import { Checkbox } from '../../components/ui/checkbox';
import { IconButton } from '../../components/ui/icon-button';
import { ModalFrame, ModalTitle } from '../../components/ui/modal';
import { notify } from '../../components/ui/toast';
import { showError } from '../../helpers/utils';
import {
  useModelOpsPoolsQuery,
  type ModelOpsLane,
  type ModelOpsSource,
} from '../../hooks/models/useModelOpsQuery';
import type { TFunction } from 'i18next';

const ns = 'page.console.modelOps.supply.sync';
/** 新出现 rows shown before 展开其余. */
const ADDED_ROWS = 6;

export const timeOf = (at: number) =>
  new Date(at).toLocaleTimeString([], {
    hour: '2-digit',
    hour12: false,
    minute: '2-digit',
  });

/** 待同步 — names an upstream started or stopped listing, to take or leave. */
export default function SyncDialog({
  catalog,
  check,
  onClose,
  sources,
  t,
}: {
  catalog: Set<string>;
  check: UpstreamCheck | null;
  onClose: () => void;
  sources: ModelOpsSource[];
  t: TFunction;
}) {
  const queryClient = useQueryClient();
  const [checking, setChecking] = useState(false);
  const [applying, setApplying] = useState(false);
  const [off, setOff] = useState<Set<string> | null>(null);
  const [showAll, setShowAll] = useState(false);
  const { added, gone } = pendingRows(check);
  const pools = useModelOpsPoolsQuery(
    useMemo(() => [...new Set(gone.map((row) => row.model))], [gone]),
  ).data;

  /* Unchecked at first: a name the catalog lacks, and a removal that would
     leave a model with no channel in its lane. */
  const goneLeft = (row: (typeof gone)[number]) =>
    (pools?.[row.model]?.[row.channel.lane as ModelOpsLane] || []).filter(
      (entry) =>
        String(entry.channel_id) !== String(row.channel.id) &&
        entry.enabled &&
        entry.channel_status === 1,
    ).length;
  const defaults = useMemo(() => {
    const next = new Set<string>();
    added.forEach((row) => {
      if (!catalog.has(row.name)) next.add(addedKey(row));
    });
    gone.forEach((row) => {
      if (pools && goneLeft(row) === 0) next.add(goneKey(row));
    });
    return next;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [added, catalog, gone, pools]);
  const unchecked = off ?? defaults;
  const isOn = (key: string) => !unchecked.has(key);
  const flip = (key: string) => {
    const next = new Set(unchecked);
    if (next.has(key)) next.delete(key);
    else next.add(key);
    setOff(next);
  };
  const chosenAdded = added.filter((row) => isOn(addedKey(row)));
  const chosenGone = gone.filter((row) => isOn(goneKey(row)));
  const count = chosenAdded.length + chosenGone.length;

  const check_ = async () => {
    setChecking(true);
    try {
      saveUpstreamCheck(await runUpstreamCheck(sources, check));
      setOff(null);
    } catch (error) {
      showError(error);
    } finally {
      setChecking(false);
    }
  };

  const ignoreRest = () => {
    if (!check) return;
    const ignored = new Set(check.ignored);
    added.forEach((row) => {
      if (!isOn(addedKey(row))) ignored.add(addedKey(row));
    });
    gone.forEach((row) => {
      if (!isOn(goneKey(row))) ignored.add(goneKey(row));
    });
    saveUpstreamCheck({ ...check, ignored: [...ignored] });
    setOff(new Set());
  };

  const apply = async () => {
    if (!check || !count) return;
    setApplying(true);
    try {
      await applyUpstreamRows({
        added: chosenAdded,
        catalog,
        gone: chosenGone,
      });
      const applied = new Set([
        ...chosenAdded.map(addedKey),
        ...chosenGone.map(goneKey),
      ]);
      saveUpstreamCheck({
        ...check,
        added: check.added.filter((row) => !applied.has(addedKey(row))),
        gone: check.gone.filter((row) => !applied.has(goneKey(row))),
      });
      queryClient.invalidateQueries({ queryKey: ['console'] });
      notify.success(
        t(`${ns}.applied`, { count, defaultValue: '已应用 {{count}} 项' }),
      );
      onClose();
    } catch (error) {
      showError(error);
    } finally {
      setApplying(false);
    }
  };

  const laneLabel = (lane: string) =>
    lane === 'stable' || lane === 'agent'
      ? t(`page.console.modelOps.supply.lane.${lane}`, {
          defaultValue: lane === 'stable' ? '稳定' : 'Agent',
        })
      : lane;
  const shownAdded = showAll ? added : added.slice(0, ADDED_ROWS);
  const listSep = t(`${ns}.listSep`, { defaultValue: '、' });
  const sourceName = (id: string, name: string) => {
    const source = sources.find((item) => String(item.id) === String(id));
    return source?.tag ? `${source.tag} · ${name}` : name;
  };

  return (
    <ModalFrame
      busy={applying}
      className='sy-dialog md-dialog lazu-modal-content--xwide'
      hideClose
      open
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <div className='md-head'>
        <ModalTitle className='md-head__title sy-title'>
          {t(`${ns}.title`, { defaultValue: '待同步' })}
        </ModalTitle>
        <span className='md-head__meta'>
          {check
            ? t(`${ns}.lastCheck`, {
                channels: check.checked,
                count: check.checked,
                defaultValue: '上次检查 {{time}} · {{channels}} 个渠道',
                time: timeOf(check.at),
              })
            : t(`${ns}.never`, { defaultValue: '还没检查过' })}
        </span>
        <span className='sp-grow' />
        <Button loading={checking} size='sm' variant='soft' onClick={check_}>
          {t(`${ns}.checkNow`, { defaultValue: '立即检查' })}
        </Button>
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
      <div className='md-scroll'>
        <div className='sy-body'>
          {check?.failed.length ? (
            <div className='sy-failed'>
              {t(`${ns}.failed`, {
                defaultValue: '{{names}} 没有返回模型列表',
                names: check.failed.map((item) => item.name).join(listSep),
              })}
            </div>
          ) : null}
          {!check ? (
            <div className='sy-empty'>
              {t(`${ns}.neverHint`, {
                defaultValue: '立即检查会向每个启用的渠道要一次模型列表。',
              })}
            </div>
          ) : !added.length && !gone.length ? (
            <div className='sy-empty'>
              {check.failed.length
                ? check.checked > 0
                  ? t(`${ns}.restUnchanged`, {
                      defaultValue: '其余渠道的上游模型没有变化。',
                    })
                  : t(`${ns}.noneAnswered`, {
                      defaultValue: '没有渠道返回模型列表，无法比对。',
                    })
                : t(`${ns}.nothing`, { defaultValue: '上游模型没有变化。' })}
            </div>
          ) : null}
          {added.length ? (
            <section>
              <div className='sy-head'>
                <b>{t(`${ns}.added`, { defaultValue: '新出现' })}</b>
                <span className='sp-mono'>{added.length}</span>
              </div>
              <table className='sy-table'>
                <thead>
                  <tr>
                    <th className='sy-check' />
                    <th>
                      {t(`${ns}.upstreamName`, { defaultValue: '上游模型名' })}
                    </th>
                    <th>{t(`${ns}.channel`, { defaultValue: '渠道' })}</th>
                    <th>{t(`${ns}.catalog`, { defaultValue: '目录' })}</th>
                    <th>{t(`${ns}.then`, { defaultValue: '勾选后' })}</th>
                  </tr>
                </thead>
                <tbody>
                  {shownAdded.map((row) => {
                    const inCatalog = catalog.has(row.name);
                    return (
                      <tr key={addedKey(row)}>
                        <td className='sy-check'>
                          <Checkbox
                            aria-label={row.name}
                            checked={isOn(addedKey(row))}
                            onCheckedChange={() => flip(addedKey(row))}
                          />
                        </td>
                        <td className='sp-mono sp-ink'>{row.name}</td>
                        <td>
                          {row.channels
                            .map((channel) =>
                              sourceName(channel.id, channel.name),
                            )
                            .join(listSep)}
                        </td>
                        <td className={inCatalog ? '' : 'sy-muted'}>
                          {inCatalog
                            ? t(`${ns}.inCatalog`, { defaultValue: '已有' })
                            : t(`${ns}.notInCatalog`, { defaultValue: '没有' })}
                        </td>
                        <td className='sy-muted'>
                          {inCatalog
                            ? t(`${ns}.thenJoin`, {
                                defaultValue: '接入，进观察中',
                              })
                            : t(`${ns}.thenCatalog`, {
                                defaultValue: '加入目录（下架状态），再接入',
                              })}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
              {added.length > shownAdded.length ? (
                <button
                  className='sy-more'
                  type='button'
                  onClick={() => setShowAll(true)}
                >
                  {t('page.console.modelOps.supply.showRest', {
                    count: added.length - shownAdded.length,
                    defaultValue: '··· 展开其余 {{count}} 个',
                  })}
                </button>
              ) : null}
            </section>
          ) : null}
          {gone.length ? (
            <section>
              <div className='sy-head'>
                <b>{t(`${ns}.gone`, { defaultValue: '不再提供' })}</b>
                <span className='sp-mono'>{gone.length}</span>
              </div>
              <table className='sy-table'>
                <thead>
                  <tr>
                    <th className='sy-check' />
                    <th>{t(`${ns}.model`, { defaultValue: '模型' })}</th>
                    <th>{t(`${ns}.channel`, { defaultValue: '渠道' })}</th>
                    <th>{t(`${ns}.role`, { defaultValue: '现在的角色' })}</th>
                    <th>{t(`${ns}.after`, { defaultValue: '移除后' })}</th>
                  </tr>
                </thead>
                <tbody>
                  {gone.map((row) => {
                    const entries =
                      pools?.[row.model]?.[row.channel.lane as ModelOpsLane] ||
                      [];
                    const entry = entries.find(
                      (item) =>
                        String(item.channel_id) === String(row.channel.id),
                    );
                    const left = goneLeft(row);
                    return (
                      <tr key={goneKey(row)}>
                        <td className='sy-check'>
                          <Checkbox
                            aria-label={row.model}
                            checked={isOn(goneKey(row))}
                            onCheckedChange={() => flip(goneKey(row))}
                          />
                        </td>
                        <td className='sp-mono sp-ink'>{row.model}</td>
                        <td>{sourceName(row.channel.id, row.channel.name)}</td>
                        <td>
                          {entry
                            ? `${laneLabel(row.channel.lane)} · ${routeRoleLabel(entries, entry, t)}`
                            : '—'}
                        </td>
                        <td className={pools && !left ? 'sy-bad' : ''}>
                          {!pools
                            ? '—'
                            : left
                              ? t(`${ns}.left`, {
                                  count: left,
                                  defaultValue: '还有 {{count}} 个渠道',
                                })
                              : t(`${ns}.noneLeft`, {
                                  defaultValue: '没有渠道了',
                                })}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </section>
          ) : null}
        </div>
      </div>
      <div className='md-foot'>
        <Button
          disabled={!check || count === added.length + gone.length}
          variant='secondary'
          onClick={ignoreRest}
        >
          {t(`${ns}.ignoreRest`, { defaultValue: '忽略未勾选的' })}
        </Button>
        <span className='sp-grow' />
        <Button variant='secondary' onClick={onClose}>
          {t('common.cancel', { defaultValue: '取消' })}
        </Button>
        <Button
          disabled={!count}
          loading={applying}
          variant='primary'
          onClick={apply}
        >
          {t(`${ns}.apply`, { count, defaultValue: '应用 {{count}} 项' })}
        </Button>
      </div>
    </ModalFrame>
  );
}
