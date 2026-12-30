import type { Checklist, Delivery } from '../api/types';
import { dayAt } from '../dates';
import { usualRecipients } from '../recipients';
import { isChoice } from '../scoring';
import { emailsIn, fill, messageProblem, recipientProblem, subjectProblem } from '../send';
import { useSession } from '../session';
import { numbered, scoreText } from '../wording';
import { CheckRow } from './CheckRow';
import { Icon } from './Icon';
import { Panel } from './Panel';
import { TextArea } from './TextArea';
import { TextField } from './TextField';

// What is in the form: the emails as they are typed.
export type DeliveryDraft = Omit<Delivery, 'to' | 'cc' | 'bcc'> & Record<Field, string>;
type Field = (typeof fields)[number];
export type DeliveryProblems = Partial<Record<Field | 'subject' | 'message', string>>;

const fields = ['to', 'cc', 'bcc'] as const;
const labels: Record<Field, string> = { to: 'Also to', cc: 'Cc', bcc: 'Bcc' };

export const draftOf = ({ to, cc, bcc, ...rest }: Delivery): DeliveryDraft => ({ ...rest, to: to.join(', '), cc: cc.join(', '), bcc: bcc.join(', ') });
export const deliveryIn = ({ to, cc, bcc, ...rest }: DeliveryDraft): Delivery => ({ ...rest, to: emailsIn(to), cc: emailsIn(cc), bcc: emailsIn(bcc) });

// The server has the same rules. It is asked only when these are met.
export function deliveryProblems(delivery: Delivery): DeliveryProblems {
  const problems: DeliveryProblems = {};
  const before: { email: string }[] = [];
  for (const field of fields) {
    before.push(...delivery[field].map((email) => ({ email })));
    const problem = recipientProblem(before);
    if (problem) {
      problems[field] = problem;
      break;
    }
  }
  const subject = subjectProblem(delivery.subject);
  if (subject) problems.subject = subject;
  const message = messageProblem(delivery.message);
  if (message) problems.message = message;
  return problems;
}

type Props = { draft: DeliveryDraft; problems: DeliveryProblems; change: (part: Partial<DeliveryDraft>) => void };

// How the reports of a checklist are sent by email.
export function DeliveryForm({ draft, problems, change }: Props) {
  return (
    <>
      <Panel aria-labelledby="who" className="overflow-hidden">
        <h2 id="who" className="border-b border-hairline p-4 text-section font-semibold">
          Who gets it
        </h2>
        <CheckRow
          name="The site's own recipients"
          detail="Who usually gets the reports of the site"
          checked={draft.siteRecipients}
          onChange={(siteRecipients) => change({ siteRecipients })}
        />
        <div className="flex flex-col gap-4 p-4">
          {fields.map((field) => (
            <TextField
              key={field}
              label={labels[field]}
              autoCapitalize="none"
              autoComplete="off"
              spellCheck={false}
              placeholder="Emails, with commas between"
              value={draft[field]}
              error={problems[field]}
              onChange={(value) => change({ [field]: value })}
            />
          ))}
        </div>
      </Panel>
      <Panel aria-labelledby="email" className="overflow-hidden *:last:border-b-0">
        <h2 id="email" className="px-4 pt-4 text-section font-semibold">
          The email
        </h2>
        <div className="flex flex-col gap-4 border-b border-hairline p-4 pt-2">
          <p className="text-small text-secondary">Fields marked * are required.</p>
          <TextField label="Subject" required value={draft.subject} error={problems.subject} onChange={(subject) => change({ subject })} />
          <TextArea label="Message" rows={5} value={draft.message} error={problems.message} onChange={(message) => change({ message })} />
          <p className="text-small text-secondary">[checklist], [site], [date], [score] and [person] are filled in for each report.</p>
        </div>
        <CheckRow name="Attach the PDF" checked={draft.attachPdf} onChange={(attachPdf) => change({ attachPdf })} />
        <CheckRow
          name="Include report highlights"
          detail="The score and what failed, in the email itself"
          checked={draft.highlights}
          onChange={(highlights) => change({ highlights })}
        />
        <CheckRow
          name="One combined email"
          detail="Everyone sees who else got it, except those in Bcc. Off sends one each."
          checked={draft.combined}
          onChange={(combined) => change({ combined })}
        />
      </Panel>
    </>
  );
}

// Made up, so that there is something to look at.
const example = { score: 87, passed: 13, failed: 2 };

// failures is off when the reports leave out what failed, and then the email does too.
export function EmailPreview({ checklist, delivery, failures }: { checklist: Checklist; delivery: Delivery; failures: boolean }) {
  const { sites, siteRecipients, me } = useSession();
  const site = sites[0];
  const date = dayAt(new Date(), me.timeZone);
  const filled = (text: string) => fill(text, { checklist: checklist.name, site: site?.name ?? 'Site', date, score: example.score, person: `${me.firstName} ${me.lastName}`.trim() });
  const people = usualRecipients(delivery, siteRecipients ?? [], site?.id ?? '');
  const of = (kind: string) =>
    people
      .filter((r) => r.kind === kind)
      .map(({ email }) => email)
      .join(', ');
  const failed = numbered(checklist.content)
    .filter(({ question }) => isChoice(question))
    .slice(0, example.failed);
  return (
    <section aria-labelledby="preview" className="flex flex-col gap-3">
      <div>
        <h2 id="preview" className="text-section font-semibold">
          Preview of the email
        </h2>
        <p className="text-small text-secondary">With an example of an audit{site && ` at ${site.name}`}.</p>
      </div>
      <Panel className="flex flex-col gap-4 p-4 break-words">
        <div className="flex flex-col text-small text-secondary">
          <span>{delivery.combined ? 'One email to everyone' : 'A separate email to each person'}</span>
          <span>{of('to') ? `To ${of('to')}` : 'Nobody in To'}</span>
          {of('cc') && <span>{`Cc ${of('cc')}`}</span>}
          {of('bcc') && <span>{`Bcc ${of('bcc')}`}</span>}
        </div>
        <p className="border-b border-hairline pb-3 font-semibold">{filled(delivery.subject)}</p>
        {delivery.message.trim() && <p className="whitespace-pre-wrap">{filled(delivery.message)}</p>}
        {delivery.highlights && (
          <div className="flex flex-col rounded-panel bg-ground p-4">
            <span className="font-semibold">{`${scoreText(example)}. No critical failures`}</span>
            <span>{`${example.passed} passed, ${example.failed} failed`}</span>
            {failures && failed.map(({ number, question }) => (
              <span key={question.id}>{`${number}. ${question.text}`}</span>
            ))}
          </div>
        )}
        {delivery.attachPdf ? (
          <p className="flex min-w-0 items-center gap-2 self-start rounded-control border border-hairline px-3 py-2 text-small">
            <Icon name="report" className="text-secondary" />
            <span className="min-w-0">{`${checklist.name}, ${site?.name ?? 'Site'}, ${date}.pdf`}</span>
          </p>
        ) : (
          <p className="text-small text-secondary">With a link to the report, for people who can sign in.</p>
        )}
      </Panel>
    </section>
  );
}
