import type { AuditLogItem, AuditStatus } from './auditApi';
import type { TFunction } from 'i18next';

const pad2 = (value: number) => String(value).padStart(2, '0');

/** Format a Unix timestamp as "MM-DD HH:mm:ss" within the current year,
 *  matching the flat audit ledger rhythm. Older years prefix "YYYY-". */
export function formatAuditShortTime(
  unixSeconds: number,
  nowYear = new Date().getFullYear(),
): string {
  if (!Number.isFinite(unixSeconds) || unixSeconds <= 0) return '—';
  const date = new Date(unixSeconds * 1000);
  const year = date.getFullYear();
  const base = `${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}`;
  return year === nowYear ? base : `${year}-${base}`;
}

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
  if (item.actor_role >= 100) {
    return {
      name: raw,
      role: t('page.console.audit.actorRole.root'),
    };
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

export function auditTargetDestination(
  item: Pick<AuditLogItem, 'action' | 'target_type'>,
  t: TFunction,
): { label: string; to: string } | null {
  if (item.action === 'system.channel.auto_bypass') {
    return {
      label: t('page.console.audit.link.modelStatus'),
      to: '/console/health',
    };
  }
  switch (item.target_type) {
    case 'user':
    case 'payment':
      return {
        label: t('page.console.audit.link.userLedger'),
        to: '/console/organizations',
      };
    case 'pricing':
    case 'model':
      return {
        label: t('page.console.audit.link.modelOps'),
        to: '/console/model-ops',
      };
    case 'channel':
      return {
        label: t('page.console.audit.link.channelDetail'),
        to: '/console/model-ops/sources',
      };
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
    case 'session':
      return {
        label: t('page.console.audit.link.usageSessions'),
        to: '/console/usage?view=sessions',
      };
    default:
      return null;
  }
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
