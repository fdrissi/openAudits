import { memo, useState } from 'react';
import type { AuditAction } from '../api/types';
import { isChoice, judge } from '../scoring';
import type { LocalAnswer, LocalFile } from '../store/db';
import { given, maxText, validLink } from '../validation';
import { actionText, sentence, type Numbered } from '../wording';
import { useWorking } from '../working';
import { AnswerInput } from './AnswerInput';
import { Button } from './Button';
import { QuestionFiles } from './Files';
import { Icon } from './Icon';
import { LinkButton } from './LinkButton';
import { ExamplePicture } from './Photo';
import { Critical } from './Result';
import { Sheet } from './Sheet';
import { TextArea } from './TextArea';

type Props = {
  auditId: string;
  entry: Numbered;
  answer: LocalAnswer | undefined;
  action: AuditAction | undefined;
  files: LocalFile[];
  onNeedsAction: (entry: Numbered) => void;
};

// One question with its answer. It is drawn again only when something of its own changed, so that a long
// checklist stays quick.
export const QuestionItem = memo(
  function QuestionItem({ auditId, entry, answer, action, files, onNeedsAction }: Props) {
    const { saveAnswer } = useWorking();
    const { number, question } = entry;
    const { action: rule } = question;
    const value = answer?.value ?? null;
    const comment = answer?.comment ?? '';
    const chosen = isChoice(question) ? question.answers.find((a) => a.id === value) : undefined;
    const failed = judge(question, value).how === 'failed';
    const [helping, setHelping] = useState(false);
    const [commenting, setCommenting] = useState(false);
    const commentAsked = failed || Boolean(chosen?.commentRequired) || comment !== '';
    const isPhoto = question.type === 'photo';
    const photoRequired = isPhoto ? question.required : chosen ? chosen.photoRequired : Boolean(question.photoRequired) && given(value);
    const attached = <QuestionFiles auditId={auditId} entry={entry} files={files} photoRequired={photoRequired} />;
    const textId = `${question.id}-text`;

    async function save(next: LocalAnswer['value']) {
      await saveAnswer(auditId, question.id, { value: next });
      if (rule.on && !action && typeof next === 'string' && rule.answerIds.includes(next)) onNeedsAction(entry);
    }

    return (
      <section id={question.id} aria-label={`Question ${number}`} className="flex flex-col gap-3 border-t border-hairline p-4">
        <div className="flex gap-2">
          <span className="min-w-6 shrink-0 text-secondary">{number}</span>
          <div className="min-w-0 flex-1">
            <p id={textId} className="font-medium break-words">
              {question.text}
              {question.required && (
                <span aria-hidden="true" className="text-fail">
                  {' *'}
                </span>
              )}
            </p>
            {question.critical && <Critical />}
          </div>
          {!commentAsked && (
            <button
              type="button"
              aria-label={`Comment on question ${number}, or add a photo or file`}
              aria-expanded={commenting}
              onClick={() => setCommenting(!commenting)}
              className="-my-3 -mr-3.5 grid size-12 shrink-0 place-items-center rounded-control text-secondary"
            >
              <Icon name="comment" />
            </button>
          )}
        </div>
        {(question.help || question.picture || question.links.length > 0) && (
          <div>
            <button
              type="button"
              aria-expanded={helping}
              onClick={() => setHelping(!helping)}
              className="-my-3.5 min-h-12 rounded-control text-small font-semibold text-link"
            >
              {helping ? 'Hide help' : 'How to check this'}
            </button>
            {helping && (
              <div className="flex gap-3 pt-2">
                {question.picture && <ExamplePicture id={question.picture} />}
                <div className="min-w-0 text-small">
                  <p className="break-words whitespace-pre-line">{question.help}</p>
                  {question.links.filter(validLink).map((link) => (
                    <a key={link} href={link} target="_blank" rel="noopener noreferrer" className="flex min-h-12 items-center gap-2 font-semibold text-link">
                      <Icon name="arrow" />
                      <span className="min-w-0 break-all">{link.replace(/^https?:\/\//i, '')}</span>
                    </a>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}
        <div data-answer>
          {isPhoto ? (
            <div role="group" aria-labelledby={textId} className="flex flex-col gap-3">
              {attached}
            </div>
          ) : (
            <AnswerInput question={question} value={value} labelledBy={textId} onAnswer={(next) => void save(next)} />
          )}
        </div>
        {(commentAsked || commenting) && (
          <Comment
            value={comment}
            usual={question.defaultComment}
            required={Boolean(chosen?.commentRequired)}
            onFocus={() => setCommenting(true)}
            onChange={(next) => void saveAnswer(auditId, question.id, { comment: next })}
          />
        )}
        {!isPhoto && (commentAsked || commenting || photoRequired || files.length > 0) && attached}
        {action ? (
          <div className="flex items-start justify-between gap-3 rounded-control border border-hairline py-2 pr-1 pl-3">
            <p className="min-w-0 py-1 break-words">
              {action.text}
              <span className="block text-small text-secondary">{actionText(action)}</span>
              {action.given && <span className="block text-small text-secondary">Given when the audit was finished first</span>}
            </p>
            {action.given ? (
              <LinkButton look="text" to={`/actions/${action.id}`} aria-label={`Open the action of question ${number}`}>
                Open
              </LinkButton>
            ) : (
              <LinkButton look="text" to={`action/${question.id}`} aria-label={`Change the action of question ${number}`}>
                Change
              </LinkButton>
            )}
          </div>
        ) : (
          failed && (
            <LinkButton look="secondary" to={`action/${question.id}`} aria-label={`Create action for question ${number}`}>
              <Icon name="flag" />
              Create action
            </LinkButton>
          )
        )}
      </section>
    );
  },
  (before, now) =>
    before.entry === now.entry &&
    before.answer?.rev === now.answer?.rev &&
    before.action?.rev === now.action?.rev &&
    before.action?.given === now.action?.given &&
    looks(before.files) === looks(now.files),
);

// What of the files can be seen.
function looks(files: LocalFile[]): string {
  return files.map(({ id, rev, ready, width, type }) => [id, rev, ready, width, type].join()).join(' ');
}

type CommentProps = { value: string; usual: string; required: boolean; onFocus: () => void; onChange: (value: string) => void };

function Comment({ value, usual, onChange, ...rest }: CommentProps) {
  const [text, setText] = useState(value);
  // The usual comment comes with the first answer, also while this is open.
  const [before, setBefore] = useState(value);
  if (value !== before) {
    setBefore(value);
    if (value === usual && text === '') setText(value);
  }
  return (
    <TextArea
      {...rest}
      label="Comment"
      placeholder="What did you see?"
      maxLength={maxText}
      value={text}
      onChange={(next) => {
        setText(next);
        onChange(next);
      }}
    />
  );
}

// Comes up when an answer asks for an action. Nobody has to stop for it: it can be made later.
export function ActionSheet({ entry: { number, question }, onClose }: { entry: Numbered; onClose: () => void }) {
  return (
    <Sheet labelledBy="needs-action" onClose={onClose}>
      {(close) => (
        <>
          <h2 id="needs-action" className="text-section font-semibold">
            <Icon name="flag" className="mr-2 inline align-[-4px]" />
            This answer needs an action
          </h2>
          <p className="break-words">{`Question ${number}: ${sentence(question.text)} Say who fixes it and by when.`}</p>
          <LinkButton to={`action/${question.id}`}>Create action</LinkButton>
          <Button look="secondary" onClick={close}>
            Carry on
          </Button>
        </>
      )}
    </Sheet>
  );
}
