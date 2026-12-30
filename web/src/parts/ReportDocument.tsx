import type { ComponentType, CSSProperties, ReactNode } from 'react';
import type { AuditAction, AuditAnswer, AuditFile, AuditReport, PhotoSize, Signature } from '../api/types';
import { changesText } from '../changes';
import { dayInWords, dayText, timeAt } from '../dates';
import { copiesOf, usualDesign } from '../design';
import { answersOf, isChoice, judge } from '../scoring';
import { brandStyle } from '../theme';
import { readStrokes, validStrokes } from '../validation';
import { actionText, answerText, askedOf, askedText, notFilledIn, type Numbered } from '../wording';
import { kindIcon, type Kind } from './AnswerInput';
import { Icon, type IconName } from './Icon';
import { Notice } from './Notice';
import { Critical, Result, Rows, SectionTable } from './Result';
import { SignaturePicture } from './SignaturePad';

// found is a question that is under what failed, and copies says which photos of it there are, there and beside its answer.
type Entry = Numbered & {
  answer: AuditAnswer | undefined;
  action: AuditAction | undefined;
  files: AuditFile[];
  how: ReturnType<typeof judge>['how'];
  found: boolean;
  copies: ReturnType<typeof copiesOf>;
  tags: string[];
};

const kindColour: Record<Kind, string> = { passed: 'text-pass', failed: 'text-fail', notApplicable: 'text-na' };

// Shows one photo. The screen and the paper get them from different places.
export type Picture = ComponentType<{ file: AuditFile; copy: 'report' | 'thumb'; label: string; crop?: boolean; className?: string }>;

// Shows a logo by its id, or the first letter of the name when the id is empty or the logo is not there. alt is for one that
// has no name beside it.
export type Logo = ComponentType<{ id: string; name: string; alt?: string }>;

// What there is to say about an action since the audit was signed.
type Since = (action: AuditAction) => ReactNode;

type Props = { report: AuditReport; Logo: Logo; Picture: Picture; downloads?: string; since?: Since; missing?: string[] };

// The whole report, for the screen and for the PDF, in the colour of its company and with the design it was finished with.
// Only the screen has since, and downloads: the address below which each attached file is.
// Only the PDF has missing: the photos that could not be read when it was made.
export function ReportDocument({ report, Logo, Picture, downloads = '', since, missing = [] }: Props) {
  const { company, checklistName, content, site, auditor, inCharge, date, summary, signature, outcome, approval } = report;
  const design = report.design ?? usualDesign;
  const answers = new Map(report.answers.map((answer) => [answer.questionId, answer]));
  const actions = new Map(report.actions.map((action) => [action.questionId, action]));
  const asked = askedOf(content, answersOf(report.answers));
  const entries = asked.map((entry) => {
    const answer = answers.get(entry.question.id);
    const files = report.files.filter(({ questionId }) => questionId === entry.question.id);
    const { how } = judge(entry.question, answer?.value);
    const found = design.failures && how === 'failed';
    return { ...entry, answer, files, action: design.actions ? actions.get(entry.question.id) : undefined, how, found, copies: copiesOf(design, how === 'failed'), tags: design.tags ? entry.question.tags : [] };
  });
  const failed = entries.filter(({ found }) => found);
  // The actions of questions that are not in this report themselves.
  const others = design.answers ? [] : entries.filter(({ action, found }) => action && !found);
  const sections = design.answers ? content.sections.map(({ id, name }) => ({ id, name, own: entries.filter(({ section }) => section.id === id) })).filter(({ own }) => own.length > 0) : [];
  const signed = design.signature ? [{ title: 'Signature', signature }, { title: 'Approved by', signature: approval?.signed }].filter((one): one is { title: string; signature: Signature } => !!one.signature) : [];
  const when = (moment: string) => `${dayInWords(new Date(moment), site.timeZone, true)}, ${timeAt(new Date(moment), site.timeZone)}`;
  // The signatures and the last text are in one piece with the end of the block before them, so that they are never alone on a
  // page. Asking for no break before them is not enough: after the first page Chrome does not look inside the blocks above for
  // a better place.
  const last = sections.at(-1)?.id ?? others.at(-1)?.question.id ?? failed.at(-1)?.question.id ?? (design.sections ? 'sections' : summary.trim() ? 'summary' : 'result');
  const endOf = (block: string, className = '') =>
    block === last &&
    (signed.length > 0 || design.confidentiality) && (
      <div className={className}>
        {signed.map(({ title, signature }) => (
          <Signed key={title} title={title} signature={signature} when={when} />
        ))}
        {design.confidentiality && (
          <div className="pt-6">
            <p className="border-t border-hairline pt-3 text-small whitespace-pre-line text-secondary">{design.confidentiality}</p>
          </div>
        )}
      </div>
    );
  return (
    <article style={brandStyle(company.brandColour)} className="mx-auto max-w-[760px] space-y-6 px-4 pt-6 pb-8 break-words print:max-w-none print:p-0">
      <header className="space-y-4">
        <div className="flex items-center gap-3">
          {design.logoId ? (
            <Logo id={design.logoId} name={company.name} alt="Logo on the left" />
          ) : (
            <>
              <Logo id={company.logoId ?? ''} name={company.name} />
              <p className="min-w-0 font-semibold">{company.name}</p>
            </>
          )}
          {design.rightLogoId && (
            <div className="ml-auto shrink-0">
              <Logo id={design.rightLogoId} name="" alt="Logo on the right" />
            </div>
          )}
        </div>
        <h1 className="text-title font-semibold">{design.title || checklistName}</h1>
        <dl className="border-t border-hairline">
          <Fact name="Site">
            {site.name}
            {site.address && <span className="block text-secondary">{[site.address, site.postcode].filter(Boolean).join(', ')}</span>}
          </Fact>
          <Fact name="Date">{dayText(date, true)}</Fact>
          <Fact name="Audited by">
            {auditor.name}
            {auditor.jobTitle && <span className="block text-secondary">{auditor.jobTitle}</span>}
          </Fact>
          {inCharge && (
            <Fact name="In charge">
              {inCharge.name}
              {inCharge.jobTitle && <span className="block text-secondary">{inCharge.jobTitle}</span>}
            </Fact>
          )}
          {report.fields?.map(({ id, label, value }) => (
            <Fact key={id} name={label} above={isLong(label)}>
              {value || <span className="text-secondary">{notFilledIn}</span>}
            </Fact>
          ))}
          <Fact name="Status">
            <Status report={report} when={when} />
            {changesText(report.changes, when).map((line, i) => (
              <p key={i} className="pt-1 text-small text-secondary">
                {line}
              </p>
            ))}
          </Fact>
        </dl>
        {design.description && <p className="whitespace-pre-line">{design.description}</p>}
        {design.usage && <p className="text-small whitespace-pre-line text-secondary">{design.usage}</p>}
        {missing.length > 0 && (
          <Notice look="problem">{`${missing.length === 1 ? 'One photo' : `${missing.length} photos`} could not be read from the photo storage when this PDF was made: ${missing.join(', ')}.`}</Notice>
        )}
      </header>
      <div className="break-inside-avoid">
        <Result content={content} outcome={outcome} asked={asked.length} names={design.failures || design.answers} />
        {endOf('result')}
      </div>
      {summary.trim() && (
        <section className={endOf('summary') ? 'break-inside-avoid' : ''}>
          <h2 className="break-after-avoid pb-2 text-section font-semibold">Summary</h2>
          <p className="whitespace-pre-line">{summary.trim()}</p>
          {endOf('summary')}
        </section>
      )}
      {design.sections && (
        <div className="border-t border-hairline">
          <SectionTable content={content} outcome={outcome} end={endOf('sections')} />
        </div>
      )}
      {failed.length > 0 && (
        <section>
          <h2 className="break-after-avoid pb-2 text-section font-semibold">What failed</h2>
          <ol>
            {failed.map((entry) => (
              <Finding key={entry.question.id} entry={entry} critical={outcome.critical.includes(entry.question.id)} size={design.photoSize} since={since} Picture={Picture} end={endOf(entry.question.id, '-ml-10')} />
            ))}
          </ol>
        </section>
      )}
      {others.length > 0 && (
        <section>
          <h2 className="break-after-avoid pb-2 text-section font-semibold">{failed.length > 0 ? 'Other actions' : 'Actions'}</h2>
          <ol>
            {others.map(({ number, question, action, tags }) => (
              <li key={question.id} className="flex break-inside-avoid gap-2 border-t border-hairline py-4">
                <span className="min-w-8 shrink-0">{`${number}.`}</span>
                <div className="min-w-0 flex-1 space-y-1">
                  <p className="font-semibold">
                    {question.text}
                    <Tags codes={tags} />
                  </p>
                  <ActionLine action={action!} since={since} />
                  {endOf(question.id, '-ml-10')}
                </div>
              </li>
            ))}
          </ol>
        </section>
      )}
      {/* Chrome looks for a better place to break a page only next to the tables, not in what goes around them. */}
      {design.answers && (
        <section className="print:contents">
          <h2 className="break-after-avoid text-section font-semibold">All answers</h2>
          {sections.map(({ id, name, own }) => (
            <SectionAnswers key={id} name={name} entries={own} size={design.photoSize} since={since} Picture={Picture} downloads={downloads} end={endOf(id)} />
          ))}
        </section>
      )}
    </article>
  );
}

type When = (moment: string) => string;

function Status({ report: { status, finishedAt, approval }, when }: { report: AuditReport; when: When }) {
  const finished = finishedAt && `Finished ${when(finishedAt)}`;
  if (status === 'waiting' && !approval?.decision) return <State icon="clock" colour="text-warning" text={askedText(approval?.askedName)} more={finished} />;
  if (status !== 'finished' && approval?.decision === 'sent_back') {
    return <State icon="fail" colour="text-fail" text={`Sent back by ${approval.byName}${approval.at ? `, ${when(approval.at)}` : ''}`} more={[approval.comment, finished].filter(Boolean).join('\n')} />;
  }
  if (!finished) return <State icon="clock" colour="text-warning" text="In progress, not finished yet" />;
  return <State icon="pass" colour="text-pass" text={finished} more={approval?.decision === 'approved' && `Approved by ${approval.byName}, ${when(approval.at!)}`} />;
}

function State({ icon, colour, text, more }: { icon: IconName; colour: string; text: string; more?: string | false | null }) {
  return (
    <div className="flex gap-2">
      <Icon name={icon} small className={`mt-1 ${colour}`} />
      <div className="min-w-0">
        {text}
        {more && <span className="block whitespace-pre-line">{more}</span>}
      </div>
    </div>
  );
}

// In one piece also where the end of the report is too tall for a page: a page never ends within a line, and this is one.
function Signed({ title, signature: { name, strokes, signedAt }, when }: { title: string; signature: Signature; when: When }) {
  return (
    <section>
      <div className="inline-block w-full space-y-2 pt-6 align-top">
        <h2 className="text-section font-semibold">{title}</h2>
        {strokes.length > 0 && <SignaturePicture label={`Signature of ${name}`} strokes={strokes} />}
        <p>
          {strokes.length > 0 ? name : `Signed by typing the name ${name}`}
          <span className="block text-small text-secondary">{when(signedAt)}</span>
        </p>
      </div>
    </section>
  );
}

// A longer label of an extra field stands above its value, not in the narrow column. So does one with a word that would
// break there: a line has room for a word of 9 letters, or of 7 capitals.
const isLong = (label: string) => label.length > 30 || /\S{10}|[^\s\p{Ll}]{8}/u.test(label);

function Fact({ name, above = false, children }: { name: string; above?: boolean; children: ReactNode }) {
  return (
    <div className={`border-b border-hairline py-2 ${above ? '' : 'grid grid-cols-[6.5rem_minmax(0,1fr)] print:grid-cols-[104px_minmax(0,1fr)]'}`}>
      <dt className="pr-3 wrap-anywhere text-secondary">{name}</dt>
      <dd>{children}</dd>
    </div>
  );
}

type SinceAndPicture = { size: PhotoSize; since: Since | undefined; Picture: Picture };

const photosOf = (files: AuditFile[]) => files.filter(({ kind }) => kind === 'photo');

// How the photos of a finding stand: how many side by side, how tall each one is at most on paper, and how many still keep
// the finding in one piece.
const findingPhotos = {
  small: { across: 4, grid: 'grid-cols-4 gap-2', below: 'pt-1', photo: 'max-h-45 print:max-h-38', together: 8 },
  medium: { across: 2, grid: 'grid-cols-2 gap-3', below: 'pt-2', photo: 'max-h-90 print:max-h-75', together: 2 },
  large: { across: 1, grid: 'grid-cols-1 gap-3', below: 'pt-2', photo: 'max-h-150 print:max-h-[115mm]', together: 1 },
};

// On paper one on its own is at most as tall as this, and so narrower: at the usual size three findings fit on a page.
const alone = { small: '', medium: 'print:max-w-[calc(50mm*var(--shape))]', large: 'print:max-w-[calc(115mm*var(--shape))]' };

const shapeOf = ({ width, height }: AuditFile) => ({ '--shape': width > 0 ? width / height : 4 / 3 }) as CSSProperties;

function Finding({ entry: { number, question, answer, action, files, copies, tags }, critical, size, since, Picture, end }: { entry: Entry; critical: boolean; end: ReactNode } & SinceAndPicture) {
  const photos = copies.finding ? photosOf(files) : [];
  const { across, grid, below, photo, together } = findingPhotos[size];
  const rows = Math.ceil(photos.length / across);
  return (
    <li className={`flex gap-2 border-t border-hairline py-4 ${photos.length > together ? '' : 'break-inside-avoid'}`}>
      <span className="min-w-8 shrink-0">{`${number}.`}</span>
      <div className="min-w-0 flex-1 space-y-1">
        <p className="font-semibold">
          {question.text}
          <Tags codes={tags} />
        </p>
        {critical && (
          <p>
            <Critical />
          </p>
        )}
        {question.type !== 'buttons' && <p>{answerText(question, answer?.value ?? null)}</p>}
        {answer?.comment.trim() && <p className="whitespace-pre-line">{answer.comment.trim()}</p>}
        {action && <ActionLine action={action} since={since} />}
        {Array.from({ length: rows }, (_, row) => (
          <div key={row} className="break-inside-avoid">
            <ul className={`grid ${row === 0 ? 'pt-2' : below} ${grid}`}>
              {photos.slice(row * across, (row + 1) * across).map((file, i) => (
                <li key={file.id} className={photos.length === 1 || size === 'large' ? alone[size] : ''} style={shapeOf(file)}>
                  <Picture file={file} copy={copies.finding!} label={`Photo ${row * across + i + 1} of question ${number}`} className={`w-full rounded-mark ${photo}`} />
                  {size !== 'small' && <p className="pt-1 text-small text-secondary">{photos.length > 1 ? `Question ${number}, photo ${row * across + i + 1} of ${photos.length}` : `Question ${number}`}</p>}
                </li>
              ))}
            </ul>
            {row === rows - 1 && end}
          </div>
        ))}
        {rows === 0 && end}
      </div>
    </li>
  );
}

// The report tags of a question.
const Tags = ({ codes }: { codes: string[] }) => codes.length > 0 && <span className="text-small font-normal text-secondary">{` ${codes.join(', ')}`}</span>;

function ActionLine({ action, since }: { action: AuditAction; since: Since | undefined }) {
  return (
    <div>
      <p className="whitespace-pre-line">{`Action: ${action.text}`}</p>
      <p className="text-small text-secondary">{actionText(action)}</p>
      {since?.(action)}
    </div>
  );
}

type SectionProps = SinceAndPicture & { name: string; entries: Entry[]; downloads: string; end: ReactNode };

function SectionAnswers({ name, entries, size, since, Picture, downloads, end }: SectionProps) {
  const largeOf = ({ copies, files }: Entry) => (copies.answer === 'report' ? photosOf(files) : []);
  const last = entries.at(-1)!;
  return (
    <table aria-label={`Answers, ${name}`} className="mt-4 w-full table-fixed text-left">
      <colgroup>
        <col className="w-10" />
        <col />
        <col className="w-2/5" />
      </colgroup>
      <thead>
        <tr className="border-b border-control align-baseline">
          <th scope="col" colSpan={2} className="py-2 pr-4 font-semibold">
            {name}
          </th>
          <th scope="col" className="py-2 text-small font-normal text-secondary">
            Answer
          </th>
        </tr>
      </thead>
      <Rows columns={3} end={end} keep={largeOf(last).length === 1 ? 2 : 1}>
        {entries.flatMap((entry) => {
          const { number, question, answer, action, files, how, found, copies, tags } = entry;
          const large = largeOf(entry);
          return [
            <tr key={question.id} className={`break-inside-avoid align-baseline ${large.length > 0 ? '' : 'border-b border-hairline'}`}>
              <td className="py-2 text-secondary print:py-1.5">{number}</td>
              <th scope="row" className="py-2 pr-4 font-normal print:py-1.5">
                {question.text}
                <Tags codes={tags} />
                {answer?.comment.trim() && <span className="block text-small whitespace-pre-line text-secondary">{answer.comment.trim()}</span>}
                {action && !found && <ActionLine action={action} since={since} />}
                {copies.answer === 'thumb' && photosOf(files).length > 0 && (
                  <span className="flex flex-wrap gap-2 pt-2">
                    {photosOf(files).map((file, i) => (
                      <Picture key={file.id} file={file} copy="thumb" crop label={`Small photo ${i + 1} of question ${number}`} className={`rounded-mark ${size === 'small' ? 'size-14' : 'size-18'}`} />
                    ))}
                  </span>
                )}
                {files
                  .filter(({ kind }) => kind === 'attachment')
                  .map((file) => (
                    <span key={file.id} className="block text-small text-secondary">
                      {'Attached: '}
                      {downloads ? (
                        <a href={`${downloads}/${file.id}/full`} download={file.name} className="font-semibold text-link underline">
                          {file.name}
                        </a>
                      ) : (
                        file.name
                      )}
                    </span>
                  ))}
              </th>
              <td className="py-2 print:py-1.5">
                <AnswerCell question={question} value={answer?.value ?? null} how={how} />
              </td>
            </tr>,
            // Each in a row of its own, because a page breaks between rows. The question keeps the first, or both of two
            // where nothing goes along with the last one.
            ...large.map((file, i) => (
              <tr key={file.id} className={`break-inside-avoid ${i === 0 || (large.length === 2 && !(end && entry === last)) ? 'break-before-avoid' : ''} ${i === large.length - 1 ? 'border-b border-hairline' : ''}`}>
                <td />
                <td className="pr-4 pb-2">
                  <div className="print:max-w-[calc(75mm*var(--shape))]" style={shapeOf(file)}>
                    <Picture file={file} copy="report" label={`Photo ${i + 1} of question ${number}`} className="max-h-120 w-full rounded-mark print:max-h-[75mm]" />
                  </div>
                </td>
                <td />
              </tr>
            )),
          ];
        })}
      </Rows>
    </table>
  );
}

function AnswerCell({ question, value, how }: { question: Entry['question']; value: AuditAnswer['value']; how: Entry['how'] }) {
  if (how === 'unanswered') return <span className="text-secondary">Not answered</span>;
  if (question.type === 'signature') {
    const strokes = readStrokes(String(value));
    return validStrokes(strokes) ? <SignaturePicture label="Signature" strokes={strokes} /> : 'Not answered';
  }
  const text = answerText(question, value);
  if (!isChoice(question) && how !== 'failed') return <span className="whitespace-pre-line">{text}</span>;
  const kind = how as Kind;
  return (
    <span className={`${kindColour[kind]} ${kind === 'failed' ? 'font-semibold' : ''}`}>
      <Icon name={kindIcon[kind]} small className="mr-2 inline align-[-2px]" />
      {text}
    </span>
  );
}
