import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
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
const stubT = ((
  key: string,
  options?: { defaultValue?: string; n?: number },
) =>
  key === 'page.console.log.m3.times'
    ? `${options?.n} calls`
    : key.startsWith('page.console.log.fail.')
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
  it('reads the gateway figure: all output, reasoning included, over the output span', () => {
    expect(outputSpeed(makeRecord({ output_tps: 54.4 }))).toBe(54);
    expect(outputSpeed(makeRecord({ output_tps: 0.43 }))).toBe(0.4);
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 4862,
          otherParsed: { duration_ms: 100000, output_span_ms: 80000 },
        }),
      ),
    ).toBe(61);
  });

  it('counts a request the client did not stream when the upstream did', () => {
    expect(outputSpeed(makeRecord({ is_stream: false, output_tps: 72 }))).toBe(
      72,
    );
  });

  it('has nothing to say under two tokens, one burst, a failure or media', () => {
    for (const row of [
      { completion_tokens: 1, otherParsed: { output_span_ms: 500 } },
      { otherParsed: { output_span_ms: 0 } },
      { otherParsed: { duration_ms: 10000, ttft_ms: 1000 } },
      { type: 5, output_tps: 40 },
      {
        output_tps: 40,
        otherParsed: { request_path: '/v1/images/edits' },
      },
    ]) {
      expect(outputSpeed(makeRecord(row as Partial<LogRecord>))).toBe(0);
    }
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
      // Only a cost the gateway worked out itself is marked.
      expect(admin.includes('log.d.estimated')).toBe(source === 'estimate');
      expect(admin).not.toMatch(/lookup|receipt|costBasis/);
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

  it('shows measured TTFT and no fictional zero length generation', () => {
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

    expect(html).toContain('TTFT');
    expect(html).toContain('1.5s');
    expect(html).not.toContain('完整响应');
    expect(html).not.toContain('tok/s');
  });

  it.each([
    ['web_search', 10000, '$10.00'],
    ['file_search', 2500, '$2.50'],
  ] as const)(
    'reads %s count and rate from the receipt',
    (dimension, unit, formatted) => {
      for (const legacy of [false, true]) {
        const html = renderPanel(
          makeRecord({
            amount_microusd: unit * 2,
            line_items: {
              line_items: [
                {
                  dimension,
                  quantity: legacy ? 1 : 2,
                  unit_microusd: legacy ? unit * 2 : unit,
                  amount_microusd: unit * 2,
                },
              ],
            },
            otherParsed: legacy
              ? {
                  [`${dimension}_call_count`]: 2,
                  [`${dimension}_price`]: unit / 1000,
                }
              : {},
          }),
        );
        expect(html).toContain('2 calls');
        expect(html).toContain(`${formatted}page.console.log.m3.perThousand`);
        expect(html).toContain(`$${((unit * 2) / 1e6).toFixed(4)}`);
      }
    },
  );

  it('reads an Agent lane bill from the list price, then its discount', () => {
    const html = renderPanel(
      makeRecord({
        group: 'agent',
        amount_microusd: 1800,
        line_items: {
          line_items: [
            {
              dimension: 'input',
              quantity: 1000,
              unit_microusd: 360000,
              amount_microusd: 360,
            },
            {
              dimension: 'output',
              quantity: 100,
              unit_microusd: 14400000,
              amount_microusd: 1440,
            },
          ],
          subtotal_microusd: 1800,
          total_microusd: 1800,
          discount: { pct: 0, amount_microusd: 0 },
          official: {
            total_microusd: 10000,
            line_items: [
              {
                dimension: 'input',
                unit_microusd: 2000000,
                amount_microusd: 2000,
              },
              {
                dimension: 'output',
                unit_microusd: 80000000,
                amount_microusd: 8000,
              },
            ],
          },
        },
      }),
    );
    expect(html).toContain('$0.01');
    expect(html).toContain('−$0.0082');
    expect(html).toContain('$0.0018');
    expect(html).toContain('page.console.log.m3.discount');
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
    expect(html).not.toContain('→');
    expect(html).not.toContain('TTFT');
    expect(html).not.toContain('输出速度');
    expect(html).not.toContain('—');
  });

  it('shows a full response and total duration without a measured answer span', () => {
    const html = renderPanel(
      makeRecord({
        is_stream: false,
        prompt_tokens: 14345,
        completion_tokens: 39,
        otherParsed: { frt: 2, duration_ms: 7032 },
      }),
    );
    expect(html).toContain('7.0s');
    expect(html).not.toContain('tok/s');
    expect(html).not.toContain('TTFT');
    const burst = renderPanel(
      makeRecord({ otherParsed: { frt: 18, duration_ms: 1500 } }),
    );
    expect(burst).not.toContain('TTFT');
    expect(burst).not.toContain('tok/s');
    // A client that did not stream still gets the upstream stream's figures.
    const aggregated = renderPanel(
      makeRecord({
        is_stream: false,
        completion_tokens: 413,
        ttft_ms: 8949,
        output_tps: 115.8,
        otherParsed: { duration_ms: 15000 },
      }),
    );
    expect(aggregated).toContain('116 tok/s');
    expect(aggregated).toContain('8.9s');
  });

  it('reveals dispatch metadata only on the platform and never renders arbitrary fields', () => {
    const row = makeRecord({
      request_id: 'req-001',
      otherParsed: {
        duration_ms: 7100,
        admin_info: {
          dispatches: [
            {
              sequence: 1,
              channel_id: 71,
              model: 'private-route',
              protocol: 'chat',
              dialect: 'v1',
              cost_state: 'estimated',
              cost_usd: 0.123,
              format: 'sse',
              first_byte_us: 13000,
              first_answer_ms: 4800,
              last_answer_ms: 5800,
              delivery: 'written',
              body_written: true,
              input_tokens: 7,
              output_tokens: 32,
              usage_source: { input: 'provider', output: 'provider' },
              raw: 'do-not-show',
            },
          ],
        },
      },
    });
    // One clean send says nothing the rest of the detail does not.
    expect(renderPanel(row, true)).not.toContain('logv2-sends');
    const sends = row.otherParsed.admin_info?.dispatches as Record<
      string,
      unknown
    >[];
    sends[0].sequence = 2;
    sends.unshift({
      sequence: 1,
      channel_id: 70,
      model: 'private-route',
      http_status: 502,
      error_code: 'upstream_timeout',
      cost_state: 'none',
      body_written: true,
      complete_ms: 12000,
    });
    const customer = renderPanel(row);
    const admin = renderPanel(row, true);
    expect(customer).not.toContain('logv2-sends');
    expect(customer).not.toContain('upstream_timeout');
    expect(admin).toContain('logv2-sends');
    // The note uses the log's short failure words, not the bare code.
    expect(admin).toContain('Model timed out');
    expect(admin).toContain('12.0s');
    expect(admin).toContain('0.01s');
    expect(admin).not.toContain('do-not-show');
    expect(admin).not.toContain('0.123');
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
    const record = makeRecord({
      type: 5,
      model_name: '',
      otherParsed: { status_code: 400, error_code: 'model_name_required' },
    });
    // The status cell carries the code and, as its title, the reason.
    const html = cell('type', record);
    expect(html).toContain('Model required');
    expect(html).toContain('logv2-code__n--bad');
    expect(html).toContain('>400<');
  });

  it('keeps operator diagnostics out of customer advice', () => {
    const row = makeRecord({
      type: 5,
      content: 'Operator diagnostic',
      otherParsed: {
        any_provider_attempted: true,
        status_code: 502,
        error_code: 'upstream_invalid_response',
      },
    });
    expect(renderPanel(row)).not.toContain('Operator diagnostic');
    expect(renderPanel(row, true)).toContain('Operator diagnostic');
  });
  it('distinguishes the response from the gateway failure without inferring payment', ({
    onTestFinished,
  }) => {
    vi.stubGlobal('localStorage', { getItem: () => null });
    onTestFinished(() => {
      vi.unstubAllGlobals();
    });
    const html = renderPanel(
      makeRecord({
        type: 5,
        otherParsed: {
          client_status: 503,
          gateway_status: 502,
          client_action: 'check_result',
          delivery_status: 'failed',
        },
      }),
    );
    for (const fact of ['503', '502', 'result.check_result', 'result.failed'])
      expect(html).toContain(fact);
    expect(html).not.toContain('result.charged');
    expect(
      renderPanel(
        makeRecord({
          type: 2,
          amount_microusd: 42,
          otherParsed: { delivery_status: 'interrupted' },
        }),
      ),
    ).toContain('result.charged');
  });
  it('keeps the charge visible on interrupted 200 streams', () => {
    const record = makeRecord({
      type: 2,
      amount_microusd: 10000,
      otherParsed: {
        status_code: 200,
        duration_ms: 66,
        delivery_status: 'interrupted',
      },
    });
    for (const html of [
      cell('type', record),
      renderToStaticMarkup(<PhoneLogCard ctx={ctx} record={record} />),
    ]) {
      expect(html).toContain('page.console.log.status.interrupted');
      expect(html).not.toContain('page.console.log.status.ok');
    }
    expect(cell('cost', record)).toContain('0.01');
    expect(renderPanel(record)).toContain(
      'page.console.log.d.result.interrupted',
    );
    record.otherParsed.admin_info = { use_channel: ['1', '2'] };
    expect(renderPanel(record, true)).not.toContain(
      'page.console.log.status.ok',
    );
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
