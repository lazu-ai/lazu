import { zodResolver } from '@hookform/resolvers/zod';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronRight, Lock, Plus, SlidersHorizontal, X } from 'lucide-react';
import {
  useCallback,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import { useSettingsSaveGroup } from './headerActions';
import { readSettingInvalid } from './settingInvalid';
import { LegalDocumentPreview } from '../../components/common/DocumentRenderer/LegalDocument';
import { Button } from '../../components/ui/button';
import { FieldMessage, Label } from '../../components/ui/field';
import { Input } from '../../components/ui/input';
import { Modal } from '../../components/ui/modal';
import { Select, SelectItem } from '../../components/ui/select';
import { Switch } from '../../components/ui/switch';
import { Textarea } from '../../components/ui/textarea';
import { notify } from '../../components/ui/toast';
import { API, toBoolean } from '../../helpers';
import { sanitizeMarkup } from '../../helpers/sanitize';
import { showWarning } from '../../helpers/utils';
import '../../components/common/DocumentRenderer/legal-document.css';
import '../../styles/settings-surface.css';
import { apiErrorHandlerWith, unwrap } from '../../lib/api-error';
import { cn } from '../../lib/cn';
import { queryKeys } from '../../lib/query-keys';

/** A control that shares a row or modal with its siblings. */
export type SettingPart = {
  key: string;
  kind: 'boolean' | 'number' | 'text';
  /** Short connective label shown before the control or above its modal input. */
  lead?: string;
  prefix?: string;
  unit?: string;
  width?: 'xs' | 'sm' | 'md' | 'token';
};

/** One column of a structured setting — a safety rule, version override, header. */
export type SettingColumn = {
  key: string;
  kind: 'number' | 'select' | 'text';
  label: string;
  options?: Array<{ label: string; value: string }>;
  placeholder?: string;
  /** Fixed rows keep their key; only their values are editable. */
  readOnlyOnFixedRows?: boolean;
  width?: 'sm' | 'md' | 'lg';
};

/** One localized document behind a single row of language pills. */
export type SettingDoc = {
  key: string;
  label: string;
};

export type SettingField = {
  /** Short note on the row, e.g. 后端已有. */
  badge?: string;
  /** Optional control variant (e.g. 'segmented' for inline radio pills on select). */
  control?: 'segmented';
  danger?: boolean;
  description?: string;
  docs?: SettingDoc[];
  /** Optional 15px linear icon shown inside the 32x32 tile on non-indented rows. */
  icon?: ReactNode;
  /** Renders as an indented child of the row above it. */
  indent?: boolean;
  key: string;
  kind:
    | 'boolean'
    | 'chips'
    | 'docs'
    | 'group'
    | 'json'
    | 'money'
    | 'number'
    | 'rows'
    | 'select'
    | 'text'
    | 'textarea';
  label: string;
  /** Render inline text field in monospace (URLs, emails, model IDs). */
  mono?: boolean;
  /** rows: the label on the button that appends one. */
  addLabel?: string;
  /** rows: the columns of the structured editor. */
  columns?: SettingColumn[];
  /** rows: turns the stored JSON into editable rows. */
  decode?: (raw: string) => Array<Record<string, string>>;
  /** rows: turns the editable rows back into the stored JSON. */
  encode?: (rows: Array<Record<string, string>>) => string;
  /** rows: keys that always exist and cannot be removed or renamed. */
  fixedRows?: string[];
  /** rows: the columns that together name one entry. Defaults to the first. */
  identityColumns?: string[];
  /** rows: columns that must be filled before the setting can be saved. */
  requiredColumns?: string[];
  options?: Array<{ label: string; value: string }>;
  parts?: SettingPart[];
  placeholder?: string;
  prefix?: string;
  /** textarea: offer Source/Preview HTML switcher inside the modal (e.g. Footer). */
  previewHtml?: boolean;
  /** chips: what one entry may be. `number` stores a JSON array of integers. */
  chipKind?: 'number' | 'text';
  /** chips: entries that cannot be removed, because the backend adds them back. */
  lockedChips?: string[];
  /** chips: the same normalisation the backend applies, run before saving. */
  normalizeList?: (items: string[]) => string[];
  /** chips: how the list is stored. `csv` joins with ",", `lines` with "\n". */
  separator?: 'csv' | 'lines';
  /** Edits this text alongside the template in the same dialog. */
  subjectKey?: string;
  /** A switch rendered before the control, governing whether it applies. */
  toggleKey?: string;
  unit?: string;
  width?: 'xs' | 'sm' | 'md' | 'token';
};

export type SettingSection = {
  /** Short note on a group that moved, e.g. 从「安全」移入. */
  badge?: string;
  /** Rendered instead of rows — a custom list or read-only rows. */
  body?: ReactNode;
  description?: string;
  fields: SettingField[];
  /** Quiet footer bar rendered at the bottom of the card (.set-card__ft). */
  footer?: ReactNode;
  /** Header action for the group. */
  headerAction?: ReactNode;
  id: string;
  /** Subtle right-aligned text in the card header (e.g. 独立保存). */
  meta?: ReactNode;
  /** Optional status element rendered directly after the card header. */
  status?: ReactNode;
  title: string;
};

type SettingsValues = Record<string, string | number | boolean>;

type LeafField = {
  key: string;
  kind: 'boolean' | 'money' | 'number' | 'text';
};

/* Money is stored in microUSD and shown in USD. Amounts are USD everywhere a
   reader can see them; microUSD never leaves the wire. */
const MICRO_USD_PER_USD = 1_000_000;

type SettingsGroupPageProps = {
  defaults: SettingsValues;
  schema: z.ZodTypeAny;
  sections: SettingSection[];
  title: string;
};

const formKey = (key: string) => key.replace(/\./g, '__');

const toFormValues = (values: SettingsValues) =>
  Object.fromEntries(
    Object.entries(values).map(([key, value]) => [formKey(key), value]),
  ) as SettingsValues;

/** The same checks, keyed the way the form actually stores its values. */
const aliasSchema = (schema: z.ZodTypeAny) => {
  const shape = (schema as unknown as { shape?: Record<string, z.ZodTypeAny> })
    .shape;
  if (!shape) return schema;
  return z.object(
    Object.fromEntries(
      Object.entries(shape).map(([key, value]) => [formKey(key), value]),
    ),
  );
};

const serializeValue = (value: unknown) =>
  typeof value === 'boolean' ? String(value) : String(value ?? '');

/** The value as the API stores it: money leaves the form in microUSD. */
const wireValue = (leaf: LeafField, value: unknown) => {
  if (leaf.kind !== 'money') return serializeValue(value);
  const dollars = Number(value);
  if (!Number.isFinite(dollars)) return '0';
  return String(Math.round(dollars * MICRO_USD_PER_USD));
};

/** Every key a field owns. A group owns one per part, a docs row one per locale. */
const leavesOf = (field: SettingField): LeafField[] => {
  const extra: LeafField[] = [];
  if (field.toggleKey) extra.push({ key: field.toggleKey, kind: 'boolean' });
  if (field.subjectKey) extra.push({ key: field.subjectKey, kind: 'text' });

  if (field.kind === 'group') {
    return [
      ...extra,
      ...(field.parts || []).map(
        (part): LeafField => ({
          key: part.key,
          kind: part.kind === 'boolean' ? 'boolean' : part.kind,
        }),
      ),
    ];
  }
  if (field.kind === 'docs') {
    return [
      ...extra,
      ...(field.docs || []).map(
        (doc): LeafField => ({
          key: doc.key,
          kind: 'text',
        }),
      ),
    ];
  }
  if (field.kind === 'boolean') {
    return [...extra, { key: field.key, kind: 'boolean' }];
  }
  if (field.kind === 'rows') {
    return [...extra, { key: field.key, kind: 'text' }];
  }
  if (field.kind === 'money') {
    return [...extra, { key: field.key, kind: 'money' }];
  }
  if (field.kind === 'number') {
    return [...extra, { key: field.key, kind: 'number' }];
  }
  return [...extra, { key: field.key, kind: 'text' }];
};

const normalizeOptions = (
  items: unknown,
  leaves: LeafField[],
  defaults: SettingsValues,
) => {
  const next: SettingsValues = { ...defaults };
  const leafMap = new Map(leaves.map((leaf) => [leaf.key, leaf]));
  if (!Array.isArray(items)) return next;

  items.forEach((item) => {
    if (!item || typeof item !== 'object') return;
    const record = item as { key?: unknown; value?: unknown };
    if (typeof record.key !== 'string') return;
    const leaf = leafMap.get(record.key);
    if (!leaf) return;

    if (leaf.kind === 'boolean') {
      next[leaf.key] = toBoolean(record.value);
      return;
    }
    if (leaf.kind === 'number' || leaf.kind === 'money') {
      const parsed = Number(record.value);
      const fallback = Number(defaults[leaf.key] || 0);
      const value = Number.isFinite(parsed) ? parsed : fallback;
      next[leaf.key] =
        leaf.kind === 'money' ? value / MICRO_USD_PER_USD : value;
      return;
    }
    next[leaf.key] = String(record.value ?? defaults[leaf.key] ?? '');
  });
  return next;
};

/* ── list values ─────────────────────────────────────────────────── */
const parseList = (raw: unknown, separator: SettingField['separator']) => {
  const value = String(raw ?? '').trim();
  if (!value) return [];
  if (separator === 'csv' || separator === 'lines') {
    return value
      .split(separator === 'csv' ? ',' : '\n')
      .map((entry) => entry.trim())
      .filter(Boolean);
  }
  try {
    const parsed: unknown = JSON.parse(value);
    if (Array.isArray(parsed)) return parsed.map((entry) => String(entry));
  } catch {
    // Hand-edited value kept visible so the operator can fix it.
  }
  return [value];
};

const formatList = (items: string[], separator: SettingField['separator']) => {
  if (separator === 'csv') return items.join(',');
  if (separator === 'lines') return items.join('\n');
  return JSON.stringify(
    items.map((item) => {
      const parsed = Number(item);
      return Number.isFinite(parsed) ? parsed : item;
    }),
  );
};

/* ── V3-C Row shells ─────────────────────────────────────────────── */
const SettingRow = ({
  badge,
  children,
  control,
  description,
  icon,
  indent,
  interactive = false,
  label,
  toggle,
}: {
  badge?: string;
  children?: ReactNode;
  control: ReactNode;
  description?: ReactNode;
  icon?: ReactNode;
  indent?: boolean;
  interactive?: boolean;
  label: ReactNode;
  toggle?: ReactNode;
}) => (
  <div
    className={cn(
      'set-row',
      indent && 'set-row--child',
      interactive && 'set-row--action',
    )}
  >
    <div className='set-row__left'>
      {!indent ? (
        <span aria-hidden='true' className='set-row__icon'>
          {icon ?? <SlidersHorizontal size={15} />}
        </span>
      ) : null}
      <div className='set-row__copy'>
        <span className='set-row__lb'>
          {label}
          {badge ? <span className='set-row__badge'>{badge}</span> : null}
        </span>
        {description ? (
          <span className='set-row__hint'>{description}</span>
        ) : null}
      </div>
    </div>
    <span className='set-row__vv'>
      {toggle}
      {control}
    </span>
    {children}
  </div>
);

/** Compact inline number or unit input (32px height). */
const ValueInput = ({
  ariaLabel,
  errorId,
  form,
  mono,
  muted,
  numeric,
  prefix,
  settingKey,
  placeholder,
  unit,
  width,
}: {
  ariaLabel: string;
  errorId?: string;
  form: ReturnType<typeof useForm<SettingsValues>>;
  mono?: boolean;
  muted?: boolean;
  numeric?: boolean;
  prefix?: string;
  settingKey: string;
  placeholder?: string;
  unit?: string;
  width?: SettingField['width'];
}) => {
  if (!numeric && !prefix && !unit) {
    return (
      <Input
        aria-describedby={errorId}
        aria-label={ariaLabel}
        className={cn('set-txt-in', mono && 'set-txt-in--mono')}
        error={Boolean(errorId)}
        id={settingKey}
        placeholder={placeholder}
        type='text'
        {...form.register(formKey(settingKey))}
      />
    );
  }
  return (
    <span
      className={cn(
        'set-num',
        `set-num--${width || (numeric ? 'sm' : 'md')}`,
        numeric && 'set-num--numeric',
        prefix && 'set-num--prefix',
        muted && 'set-num--muted',
      )}
    >
      {prefix ? <span className='set-num__pre pm-mono'>{prefix}</span> : null}
      <Input
        aria-describedby={errorId}
        aria-label={ariaLabel}
        className='set-num__in'
        error={Boolean(errorId)}
        id={settingKey}
        placeholder={placeholder}
        type={numeric ? 'number' : 'text'}
        {...form.register(formKey(settingKey))}
      />
      {unit ? <span className='set-num__u'>{unit}</span> : null}
    </span>
  );
};

/** Long text / HTML / keyword list edited in a centered modal ("应用到表单"). */
function TextareaModalRow({
  errorMessage,
  field,
  form,
}: {
  errorMessage?: string;
  field: SettingField;
  form: ReturnType<typeof useForm<SettingsValues>>;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState('');
  const [subjectDraft, setSubjectDraft] = useState('');
  const [previewing, setPreviewing] = useState(false);
  const subjectKey = field.subjectKey;
  const value = String(form.watch(formKey(field.key)) ?? '');
  const trimmed = value.trim();

  const summary = (() => {
    if (!trimmed) {
      return t('page.console.settingV2.runtime.notConfigured', {
        defaultValue: '未配置',
      });
    }
    if (field.previewHtml) {
      return t('page.console.settingV2.runtime.configured', {
        defaultValue: '已配置',
      });
    }
    const lineCount = trimmed
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean).length;
    return t('page.console.settingV2.runtime.lineCount', {
      count: lineCount,
      defaultValue: '{{count}} 项',
    });
  })();

  const openModal = () => {
    setDraft(value);
    setPreviewing(false);
    if (subjectKey) {
      setSubjectDraft(String(form.getValues(formKey(subjectKey)) ?? ''));
    }
    setOpen(true);
  };

  return (
    <SettingRow
      badge={field.badge}
      control={
        <div className='set-field-col'>
          <button
            className='set-row__trigger'
            onClick={openModal}
            type='button'
          >
            <span
              className={cn(
                'set-row__vl',
                !field.previewHtml && trimmed && 'set-row__vl--mono',
                !trimmed && 'set-row__vl--muted',
              )}
            >
              {summary}
            </span>
            <ChevronRight
              aria-hidden='true'
              className='set-row__chev'
              size={14}
            />
          </button>
          {errorMessage ? (
            <FieldMessage error>{errorMessage}</FieldMessage>
          ) : null}
        </div>
      }
      description={field.description}
      icon={field.icon}
      indent={field.indent}
      interactive
      label={field.label}
    >
      <Modal
        open={open}
        onOpenChange={setOpen}
        title={field.label}
        className={field.previewHtml ? 'lazu-modal-content--wide' : undefined}
        body={
          <div className='set-ed'>
            {subjectKey ? (
              <div>
                <Label className='set-ed__lb' htmlFor={subjectKey}>
                  {t('page.console.settingV2.runtime.mailSubject', {
                    defaultValue: '邮件主题',
                  })}
                </Label>
                <Input
                  id={subjectKey}
                  onChange={(event) => setSubjectDraft(event.target.value)}
                  value={subjectDraft}
                />
              </div>
            ) : null}
            {field.previewHtml ? (
              <div className='set-modal-bar'>
                <span className='set-ed__d'>{field.description}</span>
                <div className='set-seg' role='tablist'>
                  <button
                    aria-selected={!previewing}
                    className='set-seg__btn'
                    data-active={!previewing}
                    data-owns-chrome=''
                    onClick={() => setPreviewing(false)}
                    role='tab'
                    type='button'
                  >
                    {t('page.console.settingV2.runtime.source', {
                      defaultValue: '源码',
                    })}
                  </button>
                  <button
                    aria-selected={previewing}
                    className='set-seg__btn'
                    data-active={previewing}
                    data-owns-chrome=''
                    onClick={() => setPreviewing(true)}
                    role='tab'
                    type='button'
                  >
                    {t('page.console.settingV2.runtime.preview', {
                      defaultValue: '预览',
                    })}
                  </button>
                </div>
              </div>
            ) : field.description ? (
              <p className='set-ed__d'>{field.description}</p>
            ) : null}
            {field.previewHtml && previewing ? (
              <div
                className='set-template__preview-pane'
                dangerouslySetInnerHTML={{ __html: sanitizeMarkup(draft) }}
              />
            ) : (
              <Textarea
                aria-label={String(field.label)}
                className='set-template__editor'
                onChange={(event) => setDraft(event.target.value)}
                placeholder={field.placeholder}
                rows={field.previewHtml ? 12 : 9}
                value={draft}
              />
            )}
          </div>
        }
        footer={
          <>
            <span className='set-modal-note'>
              {t('page.console.settingV2.runtime.templateNote', {
                defaultValue: '回填表单，随「保存」生效',
              })}
            </span>
            <Button
              onClick={() => setOpen(false)}
              size='sm'
              variant='secondary'
            >
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button
              size='sm'
              variant='primary'
              onClick={() => {
                form.setValue(formKey(field.key), draft, {
                  shouldDirty: true,
                });
                if (subjectKey) {
                  form.setValue(formKey(subjectKey), subjectDraft, {
                    shouldDirty: true,
                  });
                }
                setOpen(false);
              }}
            >
              {t('page.console.settingV2.runtime.templateApply', {
                defaultValue: '应用到表单',
              })}
            </Button>
          </>
        }
      />
    </SettingRow>
  );
}

/** Chip list (domains, allowlist users, reminder days) edited in a centered modal. */
function ChipsModalRow({
  errorMessage,
  field,
  form,
}: {
  errorMessage?: string;
  field: SettingField;
  form: ReturnType<typeof useForm<SettingsValues>>;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [draftItems, setDraftItems] = useState<string[]>([]);
  const [entryDraft, setEntryDraft] = useState('');
  const items = parseList(form.watch(formKey(field.key)), field.separator);
  const locked = new Set(field.lockedChips || []);
  const numeric = field.chipKind === 'number';
  const invalid =
    numeric &&
    entryDraft.trim().length > 0 &&
    !/^[1-9]\d*$/.test(entryDraft.trim());

  const openModal = () => {
    setDraftItems(items);
    setEntryDraft('');
    setOpen(true);
  };

  const addEntry = () => {
    const entry = entryDraft.trim();
    if (!entry || draftItems.includes(entry) || invalid) {
      if (!invalid) setEntryDraft('');
      return;
    }
    const next = [...draftItems, entry];
    setDraftItems(field.normalizeList ? field.normalizeList(next) : next);
    setEntryDraft('');
  };

  const applyDraft = () => {
    let next = draftItems;
    const pending = entryDraft.trim();
    if (pending && !invalid && !next.includes(pending)) {
      next = [...next, pending];
    }
    const normalized = field.normalizeList ? field.normalizeList(next) : next;
    form.setValue(formKey(field.key), formatList(normalized, field.separator), {
      shouldDirty: true,
    });
    setOpen(false);
  };

  const summaryContent = (() => {
    if (!items.length) {
      return (
        <span className='set-row__vl set-row__vl--muted'>
          {t('page.console.settingV2.runtime.unlimitedList', {
            defaultValue: '未限制',
          })}
        </span>
      );
    }
    if (numeric) {
      return (
        <span className='set-loc-pills'>
          {items.map((item) => (
            <span className='set-chip-mini' key={item}>
              {item}
              {locked.has(item) ? <Lock aria-hidden='true' size={10} /> : null}
            </span>
          ))}
        </span>
      );
    }
    const visible = items.slice(0, 2).join(' · ');
    const more = items.length > 2 ? ` +${items.length - 2}` : '';
    return (
      <span className='set-row__vl set-row__vl--mono'>
        {visible}
        {more}
      </span>
    );
  })();

  return (
    <SettingRow
      badge={field.badge}
      control={
        <div className='set-field-col'>
          <button
            className='set-row__trigger'
            onClick={openModal}
            type='button'
          >
            {summaryContent}
            <ChevronRight
              aria-hidden='true'
              className='set-row__chev'
              size={14}
            />
          </button>
          {errorMessage ? (
            <FieldMessage error>{errorMessage}</FieldMessage>
          ) : null}
        </div>
      }
      description={field.description}
      icon={field.icon}
      indent={field.indent}
      interactive
      label={field.label}
    >
      <Modal
        open={open}
        onOpenChange={setOpen}
        title={field.label}
        body={
          <div className='set-ed'>
            <div className='set-chips'>
              {draftItems.length ? (
                draftItems.map((item, index) => (
                  <span
                    className={cn(
                      'set-chip',
                      locked.has(item) && 'set-chip--locked',
                    )}
                    key={`${item}-${index}`}
                  >
                    {item}
                    {locked.has(item) ? (
                      <Lock aria-hidden='true' size={11} />
                    ) : (
                      <button
                        aria-label={t(
                          'page.console.settingV2.runtime.chipRemove',
                          {
                            defaultValue: '移除 {{item}}',
                            item,
                          },
                        )}
                        className='set-chip__x'
                        onClick={() =>
                          setDraftItems((current) =>
                            current.filter((_, at) => at !== index),
                          )
                        }
                        type='button'
                      >
                        <X aria-hidden='true' size={12} />
                      </button>
                    )}
                  </span>
                ))
              ) : (
                <span className='set-ed__d'>
                  {t('page.console.settingV2.runtime.unlimitedList', {
                    defaultValue: '未限制',
                  })}
                </span>
              )}
            </div>
            <div className='set-ed__row'>
              <div className='set-ed__grow'>
                <Input
                  aria-label={field.label}
                  className='pm-mono'
                  inputMode={numeric ? 'numeric' : undefined}
                  onChange={(event) => setEntryDraft(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter') {
                      event.preventDefault();
                      addEntry();
                    }
                  }}
                  placeholder={
                    field.placeholder ||
                    t('page.console.settingV2.runtime.chipAdd', {
                      defaultValue: '添加',
                    })
                  }
                  value={entryDraft}
                />
              </div>
              <Button
                disabled={!entryDraft.trim() || invalid}
                onClick={addEntry}
                size='sm'
                type='button'
                variant='secondary'
              >
                <Plus aria-hidden='true' size={13} />
                {t('page.console.settingV2.runtime.chipAdd', {
                  defaultValue: '添加',
                })}
              </Button>
            </div>
            {invalid ? (
              <FieldMessage error>
                {t('page.console.settingV2.runtime.chipNumberOnly', {
                  defaultValue: '只能填正整数天数。',
                })}
              </FieldMessage>
            ) : null}
            {field.description ? (
              <p className='set-ed__d'>{field.description}</p>
            ) : null}
          </div>
        }
        footer={
          <>
            <span className='set-modal-note'>
              {t('page.console.settingV2.runtime.templateNote', {
                defaultValue: '回填表单，随「保存」生效',
              })}
            </span>
            <Button
              onClick={() => setOpen(false)}
              size='sm'
              variant='secondary'
            >
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button
              disabled={invalid}
              onClick={applyDraft}
              size='sm'
              variant='primary'
            >
              {t('page.console.settingV2.runtime.templateApply', {
                defaultValue: '应用到表单',
              })}
            </Button>
          </>
        }
      />
    </SettingRow>
  );
}

/** 4-locale legal document edited in a centered modal with Source/Preview toggle. */
function DocsModalRow({
  field,
  form,
}: {
  field: SettingField;
  form: ReturnType<typeof useForm<SettingsValues>>;
}) {
  const { t } = useTranslation();
  const docs = field.docs || [];
  const [openKey, setOpenKey] = useState<string | null>(null);
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [previewing, setPreviewing] = useState(false);
  const open = docs.find((doc) => doc.key === openKey) || null;
  const values = docs.map((doc) => ({
    doc,
    filled: String(form.watch(formKey(doc.key)) ?? '').trim().length > 0,
  }));

  const draftFor = (key: string) =>
    key in drafts ? drafts[key] : String(form.getValues(formKey(key)) ?? '');
  const draft = openKey ? draftFor(openKey) : '';

  const editDraft = (value: string) => {
    if (!openKey) return;
    setDrafts((current) => ({ ...current, [openKey]: value }));
  };

  const close = () => {
    setDrafts({});
    setPreviewing(false);
    setOpenKey(null);
  };

  const applyDrafts = () => {
    for (const [key, value] of Object.entries(drafts)) {
      if (value !== String(form.getValues(formKey(key)) ?? '')) {
        form.setValue(formKey(key), value, { shouldDirty: true });
      }
    }
    close();
  };

  const written = values.filter((entry) => entry.filled);
  const rowDescription = written.length
    ? t('page.console.settingV2.runtime.docsWritten', {
        defaultValue: '已填 {{written}} / {{total}} 种语言',
        written: written.length,
        total: values.length,
      })
    : t('page.console.settingV2.runtime.docsEmpty', {
        defaultValue: '未填写',
      });

  return (
    <SettingRow
      badge={field.badge}
      control={
        <button
          className='set-row__trigger'
          onClick={() => setOpenKey(docs[0]?.key ?? null)}
          type='button'
        >
          <span className='set-loc-pills'>
            {values.map(({ doc, filled }) => (
              <span
                className={cn('set-loc-pill', !filled && 'set-loc-pill--empty')}
                key={doc.key}
              >
                {doc.label}
              </span>
            ))}
          </span>
          <ChevronRight
            aria-hidden='true'
            className='set-row__chev'
            size={14}
          />
        </button>
      }
      description={rowDescription}
      icon={field.icon}
      indent={field.indent}
      interactive
      label={field.label}
    >
      <Modal
        open={Boolean(open)}
        onOpenChange={(next) => {
          if (!next) close();
        }}
        title={field.label}
        className='lazu-modal-content--wide'
        body={
          <div className='set-ed'>
            <div className='set-modal-bar'>
              <div className='set-seg' role='tablist'>
                {docs.map((doc) => (
                  <button
                    aria-selected={doc.key === openKey}
                    className='set-seg__btn'
                    data-active={doc.key === openKey}
                    data-owns-chrome=''
                    key={doc.key}
                    onClick={() => setOpenKey(doc.key)}
                    role='tab'
                    type='button'
                  >
                    {doc.label}
                  </button>
                ))}
              </div>
              <div className='set-seg' role='tablist'>
                <button
                  aria-selected={!previewing}
                  className='set-seg__btn'
                  data-active={!previewing}
                  data-owns-chrome=''
                  onClick={() => setPreviewing(false)}
                  role='tab'
                  type='button'
                >
                  {t('page.console.settingV2.runtime.source', {
                    defaultValue: '源码',
                  })}
                </button>
                <button
                  aria-selected={previewing}
                  className='set-seg__btn'
                  data-active={previewing}
                  data-owns-chrome=''
                  onClick={() => setPreviewing(true)}
                  role='tab'
                  type='button'
                >
                  {t('page.console.settingV2.runtime.preview', {
                    defaultValue: '预览',
                  })}
                </button>
              </div>
            </div>
            {previewing ? (
              <div className='set-template__preview-pane'>
                <LegalDocumentPreview content={draft} title={field.label} />
              </div>
            ) : (
              <Textarea
                aria-label={open ? `${field.label} ${open.label}` : field.label}
                className='set-template__editor'
                onChange={(event) => editDraft(event.target.value)}
                placeholder={field.placeholder}
                rows={15}
                value={draft}
              />
            )}
          </div>
        }
        footer={
          <>
            <span className='set-modal-note'>
              {t('page.console.settingV2.runtime.templateNote', {
                defaultValue: '回填表单，随「保存」生效',
              })}
            </span>
            <Button onClick={close} size='sm' variant='secondary'>
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button onClick={applyDrafts} size='sm' variant='primary'>
              {t('page.console.settingV2.runtime.templateApply', {
                defaultValue: '应用到表单',
              })}
            </Button>
          </>
        }
      />
    </SettingRow>
  );
}

/** True when a stored value is empty or a JSON object. */
const isRepresentable = (raw: string) => {
  if (!raw.trim()) return true;
  try {
    const parsed: unknown = JSON.parse(raw);
    return (
      Boolean(parsed) && typeof parsed === 'object' && !Array.isArray(parsed)
    );
  } catch {
    return false;
  }
};

/** Structured JSON map edited in a centered modal table ("应用到表单"). */
function RowsModalRow({
  field,
  form,
  onBlockChange,
}: {
  field: SettingField;
  form: ReturnType<typeof useForm<SettingsValues>>;
  onBlockChange: (key: string, blocked: boolean) => void;
}) {
  const { t } = useTranslation();
  const columns = field.columns || [];
  const fixed = field.fixedRows || [];
  const raw = String(form.watch(formKey(field.key)) ?? '');
  const decode = field.decode;
  const encode = field.encode;
  const firstKey = columns[0]?.key ?? 'key';
  const secondKey = columns[1]?.key ?? 'value';

  const [open, setOpen] = useState(false);
  const [draftRows, setDraftRows] = useState<Array<Record<string, string>>>([]);
  const [rawDraft, setRawDraft] = useState('');

  const storedRepresentable = isRepresentable(raw);
  const storedRows = useMemo(
    () => (storedRepresentable && decode ? decode(raw) : []),
    [decode, raw, storedRepresentable],
  );

  // Stored invalid JSON still blocks page-level save until repaired.
  useEffect(() => {
    onBlockChange(field.key, !storedRepresentable);
    return () => onBlockChange(field.key, false);
  }, [field.key, onBlockChange, storedRepresentable]);

  const openModal = () => {
    setRawDraft(raw);
    setDraftRows(storedRepresentable && decode ? decode(raw) : []);
    setOpen(true);
  };

  const identity = field.identityColumns?.length
    ? field.identityColumns
    : [firstKey];
  const required = field.requiredColumns || [];

  const duplicates = new Set<number>();
  const seenKeys = new Set<string>();
  const incomplete = new Set<number>();
  draftRows.forEach((row, index) => {
    const parts = identity.map((column) => (row[column] || '').trim());
    if (!parts.some((part) => !part)) {
      const name = parts.join('\u0000');
      if (seenKeys.has(name)) duplicates.add(index);
      seenKeys.add(name);
    }
    const filled = columns.some((column) => (row[column.key] || '').trim());
    if (!filled) return;
    const missingIdentity = identity.some(
      (column) => !(row[column] || '').trim(),
    );
    const missingRequired = required.some(
      (column) => !(row[column] || '').trim(),
    );
    if (missingIdentity || missingRequired) incomplete.add(index);
  });

  const modalBlocked =
    storedRepresentable && (duplicates.size > 0 || incomplete.size > 0);
  const isFixed = (row: Record<string, string>) =>
    fixed.includes(row[firstKey]);

  const editCell = (index: number, key: string, value: string) =>
    setDraftRows((current) =>
      current.map((row, at) => (at === index ? { ...row, [key]: value } : row)),
    );

  const summary = (() => {
    if (!storedRepresentable) {
      return t('page.console.settingV2.runtime.invalidJson', {
        defaultValue: 'JSON 格式有误',
      });
    }
    const defaultRow = storedRows.find((row) => row[firstKey] === 'default');
    const defaultVal = defaultRow?.[secondKey]?.trim();
    const extraCount = storedRows.filter(
      (row) => row[firstKey] !== 'default' && (row[secondKey] || '').trim(),
    ).length;
    if (defaultVal) {
      if (fixed.length === 1 && extraCount > 0) {
        return t('page.console.settingV2.runtime.defaultWithOverrides', {
          defaultValue: 'default: {{val}} · {{count}} 覆写',
          val: defaultVal,
          count: extraCount,
        });
      }
      return `default: ${defaultVal}`;
    }
    const populated = storedRows.filter((row) =>
      columns.some((col) => (row[col.key] || '').trim()),
    ).length;
    if (!populated) {
      return t('page.console.settingV2.runtime.notConfigured', {
        defaultValue: '未配置',
      });
    }
    return t('page.console.settingV2.runtime.ruleCount', {
      count: populated,
      defaultValue: '{{count}} 条规则',
    });
  })();

  const applyDraft = () => {
    if (!storedRepresentable) {
      form.setValue(formKey(field.key), rawDraft, { shouldDirty: true });
      setOpen(false);
      return;
    }
    if (modalBlocked || !encode) return;
    const encoded = encode(draftRows);
    if (encoded !== raw) {
      form.setValue(formKey(field.key), encoded, { shouldDirty: true });
    }
    setOpen(false);
  };

  return (
    <SettingRow
      badge={field.badge}
      control={
        <button className='set-row__trigger' onClick={openModal} type='button'>
          <span
            className={cn(
              'set-row__vl set-row__vl--mono',
              !storedRepresentable && 'text-[var(--lazu-danger)]',
            )}
          >
            {summary}
          </span>
          <ChevronRight
            aria-hidden='true'
            className='set-row__chev'
            size={14}
          />
        </button>
      }
      description={field.description}
      icon={field.icon}
      indent={field.indent}
      interactive
      label={field.label}
    >
      <Modal
        open={open}
        onOpenChange={setOpen}
        title={field.label}
        className='lazu-modal-content--wide'
        body={
          !storedRepresentable ? (
            <div className='set-ed'>
              <FieldMessage error>
                {t('page.console.settingV2.runtime.rowsMalformed', {
                  defaultValue:
                    '存储的值不是合法的 JSON 对象，表格无法显示。先在下面修正它，保存后会恢复成表格。',
                })}
              </FieldMessage>
              <Textarea
                aria-label={field.label}
                className='set-template__editor'
                onChange={(event) => setRawDraft(event.target.value)}
                rows={8}
                value={rawDraft}
              />
            </div>
          ) : (
            <div className='set-ed'>
              <div className='set-rows'>
                <div className='set-rows__head'>
                  {columns.map((column) => (
                    <span
                      className={`set-rows__h set-rows__c--${column.width || 'md'}`}
                      key={column.key}
                    >
                      {column.label}
                    </span>
                  ))}
                  <span className='set-rows__h set-rows__c--act' />
                </div>
                {draftRows.map((row, index) => (
                  <div
                    className='set-rows__row'
                    data-duplicate={
                      duplicates.has(index) ||
                      incomplete.has(index) ||
                      undefined
                    }
                    key={index}
                  >
                    {columns.map((column) => {
                      const locked = column.readOnlyOnFixedRows && isFixed(row);
                      if (locked) {
                        return (
                          <span
                            className={`set-rows__fixed set-rows__c--${column.width || 'md'}`}
                            key={column.key}
                          >
                            {row[column.key]}
                          </span>
                        );
                      }
                      if (column.kind === 'select') {
                        return (
                          <span
                            className={`set-rows__c--${column.width || 'md'}`}
                            key={column.key}
                          >
                            <Select
                              aria-label={`${field.label} ${column.label}`}
                              onValueChange={(next) =>
                                editCell(index, column.key, String(next))
                              }
                              value={row[column.key] ?? ''}
                            >
                              {(column.options || []).map((option) => (
                                <SelectItem
                                  key={option.value}
                                  value={option.value}
                                >
                                  {option.label}
                                </SelectItem>
                              ))}
                            </Select>
                          </span>
                        );
                      }
                      return (
                        <span
                          className={`set-rows__c--${column.width || 'md'}`}
                          key={column.key}
                        >
                          <Input
                            aria-label={`${field.label} ${column.label}`}
                            onChange={(event) =>
                              editCell(index, column.key, event.target.value)
                            }
                            placeholder={column.placeholder}
                            type={column.kind === 'number' ? 'number' : 'text'}
                            value={row[column.key] ?? ''}
                          />
                        </span>
                      );
                    })}
                    <span className='set-rows__c--act'>
                      {isFixed(row) ? null : (
                        <button
                          aria-label={t(
                            'page.console.settingV2.runtime.rowRemove',
                            { defaultValue: '移除这一行' },
                          )}
                          className='set-chip__x'
                          onClick={() =>
                            setDraftRows((current) =>
                              current.filter((_, at) => at !== index),
                            )
                          }
                          type='button'
                        >
                          <X aria-hidden='true' size={13} />
                        </button>
                      )}
                    </span>
                  </div>
                ))}
              </div>
              {field.addLabel || !fixed.length ? (
                <div>
                  <Button
                    onClick={() =>
                      setDraftRows((current) => [
                        ...current,
                        Object.fromEntries(
                          columns.map((column) => [column.key, '']),
                        ),
                      ])
                    }
                    size='sm'
                    type='button'
                    variant='secondary'
                  >
                    <Plus aria-hidden='true' size={13} />
                    {field.addLabel ||
                      t('page.console.settingV2.runtime.rowAdd', {
                        defaultValue: '添加',
                      })}
                  </Button>
                </div>
              ) : null}
              {incomplete.size ? (
                <FieldMessage error>
                  {t('page.console.settingV2.runtime.rowIncomplete', {
                    defaultValue: '有一行没填完整。补齐或删掉之前无法应用。',
                  })}
                </FieldMessage>
              ) : null}
              {duplicates.size ? (
                <FieldMessage error>
                  {t('page.console.settingV2.runtime.rowDuplicate', {
                    defaultValue: '有重复的名称，保存时只会保留最后一行。',
                  })}
                </FieldMessage>
              ) : null}
            </div>
          )
        }
        footer={
          <>
            <span className='set-modal-note'>
              {t('page.console.settingV2.runtime.templateNote', {
                defaultValue: '回填表单，随「保存」生效',
              })}
            </span>
            <Button
              onClick={() => setOpen(false)}
              size='sm'
              variant='secondary'
            >
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button
              disabled={modalBlocked}
              onClick={applyDraft}
              size='sm'
              variant='primary'
            >
              {t('page.console.settingV2.runtime.templateApply', {
                defaultValue: '应用到表单',
              })}
            </Button>
          </>
        }
      />
    </SettingRow>
  );
}

/** Multi-number group edited in a centered modal (e.g. burst window, host thresholds). */
function MultiPartModalRow({
  field,
  form,
}: {
  field: SettingField;
  form: ReturnType<typeof useForm<SettingsValues>>;
}) {
  const { t } = useTranslation();
  const parts = field.parts || [];
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<Record<string, string>>({});

  const partErrors = parts
    .map(
      (part) =>
        form.formState.errors[formKey(part.key)]?.message as string | undefined,
    )
    .filter(Boolean);

  const summary = parts
    .map((part) => {
      const val = String(form.watch(formKey(part.key)) ?? '');
      const segments = [
        part.lead?.trim(),
        `${part.prefix ?? ''}${val}${part.unit ? (part.unit === '%' ? '%' : ` ${part.unit}`) : ''}`,
      ].filter(Boolean);
      return segments.join(' ');
    })
    .join(' · ');

  const openModal = () => {
    const initial: Record<string, string> = {};
    for (const part of parts) {
      initial[part.key] = String(form.getValues(formKey(part.key)) ?? '');
    }
    setDraft(initial);
    setOpen(true);
  };

  const applyDraft = () => {
    for (const part of parts) {
      const raw = draft[part.key] ?? '';
      const next = part.kind === 'number' ? Number(raw) : raw;
      form.setValue(formKey(part.key), next, { shouldDirty: true });
    }
    setOpen(false);
  };

  return (
    <SettingRow
      badge={field.badge}
      control={
        <div className='set-field-col'>
          <button
            className='set-row__trigger'
            onClick={openModal}
            type='button'
          >
            <span className='set-row__vl set-row__vl--mono'>{summary}</span>
            <ChevronRight
              aria-hidden='true'
              className='set-row__chev'
              size={14}
            />
          </button>
          {partErrors[0] ? (
            <FieldMessage error>{partErrors[0]}</FieldMessage>
          ) : null}
        </div>
      }
      description={field.description}
      icon={field.icon}
      indent={field.indent}
      interactive
      label={field.label}
    >
      <Modal
        open={open}
        onOpenChange={setOpen}
        title={field.label}
        body={
          <div className='set-ed'>
            <div
              className={parts.length === 2 ? 'set-ed__grid2' : 'set-ed__grid3'}
            >
              {parts.map((part) => {
                const inputId = `${field.key}-${part.key}`;
                const partLabel = [
                  part.lead || field.label,
                  part.unit ? `(${part.unit})` : '',
                ]
                  .filter(Boolean)
                  .join(' ');
                return (
                  <div key={part.key}>
                    <label className='set-ed__lb' htmlFor={inputId}>
                      {partLabel}
                    </label>
                    <Input
                      className='pm-mono'
                      id={inputId}
                      onChange={(event) =>
                        setDraft((current) => ({
                          ...current,
                          [part.key]: event.target.value,
                        }))
                      }
                      type={part.kind === 'number' ? 'number' : 'text'}
                      value={draft[part.key] ?? ''}
                    />
                  </div>
                );
              })}
            </div>
            {field.description ? (
              <p className='set-ed__d'>{field.description}</p>
            ) : null}
          </div>
        }
        footer={
          <>
            <span className='set-modal-note'>
              {t('page.console.settingV2.runtime.templateNote', {
                defaultValue: '回填表单，随「保存」生效',
              })}
            </span>
            <Button
              onClick={() => setOpen(false)}
              size='sm'
              variant='secondary'
            >
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button onClick={applyDraft} size='sm' variant='primary'>
              {t('page.console.settingV2.runtime.templateApply', {
                defaultValue: '应用到表单',
              })}
            </Button>
          </>
        }
      />
    </SettingRow>
  );
}

/** Inline pair of [compact number input] + [switch] on the right side of a row. */
function InlineToggleNumberGroup({
  field,
  form,
  onDangerConfirm,
}: {
  field: SettingField;
  form: ReturnType<typeof useForm<SettingsValues>>;
  onDangerConfirm: (key: string, label: string) => void;
}) {
  const parts = field.parts || [];
  const boolPart = parts.find((part) => part.kind === 'boolean')!;
  const valuePart = parts.find((part) => part.kind !== 'boolean')!;
  const checked = Boolean(form.watch(formKey(boolPart.key)));
  const valueError = form.formState.errors[formKey(valuePart.key)]?.message as
    | string
    | undefined;

  return (
    <SettingRow
      badge={field.badge}
      control={
        <div className='set-field-col'>
          <span className='set-pair'>
            <ValueInput
              ariaLabel={`${field.label} ${valuePart.lead || valuePart.unit || ''}`.trim()}
              errorId={valueError ? `${valuePart.key}-error` : undefined}
              form={form}
              muted={!checked}
              numeric={valuePart.kind === 'number'}
              prefix={valuePart.prefix}
              settingKey={valuePart.key}
              unit={valuePart.unit}
              width={valuePart.width || 'xs'}
            />
            <Switch
              aria-label={field.label}
              checked={checked}
              onCheckedChange={(next) => {
                if (field.danger && checked && !next) {
                  onDangerConfirm(boolPart.key, field.label);
                  return;
                }
                form.setValue(formKey(boolPart.key), next, {
                  shouldDirty: true,
                });
              }}
            />
          </span>
          {valueError ? (
            <FieldMessage error id={`${valuePart.key}-error`}>
              {valueError}
            </FieldMessage>
          ) : null}
        </div>
      }
      description={field.description}
      icon={field.icon}
      indent={field.indent}
      label={field.label}
    />
  );
}

const EditableField = ({
  field,
  form,
  jsonHelperLabels,
  onBlockChange,
  onDangerConfirm,
}: {
  field: SettingField;
  form: ReturnType<typeof useForm<SettingsValues>>;
  jsonHelperLabels: { format: string; invalid: string };
  onBlockChange: (key: string, blocked: boolean) => void;
  onDangerConfirm: (key: string, label: string) => void;
}) => {
  const value = form.watch(formKey(field.key));
  const errorMessage = form.formState.errors[formKey(field.key)]?.message as
    | string
    | undefined;

  const toggleKey = field.toggleKey;
  const common = {
    badge: field.badge,
    description: field.description,
    icon: field.icon,
    indent: field.indent,
    label: field.label,
    toggle: toggleKey ? (
      <Switch
        aria-label={field.label}
        checked={Boolean(form.watch(formKey(toggleKey)))}
        onCheckedChange={(checked) =>
          form.setValue(formKey(toggleKey), checked, { shouldDirty: true })
        }
      />
    ) : undefined,
  };

  if (field.kind === 'boolean') {
    return (
      <SettingRow
        {...common}
        control={
          <Switch
            aria-label={field.label}
            checked={Boolean(value)}
            onCheckedChange={(checked) => {
              if (field.danger && Boolean(value) && !checked) {
                onDangerConfirm(field.key, field.label);
                return;
              }
              form.setValue(formKey(field.key), checked, {
                shouldDirty: true,
              });
            }}
          />
        }
      />
    );
  }

  if (field.kind === 'group') {
    const parts = field.parts || [];
    const isToggleNumberPair =
      parts.length === 2 &&
      parts.filter((part) => part.kind === 'boolean').length === 1;
    if (isToggleNumberPair) {
      return (
        <InlineToggleNumberGroup
          field={field}
          form={form}
          onDangerConfirm={onDangerConfirm}
        />
      );
    }
    return <MultiPartModalRow field={field} form={form} />;
  }

  if (field.kind === 'select') {
    if (field.control === 'segmented') {
      const current = String(value ?? '');
      return (
        <SettingRow
          {...common}
          control={
            <div aria-label={field.label} className='set-seg' role='radiogroup'>
              {(field.options || []).map((option) => (
                <button
                  aria-checked={current === option.value}
                  className='set-seg__btn'
                  data-active={current === option.value}
                  data-owns-chrome=''
                  key={option.value}
                  onClick={() =>
                    form.setValue(formKey(field.key), option.value, {
                      shouldDirty: true,
                    })
                  }
                  role='radio'
                  type='button'
                >
                  {option.label}
                </button>
              ))}
            </div>
          }
        />
      );
    }
    return (
      <SettingRow
        {...common}
        control={
          <Select
            aria-label={field.label}
            className='set-sel-in'
            value={String(value ?? '')}
            onValueChange={(nextValue) =>
              form.setValue(formKey(field.key), nextValue, {
                shouldDirty: true,
              })
            }
          >
            {(field.options || []).map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </Select>
        }
      />
    );
  }

  if (field.kind === 'chips') {
    return (
      <ChipsModalRow errorMessage={errorMessage} field={field} form={form} />
    );
  }

  if (field.kind === 'docs') {
    return <DocsModalRow field={field} form={form} />;
  }

  if (field.kind === 'textarea') {
    return (
      <TextareaModalRow errorMessage={errorMessage} field={field} form={form} />
    );
  }

  if (field.kind === 'rows') {
    return (
      <RowsModalRow field={field} form={form} onBlockChange={onBlockChange} />
    );
  }

  if (field.kind === 'json') {
    return (
      <div className='set-row set-row--stack'>
        <div className='set-row__jsonhd'>
          <Label htmlFor={field.key}>
            {field.label}
            {field.badge ? (
              <span className='set-row__badge'>{field.badge}</span>
            ) : null}
          </Label>
          <button
            className='set-row__jsonfmt'
            onClick={() => {
              const raw = String(
                form.getValues(formKey(field.key)) ?? '',
              ).trim();
              if (!raw) return;
              try {
                form.setValue(
                  formKey(field.key),
                  JSON.stringify(JSON.parse(raw), null, 2),
                  { shouldDirty: true },
                );
              } catch (err) {
                const message =
                  err instanceof Error ? err.message : String(err);
                showWarning(`${jsonHelperLabels.invalid}: ${message}`);
              }
            }}
            type='button'
          >
            {jsonHelperLabels.format}
          </button>
        </div>
        <Textarea
          aria-describedby={errorMessage ? `${field.key}-error` : undefined}
          aria-invalid={errorMessage ? true : undefined}
          id={field.key}
          rows={6}
          placeholder={field.placeholder}
          {...form.register(formKey(field.key))}
        />
        {field.description ? (
          <p className='set-row__hint set-row__hint--stack'>
            {field.description}
          </p>
        ) : null}
        <FieldMessage error id={`${field.key}-error`}>
          {errorMessage}
        </FieldMessage>
      </div>
    );
  }

  return (
    <SettingRow
      {...common}
      control={
        <div className='set-field-col'>
          <ValueInput
            ariaLabel={field.label}
            errorId={errorMessage ? `${field.key}-error` : undefined}
            form={form}
            mono={field.mono}
            numeric={field.kind === 'number' || field.kind === 'money'}
            placeholder={field.placeholder}
            prefix={field.prefix}
            settingKey={field.key}
            unit={field.unit}
            width={field.width}
          />
          {errorMessage ? (
            <FieldMessage error id={`${field.key}-error`}>
              {errorMessage}
            </FieldMessage>
          ) : null}
        </div>
      }
    />
  );
};

export const SettingsGroupPage = ({
  defaults,
  schema,
  sections,
  title,
}: SettingsGroupPageProps) => {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const leaves = useMemo(
    () => sections.flatMap((section) => section.fields.flatMap(leavesOf)),
    [sections],
  );

  const form = useForm<SettingsValues>({
    resolver: zodResolver(aliasSchema(schema) as never) as never,
    defaultValues: toFormValues(defaults),
  });
  const [blockers, setBlockers] = useState<Record<string, boolean>>({});
  const setBlocked = useCallback((key: string, blocked: boolean) => {
    setBlockers((current) =>
      Boolean(current[key]) === blocked
        ? current
        : { ...current, [key]: blocked },
    );
  }, []);
  const [confirmField, setConfirmField] = useState<{
    key: string;
    label: string;
  } | null>(null);

  const optionsQuery = useQuery({
    queryKey: [...queryKeys.console.detail('settings', title)],
    refetchOnWindowFocus: false,
    queryFn: async () => {
      const res = await API.get('/api/option/');
      return normalizeOptions(unwrap<unknown>(res), leaves, defaults);
    },
  });

  const [baseline, setBaseline] = useState<SettingsValues | null>(null);

  useEffect(() => {
    if (!optionsQuery.data) return;
    form.reset(toFormValues(optionsQuery.data), { keepDirtyValues: true });
    setBaseline(optionsQuery.data);
  }, [form, optionsQuery.data]);

  const saveMutation = useMutation({
    mutationFn: async () => {
      const previous = (baseline || defaults) as SettingsValues;
      const changed = leaves.filter(
        (leaf) =>
          serializeValue(form.getValues(formKey(leaf.key))) !==
          serializeValue(previous[leaf.key]),
      );
      if (!changed.length) {
        notify.warning(t('page.console.settingV2.runtime.noChanges'));
        return [];
      }
      const submitted = changed.map((leaf) => ({
        key: leaf.key,
        kind: leaf.kind,
        value: form.getValues(formKey(leaf.key)),
        wire: wireValue(leaf, form.getValues(formKey(leaf.key))),
      }));
      /* Switches turning OFF first, values next, switches turning ON last. */
      const isOff = (entry: (typeof submitted)[number]) =>
        entry.kind === 'boolean' && entry.value === false;
      const isOn = (entry: (typeof submitted)[number]) =>
        entry.kind === 'boolean' && entry.value !== false;
      const ordered = [
        ...submitted.filter(isOff),
        ...submitted.filter((entry) => entry.kind !== 'boolean'),
        ...submitted.filter(isOn),
      ];
      for (const entry of ordered) {
        unwrap(
          await API.put('/api/option/', {
            key: entry.key,
            value: entry.wire,
          }),
        );
      }
      return submitted;
    },
    onSuccess: (submitted) => {
      if (!submitted.length) return;
      const saved = Object.fromEntries(
        submitted.map((entry) => [entry.key, entry.value]),
      );
      for (const entry of submitted) {
        if (
          serializeValue(form.getValues(formKey(entry.key))) ===
          serializeValue(entry.value)
        )
          form.resetField(formKey(entry.key), { defaultValue: entry.value });
      }
      queryClient.setQueryData<SettingsValues>(
        [...queryKeys.console.detail('settings', title)],
        (current) => ({ ...(current || defaults), ...saved }),
      );
      void queryClient.invalidateQueries({ queryKey: queryKeys.status });
      notify.success(
        t('page.console.settingV2.runtime.saveSuccess', {
          count: submitted.length,
        }),
      );
    },
    onError: (error) => {
      const invalid = readSettingInvalid(error, t);
      if (invalid && leaves.some((leaf) => leaf.key === invalid.field)) {
        form.setError(formKey(invalid.field), {
          type: 'server',
          message: invalid.message,
        });
      }
      apiErrorHandlerWith(t('page.console.settingV2.runtime.saveFailed'))(
        error,
      );
    },
  });

  form.watch();

  const dirtyCount = baseline
    ? leaves.filter(
        (leaf) =>
          serializeValue(form.getValues(formKey(leaf.key))) !==
          serializeValue(baseline[leaf.key]),
      ).length
    : 0;

  const grouped = useSettingsSaveGroup({
    title,
    count: dirtyCount,
    busy: saveMutation.isPending,
    validate: async () => {
      const valid = await form.trigger();
      return valid && !Object.values(blockers).some(Boolean);
    },
    save: () => saveMutation.mutateAsync(),
    reset: () => form.reset(toFormValues(baseline || defaults)),
  });

  return (
    <>
      {!grouped && dirtyCount > 0 ? (
        <Button
          variant='secondary'
          loading={saveMutation.isPending}
          onClick={form.handleSubmit(() => saveMutation.mutate())}
        >
          {t('page.console.settingV2.runtime.save')}
        </Button>
      ) : null}

      {sections.map((section) => {
        const sectionDirty = baseline
          ? section.fields
              .flatMap(leavesOf)
              .filter(
                (leaf) =>
                  serializeValue(form.getValues(formKey(leaf.key))) !==
                  serializeValue(baseline[leaf.key]),
              ).length
          : 0;
        return (
          <section
            className='set-card'
            id={`settings-section-${section.id}`}
            key={section.id}
          >
            <div className='set-card__hd'>
              <div className='set-card__copy'>
                <h2 className='set-card__t'>
                  {section.title}
                  {section.badge ? (
                    <span className='set-row__badge'>{section.badge}</span>
                  ) : null}
                </h2>
                {section.description ? (
                  <p className='set-card__d'>{section.description}</p>
                ) : null}
              </div>
              {sectionDirty ? (
                <span className='set-card__dirty' role='status'>
                  {t('page.console.settingV2.runtime.cardUnsaved', {
                    count: sectionDirty,
                    defaultValue: '有 {{count}} 处未保存',
                  })}
                </span>
              ) : section.meta ? (
                <span className='set-card__meta'>{section.meta}</span>
              ) : null}
              {section.headerAction ? (
                <div className='set-card__act'>{section.headerAction}</div>
              ) : null}
            </div>
            {section.status}
            {section.body}
            {section.fields.length ? (
              <div className='set-card__body'>
                {section.fields.map((field) => (
                  <EditableField
                    field={field}
                    form={form}
                    jsonHelperLabels={{
                      format: t('page.console.settingV2.runtime.formatJson'),
                      invalid: t('page.console.settingV2.runtime.invalidJson'),
                    }}
                    key={field.key}
                    onBlockChange={setBlocked}
                    onDangerConfirm={(key, label) =>
                      setConfirmField({ key, label })
                    }
                  />
                ))}
              </div>
            ) : null}
            {section.footer}
          </section>
        );
      })}

      <Modal
        open={Boolean(confirmField)}
        onOpenChange={(open) => {
          if (!open) setConfirmField(null);
        }}
        title={t('page.console.settingV2.runtime.dangerConfirm')}
        description={confirmField?.label}
        body={
          <p className='set-ed__d'>
            {t('page.console.settingV2.runtime.dangerConfirmHint')}
          </p>
        }
        footer={
          <>
            <span className='set-modal-note'>
              {t('page.console.settingV2.runtime.dangerConfirmNote', {
                defaultValue: '确认后写入草稿',
              })}
            </span>
            <Button
              onClick={() => setConfirmField(null)}
              size='sm'
              variant='secondary'
            >
              {t('page.console.settingV2.runtime.cancel')}
            </Button>
            <Button
              size='sm'
              variant='danger'
              onClick={() => {
                if (confirmField) {
                  form.setValue(formKey(confirmField.key), false, {
                    shouldDirty: true,
                  });
                }
                setConfirmField(null);
              }}
            >
              {t('page.console.settingV2.runtime.confirmDisable')}
            </Button>
          </>
        }
      />
    </>
  );
};
