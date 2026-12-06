import { describe, expect, it } from 'vitest';
import { publicLane } from './lane';
import { resolveLanes } from '../pages/Routes/catalog';
import type { CatalogModel } from '../pages/Routes/catalog';

describe('publicLane', () => {
  it('maps every name of the agent lane to "agent"', () => {
    for (const value of ['agent', 'eco', 'cheap', ' Cheap ']) {
      expect(publicLane(value)).toBe('agent');
    }
  });
  it('maps the direct lane and blanks to "stable"', () => {
    for (const value of ['stable', 'direct', '', undefined, null]) {
      expect(publicLane(value)).toBe('stable');
    }
  });
});

describe('resolveLanes with the catalog wire names', () => {
  it('reads an older API that sends only key "eco"', () => {
    const model = {
      id: 'm',
      lanes: [{ key: 'eco' }],
    } as unknown as CatalogModel;
    expect(resolveLanes(model)[0]?.key).toBe('agent');
  });
  it('prefers the public lane name when the API sends it', () => {
    const model = {
      id: 'm',
      lanes: [
        { key: 'eco', lane: 'agent' },
        { key: 'stable', lane: 'stable' },
      ],
    } as unknown as CatalogModel;
    expect(resolveLanes(model).map((lane) => lane.key)).toEqual([
      'agent',
      'stable',
    ]);
  });
});
