import { useQueries } from '@tanstack/react-query';
import { Copy, ArrowRight, CircleCheck, CircleAlert } from 'lucide-react';
import { useState, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import {
  available,
  coverage,
  usageLines,
  channelStates,
  channelState,
} from './channelInventory';
import { formatLatency, formatRate, routeObserving } from './formatters';
import { ModelOpsBars } from './healthBars';
import { routeRoleLabel } from './sourceStatus';
import { Button } from '../../components/ui/button';
import { Input } from '../../components/ui/input';
import { Modal } from '../../components/ui/modal';
import { PendingBlock } from '../../components/ui/pending';
import { Select } from '../../components/ui/select';
import { notify } from '../../components/ui/toast';
import { offerUndo } from '../../components/ui/undo-toast';
import { API } from '../../helpers/api';
import { copy, showError } from '../../helpers/utils';
import { useDelayedReveal } from '../../hooks/common/useDelayedReveal';
import {
  modelOpsPoolsQueryOptions,
  useModelOpsPoolsQuery,
  type ModelOpsSource,
  type ModelOpsPools,
  type ModelOpsPoolEntry,
} from '../../hooks/models/useModelOpsQuery';
import { errorMessage, readApiError, unwrap } from '../../lib/api-error';
import type { TFunction } from 'i18next';

export function useChannelPools(names: string[]) {
  // Bound both the URL and the server's 400-model limit.
  const queries = [];
  for (let i = 0; i < names.length; i += 100) {
    queries.push(
      modelOpsPoolsQueryOptions(
        names
          .slice(i, i + 100)
          .sort()
          .join(','),
      ),
    );
  }
  const results = useQueries({ queries });
  const data: ModelOpsPools = Object.assign(
    Object.create(null),
    ...results.map((r) => r.data),
  );
  return {
    data,
    pending: results.some((r) => r.isPending),
    error: results.some((r) => r.isError),
    retry: () =>
      results.forEach((r) => {
        void r.refetch();
      }),
  };
}

export function ChannelId({ source }: { source: ModelOpsSource }) {
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  const id = source.internal_id;
  if (!id) return null;
  return (
    <button
      className='sp-plain sp-id sp-mono'
      title={t('page.console.modelOps.supply.inventory.copyId')}
      type='button'
      onClick={async () => {
        if (await copy(String(id)))
          notify.success(t('page.console.tables.copied'));
        else showError(t('page.console.tables.copyFailed'));
      }}
    >
      #{id}
      <Copy size={11} />
    </button>
  );
}

export const logPath = (s: ModelOpsSource, errors = false) =>
  '/console/usage?tab=logs&channel=' +
  s.internal_id +
  '&type=' +
  (errors ? '5' : '0');

export type ChannelAction =
  | { kind: 'diagnose'; model?: string; lane?: string }
  | {
      kind: 'test' | 'delete' | 'status' | 'health';
      source: ModelOpsSource;
      model?: string;
    };
type Props = {
  action: ChannelAction;
  sources: ModelOpsSource[];
  laneOptions: { value: string; label: string; stopped: boolean }[];
  onAction: (next: ChannelAction | null) => void;
  onLocate: (source: ModelOpsSource) => void;
  onRefresh: () => void;
  onDelete: (s: ModelOpsSource) => void;
};

function verdict(
  t: TFunction,
  entries: ModelOpsPoolEntry[],
  excluded: string[],
) {
  const key = coverage(entries, excluded);
  return (
    <span className={'sp-verdict is-' + key}>
      {key === 'primary'
        ? t('page.console.modelOps.supply.inventory.primary')
        : key === 'backup'
          ? t('page.console.modelOps.supply.inventory.backup')
          : t('page.console.modelOps.supply.inventory.none')}
    </span>
  );
}

function routeCondition(e: ModelOpsPoolEntry, t: TFunction) {
  if (e.channel_status === 3)
    return t('page.console.modelOps.supply.inventory.autoOff');
  if (e.channel_status !== 1)
    return t('page.console.modelOps.supply.issue.off');
  if (routeObserving(e))
    return t('page.console.modelOps.supply.role.observing');
  if (!e.enabled || e.weight <= 0)
    return t('page.console.modelOps.supply.inventory.stopped');
  if (!available(e)) return t('page.console.modelOps.supply.inventory.paused');
  return t('page.console.modelOps.supply.inventory.weight') + ' ' + e.weight;
}

function RouteCheck({
  action,
  sources,
  onAction,
  onLocate,
  laneOptions,
}: Props) {
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  const names = [
    ...new Set(sources.flatMap((s) => s.model_names || [])),
  ].sort();
  const [search, setSearch] = useState('');
  const [name, setName] = useState(
    action.model ||
      sources.find((s) => s.model_names?.length)?.model_names?.[0] ||
      names[0] ||
      '',
  );
  const [lane, setLane] = useState(
    (action.kind === 'diagnose' && action.lane) ||
      sources.find((s) => s.model_names?.includes(name))?.lane ||
      'stable',
  );
  const [excluded, setExcluded] = useState<string[]>([]);
  const pool = useModelOpsPoolsQuery(name ? [name] : []);
  const reveal = useDelayedReveal(pool.isPending);
  const entries = pool.data?.[name]?.[lane as ModelOpsSource['lane']] ?? [];
  const stopped = laneOptions.some((l) => l.value === lane && l.stopped);
  const selectModel = (next: string) => {
    setName(next);
    setSearch('');
    setExcluded([]);
    const candidates = sources.filter((s) => s.model_names?.includes(next));
    if (!candidates.some((s) => s.lane === lane))
      setLane(candidates[0]?.lane || lane);
  };
  const matches = names.filter((m) =>
    m.toLowerCase().includes(search.toLowerCase()),
  );
  return (
    <Modal
      open
      sheet='full'
      className='sp-dialog lazu-modal-content--wide'
      onOpenChange={(v) => {
        if (!v) onAction(null);
      }}
      title={t('page.console.modelOps.supply.inventory.diagnose')}
      description={t('page.console.modelOps.supply.inventory.estimate')}
      body={
        <div className='sp-stack'>
          <div className='sp-flex sp-route-choice'>
            <Input
              type='search'
              className='sp-grow'
              aria-label={t('page.console.modelOps.supply.inventory.findModel')}
              placeholder={t(
                'page.console.modelOps.supply.inventory.findModel',
              )}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && matches[0]) selectModel(matches[0]);
              }}
            />
            <Select
              aria-label={t('page.console.modelOps.supply.dialog.lane')}
              options={laneOptions}
              value={lane}
              onValueChange={(v) => {
                setLane(v);
                setExcluded([]);
              }}
            />
          </div>
          {search ? (
            <div className='sp-picker'>
              {matches.map((m) => (
                <button
                  type='button'
                  key={m}
                  className='sp-item sp-plain sp-mono'
                  onClick={() => selectModel(m)}
                >
                  {m}
                </button>
              ))}
              {!matches.length &&
                t('page.console.modelOps.supply.inventory.noMatches')}
            </div>
          ) : names.length ? (
            <Select
              aria-label={t('page.console.modelOps.supply.colModel')}
              value={name}
              options={names.map((value) => ({ label: value, value }))}
              onValueChange={selectModel}
            />
          ) : null}
          {search ? null : !name ? (
            t('page.console.modelOps.supply.inventory.noModels')
          ) : pool.isError ? (
            <Button variant='secondary' onClick={() => void pool.refetch()}>
              {t('page.console.modelOps.supply.inventory.retry')}
            </Button>
          ) : pool.isPending ? (
            reveal && <PendingBlock height={90} />
          ) : (
            <>
              <div className='sp-flex sp-summary'>
                {stopped
                  ? t('page.console.modelOps.lanes.stopped')
                  : verdict(t, entries, [])}
                {excluded.length > 0 && (
                  <>
                    <ArrowRight size={14} />
                    {verdict(t, entries, excluded)}
                    <span className='sp-grow' />
                    <Button
                      size='sm'
                      variant='ghost'
                      onClick={() => setExcluded([])}
                    >
                      {t('page.console.modelOps.supply.inventory.reset')}
                    </Button>
                  </>
                )}
              </div>
              {entries.map((e) => {
                const id = String(e.channel_id);
                const s = sources.find((item) => String(item.id) === id);
                const removed = excluded.includes(id);
                return (
                  <div key={id} className='sp-item'>
                    <div className='sp-flex'>
                      <strong>{e.name}</strong>
                      {s && <ChannelId source={s} />}
                      <span className='sp-grow' />
                      <span className='sp-chip'>
                        {routeRoleLabel(
                          entries.filter(
                            (item) => item === e || available(item),
                          ),
                          e,
                          t,
                        )}
                      </span>
                    </div>
                    <div className='sp-sub'>
                      {[
                        routeCondition(e, t),
                        formatRate(e.health.success_rate),
                        formatLatency(e.health.avg_latency_ms),
                        ...usageLines(e.quota_runtime, t),
                      ].join(' · ')}
                    </div>
                    <div className='sp-flex'>
                      {!stopped && available(e) && (
                        <Button
                          size='sm'
                          variant={removed ? 'soft-danger' : 'soft'}
                          onClick={() =>
                            setExcluded(
                              removed
                                ? excluded.filter((v) => v !== id)
                                : [...excluded, id],
                            )
                          }
                        >
                          {removed
                            ? t(
                                'page.console.modelOps.supply.inventory.restore',
                              )
                            : t(
                                'page.console.modelOps.supply.inventory.simulate',
                              )}
                        </Button>
                      )}
                      {s && (
                        <>
                          <span className='sp-grow' />
                          <Link to={logPath(s, true)}>
                            {t('page.console.modelOps.supply.inventory.errors')}
                          </Link>
                          <Button
                            size='sm'
                            variant='ghost'
                            onClick={() =>
                              onAction({ kind: 'test', source: s, model: name })
                            }
                          >
                            {t('page.console.modelOps.supply.test')}
                          </Button>
                          <Button
                            size='sm'
                            variant='secondary'
                            onClick={() => onLocate(s)}
                          >
                            {t('page.console.modelOps.supply.inventory.locate')}
                          </Button>
                        </>
                      )}
                    </div>
                  </div>
                );
              })}
            </>
          )}
        </div>
      }
    />
  );
}

type Result = {
  model: string;
  outcome: 'ok' | 'fail' | 'skip';
  detail: string;
};
function ChannelTest({
  source: s,
  model,
  onRefresh,
  onAction,
}: { source: ModelOpsSource; model?: string } & Pick<
  Props,
  'onRefresh' | 'onAction'
>) {
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  const names = s.model_names || [];
  const [choice, setChoice] = useState(
    model ?? (names.length === 1 ? names[0] : ''),
  );
  const [results, setResults] = useState<Result[]>([]);
  const [running, setRunning] = useState('');
  const [stopped, setStopped] = useState(false);
  const [total, setTotal] = useState(0);
  const cancel = useRef<AbortController>();
  useEffect(() => () => cancel.current?.abort(), []);
  const run = async (models: string[]) => {
    const controller = new AbortController();
    cancel.current = controller;
    setResults([]);
    setStopped(false);
    setTotal(models.length);
    for (const name of models) {
      if (controller.signal.aborted) break;
      setRunning(name);
      let result: Result;
      try {
        const data = unwrap<{ skipped?: boolean; time: number }>(
          await API.get('/api/channel/test/' + s.id, {
            params: { model: name },
            skipErrorHandler: true,
            signal: controller.signal,
          }),
        );
        result = {
          model: name,
          outcome: data.skipped ? 'skip' : 'ok',
          detail: data.skipped
            ? t('page.console.modelOps.supply.inventory.skipped')
            : formatLatency(data.time * 1000),
        };
      } catch (err) {
        if (controller.signal.aborted) break;
        const info = readApiError(err);
        result = {
          model: name,
          outcome: 'fail',
          detail: [
            errorMessage(err),
            info.details.cause_code,
            info.details.status,
            info.requestId,
          ]
            .filter(Boolean)
            .join(' · '),
        };
      }
      setResults((prev) => [...prev, result]);
    }
    setStopped(controller.signal.aborted);
    setRunning('');
    onRefresh();
  };
  const failures = results.filter((r) => r.outcome === 'fail');
  return (
    <Modal
      open
      sheet='full'
      className='sp-dialog'
      title={
        t('page.console.modelOps.supply.test') +
        ' · ' +
        s.name +
        ' #' +
        s.internal_id
      }
      description={t('page.console.modelOps.supply.inventory.testHint')}
      onOpenChange={(v) => {
        if (!v) onAction(null);
      }}
      body={
        <div className='sp-stack'>
          {names.length ? (
            <Select
              aria-label={t('page.console.modelOps.supply.colModel')}
              disabled={!!running}
              value={choice}
              options={[
                {
                  value: '',
                  label:
                    t('page.console.modelOps.supply.testAll') +
                    ' (' +
                    names.length +
                    ')',
                },
                ...names.map((value) => ({ value, label: value })),
              ]}
              onValueChange={(v) => {
                setChoice(v);
                setResults([]);
              }}
            />
          ) : (
            t('page.console.modelOps.supply.inventory.noModels')
          )}
          {results.map((r) => (
            <div key={r.model} className='sp-flex sp-item'>
              <b className='sp-mono'>{r.model}</b>
              <span className='sp-grow' />
              {r.outcome === 'ok' ? (
                <CircleCheck size={15} className='is-primary' />
              ) : r.outcome === 'fail' ? (
                <CircleAlert size={15} className='is-none' />
              ) : null}
              {r.detail}
            </div>
          ))}
          <div role='status'>
            {running
              ? results.length + 1 + ' / ' + total + ' · ' + running
              : stopped
                ? t('page.console.modelOps.supply.inventory.aborted')
                : results.length
                  ? t('page.console.modelOps.testDone') +
                    ' · ' +
                    results.length +
                    ' / ' +
                    t('page.console.modelOps.supply.inventory.failed') +
                    ' ' +
                    failures.length
                  : null}
          </div>
        </div>
      }
      footer={
        <>
          {running ? (
            <Button variant='secondary' onClick={() => cancel.current?.abort()}>
              {t('page.console.modelOps.supply.inventory.stop')}
            </Button>
          ) : failures.length > 0 ? (
            <Button
              variant='secondary'
              onClick={() => void run(failures.map((f) => f.model))}
            >
              {t('page.console.modelOps.supply.inventory.retryFailures')}
            </Button>
          ) : null}
          <Button
            variant='primary'
            disabled={!names.length}
            loading={!!running}
            onClick={() => void run(choice ? [choice] : names)}
          >
            {t('page.console.modelOps.supply.inventory.start')}
          </Button>
        </>
      }
    />
  );
}

export function ChannelActions(props: Props) {
  const { action, onAction, onDelete, onRefresh } = props;
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  const [typed, setTyped] = useState('');
  const [busy, setBusy] = useState(false);
  const source = action.kind === 'diagnose' ? null : action.source;
  const remove = action.kind === 'delete';
  const enabling = source?.status !== 1;
  const health = action.kind === 'health';
  const names = source?.model_names || [];
  const pools = useChannelPools(
    health || remove || (action.kind === 'status' && !enabling) ? names : [],
  );
  const reveal = useDelayedReveal(pools.pending);
  if (action.kind === 'diagnose' || !source) return <RouteCheck {...props} />;
  if (action.kind === 'test')
    return <ChannelTest {...props} source={source} model={action.model} />;
  const title = health
    ? t('page.console.modelOps.supply.inventory.health')
    : remove
      ? t('page.console.modelOps.supply.dialog.delete')
      : enabling
        ? t('page.console.modelOps.supply.inventory.enable')
        : t('page.console.modelOps.supply.inventory.disable');
  const close = () => onAction(null);
  const confirm = async () => {
    if (remove) {
      onDelete(source);
      close();
      return;
    }
    const update = async (status: number) =>
      unwrap<{ changed: boolean }>(
        await API.put(
          '/api/channel/' + source.id + '/status',
          { status },
          { skipErrorHandler: true },
        ),
      );
    setBusy(true);
    try {
      const result = await update(enabling ? 1 : 2);
      onRefresh();
      close();
      const message = title + ' · ' + source.name;
      if (source.status === 3 || !result.changed) notify.success(message);
      else
        offerUndo({
          message,
          restored: t('undo.channel.restored', { name: source.name }),
          undo: () => update(source.status),
          onUndone: onRefresh,
        });
    } catch (err) {
      showError(err);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      sheet='full'
      className='sp-dialog lazu-modal-content--wide'
      busy={busy}
      title={title + ' · ' + source.name + ' #' + source.internal_id}
      description={
        health
          ? [
              channelStates(t)[channelState(source)],
              formatRate(source.health.success_rate),
              formatLatency(source.health.avg_latency_ms),
              t('page.console.modelOps.supply.inventory.failed') +
                ' ' +
                source.health.error_count +
                ' / ' +
                source.health.request_count,
            ].join(' · ')
          : remove
            ? t('page.console.modelOps.supply.inventory.deleteHint')
            : enabling
              ? t('page.console.modelOps.supply.inventory.enableHint')
              : t('page.console.modelOps.supply.inventory.impact')
      }
      onOpenChange={(v) => {
        if (!v && !busy) close();
      }}
      body={
        <div className='sp-stack'>
          {health && (
            <>
              <ModelOpsBars
                label={source.name}
                buckets={source.health.buckets || []}
                height={32}
                probed={source.health.source === 'probe' ? 'idle' : undefined}
              />
              <div className='sp-flex'>
                <Link to={logPath(source)}>
                  {t('page.console.modelOps.supply.inventory.logs')}
                </Link>
                <Link to={logPath(source, true)}>
                  {t('page.console.modelOps.supply.inventory.errors')}
                </Link>
              </div>
            </>
          )}
          {pools.pending ? (
            reveal && <PendingBlock height={88} />
          ) : pools.error ? (
            <Button variant='secondary' onClick={pools.retry}>
              {t('page.console.modelOps.supply.inventory.retry')}
            </Button>
          ) : health || remove || !enabling ? (
            <>
              {!names.length &&
                t('page.console.modelOps.supply.inventory.noModels')}
              {names.map((model) => {
                const entries = pools.data[model]?.[source.lane] || [];
                const self = entries.find(
                  (e) => String(e.channel_id) === String(source.id),
                );
                return (
                  <div className='sp-flex sp-item' key={model}>
                    <button
                      type='button'
                      className='sp-plain sp-mono'
                      onClick={() =>
                        onAction({ kind: 'diagnose', model, lane: source.lane })
                      }
                    >
                      {model}
                    </button>
                    <span className='sp-grow' />
                    {health ? (
                      <>
                        {self
                          ? formatRate(self.health.success_rate) +
                            ' · ' +
                            formatLatency(self.health.avg_latency_ms)
                          : '—'}
                        <Button
                          variant='soft'
                          size='sm'
                          onClick={() =>
                            onAction({ kind: 'test', source, model })
                          }
                        >
                          {t('page.console.modelOps.supply.test')}
                        </Button>
                      </>
                    ) : props.laneOptions.some(
                        (l) => l.value === source.lane && l.stopped,
                      ) ? (
                      t('page.console.modelOps.lanes.stopped')
                    ) : !self ? (
                      t('page.console.modelOps.supply.inventory.unknown')
                    ) : (
                      <>
                        {verdict(t, entries, [])}
                        <ArrowRight size={13} />
                        {verdict(t, entries, [String(source.id)])}
                      </>
                    )}
                  </div>
                );
              })}
            </>
          ) : null}
          {remove && (
            <label>
              {t('page.console.modelOps.supply.inventory.typeId')}{' '}
              <b>{source.internal_id}</b>
              <Input
                autoComplete='off'
                inputMode='numeric'
                value={typed}
                onChange={(e) => setTyped(e.target.value)}
              />
            </label>
          )}
        </div>
      }
      footer={
        health ? null : (
          <>
            <Button variant='secondary' disabled={busy} onClick={close}>
              {t('common.cancel')}
            </Button>
            <Button
              variant={enabling && !remove ? 'primary' : 'danger'}
              disabled={
                pools.pending ||
                pools.error ||
                (remove &&
                  (!source.internal_id || typed !== String(source.internal_id)))
              }
              loading={busy}
              onClick={() => void confirm()}
            >
              {title}
            </Button>
          </>
        )
      }
    />
  );
}
