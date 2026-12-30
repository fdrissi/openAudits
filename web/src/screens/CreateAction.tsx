import { useState } from 'react';
import { Navigate, useNavigate, useParams } from 'react-router';
import type { AuditAction, PriorityOption } from '../api/types';
import { firstPriorities, prioritiesFor, usualFixer } from '../companies';
import { dayAfter, dayAt, daysAway, useNow } from '../dates';
import { useOpenAudit, useWork } from '../openAudit';
import { Button } from '../parts/Button';
import { Choice } from '../parts/Choice';
import { AddFiles } from '../parts/Files';
import { FixerField, Group, fixerIds, fixerName, fixerProblem, type Fixer } from '../parts/FixerField';
import { Notice } from '../parts/Notice';
import { StoredPhoto } from '../parts/Photo';
import { PriorityMark } from '../parts/PriorityMark';
import { Screen } from '../parts/Screen';
import { TextArea } from '../parts/TextArea';
import { TextField } from '../parts/TextField';
import { SignedOut } from '../parts/Unsent';
import { useSession } from '../session';
import { saveAction } from '../store/audits';
import type { LocalAudit, LocalFile } from '../store/db';
import { maxText, validDate } from '../validation';
import { numbered, type Numbered } from '../wording';

export function CreateAction() {
  const audit = useOpenAudit();
  const { questionId } = useParams();
  const work = useWork(audit);
  const entry = numbered(audit.content).find(({ question }) => question.id === questionId);
  // One that was given already is changed under Actions.
  if (!entry || work?.actions.get(entry.question.id)?.given) return <Navigate to={`/audits/${audit.id}`} replace />;
  return work && <Form audit={audit} entry={entry} before={work.actions.get(entry.question.id)} files={work.files.get(entry.question.id) ?? []} />;
}

type Props = { audit: LocalAudit; entry: Numbered; before: AuditAction | undefined; files: LocalFile[] };

function Form({ audit, entry: { number, question }, before, files }: Props) {
  const session = useSession();
  const { people } = session;
  const [usual] = useState(() => (before ? { userId: before.fixerUserId, email: before.fixerEmail } : usualFixer(session, question, audit.site)));
  const navigate = useNavigate();
  const today = dayAt(useNow(), audit.site.timeZone);
  const [text, setText] = useState(before?.text ?? question.action.defaultText);
  const [fixer, setFixer] = useState<Fixer>({ outside: Boolean(usual.email), ...usual });
  const priorities = prioritiesFor(session, audit.checklistId, audit.site);
  const [priority, setPriority] = useState(() => (before ? priorityOf(before, session.priorities) : (priorities.find(({ isDefault }) => isDefault) ?? null)));
  const dueFrom = (chosen: PriorityOption | null) => chosen && dayAfter(audit.date > today ? audit.date : today, chosen.dueInDays);
  const [due, setDue] = useState(before?.dueDate ?? dueFrom(priority) ?? '');
  const [problem, setProblem] = useState('');
  const photos = files.filter(({ kind }) => kind === 'photo');
  const past = validDate(due) && due < today;

  function missing(): string {
    if (!text.trim()) return 'Say what needs doing';
    if (fixerProblem(fixer, people)) return fixerProblem(fixer, people);
    if (!priority) return 'Choose a priority';
    return validDate(due) && !past ? '' : 'Choose a due date';
  }

  function choose(chosen: PriorityOption) {
    setPriority(chosen);
    // A date that the person chose stays.
    if (!due || due === dueFrom(priority)) setDue(dueFrom(chosen)!);
  }

  async function save() {
    if (missing()) return;
    const { id: priorityId, standard, name: priorityName } = priority!;
    const saved = await saveAction(
      {
        auditId: audit.id,
        questionId: question.id,
        text: text.trim(),
        ...fixerIds(fixer),
        ...(standard && { priority: standard }),
        ...(priorityId && { priorityId }),
        dueDate: due,
      },
      { fixerName: fixerName(fixer, session), priorityName },
    );
    if (saved) await navigate(`/audits/${audit.id}?question=${question.id}`, { replace: true });
  }

  const name = before ? 'Change action' : 'Create action';
  return (
    <Screen
      title={name}
      detail={`${audit.site.name}, question ${number}`}
      back={{ to: `/audits/${audit.id}?question=${question.id}`, label: 'Back to the audit' }}
      className="bg-surface"
      footer={
        <Button disabled={missing() !== ''} onClick={save}>
          {missing() || (before ? 'Save changes' : name)}
        </Button>
      }
    >
      <SignedOut />
      <div className="flex flex-col gap-6 p-4">
        <TextArea label="What needs doing" required maxLength={maxText} value={text} onChange={setText} />
        <FixerField value={fixer} onChange={setFixer} />
        <Group label="Priority">
          <div className="flex flex-wrap gap-2 *:grow">
            {(priority && !priorities.some((p) => same(p, priority)) ? [priority, ...priorities] : priorities).map((p) => (
              <Choice key={p.id || p.standard} chosen={priority !== null && same(p, priority)} onChoose={() => choose(p)}>
                <PriorityMark colour={p.colour} />
                <span className="min-w-0 wrap-anywhere">{p.name}</span>
              </Choice>
            ))}
          </div>
        </Group>
        <div>
          <TextField
            label="Due date"
            type="date"
            required
            min={today}
            value={due}
            error={past ? 'This day is over. Choose today or later.' : undefined}
            onChange={setDue}
          />
          <p aria-live="polite" className="mt-1 text-small text-secondary">
            {validDate(due) && daysAway(due, today)}
          </p>
        </div>
        <section aria-labelledby="evidence" className="flex flex-col items-start gap-3">
          <h2 id="evidence" className="font-medium">
            Evidence
          </h2>
          {photos.length > 0 && (
            <div className="flex flex-wrap items-center gap-2">
              {photos.map((file, i) => (
                <StoredPhoto key={file.id} file={file} copy="thumb" crop label={`Photo ${i + 1} of question ${number}`} className="size-18 rounded-mark" />
              ))}
              <p className="text-small text-secondary">{`${photos.length} ${photos.length === 1 ? 'photo' : 'photos'} from the audit`}</p>
            </div>
          )}
          <AddFiles auditId={audit.id} question={question} kind="photo" onProblem={setProblem} />
          <Notice look="problem">{problem}</Notice>
        </section>
      </div>
    </Screen>
  );
}

const same = (a: PriorityOption, b: PriorityOption) => a.id === b.id && a.standard === b.standard;

// The priority that an action has. It may be archived, or be from the version of the app that only knew the first three.
function priorityOf({ priorityId = '', priority, priorityName }: AuditAction, all: PriorityOption[]): PriorityOption {
  const known = priorityId ? all.find(({ id }) => id === priorityId) : all.find(({ standard }) => standard === priority);
  const first = firstPriorities.find(({ standard }) => standard === priority);
  return known ?? { checklistId: '', departmentId: '', dueInDays: 0, colour: 'grey', isDefault: false, ...first, id: priorityId, name: priorityName ?? first?.name ?? '' };
}
