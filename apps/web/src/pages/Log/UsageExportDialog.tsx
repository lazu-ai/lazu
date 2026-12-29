/* 导出: the entry in the table bar and the dialog it opens. The top half
 * drafts an export (time, the page's filters, content, fields, format) and
 * starts it on the server; the bottom half lists the jobs, which keep running
 * with the dialog closed, and the monthly automatic export. */
import { Calendar, ChevronDown, Download, MoreHorizontal } from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router-dom';
import { agentName } from '../../components/ui/agent-badge';
import { Modal } from '../../components/ui/modal';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '../../components/ui/popover';
import { notify } from '../../components/ui/toast';
import { usageReasonLabel } from '../../features/projects/rejections';
import { showError } from '../../helpers/utils';
import { usageScopeNames } from '../../hooks/usage-logs/usageProjectScope';
import { useUsageRange } from '../../hooks/usage-logs/usageRange';
import {
  downloadUsageExport,
  isActiveExport,
  useUsageExportActions,
  useUsageExportEstimate,
  useUsageExportJobs,
  useUsageExportSchedule,
  type UsageExportContent,
  type UsageExportFilters,
  type UsageExportFormat,
  type UsageExportJob,
  type UsageExportParams,
} from '../../hooks/usage-logs/useUsageExports';
import { UsageRangePanel } from '../Usage/UsageRangePanel';
import type { useUsageLogsQuery } from '../../hooks/usage-logs/useUsageLogsQuery';
import type { RangePanelPreset } from '../Usage/UsageRangePanel';

type Logs = ReturnType<typeof useUsageLogsQuery>;
type T = Logs['t'];

const X = 'page.console.log.export';
const HOUR = 3600;
const DAY = 86_400;
const SHOWN_JOBS = 6;

/* The server's column keys, in the order the file lists them. */
const GROUPS: { cols: string[]; key: string }[] = [
  {
    key: 'basic',
    cols: ['time', 'request_id', 'user', 'key', 'model', 'lane'],
  },
  {
    key: 'usage',
    cols: [
      'input_tokens',
      'cache_read_tokens',
      'cache_write_tokens',
      'output_tokens',
      'cost_usd',
    ],
  },
  {
    key: 'status',
    cols: ['status_code', 'retries', 'duration_s', 'ttft_ms', 'output_tps'],
  },
  {
    key: 'source',
    cols: [
      'channel',
      'client',
      'client_version',
      'stream',
      'reasoning_effort',
      'ip',
      'country',
      'session_id',
    ],
  },
];
const COMMON = [
  'time',
  'request_id',
  'user',
  'key',
  'model',
  'lane',
  'status_code',
  'input_tokens',
  'cache_read_tokens',
  'output_tokens',
  'duration_s',
  'cost_usd',
  'channel',
];
/* Only the platform view exports routing columns. */
const OPERATOR_ONLY = new Set(['retries', 'channel']);

type FieldsMode = 'all' | 'common' | 'custom';

/* Which of a job's filters each page chip stands for. */
const CHIP_FIELDS: Record<string, (keyof UsageExportFilters)[]> = {
  channel: ['channel'],
  client: ['client'],
  effort: ['effort_clamped'],
  key: ['token_name'],
  key_id: ['token_id'],
  lane: ['group'],
  model: ['model_name'],
  reason: ['reason'],
  result: ['result'],
  search: ['q', 'model_match', 'user_match', 'token_match', 'channel_match'],
  status: ['status'],
  user: ['user_id', 'username'],
};
type Chip = { key: string; label: string; value: string };

const pad = (n: number) => String(n).padStart(2, '0');
const md = (s: number) => {
  const d = new Date(s * 1000);
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
};
const mdhm = (s: number) => {
  const d = new Date(s * 1000);
  return `${md(s)} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
};
/** "01-01 09:00" on another zone's clock. */
const zoneMdhm = (s: number, timeZone: string) => {
  const part = Object.fromEntries(
    new Intl.DateTimeFormat('en-US', {
      day: '2-digit',
      hour: '2-digit',
      hourCycle: 'h23',
      minute: '2-digit',
      month: '2-digit',
      timeZone,
    })
      .formatToParts(new Date(s * 1000))
      .map((p) => [p.type, p.value]),
  );
  return `${part.month}-${part.day} ${part.hour}:${part.minute}`;
};
const sizeText = (bytes: number) =>
  bytes < 1024 * 1024
    ? `${Math.max(1, Math.round(bytes / 1024))} KB`
    : `${(bytes / 1024 / 1024).toFixed(1)} MB`;
const sameSet = (a: string[], b: string[]) =>
  a.length === b.length && a.every((item) => b.includes(item));

function presetsAt(now: number, t: T): RangePanelPreset[] {
  const d = new Date(now * 1000);
  const thisMonth = new Date(d.getFullYear(), d.getMonth(), 1).getTime() / 1000;
  const lastMonth =
    new Date(d.getFullYear(), d.getMonth() - 1, 1).getTime() / 1000;
  return [
    { id: '24h', label: t(`${X}.preset.24h`), start: now - DAY, end: now },
    { id: '7d', label: t(`${X}.preset.7d`), start: now - 7 * DAY, end: now },
    { id: '30d', label: t(`${X}.preset.30d`), start: now - 30 * DAY, end: now },
    {
      id: 'lastMonth',
      label: t(`${X}.preset.lastMonth`),
      start: lastMonth,
      end: thisMonth,
    },
  ];
}

/** "12-15 07:36 – 现在", "12-01 – 12-10" for whole days, "11 月" for a month. */
function rangeText(start: number, end: number, now: number, t: T) {
  const s = new Date(start * 1000);
  const wholeDays =
    s.getHours() === 0 &&
    s.getMinutes() === 0 &&
    new Date(end * 1000).getHours() === 0 &&
    new Date(end * 1000).getMinutes() === 0;
  if (Math.abs(end - now) < 60) return `${mdhm(start)} – ${t(`${X}.now`)}`;
  if (wholeDays) {
    const last = end - 1;
    const e = new Date(last * 1000);
    if (
      s.getDate() === 1 &&
      new Date(end * 1000).getDate() === 1 &&
      s.getMonth() === e.getMonth()
    )
      return t(`${X}.month`, { month: s.getMonth() + 1 });
    return md(start) === md(last) ? md(start) : `${md(start)} – ${md(last)}`;
  }
  return `${mdhm(start)} – ${mdhm(end)}`;
}

/** The jobs table's short form: days only ("11-16 – 12-16", "11 月"); a
 *  range inside one day keeps its hours. The cell's title has the minutes. */
function jobRangeText(start: number, end: number, t: T) {
  const whole = rangeText(start, end, -1, t);
  if (!whole.includes(':')) return whole;
  const last = end - 1;
  return md(start) === md(last)
    ? `${md(start)} ${mdhm(start).slice(6)}–${mdhm(end).slice(6)}`
    : `${md(start)} – ${md(last)}`;
}

function spanText(start: number, end: number, t: T) {
  const hours = Math.round((end - start) / HOUR);
  const days = Math.floor(hours / 24);
  const rest = hours % 24;
  if (days && rest)
    return t('page.console.usage.range.spanDaysHours', { days, hours: rest });
  if (days) return t('page.console.usage.range.spanDays', { days });
  return t('page.console.usage.range.spanHours', { hours: Math.max(1, hours) });
}

/* The conditions a member, Key or rejection link puts in the address. They
   narrow a customer's log, so its export and its chips carry them as well. */
function scopeFilters(logs: Logs): UsageExportFilters {
  const scope = logs.isAdminUser ? undefined : logs.project;
  const out: UsageExportFilters = {};
  if (scope?.project_id && scope.user_id) out.user_id = scope.user_id;
  if (scope?.token_id) out.token_id = scope.token_id;
  if (scope?.result) out.result = scope.result;
  if (scope?.reason) out.reason = scope.reason;
  if (scope?.effort_clamped) out.effort_clamped = true;
  return out;
}

/** Those conditions as label and value, for the chips and the job list. */
function scopeChips(
  f: UsageExportFilters,
  names: Record<string, string>,
  t: T,
): Chip[] {
  const chips: Chip[] = [];
  const add = (key: string, label: string, value: string) =>
    chips.push({ key, label: t(label), value });
  if (f.user_id)
    add('user', 'page.console.log.pill.user', names[f.user_id] || f.user_id);
  if (f.token_id)
    add('key_id', 'page.console.log.pill.key', names[f.token_id] || f.token_id);
  if (f.result)
    add(
      'result',
      'page.console.log.column.status',
      t('page.console.log.status.failed'),
    );
  if (f.reason)
    add(
      'reason',
      'page.console.log.column.reason',
      usageReasonLabel(f.reason, t),
    );
  if (f.effort_clamped)
    add(
      'effort',
      `${X}.col.reasoning_effort`,
      t('page.console.log.scope.effortLowered'),
    );
  return chips;
}

/** What the page is filtered by, one chip per dimension. */
function pageChips(logs: Logs, names: Record<string, string>, t: T): Chip[] {
  const { filters: f } = logs;
  const chips: Chip[] = [];
  const add = (key: string, value: string) =>
    value &&
    chips.push({ key, label: t(`page.console.log.pill.${key}`), value });
  add('model', f.model_name);
  if (logs.isAdminUser) add('user', f.username || f.user_id);
  add('key', f.token_name);
  if (logs.isAdminUser && f.channel) add('channel', `#${f.channel}`);
  if (f.client)
    add(
      'client',
      f.client === '__none__'
        ? t('page.console.log.breakdown.noClient')
        : agentName(f.client),
    );
  if (f.group)
    chips.push({
      key: 'lane',
      label: t('page.console.log.lane.label'),
      value: t(`page.console.log.lane.${f.group}`),
    });
  if (['2', '5', '6'].includes(f.logType))
    chips.push({
      key: 'status',
      label: t('page.console.log.column.status'),
      value: t(
        f.logType === '2'
          ? 'page.console.log.status.ok'
          : 'page.console.log.status.failed',
      ),
    });
  const typed = [
    f.q,
    f.model_match,
    f.user_match,
    f.token_match,
    f.channel_match,
  ].filter(Boolean);
  if (typed.length)
    chips.push({
      key: 'search',
      label: t(`${X}.search`),
      value: typed.join(' '),
    });
  chips.push(...scopeChips(scopeFilters(logs), names, t));
  return chips;
}

function exportFilters(logs: Logs, off: string[]): UsageExportFilters {
  const f = logs.filters;
  const on = (key: string) => !off.includes(key);
  const out: UsageExportFilters = {};
  if (on('model') && f.model_name) out.model_name = f.model_name;
  if (logs.isAdminUser && on('user')) {
    if (f.user_id) out.user_id = f.user_id;
    if (f.username) out.username = f.username;
  }
  if (on('key') && f.token_name) out.token_name = f.token_name;
  if (logs.isAdminUser && on('channel') && f.channel) out.channel = f.channel;
  if (on('client') && f.client) out.client = f.client;
  if (on('lane') && f.group) out.group = f.group;
  if (on('status') && ['2', '5', '6'].includes(f.logType))
    out.status = f.logType === '2' ? 'success' : 'failed';
  if (on('search')) {
    if (f.q) out.q = f.q;
    if (f.model_match) out.model_match = f.model_match;
    if (f.token_match) out.token_match = f.token_match;
    if (logs.isAdminUser && f.user_match) out.user_match = f.user_match;
    if (logs.isAdminUser && f.channel_match)
      out.channel_match = f.channel_match;
  }
  const scope = scopeFilters(logs);
  if (on('user') && scope.user_id) out.user_id = scope.user_id;
  if (on('key_id') && scope.token_id) out.token_id = scope.token_id;
  if (on('result') && scope.result) out.result = scope.result;
  if (on('reason') && scope.reason) out.reason = scope.reason;
  if (on('effort') && scope.effort_clamped) out.effort_clamped = true;
  if (logs.project?.project_id) out.project_id = logs.project.project_id;
  return out;
}

/** A job's filters, read back as "模型 gpt-6.3-astra，状态 失败". */
function filterSummary(
  filters: UsageExportFilters,
  names: Record<string, string>,
  t: T,
) {
  const parts: string[] = [];
  const add = (key: string, value?: string) =>
    value && parts.push(`${t(`page.console.log.pill.${key}`)} ${value}`);
  add('model', filters.model_name);
  add('user', filters.username);
  add('key', filters.token_name);
  add('channel', filters.channel ? `#${filters.channel}` : '');
  add(
    'client',
    filters.client
      ? filters.client === '__none__'
        ? t('page.console.log.breakdown.noClient')
        : agentName(filters.client)
      : '',
  );
  if (filters.group)
    parts.push(
      `${t('page.console.log.lane.label')} ${t(`page.console.log.lane.${filters.group}`)}`,
    );
  if (filters.status)
    parts.push(
      `${t('page.console.log.column.status')} ${t(
        filters.status === 'success'
          ? 'page.console.log.status.ok'
          : 'page.console.log.status.failed',
      )}`,
    );
  const typed = [
    filters.q,
    filters.model_match,
    filters.user_match,
    filters.token_match,
    filters.channel_match,
  ].filter(Boolean);
  if (typed.length) parts.push(`${t(`${X}.search`)} ${typed.join(' ')}`);
  parts.push(
    ...scopeChips(
      filters.username ? { ...filters, user_id: undefined } : filters,
      names,
      t,
    ).map((chip) => `${chip.label} ${chip.value}`),
  );
  return parts.join(t(`${X}.listSep`)) || t(`${X}.all`);
}

const keyOf = (p: UsageExportParams) =>
  JSON.stringify([
    p.start_at,
    p.end_at,
    p.content,
    p.format,
    [...p.columns].sort(),
    // The server answers in its own order and says whether it is a team's.
    Object.entries(p.filters || {})
      .filter(([name]) => name !== 'team')
      .sort(([a], [b]) => a.localeCompare(b)),
    p.scope,
  ]);

function Seg<V extends string>({
  label,
  onPick,
  options,
  value,
}: {
  label: string;
  onPick: (value: V) => void;
  options: { label: string; value: V }[];
  value: V;
}) {
  return (
    <span aria-label={label} className='logv2-seg logv3-seg' role='group'>
      {options.map((option) => (
        <button
          aria-pressed={option.value === value}
          className='logv2-seg__button'
          data-active={option.value === value ? 'true' : undefined}
          data-owns-chrome
          key={option.value}
          onClick={() => onPick(option.value)}
          type='button'
        >
          {option.label}
        </button>
      ))}
    </span>
  );
}

function JobRow({
  fresh,
  job,
  names,
  onReuse,
  t,
}: {
  fresh: boolean;
  job: UsageExportJob;
  names: Record<string, string>;
  onReuse: (job: UsageExportJob) => void;
  t: T;
}) {
  const { act } = useUsageExportActions();
  const [menu, setMenu] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const now = Math.floor(Date.now() / 1000);
  const run = (kind: 'cancel' | 'remove' | 'rerun' | 'retry') =>
    act.mutate(
      { id: job.id, kind },
      { onError: (error) => showError(error, t(`${X}.actionFailed`)) },
    );
  const download = () =>
    downloadUsageExport(job).catch((error) =>
      showError(error, t(`${X}.downloadFailed`)),
    );
  const columns = job.columns?.length || 0;
  const content =
    job.content === 'rows'
      ? t(`${X}.content.rowsWith`, { count: columns })
      : t(`${X}.content.${job.content}`);
  const left = job.expires_at - now;
  const leftText =
    left >= 2 * DAY
      ? t(`${X}.leftDays`, { count: Math.floor(left / DAY) })
      : t(`${X}.leftHours`, { count: Math.max(1, Math.ceil(left / HOUR)) });
  const active = isActiveExport(job);
  const filters = filterSummary(job.filters || {}, names, t);
  return (
    <tr data-fresh={fresh || undefined}>
      <td className='logv3-xt__mono logv3-xt__muted'>{mdhm(job.created_at)}</td>
      <td
        className='logv3-xt__mono logv3-xt__ink'
        title={`${mdhm(job.start_at)} – ${mdhm(job.end_at)}`}
      >
        {jobRangeText(job.start_at, job.end_at, t)}
      </td>
      <td>
        {job.source === 'monthly'
          ? t(`${X}.content.monthly`, { content })
          : content}
      </td>
      <td className='logv3-xt__muted' title={filters}>
        {filters}
      </td>
      <td className='logv3-xt__mono logv3-xt__ink logv3-xt__num'>
        {job.row_count > 0 || job.status === 'ready'
          ? job.row_count.toLocaleString('en-US')
          : '—'}
      </td>
      <td>
        {confirming ? (
          <span className='logv3-xt__ask'>{t(`${X}.confirmDelete`)}</span>
        ) : job.status === 'running' ? (
          <span className='logv3-xt__progress'>
            <span className='logv3-pbar'>
              <i style={{ width: `${job.progress || 0}%` }} />
            </span>
            <span className='logv3-xt__mono logv3-xt__muted'>
              {job.progress || 0}%
            </span>
          </span>
        ) : job.status === 'queued' ? (
          <span className='logv3-xt__muted'>{t(`${X}.status.queued`)}</span>
        ) : job.status === 'ready' ? (
          <span className='logv3-xt__muted'>
            {job.downloaded_at
              ? `${t(`${X}.downloaded`)} · ${leftText}`
              : leftText}
          </span>
        ) : job.status === 'failed' ? (
          <span className='logv3-xt__bad'>
            {t(`${X}.status.failed`)} ·{' '}
            {t(`${X}.error.${job.error_code || 'export_failed'}`, {
              defaultValue: t(`${X}.error.export_failed`),
            })}
          </span>
        ) : (
          <span className='logv3-xt__faint'>
            {t(`${X}.status.${job.status}`)}
          </span>
        )}
      </td>
      <td className='logv3-xt__actions'>
        <span className='logv3-xt__btns'>
          {confirming ? (
            <>
              <button
                className='logv3-tbtn logv3-tbtn--danger'
                data-owns-chrome
                onClick={() => run('remove')}
                type='button'
              >
                {t(`${X}.delete`)}
              </button>
              <button
                className='logv3-tbtn'
                data-owns-chrome
                onClick={() => setConfirming(false)}
                type='button'
              >
                {t('page.console.dashboard.timePicker.cancel')}
              </button>
            </>
          ) : (
            <>
              {active ? (
                <button
                  className='logv3-link'
                  data-owns-chrome
                  onClick={() => run('cancel')}
                  type='button'
                >
                  {t(`${X}.cancelJob`)}
                </button>
              ) : null}
              {job.status === 'ready' ? (
                <button
                  className='logv3-tbtn'
                  data-owns-chrome
                  onClick={download}
                  type='button'
                >
                  <Download aria-hidden='true' size={13} />
                  {job.format === 'xlsx' ? 'Excel' : 'CSV'}
                  <span className='logv3-xt__size'>{sizeText(job.bytes)}</span>
                </button>
              ) : null}
              {job.status === 'failed' ? (
                <button
                  className='logv3-tbtn'
                  data-owns-chrome
                  onClick={() => run('retry')}
                  type='button'
                >
                  {t(`${X}.retry`)}
                </button>
              ) : null}
              {job.status === 'expired' || job.status === 'cancelled' ? (
                <button
                  className='logv3-tbtn'
                  data-owns-chrome
                  onClick={() => run('rerun')}
                  type='button'
                >
                  {t(`${X}.rerun`)}
                </button>
              ) : null}
              {active ? null : (
                <Popover open={menu} onOpenChange={setMenu}>
                  <PopoverTrigger>
                    <button
                      aria-label={t(`${X}.more`)}
                      className='logv3-iconbtn'
                      data-owns-chrome
                      type='button'
                    >
                      <MoreHorizontal aria-hidden='true' size={15} />
                    </button>
                  </PopoverTrigger>
                  <PopoverContent
                    align='end'
                    className='logv2-menu logv3-jobmenu'
                  >
                    <div role='menu'>
                      <button
                        className='logv2-menu__opt'
                        data-owns-chrome
                        onClick={() => {
                          setMenu(false);
                          onReuse(job);
                        }}
                        role='menuitem'
                        type='button'
                      >
                        <span>{t(`${X}.reuse`)}</span>
                      </button>
                      <button
                        className='logv2-menu__opt logv3-jobmenu__danger'
                        data-owns-chrome
                        onClick={() => {
                          setMenu(false);
                          setConfirming(true);
                        }}
                        role='menuitem'
                        type='button'
                      >
                        <span>{t(`${X}.delete`)}</span>
                      </button>
                    </div>
                  </PopoverContent>
                </Popover>
              )}
            </>
          )}
        </span>
      </td>
    </tr>
  );
}

function Monthly({ t }: { t: T }) {
  const { query, save } = useUsageExportSchedule(true);
  const saved = query.data;
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<{
    content: UsageExportContent;
    format: UsageExportFormat;
  } | null>(null);
  const on = Boolean(saved?.enabled);
  const content = saved?.content ?? 'rows';
  const format = saved?.format ?? 'csv';
  const persist = (next: {
    content: UsageExportContent;
    enabled: boolean;
    format: UsageExportFormat;
  }) =>
    save.mutateAsync(next).catch((error) => {
      showError(error, t(`${X}.actionFailed`));
      throw error;
    });
  const contents = (['rows', 'day', 'day_model'] as const).map((value) => ({
    label: t(`${X}.content.${value}`),
    value,
  }));
  const formats = [
    { label: 'CSV', value: 'csv' as const },
    { label: 'Excel', value: 'xlsx' as const },
  ];
  const shown = draft ?? { content, format };
  /* The run is at 09:00 in the site's zone; name it when the viewer is
     elsewhere, and show 下次 on that clock too. */
  const zone = saved?.timezone;
  const elsewhere =
    Boolean(zone) && zone !== Intl.DateTimeFormat().resolvedOptions().timeZone;
  const when = elsewhere
    ? `${t(`${X}.monthly.whenValue`)} (${zone})`
    : t(`${X}.monthly.whenValue`);
  return (
    <div className='logv3-monthly'>
      <div className='logv3-monthly__bar'>
        <span className='logv3-monthly__title'>
          <b>{t(`${X}.monthly.title`)}</b>
          {on ? (
            <span className='logv3-monthly__sum'>
              {t(`${X}.monthly.summary`, {
                content: t(`${X}.content.${content}`),
                format: format === 'xlsx' ? 'Excel' : 'CSV',
                when,
              })}
            </span>
          ) : null}
        </span>
        <span className='logv3-monthly__tools'>
          {on ? (
            <button
              aria-expanded={open}
              className='logv3-link'
              data-owns-chrome
              onClick={() => {
                setOpen(!open);
                setDraft(null);
              }}
              type='button'
            >
              {t(`${X}.monthly.settings`)}
            </button>
          ) : null}
          <button
            aria-checked={on}
            aria-label={t(`${X}.monthly.title`)}
            className='logv3-switch'
            data-on={on || undefined}
            data-owns-chrome
            disabled={query.isLoading || save.isPending}
            onClick={() =>
              void persist({ content, enabled: !on, format }).then(() => {
                setOpen(!on);
                setDraft(null);
              })
            }
            role='switch'
            type='button'
          >
            <i />
          </button>
        </span>
      </div>
      {on && open ? (
        <div className='logv3-monthly__set'>
          <div className='logv3-field'>
            <span className='logv3-field__label'>
              {t(`${X}.field.content`)}
            </span>
            <Seg
              label={t(`${X}.field.content`)}
              onPick={(next) => setDraft({ ...shown, content: next })}
              options={contents}
              value={shown.content}
            />
          </div>
          <div className='logv3-field'>
            <span className='logv3-field__label'>{t(`${X}.field.format`)}</span>
            <Seg
              label={t(`${X}.field.format`)}
              onPick={(next) => setDraft({ ...shown, format: next })}
              options={formats}
              value={shown.format}
            />
          </div>
          <div className='logv3-field'>
            <span className='logv3-field__label'>{t(`${X}.monthly.when`)}</span>
            <span className='logv3-field__text'>{when}</span>
          </div>
          <div className='logv3-field'>
            <span className='logv3-field__label'>{t(`${X}.monthly.to`)}</span>
            <span className='logv3-field__text'>
              {t(`${X}.monthly.toValue`)}
            </span>
          </div>
          {saved?.next_run_at ? (
            <div className='logv3-field'>
              <span className='logv3-field__label'>
                {t(`${X}.monthly.next`)}
              </span>
              <span className='logv3-field__text logv3-xt__mono'>
                {elsewhere && zone
                  ? zoneMdhm(saved.next_run_at, zone)
                  : mdhm(saved.next_run_at)}
              </span>
            </div>
          ) : null}
          <span className='logv3-monthly__actions'>
            <button
              className='logv3-tbtn'
              data-owns-chrome
              onClick={() => {
                setOpen(false);
                setDraft(null);
              }}
              type='button'
            >
              {t('page.console.dashboard.timePicker.cancel')}
            </button>
            <button
              className='logv3-tbtn logv3-tbtn--strong'
              data-owns-chrome
              disabled={save.isPending}
              onClick={() =>
                void persist({ ...shown, enabled: true }).then(() => {
                  setOpen(false);
                  setDraft(null);
                })
              }
              type='button'
            >
              {t(`${X}.monthly.save`)}
            </button>
          </span>
        </div>
      ) : null}
    </div>
  );
}

function ExportBody({
  fresh,
  jobs,
  logs,
  onCreated,
}: {
  fresh: Set<string>;
  jobs: UsageExportJob[];
  logs: Logs;
  onCreated: (job: UsageExportJob) => void;
}) {
  // A project rule's reason is worded in the projects copy.
  const { t } = useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  const scope = logs.project;
  const scopeNames = usageScopeNames(scope, logs.usageLogs);
  const names = {
    [scope?.token_id || '']: scopeNames.key,
    [scope?.user_id || '']: scopeNames.member,
  };
  const { range: pageRange } = useUsageRange();
  const { create } = useUsageExportActions();
  const [now] = useState(() => Math.floor(Date.now() / 1000));
  const presets = useMemo(() => presetsAt(now, t), [now, t]);
  const [range, setRange] = useState(() => {
    const hit = presets.find((item) => item.id === pageRange.preset);
    return hit
      ? { end: hit.end, preset: hit.id, start: hit.start }
      : {
          end: Math.min(pageRange.end, now),
          preset: 'custom',
          start: pageRange.start,
        };
  });
  const chips = pageChips(logs, names, t);
  const [off, setOff] = useState<string[]>([]);
  const live = chips.filter((chip) => !off.includes(chip.key));
  const [content, setContent] = useState<UsageExportContent>('rows');
  const [format, setFormat] = useState<UsageExportFormat>('csv');
  const [mode, setMode] = useState<FieldsMode>('common');
  const [custom, setCustom] = useState<string[]>(COMMON);
  const [fieldsOpen, setFieldsOpen] = useState(false);
  const [allJobs, setAllJobs] = useState(false);

  const allowed = (col: string) => logs.isAdminUser || !OPERATOR_ONLY.has(col);
  const all = GROUPS.flatMap((group) => group.cols).filter(allowed);
  const common = COMMON.filter(allowed);
  const columns =
    mode === 'all' ? all : mode === 'custom' ? custom.filter(allowed) : common;

  const params: UsageExportParams = {
    columns: content === 'rows' ? columns : [],
    content,
    end_at: range.end,
    filters: exportFilters(logs, off),
    format,
    scope: logs.isAdminUser ? 'global' : 'self',
    start_at: range.start,
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
  };
  const [debounced, setDebounced] = useState(params);
  const paramsKey = keyOf(params);
  useEffect(() => {
    const id = window.setTimeout(() => setDebounced(params), 300);
    return () => window.clearTimeout(id);
    // params is rebuilt every render; its key says when it changed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [paramsKey]);
  const estimate = useUsageExportEstimate(debounced, true);
  const earliest =
    content === 'rows'
      ? estimate.data?.earliest_rows_at
      : estimate.data?.earliest_summary_at;
  const tooEarly = Boolean(earliest && range.start < earliest);
  const busy = jobs.some(
    (job) => isActiveExport(job) && keyOf(job) === paramsKey,
  );

  const start = () =>
    create.mutate(params, {
      onError: (error) => showError(error, t(`${X}.actionFailed`)),
      onSuccess: (job) => onCreated(job),
    });

  const reuse = (job: UsageExportJob) => {
    const hit = presets.find(
      (item) => item.start === job.start_at && item.end === job.end_at,
    );
    setRange({
      end: job.end_at,
      preset: hit?.id ?? 'custom',
      start: job.start_at,
    });
    setContent(job.content);
    setFormat(job.format);
    if (job.content === 'rows') {
      const cols = job.columns || [];
      if (sameSet(cols, common)) setMode('common');
      else if (sameSet(cols, all)) setMode('all');
      else {
        setMode('custom');
        setCustom(cols);
      }
    }
    setOff(
      chips
        .map((chip) => chip.key)
        .filter((key) => !CHIP_FIELDS[key]?.some((f) => job.filters?.[f])),
    );
  };

  const toggleCol = (col: string) => {
    const base = mode === 'custom' ? custom : columns;
    setMode('custom');
    setCustom(
      base.includes(col)
        ? base.filter((c) => c !== col)
        : all.filter((c) => base.includes(c) || c === col),
    );
  };
  const closeFields = (next: boolean) => {
    setFieldsOpen(next);
    if (!next && mode === 'custom' && sameSet(custom, common))
      setMode('common');
  };

  const presetName =
    presets.find((item) => item.id === range.preset)?.label ??
    t(`${X}.preset.custom`);
  const rangeLine =
    range.preset === 'custom'
      ? `${rangeText(range.start, range.end, now, t)} · ${spanText(range.start, range.end, t)}`
      : rangeText(range.start, range.end, now, t);
  const shownJobs = allJobs ? jobs : jobs.slice(0, SHOWN_JOBS);

  return (
    <div className='logv3-export'>
      <div className='logv3-export__draft'>
        <div className='logv3-export__row'>
          <div className='logv3-field'>
            <span className='logv3-field__label'>{t(`${X}.field.time`)}</span>
            <UsageRangePanel
              align='start'
              min={earliest || undefined}
              onChange={(s, e, preset) =>
                setRange({ end: e, preset, start: s })
              }
              presets={presets}
              trigger={(open, onClick) => (
                <button
                  aria-haspopup='dialog'
                  className='logv3-tbtn logv3-rangebtn'
                  data-open={open || undefined}
                  data-owns-chrome
                  onClick={onClick}
                  type='button'
                >
                  <Calendar aria-hidden='true' size={14} />
                  <span className='logv3-rangebtn__name'>{presetName}</span>
                  <span className='logv3-rangebtn__text'>{rangeLine}</span>
                  <ChevronDown aria-hidden='true' size={13} />
                </button>
              )}
              value={range}
            />
          </div>
          <div className='logv3-field logv3-field--grow'>
            <span className='logv3-field__label'>{t(`${X}.field.filter`)}</span>
            <div className='logv3-chips'>
              {live.map((chip) => (
                <span className='logv3-chip' key={chip.key}>
                  <span>{chip.label}</span>
                  <b>{chip.value}</b>
                  <button
                    aria-label={t(`${X}.removeChip`, {
                      name: chip.label,
                      value: chip.value,
                    })}
                    className='logv3-chip__x'
                    data-owns-chrome
                    onClick={() => setOff([...off, chip.key])}
                    type='button'
                  >
                    ×
                  </button>
                </span>
              ))}
              {live.length === 0 ? (
                <span className='logv3-chips__all'>
                  {t(`${X}.allRequests`)}
                </span>
              ) : null}
              {off.length > 0 && chips.length > 0 ? (
                <button
                  className='logv3-link'
                  data-owns-chrome
                  onClick={() => setOff([])}
                  type='button'
                >
                  {t(`${X}.restore`)}
                </button>
              ) : null}
            </div>
          </div>
        </div>
        <div className='logv3-export__row logv3-export__row--end'>
          <div className='logv3-field'>
            <span className='logv3-field__label'>
              {t(`${X}.field.content`)}
            </span>
            <Seg
              label={t(`${X}.field.content`)}
              onPick={(next) => {
                setContent(next);
                setFieldsOpen(false);
              }}
              options={(['rows', 'day', 'day_model'] as const).map((value) => ({
                label: t(`${X}.content.${value}`),
                value,
              }))}
              value={content}
            />
          </div>
          {content === 'rows' ? (
            <div className='logv3-field'>
              <span className='logv3-field__label'>
                {t(`${X}.field.columns`)}
              </span>
              <span
                aria-label={t(`${X}.field.columns`)}
                className='logv2-seg logv3-seg'
                role='group'
              >
                {(['common', 'all'] as const).map((value) => (
                  <button
                    aria-pressed={mode === value}
                    className='logv2-seg__button'
                    data-active={mode === value ? 'true' : undefined}
                    data-owns-chrome
                    key={value}
                    onClick={() => {
                      setMode(value);
                      setFieldsOpen(false);
                    }}
                    type='button'
                  >
                    {t(`${X}.cols.${value}`, {
                      count: value === 'all' ? all.length : common.length,
                    })}
                  </button>
                ))}
                <Popover open={fieldsOpen} onOpenChange={closeFields}>
                  <PopoverTrigger>
                    <button
                      aria-pressed={mode === 'custom'}
                      className='logv2-seg__button'
                      data-active={mode === 'custom' ? 'true' : undefined}
                      data-owns-chrome
                      onClick={() => {
                        if (mode !== 'custom') {
                          setCustom(columns);
                          setMode('custom');
                        }
                      }}
                      type='button'
                    >
                      {mode === 'custom'
                        ? t(`${X}.cols.customN`, { count: columns.length })
                        : t(`${X}.cols.custom`)}
                    </button>
                  </PopoverTrigger>
                  <PopoverContent align='start' className='logv3-fields'>
                    <div className='logv3-fields__groups'>
                      {GROUPS.map((group) => (
                        <div className='logv3-fields__group' key={group.key}>
                          <span className='logv3-field__label'>
                            {t(`${X}.group.${group.key}`)}
                          </span>
                          {group.cols.filter(allowed).map((col) => (
                            <label className='logv3-check' key={col}>
                              <input
                                checked={columns.includes(col)}
                                disabled={col === 'time'}
                                onChange={() => toggleCol(col)}
                                type='checkbox'
                              />
                              <span>{t(`${X}.col.${col}`)}</span>
                            </label>
                          ))}
                        </div>
                      ))}
                    </div>
                    <div className='logv3-fields__foot'>
                      <span className='logv3-xt__mono logv3-xt__muted'>
                        {t(`${X}.cols.picked`, {
                          count: columns.length,
                          total: all.length,
                        })}
                      </span>
                      <span className='logv3-fields__tools'>
                        <button
                          className='logv3-link'
                          data-owns-chrome
                          onClick={() => {
                            setMode('custom');
                            setCustom(all);
                          }}
                          type='button'
                        >
                          {t(`${X}.cols.pickAll`)}
                        </button>
                        <button
                          className='logv3-link'
                          data-owns-chrome
                          onClick={() => {
                            setMode('custom');
                            setCustom(common);
                          }}
                          type='button'
                        >
                          {t(`${X}.cols.pickCommon`)}
                        </button>
                        <button
                          className='logv3-tbtn'
                          data-owns-chrome
                          onClick={() => closeFields(false)}
                          type='button'
                        >
                          {t(`${X}.cols.done`)}
                        </button>
                      </span>
                    </div>
                  </PopoverContent>
                </Popover>
              </span>
            </div>
          ) : null}
          <div className='logv3-field'>
            <span className='logv3-field__label'>{t(`${X}.field.format`)}</span>
            <Seg
              label={t(`${X}.field.format`)}
              onPick={setFormat}
              options={[
                { label: 'CSV', value: 'csv' as const },
                { label: 'Excel', value: 'xlsx' as const },
              ]}
              value={format}
            />
          </div>
          <div className='logv3-export__go'>
            <span
              className='logv3-export__est'
              data-bad={tooEarly || undefined}
            >
              {tooEarly && earliest
                ? t(`${X}.tooEarly`, { date: md(earliest) })
                : estimate.data
                  ? t(`${X}.estimate`, {
                      rows: `${estimate.data.rows.toLocaleString('en-US')}${estimate.data.rows_at_least ? '+' : ''}`,
                      size: sizeText(estimate.data.bytes),
                    })
                  : ''}
            </span>
            <button
              className='logv3-cta'
              data-owns-chrome
              disabled={busy || tooEarly || create.isPending}
              onClick={start}
              type='button'
            >
              {busy ? t(`${X}.busy`) : t(`${X}.start`)}
            </button>
          </div>
        </div>
      </div>
      <div className='logv3-export__jobs'>
        <div className='logv3-export__jobshead'>
          <h3>{t(`${X}.jobs`)}</h3>
          <span className='logv3-xt__mono logv3-xt__muted'>{jobs.length}</span>
        </div>
        {jobs.length ? (
          <div className='logv3-xt__scroll'>
            <table className='logv3-xt'>
              <thead>
                <tr>
                  <th style={{ width: '13%' }}>{t(`${X}.th.created`)}</th>
                  <th style={{ width: '15%' }}>{t(`${X}.th.range`)}</th>
                  <th style={{ width: '12%' }}>{t(`${X}.th.content`)}</th>
                  <th style={{ width: '13%' }}>{t(`${X}.th.filter`)}</th>
                  <th className='logv3-xt__num' style={{ width: '8%' }}>
                    {t(`${X}.th.rows`)}
                  </th>
                  <th style={{ width: '18%' }}>{t(`${X}.th.status`)}</th>
                  <th style={{ width: '21%' }}>
                    <span className='logv3-sr'>{t(`${X}.th.actions`)}</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {shownJobs.map((job) => (
                  <JobRow
                    fresh={fresh.has(job.id)}
                    job={job}
                    names={names}
                    key={job.id}
                    onReuse={reuse}
                    t={t}
                  />
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <div className='logv3-export__nojobs'>{t(`${X}.noJobs`)}</div>
        )}
        {jobs.length > SHOWN_JOBS ? (
          <button
            className='logv3-link logv3-export__more'
            data-owns-chrome
            onClick={() => setAllJobs(!allJobs)}
            type='button'
          >
            {allJobs
              ? t(`${X}.fewer`)
              : t(`${X}.moreJobs`, { count: jobs.length - SHOWN_JOBS })}
          </button>
        ) : null}
      </div>
      <Monthly t={t} />
    </div>
  );
}

export function UsageExport({ logs }: { logs: Logs }) {
  const { t } = logs;
  const [params, setParams] = useSearchParams();
  const linked = params.get('export') || '';
  const [open, setOpen] = useState(Boolean(linked));
  const [fresh, setFresh] = useState<Set<string>>(
    () => new Set(linked ? [linked] : []),
  );
  const jobsQuery = useUsageExportJobs();
  const jobs = useMemo(() => jobsQuery.data ?? [], [jobsQuery.data]);
  const running = jobs.find(isActiveExport);

  /* A job that finishes while the dialog is closed says so. */
  const seen = useRef(new Map<string, string>());
  const openRef = useRef(open);
  openRef.current = open;
  useEffect(() => {
    for (const job of jobs) {
      const before = seen.current.get(job.id);
      if (before && before !== 'ready' && job.status === 'ready') {
        if (!openRef.current)
          notify.success(
            t(`${X}.toast`, {
              range: rangeText(job.start_at, job.end_at, -1, t),
              rows: job.row_count.toLocaleString('en-US'),
            }),
            {
              action: {
                label: t(`${X}.download`),
                onClick: () =>
                  void downloadUsageExport(job).catch((error) =>
                    showError(error, t(`${X}.downloadFailed`)),
                  ),
              },
            },
          );
      }
      seen.current.set(job.id, job.status);
    }
  }, [jobs, t]);

  const highlight = (id: string) => {
    setFresh((current) => new Set([...current, id]));
    window.setTimeout(
      () =>
        setFresh((current) => {
          const next = new Set(current);
          next.delete(id);
          return next;
        }),
      3000,
    );
  };

  const openChange = (next: boolean) => {
    setOpen(next);
    if (!next && linked) {
      const rest = new URLSearchParams(params);
      rest.delete('export');
      setParams(rest, { replace: true });
    }
  };

  return (
    <>
      <button
        className='logv3-tbtn'
        data-owns-chrome
        onClick={() => setOpen(true)}
        type='button'
      >
        <Download aria-hidden='true' size={13} />
        {t('page.console.log.action.export')}
        {running ? (
          <span className='logv3-runbadge'>
            <span aria-hidden='true' className='logv3-ring' />
            <span className='logv3-xt__mono'>{running.progress || 0}%</span>
          </span>
        ) : null}
      </button>
      <Modal
        body={
          open ? (
            <ExportBody
              fresh={fresh}
              jobs={jobs}
              logs={logs}
              onCreated={(job) => {
                /* A fast job can be ready by the next poll: still announce it. */
                seen.current.set(job.id, job.status);
                highlight(job.id);
              }}
            />
          ) : null
        }
        className='logv3-exportmodal lazu-modal-content--xwide'
        closeLabel={t('common.close')}
        onOpenChange={openChange}
        open={open}
        sheet='full'
        title={t('page.console.log.action.export')}
      />
    </>
  );
}
