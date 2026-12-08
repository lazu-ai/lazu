/* 待同步: what the channels' upstreams list now, against what each channel
 * carries. Nothing runs this on a schedule; a person starts it, and the last
 * result is kept in this browser so the page can say what is waiting. */
import { useSyncExternalStore } from 'react';
import { API } from '../../helpers/api';
import { unwrap } from '../../lib/api-error';
import type { ModelOpsSource } from '../../hooks/models/useModelOpsQuery';

const STORAGE_KEY = 'lazu.modelOps.upstreamCheck';

export type UpstreamAdded = {
  /** Channels whose upstream lists this name. */
  channels: Array<{ id: string; name: string }>;
  name: string;
};

export type UpstreamGone = {
  channel: { id: string; lane: string; name: string };
  /** Our model name; the upstream calls it `upstream`. */
  model: string;
  upstream: string;
};

export type UpstreamCheck = {
  added: UpstreamAdded[];
  at: number;
  checked: number;
  /** Channels whose upstream did not answer. */
  failed: Array<{ id: string; name: string }>;
  gone: UpstreamGone[];
  /** Keys a person chose to ignore: `a:<name>` and `g:<channel>:<model>`. */
  ignored: string[];
};

export const addedKey = (row: UpstreamAdded) => `a:${row.name}`;
export const goneKey = (row: UpstreamGone) =>
  `g:${row.channel.id}:${row.model}`;

const listeners = new Set<() => void>();
let cached: UpstreamCheck | null | undefined;

const read = (): UpstreamCheck | null => {
  if (cached !== undefined) return cached;
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    cached = raw ? (JSON.parse(raw) as UpstreamCheck) : null;
  } catch {
    cached = null;
  }
  return cached;
};

export const saveUpstreamCheck = (next: UpstreamCheck | null) => {
  cached = next;
  try {
    if (next) window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
    else window.localStorage.removeItem(STORAGE_KEY);
  } catch {
    /* Private mode: the result lives for this page only. */
  }
  listeners.forEach((listener) => listener());
};

export function useUpstreamCheck() {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    read,
    () => null,
  );
}

/** The rows still waiting: not applied, not ignored. */
export const pendingRows = (check: UpstreamCheck | null) => {
  if (!check) return { added: [], gone: [], total: 0 };
  const ignored = new Set(check.ignored);
  const added = check.added.filter((row) => !ignored.has(addedKey(row)));
  const gone = check.gone.filter((row) => !ignored.has(goneKey(row)));
  return { added, gone, total: added.length + gone.length };
};

const splitList = (value: unknown): string[] =>
  (Array.isArray(value) ? value : String(value || '').split(/[\n,]/))
    .map((item) => String(item).trim())
    .filter(Boolean);

const readMapping = (raw: unknown): Record<string, string> => {
  if (raw && typeof raw === 'object') return raw as Record<string, string>;
  try {
    const parsed = JSON.parse(String(raw || '{}'));
    return parsed && typeof parsed === 'object' ? parsed : {};
  } catch {
    return {};
  }
};

type ChannelDetail = Record<string, unknown> & {
  model_mapping?: string | null;
  models?: string;
};

const channelDetail = async (id: string) =>
  unwrap<ChannelDetail>(await API.get(`/api/channel/${id}`));

/** Ask every enabled channel's upstream for its list and compare. */
export async function runUpstreamCheck(
  sources: ModelOpsSource[],
  previous: UpstreamCheck | null,
): Promise<UpstreamCheck> {
  const live = sources.filter((source) => source.status === 1);
  const added = new Map<string, UpstreamAdded>();
  const gone: UpstreamGone[] = [];
  const failed: UpstreamCheck['failed'] = [];
  await Promise.all(
    live.map(async (source) => {
      try {
        const [listed, detail] = await Promise.all([
          API.get(`/api/channel/fetch_models/${source.id}`, {
            skipErrorHandler: true,
          }).then((response) => splitList(unwrap<unknown>(response))),
          channelDetail(source.id),
        ]);
        if (!listed.length) {
          failed.push({ id: source.id, name: source.name });
          return;
        }
        const mapping = readMapping(detail.model_mapping);
        const carried = splitList(detail.models);
        const upstreamOf = (model: string) => mapping[model] || model;
        const offered = new Set(listed);
        const known = new Set(carried.map(upstreamOf));
        for (const name of listed) {
          if (known.has(name)) continue;
          const row = added.get(name) || { channels: [], name };
          row.channels.push({ id: source.id, name: source.name });
          added.set(name, row);
        }
        for (const model of carried) {
          if (offered.has(upstreamOf(model))) continue;
          gone.push({
            channel: { id: source.id, lane: source.lane, name: source.name },
            model,
            upstream: upstreamOf(model),
          });
        }
      } catch {
        failed.push({ id: source.id, name: source.name });
      }
    }),
  );
  return {
    added: [...added.values()].sort((a, b) => a.name.localeCompare(b.name)),
    at: Date.now(),
    checked: live.length - failed.length,
    failed,
    gone,
    ignored: previous?.ignored || [],
  };
}

/** Write the chosen rows: new names join their channels (and the catalog,
 *  unlisted, when it lacks them); names an upstream dropped leave theirs.
 *  Each channel is read whole and written back whole. */
export async function applyUpstreamRows({
  added,
  catalog,
  gone,
}: {
  added: UpstreamAdded[];
  catalog: Set<string>;
  gone: UpstreamGone[];
}) {
  for (const row of added) {
    if (catalog.has(row.name)) continue;
    /* Created unlisted: the create endpoint lists a new model whatever
       status it is sent, so the status is set right after. */
    const created = unwrap<{ id?: number }>(
      await API.post('/api/models/', { model_name: row.name, status: 0 }),
    );
    if (created?.id) {
      unwrap(
        await API.put('/api/model_ops/models/status', {
          ids: [created.id],
          status: 0,
        }),
      );
    }
  }
  const byChannel = new Map<string, { add: string[]; drop: Set<string> }>();
  const entry = (id: string) => {
    const current = byChannel.get(id) || { add: [], drop: new Set<string>() };
    byChannel.set(id, current);
    return current;
  };
  added.forEach((row) =>
    row.channels.forEach((channel) => entry(channel.id).add.push(row.name)),
  );
  gone.forEach((row) => entry(row.channel.id).drop.add(row.model));

  for (const [id, change] of byChannel) {
    const detail = await channelDetail(id);
    const mapping = readMapping(detail.model_mapping);
    const models = splitList(detail.models).filter(
      (model) => !change.drop.has(model),
    );
    for (const name of change.add)
      if (!models.includes(name)) models.push(name);
    change.drop.forEach((model) => delete mapping[model]);
    const costs = Array.isArray(detail.provider_cost_prices)
      ? (detail.provider_cost_prices as Array<{ model_name?: string }>).filter(
          (row) => !change.drop.has(String(row.model_name || '')),
        )
      : undefined;
    const payload: Record<string, unknown> = {
      ...detail,
      model_mapping: JSON.stringify(mapping),
      models: models.join(','),
    };
    if (costs) payload.provider_cost_prices = costs;
    delete payload.key;
    unwrap(await API.put('/api/channel/', payload));
  }
}
