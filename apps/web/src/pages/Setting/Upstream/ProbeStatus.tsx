import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { API } from '../../../helpers/api';
import { queryKeys } from '../../../lib/query-keys';

type ProbeStatusData = { env_managed?: boolean };

/* Renders directly as the quiet card footer (.set-card__ft) of Retry & Probe. */
export default function ProbeStatus() {
  const { t } = useTranslation();
  const query = useQuery({
    queryKey: [...queryKeys.console.detail('deployment', 'channel-probe')],
    queryFn: async (): Promise<ProbeStatusData> => {
      const response = await API.get('/api/admin/deployment-status');
      return (response.data?.data?.channel_probe || {}) as ProbeStatusData;
    },
  });

  const envManaged = Boolean(query.data?.env_managed);

  return (
    <div className='set-card__ft' role='status'>
      {envManaged ? (
        <span className='set-card__ft-group'>
          <span aria-hidden='true' className='set-dot set-dot--warn' />
          <span>
            {t('page.console.settingV2.upstream.probe.envManaged', {
              defaultValue: '探活由部署环境 CHANNEL_TEST_FREQUENCY 接管',
            })}
          </span>
        </span>
      ) : (
        <span>
          {t('page.console.settingV2.upstream.retry.footerLeft', {
            defaultValue: '节点状态见「模型状态」',
          })}
        </span>
      )}
      <span>
        {t('page.console.settingV2.upstream.retry.footerRight', {
          defaultValue: '同节点失败自动重试',
        })}
      </span>
    </div>
  );
}
