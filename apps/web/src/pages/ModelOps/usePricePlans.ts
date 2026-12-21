/* 专属折扣 reads and writes. All of /api/price-plans is root-only, so every
 * query here takes an `enabled` flag and callers pass isRoot(). */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { API } from '../../helpers/api';
import { apiErrorHandler, unwrap } from '../../lib/api-error';
import { canonicalLane } from '../../lib/lane';
import { queryKeys } from '../../lib/query-keys';
import type {
  LanePrice,
  PriceBookRow,
  PriceLane,
  PricePlan,
  PricePlanMember,
  payloadFromDraft,
} from './pricePlans';

const LIST_KEY = queryKeys.console.table('price-plans', {});
const detailKey = (id: number) => queryKeys.console.detail('price-plan', id);

const isRecord = (value: unknown): value is Record<string, unknown> =>
  Boolean(value) && typeof value === 'object' && !Array.isArray(value);

const toPlan = (raw: unknown): PricePlan => {
  const record = isRecord(raw) ? raw : {};
  const rules = Array.isArray(record.rules) ? record.rules : [];
  const lanes = canonicalLane(String(record.lanes || 'stable'));
  return {
    active: record.active !== false,
    default_pct:
      record.default_pct == null ? null : Number(record.default_pct) || null,
    ends_at: typeof record.ends_at === 'string' ? record.ends_at : null,
    id: Number(record.id) || 0,
    lanes: lanes === 'all' || lanes === 'agent' ? lanes : 'stable',
    member_count: Number(record.member_count) || 0,
    name: String(record.name || ''),
    note: String(record.note || ''),
    rules: rules.filter(isRecord).map((rule) => ({
      id: Number(rule.id) || undefined,
      kind: rule.kind === 'model' ? 'model' : 'vendor',
      model_name: String(rule.model_name || ''),
      pct: Number(rule.pct) || 0,
      vendor_id: String(rule.vendor_id || ''),
      vendor_name: String(rule.vendor_name || ''),
    })),
    starts_at: typeof record.starts_at === 'string' ? record.starts_at : null,
  };
};

export function usePricePlansQuery(enabled: boolean) {
  return useQuery({
    enabled,
    queryKey: LIST_KEY,
    queryFn: async (): Promise<PricePlan[]> => {
      const data = unwrap<unknown>(await API.get('/api/price-plans'));
      if (!Array.isArray(data)) throw new Error('Invalid price plan list');
      return data.map(toPlan);
    },
  });
}

export function usePricePlanQuery(id: number | null) {
  return useQuery({
    enabled: id != null && id > 0,
    queryKey: detailKey(id ?? 0),
    queryFn: async (): Promise<{
      members: PricePlanMember[];
      plan: PricePlan;
    }> => {
      const data = unwrap<unknown>(await API.get(`/api/price-plans/${id}`));
      if (!isRecord(data)) throw new Error('Invalid price plan');
      const members = Array.isArray(data.members) ? data.members : [];
      return {
        members: members.filter(isRecord).map((member) => ({
          display_name: String(member.display_name || ''),
          email: String(member.email || ''),
          id: Number(member.id) || 0,
          public_id: String(member.public_id || ''),
          username: String(member.username || ''),
        })),
        plan: toPlan(data.plan),
      };
    },
  });
}

export type StandardModel = {
  mode: 'fixed' | 'follow' | 'own';
  model_name: string;
  official_input_per_mtok: number | null;
  peak_calendar: boolean;
  peak_hours_utc: string | null;
  peak_multiplier: number | null;
  /** Share of the official price; for a fixed price, what it works out to. */
  ratio_pct: number | null;
  vendor_id: string | null;
  vendor_name: string | null;
  input_per_mtok: number | null;
  request_usd: number | null;
  second_usd: number | null;
};

export type StandardPrices = {
  revision: string;
  lane: PriceLane;
  models: StandardModel[];
  ratio_pct: number;
};

export type StandardPayload = {
  revision: string;
  exceptions: { model_name: string; ratio_pct: number }[];
  peaks: { hours_utc: string; model_name: string; multiplier: number }[];
  ratio_pct: number;
};

type PlanCost = {
  channel_id: number;
  input_per_mtok: number | null;
  lane: string;
  model_name: string;
  request_usd: number | null;
  second_usd: number | null;
};

const standardKey = (lane: PriceLane) =>
  queryKeys.console.detail('standard-prices', lane);
const BOOK_KEY = queryKeys.console.table('price-book', {});

const fetchStandard = async (lane: PriceLane) =>
  unwrap<StandardPrices>(await API.get(`/api/price-plans/standard/${lane}`));

export function useStandardPricesQuery(lane: PriceLane, enabled: boolean) {
  return useQuery({
    enabled,
    queryKey: standardKey(lane),
    queryFn: () => fetchStandard(lane),
  });
}

/** A model's price on a lane in its own unit, and the cost in the same one. */
const lanePrice = (
  model: StandardModel,
  cost: PlanCost | undefined,
): LanePrice | null => {
  if (model.input_per_mtok != null)
    return {
      cost: cost?.input_per_mtok ?? null,
      perToken: true,
      standard: model.input_per_mtok,
    };
  if (model.request_usd != null)
    return {
      cost: cost?.request_usd ?? null,
      perToken: false,
      standard: model.request_usd,
    };
  if (model.second_usd != null)
    return {
      cost: cost?.second_usd ?? null,
      perToken: false,
      standard: model.second_usd,
    };
  return null;
};

/** Every model's standard price on both lanes beside the main channel's
 *  cost: the preview, 最低毛利 and the pickers of the 折扣 pages. */
export function usePriceBookQuery(enabled: boolean) {
  const queryClient = useQueryClient();
  // The two lanes come from the same cache the standard-price pages read,
  // so a page that shows both asks the server once.
  const standard = (lane: PriceLane) =>
    queryClient.ensureQueryData({
      queryKey: standardKey(lane),
      queryFn: () => fetchStandard(lane),
    });
  return useQuery({
    enabled,
    queryKey: BOOK_KEY,
    staleTime: 30 * 1000,
    queryFn: async (): Promise<PriceBookRow[]> => {
      const [stable, agent, costs] = await Promise.all([
        standard('stable'),
        standard('agent'),
        API.get('/api/price-plans/costs').then((response) =>
          unwrap<PlanCost[]>(response),
        ),
      ]);
      const costOf = new Map(
        costs.map((cost) => [`${cost.model_name}|${cost.lane}`, cost]),
      );
      const rows = new Map<string, PriceBookRow>();
      (
        [
          ['stable', stable],
          ['agent', agent],
        ] as const
      ).forEach(([lane, prices]) =>
        prices.models.forEach((model) => {
          const row = rows.get(model.model_name) ?? {
            lanes: {},
            model_name: model.model_name,
            official: model.official_input_per_mtok,
            vendor_id: model.vendor_id ?? undefined,
            vendor_name: model.vendor_name ?? undefined,
          };
          const price = lanePrice(
            model,
            costOf.get(`${model.model_name}|${lane}`),
          );
          if (price) row.lanes[lane] = price;
          rows.set(model.model_name, row);
        }),
      );
      return [...rows.values()];
    },
  });
}

export function useSaveStandardPrices(lane: PriceLane) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (payload: StandardPayload) =>
      unwrap<StandardPrices>(
        await API.put(`/api/price-plans/standard/${lane}`, payload),
      ),
    onSuccess: (data) => {
      queryClient.setQueryData(standardKey(lane), data);
      void queryClient.invalidateQueries({ queryKey: BOOK_KEY });
      // The lane's default share is the lane's own setting too.
      void queryClient.invalidateQueries({
        queryKey: queryKeys.console.table('model-ops-lanes', {}),
      });
    },
    onError: apiErrorHandler,
  });
}

type PlanPayload = ReturnType<typeof payloadFromDraft>;

export function usePricePlanMutations() {
  const queryClient = useQueryClient();
  const refresh = (id?: number) => {
    void queryClient.invalidateQueries({ queryKey: LIST_KEY });
    if (id) void queryClient.invalidateQueries({ queryKey: detailKey(id) });
    // Account rows and the drawer show the plan by name.
    void queryClient.invalidateQueries({ queryKey: ['organizations'] });
    void queryClient.invalidateQueries({
      queryKey: ['organizations-summary'],
    });
  };

  const save = useMutation({
    mutationFn: async ({
      id,
      payload,
    }: {
      id: number | null;
      payload: PlanPayload;
    }) => {
      const response = id
        ? await API.put(`/api/price-plans/${id}`, payload)
        : await API.post('/api/price-plans', payload);
      return toPlan(unwrap<unknown>(response));
    },
    onSuccess: (plan) => refresh(plan.id),
    onError: apiErrorHandler,
  });

  const addMember = useMutation({
    mutationFn: async ({ id, user }: { id: number; user: string }) => {
      unwrap(await API.post(`/api/price-plans/${id}/members`, { user }));
      return id;
    },
    onSuccess: (id) => refresh(id),
    onError: apiErrorHandler,
  });

  /* Deleting a plan and taking a member off one go out behind an undo
     countdown (the pages send those themselves), then refresh here. */
  return { addMember, refresh, save };
}
