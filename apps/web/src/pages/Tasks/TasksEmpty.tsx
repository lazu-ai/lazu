/* 生成任务 before the first image or video (brand/console.md, empty states):
 * on the dot grid what the endpoints are, the models most used and how files
 * are kept, with the way to the models and the docs; beside it the first
 * call, carrying the reader's own Key — masked until they ask, read from the
 * server only when they show or copy it. */
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronDown, Eye, EyeOff, Plus } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import {
  KEY_SLOT,
  SNIPPET_MODELS,
  type SnippetKind,
  type SnippetLang,
  taskSnippet,
} from './snippets';
import { LazuMark } from '../../brand/LazuMark';
import { Button, buttonVariants } from '../../components/ui/button';
import { CodeCard } from '../../components/ui/code-card';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu';
import { notify } from '../../components/ui/toast';
import { useStatus } from '../../context/Status';
import { extensionSidebarEntries } from '../../extensions';
import { API } from '../../helpers/api';
import { getDocsPageURL } from '../../helpers/brandUrls';
import { copy, copyLater } from '../../helpers/clipboard';
import { showError } from '../../helpers/utils';
import { useSidebar } from '../../hooks/common/useSidebar';
import { errorMessage, unwrap } from '../../lib/api-error';
import { connectBaseURL } from '../Token/connect/ConnectModal';

const TK = 'page.console.tasks.start';

/** The extension surface that makes images, if this build has one: its
 *  sidebar entry carries the image icon. */
function useMediaSurface() {
  const status = useStatus()?.status;
  const { isModuleVisible } = useSidebar();
  const { t } = useTranslation();
  const entry = extensionSidebarEntries().find(
    (item) =>
      item.iconKey === 'image' &&
      (item.enabled ? item.enabled(status) : true) &&
      isModuleVisible('workspace', item.moduleKey),
  );
  return entry ? { href: entry.to, label: entry.label(t) } : null;
}

type StartKey = {
  canReveal: boolean;
  id: string;
  last4: string;
  name: string;
};

const asKey = (value: unknown): StartKey | null => {
  if (!value || typeof value !== 'object') return null;
  const record = value as Record<string, unknown>;
  const id = String(record.id ?? '');
  const status = Number(record.status_code ?? record.status);
  if (!id || (Number.isFinite(status) && status !== 1)) return null;
  const masked = String(record.masked_key ?? '');
  return {
    canReveal: record.can_reveal_key !== false,
    id,
    last4: masked.replace(/\*/g, '').slice(-4),
    name: String(record.name || ''),
  };
};

const fullKey = (value: string) =>
  value.startsWith('sk-') ? value : `sk-${value}`;

export function TasksEmpty() {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const surface = useMediaSurface();
  const [kind, setKind] = useState<SnippetKind>('video');
  const [lang, setLang] = useState<SnippetLang>('curl');
  const [picked, setPicked] = useState('');
  const [shown, setShown] = useState(false);
  const [creating, setCreating] = useState(false);
  /* Full values read this visit, by Key id. Never cached beyond the page. */
  const [secrets, setSecrets] = useState<Record<string, string>>({});

  const keysQuery = useQuery({
    queryKey: ['tasks-start-keys'],
    queryFn: async () => {
      const data = unwrap<unknown>(await API.get('/api/token/?p=1&size=100'));
      const items =
        data && typeof data === 'object' && 'items' in data
          ? (data as { items: unknown }).items
          : data;
      return (Array.isArray(items) ? items : [])
        .map(asKey)
        .filter((item): item is StartKey => item !== null);
    },
  });
  const keys = keysQuery.data ?? [];
  const key = keys.find((item) => item.id === picked) ?? keys[0];
  const secret = key ? secrets[key.id] : undefined;

  const reveal = async (target: StartKey) => {
    if (secrets[target.id]) return secrets[target.id];
    const data = unwrap<{ key?: unknown } | null>(
      await API.post(`/api/token/${target.id}/reveal`),
    );
    if (typeof data?.key !== 'string') throw new Error(t(`${TK}.revealFailed`));
    const value = fullKey(data.key);
    setSecrets((current) => ({ ...current, [target.id]: value }));
    return value;
  };

  const toggleShown = async () => {
    if (!key) return;
    if (shown) {
      setShown(false);
      return;
    }
    try {
      await reveal(key);
      setShown(true);
    } catch (error) {
      showError(errorMessage(error));
    }
  };

  const code = taskSnippet(kind, lang, connectBaseURL(), {
    imagePrompt: t(`${TK}.imagePrompt`),
    videoPrompt: t(`${TK}.videoPrompt`),
    waitComment: t(`${TK}.waitComment`),
  });
  const keyText = key
    ? shown && secret
      ? secret
      : `sk-••••${key.last4}`
    : t(`${TK}.keySlot`);

  const copyCode = async () => {
    if (!key?.canReveal) {
      if (await copy(code.replaceAll(KEY_SLOT, keyText)))
        notify.success(t('ui.code.copied', { defaultValue: '已复制' }));
      return;
    }
    try {
      /* The write starts inside the click; the Key follows. */
      const text = reveal(key).then((value) =>
        code.replaceAll(KEY_SLOT, value),
      );
      if (await copyLater(text))
        notify.success(t('ui.code.copied', { defaultValue: '已复制' }));
      else showError(t('page.console.tables.copyFailed'));
    } catch (error) {
      showError(errorMessage(error));
    }
  };

  const createKey = async () => {
    setCreating(true);
    try {
      const data = unwrap<Record<string, unknown>>(
        await API.post('/api/token/', {
          expired_time: -1,
          name: t(`${TK}.newKeyName`),
          remain_quota: 0,
          unlimited_quota: true,
        }),
      );
      const created = asKey(
        data?.token && typeof data.token === 'object' ? data.token : data,
      );
      if (created && typeof data?.key === 'string') {
        setSecrets((current) => ({
          ...current,
          [created.id]: fullKey(String(data.key)),
        }));
        setPicked(created.id);
      }
      await queryClient.invalidateQueries({ queryKey: ['tasks-start-keys'] });
    } catch (error) {
      showError(errorMessage(error));
    } finally {
      setCreating(false);
    }
  };

  const keyLabel = (item: StartKey) => `${item.name || 'Key'} · …${item.last4}`;
  const noKey = !keysQuery.isPending && !key;
  const facts = [
    {
      label: 'Endpoint',
      mono: true,
      value: 'POST /v1/videos · /v1/images/generations',
    },
    {
      label: t(`${TK}.models`),
      mono: true,
      value: `${SNIPPET_MODELS.video} · minimax-h3 · ${SNIPPET_MODELS.image}`,
    },
    { label: t(`${TK}.keepLabel`), value: t(`${TK}.keepValue`) },
  ];

  return (
    <section aria-labelledby='tasks-start-title' className='tk-start'>
      <div className='tk-start__left'>
        <div className='tk-start__intro'>
          <span aria-hidden='true' className='lazu-empty__crest'>
            <LazuMark size={18} />
          </span>
          <h2 className='tk-start__title' id='tasks-start-title'>
            {t(`${TK}.title`)}
          </h2>
          <dl className='tk-start__facts'>
            {facts.map((fact) => (
              <div key={fact.label}>
                <dt>{fact.label}</dt>
                <dd data-mono={fact.mono ? 'true' : undefined}>{fact.value}</dd>
              </div>
            ))}
          </dl>
        </div>
        <div className='tk-start__actions'>
          {surface ? (
            <a
              className={buttonVariants({ size: 'lg', variant: 'primary' })}
              href={surface.href}
            >
              {t(`${TK}.go`, { name: surface.label })}
            </a>
          ) : null}
          <Button
            render={<Link to='/console/models' />}
            size='lg'
            variant={surface ? 'secondary' : 'primary'}
          >
            {t(`${TK}.browse`)}
          </Button>
          <a
            className={buttonVariants({ size: 'lg', variant: 'secondary' })}
            href={getDocsPageURL('endpoints/media', i18n.language)}
            rel='noreferrer'
            target='_blank'
          >
            {t(`${TK}.docs`)}
          </a>
        </div>
      </div>

      <div className='tk-start__code'>
        <div className='tk-start__bar'>
          <div
            aria-label={t(`${TK}.kindLabel`)}
            className='logv2-seg usage-seg tk-start__kinds'
            role='group'
          >
            {(['video', 'image'] as const).map((item) => (
              <button
                data-owns-chrome
                aria-pressed={kind === item}
                className='logv2-seg__button'
                data-active={kind === item ? 'true' : undefined}
                key={item}
                onClick={() => setKind(item)}
                type='button'
              >
                {t(`${TK}.kind.${item}`)} · {SNIPPET_MODELS[item]}
              </button>
            ))}
          </div>
          {key && keys.length > 1 ? (
            <DropdownMenu>
              <DropdownMenuTrigger>
                <button
                  data-owns-chrome
                  aria-label={t(`${TK}.pickKey`)}
                  className='tk-start__key'
                  type='button'
                >
                  {keyLabel(key)}
                  <ChevronDown aria-hidden='true' size={12} />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align='end'>
                {keys.map((item) => (
                  <DropdownMenuItem
                    key={item.id}
                    onSelect={() => {
                      setPicked(item.id);
                      setShown(false);
                    }}
                  >
                    {keyLabel(item)}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          ) : key ? (
            <span className='tk-start__key'>{keyLabel(key)}</span>
          ) : noKey ? (
            <Button
              disabled={creating}
              onClick={() => void createKey()}
              size='sm'
              type='button'
              variant='secondary'
            >
              <Plus aria-hidden='true' size={13} />
              {t(`${TK}.createKey`)}
            </Button>
          ) : null}
        </div>
        <CodeCard
          activeTab={lang}
          code={code.replaceAll(KEY_SLOT, keyText)}
          meta={
            key?.canReveal ? (
              <button
                data-owns-chrome
                aria-pressed={shown}
                className='lz-code__copy'
                onClick={() => void toggleShown()}
                type='button'
              >
                {shown ? (
                  <EyeOff aria-hidden='true' size={12} />
                ) : (
                  <Eye aria-hidden='true' size={12} />
                )}
                {shown ? t(`${TK}.hideKey`) : t(`${TK}.showKey`)}
              </button>
            ) : null
          }
          onCopy={() => void copyCode()}
          onTab={(value) => setLang(value as SnippetLang)}
          secret={keyText}
          tabs={[
            { key: 'curl', label: 'cURL' },
            { key: 'python', label: 'Python' },
          ]}
        />
      </div>
    </section>
  );
}
