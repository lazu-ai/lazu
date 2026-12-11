import { zodResolver } from '@hookform/resolvers/zod';
import {
  Check,
  ChevronDown,
  ChevronRight,
  CircleAlert,
  Copy,
} from 'lucide-react';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import ModelScopeTable, {
  scopeLimits,
  scopeModeOf,
  scopeNames,
  scopeReach,
  type ScopeMode,
} from './ModelScopeTable';
import { isLegacyKey, shortKeyLabel } from './tokenKeyLabel';
import { tokenStatusCode } from './tokenStatusCode';
import { Button } from '../../components/ui/button';
import { DatePicker } from '../../components/ui/date-picker';
import {
  EFFORT_LEVELS,
  effortRank,
  lowerEffortCap,
} from '../../components/ui/effort-cap';
import { FieldMessage } from '../../components/ui/field';
import { Input } from '../../components/ui/input';
import { Modal } from '../../components/ui/modal';
import { PendingBlock } from '../../components/ui/pending';
import { Select, SelectItem } from '../../components/ui/select';
import { Switch } from '../../components/ui/switch';
import { compactNumber } from '../../components/ui/table-tools';
import { Textarea } from '../../components/ui/textarea';
import {
  presetValues,
  RATE_LIMIT_PRESETS,
  type RateLimitCeiling,
} from '../../constants/rate-limits';
import { asMicroUSD, formatMoney, microUSDToUSD } from '../../helpers/money';
import { buildQuotaDisplay } from '../../helpers/quotaDisplay';
import { usdToMicroUSD } from '../../helpers/render';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import {
  getDefaultTokenFormValues,
  useTokenDetailQuery,
  useTokensQuery,
  type CreatedSecret,
  type TokenRecord,
} from '../../hooks/tokens/useTokensQuery';
import { errorMessage } from '../../lib/api-error';
import { cn } from '../../lib/cn';
import './rate-limit-slider.css';
import './token-page.css';
import type { ColumnDef } from '@tanstack/react-table';
import type { TFunction } from 'i18next';
import type { UseFormReturn } from 'react-hook-form';

export const tokenFormSchema = z
  .object({
    allow_ips: z.string().optional(),
    expired_time: z
      .union([z.date(), z.number(), z.string()])
      .nullable()
      .optional(),
    expires_never: z.boolean(),
    ip_blacklist: z.string().optional(),
    ip_blacklist_enabled: z.boolean(),
    ip_whitelist_enabled: z.boolean(),
    model_limits: z.array(z.string()),
    model_limits_enabled: z.boolean(),
    metadata: z.string().refine((value) => {
      const raw = String(value || '').trim();
      if (!raw) return true;
      try {
        const parsed = JSON.parse(raw);
        return (
          parsed !== null &&
          typeof parsed === 'object' &&
          !Array.isArray(parsed)
        );
      } catch {
        return false;
      }
    }, 'Metadata must be a JSON object'),
    name: z.string().trim().min(1),
    product: z.string().trim().max(128),
    rate_limits_enabled: z.boolean(),
    remain_quota: z.coerce.number().min(0),
    rpm_limit: z.coerce.number().int().min(0),
    tokenCount: z.coerce.number().int().min(1).max(100),
    tpm_limit: z.coerce.number().int().min(0),
    unlimited_quota: z.boolean(),
    vendor_groups: z.record(z.string(), z.enum(['stable', 'agent'])),
    /* Written by the connect dialog; the full edit sends it back as it is. */
    model_lanes: z.record(z.string(), z.enum(['stable', 'agent'])).optional(),
    vendor_limits: z.array(z.string()),
    vendor_limits_enabled: z.boolean(),
    model_scope_vendors: z.array(z.string()),
    usage_alert_percent: z.coerce.number().int().min(0).max(100),
    note: z.string().max(256),
    reasoning_effort_cap: z.string(),
    question_generation_enabled: z.boolean(),
    question_generation_model: z.string().trim().max(200),
    period_cap_period: z.enum(['', 'day', 'month']),
    period_cap_usd: z.coerce.number().min(0),
    period_cap_spent_usd: z.coerce.number().min(0).optional(),
  })
  .refine(
    (values) =>
      !values.model_limits_enabled ||
      values.model_limits.length > 0 ||
      values.model_scope_vendors.length > 0,
    {
      path: ['model_limits'],
      message: 'legacy.i18n.please_select_model.7330bf2340',
    },
  );

type TokenVendorRecord = {
  id?: number | string;
  icon?: string;
  name?: string;
};

export type TokenLaneVendorFamily = 'openai' | 'claude' | 'gemini';

export type TokenLaneVendorRecord = TokenVendorRecord & {
  laneFamily: TokenLaneVendorFamily;
  laneLabel: string;
  lanePriority: number;
};

type TokensQuery = ReturnType<typeof useTokensQuery>;
export type TokenFormServices = Pick<
  TokensQuery,
  't' | 'modelOptions' | 'vendorOptions' | 'copyText' | 'revealKey'
> & {
  saveTokenMutation: {
    isPending: boolean;
    mutateAsync: (
      input: import('../../hooks/tokens/useTokensQuery').SaveTokenVariables,
    ) => Promise<{ data?: unknown }>;
  };
};
export type TeamTokenFormContext = {
  detailValues?: import('../../hooks/tokens/useTokensQuery').TokenFormValues;
  content: React.ReactNode;
  countLabel: string;
  disabled: boolean;
  /** The owning member's reasoning-effort cap; the Key's can only lower it. */
  memberEffortCap?: string;
  memberName?: string;
};
type TokenFormInput = z.input<typeof tokenFormSchema>;
type TokenFormData = z.output<typeof tokenFormSchema>;
type TokenForm = UseFormReturn<TokenFormInput, unknown, TokenFormData>;
type ChatTemplate = { name: string; value: string | undefined };
export type TokenColumn = ColumnDef<TokenRecord, unknown>;

type OpenChangeProps = {
  onOpenChange: (open: boolean) => void;
  open: boolean;
};

const tokenLaneVendorOrder: TokenLaneVendorFamily[] = [
  'claude',
  'openai',
  'gemini',
];

const compactVendorText = (value?: string) =>
  String(value || '')
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]/g, '');

const getTokenLaneVendorMeta = (
  vendor: TokenVendorRecord,
): {
  family: TokenLaneVendorFamily;
  label: string;
  priority: number;
} | null => {
  const name = compactVendorText(vendor.name);
  const icon = compactVendorText(vendor.icon);
  if (name === 'openai' || icon === 'openai' || icon.startsWith('openai')) {
    return {
      family: 'openai',
      label: 'OpenAI',
      priority: name === 'openai' ? 0 : 1,
    };
  }
  if (name === 'anthropic' || name === 'claude' || icon.includes('claude')) {
    return {
      family: 'claude',
      label: 'Claude',
      priority: name === 'anthropic' ? 0 : name === 'claude' ? 1 : 2,
    };
  }
  if (name === 'google' || name === 'gemini' || icon.includes('gemini')) {
    return {
      family: 'gemini',
      label: 'Gemini',
      priority: name === 'google' ? 0 : name === 'gemini' ? 1 : 2,
    };
  }
  return null;
};

/** The OpenAI, Claude and Gemini vendors a Key can pin to the stable or
 *  agent lane, one per family. */
export function useTokenLaneVendors(vendors: TokenVendorRecord[]) {
  return useMemo(() => {
    const byFamily = new Map<TokenLaneVendorFamily, TokenLaneVendorRecord>();
    vendors.forEach((vendor: TokenVendorRecord) => {
      const vendorId = String(vendor.id || '').trim();
      if (!vendorId) {
        return;
      }
      const meta = getTokenLaneVendorMeta(vendor);
      if (!meta) {
        return;
      }
      const candidate: TokenLaneVendorRecord = {
        ...vendor,
        laneFamily: meta.family,
        laneLabel: meta.label,
        lanePriority: meta.priority,
      };
      const existing = byFamily.get(meta.family);
      if (!existing || candidate.lanePriority < existing.lanePriority) {
        byFamily.set(meta.family, candidate);
      }
    });
    return tokenLaneVendorOrder
      .map((family) => byFamily.get(family))
      .filter(Boolean) as TokenLaneVendorRecord[];
  }, [vendors]);
}

export const parseChatTemplates = (): ChatTemplate[] => {
  try {
    const parsed = JSON.parse(localStorage.getItem('chats') || '[]');
    if (!Array.isArray(parsed)) {
      return [];
    }
    return parsed
      .map((item: unknown) => {
        if (!item || typeof item !== 'object') return null;
        const record = item as Record<string, unknown>;
        const name = Object.keys(record)[0] || '';
        return name
          ? {
              name,
              value:
                typeof record[name] === 'string' ? record[name] : undefined,
            }
          : null;
      })
      .filter((item): item is ChatTemplate => item !== null);
  } catch {
    return [];
  }
};

export { isLegacyKey, shortKeyLabel } from './tokenKeyLabel';

const tokenStatus = (
  status: unknown,
  t: TFunction,
): {
  label: string;
  variant: 'danger' | 'neutral' | 'success' | 'warning';
} => {
  if (status === 1) {
    return { label: t('page.console.tables.enabled'), variant: 'success' };
  }
  if (status === 2) {
    return { label: t('page.console.tables.disabled'), variant: 'danger' };
  }
  if (status === 3) {
    return {
      label: t('page.console.token.status.expired'),
      variant: 'warning',
    };
  }
  if (status === 4) {
    return {
      label: t('page.console.token.status.exhausted'),
      variant: 'danger',
    };
  }
  return { label: t('page.console.tables.unknown'), variant: 'neutral' };
};

const formatTokenKey = (key: unknown) => {
  const value = String(key || '').trim();
  if (!value) return '';
  return value.startsWith('sk-') ? value : `sk-${value}`;
};

export function TokenKeyCell({
  onCopy,
  record,
  revealed,
}: {
  onCopy: (record: TokenRecord) => Promise<boolean>;
  record: TokenRecord;
  revealed?: string;
}) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  const [busy, setBusy] = useState(false);
  const legacy = isLegacyKey(record);
  const available = !legacy && record.can_reveal_key !== false;
  useEffect(() => {
    if (!copied) return undefined;
    const timer = window.setTimeout(() => setCopied(false), 1500);
    return () => window.clearTimeout(timer);
  }, [copied]);
  const label = copied
    ? t('secret.copied', { defaultValue: '已复制' })
    : t('secret.copy', { defaultValue: '复制' });
  return (
    <span className={cn('tok-key', legacy && 'tok-key--legacy')}>
      <span
        className={cn('tok-key__value', revealed && 'tok-key__value--full')}
        title={revealed ? undefined : shortKeyLabel(record)}
      >
        {revealed || shortKeyLabel(record)}
      </span>
      <button
        type='button'
        className='tok-key__copy'
        data-owns-chrome='true'
        aria-label={`${label} ${String(record.name || '')}`}
        title={
          legacy
            ? t('secret.legacy', {
                defaultValue: '旧密钥仅存摘要，无法显示全文',
              })
            : label
        }
        disabled={!available || busy}
        onClick={async (event) => {
          event.stopPropagation();
          setBusy(true);
          try {
            setCopied(await onCopy(record));
          } finally {
            setBusy(false);
          }
        }}
      >
        {copied ? <Check size={14} /> : <Copy size={14} />}
      </button>
    </span>
  );
}

export function CopyTokensModal({
  onOpenChange,
  open,
  selectedRows,
  tokens,
}: OpenChangeProps & {
  selectedRows: TokenRecord[];
  tokens: TokensQuery;
}) {
  const { t } = tokens;
  return (
    <Modal
      open={open}
      onOpenChange={onOpenChange}
      title={t('legacy.i18n.copy_token.c9bdcf3f41')}
      description={t('page.console.token.copySelectedDescription', {
        count: selectedRows.length,
      })}
      body={
        <div className='grid gap-2 sm:grid-cols-2'>
          <Button
            variant='secondary'
            onClick={async () => {
              await tokens.copySelected();
              onOpenChange(false);
            }}
          >
            Copy names
          </Button>
        </div>
      }
    />
  );
}

function RateLimitField({
  ceiling,
  field,
  form,
  label,
  t,
  value,
}: {
  ceiling?: number;
  field: 'rpm_limit' | 'tpm_limit';
  form: TokenForm;
  label: string;
  t: TFunction;
  value: number;
}) {
  const hasCeiling = typeof ceiling === 'number' && ceiling > 0;
  const inherits = value <= 0;
  const over = hasCeiling && value > ceiling;
  const percent =
    !hasCeiling || inherits
      ? 0
      : Math.min(100, Math.round((value / ceiling) * 100));
  const fill = over ? 'var(--ui-warning)' : 'var(--ui-accent)';
  const step = hasCeiling ? Math.max(1, Math.round(ceiling / 200)) : 1;
  const sliderValue = hasCeiling ? Math.min(ceiling, Math.max(0, value)) : 0;
  return (
    <div className='tokv2-f'>
      <label className='tokv2-f__label' htmlFor={`token-${field}`}>
        {label}
      </label>
      <Input
        id={`token-${field}`}
        min='0'
        placeholder='0'
        type='number'
        {...form.register(field)}
      />
      {hasCeiling ? (
        <div className='grid gap-1'>
          <input
            aria-label={label}
            className={`rl-slider${over ? ' rl-slider--over' : ''}`}
            max={ceiling}
            min={0}
            step={step}
            type='range'
            value={sliderValue}
            onChange={(event) =>
              form.setValue(field, Number(event.target.value), {
                shouldDirty: true,
              })
            }
            style={{
              background: `linear-gradient(to right, ${fill} 0 ${percent}%, var(--ui-bg-muted) ${percent}% 100%)`,
            }}
          />
          <span className='tokv2-hint'>
            {inherits
              ? t('page.console.token.rateLimit.inheritsPlan')
              : t('page.console.token.rateLimit.ofCeiling', {
                  ceiling: compactNumber(ceiling),
                  value: compactNumber(value),
                })}
          </span>
        </div>
      ) : null}
    </div>
  );
}

function RateLimitFields({
  ceiling: rateLimitCeiling,
  form,
  t,
  values,
}: {
  ceiling?: RateLimitCeiling | null;
  form: TokenForm;
  t: TFunction;
  values: TokenFormInput;
}) {
  const ceiling: RateLimitCeiling | null = rateLimitCeiling || null;
  const enabled = Boolean(values.rate_limits_enabled);
  const rpm = Math.max(0, Math.trunc(Number(values.rpm_limit) || 0));
  const tpm = Math.max(0, Math.trunc(Number(values.tpm_limit) || 0));

  const applyPreset = (fraction: number) => {
    if (!ceiling) {
      return;
    }
    const next = presetValues(ceiling, fraction);
    form.setValue('rpm_limit', next.rpm, { shouldDirty: true });
    form.setValue('tpm_limit', next.tpm, { shouldDirty: true });
  };

  const activePreset = ceiling
    ? RATE_LIMIT_PRESETS.find((preset) => {
        const next = presetValues(ceiling, preset.fraction);
        return rpm === next.rpm && tpm === next.tpm;
      })?.key
    : undefined;

  const overCeiling = Boolean(
    ceiling && (rpm > ceiling.rpm || tpm > ceiling.tpm),
  );

  return (
    <div className='tokv2-f'>
      {enabled ? (
        <>
          {ceiling ? (
            <div className='tokv2-row'>
              {RATE_LIMIT_PRESETS.map((preset) => (
                <button
                  key={preset.key}
                  type='button'
                  className={cn(
                    'tokv2-chip',
                    activePreset === preset.key && 'tokv2-chip--evi',
                  )}
                  onClick={() => applyPreset(preset.fraction)}
                >
                  {t(`page.console.token.rateLimit.preset.${preset.key}`)}
                </button>
              ))}
            </div>
          ) : null}
          <div className='tokv2-row tokv2-row--nowrap'>
            <div className='tokv2-row__grow'>
              <RateLimitField
                ceiling={ceiling?.rpm}
                field='rpm_limit'
                form={form}
                label={t('page.console.token.rateLimit.rpmLabel')}
                t={t}
                value={rpm}
              />
            </div>
            <div className='tokv2-row__grow'>
              <RateLimitField
                ceiling={ceiling?.tpm}
                field='tpm_limit'
                form={form}
                label={t('page.console.token.rateLimit.tpmLabel')}
                t={t}
                value={tpm}
              />
            </div>
          </div>
          {overCeiling ? (
            <FieldMessage error>
              {t('page.console.token.rateLimit.exceedsCeiling')}
            </FieldMessage>
          ) : null}
          <span className='tokv2-hint'>
            {t('page.console.token.rateLimit.hint')}
          </span>
          <span className='tokv2-hint'>
            {t('page.console.token.rateLimit.explain')}
          </span>
        </>
      ) : null}
    </div>
  );
}

const FAMILY_TO_MAKER: Record<TokenLaneVendorFamily, string> = {
  claude: 'anthropic',
  gemini: 'google',
  openai: 'openai',
};

/** The lane rows name the maker, then the family it serves. */
const FAMILY_TO_MAKER_LABEL: Record<TokenLaneVendorFamily, string> = {
  claude: 'Anthropic',
  gemini: 'Google',
  openai: 'OpenAI',
};
const FAMILY_SERIES: Record<TokenLaneVendorFamily, string> = {
  claude: 'Claude',
  gemini: 'Gemini',
  openai: 'GPT',
};

const pad2 = (n: number) => String(n).padStart(2, '0');
const usdText = (micro: unknown) =>
  '$' + microUSDToUSD(asMicroUSD(micro)).toFixed(2);
const dateTimeText = (seconds: number) => {
  const d = new Date(seconds * 1000);
  return `${formatExpiry(d)} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
};
const formatExpiry = (date: Date) =>
  `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`;

/** Fields that live behind 更多设置. A validation error on any of them has
 *  nowhere to render while the section is collapsed. */
const ADVANCED_FIELDS = new Set([
  'allow_ips',
  'ip_blacklist',
  'metadata',
  'rpm_limit',
  'tokenCount',
  'tpm_limit',
]);

/** One question in 更多设置: a title, a sentence saying what it is for, and
 *  the switch that turns it on. Closed, it costs one line; open, it shows only
 *  its own fields. Eight of these stacked read as a menu rather than a form. */
function MoreSection({
  children,
  control,
  hint,
  open = true,
  title,
}: {
  children?: React.ReactNode;
  control?: React.ReactNode;
  hint?: React.ReactNode;
  open?: boolean;
  title: React.ReactNode;
}) {
  return (
    <section className='tok-more__sec'>
      <div className='tok-more__head'>
        <b className='tok-more__title'>{title}</b>
        {hint ? <span className='tok-more__hint'>{hint}</span> : null}
        {control ? <span className='tok-more__switch'>{control}</span> : null}
      </div>
      {open ? <div className='tok-more__body'>{children}</div> : null}
    </section>
  );
}

/** Fields that answer one question count as one unsaved change. */
const DIRTY_GROUPS: Record<string, string> = {
  expired_time: 'expiry',
  expires_never: 'expiry',
  remain_quota: 'quota',
  unlimited_quota: 'quota',
};

export function TokenFormDrawer({
  editingToken,
  onDelete,
  onOpenChange,
  onSecretsCreated,
  open,
  tokens,
  team,
}: OpenChangeProps & {
  editingToken: TokenRecord | null;
  /** Offers 删除密钥 in the edit dialog. */
  onDelete?: (record: TokenRecord) => void;
  onSecretsCreated: (secrets: CreatedSecret[]) => void;
  tokens: TokenFormServices;
  team?: TeamTokenFormContext;
}) {
  const { t } = tokens;
  const isEdit = Boolean(editingToken?.id);
  const detailQuery = useTokenDetailQuery(
    editingToken?.id,
    open && isEdit && !team,
  );
  const editValues = team ? team.detailValues : detailQuery.data;
  const isTeam = Boolean(team);
  const defaultValues = useMemo(
    () => ({
      ...getDefaultTokenFormValues(),
      ...(isTeam ? { remain_quota: 20 } : {}),
    }),
    [isTeam],
  );
  const form = useForm<TokenFormInput, unknown, TokenFormData>({
    defaultValues: defaultValues as TokenFormInput,
    resolver: zodResolver(tokenFormSchema),
  });
  const values = form.watch();
  const [moreOpen, setMoreOpen] = useState(false);
  /* Closing with unsaved changes — 取消, 关闭, Escape, a tap outside or a
     swipe down — turns the footer into 「有 N 处修改还没保存」 instead. */
  const [discardAsk, setDiscardAsk] = useState(false);
  const [expiryChoice, setExpiryChoice] = useState<
    'never' | '30' | '90' | 'custom'
  >('never');
  /** A new Key's amount is a total, or a monthly or daily budget. */
  const [createPeriod, setCreatePeriod] = useState<'total' | 'month' | 'day'>(
    'total',
  );
  const setQuota = (amount: number) => {
    form.setValue('unlimited_quota', false, { shouldDirty: true });
    form.setValue('remain_quota', amount, { shouldDirty: true });
  };
  const chooseExpiry = (choice: 'never' | '30' | '90' | 'custom') => {
    setExpiryChoice(choice);
    if (choice === 'never') {
      setExpiryOffset(null);
    } else if (choice === 'custom') {
      form.setValue('expires_never', false, { shouldDirty: true });
    } else {
      setExpiryOffset(Number(choice));
    }
  };

  // The expiry segments belong to the create form; the edit form has its own
  // date field. Leaving a create-time "自定义" behind would make Save on an
  // unrelated edit fail against a control that is not even on screen.
  useEffect(() => {
    if (!open || isEdit) return;
    setExpiryChoice('never');
  }, [isEdit, open]);

  /* The Key the form was last filled from. A later refetch of the same Key
     (an invalidation elsewhere) must not wipe what is being typed. */
  const filledFor = useRef<string | null>(null);
  useEffect(() => {
    if (!open) {
      setDiscardAsk(false);
      filledFor.current = null;
      return;
    }
    if (isEdit && editValues) {
      const id = String(editingToken?.id ?? '');
      if (filledFor.current === id && form.formState.isDirty) return;
      filledFor.current = id;
      form.reset({
        ...defaultValues,
        ...editValues,
      } as TokenFormInput);
      setExpiryChoice(editValues.expires_never ? 'never' : 'custom');
      return;
    }
    if (!isEdit) {
      form.reset(defaultValues as TokenFormInput);
      setMoreOpen(false);
      setExpiryChoice('never');
      setCreatePeriod('total');
    }
  }, [defaultValues, editValues, editingToken?.id, form, isEdit, open]);

  const setExpiryOffset = (days: number | null) => {
    if (days === null) {
      form.setValue('expires_never', true, { shouldDirty: true });
      form.setValue('expired_time', null, { shouldDirty: true });
      return;
    }
    const next = new Date();
    next.setDate(next.getDate() + days);
    form.setValue('expires_never', false, { shouldDirty: true });
    form.setValue('expired_time', next, { shouldDirty: true });
  };

  const tokenLaneVendors = useTokenLaneVendors(tokens.vendorOptions.vendors);
  const allowedLaneVendorIds = useMemo(
    () =>
      new Set(
        tokenLaneVendors
          .map((vendor) => String(vendor.id || '').trim())
          .filter(Boolean),
      ),
    [tokenLaneVendors],
  );
  const submit = form.handleSubmit(
    async (formValues) => {
      // "自定义" with no date reaches the API as expired_time -1, i.e. a Key
      // that never expires — the opposite of what the form shows.
      if (
        expiryChoice === 'custom' &&
        !(formValues.expired_time instanceof Date)
      ) {
        setMoreOpen((current) => current);
        form.setError('expired_time', {
          type: 'manual',
          message: t('page.console.token.create.expiryRequired', {
            defaultValue: '选一个到期日期，或改回「永不过期」',
          }),
        });
        return;
      }
      let next = formValues;
      if (formValues.model_limits_enabled) {
        const limits = formValues.model_limits.map(String);
        const mode = limits.includes('*') ? 'except' : 'only';
        const reach = scopeReach(
          mode,
          limits,
          formValues.model_scope_vendors.map(String),
          tokens.modelOptions,
          tokens.vendorOptions.models,
        );
        if (reach === 0) {
          form.setError('model_limits', {
            type: 'manual',
            message: t('page.console.token.scope.emptyOnly', {
              defaultValue: '至少保留一个模型',
            }),
          });
          return;
        }
        // Switched on with nothing unticked is every model: save it as off.
        if (mode === 'except' && scopeNames(limits).length === 0) {
          next = { ...next, model_limits_enabled: false, model_limits: [] };
        }
      }
      /* Editing: 每天 or 每月 with no amount would save as no cap at all. */
      if (
        isEdit &&
        next.period_cap_period &&
        (Number(next.period_cap_usd) || 0) <= 0
      ) {
        form.setError('period_cap_usd', {
          type: 'manual',
          message: t('page.console.token.create.periodCapRequired', {
            defaultValue: '填一个大于 0 的金额',
          }),
        });
        return;
      }
      /* A monthly or daily budget is a period cap on a Key with no total. */
      if (
        !isEdit &&
        !team &&
        createPeriod !== 'total' &&
        !next.unlimited_quota
      ) {
        const cap = Number(next.remain_quota) || 0;
        if (cap <= 0) {
          form.setError('remain_quota', {
            type: 'manual',
            message: t('page.console.token.create.periodCapRequired', {
              defaultValue: '填一个大于 0 的金额',
            }),
          });
          return;
        }
        next = {
          ...next,
          period_cap_period: createPeriod,
          period_cap_usd: cap,
          unlimited_quota: true,
        };
      }
      await save(next);
    },
    (errors) => {
      // A field inside 更多设置 fails silently while the section is closed:
      // no message is mounted, and the button just looks broken.
      if (Object.keys(errors).some((name) => ADVANCED_FIELDS.has(name))) {
        setMoreOpen(true);
      }
    },
  );

  const save = async (formValues: TokenFormData) => {
    const submittedVendorGroups = (formValues.vendor_groups || {}) as Record<
      string,
      'stable' | 'agent'
    >;
    const allowedVendorGroups = Object.fromEntries(
      Object.entries(submittedVendorGroups).filter(
        ([vendorId, lane]) =>
          lane === 'agent' && allowedLaneVendorIds.has(vendorId),
      ),
    );
    if (team?.disabled) return;
    form.clearErrors('root');
    try {
      const result = await tokens.saveTokenMutation.mutateAsync({
        editingToken,
        values: {
          ...formValues,
          vendor_groups: allowedVendorGroups,
        },
      });
      if (!editingToken?.id && Array.isArray(result?.data)) {
        onSecretsCreated(result.data as CreatedSecret[]);
      }
      onOpenChange(false);
    } catch (error) {
      form.setError('root', {
        message: errorMessage(
          error,
          t('common.error', { defaultValue: '操作失败，请重试' }),
        ),
      });
    }
  };
  const vendorGroups = (values.vendor_groups || {}) as Record<
    string,
    'stable' | 'agent'
  >;
  const updateVendorGroup = (vendorId: string, lane: 'stable' | 'agent') => {
    const nextVendorGroups = { ...vendorGroups };
    if (lane === 'agent') {
      nextVendorGroups[vendorId] = 'agent';
    } else {
      delete nextVendorGroups[vendorId];
    }
    form.setValue('vendor_groups', nextVendorGroups, { shouldDirty: true });
  };

  const agentMakers = useMemo(() => {
    const set = new Set<string>();
    for (const vendor of tokenLaneVendors) {
      const vid = String(vendor.id || '').trim();
      if (vid && vendorGroups[vid] === 'agent') {
        set.add(FAMILY_TO_MAKER[vendor.laneFamily]);
      }
    }
    return set;
  }, [tokenLaneVendors, vendorGroups]);

  const rawLimits = (values.model_limits || []).map(String);
  const rawScopeVendors = (values.model_scope_vendors || []).map(String);
  const currentScopeMode: ScopeMode = scopeModeOf(
    Boolean(values.model_limits_enabled),
    rawLimits,
  );
  const scopeOpen = currentScopeMode !== 'all';
  /* New scopes exclude ("every model but these"), so models added later stay
     usable. A Key saved with an allowlist keeps it, even while switched off,
     so switching back on does not turn its picks into exclusions. */
  const restrictedMode: 'only' | 'except' =
    rawLimits.length > 0 && !rawLimits.includes('*') ? 'only' : 'except';
  const scopeTotal = tokens.modelOptions.length;
  const scopeReachCount = scopeReach(
    restrictedMode,
    rawLimits,
    rawScopeVendors,
    tokens.modelOptions,
    tokens.vendorOptions.models,
  );

  const toggleScopeOpen = (nextOpen: boolean) => {
    form.setValue('model_limits_enabled', nextOpen, { shouldDirty: true });
    if (nextOpen) {
      form.setValue(
        'model_limits',
        scopeLimits(restrictedMode, scopeNames(rawLimits)),
        { shouldDirty: true },
      );
    } else if (form.formState.errors.model_limits) {
      form.clearErrors('model_limits');
    }
  };

  const quotaDisplay = isEdit
    ? buildQuotaDisplay({
        remaining: usdToMicroUSD(Number(values.remain_quota) || 0),
        unlimited: Boolean(values.unlimited_quota),
        used: asMicroUSD(editingToken?.used_quota),
      })
    : null;
  const capSpent = Number(values.period_cap_spent_usd) || 0;

  /** One block per question, each closed until its switch is on. Nine open
   *  sections would be a second page; nine one-line headers is a menu. */
  const advanced = (
    <div className='tok-more'>
      <MoreSection
        title={t('page.console.token.form.rateLimitLabel', {
          defaultValue: '限流',
        })}
        hint={t('page.console.token.form.rateLimitSectionHint', {
          defaultValue: '不超过账户上限',
        })}
        control={
          <Controller
            control={form.control}
            name='rate_limits_enabled'
            render={({ field }) => (
              <Switch checked={field.value} onCheckedChange={field.onChange} />
            )}
          />
        }
        open={Boolean(values.rate_limits_enabled)}
      >
        <RateLimitFields
          ceiling={tokens.vendorOptions.rateLimitCeiling}
          form={form}
          t={t}
          values={values}
        />
      </MoreSection>

      <MoreSection
        title={t('page.console.token.form.usageAlert', {
          defaultValue: '用量提醒',
        })}
        hint={
          team
            ? t(
                values.unlimited_quota
                  ? 'projects.key.form.alertRequiresCap'
                  : 'projects.key.form.alertHint',
              )
            : t('page.console.token.form.usageAlertHint', {
                defaultValue: '用到设定比例时邮件提醒',
              })
        }
        control={
          <Switch
            checked={Number(values.usage_alert_percent) > 0}
            disabled={Boolean(team && values.unlimited_quota)}
            onCheckedChange={(next) =>
              form.setValue('usage_alert_percent', next ? 80 : 0, {
                shouldDirty: true,
              })
            }
          />
        }
        open={Number(values.usage_alert_percent) > 0}
      >
        <div className='tokv2-row'>
          <span className='tokv2-f__label'>
            {t('page.console.token.form.usageAlertAt', {
              defaultValue: '已用达到',
            })}
          </span>
          {[50, 80, 90].map((percent) => (
            <button
              key={percent}
              type='button'
              data-owns-chrome='true'
              aria-pressed={Number(values.usage_alert_percent) === percent}
              className={cn(
                'tokv2-chip',
                Number(values.usage_alert_percent) === percent &&
                  'tokv2-chip--evi',
              )}
              onClick={() =>
                form.setValue('usage_alert_percent', percent, {
                  shouldDirty: true,
                })
              }
            >
              {`${percent}%`}
            </button>
          ))}
        </div>
        <span className='tokv2-hint'>
          {team
            ? t('projects.key.form.alertNote')
            : t('page.console.token.form.usageAlertNote', {
                defaultValue: '每个阈值只发一次，加额度后重新计算。',
              })}
        </span>
      </MoreSection>

      <MoreSection
        title={t('page.console.token.form.ipAllowlist', {
          defaultValue: 'IP 白名单',
        })}
        hint={t('page.console.token.form.ipAllowlistHint', {
          defaultValue: '只有这些地址能用',
        })}
        control={
          <Controller
            control={form.control}
            name='ip_whitelist_enabled'
            render={({ field }) => (
              <Switch checked={field.value} onCheckedChange={field.onChange} />
            )}
          />
        }
        open={Boolean(values.ip_whitelist_enabled)}
      >
        <Textarea
          placeholder={t(
            'legacy.i18n.allowed_ips_one_per_line_not_filled_in_means_no_restrictions.5ca008f520',
          )}
          rows={3}
          {...form.register('allow_ips')}
        />
      </MoreSection>

      <MoreSection
        title={t('page.console.token.form.ipBlocklist', {
          defaultValue: 'IP 黑名单',
        })}
        hint={t('page.console.token.form.ipBlocklistHint', {
          defaultValue: '这些地址一律拒绝',
        })}
        control={
          <Controller
            control={form.control}
            name='ip_blacklist_enabled'
            render={({ field }) => (
              <Switch checked={field.value} onCheckedChange={field.onChange} />
            )}
          />
        }
        open={Boolean(values.ip_blacklist_enabled)}
      >
        <Textarea
          placeholder={t('legacy.i18n.banned_ips_one_per_line.49dde1bbd2')}
          rows={3}
          {...form.register('ip_blacklist')}
        />
      </MoreSection>

      <MoreSection
        title={t('page.console.token.decision.generation', {
          defaultValue: 'Automatic decision questions',
        })}
        hint={t('page.console.token.decision.help', {
          defaultValue:
            'Allows model + state requests. Question generation and the decision are billed separately; explicit questions always take precedence.',
        })}
        control={
          <Controller
            name='question_generation_enabled'
            control={form.control}
            render={({ field }) => (
              <Switch
                checked={field.value}
                onCheckedChange={field.onChange}
                aria-label={t('page.console.token.decision.generation', {
                  defaultValue: 'Automatic decision questions',
                })}
              />
            )}
          />
        }
        open={Boolean(values.question_generation_enabled)}
      >
        {values.question_generation_enabled && (
          <Input
            aria-label={t('page.console.token.decision.model', {
              defaultValue: 'Question generation model',
            })}
            placeholder='gpt-6-luna'
            {...form.register('question_generation_model')}
          />
        )}
      </MoreSection>

      <MoreSection
        title={t('page.console.token.form.note', { defaultValue: '备注' })}
      >
        <Input
          placeholder={t('page.console.token.form.notePlaceholder', {
            defaultValue: '例如：我的 Mac 上的 Claude Code',
          })}
          {...form.register('note')}
        />
      </MoreSection>

      {!isEdit && !team ? (
        <MoreSection title={t('legacy.i18n.new_quantity.0859dc5a65')}>
          <Input
            aria-describedby={
              form.formState.errors.tokenCount ? 'token-count-error' : undefined
            }
            aria-label={t('legacy.i18n.new_quantity.0859dc5a65')}
            error={Boolean(form.formState.errors.tokenCount)}
            min='1'
            type='number'
            {...form.register('tokenCount')}
          />
          <FieldMessage error id='token-count-error'>
            {String(form.formState.errors.tokenCount?.message || '')}
          </FieldMessage>
        </MoreSection>
      ) : null}
    </div>
  );

  /* What the reader changed, one entry per question (额度 is two fields). */
  const dirty = new Set(
    Object.keys(form.formState.dirtyFields).map(
      (name) => DIRTY_GROUPS[name] ?? name,
    ),
  );
  const changedTag = (group: string) =>
    isEdit && dirty.has(group) ? (
      <span className='tok-create__changed'>
        {t('page.console.token.form.changed')}
      </span>
    ) : null;
  const requestClose = () => {
    if (dirty.size && !tokens.saveTokenMutation.isPending) {
      setDiscardAsk(true);
      return;
    }
    onOpenChange(false);
  };
  /* After a failed submit, one line at the top says how many fields need
     work; the form has already scrolled to and focused the first. */
  const errorCount = Object.keys(form.formState.errors).filter(
    (name) => name !== 'root',
  ).length;
  const loadingDetails = isEdit && !team && !editValues;
  /* An edit opens on its loading line, where the dialog finds no field to
     focus. Once the settings arrive, the name takes focus, unless the reader
     is already in a field or on a touch screen, where it would raise the
     keyboard. */
  const wasLoading = useRef(loadingDetails);
  useEffect(() => {
    const was = wasLoading.current;
    wasLoading.current = loadingDetails;
    if (!open || !was || loadingDetails) return;
    if (window.matchMedia('(pointer: coarse)').matches) return;
    // Without a field the dialog focused itself or its first button.
    const active = document.activeElement;
    if (
      active &&
      active !== document.body &&
      (!active.closest('.lazu-modal-content') ||
        active.matches('input, select, textarea, [contenteditable="true"]'))
    )
      return;
    document.getElementById('token-name')?.focus();
  }, [loadingDetails, open]);

  const narrow = useIsMobile();
  const [scopeShown, setScopeShown] = useState(false);
  const statusBadge =
    isEdit && editingToken ? (
      <span className='tok-dlg-status'>
        {tokenStatusCode(editingToken) === 1
          ? t('page.console.token.status.active', { defaultValue: '启用中' })
          : tokenStatus(tokenStatusCode(editingToken), t).label}
      </span>
    ) : null;
  const personal = !team;
  const editLayout = isEdit && personal;

  const label = (
    text: React.ReactNode,
    aside?: React.ReactNode,
    id?: string,
  ) => (
    <div className='tok-f__head'>
      <span className='tok-f__label' id={id}>
        {text}
      </span>
      {aside ? <span className='tok-f__aside'>{aside}</span> : null}
    </div>
  );

  const seg = <V extends string>(
    options: ReadonlyArray<readonly [V, React.ReactNode, boolean?]>,
    value: V,
    onPick: (next: V) => void,
    ariaLabel: string,
    className?: string,
  ) => (
    <div
      className={cn('tokv2-seg', className)}
      role='radiogroup'
      aria-label={ariaLabel}
    >
      {options.map(([option, text, disabled]) => (
        <button
          key={option || 'none'}
          type='button'
          role='radio'
          aria-checked={value === option}
          data-owns-chrome='true'
          disabled={disabled}
          className={cn('tokv2-seg__btn', value === option && 'is-on')}
          onClick={() => onPick(option)}
        >
          {text}
        </button>
      ))}
    </div>
  );

  const chip = (
    key: string,
    text: React.ReactNode,
    active: boolean,
    onClick: () => void,
  ) => (
    <button
      key={key}
      type='button'
      data-owns-chrome='true'
      aria-pressed={active}
      className={cn('tokv2-chip', active && 'tokv2-chip--evi')}
      onClick={onClick}
    >
      {text}
    </button>
  );

  const moneyInput = (
    id: string,
    name: 'remain_quota' | 'period_cap_usd',
    disabled: boolean,
  ) => (
    <div className='tok-create__money'>
      <span aria-hidden='true'>$</span>
      <Input
        id={id}
        min='0'
        step='any'
        type='number'
        disabled={disabled}
        {...form.register(name)}
      />
    </div>
  );

  const unlimitedText = t('page.console.token.create.unlimited', {
    defaultValue: '不限',
  });
  const toggleUnlimited = () => {
    form.setValue('unlimited_quota', !values.unlimited_quota, {
      shouldDirty: true,
    });
    if (team && !values.unlimited_quota)
      form.setValue('usage_alert_percent', 0, { shouldDirty: true });
  };

  const nameLength = String(values.name || '').length;
  const nameField = (
    <div className='tok-f'>
      {label(
        <label htmlFor='token-name'>{t('legacy.i18n.name.1be7ae4fc2')}</label>,
        changedTag('name') ?? (narrow && editLayout ? statusBadge : null),
      )}
      <div className='tok-f__name'>
        <Input
          aria-describedby={
            form.formState.errors.name ? 'token-name-error' : undefined
          }
          error={Boolean(form.formState.errors.name)}
          id='token-name'
          maxLength={30}
          placeholder={
            team
              ? t('projects.key.form.namePlaceholder')
              : t('page.console.token.create.namePlaceholder', {
                  defaultValue: '例如 claude-code',
                })
          }
          {...form.register('name')}
        />
        {isEdit ? null : (
          <span className='tok-f__count' aria-hidden='true'>
            {`${nameLength} / 30`}
          </span>
        )}
      </div>
      <FieldMessage error id='token-name-error'>
        {form.formState.errors.name
          ? t('legacy.i18n.please_enter_a_name.c2afb255a5')
          : ''}
      </FieldMessage>
    </div>
  );

  /* A new Key: one amount, read as a total, a monthly or a daily budget. */
  const createQuotaField = (
    <div className='tok-f'>
      {label(
        <label htmlFor='token-quota'>
          {t('page.console.token.create.quotaPeriod', {
            defaultValue: '额度与周期',
          })}
        </label>,
      )}
      <div className='tok-f__quota'>
        {moneyInput(
          'token-quota',
          'remain_quota',
          Boolean(values.unlimited_quota),
        )}
        {seg(
          [
            [
              'total',
              t('page.console.token.quota.total', { defaultValue: '总额' }),
              Boolean(values.unlimited_quota),
            ],
            [
              'month',
              t('page.console.token.quota.monthly', { defaultValue: '每月' }),
              Boolean(values.unlimited_quota),
            ],
            [
              'day',
              t('page.console.token.quota.daily', { defaultValue: '每天' }),
              Boolean(values.unlimited_quota),
            ],
          ] as const,
          createPeriod,
          setCreatePeriod,
          t('page.console.token.create.quotaPeriod', {
            defaultValue: '额度与周期',
          }),
        )}
        <div className='tok-create__presets'>
          {[10, 50, 100].map((amount) =>
            chip(
              String(amount),
              `$${amount}`,
              !values.unlimited_quota && Number(values.remain_quota) === amount,
              () => setQuota(amount),
            ),
          )}
          {chip(
            'unlimited',
            unlimitedText,
            Boolean(values.unlimited_quota),
            toggleUnlimited,
          )}
        </div>
      </div>
      <FieldMessage error>
        {String(form.formState.errors.remain_quota?.message || '')}
      </FieldMessage>
    </div>
  );

  /* A team member's Key keeps its monthly budget field. */
  const teamQuotaField = (
    <div className='tok-f'>
      {label(
        <label htmlFor='token-quota'>
          {t('projects.key.form.monthlyCap')}
          {changedTag('quota')}
        </label>,
      )}
      <div className='tok-f__quota'>
        {moneyInput(
          'token-quota',
          'remain_quota',
          Boolean(values.unlimited_quota),
        )}
        <div className='tok-create__presets'>
          {[20, 50, 100].map((amount) =>
            chip(
              String(amount),
              `$${amount}`,
              !values.unlimited_quota && Number(values.remain_quota) === amount,
              () => setQuota(amount),
            ),
          )}
          {chip(
            'unlimited',
            unlimitedText,
            Boolean(values.unlimited_quota),
            toggleUnlimited,
          )}
        </div>
      </div>
      <span className='tok-create__hint'>
        {t('projects.key.form.budgetHint')}
      </span>
    </div>
  );

  const totalField = (
    <div className='tok-f'>
      {label(
        <label htmlFor='token-quota'>
          {t('page.console.token.form.remainingTotal', {
            defaultValue: '剩余总额度',
          })}
          {changedTag('quota')}
        </label>,
        quotaDisplay ? (
          <span className='tok-f__mono'>
            {t('page.console.token.form.usedEver', {
              defaultValue: '历史已用 {{used}}',
              used: usdText(quotaDisplay.used),
            })}
          </span>
        ) : null,
      )}
      <div className='tok-f__quota'>
        {moneyInput(
          'token-quota',
          'remain_quota',
          Boolean(values.unlimited_quota),
        )}
        <div className='tok-create__presets'>
          {[50, 100].map((amount) =>
            chip(String(amount), `+$${amount}`, false, () =>
              setQuota(
                Math.round(
                  ((Number(values.remain_quota) || 0) + amount) * 1e6,
                ) / 1e6,
              ),
            ),
          )}
          {chip(
            'unlimited',
            unlimitedText,
            Boolean(values.unlimited_quota),
            toggleUnlimited,
          )}
        </div>
      </div>
    </div>
  );

  const capSpentText =
    values.period_cap_period === 'day'
      ? t('page.console.token.form.capSpentDay', {
          defaultValue: '今天已用 ${{spent}}',
          spent: capSpent.toFixed(2),
        })
      : t('page.console.token.form.capSpentMonth', {
          defaultValue: '本月已用 ${{spent}}',
          spent: capSpent.toFixed(2),
        });
  const capLimit = Number(values.period_cap_usd) || 0;
  const capField = (
    <div className='tok-f'>
      {label(
        <label htmlFor='token-cap'>
          {t('page.console.token.form.periodCap', { defaultValue: '周期上限' })}
          {changedTag('period_cap_usd') ?? changedTag('period_cap_period')}
        </label>,
        values.period_cap_period ? (
          <span className='tok-f__mono'>
            {narrow ? `$${capSpent.toFixed(2)} / $${capLimit}` : capSpentText}
          </span>
        ) : null,
      )}
      <div className='tok-f__quota tok-f__quota--cap'>
        {moneyInput('token-cap', 'period_cap_usd', !values.period_cap_period)}
        {seg(
          [
            [
              'day',
              t('page.console.token.form.perDay', { defaultValue: '每天' }),
            ],
            [
              'month',
              t('page.console.token.form.perMonth', { defaultValue: '每月' }),
            ],
            ['', unlimitedText],
          ] as const,
          (values.period_cap_period || '') as '' | 'day' | 'month',
          (period) =>
            form.setValue('period_cap_period', period, { shouldDirty: true }),
          t('page.console.token.form.periodCap', { defaultValue: '周期上限' }),
          'tok-f__grow',
        )}
      </div>
      <FieldMessage error>
        {String(form.formState.errors.period_cap_usd?.message || '')}
      </FieldMessage>
    </div>
  );

  const expiryDate =
    values.expired_time instanceof Date ? values.expired_time : undefined;
  const datePicker = (
    <Controller
      control={form.control}
      name='expired_time'
      render={({ field }) => (
        <DatePicker
          className={editLayout ? 'tok-f__date' : undefined}
          clearable={false}
          format={(date) =>
            `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
          }
          value={field.value instanceof Date ? field.value : undefined}
          onChange={(date?: Date) => {
            form.clearErrors('expired_time');
            form.setValue('expires_never', !date);
            field.onChange(date || null);
          }}
        />
      )}
    />
  );
  const expiryField = (
    <div className='tok-f'>
      {label(
        <>
          {t('page.console.token.column.expires', { defaultValue: '过期时间' })}
          {changedTag('expiry')}
        </>,
        editLayout && expiryChoice !== 'never'
          ? expiryChoice === 'custom'
            ? datePicker
            : expiryDate
              ? formatExpiry(expiryDate)
              : null
          : null,
        'token-expiry-label',
      )}
      {seg(
        [
          [
            'never',
            t('page.console.token.expiry.never', { defaultValue: '不过期' }),
          ],
          [
            '30',
            t('page.console.token.create.days', {
              count: 30,
              defaultValue: '{{count}} 天',
            }),
          ],
          [
            '90',
            t('page.console.token.create.days', {
              count: 90,
              defaultValue: '{{count}} 天',
            }),
          ],
          [
            'custom',
            editLayout
              ? t('page.console.token.create.custom', {
                  defaultValue: '自定义',
                })
              : t('page.console.token.create.customDate', {
                  defaultValue: '自定义日期',
                }),
          ],
        ] as const,
        expiryChoice,
        chooseExpiry,
        t('page.console.token.column.expires', { defaultValue: '过期时间' }),
        'tok-f__fill',
      )}
      {!editLayout && expiryChoice === 'custom' ? datePicker : null}
      <FieldMessage error>
        {String(form.formState.errors.expired_time?.message || '')}
      </FieldMessage>
    </div>
  );

  const effortCeiling = team?.memberEffortCap;
  const effortValue = lowerEffortCap(
    String(values.reasoning_effort_cap || ''),
    effortCeiling,
  );
  const effortField = (
    <div className='tok-f'>
      {label(
        t('page.console.token.create.effortCap', {
          defaultValue: 'Reasoning effort 上限',
        }),
        team && effortRank(effortCeiling) < EFFORT_LEVELS.length - 1
          ? t('page.console.token.create.effortMemberCap', {
              defaultValue: '{{name}} 的上限 ≤ {{cap}}',
              name: team.memberName ?? '',
              cap: effortCeiling,
            })
          : null,
      )}
      {/* "max" caps nothing and is stored as "", so 不限 stands for it. */}
      {seg(
        [
          [
            '',
            unlimitedText,
            effortRank(effortCeiling) < EFFORT_LEVELS.length - 1,
          ],
          ...EFFORT_LEVELS.slice(0, -1).map(
            (level) =>
              [
                level,
                level,
                effortRank(level) > effortRank(effortCeiling),
              ] as const,
          ),
        ],
        effortValue as string,
        (next) =>
          form.setValue('reasoning_effort_cap', next, { shouldDirty: true }),
        t('page.console.token.create.effortCap', {
          defaultValue: 'Reasoning effort 上限',
        }),
        'tok-f__fill tok-f__effort',
      )}
    </div>
  );

  const laneText = (lane: 'stable' | 'agent', short: boolean) =>
    lane === 'stable'
      ? t('page.console.token.form.laneStable', { defaultValue: '稳定' })
      : short
        ? 'Agent'
        : t('page.console.token.form.laneAgent', {
            defaultValue: 'Agent 专线',
          });
  const lanesField = tokenLaneVendors.length ? (
    <div className='tok-f'>
      {label(
        editLayout && !narrow
          ? t('page.console.token.form.lanesByVendor', {
              defaultValue: '按厂商线路',
            })
          : t('page.console.token.form.defaultLane', {
              defaultValue: '默认线路',
            }),
        team ? t('projects.key.form.laneHint') : null,
      )}
      <div
        className={cn('tok-lanes', editLayout && !narrow && 'tok-lanes--cards')}
      >
        {tokenLaneVendors.map((vendor) => {
          const vendorId = String(vendor.id);
          const lane = vendorGroups[vendorId] || 'stable';
          const maker = FAMILY_TO_MAKER_LABEL[vendor.laneFamily];
          return (
            <div className='tok-lane' key={vendorId}>
              <span className='tok-lane__name'>
                <b>{maker}</b>
                {editLayout ? null : (
                  <span>
                    {t('page.console.token.form.laneSeries', {
                      defaultValue: '{{family}} 系列',
                      family: FAMILY_SERIES[vendor.laneFamily],
                    })}
                  </span>
                )}
              </span>
              {seg(
                (['stable', 'agent'] as const).map(
                  (value) =>
                    [value, laneText(value, editLayout && !narrow)] as const,
                ),
                lane,
                (value) => updateVendorGroup(vendorId, value),
                maker,
              )}
            </div>
          );
        })}
      </div>
    </div>
  ) : null;

  const scopeTable = (
    <ModelScopeTable
      agentMakers={agentMakers}
      facts={tokens.vendorOptions.models}
      hideModes={!editLayout}
      invalid={Boolean(form.formState.errors.model_limits)}
      limits={rawLimits}
      mode={editLayout ? currentScopeMode : restrictedMode}
      models={tokens.modelOptions}
      t={t}
      vendors={rawScopeVendors}
      onChange={(next) => {
        form.setValue('model_limits_enabled', next.mode !== 'all', {
          shouldDirty: true,
        });
        form.setValue('model_limits', next.limits, { shouldDirty: true });
        form.setValue('model_scope_vendors', next.vendors, {
          shouldDirty: true,
        });
        if (form.formState.errors.model_limits) {
          void form.trigger('model_limits');
        }
      }}
    />
  );

  /* 更多设置's one-line summary: what each question is set to. */
  const ipOn = Boolean(
    values.ip_whitelist_enabled || values.ip_blacklist_enabled,
  );
  const alertPercent = Number(values.usage_alert_percent) || 0;
  const moreSummary = isEdit
    ? [
        alertPercent > 0
          ? t('page.console.token.more.alertOn', {
              defaultValue: '用量提醒已开 ({{percent}}%)',
              percent: alertPercent,
            })
          : t('page.console.token.more.alertOff', {
              defaultValue: '用量提醒未开',
            }),
        values.rate_limits_enabled
          ? t('page.console.token.more.rateOn', { defaultValue: '限流已开' })
          : t('page.console.token.more.rateOff', { defaultValue: '限流未开' }),
        ipOn
          ? t('page.console.token.more.ipOn', { defaultValue: 'IP 限制已开' })
          : t('page.console.token.more.ip', { defaultValue: 'IP 白/黑名单' }),
        t('page.console.token.form.note', { defaultValue: '备注' }),
      ].join(' · ')
    : t('page.console.token.more.summary', {
        defaultValue: 'Reasoning effort · 限流 · 用量提醒 · IP 限制 · 备注',
      });

  const moreRow = (title: React.ReactNode, summary: React.ReactNode) => (
    <button
      type='button'
      data-owns-chrome='true'
      className={cn('tok-row', moreOpen && 'is-open')}
      aria-expanded={moreOpen}
      aria-controls='token-create-advanced'
      aria-labelledby='token-more-title'
      aria-describedby={summary ? 'token-more-summary' : undefined}
      onClick={() => setMoreOpen((current) => !current)}
    >
      <span className='tok-row__text'>
        <b id='token-more-title'>{title}</b>
        <span id='token-more-summary'>{summary}</span>
      </span>
      <span className='tok-row__end'>
        {moreOpen
          ? t('page.console.token.more.collapse', { defaultValue: '收起' })
          : t('page.console.token.more.expand', { defaultValue: '展开' })}
        <ChevronDown
          size={14}
          aria-hidden='true'
          className={cn('tok-row__chev', moreOpen && 'is-open')}
        />
      </span>
    </button>
  );
  const moreBody = (extra?: React.ReactNode) => (
    <div
      className={cn('tok-collapse', moreOpen && 'is-open')}
      id='token-create-advanced'
    >
      <div className='tok-collapse__inner'>
        <div className='tok-group__more'>
          {extra}
          {advanced}
        </div>
      </div>
    </div>
  );
  const moreTitle = t('page.console.token.create.more', {
    defaultValue: '更多设置',
  });

  /* The create dialog and a team member's Key: the scope behind a switch and
     更多设置 under it, in one card. */
  const scopeSwitchRow = (
    <div className='tok-row tok-row--static'>
      <span className='tok-row__text'>
        <b>
          {t('page.console.token.column.modelScope', {
            defaultValue: '模型范围',
          })}
        </b>
      </span>
      <span className='tok-row__end'>
        <span>
          {scopeOpen
            ? t('page.console.token.scope.captionReach', {
                count: scopeReachCount,
                total: scopeTotal,
                defaultValue: '可用 {{count}} / {{total}}',
              })
            : t('page.console.token.form.allModels', {
                defaultValue: '全部模型',
              })}
        </span>
        <Switch
          aria-label={t('page.console.token.column.modelScope', {
            defaultValue: '模型范围',
          })}
          checked={scopeOpen}
          onCheckedChange={toggleScopeOpen}
        />
      </span>
    </div>
  );

  const scopeSummary =
    currentScopeMode === 'all'
      ? t('page.console.token.form.allModels', { defaultValue: '全部模型' })
      : currentScopeMode === 'only'
        ? t('page.console.token.scope.summaryOnly', {
            count: scopeReach(
              'only',
              rawLimits,
              rawScopeVendors,
              tokens.modelOptions,
              tokens.vendorOptions.models,
            ),
            defaultValue: '只允许 · {{count}} 个',
          })
        : t('page.console.token.scope.summaryExcept', {
            count: scopeNames(rawLimits).length,
            defaultValue: '全部除了 · {{count}} 个',
          });

  const deleteButton =
    editLayout && onDelete && editingToken ? (
      <button
        type='button'
        className='tok-delete'
        data-owns-chrome='true'
        onClick={() => {
          onOpenChange(false);
          onDelete(editingToken);
        }}
      >
        {narrow
          ? t('page.console.token.form.deleteThis', {
              defaultValue: '删除此密钥',
            })
          : t('page.console.token.form.delete', { defaultValue: '删除密钥' })}
      </button>
    ) : null;

  const formBody = (
    <form
      className={cn(
        'tok-create tok-form',
        editLayout && !narrow && 'tok-form--grid',
      )}
      id='token-form'
      onSubmit={submit}
    >
      {team?.content}
      {form.formState.submitCount > 0 && errorCount > 0 ? (
        <div className='tok-create__errors' role='alert'>
          <CircleAlert aria-hidden='true' size={15} />
          {t('page.console.token.form.errorSummary', { count: errorCount })}
        </div>
      ) : null}
      {editLayout && narrow ? (
        <>
          {nameField}
          {capField}
          {expiryField}
          {lanesField}
          <div className='tok-group'>
            <button
              type='button'
              data-owns-chrome='true'
              className={cn('tok-row', scopeShown && 'is-open')}
              aria-expanded={scopeShown}
              onClick={() => setScopeShown((shown) => !shown)}
            >
              <span className='tok-row__text'>
                <b>
                  {t('page.console.token.column.modelScope', {
                    defaultValue: '模型范围',
                  })}
                </b>
                <span>{scopeSummary}</span>
              </span>
              <span className='tok-row__end'>
                {t('page.console.token.scope.choose', { defaultValue: '选择' })}
                <ChevronRight size={14} aria-hidden='true' />
              </span>
            </button>
            {scopeShown ? scopeTable : null}
            {moreRow(
              t('page.console.token.more.effortAndMore', {
                defaultValue: 'Reasoning effort 与高级设置',
              }),
              [
                t('page.console.token.more.effortShort', {
                  defaultValue: '上限 {{cap}}',
                  cap: effortValue || unlimitedText,
                }),
                alertPercent > 0
                  ? t('page.console.token.more.alertShort', {
                      defaultValue: '用量提醒 {{percent}}%',
                      percent: alertPercent,
                    })
                  : null,
              ]
                .filter(Boolean)
                .join(' · '),
            )}
            {moreBody(
              <>
                {totalField}
                {effortField}
              </>,
            )}
          </div>
          {deleteButton}
        </>
      ) : editLayout ? (
        <>
          <div className='tok-form__pair'>
            {nameField}
            {expiryField}
          </div>
          <div className='tok-form__pair'>
            {totalField}
            {capField}
          </div>
          {effortField}
          {lanesField}
          {scopeTable}
          <div className='tok-group'>
            {moreRow(moreTitle, moreSummary)}
            {moreBody()}
          </div>
        </>
      ) : (
        <>
          {nameField}
          {team ? teamQuotaField : createQuotaField}
          {expiryField}
          {team ? effortField : null}
          {lanesField}
          <div className='tok-group'>
            {scopeSwitchRow}
            <div className={cn('tok-collapse', scopeOpen && 'is-open')}>
              <div className='tok-collapse__inner'>{scopeTable}</div>
            </div>
            {moreRow(moreTitle, team ? null : moreSummary)}
            {moreBody(team ? null : effortField)}
          </div>
        </>
      )}
      <FieldMessage error>{form.formState.errors.root?.message}</FieldMessage>
    </form>
  );

  const lastUsedAt = Number(editingToken?.last_used_at) || 0;
  const usedLine = editLayout
    ? [
        values.period_cap_period && capLimit > 0
          ? `${capSpentText} / $${capLimit}`
          : quotaDisplay
            ? t('page.console.token.form.quotaUsedHint', {
                defaultValue: '已用 {{used}}',
                used: formatMoney(quotaDisplay.used),
              })
            : '',
        lastUsedAt > 0
          ? t('page.console.token.form.lastUsed', {
              defaultValue: '最近使用 {{when}}',
              when: dateTimeText(lastUsedAt),
            })
          : '',
      ]
        .filter(Boolean)
        .join(' · ')
    : '';

  return (
    <Modal
      busy={tokens.saveTokenMutation.isPending}
      open={open}
      onOpenChange={(next, details) => {
        if (!next && dirty.size && !discardAsk) {
          details.cancel();
          setDiscardAsk(true);
          return;
        }
        onOpenChange(next);
      }}
      sheet='full'
      className={cn(
        'tok-create-modal',
        isEdit && 'tok-create-modal--edit',
        team && 'tok-create-modal--team',
      )}
      title={
        editLayout ? (
          <span className='tok-dlg-title'>
            <span>
              {t('page.console.token.form.editTitleShort', {
                defaultValue: '编辑 API Key',
              })}
            </span>
            {narrow ? null : (
              <span className='tok-dlg-title__key'>
                {editingToken ? shortKeyLabel(editingToken) : ''}
              </span>
            )}
            {narrow ? null : statusBadge}
          </span>
        ) : isEdit ? (
          t('page.console.token.form.editTitle', {
            defaultValue: '编辑密钥 · {{name}}',
            name: String(editingToken?.name || ''),
          })
        ) : team ? (
          t('page.console.token.form.createTitle', { defaultValue: '创建密钥' })
        ) : (
          t('page.console.token.form.createApiKey', {
            defaultValue: '创建 API Key',
          })
        )
      }
      description={
        editLayout && editingToken ? (
          <span className='tok-dlg-sub'>
            {narrow
              ? [
                  shortKeyLabel(editingToken),
                  values.period_cap_period ? capSpentText : '',
                ]
                  .filter(Boolean)
                  .join(' · ')
              : usedLine}
          </span>
        ) : undefined
      }
      body={
        team && isEdit && !editValues ? (
          <>
            {team.content}
            <PendingBlock height={420} />
          </>
        ) : loadingDetails ? (
          <p className='tok-create__loading' role='status'>
            {t('page.console.token.form.loadingDetails')}
          </p>
        ) : (
          formBody
        )
      }
      footer={
        discardAsk ? (
          <div className='tok-modal-foot tok-modal-foot--discard'>
            <span className='tok-modal-foot__hint' role='status'>
              {t('page.console.token.form.unsaved', { count: dirty.size })}
            </span>
            <Button
              type='button'
              variant='secondary'
              onClick={() => setDiscardAsk(false)}
            >
              {t('page.console.token.form.keepEditing')}
            </Button>
            <Button
              type='button'
              variant='danger'
              onClick={() => {
                setDiscardAsk(false);
                onOpenChange(false);
              }}
            >
              {t('page.console.token.form.discard')}
            </Button>
          </div>
        ) : (
          <div className='tok-modal-foot'>
            {!narrow ? deleteButton : null}
            {!isEdit && team ? (
              <span className='tok-modal-foot__hint'>{team.countLabel}</span>
            ) : null}
            <Button
              type='button'
              variant='secondary'
              disabled={tokens.saveTokenMutation.isPending}
              onClick={() => {
                if (team && !isEdit) {
                  form.reset(defaultValues as TokenFormInput);
                  setMoreOpen(false);
                  setExpiryChoice('never');
                } else requestClose();
              }}
            >
              {team && !isEdit
                ? t('projects.key.form.reset')
                : t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button
              disabled={team?.disabled || loadingDetails}
              form='token-form'
              variant='primary'
              loading={
                tokens.saveTokenMutation.isPending ||
                (isEdit && detailQuery.isFetching)
              }
              type='submit'
            >
              {isEdit
                ? t('page.console.token.form.saveChanges', {
                    defaultValue: '保存更改',
                  })
                : team
                  ? t('page.console.token.form.createTitle', {
                      defaultValue: '创建密钥',
                    })
                  : t('page.console.token.create.submitConnect', {
                      defaultValue: '创建并接入',
                    })}
            </Button>
          </div>
        )
      }
    />
  );
}

export function FluentPrefillModal({
  onOpenChange,
  open,
  prefillKey,
  tokens,
}: OpenChangeProps & { prefillKey: string; tokens: TokensQuery }) {
  const { t } = tokens;
  const [selectedModel, setSelectedModel] = useState('');

  const sendToFluent = () => {
    const container = document.getElementById('fluent-lazu-container');
    if (!container) {
      return;
    }
    if (!selectedModel) {
      return;
    }
    const status = localStorage.getItem('status');
    let serverAddress = '';
    if (status) {
      try {
        const parsed: unknown = JSON.parse(status);
        serverAddress =
          parsed &&
          typeof parsed === 'object' &&
          typeof (parsed as Record<string, unknown>).server_address === 'string'
            ? String((parsed as Record<string, unknown>).server_address)
            : '';
      } catch {
        serverAddress = '';
      }
    }
    if (!serverAddress) {
      serverAddress = window.location.origin;
    }
    const fallback = tokens.selectedRows[0] || tokens.tokens[0];
    const apiKey = prefillKey || fallback?.key;
    if (!apiKey) {
      return;
    }
    container.dispatchEvent(
      new CustomEvent('fluent:prefill', {
        detail: {
          apiKey: formatTokenKey(apiKey),
          baseUrl: serverAddress,
          id: 'lazu',
          model: selectedModel,
        },
      }),
    );
    onOpenChange(false);
  };

  return (
    <Modal
      open={open}
      onOpenChange={onOpenChange}
      title={t('legacy.i18n.fluentread_smooth_reading_detected.c6986ba698')}
      description={t(
        'legacy.i18n.after_selecting_a_model_you_can_fill_the_current_selected_token.3995686dca',
      )}
      body={
        <div className='tokv2-f'>
          <label className='tokv2-f__label'>
            {t('legacy.i18n.please_select_model.7330bf2340')}
          </label>
          <Select value={selectedModel} onValueChange={setSelectedModel}>
            {tokens.modelOptions.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </Select>
        </div>
      }
      footer={
        <div className='flex justify-end gap-2'>
          <Button variant='secondary' onClick={() => onOpenChange(false)}>
            {t('legacy.i18n.close.6c14bd7f6f')}
          </Button>
          <Button
            variant='primary'
            disabled={!selectedModel}
            onClick={sendToFluent}
          >
            {t('legacy.i18n.one_click_fill_to_fluentread.dc147b69cd')}
          </Button>
        </div>
      }
    />
  );
}
