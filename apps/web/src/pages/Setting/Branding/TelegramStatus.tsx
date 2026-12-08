import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { BellOff, MessageSquare, Send } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '../../../components/ui/button';
import { PendingValue } from '../../../components/ui/pending';
import { notify } from '../../../components/ui/toast';
import { API } from '../../../helpers/api';
import { apiErrorHandlerWith, unwrap } from '../../../lib/api-error';
import { queryKeys } from '../../../lib/query-keys';

type TelegramStatusData = {
  answer_chats?: number;
  answer_configured?: boolean;
  bot_configured?: boolean;
  ops_chat_configured?: boolean;
  ops_muted_until?: number;
  updates?: string;
};

const MUTE_MINUTES = 120;
const statusKey = [...queryKeys.console.detail('deployment', 'telegram')];

/* Renders the Telegram card's 2 icon-led status rows + quiet read-only footer. */
export default function TelegramStatus() {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const status = useQuery({
    queryKey: statusKey,
    queryFn: async (): Promise<TelegramStatusData> => {
      const response = await API.get('/api/admin/deployment-status');
      return (response.data?.data?.telegram || {}) as TelegramStatusData;
    },
  });
  const testMutation = useMutation({
    mutationFn: async () => {
      unwrap(await API.post('/api/admin/telegram/test', {}));
    },
    onSuccess: () =>
      notify.success(
        t('page.console.settingV2.branding.telegramStatus.testSent', {
          defaultValue: '测试消息已发到告警群。',
        }),
      ),
    onError: apiErrorHandlerWith(
      t('page.console.settingV2.branding.telegramStatus.testFailed', {
        defaultValue: '测试消息没有发出。',
      }),
    ),
  });
  const muteMutation = useMutation({
    mutationFn: async (minutes: number) => {
      unwrap(await API.post('/api/admin/telegram/mute', { minutes }));
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: statusKey }),
    onError: apiErrorHandlerWith(
      t('page.console.settingV2.branding.telegramStatus.muteFailed', {
        defaultValue: '静默设置没有保存。',
      }),
    ),
  });

  const data = status.data;
  const ready = Boolean(data?.bot_configured && data?.ops_chat_configured);
  const mutedUntil =
    data?.ops_muted_until && data.ops_muted_until * 1000 > Date.now()
      ? new Date(data.ops_muted_until * 1000)
      : null;

  let stateLabel;
  if (!data) {
    stateLabel = <PendingValue chars={8} />;
  } else if (mutedUntil) {
    stateLabel = t(
      'page.console.settingV2.branding.telegramStatus.mutedUntil',
      {
        defaultValue: '已静默至 {{time}}',
        time: mutedUntil.toLocaleTimeString(i18n.language, {
          hour: '2-digit',
          minute: '2-digit',
        }),
      },
    );
  } else if (ready) {
    stateLabel = t('page.console.settingV2.branding.telegramStatus.ready', {
      defaultValue: '告警同步发到群',
    });
  } else if (data.bot_configured) {
    stateLabel = t('page.console.settingV2.branding.telegramStatus.noChat', {
      defaultValue: '机器人已配置，未设告警群',
    });
  } else {
    stateLabel = t(
      'page.console.settingV2.branding.telegramStatus.notConfigured',
      { defaultValue: 'Telegram 未配置' },
    );
  }

  const dotClass = !data
    ? 'set-dot--off'
    : mutedUntil
      ? 'set-dot--warn'
      : ready
        ? 'set-dot--ok'
        : 'set-dot--off';

  return (
    <>
      <div className='set-card__body' role='status'>
        <div className='set-row'>
          <div className='set-row__left'>
            <span aria-hidden='true' className='set-row__icon'>
              <Send size={15} />
            </span>
            <div className='set-row__copy'>
              <span className='set-row__lb'>
                <span aria-hidden='true' className={`set-dot ${dotClass}`} />
                {stateLabel}
              </span>
              <span className='set-row__hint'>
                {t('page.console.settingV2.branding.telegramStatus.throttle', {
                  defaultValue: '同主题 1 小时限推 1 次',
                })}
              </span>
            </div>
          </div>
          {ready ? (
            <span className='set-row__vv'>
              <Button
                loading={muteMutation.isPending}
                onClick={() =>
                  muteMutation.mutate(mutedUntil ? 0 : MUTE_MINUTES)
                }
                size='xs'
                variant='secondary'
              >
                <BellOff aria-hidden='true' size={13} />
                {mutedUntil
                  ? t('page.console.settingV2.branding.telegramStatus.unmute', {
                      defaultValue: '解除静默',
                    })
                  : t('page.console.settingV2.branding.telegramStatus.mute', {
                      defaultValue: '静默 2 小时',
                    })}
              </Button>
              <Button
                loading={testMutation.isPending}
                onClick={() => testMutation.mutate()}
                size='xs'
                variant='secondary'
              >
                <Send aria-hidden='true' size={13} />
                {t('page.console.settingV2.branding.telegramStatus.sendTest', {
                  defaultValue: '测试消息',
                })}
              </Button>
            </span>
          ) : null}
        </div>

        {data?.bot_configured ? (
          <div className='set-row'>
            <div className='set-row__left'>
              <span aria-hidden='true' className='set-row__icon'>
                <MessageSquare size={15} />
              </span>
              <div className='set-row__copy'>
                <span className='set-row__lb'>
                  {t(
                    'page.console.settingV2.branding.telegramStatus.answerTitle',
                    { defaultValue: '文档答疑机器人' },
                  )}
                </span>
                <span className='set-row__hint'>
                  {t(
                    'page.console.settingV2.branding.telegramStatus.answerHint',
                    { defaultValue: '私聊与指定群自动答疑' },
                  )}
                </span>
              </div>
            </div>
            <span className='set-row__vv'>
              <span className='set-row__vl'>
                {data.answer_configured && data.updates
                  ? t(
                      'page.console.settingV2.branding.telegramStatus.answerOn',
                      {
                        defaultValue: '{{mode}} · {{count}} 群',
                        mode: data.updates,
                        count: data.answer_chats ?? 0,
                      },
                    )
                  : t(
                      'page.console.settingV2.branding.telegramStatus.answerOff',
                      { defaultValue: '未开启' },
                    )}
              </span>
            </span>
          </div>
        ) : null}
      </div>

      <div className='set-card__ft'>
        <span>
          {t('page.console.settingV2.branding.telegramStatus.source', {
            defaultValue: '凭据由部署环境决定 · 静默不影响邮件',
          })}
        </span>
        <span>
          {t('page.console.settingV2.branding.telegramStatus.readOnly', {
            defaultValue: '只读状态',
          })}
        </span>
      </div>
    </>
  );
}
