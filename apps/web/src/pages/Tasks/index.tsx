/* 生成任务 (brand/console.md): status and type switches with a search, then
 * one row per job — the result, the prompt, its reference images, model and
 * spec, status, cost and the download. A row opens under itself into the
 * result, the whole prompt and the job's facts; the result opens in the
 * viewer. Phones get a card per job that opens the same detail as a sheet.
 * 上传的文件 stays one more type, listing what the caller uploaded. */
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { Copy, Download, Search } from 'lucide-react';
import { Fragment, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router-dom';
import { useDebouncedCallback } from 'use-debounce';
import {
  formatTaskCost,
  formatTaskFullTime,
  formatTaskRemaining,
  formatTaskSeconds,
  formatTaskShortTime,
  shortTaskId,
} from './format';
import {
  copyWithToast,
  isActive,
  RefStrip,
  taskFile,
  taskKeyName,
  taskSpecText,
  taskState,
  TaskFrame,
  TaskStateDot,
  type ConsoleTask,
} from './task-parts';
import { TasksEmpty } from './TasksEmpty';
import { TaskViewer } from './TaskViewer';
import { UploadsTable, fetchUploads } from './UploadsTable';
import { Button, buttonVariants } from '../../components/ui/button';
import { ErrorState } from '../../components/ui/error-state';
import { Modal } from '../../components/ui/modal';
import { createSearchParams } from '../../components/ui/table-tools';
import { API } from '../../helpers/api';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import { getUsageProjectScope } from '../../hooks/usage-logs/usageProjectScope';
import {
  useUsageRange,
  type UsageRangePreset,
} from '../../hooks/usage-logs/usageRange';
import { useUsageScope } from '../../hooks/usage-logs/useUsageScope';
import { unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';
import { UserIdentity } from '../Log/log-support';
import { FilteredEmpty } from '../Log/usage-empty';
import '../Log/log-table.css';
import './tasks.css';
import type { TFunction } from 'i18next';

type TaskSummary = { active: number };

type TaskPage = {
  items: ConsoleTask[];
  total: number;
  summary: TaskSummary;
};

const TK = 'page.console.tasks';
const PAGE_SIZE = 20;
const ACTIVE_POLL_MS = 10_000;
const STATUSES = ['', 'active', 'succeeded', 'failed'] as const;
const KINDS = ['', 'video', 'image', 'uploads'] as const;
type TaskKind = (typeof KINDS)[number];
/* A prompt this long or shorter shows whole; longer ones clip at six lines
   with 展开全部. */
const SHORT_PROMPT = 120;

function CopyPrompt({ t, task }: { t: TFunction; task: ConsoleTask }) {
  if (!task.prompt) return null;
  return (
    <button
      data-owns-chrome
      className='tk-link'
      onClick={(event) => {
        event.stopPropagation();
        void copyWithToast(task.prompt || '', t);
      }}
      type='button'
    >
      <Copy aria-hidden='true' size={13} />
      {t(`${TK}.list.copyPrompt`)}
    </button>
  );
}

function PromptBox({ t, task }: { t: TFunction; task: ConsoleTask }) {
  const prompt = task.prompt || '';
  const long = [...prompt].length > SHORT_PROMPT;
  const [open, setOpen] = useState(false);
  return (
    <div className='tk-pbox'>
      <div
        className='tk-pbox__text'
        data-clip={long && !open ? 'true' : undefined}
      >
        {prompt || '—'}
      </div>
      {long ? (
        <div className='tk-pbox__more'>
          <span>{t(`${TK}.list.chars`, { n: [...prompt].length })}</span>
          <button
            data-owns-chrome
            onClick={() => setOpen((value) => !value)}
            type='button'
          >
            {open ? t(`${TK}.list.collapse`) : t(`${TK}.list.expand`)}
          </button>
        </div>
      ) : null}
    </div>
  );
}

function TaskDetail({
  admin,
  nowSec,
  onView,
  t,
  task,
}: {
  admin: boolean;
  nowSec: number;
  onView: (index: number) => void;
  t: TFunction;
  task: ConsoleTask;
}) {
  const file = taskFile(task);
  const refs = task.reference_urls ?? [];
  const state = taskState(task, nowSec, t);
  const began = task.started_at || task.created_at;
  const expiresAt = task.artifact?.expires_at;
  return (
    <div className='tk-detail'>
      <div className='tk-detail__media'>
        <TaskFrame big onOpen={() => onView(0)} t={t} task={task} />
      </div>

      <div className='tk-detail__main'>
        <div>
          <div className='tk-detail__head'>
            <span>Prompt</span>
            <CopyPrompt t={t} task={task} />
          </div>
          <PromptBox key={task.id} t={t} task={task} />
          {task.error?.message ? (
            <pre className='tk-detail__error'>
              {task.error.code ? `${task.error.code}: ` : ''}
              {task.error.message}
            </pre>
          ) : null}
        </div>
        {refs.length ? (
          <div>
            <div className='tk-detail__head'>
              <span>{t(`${TK}.list.refs`)}</span>
            </div>
            <div className='tk-detail__refs'>
              {refs.map((url, index) => (
                <button
                  data-owns-chrome
                  className='tk-detail__ref'
                  key={url}
                  onClick={() => onView((file ? 1 : 0) + index)}
                  type='button'
                >
                  <img
                    alt=''
                    loading='lazy'
                    referrerPolicy='no-referrer'
                    src={url}
                  />
                  <span>{t(`${TK}.list.refN`, { n: index + 1 })}</span>
                </button>
              ))}
            </div>
          </div>
        ) : null}
        <div className='tk-detail__actions'>
          {file ? (
            <>
              <a
                className={buttonVariants({ variant: 'primary' })}
                download
                href={file}
                rel='noreferrer'
                target='_blank'
              >
                <Download aria-hidden='true' size={15} />
                {t(`${TK}.detail.download`)}
              </a>
              <button
                data-owns-chrome
                className='tk-link'
                onClick={() => void copyWithToast(file, t)}
                type='button'
              >
                {t(`${TK}.detail.copyLink`)}
              </button>
            </>
          ) : null}
          {task.request_id ? (
            <Link
              className='tk-link'
              to={`/console/usage?tab=logs&request=${encodeURIComponent(task.request_id)}`}
            >
              {t(`${TK}.list.viewLog`)}
            </Link>
          ) : null}
        </div>
      </div>

      <dl className='tk-facts'>
        <dt>{t(`${TK}.col.status`)}</dt>
        <dd>{state.label}</dd>
        {admin ? (
          <>
            <dt>{t('page.console.log.column.user')}</dt>
            <dd>
              {task.username || '—'}
              {task.user_id ? ` #${task.user_id}` : ''}
            </dd>
          </>
        ) : null}
        <dt>{t(`${TK}.col.model`)}</dt>
        <dd>{task.model}</dd>
        <dt>{t(`${TK}.col.spec`)}</dt>
        <dd>{taskSpecText(task, t)}</dd>
        <dt>Key</dt>
        <dd>{taskKeyName(task, t)}</dd>
        <dt>{t(`${TK}.list.began`)}</dt>
        <dd>{formatTaskFullTime(began)}</dd>
        <dt>{t(`${TK}.col.took`)}</dt>
        <dd>
          {task.completed_at
            ? formatTaskSeconds(task.completed_at - began, t)
            : isActive(task)
              ? t(`${TK}.took.waiting`, {
                  time: formatTaskSeconds(nowSec - task.created_at, t),
                })
              : '—'}
        </dd>
        <dt>{t(`${TK}.col.cost`)}</dt>
        <dd>
          {isActive(task)
            ? t(`${TK}.cost.held`, {
                amount: formatTaskCost(task.hold_microusd),
              })
            : formatTaskCost(task.charge_microusd)}
        </dd>
        {task.refund_microusd ? (
          <>
            <dt>{t(`${TK}.detail.refund`)}</dt>
            <dd>{formatTaskCost(task.refund_microusd)}</dd>
          </>
        ) : null}
        {expiresAt ? (
          <>
            <dt>{t(`${TK}.list.fileExpires`)}</dt>
            <dd>
              {formatTaskFullTime(expiresAt, false)}
              <div className='tk-cap'>
                {expiresAt > nowSec
                  ? t(`${TK}.list.left`, {
                      left: formatTaskRemaining(expiresAt, nowSec, t),
                    })
                  : t(`${TK}.keep.gone`)}
              </div>
            </dd>
          </>
        ) : null}
        <dt>Task ID</dt>
        <dd>
          <span className='tk-facts__id'>
            <span title={task.id}>{shortTaskId(task.id)}</span>
            <button
              data-owns-chrome
              aria-label={`${t('page.console.tables.copy')} Task ID`}
              className='tk-icon'
              onClick={() => void copyWithToast(task.id, t)}
              type='button'
            >
              <Copy aria-hidden='true' size={13} />
            </button>
          </span>
        </dd>
      </dl>
    </div>
  );
}

function DownloadButton({ t, task }: { t: TFunction; task: ConsoleTask }) {
  const file = taskFile(task);
  if (!file) return <span className='tk-cap'>—</span>;
  return (
    <a
      className='tk-dl'
      download
      href={file}
      rel='noreferrer'
      target='_blank'
      onClick={(event) => event.stopPropagation()}
    >
      <Download aria-hidden='true' size={14} />
      {t(`${TK}.detail.download`)}
    </a>
  );
}

function CostCell({ t, task }: { t: TFunction; task: ConsoleTask }) {
  if (isActive(task))
    return (
      <>
        <span className='tk-money'>{formatTaskCost(task.hold_microusd)}</span>
        <div className='tk-cap'>{t(`${TK}.list.held`)}</div>
      </>
    );
  return (
    <span
      className='tk-money'
      data-zero={task.charge_microusd ? undefined : 'true'}
    >
      {formatTaskCost(task.charge_microusd)}
    </span>
  );
}

function PhoneCard({
  nowSec,
  onOpen,
  onView,
  t,
  task,
}: {
  nowSec: number;
  onOpen: () => void;
  onView: () => void;
  t: TFunction;
  task: ConsoleTask;
}) {
  const state = taskState(task, nowSec, t);
  const spec = [task.model, ...taskSpecText(task, t).split(' · ')]
    .filter((part) => part && part !== '—' && !/^\d+:\d+$/.test(part))
    .join(' · ');
  return (
    <article className='tk-pcard'>
      <div className='tk-pcard__top'>
        <TaskFrame onOpen={onView} t={t} task={task} />
        <button
          data-owns-chrome
          className='tk-pcard__body'
          onClick={onOpen}
          type='button'
        >
          <span className='tk-pcard__prompt'>{task.prompt || '—'}</span>
          <span className='tk-pcard__spec'>{spec}</span>
          <span className='tk-pcard__line'>
            <span className='tk-state'>
              <TaskStateDot tone={state.tone} />
              {[state.label, state.sub].filter(Boolean).join(' · ')}
            </span>
            <b>
              {isActive(task)
                ? `${formatTaskCost(task.hold_microusd)} ${t(`${TK}.list.held`)}`
                : formatTaskCost(task.charge_microusd)}
            </b>
          </span>
        </button>
      </div>
      <div className='tk-pcard__foot'>
        <CopyPrompt t={t} task={task} />
        {taskFile(task) ? (
          <DownloadButton t={t} task={task} />
        ) : (
          <span className='tk-cap'>{t(`${TK}.list.noFile`)}</span>
        )}
      </div>
    </article>
  );
}

export default function TasksPage() {
  const { t } = useTranslation();
  const narrow = useIsMobile();
  // Platform scope (administrators) reads every account's jobs, with who
  // made each; everyone else reads their project's.
  const { activeScope, admin } = useUsageScope();
  const [searchParams, setSearchParams] = useSearchParams();
  const status = searchParams.get('status') || '';
  const openId = searchParams.get('task') || '';
  const kindParam = searchParams.get('kind') || '';
  const kind: TaskKind = (KINDS as readonly string[]).includes(kindParam)
    ? (kindParam as TaskKind)
    : '';
  const uploads = kind === 'uploads';
  const [page, setPage] = useState(1);
  const [draft, setDraft] = useState(searchParams.get('q') || '');
  const q = searchParams.get('q') || '';
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000));
  const [viewing, setViewing] = useState<{ id: string; at: number } | null>(
    null,
  );

  const activeProjectId =
    activeScope.plane === 'customer' && activeScope.project?.isShared
      ? activeScope.project.id
      : undefined;
  const project = useMemo(
    () => getUsageProjectScope(searchParams.toString(), activeProjectId),
    [activeProjectId, searchParams],
  );
  /* A preset leaves the end open so tasks still running keep showing; a
     custom range closes it. */
  const { range, setPreset } = useUsageRange();
  const start = range.start;
  const end = range.preset === 'custom' ? range.end : undefined;
  useEffect(() => setPage(1), [start, end]);
  const jobKind = uploads ? '' : kind;
  const params = { admin, status, start, end, q, page, project, kind: jobKind };
  const tasksURL = admin ? '/api/log/tasks' : '/api/log/self/tasks';

  const query = useQuery({
    queryKey: queryKeys.console.table('tasks', params),
    queryFn: async () => {
      const search = createSearchParams({
        p: page,
        page_size: PAGE_SIZE,
        project_id: project.project_id,
        end_timestamp: end,
        kind: jobKind || undefined,
        q: q || undefined,
        start_timestamp: start,
        status: status || undefined,
        token_id: project.token_id,
        user_id: project.user_id,
      });
      return unwrap<TaskPage>(await API.get(`${tasksURL}?${search}`));
    },
    enabled: !uploads,
    placeholderData: keepPreviousData,
    refetchInterval: (state) =>
      (state.state.data?.summary?.active ?? 0) > 0 ? ACTIVE_POLL_MS : false,
  });
  /* Whether anything was ever generated here, whatever the range: an empty
     range is one sentence, an account that has never made an image or a
     video gets the way to make one. */
  const ever = useQuery({
    queryKey: queryKeys.console.table('tasks-ever', { admin, project }),
    queryFn: async () => {
      const search = createSearchParams({
        p: 1,
        page_size: 1,
        project_id: project.project_id,
        token_id: project.token_id,
        user_id: project.user_id,
      });
      return unwrap<TaskPage>(await API.get(`${tasksURL}?${search}`)).total;
    },
  });
  const uploadsCount = useQuery({
    queryKey: queryKeys.console.table('uploads-count', {}),
    queryFn: async () => (await fetchUploads(1)).length,
    enabled: !admin && ever.data === 0,
  });
  const neverGenerated = !admin && ever.data === 0 && !uploads;

  const data = query.data;
  const items = data?.items ?? [];
  const hasActive = (data?.summary?.active ?? 0) > 0;

  useEffect(() => {
    if (!hasActive) return undefined;
    const timer = window.setInterval(
      () => setNowSec(Math.floor(Date.now() / 1000)),
      1000,
    );
    return () => window.clearInterval(timer);
  }, [hasActive]);

  const setParam = (key: string, value: string) => {
    const next = new URLSearchParams(searchParams);
    if (value) next.set(key, value);
    else next.delete(key);
    setSearchParams(next, { replace: true });
    if (key !== 'task') setPage(1);
  };

  const applySearch = useDebouncedCallback(
    (value: string) => setParam('q', value.trim()),
    400,
  );

  const pickKind = (value: TaskKind) => {
    const next = new URLSearchParams(searchParams);
    if (value) next.set('kind', value);
    else next.delete('kind');
    next.delete('task');
    if (value === 'uploads') next.delete('status');
    setSearchParams(next, { replace: true });
    setPage(1);
  };

  const seg = <V extends string>(
    label: string,
    values: readonly V[],
    current: V,
    name: (value: V) => string,
    pick: (value: V) => void,
    className = '',
  ) => (
    <div
      aria-label={label}
      className={`logv2-seg usage-seg ${className}`}
      role='group'
    >
      {values.map((value) => (
        <button
          data-owns-chrome
          aria-pressed={current === value}
          className='logv2-seg__button'
          data-active={current === value ? 'true' : undefined}
          key={value || 'all'}
          onClick={() => pick(value)}
          type='button'
        >
          {name(value)}
        </button>
      ))}
    </div>
  );
  const kindSwitch = seg(
    t(`${TK}.kind.label`),
    KINDS,
    kind,
    (value) => t(`${TK}.kind.${value || 'allTypes'}`),
    pickKind,
  );
  const statusSwitch = seg(
    t(`${TK}.filter.status`),
    STATUSES,
    status as (typeof STATUSES)[number],
    (value) => t(`${TK}.filter.${value || 'all'}`),
    (value) => setParam('status', value),
    narrow ? 'tk-seg--fill' : '',
  );

  if (neverGenerated) {
    return (
      <div className='tasks-page'>
        {uploadsCount.data ? (
          <div className='tasks-filters'>{kindSwitch}</div>
        ) : null}
        <TasksEmpty />
      </div>
    );
  }

  const totalPages = Math.max(1, Math.ceil((data?.total ?? 0) / PAGE_SIZE));
  const viewTask = viewing
    ? items.find((task) => task.id === viewing.id)
    : undefined;
  const openTask =
    narrow && openId ? items.find((task) => task.id === openId) : undefined;
  const columns = admin ? 8 : 7;
  /* An empty list names what was asked and offers the way back: clear the
     search and switches, or look further back (the E09 board). */
  const narrowed = Boolean(q || status || kind);
  const widerPreset =
    /* Phones offer three presets, so 90 天 is not one to switch to. */
    (
      { '24h': '7d', '7d': '30d', '30d': narrow ? undefined : '90d' } as Record<
        string,
        UsageRangePreset | undefined
      >
    )[range.preset];
  const rangeName = (preset: string) =>
    t(`page.console.log.session.range.${preset}`);
  const what = kind === 'video' || kind === 'image' ? kind : 'any';
  const clearAll = () => {
    const next = new URLSearchParams(searchParams);
    ['q', 'status', 'kind', 'task'].forEach((key) => next.delete(key));
    setSearchParams(next, { replace: true });
    setDraft('');
    setPage(1);
  };
  const emptyState = query.isLoading ? (
    <div className='tasks-empty'>{t('page.system.loading.title')}</div>
  ) : query.isError && !query.data ? (
    <ErrorState
      action={
        <Button
          onClick={() => void query.refetch()}
          size='sm'
          variant='secondary'
        >
          {t('common.retry', { defaultValue: '重试' })}
        </Button>
      }
      error={query.error}
    />
  ) : (
    <FilteredEmpty
      actions={
        narrowed || widerPreset ? (
          <>
            {narrowed ? (
              <Button
                onClick={clearAll}
                size='sm'
                type='button'
                variant='secondary'
              >
                {t('page.console.log.session.list.clearAll')}
              </Button>
            ) : null}
            {widerPreset ? (
              <Button
                onClick={() => setPreset(widerPreset)}
                size='sm'
                type='button'
                variant='ghost'
              >
                {t('page.console.usage.empty.widen', {
                  range: rangeName(widerPreset),
                })}
              </Button>
            ) : null}
          </>
        ) : null
      }
      description={
        q && range.preset !== 'custom'
          ? t(`${TK}.noMatch.queryWhy.${what}`, {
              range: rangeName(range.preset),
            })
          : undefined
      }
      title={
        q
          ? t(`${TK}.noMatch.query.${what}`, { q })
          : !narrowed
            ? t(`${TK}.empty`)
            : range.preset === 'custom'
              ? t(`${TK}.noMatch.custom`)
              : t(`${TK}.noMatch.range`, { range: rangeName(range.preset) })
      }
    />
  );

  return (
    <div className='tasks-page'>
      <div className='tasks-filters'>
        {uploads ? null : statusSwitch}
        {/* Phones show the type switch only when one is picked, to clear it. */}
        {narrow && !kind ? null : kindSwitch}
        {/* Searches as you type, like the other usage tabs. */}
        <form
          className='tasks-search'
          role='search'
          onSubmit={(event) => {
            event.preventDefault();
            applySearch.flush();
          }}
        >
          <Search aria-hidden='true' size={14} />
          <label className='sr-only' htmlFor='tasks-q'>
            {t(`${TK}.filter.search`)}
          </label>
          <input
            id='tasks-q'
            placeholder={
              uploads ? t(`${TK}.uploads.search`) : t(`${TK}.filter.search`)
            }
            type='search'
            value={draft}
            onChange={(event) => {
              setDraft(event.target.value);
              applySearch(event.target.value);
            }}
          />
        </form>
      </div>

      {uploads ? (
        <UploadsTable nowSec={nowSec} q={q} />
      ) : narrow ? (
        <div className='tk-pcards'>
          {items.length === 0 ? (
            <div className='logv2-card tk-card'>{emptyState}</div>
          ) : null}
          {items.map((task) => (
            <PhoneCard
              key={task.id}
              nowSec={nowSec}
              onOpen={() => setParam('task', task.id)}
              onView={() => setViewing({ id: task.id, at: 0 })}
              t={t}
              task={task}
            />
          ))}
        </div>
      ) : items.length === 0 ? (
        <div className='logv2-card tk-card'>{emptyState}</div>
      ) : (
        <div className='logv2-card tk-card'>
          <div className='logv2-scroll'>
            <table className='tk-table'>
              <thead>
                <tr>
                  <th className='tk-col-res' scope='col'>
                    {t(`${TK}.list.result`)}
                  </th>
                  <th scope='col'>Prompt</th>
                  {admin ? (
                    <th className='tk-col-user' scope='col'>
                      {t('page.console.log.column.user')}
                    </th>
                  ) : null}
                  <th className='tk-col-refs' scope='col'>
                    {t(`${TK}.list.refs`)}
                  </th>
                  <th className='tk-col-model' scope='col'>
                    {t(`${TK}.list.modelSpec`)}
                  </th>
                  <th className='tk-col-state' scope='col'>
                    {t(`${TK}.col.status`)}
                  </th>
                  <th className='tk-col-cost tk-r' scope='col'>
                    {t(`${TK}.col.cost`)}
                  </th>
                  <th className='tk-col-act' scope='col'>
                    <span className='sr-only'>
                      {t(`${TK}.detail.download`)}
                    </span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {items.map((task) => {
                  const open = openId === task.id;
                  const state = taskState(task, nowSec, t);
                  const toggle = () => setParam('task', open ? '' : task.id);
                  return (
                    <Fragment key={task.id}>
                      <tr
                        className='tk-row'
                        data-open={open ? 'true' : undefined}
                        onClick={toggle}
                      >
                        <td className='tk-col-res'>
                          <TaskFrame
                            onOpen={() => setViewing({ id: task.id, at: 0 })}
                            t={t}
                            task={task}
                          />
                        </td>
                        <td>
                          <div className='tk-prompt'>{task.prompt || '—'}</div>
                          <div className='tk-meta'>
                            <button
                              data-owns-chrome
                              aria-expanded={open}
                              className='tk-meta__time'
                              onClick={(event) => {
                                event.stopPropagation();
                                toggle();
                              }}
                              type='button'
                            >
                              {formatTaskShortTime(task.created_at)} ·{' '}
                              {taskKeyName(task, t)}
                            </button>
                            <CopyPrompt t={t} task={task} />
                          </div>
                        </td>
                        {admin ? (
                          <td>
                            <UserIdentity
                              name={task.username || '—'}
                              uid={task.user_id}
                            />
                          </td>
                        ) : null}
                        <td>
                          <RefStrip task={task} />
                        </td>
                        <td>
                          <div className='tk-model'>{task.model}</div>
                          <div className='tk-cap'>{taskSpecText(task, t)}</div>
                        </td>
                        <td>
                          <span className='tk-state'>
                            <TaskStateDot tone={state.tone} />
                            {state.label}
                          </span>
                          {state.sub ? (
                            <div className='tk-cap tk-mono'>{state.sub}</div>
                          ) : null}
                        </td>
                        <td className='tk-r'>
                          <CostCell t={t} task={task} />
                        </td>
                        <td className='tk-r'>
                          <DownloadButton t={t} task={task} />
                        </td>
                      </tr>
                      {open ? (
                        <tr className='tk-xp'>
                          <td colSpan={columns}>
                            <TaskDetail
                              admin={admin}
                              nowSec={nowSec}
                              onView={(at) => setViewing({ id: task.id, at })}
                              t={t}
                              task={task}
                            />
                          </td>
                        </tr>
                      ) : null}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {uploads ? (
        <div className='tasks-pager'>
          <span className='logv2-soft'>{t(`${TK}.uploads.retention`)}</span>
        </div>
      ) : (data?.total ?? 0) > PAGE_SIZE ? (
        <div className='tasks-pager'>
          <span>{t(`${TK}.count`, { n: data?.total ?? 0 })}</span>
          <span className='tasks-pager__buttons'>
            <Button
              disabled={page <= 1}
              onClick={() => setPage((value) => Math.max(1, value - 1))}
              size='sm'
              type='button'
              variant='secondary'
            >
              {t(`${TK}.prev`)}
            </Button>
            <span>
              {page} / {totalPages}
            </span>
            <Button
              disabled={page >= totalPages}
              onClick={() => setPage((value) => value + 1)}
              size='sm'
              type='button'
              variant='secondary'
            >
              {t(`${TK}.next`)}
            </Button>
          </span>
        </div>
      ) : null}

      {openTask ? (
        <Modal
          body={
            <TaskDetail
              admin={admin}
              nowSec={nowSec}
              onView={(at) => setViewing({ id: openTask.id, at })}
              t={t}
              task={openTask}
            />
          }
          closeLabel={t('common.close')}
          description={`${formatTaskShortTime(openTask.created_at)} · ${taskKeyName(openTask, t)}`}
          onOpenChange={(value) => {
            if (!value) setParam('task', '');
          }}
          open
          sheet='full'
          title={openTask.model}
        />
      ) : null}
      {viewTask ? (
        <TaskViewer
          onClose={() => setViewing(null)}
          start={viewing?.at ?? 0}
          t={t}
          task={viewTask}
        />
      ) : null}
    </div>
  );
}
