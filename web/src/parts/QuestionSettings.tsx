import { useEffect, useRef, useState, type ComponentProps, type ReactNode } from 'react';
import { ApiError, ask } from '../api/client';
import { SiteManager, type Answer, type Fault, type Question, type QuestionType } from '../api/types';
import {
  actionInWords, answerInWords, colours, helpInWords, newAnswer, questionTypes, readySets, roomForLinks, ruleInWords, scoringInWords, setOf, tagsInWords, targets, withAnswerBack, withoutAnswer, withSet,
  withType, type Row, type SetName,
} from '../building';
import { maxAnswers, maxLinks } from '../faults';
import { newId } from '../ids';
import { blank, isChoice } from '../scoring';
import { useSession } from '../session';
import { hash } from '../scaling';
import { validLink } from '../validation';
import { Button } from './Button';
import { CheckRow } from './CheckRow';
import { Choice } from './Choice';
import { FileButton } from './FileButton';
import { Icon } from './Icon';
import { NumberField } from './NumberField';
import { QuestionTags, type ReportTags } from './QuestionTags';
import { SelectField } from './SelectField';
import { TextArea } from './TextArea';
import { TextField } from './TextField';

// Everything one question can be set to. Only what most questions need is open, and one answer at a time.

const own = 'own';

type FoldName = 'action' | 'rule' | 'help' | 'score' | 'tags';

// The part that is folded away with the field in it.
const folds: Record<string, FoldName> = {
  action: 'action', actionText: 'action', fixer: 'action', showIf: 'rule', showIfAnswer: 'rule', help: 'help', picture: 'help', links: 'help', weight: 'score', defaultAnswer: 'score',
  defaultComment: 'score', tags: 'tags', email: 'tags',
};

export type Change = (change: (question: Question) => Question) => void;

type Props = {
  row: Row;
  rows: Row[];
  tags: ReportTags;
  // What to say beside the fields of this question.
  faults: Fault[];
  // The field to open and to go on in.
  target: Pick<Fault, 'field' | 'answerId'> | null;
  onChange: Change;
  // Says what happened, with a way to undo it. gone is true when what the person was at is no longer there.
  onNote: (text: string, undo: (question: Question) => Question, gone?: boolean) => void;
  onGroup: (groupId: string) => void;
  onCopy: () => void;
  onDelete: () => void;
};

// Give it another key for another question or another target: everything starts closed.
export function QuestionSettings({ row, rows, tags, faults, target, onChange, onNote, onGroup, onCopy, onDelete }: Props) {
  const { question } = row;
  const { people, fixers } = useSession();
  const box = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState<ReadonlySet<FoldName>>(() => new Set(target && folds[target.field] ? [folds[target.field]!] : []));
  const problem = (field: string, answerId = '') => faults.find((fault) => fault.field === field && fault.answerId === answerId)?.message;

  useEffect(() => {
    if (target) box.current!.querySelector<HTMLElement>(`[data-field="${target.field}"] :is(input, select, textarea, button)`)?.focus();
  }, [target]);

  const set = (part: Partial<Question>) => onChange((now) => ({ ...now, ...part }));
  const act = (part: Partial<Question['action']>) => onChange((now) => ({ ...now, action: { ...now.action, ...part } }));

  const choice = isChoice(question);
  const outside = fixers.filter((fixer) => fixer.userId === '');
  const fixerOptions = withGone(question.action.defaultFixer, [
    { value: '', label: 'The usual fixer for the site' },
    ...people.map(({ id, name }) => ({ value: id, label: name })),
    ...outside.map(({ name, email }) => ({ value: email, label: name ? `${name}, ${email}` : email })),
  ]);
  const emailOptions = withGone(question.emailOnFail, [
    { value: '', label: 'Nobody' },
    { value: SiteManager, label: 'The person in charge of the site' },
    ...people.map(({ id, name }) => ({ value: id, label: name })),
  ]);
  const wordsOf = (options: Option[], value: string) => (value ? options.find((option) => option.value === value)!.label : '');
  const emailWords = wordsOf(emailOptions, question.emailOnFail).replace(/^The/, 'the');

  const fold = (name: FoldName, title: string, said: string, children: () => ReactNode) => (
    <FoldRow
      name={title}
      said={said}
      open={open.has(name)}
      onFlip={() => setOpen((now) => new Set(now.has(name) ? [...now].filter((one) => one !== name) : [...now, name]))}
    >
      {children}
    </FoldRow>
  );

  return (
    <div ref={box} className="flex flex-col gap-4">
      <At field="text">
        <TextArea label="Question" required value={question.text} error={problem('text')} onChange={(text) => set({ text })} />
      </At>
      <AnswerPart {...{ question, problem, target, onChange, onNote }} />
      {!choice && question.type !== 'photo' && (
        <Rows>
          <CheckRow name="Photo required" detail="With every answer, whatever it says" checked={Boolean(question.photoRequired)} onChange={(photoRequired) => set({ photoRequired })} />
        </Rows>
      )}
      <div className="border-y border-hairline">
        {fold('action', 'Automatic action', actionInWords(question, wordsOf(fixerOptions, question.action.defaultFixer)), () =>
          choice ? (
            <>
              <Rows>
                <CheckRow name="Create an action" detail="Opens the action form with these details filled in" checked={question.action.on} onChange={(on) => act({ on })} />
              </Rows>
              {question.action.on && (
                <>
                  <At field="action">
                    <div role="group" aria-label="Answers that create an action" className="flex flex-col gap-2">
                      <h3 className="font-medium">When the answer is</h3>
                      <div className="flex flex-wrap gap-2">
                        {question.answers.map(({ id, name }) => {
                          const chosen = question.action.answerIds.includes(id);
                          // Those that were removed go with the next choice.
                          const others = question.action.answerIds.filter((other) => other !== id && question.answers.some((answer) => answer.id === other));
                          return (
                            <Choice key={id} chosen={chosen} onChoose={() => act({ answerIds: chosen ? others : [...others, id] })}>
                              {blank(name) ? 'No name' : name}
                            </Choice>
                          );
                        })}
                      </div>
                      <Problem>{problem('action')}</Problem>
                    </div>
                  </At>
                  <Rows>
                    <CheckRow name="Action is required" detail="The audit cannot finish without it" checked={question.action.required} onChange={(required) => act({ required })} />
                  </Rows>
                  <At field="fixer">
                    <SelectField label="Default fixer" options={fixerOptions} value={question.action.defaultFixer} error={problem('fixer')} onChange={(defaultFixer) => act({ defaultFixer })} />
                  </At>
                  <At field="actionText">
                    <TextArea
                      label="Default text"
                      placeholder="What needs doing"
                      value={question.action.defaultText}
                      error={problem('actionText')}
                      onChange={(defaultText) => act({ defaultText })}
                    />
                  </At>
                </>
              )}
            </>
          ) : (
            <p className="text-secondary">An action is created by an answer. Pick an answer type with set answers first.</p>
          ),
        )}
        {fold('rule', 'Show only if', ruleInWords(question, rows), () => (
          <Rule row={row} rows={rows} problem={problem} onChange={onChange} />
        ))}
        {fold('help', 'Help and links', helpInWords(question), () => (
          <>
            <At field="help">
              <TextArea label="Help" placeholder="How to check this" value={question.help} error={problem('help')} onChange={(help) => set({ help })} />
            </At>
            <At field="picture">
              <Picture id={question.picture} problem={problem('picture')} onChange={(picture) => set({ picture })} />
            </At>
            <At field="links">
              <Links links={question.links} room={roomForLinks(question)} problem={problem('links')} onChange={onChange} />
            </At>
          </>
        ))}
        {fold('score', 'Required, score and defaults', scoringInWords(question), () => (
          <>
            <Rows>
              <CheckRow name="Required" detail="The audit cannot finish without an answer" checked={question.required} onChange={(required) => set({ required })} />
              <CheckRow name="Active" detail="Off keeps it here and hides it on phones" checked={question.active} onChange={(active) => set({ active })} />
            </Rows>
            <Weight value={question.weight} onChange={(step) => onChange((now) => ({ ...now, weight: Math.min(10, Math.max(1, now.weight + step)) }))} />
            {choice && (
              <At field="defaultAnswer">
                <SelectField
                  label="Default answer"
                  options={withGone(question.defaultAnswer, [{ value: '', label: 'None' }, ...question.answers.map(({ id, name }) => ({ value: id, label: blank(name) ? 'No name' : name }))])}
                  value={question.defaultAnswer}
                  error={problem('defaultAnswer')}
                  onChange={(defaultAnswer) => set({ defaultAnswer })}
                />
              </At>
            )}
            <At field="defaultComment">
              <TextField label="Default comment" value={question.defaultComment} error={problem('defaultComment')} onChange={(defaultComment) => set({ defaultComment })} />
            </At>
            <SelectField label="Question colour" options={[{ value: '', label: 'None' }, ...colours.filter(({ label }) => label !== 'Red')]} value={question.colour} onChange={(colour) => set({ colour })} />
          </>
        ))}
        {fold('tags', 'Group, tags and email', tagsInWords(question, row.group.name, emailWords), () => (
          <>
            <GroupField row={row} onGroup={onGroup} />
            <At field="tags">
              <QuestionTags question={question} rows={rows} tags={tags} problem={problem('tags')} onChange={onChange} />
            </At>
            <At field="email">
              <SelectField label="Email when it fails" options={emailOptions} value={question.emailOnFail} error={problem('email')} onChange={(emailOnFail) => set({ emailOnFail })} />
              {question.emailOnFail === SiteManager && (
                <p className="mt-2 text-small text-secondary">Those who get the reports of the site under To. If there is nobody, the usual fixer of the site.</p>
              )}
            </At>
          </>
        ))}
      </div>
      <div className="-mx-2 flex flex-wrap gap-2">
        <Button look="text" onClick={onCopy}>
          Copy question
        </Button>
        <Button look="text" onClick={onDelete}>
          Delete question
        </Button>
      </div>
    </div>
  );
}

type Option = { value: string; label: string };

// A value that is no longer among the choices is still shown as chosen, until the person picks another one.
function withGone(value: string, options: Option[], label = 'Not in use any more'): Option[] {
  return options.some((option) => option.value === value) ? options : [...options, { value, label }];
}

// Where the person goes on when something in this field is wrong.
function At({ field, children }: { field: string; children: ReactNode }) {
  return <div data-field={field}>{children}</div>;
}

// Things to switch on or off, as wide as the fields around them.
function Rows({ children }: { children: ReactNode }) {
  return <div className="*:px-0 *:last:border-b-0">{children}</div>;
}

function Problem({ children }: { children: ReactNode }) {
  return (
    <div aria-live="polite" className="contents">
      {children && <p className="text-small font-semibold text-fail">{children}</p>}
    </div>
  );
}

type FoldProps = { name: string; said: string; open: boolean; onFlip: () => void; children: () => ReactNode };

function FoldRow({ name, said, open, onFlip, children }: FoldProps) {
  return (
    <div className="border-t border-hairline first:border-t-0">
      <button type="button" aria-expanded={open} onClick={onFlip} className="flex min-h-14 w-full items-center justify-between gap-3 py-2 text-left">
        <span className="min-w-0">
          <span className="block font-medium">{name}</span>
          {!open && <span className="block text-small wrap-anywhere text-secondary">{said}</span>}
        </span>
        <Icon name="chevron" className={`text-secondary ${open ? 'rotate-180' : ''}`} />
      </button>
      {open && <div className="flex flex-col gap-4 pt-1 pb-4">{children()}</div>}
    </div>
  );
}

type AnswerPartProps = Pick<Props, 'target' | 'onChange' | 'onNote'> & { question: Question; problem: (field: string, answerId?: string) => string | undefined };

function AnswerPart({ question, problem, target, onChange, onNote }: AnswerPartProps) {
  const [openId, setOpenId] = useState(target?.answerId ?? '');
  // Somebody who asked for answers of their own keeps that choice, also while the answers are still those of a set.
  const [asked, setAsked] = useState(false);
  const opened = useRef<HTMLDivElement>(null);
  const [toName, setToName] = useState(false);
  const choice = isChoice(question);
  const ready = asked ? null : setOf(question.answers);
  const { type, answers } = question;

  useEffect(() => {
    if (toName) opened.current?.querySelector('input')?.select();
    setToName(false);
  }, [toName]);

  function takeSet(value: string) {
    if (value === own) {
      setAsked(true);
      return setOpenId(answers[0]?.id ?? '');
    }
    setAsked(false);
    replace((now) => withSet(now, value as SetName));
  }

  // Another type can bring other answers with it, as a checkbox does.
  function replace(change: (question: Question) => Question) {
    onChange(change);
    if (answers.length === 0 || change(question).answers === answers) return;
    setOpenId('');
    onNote('The answers were replaced.', (now) => ({ ...now, type, unit: question.unit, answers, defaultAnswer: question.defaultAnswer, action: { ...now.action, answerIds: question.action.answerIds } }));
  }

  function add() {
    const answer = newAnswer(question);
    onChange((now) => ({ ...now, answers: [...now.answers, answer] }));
    setOpenId(answer.id);
    setToName(true);
  }

  function remove(answer: Answer) {
    setOpenId('');
    onChange((now) => withoutAnswer(now, answer.id));
    onNote(`Answer ${blank(answer.name) ? 'without a name' : answer.name} removed.`, (now) => withAnswerBack(now, question, answer.id), true);
  }

  return (
    <>
      <div className="grid items-start gap-4 md:grid-cols-2">
        <SelectField label="Answer type" options={questionTypes} value={type} onChange={(value) => replace((now) => withType(now, value as QuestionType))} />
        {choice && type !== 'checkbox' && <SelectField label="Answers" options={[...readySets, { value: own, label: 'My own answers' }]} value={ready ?? own} onChange={takeSet} />}
      </div>
      {choice && (
        <At field="answers">
          <div role="group" aria-label="Answer to set up" className="border-t border-hairline">
            {answers.map((answer) => (
              <div key={answer.id} className="border-t border-hairline first:border-t-0">
                <button
                  type="button"
                  aria-expanded={answer.id === openId}
                  onClick={() => setOpenId(answer.id === openId ? '' : answer.id)}
                  className="flex min-h-12 w-full items-center gap-3 py-2 text-left"
                >
                  <span aria-hidden="true" style={{ background: answer.colour }} className="size-3 shrink-0 rounded-mark" />
                  <span className="min-w-0 flex-1">
                    <span className={`block font-medium wrap-anywhere ${blank(answer.name) ? 'text-secondary' : ''}`}>{blank(answer.name) ? 'No name' : answer.name}</span>
                    <span className="block text-small text-secondary">{answerInWords(answer)}</span>
                  </span>
                  <Icon name="chevron" className={`text-secondary ${answer.id === openId ? 'rotate-180' : ''}`} />
                </button>
                {answer.id === openId && (
                  <div ref={opened} className="pb-4">
                    <AnswerFields
                      answer={answer}
                      problem={problem}
                      onChange={(part) => onChange((now) => ({ ...now, answers: now.answers.map((one) => (one.id === answer.id ? { ...one, ...part } : one)) }))}
                    />
                    {type !== 'checkbox' && answers.length > 2 && (
                      <Button look="text" className="mt-2 -ml-2" onClick={() => remove(answer)}>
                        Remove this answer
                      </Button>
                    )}
                  </div>
                )}
              </div>
            ))}
            {type !== 'checkbox' && answers.length < maxAnswers && (
              <div className="border-t border-hairline">
                <Button look="text" className="-ml-2" onClick={add}>
                  <Icon name="plus" />
                  Add answer
                </Button>
              </div>
            )}
          </div>
          <Problem>{problem('answers')}</Problem>
        </At>
      )}
      {(type === 'number' || type === 'temperature') && (
        <At field="limits">
          <div role="group" aria-label="Counts as failed" className="flex flex-col gap-2">
            <h3 className="font-medium">Counts as failed</h3>
            <div className="grid items-start gap-4 md:grid-cols-3">
              <NumberField label="Below" placeholder="No limit" value={question.min} error={problem('limits')} onChange={(min) => onChange((now) => ({ ...now, min }))} />
              <NumberField label="Above" placeholder="No limit" value={question.max} onChange={(max) => onChange((now) => ({ ...now, max }))} />
              <TextField label="Unit" placeholder="None" value={question.unit} error={problem('unit')} onChange={(unit) => onChange((now) => ({ ...now, unit }))} />
            </div>
          </div>
        </At>
      )}
    </>
  );
}

type AnswerFieldsProps = { answer: Answer; problem: AnswerPartProps['problem']; onChange: (part: Partial<Answer>) => void };

function AnswerFields({ answer, problem, onChange }: AnswerFieldsProps) {
  return (
    <>
      <div className="grid items-start gap-4 pt-1 pb-2 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)]">
        <At field="name">
          <TextField label="Answer" required value={answer.name} error={problem('name', answer.id)} onChange={(name) => onChange({ name })} />
        </At>
        <At field="score">
          <NumberField label="Score" whole placeholder="None" value={answer.score} error={problem('score', answer.id)} onChange={(score) => onChange({ score })} />
        </At>
        <SelectField label="Colour" options={colours} value={answer.colour} onChange={(colour) => onChange({ colour })} />
      </div>
      <Rows>
        <CheckRow name="Counts as failed" checked={answer.countsAsFailed} onChange={(countsAsFailed) => onChange({ countsAsFailed })} />
        <CheckRow name="Fails the whole audit" detail="Marks the question as critical" checked={answer.failsAudit} onChange={(failsAudit) => onChange({ failsAudit })} />
        <CheckRow name="Comment required" checked={answer.commentRequired} onChange={(commentRequired) => onChange({ commentRequired })} />
        <CheckRow name="Photo required" checked={answer.photoRequired} onChange={(photoRequired) => onChange({ photoRequired })} />
      </Rows>
    </>
  );
}

type RuleProps = { row: Row; rows: Row[]; problem: AnswerPartProps['problem']; onChange: Change };

function Rule({ row, rows, problem, onChange }: RuleProps) {
  const rule = row.question.showIf;
  const choices = targets(rows, row);
  const change = (part: Partial<NonNullable<Question['showIf']>>) => onChange((now) => (now.showIf ? { ...now, showIf: { ...now.showIf, ...part } } : now));
  const text = ({ number, question }: Row) => `${number ? `${number}. ` : ''}${blank(question.text) ? 'No question text' : question.text}`;
  const target = rows.find(({ question }) => question.id === rule?.questionId);

  function flip(on: boolean) {
    onChange((now) => {
      const { showIf: _, ...rest } = now;
      return on ? { ...rest, showIf: { questionId: '', is: true, answerId: '' } } : rest;
    });
  }

  return (
    <>
      <Rows>
        <CheckRow
          name="Depends on another answer"
          detail={choices.length === 0 ? 'Needs an earlier question to check' : 'Hide it until another answer matches'}
          checked={Boolean(rule)}
          disabled={!rule && choices.length === 0}
          onChange={flip}
        />
      </Rows>
      {rule && (
        <>
          <At field="showIf">
            <SelectField
              label="Question to check"
              options={withGone(
                rule.questionId,
                [{ value: '', label: 'Pick a question' }, ...choices.map((one) => ({ value: one.question.id, label: text(one) }))],
                target ? `${text(target)} (does not fit any more)` : 'Removed question',
              )}
              value={rule.questionId}
              error={problem('showIf')}
              onChange={(questionId) => change({ questionId, answerId: '' })}
            />
          </At>
          <div className="grid items-start gap-4 md:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
            <SelectField
              label="Condition"
              options={[
                { value: 'is', label: 'is' },
                { value: 'not', label: 'is not' },
              ]}
              value={rule.is ? 'is' : 'not'}
              onChange={(value) => change({ is: value === 'is' })}
            />
            <At field="showIfAnswer">
              <SelectField
                label="Answer to match"
                options={withGone(
                  rule.answerId,
                  [{ value: '', label: 'Pick an answer' }, ...(target?.question.answers ?? []).map(({ id, name }) => ({ value: id, label: blank(name) ? 'No name' : name }))],
                  'Removed answer',
                )}
                value={rule.answerId}
                error={problem('showIfAnswer')}
                onChange={(answerId) => change({ answerId })}
              />
            </At>
          </div>
          <p className="text-small text-secondary">While that question has no answer, this one stays hidden.</p>
        </>
      )}
    </>
  );
}

const largest = 25 * 1024 * 1024;

function Picture({ id, problem, onChange }: { id: string; problem: string | undefined; onChange: (id: string) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const [said, setSaid] = useState('');
  const [busy, setBusy] = useState(false);

  async function choose(file: File) {
    if (busy) return;
    setSaid('');
    if (file.size > largest) return setSaid('This picture is larger than 25 MB. Pick a smaller one.');
    setBusy(true);
    try {
      const bytes = await file.arrayBuffer();
      const picture = newId();
      await ask('PUT', `/api/setup/pictures/${picture}`, { bytes, headers: { 'X-Content-Sha256': await hash(bytes), 'X-File-Name': encodeURIComponent(file.name) } });
      onChange(picture);
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setSaid(error.detail.fields.content ?? (error.status === 0 ? 'No connection, so this picture was not sent. Choose it again when the connection is back.' : error.message));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div ref={box} role="group" aria-label="Example picture" tabIndex={-1} className="flex flex-col gap-2 outline-none">
      <h3 className="font-medium">Example picture</h3>
      <div className="flex flex-wrap items-center gap-3">
        {id && <img src={`/api/files/${id}/thumb`} alt="Example picture" className="size-24 rounded-control border border-hairline bg-photo object-cover" />}
        <FileButton name="Choose an example picture" accept="image/png,image/jpeg" error={said || problem} onFile={(file) => void choose(file)}>
          {busy ? 'Sending' : id ? 'Choose another' : 'Choose a picture'}
        </FileButton>
        {id && (
          <Button
            look="text"
            onClick={() => {
              box.current!.focus();
              onChange('');
            }}
          >
            Remove picture
          </Button>
        )}
      </div>
      <p className="text-small text-secondary">PNG or JPG, up to 25 MB. Phones show it with the help text.</p>
    </div>
  );
}

function Links({ links, room, problem, onChange }: { links: string[]; room: boolean; problem: string | undefined; onChange: Change }) {
  const [typed, setTyped] = useState('');
  const [said, setSaid] = useState('');
  const box = useRef<HTMLDivElement>(null);

  // Leaving the field adds the address too, so that nobody loses it by not pressing Add.
  function add(leaving = false) {
    const link = typed.trim();
    if (link === '' && leaving) return setSaid('');
    if (!validLink(link)) return setSaid('Start with https:// and a site name.');
    setTyped('');
    setSaid('');
    if (links.includes(link)) return;
    if (!leaving && links.length === maxLinks - 1) box.current!.focus();
    onChange((now) => (roomForLinks(now) ? { ...now, links: [...now.links, link] } : now));
  }

  // The button goes away with the link, and the person stays at the links.
  function remove(link: string) {
    box.current!.focus();
    onChange((now) => ({ ...now, links: now.links.filter((other) => other !== link) }));
  }

  return (
    <div ref={box} role="group" aria-label="Links" tabIndex={-1} className="flex flex-col gap-2 outline-none">
      <h3 className="font-medium">{`Links, up to ${maxLinks}`}</h3>
      {links.map((link, i) => (
        <div key={link} className="flex items-center gap-2">
          <span className="min-w-0 flex-1 break-all">{link}</span>
          <Remove label={`Remove link ${i + 1}`} onClick={() => remove(link)} />
        </div>
      ))}
      {room && (
        <AddLine label="Web address" type="url" inputMode="url" placeholder="https://" value={typed} error={said || problem} onChange={setTyped} onAdd={() => add()} onBlur={() => add(true)} />
      )}
    </div>
  );
}

type AddLineProps = Omit<ComponentProps<typeof TextField>, 'labelHidden'> & { onAdd: () => void };

function AddLine({ onAdd, ...field }: AddLineProps) {
  return (
    <div className="flex items-start gap-2">
      <div className="min-w-0 flex-1">
        <TextField
          {...field}
          labelHidden
          autoComplete="off"
          onKeyDown={(e) => {
            if (e.key !== 'Enter') return;
            e.preventDefault();
            onAdd();
          }}
        />
      </div>
      <Button look="secondary" onClick={onAdd}>
        Add
      </Button>
    </div>
  );
}

function Remove({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button type="button" aria-label={label} onClick={onClick} className="grid size-12 shrink-0 place-items-center rounded-control">
      <Icon name="fail" />
    </button>
  );
}

function Weight({ value, onChange }: { value: number; onChange: (step: number) => void }) {
  const button = 'grid size-12 place-items-center rounded-control border border-control aria-disabled:border-hairline aria-disabled:text-secondary';
  return (
    <div data-field="weight" className="flex items-center justify-between gap-3">
      <div className="min-w-0">
        <div className="font-medium">Weight</div>
        <div className="text-small text-secondary">How much it counts in the score</div>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <button type="button" aria-label="Lower weight" aria-disabled={value <= 1} onClick={() => onChange(-1)} className={button}>
          <Icon name="down" />
        </button>
        <span aria-live="polite" className="min-w-8 text-center font-semibold tabular-nums">
          {value}
        </span>
        <button type="button" aria-label="Raise weight" aria-disabled={value >= 10} onClick={() => onChange(1)} className={button}>
          <Icon name="up" />
        </button>
      </div>
    </div>
  );
}

function GroupField({ row, onGroup }: { row: Row; onGroup: (groupId: string) => void }) {
  const named = row.section.groups.filter((group) => group.name !== '' || (group.id === row.group.id && group !== row.section.groups[0]));
  return (
    <SelectField
      label="Group"
      options={[{ value: '', label: 'No group' }, ...named.map(({ id, name }) => ({ value: id, label: name || 'Group without a name' }))]}
      value={named.some((group) => group.id === row.group.id) ? row.group.id : ''}
      onChange={onGroup}
    />
  );
}
