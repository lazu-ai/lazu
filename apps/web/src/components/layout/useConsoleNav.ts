/* The console's navigation, computed once for every place that lists it: the
 * desktop sidebar, the phone's navigation sheet and the ⌘K palette. They used
 * to keep their own lists, and a page could be in one and missing from the
 * other. */
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { shouldRenderSidebarSection } from './sidebarVisibility';
import { useConsoleScope } from '../../context/ConsoleScope';
import { useStatus } from '../../context/Status';
import { extensionSidebarEntries } from '../../extensions';
import { useProject } from '../../features/projects/ProjectContext';
import { getDocsBaseURL } from '../../helpers/brandUrls';
import { resolveGatewayHref } from '../../helpers/gatewayNavigation';
import { useSidebar } from '../../hooks/common/useSidebar';

const ROUTER_MAP = {
  token: '/console/token',
  wallet: '/console/wallet',
  user: '/console/organizations',
  usage: '/console/usage',
  tasks: '/console/tasks',
  audit: '/console/audit',
  setting: '/console/setting',
  announcements: '/console/ops',
  detail: '/console',
  model_ops: '/console/model-ops',
  model_market: '/console/models',
  channel_health: '/console/health',
  developer: '/console/developer',
  personal: '/console/personal',
  project_members: '/console/project/members',
  project_settings: '/console/project/settings',
};

type RouterKey = keyof typeof ROUTER_MAP;
type ItemKey = RouterKey | 'docs' | (string & {});

export type ConsoleNavItem = {
  /** Set for entries that leave the console (docs): an anchor, not a Link. */
  href?: string;
  /** Icon key for getLucideIcon; extension entries bring their own. */
  iconKey: string;
  itemKey: ItemKey;
  label: string;
  /** Routes that open outside the console shell carry an outbound marker. */
  leavesConsole?: boolean;
  /** In-app route; absent when `href` is set. */
  to?: string;
};

type ConsoleNavSection = {
  items: ConsoleNavItem[];
  key: string;
  label: string;
};

type DraftItem = {
  allowed?: boolean;
  href?: string;
  iconKey?: string;
  itemKey: ItemKey;
  leavesConsole?: boolean;
  /** The sidebar module that switches this entry on; itemKey by default. */
  moduleKey?: string;
  text: string;
  to?: string;
};

/* Two independent axes decide visibility: the site role owns the
 * platform-admin section, the console scope owns the tenant sections, so the
 * admin group never asks the viewer to switch scope first. Admins keep their
 * own workspace group (their own keys, usage and wallet). */

export function useConsoleNav() {
  const { t } = useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  const statusState = useStatus();
  const status = statusState?.status;
  // A deployment can point documentation elsewhere at build time or at
  // runtime (general_setting.docs_link); the brand default is the floor.
  const docsHref =
    import.meta.env.VITE_BRAND_DOCS_URL ||
    status?.docs_link ||
    getDocsBaseURL();
  const { hasSectionVisibleModules, isModuleVisible, loading } = useSidebar();
  const { activeScope, availableScopes } = useConsoleScope();
  const platformUser = availableScopes.some(
    (scope) => scope.plane === 'platform',
  );
  const project = useProject();
  const projectShared = project.enabled && Boolean(project.current?.isShared);
  const projectManager = projectShared && project.isManager;
  const projectOwner = projectShared && project.isOwner;
  const projectMember = projectShared && !project.isManager;
  const projectSolo = project.isSoloOwner;
  const keysPaused = projectShared && project.current?.status !== 'active';

  const gatewayHref = useMemo(
    () =>
      resolveGatewayHref({
        canAdmin: platformUser,
        isModuleVisible,
        scopeKind: activeScope.kind,
      }),
    [activeScope.kind, isModuleVisible, platformUser],
  );

  const sections = useMemo<ConsoleNavSection[]>(() => {
    const visible = (items: DraftItem[], sectionKey: string) =>
      items.filter(
        (item) =>
          item.allowed !== false &&
          isModuleVisible(sectionKey, item.moduleKey ?? item.itemKey),
      );

    const drafts: Array<{ items: DraftItem[]; key: string; label: string }> = [
      {
        key: 'workspace',
        label: t('nav.sidebarWorkspace', { defaultValue: '工作台' }),
        items: visible(
          [
            {
              text: t('nav.sidebarDashboard', { defaultValue: '总览' }),
              itemKey: 'detail',
            },
            {
              text: t('nav.sidebarModels', { defaultValue: '模型' }),
              itemKey: 'model_market',
            },
            {
              // Next to 模型 on purpose: picking a model and judging whether
              // its lanes hold up are the same decision.
              text: t('nav.modelStatus', { defaultValue: '模型状态' }),
              itemKey: 'channel_health',
            },
            {
              text: t('nav.apiKeys', { defaultValue: 'API Keys' }),
              itemKey: 'token',
            },
            {
              text: t('nav.sidebarUsage', { defaultValue: '用量与日志' }),
              itemKey: 'usage',
            },
            {
              // Media jobs were a tab of 用量与日志 and share its switch.
              text: t('nav.sidebarTasks', { defaultValue: '生成任务' }),
              itemKey: 'tasks',
              moduleKey: 'usage',
            },
            {
              // Client setup reads the caller's own Keys, so it shows
              // wherever API Keys does.
              text: t('nav.developer', { defaultValue: '开发者接入' }),
              itemKey: 'developer',
              moduleKey: 'token',
            },
            ...extensionSidebarEntries()
              .filter((entry) => (entry.section ?? 'workspace') === 'workspace')
              .map((entry) => ({
                text: entry.label(t),
                itemKey: entry.moduleKey,
                to: entry.to,
                iconKey: entry.iconKey,
                allowed: entry.enabled ? entry.enabled(status) : true,
                leavesConsole: entry.leavesConsole,
              })),
          ],
          'workspace',
        ).concat({
          text: t('nav.docs', { defaultValue: '文档' }),
          itemKey: 'docs',
          href: docsHref,
        }),
      },
      /* Managers of a shared project get the full group; a solo owner gets
           the one entry that starts a team. Members never see it; their money
           lives under 账户 as 「我的预算」 in the wallet's slot. */
      {
        key: 'project',
        label: projectShared
          ? t('projects.nav.group', {
              name: project.currentName,
              defaultValue: '{{name}} · 项目',
            })
          : t('projects.nav.groupSolo', { defaultValue: '团队' }),
        items: projectManager
          ? [
              {
                text: t('projects.nav.members', {
                  defaultValue: '成员与预算',
                }),
                itemKey: 'project_members',
              },
              ...(projectOwner
                ? [
                    {
                      text: t('projects.nav.settings', {
                        defaultValue: '项目设置',
                      }),
                      itemKey: 'project_settings',
                    },
                  ]
                : []),
            ]
          : projectSolo
            ? [
                {
                  text: t('projects.nav.members', {
                    defaultValue: '成员与预算',
                  }),
                  itemKey: 'project_members',
                },
              ]
            : [],
      },
      {
        key: 'account',
        label: t('nav.sidebarAccount', { defaultValue: '账户' }),
        items: visible(
          [
            {
              text: projectMember
                ? t('projects.nav.myBudget', { defaultValue: '我的预算' })
                : t('nav.wallet', { defaultValue: '钱包' }),
              itemKey: 'wallet',
            },
            {
              text: t('nav.personalSettings', { defaultValue: '个人设置' }),
              itemKey: 'personal',
            },
          ],
          'account',
        ),
      },
      {
        key: 'admin',
        label: t('nav.platformAdmin', { defaultValue: '平台管理' }),
        items: visible(
          [
            {
              text: t('nav.sidebarOrganizations', { defaultValue: '用户' }),
              itemKey: 'user',
              allowed: platformUser,
            },
            {
              // 模型与供应: channels, models, pricing and routing in one place.
              text: t('nav.modelOps', { defaultValue: '模型与供应' }),
              itemKey: 'model_ops',
              allowed: platformUser,
            },
            {
              text: t('nav.ops', { defaultValue: '运营' }),
              itemKey: 'announcements',
              allowed: platformUser,
            },
            ...extensionSidebarEntries()
              .filter((entry) => entry.section === 'admin')
              .map((entry) => ({
                text: entry.label(t),
                itemKey: entry.moduleKey,
                to: entry.to,
                iconKey: entry.iconKey,
                allowed:
                  platformUser &&
                  (entry.enabled ? entry.enabled(status) : true),
                leavesConsole: entry.leavesConsole,
              })),
            {
              text: t('nav.auditLogs', { defaultValue: '审计日志' }),
              itemKey: 'audit',
              allowed: platformUser,
            },
            {
              text: t('nav.sidebarSettings', { defaultValue: '设置' }),
              itemKey: 'setting',
              allowed: platformUser,
            },
          ],
          'admin',
        ),
      },
    ];

    return drafts.flatMap((section) => {
      const items = section.items.filter(
        (item) => !(item.itemKey === 'token' && keysPaused),
      );
      const show = shouldRenderSidebarSection(
        items,
        section.key === 'project'
          ? items.length > 0
          : hasSectionVisibleModules(section.key),
      );
      if (!show) return [];
      return [
        {
          key: section.key,
          label: section.label,
          items: items.map((item) => ({
            href: item.href,
            iconKey: item.iconKey ?? item.itemKey,
            itemKey: item.itemKey,
            label: item.text,
            leavesConsole: item.leavesConsole,
            to: item.href
              ? undefined
              : (item.to ?? ROUTER_MAP[item.itemKey as RouterKey]),
          })),
        },
      ];
    });
  }, [
    docsHref,
    hasSectionVisibleModules,
    isModuleVisible,
    keysPaused,
    platformUser,
    project.currentName,
    projectManager,
    projectMember,
    projectOwner,
    projectShared,
    projectSolo,
    status,
    t,
  ]);

  return { docsHref, gatewayHref, loading, sections };
}
