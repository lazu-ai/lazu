/* Background usage exports: the jobs a user started (or the monthly schedule
 * started for them), the estimate for a draft, and the monthly schedule. A
 * job runs on the server; the list is polled only while one is in flight. */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { API } from '../../helpers/api';
import { unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';
import type { AxiosResponse } from 'axios';

export type UsageExportContent = 'day' | 'day_model' | 'rows';
export type UsageExportFormat = 'csv' | 'xlsx';
export type UsageExportStatus =
  | 'cancelled'
  | 'expired'
  | 'failed'
  | 'queued'
  | 'ready'
  | 'running';

export type UsageExportFilters = {
  channel?: string;
  channel_match?: string;
  client?: string;
  effort_clamped?: boolean;
  group?: string;
  model_match?: string;
  model_name?: string;
  project_id?: string;
  q?: string;
  reason?: string;
  result?: string;
  status?: 'failed' | 'success';
  /** Answered by the server on a project manager's export. */
  team?: boolean;
  token_id?: string;
  token_match?: string;
  token_name?: string;
  user_id?: string;
  user_match?: string;
  username?: string;
};

export type UsageExportParams = {
  columns: string[];
  content: UsageExportContent;
  end_at: number;
  filters: UsageExportFilters;
  format: UsageExportFormat;
  scope: 'global' | 'self';
  start_at: number;
  timezone: string;
};

export type UsageExportJob = UsageExportParams & {
  bytes: number;
  created_at: number;
  deduplicated?: boolean;
  downloaded_at: number;
  error_code: string;
  expires_at: number;
  finished_at: number;
  id: string;
  progress: number;
  row_count: number;
  source: 'manual' | 'monthly';
  status: UsageExportStatus;
};

type UsageExportEstimate = {
  bytes: number;
  earliest_rows_at: number;
  earliest_summary_at: number;
  rows: number;
  /** A local preview counted only up to its cap: "2,000+". */
  rows_at_least?: boolean;
};

type UsageExportSchedule = {
  content: UsageExportContent;
  enabled: boolean;
  format: UsageExportFormat;
  last_run_at: number;
  next_run_at: number;
  /** The zone the 1st-of-month 09:00 run is in (the site's). */
  timezone?: string;
};

const LIST_KEY = queryKeys.console.detail('usageExports', 'list');
const SCHEDULE_KEY = queryKeys.console.detail('usageExports', 'schedule');

export const isActiveExport = (job: UsageExportJob) =>
  job.status === 'queued' || job.status === 'running';

export function useUsageExportJobs() {
  return useQuery({
    queryKey: LIST_KEY,
    queryFn: async () =>
      unwrap<{ items: UsageExportJob[] }>(
        await API.get('/api/usage/exports?limit=20'),
      ).items ?? [],
    refetchInterval: (query) =>
      query.state.data?.some(isActiveExport) ? 2000 : false,
    staleTime: 10_000,
  });
}

export function useUsageExportEstimate(
  params: UsageExportParams | null,
  enabled: boolean,
) {
  return useQuery({
    enabled: enabled && params !== null,
    placeholderData: (previous) => previous,
    queryKey: queryKeys.console.detail('usageExportEstimate', [
      JSON.stringify(params),
    ]),
    queryFn: async () =>
      unwrap<UsageExportEstimate>(
        await API.post('/api/usage/exports/estimate', params, {
          skipErrorHandler: true,
        }),
      ),
    staleTime: 30_000,
  });
}

type ExportAction = 'cancel' | 'remove' | 'rerun' | 'retry';

/* Literal paths, so the route-coverage check can see each caller. */
const ACTIONS: Record<
  ExportAction,
  (id: string) => Promise<AxiosResponse<unknown>>
> = {
  cancel: async (id) => API.post(`/api/usage/exports/${id}/cancel`),
  remove: async (id) => API.delete(`/api/usage/exports/${id}`),
  rerun: async (id) => API.post(`/api/usage/exports/${id}/rerun`),
  retry: async (id) => API.post(`/api/usage/exports/${id}/retry`),
};

export function useUsageExportActions() {
  const client = useQueryClient();
  const refresh = () => client.invalidateQueries({ queryKey: LIST_KEY });
  const act = useMutation({
    mutationFn: async ({ id, kind }: { id: string; kind: ExportAction }) =>
      unwrap(await ACTIONS[kind](id)),
    onSettled: refresh,
  });
  const create = useMutation({
    mutationFn: async (params: UsageExportParams) =>
      unwrap<UsageExportJob>(await API.post('/api/usage/exports', params)),
    onSettled: refresh,
  });
  return { act, create, refresh };
}

/** Streams the file through the authenticated route, then saves it under the
 *  name the server gives it. */
export async function downloadUsageExport(job: UsageExportJob) {
  const response = await API.get(`/api/usage/exports/${job.id}/download`, {
    responseType: 'blob',
    skipErrorHandler: true,
  });
  const header = String(response.headers?.['content-disposition'] || '');
  const named =
    /filename\*=UTF-8''([^;]+)/i.exec(header)?.[1] ||
    /filename="?([^";]+)"?/i.exec(header)?.[1];
  const href = URL.createObjectURL(new Blob([response.data]));
  const link = document.createElement('a');
  link.href = href;
  link.download = named
    ? decodeURIComponent(named)
    : `usage-export-${job.id}.${job.format}`;
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(href);
}

export function useUsageExportSchedule(enabled: boolean) {
  const client = useQueryClient();
  const query = useQuery({
    enabled,
    queryKey: SCHEDULE_KEY,
    queryFn: async () =>
      unwrap<UsageExportSchedule>(await API.get('/api/usage/export-schedule')),
  });
  const save = useMutation({
    mutationFn: async (
      next: Pick<UsageExportSchedule, 'content' | 'enabled' | 'format'>,
    ) =>
      unwrap<UsageExportSchedule>(
        await API.put('/api/usage/export-schedule', next),
      ),
    onSuccess: (data) => client.setQueryData(SCHEDULE_KEY, data),
  });
  return { query, save };
}
