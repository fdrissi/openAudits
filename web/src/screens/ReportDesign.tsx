import { useState } from 'react';
import { ApiError, request } from '../api/client';
import type { ChecklistDesign, Delivery, PhotoSize, ReportDesign as Look } from '../api/types';
import { designOf, designProblems, usualDesign } from '../design';
import { Button } from '../parts/Button';
import { CheckRow } from '../parts/CheckRow';
import { Choice } from '../parts/Choice';
import { DeliveryForm, deliveryIn, deliveryProblems, draftOf, EmailPreview, type DeliveryDraft } from '../parts/DeliveryForm';
import { EmptyState } from '../parts/EmptyState';
import { FailedEmails } from '../parts/FailedEmails';
import { useAddress } from '../parts/Filters';
import { LogoField, sendLogo } from '../parts/LogoField';
import { Notice } from '../parts/Notice';
import { Panel } from '../parts/Panel';
import { ReportPreview } from '../parts/ReportPreview';
import { TextArea } from '../parts/TextArea';
import { TextField } from '../parts/TextField';
import { NeedsAccess, WebFrame } from '../parts/WebFrame';
import { deliveryOf } from '../recipients';
import { refresh, useSession } from '../session';

type Draft = { look: Look; delivery: DeliveryDraft };
type Problems = Partial<Record<string, string>>;

const isSame = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

// How the reports of each checklist look, and how they are sent by email.
export function ReportDesign() {
  return (
    <NeedsAccess title="Report design" needs={['set_up']}>
      <Design />
    </NeedsAccess>
  );
}

function Design() {
  const { company, deliveries, designs, checklists: all } = useSession();
  const checklists = all.filter(({ elsewhere }) => !elsewhere);
  const [chosen, setChosen] = useState(checklists[0]?.id ?? '');
  // Other pages lead to the part about emails.
  const { at, choose } = useAddress();
  const part = at('part') === 'email' ? 'email' : 'report';
  // What was typed and not saved, by checklist, so that looking at another one loses nothing.
  const [drafts, setDrafts] = useState<Record<string, Draft>>({});
  // The logos that were chosen here, by their id.
  const [logos, setLogos] = useState<Record<string, ArrayBuffer>>({});
  const [problems, setProblems] = useState<Problems>({});
  const [note, setNote] = useState({ text: '', problem: false });
  const [busy, setBusy] = useState(false);

  const checklist = checklists.find(({ id }) => id === chosen);
  if (!checklist) {
    return (
      <WebFrame title="Report design">
        <EmptyState title="No checklists yet">The reports of a checklist can be set up here once there is one.</EmptyState>
      </WebFrame>
    );
  }
  const saved: Draft = { look: designOf(designs, chosen) ?? usualDesign, delivery: draftOf(deliveryOf(deliveries, chosen)) };
  const draft = drafts[chosen] ?? saved;
  const { look } = draft;
  const delivery = deliveryIn(draft.delivery);
  const changed = !isSame(draft, saved);

  function clear() {
    setProblems({});
    setNote({ text: '', problem: false });
  }

  function change(next: Partial<Draft>) {
    setDrafts({ ...drafts, [chosen]: { ...draft, ...next } });
    clear();
  }

  const design = (next: Partial<Look>) => change({ look: { ...look, ...next } });

  // Shows what is wrong, on the part of the page where it is.
  function tell(found: Problems, inEmail: boolean) {
    setProblems(found);
    choose({ part: inEmail ? 'email' : '' });
  }

  async function save() {
    if (busy) return;
    const wrong = designProblems(look);
    if (Object.keys(wrong).length > 0) return tell(wrong, false);
    const wrongEmail = deliveryProblems(delivery);
    if (Object.keys(wrongEmail).length > 0) return tell(wrongEmail, true);
    setBusy(true);
    // Which of the two the server was asked to keep when it refused.
    let inEmail = false;
    try {
      if (!isSame(look, saved.look)) {
        for (const id of [look.logoId, look.rightLogoId]) await sendLogo({ id, bytes: logos[id] ?? null });
        await request<ChecklistDesign>('PUT', `/api/checklists/${chosen}/design`, look);
      }
      inEmail = true;
      if (!isSame(draft.delivery, saved.delivery)) await request<Delivery>('PUT', `/api/checklists/${chosen}/delivery`, delivery);
      await refresh();
      const { [chosen]: _, ...rest } = drafts;
      setDrafts(rest);
      const text = isSame(look, saved.look)
        ? `Saved for ${checklist!.name}. Reports that are sent from now on use it.`
        : `Design saved for ${checklist!.name}. New reports use it. Old ones keep theirs until you rebuild the PDF.`;
      setNote({ text, problem: false });
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      if (Object.keys(error.detail.fields).length > 0) tell(error.detail.fields, inEmail);
      setNote({ text: error.message, problem: true });
    } finally {
      setBusy(false);
    }
  }

  return (
    <WebFrame
      title="Report design"
      action={
        changed && (
          <Button aria-disabled={busy} onClick={save}>
            {busy ? 'Saving' : 'Save changes'}
          </Button>
        )
      }
    >
      <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-4">
        <div role="group" aria-label="Checklist" className="flex flex-wrap gap-2">
          {checklists.map(({ id, name }) => (
            <Choice
              key={id}
              chosen={id === chosen}
              onChoose={() => {
                setChosen(id);
                clear();
              }}
            >
              {name}
            </Choice>
          ))}
        </div>
        <div role="group" aria-label="What to set up" className="flex gap-2">
          <Choice chosen={part === 'report'} onChoose={() => choose({ part: '' })}>
            The report
          </Choice>
          <Choice chosen={part === 'email'} onChoose={() => choose({ part: 'email' })}>
            Email delivery
          </Choice>
        </div>
      </div>
      <Notice look={note.problem ? 'problem' : 'plain'}>{note.text}</Notice>
      {part === 'email' && <FailedEmails />}
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
        <div className="flex flex-col gap-6">
          {part === 'report' ? (
            <LookForm key={chosen} company={company.name} checklist={checklist.name} look={look} logos={logos} problems={problems} change={design} onLogo={(id, bytes) => setLogos({ ...logos, [id]: bytes })} />
          ) : (
            <DeliveryForm draft={draft.delivery} problems={problems} change={(next) => change({ delivery: { ...draft.delivery, ...next } })} />
          )}
        </div>
        {part === 'report' ? <ReportPreview checklist={checklist} design={look} chosen={logos} /> : <EmailPreview checklist={checklist} delivery={delivery} failures={look.failures} />}
      </div>
    </WebFrame>
  );
}

type FormProps = {
  company: string;
  checklist: string;
  look: Look;
  logos: Record<string, ArrayBuffer>;
  problems: Problems;
  change: (part: Partial<Look>) => void;
  onLogo: (id: string, bytes: ArrayBuffer) => void;
};

const sizes: { value: PhotoSize; name: string }[] = [
  { value: 'small', name: 'Small' },
  { value: 'medium', name: 'Medium' },
  { value: 'large', name: 'Large' },
];

function LookForm({ company, checklist, look, logos, problems, change, onLogo }: FormProps) {
  const logo = (field: 'logoId' | 'rightLogoId') => ({
    logo: { id: look[field], bytes: logos[look[field]] ?? null },
    error: problems[field],
    onChange: ({ id, bytes }: { id: string; bytes: ArrayBuffer | null }) => {
      if (bytes) onLogo(id, bytes);
      change({ [field]: id });
    },
  });
  return (
    <>
      <Panel aria-labelledby="top" className="flex flex-col gap-4 p-4">
        <h2 id="top" className="text-section font-semibold">
          Texts and logos
        </h2>
        <LogoField label="Logo on the left" name={company} hint="Without one, the company mark and name are there." {...logo('logoId')} />
        <LogoField label="Logo on the right" name="" hint="For a client or a partner." {...logo('rightLogoId')} />
        <TextField label="Title" autoComplete="off" placeholder={checklist} value={look.title} error={problems.title} onChange={(title) => change({ title })} />
        <TextArea label="Description" value={look.description} error={problems.description} onChange={(description) => change({ description })} />
        <TextArea label="How to use this report" value={look.usage} error={problems.usage} onChange={(usage) => change({ usage })} />
        <TextArea label="Confidentiality text" value={look.confidentiality} error={problems.confidentiality} onChange={(confidentiality) => change({ confidentiality })} />
      </Panel>
      <Panel aria-labelledby="show" className="overflow-hidden *:last:border-b-0">
        <h2 id="show" className="border-b border-hairline p-4 text-section font-semibold">
          What to show
        </h2>
        <CheckRow name="Score of each section" checked={look.sections} onChange={(sections) => change({ sections })} />
        <CheckRow name="Failures first" detail="Failed questions at the top, with notes and photos" checked={look.failures} onChange={(failures) => change({ failures })} />
        <CheckRow name="Every answer" checked={look.answers} onChange={(answers) => change({ answers })} />
        <CheckRow name="Photos" checked={look.photos} onChange={(photos) => change({ photos })} />
        {look.photos && (
          <div role="group" aria-labelledby="size" className="flex flex-col gap-2 border-b border-hairline px-4 py-3">
            <span id="size" className="font-semibold">
              Size of the photos
            </span>
            <div className="grid grid-cols-3 gap-2 max-[18rem]:grid-cols-1">
              {sizes.map(({ value, name }) => (
                <Choice key={value} chosen={look.photoSize === value} onChoose={() => change({ photoSize: value })}>
                  {name}
                </Choice>
              ))}
            </div>
            {problems.photoSize && <p className="text-small text-fail">{problems.photoSize}</p>}
          </div>
        )}
        <CheckRow name="Actions" detail="Who fixes what, and by when" checked={look.actions} onChange={(actions) => change({ actions })} />
        <CheckRow name="Signature" checked={look.signature} onChange={(signature) => change({ signature })} />
        <CheckRow name="Tags" detail="The codes of the report tags after each question" checked={look.tags} onChange={(tags) => change({ tags })} />
      </Panel>
    </>
  );
}
