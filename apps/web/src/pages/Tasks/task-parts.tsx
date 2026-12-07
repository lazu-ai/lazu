/* The pieces a task is drawn with in the list, its expanded row and the
 * phone cards: the spec line, the status, the result frame and the
 * reference thumbnails. */
import { CircleAlert, Clock3, Play, Trash2 } from 'lucide-react';
import {
  formatTaskCost,
  formatTaskRemaining,
  formatTaskSeconds,
} from './format';
import { notify } from '../../components/ui/toast';
import { copy } from '../../helpers/clipboard';
import { showError } from '../../helpers/utils';
import type { TFunction } from 'i18next';

type TaskStatus = 'pending' | 'running' | 'succeeded' | 'failed';

export type ConsoleTask = {
  id: string;
  kind: string;
  model: string;
  status: TaskStatus;
  source?: string;
  created_at: number;
  started_at?: number;
  completed_at?: number;
  request_id?: string;
  token_name?: string;
  prompt?: string;
  /** The request's reference images that are web links (frames included). */
  reference_urls?: string[];
  /** 0–100 while running, estimated from the model's recent jobs. */
  progress?: number;
  spec: {
    seconds?: number;
    resolution?: string;
    aspect_ratio?: string;
    audio?: boolean;
    reference_images?: number;
    reference_videos?: number;
    reference_audios?: number;
    frames?: number;
    images?: number;
  };
  hold_microusd: number;
  charge_microusd: number;
  refund_microusd: number;
  file_expired?: boolean;
  key_deleted?: boolean;
  /** Admin view only: who made the job. */
  user_id?: number;
  username?: string;
  artifact?: {
    file_id?: string;
    url?: string;
    url_expires_at?: number;
    mime_type?: string;
    bytes?: number;
    expires_at?: number;
  };
  error?: { code?: string; message: string };
  usage?: { seconds?: number; resolution?: string };
};

const TK = 'page.console.tasks';

export const isActive = (task: ConsoleTask) =>
  task.status === 'pending' || task.status === 'running';

/** "720p · 8 秒 · 9:16", "2K · 4 张 · 1:1", "1080p · 6 秒 · 有声 · 21:9". */
export const taskSpecText = (task: ConsoleTask, t: TFunction) => {
  const spec = task.spec || {};
  const parts: string[] = [];
  if (spec.resolution) parts.push(spec.resolution);
  if (spec.seconds) parts.push(t(`${TK}.spec.seconds`, { n: spec.seconds }));
  if (spec.images) parts.push(t(`${TK}.spec.images`, { n: spec.images }));
  if (spec.frames)
    parts.push(
      spec.frames > 1 ? t(`${TK}.spec.firstLast`) : t(`${TK}.spec.firstFrame`),
    );
  if (spec.audio) parts.push(t(`${TK}.spec.audio`));
  if (spec.reference_videos)
    parts.push(t(`${TK}.spec.refVideo`, { n: spec.reference_videos }));
  if (spec.reference_audios)
    parts.push(t(`${TK}.spec.refAudio`, { n: spec.reference_audios }));
  if (spec.aspect_ratio && /^\d+:\d+$/.test(spec.aspect_ratio))
    parts.push(spec.aspect_ratio);
  return parts.join(' · ') || '—';
};

/** The ratio a frame is labelled with, when the request named one. */
const ratioOf = (task: ConsoleTask) => {
  const ratio = task.spec?.aspect_ratio || '';
  return /^\d+:\d+$/.test(ratio) ? ratio : '';
};

export const taskKeyName = (task: ConsoleTask, t: TFunction) =>
  task.token_name ||
  (task.key_deleted
    ? t(`${TK}.keyDeleted`)
    : task.source && task.source !== 'media_job'
      ? 'Studio'
      : t(`${TK}.noKey`));

/** The file can still be downloaded. */
export const taskFile = (task: ConsoleTask) =>
  task.status === 'succeeded' && !task.file_expired && task.artifact?.url
    ? task.artifact.url
    : '';

export const isVideo = (task: ConsoleTask) =>
  (task.artifact?.mime_type || '').startsWith('video/') ||
  (!task.artifact?.mime_type && task.kind === 'video');

/** 成功 · 3 天后过期 / 生成中 · 已等 74 秒 / 失败 · 已退回 $1.16 / 已过期 ·
 *  已删除. */
export function taskState(task: ConsoleTask, nowSec: number, t: TFunction) {
  if (task.status === 'failed')
    return {
      label: t(`${TK}.status.failed`),
      sub: task.refund_microusd
        ? t(`${TK}.list.refunded`, {
            amount: formatTaskCost(task.refund_microusd),
          })
        : '',
      tone: 'fail',
    };
  if (isActive(task))
    return {
      label:
        task.status === 'running'
          ? t(`${TK}.status.running`)
          : t(`${TK}.status.pending`),
      sub: t(`${TK}.took.waiting`, {
        time: formatTaskSeconds(nowSec - task.created_at, t),
      }),
      tone: 'run',
    };
  if (task.file_expired)
    return {
      label: t(`${TK}.status.expired`),
      sub: t(`${TK}.keep.gone`),
      tone: 'gone',
    };
  const expiresAt = task.artifact?.expires_at;
  return {
    label: t(`${TK}.status.succeeded`),
    sub: expiresAt
      ? t(`${TK}.list.expires`, {
          left: formatTaskRemaining(expiresAt, nowSec, t),
        })
      : '',
    tone: 'done',
  };
}

export function TaskStateDot({ tone }: { tone: string }) {
  return <i aria-hidden='true' className='tk-dot' data-tone={tone} />;
}

export async function copyWithToast(value: string, t: TFunction) {
  if (await copy(value)) notify.success(t('page.console.tables.copied'));
  else showError(t('page.console.tables.copyFailed'));
}

/** "0:08" over a clip. */
const clipLength = (task: ConsoleTask) => {
  const seconds = task.usage?.seconds || task.spec?.seconds;
  if (!seconds) return '';
  const s = Math.round(seconds);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
};

/**
 * The result in a box: the image or the clip's first frame, labelled with
 * its ratio; while it runs, a blurred grey of the first reference with the
 * progress; failed and expired files say so on the same grey.
 */
export function TaskFrame({
  big = false,
  onOpen,
  t,
  task,
}: {
  big?: boolean;
  onOpen?: () => void;
  t: TFunction;
  task: ConsoleTask;
}) {
  const url = taskFile(task);
  const ratio = ratioOf(task);
  const firstRef = task.reference_urls?.[0];
  let body: React.ReactNode;
  if (url) {
    body = isVideo(task) ? (
      <>
        {/* A frame of the clip, not playback: it has no caption track. */}
        {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
        <video muted playsInline preload='metadata' src={`${url}#t=0.1`} />
        {big ? (
          <span className='tk-frame__play' aria-hidden='true'>
            <Play size={18} />
          </span>
        ) : null}
        {big && clipLength(task) ? (
          <span className='tk-frame__dur'>{clipLength(task)}</span>
        ) : null}
      </>
    ) : (
      <img alt='' loading='lazy' src={url} />
    );
  } else {
    const active = isActive(task);
    const chip = active
      ? task.progress
        ? t(`${TK}.list.runningAt`, { n: task.progress })
        : t(`${TK}.status.running`)
      : task.status === 'failed'
        ? t(`${TK}.list.failedChip`)
        : task.file_expired
          ? t(`${TK}.list.expiredChip`)
          : '';
    const Icon = active
      ? Clock3
      : task.status === 'failed'
        ? CircleAlert
        : Trash2;
    body = (
      <>
        <span
          aria-hidden='true'
          className='tk-frame__blur'
          data-none={
            !firstRef || task.file_expired || task.status === 'succeeded'
              ? 'true'
              : undefined
          }
          style={
            firstRef && !task.file_expired && task.status !== 'succeeded'
              ? { backgroundImage: `url("${firstRef}")` }
              : undefined
          }
        />
        {chip ? (
          <span className='tk-frame__chip'>
            <Icon aria-hidden='true' size={13} />
            {chip}
          </span>
        ) : null}
        {active ? (
          <span className='tk-frame__bar' aria-hidden='true'>
            <i style={{ width: `${task.progress || 6}%` }} />
          </span>
        ) : null}
      </>
    );
  }
  const label = ratio ? <span className='tk-frame__ratio'>{ratio}</span> : null;
  if (url && onOpen)
    return (
      <button
        data-owns-chrome
        aria-label={t(`${TK}.view.open`)}
        className='tk-frame'
        data-big={big ? 'true' : undefined}
        onClick={(event) => {
          event.stopPropagation();
          onOpen();
        }}
        type='button'
      >
        {body}
        {label}
      </button>
    );
  return (
    <div className='tk-frame' data-big={big ? 'true' : undefined}>
      {body}
      {url ? label : null}
    </div>
  );
}

/** How many reference images the request had, linked or not. */
const referenceCount = (task: ConsoleTask) =>
  Math.max(
    task.reference_urls?.length ?? 0,
    (task.spec?.reference_images ?? 0) + (task.spec?.frames ?? 0),
  );

/** Up to three 28 px thumbnails and "+6"; a count when none is a link. */
export function RefStrip({ task }: { task: ConsoleTask }) {
  const urls = task.reference_urls ?? [];
  const total = referenceCount(task);
  if (!total) return <span className='tk-cap'>—</span>;
  if (!urls.length) return <span className='tk-cap'>{total}</span>;
  return (
    <span className='tk-refs'>
      {urls.slice(0, 3).map((url) => (
        <img
          alt=''
          className='tk-ref'
          key={url}
          loading='lazy'
          referrerPolicy='no-referrer'
          src={url}
        />
      ))}
      {total > 3 ? <span className='tk-cap'>+{total - 3}</span> : null}
    </span>
  );
}
