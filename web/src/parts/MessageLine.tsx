import { Link } from 'react-router';
import { isToConfirm, useMessages } from '../store/messages';
import { Icon } from './Icon';

const unreadText = (unread: number) => `Messages${unread > 0 ? `, ${unread} unread` : ''}`;
const useUnread = () => useMessages()?.filter(({ seen }) => !seen).length ?? 0;

// Leads to the messages, with how many are unread.
export function MessageButton() {
  const unread = useUnread();
  return (
    <Link to="/messages" aria-label={unreadText(unread)} className="relative -mr-3 grid size-12 shrink-0 place-items-center rounded-control text-secondary">
      <Icon name="comment" />
      {unread > 0 && <span className="absolute top-0.5 right-0 min-w-5 rounded-mark bg-ink px-1 text-center text-small font-semibold text-surface">{unread}</span>}
    </Link>
  );
}

export function MessageLink() {
  return (
    <Link to="/messages" className="flex min-h-12 items-center gap-2 rounded-control px-2 font-semibold text-link">
      <Icon name="comment" />
      {unreadText(useUnread())}
    </Link>
  );
}

// One line for what has to be confirmed, until that is done.
export function ToConfirm() {
  const [first, ...others] = useMessages()?.filter(isToConfirm) ?? [];
  if (!first) return null;
  return (
    <Link
      to={others.length > 0 ? '/messages' : `/messages?open=${first.id}`}
      className="flex min-h-12 items-center gap-3 border-b border-hairline bg-surface px-4 py-3 font-medium text-link md:rounded-panel md:border"
    >
      <Icon name="comment" />
      <span className="min-w-0 break-words">{others.length > 0 ? `${others.length + 1} messages to confirm` : `Please confirm that you have read "${first.title}"`}</span>
    </Link>
  );
}
