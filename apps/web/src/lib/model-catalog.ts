/* The signed-in viewer's model catalog, /api/user/models/catalog: every
 * published model with its list prices, lanes, maker and the maker's own
 * list price. The console reads models from here, not from /api/pricing
 * (kept unchanged for outside integrations) or /api/user/models (retiring). */
import { unwrap } from './api-error';
import { publicLane } from './lane';
import { API } from '../helpers/api';

type CatalogRecord = Record<string, unknown>;

type UserModelCatalog = {
  items: CatalogRecord[];
  vendors: CatalogRecord[];
};

const isRecord = (value: unknown): value is CatalogRecord =>
  value !== null && typeof value === 'object' && !Array.isArray(value);

export async function fetchUserModelCatalog({
  quiet = false,
}: { quiet?: boolean } = {}): Promise<UserModelCatalog> {
  const response = await API.get(
    '/api/user/models/catalog',
    quiet ? { skipErrorHandler: true } : undefined,
  );
  const items = unwrap<unknown>(response);
  const body = isRecord(response?.data) ? response.data : {};
  return {
    items: Array.isArray(items) ? items.filter(isRecord) : [],
    vendors: Array.isArray(body.vendors) ? body.vendors.filter(isRecord) : [],
  };
}

/** A catalog price field, or undefined when the catalog leaves it out. */
export const catalogPrice = (value: unknown): number | undefined =>
  value != null && Number.isFinite(Number(value)) ? Number(value) : undefined;

/** The stored lane slug (direct / cheap) for a catalog lane. Settings the
 *  console writes still use the stored slugs. */
export const catalogLaneSlug = (lane: CatalogRecord): 'cheap' | 'direct' =>
  publicLane(String(lane.lane ?? lane.key ?? '')) === 'agent'
    ? 'cheap'
    : 'direct';
