import { useState } from 'react';
import { matches } from '../search';
import { timeZones, zoneText } from '../timeZones';
import { ChoiceRow } from './Choice';
import { SearchField } from './SearchField';

const mostZones = 8;

type Props = { chosen: string; problem?: string | undefined; onChoose: (zone: string) => void };

// Finds a time zone by a part of its name. Whoever uses it names the group around it.
export function ZonePicker({ chosen, problem, onChoose }: Props) {
  const [search, setSearch] = useState('');
  const [zones] = useState(() => timeZones(chosen));
  const found = search.trim() ? zones.filter((zone) => matches(search, zoneText(zone))) : [chosen];
  return (
    <div className="flex flex-col gap-3">
      <SearchField label="Search a city or region" value={search} onChange={setSearch} onEnter={() => search.trim() && found.length === 1 && onChoose(found[0]!)} />
      {found.length > 0 && (
        <div className="overflow-hidden rounded-control border border-hairline">
          {found.slice(0, mostZones).map((zone) => (
            <ChoiceRow key={zone} chosen={zone === chosen} onChoose={() => onChoose(zone)} name={zoneText(zone)}>
              {timeThere(zone)}
            </ChoiceRow>
          ))}
        </div>
      )}
      <p aria-live="polite" className="text-small text-secondary empty:hidden">
        {found.length === 0 ? 'No time zone matches.' : found.length > mostZones ? `The first ${mostZones} of ${found.length}. Search to find the others.` : ''}
      </p>
      {problem && <p className="text-small font-semibold text-fail">{problem}</p>}
    </div>
  );
}

const timeThere = (zone: string) => `Now ${new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', timeZone: zone }).format()}`;
