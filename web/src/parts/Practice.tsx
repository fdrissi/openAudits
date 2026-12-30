import { useMemo, useState, type MouseEvent, type ReactNode } from 'react';
import type { Content } from '../api/types';
import type { Work } from '../openAudit';
import { answersOf, blank, score, shown } from '../scoring';
import { Questions } from '../screens/Runner';
import { noAnswer, type LocalAnswer, type LocalAudit, type LocalFile } from '../store/db';
import { newFile } from '../store/files';
import { takeFiles } from '../taking';
import { changed, questionOf, usualAnswers } from '../usual';
import { answeredText, scoreText, type Numbered } from '../wording';
import { WorkingContext, type Working } from '../working';
import { Button } from './Button';
import { ActionSheet, QuestionItem } from './QuestionItem';
import { Sheet } from './Sheet';

// The screen of the phone with a checklist that is still being made. What the person does here is in the memory of
// this part and gone when it closes: nothing is kept on the phone, put in the outbox or sent.

const id = 'practice';
export const practiceText = 'Practice, nothing is saved';

type Memory = { answers: ReadonlyMap<string, LocalAnswer>; files: LocalFile[] };

function usePractice(content: Content): { work: Work; working: Working } {
  const [bytes] = useState(() => new Map<string, ArrayBuffer>());
  const [{ answers, files }, setMemory] = useState<Memory>(() => ({ answers: new Map(usualAnswers(content, id).map((answer) => [answer.questionId, answer])), files: [] }));

  const working = useMemo<Working>(() => {
    const put = (memory: Memory, questionId: string, part: Partial<LocalAnswer>): Memory => {
      const before = memory.answers.get(questionId) ?? { ...noAnswer, auditId: id, questionId };
      return { ...memory, answers: new Map(memory.answers).set(questionId, changed(before, part, questionOf(content, questionId))) };
    };
    // The answer of a photo question is its first photo.
    const withPhoto = (memory: Memory, questionId: string): Memory => {
      if (questionOf(content, questionId)?.type !== 'photo') return memory;
      return put(memory, questionId, { value: memory.files.find((file) => file.questionId === questionId && file.kind === 'photo')?.id ?? null });
    };
    return {
      practice: true,
      saveAnswer: async (_, questionId, part) => {
        setMemory((memory) => put(memory, questionId, part));
        return true;
      },
      addFiles: (_, question, kind, chosen) =>
        takeFiles(kind, chosen, files.filter((file) => file.questionId === question.id && file.kind === kind).length, async (file, content) => {
          const added = newFile(id, question.id, kind, file);
          bytes.set(added.id, content);
          setMemory((memory) => withPhoto({ ...memory, files: [...memory.files, added] }, question.id));
          return true;
        }),
      removeFile: async (fileId) => {
        const questionId = files.find((file) => file.id === fileId)!.questionId;
        setMemory((memory) => withPhoto({ ...memory, files: memory.files.filter((file) => file.id !== fileId) }, questionId));
      },
      savePlace: async () => {},
      photo: async (fileId) => ({ bytes: bytes.get(fileId), whole: true }),
    };
  }, [content, files, bytes]);

  const work = useMemo<Work>(() => {
    const values = answersOf([...answers.values()]);
    const byQuestion = new Map<string, LocalFile[]>();
    for (const file of files) byQuestion.set(file.questionId, [...(byQuestion.get(file.questionId) ?? []), file]);
    return {
      answers,
      actions: new Map(),
      files: byQuestion,
      photos: new Set(files.filter(({ kind }) => kind === 'photo').map(({ questionId }) => questionId)),
      outcome: score(content, values),
      shown: shown(content, values),
    };
  }, [content, answers, files]);

  return { work, working };
}

type FrameProps = { working: Working; onClose?: () => void; end?: string; children: ReactNode };

// Around what the phone shows. Its links go to screens of a real audit, which a practice run does not have: each one
// says what would come. Links of the checklist itself open as they do on the phone.
function PracticeFrame({ working, onClose, end = '', children }: FrameProps) {
  const [said, setSaid] = useState('');

  function onClickCapture(e: MouseEvent) {
    const link = (e.target as Element).closest('a');
    if (!link || link.target === '_blank') return;
    e.preventDefault();
    e.stopPropagation();
    const to = link.pathname;
    if (to.includes('/action/')) setSaid('In a real audit the form for the action opens here, with the fixer and the text of this question filled in.');
    else if (to.endsWith('/sign-off')) setSaid(end);
    else onClose?.();
  }

  return (
    <WorkingContext value={working}>
      <div onClickCapture={onClickCapture}>
        {children}
        {said && (
          <Sheet labelledBy="practice" onClose={() => setSaid('')}>
            {(close) => (
              <>
                <h2 id="practice" className="text-section font-semibold">
                  {practiceText}
                </h2>
                <p>{said}</p>
                <Button autoFocus onClick={close}>
                  Carry on
                </Button>
                {onClose && (
                  <Button look="secondary" onClick={onClose}>
                    Close the practice
                  </Button>
                )}
              </>
            )}
          </Sheet>
        )}
      </div>
    </WorkingContext>
  );
}

// A question without its text yet still has to be seen.
const readable = (content: Content): Content => ({
  sections: content.sections.map((section) => ({
    ...section,
    name: blank(section.name) ? 'No section name' : section.name,
    groups: section.groups.map((group) => ({ ...group, questions: group.questions.map((question) => (blank(question.text) ? { ...question, text: 'No question text' } : question)) })),
  })),
});

type TryItProps = { name: string; content: Content; onClose: () => void };

// The whole checklist, as the phone shows it.
export function TryIt({ name, content: draft, onClose }: TryItProps) {
  const [content] = useState(() => readable(draft));
  const { work, working } = usePractice(content);
  const [audit] = useState(
    (): LocalAudit => ({
      id, checklistVersionId: '', checklistId: '', checklistName: name, content, date: '', startedAt: '', rev: 1,
      site: { id: '', name: practiceText, code: '', address: '', postcode: '', timeZone: '', latitude: null, longitude: null },
      auditor: { id: '', name: '', jobTitle: '' },
      status: 'in_progress', summary: '', signature: null, finishedAt: null, sent: false,
    }),
  );
  const end = `This is where a real audit goes to sign off. ${answeredText(work.shown.size, work.outcome)}, ${scoreText(work.outcome).toLowerCase()}.`;
  return (
    <PracticeFrame working={working} onClose={onClose} end={end}>
      <Questions audit={audit} work={work} place={{ section: 0, top: 0 }} asked={null} />
    </PracticeFrame>
  );
}

// One question, as the phone shows it, also when a rule or its own setting hides it there.
export function PracticeQuestion({ entry }: { entry: Numbered }) {
  const content = useMemo(() => readable({ sections: [{ ...entry.section, groups: [{ id: 'group', name: '', questions: [entry.question] }] }] }), [entry]);
  const { work, working } = usePractice(content);
  const question = content.sections[0]!.groups[0]!.questions[0]!;
  const seen = useMemo(() => ({ ...entry, question }), [entry, question]);
  const [needsAction, setNeedsAction] = useState(false);
  return (
    <PracticeFrame working={working}>
      <QuestionItem auditId={id} entry={seen} answer={work.answers.get(question.id)} action={undefined} files={work.files.get(question.id) ?? []} onNeedsAction={() => setNeedsAction(true)} />
      {needsAction && <ActionSheet entry={seen} onClose={() => setNeedsAction(false)} />}
    </PracticeFrame>
  );
}
