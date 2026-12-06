/* First run on the overview (brand/console.md, empty states): under the five
 * waiting cards, the three steps to a first request on the left and a quick
 * start on the right. It stays until the account's first request. */
import { Check, Copy } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import './onboarding.css';
import { LazuMark } from '../../brand/LazuMark';
import { copy } from '../../helpers/clipboard';
import { Button } from '../ui/button';
import { CodeCard } from '../ui/code-card';
import type { OnboardingState } from './useOnboarding';

type Props = {
  /** The access address, without /v1. */
  apiBase: string;
  balance: number | undefined;
  docsHref: string;
  state: OnboardingState;
};

const KEY = '$LAZU_API_KEY';
const ns = 'page.console.onboarding';

const snippets = (base: string) => ({
  claude: {
    file: '~/.claude/settings.json',
    code: `// ${'{{comment}}'}
{
  "env": {
    "ANTHROPIC_BASE_URL": "${base}",
    "ANTHROPIC_AUTH_TOKEN": "${KEY}"
  }
}`,
  },
  curl: {
    file: 'POST /v1/messages',
    code: `curl ${base}/v1/messages \\
  -H "x-api-key: ${KEY}" \\
  -H "anthropic-version: 2023-06-01" \\
  -H "content-type: application/json" \\
  -d '{"model": "claude-sonnet-5-5", "max_tokens": 256,
       "messages": [{"role": "user", "content": "Hello"}]}'`,
  },
  python: {
    file: 'pip install anthropic',
    code: `from anthropic import Anthropic

client = Anthropic(base_url="${base}", api_key="${KEY}")
reply = client.messages.create(
    model="claude-sonnet-5-5", max_tokens=256,
    messages=[{"role": "user", "content": "Hello"}],
)`,
  },
});

type Lang = keyof ReturnType<typeof snippets>;

const OnboardingTakeover = ({ apiBase, balance, docsHref, state }: Props) => {
  const { t } = useTranslation();
  const [lang, setLang] = useState<Lang>('claude');
  const funded = balance !== undefined && balance > 0;
  const all = snippets(apiBase);
  const code = all[lang].code.replace(
    '{{comment}}',
    t(`${ns}.claudeComment`, {
      defaultValue: '写入配置后在终端运行 claude 即可接入',
    }),
  );

  const steps = [
    {
      key: 'topup',
      done: funded,
      label: t(`${ns}.step.topup`, { defaultValue: '充值账户余额' }),
      sub: t(`${ns}.step.topupSub`, { defaultValue: '最低 $10' }),
      aside: funded ? null : (
        <Link className='onb-row__go' to='/console/wallet'>
          {t(`${ns}.goTopup`, { defaultValue: '去充值 →' })}
        </Link>
      ),
    },
    {
      key: 'key',
      done: state.has_key,
      label: t(`${ns}.step.firstKey`, { defaultValue: '创建第一把 API Key' }),
      aside: state.has_key ? null : (
        <span className='onb-row__mono'>
          {t(`${ns}.keyCount`, { defaultValue: '0 把' })}
        </span>
      ),
    },
    {
      key: 'call',
      done: state.has_request,
      label: t(`${ns}.step.call`, { defaultValue: '指向接入地址并调用' }),
      sub: <span className='onb-row__mono'>{apiBase}</span>,
      aside: (
        <span className='onb-row__muted'>
          {t(`${ns}.waiting`, { defaultValue: '待调用' })}
        </span>
      ),
    },
  ];

  return (
    <section aria-labelledby='onboarding-takeover-title' className='onb-split'>
      <div className='onb-split__start'>
        <span className='lazu-empty__crest onb-split__crest' aria-hidden='true'>
          <LazuMark size={18} />
        </span>
        <h2 className='onb-split__title' id='onboarding-takeover-title'>
          {t(`${ns}.firstRequestTitle`, {
            defaultValue: '发出你的第一条 API 请求',
          })}
        </h2>
        <ol className='onb-rows'>
          {steps.map((step, index) => (
            <li className='onb-row' key={step.key}>
              <span className='onb-row__num' data-done={step.done || undefined}>
                {step.done ? (
                  <Check aria-hidden='true' size={12} />
                ) : (
                  String(index + 1).padStart(2, '0')
                )}
              </span>
              <span className='onb-row__text'>
                <strong>{step.label}</strong>
                {step.sub ? <small>{step.sub}</small> : null}
              </span>
              {step.done ? null : step.aside}
            </li>
          ))}
        </ol>
        <span className='onb-split__spacer' />
        <div className='onb-split__actions'>
          {state.has_key ? null : (
            <Button
              render={<Link to='/console/token?create=1' />}
              variant='primary'
            >
              {t(`${ns}.createFirstKey`, { defaultValue: '+ 创建第一把 Key' })}
            </Button>
          )}
          {funded ? null : (
            <Button render={<Link to='/console/wallet' />} variant='secondary'>
              {t(`${ns}.toWallet`, { defaultValue: '前往充值' })}
            </Button>
          )}
          <a
            className='onb-split__docs'
            href={docsHref}
            rel='noreferrer'
            target='_blank'
          >
            {t(`${ns}.docs`, { defaultValue: '查看接入文档 ↗' })}
          </a>
        </div>
      </div>
      <div className='onb-split__code'>
        <div className='onb-split__code-head'>
          <strong>
            {t(`${ns}.quickStart`, { defaultValue: '快速接入示例' })}
          </strong>
          <span className='onb-row__mono'>{all[lang].file}</span>
        </div>
        <CodeCard
          activeTab={lang}
          code={code}
          onTab={(key) => setLang(key as Lang)}
          secret={KEY}
          tabs={[
            { key: 'claude', label: 'Claude Code' },
            { key: 'curl', label: 'cURL' },
            { key: 'python', label: 'Python' },
          ]}
          footer={
            <>
              <span>
                {t(`${ns}.defaultAddress`, { defaultValue: '默认接入地址' })}
              </span>
              <span className='onb-row__mono onb-split__addr'>{apiBase}</span>
              <button
                aria-label={t('ui.code.copy', { defaultValue: '复制' })}
                className='onb-split__copy'
                onClick={() => void copy(apiBase)}
                type='button'
              >
                <Copy aria-hidden='true' size={14} />
              </button>
            </>
          }
        />
      </div>
    </section>
  );
};

export default OnboardingTakeover;
