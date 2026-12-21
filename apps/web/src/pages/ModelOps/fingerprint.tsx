import { CircleHelp } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '../../components/ui/button';
import { Modal } from '../../components/ui/modal';
import { PendingBlock } from '../../components/ui/pending';
import { Tooltip } from '../../components/ui/tooltip';
import { getDocsPageURL } from '../../helpers/brandUrls';
import {
  useModelFingerprintDetailQuery,
  useRunModelFingerprint,
  type FingerprintCell,
  type FingerprintDetail,
  type FingerprintState,
  type FingerprintTarget,
} from '../../hooks/models/useModelFingerprints';
import type { TFunction } from 'i18next';
import './fingerprint.css';

/* 指纹核对 — each day a live route is asked for three lists of random
   integers; the lists are scored locally against a public reference bank and
   the claimed model either ranks first or it does not. The shell beside a
   model in a channel's model table says where that stands, and opens the last
   run: the ranking, the three answers and the record. */

const ns = 'page.console.modelOps.fingerprint';
const DOCS_PAGE = 'models/fingerprint';

const pad = (value: number) => String(value).padStart(2, '0');

/** "12-21 03:15" in the reader's clock. */
const formatMoment = (value: string | null | undefined) => {
  if (!value) return '';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '';
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
};

/** "2026-12-18", the bank's build day. */
const formatBank = (value: string | null | undefined) =>
  value ? value.slice(0, 10) : '—';

/** "指纹一致" and its four siblings. */
const fingerprintStateLabel = (state: FingerprintState, t: TFunction) =>
  ({
    consistent: t(`${ns}.shell.consistent`, { defaultValue: '指纹一致' }),
    inconclusive: t(`${ns}.shell.inconclusive`, {
      defaultValue: '指纹无法判定',
    }),
    inconsistent: t(`${ns}.shell.inconsistent`, {
      defaultValue: '指纹不一致',
    }),
    pending: t(`${ns}.shell.pending`, { defaultValue: '指纹未测' }),
    uncovered: t(`${ns}.shell.uncovered`, { defaultValue: '指纹未覆盖' }),
  })[state];

const shellClass = (state: FingerprintState) =>
  `fpc-shell is-${state === 'consistent' ? 'ok' : state === 'inconsistent' ? 'bad' : state === 'inconclusive' ? 'unk' : 'none'}`;

/** The two or three lines a status shell says when hovered. */
const tooltipLines = (cell: FingerprintCell, t: TFunction): string[] => {
  const when = formatMoment(cell.checked_at);
  switch (cell.state) {
    case 'consistent':
      return [
        t(`${ns}.tip.rankFirst`, {
          defaultValue: '{{model}} 排第 1',
          model: cell.model,
        }),
        when,
      ];
    case 'inconsistent':
      return [
        t(`${ns}.tip.otherFirst`, {
          defaultValue: '排第 1 的是 {{id}}，复核一轮仍是',
          id: cell.closest || '—',
        }),
        when,
      ];
    case 'inconclusive': {
      const reason =
        cell.reason === 'few_answers'
          ? t(`${ns}.tip.fewAnswers`, { defaultValue: '有效回答不足 3 份' })
          : cell.reason === 'unconfirmed'
            ? t(`${ns}.tip.unconfirmed`, {
                defaultValue: '复核一轮的结果不同',
              })
            : t(`${ns}.tip.closeMargin`, {
                defaultValue: '前两名分不开：{{ids}}',
                ids: (cell.top_ids || []).join('、'),
              });
      return [reason, when];
    }
    case 'uncovered':
      return [
        t(`${ns}.tip.uncovered`, { defaultValue: '参考库里没有这个模型' }),
      ];
    default:
      return [t(`${ns}.tip.pending`, { defaultValue: '还没有核对过' })];
  }
};

/** The status shell in a model's cell. A model with a run opens its detail;
 *  the others only explain themselves. */
export function FingerprintShell({
  cell,
  onOpen,
}: {
  cell: FingerprintCell;
  onOpen: (target: FingerprintTarget) => void;
}) {
  const { t } = useTranslation();
  const label = fingerprintStateLabel(cell.state, t);
  const lines = tooltipLines(cell, t).filter(Boolean);
  const openable = cell.state !== 'uncovered';
  return (
    <Tooltip
      className='mo-ink-tip fpc-tip'
      content={
        <span className='mo-ink-tip__body'>
          <b>{label}</b>
          {lines.map((line) => (
            <span key={line}>{line}</span>
          ))}
        </span>
      }
      side='right'
    >
      <button
        aria-label={label}
        className={`${shellClass(cell.state)}${openable ? ' is-button' : ''}`}
        data-owns-chrome='true'
        disabled={!openable}
        type='button'
        onClick={() =>
          onOpen({
            channelId: cell.channel_id,
            lane: cell.lane,
            model: cell.model,
          })
        }
      >
        <i aria-hidden='true' />
        {label}
      </button>
    </Tooltip>
  );
}

/** A small ? that says on hover what the numbers on this page rest on. */
function HelpMark({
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

/** A language code as that language writes its own name. */
const languageName = (code: string) => {
  try {
    return new Intl.DisplayNames([code], { type: 'language' }).of(code) || code;
  } catch {
    return code;
  }
};

const runWord = (state: FingerprintDetail['history'][number]['state']) =>
  state === 'consistent' ? 'ok' : state === 'inconsistent' ? 'bad' : 'unk';

function DetailBody({ detail }: { detail: FingerprintDetail }) {
  const { t } = useTranslation();
  const ok = detail.history.filter((run) => run.state === 'consistent').length;
  const bad = detail.history.filter(
    (run) => run.state === 'inconsistent',
  ).length;
  const top = Math.max(1, ...detail.ranking.map((row) => row.score));
  const low = Math.min(0, ...detail.ranking.map((row) => row.score));
  const span = top - low || 1;
  if (detail.state === 'pending') {
    return (
      <p className='fpc-empty'>
        {t(`${ns}.dialog.empty`, { defaultValue: '还没有核对过' })}
      </p>
    );
  }
  return (
    <div className='fpc-sections'>
      <section>
        <h3>
          {t(`${ns}.dialog.ranking`, { defaultValue: '候选排名' })}
          <span className={shellClass(detail.state)}>
            <i aria-hidden='true' />
            {fingerprintStateLabel(detail.state, t)}
          </span>
        </h3>
        <table className='fpc-table'>
          <thead>
            <tr>
              <th scope='col' style={{ width: '8%' }}>
                #
              </th>
              <th scope='col' style={{ width: '40%' }}>
                {t(`${ns}.dialog.colReference`, { defaultValue: '参考模型' })}
              </th>
              <th scope='col' style={{ width: '40%' }}>
                <span className='fpc-th-help'>
                  {t(`${ns}.dialog.colScore`, { defaultValue: '得分' })}
                  <HelpMark
                    label={t(`${ns}.dialog.scoreHelpLabel`, {
                      defaultValue: '得分是什么',
                    })}
                  >
                    <span>
                      {t(`${ns}.dialog.scoreHelp`, {
                        defaultValue: '相对得分，只用来排序，不是概率',
                      })}
                    </span>
                  </HelpMark>
                </span>
              </th>
              <th className='fpc-end' scope='col' style={{ width: '12%' }}>
                <br />
              </th>
            </tr>
          </thead>
          <tbody>
            {detail.ranking.map((row) => (
              <tr key={row.id}>
                <td className='fpc-mono fpc-muted'>{row.rank}</td>
                <td className='fpc-mono'>
                  {row.id}
                  {row.claimed ? (
                    <span className='fpc-claimed'>
                      {t(`${ns}.dialog.claimed`, { defaultValue: '声称' })}
                    </span>
                  ) : null}
                </td>
                <td>
                  <span className='fpc-bar' aria-hidden='true'>
                    <i
                      style={{
                        width: `${Math.max(3, Math.round(((row.score - low) / span) * 100))}%`,
                      }}
                    />
                  </span>
                </td>
                <td className='fpc-mono fpc-end'>{row.score.toFixed(2)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
      <section>
        <h3>{t(`${ns}.dialog.answers`, { defaultValue: '三份回答' })}</h3>
        <table className='fpc-table'>
          <thead>
            <tr>
              <th scope='col' style={{ width: '8%' }}>
                {t(`${ns}.dialog.colQuestion`, { defaultValue: '题' })}
              </th>
              <th scope='col' style={{ width: '40%' }}>
                {t(`${ns}.dialog.colLanguage`, { defaultValue: '语言' })}
              </th>
              <th scope='col' style={{ width: '40%' }}>
                {t(`${ns}.dialog.colValid`, { defaultValue: '有效整数' })}
              </th>
              <th className='fpc-end' scope='col' style={{ width: '12%' }}>
                {t(`${ns}.dialog.colTime`, { defaultValue: '耗时' })}
              </th>
            </tr>
          </thead>
          <tbody>
            {detail.answers.map((answer, index) => (
              <tr key={`${answer.language}-${index}`}>
                <td className='fpc-mono fpc-muted'>{index + 1}</td>
                <td>{languageName(answer.language)}</td>
                <td className='fpc-mono'>
                  {answer.valid} / {answer.expected}
                </td>
                <td className='fpc-mono fpc-end'>
                  {Math.round(answer.duration_ms / 1000)}s
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
      <section>
        <h3>{t(`${ns}.dialog.signals`, { defaultValue: '其他信号' })}</h3>
        <dl className='fpc-dl'>
          <div>
            <dt>
              {t(`${ns}.dialog.returnedModel`, {
                defaultValue: '返回的 model 字段',
              })}
            </dt>
            <dd className='fpc-mono'>{detail.returned_model || '—'}</dd>
          </div>
          <div>
            <dt>{t(`${ns}.dialog.bank`, { defaultValue: '参考库' })}</dt>
            <dd className='fpc-mono'>{formatBank(detail.bank_built_at)}</dd>
          </div>
        </dl>
      </section>
      {detail.history.length ? (
        <section>
          <h3>
            {t(`${ns}.dialog.recent`, {
              runs: detail.history.length,
              defaultValue: '近 {{runs}} 次',
            })}
            <span className='fpc-muted fpc-plain'>
              {t(`${ns}.dialog.recentSummary`, {
                bad,
                defaultValue: '一致 {{ok}} · 不一致 {{bad}}',
                ok,
              })}
            </span>
          </h3>
          <div className='fpc-hist'>
            <div
              aria-hidden='true'
              className='fpc-strip'
              style={{
                gridTemplateColumns: `repeat(${detail.history.length}, minmax(0, 1fr))`,
              }}
            >
              {detail.history.map((run) => (
                <i
                  className={runWord(run.state)}
                  key={run.checked_at}
                  title={`${formatMoment(run.checked_at)} · ${fingerprintStateLabel(run.state, t)}`}
                />
              ))}
            </div>
            <div className='fpc-hist__axis fpc-mono'>
              <span>
                {formatMoment(detail.history[0]?.checked_at).slice(0, 5)}
              </span>
              <span>
                {formatMoment(
                  detail.history[detail.history.length - 1]?.checked_at,
                ).slice(0, 5)}
              </span>
            </div>
          </div>
        </section>
      ) : null}
    </div>
  );
}

/** The last run of one route (the dialog behind the status shell). */
export function FingerprintDialog({
  onOpenChange,
  target,
}: {
  onOpenChange: (open: boolean) => void;
  target: FingerprintTarget | null;
}) {
  const { t, i18n } = useTranslation();
  const query = useModelFingerprintDetailQuery(target);
  const run = useRunModelFingerprint();
  const detail = query.data;
  const subtitle = detail
    ? `${detail.model} · #${detail.channel_id} ${detail.channel_name}`
    : target?.model || '';
  return (
    <Modal
      body={
        detail ? <DetailBody detail={detail} /> : <PendingBlock height={240} />
      }
      busy={run.isPending}
      className='fpc-dialog lazu-modal-content--xwide'
      closeLabel={t('common.close', { defaultValue: '关闭' })}
      description={<span className='fpc-mono fpc-muted'>{subtitle}</span>}
      footer={
        <>
          <Button variant='secondary' onClick={() => onOpenChange(false)}>
            {t('common.close', { defaultValue: '关闭' })}
          </Button>
          <Button
            disabled={!target || !detail}
            loading={run.isPending}
            variant='primary'
            onClick={() => target && run.mutate(target)}
          >
            {t(`${ns}.dialog.rerun`, { defaultValue: '重新核对' })}
          </Button>
        </>
      }
      open={target !== null}
      title={
        <span className='fpc-title'>
          {t(`${ns}.dialog.title`, { defaultValue: '指纹核对' })}
          <HelpMark
            href={getDocsPageURL(DOCS_PAGE, i18n.language)}
            label={t(`${ns}.dialog.helpLabel`, { defaultValue: '怎么核对' })}
          >
            <b>{t(`${ns}.dialog.helpTitle`, { defaultValue: '怎么核对' })}</b>
            <span>
              {t(`${ns}.dialog.helpHow`, {
                defaultValue:
                  '让模型报 3 组整数，每组约 300 个，范围 1–355。请求经这个渠道发出，不计费。',
              })}
            </span>
            <span>
              {t(`${ns}.dialog.helpScore`, {
                defaultValue: '回答在本机与参考库逐个模型比对，最像的排第 1。',
              })}
            </span>
          </HelpMark>
        </span>
      }
      onOpenChange={onOpenChange}
    />
  );
}
