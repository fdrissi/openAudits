import type { AuditFile, AuditReport, Company, Person, ReportDesign, Site } from '../src/api/types';
import { usualDesign } from '../src/design';
import { sampleReport } from '../src/sample';
import { score } from '../src/scoring';
import { expect, test } from './app';
import { ask, contentOf } from './checklists';
import { pdfPages } from './pdf';
import { fridge } from './pictures';

// The signatures and the confidentiality text end every report. Whatever comes before them goes along to the last page.

const short = 'For the council only. Please do not pass it on.';
const long = 'A longer text that says it all again, with every reason. '.repeat(12).trim();
const textOnly = [short, long];

const nothing: Partial<ReportDesign> = { sections: false, failures: false, answers: false, photos: false, actions: false, signature: false };
const answers: Partial<ReportDesign> = { failures: false, signature: false };
const large: Partial<ReportDesign> = { ...answers, photoSize: 'large' };
const findings: Partial<ReportDesign> = { ...nothing, failures: true, photos: true };

const site = { id: 'site', name: 'Harbour Street', address: '12 Harbour Street', postcode: 'NT1 4HS', timeZone: 'Europe/London' } as Site;
const company = { id: 'one', name: 'Northside', logoId: '', brandColour: '#1F3A5F' } as Company;
const auditor = { id: 'amara', name: 'Amara Osei', jobTitle: 'Area manager' } as Person;

// A report where everything failed and has an action, with the photos at its last question.
function reportOf(sections: number, questions: number, photos: number): AuditReport {
  const content = contentOf(...Array.from({ length: sections }, (_, s) => [`Kitchen ${s + 1}`, ...Array.from({ length: questions }, (_, q) => ask(`Is number ${q + 1} right?`))] as [string, ...ReturnType<typeof ask>[]]));
  const report = sampleReport({ id: 'list', name: 'Bar round', content } as Parameters<typeof sampleReport>[0], company, site, auditor, new Date('2026-12-27T09:00:00Z'));
  const all = content.sections.flatMap(({ groups }) => groups.flatMap(({ questions }) => questions));
  const [file, action] = [report.files[0]!, report.actions[0]!];
  const failed = new Map(all.map(({ id, answers }) => [id, answers.find(({ name }) => name === 'Fail')!.id]));
  return {
    ...report,
    answers: report.answers.map((answer) => ({ ...answer, value: failed.get(answer.questionId)! })),
    actions: all.map(({ id }) => ({ ...action, id: `action ${id}`, questionId: id })),
    files: Array.from({ length: photos }, (_, i): AuditFile => ({ ...file, id: `photo${i}`, questionId: all.at(-1)!.id })),
    outcome: score(content, failed),
  };
}

// texts are the confidentiality texts that the report is printed with, one after the other.
type Ending = { design: Partial<ReportDesign>; photos?: number; report?: (usual: AuditReport) => Partial<AuditReport>; firstPageOnly?: boolean; sections?: boolean; texts?: string[] };

const approved = ({ signature, finishedAt }: AuditReport): Partial<AuditReport> => ({
  approval: { round: 1, decision: 'approved', byName: 'Priya Shah', at: finishedAt, comment: '', signed: { ...signature!, name: 'Priya Shah' } } as unknown as NonNullable<AuditReport['approval']>,
});

// What a signature comes after, with one signature and with two.
const signed: Record<string, Ending> = {
  'a row of answers': { design: answers, texts: ['', short, long] },
  'a row of answers with large photos': { design: large, photos: 2 },
  'a finding with photos': { design: findings, photos: 3 },
  'an action': { design: { ...nothing, actions: true } },
  'the table of sections': { design: { ...nothing, sections: true }, sections: true },
  'the result': { design: nothing, firstPageOnly: true },
};

const endings: Record<string, Ending> = {
  ...Object.fromEntries(
    Object.entries(signed).flatMap(([name, ending]) => {
      const one = { texts: ['', short], ...ending, design: { ...ending.design, signature: true } };
      return [
        [`a signature after ${name}`, one],
        [`two signatures after ${name}`, { ...one, report: approved }],
      ];
    }),
  ),
  'a signature that was typed': { design: { ...answers, signature: true }, report: ({ signature }) => ({ signature: { ...signature!, strokes: [] } }), texts: ['', short] },
  'a row of answers': { design: answers },
  'a row of answers with small photos': { design: answers, photos: 2 },
  ...Object.fromEntries([1, 2, 3, 4, 6].map((photos) => [`a row of answers with large photos, ${photos}`, { design: large, photos }])),
  'a finding': { design: findings },
  ...Object.fromEntries([1, 2, 5, 6].map((photos) => [`a finding with photos, ${photos}`, { design: findings, photos }])),
  ...Object.fromEntries([1, 2, 3].map((photos) => [`a finding with large photos, ${photos}`, { design: { ...findings, photoSize: 'large' as const }, photos }])),
  ...Object.fromEntries([8, 22].map((photos) => [`a finding with small photos, ${photos}`, { design: { ...findings, photoSize: 'small' as const }, photos }])),
  'an action': { design: { ...nothing, actions: true } },
  'the table of sections': { design: { ...nothing, sections: true }, sections: true },
  'a summary': { design: nothing, report: () => ({ summary: 'We looked at everything. '.repeat(20) }), firstPageOnly: true },
  'the result': { design: nothing, firstPageOnly: true },
};

for (const [name, { design, photos = 0, report, firstPageOnly, sections, texts = textOnly }] of Object.entries(endings)) {
  for (const further of firstPageOnly ? [false] : [false, true]) {
    test(`never leaves the end alone on a page: ${name}, ${further ? 'further on' : 'on the first page'}`, async ({ page, browserName, isMobile }) => {
      test.skip(browserName !== 'chromium' || isMobile, 'The server prints with Chrome, and paper is the same on every screen.');
      const count = further ? 45 : 3;
      const usual = reportOf(sections ? count : 1, sections ? 1 : count, photos);
      await page.goto('/sign-in');
      const picture = await fridge(page, '4 °C');
      let words = '';
      await page.route('**/api/print/sample', (route) =>
        route.fulfill({ json: { ...usual, ...report?.(usual), design: { ...usualDesign, ...design, confidentiality: words } }, headers: { 'X-Print-Token': 'x' } }),
      );
      await page.route('**/api/print/sample/files/**', (route) => route.fulfill({ body: picture, contentType: 'image/jpeg' }));
      for (words of texts) {
        await page.goto('/print/sample#x');
        await page.reload();
        await page.waitForFunction(() => document.documentElement.dataset.print === 'ready');
        const lengths = new Set<number>();
        // What must not be alone: the signatures and the text.
        const signatures = await page.locator('section', { has: page.getByRole('heading', { name: /^(Signature|Approved by)$/ }) }).evaluateAll((all) => all.filter((one) => !one.querySelector('section')).map((one) => (one as HTMLElement).innerText));
        const end = [...signatures, words].join(' ').replace(/\s+/g, ' ').trim();
        const alone: string[] = [];
        // Moves the end of the report down, over the edge of its page.
        for (let mm = 0; mm < 250; mm += 7) {
          await page.evaluate(
            ([mm, further]) => {
              const above = further ? [...document.querySelectorAll<HTMLElement>('tbody th, ol > li')].at(-2)! : document.querySelector('header')!;
              above.style.paddingBottom = `${mm}mm`;
            },
            [mm, further] as const,
          );
          const pages = pdfPages(await page.pdf({ preferCSSPageSize: true, printBackground: true }));
          const { text, pictures } = pages.at(-1)!;
          const rest = text.replace('Northside. Bar round, Harbour Street', '').replace(/Page \d+ of \d+/, '').replace(/Kitchen \d+ Answer|Section Passed Failed Score/, '').trim();
          expect(rest).toContain(end.slice(-20));
          if (pictures === 0 && end.endsWith(rest)) alone.push(`${mm} mm`);
          lengths.add(pages.length);
        }
        expect(alone, 'the end is alone').toEqual([]);
        expect(lengths.size, 'the end went over the edge of a page').toBeGreaterThan(1);
      }
    });
  }
}
