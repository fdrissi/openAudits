import type { ComponentProps } from 'react';
import { Link } from 'react-router';
import { looks, shape, type Look } from './Button';

// Looks like a button and goes to another screen. In a file of its own, because the page of a link has no other
// screens and loads no router.
export function LinkButton({ look = 'primary', className = '', ...rest }: ComponentProps<typeof Link> & Look) {
  return <Link className={`${shape} ${looks[look]} ${className}`} {...rest} />;
}
