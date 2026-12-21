import { describe, expect, it } from 'vitest';
import { requestInput, shortRequestId } from './LogSearchBox';

const ID = 'req_lazu_01ABCDEFGHJKMNPQRSTVWXYZ01';

describe('requestInput', () => {
  it('takes a whole request ID as pasted', () => {
    expect(requestInput(ID)).toEqual({ id: ID, kind: 'full' });
    expect(requestInput(`  "${ID}" `)).toEqual({ id: ID, kind: 'full' });
    expect(requestInput(`log_${ID}`)).toEqual({ id: ID, kind: 'full' });
    expect(requestInput(`req_lazu_${ID.slice(9).toLowerCase()}`)).toEqual({
      id: ID,
      kind: 'full',
    });
  });

  it('counts an ID still being typed', () => {
    expect(requestInput('req_')).toEqual({ id: 'req_', kind: 'partial' });
    expect(requestInput('req_lazu_01ABC')).toEqual({
      id: 'req_lazu_01ABC',
      kind: 'partial',
    });
  });

  it('leaves another req_ shape to an exact lookup', () => {
    expect(requestInput('req_other-42')).toEqual({
      id: 'req_other-42',
      kind: 'other',
    });
    expect(requestInput(`${ID}9`)).toEqual({ id: `${ID}9`, kind: 'other' });
  });

  it('is not an ID otherwise', () => {
    for (const text of ['kimi', 'u:req_', 'request', 'req lazu']) {
      expect(requestInput(text)).toBeNull();
    }
  });
});

describe('shortRequestId', () => {
  it('keeps both ends', () => {
    expect(shortRequestId(ID)).toBe('req_lazu_01ABCDEF…VWXYZ01');
    expect(shortRequestId('req_short')).toBe('req_short');
  });
});
