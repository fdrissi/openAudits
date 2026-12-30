import { useLocation, useParams } from 'react-router';
import { LinkButton } from '../parts/LinkButton';
import { OpenedAction, type FrameProps } from '../parts/OpenedAction';
import { Screen } from '../parts/Screen';

// One action on a screen of its own.
export function Action() {
  const id = useParams().id!;
  const { to } = useBack();
  return (
    <OpenedAction
      key={id}
      id={id}
      Frame={Frame}
      leave={
        <LinkButton look="secondary" to={to}>
          See all actions
        </LinkButton>
      }
    />
  );
}

const Frame = (props: FrameProps) => <Screen back={useBack()} {...props} />;

// The list as it was left.
function useBack() {
  const { search = '' } = (useLocation().state as { search?: string } | null) ?? {};
  return { to: `/actions${search}`, label: 'Back to the actions' };
}
