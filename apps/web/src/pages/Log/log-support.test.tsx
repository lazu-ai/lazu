import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import {
  LogDetailPanel,
  PhoneLogCard,
  outputSpeed,
  renderLogCell,
  type LogRecord,
} from './log-support';
import en from '../../i18n/locales/en.json';
import type { TFunction } from 'i18next';

const labels: Record<string, string> = en.translation;
const stubT = ((key: string, options?: { defaultValue?: string }) =>
  key.startsWith('page.console.log.fail.')
    ? labels[key]
    : (options?.defaultValue ?? key)) as unknown as TFunction;

const makeRecord = (overrides: Partial<LogRecord> = {}): LogRecord => ({
  type: 2,
  is_stream: true,
  prompt_tokens: 107260,
  completion_tokens: 281,
  amount_microusd: 22200,
  model_name: 'gpt-6.1-sol',
  isRefund: false,
  refundCostDisplay: '',
  refundTaskId: '',
  taskIdentifier: '',
  timestamp2string: '2026-12-11 09:37:48',
  otherParsed: {
    duration_ms: 9572,
    ttft_ms: 8887,
    status_code: 200,
  },
  ...overrides,
});

describe('outputSpeed', () => {
  it('counts visible tokens after the first token when that window is a second or more', () => {
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 413,
          otherParsed: { duration_ms: 12517, ttft_ms: 8949 },
        }),
      ),
    ).toBe(116);
    // Only answer time belongs in the visible-token denominator.
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 4862,
          otherParsed: {
            duration_ms: 100000,
            reasoning_tokens: 506,
            ttft_ms: 1000,
            answer_ttft_ms: 15600,
          },
        }),
      ),
    ).toBe(52);
  });

  it('uses total time for reasoning records without an answer timestamp', () => {
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 4862,
          otherParsed: {
            duration_ms: 100000,
            reasoning_tokens: 506,
            ttft_ms: 1000,
          },
        }),
      ),
    ).toBe(49);
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 506,
          otherParsed: {
            duration_ms: 10000,
            reasoning_tokens: 506,
            ttft_ms: 1000,
            answer_ttft_ms: 9000,
          },
        }),
      ),
    ).toBe(51);
  });

  it('falls back to the whole duration when the window after the first token is under a second', () => {
    // 281 tokens landing 0.7 s after the first one is a burst, not a speed.
    expect(outputSpeed(makeRecord())).toBe(29);
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 354,
          otherParsed: {
            duration_ms: 11500,
            reasoning_tokens: 187,
            ttft_ms: 11200,
          },
        }),
      ),
    ).toBe(31);
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 5,
          otherParsed: { duration_ms: 1495, ttft_ms: 1495 },
        }),
      ),
    ).toBe(3);
  });

  it('preserves sub-1 tok/s speeds with one decimal instead of rounding to 0', () => {
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 4,
          otherParsed: { duration_ms: 12000, ttft_ms: 2000 },
        }),
      ),
    ).toBe(0.4);
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 1,
          otherParsed: { duration_ms: 61000, ttft_ms: 1000 },
        }),
      ),
    ).toBe(0.1);
  });

  it('returns 0 without a second of measured time, output, or a consume log', () => {
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 5,
          otherParsed: { duration_ms: 800, ttft_ms: 700 },
        }),
      ),
    ).toBe(0);
    expect(outputSpeed(makeRecord({ type: 5 }))).toBe(0);
    expect(outputSpeed(makeRecord({ completion_tokens: 0 }))).toBe(0);
  });

  it('counts a non-streamed answer over its whole duration, from one second up', () => {
    expect(outputSpeed(makeRecord({ is_stream: false }))).toBe(29);
    expect(
      outputSpeed(
        makeRecord({
          is_stream: false,
          completion_tokens: 20,
          otherParsed: { duration_ms: 82 },
        }),
      ),
    ).toBe(0);
  });

  it('gives no speed to a media request', () => {
    expect(
      outputSpeed(
        makeRecord({
          otherParsed: {
            duration_ms: 19300,
            ttft_ms: 1000,
            request_path: '/v1/images/edits',
          },
        }),
      ),
    ).toBe(0);
  });
});

describe('LogDetailPanel', () => {
  it('keeps receipt, lookup and estimate details exclusive to platform logs', () => {
    for (const source of ['response', 'generation', 'estimate']) {
      const record = makeRecord({
        channel_name: 'Channel A',
        usage_fact: JSON.stringify({
          provider_receipt: {
            provider: 'Compute B',
            source,
            funding_fee_bps: 550,
          },
          provider_cost_usd: 0.0111,
          gross_margin_usd: 0.0111,
        }),
      });
      const admin = renderPanel(record, true);
      expect(admin).toContain('Compute B');
      expect(admin).toContain('50.0%');
      expect(admin).toContain(
        source === 'estimate'
          ? 'estimatedCost'
          : source === 'generation'
            ? 'lookup'
            : 'receipt',
      );
      expect(admin.includes('feeIncluded')).toBe(source !== 'estimate');
      expect(renderPanel(record)).not.toContain('Compute B');
    }
    expect(renderPanel(makeRecord({ usage_fact: '{' }), true)).not.toContain(
      'grossMargin',
    );
  });

  const renderPanel = (record: LogRecord, isAdminUser = false) =>
    renderToStaticMarkup(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <LogDetailPanel
            copyText={() => {}}
            hideSession
            isAdminUser={isAdminUser}
            record={record}
            t={stubT}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    );

  it('shows TTFT and clamped upstream timing bars for single-chunk streams where ttft_ms equals duration_ms', () => {
    const html = renderPanel(
      makeRecord({
        prompt_tokens: 25,
        completion_tokens: 5,
        otherParsed: {
          duration_ms: 1495,
          ttft_ms: 1495,
          status_code: 200,
        },
      }),
    );

    expect(html).toContain('首字');
    expect(html).toContain('1.5s');
    expect(html).toContain('0ms');
    expect(html).toContain('left:99.0%;width:1.0%');
  });

  it('renders completion-only token counts', () => {
    const tokensHtml = renderPanel(
      makeRecord({
        prompt_tokens: 0,
        completion_tokens: 12,
      }),
    );
    expect(tokensHtml).toContain('0 → 12');
  });

  it('shows an embedding as input tokens only, without empty cards', () => {
    const html = renderPanel(
      makeRecord({
        is_stream: false,
        prompt_tokens: 212,
        completion_tokens: 0,
        token_name: 'k1',
        otherParsed: { duration_ms: 900, request_path: '/v1/embeddings' },
      }),
    );
    expect(html).toContain('>212<');
    expect(html).not.toContain('→');
    expect(html).not.toContain('首字');
    expect(html).not.toContain('输出速度');
    expect(html).not.toContain('—');
  });

  it('labels a non-streamed speed as over the total time', () => {
    const html = renderPanel(makeRecord({ is_stream: false }));
    expect(html).toContain('29 tok/s');
    expect(html).toContain('按总用时');
    expect(html).not.toContain('首字');
  });

  it('labels a streamed speed taken over the total time, and not one taken after the first token', () => {
    const burst = renderPanel(makeRecord());
    expect(burst).toContain('29 tok/s');
    expect(burst).toContain('按总用时');
    const steady = renderPanel(
      makeRecord({
        completion_tokens: 413,
        otherParsed: { duration_ms: 12517, ttft_ms: 8949 },
      }),
    );
    expect(steady).toContain('116 tok/s');
    expect(steady).not.toContain('按总用时');
  });

  const ctx = {
    copyText: () => {},
    isAdminUser: true,
    onOpen: () => {},
    showUserInfo: () => {},
    t: stubT,
  };
  const cell = (column: string, record: LogRecord) =>
    renderToStaticMarkup(<>{renderLogCell(column, record, ctx)}</>);

  it.each([
    ['client_canceled', 499],
    ['downstream_write_failed', 502],
  ] as const)(
    'shows %s as a neutral disconnect across the row, detail and phone',
    (code, status) => {
      const record = makeRecord({
        type: 5,
        reason: code,
        channel_name: 'Primary',
        amount_microusd: 0,
        otherParsed: {
          status_code: status,
          error_code: code,
          any_provider_attempted: true,
        },
      });
      const detail = renderPanel(record);
      for (const html of [
        cell('model', record),
        cell('type', record),
        cell('reason', record),
        renderToStaticMarkup(<PhoneLogCard ctx={ctx} record={record} />),
        detail,
      ]) {
        expect(html).toContain('Client disconnected');
        expect(html).not.toMatch(/--bad|data-tone="bad"|未发出|pj-rsn/);
      }
      expect(detail).toContain(`data-tone="muted">${status}`);
      expect(cell('channel', record)).toContain('Primary');
    },
  );

  it('shows a validation failure even when the request had no model', () => {
    const html = cell(
      'model',
      makeRecord({
        type: 5,
        model_name: '',
        otherParsed: { status_code: 400, error_code: 'model_name_required' },
      }),
    );
    expect(html).toContain('400 Model required');
    expect(html).toContain('logv2-modelcell__note--bad');
  });

  it('distinguishes missing dispatch evidence from a confirmed pre-dispatch cancel', () => {
    const record = makeRecord({
      type: 5,
      channel_name: 'Primary',
      otherParsed: { error_code: 'client_canceled', status_code: 499 },
    });
    expect(renderPanel(record)).not.toContain('未发出');
    expect(cell('channel', record)).toContain('Primary');
    record.otherParsed.any_provider_attempted = false;
    expect(renderPanel(record)).toContain('，请求未发出');
    expect(cell('channel', record)).toContain('未发出');
  });

  it('keeps earlier failed attempts red when the client disconnects on retry', () => {
    const html = renderPanel(
      makeRecord({
        type: 5,
        otherParsed: {
          error_code: 'client_canceled',
          status_code: 499,
          admin_info: { use_channel: ['1', '2'] },
        },
      }),
      true,
    );
    expect(html).toContain('data-tone="bad">page.console.log.status.failed');
    expect(html).toContain('<span>Client disconnected</span>');
  });

  it('leads a failure with its code and reason and offers the Key budget', () => {
    const html = renderPanel(
      makeRecord({
        type: 5,
        prompt_tokens: 0,
        completion_tokens: 0,
        amount_microusd: 0,
        otherParsed: {
          duration_ms: 4,
          status_code: 429,
          error_code: 'key_budget_exceeded',
          usage_unavailable: true,
          request_path: '/v1/chat/completions',
        },
      }),
    );
    expect(html).toContain('429');
    expect(html).toContain('data-tone="bad">429');
    expect(html).toContain('，请求未发出');
    expect(html).toContain('4ms');
    expect(html).toContain('href="/console/token"');
  });
});
