import type { AuditReport, ChecklistDesign, ReportDesign } from './api/types';
import { characters } from './validation';

// How a report looks. DesignProblems in internal/validation has the same rules, and testdata/designs the cases for both.

// The look of a report whose checklist has no design of its own, and of every report from before there were designs.
export const usualDesign: ReportDesign = {
  logoId: '',
  rightLogoId: '',
  title: '',
  description: '',
  usage: '',
  confidentiality: '',
  sections: true,
  failures: true,
  answers: true,
  photos: true,
  photoSize: 'medium',
  actions: true,
  signature: true,
  tags: false,
};

export function designOf(designs: ChecklistDesign[], checklistId: string): ReportDesign | undefined {
  const found = designs.find((design) => design.checklistId === checklistId);
  if (!found) return undefined;
  const { checklistId: _, ...design } = found;
  return design;
}

const maxTitle = 200;
const maxText = 2_000;

export type DesignProblems = Partial<Record<keyof ReportDesign, string>>;

export function designProblems(design: ReportDesign): DesignProblems {
  const problems: DesignProblems = {};
  if (characters(design.title) > maxTitle) problems.title = 'The title is too long. Use up to 200 characters.';
  for (const field of ['description', 'usage', 'confidentiality'] as const) {
    if (characters(design[field]) > maxText) problems[field] = 'This text is too long. Use up to 2,000 characters.';
  }
  if (!['small', 'medium', 'large'].includes(design.photoSize)) problems.photoSize = 'Choose small, medium or large.';
  return problems;
}

type Copy = 'report' | 'thumb';

// The copies of its photos that a report shows for a question: under what failed, and in all answers. Large photos are
// there once, and small beside the answer when they are under what failed already.
export function copiesOf({ photos, photoSize, failures, answers }: ReportDesign, failed: boolean): { finding: Copy | null; answer: Copy | null } {
  const finding = !photos || !failures || !failed ? null : photoSize === 'small' ? 'thumb' : 'report';
  return { finding, answer: !photos || !answers ? null : photoSize === 'large' && !finding ? 'report' : 'thumb' };
}

// The ids of the logos that a report shows. Logos in internal/audits is the same.
export function logosOf({ company, design }: Pick<AuditReport, 'company' | 'design'>): string[] {
  return [design?.logoId || company.logoId, design?.rightLogoId].flatMap((id) => id || []);
}
