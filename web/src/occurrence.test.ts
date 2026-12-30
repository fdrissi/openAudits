import { expect, test } from 'vitest';
import type { OccurrenceView } from './api/types';
import { choicesOf, hoursText, whoOf } from './occurrence';

const [amara, tom, joel] = [
  { id: 'a', name: 'Amara Osei', jobTitle: '' },
  { id: 't', name: 'Tom Lindqvist', jobTitle: '' },
  { id: 'j', name: 'Joel Adams', jobTitle: '' },
];

const one: OccurrenceView = {
  id: 'o',
  title: 'Morning check',
  description: '',
  checklistId: 'c',
  checklistName: 'Food safety',
  siteId: 's',
  siteName: 'Mill Road',
  day: '2027-01-18',
  startTime: '',
  finishBy: '15:00',
  opensAt: '2027-01-18T00:00:00.000Z',
  dueAt: '2027-01-18T15:00:00.000Z',
  locks: false,
  state: 'planned',
  rev: 0,
  people: [amara!, tom!],
  may: ['hand'],
};

test('names who does one, or who did', () => {
  expect(whoOf(one)).toEqual({ name: 'Who', who: 'Amara Osei or Tom Lindqvist', more: '' });
  expect(whoOf({ ...one, people: [] }).who).toBe('Nobody who does audits');
  expect(whoOf({ ...one, assignedTo: joel!, assignedBy: 'Amara Osei' })).toEqual({ name: 'Who', who: 'Joel Adams', more: 'For this day only, given by Amara Osei' });
  expect(whoOf({ ...one, assignedTo: joel!, state: 'done', startedBy: 'Tom Lindqvist' })).toEqual({ name: 'Done by', who: 'Tom Lindqvist', more: '' });
});

test('offers the others of the schedule, and everyone for who may cover', () => {
  const names = (view: OccurrenceView, me: string) => choicesOf(view, [amara!, joel!, tom!], me).map(({ label }) => label);
  expect(names(one, 'a')).toEqual(['Tom Lindqvist']);
  expect(names({ ...one, may: ['cover'] }, 'a')).toEqual(['Amara Osei', 'Tom Lindqvist', 'Joel Adams, not in this schedule']);
  expect(names({ ...one, may: ['cover'], assignedTo: joel! }, 'a')).toEqual(['Amara Osei', 'Tom Lindqvist']);
});

test('says the hours of a day', () => {
  expect(hoursText(one)).toBe('By 15:00');
  expect(hoursText({ ...one, startTime: '08:00' })).toBe('08:00 to 15:00');
});
