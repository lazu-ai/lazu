import { Eye, EyeOff } from 'lucide-react';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import './auth.css';
import { AuthFrame } from './AuthFrame';
import ChromeControls from '../layout/headerbar/ChromeControls';
import { Field, FieldMessage, Label } from '../ui/field';
import { Input } from '../ui/input';
import type { ChangeEvent, ReactNode } from 'react';
import type { UseFormRegisterReturn } from 'react-hook-form';

type AuthShellProps = {
  children: ReactNode;
};

type AuthPanelProps = {
  children?: ReactNode;
  description?: ReactNode;
  /** A short mono line above the title; only the door carries one. */
  eyebrow?: ReactNode;
  footer?: ReactNode;
  /** Changing this animates the panel body from its old height to its new one. */
  morphToken?: string;
  title: ReactNode;
};

type AuthTextFieldProps = {
  /** Tertiary action, e.g. "forgot password": on the label row, or under the
      field when the label is hidden. */
  aside?: ReactNode;
  autoComplete?: string;
  disabled?: boolean;
  error?: ReactNode;
  /** Keep the label for assistive tech only; the placeholder names the field. */
  hideLabel?: boolean;
  id: string;
  label: ReactNode;
  name?: string;
  /** Controlled callers pass onChange/value; form-driven callers pass register. */
  onChange?: (value: string) => void;
  placeholder?: string;
  readOnly?: boolean;
  register?: UseFormRegisterReturn;
  type?: string;
  value?: string;
};

type AuthDividerProps = {
  children: ReactNode;
};

type AuthSegmentedOption = {
  label: ReactNode;
  value: string;
};

type AuthSegmentedProps = {
  ariaLabel: string;
  onChange: (value: string) => void;
  options: AuthSegmentedOption[];
  value: string;
};

const prefersReducedMotion = () =>
  typeof window !== 'undefined' &&
  window.matchMedia('(prefers-reduced-motion: reduce)').matches;

/* Auth shell: the sign-in split (see AuthFrame) with the theme and language
 * controls in its top row, and whatever the route puts in the form column. */
export function AuthShell({ children }: AuthShellProps) {
  return (
    <AuthFrame
      controls={<ChromeControls className='auth-page-controls' theme='icon' />}
    >
      {children}
    </AuthFrame>
  );
}

/* Animates its own height between two contents.
 *
 * The old height has to be read while the DOM still holds the old content, so
 * it is measured in the render phase — this is the "First" read of a FLIP, and
 * the effect below plays it. Without it the column snaps between step heights,
 * which is what made the previous email→code transition read as a flash. */
function AuthMorph({
  children,
  token,
}: {
  children: ReactNode;
  token: string;
}) {
  const boxRef = useRef<HTMLDivElement>(null);
  const innerRef = useRef<HTMLDivElement>(null);
  const lastToken = useRef(token);
  const fromHeight = useRef<number | null>(null);

  if (lastToken.current !== token && boxRef.current) {
    fromHeight.current = boxRef.current.getBoundingClientRect().height;
  }

  useLayoutEffect(() => {
    if (lastToken.current === token) return;
    lastToken.current = token;

    const box = boxRef.current;
    const inner = innerRef.current;
    const from = fromHeight.current;
    fromHeight.current = null;
    if (!box || !inner || from == null || prefersReducedMotion()) return;

    const to = inner.getBoundingClientRect().height;
    if (Math.abs(to - from) < 1) return;

    // Animated rather than transitioned, so the element's own height is never
    // pinned to an inline value: a CSS transition here leaves the box stuck at
    // the old height whenever its transitionend does not arrive, which clips
    // the taller step away behind `overflow: hidden`.
    const play = box.animate([{ height: `${from}px` }, { height: `${to}px` }], {
      duration: 240,
      easing: 'cubic-bezier(0.2, 0.8, 0.2, 1)',
    });
    // Clip only while the height is moving; a permanently hidden overflow
    // would cut the focus ring off a full-width field.
    box.style.overflow = 'hidden';
    const unclip = () => {
      box.style.overflow = '';
    };
    play.addEventListener('finish', unclip);
    play.addEventListener('cancel', unclip);
    return () => {
      play.cancel();
    };
  }, [token]);

  return (
    <div className='auth-morph' ref={boxRef}>
      <div className='auth-morph__inner' key={token} ref={innerRef}>
        {children}
      </div>
    </div>
  );
}

/* Grows or collapses a field in place.
 *
 * Switching the door between a code and a password used to swap the whole
 * panel — AuthMorph keyed its content by credential, so the provider buttons,
 * the segmented switch you had just pressed, the address you had typed and
 * the consent notice all unmounted, remounted at opacity 0 and faded back in.
 * That is the blink. Now only the thing that actually changes moves: the
 * password field opens from a zero-height grid row and closes the same way,
 * and everything around it is pushed rather than repainted. */
const REVEAL_MS = 240;

export function AuthReveal({
  children,
  open,
}: {
  children: ReactNode;
  open: boolean;
}) {
  const [present, setPresent] = useState(open);
  const [shown, setShown] = useState(open);
  // Overflow is clipped only while the row is moving; a permanently hidden
  // overflow would cut the focus ring off the field inside.
  const [settled, setSettled] = useState(open);

  useEffect(() => {
    const instant = prefersReducedMotion();
    if (open) {
      setPresent(true);
      if (instant) {
        setShown(true);
        setSettled(true);
        return undefined;
      }
      // One painted frame at 0fr, so the transition has somewhere to start.
      const frame = requestAnimationFrame(() => setShown(true));
      const settle = setTimeout(() => setSettled(true), REVEAL_MS + 20);
      return () => {
        cancelAnimationFrame(frame);
        clearTimeout(settle);
      };
    }
    setShown(false);
    setSettled(false);
    if (instant) {
      setPresent(false);
      return undefined;
    }
    const unmount = setTimeout(() => setPresent(false), REVEAL_MS + 20);
    return () => clearTimeout(unmount);
  }, [open]);

  if (!present) return null;
  return (
    <div
      className='auth-reveal'
      data-settled={settled || undefined}
      data-state={shown ? 'open' : 'closed'}
    >
      <div className='auth-reveal__inner'>{children}</div>
    </div>
  );
}

export function AuthPanel({
  children,
  description,
  eyebrow,
  footer,
  morphToken = 'static',
  title,
}: AuthPanelProps) {
  return (
    <section className='auth-column'>
      <AuthMorph token={morphToken}>
        <div className='auth-body'>
          <div className='auth-heading'>
            {eyebrow ? <p className='auth-eyebrow'>{eyebrow}</p> : null}
            <h1 className='auth-title'>{title}</h1>
            {description ? (
              <p className='auth-description'>{description}</p>
            ) : null}
          </div>
          {children}
          {footer ? <div className='auth-footer'>{footer}</div> : null}
        </div>
      </AuthMorph>
    </section>
  );
}

export function AuthTextField({
  aside,
  autoComplete,
  disabled,
  error,
  hideLabel = false,
  id,
  label,
  name,
  onChange,
  placeholder,
  readOnly,
  register,
  type = 'text',
  value,
}: AuthTextFieldProps) {
  const isPassword = type === 'password';
  const [revealed, setRevealed] = useState(false);
  /* A revealed field that is emptied has to go back to hidden. Switching the
     door to the code and back inside the 240ms collapse cancels the unmount,
     so this component survives with `revealed` still true — and the next
     password would be typed in the clear without anyone asking for that. */
  useEffect(() => {
    if (!value) setRevealed(false);
  }, [value]);
  const { t } = useTranslation();
  const effectiveType = isPassword && revealed ? 'text' : type;

  return (
    <Field>
      {hideLabel ? (
        <Label className='sr-only' htmlFor={id}>
          {label}
        </Label>
      ) : (
        <div className='auth-field-labelrow'>
          <Label htmlFor={id}>{label}</Label>
          {aside}
        </div>
      )}
      <div className='auth-field-control'>
        <Input
          id={id}
          name={name}
          aria-describedby={error ? `${id}-error` : undefined}
          // Every auth field holds an address, a username or a password:
          // a phone keyboard must not capitalise or correct what is typed.
          autoCapitalize='none'
          autoComplete={autoComplete}
          autoCorrect='off'
          className={isPassword ? 'auth-field-input--with-trailing' : undefined}
          disabled={disabled}
          error={Boolean(error)}
          onChange={
            onChange
              ? (event: ChangeEvent<HTMLInputElement>) =>
                  onChange(event.target.value)
              : undefined
          }
          placeholder={placeholder}
          readOnly={readOnly}
          spellCheck={false}
          type={effectiveType}
          value={value}
          {...register}
        />
        {isPassword ? (
          <button
            type='button'
            className='auth-field-trailing-button'
            aria-label={
              revealed
                ? t('page.public.auth.hidePassword', {
                    defaultValue: 'Hide password',
                  })
                : t('page.public.auth.showPassword', {
                    defaultValue: 'Show password',
                  })
            }
            aria-pressed={revealed}
            onClick={() => setRevealed((prev) => !prev)}
          >
            {revealed ? <EyeOff size={16} /> : <Eye size={16} />}
          </button>
        ) : null}
      </div>
      <FieldMessage error id={`${id}-error`}>
        {error}
      </FieldMessage>
      {hideLabel && aside ? (
        <div className='auth-field-after'>{aside}</div>
      ) : null}
    </Field>
  );
}

export function AuthDivider({ children }: AuthDividerProps) {
  return (
    <div className='auth-divider' role='separator'>
      <span aria-hidden='true' />
      <span>{children}</span>
      <span aria-hidden='true' />
    </div>
  );
}

/* Which credential the visitor uses is a route between two ways in, not the
 * action that gets them in — so the selected half takes the neutral selected
 * surface rather than the accent, and never outranks the primary button. */
export function AuthSegmented({
  ariaLabel,
  onChange,
  options,
  value,
}: AuthSegmentedProps) {
  return (
    <div className='auth-seg' role='tablist' aria-label={ariaLabel}>
      {options.map((option) => (
        <button
          key={option.value}
          aria-selected={option.value === value}
          className='auth-seg__option'
          // The selected half paints a surface, so it opts out of the global
          // native-button reset in index.css.
          data-owns-chrome
          onClick={() => onChange(option.value)}
          role='tab'
          type='button'
        >
          {option.label}
        </button>
      ))}
    </div>
  );
}
