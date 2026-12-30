import type { ComponentProps } from 'react';

export function Panel({ className = '', ...rest }: ComponentProps<'section'>) {
  return <section className={`rounded-panel border border-hairline bg-surface ${className}`} {...rest} />;
}
