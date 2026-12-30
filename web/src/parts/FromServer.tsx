import type { AuditFile } from '../api/types';
import { Photo, type Frame } from './Picture';
import type { ShotProps } from './Shots';

type Shown = { Picture: (props: Frame & { file: Pick<AuditFile, 'id'>; copy: string }) => React.ReactNode; Shot: (props: ShotProps) => React.ReactNode };

const known = new Map<string, Shown>();

// Shows photos by their address on the server, for a page that does not have the store of this phone. The same two
// components for the same address every time, so that no photo loads twice.
export function fromServer(files: string): Shown {
  const before = known.get(files);
  if (before) return before;
  const Picture: Shown['Picture'] = ({ copy, ...frame }) => <Photo {...frame} src={`${files}/${frame.file.id}/${copy}`} />;
  const shown: Shown = { Picture, Shot: ({ photo, ...rest }) => <Picture file={photo} {...rest} /> };
  known.set(files, shown);
  return shown;
}
