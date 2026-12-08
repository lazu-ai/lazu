/* 项目设置 — V3-C 1140px layout: project summary strip, 2 balanced icon-led
 * cards, inline selects for short choices, centered modals for name/budget/cap,
 * and a slim single-row dissolve card at the bottom. */
import {
  Bell,
  ChevronRight,
  CreditCard,
  DollarSign,
  ExternalLink,
  FileText,
  Folder,
  Lightbulb,
  Shield,
  User,
  X,
} from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { Button } from '../../../components/ui/button';
import ConsolePage from '../../../components/ui/console-page';
import {
  EffortCapBadge,
  EffortCapControl,
} from '../../../components/ui/effort-cap';
import { Input } from '../../../components/ui/input';
import { Modal } from '../../../components/ui/modal';
import { PendingBlock, PendingValue } from '../../../components/ui/pending';
import { Select, SelectItem } from '../../../components/ui/select';
import {
  SettingsCard,
  SettingsRow,
} from '../../../components/ui/settings-card';
import {
  openReservedWindow,
  reserveExternalWindow,
} from '../../../helpers/utils';
import { useDelayedReveal } from '../../../hooks/common/useDelayedReveal';
import {
  errorMessage,
  isLazuApiError,
  isRefusal,
} from '../../../lib/api-error';
import { draftFromMicro, validateBudget, type BudgetDraft } from '../budget';
import {
  BudgetPicker,
  ErrLine,
  GateModal,
  budgetErrorText,
} from '../components/atoms';
import { formatUSD, formatUSDShort } from '../money';
import { useProject } from '../ProjectContext';
import {
  useInvalidateProject,
  useProjectDetail,
  useProjectMembers,
  useProjectTokens,
  useProjectWallet,
} from '../queries';
import { errorReceipt, receipt } from '../receipt';
import { type ProjectSettings } from '../types';

const WARNING_OPTIONS = [50, 70, 80, 90];

type Editor = 'name' | 'budget' | 'cap' | null;

const projectInitials = (name: string) => {
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length >= 2) {
    return `${words[0][0] ?? ''}${words[1][0] ?? ''}`.toUpperCase();
  }
  return name.trim().slice(0, 2).toUpperCase() || 'P';
};

export default function SettingsPage() {
  const { t } = useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  const navigate = useNavigate();
  const project = useProject();
  const invalidate = useInvalidateProject();
  const detail = useProjectDetail();
  const wallet = useProjectWallet();
  const members = useProjectMembers();
  const tokens = useProjectTokens();
  const d = detail.data;
  const revealDetail = useDelayedReveal(detail.isPending);

  const [editor, setEditor] = useState<Editor>(null);
  const [nameDraft, setNameDraft] = useState('');
  const [budgetDraft, setBudgetDraft] = useState<BudgetDraft>({
    mode: 'unlimited',
  });
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [dissolveOpen, setDissolveOpen] = useState(false);
  const [dissolving, setDissolving] = useState(false);
  const [dissolveError, setDissolveError] = useState('');
  const [portalBusy, setPortalBusy] = useState(false);
  const [missingPortalProject, setMissingPortalProject] = useState<
    string | null
  >(null);

  /* Every row saves on its own against the version it read. */
  const save = async (body: {
    name?: string;
    settings?: Partial<ProjectSettings>;
  }) => {
    if (!project.client || !project.current || !d) return false;
    setSaving(true);
    setError('');
    try {
      await project.client.updateProject(project.current.id, {
        ...body,
        expected_version: d.version,
      });
      await invalidate('detail');
      if (body.name !== undefined) await project.refreshProjects();
      receipt(t('projects.settings.savedReceipt'));
      return true;
    } catch (e) {
      const message =
        isLazuApiError(e) && e.code === 'version_conflict'
          ? errorMessage(e)
          : t('projects.settings.saveFailed');
      setError(message);
      if (!editor) errorReceipt(e);
      return false;
    } finally {
      setSaving(false);
    }
  };

  const openEditor = (next: Exclude<Editor, null>) => {
    if (!d) return;
    setError('');
    if (next === 'name') setNameDraft(d.name);
    if (next === 'budget')
      setBudgetDraft(draftFromMicro(d.settings.default_member_budget_microusd));
    if (next === 'cap')
      setBudgetDraft(draftFromMicro(d.settings.project_cap_microusd));
    setEditor(next);
  };

  const budgetValidation = validateBudget(budgetDraft);
  const submitEditor = async () => {
    if (!editor) return;
    let ok = false;
    if (editor === 'name') {
      if (!nameDraft.trim()) return;
      ok = await save({ name: nameDraft.trim() });
    } else if (budgetValidation.ok) {
      ok = await save({
        settings:
          editor === 'budget'
            ? { default_member_budget_microusd: budgetValidation.micro }
            : { project_cap_microusd: budgetValidation.micro },
      });
    }
    if (ok) setEditor(null);
  };

  const openDissolve = (open: boolean) => {
    setDissolveError('');
    setDissolveOpen(open);
  };
  const dissolve = async () => {
    if (!project.client || !project.current || !d) return;
    setDissolving(true);
    setDissolveError('');
    try {
      await project.client.dissolveProject(project.current.id, d.name);
      setDissolveOpen(false);
      await project.refreshProjects();
      await invalidate('all');
      receipt(t('projects.settings.dissolvedReceipt', { name: d.name }));
      navigate('/console');
    } catch (e) {
      // The dissolve is one transaction: a refusal changed nothing. A lost
      // answer did not say, and its own sentence says the outcome is unknown.
      setDissolveError(
        isRefusal(e)
          ? t('projects.settings.dissolveFailed', { reason: errorMessage(e) })
          : errorMessage(e),
      );
    } finally {
      setDissolving(false);
    }
  };

  const openPortal = async () => {
    if (!project.client || !project.current) return;
    const pending = reserveExternalWindow();
    setPortalBusy(true);
    try {
      const { url } = await project.client.getPortalUrl(project.current.id);
      openReservedWindow(pending, url);
    } catch (e) {
      pending?.close();
      if (isLazuApiError(e) && e.code === 'no_billing_customer') {
        setMissingPortalProject(project.current.id);
      } else {
        errorReceipt(e);
      }
    } finally {
      setPortalBusy(false);
    }
  };

  const billing = wallet.data?.billing_details;
  const billingLine = billing?.name
    ? [billing.name, billing.address?.city, billing.tax_ids[0]?.value]
        .filter(Boolean)
        .join(' · ')
    : t('projects.settings.billingNone');
  const totalMembers = (members.data ?? []).length;
  const memberCount = (members.data ?? []).filter(
    (m) => m.role !== 'owner',
  ).length;
  const activeKeyCount = (tokens.data ?? []).filter(
    (k) => k.status === 'enabled',
  ).length;
  // Dissolving stops every Key that is not the owner's own; the count is the
  // ones still working, the rest are already stopped.
  const otherKeyCount = (tokens.data ?? []).filter(
    (k) => k.owner?.id !== project.viewerId && k.status === 'enabled',
  ).length;
  const topupLabel = (value: ProjectSettings['who_can_topup']) =>
    value === 'owner'
      ? t('projects.settings.ownerOnly')
      : t('projects.settings.ownerAndAdmin');
  const pending = <PendingValue chars={8} />;
  const allocated = d?.allocation.member_caps_microusd ?? 0;
  const projectDisplayName = d?.name || project.currentName || '';
  const capSummary = d
    ? d.settings.project_cap_microusd === null
      ? t('projects.budget.notSet')
      : formatUSD(d.settings.project_cap_microusd)
    : null;
  const portalMissing = missingPortalProject === project.current?.id;

  return (
    <ConsolePage
      appearance='review'
      className='pj-page pj-settings-page'
      title={t('projects.settings.title')}
    >
      <div className='pj-set-stack'>
        {detail.isError ||
        wallet.isError ||
        members.isError ||
        tokens.isError ? (
          <ErrLine>
            {t('projects.key.form.unavailable')}{' '}
            <Button
              variant='secondary'
              size='sm'
              onClick={() => {
                void detail.refetch();
                void wallet.refetch();
                void members.refetch();
                void tokens.refetch();
              }}
            >
              {t('projects.key.form.retry')}
            </Button>
          </ErrLine>
        ) : null}

        <section className='set-card pj-hero'>
          <div className='pj-hero__who'>
            <span aria-hidden='true' className='pj-hero__av'>
              {projectInitials(projectDisplayName)}
            </span>
            <div className='pj-hero__text'>
              <span className='pj-hero__name'>
                {projectDisplayName || pending}
              </span>
              <span className='pj-hero__meta'>
                {d ? (
                  <>
                    {t('projects.settings.owner')}{' '}
                    <span className='pm-mono'>{d.owner.username}</span>
                    {members.data ? (
                      <>
                        {' · '}
                        {t('projects.settings.heroMembers', {
                          count: totalMembers,
                          defaultValue: '{{count}} 名成员',
                        })}
                      </>
                    ) : null}
                    {tokens.data ? (
                      <>
                        {' · '}
                        {t('projects.settings.heroKeys', {
                          count: activeKeyCount,
                          defaultValue: '{{count}} 把 Key',
                        })}
                      </>
                    ) : null}
                  </>
                ) : (
                  pending
                )}
              </span>
            </div>
          </div>
          <button
            className='pj-cap-pill'
            data-owns-chrome=''
            disabled={!d}
            onClick={() => openEditor('cap')}
            type='button'
          >
            <span>{t('projects.settings.projectCap')}</span>
            <strong>{capSummary ?? pending}</strong>
            {d && d.settings.project_cap_microusd !== null ? (
              <span className='pj-cap-pill__sub'>
                ·{' '}
                {t('projects.settings.allocated', {
                  amount: formatUSDShort(allocated),
                })}
              </span>
            ) : null}
            <ChevronRight
              aria-hidden='true'
              className='set-row__chev'
              size={13}
            />
          </button>
        </section>

        <div className='pj-set-cols2'>
          <SettingsCard
            footer={
              <>
                <span>{t('projects.settings.group.projectSub')}</span>
                <span>{t('projects.settings.portalAfterFirstPayment')}</span>
              </>
            }
            stretch
            title={t('projects.settings.group.project')}
          >
            <SettingsRow
              actionLabel={t('projects.settings.edit')}
              disabled={!d}
              hint={t('projects.settings.nameHint')}
              icon={<Folder size={15} />}
              label={t('projects.settings.name')}
              onClick={() => openEditor('name')}
              value={d ? d.name : pending}
            />
            <SettingsRow
              hint={t('projects.settings.ownerHint')}
              icon={<User size={15} />}
              label={t('projects.settings.owner')}
              monoValue
              value={d ? d.owner.username : pending}
            />
            <SettingsRow
              actions={
                d ? (
                  <Select
                    aria-label={t('projects.settings.whoCanTopup')}
                    className='set-sel-in'
                    disabled={saving}
                    value={d.settings.who_can_topup}
                    onValueChange={(value) => {
                      const next = value as ProjectSettings['who_can_topup'];
                      if (next !== d.settings.who_can_topup) {
                        void save({ settings: { who_can_topup: next } });
                      }
                    }}
                  >
                    <SelectItem value='owner_admin'>
                      {topupLabel('owner_admin')}
                    </SelectItem>
                    <SelectItem value='owner'>{topupLabel('owner')}</SelectItem>
                  </Select>
                ) : (
                  pending
                )
              }
              hint={t('projects.settings.whoCanTopupHint')}
              icon={<CreditCard size={15} />}
              label={t('projects.settings.whoCanTopup')}
            />
            <SettingsRow
              actionIcon={
                <ExternalLink
                  aria-hidden='true'
                  className='set-row__chev'
                  size={14}
                />
              }
              actionLabel={
                portalMissing ? undefined : t('projects.settings.manage')
              }
              actions={
                portalMissing ? (
                  <span className='set-row__ro'>
                    {t('projects.settings.portalAfterFirstPayment')}
                  </span>
                ) : undefined
              }
              disabled={portalBusy || !wallet.data}
              hint={t('projects.settings.billingHint')}
              icon={<FileText size={15} />}
              label={t('projects.settings.billing')}
              onClick={portalMissing ? undefined : () => void openPortal()}
              value={wallet.data ? billingLine : <PendingValue chars={12} />}
            />
          </SettingsCard>

          <SettingsCard
            footer={
              <>
                <span>{t('projects.settings.resetTime')}</span>
                <span className='pm-mono'>
                  {t('projects.settings.resetValue')}
                </span>
              </>
            }
            stretch
            title={t('projects.settings.group.defaults')}
          >
            <SettingsRow
              actionLabel={t('projects.settings.editValue')}
              disabled={!d}
              hint={t('projects.settings.newMemberBudgetHint')}
              icon={<DollarSign size={15} />}
              label={t('projects.memberEdit.budget')}
              monoValue
              onClick={() => openEditor('budget')}
              value={
                d
                  ? d.settings.default_member_budget_microusd === null
                    ? t('projects.budget.unlimited')
                    : t('projects.settings.perMonth', {
                        amount: formatUSD(
                          d.settings.default_member_budget_microusd,
                        ),
                      })
                  : pending
              }
            />
            <SettingsRow
              actions={
                d ? (
                  <Select
                    aria-label={t('projects.settings.budgetReminder')}
                    className='set-sel-in set-sel-in--mono'
                    disabled={saving}
                    value={String(d.settings.warning_pct)}
                    onValueChange={(value) => {
                      const next = Number(value);
                      if (next !== d.settings.warning_pct) {
                        void save({ settings: { warning_pct: next } });
                      }
                    }}
                  >
                    {WARNING_OPTIONS.map((opt) => (
                      <SelectItem key={opt} value={String(opt)}>
                        {opt}%
                      </SelectItem>
                    ))}
                  </Select>
                ) : (
                  pending
                )
              }
              hint={t('projects.settings.budgetReminderHint')}
              icon={<Bell size={15} />}
              label={t('projects.settings.budgetReminder')}
            />
            <div className='set-row set-row--stack'>
              <div className='set-row__head'>
                <div className='set-row__left'>
                  <span aria-hidden='true' className='set-row__icon'>
                    <Lightbulb size={15} />
                  </span>
                  <div className='set-row__copy'>
                    <span className='set-row__lb'>
                      {t('projects.settings.effort')}
                    </span>
                    <span className='set-row__hint'>
                      {t('projects.settings.effortHint')}
                    </span>
                  </div>
                </div>
                {d ? (
                  <EffortCapBadge
                    allLabel={t('projects.budget.unlimited')}
                    cap={d.settings.default_reasoning_effort_cap}
                  />
                ) : null}
              </div>
              <div
                className='pj-effort-control'
                data-testid='project-effort-setting'
              >
                {d ? (
                  <EffortCapControl
                    aria-label={t('projects.settings.effort')}
                    disabled={!d || saving}
                    onChange={(next) =>
                      void save({
                        settings: { default_reasoning_effort_cap: next },
                      })
                    }
                    value={d.settings.default_reasoning_effort_cap ?? ''}
                  />
                ) : (
                  <div
                    style={{
                      visibility: revealDetail ? 'visible' : 'hidden',
                    }}
                  >
                    <PendingBlock height={42} />
                  </div>
                )}
              </div>
            </div>
            <SettingsRow
              actionLabel={t('projects.settings.editValue')}
              disabled={!d}
              hint={t('projects.settings.projectCapHint')}
              icon={<Shield size={15} />}
              label={t('projects.settings.projectCap')}
              monoValue
              onClick={() => openEditor('cap')}
              prefixActions={
                d && d.settings.project_cap_microusd !== null ? (
                  <span className='set-badge pm-mono'>
                    {t('projects.settings.allocated', {
                      amount: formatUSDShort(allocated),
                    })}
                  </span>
                ) : null
              }
              value={capSummary ?? pending}
            />
          </SettingsCard>
        </div>

        <SettingsCard>
          <SettingsRow
            danger
            disabled={
              !d ||
              !members.data ||
              !tokens.data ||
              members.isError ||
              tokens.isError
            }
            hint={t('projects.settings.dissolveNote')}
            icon={<X size={15} />}
            inlineHint
            label={t('projects.settings.dissolve')}
            onClick={() => openDissolve(true)}
            triggerClassName='pj-settings-dissolve'
            value={t('projects.settings.dissolveEllipsis')}
          />
        </SettingsCard>
      </div>

      <Modal
        busy={saving}
        className='pj-modal pj-modal--member'
        closeLabel={t('common.close', { defaultValue: '关闭' })}
        onOpenChange={(open) => {
          if (!open) setEditor(null);
        }}
        open={editor !== null}
        title={
          editor === 'name'
            ? t('projects.settings.name')
            : editor === 'budget'
              ? t('projects.settings.newMemberBudget')
              : t('projects.settings.projectCap')
        }
        body={
          <div className='pj-medit'>
            {editor === 'name' ? (
              <div className='pj-medit__f'>
                <Input
                  aria-label={t('projects.settings.name')}
                  onChange={(e) => setNameDraft(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') void submitEditor();
                  }}
                  value={nameDraft}
                />
                <p className='pj-medit__hint'>
                  {t('projects.settings.nameHint')}
                </p>
              </div>
            ) : (
              <div className='pj-medit__f'>
                <BudgetPicker
                  draft={budgetDraft}
                  label={
                    editor === 'budget'
                      ? t('projects.settings.newMemberBudget')
                      : t('projects.settings.projectCap')
                  }
                  onChange={setBudgetDraft}
                  quick={editor === 'budget' ? [50, 100, 500] : []}
                  size='sm'
                />
                <p className='pj-medit__hint'>
                  {budgetErrorText(budgetDraft, t) ||
                    (editor === 'budget'
                      ? t('projects.settings.newMemberBudgetHint')
                      : t('projects.settings.projectCapHint'))}
                </p>
              </div>
            )}
            {error ? <ErrLine>{error}</ErrLine> : null}
          </div>
        }
        footer={
          <div className='pj-modal__foot'>
            <Button
              disabled={saving}
              onClick={() => setEditor(null)}
              variant='secondary'
            >
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button
              disabled={
                editor === 'name' ? !nameDraft.trim() : !budgetValidation.ok
              }
              loading={saving}
              onClick={() => void submitEditor()}
              variant='primary'
            >
              {t('common.save', { defaultValue: '保存' })}
            </Button>
          </div>
        }
      />

      <GateModal
        busy={dissolving}
        busyLabel={t('projects.settings.dissolving')}
        confirmLabel={t('projects.settings.dissolveConfirm')}
        error={dissolveError || undefined}
        gate={{
          type: 'typed',
          expected: d?.name ?? '',
          label: t('projects.settings.typeNameToConfirm', {
            name: d?.name ?? '',
          }),
        }}
        onConfirm={dissolve}
        onOpenChange={openDissolve}
        open={dissolveOpen}
        title={t('projects.settings.dissolveTitle', { name: d?.name ?? '' })}
        body={
          <div className='pj-gate__lines'>
            <p>
              {memberCount === 0
                ? t('projects.settings.dissolveNoMembers')
                : otherKeyCount === 0
                  ? t('projects.settings.dissolveMembersOnly', {
                      members: memberCount,
                    })
                  : t('projects.settings.dissolveMembers', {
                      members: memberCount,
                      keys: otherKeyCount,
                    })}
            </p>
            <p>{t('projects.settings.dissolveKeeps')}</p>
            <p>{t('projects.settings.dissolveFinal')}</p>
          </div>
        }
      />
    </ConsolePage>
  );
}
