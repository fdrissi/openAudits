import { useState } from 'react';
import { Link } from 'react-router';
import type { Need, Question } from '../api/types';
import { fieldProblems, fieldsOf } from '../fields';
import { useOpenAudit, useWork } from '../openAudit';
import { kindOf } from '../parts/AnswerInput';
import { Button } from '../parts/Button';
import { Icon, type IconName } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { Result, SectionTable } from '../parts/Result';
import { Screen } from '../parts/Screen';
import { SentBack } from '../parts/SentBack';
import { signed } from '../parts/SignatureBox';
import { SignedOut, Unsent } from '../parts/Unsent';
import { useSession } from '../session';
import { finishAudit, saveAnswer } from '../store/audits';
import { isUsual } from '../usual';
import { gaps } from '../validation';
import { isChoice } from '../scoring';
import { answeredText, needText, numbered } from '../wording';

function skipAnswer(question: Question): string | undefined {
  return isChoice(question) ? question.answers.find((answer) => kindOf(question, answer) === 'notApplicable')?.id : undefined;
}

// How many usual answers are listed before somebody asks for all of them.
const few = 5;

export function Review() {
  const audit = useOpenAudit();
  const work = useWork(audit);
  // Marked as N/A on this screen, so that it can be taken back here.
  const [skipped, setSkipped] = useState<string[]>([]);
  const { extraFields } = useSession();
  const [everyUsual, setEveryUsual] = useState(false);
  if (!work) return null;
  const { id, content, checklistName, site, summary, signature } = audit;
  const { answers, actions, photos, outcome, shown } = work;
  const needs = new Map<string, Need[]>();
  for (const { questionId, need } of gaps(content, answers, new Set(actions.keys()), photos)) needs.set(questionId, [...(needs.get(questionId) ?? []), need]);
  const listed = numbered(content)
    .map((entry) => ({ ...entry, needs: needs.get(entry.question.id) ?? [], undo: skipped.includes(entry.question.id) }))
    .filter((entry) => entry.needs.length > 0 || entry.undo);
  const away = numbered(content).filter(({ question: { id } }) => !shown.has(id) && actions.has(id) && !actions.get(id)!.given);
  const usual = numbered(content).filter(({ question }) => shown.has(question.id) && isUsual(question, answers.get(question.id)));
  const open = listed.filter((entry) => entry.needs.length > 0).length;
  const isSigned = signed(signature);
  const isFilledIn = Object.keys(fieldProblems(fieldsOf(audit, extraFields))).length === 0;

  function skip(question: Question) {
    void saveAnswer(id, question.id, { value: skipAnswer(question)! });
    setSkipped([...skipped, question.id]);
  }

  function undo(question: Question) {
    void saveAnswer(id, question.id, { value: null });
    setSkipped(skipped.filter((other) => other !== question.id));
  }

  const checks: { icon: IconName; colour: string; text: string }[] = [
    { icon: 'pass', colour: 'text-pass', text: answeredText(shown.size, outcome) },
    ...(isSigned ? [{ icon: 'pass', colour: 'text-pass', text: `Signed by ${signature.name}` } as const] : []),
    summary.trim() ? { icon: 'pass', colour: 'text-pass', text: 'Summary note written' } : { icon: 'comment', colour: 'text-warning', text: 'No summary note' },
  ];
  return (
    <Screen
      title="Review and finish"
      detail={`${checklistName}, ${site.name}`}
      back={{ to: `/audits/${id}/sign-off`, label: 'Back to sign off' }}
      footer={
        <>
          <p className="text-small text-secondary">After this the answers are locked.</p>
          {open > 0 ? (
            <Button disabled>{open === 1 ? '1 question is not done' : `${open} questions are not done`}</Button>
          ) : isSigned && isFilledIn ? (
            <Button onClick={() => finishAudit(id)}>Mark as finished</Button>
          ) : (
            <LinkButton to={`/audits/${id}/sign-off`}>{isSigned ? 'Fill in what is missing' : 'Sign to finish'}</LinkButton>
          )}
        </>
      }
    >
      <SignedOut />
      <Unsent auditId={id} />
      <SentBack audit={audit} />
      <div className="flex flex-col gap-6 pb-4">
        <div className="border-b border-hairline bg-surface px-4 [&_tbody>tr:last-child]:border-b-0">
          <div aria-live="polite" className="border-b border-hairline py-4">
            <Result content={content} outcome={outcome} asked={shown.size} />
          </div>
          <SectionTable content={content} outcome={outcome} />
        </div>
        {listed.length > 0 && (
          <section>
            <h2 className="px-4 pb-2 text-section font-semibold">{open > 0 ? 'Not done yet' : 'To know before you finish'}</h2>
            <ul className="border-y border-hairline bg-surface">
              {listed.map(({ number, section, question, needs, undo: marked }) =>
                marked && needs.length === 0 ? (
                  <li key={question.id} className="flex items-center justify-between gap-2 border-t border-hairline py-2 pr-2 pl-4 first:border-t-0">
                    {`Question ${number} marked as N/A`}
                    <Button look="text" autoFocus aria-label={`Undo N/A on question ${number}`} onClick={() => undo(question)}>
                      Undo
                    </Button>
                  </li>
                ) : (
                  <li key={question.id} className="flex flex-col gap-3 border-t border-hairline p-4 first:border-t-0">
                    <div className="flex gap-2">
                      <span className="min-w-8 shrink-0 text-secondary">{number}</span>
                      <div className="min-w-0 break-words">
                        <p className="font-semibold">{question.text}</p>
                        <p className="text-small text-secondary">{`${section.name}. ${needs.map((need) => needText[need]).join(' ')}`}</p>
                      </div>
                    </div>
                    <div className="grid grid-cols-2 gap-2">
                      {needs.includes('answer') && skipAnswer(question) && (
                        <Button look="secondary" aria-label={`Mark question ${number} as N/A`} onClick={() => skip(question)}>
                          Mark as N/A
                        </Button>
                      )}
                      <LinkButton
                        look="secondary"
                        className="text-link"
                        to={`/audits/${id}?question=${question.id}`}
                        aria-label={needs[0] === 'photo' ? `Add a photo to question ${number}` : `Answer question ${number}`}
                      >
                        {needs[0] === 'photo' ? 'Photo needed' : needs.includes('answer') ? 'Answer it' : 'Go to it'}
                      </LinkButton>
                    </div>
                  </li>
                ),
              )}
            </ul>
          </section>
        )}
        {usual.length > 0 && (
          <section>
            <h2 className="px-4 text-section font-semibold">{usual.length === 1 ? '1 answer is still the usual one' : `${usual.length} answers are still the usual ones`}</h2>
            <p className="px-4 pb-2 text-small text-secondary">The checklist filled {usual.length === 1 ? 'it' : 'them'} in. Check that {usual.length === 1 ? 'it is' : 'they are'} right.</p>
            <ul className="border-y border-hairline bg-surface">
              {(everyUsual ? usual : usual.slice(0, few)).map(({ number, question }) => (
                <li key={question.id} className="border-t border-hairline first:border-t-0">
                  <Link className="flex min-h-12 items-center gap-2 px-4 py-3" to={`/audits/${id}?question=${question.id}`}>
                    <span className="min-w-8 shrink-0 self-start text-secondary">{number}</span>
                    <span className="min-w-0 grow break-words">
                      {question.text}
                      <span className="block text-small text-secondary">{question.answers.find((answer) => answer.id === question.defaultAnswer)!.name}</span>
                    </span>
                    <Icon name="forward" className="text-secondary" />
                  </Link>
                </li>
              ))}
              {!everyUsual && usual.length > few && (
                <li className="border-t border-hairline px-2">
                  <Button look="text" onClick={() => setEveryUsual(true)}>
                    {`Show all ${usual.length}`}
                  </Button>
                </li>
              )}
            </ul>
          </section>
        )}
        {away.length > 0 && (
          <section>
            <h2 className="px-4 text-section font-semibold">{away.length === 1 ? 'This action falls away' : 'These actions fall away'}</h2>
            <p className="px-4 pb-2 text-small text-secondary">
              {away.length === 1 ? 'Its question is hidden by an earlier answer.' : 'Their questions are hidden by an earlier answer.'} Nobody is asked to do {away.length === 1 ? 'it' : 'them'}, and the report
              leaves {away.length === 1 ? 'it' : 'them'} out.
            </p>
            <ul className="border-y border-hairline bg-surface">
              {away.map(({ number, question }) => (
                <li key={question.id} className="flex gap-2 border-t border-hairline p-4 first:border-t-0">
                  <span className="min-w-8 shrink-0 text-secondary">{number}</span>
                  <div className="min-w-0 break-words">
                    <p className="font-semibold">{actions.get(question.id)!.text}</p>
                    <p className="text-small text-secondary">{`For ${actions.get(question.id)!.fixerName}. ${question.text}`}</p>
                  </div>
                </li>
              ))}
            </ul>
          </section>
        )}
        <section>
          <h2 className="px-4 pb-2 text-section font-semibold">{open > 0 || !isSigned || !isFilledIn ? 'So far' : 'Ready to go'}</h2>
          <ul className="border-y border-hairline bg-surface">
            {checks.map(({ icon, colour, text }) => (
              <li key={text} className="flex min-h-12 items-center gap-3 border-b border-hairline px-4 py-3">
                <Icon name={icon} className={colour} />
                <span className="min-w-0 break-words">{text}</span>
              </li>
            ))}
            <li>
              <LinkButton look="text" className="justify-between px-4" to={`/audits/${id}/report`}>
                View report
                <Icon name="forward" />
              </LinkButton>
            </li>
          </ul>
        </section>
      </div>
    </Screen>
  );
}
