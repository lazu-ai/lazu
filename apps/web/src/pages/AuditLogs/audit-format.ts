import type { AuditLogItem, AuditStatus } from './auditApi';
import type { TFunction } from 'i18next';

const pad2 = (value: number) => String(value).padStart(2, '0');

export function formatAuditFullTime(unixSeconds: number): string {
  if (!Number.isFinite(unixSeconds) || unixSeconds <= 0) return '—';
  const date = new Date(unixSeconds * 1000);
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}`;
}

export function formatAuditActor(
  item: Pick<
    AuditLogItem,
    'action' | 'actor_role' | 'actor_username' | 'category'
  >,
  t: TFunction,
): { name: string; role: string } {
  const raw = (item.actor_username || '').trim();
  const lower = raw.toLowerCase();
  if (lower === 'system' || (item.category === 'system' && !raw)) {
    const isRouteProbe = item.action.startsWith('system.channel.');
    return {
      name: t('page.console.audit.actor.system'),
      role: isRouteProbe
        ? t('page.console.audit.actorRole.routeProbe')
        : t('page.console.audit.actorRole.worker'),
    };
  }
  if (!raw || lower === 'unknown') {
    return {
      name: raw || 'unknown',
      role: t('page.console.audit.actorRole.unauthenticated'),
    };
  }
  // Root is the only root; a second line saying so repeats the name.
  if (item.actor_role >= 100) {
    return { name: raw, role: '' };
  }
  if (item.actor_role >= 10) {
    return {
      name: raw,
      role: t('page.console.audit.actorRole.admin'),
    };
  }
  return {
    name: raw,
    role: t('page.console.audit.actorRole.member'),
  };
}

export function formatActorOptionLabel(actor: string, t: TFunction): string {
  const lower = actor.trim().toLowerCase();
  if (lower === 'system') return t('page.console.audit.actor.system');
  if (lower === 'unknown') {
    return t('page.console.audit.actorRole.unauthenticated');
  }
  return actor;
}

const KNOWN_TARGET_TYPES = [
  'user',
  'pricing',
  'channel',
  'route',
  'token',
  'model',
  'setting',
  'account',
  'announcement',
  'payment',
  'session',
] as const;

export function auditTargetTypeLabel(targetType: string, t: TFunction): string {
  const normalized = targetType.trim().toLowerCase();
  switch (normalized) {
    case 'user':
      return t('page.console.audit.target.user');
    case 'pricing':
      return t('page.console.audit.target.pricing');
    case 'channel':
      return t('page.console.audit.target.channel');
    case 'route':
      return t('page.console.audit.target.route');
    case 'token':
      return t('page.console.audit.target.token');
    case 'model':
      return t('page.console.audit.target.model');
    case 'setting':
      return t('page.console.audit.target.setting');
    case 'account':
      return t('page.console.audit.target.account');
    case 'announcement':
      return t('page.console.audit.target.announcement');
    case 'payment':
      return t('page.console.audit.target.payment');
    case 'session':
      return t('page.console.audit.target.session');
    default:
      return targetType || t('page.console.audit.target.other');
  }
}

export function buildTargetTypeOptions(
  facetTypes: string[],
  t: TFunction,
): Array<{ label: string; value: string }> {
  const ordered = new Set<string>(KNOWN_TARGET_TYPES);
  for (const item of facetTypes) {
    if (item) ordered.add(item);
  }
  return [...ordered].map((value) => ({
    label: auditTargetTypeLabel(value, t),
    value,
  }));
}

const sessionDetailHref = (id: string) =>
  `/console/usage/sessions/${encodeURIComponent(id)}?scope=platform`;

/** Where the expanded row's link goes: the record's own page when the target
 *  has one (a session, a channel, an account), otherwise the list it lives in. */
export function auditTargetDestination(
  item: Pick<
    AuditLogItem,
    'action' | 'target_id' | 'target_name' | 'target_type'
  >,
  t: TFunction,
): { label: string; to: string } | null {
  if (item.action === 'system.channel.auto_bypass') {
    return {
      label: t('page.console.audit.link.modelStatus'),
      to: '/console/health',
    };
  }
  const id = item.target_id.trim();
  const name = item.target_name.trim();
  const own = (to: string) => ({
    label: t('page.console.audit.link.openTarget', {
      target: auditTargetTypeLabel(item.target_type, t),
    }),
    to,
  });
  switch (item.target_type) {
    case 'session':
      if (id) return own(sessionDetailHref(id));
      return {
        label: t('page.console.audit.link.usageSessions'),
        to: '/console/usage?view=sessions',
      };
    case 'channel':
      if (id && id !== 'batch') {
        return own(`/console/model-ops/sources/${encodeURIComponent(id)}`);
      }
      return {
        label: t('page.console.audit.link.channelDetail'),
        to: '/console/model-ops/sources',
      };
    case 'user':
      if (name) {
        return own(
          `/console/organizations?account=${encodeURIComponent(name)}`,
        );
      }
      return {
        label: t('page.console.audit.link.userLedger'),
        to: '/console/organizations',
      };
    case 'payment':
      return {
        label: t('page.console.audit.link.userLedger'),
        to: '/console/organizations',
      };
    case 'pricing':
    case 'model':
    case 'route':
      return {
        label: t('page.console.audit.link.modelOps'),
        to: '/console/model-ops',
      };
    case 'token':
      return {
        label: t('page.console.audit.link.apiKeys'),
        to: '/console/token',
      };
    case 'setting':
    case 'account':
      return {
        label: t('page.console.audit.link.securitySettings'),
        to: '/console/setting',
      };
    case 'announcement':
      return {
        label: t('page.console.audit.link.ops'),
        to: '/console/ops',
      };
    default:
      return null;
  }
}

/** A tag beside the action for what kind of act it was. The result column
 *  says only whether it went through, so a successful key reveal reads
 *  "succeeded" with a "sensitive" tag rather than a result of "sensitive". */
export function auditActionTag(
  status: AuditStatus,
  t: TFunction,
): { label: string } | null {
  if (status === 'sensitive') {
    return { label: t('page.console.audit.status.sensitive') };
  }
  if (status === 'warning') {
    return { label: t('page.console.audit.status.warning') };
  }
  return null;
}

/** System events are written with a placeholder loopback address. */
export function auditSourceIsInternal(
  item: Pick<AuditLogItem, 'category' | 'source_ip'>,
): boolean {
  const ip = item.source_ip.trim();
  return (
    item.category === 'system' && (!ip || ip === '127.0.0.1' || ip === '::1')
  );
}

/** One-line preview of the first changed field, for the collapsed row. */
export function auditDiffPreview(
  diffs: AuditLogItem['diffs'],
  format: (field: string, value: string) => string = (_field, value) => value,
): { more: number; text: string } | null {
  const first = diffs[0];
  if (!first) return null;
  const before = format(first.field, first.before || '—');
  const after = format(first.field, first.after || '—');
  return {
    more: diffs.length - 1,
    text: `${first.field} ${before} → ${after}`,
  };
}

const GROUP_MIN_SIZE = 3;
const GROUP_MAX_GAP_SECONDS = 10 * 60;

export type AuditDisplayRow =
  | { date: Date; key: string; kind: 'day' }
  | { item: AuditLogItem; key: string; kind: 'item' }
  | { items: AuditLogItem[]; key: string; kind: 'group' };

const localDayKey = (unixSeconds: number) => {
  const date = new Date(unixSeconds * 1000);
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`;
};

const sameRun = (a: AuditLogItem, b: AuditLogItem) =>
  a.actor_username === b.actor_username &&
  a.action === b.action &&
  a.target_type === b.target_type &&
  localDayKey(a.created_at) === localDayKey(b.created_at) &&
  Math.abs(a.created_at - b.created_at) <= GROUP_MAX_GAP_SECONDS;

/** Splits a page of newest-first records into day headings, single rows and
 *  runs: the same person doing the same kind of act to the same kind of
 *  target, three times or more with no gap over ten minutes, becomes one row. */
export function buildAuditDisplayRows(
  items: AuditLogItem[],
): AuditDisplayRow[] {
  const rows: AuditDisplayRow[] = [];
  let day = '';
  let index = 0;
  while (index < items.length) {
    const head = items[index];
    const headDay = localDayKey(head.created_at);
    if (headDay !== day) {
      day = headDay;
      rows.push({
        date: new Date(head.created_at * 1000),
        key: `day-${headDay}`,
        kind: 'day',
      });
    }
    let end = index + 1;
    while (end < items.length && sameRun(items[end - 1], items[end])) end += 1;
    const run = items.slice(index, end);
    if (run.length >= GROUP_MIN_SIZE) {
      rows.push({ items: run, key: `group-${head.audit_id}`, kind: 'group' });
    } else {
      for (const item of run) {
        rows.push({ item, key: item.audit_id, kind: 'item' });
      }
    }
    index = end;
  }
  return rows;
}

/** "Today · 12月11日"-style heading for a day group. */
export function formatAuditDayLabel(
  date: Date,
  t: TFunction,
  locale: string,
  now = new Date(),
): string {
  const startOfDay = (value: Date) =>
    new Date(value.getFullYear(), value.getMonth(), value.getDate()).getTime();
  const diffDays = Math.round((startOfDay(now) - startOfDay(date)) / 86400000);
  const sameYear = date.getFullYear() === now.getFullYear();
  const dateText = new Intl.DateTimeFormat(locale, {
    day: 'numeric',
    month: 'long',
    ...(sameYear ? {} : { year: 'numeric' }),
  }).format(date);
  if (diffDays === 0)
    return `${t('page.console.audit.day.today')} · ${dateText}`;
  if (diffDays === 1) {
    return `${t('page.console.audit.day.yesterday')} · ${dateText}`;
  }
  return dateText;
}

/** "HH:mm:ss" for rows under a day heading. */
export function formatAuditClock(unixSeconds: number): string {
  if (!Number.isFinite(unixSeconds) || unixSeconds <= 0) return '—';
  const date = new Date(unixSeconds * 1000);
  return `${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}`;
}

export function auditStatusMeta(
  status: AuditStatus,
  t: TFunction,
): {
  dotTone: 'danger' | 'ok' | 'warn';
  label: string;
  textTone: 'danger' | 'ink' | 'warn';
} {
  switch (status) {
    case 'warning':
      return {
        dotTone: 'warn',
        label: t('page.console.audit.status.warning'),
        textTone: 'warn',
      };
    case 'sensitive':
      return {
        dotTone: 'warn',
        label: t('page.console.audit.status.sensitive'),
        textTone: 'warn',
      };
    case 'blocked':
      return {
        dotTone: 'danger',
        label: t('page.console.audit.status.blocked'),
        textTone: 'danger',
      };
    default:
      return {
        dotTone: 'ok',
        label: t('page.console.audit.status.ok'),
        textTone: 'ink',
      };
  }
}

const ACTION_SUMMARY_KEYS: Record<string, string> = {
  'access_address.grant': 'page.console.audit.action.accessAddressGrant',
  'access_address.update': 'page.console.audit.action.accessAddressUpdate',
  'account.delete': 'page.console.audit.action.accountDelete',
  'account.restore': 'page.console.audit.action.accountRestore',
  'auth.login.failed': 'page.console.audit.action.authLoginFailed',
  'auth.login.locked': 'page.console.audit.action.authLoginLocked',
  'channel.create': 'page.console.audit.action.channelCreate',
  'channel.delete': 'page.console.audit.action.channelDelete',
  'channel.key.reveal': 'page.console.audit.action.channelKeyReveal',
  'channel.status.update': 'page.console.audit.action.channelStatusUpdate',
  'channel.update': 'page.console.audit.action.channelUpdate',
  'channel_health.route_retreat.clear':
    'page.console.audit.action.routeRetreatClear',
  'channel_health.route_role.update':
    'page.console.audit.action.routeRoleUpdate',
  'model_ops.lane.delete': 'page.console.audit.action.laneDelete',
  'model_ops.lane.reprice': 'page.console.audit.action.laneReprice',
  'model_ops.lane.save': 'page.console.audit.action.laneSave',
  'model_ops.source.go_live': 'page.console.audit.action.sourceGoLive',
  'model_ops.source.remove_watched_models':
    'page.console.audit.action.sourceRemoveWatched',
  'model_ops.tier_config.save': 'page.console.audit.action.tierConfigSave',
  'payment.dispute.resolve': 'page.console.audit.action.paymentDisputeResolve',
  'price_plan.create': 'page.console.audit.action.pricePlanCreate',
  'price_plan.delete': 'page.console.audit.action.pricePlanDelete',
  'price_plan.update': 'page.console.audit.action.pricePlanUpdate',
  'pricing.sell_price.delete': 'page.console.audit.action.sellPriceDelete',
  'pricing.sell_price.upsert': 'page.console.audit.action.sellPriceUpsert',
  'session.view': 'page.console.audit.action.sessionView',
  'settings.update': 'page.console.audit.action.settingsUpdate',
  'system.channel.auto_bypass':
    'page.console.audit.action.systemChannelAutoBypass',
  'system.channel.auto_enable':
    'page.console.audit.action.systemChannelAutoEnable',
  'token.create': 'page.console.audit.action.tokenCreate',
  'token.delete': 'page.console.audit.action.tokenDelete',
  'token.reveal': 'page.console.audit.action.tokenReveal',
  'token.revoke': 'page.console.audit.action.tokenRevoke',
  'token.rotate': 'page.console.audit.action.tokenRotate',
  'token.update': 'page.console.audit.action.tokenUpdate',
  'user.create': 'page.console.audit.action.userCreate',
  'user.delete': 'page.console.audit.action.userDelete',
  'user.price_plan.update': 'page.console.audit.action.userPricePlanUpdate',
  'user.quota.adjust': 'page.console.audit.action.userQuotaAdjust',
  'user.update': 'page.console.audit.action.userUpdate',
};

export function auditActionSummary(
  item: Pick<AuditLogItem, 'action' | 'diffs' | 'target_name'>,
  t: TFunction,
): string {
  const action = item.action.trim();
  const key = ACTION_SUMMARY_KEYS[action];
  if (key) {
    return t(key);
  }
  if (action.startsWith('user.manage.')) {
    const sub = action.slice('user.manage.'.length);
    if (sub === 'enable') return t('page.console.audit.action.userEnable');
    if (sub === 'disable') return t('page.console.audit.action.userDisable');
    if (sub === 'promote') return t('page.console.audit.action.userPromote');
    if (sub === 'demote') return t('page.console.audit.action.userDemote');
    if (sub === 'delete') return t('page.console.audit.action.userDelete');
    return t('page.console.audit.action.userManage');
  }
  if (action.startsWith('model_ops.')) {
    return t('page.console.audit.action.modelOpsUpdate');
  }
  return action.replace(/[._]+/g, ' ');
}
