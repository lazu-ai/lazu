import { useQuery } from '@tanstack/react-query';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { Button } from '../../components/ui/button';
import { CodeCard } from '../../components/ui/code-card';
import ConsolePage from '../../components/ui/console-page';
import { Select } from '../../components/ui/select';
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '../../components/ui/tabs';
import { getDocsQuickstartURL } from '../../helpers/brandUrls';
import { useTokensQuery } from '../../hooks/tokens/useTokensQuery';
import { laneOfficialRatio, resolveLanes } from '../Routes/catalog';
import { catalogQueryOptions } from '../Routes/catalog-query';
import {
  ConnectModal,
  connectBaseURL,
  useConnectPicker,
} from '../Token/connect/ConnectModal';
import {
  defaultAliasModels,
  defaultLightModel,
  defaultModel,
} from '../Token/connect/modelPicker';
import { buildSnippet } from '../Token/connect/snippets';
import {
  CONNECT_TOOLS,
  findConnectTool,
  type ConnectFormat,
  type ConnectTool,
  type ConnectToolId,
} from '../Token/connect/tools';
import './developer.css';

type Surface = 'agents' | 'sdk' | 'http';

/** The coding agents and editors the first tab offers, in the board's order;
 *  everything else stays one click away in the Key's own connect dialog. */
const AGENT_TOOLS: ConnectToolId[] = [
  'claude-code',
  'codex',
  'cursor',
  'cline',
  'opencode',
];

/** The block a tool shows here: an env block where it has one, otherwise the
 *  setup command or the editor's steps. None of them carries the Key. */
const agentFormat = (tool: ConnectTool): ConnectFormat =>
  tool.formats.includes('env')
    ? 'env'
    : tool.formats.includes('script')
      ? 'script'
      : tool.formats[0];

/* S1 board 07: one place to wire a client to the gateway. The snippets come
   from the same builder as the API Keys connect dialog, so the two never
   disagree; a Key is only ever revealed inside that dialog, on a click. */
export default function DeveloperPage() {
  const { t, i18n } = useTranslation();
  const tokens = useTokensQuery();
  const catalog = useQuery(catalogQueryOptions('console'));
  const [surface, setSurface] = useState<Surface>('agents');
  const [toolId, setToolId] = useState<ConnectToolId>('claude-code');
  const [sdkFormat, setSdkFormat] = useState<'python' | 'typescript'>('python');
  const [keyId, setKeyId] = useState('');
  const [connectOpen, setConnectOpen] = useState(false);

  const baseURL = connectBaseURL();
  const sdk = findConnectTool('openai-sdk');
  const tool =
    surface === 'agents' ? (findConnectTool(toolId) ?? sdk) : (sdk ?? null);
  const format: ConnectFormat | null = !tool
    ? null
    : surface === 'agents'
      ? agentFormat(tool)
      : surface === 'sdk'
        ? sdkFormat
        : 'curl';

  const keys = tokens.tokens || [];
  const selectedKey =
    keys.find((record) => String(record.id) === keyId) ?? keys[0] ?? null;

  const picker = useConnectPicker(tokens, selectedKey, tool?.id ?? toolId);
  const model = defaultModel(picker);
  const light = model ? defaultLightModel(picker, model) : '';
  const aliases = model ? defaultAliasModels(picker, model) : undefined;
  const snippet =
    tool && format
      ? buildSnippet(
          tool,
          format,
          {
            baseURL,
            key: '',
            light,
            model,
            opus: aliases?.opus,
            sonnet: aliases?.sonnet,
          },
          t,
        )
      : '';

  // The Agent lane's saving on the model the snippet sets, against the
  // model's official price; absent when the model has no Agent lane.
  const agentSave = useMemo(() => {
    const entry = catalog.data?.find((item) => item.id === model);
    if (!entry) return undefined;
    const agent = resolveLanes(entry).find(
      (lane) => lane.key === 'agent' && lane.available !== false,
    );
    const ratio = agent ? laneOfficialRatio(agent, entry) : undefined;
    return ratio != null && ratio < 0.995
      ? Math.round((1 - ratio) * 100)
      : undefined;
  }, [catalog.data, model]);

  const step = (
    index: number,
    title: React.ReactNode,
    aside?: React.ReactNode,
  ) => (
    <div className='dev-step__head'>
      <span className='dev-step__index'>{index}</span>
      <b>{title}</b>
      {aside ? <span className='dev-step__aside'>{aside}</span> : null}
    </div>
  );

  return (
    <ConsolePage
      badge='DEVELOPER'
      className='dev-page'
      title={t('page.console.developer.title', { defaultValue: '开发者接入' })}
      description={t('page.console.developer.description', {
        defaultValue: 'Coding Agent、官方 SDK 与 HTTP API 的接入配置',
      })}
    >
      <section className='dev-gateway'>
        <div className='dev-gateway__head'>
          <b>
            {t('page.console.developer.gateway', {
              defaultValue: '网关地址与密钥',
            })}
          </b>
          <a
            className='dev-step__link'
            href={getDocsQuickstartURL(i18n.language)}
          >
            {t('shell.docs.quickstart')}
          </a>
        </div>
        <div className='dev-gateway__row'>
          <span className='dev-field'>
            <code>{baseURL}</code>
            <span className='dev-field__label'>API Base URL</span>
          </span>
          {keys.length ? (
            <Select
              aria-label={t('page.console.developer.key', {
                defaultValue: 'API Key',
              })}
              className='dev-gateway__key'
              onValueChange={setKeyId}
              options={keys.map((record) => ({
                label: [record.name || 'API Key', record.masked_key]
                  .filter(Boolean)
                  .join(' · '),
                value: String(record.id),
              }))}
              value={String(selectedKey?.id ?? '')}
            />
          ) : (
            <span className='dev-field dev-field--empty'>
              {t('page.console.developer.noKey', {
                defaultValue: '还没有 API Key',
              })}
            </span>
          )}
          {selectedKey ? (
            <Button onClick={() => setConnectOpen(true)} variant='primary'>
              {t('page.console.developer.connect', {
                defaultValue: '连接向导',
              })}
            </Button>
          ) : (
            <Button render={<Link to='/console/token' />} variant='primary'>
              {t('page.console.developer.createKey', {
                defaultValue: '创建 API Key',
              })}
            </Button>
          )}
        </div>
      </section>

      <Tabs
        value={surface}
        onValueChange={(value) => setSurface(value as Surface)}
      >
        <TabsList variant='line'>
          <TabsTrigger value='agents'>Coding Agents</TabsTrigger>
          <TabsTrigger value='sdk'>
            {t('page.console.developer.sdk', { defaultValue: 'SDK 接入' })}
          </TabsTrigger>
          <TabsTrigger value='http'>HTTP API</TabsTrigger>
        </TabsList>

        {(['agents', 'sdk', 'http'] as const).map((key) => (
          <TabsContent key={key} value={key}>
            <div className='dev-steps'>
              {key === 'agents' ? (
                <div className='dev-step'>
                  {step(
                    1,
                    t('page.console.developer.pickClient', {
                      defaultValue: '选择客户端',
                    }),
                  )}
                  <div className='dev-clients'>
                    <Tabs
                      value={toolId}
                      onValueChange={(value) =>
                        setToolId(value as ConnectToolId)
                      }
                    >
                      <TabsList>
                        {AGENT_TOOLS.map((id) => (
                          <TabsTrigger key={id} value={id}>
                            {CONNECT_TOOLS.find((entry) => entry.id === id)
                              ?.name ?? id}
                          </TabsTrigger>
                        ))}
                      </TabsList>
                    </Tabs>
                    <Link className='dev-clients__more' to='/console/token'>
                      {t('page.console.developer.otherClients', {
                        defaultValue: '其他客户端',
                      })}
                    </Link>
                  </div>
                </div>
              ) : null}

              {key === 'sdk' ? (
                <div className='dev-step'>
                  {step(
                    1,
                    t('page.console.developer.pickLanguage', {
                      defaultValue: '选择语言',
                    }),
                  )}
                  <div className='dev-clients'>
                    <Tabs
                      value={sdkFormat}
                      onValueChange={(value) =>
                        setSdkFormat(value as 'python' | 'typescript')
                      }
                    >
                      <TabsList>
                        <TabsTrigger value='python'>Python</TabsTrigger>
                        <TabsTrigger value='typescript'>TypeScript</TabsTrigger>
                      </TabsList>
                    </Tabs>
                  </div>
                </div>
              ) : null}

              <div className='dev-step'>
                {step(
                  key === 'http' ? 1 : 2,
                  key === 'agents' && format === 'env'
                    ? t('page.console.developer.env', {
                        defaultValue: '写入环境变量',
                      })
                    : t('page.console.developer.code', {
                        defaultValue: '复制配置',
                      }),
                  model ? (
                    <span className='dev-models'>
                      <code>{model}</code>
                      {light && light !== model ? (
                        <code className='dev-models__light'>{light}</code>
                      ) : null}
                      {agentSave ? (
                        <span className='dev-save'>
                          {t('page.console.developer.agentSave', {
                            defaultValue: 'Agent 专线省 {{value}}%',
                            value: agentSave,
                          })}
                        </span>
                      ) : null}
                    </span>
                  ) : null,
                )}
                <CodeCard code={snippet} />
              </div>

              <div className='dev-step dev-step--last'>
                {step(
                  key === 'http' ? 2 : 3,
                  t('page.console.developer.verify', {
                    defaultValue: '发起请求并验证',
                  }),
                  <Link className='dev-step__link' to='/console/usage'>
                    {t('page.console.developer.viewLogs', {
                      defaultValue: '查看用量与日志 →',
                    })}
                  </Link>,
                )}
              </div>
            </div>
          </TabsContent>
        ))}
      </Tabs>

      <ConnectModal
        initialTool={tool?.id}
        onOpenChange={setConnectOpen}
        open={connectOpen}
        record={selectedKey}
        tokens={tokens}
      />
    </ConsolePage>
  );
}
