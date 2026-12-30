import { expect, it } from 'vitest';
import type { AuditReport, Checklist, Company, ReportDesign, Site } from './api/types';
import { newQuestion, withSet } from './building';
import { copiesOf, designOf, logosOf, usualDesign } from './design';
import { sampleReport } from './sample';
import { changesText } from './changes';

const design = (part: Partial<ReportDesign>) => ({ ...usualDesign, ...part });

it('finds the design of a checklist', () => {
  const saved = { ...design({ title: 'Fire round' }), checklistId: 'a' };
  expect(designOf([saved], 'a')).toEqual(design({ title: 'Fire round' }));
  expect(designOf([saved], 'b')).toBeUndefined();
});

it('shows the photos of a question once at their size', () => {
  const copies = (part: Partial<ReportDesign>) => [copiesOf(design(part), true), copiesOf(design(part), false)].map(({ finding, answer }) => `${finding} ${answer}`);
  expect(copies({})).toEqual(['report thumb', 'null thumb']);
  expect(copies({ photoSize: 'small' })).toEqual(['thumb thumb', 'null thumb']);
  expect(copies({ photoSize: 'large' })).toEqual(['report thumb', 'null report']);
  expect(copies({ photoSize: 'large', failures: false })).toEqual(['null report', 'null report']);
  expect(copies({ answers: false })).toEqual(['report null', 'null null']);
  expect(copies({ photos: false })).toEqual(['null null', 'null null']);
});

it('knows the logos of a report', () => {
  const logos = (logoId: string, part?: Partial<ReportDesign>) => logosOf({ company: { logoId } as Company, design: part && design(part) });
  expect(logos('mark')).toEqual(['mark']);
  expect(logos('')).toEqual([]);
  expect(logos('mark', {})).toEqual(['mark']);
  expect(logos('mark', { logoId: 'left', rightLogoId: 'right' })).toEqual(['left', 'right']);
  expect(logos('', { rightLogoId: 'right' })).toEqual(['right']);
});

it('says what was changed since', () => {
  const when = (at: string) => `day ${at}`;
  const by = { byName: 'Amara Osei' };
  expect(changesText([], when)).toEqual([]);
  expect(
    changesText(
      [
        { kind: 'design', at: '5', ...by },
        { kind: 'auditor', before: 'Joel Marsh', after: 'Priya Nair', at: '4', ...by },
        { kind: 'date', before: '2027-01-11', after: '2027-01-10', at: '3', ...by },
        { kind: 'in_charge', after: 'Tom Lindqvist', at: '2', ...by },
        { kind: 'field', label: 'Shift', before: 'Early', at: '1', ...by },
      ],
      when,
    ),
  ).toEqual([
    'Details changed on day 4 by Amara Osei: auditor, from Joel Marsh to Priya Nair',
    'Details changed on day 3 by Amara Osei: date, from Mon 11 January 2027 to Sun 10 January 2027',
    'Details changed on day 2 by Amara Osei: person in charge, set to Tom Lindqvist',
    'and 1 more',
    'Design changed on day 5',
  ]);
  expect(changesText([{ kind: 'field', label: 'Shift', before: 'Early', at: '1', ...by }], when)).toEqual(['Details changed on day 1 by Amara Osei: Shift, Early taken out']);
});

it('makes an example of a checklist with two failures, a photo and an action', () => {
  const question = (text: string) => ({ ...withSet(newQuestion(), 'pass'), text });
  const [first, second, third, words] = [question('First'), question('Second'), question('Third'), { ...newQuestion(), type: 'text' as const, answers: [], text: 'In words' }];
  const asked = { ...question('Asked when the first fails'), showIf: { questionId: first!.id, is: true, answerId: first!.answers[1]!.id } };
  const content = { sections: [{ id: 's', name: 'Kitchen', groups: [{ id: 'g', name: '', questions: [first!, asked, second!, third!, words!] }] }] };
  const site = { id: 'site', name: 'Harbour Street', timeZone: 'Europe/London' } as Site;
  const report: AuditReport = sampleReport({ id: 'c', name: 'Checks', content } as Checklist, { name: 'Northside', logoId: '' } as Company, site, { id: 'p', name: 'Amara Osei', jobTitle: '' }, new Date('2027-01-11T09:00:00Z'));
  expect(report.outcome).toMatchObject({ failed: 2, passed: 2 });
  expect(report.answers).toHaveLength(5);
  expect(report.files.map(({ questionId }) => questionId)).toEqual([first!.id]);
  expect(report.actions).toMatchObject([{ questionId: first!.id, dueDate: '2027-01-13' }]);
  expect(report.date).toBe('2027-01-11');
});
