/* One condition in a log view's filter row. Unset it shows its name and
 * opens a list of what the range holds; once set it shows the name and the
 * value, and a click clears it. With `sheet` the list rises from the bottom
 * instead, for phones. */
import { Check, ChevronDown, Search, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Modal } from '../../components/ui/modal';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '../../components/ui/popover';

export type FilterOption = { count?: number; label: string; value: string };

type Props = {
  /** Adds 全部 above the options, ticked while nothing is set. */
  all?: { count?: number };
  label: string;
  loading: boolean;
  menuClass?: string;
  onClear: () => void;
  onPick: (value: string) => void;
  options: FilterOption[];
  sheet?: boolean;
  value: string;
  valueLabel: string;
};

const FIND_FROM = 8;

export function FilterPill({
  all,
  label,
  loading,
  menuClass = '',
  onClear,
  onPick,
  options,
  sheet = false,
  value,
  valueLabel,
}: Props) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [find, setFind] = useState('');
  if (value) {
    return (
      <button
        aria-label={t('page.console.log.filter.clearOne', {
          name: label,
          value: valueLabel,
        })}
        className='logv3-pill'
        data-owns-chrome
        data-set
        onClick={onClear}
        type='button'
      >
        <span>{label}</span>
        <b>{valueLabel}</b>
        <X aria-hidden='true' size={11} />
      </button>
    );
  }
  const toggle = (next: boolean) => {
    setOpen(next);
    if (!next) setFind('');
  };
  const needle = find.trim().toLowerCase();
  const listed: (FilterOption & { all?: boolean })[] = [
    ...(all && !needle && (options.length > 0 || !loading)
      ? [
          {
            all: true,
            count: all.count,
            label: t('page.console.log.filter.all'),
            value: '',
          },
        ]
      : []),
    ...(needle
      ? options.filter((option) => option.label.toLowerCase().includes(needle))
      : options),
  ];
  /* 查找用户, but 查找 Key. */
  const findLabel = t('page.console.log.filter.find', { name: label }).replace(
    /(\p{Script=Han})(?=[A-Za-z])/u,
    '$1 ',
  );
  const list = (
    <>
      {options.length > FIND_FROM ? (
        <label className='logv3-pillmenu__find'>
          <Search aria-hidden='true' size={14} />
          <input
            aria-label={findLabel}
            onChange={(event) => setFind(event.target.value)}
            placeholder={findLabel}
            type='search'
            value={find}
          />
        </label>
      ) : null}
      <div aria-label={label} className='logv3-pillmenu__list' role='listbox'>
        {listed.map((option) => (
          <button
            aria-selected={Boolean(option.all)}
            className='logv2-menu__opt'
            data-all={option.all}
            data-owns-chrome
            key={option.value}
            onClick={() => {
              toggle(false);
              if (!option.all) onPick(option.value);
            }}
            role='option'
            type='button'
          >
            <span>{option.label}</span>
            {option.count === undefined ? null : (
              <span className='logv3-pillmenu__n'>
                {option.count.toLocaleString('en-US')}
              </span>
            )}
            {sheet ? (
              <span className='logv3-pillmenu__tick'>
                {option.all ? <Check aria-hidden='true' size={17} /> : null}
              </span>
            ) : null}
          </button>
        ))}
        {listed.length === 0 ? (
          <span className='logv3-pillmenu__empty'>
            {loading
              ? t('page.system.loading.title')
              : t('page.console.log.filter.none')}
          </span>
        ) : null}
      </div>
    </>
  );
  const trigger = (
    <button
      aria-expanded={sheet ? open : undefined}
      aria-haspopup={sheet ? 'dialog' : undefined}
      className='logv3-pill'
      data-open={open || undefined}
      data-owns-chrome
      onClick={sheet ? () => toggle(true) : undefined}
      type='button'
    >
      <span>{label}</span>
      <ChevronDown aria-hidden='true' size={13} />
    </button>
  );
  if (sheet) {
    return (
      <>
        {trigger}
        <Modal
          body={list}
          className='logv3-pillsheet'
          onOpenChange={toggle}
          open={open}
          title={label}
        />
      </>
    );
  }
  return (
    <Popover onOpenChange={toggle} open={open}>
      <PopoverTrigger>{trigger}</PopoverTrigger>
      <PopoverContent
        align='start'
        className={`logv2-menu logv3-pillmenu ${menuClass}`}
      >
        {list}
      </PopoverContent>
    </Popover>
  );
}
