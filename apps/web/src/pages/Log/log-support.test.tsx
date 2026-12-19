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
  it('counts only visible output in a measured answer window', () => {
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 4862,
          otherParsed: {
            duration_ms: 100000,
            reasoning_tokens: 506,
            ttft_ms: 1000,
            answer_ttft_ms: 15600,
            answer_span_ms: 80000,
          },
        }),
      ),
    ).toBe(54);
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 4,
          otherParsed: {
            duration_ms: 15000,
            answer_ttft_ms: 2000,
            answer_span_ms: 10000,
          },
        }),
      ),
    ).toBe(0.4);
  });

  it('never substitutes first frame, one burst, missing data, or total duration', () => {
    for (const timing of [
      { frt: 1000 },
      { ttft_ms: 1000 },
      { answer_ttft_ms: 1000 },
      { answer_ttft_ms: 1000, answer_span_ms: 700 },
      { answer_ttft_ms: 3000, answer_span_ms: 9000 },
    ]) {
      expect(
        outputSpeed(
          makeRecord({ otherParsed: { duration_ms: 10000, ...timing } }),
        ),
      ).toBe(0);
    }
    const measured = {
      duration_ms: 9000,
      ttft_ms: 1000,
      answer_ttft_ms: 1200,
      answer_span_ms: 1400,
    };
    for (const row of [
      { is_stream: false },
      { type: 5 },
      { completion_tokens: 0 },
    ]) {
      expect(outputSpeed(makeRecord({ ...row, otherParsed: measured }))).toBe(
        0,
      );
    }
    expect(
      outputSpeed(
        makeRecord({
          is_stream: false,
          prompt_tokens: 14345,
          completion_tokens: 39,
          otherParsed: { duration_ms: 7032 },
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

    expect(html).toContain('首字');
    expect(html).toContain('1.5s');
    expect(html).toContain('完整响应');
    expect(html).not.toContain('tok/s');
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

  it('shows a full response and total duration without a measured answer span', () => {
    const html = renderPanel(
      makeRecord({
        is_stream: false,
        prompt_tokens: 14345,
        completion_tokens: 39,
        otherParsed: { frt: 2, duration_ms: 7032 },
      }),
    );
    expect(html).toContain('完整响应');
    expect(html).toContain('7.0s');
    expect(html).not.toContain('tok/s');
    expect(html).not.toContain('首字');
    expect(html).not.toContain('>生成<');
    const burst = renderPanel(
      makeRecord({ otherParsed: { frt: 18, duration_ms: 1500 } }),
    );
    expect(burst).not.toContain('首字');
    expect(burst).not.toContain('tok/s');
    const steady = renderPanel(
      makeRecord({
        completion_tokens: 413,
        otherParsed: {
          duration_ms: 15000,
          ttft_ms: 8949,
          answer_ttft_ms: 8949,
          answer_span_ms: 3568,
        },
      }),
    );
    expect(steady).toContain('116 tok/s');
    expect(steady).toContain('3.6s');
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
    const customer = renderPanel(row);
    const admin = renderPanel(row, true);
    expect(customer).not.toContain('private-route');
    expect(customer).not.toContain('0.123');
    expect(customer).not.toContain('13ms');
    expect(admin).toContain('private-route');
    expect(admin).toContain('0.123');
    expect(admin).toContain('13ms');
    expect(admin).not.toContain('do-not-show');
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
    expect(renderPanel(record)).not.toContain('完整响应');
    expect(renderPanel(record)).toContain(
      'page.console.log.status.interrupted',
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
