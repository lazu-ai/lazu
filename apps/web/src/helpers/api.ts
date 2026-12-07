import axios from 'axios';
import { getAPIBaseURL } from './apiUrl';
import { getUserIdFromLocalStorage, showError } from './utils';
import i18n, { loadErrorsNamespace } from '../i18n/i18n';
import type { AxiosInstance, AxiosRequestConfig, AxiosResponse } from 'axios';

type RequestConfig = AxiosRequestConfig & {
  disableDuplicate?: boolean;
  skipErrorHandler?: boolean;
};

// 模块级别的请求缓存Map，确保全局唯一
const inFlightGetRequests = new Map<string, Promise<AxiosResponse<unknown>>>();

// 创建带有用户ID头的axios实例
function createAPIInstance(): AxiosInstance {
  const userId = getUserIdFromLocalStorage();
  const headers: Record<string, string> = {
    'Cache-Control': 'no-store',
  };

  // 只有当用户已登录时才设置用户ID头
  if (userId !== -1) {
    headers['X-Lazu-User'] = String(userId);
  }

  return axios.create({
    baseURL: getAPIBaseURL(),
    headers,
    withCredentials: true,
  });
}

export let API = createAPIInstance();

function patchAPIInstance(instance: AxiosInstance) {
  // The backend writes mail in the language the reader uses here, so every
  // request names the console language rather than the browser default.
  instance.interceptors.request.use((config) => {
    const language = i18n.resolvedLanguage || i18n.language;
    if (language) {
      config.headers.set('Accept-Language', language);
    }
    return config;
  });
  // Installed per instance: updateAPI() builds a new one after sign-in, and
  // an interceptor attached only to the first would silently stop reporting.
  // The failure copy (`errors` namespace) loads on demand; wait for it so
  // the toast here and every caller's errorMessage() read it in the
  // reader's language.
  instance.interceptors.response.use(
    (response) => response,
    async (error: Error & { config?: RequestConfig }) => {
      if (!axios.isCancel(error)) {
        await loadErrorsNamespace();
        if (!error.config?.skipErrorHandler) {
          showError(error);
        }
      }
      return Promise.reject(error);
    },
  );

  const originalGet = instance.get.bind(instance) as AxiosInstance['get'];

  const genKey = (url: string, config: RequestConfig = {}) => {
    const params = config.params ? JSON.stringify(config.params) : '{}';
    return `${url}?${params}`;
  };

  instance.get = ((url: string, config: RequestConfig = {}) => {
    if (config?.disableDuplicate) {
      return originalGet(url, config);
    }

    const key = genKey(url, config);
    if (inFlightGetRequests.has(key)) {
      return inFlightGetRequests.get(key);
    }

    const reqPromise = originalGet(url, config).finally(() => {
      inFlightGetRequests.delete(key);
    });

    inFlightGetRequests.set(key, reqPromise);
    return reqPromise;
  }) as AxiosInstance['get'];
}

patchAPIInstance(API);

export function updateAPI() {
  // 清理旧的缓存，防止内存泄漏
  inFlightGetRequests.clear();

  API = createAPIInstance();

  patchAPIInstance(API);
  // A fresh sign-in: tell the account which language this console speaks.
  writeSyncedLanguage('');
  syncAccountLanguage();
  writeSyncedTimezone('');
  syncAccountTimezone();
}

// Remember the console language on the account so mail follows it. Signed-out
// visitors have no account to update; a failed save only affects mail
// language and is not worth an error toast. One save per language per tab
// session keeps page loads from repeating it.
const LANGUAGE_SYNC_KEY = 'lazu.accountLanguage';

function readSyncedLanguage(): string {
  try {
    return sessionStorage.getItem(LANGUAGE_SYNC_KEY) || '';
  } catch {
    return '';
  }
}

function writeSyncedLanguage(language: string) {
  try {
    if (language) sessionStorage.setItem(LANGUAGE_SYNC_KEY, language);
    else sessionStorage.removeItem(LANGUAGE_SYNC_KEY);
  } catch {
    /* storage blocked: the next load saves again */
  }
}

function syncAccountLanguage(
  language = i18n.resolvedLanguage || i18n.language,
) {
  if (!language || language === readSyncedLanguage()) return;
  if (getUserIdFromLocalStorage() === -1) return;
  writeSyncedLanguage(language);
  API.put('/api/user/self/language', { language }, {
    skipErrorHandler: true,
  } as RequestConfig).catch(() => writeSyncedLanguage(''));
}

i18n.on('languageChanged', (language: string) => syncAccountLanguage(language));

// Give the account the browser's time zone once, so weekly and monthly usage
// mail is cut and sent on the reader's own clock. The server only fills an
// empty value; a zone chosen in settings is never replaced.
const TIMEZONE_SYNC_KEY = 'lazu.accountTimezone';

function writeSyncedTimezone(zone: string) {
  try {
    if (zone) sessionStorage.setItem(TIMEZONE_SYNC_KEY, zone);
    else sessionStorage.removeItem(TIMEZONE_SYNC_KEY);
  } catch {
    /* storage blocked: the next load tries again */
  }
}

function syncAccountTimezone() {
  let zone = '';
  try {
    zone = Intl.DateTimeFormat().resolvedOptions().timeZone || '';
  } catch {
    return;
  }
  if (!zone || getUserIdFromLocalStorage() === -1) return;
  try {
    if (sessionStorage.getItem(TIMEZONE_SYNC_KEY) === zone) return;
  } catch {
    /* storage blocked: sync anyway */
  }
  writeSyncedTimezone(zone);
  API.put('/api/user/self/timezone', { timezone: zone, auto: true }, {
    skipErrorHandler: true,
  } as RequestConfig).catch(() => writeSyncedTimezone(''));
}

syncAccountTimezone();
