/* The console's code card (brand/console.md, empty states): an optional row of
 * language tabs or a title, a right-hand meta and 复制, then numbered lines.
 * Keys in JSON and the first command word read in ink, comments in faint, and
 * the Key placeholder or masked Key sits in a soft shell. An optional footer
 * row holds one more fact, such as the access address. */
import { Copy } from 'lucide-react';
import React from 'react';
import { useTranslation } from 'react-i18next';
import { notify } from './toast';
import { copy } from '../../helpers/clipboard';
import { cn } from '../../lib/cn';
import './code-card.css';

type Tab = { key: string; label: React.ReactNode };

type Props = {
  code: string;
  /** Text to copy; the code itself by default. */
  copyText?: string;
  /** Copies in its own way (a Key read on demand) instead. */
  onCopy?: () => void;
  /** Shown in a shell wherever it appears in the code. */
  secret?: string;
  tabs?: Tab[];
  activeTab?: string;
  onTab?: (key: string) => void;
  title?: React.ReactNode;
  meta?: React.ReactNode;
  footer?: React.ReactNode;
  className?: string;
};

/* A comment starts at // or #, but not the // of a URL. */
const TOKEN = /("(?:[^"\\]|\\.)*")(\s*:)?|((?<!:)\/\/.*$|#.*$)/g;

function renderLine(line: string, secret: string | undefined, index: number) {
  const out: React.ReactNode[] = [];
  const leading = /^(\s*)(curl|import|from|const|await|export)\b/.exec(line);
  let rest = line;
  if (leading) {
    out.push(leading[1], <b key='kw'>{leading[2]}</b>);
    rest = line.slice(leading[0].length);
  }
  let last = 0;
  let n = 0;
  for (const match of rest.matchAll(TOKEN)) {
    const at = match.index ?? 0;
    if (at > last) out.push(rest.slice(last, at));
    if (match[3]) {
      out.push(
        <i className='lz-code__comment' key={`c${n++}`}>
          {match[3]}
        </i>,
      );
    } else if (match[2]) {
      out.push(<b key={`k${n++}`}>{match[1]}</b>, match[2]);
    } else {
      out.push(match[1]);
    }
    last = at + match[0].length;
  }
  if (last < rest.length) out.push(rest.slice(last));
  if (!secret) return out;
  /* Wrap the secret wherever it landed inside a plain string piece; quotes
     right around it go into the pill with it. */
  return out.flatMap((piece, i) => {
    if (typeof piece !== 'string' || !piece.includes(secret)) return [piece];
    const parts = piece.split(secret);
    return parts.flatMap((part, j) => {
      if (j === parts.length - 1) return [part];
      const quoted = part.endsWith('"') && parts[j + 1].startsWith('"');
      if (quoted) parts[j + 1] = parts[j + 1].slice(1);
      return [
        quoted ? part.slice(0, -1) : part,
        <span className='lz-code__secret' key={`s${index}-${i}-${j}`}>
          {quoted ? `"${secret}"` : secret}
        </span>,
      ];
    });
  });
}

export function CodeCard({
  code,
  copyText,
  onCopy: copyOverride,
  secret,
  tabs,
  activeTab,
  onTab,
  title,
  meta,
  footer,
  className,
}: Props) {
  const { t } = useTranslation();
  const lines = code.replace(/\n$/, '').split('\n');
  const onCopy = () => {
    if (copyOverride) {
      copyOverride();
      return;
    }
    void copy(copyText ?? code).then((done) => {
      if (done) notify.success(t('ui.code.copied', { defaultValue: '已复制' }));
    });
  };
  return (
    <div className={cn('lz-code', className)}>
      <div className='lz-code__head'>
        {tabs?.length ? (
          <div className='lz-code__tabs' role='tablist'>
            {tabs.map((tab) => (
              <button
                data-owns-chrome
                aria-selected={tab.key === activeTab}
                className='lz-code__tab'
                key={tab.key}
                onClick={() => onTab?.(tab.key)}
                role='tab'
                type='button'
              >
                {tab.label}
              </button>
            ))}
          </div>
        ) : (
          <div className='lz-code__title'>{title}</div>
        )}
        <div className='lz-code__meta'>
          {meta}
          <button
            data-owns-chrome
            className='lz-code__copy'
            onClick={onCopy}
            type='button'
          >
            <Copy aria-hidden='true' size={12} />
            {t('ui.code.copy', { defaultValue: '复制' })}
          </button>
        </div>
      </div>
      <pre className='lz-code__body'>
        {lines.map((line, index) => (
          <span className='lz-code__line' key={index}>
            <span className='lz-code__ln' aria-hidden='true'>
              {index + 1}
            </span>
            <span>{renderLine(line, secret, index)}</span>
          </span>
        ))}
      </pre>
      {footer ? <div className='lz-code__foot'>{footer}</div> : null}
    </div>
  );
}
