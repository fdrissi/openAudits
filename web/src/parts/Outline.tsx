import { memo, useCallback, useLayoutEffect, useRef, useState, type ReactNode, type PointerEvent as Pointer } from 'react';
import type { Content, Group, Question, Section } from '../api/types';
import { activeIn, colours, questionsIn, questionsInWords } from '../building';
import { blank } from '../scoring';
import { Button } from './Button';
import { errorId } from './Field';
import { Icon, type IconName } from './Icon';
import { Panel } from './Panel';

// The left side of the builder: the sections, and the questions of the one that is open.

export type OutlineActs = {
  pick: (id: string) => void;
  flip: (sectionId: string) => void;
  nameSection: (id: string, name: string) => void;
  nameGroup: (id: string, name: string) => void;
  up: (sectionId: string) => void;
  removeSection: (id: string) => void;
  removeGroup: (id: string) => void;
  addQuestion: (sectionId: string) => void;
  addGroup: (sectionId: string) => void;
  addSection: () => void;
  // Puts a dragged question right before or after another one, or into a section that is closed.
  drop: (id: string, over: string, after: boolean) => void;
  enter: (id: string, sectionId: string) => void;
};

type Props = {
  content: Content;
  picked: string;
  open: string;
  // The questions that need something from the person.
  marked: ReadonlySet<string>;
  // What is wrong with the name of a section or a group, by its id.
  problems: ReadonlyMap<string, string>;
  // It has to stay the same object, so that a row is only drawn again when its question changes.
  acts: OutlineActs;
};

export function Outline({ content, picked, open, marked, problems, acts }: Props) {
  const { list, dragging, grab, ...drag } = useDrag(picked, acts);
  let number = 0;
  return (
    <Panel ref={list} aria-label="Questions" className={`overflow-hidden ${dragging ? 'cursor-grabbing select-none' : ''}`} {...drag}>
      {content.sections.length === 0 && <p className="p-4 text-secondary">Start with a section, such as Kitchen or Entrance. The questions go into it.</p>}
      {content.sections.map((section, i) => {
        const first = number + 1;
        number += activeIn(section);
        return (
          <SectionPart key={section.id} section={section} open={section.id === open} canUp={i > 0} problem={problems.get(section.id)} acts={acts}>
            {section.id === open && <SectionQuestions section={section} first={first} {...{ picked, marked, problems, acts, grab }} />}
          </SectionPart>
        );
      })}
      <div className="border-t border-hairline px-2 py-1">
        <AddButton id="add-section" onClick={acts.addSection}>
          Add section
        </AddButton>
      </div>
    </Panel>
  );
}

type SectionProps = { section: Section; open: boolean; canUp: boolean; problem: string | undefined; acts: OutlineActs; children: ReactNode };

function SectionPart({ section, open, canUp, problem, acts, children }: SectionProps) {
  const name = blank(section.name) ? 'No section name' : section.name;
  const inputId = `section-${section.id}`;
  return (
    <section aria-label={name} className="border-t border-hairline first:border-t-0">
      <div className="flex min-h-14 items-center">
        {open && (
          <>
            <NameInput id={inputId} label="Section name" value={section.name} problem={problem} className="font-semibold" onChange={(value) => acts.nameSection(section.id, value)} />
            {canUp && <IconButton icon="up" label={`Move ${name} up`} onClick={() => acts.up(section.id)} />}
            {questionsIn(section) === 0 && <IconButton icon="fail" label={`Remove ${name}`} onClick={() => acts.removeSection(section.id)} />}
          </>
        )}
        <button
          type="button"
          id={`flip-${section.id}`}
          aria-expanded={open}
          aria-label={open ? `Close ${name}` : `${name}, ${questionsInWords(section)}`}
          data-closed={open ? undefined : section.id}
          onClick={() => acts.flip(section.id)}
          className={`flex min-h-14 min-w-12 items-center justify-between gap-3 px-4 py-2 text-left -outline-offset-2 ${open ? '' : 'flex-1'}`}
        >
          {!open && (
            <>
              <span className={`min-w-0 flex-1 font-semibold wrap-anywhere ${blank(section.name) ? 'text-secondary' : ''}`}>{name}</span>
              <span className="shrink-0 text-small text-secondary">{questionsInWords(section)}</span>
            </>
          )}
          <Icon name="chevron" className={`text-secondary ${open ? 'rotate-180' : ''}`} />
        </button>
      </div>
      <Problem id={inputId}>{open && problem}</Problem>
      {children}
    </section>
  );
}

type QuestionsProps = Pick<Props, 'picked' | 'marked' | 'problems' | 'acts'> & { section: Section; first: number; grab: (e: Pointer) => void };

function SectionQuestions({ section, first, picked, marked, problems, acts, grab }: QuestionsProps) {
  const name = blank(section.name) ? 'this section' : section.name;
  let number = first;
  return (
    <div className="pb-2">
      {section.groups.map((group, i) => (
        <div key={group.id}>
          <GroupHead group={group} first={i === 0} problem={problems.get(group.id)} acts={acts} />
          {group.questions.map((question) => (
            <QuestionRow key={question.id} question={question} number={question.active ? number++ : null} picked={question.id === picked} marked={marked.has(question.id)} onPick={acts.pick} onGrab={grab} />
          ))}
        </div>
      ))}
      {questionsIn(section) === 0 && <p className="px-4 py-2 text-secondary">No questions yet.</p>}
      <div className="flex flex-wrap gap-x-2 px-2">
        <AddButton id={`add-${section.id}`} aria-label={`Add question to ${name}`} onClick={() => acts.addQuestion(section.id)}>
          Add question
        </AddButton>
        <AddButton aria-label={`Add group to ${name}`} onClick={() => acts.addGroup(section.id)}>
          Add group
        </AddButton>
      </div>
    </div>
  );
}

type RowProps = { question: Question; number: number | null; picked: boolean; marked: boolean; onPick: (id: string) => void; onGrab: (e: Pointer) => void };

const QuestionRow = memo(function QuestionRow({ question, number, picked, marked, onPick, onGrab }: RowProps) {
  const { id, text, colour, active, critical } = question;
  const mark = colours.find(({ value }) => value === colour)?.value;
  const written = !blank(text);
  return (
    <div data-question={id} className={`flex items-center ${picked ? 'bg-tint' : ''}`}>
      <button
        type="button"
        id={`row-${id}`}
        aria-pressed={picked}
        onClick={() => onPick(id)}
        className={`flex min-h-12 min-w-0 flex-1 items-start gap-2 py-3 pr-2 pl-4 text-left -outline-offset-2 ${picked ? 'font-semibold' : ''} ${active && written ? '' : 'text-secondary'}`}
      >
        <span className="min-w-6 shrink-0 text-secondary">{number}</span>
        {mark && <span aria-hidden="true" style={{ background: mark }} className="mt-1.5 size-3 shrink-0 rounded-mark" />}
        <span className="min-w-0 flex-1 wrap-anywhere">
          {written ? text : 'No question text'}
          {critical && <span className="block text-small font-normal text-secondary">Critical</span>}
          {!active && <span className="block text-small font-normal text-secondary">Not active</span>}
          {marked && (
            <span className="flex items-center gap-1 text-small font-normal text-fail">
              <Icon name="warning" small />
              To put right
            </span>
          )}
        </span>
      </button>
      {picked && (
        // For the pointer only. The buttons beside the number of the question do the same with the keyboard.
        <button type="button" tabIndex={-1} aria-label={number ? `Drag question ${number}` : 'Drag this question'} onPointerDown={onGrab} className="grid min-h-12 w-12 shrink-0 cursor-grab touch-none place-items-center self-stretch text-secondary">
          <Icon name="drag" />
        </button>
      )}
    </div>
  );
});

type GroupProps = { group: Group; first: boolean; problem: string | undefined; acts: OutlineActs };

// The first group of a section may have no name, and then nothing stands above its questions. The field stays while
// somebody empties it to write another name.
function GroupHead({ group, first, problem, acts }: GroupProps) {
  const [named, setNamed] = useState(group.name !== '');
  if (group.name !== '' && !named) setNamed(true);
  if (first && !named) return null;
  const id = `group-${group.id}`;
  return (
    <>
      <div className="flex items-center pt-2">
        <NameInput id={id} label="Group name" value={group.name} problem={problem} className="text-small font-semibold text-secondary" onChange={(value) => acts.nameGroup(group.id, value)} />
        {group.questions.length === 0 && <IconButton icon="fail" label={`Remove group ${group.name}`.trim()} onClick={() => acts.removeGroup(group.id)} />}
      </div>
      <Problem id={id}>{problem}</Problem>
    </>
  );
}

type NameProps = { id: string; label: string; value: string; problem: string | undefined; className: string; onChange: (value: string) => void };

function NameInput({ id, label, value, problem, className, onChange }: NameProps) {
  return (
    <input
      id={id}
      aria-label={label}
      placeholder={label}
      autoComplete="off"
      value={value}
      aria-invalid={problem ? true : undefined}
      aria-describedby={problem ? errorId(id) : undefined}
      onChange={(e) => onChange(e.target.value)}
      className={`h-12 min-w-0 flex-1 rounded-control bg-transparent pr-2 pl-4 -outline-offset-2 ${className}`}
    />
  );
}

function Problem({ id, children }: { id: string; children: ReactNode }) {
  return (
    <div id={errorId(id)} aria-live="polite" className="contents">
      {children && <p className="px-4 pb-2 text-small font-semibold text-fail">{children}</p>}
    </div>
  );
}

function IconButton({ icon, label, onClick }: { icon: IconName; label: string; onClick: () => void }) {
  return (
    <button type="button" aria-label={label} onClick={onClick} className="grid size-12 shrink-0 place-items-center rounded-control -outline-offset-2">
      <Icon name={icon} />
    </button>
  );
}

function AddButton({ children, ...rest }: { id?: string; 'aria-label'?: string; onClick: () => void; children: ReactNode }) {
  return (
    <Button look="text" {...rest}>
      <Icon name="plus" />
      {children}
    </Button>
  );
}

// How near the edge of the window a drag scrolls the page.
const edge = 72;

// Dragging the picked question. The list holds the pointer, because the row moves away under it.
function useDrag(picked: string, acts: OutlineActs) {
  const list = useRef<HTMLElement>(null);
  const [dragging, setDragging] = useState(false);
  const at = useRef(0);
  // The closed section that landed under the pointer by itself. It opens only after the pointer has left it.
  const waits = useRef('');

  const under = () => {
    const { left } = list.current!.getBoundingClientRect();
    return document.elementFromPoint(left + 24, at.current);
  };
  const closedUnder = () => under()?.closest<HTMLElement>('[data-closed]')?.dataset.closed ?? '';

  useLayoutEffect(() => {
    if (dragging) waits.current = closedUnder();
  });

  function onPointerMove(e: Pointer) {
    if (!dragging) return;
    at.current = e.clientY;
    if (e.clientY < edge) scrollBy(0, -16);
    else if (e.clientY > innerHeight - edge) scrollBy(0, 16);
    const closed = closedUnder();
    if (closed !== waits.current) waits.current = '';
    if (closed) {
      if (closed !== waits.current) acts.enter(picked, closed);
      return;
    }
    const row = under()?.closest<HTMLElement>('[data-question]');
    const over = row?.dataset.question;
    if (!row || !over || over === picked) return;
    const own = list.current!.querySelector<HTMLElement>(`[data-question="${picked}"]`);
    if (!own) return;
    const { top, height } = row.getBoundingClientRect();
    const after = Boolean(own.compareDocumentPosition(row) & Node.DOCUMENT_POSITION_FOLLOWING);
    const past = e.clientY > top + height / 2;
    if (after === past) acts.drop(picked, over, after);
  }

  const stop = () => setDragging(false);

  return {
    list,
    dragging,
    grab: useCallback((e: Pointer) => {
      if (e.button !== 0) return;
      e.preventDefault();
      at.current = e.clientY;
      list.current!.setPointerCapture(e.pointerId);
      setDragging(true);
    }, []),
    onPointerMove,
    onPointerUp: stop,
    onPointerCancel: stop,
    onLostPointerCapture: stop,
  };
}
