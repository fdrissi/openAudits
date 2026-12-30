import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router';
import { may } from '../companies';
import { useOpenAudit, useWork, type Work } from '../openAudit';
import { Button } from '../parts/Button';
import { CompanyMark } from '../parts/CompanyMark';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { ActionSheet, QuestionItem } from '../parts/QuestionItem';
import { PlanNote } from '../parts/PlanNote';
import { RemoveSheet } from '../parts/RemoveSheet';
import { Screen } from '../parts/Screen';
import { SentBack } from '../parts/SentBack';
import { SignedOut, Unsent } from '../parts/Unsent';
import { useSession } from '../session';
import { removeAudit } from '../store/audits';
import { store, type LocalAudit } from '../store/db';
import { given } from '../validation';
import { answeredText, numbered, scoreText, type Numbered } from '../wording';
import { useWorking } from '../working';

type Place = { section: number; top: number };

export function Runner() {
  const audit = useOpenAudit();
  const work = useWork(audit);
  const [search, setSearch] = useSearchParams();
  // A question to go to, instead of where the person was. Read once, so that a reload goes where they are then.
  const [asked] = useState(() => search.get('question'));
  const [place, setPlace] = useState<Place | null>(null);

  useEffect(() => {
    if (asked) setSearch({}, { replace: true });
    void store()
      .places.get(audit.id)
      .then((saved) => setPlace(saved ?? { section: 0, top: 0 }));
  }, []);

  return work && place && <Questions audit={audit} work={work} place={place} asked={asked} />;
}

type Props = { audit: LocalAudit; work: Work; place: Place; asked: string | null };

export function Questions({ audit, work, place, asked }: Props) {
  const { company, me } = useSession();
  const { practice, savePlace } = useWorking();
  const { content } = audit;
  const { outcome, shown } = work;
  const all = useMemo(() => numbered(content), [content]);
  const questions = useMemo(() => all.filter(({ question }) => shown.has(question.id)), [all, shown]);
  const sections = useMemo(() => content.sections.filter((section) => questions.some((q) => q.section === section)), [content, questions]);
  const [current, setCurrent] = useState(() => {
    const wanted = questions.find((q) => q.question.id === asked)?.section;
    return wanted ? sections.indexOf(wanted) : Math.min(place.section, sections.length - 1);
  });
  const [needsAction, setNeedsAction] = useState<Numbered | null>(null);
  const [removing, setRemoving] = useState(false);
  const navigate = useNavigate();
  const scroller = useRef<HTMLElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const moved = useRef(false);
  const section = sections[current]!;
  const next = sections[current + 1];

  useLayoutEffect(() => {
    const target = asked && document.getElementById(asked);
    if (!target) {
      scroller.current!.scrollTop = place.top;
      return;
    }
    target.scrollIntoView({ block: 'center' });
    // A photo when the answer is there and needs one, and otherwise the answer.
    const answered = given(work.answers.get(asked)?.value);
    const photo = answered ? target.querySelector<HTMLElement>('input[type=file]:required') : null;
    (photo ?? target.querySelector<HTMLElement>('[data-answer] :is(button, input, select, textarea)'))?.focus({ preventScroll: true });
  }, []);

  useLayoutEffect(() => {
    if (!moved.current) return;
    moved.current = false;
    scroller.current!.scrollTop = 0;
    heading.current!.focus({ preventScroll: true });
  }, [current]);

  function goTo(index: number) {
    moved.current = true;
    setCurrent(index);
    void savePlace(audit.id, index, 0);
  }

  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  function rememberTop(top: number) {
    clearTimeout(timer.current);
    timer.current = setTimeout(() => void savePlace(audit.id, current, top), 150);
  }

  async function remove() {
    // Away first: an audit that is not there leads to its report.
    await navigate('/', { replace: true });
    await removeAudit(audit.id);
  }

  const files = [...work.files.values()].flat();
  const { failed, critical, notApplicable, unanswered } = outcome;
  const done = questions.length - unanswered;
  return (
    <Screen
      title={audit.checklistName}
      detail={audit.site.name}
      back={{ to: '/', label: practice ? 'Close the practice' : 'Save and close', icon: 'fail' }}
      aside={<CompanyMark name={company.name} logoId={company.logoId} />}
      top={
        <>
          <div className="px-4 pt-1">
            <div aria-live="polite" className="flex items-center justify-between gap-4 pb-2 text-small">
              <p>
                <span className="font-semibold">{answeredText(questions.length, outcome)}</span>
                {notApplicable > 0 && <span className="text-secondary">{`, ${notApplicable} not applicable`}</span>}
                <span className={`block ${failed > 0 ? 'text-fail' : 'text-secondary'}`}>
                  {failed === 0 ? 'None failed' : `${failed} failed${critical.length > 0 ? `, ${critical.length} critical` : ''}`}
                </span>
              </p>
              <p className="shrink-0 text-title font-semibold tabular-nums">{scoreText(outcome)}</p>
            </div>
            <div aria-hidden="true" className="h-1 overflow-hidden rounded-[2px] bg-hairline">
              <div className="h-full bg-link" style={{ width: `${(100 * done) / questions.length}%` }} />
            </div>
          </div>
          {sections.length > 1 && (
            <nav aria-label="Sections" className="grid max-h-[32dvh] grid-cols-2 gap-x-4 overflow-y-auto px-4 pt-1">
              {sections.map(({ id, name }, i) => {
                const count = questions.filter((q) => q.section.id === id).length;
                const tally = outcome.sections.find((s) => s.id === id)!;
                return (
                  <button
                    key={id}
                    type="button"
                    aria-current={i === current ? 'step' : undefined}
                    aria-label={`${name}, ${count - tally.unanswered} of ${count} answered, ${tally.failed} failed`}
                    onClick={() => goTo(i)}
                    className="group flex min-h-12 min-w-0 flex-col border-b-2 border-transparent pt-2 pb-1.5 text-left text-small text-secondary aria-[current=step]:border-link"
                  >
                    <span className="max-w-full break-words group-aria-[current=step]:font-semibold group-aria-[current=step]:text-link">{name}</span>
                    <span>
                      {`${count - tally.unanswered} of ${count}`}
                      {tally.failed > 0 && <span className="ml-2 text-fail">{`${tally.failed} failed`}</span>}
                    </span>
                  </button>
                );
              })}
            </nav>
          )}
        </>
      }
      ref={scroller}
      onScroll={(e) => rememberTop(e.currentTarget.scrollTop)}
      className="bg-surface"
      footer={
        <div className="flex gap-2">
          {current > 0 && (
            <button
              type="button"
              aria-label="Previous section"
              onClick={() => goTo(current - 1)}
              className="grid size-12 shrink-0 place-items-center rounded-control border border-control bg-surface"
            >
              <Icon name="back" />
            </button>
          )}
          {next ? (
            <Button className="min-w-0 flex-1" onClick={() => goTo(current + 1)}>
              <span className="min-w-0 break-words">{`Next: ${next.name}`}</span>
            </Button>
          ) : (
            <LinkButton className="flex-1" to="sign-off">
              {unanswered > 0 ? `Sign off, ${unanswered} unanswered` : 'Go to sign off'}
            </LinkButton>
          )}
        </div>
      }
    >
      {!practice && (
        <>
          <SignedOut />
          <Unsent auditId={audit.id} />
          <SentBack audit={audit} />
          <PlanNote auditId={audit.id} plan={audit.plan} occurrenceId={audit.occurrenceId} open />
        </>
      )}
      <div className="flex items-baseline justify-between gap-4 px-4 pt-4 pb-3">
        <h2 ref={heading} tabIndex={-1} className="min-w-0 text-section font-semibold break-words outline-none">
          {section.name}
        </h2>
        <span className="shrink-0 text-small text-secondary">{`Section ${current + 1} of ${sections.length}`}</span>
      </div>
      {section.groups.map((group) => {
        const own = questions.filter((q) => group.questions.includes(q.question));
        if (own.length === 0) return null;
        return (
          <div key={group.id}>
            {group.name && <h3 className="border-t border-hairline bg-ground px-4 py-2 text-small font-semibold text-secondary">{group.name}</h3>}
            {own.map((entry) => (
              <QuestionItem
                key={entry.question.id}
                auditId={audit.id}
                entry={entry}
                answer={work.answers.get(entry.question.id)}
                action={work.actions.get(entry.question.id)}
                files={work.files.get(entry.question.id) ?? []}
                onNeedsAction={setNeedsAction}
              />
            ))}
          </div>
        );
      })}
      {!next && !practice && (
        <div className="border-t border-hairline px-2 py-4">
          {may(me, 'remove_audits') && !audit.approval && (
            <Button look="text" onClick={() => setRemoving(true)}>
              Remove this audit
            </Button>
          )}
        </div>
      )}
      {removing && (
        <RemoveSheet
          answers={[...work.answers.values()].filter(({ value, comment }) => given(value) || comment.trim() !== '').length}
          actions={work.actions.size}
          photos={files.filter(({ kind }) => kind === 'photo').length}
          files={files.filter(({ kind }) => kind === 'attachment').length}
          onRemove={remove}
          onClose={() => setRemoving(false)}
        />
      )}
      {needsAction && <ActionSheet entry={needsAction} onClose={() => setNeedsAction(null)} />}
    </Screen>
  );
}
