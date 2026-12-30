import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router';
import type { Content, Fault, Question } from '../api/types';
import {
  addGroup, addQuestion, addSection, affected, copyQuestion, deleteQuestion, editGroup, editQuestion, editSection, enter, move, newQuestion, place, placeInWords, placeOf, putBack, regroup,
  removeGroup, removeSection, rowsOf, ruleInWords, sectionUp, sizeInWords, titleOf, unfinished, type Row,
} from '../building';
import { dayInWords, timeAt } from '../dates';
import { useDraft, type DraftState } from '../draft';
import { faults, maxQuestions } from '../faults';
import { useFocus } from '../focus';
import { Button } from '../parts/Button';
import { ChecklistBar } from '../parts/ChecklistBar';
import { Choice } from '../parts/Choice';
import { EmptyState } from '../parts/EmptyState';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { Outline, type OutlineActs } from '../parts/Outline';
import { Panel } from '../parts/Panel';
import { practiceText, PracticeQuestion, TryIt } from '../parts/Practice';
import { QuestionSettings } from '../parts/QuestionSettings';
import { useReportTags } from '../parts/QuestionTags';
import { Said, type Note } from '../parts/Said';
import { NeedsAccess, WebFrame } from '../parts/WebFrame';
import { shown } from '../scoring';
import { refreshSoon, useSession } from '../session';

export function Builder() {
  const { id } = useParams();
  return (
    <NeedsAccess title="Checklists" needs={['set_up']}>
      <Checklist key={id} id={id!} />
    </NeedsAccess>
  );
}

type Target = Pick<Fault, 'field' | 'answerId'> & { turn: number };

function Checklist({ id }: { id: string }) {
  const { me } = useSession();
  const [draft, keeper] = useDraft(me.id, id);
  const { content, name } = draft;
  const rows = useMemo(() => (content ? rowsOf(content) : []), [content]);
  const all = useMemo(() => (content ? faults(content) : []), [content]);

  const [pickedId, setPicked] = useState('');
  // The open section. Null is the one with the picked question.
  const [openId, setOpen] = useState<string | null>(null);
  const [view, setView] = useState<'set' | 'phone'>('set');
  const tags = useReportTags(id);
  // On a narrow screen the page shows the questions or the picked one.
  const [atQuestion, setAtQuestion] = useState(false);
  const [target, setTarget] = useState<Target | null>(null);
  const [note, setNote] = useState<Note | null>(null);
  const [moved, setMoved] = useState('');
  // After a publish that was refused every fault is shown, until the checklist is published.
  const [checking, setChecking] = useState(false);
  // What only the server found to be wrong, with what it is about as that was then.
  const [refused, setRefused] = useState<{ fault: Fault; about: unknown }[]>([]);
  const [publishing, setPublishing] = useState(false);

  const picked = rows.find((row) => row.question.id === pickedId) ?? rows[0];
  const open = openId ?? picked?.section.id ?? content?.sections[0]?.id ?? '';

  const byId = useMemo(() => new Map(rows.map((row) => [row.question.id, row.question])), [rows]);
  const found = useMemo(() => [...all, ...refused.filter(({ fault, about }) => content && subject(content, fault) === about).map(({ fault }) => fault)], [all, refused, content]);
  const told = checking ? found : found.filter((fault) => !unfinished(fault, byId.get(fault.questionId)));
  const lost = useMemo(() => (content ? affected(content, all) : []), [content, all]);
  const wanting = checking ? found : lost;

  const markedIds = wanting.map((fault) => fault.questionId).join(' ');
  const marked = useMemo(() => new Set(markedIds.split(' ')), [markedIds]);
  const problems = new Map(told.flatMap(({ questionId, sectionId, field, message }) => (questionId || !sectionId ? [] : [[field === 'name' ? sectionId : field.replace('group:', ''), message]])));

  const [focusSoon, focusNow] = useFocus();
  const wide = () => matchMedia('(min-width: 64rem)').matches;

  // Shows a question and opens its section. With a field, the person goes on there.
  function show(questionId: string, field = '', answerId = '') {
    setPicked(questionId);
    setOpen(null);
    setTarget(field ? { field, answerId, turn: (target?.turn ?? 0) + 1 } : null);
    if (field) setView('set');
    setAtQuestion(true);
  }

  function go({ sectionId, questionId, field, answerId }: Fault) {
    if (questionId) return show(questionId, field, answerId);
    setAtQuestion(false);
    if (!sectionId) {
      const first = content?.sections[0]?.id;
      if (first) setOpen(first);
      return focusSoon(first ? `add-${first}` : 'add-section');
    }
    setOpen(sectionId);
    focusSoon(field === 'name' ? `section-${sectionId}` : field.replace(':', '-'));
  }

  function room(): boolean {
    if (rows.length < maxQuestions) return true;
    setNote({ text: 'A checklist can have up to 1,000 questions.' });
    return false;
  }

  const changeQuestion = (questionId: string, change: (question: Question) => Question) => keeper.edit((now) => editQuestion(now, questionId, change));

  const acts = useStable<OutlineActs>({
    pick: (questionId) => {
      show(questionId);
      if (!wide()) focusSoon('question');
    },
    flip: (sectionId) => {
      setOpen(sectionId === open ? '' : sectionId);
      focusSoon(`flip-${sectionId}`);
    },
    nameSection: (sectionId, value) => keeper.edit((now) => editSection(now, sectionId, (section) => ({ ...section, name: value }))),
    nameGroup: (groupId, value) => keeper.edit((now) => editGroup(now, groupId, (group) => ({ ...group, name: value }))),
    up: (sectionId) => {
      keeper.edit((now) => sectionUp(now, sectionId));
      setOpen(sectionId);
      // The button goes away at the top.
      if (content!.sections[1]?.id === sectionId) focusSoon(`section-${sectionId}`);
    },
    removeSection: (sectionId) => {
      const before = content!;
      const section = before.sections.find((one) => one.id === sectionId)!;
      keeper.edit((now) => removeSection(now, sectionId));
      setOpen('');
      say('Section removed.', () => {
        keeper.edit((now) => (now.sections.some((one) => one.id === sectionId) ? now : { ...now, sections: now.sections.toSpliced(before.sections.indexOf(section), 0, section) }));
        setOpen(sectionId);
        focusSoon(`section-${sectionId}`);
      });
    },
    removeGroup: (groupId) => {
      keeper.edit((now) => removeGroup(now, groupId));
      focusSoon(`add-${open}`);
    },
    addQuestion: (sectionId) => {
      if (!room()) return;
      const question = newQuestion();
      keeper.edit((now) => addQuestion(now, sectionId, question));
      show(question.id, 'text');
    },
    addGroup: (sectionId) => {
      if (!room()) return;
      const question = newQuestion();
      keeper.edit((now) => addGroup(now, sectionId, question));
      setPicked(question.id);
      setOpen(null);
      setTarget(null);
      focusSoon(`group-${placeOf(keeper.get().content!, question.id)!.groupId}`);
    },
    addSection: () => {
      keeper.edit(addSection);
      const added = keeper.get().content!.sections.at(-1)!.id;
      setOpen(added);
      focusSoon(`section-${added}`);
    },
    drop: (questionId, over, after) => keeper.edit((now) => place(now, questionId, over, after)),
    enter: (questionId, sectionId) => {
      keeper.edit((now) => enter(now, questionId, sectionId));
      setOpen(null);
    },
  });

  // Says what happened. When what the person was at is gone, they go on at the way to undo it.
  function say(text: string, undo?: () => void, gone = true) {
    setNote({ text, ...(undo && { undo }) });
    if (undo && gone) focusSoon('undo');
  }

  function step(row: Row, by: -1 | 1) {
    keeper.edit((now) => move(now, row.question.id, by));
    setOpen(null);
    const after = rowsOf(keeper.get().content!);
    setMoved(placeInWords(after, after.find(({ question }) => question.id === row.question.id)!));
  }

  function copy(row: Row) {
    if (!room()) return;
    const made = copyQuestion(keeper.get().content!, row.question.id);
    if (!made) return;
    keeper.edit(() => made.content);
    show(made.copy.id, 'text');
    setNote({ text: row.number ? `Question ${row.number} copied.` : 'Question copied.' });
  }

  function remove({ question, index, number }: Row) {
    const was = placeOf(content!, question.id)!;
    const next = rows[index + 1] ?? rows[index - 1];
    keeper.edit((now) => deleteQuestion(now, question.id));
    setPicked(next?.question.id ?? '');
    setOpen(next ? null : was.sectionId);
    setTarget(null);
    setAtQuestion(false);
    say(number ? `Question ${number} deleted.` : 'Question deleted.', () => {
      keeper.edit((now) => putBack(now, question, was));
      show(question.id);
      focusSoon('question');
    });
  }

  async function publish() {
    if (publishing) return;
    setPublishing(true);
    setNote(null);
    const result = await keeper.publish();
    setPublishing(false);
    if (!result) return;
    if ('said' in result) {
      setChecking(false);
      setRefused([]);
      setNote({ text: result.said });
      return refreshSoon();
    }
    const { content: sent } = result;
    const own = new Set(faults(sent).map(spot));
    setRefused(result.faults.filter((fault) => !own.has(spot(fault))).map((fault) => ({ fault, about: subject(sent, fault) })));
    setChecking(true);
    go(result.faults[0]!);
  }

  async function saveNow() {
    if (await keeper.save()) setNote({ text: draft.published ? 'Draft saved. Phones keep the published version until you publish.' : 'Draft saved. Phones do not have this checklist until you publish.' });
  }

  const [search] = useSearchParams();
  const trying = search.has('try');
  const navigate = useNavigate();
  const { key } = useLocation();
  const tryButton = useRef<HTMLButtonElement>(null);
  const tried = useRef(false);
  useEffect(() => {
    if (tried.current && !trying) tryButton.current?.focus();
    tried.current = trying;
  }, [trying]);
  useLayoutEffect(focusNow);

  if (!content) {
    return (
      <WebFrame title="Checklist">
        {draft.problem ? (
          <EmptyState
            title="This checklist did not load"
            action={
              <div className="flex flex-wrap gap-3">
                <Button onClick={() => void keeper.open()}>Try again</Button>
                <LinkButton look="secondary" to="/checklists">
                  All checklists
                </LinkButton>
              </div>
            }
          >
            {draft.problem}
          </EmptyState>
        ) : (
          <p role="status" className="text-secondary">
            Loading
          </p>
        )}
      </WebFrame>
    );
  }

  const canTry = shown(content, {}).size > 0;
  if (trying && canTry) return <TryIt name={name} content={content} onClose={() => void (key === 'default' ? navigate('.', { replace: true }) : navigate(-1))} />;

  const live = draft.status === 'saved' && draft.published?.rev === draft.rev;
  return (
    <WebFrame
      title={name}
      detail={`${sizeInWords(content)}. ${live ? 'Published' : draft.published ? 'Changes not published' : 'Draft'}. ${statusText[draft.status]}`}
      action={
        <div className="flex flex-wrap items-center gap-2">
          <Button ref={tryButton} look="text" onClick={() => (canTry ? void navigate('?try=1') : setNote({ text: 'Add a question first, then try it.' }))}>
            Try it
          </Button>
          <Button look="text" onClick={() => void saveNow()}>
            Save draft
          </Button>
          <Button aria-disabled={publishing} onClick={() => void publish()}>
            {publishing ? 'Publishing' : live ? 'Published' : 'Publish changes'}
          </Button>
        </div>
      }
    >
      <ChecklistBar
        id={id}
        name={name}
        onSave={() => keeper.save()}
        onRenamed={(next) => {
          keeper.renamed(next);
          setNote({ text: 'Renamed. The new name is in use at once, and finished reports keep the old one.' });
          void refreshSoon();
        }}
      />
      <Notice look="problem">{draft.status === 'stuck' && `Not saved. ${draft.problem}`}</Notice>
      {draft.status === 'conflict' && (
        <Clash
          draft={draft}
          onKeep={() => void keeper.keepMine()}
          onOther={() => {
            const mine = content;
            void keeper.useOther().then(() => {
              if (keeper.get().status === 'saved') say('This is the other version now.', () => keeper.edit(() => mine));
            });
          }}
        />
      )}
      <Wanting faults={draft.status === 'conflict' ? [] : wanting} rows={rows} content={content} checking={checking} onGo={go} />
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,5fr)_minmax(0,8fr)]">
        <div className={`min-w-0 ${atQuestion && picked ? 'max-lg:hidden' : ''}`}>
          <Outline content={content} picked={picked?.question.id ?? ''} open={open} marked={marked} problems={problems} acts={acts} />
        </div>
        <Panel
          key={picked?.question.id}
          aria-label="Question settings"
          className={`flex min-w-0 flex-col gap-4 p-4 lg:sticky lg:top-4 lg:max-h-[calc(100dvh-32px)] lg:overflow-y-auto lg:p-6 ${atQuestion && picked ? '' : 'max-lg:hidden'}`}
        >
          {picked ? (
            <>
              <Button
                look="text"
                className="-my-2 -ml-2 self-start lg:hidden"
                onClick={() => {
                  setAtQuestion(false);
                  setOpen(null);
                  focusSoon(`row-${picked.question.id}`);
                }}
              >
                <Icon name="back" />
                Back to the questions
              </Button>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center">
                  <h2 id="question" tabIndex={-1} className="mr-2 text-section font-semibold outline-none">{titleOf(picked)}</h2>
                  <MoveButton icon="up" stuck={!placeFor(content, picked, -1)} onClick={() => step(picked, -1)} />
                  <MoveButton icon="down" stuck={!placeFor(content, picked, 1)} onClick={() => step(picked, 1)} />
                  <span role="status" className="sr-only">
                    {moved}
                  </span>
                </div>
                <div role="group" aria-label="What to show" className="flex gap-2">
                  <Choice chosen={view === 'set'} onChoose={() => setView('set')}>
                    Set up
                  </Choice>
                  <Choice chosen={view === 'phone'} onChoose={() => setView('phone')}>
                    On the phone
                  </Choice>
                </div>
              </div>
              {view === 'set' ? (
                <QuestionSettings
                  key={target?.turn ?? 0}
                  row={picked}
                  rows={rows}
                  tags={tags}
                  faults={told.filter((fault) => fault.questionId === picked.question.id)}
                  target={target}
                  onChange={(change) => changeQuestion(picked.question.id, change)}
                  onNote={(text, undo, gone = false) =>
                    say(
                      text,
                      () => {
                        changeQuestion(picked.question.id, undo);
                        show(picked.question.id);
                        focusSoon('question');
                      },
                      gone,
                    )
                  }
                  onGroup={(groupId) => keeper.edit((now) => regroup(now, picked.question.id, groupId))}
                  onCopy={() => copy(picked)}
                  onDelete={() => remove(picked)}
                />
              ) : (
                <OnThePhone row={picked} rows={rows} />
              )}
            </>
          ) : (
            <p className="text-secondary">Add a question to a section, then set it up here.</p>
          )}
        </Panel>
      </div>
      <Said note={note} onClose={() => setNote(null)} />
    </WebFrame>
  );
}

const statusText: Record<DraftState['status'], string> = { loading: '', saved: 'Saved', unsaved: 'Saving', saving: 'Saving', stuck: 'Not saved', conflict: 'Not saved' };

const spot = ({ sectionId, questionId, answerId, field }: Fault) => [sectionId, questionId, answerId, field].join(' ');

// What a fault is about. Once that is another one, the person changed it, and the next publish finds out.
function subject(content: Content, { sectionId, questionId }: Fault): unknown {
  if (questionId) return rowsOf(content).find(({ question }) => question.id === questionId)?.question;
  const section = content.sections.find((one) => one.id === sectionId);
  return section ? [section, ...section.groups].map(({ name }) => name).join('\n') : content;
}

const placeFor = (content: Content, row: Row, by: -1 | 1) => move(content, row.question.id, by) !== content;

function MoveButton({ icon, stuck, onClick }: { icon: 'up' | 'down'; stuck: boolean; onClick: () => void }) {
  return (
    <button type="button" aria-label={`Move question ${icon}`} aria-disabled={stuck} onClick={onClick} className="grid size-12 place-items-center rounded-control aria-disabled:text-control">
      <Icon name={icon} />
    </button>
  );
}

function Clash({ draft: { other, problem }, onKeep, onOther }: { draft: DraftState; onKeep: () => void; onOther: () => void }) {
  const { me } = useSession();
  const when = other && new Date(other.changedAt);
  return (
    <Panel role="alert" className="flex flex-col gap-3 p-4">
      <h2 className="text-section font-semibold">This checklist was changed somewhere else too</h2>
      <p>
        {other && when
          ? `${other.changedBy} saved other changes on ${dayInWords(when, me.timeZone)} at ${timeAt(when, me.timeZone)}. Yours are kept in this window and are not saved. Keep yours to replace the others, or use the other version instead of yours.`
          : problem || 'Your changes are kept in this window and are not saved.'}
      </p>
      <div className="flex flex-wrap gap-3">
        <Button look="secondary" onClick={onKeep}>
          Keep mine
        </Button>
        <Button look="secondary" onClick={onOther}>
          Use the other version
        </Button>
      </div>
    </Panel>
  );
}

type WantingProps = { faults: Fault[]; rows: Row[]; content: Content; checking: boolean; onGo: (fault: Fault) => void };

// What has to be put right, one thing at a time.
function Wanting({ faults: list, rows, content, checking, onGo }: WantingProps) {
  const first = list[0];
  const row = rows.find(({ question }) => question.id === first?.questionId);
  const section = content.sections.find((one) => one.id === first?.sectionId);
  const where = row ? `${titleOf(row)}: ` : section?.name ? `${section.name}: ` : '';
  const more = list.length === 1 ? '' : ` ${list.length - 1} more after this.`;
  return (
    <div aria-live="polite" className="contents">
      {first && (
        <div className="flex flex-wrap items-center justify-between gap-x-4 rounded-control bg-warning-tint px-4 py-1 text-small">
          <p className="py-2">{`${checking ? 'Not published yet. ' : ''}${where}${first.message}${more}`}</p>
          <Button look="text" className="-mx-2" onClick={() => onGo(first)}>
            {row?.number ? `Go to question ${row.number}` : 'Show it'}
          </Button>
        </div>
      )}
    </div>
  );
}

function OnThePhone({ row, rows }: { row: Row; rows: Row[] }) {
  const { question, section, group } = row;
  // The same object for the same row, so that the practice answer stays.
  const entry = useMemo(() => (row.number ? { ...row, number: row.number } : null), [row]);
  if (!entry) return <p className="text-secondary">This question is not active, so phones do not show it.</p>;
  return (
    <section aria-label="Phone preview" className="flex flex-col gap-3">
      <div className="w-full max-w-[390px] self-center overflow-hidden rounded-panel border border-hairline">
        <div className="px-4 py-3">
          <div className="font-semibold wrap-anywhere">{section.name || 'No section name'}</div>
          {group.name && <div className="text-small wrap-anywhere text-secondary">{group.name}</div>}
        </div>
        <PracticeQuestion key={question.id} entry={entry} />
      </div>
      <div className="w-full max-w-[390px] self-center text-small text-secondary">
        <p>{`${practiceText}.`}</p>
        {question.showIf && <p>{ruleInWords(question, rows)}</p>}
      </div>
    </section>
  );
}

// The same functions on every draw, that always do what the last draw meant.
function useStable<Acts extends Record<keyof Acts, (...args: never[]) => void>>(acts: Acts): Acts {
  const latest = useRef(acts);
  useLayoutEffect(() => {
    latest.current = acts;
  });
  return useState(() => Object.fromEntries((Object.keys(acts) as (keyof Acts)[]).map((name) => [name, (...args: never[]) => latest.current[name](...args)])) as Acts)[0];
}
