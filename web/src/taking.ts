import type { FileKind } from './api/types';

// Photos and files that somebody chose, before they are kept anywhere.

export const maxFiles = 10; // of each kind, for one question
const maxAttachment = 20 * 2 ** 20;
export const attachmentTypes = '.pdf,.doc,.docx,.xls,.xlsx,.csv,.txt';

const words = { photo: ['photo', 'photos'], attachment: ['file', 'files'] } as const;

// Hands what the person chose to keep, one by one. before is how many of this kind the question or the action has.
// Returns what did not work, in words, or nothing.
export async function takeFiles(kind: FileKind, chosen: File[], before: number, keep: (file: File, bytes: ArrayBuffer) => Promise<boolean>, owner = 'A question'): Promise<string> {
  const [one, many] = words[kind];
  const problems: string[] = [];
  let room = maxFiles - before;
  for (const [i, file] of chosen.entries()) {
    const left = chosen.length - i;
    if (room === 0) {
      problems.push(`${owner} can have ${maxFiles} ${many}. ${left} ${left === 1 ? 'was' : 'were'} not added.`);
      break;
    }
    const problem = problemOf(kind, file);
    // It can be gone since it was chosen, or still be in somebody's cloud.
    const bytes = problem ? null : await file.arrayBuffer().catch(() => null);
    if (!bytes) {
      problems.push(problem || `${file.name} could not be read. Choose it again.`);
      continue;
    }
    if (!(await keep(file, bytes))) {
      // The line about the full phone says why.
      problems.push(left === 1 ? `The ${one} was not added.` : `${left} ${many} were not added.`);
      break;
    }
    room--;
  }
  return problems.join(' ');
}

function problemOf(kind: FileKind, { name, type, size }: File): string {
  if (size === 0) return `${name} is empty.`;
  if (kind === 'photo') return type.startsWith('image/') || /\.hei[cf]$/i.test(name) ? '' : `${name} is not a photo.`;
  if (!attachmentTypes.split(',').some((ending) => name.toLowerCase().endsWith(ending))) return `${name} cannot be added. Use a PDF, Word, Excel, CSV or text file.`;
  return size > maxAttachment ? `${name} is too large. Use a file of up to 20 MB.` : '';
}

export const cleanName = (name: string) => name.replace(/[\p{Cc}/\\]/gu, '').slice(0, 200).trim() || 'Photo';
