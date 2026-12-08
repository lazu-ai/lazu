import { primaryShare } from './formatters';
import type {
  ModelOpsPoolEntry,
  ModelOpsSource,
} from '../../hooks/models/useModelOpsQuery';
import type { TFunction } from 'i18next';

const ns = 'page.console.modelOps';

/** A source whose every route is still being watched: it carries no traffic
 *  at all yet, so its row shows the watch instead of a live record. */
export const isObservingSource = (source: ModelOpsSource) =>
  Boolean(source.observation && !source.observation.live_routes);

/** The upstream's display name. A type the console has no name for arrives as
 *  its bare number, which reads as a count next to "12 个模型". */
const sourceTypeName = (source: ModelOpsSource, t: TFunction) => {
  const name = String(source.type_name || '').trim();
  if (name && !/^\d+$/.test(name)) return name;
  return t(`${ns}.sources.unknownType`, {
    defaultValue: '未知类型 {{type}}',
    type: name || source.type,
  });
};

/* The adapters 新建来源 offers, named the way its type buttons name them. */
const ADAPTER_LABEL: Record<number, [string, string]> = {
  1: ['openai', 'OpenAI 兼容'],
  8: ['custom', '自定义'],
  14: ['anthropic', 'Anthropic'],
  24: ['gemini', 'Gemini'],
  48: ['xai', 'xAI'],
};

/** What a source speaks, as the source pages label it. */
export const sourceAdapterLabel = (source: ModelOpsSource, t: TFunction) => {
  const known = ADAPTER_LABEL[Number(source.type)];
  return known
    ? t(`page.console.channel.form.create.typeOption.${known[0]}`, {
        defaultValue: known[1],
      })
    : sourceTypeName(source, t);
};

/** One route's role in its lane, the way the supply pages say it: 主用 with
 *  its share when the lane has several primaries, 备用 1/2 in the order the
 *  router tries them, 观察中 with its day for a route still being watched. */
export const routeRoleLabel = (
  entries: ModelOpsPoolEntry[],
  entry: ModelOpsPoolEntry,
  t: TFunction,
) => {
  const role = entry.role || 'primary';
  if (role === 'inventory' || (entry.observation && !entry.observation.ready)) {
    const observation = entry.observation;
    return observation
      ? t(`${ns}.supply.role.observingDay`, {
          day: observation.complete
            ? observation.days_required
            : observation.day,
          defaultValue: '观察中 · {{day}}/{{total}} 天',
          total: observation.days_required,
        })
      : t(`${ns}.supply.role.observing`, { defaultValue: '观察中' });
  }
  if (role === 'backup') {
    const backups = entries
      .filter((item) => item.role === 'backup')
      .sort((a, b) => b.priority - a.priority);
    const index = backups.findIndex(
      (item) => item.channel_id === entry.channel_id,
    );
    return t(`${ns}.supply.role.backup`, {
      defaultValue: '备用 {{n}}',
      n: index + 1,
    });
  }
  const primaries = entries.filter(
    (item) => (item.role || 'primary') === 'primary',
  );
  if (primaries.length > 1) {
    return t(`${ns}.supply.role.primaryShare`, {
      defaultValue: '主用 {{share}}%',
      share: Math.round(primaryShare(primaries, entry) * 100),
    });
  }
  return t(`${ns}.supply.role.primary`, { defaultValue: '主用' });
};
