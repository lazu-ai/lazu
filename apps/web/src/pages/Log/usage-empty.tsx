/* 用量与日志 before anything has run (brand/console.md, empty states): the
 * dot-grid card with the crest, one title, a code card to make the first
 * call, and the way to a Key. API 调用 shows a first request; Agent 会话 the
 * config for each agent. A filter with no matches uses the plain empty state
 * instead. */
import { useQuery } from '@tanstack/react-query';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { LazuMark } from '../../brand/LazuMark';
import { useConsoleNav } from '../../components/layout/useConsoleNav';
import { Button, buttonVariants } from '../../components/ui/button';
import { CodeCard } from '../../components/ui/code-card';
import { getExternalAPIBaseURL } from '../../helpers/apiUrl';
import { fetchTokenVendorOptions } from '../../hooks/tokens/useTokensQuery';
import { queryKeys } from '../../lib/query-keys';
import {
  buildPicker,
  defaultAliasModels,
  defaultLightModel,
  defaultModel,
} from '../Token/connect/modelPicker';
import { KEY_PLACEHOLDER, buildSnippet } from '../Token/connect/snippets';
import { CONNECT_TOOLS, type ConnectToolId } from '../Token/connect/tools';
import type { ReactNode } from 'react';
import './usage-empty.css';

const KEY = '$LAZU_API_KEY';
const ns = 'page.console.usage.empty';

const apiBase = () =>
  getExternalAPIBaseURL(window.location.origin, window.location.hostname);

const requestSnippets = (base: string) => ({
  curl: `curl ${base}/v1/messages \\
  -H "x-api-key: ${KEY}" \\
  -H "anthropic-version: 2023-06-01" \\
  -d '{
    "model": "claude-sonnet-5-5", "max_tokens": 256,
    "messages": [{"role": "user", "content": "Hello"}]
  }'`,
  python: `from anthropic import Anthropic

client = Anthropic(base_url="${base}", api_key="${KEY}")
reply = client.messages.create(
    model="claude-sonnet-5-5", max_tokens=256,
    messages=[{"role": "user", "content": "Hello"}],
)`,
  typescript: `import Anthropic from "@anthropic-ai/sdk";

const client = new Anthropic({ baseURL: "${base}", apiKey: "${KEY}" });
const reply = await client.messages.create({
  model: "claude-sonnet-5-5", max_tokens: 256,
  messages: [{ role: "user", content: "Hello" }],
});`,
});

type RequestLang = keyof ReturnType<typeof requestSnippets>;

function Shell({
  actions,
  children,
  plain = false,
  title,
}: {
  actions: ReactNode;
  children: ReactNode;
  /** A plain card with the mark on it, no dot grid and no crest. */
  plain?: boolean;
  title: string;
}) {
  return (
    <div className='lazu-empty usage-onb' data-plain={plain || undefined}>
      <div className='lazu-empty__slot'>
        <span className='lazu-empty__crest' aria-hidden='true'>
          <LazuMark size={plain ? 28 : 18} />
        </span>
        <div className='lazu-state-title'>{title}</div>
        {children}
        <div className='lazu-state-actions'>{actions}</div>
      </div>
    </div>
  );
}

/** API 调用 with no request yet: a first Messages call in three languages. */
export function LogsOnboarding() {
  const { t } = useTranslation();
  const { docsHref } = useConsoleNav();
  const [lang, setLang] = useState<RequestLang>('curl');
  const code = useMemo(() => requestSnippets(apiBase())[lang], [lang]);
  return (
    <Shell
      actions={
        <>
          <Button render={<Link to='/console/token' />} variant='primary'>
            {t(`${ns}.toKeys`, { defaultValue: '前往 API Keys' })}
          </Button>
          <a
            className={buttonVariants({ variant: 'secondary' })}
            href={docsHref}
            rel='noreferrer'
            target='_blank'
          >
            {t(`${ns}.apiDocs`, { defaultValue: '查看 API 文档 ↗' })}
          </a>
        </>
      }
      title={t(`${ns}.logsTitle`, { defaultValue: '还没有 API 调用记录' })}
    >
      <CodeCard
        activeTab={lang}
        className='usage-onb__code'
        code={code}
        meta='POST /v1/messages'
        onTab={(key) => setLang(key as RequestLang)}
        secret={KEY}
        tabs={[
          { key: 'curl', label: 'cURL' },
          { key: 'python', label: 'Python' },
          { key: 'typescript', label: 'TypeScript' },
        ]}
      />
    </Shell>
  );
}

const AGENTS: ConnectToolId[] = [
  'claude-code',
  'codex',
  'opencode',
  'gemini-cli',
];
const AGENT_NAMES: Partial<Record<ConnectToolId, string>> = {
  codex: 'Codex',
};
/** Agent 会话 with no session yet: how to point each agent here. */
export function SessionsOnboarding() {
  const { t } = useTranslation();
  const { docsHref } = useConsoleNav();
  const [tool, setTool] = useState<ConnectToolId>('claude-code');
  const picked = CONNECT_TOOLS.find((item) => item.id === tool);
  /* The same catalog and defaults the Key wizard opens on, so the sample
   * names real models instead of a placeholder. */
  const catalog = useQuery({
    queryKey: queryKeys.console.detail('tokens', 'vendor-options'),
    queryFn: fetchTokenVendorOptions,
    staleTime: 5 * 60 * 1000,
  });
  const code = useMemo(() => {
    if (!picked) return '';
    const format = picked.formats.includes('env')
      ? 'env'
      : picked.formats[picked.formats.length - 1];
    const picker = buildPicker({
      facts: catalog.data?.models ?? [],
      toolId: picked.id,
      vendorNames: new Map(
        (catalog.data?.vendors ?? []).map((vendor) => [
          String(vendor.id),
          String(vendor.name || ''),
        ]),
      ),
    });
    const model = defaultModel(picker);
    const snippet = buildSnippet(
      picked,
      format,
      {
        baseURL: apiBase(),
        /* Only a shell reads the variable; a config file gets a stand-in. */
        key: format === 'env' ? KEY : KEY_PLACEHOLDER,
        light: model ? defaultLightModel(picker, model) : '',
        model,
        ...(model ? defaultAliasModels(picker, model) : {}),
      },
      t,
    ).replaceAll(`'${KEY_PLACEHOLDER}'`, KEY);
    /* A config file opens with a comment naming where it goes. Exports need
       no file, and theirs is a paragraph. */
    return format === 'env' ? snippet.replace(/^#.*\n/, '') : snippet;
  }, [catalog.data, picked, t]);
  const name = (id: ConnectToolId) =>
    AGENT_NAMES[id] || CONNECT_TOOLS.find((item) => item.id === id)?.name || id;
  return (
    <Shell
      actions={
        <>
          <Button
            render={<Link to='/console/token?create=1' />}
            variant='primary'
          >
            {t(`${ns}.connect`, { defaultValue: '打开一键接入向导' })}
          </Button>
          <a
            className={buttonVariants({ variant: 'secondary' })}
            href={docsHref}
            rel='noreferrer'
            target='_blank'
          >
            {t(`${ns}.agentDocs`, { defaultValue: 'Agent 专线文档 ↗' })}
          </a>
        </>
      }
      plain
      title={t(`${ns}.sessionsTitle`, { defaultValue: '还没有 Agent 会话' })}
    >
      <CodeCard
        activeTab={tool}
        className='usage-onb__code usage-onb__code--agents'
        code={code}
        onTab={(key) => setTool(key as ConnectToolId)}
        secret={code.includes(KEY) ? KEY : KEY_PLACEHOLDER}
        tabs={AGENTS.map((id) => ({ key: id, label: name(id) }))}
      />
    </Shell>
  );
}

/** A range or filter with no matches: no crest and no code, the reason and
 *  the ways back (brand 9E3). */
export function FilteredEmpty({
  actions,
  description,
  title,
}: {
  actions?: ReactNode;
  description?: ReactNode;
  title: ReactNode;
}) {
  return (
    <div className='lazu-empty usage-onb usage-onb--plain'>
      <div className='lazu-empty__plain'>
        <div className='lazu-state-title'>{title}</div>
        {description ? (
          <div className='lazu-state-description'>{description}</div>
        ) : null}
        {actions ? <div className='lazu-state-actions'>{actions}</div> : null}
      </div>
    </div>
  );
}
