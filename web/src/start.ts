import type { Some, Start } from './api/types';

// The first steps of a company, in the order somebody takes them. Each says what is there, or what is missing.
export type Step = { name: string; what: string; to: string; done: boolean };

export function stepsOf({ company, sites, checklists, drafts, designs, people, mailServer, recipients, fixers }: Start): Step[] {
  const draftText = drafts === 1 ? '1 draft' : `${drafts} drafts`;
  return [
    { name: 'Company', what: company || 'The name, logo and colour that people see', to: '/branding', done: company !== '' },
    { name: 'Sites', what: someText(sites) || 'The places you audit, one by one or from a file', to: '/sites', done: sites.count > 0 },
    {
      name: 'Checklist',
      what: someText(checklists) || (drafts ? `${draftText}, nothing published yet` : 'From a starter, from your own file, or from nothing'),
      to: '/checklists',
      done: checklists.count > 0,
    },
    { name: 'Report design', what: designs ? `Set for ${designs === 1 ? '1 checklist' : `${designs} checklists`}` : 'The usual look until you change it: logos, title and what a report shows', to: '/report-design', done: designs > 0 },
    { name: 'People', what: people > 1 ? `${people} people can sign in` : 'Only you so far. Add who else does audits or sees results.', to: '/people', done: people > 1 },
    { name: 'Email delivery', what: mailText(mailServer, recipients), to: mailServer ? '/report-design?part=email' : '/connections', done: mailServer && recipients },
    { name: 'Fixers', what: someText(fixers) || 'Who puts right what an audit finds', to: '/sites/fixers', done: fixers.count > 0 },
  ];
}

export const progressText = (steps: Step[]) => {
  const done = steps.filter((step) => step.done).length;
  return done === steps.length ? `All ${done} steps are done` : `${done} of ${steps.length} steps done`;
};

// "Harbour Street, Mill Road and 3 more". The server sends the first three names.
export function someText({ names, count }: Some): string {
  const last = count > names.length ? `${count - 2} more` : names[names.length - 1];
  const first = names.slice(0, count > names.length ? 2 : -1);
  return first.length ? `${first.join(', ')} and ${last}` : (last ?? '');
}

function mailText(mailServer: boolean, recipients: boolean): string {
  if (mailServer) return recipients ? 'The mail server is set, and the reports have people to go to' : 'The mail server is set. Choose who gets the reports.';
  return `${recipients ? 'No mail server yet.' : 'No mail server yet, and nobody who gets the reports.'} Until then emails are only kept as files.`;
}
