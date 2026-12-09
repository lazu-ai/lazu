import {
  Activity,
  Bell,
  Clock,
  CreditCard,
  DollarSign,
  Mail,
} from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { billingDefaults, billingSchema } from '../schemas';
import { SettingsGroupPage, type SettingSection } from '../settingsRuntime';
import type { TFunction } from 'i18next';

const DEFAULT_REMIND_DAYS = ['1', '3', '7', '15', '30'];
const normalizeRemindDays = (items: string[]) => {
  const days = [
    ...new Set(
      items
        .map((item) => Number(item))
        .filter((d) => Number.isInteger(d) && d > 0),
    ),
  ].sort((a, b) => a - b);
  if (!days.length) return DEFAULT_REMIND_DAYS;
  if (days[0] !== 1) days.unshift(1);
  return days.map(String);
};

const createSections = (t: TFunction): SettingSection[] => [
  {
    id: 'inflow',
    title: t('page.console.settingV2.billing.inflow.title', {
      defaultValue: '充值与额度',
    }),
    fields: [
      {
        key: 'QuotaForNewUser',
        kind: 'money',
        icon: <DollarSign size={15} />,
        prefix: '$',
        width: 'sm',
        label: t('page.console.settingV2.ops.field.quotaForNewUser'),
        description: t('page.console.settingV2.ops.field.quotaForNewUserHelp'),
      },
      {
        key: 'MinTopUpUSD',
        kind: 'number',
        icon: <CreditCard size={15} />,
        prefix: '$',
        width: 'sm',
        label: t('page.console.settingV2.billing.field.minTopUp'),
        description: t('page.console.settingV2.billing.field.minTopUpHelp'),
      },
    ],
    footer: (
      <div className='set-card__ft'>
        <span>
          {t('page.console.settingV2.billing.inflow.footerLeft', {
            defaultValue: '模型售价在「模型与供应」维护 · 折扣在「用户」配置',
          })}
        </span>
        <span>
          {t('page.console.settingV2.billing.inflow.footerRight', {
            defaultValue: 'Stripe 凭据由部署环境托管',
          })}
        </span>
      </div>
    ),
  },
  {
    id: 'charging',
    title: t('page.console.settingV2.billing.charging.title', {
      defaultValue: '请求预留',
    }),
    fields: [
      {
        key: 'PreConsumedQuota',
        kind: 'number',
        icon: <Clock size={15} />,
        unit: t('page.console.settingV2.billing.field.tokensUnit', {
          defaultValue: 'tokens',
        }),
        width: 'token',
        label: t('page.console.settingV2.billing.field.preConsumed'),
        description: t('page.console.settingV2.billing.field.preConsumedHelp'),
      },
    ],
  },
  {
    id: 'refusal',
    title: t('page.console.settingV2.billing.refusal.title', {
      defaultValue: '余额预警',
    }),
    fields: [
      {
        key: 'email_setting.low_balance_enabled',
        kind: 'boolean',
        icon: <Bell size={15} />,
        label: t('page.console.settingV2.billing.field.lowBalance'),
        description: t('page.console.settingV2.billing.field.lowBalanceHelp'),
      },
      {
        key: 'email_setting.low_balance_threshold_usd',
        kind: 'number',
        indent: true,
        prefix: '$',
        width: 'sm',
        label: t('page.console.settingV2.billing.field.lowBalanceThreshold'),
        description: t(
          'page.console.settingV2.billing.field.lowBalanceThresholdHelp',
        ),
      },
      {
        key: 'email_setting.low_balance_remind_days',
        kind: 'chips',
        chipKind: 'number',
        lockedChips: ['1'],
        normalizeList: normalizeRemindDays,
        indent: true,
        label: t('page.console.settingV2.billing.field.remindDays'),
        description: t('page.console.settingV2.billing.field.remindDaysHelp'),
        placeholder: '14',
      },
      {
        key: 'email_setting.low_balance_runway_days',
        kind: 'number',
        icon: <Activity size={15} />,
        width: 'sm',
        unit: t('page.console.settingV2.billing.field.daysUnit', {
          defaultValue: '天',
        }),
        label: t('page.console.settingV2.billing.field.runwayDays'),
        description: t('page.console.settingV2.billing.field.runwayDaysHelp'),
      },
    ],
  },
  {
    id: 'notice',
    title: t('page.console.settingV2.billing.notice.title', {
      defaultValue: '通知邮件',
    }),
    fields: [
      {
        key: 'email_setting.balance_change_enabled',
        kind: 'boolean',
        icon: <Mail size={15} />,
        label: t('page.console.settingV2.billing.field.balanceChange'),
        description: t(
          'page.console.settingV2.billing.field.balanceChangeHelp',
        ),
      },
    ],
    footer: (
      <div className='set-card__ft'>
        <span>
          {t('page.console.settingV2.billing.notice.footerLeft', {
            defaultValue: '邮件文案与版式固定在代码中',
          })}
        </span>
        <span>
          {t('page.console.settingV2.billing.notice.footerRight', {
            defaultValue: '调用扣费不发',
          })}
        </span>
      </div>
    ),
  },
];

export default function BillingSetting() {
  const { t } = useTranslation();
  const sections = useMemo(() => createSections(t), [t]);

  return (
    <SettingsGroupPage
      defaults={billingDefaults}
      schema={billingSchema}
      sections={sections}
      title={t('page.console.settingV2.billing.title')}
    />
  );
}
