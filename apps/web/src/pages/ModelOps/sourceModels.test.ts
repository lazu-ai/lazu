import { describe, expect, it } from 'vitest';
import {
  buildSourceModelRows,
  serveUpstreamIds,
  stopServing,
  suggestPublicName,
} from './sourceModels';

const catalog = new Set(['claude-opus-5-5', 'gpt-5.5']);

describe('source models', () => {
  it('sells a prefixed upstream ID under the catalog name', () => {
    expect(suggestPublicName('vendor/claude-opus-5-5', catalog)).toBe(
      'claude-opus-5-5',
    );
    expect(suggestPublicName('vendor/unknown', catalog)).toBe('vendor/unknown');
  });

  it('never puts two upstream IDs on one name', () => {
    const next = serveUpstreamIds(
      [],
      {},
      ['vendor/claude-opus-5-5', 'other/claude-opus-5-5'],
      catalog,
    );
    expect(next.models).toEqual(['claude-opus-5-5', 'other/claude-opus-5-5']);
    expect(next.mapping).toEqual({
      'claude-opus-5-5': 'vendor/claude-opus-5-5',
    });
  });

  it('drops the mapping with the model it served', () => {
    const next = stopServing(
      ['claude-opus-5-5', 'gpt-5.5'],
      { 'claude-opus-5-5': 'vendor/claude-opus-5-5' },
      ['claude-opus-5-5'],
    );
    expect(next).toEqual({ mapping: {}, models: ['gpt-5.5'] });
  });

  it('lists served and toggled-off rows with their mappings', () => {
    const rows = buildSourceModelRows(
      ['claude-opus-5-5'],
      { 'claude-opus-5-5': 'vendor/claude-opus-5-5' },
      ['claude-opus-5-5', 'gpt-5.5'],
    );
    expect(rows).toEqual([
      {
        name: 'claude-opus-5-5',
        served: true,
        upstreamId: 'vendor/claude-opus-5-5',
      },
      {
        name: 'gpt-5.5',
        served: false,
        upstreamId: 'gpt-5.5',
      },
    ]);
  });
});
