/* 生成任务 as its own console page (it was a tab of 用量与日志): 24 小时 /
   7 天 / 30 天 in the head, then the task list. ?tab=tasks and ?tab=files on the usage page
   land here with their task and kind. */
import { useTranslation } from 'react-i18next';
import Tasks from '.';
import ConsolePage from '../../components/ui/console-page';
import { UsageRangeSeg } from '../Usage/UsageRangeSeg';
import '../Usage/usage-page.css';

export default function TasksPage() {
  const { t } = useTranslation();
  return (
    <ConsolePage
      appearance='review'
      title={t('nav.sidebarTasks', { defaultValue: '生成任务' })}
      actions={
        <div className='usage-head-tools'>
          <UsageRangeSeg className='usage-seg usage-range--head' compact />
        </div>
      }
      className='usage-page--log-first tasks-page'
    >
      <Tasks />
    </ConsolePage>
  );
}
