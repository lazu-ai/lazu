import { LayoutGrid, Mail, Shield, UserPlus, Users } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import AccessAddresses from './AccessAddresses';
import RateLimitSummary from './RateLimitSummary';
import { webExtensions } from '../../../extensions';
import { useSettingsNavigationBlocked } from '../headerActions';
import { accessDefaults, accessSchema } from '../schemas';
import { SettingsGroupPage, type SettingSection } from '../settingsRuntime';
import type { TFunction } from 'i18next';

const createSections = (
  t: TFunction,
  navigationBlocked: boolean,
): SettingSection[] => [
  {
    id: 'registration',
    title: t('page.console.settingV2.access.registration.title'),
    fields: [
      {
        key: 'RegisterEnabled',
        kind: 'boolean',
        icon: <UserPlus size={15} />,
        label: t('page.console.settingV2.access.field.register'),
        description: t('page.console.settingV2.access.field.registerHelp'),
        danger: true,
      },
      {
        key: 'EmailCodeAuthEnabled',
        kind: 'boolean',
        icon: <Mail size={15} />,
        label: t('page.console.settingV2.access.field.emailCodeAuth'),
        description: t('page.console.settingV2.access.field.emailCodeAuthHelp'),
      },
      {
        key: 'EmailDomainRestrictionEnabled',
        kind: 'boolean',
        icon: <Shield size={15} />,
        label: t('page.console.settingV2.access.field.domainRestriction'),
        description: t(
          'page.console.settingV2.access.field.domainRestrictionHelp',
        ),
      },
      {
        key: 'EmailDomainWhitelist',
        kind: 'chips',
        indent: true,
        separator: 'csv',
        label: t('page.console.settingV2.access.field.domainWhitelist'),
        description: t(
          'page.console.settingV2.access.field.domainWhitelistHelp',
        ),
        placeholder: t(
          'page.console.settingV2.access.field.domainPlaceholder',
          { defaultValue: 'example.com' },
        ),
      },
    ],
    footer: (
      <div className='set-card__ft'>
        <span className='set-card__ft-group'>
          <span aria-hidden='true' className='set-dot set-dot--ok' />
          {t('page.console.settingV2.access.registration.footerLeft', {
            defaultValue: 'OAuth 与发信凭据由部署环境托管',
          })}
        </span>
        <span>
          {t('page.console.settingV2.access.registration.footerRight', {
            defaultValue: '仅控运行开关',
          })}
        </span>
      </div>
    ),
  },
  {
    id: 'deployment',
    title: t('page.console.settingV2.access.deployment.title'),
    fields: [
      {
        key: 'SidebarModulePreset',
        kind: 'select',
        icon: <LayoutGrid size={15} />,
        label: t('page.console.settingV2.access.field.sidebarPreset'),
        description: t('page.console.settingV2.access.field.sidebarPresetHelp'),
        options: [
          {
            label: t('page.console.settingV2.access.option.saas'),
            value: 'saas',
          },
          {
            label: t('page.console.settingV2.access.option.selfHosted'),
            value: 'self-hosted',
          },
        ],
      },
      ...webExtensions().flatMap(
        (extension) => extension.deploymentSettings?.fields(t) ?? [],
      ),
      {
        key: 'ProjectsEnabled',
        kind: 'boolean',
        icon: <Users size={15} />,
        label: t('page.console.settingV2.access.field.projects'),
        description: t('page.console.settingV2.access.field.projectsHelp'),
      },
      {
        key: 'ProjectsAllowedUsers',
        kind: 'chips',
        indent: true,
        separator: 'csv',
        label: t('page.console.settingV2.access.field.projectsAllowlist'),
        description: t(
          'page.console.settingV2.access.field.projectsAllowlistHelp',
        ),
        placeholder: t(
          'page.console.settingV2.access.field.projectsAllowlistPlaceholder',
          { defaultValue: 'usr_01ABCDEF...' },
        ),
      },
    ],
  },
  {
    id: 'access-addresses',
    title: t('page.console.settingV2.access.addresses.title', {
      defaultValue: 'API 接入地址',
    }),
    meta: t('page.console.settingV2.access.addresses.independentSave', {
      defaultValue: '独立保存',
    }),
    body: <AccessAddresses />,
    fields: [],
  },
  {
    id: 'rate-limits',
    title: t('page.console.settingV2.access.rateLimits.title', {
      defaultValue: '速率限制',
    }),
    headerAction: navigationBlocked ? (
      <span className='set-card__note' role='status'>
        {t('page.console.settingV2.access.rateLimits.saveFirst', {
          defaultValue: '请先保存或撤销本页改动',
        })}
      </span>
    ) : undefined,
    body: <RateLimitSummary navigationBlocked={navigationBlocked} />,
    fields: [],
  },
];

export default function AccessSetting() {
  const { t } = useTranslation();
  const navigationBlocked = useSettingsNavigationBlocked();

  const sections = useMemo(
    () => createSections(t, navigationBlocked),
    [t, navigationBlocked],
  );

  return (
    <SettingsGroupPage
      defaults={{
        ...accessDefaults,
        ...Object.assign(
          {},
          ...webExtensions().map(
            (extension) => extension.deploymentSettings?.defaults ?? {},
          ),
        ),
      }}
      schema={accessSchema.extend(
        Object.assign(
          {},
          ...webExtensions().map(
            (extension) => extension.deploymentSettings?.schema ?? {},
          ),
        ),
      )}
      sections={sections}
      title={t('page.console.settingV2.access.title')}
    />
  );
}
