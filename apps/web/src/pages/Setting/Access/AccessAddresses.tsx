import { Globe, MapPin } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '../../../components/ui/button';
import { Input } from '../../../components/ui/input';
import { Modal } from '../../../components/ui/modal';
import { PendingBlock } from '../../../components/ui/pending';
import { Select } from '../../../components/ui/select';
import { notify } from '../../../components/ui/toast';
import { getExternalAPIBaseURL } from '../../../helpers/apiUrl';
import {
  type AccessAddressKind,
  useAccessAddressesAdmin,
  useSaveAccessAddresses,
} from '../../../hooks/access-addresses/useAccessAddressesAdmin';
import './access-addresses.css';

type EditorState =
  | { index: number; kind: AccessAddressKind; url: string }
  | { index: null; kind: AccessAddressKind; url: string };

/* The extra API addresses this deployment answers on. A new address is open
   to nobody: accounts are opened one by one from customer profiles. Each edit
   saves independently via a centered modal. */
export default function AccessAddresses() {
  const { t } = useTranslation();
  const query = useAccessAddressesAdmin();
  const save = useSaveAccessAddresses();
  const [editor, setEditor] = useState<EditorState | null>(null);

  const kindOptions = [
    {
      label: t('page.console.token.address.kind.global', {
        defaultValue: '全球加速',
      }),
      value: 'global',
    },
    {
      label: t('page.console.token.address.kind.cnDirect', {
        defaultValue: '国内直连',
      }),
      value: 'cn_direct',
    },
  ];
  const kindLabel = (kind: AccessAddressKind) =>
    kind === 'cn_direct' ? kindOptions[1].label : kindOptions[0].label;

  const defaultURL = getExternalAPIBaseURL(
    window.location.origin,
    window.location.hostname,
  );
  const items = query.data ?? [];

  const persist = (
    next: Array<{ kind: AccessAddressKind; url: string }>,
    closeAfter = true,
  ) => {
    save.mutate(next, {
      onSuccess: () => {
        notify.success(
          t('page.console.settingV2.access.addresses.saved', {
            defaultValue: '接入地址已保存',
          }),
        );
        if (closeAfter) setEditor(null);
      },
    });
  };

  const submitEditor = () => {
    if (!editor) return;
    const url = editor.url.trim();
    if (!url) return;
    const base = items.map((item) => ({ kind: item.kind, url: item.url }));
    const next =
      editor.index === null
        ? [...base, { kind: editor.kind, url }]
        : base.map((item, idx) =>
            idx === editor.index ? { kind: editor.kind, url } : item,
          );
    persist(next);
  };

  const removeEditing = () => {
    if (!editor || editor.index === null) return;
    const next = items
      .filter((_, idx) => idx !== editor.index)
      .map((item) => ({ kind: item.kind, url: item.url }));
    persist(next);
  };

  if (query.isPending) {
    return (
      <div className='set-addr__loading'>
        <PendingBlock height={108} />
      </div>
    );
  }

  return (
    <>
      <div className='set-card__body'>
        <div className='set-row'>
          <div className='set-row__left'>
            <span aria-hidden='true' className='set-row__icon'>
              <Globe size={15} />
            </span>
            <div className='set-row__copy'>
              <span className='set-row__lb pm-mono'>{defaultURL}</span>
              <span className='set-row__hint'>
                {t('page.console.settingV2.access.addresses.defaultHint', {
                  defaultValue: '默认主入口',
                })}
              </span>
            </div>
          </div>
          <span className='set-row__vv'>
            <span className='set-badge'>{kindLabel('global')}</span>
            <span className='set-row__vl'>
              {t('page.console.settingV2.access.addresses.defaultScope', {
                defaultValue: '所有人',
              })}
            </span>
          </span>
        </div>

        {items.map((item, index) => (
          <div className='set-row' key={`${item.url}-${index}`}>
            <div className='set-row__left'>
              <span aria-hidden='true' className='set-row__icon'>
                <MapPin size={15} />
              </span>
              <div className='set-row__copy'>
                <span className='set-row__lb pm-mono'>{item.url}</span>
                <span className='set-row__hint'>
                  {t('page.console.settingV2.access.addresses.extraHint', {
                    defaultValue: '定向授权入口',
                  })}
                </span>
              </div>
            </div>
            <span className='set-row__vv'>
              <span className='set-badge'>{kindLabel(item.kind)}</span>
              <span className='set-row__vl set-row__vl--mono'>
                {t('page.console.settingV2.access.addresses.accounts', {
                  count: item.user_count,
                  defaultValue: '{{count}} 个账户',
                })}
              </span>
              <Button
                className='set-addr__edit'
                onClick={() =>
                  setEditor({ index, kind: item.kind, url: item.url })
                }
                size='xs'
                type='button'
                variant='secondary'
              >
                {t('page.console.tables.edit', { defaultValue: '编辑' })}
              </Button>
            </span>
          </div>
        ))}
      </div>

      <div className='set-card__ft'>
        <span>
          {t('page.console.settingV2.access.addresses.description', {
            defaultValue: '新地址需在客户档案逐个开通',
          })}
        </span>
        <button
          className='set-text-link'
          data-owns-chrome=''
          onClick={() => setEditor({ index: null, kind: 'cn_direct', url: '' })}
          type='button'
        >
          +{' '}
          {t('page.console.settingV2.access.addresses.add', {
            defaultValue: '添加地址',
          })}
        </button>
      </div>

      <Modal
        busy={save.isPending}
        open={editor !== null}
        onOpenChange={(open) => {
          if (!open) setEditor(null);
        }}
        title={t('page.console.settingV2.access.addresses.modalTitle', {
          defaultValue: '接入地址',
        })}
        body={
          editor ? (
            <div className='set-ed'>
              <div>
                <label className='set-ed__lb' htmlFor='set-addr-url'>
                  {t('page.console.settingV2.access.addresses.url', {
                    defaultValue: '入口 URL',
                  })}
                </label>
                <Input
                  className='pm-mono'
                  id='set-addr-url'
                  onChange={(event) =>
                    setEditor((current) =>
                      current ? { ...current, url: event.target.value } : null,
                    )
                  }
                  placeholder='https://'
                  value={editor.url}
                />
              </div>
              <div>
                <label className='set-ed__lb'>
                  {t('page.console.settingV2.access.addresses.kind', {
                    defaultValue: '线路类型',
                  })}
                </label>
                <Select
                  aria-label={t(
                    'page.console.settingV2.access.addresses.kind',
                    {
                      defaultValue: '线路类型',
                    },
                  )}
                  options={kindOptions}
                  value={editor.kind}
                  onValueChange={(value) =>
                    setEditor((current) =>
                      current
                        ? { ...current, kind: value as AccessAddressKind }
                        : null,
                    )
                  }
                />
              </div>
            </div>
          ) : null
        }
        footer={
          <>
            {editor && editor.index !== null ? (
              <Button
                className='set-addr__remove'
                disabled={save.isPending}
                onClick={removeEditing}
                size='sm'
                type='button'
                variant='ghost-danger'
              >
                {t('page.console.settingV2.access.addresses.remove', {
                  defaultValue: '移除',
                })}
              </Button>
            ) : null}
            <Button
              disabled={save.isPending}
              onClick={() => setEditor(null)}
              size='sm'
              type='button'
              variant='secondary'
            >
              {t('common.cancel', { defaultValue: '取消' })}
            </Button>
            <Button
              disabled={!editor?.url.trim()}
              loading={save.isPending}
              onClick={submitEditor}
              size='sm'
              type='button'
              variant='primary'
            >
              {t('page.console.settingV2.access.addresses.saveAddress', {
                defaultValue: '保存地址',
              })}
            </Button>
          </>
        }
      />
    </>
  );
}
