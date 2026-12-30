import type { ComponentProps, ReactNode } from 'react';
import { PhoneFull } from './PhoneFull';

export type PageProps = Omit<ComponentProps<'main'>, 'title'> & {
  title: string;
  // What the window is called, when that is more than the title.
  windowTitle?: string;
  detail?: string | undefined;
  // Before the title, such as the way back.
  start?: ReactNode;
  aside?: ReactNode;
  // Under the title, and always in view.
  top?: ReactNode;
  footer?: ReactNode;
};

// A page that fills the screen, and only its middle scrolls. The rest goes to that middle. It knows nothing of who is
// signed in, so that the page of a link can have it too.
export function Page({ title, windowTitle = title, detail, start, aside, top, footer, className = '', children, ...main }: PageProps) {
  return (
    <div className="mx-auto flex h-dvh max-w-[620px] flex-col border-hairline md:border-x">
      <title>{windowTitle}</title>
      <header className="shrink-0 border-b border-hairline bg-surface">
        <div className={`flex min-h-16 items-center gap-1 pr-4 ${start ? 'pl-1' : 'pl-4'}`}>
          {start}
          <div className="min-w-0 flex-1 py-1">
            <h1 className="text-title font-semibold break-words">{title}</h1>
            {detail && <p className="text-small break-words text-secondary">{detail}</p>}
          </div>
          {aside}
        </div>
        {top}
      </header>
      <main className={`min-h-0 flex-1 overflow-y-auto ${className}`} {...main}>
        {children}
      </main>
      <PhoneFull />
      {footer && <Footer>{footer}</Footer>}
    </div>
  );
}

export function Footer({ children }: { children: ReactNode }) {
  return (
    <div className="flex shrink-0 flex-col gap-2 border-t border-hairline bg-surface px-4 pt-3 pb-[max(12px,env(safe-area-inset-bottom))]">{children}</div>
  );
}
