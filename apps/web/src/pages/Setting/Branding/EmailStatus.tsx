import { useMutation, useQuery } from '@tanstack/react-query';
import { Send } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '../../../components/ui/button';
import { API, showSuccess } from '../../../helpers';
import { apiErrorHandlerWith, unwrap } from '../../../lib/api-error';
import { queryKeys } from '../../../lib/query-keys';

type EmailStatusData = { configured?: boolean; provider?: string };

/* Renders directly as the quiet card footer (.set-card__ft) of the Ops Mail card. */
export default function EmailStatus() {
  const { t } = useTranslation();
  const status = useQuery({
    queryKey: [...queryKeys.console.detail('deployment', 'email')],
    queryFn: async (): Promise<EmailStatusData> => {
      const response = await API.get('/api/admin/deployment-status');
      return (response.data?.data?.email || {}) as EmailStatusData;
    },
  });
  const testMutation = useMutation({
    mutationFn: async () => {
      unwrap(await API.post('/api/admin/email/test', {}));
    },
    onSuccess: () =>
      showSuccess('page.console.settingV2.branding.emailStatus.testSent'),
    onError: apiErrorHandlerWith(
      t('page.console.settingV2.branding.emailStatus.testFailed'),
    ),
  });
  const configured = Boolean(status.data?.configured);

  return (
    <div className='set-card__ft' role='status'>
      <span className='set-card__ft-group'>
        <span
          aria-hidden='true'
          className={`set-dot ${configured ? 'set-dot--ok' : 'set-dot--off'}`}
        />
        <span>
          {configured
            ? t('page.console.settingV2.branding.emailStatus.provider', {
                defaultValue: '{{provider}} 已配置',
                provider: status.data?.provider || 'SMTP',
              })
            : t('page.console.settingV2.branding.emailStatus.notConfigured', {
                defaultValue: '邮件服务未配置',
              })}
        </span>
        <span aria-hidden='true' className='set-status__sep'>
          ·
        </span>
        <span>
          {t('page.console.settingV2.branding.emailStatus.source', {
            defaultValue: '发件人由部署环境决定',
          })}
        </span>
      </span>
      <Button
        loading={testMutation.isPending}
        onClick={() => testMutation.mutate()}
        size='xs'
        variant='secondary'
      >
        <Send aria-hidden='true' size={13} />
        {t('page.console.settingV2.branding.emailStatus.sendTest')}
      </Button>
    </div>
  );
}
