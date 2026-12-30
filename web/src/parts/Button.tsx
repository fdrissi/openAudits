import type { ComponentProps } from 'react';

export const looks = {
  primary: 'justify-center rounded-control bg-brand px-6 text-on-brand inset-ring inset-ring-edge disabled:bg-disabled disabled:inset-ring-0 disabled:text-secondary',
  secondary: 'justify-center rounded-control border border-control bg-surface px-4 text-ink disabled:text-secondary',
  text: 'rounded-control px-2 text-link disabled:text-secondary',
};

export const shape = 'flex min-h-12 items-center gap-2 font-semibold';

export type Look = { look?: keyof typeof looks };

export function Button({ look = 'primary', type = 'button', className = '', ...rest }: ComponentProps<'button'> & Look) {
  return <button type={type} className={`${shape} ${looks[look]} ${className}`} {...rest} />;
}
