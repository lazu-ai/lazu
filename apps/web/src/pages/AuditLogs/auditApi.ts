import { API } from '../../helpers/api';
import { unwrap } from '../../lib/api-error';
import { readBlobDownloadError } from '../Log/log-support';

export type AuditCategory = 'all' | 'admin' | 'system' | 'security';
export type AuditStatus = 'ok' | 'warning' | 'sensitive' | 'blocked';
export type AuditRangePreset = '24h' | '7d' | '30d' | '90d';

export type AuditDiffField = {
  after: string;
  before: string;
  field: string;
  masked?: boolean;
};

export type AuditLogItem = {
  action: string;
  actor_id: number;
  actor_role: number;
  actor_username: string;
  audit_id: string;
  category: Exclude<AuditCategory, 'all'>;
  created_at: number;
  diffs: AuditDiffField[];
  raw_target_type: string;
  route: string;
  source_ip: string;
  status: AuditStatus;
  target_id: string;
  target_name: string;
  target_type: string;
  user_agent: string;
};

type AuditLogCounts = {
  admin: number;
  all: number;
  security: number;
  system: number;
};

type AuditLogFacets = {
  actors: string[];
  target_types: string[];
};

type AuditLogListResult = {
  counts: AuditLogCounts;
  facets: AuditLogFacets;
  items: AuditLogItem[];
  page: number;
  page_size: number;
  total: number;
};

type AuditLogQueryParams = {
  actor: string;
  category: AuditCategory;
  page: number;
  pageSize: number;
  q: string;
  range: AuditRangePreset;
  status: string;
  targetType: string;
};

const RANGE_SECONDS: Record<AuditRangePreset, number> = {
  '24h': 24 * 3600,
  '7d': 7 * 24 * 3600,
  '30d': 30 * 24 * 3600,
  '90d': 90 * 24 * 3600,
};

export function parseAuditRange(value: string | null): AuditRangePreset {
  if (value === '24h' || value === '7d' || value === '30d' || value === '90d') {
    return value;
  }
  return '7d';
}

export function parseAuditCategory(value: string | null): AuditCategory {
  if (value === 'admin' || value === 'system' || value === 'security') {
    return value;
  }
  return 'all';
}

function buildAuditRequestParams(
  params: AuditLogQueryParams,
  nowUnix = Math.floor(Date.now() / 1000),
): Record<string, string | number> {
  const query: Record<string, string | number> = {
    end_timestamp: nowUnix,
    p: params.page,
    page_size: params.pageSize,
    start_timestamp: nowUnix - RANGE_SECONDS[params.range],
  };
  if (params.category !== 'all') query.category = params.category;
  if (params.targetType) query.target_type = params.targetType;
  if (params.actor) query.actor = params.actor;
  if (params.status) query.status = params.status;
  const keyword = params.q.trim();
  if (keyword) query.q = keyword;
  return query;
}

export async function fetchAuditLogs(
  params: AuditLogQueryParams,
): Promise<AuditLogListResult> {
  const response = await API.get('/api/admin/audit-logs', {
    params: buildAuditRequestParams(params),
  });
  return unwrap<AuditLogListResult>(response);
}

export async function exportAuditLogsCSV(
  params: AuditLogQueryParams,
): Promise<number | null> {
  try {
    const query = buildAuditRequestParams(params);
    delete query.p;
    delete query.page_size;
    const response = await API.get('/api/admin/audit-logs/export', {
      params: query,
      responseType: 'blob',
      skipErrorHandler: true,
    });
    const blob = new Blob([response.data], {
      type: 'text/csv;charset=utf-8',
    });
    const href = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = href;
    link.download = `lazu-audit-logs-${params.range}.csv`;
    document.body.appendChild(link);
    link.click();
    link.remove();
    URL.revokeObjectURL(href);
    const limit = Number(response.headers['x-lazu-export-limit']);
    return Number.isInteger(limit) && limit > 0 ? limit : null;
  } catch (error) {
    throw await readBlobDownloadError(error);
  }
}
