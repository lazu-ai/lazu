import { CircleHelp } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Badge } from '../../components/ui/badge';
import { Tooltip } from '../../components/ui/tooltip';
import { getDocsPageURL } from '../../helpers/brandUrls';
import {
  localizedMarketingPath,
  type MarketingLocale,
} from '../../helpers/marketingLocale';
import type {
  FingerprintState,
  LaneFingerprint,
  LaneFingerprints,
} from '../../hooks/models/useModelFingerprints';
import type { TFunction } from 'i18next';
import './lane-fingerprint.css';

/* 指纹核对 by lane — what every signed-in reader sees: one verdict per model
   and lane (internal/controller/model_fingerprint_public.go). The channel
   dialog in ModelOps shows the run behind a verdict; this never names a
   channel. */

const ns = 'page.console.laneFingerprint';

export const fingerprintTone = (state: FingerprintState | 'none') =>
  state === 'consistent'
    ? 'ok'
    : state === 'inconsistent'
      ? 'bad'
      : state === 'inconclusive'
        ? 'unk'
        : 'none';

/** "一致" where a column heading already says 指纹. */
const shortLabel = (state: FingerprintState, t: TFunction) =>
  ({
    consistent: t(`${ns}.short.consistent`, { defaultValue: '一致' }),
    inconclusive: t(`${ns}.state.inconclusive`, { defaultValue: '无法判定' }),
    inconsistent: t(`${ns}.state.inconsistent`, { defaultValue: '不一致' }),
    pending: t(`${ns}.state.pending`, { defaultValue: '核对中' }),
    uncovered: t(`${ns}.state.uncovered`, { defaultValue: '未收录' }),
  })[state];

const fullLabel = (state: FingerprintState, t: TFunction) =>
  state === 'consistent'
    ? t(`${ns}.state.consistent`, { defaultValue: '与参考一致' })
    : shortLabel(state, t);

const everyLabel = (hours: number, t: TFunction) =>
  hours % 24 === 0
    ? t(`${ns}.everyDays`, {
        defaultValue: '每 {{days}} 天一轮',
        days: hours / 24,
      })
    : t(`${ns}.everyHours`, { defaultValue: '每 {{hours}} 小时一轮', hours });

const formatDay = (value?: string | null) => {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '—';
  const pad = (part: number) => String(part).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
};

export function LaneFingerprintMark({
  full = false,
  value,
}: {
  full?: boolean;
  value?: LaneFingerprint;
}) {
  const { t } = useTranslation();
  if (!value) return <span className='fpc-muted'>—</span>;
  return (
    <span className={`fpc-shell is-${fingerprintTone(value.state)}`}>
      <i aria-hidden='true' />
      {full ? fullLabel(value.state, t) : shortLabel(value.state, t)}
    </span>
  );
}

/** The ? beside a 指纹 heading: what the verdict rests on, and the method. */
export function LaneFingerprintHelp({ data }: { data: LaneFingerprints }) {
  const { i18n, t } = useTranslation();
  const label = t(`${ns}.help.title`, { defaultValue: '怎么核对' });
  return (
    <HelpMark
      href={getDocsPageURL('models/fingerprint', i18n.language)}
      label={label}
    >
      <b>{label}</b>
      <span>
        {t(`${ns}.help.body`, {
          defaultValue:
            '让模型报 3 组随机整数，每组约 300 个，把分布与公开参考库比对。声称的模型排第一，即「一致」。',
        })}
      </span>
      <span>
        {everyLabel(data.every_hours, t)}
        {' · '}
        {t(`${ns}.help.note`, { defaultValue: '统计比对，不是身份证明' })}
      </span>
    </HelpMark>
  );
}

/** A lane's badge, with a dot for its verdict when it has one. */
export function LaneFingerprintBadge({
  children,
  value,
  variant,
}: {
  children: React.ReactNode;
  value?: LaneFingerprint;
  variant: 'info' | 'neutral';
}) {
  const { t } = useTranslation();
  if (!value || value.state === 'uncovered')
    return <Badge variant={variant}>{children}</Badge>;
  const label = t(`${ns}.dot`, {
    defaultValue: '指纹{{state}}',
    state: shortLabel(value.state, t),
  });
  return (
    <Badge className='lfp-lane' title={label} variant={variant}>
      {children}
      <i
        aria-label={label}
        className={`lfp-dot is-${fingerprintTone(value.state)}`}
        role='img'
      />
    </Badge>
  );
}

export function LaneFingerprintLegend() {
  const { t } = useTranslation();
  return (
    <>
      <span aria-hidden='true' className='lfp-legend__rule' />
      <span className='lfp-legend'>
        {t(`${ns}.legend`, { defaultValue: '线路旁的点是指纹：' })}
        {(
          ['consistent', 'inconclusive', 'inconsistent', 'pending'] as const
        ).map((state) => (
          <span key={state}>
            <i
              aria-hidden='true'
              className={`lfp-dot is-${fingerprintTone(state)}`}
            />
            {shortLabel(state, t)}
          </span>
        ))}
      </span>
    </>
  );
}

/** One model's lanes, in the row the status table opens. */
export function LaneFingerprintCard({
  data,
  lanes,
  model,
}: {
  data: LaneFingerprints;
  lanes: { key: string; label: string }[];
  model: string;
}) {
  const { i18n, t } = useTranslation();
  const rows = lanes.flatMap((lane) => {
    const value = data.models[model]?.[lane.key];
    return value ? [{ ...lane, value }] : [];
  });
  if (!rows.some(({ value }) => value.state !== 'uncovered')) return null;
  return (
    <section className='lfp-card'>
      <div className='lfp-card__head'>
        <h3>{t(`${ns}.title`, { defaultValue: '指纹核对' })}</h3>
        <span>
          {t(`${ns}.bank`, {
            date: data.bank_built_at,
            defaultValue: '参考库 {{date}}',
          })}
          {' · '}
          {everyLabel(data.every_hours, t)}
        </span>
        {data.public ? (
          <a
            href={localizedMarketingPath(
              '/models/fingerprint',
              i18n.language as MarketingLocale,
            )}
          >
            {t(`${ns}.all`, { defaultValue: '全部模型 ↗' })}
          </a>
        ) : null}
      </div>
      {/* Not a <table>: this sits in a cell of the status table, whose row and
          phone rules would reach a nested one. */}
      <div className='lfp-table' role='table'>
        <div role='row'>
          {[
            t(`${ns}.col.lane`, { defaultValue: '线路' }),
            t(`${ns}.col.result`, { defaultValue: '结果' }),
            t(`${ns}.col.closest`, { defaultValue: '最接近的参考模型' }),
            t(`${ns}.col.last`, { defaultValue: '上次核对' }),
            t(`${ns}.col.history`, { defaultValue: '近 8 次' }),
          ].map((heading) => (
            <span key={heading} role='columnheader'>
              {heading}
            </span>
          ))}
        </div>
        {rows.map(({ key, label, value }) => (
          <div key={key} role='row'>
            <span role='cell'>{label}</span>
            <span role='cell'>
              <LaneFingerprintMark full value={value} />
            </span>
            <span className='fpc-mono' role='cell'>
              {value.closest || '—'}
            </span>
            <span className='fpc-mono' role='cell'>
              {formatDay(value.checked_at)}
            </span>
            <span role='cell'>
              <span aria-hidden='true' className='lfp-strip'>
                {value.history.map((state, index) => (
                  <i className={`is-${fingerprintTone(state)}`} key={index} />
                ))}
              </span>
            </span>
          </div>
        ))}
      </div>
    </section>
  );
}

/** A small ? that says on hover what the numbers on this page rest on. */
export function HelpMark({
  children,
  href,
  label,
}: {
  children: React.ReactNode;
  href?: string;
  label: string;
}) {
  const icon = <CircleHelp aria-hidden='true' size={15} strokeWidth={1.5} />;
  return (
    <Tooltip
      align='start'
      className='mo-ink-tip fpc-tip'
      content={<span className='mo-ink-tip__body'>{children}</span>}
      side='bottom'
    >
      {href ? (
        <a
          aria-label={label}
          className='fpc-help'
          href={href}
          rel='noreferrer'
          target='_blank'
        >
          {icon}
        </a>
      ) : (
        <button
          aria-label={label}
          className='fpc-help'
          data-owns-chrome='true'
          type='button'
        >
          {icon}
        </button>
      )}
    </Tooltip>
  );
}
