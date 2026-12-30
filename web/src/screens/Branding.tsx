import { useState, type ReactNode } from 'react';
import { request } from '../api/client';
import type { Branding as BrandingDetails } from '../api/types';
import { Button } from '../parts/Button';
import { Icon } from '../parts/Icon';
import { LogoField, LogoMark, sendLogo, type Logo } from '../parts/LogoField';
import { Notice } from '../parts/Notice';
import { Panel } from '../parts/Panel';
import { StatusText } from '../parts/StatusText';
import { TextField } from '../parts/TextField';
import { useSaving } from '../parts/SetUp';
import { NeedsAccess, WebFrame, wholeCompany } from '../parts/WebFrame';
import { useSession } from '../session';
import { brandColours, brandStyle, colourProblem, contrast } from '../theme';

const swatches = [
  { name: 'Navy', colour: '#1F3A5F' },
  { name: 'Burgundy', colour: '#6B2737' },
  { name: 'Dark green', colour: '#2C4A3E' },
  { name: 'Slate', colour: '#4A5563' },
  { name: 'Grey blue', colour: '#B9C7D3' },
  { name: 'Black', colour: '#1B2430' },
];

const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();

export function Branding() {
  return (
    <NeedsAccess title="Branding" needs={wholeCompany}>
      <Design />
    </NeedsAccess>
  );
}

// The name, logo and colour of the company, with an example of what they look like.
function Design() {
  const { company } = useSession();
  const [draft, setDraft] = useState<BrandingDetails>(() => ({ name: company.name, logoId: company.logoId ?? '', brandColour: company.brandColour }));
  const [logoBytes, setLogoBytes] = useState<ArrayBuffer | null>(null);
  const [saved, setSaved] = useState(false);
  const saving = useSaving(['name', 'logoId', 'brandColour']);
  const { problems, note, busy, form } = saving;
  const changed = draft.name !== company.name || draft.logoId !== (company.logoId ?? '') || !same(draft.brandColour, company.brandColour);
  const logo = { id: draft.logoId, bytes: logoBytes };
  const typedProblem = colourProblem(draft.brandColour);
  // The example keeps the last colour that can be used while another one is typed.
  const [good, setGood] = useState(company.brandColour);

  function change(part: Partial<BrandingDetails>) {
    setDraft({ ...draft, ...part });
    setSaved(false);
    if (part.brandColour !== undefined && !colourProblem(part.brandColour)) setGood(part.brandColour);
    saving.forget(...Object.keys(part));
  }

  function save() {
    if (typedProblem) return saving.refuse('', { brandColour: typedProblem });
    void saving.run(async () => {
      await sendLogo(logo);
      setDraft(await request<BrandingDetails>('PUT', '/api/setup/branding', draft));
      setLogoBytes(null);
      setSaved(true);
    });
  }

  return (
    <WebFrame title="Branding">
      <Notice>{saved && !changed && 'Saved. Reports that are finished from now on look like this. Finished ones stay as they are.'}</Notice>
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)]">
        <Panel aria-label="Name, logo and colour" className="p-4">
          <form
            ref={form}
            noValidate
            className="flex flex-col gap-6 *:empty:-mb-6"
            onSubmit={(e) => {
              e.preventDefault();
              save();
            }}
          >
            <TextField label="Company name" required autoComplete="off" value={draft.name} error={problems.name} onChange={(name) => change({ name })} />
            <LogoField
              name={draft.name}
              logo={logo}
              hint="Without one, the first letter of the name is used."
              error={problems.logoId}
              onChange={({ id: logoId, bytes }) => {
                setLogoBytes(bytes);
                change({ logoId });
              }}
            />
            <Colour colour={draft.brandColour} good={good} problem={problems.brandColour ?? ''} onChange={(brandColour) => change({ brandColour })} />
            <Notice look="problem">{note}</Notice>
            <Button type="submit" disabled={!changed} aria-disabled={busy} className="self-start">
              {busy ? 'Saving' : 'Save branding'}
            </Button>
          </form>
        </Panel>
        <section aria-label="Live preview" className="flex flex-col gap-3">
          <h2 className="text-section font-semibold">Live preview</h2>
          <div className="grid items-start gap-4 md:grid-cols-2" style={brandStyle(good)}>
            <Sample name="Phone">
              <PhoneSample name={draft.name} logo={logo} />
            </Sample>
            <Sample name="Report">
              <ReportSample name={draft.name} logo={logo} />
            </Sample>
          </div>
        </section>
      </div>
    </WebFrame>
  );
}

type ColourProps = { colour: string; good: string; problem: string; onChange: (colour: string) => void };

function Colour({ colour, good, problem, onChange }: ColourProps) {
  const { brand, onBrand, link } = brandColours(good);
  const text = onBrand === '#ffffff' ? 'White' : 'Dark';
  const own = link === brand;
  return (
    <div role="group" aria-label="Colour" className="flex flex-col gap-3">
      <TextField
        label="Brand colour"
        required
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        maxLength={7}
        value={colour}
        error={problem}
        onChange={onChange}
      />
      <div className="flex flex-wrap gap-2">
        {swatches.map((swatch) => (
          <button
            key={swatch.name}
            type="button"
            aria-label={swatch.name}
            aria-pressed={same(swatch.colour, colour)}
            title={swatch.name}
            onClick={() => onChange(swatch.colour)}
            className="grid size-12 place-items-center rounded-control border border-control bg-surface aria-pressed:border-ink aria-pressed:outline-2 aria-pressed:outline-ink"
          >
            <span className="size-9 rounded-mark" style={{ background: swatch.colour }} />
          </button>
        ))}
      </div>
      <AnyColour colour={good} onChange={onChange} />
      <div className="flex flex-col gap-3 rounded-panel bg-ground p-4" style={brandStyle(good)}>
        <span className="font-medium">Readable text</span>
        <Example sample={<span className="flex min-h-12 items-center rounded-control bg-brand inset-ring inset-ring-edge px-4 font-semibold text-on-brand">Start audit</span>}>
          <span className="block">{`${text} text on buttons`}</span>
          <span className="block text-small text-secondary">{`Contrast ${(Math.floor(contrast(brand, onBrand) * 10) / 10).toFixed(1)} to 1. Easy to read.`}</span>
        </Example>
        <Example sample={<span className="px-4 font-semibold text-link">Continue</span>}>
          <span className="block">{own ? 'Links use your colour' : 'Links are dark'}</span>
          <span className="block text-small text-secondary">{own ? 'It reads well on white.' : 'Your colour is too light for text on white.'}</span>
        </Example>
      </div>
      <p className="text-small text-secondary">Pass, fail and warning colours stay the same for every brand.</p>
    </div>
  );
}

function Example({ sample, children }: { sample: ReactNode; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[120px_minmax(0,1fr)] items-center gap-3">
      <div className="justify-self-start">{sample}</div>
      <div>{children}</div>
    </div>
  );
}

// The colour picker of the browser.
function AnyColour({ colour, onChange }: { colour: string; onChange: (colour: string) => void }) {
  return (
    <label className="flex min-h-12 cursor-pointer items-center gap-3 self-start">
      <input
        type="color"
        value={colour.toLowerCase()}
        onChange={(e) => onChange(e.target.value.toUpperCase())}
        className="h-12 w-14 cursor-pointer rounded-control border border-control bg-surface p-1"
      />
      Pick any colour
    </label>
  );
}

function Sample({ name, children }: { name: string; children: ReactNode }) {
  return (
    <figure className="flex flex-col gap-2">
      <figcaption className="text-small text-secondary">{name}</figcaption>
      <div inert className="overflow-hidden rounded-panel border border-control bg-ground">
        {children}
      </div>
    </figure>
  );
}

function PhoneSample({ name, logo }: { name: string; logo: Logo }) {
  return (
    <>
      <div className="flex min-h-14 items-center gap-3 border-b border-hairline bg-surface px-4">
        <LogoMark name={name} logo={logo} />
        <span className="min-w-0 truncate font-semibold">{name}</span>
      </div>
      <div className="flex flex-col gap-4 p-4">
        <span className="text-title font-semibold">Today</span>
        <div className="rounded-panel border border-hairline bg-surface p-4">
          <span className="block font-semibold">Food safety</span>
          <span className="block text-small text-secondary">Harbour Street, 7 of 12 answered</span>
          <span className="flex min-h-12 items-center gap-1 font-semibold text-link">
            Continue
            <Icon name="forward" small />
          </span>
        </div>
        <span className="flex min-h-12 items-center justify-center rounded-control bg-brand inset-ring inset-ring-edge font-semibold text-on-brand">Start audit</span>
      </div>
    </>
  );
}

const facts = [
  ['Site', 'Harbour Street'],
  ['Audited by', 'Ann Example'],
] as const;

function ReportSample({ name, logo }: { name: string; logo: Logo }) {
  return (
    <div className="flex flex-col gap-4 bg-surface p-4">
      <div className="flex flex-wrap items-center gap-3">
        <LogoMark name={name} logo={logo} large />
        <span className="min-w-0 font-semibold break-words">{name}</span>
      </div>
      <span className="text-title font-semibold">Food safety</span>
      <dl className="border-t border-hairline">
        {facts.map(([fact, value]) => (
          <div key={fact} className="flex justify-between gap-3 border-b border-hairline py-2">
            <dt className="text-secondary">{fact}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      <div>
        <span className="block text-score font-semibold">87%</span>
        <StatusText status="pass">No critical failures</StatusText>
      </div>
    </div>
  );
}
