/* The request log's time control: a button in the table's toolbar that opens
 * common ranges on the left and two months on the right. The first click on
 * a day is the start and the second the end; a second click earlier than the
 * start becomes the new start, never a silent swap. Start and end can be
 * typed (12-05, 12-05 9:30, 12/05, 现在), are checked as you type, and Enter
 * applies. */
import { Calendar, ChevronDown, ChevronLeft, ChevronRight } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { buildMonthCells } from '../../components/dashboard/time-picker-v3';
import { Modal } from '../../components/ui/modal';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '../../components/ui/popover';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import {
  LOG_RANGE_PRESETS,
  useUsageRange,
} from '../../hooks/usage-logs/usageRange';
import type { KeyboardEvent, ReactElement } from 'react';

const DAY = 86_400;
const pad = (n: number) => String(n).padStart(2, '0');
const startOfDay = (date: Date) =>
  Math.floor(
    new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime() /
      1000,
  );
const dayKey = (seconds: number) => startOfDay(new Date(seconds * 1000));
const md = (seconds: number) => {
  const d = new Date(seconds * 1000);
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
};
const stamp = (seconds: number) => {
  const d = new Date(seconds * 1000);
  return `${d.getFullYear()}-${md(seconds)} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
};
const NOW_WORDS = new Set(['现在', '現在', 'now']);

/** Reads 2026-12-05 09:30, 12-05 9:30, 12/05 or 现在; a date alone takes the
 *  start or the end of that day. null when it cannot be read. */
export function parseRangeInput(
  text: string,
  edge: 'start' | 'end',
  now: Date,
): number | null {
  const value = text.trim();
  if (NOW_WORDS.has(value.toLowerCase()))
    return Math.floor(now.getTime() / 1000);
  const match =
    /^(?:(\d{4})[-/.])?(\d{1,2})[-/.](\d{1,2})(?:\s+(\d{1,2}):(\d{2}))?$/.exec(
      value,
    );
  if (!match) return null;
  const year = match[1] ? Number(match[1]) : now.getFullYear();
  const month = Number(match[2]);
  const day = Number(match[3]);
  const hour =
    match[4] !== undefined ? Number(match[4]) : edge === 'start' ? 0 : 23;
  const minute =
    match[5] !== undefined ? Number(match[5]) : edge === 'start' ? 0 : 59;
  if (month < 1 || month > 12 || hour > 23 || minute > 59) return null;
  const date = new Date(
    year,
    month - 1,
    day,
    hour,
    minute,
    edge === 'end' && match[5] === undefined ? 59 : 0,
  );
  if (date.getDate() !== day) return null;
  return Math.floor(date.getTime() / 1000);
}

function utcOffsetLabel(now: Date) {
  const minutes = -now.getTimezoneOffset();
  const sign = minutes >= 0 ? '+' : '-';
  const abs = Math.abs(minutes);
  return `UTC${sign}${Math.floor(abs / 60)}${abs % 60 ? `:${pad(abs % 60)}` : ''}`;
}

type Draft = { from: number; to: number | null };
type Note = 'pickEnd' | 'restart' | null;

/** A choice of its own for a caller that keeps its range (the export
 *  dialog); the page's panel uses the shared range in the address. */
export type RangePanelPreset = {
  end: number;
  id: string;
  label: string;
  start: number;
};

export function UsageRangePanel({
  align = 'end',
  min,
  onChange,
  presets: ownPresets,
  trigger: ownTrigger,
  value,
}: {
  align?: 'end' | 'start';
  /** The earliest second that can be picked. */
  min?: number;
  onChange?: (start: number, end: number, preset: string) => void;
  presets?: RangePanelPreset[];
  /** The caller's own button; onClick opens the sheet on a phone. */
  trigger?: (open: boolean, onClick?: () => void) => ReactElement;
  value?: { end: number; preset: string; start: number };
} = {}) {
  const { t } = useTranslation();
  const shared = useUsageRange();
  const range = value ?? shared.range;
  const presetList = ownPresets
    ? ownPresets.map((item) => ({ id: item.id, label: item.label }))
    : LOG_RANGE_PRESETS.map((id) => ({
        id: id as string,
        label: t(`page.console.usage.range.preset.${id}`),
      }));
  const setPreset = (id: string) => {
    const own = ownPresets?.find((item) => item.id === id);
    if (own && onChange) onChange(own.start, own.end, own.id);
    else shared.setPreset(id as (typeof LOG_RANGE_PRESETS)[number]);
  };
  const setWindow = (start: number, end: number) =>
    onChange ? onChange(start, end, 'custom') : shared.setWindow(start, end);
  const minDay = min ? dayKey(min) : null;
  const narrow = useIsMobile();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<Draft>({
    from: range.start,
    to: range.end,
  });
  const [edit, setEdit] = useState<{ from?: string; to?: string }>({});
  const [note, setNote] = useState<Note>(null);
  /* Once a day is clicked or a time typed, no preset is ticked. */
  const [custom, setCustom] = useState(false);
  const [hover, setHover] = useState<number | null>(null);
  const [anchor, setAnchor] = useState(() => {
    const d = new Date();
    return { m: d.getMonth(), y: d.getFullYear() };
  });
  const now = new Date();
  const nowSeconds = Math.floor(now.getTime() / 1000);
  const today = startOfDay(now);
  const preset = range.preset === 'custom' ? null : range.preset;

  const openPanel = (next: boolean) => {
    setOpen(next);
    if (!next) return;
    const to = preset && !ownPresets ? nowSeconds : range.end;
    setDraft({ from: range.start, to });
    setEdit({});
    setNote(null);
    setCustom(false);
    setHover(null);
    const last = new Date(Math.min(to, nowSeconds) * 1000);
    setAnchor({ m: last.getMonth(), y: last.getFullYear() });
  };

  const picking = draft.to === null;
  const lo = dayKey(draft.from);
  const hi = picking
    ? hover !== null && hover >= lo
      ? hover
      : lo
    : dayKey(draft.to as number);

  const pickDay = (day: number) => {
    setCustom(true);
    setEdit({});
    setHover(null);
    if (!picking) {
      setDraft({ from: day, to: null });
      setNote('pickEnd');
      return;
    }
    if (day < lo) {
      setDraft({ from: day, to: null });
      setNote('restart');
      return;
    }
    setDraft({
      from: draft.from,
      to: day === today ? nowSeconds : day + DAY - 1,
    });
    setNote(null);
  };

  const fromValue =
    edit.from !== undefined
      ? parseRangeInput(edit.from, 'start', now)
      : draft.from;
  const toValue =
    edit.to !== undefined ? parseRangeInput(edit.to, 'end', now) : draft.to;
  let error: { field: 'from' | 'to'; text: string } | null = null;
  if (fromValue === null)
    error = {
      field: 'from',
      text: t('page.console.usage.range.badStart', { example: '12-05 09:30' }),
    };
  else if (edit.to !== undefined && toValue === null)
    error = {
      field: 'to',
      text: t('page.console.usage.range.badEnd', { example: '12-09 18:00' }),
    };
  else if (toValue !== null && toValue < fromValue)
    error = { field: 'to', text: t('page.console.usage.range.endBeforeStart') };
  else if (toValue !== null && toValue > nowSeconds + 60)
    error = { field: 'to', text: t('page.console.usage.range.endAfterNow') };
  else if (min && fromValue < min)
    error = {
      field: 'from',
      text: t('page.console.usage.range.tooEarly', { date: md(min) }),
    };
  const canApply = !error && fromValue !== null && toValue !== null;

  const spanText = (() => {
    if (!canApply) return '';
    const hours = Math.round(
      ((toValue as number) - (fromValue as number)) / 3600,
    );
    const days = Math.floor(hours / 24);
    const rest = hours % 24;
    if (days && rest)
      return t('page.console.usage.range.spanDaysHours', { days, hours: rest });
    if (days) return t('page.console.usage.range.spanDays', { days });
    return t('page.console.usage.range.spanHours', { hours });
  })();
  const status = error
    ? error.text
    : picking
      ? note === 'restart'
        ? t('page.console.usage.range.restart')
        : t('page.console.usage.range.pickEnd')
      : spanText;

  const typeIn = (field: 'from' | 'to', value: string) => {
    const next = { ...edit, [field]: value };
    setCustom(true);
    setEdit(next);
    setNote(null);
    const parsed = parseRangeInput(
      value,
      field === 'from' ? 'start' : 'end',
      now,
    );
    if (parsed === null) return;
    setDraft((current) =>
      field === 'from'
        ? { ...current, from: parsed }
        : { ...current, to: parsed },
    );
    if (field === 'from') {
      const d = new Date(parsed * 1000);
      const thisMonth =
        d.getMonth() === now.getMonth() &&
        d.getFullYear() === now.getFullYear();
      setAnchor(
        thisMonth
          ? { m: d.getMonth(), y: d.getFullYear() }
          : d.getMonth() === 11
            ? { m: 0, y: d.getFullYear() + 1 }
            : { m: d.getMonth() + 1, y: d.getFullYear() },
      );
    }
  };

  const apply = () => {
    if (!canApply) return;
    setWindow(fromValue as number, toValue as number);
    setOpen(false);
  };
  const onFieldKey = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Enter') {
      event.preventDefault();
      apply();
    }
  };

  const months = useMemo(() => {
    const right = { m: anchor.m, y: anchor.y };
    const left =
      right.m === 0
        ? { m: 11, y: right.y - 1 }
        : { m: right.m - 1, y: right.y };
    return [left, right];
  }, [anchor]);
  const canNext =
    anchor.y < now.getFullYear() ||
    (anchor.y === now.getFullYear() && anchor.m < now.getMonth());

  const label = preset
    ? t(`page.console.log.session.range.${preset}`)
    : dayKey(range.start) === dayKey(range.end)
      ? md(range.start)
      : `${md(range.start)} → ${md(range.end)}`;

  const fieldText = (field: 'from' | 'to') => {
    if (edit[field] !== undefined) return edit[field] as string;
    if (field === 'from') return stamp(draft.from);
    if (draft.to === null) return '';
    return Math.abs(draft.to - nowSeconds) < 60
      ? t('page.console.usage.range.now')
      : stamp(draft.to);
  };

  const trigger = ownTrigger ? (
    ownTrigger(open, narrow ? () => openPanel(true) : undefined)
  ) : (
    <button
      data-owns-chrome
      className='logv2-tbtn'
      data-open={open || undefined}
      onClick={narrow ? () => openPanel(true) : undefined}
      type='button'
      aria-label={t('page.console.usage.range.label')}
    >
      <Calendar aria-hidden='true' size={15} />
      <span className={preset ? undefined : 'logv2-mono'}>{label}</span>
      <ChevronDown aria-hidden='true' size={12} />
    </button>
  );

  const panel = (
    <>
      <div className='logv2-range__body'>
        <div
          className='logv2-range__presets'
          role='listbox'
          aria-label={t('page.console.usage.range.label')}
        >
          {presetList.map(({ id, label: name }) => (
            <button
              data-owns-chrome
              aria-selected={!custom && preset === id}
              className='logv2-range__preset'
              data-active={(!custom && preset === id) || undefined}
              key={id}
              onClick={() => {
                setPreset(id);
                setOpen(false);
              }}
              role='option'
              type='button'
            >
              <span>{name}</span>
              <span aria-hidden='true'>
                {!custom && preset === id ? '✓' : ''}
              </span>
            </button>
          ))}
        </div>
        <div className='logv2-range__months'>
          {months.map((month, index) => {
            const cells = buildMonthCells(month.y, month.m);
            return (
              <div className='logv2-range__month' key={`${month.y}-${month.m}`}>
                <div className='logv2-range__mhead'>
                  <button
                    data-owns-chrome
                    aria-label={t(
                      'page.console.dashboard.timePicker.prevMonth',
                    )}
                    className='logv2-range__nav'
                    data-hidden={index !== 0 || undefined}
                    onClick={() =>
                      setAnchor((a) =>
                        a.m === 0
                          ? { m: 11, y: a.y - 1 }
                          : { m: a.m - 1, y: a.y },
                      )
                    }
                    type='button'
                  >
                    <ChevronLeft aria-hidden='true' size={14} />
                  </button>
                  <span>
                    {t('page.console.dashboard.timePicker.calMonth', {
                      month: month.m + 1,
                      year: month.y,
                    })}
                  </span>
                  <button
                    data-owns-chrome
                    aria-label={t(
                      'page.console.dashboard.timePicker.nextMonth',
                    )}
                    className='logv2-range__nav'
                    data-hidden={index !== 1 || !canNext || undefined}
                    onClick={() =>
                      setAnchor((a) =>
                        a.m === 11
                          ? { m: 0, y: a.y + 1 }
                          : { m: a.m + 1, y: a.y },
                      )
                    }
                    type='button'
                  >
                    <ChevronRight aria-hidden='true' size={14} />
                  </button>
                </div>
                <div className='logv2-range__grid'>
                  {(
                    ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'] as const
                  ).map((d) => (
                    <span className='logv2-range__dow' key={d}>
                      {t(`page.console.dashboard.timePicker.dow.${d}`)}
                    </span>
                  ))}
                  {cells
                    .filter(
                      (c, i) => !c.out || i < cells.findIndex((x) => !x.out),
                    )
                    .map((cell, i) => {
                      if (cell.out) return <span key={i} />;
                      const day = Math.floor(
                        new Date(cell.y, cell.m, cell.d).getTime() / 1000,
                      );
                      const future =
                        day > today || (minDay !== null && day < minDay);
                      const endpoint = day === lo || (!picking && day === hi);
                      const hovered = picking && day === hi && hi !== lo;
                      const band = lo !== hi && day >= lo && day <= hi;
                      return (
                        <span
                          className='logv2-range__cellwrap'
                          data-band={band || undefined}
                          data-first={(band && day === lo) || undefined}
                          data-last={(band && day === hi) || undefined}
                          key={i}
                        >
                          <button
                            data-owns-chrome
                            className='logv2-range__cell'
                            data-endpoint={endpoint || undefined}
                            data-hover={hovered || undefined}
                            data-before={(picking && day < lo) || undefined}
                            data-today={
                              (day === today && !endpoint) || undefined
                            }
                            disabled={future}
                            onClick={() => pickDay(day)}
                            onMouseEnter={() =>
                              picking && !future && setHover(day)
                            }
                            type='button'
                          >
                            {cell.d}
                          </button>
                        </span>
                      );
                    })}
                </div>
              </div>
            );
          })}
        </div>
      </div>
      <div className='logv2-range__foot'>
        <label className='logv2-range__lbl' htmlFor='logv2-range-from'>
          {t('page.console.usage.range.start')}
        </label>
        <input
          autoComplete='off'
          className='logv2-range__input'
          data-error={error?.field === 'from' || undefined}
          id='logv2-range-from'
          onChange={(event) => typeIn('from', event.target.value)}
          onKeyDown={onFieldKey}
          spellCheck={false}
          value={fieldText('from')}
        />
        <span aria-hidden='true' className='logv2-range__arrow'>
          →
        </span>
        <label className='logv2-range__lbl' htmlFor='logv2-range-to'>
          {t('page.console.usage.range.end')}
        </label>
        <input
          autoComplete='off'
          className='logv2-range__input'
          data-error={error?.field === 'to' || undefined}
          id='logv2-range-to'
          onChange={(event) => typeIn('to', event.target.value)}
          onKeyDown={onFieldKey}
          spellCheck={false}
          value={fieldText('to')}
        />
        <span className='logv2-range__tz'>{utcOffsetLabel(now)}</span>
        <span className='logv2-range__spacer' />
        <button
          data-owns-chrome
          className='logv2-range__cancel'
          onClick={() => setOpen(false)}
          type='button'
        >
          {t('page.console.dashboard.timePicker.cancel')}
        </button>
        <button
          data-owns-chrome
          className='logv2-range__apply'
          disabled={!canApply}
          onClick={apply}
          type='button'
        >
          {t('page.console.dashboard.timePicker.apply')}
        </button>
      </div>
      <div
        className='logv2-range__note'
        data-error={error ? true : undefined}
        role='status'
      >
        {status}
      </div>
    </>
  );

  /* On a phone the same panel is a bottom sheet. */
  if (narrow)
    return (
      <>
        {trigger}
        <Modal
          body={<div className='logv2-range logv2-range--sheet'>{panel}</div>}
          closeLabel={t('common.close')}
          onOpenChange={openPanel}
          open={open}
          sheet
          title={t('page.console.usage.range.label')}
        />
      </>
    );

  return (
    <Popover open={open} onOpenChange={openPanel}>
      <PopoverTrigger>{trigger}</PopoverTrigger>
      <PopoverContent align={align} className='logv2-range'>
        {panel}
      </PopoverContent>
    </Popover>
  );
}
