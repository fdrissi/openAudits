// Changes that are only in this window, for the pages that ask before somebody closes it or signs out. It is a file of
// its own, so that signing out does not load the checklist builder.

type Work = { readonly person: string; readonly unsaved: boolean; get: () => { name: string }; save: () => Promise<boolean> };

const works = new Set<Work>();
// How long somebody who signs out waits for the last save.
const patience = 5000;

function warn(e: BeforeUnloadEvent): void {
  if ([...works].some((work) => work.unsaved)) e.preventDefault();
}

export function watch(work: Work): void {
  addEventListener('beforeunload', warn);
  works.add(work);
}

// For somebody who already chose to lose what is not saved.
export function stopWarning(): void {
  removeEventListener('beforeunload', warn);
}

const unsavedOf = (person: string) => [...works].filter((work) => work.person === person && work.unsaved);

// The names of the checklists with changes that the server does not have.
export const unsavedNames = (person: string): string[] => unsavedOf(person).map((work) => work.get().name);

// Tries once more to save everything, and gives the names of what stays unsaved.
export async function saveUnsaved(person: string): Promise<string[]> {
  await Promise.race([Promise.all(unsavedOf(person).map((work) => work.save())), new Promise((done) => setTimeout(done, patience))]);
  return unsavedNames(person);
}
