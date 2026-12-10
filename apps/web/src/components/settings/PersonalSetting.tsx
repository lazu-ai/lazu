import { zodResolver } from '@hookform/resolvers/zod';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Bell,
  Calendar,
  ChevronRight,
  Clock,
  Link2,
  Lock,
  Mail,
  Sparkles,
  Trash2,
  User,
} from 'lucide-react';
import React, {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useState,
} from 'react';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import { z } from 'zod';
import TelegramLinkField, { useTelegramLinkStatus } from './TelegramLinkField';
import { useSession } from '../../context/User';
import { API } from '../../helpers/api';
import { setUserData } from '../../helpers/data';
import { getMicroUSDPerUSD } from '../../helpers/render';
import { useDelayedReveal } from '../../hooks/common/useDelayedReveal';
import { useSelfQuery } from '../../hooks/common/useSelfQuery';
import {
  apiErrorHandler,
  errorMessage,
  isRefusal,
  unwrap,
} from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';
import useAuthStatus from '../auth/useAuthStatus';
import { Button } from '../ui/button';
import ConsolePage from '../ui/console-page';
import { Field, Label } from '../ui/field';
import { InlineNotice } from '../ui/inline-notice';
import { Input } from '../ui/input';
import { Modal } from '../ui/modal';
import { PendingBlock, PendingValue } from '../ui/pending';
import { GateModal } from '../ui/project-primitives';
import { Select, SelectItem } from '../ui/select';
import { SettingsCard, SettingsRow } from '../ui/settings-card';
import { Switch } from '../ui/switch';
import './personal.css';
import '../../styles/settings-surface.css';
import { notify } from '../ui/toast';
import type { ChangeEvent } from 'react';

const ns = 'page.console.personal';
const IDENTITY_QUERY_KEY = [...queryKeys.user, 'self', 'identities'] as const;
// Shown only until the first verdict arrives; the server publishes the real
// number in every response.
const DEFAULT_USERNAME_COOLDOWN_DAYS = 30;
const USERNAME_CHECK_QUERY_KEY = [
  ...queryKeys.user,
  'self',
  'username-check',
] as const;

const notificationSchema = z.object({
  warningType: z.string(),
  warningThreshold: z.coerce.number().min(0),
  webhookUrl: z.string().optional(),
  webhookSecret: z.string().optional(),
  notificationEmail: z.string().optional(),
  barkUrl: z.string().optional(),
  gotifyUrl: z.string().optional(),
  gotifyToken: z.string().optional(),
  gotifyPriority: z.coerce.number().min(0).max(10),
});

const emailSchema = z.object({
  email: z.string().email(),
  code: z.string().min(1),
  currentCode: z.string().optional(),
});

const passwordByteCount = (value: string) =>
  new TextEncoder().encode(value).byteLength;

const passwordSchema = z
  .object({
    // Optional here because a social-only account has no password its owner
    // could type; the backend still demands it once one exists.
    originalPassword: z.string(),
    newPassword: z
      .string()
      .min(8, 'page.public.auth.errors.passwordMinLength')
      .max(64, 'page.public.auth.errors.passwordMaxLength')
      .refine((value) => passwordByteCount(value) <= 72, {
        message: 'page.public.auth.errors.passwordByteLimit',
      }),
    confirmPassword: z.string().min(1),
  })
  .refine((values) => values.newPassword === values.confirmPassword, {
    message: `${ns}.validation.passwordMatch`,
    path: ['confirmPassword'],
  });

const DEFAULT_QUOTA_WARNING_THRESHOLD_USD = 0.5;

type NotificationFormInput = z.input<typeof notificationSchema>;
type NotificationFormData = z.output<typeof notificationSchema>;
type PricePlanRule = {
  kind: 'vendor' | 'model';
  model_name?: string;
  pct: number;
  vendor_name?: string;
};

/** The customer's own 专属折扣, as /api/user/self reports it. */
type PricePlanView = {
  default_pct?: number | null;
  ends_at?: string | null;
  lanes: 'all' | 'agent' | 'stable';
  live: boolean;
  name: string;
  rules: PricePlanRule[];
};

const zheOf = (pct: number) => Math.round((100 - pct) * 10) / 100;

type UserRecord = Record<string, unknown> & {
  email?: string;
  price_plan?: PricePlanView | null;
  id?: number | string;
  role?: number | string;
  setting?: string;
  username?: string;
};

const defaultNotificationSettings: NotificationFormData = {
  warningType: 'email',
  // Form operates in USD; converted to/from microUSD at the API boundary.
  warningThreshold: DEFAULT_QUOTA_WARNING_THRESHOLD_USD,
  webhookUrl: '',
  webhookSecret: '',
  notificationEmail: '',
  barkUrl: '',
  gotifyUrl: '',
  gotifyToken: '',
  gotifyPriority: 5,
};

const settingsFromUser = (
  user: UserRecord | null | undefined,
): NotificationFormData => {
  if (!user?.setting) return defaultNotificationSettings;
  try {
    const settings = JSON.parse(user.setting);
    return {
      warningType: settings.notify_type || 'email',
      warningThreshold:
        settings.quota_warning_threshold != null
          ? settings.quota_warning_threshold / getMicroUSDPerUSD()
          : DEFAULT_QUOTA_WARNING_THRESHOLD_USD,
      webhookUrl: settings.webhook_url || '',
      webhookSecret: settings.webhook_secret || '',
      notificationEmail: settings.notification_email || '',
      barkUrl: settings.bark_url || '',
      gotifyUrl: settings.gotify_url || '',
      gotifyToken: settings.gotify_token || '',
      gotifyPriority:
        settings.gotify_priority !== undefined ? settings.gotify_priority : 5,
    };
  } catch {
    return defaultNotificationSettings;
  }
};

const toNotificationPayload = (values: NotificationFormData) => ({
  notify_type: String(values.warningType || ''),
  quota_warning_threshold: Math.round(
    Number(values.warningThreshold) * getMicroUSDPerUSD(),
  ),
  webhook_url: String(values.webhookUrl || ''),
  webhook_secret: String(values.webhookSecret || ''),
  notification_email: String(values.notificationEmail || ''),
  bark_url: String(values.barkUrl || ''),
  gotify_url: String(values.gotifyUrl || ''),
  gotify_token: String(values.gotifyToken || ''),
  gotify_priority:
    Number.parseInt(String(values.gotifyPriority || ''), 10) || 5,
});

const resolveTimeZone = () => {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || '';
  } catch {
    return '';
  }
};

type MailPrefs = {
  lowBalance: boolean;
  weeklyDigest: boolean;
  productUpdates: boolean;
  timezone: string;
};

// Usage digests and product updates default to on: the stored flags record
// only what the reader turned off.
const mailPrefsFromUser = (user: UserRecord | null | undefined): MailPrefs => {
  const prefs: MailPrefs = {
    lowBalance: true,
    weeklyDigest: true,
    productUpdates: true,
    timezone: '',
  };
  if (!user?.setting) return prefs;
  try {
    const settings = JSON.parse(user.setting) as Record<string, unknown>;
    prefs.lowBalance = settings.low_balance_off !== true;
    prefs.weeklyDigest = settings.weekly_digest_off !== true;
    prefs.productUpdates = settings.product_updates_off !== true;
    prefs.timezone =
      typeof settings.timezone === 'string' ? settings.timezone : '';
  } catch {
    return prefs;
  }
  return prefs;
};

const listTimeZones = (fallback: string): string[] => {
  const intl = Intl as unknown as {
    supportedValuesOf?: (key: string) => string[];
  };
  try {
    const zones = intl.supportedValuesOf?.('timeZone') ?? [];
    if (zones.length > 0) {
      return fallback && !zones.includes(fallback)
        ? [fallback, ...zones]
        : zones;
    }
  } catch {
    // Older engines: offer the current zone only.
  }
  return fallback ? [fallback] : [];
};

type DigestKind = 'weekly' | 'monthly';

const PersonalEditorContext = createContext({ close: () => {}, busy: false });

const SetRow = ({
  actionLabel,
  actions,
  danger,
  disabled,
  editor,
  hint,
  icon,
  id,
  inlineHint,
  label,
  monoValue,
  onClick,
  open,
  title,
  value,
}: {
  actionLabel?: string;
  actions?: React.ReactNode;
  danger?: boolean;
  disabled?: boolean;
  editor?: React.ReactNode;
  hint?: React.ReactNode;
  icon?: React.ReactNode;
  id?: string;
  inlineHint?: boolean;
  label: React.ReactNode;
  monoValue?: boolean;
  onClick?: () => void;
  open?: boolean;
  /** The dialog's title when it names the action, not only the row. */
  title?: React.ReactNode;
  value?: React.ReactNode;
}) => {
  const { close, busy } = useContext(PersonalEditorContext);
  return (
    <SettingsRow
      actionLabel={actionLabel}
      actions={actions}
      danger={danger}
      disabled={disabled}
      hint={hint}
      icon={icon}
      id={id}
      inlineHint={inlineHint}
      label={label}
      monoValue={monoValue}
      onClick={onClick}
      open={open}
      value={value}
    >
      {editor ? (
        <Modal
          className='personal-setting-editor'
          open={Boolean(open)}
          onOpenChange={(next) => {
            if (!next) close();
          }}
          title={title ?? label}
          busy={busy}
          body={editor}
        />
      ) : null}
    </SettingsRow>
  );
};

const SetEditor = ({ children }: { children: React.ReactNode }) => (
  <div className='set-ed'>{children}</div>
);

const RowAction = ({
  children,
  disabled,
  loading,
  onClick,
}: {
  children: React.ReactNode;
  disabled?: boolean;
  loading?: boolean;
  onClick: () => void;
}) => (
  <Button
    disabled={disabled}
    loading={loading}
    onClick={onClick}
    size='sm'
    type='button'
    variant='secondary'
  >
    {children}
  </Button>
);

type ExpandedRow =
  | 'delete'
  | 'email'
  | 'identities'
  | 'notification'
  | 'password'
  | 'plan'
  | 'timezone'
  | 'username'
  | null;

// The server decides whether a handle may be taken; this only spares a request
// for shapes it would certainly reject. Keep in step with usernamePattern in
// internal/controller/user_username.go.
const USERNAME_PATTERN = /^[a-zA-Z0-9][a-zA-Z0-9_-]{1,19}$/;

type UsernameVerdict = {
  available: boolean;
  /** The catalog code a save would fail with; absent when a save is fine. */
  code?: string;
  cooldown_days: number;
  next_change_at?: number;
  normalized: string;
  status:
    | 'available'
    | 'cooldown'
    | 'invalid_format'
    | 'reserved'
    | 'taken'
    | 'too_long'
    | 'too_short'
    | 'unchanged';
};

/** The console's sentence for a refusal the server would give, read from
 *  the same `errors` copy a failed save shows. */
const catalogCopy = (code: string, details: Record<string, unknown> = {}) =>
  errorMessage({ error: { code, details } });

/** Hold a value still until typing pauses, so the availability check runs once
 *  per candidate rather than once per keystroke. */
const useDebounced = <T,>(value: T, delay: number) => {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), delay);
    return () => clearTimeout(timer);
  }, [value, delay]);
  return settled;
};

// Each preview request starts after a user action, independently of route load.
function DigestPreviewPending() {
  const revealed = useDelayedReveal();
  return (
    <PendingBlock
      height={720}
      className={!revealed ? 'invisible' : undefined}
    />
  );
}

const PersonalSetting = () => {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const userSession = useSession();
  const [expanded, setExpanded] = useState<ExpandedRow>(null);
  const [usernameDraft, setUsernameDraft] = useState('');
  const { status: authStatus } = useAuthStatus();
  const timeZone = useMemo(resolveTimeZone, []);

  const notificationForm = useForm<
    NotificationFormInput,
    unknown,
    NotificationFormData
  >({
    resolver: zodResolver(notificationSchema),
    defaultValues: defaultNotificationSettings,
  });
  const emailForm = useForm({
    resolver: zodResolver(emailSchema),
    defaultValues: { email: '', code: '', currentCode: '' },
  });
  const passwordForm = useForm({
    resolver: zodResolver(passwordSchema),
    defaultValues: {
      originalPassword: '',
      newPassword: '',
      confirmPassword: '',
    },
  });

  const userQuery = useSelfQuery(Boolean(userSession.user?.id));
  useEffect(() => {
    const data = userQuery.data;
    if (data) {
      userSession.signIn(data);
      setUserData(data);
    }
  }, [userQuery.data, userSession.signIn]);

  const revealPending = useDelayedReveal();
  const notificationReady = userQuery.isSuccess && Boolean(userQuery.data);
  const notificationSettings = JSON.stringify(settingsFromUser(userQuery.data));
  useEffect(() => {
    // A shared self refresh can change balance or membership while this form
    // is being edited. Keep the draft; only a successful save resets it.
    if (notificationReady && !notificationForm.formState.isDirty) {
      notificationForm.reset(
        JSON.parse(notificationSettings) as NotificationFormData,
      );
    }
  }, [notificationForm, notificationSettings, notificationReady]);

  const user = (userSession.user || userQuery.data || {}) as UserRecord;
  // The login payload in context can predate the plan; the fresh read has it.
  const pricePlan = (userQuery.data as UserRecord | undefined)?.price_plan;
  const emailCodeAuthAvailable = Boolean(authStatus?.email_code_auth);

  const identitiesQuery = useQuery({
    queryKey: IDENTITY_QUERY_KEY,
    queryFn: async () => {
      const data = unwrap<{
        has_password?: unknown;
        identities?: unknown;
      } | null>(await API.get('/api/user/self/identities'));
      if (
        typeof data?.has_password !== 'boolean' ||
        !Array.isArray(data?.identities)
      ) {
        throw new Error(t(`${ns}.error.loadUser`));
      }
      return data as {
        has_password: boolean;
        identities: {
          email: string;
          label: string;
          linked_at: number;
          provider: string;
          removable: boolean;
        }[];
      };
    },
  });

  const saveNotificationMutation = useMutation<
    void,
    Error,
    NotificationFormData
  >({
    mutationFn: async (values) => {
      if (!notificationReady) throw new Error(t(`${ns}.error.loadUser`));
      unwrap(await API.put('/api/user/setting', toNotificationPayload(values)));
    },
    onSuccess: (_result, values) => {
      notificationForm.reset(values);
      setExpanded(null);
      notify.success(t(`${ns}.notification.saved`));
      queryClient.invalidateQueries({ queryKey: queryKeys.user });
    },
    onError: apiErrorHandler,
  });

  const lowBalanceMailQuery = useQuery({
    queryKey: [...queryKeys.console.detail('wallet', 'low-balance-mail')],
    queryFn: async () => {
      const data = unwrap<{
        low_balance_mail?: { available?: boolean };
      } | null>(await API.get('/api/user/topup/info'));
      return { available: Boolean(data?.low_balance_mail?.available) };
    },
    staleTime: 5 * 60_000,
  });
  const saveMailPrefsMutation = useMutation({
    mutationFn: async (values: {
      low_balance?: boolean;
      weekly_digest?: boolean;
      product_updates?: boolean;
    }) => {
      unwrap(await API.put('/api/user/self/mail-prefs', values));
    },
    onSuccess: () => {
      notify.success(t(`${ns}.notification.saved`));
      queryClient.invalidateQueries({ queryKey: queryKeys.user });
    },
    onError: apiErrorHandler,
  });

  const [timezoneDraft, setTimezoneDraft] = useState('');
  const saveTimezoneMutation = useMutation({
    mutationFn: async (timezone: string) => {
      unwrap(await API.put('/api/user/self/timezone', { timezone }));
    },
    onSuccess: () => {
      notify.success(t(`${ns}.notification.saved`));
      setExpanded(null);
      queryClient.invalidateQueries({ queryKey: queryKeys.user });
    },
    onError: apiErrorHandler,
  });

  const [digestPreview, setDigestPreview] = useState<DigestKind | null>(null);
  const digestPreviewQuery = useQuery({
    queryKey: [...queryKeys.user, 'self', 'digest-preview', digestPreview],
    enabled: digestPreview !== null,
    queryFn: async () =>
      unwrap<{ subject: string; html: string }>(
        await API.get('/api/user/self/digest-preview', {
          params: { kind: digestPreview },
        }),
      ),
  });

  const bindEmailMutation = useMutation<
    string,
    Error,
    z.infer<typeof emailSchema>
  >({
    mutationFn: async ({ email, code, currentCode }) => {
      unwrap(
        await API.post('/api/user/email/bind', {
          email,
          code,
          current_code: currentCode,
        }),
      );
      return email;
    },
    onSuccess: (email) => {
      notify.success(t(`${ns}.email.success`));
      setExpanded(null);
      emailForm.reset();
      userSession.signIn({ ...user, email });
      queryClient.invalidateQueries({ queryKey: queryKeys.user });
    },
    onError: apiErrorHandler,
  });

  const sendCodeMutation = useMutation<void, Error, string>({
    mutationFn: async (email) => {
      unwrap(await API.post('/api/user/email/bind/start', { email }));
    },
    onSuccess: () => notify.success(t(`${ns}.email.codeSent`)),
    onError: apiErrorHandler,
  });

  // Only a candidate that is new, well-shaped and settled is worth asking about;
  // anything else is answered locally and never reaches the endpoint.
  const trimmedDraft = usernameDraft.trim();
  const settledUsername = useDebounced(trimmedDraft, 350);
  const draftIsSameAsCurrent = trimmedDraft === (user.username || '');
  const draftShapeValid = USERNAME_PATTERN.test(trimmedDraft);
  const usernameCheckEnabled =
    expanded === 'username' &&
    trimmedDraft.length > 0 &&
    !draftIsSameAsCurrent &&
    draftShapeValid &&
    settledUsername === trimmedDraft;

  const usernameCheckQuery = useQuery({
    queryKey: [...USERNAME_CHECK_QUERY_KEY, settledUsername],
    enabled: usernameCheckEnabled,
    // A verdict is only true for the instant it was made; never serve a stale one.
    staleTime: 0,
    gcTime: 0,
    retry: false,
    queryFn: async () => {
      return unwrap<UsernameVerdict>(
        await API.get('/api/user/self/username/check', {
          params: { username: settledUsername },
          skipErrorHandler: true,
        }),
      );
    },
  });

  const changeUsernameMutation = useMutation<void, Error, string>({
    mutationFn: async (username) => {
      // The server re-decides under its allocation lock, so a handle taken while
      // this form was open comes back as its own code (username_unavailable)
      // rather than a generic failure.
      unwrap(
        await API.put(
          '/api/user/self',
          { username },
          { skipErrorHandler: true },
        ),
      );
    },
    onSuccess: async (_result, username) => {
      notify.success(t(`${ns}.username.success`));
      setExpanded(null);
      setUsernameDraft('');
      userSession.signIn({ ...user, username });
      setUserData({ ...user, username });
      await queryClient.invalidateQueries({ queryKey: queryKeys.user });
    },
    onError: apiErrorHandler,
  });

  const changePasswordMutation = useMutation<
    void,
    Error,
    z.infer<typeof passwordSchema>
  >({
    mutationFn: async ({ originalPassword, newPassword }) => {
      unwrap(
        await API.put('/api/user/self', {
          original_password: originalPassword,
          password: newPassword,
        }),
      );
    },
    onSuccess: async () => {
      notify.success(t(`${ns}.password.success`));
      setExpanded(null);
      passwordForm.reset();
      await queryClient.invalidateQueries({ queryKey: IDENTITY_QUERY_KEY });
    },
    onError: apiErrorHandler,
  });

  // A failure stays in the gate, written above its buttons, instead of a
  // toast from the request interceptor.
  const deleteAccountMutation = useMutation({
    mutationFn: async () => {
      unwrap(await API.delete('/api/user/self', { skipErrorHandler: true }));
    },
    onSuccess: async () => {
      notify.success(t(`${ns}.delete.success`));
      await API.get('/api/user/logout');
      userSession.signOut();
      localStorage.removeItem('user');
      navigate('/login');
    },
  });
  // The delete is one transaction: a refusal changed nothing. A lost answer
  // or a server failure leaves the outcome unknown, and says so.
  const deleteError = deleteAccountMutation.error
    ? isRefusal(deleteAccountMutation.error)
      ? t(`${ns}.delete.failed`, {
          reason: errorMessage(deleteAccountMutation.error),
        })
      : errorMessage(deleteAccountMutation.error)
    : undefined;

  const notificationType = notificationForm.watch('warningType');
  /* Telegram is offered only where the deployment's bot can complete a
     link; an account that already chose it keeps seeing its choice. */
  const telegramStatus = useTelegramLinkStatus();
  const toggleExpanded = (row: Exclude<ExpandedRow, null>) =>
    setExpanded((current) => (current === row ? null : row));

  const openUsernameEditor = () => {
    if (expanded === 'username') {
      setExpanded(null);
      return;
    }
    setUsernameDraft(user.username || '');
    setExpanded('username');
  };

  const openEmailBinding = () => setExpanded('email');

  // One line under the field, always saying exactly why saving is or is not
  // possible. The local checks answer instantly; the server answers the rest.
  const usernameState = (() => {
    if (!trimmedDraft) {
      return { tone: 'idle' as const, text: '' };
    }
    if (draftIsSameAsCurrent) {
      return {
        tone: 'idle' as const,
        text: t(`${ns}.username.unchanged`),
      };
    }
    if (!draftShapeValid) {
      return {
        tone: 'bad' as const,
        text: catalogCopy('username_invalid'),
      };
    }
    if (usernameCheckQuery.isFetching || settledUsername !== trimmedDraft) {
      return {
        tone: 'busy' as const,
        text: t(`${ns}.username.checking`),
      };
    }
    if (usernameCheckQuery.isError) {
      return {
        tone: 'bad' as const,
        text: errorMessage(usernameCheckQuery.error),
      };
    }
    const verdict = usernameCheckQuery.data;
    if (!verdict) return { tone: 'idle' as const, text: '' };
    const text = verdict.code
      ? catalogCopy(verdict.code, { cooldown_days: verdict.cooldown_days })
      : t(
          verdict.status === 'unchanged'
            ? `${ns}.username.unchanged`
            : `${ns}.username.available`,
        );
    if (verdict.status === 'cooldown' && verdict.next_change_at) {
      return {
        tone: 'bad' as const,
        text: `${text} ${t(`${ns}.username.cooldownUntil`, {
          date: new Date(verdict.next_change_at * 1000).toLocaleDateString(),
        })}`,
      };
    }
    return {
      tone: verdict.available ? ('ok' as const) : ('bad' as const),
      text,
    };
  })();

  const usernameSavable =
    usernameState.tone === 'ok' && !changeUsernameMutation.isPending;

  const savedNotifications = settingsFromUser(user);
  const mailPrefs = mailPrefsFromUser(user);
  /* The low-balance mail exists only where the operator sends it, at the
     operator's threshold; the wallet's top-up info says both. */
  const mailSwitch =
    Boolean(lowBalanceMailQuery.data?.available) &&
    savedNotifications.warningType === 'email';
  const storedTimeZone = mailPrefs.timezone;
  const digestTimeZone = storedTimeZone || timeZone;
  const mailToggle = (
    label: string,
    checked: boolean,
    field: 'low_balance' | 'weekly_digest' | 'product_updates',
  ) => (
    <Switch
      aria-label={label}
      checked={checked}
      disabled={saveMailPrefsMutation.isPending}
      onCheckedChange={(next: boolean) =>
        saveMailPrefsMutation.mutate({ [field]: next })
      }
    />
  );
  const alertThreshold = Number(
    savedNotifications.warningThreshold ?? DEFAULT_QUOTA_WARNING_THRESHOLD_USD,
  ).toFixed(2);

  const alertChannelLabel =
    savedNotifications.warningType === 'email'
      ? t(`${ns}.notification.email`)
      : savedNotifications.warningType === 'webhook'
        ? t(`${ns}.notification.webhook`)
        : savedNotifications.warningType === 'bark'
          ? 'Bark'
          : savedNotifications.warningType === 'telegram'
            ? 'Telegram'
            : 'Gotify';

  const alertCompactValue =
    savedNotifications.warningType === 'email'
      ? mailSwitch && !mailPrefs.lowBalance
        ? t(`${ns}.mail.alertOff`)
        : `< $${alertThreshold}`
      : `< $${alertThreshold} · ${alertChannelLabel}`;

  const hint = (key: string, fallback: string) =>
    t(`${ns}.hint.${key}`, { defaultValue: fallback });

  const emailUnbound = !user.email;
  const alertNeedsEmail =
    savedNotifications.warningType === 'email' &&
    emailUnbound &&
    !savedNotifications.notificationEmail;

  const linkedIdentities = identitiesQuery.data?.identities ?? [];
  const linkedSummary = linkedIdentities.map((item) => item.label).join(' / ');
  const heroSubtitle = [
    user.email || t(`${ns}.fallback.noEmail`),
    linkedSummary || null,
  ]
    .filter(Boolean)
    .join(' · ');

  const planHeadline = pricePlan?.live
    ? [
        ...pricePlan.rules.slice(0, 2).map((rule) => {
          const target =
            rule.kind === 'vendor' ? rule.vendor_name : rule.model_name;
          const discount = t(`${ns}.plan.zhe`, {
            off: rule.pct,
            zhe: zheOf(rule.pct),
          });
          return `${target} ${discount}`;
        }),
        ...(pricePlan.rules.length === 0 && pricePlan.default_pct
          ? [
              `${t(`${ns}.plan.others`)} ${t(`${ns}.plan.zhe`, {
                off: pricePlan.default_pct,
                zhe: zheOf(pricePlan.default_pct),
              })}`,
            ]
          : []),
      ].join(' · ')
    : '';

  return (
    <ConsolePage
      appearance='review'
      title={t(`${ns}.title`)}
      className='personal-page personal-page--minimal'
    >
      <PersonalEditorContext.Provider
        value={{
          close: () => setExpanded(null),
          busy:
            changeUsernameMutation.isPending ||
            changePasswordMutation.isPending ||
            bindEmailMutation.isPending ||
            deleteAccountMutation.isPending ||
            saveNotificationMutation.isPending,
        }}
      >
        <div className='pm-container'>
          {emailUnbound ? (
            <InlineNotice
              className='pm-notice'
              tone='warning'
              title={t(`${ns}.emailNotice.title`)}
              description={t(
                emailCodeAuthAvailable
                  ? `${ns}.emailNotice.body`
                  : `${ns}.emailNotice.bodyNoCode`,
              )}
              actions={
                <Button
                  onClick={openEmailBinding}
                  size='sm'
                  type='button'
                  variant='primary'
                >
                  {t(`${ns}.emailNotice.action`)}
                </Button>
              }
            />
          ) : null}

          <section className='set-card pm-hero'>
            <div className='pm-hero__who'>
              <span aria-hidden='true' className='pm-hero__av'>
                {(user.username || '?').slice(0, 1).toUpperCase()}
              </span>
              <div className='pm-hero__text'>
                <span className='pm-hero__name'>{user.username || '--'}</span>
                <span className='pm-hero__sub'>{heroSubtitle}</span>
              </div>
            </div>
            {pricePlan?.live ? (
              <button
                className='pm-plan-pill'
                data-owns-chrome=''
                onClick={() => toggleExpanded('plan')}
                type='button'
              >
                <span>
                  {t(`${ns}.plan.title`, { defaultValue: '专属折扣' })} ·{' '}
                  {pricePlan.ends_at
                    ? new Date(pricePlan.ends_at).toLocaleDateString()
                    : t(`${ns}.plan.forever`)}
                </span>
                {planHeadline ? <strong>{planHeadline}</strong> : null}
                <ChevronRight
                  aria-hidden='true'
                  className='set-row__chev'
                  size={13}
                />
              </button>
            ) : null}
          </section>

          <div className='pm-cols2'>
            <SettingsCard
              footer={
                <span>
                  {t(`${ns}.account.chromeHint`, {
                    defaultValue: '语言与主题在左上角菜单切换',
                  })}
                </span>
              }
              stretch
              title={t(`${ns}.account.title`)}
            >
              <SetRow
                actionLabel={t(`${ns}.username.change`)}
                hint={hint('username', '30 天限改一次')}
                icon={<User size={15} />}
                label={t(`${ns}.account.username`)}
                monoValue
                onClick={openUsernameEditor}
                open={expanded === 'username'}
                title={t(`${ns}.username.title`)}
                value={user.username || '--'}
                editor={
                  <SetEditor>
                    <form
                      className='grid gap-3'
                      onSubmit={(event) => {
                        event.preventDefault();
                        if (!usernameSavable) return;
                        changeUsernameMutation.mutate(trimmedDraft);
                      }}
                    >
                      <div>
                        <label
                          className='set-ed__lb'
                          htmlFor='account-username'
                        >
                          {t(`${ns}.username.field`)}
                        </label>
                        <Input
                          autoCapitalize='none'
                          autoComplete='off'
                          autoCorrect='off'
                          className='set-ed__field pm-mono'
                          id='account-username'
                          maxLength={20}
                          onChange={(event: ChangeEvent<HTMLInputElement>) =>
                            setUsernameDraft(event.target.value)
                          }
                          placeholder={t(`${ns}.username.placeholder`)}
                          spellCheck={false}
                          value={usernameDraft}
                        />
                        <div
                          aria-live='polite'
                          className={`set-ed__state set-ed__state--${usernameState.tone}`}
                        >
                          {usernameState.text}
                        </div>
                      </div>
                      <p className='set-ed__d'>
                        {t(`${ns}.username.hint`, {
                          days:
                            usernameCheckQuery.data?.cooldown_days ??
                            DEFAULT_USERNAME_COOLDOWN_DAYS,
                        })}
                      </p>
                      <div className='pm-modal-footer'>
                        <Button
                          variant='secondary'
                          onClick={() => setExpanded(null)}
                          size='sm'
                          type='button'
                        >
                          {t(`${ns}.action.cancel`)}
                        </Button>
                        <Button
                          disabled={!usernameSavable}
                          loading={changeUsernameMutation.isPending}
                          size='sm'
                          type='submit'
                          variant='primary'
                        >
                          {t(`${ns}.username.submit`)}
                        </Button>
                      </div>
                    </form>
                  </SetEditor>
                }
              />
              <SetRow
                actionLabel={
                  user.email ? t(`${ns}.email.change`) : t(`${ns}.email.bind`)
                }
                hint={
                  user.email
                    ? hint('email', '登录与安全通知')
                    : emailCodeAuthAvailable
                      ? hint('emailUnbound', '绑定后支持验证码登录')
                      : hint('emailUnboundNoCode', '余额提醒与找回账户')
                }
                icon={<Mail size={15} />}
                id='personal-email-row'
                label={t(`${ns}.account.email`)}
                monoValue={Boolean(user.email)}
                onClick={() => toggleExpanded('email')}
                open={expanded === 'email'}
                title={
                  user.email
                    ? t(`${ns}.email.changeTitle`)
                    : t(`${ns}.emailNotice.action`)
                }
                value={
                  user.email || (
                    <span className='pm-muted'>
                      {t(`${ns}.fallback.noEmail`)}
                    </span>
                  )
                }
                editor={
                  <SetEditor>
                    <form
                      className='grid gap-3'
                      onSubmit={emailForm.handleSubmit((values) =>
                        bindEmailMutation.mutate(values),
                      )}
                    >
                      <div className='set-ed__row'>
                        <div className='set-ed__grow'>
                          <label className='set-ed__lb' htmlFor='bind-email'>
                            {t(`${ns}.email.address`)}
                          </label>
                          <Input
                            className='set-ed__field pm-mono'
                            id='bind-email'
                            {...emailForm.register('email')}
                          />
                        </div>
                        <Button
                          variant='secondary'
                          loading={sendCodeMutation.isPending}
                          onClick={() =>
                            sendCodeMutation.mutate(
                              emailForm.getValues('email'),
                            )
                          }
                          size='sm'
                          type='button'
                        >
                          {t(`${ns}.email.sendCode`)}
                        </Button>
                      </div>
                      <div className={user.email ? 'set-ed__grid2' : undefined}>
                        <div>
                          <label
                            className='set-ed__lb'
                            htmlFor='bind-email-code'
                          >
                            {t(`${ns}.email.code`)}
                          </label>
                          <Input
                            autoComplete='one-time-code'
                            className='set-ed__field pm-mono'
                            id='bind-email-code'
                            inputMode='numeric'
                            {...emailForm.register('code')}
                          />
                        </div>
                        {user.email ? (
                          <div>
                            <label
                              className='set-ed__lb'
                              htmlFor='bind-current-email-code'
                            >
                              {t(`${ns}.email.currentCode`)}
                            </label>
                            <Input
                              autoComplete='one-time-code'
                              className='set-ed__field pm-mono'
                              id='bind-current-email-code'
                              inputMode='numeric'
                              {...emailForm.register('currentCode')}
                            />
                          </div>
                        ) : null}
                      </div>
                      <div className='set-ed__state set-ed__state--idle'>
                        {emailForm.formState.errors.email
                          ? t(`${ns}.validation.email`)
                          : emailForm.formState.errors.code
                            ? t(`${ns}.validation.code`)
                            : user.email
                              ? t(`${ns}.email.changeHint`)
                              : hint('emailCode', '验证码 10 分钟内有效。')}
                      </div>
                      <div className='pm-modal-footer'>
                        <Button
                          variant='secondary'
                          onClick={() => setExpanded(null)}
                          size='sm'
                          type='button'
                        >
                          {t(`${ns}.action.cancel`)}
                        </Button>
                        <Button
                          loading={bindEmailMutation.isPending}
                          size='sm'
                          type='submit'
                          variant='primary'
                        >
                          {t(`${ns}.email.bind`)}
                        </Button>
                      </div>
                    </form>
                  </SetEditor>
                }
              />
              <SetRow
                actionLabel={
                  identitiesQuery.isError
                    ? undefined
                    : identitiesQuery.data?.has_password === false
                      ? t(`${ns}.identity.setPassword`)
                      : t(`${ns}.identity.changePassword`)
                }
                actions={
                  identitiesQuery.isError ? (
                    <RowAction onClick={() => void identitiesQuery.refetch()}>
                      {t('legacy.i18n.retry.e2d53a6d3a')}
                    </RowAction>
                  ) : undefined
                }
                disabled={identitiesQuery.data === undefined}
                hint={hint('password', 'CLI 与脚本登录')}
                icon={<Lock size={15} />}
                label={t(`${ns}.identity.password`)}
                onClick={
                  identitiesQuery.isError
                    ? undefined
                    : () => toggleExpanded('password')
                }
                open={expanded === 'password'}
                title={
                  identitiesQuery.data?.has_password === false
                    ? t(`${ns}.identity.setPassword`)
                    : t(`${ns}.identity.changePassword`)
                }
                value={
                  identitiesQuery.isPending ? (
                    <PendingValue
                      chars={3}
                      className={!revealPending ? 'invisible' : undefined}
                    />
                  ) : identitiesQuery.isError ? (
                    t(`${ns}.error.loadUser`)
                  ) : identitiesQuery.data.has_password ? (
                    t(`${ns}.identity.passwordSet`)
                  ) : (
                    <span className='pm-muted'>
                      {t(`${ns}.identity.passwordUnset`)}
                    </span>
                  )
                }
                editor={
                  <SetEditor>
                    <form
                      className='grid gap-3'
                      onSubmit={passwordForm.handleSubmit((values) =>
                        changePasswordMutation.mutate(values),
                      )}
                    >
                      <input
                        autoComplete='username'
                        name='username'
                        readOnly
                        type='hidden'
                        value={user.username ?? ''}
                      />
                      {identitiesQuery.data?.has_password === false ? null : (
                        <div>
                          <label className='set-ed__lb' htmlFor='old-password'>
                            {t(`${ns}.password.old`)}
                          </label>
                          <Input
                            autoComplete='current-password'
                            className='set-ed__field'
                            id='old-password'
                            type='password'
                            {...passwordForm.register('originalPassword')}
                          />
                        </div>
                      )}
                      <div className='set-ed__grid2'>
                        <div>
                          <label className='set-ed__lb' htmlFor='new-password'>
                            {t(`${ns}.password.new`)}
                          </label>
                          <Input
                            autoComplete='new-password'
                            className='set-ed__field'
                            id='new-password'
                            type='password'
                            {...passwordForm.register('newPassword')}
                          />
                        </div>
                        <div>
                          <label
                            className='set-ed__lb'
                            htmlFor='confirm-password'
                          >
                            {t(`${ns}.password.confirm`)}
                          </label>
                          <Input
                            autoComplete='new-password'
                            className='set-ed__field'
                            id='confirm-password'
                            type='password'
                            {...passwordForm.register('confirmPassword')}
                          />
                        </div>
                      </div>
                      <div
                        aria-live='polite'
                        className={`set-ed__state set-ed__state--${
                          passwordForm.formState.errors.newPassword ||
                          passwordForm.formState.errors.confirmPassword
                            ? 'bad'
                            : 'idle'
                        }`}
                      >
                        {passwordForm.formState.errors.newPassword?.message
                          ? t(passwordForm.formState.errors.newPassword.message)
                          : passwordForm.formState.errors.confirmPassword
                                ?.message
                            ? t(
                                passwordForm.formState.errors.confirmPassword
                                  .message,
                              )
                            : hint(
                                'passwordScope',
                                '保存后其他设备将退出登录。',
                              )}
                      </div>
                      <div className='pm-modal-footer'>
                        <Button
                          variant='secondary'
                          onClick={() => setExpanded(null)}
                          size='sm'
                          type='button'
                        >
                          {t(`${ns}.action.cancel`)}
                        </Button>
                        <Button
                          loading={changePasswordMutation.isPending}
                          size='sm'
                          type='submit'
                          variant='primary'
                        >
                          {t(`${ns}.password.submit`)}
                        </Button>
                      </div>
                    </form>
                  </SetEditor>
                }
              />
              {linkedIdentities.length > 0 ? (
                <SetRow
                  hint={hint('linkedProvider', '指向同一账户')}
                  icon={<Link2 size={15} />}
                  label={t(`${ns}.identity.thirdParty`, {
                    defaultValue: '第三方登录',
                  })}
                  onClick={() => toggleExpanded('identities')}
                  open={expanded === 'identities'}
                  value={linkedIdentities.map((item) => item.label).join(' · ')}
                  editor={
                    <SetEditor>
                      <div className='pm-id-list'>
                        {linkedIdentities.map((identity) => (
                          <div className='pm-id-item' key={identity.provider}>
                            <div>
                              <div className='pm-id-item__name'>
                                {identity.label}
                              </div>
                              <div className='pm-id-item__email'>
                                {identity.email || t(`${ns}.identity.noEmail`)}
                              </div>
                            </div>
                            <span className='pm-id-item__ro'>
                              {catalogCopy('identity_unlink_unavailable')}
                            </span>
                          </div>
                        ))}
                      </div>
                      <div className='pm-modal-footer'>
                        <Button
                          onClick={() => setExpanded(null)}
                          size='sm'
                          type='button'
                          variant='primary'
                        >
                          {t('common.close', { defaultValue: '关闭' })}
                        </Button>
                      </div>
                    </SetEditor>
                  }
                />
              ) : null}
            </SettingsCard>

            <SettingsCard
              footer={
                <>
                  <span>{t(`${ns}.mail.alwaysSent`)}</span>
                  <button
                    className='set-text-link'
                    data-owns-chrome=''
                    onClick={() => setDigestPreview('monthly')}
                    type='button'
                  >
                    {t(`${ns}.mail.previewMonthlyLink`)}
                  </button>
                </>
              }
              stretch
              title={t(`${ns}.mail.title`)}
            >
              <SetRow
                actions={
                  userQuery.isError ? (
                    <>
                      <span className='set-row__vl'>
                        {t(`${ns}.error.loadUser`)}
                      </span>
                      <RowAction onClick={() => void userQuery.refetch()}>
                        {t('legacy.i18n.retry.e2d53a6d3a')}
                      </RowAction>
                    </>
                  ) : (
                    <>
                      <button
                        aria-label={t(`${ns}.action.edit`)}
                        className='set-row__pill-trigger'
                        data-owns-chrome=''
                        disabled={!notificationReady}
                        onClick={() => toggleExpanded('notification')}
                        type='button'
                      >
                        {!notificationReady ? (
                          <PendingValue
                            chars={8}
                            className={!revealPending ? 'invisible' : undefined}
                          />
                        ) : alertNeedsEmail ? (
                          <span className='pm-muted'>
                            {t(`${ns}.mail.alertNeedsEmail`)}
                          </span>
                        ) : (
                          <span
                            className={
                              mailSwitch && !mailPrefs.lowBalance
                                ? 'pm-muted'
                                : 'set-row__vl set-row__vl--mono'
                            }
                          >
                            {alertCompactValue}
                          </span>
                        )}
                        <ChevronRight
                          aria-hidden='true'
                          className='set-row__chev'
                          size={14}
                        />
                      </button>
                      {notificationReady && !alertNeedsEmail && mailSwitch
                        ? mailToggle(
                            t(`${ns}.mail.lowBalance`),
                            mailPrefs.lowBalance,
                            'low_balance',
                          )
                        : null}
                    </>
                  )
                }
                hint={hint('quotaAlert', '低于阈值发一次，充值重置')}
                icon={<Bell size={15} />}
                label={t(`${ns}.session.quotaAlert`)}
                open={expanded === 'notification'}
                editor={
                  <SetEditor>
                    <form
                      className='grid gap-4'
                      onSubmit={notificationForm.handleSubmit((values) =>
                        saveNotificationMutation.mutate(values),
                      )}
                    >
                      <div className='grid gap-4 sm:grid-cols-2'>
                        <Field>
                          <Label>{t(`${ns}.notification.type`)}</Label>
                          <Select
                            value={notificationType}
                            onValueChange={(value) =>
                              notificationForm.setValue('warningType', value, {
                                shouldDirty: true,
                              })
                            }
                          >
                            <SelectItem value='email'>
                              {t(`${ns}.notification.email`)}
                            </SelectItem>
                            <SelectItem value='webhook'>
                              {t(`${ns}.notification.webhook`)}
                            </SelectItem>
                            <SelectItem value='bark'>Bark</SelectItem>
                            <SelectItem value='gotify'>Gotify</SelectItem>
                            {telegramStatus.data?.available ||
                            notificationType === 'telegram' ? (
                              <SelectItem value='telegram'>Telegram</SelectItem>
                            ) : null}
                          </Select>
                        </Field>
                        <Field>
                          <Label htmlFor='warningThreshold'>
                            {t(`${ns}.notification.threshold`)} (USD)
                          </Label>
                          <Input
                            className='pm-mono'
                            id='warningThreshold'
                            type='number'
                            min='0'
                            step='0.01'
                            inputMode='decimal'
                            {...notificationForm.register('warningThreshold')}
                          />
                        </Field>
                        {notificationType === 'email' ? (
                          <Field>
                            <Label htmlFor='notificationEmail'>
                              {t(`${ns}.notification.emailTarget`)}
                            </Label>
                            <Input
                              className='pm-mono'
                              id='notificationEmail'
                              placeholder={t(
                                `${ns}.notification.emailFallback`,
                              )}
                              {...notificationForm.register(
                                'notificationEmail',
                              )}
                            />
                          </Field>
                        ) : null}
                        {notificationType === 'webhook' ? (
                          <>
                            <Field>
                              <Label htmlFor='webhookUrl'>
                                {t(`${ns}.notification.webhookUrl`)}
                              </Label>
                              <Input
                                className='pm-mono'
                                id='webhookUrl'
                                {...notificationForm.register('webhookUrl')}
                              />
                            </Field>
                            <Field>
                              <Label htmlFor='webhookSecret'>
                                {t(`${ns}.notification.webhookSecret`)}
                              </Label>
                              <Input
                                className='pm-mono'
                                id='webhookSecret'
                                {...notificationForm.register('webhookSecret')}
                              />
                            </Field>
                          </>
                        ) : null}
                        {notificationType === 'bark' ? (
                          <Field>
                            <Label htmlFor='barkUrl'>
                              {t(`${ns}.notification.barkUrl`)}
                            </Label>
                            <Input
                              className='pm-mono'
                              id='barkUrl'
                              {...notificationForm.register('barkUrl')}
                            />
                          </Field>
                        ) : null}
                        {notificationType === 'gotify' ? (
                          <>
                            <Field>
                              <Label htmlFor='gotifyUrl'>
                                {t(`${ns}.notification.gotifyUrl`)}
                              </Label>
                              <Input
                                className='pm-mono'
                                id='gotifyUrl'
                                {...notificationForm.register('gotifyUrl')}
                              />
                            </Field>
                            <Field>
                              <Label htmlFor='gotifyToken'>
                                {t(`${ns}.notification.gotifyToken`)}
                              </Label>
                              <Input
                                className='pm-mono'
                                id='gotifyToken'
                                {...notificationForm.register('gotifyToken')}
                              />
                            </Field>
                            <Field>
                              <Label htmlFor='gotifyPriority'>
                                {t(`${ns}.notification.gotifyPriority`)}
                              </Label>
                              <Input
                                className='pm-mono'
                                id='gotifyPriority'
                                max={10}
                                min={0}
                                type='number'
                                {...notificationForm.register('gotifyPriority')}
                              />
                            </Field>
                          </>
                        ) : null}
                      </div>
                      {notificationType === 'telegram' ? (
                        <TelegramLinkField />
                      ) : null}
                      <div className='pm-modal-footer'>
                        <Button
                          variant='secondary'
                          onClick={() => setExpanded(null)}
                          size='sm'
                          type='button'
                        >
                          {t(`${ns}.action.cancel`)}
                        </Button>
                        <Button
                          disabled={!notificationReady}
                          loading={saveNotificationMutation.isPending}
                          size='sm'
                          type='submit'
                          variant='primary'
                        >
                          {t(`${ns}.notification.save`)}
                        </Button>
                      </div>
                    </form>
                  </SetEditor>
                }
              />
              <SetRow
                actions={
                  <>
                    <button
                      className='set-text-link set-row__above'
                      data-owns-chrome=''
                      onClick={() => setDigestPreview('weekly')}
                      type='button'
                    >
                      {t(`${ns}.mail.previewLink`)}
                    </button>
                    {mailToggle(
                      t(`${ns}.mail.weekly`),
                      mailPrefs.weeklyDigest,
                      'weekly_digest',
                    )}
                  </>
                }
                hint={hint('weeklyDigest', '周一 09:30，无消耗不发')}
                icon={<Calendar size={15} />}
                label={t(`${ns}.mail.weekly`)}
              />
              <SetRow
                actions={mailToggle(
                  t(`${ns}.mail.productUpdates`),
                  mailPrefs.productUpdates,
                  'product_updates',
                )}
                hint={hint('productUpdates', '新模型与重要更新')}
                icon={<Sparkles size={15} />}
                label={t(`${ns}.mail.productUpdates`)}
              />
              {digestTimeZone ? (
                <SetRow
                  actionLabel={t(`${ns}.username.change`)}
                  hint={hint('mailTimezone', '周报与月报投递时区')}
                  icon={<Clock size={15} />}
                  label={t(`${ns}.mail.timezone`)}
                  monoValue
                  onClick={() => {
                    setTimezoneDraft(digestTimeZone);
                    toggleExpanded('timezone');
                  }}
                  open={expanded === 'timezone'}
                  value={digestTimeZone}
                  editor={
                    <SetEditor>
                      <Field>
                        <Select
                          aria-label={t(`${ns}.preference.timezone`)}
                          value={timezoneDraft || digestTimeZone}
                          onValueChange={(value) => setTimezoneDraft(value)}
                        >
                          {listTimeZones(digestTimeZone).map((zone) => (
                            <SelectItem key={zone} value={zone}>
                              {zone}
                            </SelectItem>
                          ))}
                        </Select>
                      </Field>
                      <div className='pm-modal-footer'>
                        <Button
                          variant='secondary'
                          onClick={() => setExpanded(null)}
                          size='sm'
                          type='button'
                        >
                          {t(`${ns}.action.cancel`)}
                        </Button>
                        <Button
                          loading={saveTimezoneMutation.isPending}
                          size='sm'
                          type='button'
                          variant='primary'
                          onClick={() =>
                            saveTimezoneMutation.mutate(
                              timezoneDraft || digestTimeZone,
                            )
                          }
                        >
                          {t(`${ns}.notification.save`)}
                        </Button>
                      </div>
                    </SetEditor>
                  }
                />
              ) : null}
            </SettingsCard>
          </div>

          <SettingsCard>
            <SetRow
              danger
              hint={t(`${ns}.delete.warning`)}
              icon={<Trash2 size={15} />}
              inlineHint
              label={t(`${ns}.delete.title`)}
              onClick={() => toggleExpanded('delete')}
              value={t(`${ns}.delete.action`)}
            />
          </SettingsCard>

          {pricePlan?.live ? (
            <Modal
              className='personal-setting-editor'
              open={expanded === 'plan'}
              onOpenChange={(open) => {
                if (!open) setExpanded(null);
              }}
              title={t(`${ns}.plan.title`, { defaultValue: '专属折扣' })}
              body={
                <div className='set-ed'>
                  <div className='pm-plan-kv'>
                    <span className='pm-plan-kv__k'>
                      {t(`${ns}.plan.until`)}
                    </span>
                    <span className='pm-plan-kv__v'>
                      {pricePlan.ends_at
                        ? new Date(pricePlan.ends_at).toLocaleDateString()
                        : t(`${ns}.plan.forever`)}
                    </span>
                  </div>
                  <div className='pm-plan-kv'>
                    <span className='pm-plan-kv__k'>
                      {t(`${ns}.plan.lanes`)}
                    </span>
                    <span className='pm-plan-kv__v'>
                      {t(`${ns}.plan.lane.${pricePlan.lanes}`)}
                    </span>
                  </div>
                  <div className='pm-plan-rules'>
                    {pricePlan.rules.map((rule) => (
                      <span
                        className='pm-plan-rule'
                        key={`${rule.kind}:${rule.vendor_name ?? rule.model_name}`}
                      >
                        {rule.kind === 'vendor'
                          ? rule.vendor_name
                          : rule.model_name}
                        <b>
                          {t(`${ns}.plan.zhe`, {
                            off: rule.pct,
                            zhe: zheOf(rule.pct),
                          })}
                        </b>
                      </span>
                    ))}
                    {pricePlan.default_pct ? (
                      <span className='pm-plan-rule'>
                        {t(`${ns}.plan.others`)}
                        <b>
                          {t(`${ns}.plan.zhe`, {
                            off: pricePlan.default_pct,
                            zhe: zheOf(pricePlan.default_pct),
                          })}
                        </b>
                      </span>
                    ) : null}
                  </div>
                </div>
              }
              footer={
                <>
                  <Link
                    className='lazu-button lazu-button--secondary lazu-button--sm'
                    onClick={() => setExpanded(null)}
                    to='/console/models'
                  >
                    {t(`${ns}.plan.models`)}
                  </Link>
                  <Button
                    onClick={() => setExpanded(null)}
                    size='sm'
                    type='button'
                    variant='primary'
                  >
                    {t('common.done', { defaultValue: '完成' })}
                  </Button>
                </>
              }
            />
          ) : null}

          <Modal
            className='personal-setting-editor personal-digest-preview'
            open={digestPreview !== null}
            title={
              digestPreviewQuery.data?.subject ??
              t(`${ns}.mail.preview`, { defaultValue: '看看最近一期' })
            }
            onOpenChange={(open) => {
              if (!open) setDigestPreview(null);
            }}
            body={
              digestPreviewQuery.isPending ? (
                <DigestPreviewPending key={digestPreview} />
              ) : digestPreviewQuery.data ? (
                <iframe
                  className='personal-digest-preview__frame'
                  sandbox=''
                  srcDoc={digestPreviewQuery.data.html}
                  title={digestPreviewQuery.data.subject}
                />
              ) : (
                <p className='set-ed__t'>
                  {errorMessage(digestPreviewQuery.error)}
                </p>
              )
            }
          />

          <GateModal
            busy={deleteAccountMutation.isPending}
            confirmLabel={t(`${ns}.delete.confirmAction`)}
            error={deleteError}
            gate={{
              type: 'typed',
              expected: user.username || '',
              inputId: 'delete-confirm',
              label: t(`${ns}.delete.typeUsername`, {
                username: user.username,
              }),
            }}
            onConfirm={() => deleteAccountMutation.mutate()}
            onOpenChange={(open) => {
              if (!open) {
                setExpanded(null);
                deleteAccountMutation.reset();
              }
            }}
            open={expanded === 'delete'}
            title={t(`${ns}.delete.question`, { username: user.username })}
            body={
              <div className='pj-gate__lines'>
                <p>{t(`${ns}.delete.what`)}</p>
                <p>{t(`${ns}.delete.final`)}</p>
              </div>
            }
          />
        </div>
      </PersonalEditorContext.Provider>
    </ConsolePage>
  );
};

export default PersonalSetting;
