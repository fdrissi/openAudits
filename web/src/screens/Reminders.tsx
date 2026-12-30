import { request } from '../api/client';
import type { SetUp, WeeklySwitch } from '../api/types';
import { CheckRow } from '../parts/CheckRow';
import { Notice } from '../parts/Notice';
import { SetUpPage, useSaving, useSetUp } from '../parts/SetUp';
import { NeedsAccess, wholeCompany } from '../parts/WebFrame';
import { rulePages } from './Priorities';

export function Reminders() {
  return (
    <NeedsAccess title="Rules" needs={wholeCompany}>
      <Weekly />
    </NeedsAccess>
  );
}

// The box is ticked once the server knows it.
function Weekly() {
  const { setUp, problem, setSetUp } = useSetUp();
  const saving = useSaving([]);
  const weekly = setUp?.weekly;
  const choose = (on: boolean) => void saving.run(async () => setSetUp(await request<SetUp>('PUT', '/api/setup/weekly', { on } satisfies WeeklySwitch)));
  return (
    <SetUpPage title="Rules" pages={rulePages} problem={problem} ready={setUp !== null} note="">
      {weekly && (
        <div className="max-w-[620px] rounded-panel border border-hairline bg-surface *:border-b-0">
          <CheckRow
            name="Weekly email about open actions"
            detail={`Every fixer with open actions gets one email on Monday at 08:00, ${weekly.timeZone.replaceAll('_', ' ')} time. Whoever already got a reminder that day gets no second one about the same action.`}
            checked={weekly.on}
            onChange={choose}
          />
        </div>
      )}
      <Notice>{saving.note}</Notice>
    </SetUpPage>
  );
}
