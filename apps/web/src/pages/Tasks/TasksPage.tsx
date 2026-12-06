/* 生成任务 as its own console page (it was a tab of 用量与日志): the range in
   the head, then the task list. ?tab=tasks and ?tab=files on the usage page
   land here with their task and kind. */
import { useTranslation } from 'react-i18next';
import Tasks from '.';
import ConsolePage from '../../components/ui/console-page';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import { UsageRangeSeg } from '../Usage/UsageRangeSeg';
import '../Usage/usage-page.css';

export default function TasksPage() {
  const { t } = useTranslation();
  const narrow = useIsMobile();
  return (
    <ConsolePage
      appearance='review'
      title={t('nav.sidebarTasks', { defaultValue: '生成任务' })}
      actions={
        narrow ? null : (
          <div className='usage-head-tools'>
            <UsageRangeSeg className='usage-seg usage-range--head' />
          </div>
        )
      }
      className='usage-page--log-first tasks-page'
    >
      <Tasks />
    </ConsolePage>
  );
}
