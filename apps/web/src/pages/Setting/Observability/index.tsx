import { Calendar, Monitor, OctagonAlert, Shield } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { observabilityDefaults, observabilitySchema } from '../schemas';
import { SettingsGroupPage, type SettingSection } from '../settingsRuntime';
import type { TFunction } from 'i18next';

const createSections = (t: TFunction): SettingSection[] => [
  {
    id: 'usage-rollup',
    title: t('page.console.settingV2.obs.rollup.title', {
      defaultValue: '用量汇总',
    }),
    fields: [
      {
        key: 'DataExportDefaultTime',
        kind: 'select',
        control: 'segmented',
        icon: <Calendar size={15} />,
        label: t('page.console.settingV2.obs.field.defaultTimeRange'),
        description: t('page.console.settingV2.obs.field.defaultTimeRangeHelp'),
        options: [
          { label: t('page.console.settingV2.ops.option.hour'), value: 'hour' },
          { label: t('page.console.settingV2.ops.option.day'), value: 'day' },
          { label: t('page.console.settingV2.ops.option.week'), value: 'week' },
        ],
      },
    ],
  },
  {
    id: 'channel-health',
    title: t('page.console.settingV2.obs.health.title'),
    fields: [
      {
        key: 'AutomaticDisableChannel',
        kind: 'group',
        icon: <Shield size={15} />,
        danger: true,
        label: t('page.console.settingV2.ops.field.autoDisable'),
        description: t('page.console.settingV2.ops.field.autoDisableHelp'),
        parts: [
          { key: 'AutomaticDisableChannelEnabled', kind: 'boolean' },
          {
            key: 'ChannelDisableThreshold',
            kind: 'number',
            lead: t('page.console.settingV2.obs.lead.responseOver', {
              defaultValue: '探活超时',
            }),
            unit: t('page.console.settingV2.upstream.unit.seconds', {
              defaultValue: '秒',
            }),
          },
        ],
      },
      {
        key: 'AutomaticEnableChannelEnabled',
        kind: 'boolean',
        indent: true,
        label: t('page.console.settingV2.ops.field.autoEnable'),
        description: t('page.console.settingV2.ops.field.autoEnableHelp'),
      },
      {
        key: 'AutomaticDisableKeywords',
        kind: 'textarea',
        icon: <OctagonAlert size={15} />,
        label: t('page.console.settingV2.obs.field.disableKeywords'),
        description: t('page.console.settingV2.obs.field.disableKeywordsHelp'),
      },
    ],
    footer: (
      <div className='set-card__ft'>
        <span>
          {t('page.console.settingV2.obs.health.footerLeft', {
            defaultValue: '节点实时健康见「模型状态」',
          })}
        </span>
        <span>
          {t('page.console.settingV2.obs.health.footerRight', {
            defaultValue: '保存自动转小写',
          })}
        </span>
      </div>
    ),
  },
  {
    id: 'host-guard',
    title: t('page.console.settingV2.obs.host.title', {
      defaultValue: '主机过载保护',
    }),
    fields: [
      {
        key: 'performance_setting.monitor_enabled',
        kind: 'boolean',
        icon: <Monitor size={15} />,
        label: t('page.console.settingV2.obs.field.hostMonitor'),
        description: t('page.console.settingV2.obs.field.hostMonitorHelp'),
      },
      {
        key: 'performance_setting.thresholds',
        kind: 'group',
        indent: true,
        label: t('page.console.settingV2.obs.field.hostThresholds'),
        description: t('page.console.settingV2.obs.field.hostThresholdsHelp'),
        parts: [
          {
            key: 'performance_setting.monitor_cpu_threshold',
            kind: 'number',
            lead: 'CPU',
            unit: '%',
          },
          {
            key: 'performance_setting.monitor_memory_threshold',
            kind: 'number',
            lead: t('page.console.settingV2.obs.lead.memory', {
              defaultValue: '内存',
            }),
            unit: '%',
          },
          {
            key: 'performance_setting.monitor_disk_threshold',
            kind: 'number',
            lead: t('page.console.settingV2.obs.lead.disk', {
              defaultValue: '磁盘',
            }),
            unit: '%',
          },
        ],
      },
      {
        key: 'performance_setting.monitor_active_connections_threshold',
        kind: 'number',
        indent: true,
        width: 'xs',
        unit: t('page.console.settingV2.obs.unit.connections', {
          defaultValue: '个',
        }),
        label: t('page.console.settingV2.obs.field.hostConnections'),
        description: t('page.console.settingV2.obs.field.hostConnectionsHelp'),
      },
    ],
  },
];

export default function ObservabilitySetting() {
  const { t } = useTranslation();
  const sections = useMemo(() => createSections(t), [t]);

  return (
    <SettingsGroupPage
      defaults={observabilityDefaults}
      schema={observabilitySchema}
      sections={sections}
      title={t('page.console.settingV2.obs.title')}
    />
  );
}
