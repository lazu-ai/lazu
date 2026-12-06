import { Check, Copy, Eye, EyeOff } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { IconButton } from './icon-button';
import './inline-secret.css';

type InlineSecretProps = {
  masked: string;
  identity: string;
  available?: boolean;
  reveal: () => Promise<string>;
  /** Seconds the plain text stays visible; team-member views pass 30. */
  revealSeconds?: number;
};

const COPIED_MS = 1500;

/** A key shown masked in Geist Mono with always-visible show and copy icons
 *  (brand/BRAND.md §4.2). The plain text lives only in this field's memory,
 *  never in a query cache or browser storage, and hides itself again after
 *  `revealSeconds`. Copy runs inside the click: an unrevealed key goes to the
 *  clipboard as a Promise-backed ClipboardItem, so iOS Safari still accepts
 *  it after the fetch. */
export function InlineSecret({
  masked,
  identity,
  available = true,
  reveal,
  revealSeconds = 60,
}: InlineSecretProps) {
  const { t } = useTranslation();
  const [secret, setSecret] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState('');
  const generation = useRef(0);
  const field = useRef<HTMLInputElement>(null);

  useEffect(() => {
    generation.current++;
    setSecret(null);
    setError('');
    setBusy(false);
    setCopied(false);
    return () => {
      generation.current++;
    };
  }, [identity, masked]);

  useEffect(() => {
    if (secret === null) return;
    const timer = window.setTimeout(
      () => setSecret(null),
      revealSeconds * 1000,
    );
    return () => window.clearTimeout(timer);
  }, [secret, revealSeconds]);

  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), COPIED_MS);
    return () => window.clearTimeout(timer);
  }, [copied]);

  const fetchSecret = () => {
    const current = generation.current;
    const pending = secret !== null ? Promise.resolve(secret) : reveal();
    return pending.then((value) => {
      if (current === generation.current) setSecret(value);
      return value;
    });
  };

  const show = () => {
    const current = generation.current;
    setBusy(true);
    setError('');
    fetchSecret()
      .catch(() => {
        if (current === generation.current)
          setError(
            t('secret.readFailed', { defaultValue: '无法读取，请重试' }),
          );
      })
      .finally(() => {
        if (current === generation.current) setBusy(false);
      });
  };

  const copy = () => {
    const current = generation.current;
    setError('');
    const fallback = () => {
      if (current !== generation.current) return;
      setError(
        t('secret.copyFallback', { defaultValue: '请在此字段全选并复制' }),
      );
      requestAnimationFrame(() => field.current?.select());
    };
    const done = () => {
      if (current === generation.current) setCopied(true);
    };
    // Both branches call the clipboard synchronously inside the click.
    if (secret !== null) {
      navigator.clipboard.writeText(secret).then(done, fallback);
      return;
    }
    if (typeof ClipboardItem === 'undefined' || !navigator.clipboard?.write) {
      setBusy(true);
      fetchSecret()
        .then(fallback, fallback)
        .finally(() => {
          if (current === generation.current) setBusy(false);
        });
      return;
    }
    setBusy(true);
    const blob = fetchSecret().then(
      (value) => new Blob([value], { type: 'text/plain' }),
    );
    navigator.clipboard
      .write([new ClipboardItem({ 'text/plain': blob })])
      .then(done, fallback)
      .finally(() => {
        if (current === generation.current) setBusy(false);
      });
  };

  const revealed = secret !== null;

  return (
    <div className='lazu-inline-secret'>
      <div className='lazu-inline-secret__row'>
        <input
          ref={field}
          readOnly
          aria-label='API Key'
          data-revealed={revealed || undefined}
          value={secret ?? masked}
          spellCheck={false}
        />
        <IconButton
          aria-label={
            revealed
              ? t('secret.hide', { defaultValue: '隐藏' })
              : t('secret.show', { defaultValue: '显示' })
          }
          aria-pressed={revealed}
          disabled={busy || !available}
          size='sm'
          variant='ghost'
          onClick={() => {
            if (revealed) {
              setSecret(null);
              setCopied(false);
              setError('');
            } else show();
          }}
        >
          {revealed ? <EyeOff size={15} /> : <Eye size={15} />}
        </IconButton>
        <IconButton
          aria-label={
            copied
              ? t('secret.copied', { defaultValue: '已复制' })
              : t('secret.copy', { defaultValue: '复制' })
          }
          disabled={busy || !available}
          size='sm'
          variant='ghost'
          onClick={copy}
        >
          {copied ? <Check size={15} /> : <Copy size={15} />}
        </IconButton>
      </div>
      {(!available || error) && (
        <span className='lazu-inline-secret__message' role='status'>
          {error ||
            t('secret.legacy', {
              defaultValue: '旧密钥仅存摘要，无法显示全文',
            })}
        </span>
      )}
    </div>
  );
}
