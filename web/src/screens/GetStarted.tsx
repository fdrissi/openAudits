import { useEffect, useState } from 'react';
import { ApiError, request } from '../api/client';
import type { Start } from '../api/types';
import { may } from '../companies';
import { Button } from '../parts/Button';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { NeedsAccess, WebFrame, wholeCompany } from '../parts/WebFrame';
import { putStartAway, useSession } from '../session';
import { progressText, stepsOf } from '../start';

export function GetStarted() {
  return (
    <NeedsAccess title="Get started" needs={wholeCompany}>
      <Steps />
    </NeedsAccess>
  );
}

function Steps() {
  const { me } = useSession();
  const { startPutAway } = me;
  const [start, setStart] = useState<Start | null>(null);
  const [problem, setProblem] = useState('');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    request<Start>('GET', '/api/setup/start').then(setStart, (error: unknown) => {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    });
  }, []);

  async function put(away: boolean) {
    setProblem('');
    setNote('');
    setBusy(true);
    try {
      await putStartAway(away);
      setNote(away ? 'Out of the menu. You find it again under Settings.' : 'Back in the menu.');
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    } finally {
      setBusy(false);
    }
  }

  const steps = start && stepsOf(start);
  // Only one step at a time asks to be taken.
  const next = steps?.findIndex((step) => !step.done) ?? -1;
  return (
    <WebFrame
      title="Get started"
      detail={steps ? progressText(steps) : ''}
      action={
        <Button look="secondary" disabled={busy} onClick={() => put(!startPutAway)}>
          {startPutAway ? 'Show in the menu' : 'Put away'}
        </Button>
      }
    >
      <Notice>{note}</Notice>
      <Notice look="problem">{problem}</Notice>
      {steps && (
        <ol aria-label="Steps" className="max-w-[820px] overflow-hidden rounded-panel border border-hairline bg-surface">
          {steps.map(({ name, what, to, done }, i) => (
            <li
              key={name}
              className={`grid min-h-20 grid-cols-[1.5rem_minmax(0,1fr)_auto] items-center gap-x-4 border-t border-hairline px-4 py-4 first:border-t-0 md:grid-cols-[1.5rem_minmax(0,1fr)_auto_auto] md:px-6 ${i === next ? 'bg-tint' : ''}`}
            >
              <span aria-hidden="true" className={`grid size-[1.5rem] place-items-center font-semibold max-md:self-start ${look(done, i === next)}`}>
                {done ? <Icon name="pass" /> : i + 1}
              </span>
              <div className="max-[18rem]:col-span-2">
                <h2 className="font-semibold">{name}</h2>
                <p className="text-small break-words text-secondary">{what}</p>
              </div>
              <span className={`font-semibold max-md:col-start-2 max-md:row-start-2 max-md:text-small ${look(done, i === next)}`}>{done ? 'Done' : i === next ? 'Next' : 'To do'}</span>
              <LinkButton
                to={to}
                look={done ? 'text' : i === next ? 'primary' : 'secondary'}
                className="justify-center max-md:col-start-3 max-md:row-span-2 max-md:row-start-1 max-md:px-4 max-[18rem]:col-start-2 max-[18rem]:row-span-1 max-[18rem]:row-start-3 max-[18rem]:mt-2 md:min-w-26"
                aria-label={`${done ? 'Change' : 'Start'} ${name.toLowerCase()}`}
              >
                {done ? 'Change' : 'Start'}
              </LinkButton>
            </li>
          ))}
        </ol>
      )}
      {steps && next < 0 && may(me, 'do_audits') && (
        <LinkButton to="/start" className="self-start">
          Start an audit
          <Icon name="forward" />
        </LinkButton>
      )}
    </WebFrame>
  );
}

const look = (done: boolean, next: boolean) => (done ? 'text-pass' : next ? 'text-link' : 'text-secondary');
