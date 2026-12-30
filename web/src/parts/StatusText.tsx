import type { ReactNode } from 'react';
import { Icon, type IconName } from './Icon';

const looks = {
  pass: { icon: 'pass', colour: 'text-pass' },
  fail: { icon: 'fail', colour: 'text-fail' },
  critical: { icon: 'warning', colour: 'text-fail' },
  warning: { icon: 'warning', colour: 'text-warning' },
  open: { icon: 'clock', colour: 'text-warning' },
  late: { icon: 'clock', colour: 'text-fail' },
  due: { icon: 'clock', colour: 'text-secondary' },
} satisfies Record<string, { icon: IconName; colour: string }>;

type Props = { status: keyof typeof looks; children: ReactNode };

// A status is always words with a small icon, never colour alone. The words stand on the line they are in.
export function StatusText({ status, children }: Props) {
  const { icon, colour } = looks[status];
  return (
    <span className={`text-small font-semibold ${colour}`}>
      <Icon name={icon} small className="mr-1.5 inline align-[-3px]" />
      {children}
    </span>
  );
}
