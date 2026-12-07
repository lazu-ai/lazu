import { describe, expect, it } from 'vitest';
import {
  formatTaskCost,
  formatTaskRemaining,
  formatTaskSeconds,
} from './format';
import { taskSpecText, type ConsoleTask } from './task-parts';
import type { TFunction } from 'i18next';

const t = ((key: string, values?: Record<string, unknown>) =>
  `${key}${values ? JSON.stringify(values) : ''}`) as unknown as TFunction;

describe('task formatting', () => {
  it('formats costs with two to four decimals', () => {
    expect(formatTaskCost(0)).toBe('$0.00');
    expect(formatTaskCost(411482)).toBe('$0.4115');
    expect(formatTaskCost(3502000)).toBe('$3.502');
    expect(formatTaskCost(1100000)).toBe('$1.10');
    expect(formatTaskCost(45000)).toBe('$0.045');
  });

  it('says waits in seconds, then minutes and seconds', () => {
    expect(formatTaskSeconds(74, t)).toBe(
      'page.console.tasks.spec.seconds{"n":74}',
    );
    expect(formatTaskSeconds(200, t)).toBe(
      'page.console.tasks.list.minSec{"m":3,"s":20}',
    );
  });

  it('counts down to deletion in whole days, hours or minutes', () => {
    const now = 1_000_000;
    expect(formatTaskRemaining(now + 2 * 86400 + 23 * 3600 + 5, now, t)).toBe(
      'page.console.tasks.keep.days{"n":3}',
    );
    expect(formatTaskRemaining(now + 18 * 3600, now, t)).toBe(
      'page.console.tasks.keep.hours{"hours":18}',
    );
    expect(formatTaskRemaining(now + 30, now, t)).toBe(
      'page.console.tasks.keep.minutes{"minutes":1}',
    );
    expect(formatTaskRemaining(now - 1, now, t)).toBe(
      'page.console.tasks.keep.gone',
    );
  });

  it('describes the request in a few words', () => {
    const task = {
      spec: {
        resolution: '1080p',
        seconds: 6,
        audio: true,
        aspect_ratio: '21:9',
        reference_videos: 1,
      },
    } as ConsoleTask;
    expect(taskSpecText(task, t)).toBe(
      '1080p · page.console.tasks.spec.seconds{"n":6} · page.console.tasks.spec.audio · page.console.tasks.spec.refVideo{"n":1} · 21:9',
    );
    expect(taskSpecText({ spec: {} } as ConsoleTask, t)).toBe('—');
  });
});
