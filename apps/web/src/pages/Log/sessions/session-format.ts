/* Shared wording and arithmetic for the session list, the session detail and
 * the session block in a request receipt. */
import { agentName, isKnownAgent } from '../../../components/ui/agent-badge';
import type { AgentSessionRange } from '../../../hooks/usage-logs/useAgentSessions';
import type { TFunction } from 'i18next';

/** i18n key prefix every session string lives under. */
export const SK = 'page.console.log.session';

export const isUngrouped = (source?: string | null) => source === 'token';

/** The agent to draw a badge for: the User-Agent's client, or the id's source
 *  when that names an agent we know. */
const sessionClient = (session: {
  client?: string | null;
  source?: string | null;
}) =>
  session.client ||
  (session.source && isKnownAgent(session.source) ? session.source : '');

/** The last six characters: ids that open with a timestamp or a prefix
 *  share their first ones. "3f2a9c1e-…-7d62e6b4" → "62e6b4". */
export const shortSessionId = (id?: string | null) =>
  (id || '').trim().slice(-6);

const shortThreadId = (id?: string | null) => (id || '').trim().slice(-4);

/** "Sub e97a", or the main thread's name. */
export const threadLabel = (id: string | null | undefined, t: TFunction) =>
  id ? `Sub ${shortThreadId(id)}` : t(`${SK}.activity.main`);

/** A request's kind: the recorded one, else main / subagent by its thread. */
export const requestKind = (record: {
  request_kind?: string | null;
  thread_id?: string | null;
}) => record.request_kind || (record.thread_id ? 'subagent' : 'main');

/** Subagent / Compact / Review; the main thread's calls need no word. */
export const kindName = (kind: string) =>
  kind && kind !== 'main' ? kind.charAt(0).toUpperCase() + kind.slice(1) : '';

/** Header or field the session id was read from. */
export const sessionSourceLabel = (
  source: string | undefined,
  t: TFunction,
) => {
  switch (source) {
    case 'codex':
      return 'session-id';
    case 'claude-code':
      return 'X-Claude-Code-Session-Id';
    case 'kilo':
      return 'X-KILOCODE-TASKID';
    case 'opencode':
    case 'x-session-id':
      return 'X-Session-Id';
    case 'goose':
      return 'agent-session-id';
    case 'cline':
      return 'X-Task-ID';
    case 'metadata':
      return 'metadata.session_id';
    case 'prompt_cache_key':
      return 'prompt_cache_key';
    case 'client-request-id':
      return 'x-client-request-id';
    case 'token':
      return t(`${SK}.source.token`, { defaultValue: '按 Key 归组' });
    default:
      return source || '—';
  }
};

export const rangeLabel = (range: AgentSessionRange, t: TFunction) =>
  t(`${SK}.range.${range}`);

/** 1 秒内 / 24 秒 / 46 分钟 / 1 小时 31 分 / 19 天 15 小时. */
export const durationText = (seconds: number, t: TFunction) => {
  if (seconds < 1) return t(`${SK}.duration.lt1s`);
  if (seconds < 59.5) return t(`${SK}.duration.s`, { n: Math.round(seconds) });
  const total = Math.max(1, Math.round(seconds / 60));
  const hours = Math.floor(total / 60);
  const minutes = total % 60;
  if (hours >= 48) {
    const days = Math.floor(hours / 24);
    return hours % 24
      ? t(`${SK}.duration.dh`, { days, hours: hours % 24 })
      : t(`${SK}.duration.d`, { days });
  }
  if (hours > 0)
    return minutes
      ? t(`${SK}.duration.hm`, { hours, minutes })
      : t(`${SK}.duration.h`, { hours });
  return t(`${SK}.duration.m`, { minutes });
};

/** 879 / 14.2K / 9.4M / 243M: one decimal until it stops helping. */
export const tokenText = (value: number) => {
  const unit = (n: number, suffix: string, fixed: boolean) =>
    `${n >= 99.95 ? Math.round(n) : fixed ? n.toFixed(1) : n.toFixed(1).replace(/\.0$/, '')}${suffix}`;
  if (value >= 999_500_000) return unit(value / 1e9, 'B', true);
  if (value >= 999_500) return unit(value / 1e6, 'M', true);
  if (value >= 1_000) return unit(value / 1e3, 'K', false);
  return String(Math.round(value));
};

export const wholeText = (value: number) =>
  Math.round(value).toLocaleString('en-US');

const pad = (value: number) => String(value).padStart(2, '0');

const dayStart = (date: Date) =>
  new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();

export const clockText = (unix: number) => {
  const date = new Date(unix * 1000);
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
};

const clockSecondsText = (unix: number) => {
  const date = new Date(unix * 1000);
  return `${clockText(unix)}:${pad(date.getSeconds())}`;
};

const daysAgo = (date: Date) =>
  Math.round((dayStart(new Date()) - dayStart(date)) / 86_400_000);

const monthDay = (date: Date) =>
  `${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;

/** 今天 / 昨天 / 12-22: the list's day groups. */
export const dayText = (unix: number, t: TFunction) => {
  const date = new Date(unix * 1000);
  const diff = daysAgo(date);
  if (diff === 0) return t(`${SK}.day.today`);
  if (diff === 1) return t(`${SK}.day.yesterday`);
  return monthDay(date);
};

/** "11:05" today, "12-23 20:55" before that. */
export const whenText = (unix: number) => {
  const date = new Date(unix * 1000);
  return daysAgo(date) === 0
    ? clockText(unix)
    : `${monthDay(date)} ${clockText(unix)}`;
};

/** A call's time inside its session: with seconds, or with the date when
 *  the session ran over several days. */
export const callTimeText = (unix: number, dated: boolean) =>
  dated
    ? `${monthDay(new Date(unix * 1000))} ${clockText(unix)}`
    : clockSecondsText(unix);

export const sameDay = (a: number, b: number) =>
  dayStart(new Date(a * 1000)) === dayStart(new Date(b * 1000));

const ratio = (part: number, whole: number) =>
  whole > 0 ? part / whole : null;

/** Share of input served from cache. Sessions folded before prompt tokens
 *  counted Anthropic cache reads can hold more cache reads than input, so
 *  the share is capped at 100%. */
export const cacheRatio = (cached: number, prompt: number) => {
  const value = ratio(cached, prompt);
  return value === null ? null : Math.min(1, value);
};

export const pct = (value: number | null) =>
  value === null ? '—' : `${Math.round(value * 100)}%`;

/** "09-30 14:02 → 15:47"; the end carries its own date only when the
 *  session ran past midnight: "09-29 23:31 → 09-30 00:33". */
export const spanText = (start: number, end: number) => {
  const a = new Date(start * 1000);
  const b = new Date(end * 1000);
  return `${monthDay(a)} ${clockText(start)} → ${sameDay(start, end) ? '' : `${monthDay(b)} `}${clockText(end)}`;
};

/** all: every call failed. last: the latest one did. some: calls failed and
 *  later ones went through. */
export const sessionState = (session: {
  error_count: number;
  last_at: number;
  last_error_at?: number;
  request_count: number;
}): 'ok' | 'some' | 'last' | 'all' => {
  if (session.error_count <= 0) return 'ok';
  if (session.error_count >= session.request_count) return 'all';
  return (session.last_error_at ?? 0) >= session.last_at ? 'last' : 'some';
};

/** What the requests that carried a fair list price would have cost at it,
 *  against what they were charged. Only a real saving: no "省 0%". */
export const officialSaving = (figures: {
  compared_microusd?: number;
  official_microusd?: number;
}) => {
  const official = Number(figures.official_microusd) || 0;
  const compared = Number(figures.compared_microusd) || 0;
  if (official <= 0 || compared <= 0) return null;
  const saved = official - compared;
  const pct = Math.round((saved / official) * 100);
  if (pct < 1) return null;
  return { official, pct, saved };
};

export type SessionLane = 'stable' | 'agent' | 'fallback';

type Named = {
  client?: string | null;
  compact_count?: number;
  models: { model_name: string }[];
  session_id: string;
  source?: string | null;
  subagent_count?: number;
  title?: string;
  token_name?: string;
};

/** What a session is called and what the line under it says. The heading is
 *  the first of: its first message, the agent, the model, the library that
 *  sent it, its id. Whatever the heading leaves over goes under it, the id
 *  always. */
export const sessionNames = (
  session: Named,
  t: TFunction,
  withKey: boolean,
) => {
  const client = sessionClient(session);
  const agent = client && isKnownAgent(client) ? client : '';
  const library = client && !agent ? agentName(client) : '';
  const models = session.models
    .map((model) => model.model_name)
    .filter(Boolean);
  const model = models.length
    ? `${models[0]}${models.length > 1 ? ` +${models.length - 1}` : ''}`
    : '';
  const id = shortSessionId(session.session_id);
  const key = withKey ? session.token_name || '' : '';
  const heading = (session.title || '').trim();
  let title: string;
  let facts: string[];
  if (heading) {
    title = heading;
    facts = [agent ? agentName(agent) : '', model, key, library, id];
  } else if (agent) {
    title = agentName(agent);
    facts = [model, key, id];
  } else if (model) {
    title = model;
    facts = [key, library, id];
  } else if (library) {
    title = library;
    facts = [key, id];
  } else {
    title = t(`${SK}.list.untitled`, { id });
    facts = [key];
  }
  if (session.subagent_count) facts.push(`Subagent ${session.subagent_count}`);
  if (session.compact_count) facts.push(`Compact ${session.compact_count}`);
  return { agent, facts: facts.filter(Boolean), title };
};

/** An hour of work fills the bar. */
const FULL_BAR = 3_600;
const BAR_PARTS = 6;

/** How long the session really worked, against how long it was open. A
 *  session whose calls can no longer be read has no segments: only the span
 *  is known. */
export const sessionWork = (session: {
  last_at: number;
  segments?: { end: number; start: number }[];
  started_at: number;
}) => {
  const segments = session.segments ?? [];
  const span = Math.max(
    0,
    session.last_at - (segments[0]?.start ?? session.started_at),
  );
  if (segments.length === 0)
    return { count: 0, parts: [], span, width: 0, work: null };
  const lengths = segments.map((part) => Math.max(0, part.end - part.start));
  const work = lengths.reduce((sum, length) => sum + length, 0);
  /* Past six stretches each part stands for a few of them. */
  const parts = new Array<number>(Math.min(lengths.length, BAR_PARTS)).fill(0);
  lengths.forEach((length, index) => {
    parts[Math.floor((index * parts.length) / lengths.length)] += length;
  });
  return {
    count: segments.length,
    parts,
    span,
    width: Math.min(1, work / FULL_BAR) * 100,
    work,
  };
};
