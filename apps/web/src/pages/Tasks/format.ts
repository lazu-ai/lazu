import type { TFunction } from 'i18next';

const DAY = 86_400;

/** "3 天" / "18 小时" / "40 分钟" until a file is deleted; whole days are
 *  rounded, as the list says "3 天后过期". */
export const formatTaskRemaining = (
  expiresAt: number,
  nowSec: number,
  t: TFunction,
) => {
  const left = expiresAt - nowSec;
  if (left <= 0) return t('page.console.tasks.keep.gone');
  if (left >= DAY)
    return t('page.console.tasks.keep.days', { n: Math.round(left / DAY) });
  const hours = Math.floor(left / 3600);
  if (hours > 0) return t('page.console.tasks.keep.hours', { hours });
  return t('page.console.tasks.keep.minutes', {
    minutes: Math.max(1, Math.floor(left / 60)),
  });
};

/** "74 秒" under two minutes, "3 分 20 秒" after. */
export const formatTaskSeconds = (seconds: number, t: TFunction) => {
  const s = Math.max(0, Math.round(seconds));
  if (s < 120) return t('page.console.tasks.spec.seconds', { n: s });
  return t('page.console.tasks.list.minSec', {
    m: Math.floor(s / 60),
    s: s % 60,
  });
};

const pad = (n: number) => String(n).padStart(2, '0');

/** "12-06 09:05" this year, "2025-12-06 09:05" before. */
export const formatTaskShortTime = (unix?: number) => {
  if (!unix) return '—';
  const d = new Date(unix * 1000);
  const text = `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return d.getFullYear() === new Date().getFullYear()
    ? text
    : `${d.getFullYear()}-${text}`;
};

/** "2026-12-06 09:05:12"; `seconds: false` drops the seconds. */
export const formatTaskFullTime = (unix?: number, seconds = true) => {
  if (!unix) return '—';
  const d = new Date(unix * 1000);
  const date = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  const time = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return `${date} ${time}${seconds ? `:${pad(d.getSeconds())}` : ''}`;
};

/** "task_7Hq2…c91e": long ids keep their head and tail. */
export const shortTaskId = (id: string) =>
  id.length > 16 ? `${id.slice(0, 9)}…${id.slice(-4)}` : id;

/** "$1.85", "$0.045", "$0.4115", "$0.00": two decimals at least, four at
 *  most, without trailing zeros past the second. */
export const formatTaskCost = (microusd: number) => {
  let text = (Math.max(0, microusd) / 1_000_000).toFixed(4);
  while (text.endsWith('0') && text.split('.')[1].length > 2)
    text = text.slice(0, -1);
  return `$${text}`;
};
