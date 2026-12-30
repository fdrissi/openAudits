import { useEffect, useState, type ReactNode } from 'react';
import { knownCompany } from '../session';
import { applyBrand } from '../theme';
import { CompanyMark } from './CompanyMark';

// under stands below the title, where company is the name of the one this device knows. foot is what stays at the
// end of the screen on a phone.
type Props = { title: string; under: (company: string) => ReactNode; onSubmit: () => void; foot: ReactNode; children: ReactNode };

// A screen before somebody is signed in.
export function Entrance({ title, under, onSubmit, foot, children }: Props) {
  const [company] = useState(knownCompany);

  useEffect(() => {
    if (company) applyBrand(company.brandColour);
  }, [company]);

  return (
    <form
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit();
      }}
      className="flex min-h-dvh flex-col md:mx-auto md:max-w-[390px]"
    >
      <title>{title}</title>
      <main className="flex flex-1 flex-col gap-8 px-4 pt-18 pb-4 md:flex-none">
        <div className="flex flex-col gap-4">
          {company && <CompanyMark name={company.name} />}
          <div>
            <h1 className="text-title font-semibold">{title}</h1>
            <div className="mt-1 break-words text-secondary">{under(company?.name ?? '')}</div>
          </div>
        </div>
        <div className="flex flex-col gap-4">{children}</div>
      </main>
      <div className="flex flex-col gap-4 px-4 pt-3 pb-6">{foot}</div>
    </form>
  );
}
