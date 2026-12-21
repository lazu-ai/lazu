import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo } from 'react';
import { API } from '../../helpers/api';
import { apiErrorHandler, unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';

/** The fingerprint check of a route, as /api/model_ops/fingerprints* reports
 *  it (internal/controller/model_fingerprint*.go). Three verdicts come from a
 *  run; `uncovered` (the reference bank has no such model) and `pending` (not
 *  run yet) describe a route that has none. */
export type FingerprintState =
  | 'consistent'
  | 'inconclusive'
  | 'inconsistent'
  | 'pending'
  | 'uncovered';

/** The verdicts a finished run can carry. */
type FingerprintVerdict = Exclude<FingerprintState, 'pending' | 'uncovered'>;

export type FingerprintCell = {
  channel_id: number;
  checked_at: string | null;
  /** The reference model that ranked first in the last run, or "". */
  closest: string;
  lane: string;
  model: string;
  /** Why an inconclusive run could not decide. */
  reason: '' | 'close_margin' | 'few_answers' | 'unconfirmed';
  state: FingerprintState;
  /** The two best-ranked reference models of the last run. */
  top_ids: string[];
};

type FingerprintList = {
  bank_built_at: string | null;
  cells: FingerprintCell[];
  configured: boolean;
  error?: string;
};

export type FingerprintRank = {
  claimed: boolean;
  id: string;
  rank: number;
  score: number;
};

export type FingerprintAnswer = {
  duration_ms: number;
  expected: number;
  language: string;
  valid: number;
};

export type FingerprintRun = {
  checked_at: string;
  state: FingerprintVerdict;
};

export type FingerprintDetail = {
  answers: FingerprintAnswer[];
  bank_built_at: string | null;
  channel_id: number;
  channel_name: string;
  checked_at: string | null;
  history: FingerprintRun[];
  lane: string;
  model: string;
  ranking: FingerprintRank[];
  reason: FingerprintCell['reason'];
  reference_id: string;
  returned_model: string;
  state: FingerprintState;
  top_ids: string[];
};

export type FingerprintTarget = {
  channelId: number;
  lane: string;
  model: string;
};

/** One key for a route, the same on both sides of every join. */
export const fingerprintCellKey = (
  channelId: number | string,
  lane: string,
  model: string,
) => `${channelId}\u001f${lane}\u001f${model}`;

const EMPTY_CELLS: FingerprintCell[] = [];

/** Every live text route's fingerprint state in one request. Nothing is drawn
 *  when the deployment has no reference bank (`configured` false). */
export function useModelFingerprintsQuery(enabled = true) {
  const query = useQuery({
    enabled,
    queryKey: queryKeys.console.table('model-fingerprints', {}),
    queryFn: async (): Promise<FingerprintList> => {
      const response = await API.get('/api/model_ops/fingerprints');
      return unwrap<FingerprintList>(response);
    },
    staleTime: 60 * 1000,
  });
  const cells = query.data?.cells ?? EMPTY_CELLS;
  const byRoute = useMemo(() => {
    const map = new Map<string, FingerprintCell>();
    for (const cell of cells) {
      map.set(fingerprintCellKey(cell.channel_id, cell.lane, cell.model), cell);
    }
    return map;
  }, [cells]);
  return {
    bankBuiltAt: query.data?.bank_built_at ?? null,
    byRoute,
    configured: query.data?.configured === true,
    pending: query.isPending,
  };
}

const detailKey = (target: FingerprintTarget | null) =>
  queryKeys.console.detail(
    'model-fingerprint',
    target
      ? fingerprintCellKey(target.channelId, target.lane, target.model)
      : '',
  );

/** One route's last run: ranking, the three answers and its recent record. */
export function useModelFingerprintDetailQuery(
  target: FingerprintTarget | null,
) {
  return useQuery({
    enabled: target !== null,
    queryKey: detailKey(target),
    queryFn: async (): Promise<FingerprintDetail> => {
      const response = await API.get('/api/model_ops/fingerprints/detail', {
        params: {
          channel_id: target?.channelId,
          lane: target?.lane,
          model: target?.model,
        },
      });
      return unwrap<FingerprintDetail>(response);
    },
    staleTime: 30 * 1000,
  });
}

/** Checks one route now. The reply is the new detail, which replaces the
 *  cached one; the list is refetched for the new state. */
export function useRunModelFingerprint() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (target: FingerprintTarget) => {
      const response = await API.post('/api/model_ops/fingerprints/run', {
        channel_id: target.channelId,
        lane: target.lane,
        model: target.model,
      });
      return { detail: unwrap<FingerprintDetail>(response), target };
    },
    onSuccess: ({ detail, target }) => {
      queryClient.setQueryData(detailKey(target), detail);
      void queryClient.invalidateQueries({
        queryKey: queryKeys.console.table('model-fingerprints', {}),
      });
    },
    onError: apiErrorHandler,
  });
}

/** A lane's verdict, as /api/user/models/fingerprints reports it to every
 *  signed-in reader; no channel is named. */
export type LaneFingerprint = {
  checked_at?: string | null;
  /** The reference model that ranked first, or "". */
  closest?: string;
  /** The last eight rounds, oldest first; "none" before the first check. */
  history: (FingerprintState | 'none')[];
  state: FingerprintState;
};

export type LaneFingerprints = {
  bank_built_at?: string;
  /** False when nothing is checked here or the reader may not see it. */
  enabled: boolean;
  every_hours: number;
  models: Record<string, Record<string, LaneFingerprint>>;
  /** Whether /models/fingerprint is open to everyone. */
  public: boolean;
};

export function useLaneFingerprintsQuery(enabled = true) {
  const query = useQuery({
    enabled,
    queryKey: queryKeys.console.table('lane-fingerprints', {}),
    queryFn: async () =>
      unwrap<LaneFingerprints>(
        await API.get('/api/user/models/fingerprints', {
          skipErrorHandler: true,
        }),
      ),
    staleTime: 60 * 1000,
  });
  return query.data?.enabled ? query.data : null;
}
