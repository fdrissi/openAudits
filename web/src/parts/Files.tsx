import { useId, useState } from 'react';
import type { FileKind, Question } from '../api/types';
import type { LocalFile } from '../store/db';
import { attachmentTypes } from '../taking';
import { sizeText, type Numbered } from '../wording';
import { useWorking } from '../working';
import { Button } from './Button';
import { Icon } from './Icon';
import { LinkButton } from './LinkButton';
import { Notice } from './Notice';
import { StoredPhoto } from './Photo';
import { Sheet } from './Sheet';

type TilesProps = { files: LocalFile[]; entry: Numbered; onOpen: (id: string) => void };

// The photos of a question, small, and the names of its other files. Each one opens.
function FileTiles({ files, entry: { number }, onOpen }: TilesProps) {
  const photos = files.filter(({ kind }) => kind === 'photo');
  const others = files.filter(({ kind }) => kind !== 'photo');
  return (
    <>
      {photos.length > 0 && (
        <ul aria-label={`Photos of question ${number}`} className="flex flex-wrap gap-2">
          {photos.map((file, i) => (
            <li key={file.id}>
              <button type="button" onClick={() => onOpen(file.id)} className="block rounded-mark">
                <StoredPhoto file={file} copy="thumb" crop label={`Photo ${i + 1} of question ${number}`} className="size-18 rounded-mark" />
              </button>
            </li>
          ))}
        </ul>
      )}
      {others.length > 0 && (
        <ul aria-label={`Files of question ${number}`}>
          {others.map((file) => (
            <li key={file.id}>
              <button type="button" onClick={() => onOpen(file.id)} className="flex min-h-12 w-full items-center gap-2 rounded-control text-left text-small text-link">
                <Icon name="attachment" />
                <span className="min-w-0 font-semibold break-words">{file.name}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

type AddProps = { auditId: string; question: Question; kind: FileKind; required?: boolean; onProblem: (problem: string) => void };

// Looks like a button and opens the camera, the photos or the files of the phone.
export function AddFiles({ auditId, question, kind, required = false, onProblem }: AddProps) {
  const { addFiles } = useWorking();
  const isPhoto = kind === 'photo';
  return (
    <label className="relative flex min-h-12 cursor-pointer items-center justify-center gap-2 rounded-control border border-control bg-surface px-4 font-semibold has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-link">
      <Icon name={isPhoto ? 'camera' : 'attachment'} />
      <span>
        {isPhoto ? 'Add photo' : 'Attach file'}
        {required && <span className="block text-small font-normal text-secondary">Required</span>}
      </span>
      <input
        type="file"
        multiple
        required={required}
        // An iPhone offers the camera and the photos for this.
        accept={isPhoto ? 'image/*,.heic,.heif' : attachmentTypes}
        onChange={(e) => {
          const chosen = [...(e.target.files ?? [])];
          // So that the same one can be chosen again.
          e.target.value = '';
          onProblem('');
          void addFiles(auditId, question, kind, chosen).then(onProblem);
        }}
        className="sr-only"
      />
    </label>
  );
}

type QuestionFilesProps = { auditId: string; entry: Numbered; files: LocalFile[]; photoRequired: boolean };

// The photos and files of a question, with what adds more.
export function QuestionFiles({ auditId, entry, files, photoRequired }: QuestionFilesProps) {
  const [openId, setOpenId] = useState('');
  const opened = files.find(({ id }) => id === openId);
  const [problem, setProblem] = useState('');
  const shared = { auditId, question: entry.question, onProblem: setProblem };
  return (
    <>
      <FileTiles files={files} entry={entry} onOpen={setOpenId} />
      <div className="grid grid-cols-2 gap-2">
        <AddFiles {...shared} kind="photo" required={photoRequired && !files.some(({ kind }) => kind === 'photo')} />
        <AddFiles {...shared} kind="attachment" />
      </div>
      <Notice look="problem">{problem}</Notice>
      {opened && <FileSheet file={opened} entry={entry} onClose={() => setOpenId('')} />}
    </>
  );
}

type SheetProps = { file: LocalFile; entry: Numbered; asking?: boolean; onClose: () => void };

// One photo or file, to draw on or to remove. Removing asks first: there is no way back from it. asking is for a
// place that only offers to remove it.
export function FileSheet({ file, entry: { number }, asking = false, onClose }: SheetProps) {
  const [removing, setRemoving] = useState(asking);
  const { removeFile } = useWorking();
  const title = useId();
  const isPhoto = file.kind === 'photo';
  const word = isPhoto ? 'photo' : 'file';

  async function remove(close: () => void) {
    await removeFile(file.id);
    close();
  }

  return (
    <Sheet labelledBy={title} onClose={onClose}>
      {(close) => (
        <>
          <h2 id={title} className="text-section font-semibold break-words">
            {removing ? `Remove this ${word}?` : isPhoto ? `Photo of question ${number}` : file.name}
          </h2>
          {isPhoto ? (
            <div className="grid justify-items-center bg-photo">
              <StoredPhoto file={file} copy="full" label={`Photo of question ${number}`} className="max-h-[50dvh] w-full max-w-full" />
            </div>
          ) : (
            !removing && <p className="text-small text-secondary">{`Attached to question ${number}, ${sizeText(file.size)}`}</p>
          )}
          {removing ? (
            <>
              <p>{`It will be gone from this audit${file.marks.length > 0 ? ', with what is drawn on it' : ''}. This cannot be undone.`}</p>
              <Button key="keep" autoFocus onClick={asking ? close : () => setRemoving(false)}>{`Keep the ${word}`}</Button>
              <Button key="remove" look="secondary" onClick={() => remove(close)}>{`Remove ${word}`}</Button>
            </>
          ) : (
            <>
              {isPhoto && file.ready && file.width === 0 && <p className="text-small text-secondary">This phone cannot show this kind of photo. It shows here once it has been sent.</p>}
              {isPhoto && file.width > 0 && (
                <LinkButton look="secondary" to={`/audits/${file.auditId}/photo/${file.id}`}>
                  <Icon name="pen" />
                  Mark up
                </LinkButton>
              )}
              <Button look="secondary" onClick={() => setRemoving(true)}>{`Remove ${word}`}</Button>
              <Button onClick={close}>Close</Button>
            </>
          )}
        </>
      )}
    </Sheet>
  );
}
