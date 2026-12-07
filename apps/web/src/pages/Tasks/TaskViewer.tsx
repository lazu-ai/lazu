/* 查看: a task's result and its reference images over a dark scrim. The top
 * bar names what is shown and offers the link and the download; ← and →
 * (or the arrows) step through the result and the references; the strip
 * below lists both. A native <dialog> keeps focus inside and closes on Esc. */
import { ChevronLeft, ChevronRight, Download, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  copyWithToast,
  isVideo,
  taskFile,
  type ConsoleTask,
} from './task-parts';
import type { TFunction } from 'i18next';

const TK = 'page.console.tasks';

type Item = { kind: 'result' | 'ref'; url: string; video: boolean };

function taskViewerItems(task: ConsoleTask): Item[] {
  const url = taskFile(task);
  return [
    ...(url ? [{ kind: 'result' as const, url, video: isVideo(task) }] : []),
    ...(task.reference_urls ?? []).map((ref) => ({
      kind: 'ref' as const,
      url: ref,
      video: false,
    })),
  ];
}

export function TaskViewer({
  onClose,
  start,
  t,
  task,
}: {
  onClose: () => void;
  start: number;
  t: TFunction;
  task: ConsoleTask;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const items = taskViewerItems(task);
  const [index, setIndex] = useState(Math.min(start, items.length - 1));
  const [size, setSize] = useState('');
  const item = items[index];
  const results = items.filter((entry) => entry.kind === 'result');
  const refs = items.filter((entry) => entry.kind === 'ref');
  /* Copy and download act on what is on screen, a reference included. */
  const file = item?.url || taskFile(task);

  useEffect(() => {
    const dialog = ref.current;
    if (dialog && !dialog.open) dialog.showModal();
    return () => dialog?.close();
  }, []);
  useEffect(() => setSize(''), [index]);

  const count = items.length;
  const step = (by: number) =>
    setIndex((value) => (value + by + count) % count);
  /* ← and → step through the result and the references. */
  useEffect(() => {
    const dialog = ref.current;
    if (!dialog || count < 2) return undefined;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'ArrowRight' && event.key !== 'ArrowLeft') return;
      if (event.target instanceof HTMLVideoElement) return;
      setIndex(
        (value) =>
          (value + (event.key === 'ArrowRight' ? 1 : -1) + count) % count,
      );
    };
    dialog.addEventListener('keydown', onKey);
    return () => dialog.removeEventListener('keydown', onKey);
  }, [count]);

  if (!item) return null;
  const position =
    item.kind === 'result'
      ? t(`${TK}.view.result`)
      : t(`${TK}.view.ref`, {
          n: index - results.length + 1,
          total: refs.length,
        });

  return createPortal(
    <dialog
      aria-label={position}
      className='tk-viewer'
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      ref={ref}
    >
      <div className='tk-viewer__top'>
        <div className='tk-viewer__title'>
          <b>{position}</b>
          {task.prompt ? <span>{task.prompt}</span> : null}
        </div>
        <div className='tk-viewer__tools'>
          {file ? (
            <>
              <button
                data-owns-chrome
                className='tk-viewer__btn'
                onClick={() => void copyWithToast(file, t)}
                type='button'
              >
                {t(`${TK}.detail.copyLink`)}
              </button>
              <a
                className='tk-viewer__btn tk-viewer__btn--primary'
                download
                href={file}
                rel='noreferrer'
                target='_blank'
              >
                <Download aria-hidden='true' size={16} />
                {t(`${TK}.detail.download`)}
              </a>
            </>
          ) : null}
          <button
            data-owns-chrome
            aria-label={t('common.close')}
            className='tk-viewer__x'
            onClick={onClose}
            type='button'
          >
            <X aria-hidden='true' size={16} />
          </button>
        </div>
      </div>

      <div className='tk-viewer__mid'>
        {item.video ? (
          // A generated clip has no caption track; its prompt is above.
          // eslint-disable-next-line jsx-a11y/media-has-caption
          <video
            autoPlay
            className='tk-viewer__media'
            controls
            key={item.url}
            playsInline
            src={item.url}
          />
        ) : (
          <img
            alt={task.prompt || position}
            className='tk-viewer__media'
            key={item.url}
            onLoad={(event) =>
              setSize(
                `${event.currentTarget.naturalWidth} × ${event.currentTarget.naturalHeight}`,
              )
            }
            referrerPolicy='no-referrer'
            src={item.url}
          />
        )}
        {!item.video && size ? (
          <span className='tk-viewer__cap'>
            {index + 1} / {items.length} · {size}
          </span>
        ) : null}
        {items.length > 1 ? (
          <>
            <button
              data-owns-chrome
              aria-label={t(`${TK}.view.prev`)}
              className='tk-viewer__nav'
              data-side='left'
              onClick={() => step(-1)}
              type='button'
            >
              <ChevronLeft aria-hidden='true' size={16} />
            </button>
            <button
              data-owns-chrome
              aria-label={t(`${TK}.view.next`)}
              className='tk-viewer__nav'
              data-side='right'
              onClick={() => step(1)}
              type='button'
            >
              <ChevronRight aria-hidden='true' size={16} />
            </button>
          </>
        ) : null}
      </div>

      <div className='tk-viewer__strip'>
        {[
          { label: t(`${TK}.view.result`), list: results, offset: 0 },
          { label: t(`${TK}.view.refs`), list: refs, offset: results.length },
        ]
          .filter((group) => group.list.length)
          .map((group) => (
            <div className='tk-viewer__group' key={group.label}>
              <span>{group.label}</span>
              <div>
                {group.list.map((entry, i) => (
                  <button
                    data-owns-chrome
                    aria-label={`${group.label} ${i + 1}`}
                    aria-pressed={index === group.offset + i}
                    className='tk-viewer__thumb'
                    key={entry.url}
                    onClick={() => setIndex(group.offset + i)}
                    type='button'
                  >
                    {entry.video ? (
                      // eslint-disable-next-line jsx-a11y/media-has-caption
                      <video
                        muted
                        playsInline
                        preload='metadata'
                        src={`${entry.url}#t=0.1`}
                      />
                    ) : (
                      <img
                        alt=''
                        referrerPolicy='no-referrer'
                        src={entry.url}
                      />
                    )}
                  </button>
                ))}
              </div>
            </div>
          ))}
      </div>
    </dialog>,
    document.body,
  );
}
