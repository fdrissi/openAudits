import type { AuditFile } from '../api/types';
import { useConnection } from '../connection';
import { useObjectUrl } from '../objectUrl';
import { store } from '../store/db';
import { useLive } from '../store/live';
import { useWorking } from '../working';
import { Photo, Picture, type Frame } from './Picture';
import type { ShotProps } from './Shots';

type Copy = 'full' | 'report' | 'thumb';

// The same from what is on this phone, or from the server for a photo that is not. Of an audit that the server has
// the phone keeps only the small copies, which do for as long as there is no signal.
export function StoredPhoto({ copy, ...frame }: Frame & { file: Pick<AuditFile, 'id' | 'type'>; copy: Copy }) {
  const { id, type } = frame.file;
  const { offline } = useConnection();
  const { photo } = useWorking();
  const found = useLive(`photo ${copy} ${id}`, () => photo(id, copy));
  const url = useObjectUrl(found?.bytes);
  // The server found out its type when it took it in.
  const fromServer = found && !found.whole && type && !(offline && found.bytes);
  // A new one when the signal goes or comes, so that what did not load is tried again.
  return <Photo key={String(offline)} {...frame} src={fromServer ? `/api/files/${id}/${copy}` : url} small={url} />;
}

// The same for a photo of an action.
export const StoredShot = ({ photo, ...shown }: ShotProps) => <StoredPhoto file={{ ...photo, type: 'image/jpeg' }} {...shown} />;

// The example picture of a question, kept on this phone, or from the server when it is not here yet.
export function ExamplePicture({ id }: { id: string }) {
  const bytes = useLive(`picture ${id}`, async () => (await store().pictures.get(id))?.bytes ?? null);
  const url = useObjectUrl(bytes);
  const src = bytes === null ? `/api/files/${id}/thumb` : url;
  return (
    <figure className="shrink-0">
      <span className="block h-21 w-28 overflow-hidden rounded-mark bg-photo">{src && <Picture src={src} alt="Example picture" className="size-full object-cover" />}</span>
      <figcaption aria-hidden="true" className="pt-1 text-small text-secondary">
        Example picture
      </figcaption>
    </figure>
  );
}
