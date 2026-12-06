import BrandLogo from './BrandLogo';
import type { ComponentProps } from 'react';

type ThemedBrandLogoProps = {
  alt: string;
  size: NonNullable<ComponentProps<typeof BrandLogo>['size']>;
  variant?: NonNullable<ComponentProps<typeof BrandLogo>['variant']>;
};

// Both tones are in the markup and the theme class decides which one shows.
// The public chrome is also served as static HTML around the API-rendered
// /models pages, where no script picks a tone before paint.
const ThemedBrandLogo = ({
  alt,
  size,
  variant = 'primary',
}: ThemedBrandLogoProps) => (
  <>
    <BrandLogo
      variant={variant}
      tone='graphite'
      size={size}
      alt={alt}
      className='lazu-logo--light'
    />
    <BrandLogo
      variant={variant}
      tone='paper'
      size={size}
      alt=''
      aria-hidden='true'
      className='lazu-logo--dark'
    />
  </>
);

export default ThemedBrandLogo;
