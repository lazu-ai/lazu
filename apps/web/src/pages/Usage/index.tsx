import { lazy, Suspense, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Navigate, useSearchParams } from 'react-router-dom';
import { UsageHeadSlotContext } from './headSlot';
import { UsageRangeSeg } from './UsageRangeSeg';
import ConsolePage from '../../components/ui/console-page';
import { LoadingState } from '../../components/ui/loading-state';
import { Tabs, TabsList, TabsTrigger } from '../../components/ui/tabs';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import { useSidebar } from '../../hooks/common/useSidebar';
import './usage-page.css';

const Log = lazy(() => import('../Log'));

/* The page's peer views, on the head's underline strip: the request log and
   its Agent sessions. Media tasks moved to their own page (/console/tasks);
   the old ?tab=tasks and ?tab=files land there with their task and kind. The
   time range sits in the page head and both views share it; on phones each
   view's filter sheet carries it instead. */
const views = [
  {
    value: 'requests',
    tab: 'logs',
    labelKey: 'page.console.log.session.tabs.requests',
    fallback: 'API 调用',
  },
  {
    value: 'sessions',
    tab: 'logs',
    labelKey: 'page.console.log.session.tabs.sessions',
    fallback: 'Agent 会话',
  },
] as const;

export default function UsagePage() {
  const { t } = useTranslation();
  const { isModuleVisible } = useSidebar();
  const narrow = useIsMobile();
  const [params, setParams] = useSearchParams();
  const [headSlot, setHeadSlot] = useState<HTMLElement | null>(null);
  const activeTab = params.get('tab') || 'logs';

  if (activeTab === 'files' || activeTab === 'tasks') {
    const next = new URLSearchParams(params);
    next.delete('tab');
    if (activeTab === 'files' && isModuleVisible('workspace', 'files'))
      next.set('kind', 'uploads');
    const query = next.toString();
    return (
      <Navigate to={`/console/tasks${query ? `?${query}` : ''}`} replace />
    );
  }
  /* Older links named the two views as tabs. */
  if (activeTab === 'sessions' || activeTab === 'requests') {
    const next = new URLSearchParams(params);
    next.set('tab', 'logs');
    if (activeTab === 'sessions') next.set('view', 'sessions');
    else next.delete('view');
    return <Navigate to={`/console/usage?${next}`} replace />;
  }
  if (!views.some((item) => item.tab === activeTab)) {
    return <Navigate to='/console/usage?tab=logs' replace />;
  }

  const activeView =
    activeTab === 'logs'
      ? params.get('view') === 'sessions'
        ? 'sessions'
        : 'requests'
      : activeTab;

  const pickView = (value: string) => {
    const view = views.find((item) => item.value === value);
    if (!view) return;
    const next = new URLSearchParams(params);
    next.set('tab', view.tab);
    if (view.value === 'sessions') {
      next.set('view', 'sessions');
    } else {
      next.delete('view');
    }
    /* The time range (range / from / to) rides along to the next tab; each
       tab's own status, search and open row stay behind. */
    if (view.value !== activeView) {
      for (const key of [
        'request',
        'request_id',
        'status',
        'days',
        'q',
        'kind',
        'model',
      ]) {
        next.delete(key);
      }
    }
    setParams(next);
  };

  return (
    <UsageHeadSlotContext.Provider value={headSlot}>
      <ConsolePage
        appearance='review'
        title={t('page.console.usage.title')}
        actions={
          <div className='usage-head-tools'>
            <div className='usage-head-tools__slot' ref={setHeadSlot} />
            {/* 调用 carries its time control in the table's toolbar. */}
            {activeView === 'requests' ? null : (
              <UsageRangeSeg
                className='usage-seg usage-range--head'
                compact={narrow}
              />
            )}
          </div>
        }
        tabs={
          <Tabs value={activeView} onValueChange={pickView}>
            <TabsList
              aria-label={t('page.console.usage.tabs.label', {
                defaultValue: '用量视图',
              })}
            >
              {views.map((item) => (
                <TabsTrigger key={item.value} value={item.value}>
                  {t(item.labelKey, { defaultValue: item.fallback })}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
        }
        className='usage-page--log-first'
      >
        <Suspense
          fallback={
            <LoadingState
              aria-live='polite'
              className='lazu-loading--inline'
              role='status'
              title={t('page.system.loading.title')}
            />
          }
        >
          <Log />
        </Suspense>
      </ConsolePage>
    </UsageHeadSlotContext.Provider>
  );
}
