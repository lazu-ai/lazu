import { surfaceForPath } from '../../extensions';

const consoleRouteLoaders: Record<string, () => Promise<unknown>> = {
  '/console': () => import('../../pages/Dashboard'),
  '/console/health': () => import('../../pages/ChannelHealth'),
  '/console/model-ops': () => import('../../pages/ModelOps'),
  '/console/personal': () =>
    import('../../components/settings/PersonalSetting'),
  '/console/models': () => import('../../pages/Routes'),
  '/console/audit': () => import('../../pages/AuditLogs'),
  '/console/setting': () => import('../../pages/Setting'),
  '/console/token': () => import('../../pages/Token'),
  '/console/developer': () => import('../../pages/Developer'),
  '/console/usage': () => import('../../pages/Usage'),
  '/console/tasks': () => import('../../pages/Tasks/TasksPage'),
  '/console/wallet': () => import('../../pages/Wallet'),
  '/console/wallet/statements': () =>
    import('../../pages/Wallet/StatementsPage'),
  '/console/organizations': () => import('../../pages/Organizations'),
};

export const preloadConsoleRoute = (pathname: string) => {
  const loader =
    consoleRouteLoaders[pathname] ?? surfaceForPath(pathname)?.preload;
  if (loader) void loader().catch(() => undefined);
};
