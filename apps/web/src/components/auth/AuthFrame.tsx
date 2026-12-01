/* The sign-in split: a white blueprint column on the left that holds the
 * wordmark, the chrome controls and the form, and a photograph on the right.
 *
 * Its own light module on purpose. The /login route fallback in AppLoading
 * draws this same frame around the door outline, so the frame is on screen
 * from the first paint and nothing moves when the real door arrives. Keep it
 * free of the form implementation, which is what the lazy route chunk is for.
 */
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import gallery1200Avif from '../../assets/auth/concrete-gallery-1200.avif';
import gallery1200Webp from '../../assets/auth/concrete-gallery-1200.webp';
import gallery1800Avif from '../../assets/auth/concrete-gallery-1800.avif';
import gallery1800Webp from '../../assets/auth/concrete-gallery-1800.webp';
import BrandLogo from '../../brand/BrandLogo';
import { useActualTheme } from '../../context/Theme';
import type { ReactNode } from 'react';

type AuthFrameProps = {
  children?: ReactNode;
  /** The theme and language controls; the route fallback leaves the slot empty. */
  controls?: ReactNode;
};

/* The photograph is decoration: the form column says everything the page
   needs. Its mono lines are the product's own signboard, the same in every
   language; only the operator's name comes from the locale files, as the
   site footer's does. */
function AuthPhoto() {
  const { t } = useTranslation();
  return (
    <div aria-hidden='true' className='auth-split__photo'>
      <picture>
        <source
          sizes='65vw'
          srcSet={`${gallery1200Avif} 1200w, ${gallery1800Avif} 1448w`}
          type='image/avif'
        />
        <source
          sizes='65vw'
          srcSet={`${gallery1200Webp} 1200w, ${gallery1800Webp} 1448w`}
          type='image/webp'
        />
        <img
          alt=''
          className='auth-split__img'
          decoding='async'
          src={gallery1800Webp}
        />
      </picture>
      <p className='auth-split__sign'>
        THE MODEL ACCOUNT
        <span>FOR AGENTS, VIDEO, PIPELINES</span>
      </p>
      <p className='auth-split__foot'>
        <span>OPEN-SOURCE GATEWAY</span>
        <span>{t('page.public.auth.photoOperator')}</span>
      </p>
    </div>
  );
}

export function AuthFrame({ children, controls }: AuthFrameProps) {
  const actualTheme = useActualTheme();
  return (
    <div className='auth-page-shell'>
      <div className='auth-split'>
        <div className='auth-split__form'>
          <span aria-hidden='true' className='auth-split__cross' />
          <div className='auth-split__top'>
            <Link
              aria-label='Lazu'
              className='auth-split__mark'
              to='/'
              viewTransition
            >
              <BrandLogo
                alt='Lazu'
                size='hero'
                tone={actualTheme === 'dark' ? 'paper' : 'graphite'}
                variant='primary'
              />
            </Link>
            <div className='auth-split__controls'>{controls}</div>
          </div>
          <div className='auth-split__body'>{children}</div>
        </div>
        <AuthPhoto />
      </div>
    </div>
  );
}
