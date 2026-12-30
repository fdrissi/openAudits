import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { accessOf, permissions } from './access';
import { leads } from './actions';
import type { Access, ActionStatus, ActionStep, Answers, Content, Delivery, Fault, FieldType, Gap, Group, MessageDetails, Outcome, Question, Recipient, ReportDesign, Rule, SaveSend, SaveStorage, ScheduleDetails, Section } from './api/types';
import { colours, newQuestion, questionTypes, readySets, withSet, type SetName } from './building';
import { designProblems, usualDesign } from './design';
import { faults } from './faults';
import { rangeText } from './dates';
import { fieldValue } from './fields';
import { momentAt } from './moment';
import { checkSchedule, daysOf } from './schedule';
import { score } from './scoring';
import { fill, sendProblems, validAddress, type Filling } from './send';
import { usualRecipients } from './recipients';
import { pointsText } from './results';
import { cleanStorage, storageProblems } from './storage';
import { dayOf } from './store/messages';
import { brandColours, colourProblem } from './theme';
import { gaps, type Given } from './validation';

// The other half of internal/cases/cases_test.go. Each folder in testdata has one runner here and one there:
// a file with no runner fails both.
const root = join(import.meta.dirname, '../../testdata');

const runners: Record<string, (file: unknown) => void> = {
  access(file) {
    type Case = { name: string; access: Access; may: string[]; sites: string[]; checklists: string[]; together?: string[] };
    const { sites, checklists, cases } = file as { sites: Record<string, string>; checklists: string[]; cases: Case[] };
    expect(cases.length).toBeGreaterThan(0);
    for (const { name, access, may, sites: wantSites, checklists: wantChecklists, together } of cases) {
      const got = accessOf(access, (id) => sites[id] ?? '');
      expect(got.may, name).toEqual(may.filter((one) => permissions.some(({ value }) => value === one)));
      const covered = Object.entries(sites).flatMap(([site, department]) =>
        checklists.filter((checklist) =>
          got.places.some(
            (place) =>
              (place.departmentIds.length + place.siteIds.length === 0 || place.siteIds.includes(site) || place.departmentIds.includes(department)) &&
              (place.checklistIds.length === 0 || place.checklistIds.includes(checklist)),
          ),
        ).map((checklist) => [site, checklist] as const),
      );
      expect([...new Set(covered.map(([site]) => site))].sort(), name).toEqual(wantSites);
      expect([...new Set(covered.map(([, checklist]) => checklist))].sort(), name).toEqual(wantChecklists);
      if (together) expect(covered.map((pair) => pair.join(' ')).sort(), name).toEqual(together);
    }
  },
  actions(file) {
    const cases = file as { step: ActionStep; from: ActionStatus; approval: boolean; want: string }[];
    expect(cases.length).toBeGreaterThan(0);
    for (const { step, from, approval, want } of cases) expect(leads(step, from, approval) ?? '', `${step} from ${from}`).toBe(want);
  },
  addresses(file) {
    const cases = file as { text: string; want: boolean }[];
    expect(cases.length).toBeGreaterThan(0);
    for (const { text, want } of cases) expect(validAddress(text), text).toBe(want);
  },
  // Each changes some things of the design at the top of the file. letters are how many a text has: each takes two of what
  // JavaScript counts.
  designs(file) {
    type Case = { name: string; change?: Partial<ReportDesign>; letters?: Record<string, number>; want: Record<string, string> };
    const { design, cases } = file as { design: ReportDesign; cases: Case[] };
    expect(design).toEqual(usualDesign);
    expect(cases.length).toBeGreaterThan(0);
    for (const { name, change, letters = {}, want } of cases) {
      const long = Object.fromEntries(Object.entries(letters).map(([field, n]) => [field, '🙂'.repeat(n)]));
      expect(designProblems({ ...design, ...change, ...long }), name).toEqual(want);
    }
  },
  fields(file) {
    const cases = file as { name: string; type: FieldType; choices: string[]; value: string; kept: string; problem: string }[];
    expect(cases.length).toBeGreaterThan(0);
    for (const { name, type, choices, value, kept, problem } of cases) expect(fieldValue(type, choices, value), name).toEqual({ kept, problem });
  },
  // Each changes some things of the message at the top of the file.
  messages(file) {
    type Case = { name: string; message: Partial<MessageDetails>; timeZone: string; now: string; want: string };
    const { message, days } = file as { message: MessageDetails; days: Case[] };
    expect(days.length).toBeGreaterThan(0);
    for (const { name, message: change, timeZone, now, want } of days) expect(dayOf({ ...message, ...change }, timeZone, new Date(now)), name).toBe(want);
  },
  // What the builder offers for a question. The ids are written as 0 for the question and then 1, 2, 3.
  answers(file) {
    const want = file as { colours: typeof colours; types: typeof questionTypes; sets: { value: SetName; label: string; question: Question }[] };
    expect(colours).toEqual(want.colours);
    expect(questionTypes).toEqual(want.types);
    expect(readySets).toEqual(want.sets.filter(({ label }) => label).map(({ value, label }) => ({ value, label })));
    for (const { value, question } of want.sets) {
      const made = withSet(newQuestion(), value);
      const ids = new Map([made, ...made.answers].map(({ id }, i) => [id, String(i)]));
      expect(JSON.parse(JSON.stringify(made), (_, text) => ids.get(text as string) ?? text), value).toEqual(question);
    }
  },
  // What a question of a case leaves out comes from the question at the top of the file.
  checklists(file) {
    type Case = { name: string; sections: (Omit<Section, 'groups'> & { groups: (Omit<Group, 'questions'> & { questions: Partial<Question>[] })[] })[]; want: Fault[] };
    const { question, cases } = file as { question: Question; cases: Case[] };
    expect(cases.length).toBeGreaterThan(0);
    for (const { name, sections, want } of cases) {
      const content = { sections: sections.map((s) => ({ ...s, groups: s.groups.map((g) => ({ ...g, questions: g.questions.map((q) => ({ ...question, ...q })) })) })) };
      expect(faults(content), name).toEqual(want);
    }
  },
  colours(file) {
    const cases = file as { colour: string; problem: string; onBrand: string; link: string }[];
    expect(cases.length).toBeGreaterThan(0);
    for (const { colour, problem, onBrand, link } of cases) {
      expect(colourProblem(colour), colour).toBe(problem);
      if (!problem) expect(brandColours(colour), colour).toMatchObject({ onBrand, link });
    }
  },
  placeholders(file) {
    const cases = file as { text: string; values: Filling; want: string }[];
    expect(cases.length).toBeGreaterThan(0);
    for (const { text, values, want } of cases) expect(fill(text, values), text).toBe(want);
  },
  // What a rule of a case leaves out comes from the rule at the top of the file.
  schedule(file) {
    type Days = { name: string; rule: Partial<Rule>; from: string; to: string; want: string[] };
    type Moment = { name: string; day: string; clock: string; timeZone: string; want: string };
    type Check = { name: string; change?: Partial<ScheduleDetails>; rule?: Partial<Rule>; from?: string; startBefore?: string; want: Record<string, string> };
    const { rule, days = [], moments = [], today, details, checks = [] } = file as {
      rule?: Rule;
      days?: Days[];
      moments?: Moment[];
      today?: string;
      details?: ScheduleDetails;
      checks?: Check[];
    };
    expect(days.length + moments.length + checks.length).toBeGreaterThan(0);
    for (const { name, rule: own, from, to, want } of days) expect(daysOf({ ...rule!, ...own }, from, to), name).toEqual(want);
    for (const { name, day, clock, timeZone, want } of moments) expect(momentAt(day, clock, timeZone), name).toEqual(new Date(want));
    for (const { name, change, rule: own, from = '', startBefore = '', want } of checks) {
      expect(checkSchedule({ ...details!, ...change, rule: { ...details!.rule, ...own } }, today!, from, startBefore), name).toEqual(want);
    }
  },
  sends(file) {
    const cases = file as { name: string; send: SaveSend; want: Record<string, string> }[];
    expect(cases.length).toBeGreaterThan(0);
    for (const { name, send, want } of cases) expect(sendProblems(send), name).toEqual(want);
  },
  recipients(file) {
    const cases = file as { name: string; delivery: Delivery; site: Recipient[]; recipients: Recipient[] }[];
    expect(cases.length).toBeGreaterThan(0);
    for (const { name, delivery, site, recipients } of cases) {
      expect(usualRecipients(delivery, site.map((r) => ({ ...r, siteId: 'site' })), 'site'), name).toEqual(recipients);
    }
  },
  // The figures themselves are worked out on the server. Here are the words about them.
  results(file) {
    type Period = { name: string; this?: [string, string]; before: [string, string]; says: string[] };
    type Ask = { want: { change?: number | null; says: string } };
    const { periods = [], scenarios = [] } = file as { periods?: Period[]; scenarios?: { name: string; asks: Ask[] }[] };
    expect(periods.length + scenarios.length).toBeGreaterThan(0);
    for (const { name, this: days, before, says } of periods) if (days) expect([rangeText(...days), rangeText(...before)], name).toEqual(says);
    for (const { name, asks } of scenarios) for (const { want } of asks) if (want.change !== undefined) expect(pointsText(want.change), name).toBe(want.says);
  },
  storages(file) {
    type Case = { name: string; change: Partial<SaveStorage>; cleaned: Partial<SaveStorage>; saved?: boolean; want: Record<string, string> };
    const sets = file as { storage: SaveStorage; cases: Case[] }[];
    expect(sets.length).toBeGreaterThan(0);
    for (const { storage, cases } of sets) {
      for (const { name, change, cleaned, saved = false, want } of cases) {
        const typed = { ...storage, ...change };
        expect(cleanStorage(typed), name).toEqual({ ...typed, ...cleaned });
        expect(storageProblems(cleanStorage(typed), saved), name).toEqual(want);
      }
    }
  },
  scoring(file) {
    const sets = file as { content: Content; cases: { name: string; answers: Answers; want: Outcome }[] }[];
    expect(sets.length).toBeGreaterThan(0);
    for (const { content, cases } of sets) {
      expect(cases.length).toBeGreaterThan(0);
      for (const { name, answers, want } of cases) expect(score(content, answers), name).toEqual(want);
    }
  },
  validation(file) {
    const sets = file as { content: Content; cases: { name: string; answers: Record<string, Given>; actions: string[]; photos: string[]; want: Gap[] }[] }[];
    expect(sets.length).toBeGreaterThan(0);
    for (const { content, cases } of sets) {
      expect(cases.length).toBeGreaterThan(0);
      for (const { name, answers, actions, photos, want } of cases) {
        expect(gaps(content, new Map(Object.entries(answers)), new Set(actions), new Set(photos)), name).toEqual(want);
      }
    }
  },
};

const files = readdirSync(root, { recursive: true, withFileTypes: true })
  .filter((entry) => entry.isFile())
  .map((entry) => join(entry.parentPath, entry.name).slice(root.length + 1));

describe('shared cases', () => {
  it('has case files', () => expect(files.length).toBeGreaterThan(0));

  it.each(files)('%s', (name) => {
    const run = runners[dirname(name)];
    if (!run) throw new Error('no runner reads this file: add one here and in internal/cases/cases_test.go');
    run(JSON.parse(readFileSync(join(root, name), 'utf8')));
  });
});
