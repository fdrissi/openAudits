import { useEffect, useState } from 'react';
import { ApiError, request } from '../api/client';
import type { PeopleSetUp, PlaceChoice } from '../api/types';
import type { Page } from './PageTabs';
import type { Option } from './Picker';

// What the pages for people, roles, access rules and outside contacts share.

export const peoplePages: Page[] = [
  { to: '/people', label: 'People' },
  { to: '/people/roles', label: 'Roles' },
  { to: '/people/access-rules', label: 'Access rules' },
  { to: '/people/contacts', label: 'Outside contacts', needs: ['set_up'] },
];

export function usePeopleSetUp() {
  const [known, setKnown] = useState<PeopleSetUp | null>(null);
  const [problem, setProblem] = useState('');
  async function load(): Promise<void> {
    try {
      setKnown(await request<PeopleSetUp>('GET', '/api/people/set-up'));
      setProblem('');
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    }
  }
  useEffect(() => void load(), []);
  return { known, problem: known ? '' : problem, reload: () => void load() };
}

// What can be picked: the places in use, and the archived ones that were picked before.
export const placeOptions = (places: PlaceChoice[], before: string[]): Option[] =>
  places.filter(({ id, archived }) => !archived || before.includes(id)).map(({ id, name, archived }) => ({ id, name: archived ? `${name} (archived)` : name, words: '' }));
