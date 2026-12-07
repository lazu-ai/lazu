/* What a source serves, as the console edits it: public model names (the
   channel's `models`) plus the upstream ID each one is requested as (its
   `model_mapping`, public → upstream). These helpers keep the two in step. */

type ModelMapping = Record<string, string>;

export const parseModelMapping = (raw?: string | null): ModelMapping => {
  if (!raw || !raw.trim()) return {};
  try {
    const parsed = JSON.parse(raw) as unknown;
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return {};
    }
    const out: ModelMapping = {};
    for (const [key, value] of Object.entries(parsed)) {
      if (typeof value === 'string' && value.trim()) {
        out[key.trim()] = value.trim();
      }
    }
    return out;
  } catch {
    return {};
  }
};

export const serializeModelMapping = (mapping: ModelMapping) =>
  Object.keys(mapping).length ? JSON.stringify(mapping) : '';

/** The upstream ID a public name is requested as. */
const upstreamIdOf = (name: string, mapping: ModelMapping) =>
  mapping[name] || name;

/** The name an upstream ID should be sold under. An aggregator that prefixes
 *  its IDs ("vendor/claude-opus-5-5") maps onto the catalog's own name when
 *  the catalog knows the rest of it and not the whole. */
export const suggestPublicName = (
  upstreamId: string,
  catalog: ReadonlySet<string>,
) => {
  if (catalog.has(upstreamId)) return upstreamId;
  const slash = upstreamId.lastIndexOf('/');
  if (slash > 0) {
    const tail = upstreamId.slice(slash + 1);
    if (tail && catalog.has(tail)) return tail;
  }
  return upstreamId;
};

/** Adds upstream IDs to what a source serves. A suggested public name that
 *  another selected ID already holds falls back to the raw ID, so two
 *  upstreams never land on one name. */
export const serveUpstreamIds = (
  models: string[],
  mapping: ModelMapping,
  upstreamIds: string[],
  catalog: ReadonlySet<string>,
) => {
  const nextModels = [...models];
  const nextMapping = { ...mapping };
  const taken = new Set(nextModels);
  const servedUpstream = new Set(
    nextModels.map((name) => upstreamIdOf(name, nextMapping)),
  );
  for (const id of upstreamIds) {
    if (servedUpstream.has(id)) continue;
    let name = suggestPublicName(id, catalog);
    if (taken.has(name)) name = id;
    if (taken.has(name)) continue;
    taken.add(name);
    servedUpstream.add(id);
    nextModels.push(name);
    if (name !== id) nextMapping[name] = id;
  }
  return { mapping: nextMapping, models: nextModels };
};

/** Stops serving public names; their mapping goes with them. */
export const stopServing = (
  models: string[],
  mapping: ModelMapping,
  names: string[],
) => {
  const drop = new Set(names);
  const nextMapping = { ...mapping };
  for (const name of names) delete nextMapping[name];
  return {
    mapping: nextMapping,
    models: models.filter((name) => !drop.has(name)),
  };
};

/** One row of a source's 模型 table. */
export type SourceModelRow = {
  /** The public name, or the suggested one for a model not served yet. */
  name: string;
  served: boolean;
  upstreamId: string;
};

/** Every model a source serves or was toggled off during this edit session. */
export const buildSourceModelRows = (
  models: string[],
  mapping: ModelMapping,
  knownModels: string[] = [],
): SourceModelRow[] => {
  const servedSet = new Set(models);
  const rows: SourceModelRow[] = [];
  const seen = new Set<string>();
  for (const name of models) {
    if (seen.has(name)) continue;
    seen.add(name);
    rows.push({
      name,
      served: true,
      upstreamId: upstreamIdOf(name, mapping),
    });
  }
  for (const name of knownModels) {
    if (seen.has(name)) continue;
    seen.add(name);
    rows.push({
      name,
      served: servedSet.has(name),
      upstreamId: upstreamIdOf(name, mapping),
    });
  }
  return rows;
};

/** "11-05 22:12": the short local time every log line starts with. */
export const formatCheckTime = (unix?: number) => {
  if (!unix) return '—';
  const date = new Date(unix * 1000);
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
};
