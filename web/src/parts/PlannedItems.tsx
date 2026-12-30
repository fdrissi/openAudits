import { Link } from 'react-router';
import { dueText, standingOf, type Planned } from '../planned';
import { useSession } from '../session';
import { numbered } from '../wording';
import { StatusText } from './StatusText';

type Props = { planned: Planned[]; dayAtSite: (siteId: string) => string; now: Date };

// Planned audits that have no audit on this phone, as part of the list on the first screen.
export function PlannedItems({ planned, dayAtSite, now }: Props) {
  const { checklists } = useSession();
  return planned.map((one) => {
    const checklist = checklists.find(({ id }) => id === one.checklistId);
    const count = checklist ? numbered(checklist.content).length : 0;
    return (
      <li key={one.id} className="border-t border-hairline first:border-t-0">
        <Link to={`/start/${one.id}`} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 px-4 py-3">
          <span className="font-semibold break-words">{one.checklistName}</span>
          <span className="text-right">
            <Standing one={one} now={now} />
          </span>
          <span className="col-span-2 text-small break-words text-secondary">{`${one.siteName}, ${dueText(one, dayAtSite(one.siteId))}`}</span>
          <span className="col-span-2 text-small break-words text-secondary">
            {one.state === 'planned' ? count > 0 && `${count} ${count === 1 ? 'question' : 'questions'}` : one.startedBy ? `${one.state === 'done' ? 'Done' : 'Started'} by ${one.startedBy}` : 'Its audit was deleted'}
          </span>
        </Link>
      </li>
    );
  });
}

function Standing({ one, now }: { one: Planned; now: Date }) {
  const plain = (text: string) => <span className="text-small text-secondary">{text}</span>;
  if (one.state !== 'planned') return plain(one.state === 'done' ? 'Finished' : 'In progress');
  if (one.problem) return <StatusText status="warning">Archived</StatusText>;
  switch (standingOf(one, now)) {
    case 'early':
      return plain('Not open yet');
    case 'late':
      return <StatusText status="late">Late</StatusText>;
    case 'missed':
      return <StatusText status="late">Locked</StatusText>;
    default:
      return plain('Not started');
  }
}
