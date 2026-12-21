/* 自动充值 in one centered dialog: the switch and the state on one line,
 * then the three numbers, the card and the authorization line while it is
 * being set up or is on. Turning it off needs no confirmation; turning it
 * on without a saved card goes to Stripe, which saves the card and charges
 * nothing. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '../../components/ui/button';
import { Modal } from '../../components/ui/modal';
import type {
  AutoReloadSettings,
  AutoReloadState,
} from '../../components/ui/auto-reload-card';

const ANS = 'page.console.wallet.autoReload';
const whole = (value: number) => `$${value.toLocaleString('en-US')}`;
const two = (value: number) => String(value).padStart(2, '0');
const monthDay = (unix: number) => {
  const date = new Date(unix * 1000);
  return `${two(date.getMonth() + 1)}-${two(date.getDate())}`;
};

type Draft = { threshold: string; amount: string; cap: string };
type Field = keyof Draft;

type WalletAutoHandlers = {
  busy: boolean;
  saveCard: (settings: AutoReloadSettings) => void;
  turnOn: (settings: AutoReloadSettings) => Promise<boolean>;
  save: (settings: AutoReloadSettings) => Promise<boolean>;
  turnOff: () => void;
  changeCard: () => void;
};

/** "自动充值 · 开启", the label of the top-up card's row. */
export const autoStateKey = (state: AutoReloadState, paidBefore: boolean) =>
  state.setupPending
    ? 'statePending'
    : state.enabled
      ? state.pausedReason
        ? 'statePaused'
        : 'stateOn'
      : state.configured || paidBefore
        ? 'stateOff'
        : 'stateUnset';

const draftOf = (state: AutoReloadState): Draft => ({
  amount: String(state.configured ? state.amountUSD : 50),
  cap: String(state.configured ? state.monthlyCapUSD : 300),
  threshold: String(state.configured ? state.thresholdUSD : 10),
});

function Dialog({
  handlers,
  onClose,
  openEditor,
  state,
}: {
  state: AutoReloadState;
  handlers: WalletAutoHandlers;
  onClose: () => void;
  openEditor: boolean;
}) {
  const { t } = useTranslation();
  const on = state.enabled;
  const [editing, setEditing] = useState(openEditor && !on);
  const [draft, setDraft] = useState<Draft>(() => draftOf(state));
  const open = on || editing;
  const read = (value: string) => (/^\d+$/.test(value) ? Number(value) : NaN);
  const threshold = read(draft.threshold);
  const amount = read(draft.amount);
  const cap = read(draft.cap);
  let error = '';
  let bad: Field | '' = '';
  if ([threshold, amount, cap].some(Number.isNaN)) {
    error = t(`${ANS}.errorWhole`);
    bad = Number.isNaN(threshold)
      ? 'threshold'
      : Number.isNaN(amount)
        ? 'amount'
        : 'cap';
  } else if (threshold < 1) {
    error = t(`${ANS}.errorThreshold`);
    bad = 'threshold';
  } else if (amount < state.minAmountUSD) {
    error = t(`${ANS}.errorMin`, { min: whole(state.minAmountUSD) });
    bad = 'amount';
  } else if (amount > state.maxAmountUSD) {
    error = t(`${ANS}.errorMax`, { max: whole(state.maxAmountUSD) });
    bad = 'amount';
  } else if (cap < amount) {
    error = t(`${ANS}.errorCap`);
    bad = 'cap';
  }
  const dirty =
    !state.configured ||
    threshold !== state.thresholdUSD ||
    amount !== state.amountUSD ||
    cap !== state.monthlyCapUSD;
  const settings: AutoReloadSettings = {
    amountUSD: amount,
    monthlyCapUSD: cap,
    thresholdUSD: threshold,
  };
  const stateText = t(`${ANS}.${autoStateKey(state, true)}`);
  const sub = state.setupPending
    ? t(`${ANS}.pendingSub`)
    : on && state.pausedReason === 'card_declined'
      ? t(`${ANS}.pausedCard`)
      : on && state.pausedReason === 'cap_reached'
        ? t(`${ANS}.pausedCap`, { cap: whole(state.monthlyCapUSD) })
        : on
          ? [
              state.lastReload
                ? t(`${ANS}.lastShort`, {
                    amount: `$${state.lastReload.amountUSD.toLocaleString('en-US', { maximumFractionDigits: 2, minimumFractionDigits: 2 })}`,
                    date: monthDay(state.lastReload.completedAt),
                  })
                : t(`${ANS}.summaryNone`),
              t(`${ANS}.summaryMonth`, {
                cap: whole(state.monthlyCapUSD),
                spent: whole(state.monthSpentUSD),
              }),
            ].join(' · ')
          : '';
  const field = (key: Field, label: string) => (
    <div className='wk-field'>
      <label htmlFor={`wallet-auto-${key}`}>{label}</label>
      <div className='wk-inp' data-invalid={bad === key || undefined}>
        <span aria-hidden='true'>$</span>
        <input
          autoComplete='off'
          id={`wallet-auto-${key}`}
          inputMode='numeric'
          onChange={(event) =>
            setDraft((current) => ({
              ...current,
              [key]: event.target.value.trim(),
            }))
          }
          value={draft[key]}
        />
      </div>
    </div>
  );
  const footer = open ? (
    <>
      <Button disabled={handlers.busy} onClick={onClose} variant='secondary'>
        {t(`${ANS}.cancel`)}
      </Button>
      {on ? (
        <Button
          disabled={Boolean(error) || !dirty}
          loading={handlers.busy}
          onClick={() =>
            void handlers.save(settings).then((ok) => ok && onClose())
          }
          variant='primary'
        >
          {t(`${ANS}.save`)}
        </Button>
      ) : (
        <Button
          disabled={Boolean(error)}
          loading={handlers.busy}
          onClick={() =>
            state.cardLabel
              ? void handlers.turnOn(settings).then((ok) => ok && onClose())
              : handlers.saveCard(settings)
          }
          variant='primary'
        >
          {t(state.cardLabel ? `${ANS}.agreeTurnOn` : `${ANS}.agreeSaveCard`)}
        </Button>
      )}
    </>
  ) : (
    <Button onClick={onClose} variant='secondary'>
      {t('page.console.wallet.record.close')}
    </Button>
  );
  return (
    <Modal
      body={
        <div className='wk-auto'>
          <div className='wk-swrow'>
            <button
              aria-checked={on}
              aria-label={t('page.console.wallet.autoReload.title')}
              className='wk-switch'
              data-owns-chrome=''
              disabled={state.setupPending || handlers.busy}
              onClick={() => {
                if (on) handlers.turnOff();
                else setEditing((value) => !value);
              }}
              role='switch'
              type='button'
            />
            <div>
              <b>
                {t('page.console.wallet.autoReload.title')} · {stateText}
              </b>
              {sub ? <div className='wk-swrow__sub'>{sub}</div> : null}
            </div>
          </div>
          {open ? (
            <>
              <div className='wk-fields'>
                {field('threshold', t(`${ANS}.threshold`))}
                {field('amount', t(`${ANS}.amount`))}
                {field('cap', t(`${ANS}.cap`))}
              </div>
              {error ? (
                <p className='wk-error' role='alert'>
                  {error}
                </p>
              ) : null}
              <div className='wk-facts'>
                <div className='wk-row wk-row--ruled'>
                  <span>{t(`${ANS}.card`)}</span>
                  <span>
                    {state.cardLabel ? (
                      <>
                        {state.cardLabel}
                        {'　'}
                        <button
                          className='wk-link'
                          data-owns-chrome=''
                          disabled={handlers.busy}
                          onClick={handlers.changeCard}
                          type='button'
                        >
                          {t(`${ANS}.changeCard`)}
                        </button>
                      </>
                    ) : (
                      t(`${ANS}.noCard`)
                    )}
                  </span>
                </div>
              </div>
              {on ? null : (
                <p className='wk-consent'>
                  {t(`${ANS}.consent`)}
                  {state.cardLabel ? '' : t(`${ANS}.saveCardHint`)}
                </p>
              )}
            </>
          ) : null}
        </div>
      }
      busy={handlers.busy}
      className='wk-dialog'
      footer={footer}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
      open
      sheet='full'
      title={t('page.console.wallet.autoReload.title')}
    />
  );
}

/** The dialog, mounted only while open so each opening starts fresh. */
export function WalletAutoDialog({
  handlers,
  onClose,
  open,
  openEditor = true,
  state,
}: {
  state: AutoReloadState | null;
  handlers: WalletAutoHandlers;
  open: boolean;
  onClose: () => void;
  openEditor?: boolean;
}) {
  if (!open || !state) return null;
  return (
    <Dialog
      handlers={handlers}
      onClose={onClose}
      openEditor={openEditor}
      state={state}
    />
  );
}
