import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { LogDetailPanel, outputSpeed, type LogRecord } from './log-support';
import type { TFunction } from 'i18next';

const stubT = ((key: string, options?: { defaultValue?: string }) =>
  options?.defaultValue ?? key) as unknown as TFunction;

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
  it('computes tok/s for sub-second generation the same way as >= 1s', () => {
    expect(outputSpeed(makeRecord())).toBe(410);
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 69,
          otherParsed: { duration_ms: 3672, ttft_ms: 3171 },
        }),
      ),
    ).toBe(138);
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 413,
          otherParsed: { duration_ms: 12517, ttft_ms: 8949 },
        }),
      ),
    ).toBe(116);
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

  it('returns 0 when generation time is not positive or not a consume log', () => {
    expect(
      outputSpeed(
        makeRecord({
          completion_tokens: 5,
          otherParsed: { duration_ms: 1495, ttft_ms: 1495 },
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
  const renderPanel = (record: LogRecord) =>
    renderToStaticMarkup(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <LogDetailPanel
            copyText={() => {}}
            hideSession
            isAdminUser={false}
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

  it('renders sub-second output speed and completion-only token counts', () => {
    const speedHtml = renderPanel(makeRecord());
    expect(speedHtml).toContain('410 tok/s');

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
    expect(html).toContain('，请求未发出');
    expect(html).toContain('4ms');
    expect(html).toContain('href="/console/token"');
  });
});
