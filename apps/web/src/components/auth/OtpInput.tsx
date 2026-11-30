/* One real input over six visual slots.
 *
 * Using a single transparent `<input autoComplete="one-time-code">` spanning
 * the whole row means tapping any slot triggers iOS/Android OS autofill,
 * eliminates Android virtual-keyboard Backspace (`keyCode 229`) glitches, and
 * keeps paste and selection atomic without six inputs fighting over focus.
 */
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { ChangeEvent, ClipboardEvent } from 'react';

type OtpInputProps = {
  disabled?: boolean;
  length: number;
  onChange: (value: string) => void;
  value: string;
};

const digitsOnly = (raw: string) => raw.replace(/\D/g, '');

const OtpInput = ({ disabled, length, onChange, value }: OtpInputProps) => {
  const { t } = useTranslation();
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [focused, setFocused] = useState(false);

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  const handleChange = (event: ChangeEvent<HTMLInputElement>) => {
    onChange(digitsOnly(event.target.value).slice(0, length));
  };

  const handlePaste = (event: ClipboardEvent<HTMLInputElement>) => {
    const pasted = digitsOnly(event.clipboardData.getData('text'));
    if (!pasted) return;
    event.preventDefault();
    onChange(pasted.slice(0, length));
  };

  const activeIndex = Math.min(value.length, length - 1);

  return (
    <div className='auth-otp' data-disabled={disabled ? '' : undefined}>
      <input
        ref={inputRef}
        aria-label={t('page.public.auth.credentialCode')}
        autoCapitalize='none'
        autoComplete='one-time-code'
        autoCorrect='off'
        className='auth-otp__input'
        disabled={disabled}
        enterKeyHint='done'
        inputMode='numeric'
        maxLength={length}
        onBlur={() => setFocused(false)}
        onChange={handleChange}
        onFocus={() => setFocused(true)}
        onPaste={handlePaste}
        pattern='[0-9]*'
        spellCheck={false}
        type='text'
        value={value}
      />
      {Array.from({ length }, (_, index) => {
        const digit = value[index] ?? '';
        const isActive = focused && !disabled && index === activeIndex;
        return (
          <span
            key={index}
            aria-hidden='true'
            className={`auth-otp__box${digit ? ' auth-otp__box--filled' : ''}${isActive ? ' auth-otp__box--active' : ''}`}
          >
            {digit}
          </span>
        );
      })}
    </div>
  );
};

export default OtpInput;
