import {
  Code2,
  ExternalLink,
  FileText,
  Image,
  Mail,
  Shield,
  Type,
} from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import EmailStatus from './EmailStatus';
import TelegramStatus from './TelegramStatus';
import { brandingDefaults, brandingSchema } from '../schemas';
import {
  SettingsGroupPage,
  type SettingDoc,
  type SettingSection,
} from '../settingsRuntime';
import type { TFunction } from 'i18next';

const LEGAL_LOCALES = [
  { suffix: 'zh', label: '简体中文' },
  { suffix: 'en', label: 'English' },
  { suffix: 'zh_tw', label: '繁體中文' },
  { suffix: 'ja', label: '日本語' },
];

const localeDocs = (prefix: string): SettingDoc[] =>
  LEGAL_LOCALES.map((locale) => ({
    key: `${prefix}${locale.suffix}`,
    label: locale.label,
  }));

const createSections = (
  t: TFunction,
  emailFooter: SettingSection['footer'],
  telegramBody: SettingSection['body'],
): SettingSection[] => [
  {
    id: 'brand',
    title: t('page.console.settingV2.branding.brand.title'),
    fields: [
      {
        key: 'SystemName',
        kind: 'text',
        icon: <Type size={15} />,
        label: t('page.console.settingV2.branding.field.systemName'),
        description: t('page.console.settingV2.branding.field.systemNameHelp'),
      },
      {
        key: 'Logo',
        kind: 'text',
        icon: <Image size={15} />,
        mono: true,
        label: 'Logo',
        description: t('page.console.settingV2.branding.field.logoHelp'),
        placeholder: 'https://example.com/logo.svg',
      },
      {
        key: 'general_setting.docs_link',
        kind: 'text',
        icon: <ExternalLink size={15} />,
        mono: true,
        label: t('page.console.settingV2.branding.field.docsLink'),
        description: t('page.console.settingV2.branding.field.docsLinkHelp'),
      },
      {
        key: 'Footer',
        kind: 'textarea',
        icon: <Code2 size={15} />,
        previewHtml: true,
        label: t('page.console.settingV2.branding.field.footer', {
          defaultValue: '公开页脚',
        }),
        description: t('page.console.settingV2.branding.field.footerHelp'),
      },
    ],
  },
  {
    id: 'legal',
    title: t('page.console.settingV2.branding.legal.title', {
      defaultValue: '法律文本',
    }),
    fields: [
      {
        key: 'legal.user_agreement',
        kind: 'docs',
        icon: <FileText size={15} />,
        docs: localeDocs('legal.user_agreement_'),
        label: t('page.console.settingV2.branding.legal.userAgreement.title'),
        placeholder: t(
          'page.console.settingV2.branding.legal.userAgreement.placeholder',
        ),
      },
      {
        key: 'legal.privacy_policy',
        kind: 'docs',
        icon: <Shield size={15} />,
        docs: localeDocs('legal.privacy_policy_'),
        label: t('page.console.settingV2.branding.legal.privacyPolicy.title'),
        placeholder: t(
          'page.console.settingV2.branding.legal.privacyPolicy.placeholder',
        ),
      },
    ],
    footer: (
      <div className='set-card__ft'>
        <span>
          {t('page.console.settingV2.branding.legal.footerLeft', {
            defaultValue: '填任一语言即在登录注册页要求勾选同意',
          })}
        </span>
        <span>
          {t('page.console.settingV2.branding.legal.footerRight', {
            defaultValue: '留空自动回退',
          })}
        </span>
      </div>
    ),
  },
  {
    id: 'email',
    title: t('page.console.settingV2.branding.emailTemplates.title'),
    fields: [
      {
        key: 'email_setting.admin_email',
        kind: 'text',
        icon: <Mail size={15} />,
        mono: true,
        label: t('page.console.settingV2.billing.field.adminEmail'),
        description: t('page.console.settingV2.billing.field.adminEmailHelp'),
        placeholder: 'ops@example.com',
      },
    ],
    footer: emailFooter,
  },
  {
    id: 'telegram',
    title: t('page.console.settingV2.branding.telegram.title', {
      defaultValue: 'Telegram 告警',
    }),
    body: telegramBody,
    fields: [],
  },
];

export default function BrandingSetting() {
  const { t } = useTranslation();
  const sections = useMemo(
    () => createSections(t, <EmailStatus />, <TelegramStatus />),
    [t],
  );

  return (
    <SettingsGroupPage
      defaults={brandingDefaults}
      schema={brandingSchema}
      sections={sections}
      title={t('page.console.settingV2.branding.title')}
    />
  );
}
