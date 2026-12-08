import { createInstance } from 'i18next';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import zhErrors from '../i18n/locales/errors/zh/shared.json';

vi.mock('../i18n/i18n', () => {
  const instance = createInstance();
  void instance.init({
    initAsync: false,
    lng: 'zh',
    fallbackLng: 'zh',
    ns: ['errors', 'translation'],
    resources: { zh: { errors: zhErrors, translation: {} } },
    interpolation: { escapeValue: false },
  });
  return {
    default: instance,
    errorsNamespaceReady: () => true,
    loadErrorsNamespace: () => Promise.resolve(),
  };
});
vi.mock('sonner', () => ({ toast: { error: vi.fn(() => 'error-toast') } }));

const { toast } = await import('sonner');
const { showError } = await import('./utils');
const { API } = await import('./api');
const { apiErrorHandlerWith } = await import('../lib/api-error');

const failure = (code = 'internal_error') => ({
  response: {
    status: 500,
    data: {
      error: {
        code,
        type: 'api_error',
        lazu: 'LZ-9001',
        request_id: 'req_sync',
      },
    },
  },
});

describe('error reporting across interceptor and caller', () => {
  let now = Date.now();
  beforeEach(() => {
    vi.useFakeTimers();
    now += 10000;
    vi.setSystemTime(now);
    vi.clearAllMocks();
    vi.stubGlobal('window', {
      localStorage: {
        setItem: () => {},
        getItem: () => null,
        removeItem: () => {},
      },
    });
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it('enriches one toast with the caller fallback', async () => {
    const error = failure();
    await API.post(
      '/api/model_info/sync',
      {},
      {
        adapter: async () => {
          throw error;
        },
      },
    ).catch(apiErrorHandlerWith('同步失败，请重试。'));
    showError(error);
    apiErrorHandlerWith('同步失败，请重试。')(error);
    expect(toast.error).toHaveBeenCalledTimes(2);
    expect(toast.error).toHaveBeenLastCalledWith(
      '同步失败，请重试。',
      expect.objectContaining({
        id: 'error-toast',
        description: expect.stringContaining('req_sync'),
      }),
    );
  });

  it('keeps catalog copy when a fallback cannot improve it', () => {
    const error = failure('insufficient_quota');
    showError(error);
    apiErrorHandlerWith('同步失败')(error);
    expect(toast.error).toHaveBeenCalledTimes(1);
    expect(toast.error).toHaveBeenCalledWith(
      expect.stringContaining(zhErrors.insufficient_quota),
      expect.any(Object),
    );
  });

  it('does not resurrect a dismissed toast when enriching an error', () => {
    const error = failure();
    showError(error);
    const options = vi.mocked(toast.error).mock.calls[0][1];
    options?.onDismiss?.({ id: 'error-toast' });
    apiErrorHandlerWith('同步失败')(error);
    expect(toast.error).toHaveBeenCalledTimes(1);
  });

  it('does not report canceled requests', () => {
    showError({ code: 'ERR_CANCELED' });
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('ends an expired session once without a second caller report', () => {
    let user: string | null = '{"id":1}';
    const removeItem = vi.fn(() => {
      user = null;
    });
    vi.stubGlobal('localStorage', { getItem: () => user, removeItem });
    Object.assign(window, { location: { href: '' } });
    const error = {
      config: { url: '/api/user/self' },
      response: { status: 401, data: { error: { code: 'session_expired' } } },
    };
    showError(error);
    apiErrorHandlerWith('读取失败')(error);
    expect(removeItem).toHaveBeenCalledTimes(1);
    expect(window.location.href).toBe('/login?expired=true');
    expect(toast.error).not.toHaveBeenCalled();
  });
});

const lastToastOptions = () => {
  const calls = vi.mocked(toast.error).mock.calls;
  return calls[calls.length - 1]?.[1];
};

describe('report action on failures that carry a support reference', () => {
  let clock = Date.now() + 10 * 60_000;
  beforeEach(() => {
    vi.useFakeTimers();
    // Past the toast throttle of the tests above.
    clock += 10 * 60_000;
    vi.setSystemTime(clock);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  const stubWindow = (user: unknown) => {
    const dispatched: Event[] = [];
    const storage = {
      setItem: () => {},
      getItem: (key: string) =>
        key === 'user' && user ? JSON.stringify(user) : null,
      removeItem: () => {},
    };
    vi.stubGlobal('localStorage', storage);
    vi.stubGlobal('window', {
      localStorage: storage,
      dispatchEvent: (event: Event) => {
        dispatched.push(event);
        return true;
      },
    });
    return dispatched;
  };

  it('offers 报告问题 carrying the error number and request id', () => {
    vi.clearAllMocks();
    const dispatched = stubWindow({ id: 7 });
    showError({
      response: {
        status: 502,
        data: {
          error: {
            code: 'upstream_error',
            type: 'api_error',
            lazu: 'LZ-6001',
            request_id: 'req_report',
          },
        },
      },
    });
    const options = lastToastOptions() as {
      action?: { label: string; onClick: () => void };
    };
    expect(options.action?.label).toBeTruthy();
    options.action?.onClick();
    const detail = (dispatched[0] as CustomEvent).detail;
    expect(detail).toMatchObject({ error: 'LZ-6001', requestId: 'req_report' });
  });

  it('offers no report to a signed-out reader', () => {
    vi.clearAllMocks();
    stubWindow(null);
    showError({
      response: {
        status: 502,
        data: {
          error: {
            code: 'upstream_timeout',
            type: 'api_error',
            lazu: 'LZ-6002',
            request_id: 'req_anon',
          },
        },
      },
    });
    const options = lastToastOptions() as {
      action?: unknown;
    };
    expect(options.action).toBeUndefined();
  });
});
