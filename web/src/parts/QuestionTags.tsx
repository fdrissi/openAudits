import { useEffect, useState } from 'react';
import { ApiError, request } from '../api/client';
import type { Question, ReportTagDetails, ReportTagRow, SetUp } from '../api/types';
import type { Row } from '../building';
import { maxTags } from '../faults';
import { newId } from '../ids';
import { maxTagCode, tagProblems } from '../ruleForms';
import type { Problems } from '../setup';
import { Button } from './Button';
import { Choice } from './Choice';
import { Notice } from './Notice';
import { TextField } from './TextField';

// The report tags that questions of one checklist can have.
export function useReportTags(checklistId: string) {
  const [all, setAll] = useState<ReportTagRow[] | null>(null);
  return {
    checklistId,
    known: all?.filter((tag) => !tag.archived && (!tag.checklistId || tag.checklistId === checklistId)) ?? [],
    // Without an answer there are still the ones that the checklist has already.
    async load() {
      if (all) return;
      await request<SetUp>('GET', '/api/setup').then(({ reportTags }) => setAll(reportTags), (error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
      });
    },
    async add(id: string, tag: ReportTagDetails) {
      setAll((await request<SetUp>('PUT', `/api/setup/report-tags/${id}`, tag)).reportTags);
    },
  };
}

export type ReportTags = ReturnType<typeof useReportTags>;

const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();

type Props = { question: Question; rows: Row[]; tags: ReportTags; problem: string | undefined; onChange: (change: (question: Question) => Question) => void };

// The report tags of a question, to pick or to add.
export function QuestionTags({ question, rows, tags, problem, onChange }: Props) {
  const [adding, setAdding] = useState(false);
  useEffect(() => void tags.load(), []);
  // Those that the checklist has already are there too, such as one that is archived now.
  const [used] = useState(() => [...new Set(rows.flatMap((row) => row.question.tags))]);
  const others = [...new Set([...used, ...question.tags])].filter((code) => !tags.known.some((tag) => same(tag.code, code)));
  const all = [...tags.known, ...others.map((code) => ({ code, description: '' }))].sort((a, b) => a.code.localeCompare(b.code));
  const has = (code: string) => question.tags.some((one) => same(one, code));
  const full = question.tags.length >= maxTags;

  const put = (code: string) => onChange((now) => (now.tags.some((one) => same(one, code)) ? now : { ...now, tags: [...now.tags, code] }));
  const take = (code: string) => onChange((now) => ({ ...now, tags: now.tags.filter((one) => !same(one, code)) }));

  return (
    <div role="group" aria-label="Report tags" className="flex flex-col gap-2">
      <h3 className="font-medium">Report tags</h3>
      {all.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {all.map(({ code, description }) => (
            <Choice key={code} chosen={has(code)} onChoose={() => (has(code) ? take(code) : put(code))}>
              <span className="text-left wrap-anywhere">
                {code}
                {description && !same(description, code) && <span className="font-normal text-secondary">{` ${description}`}</span>}
              </span>
            </Choice>
          ))}
        </div>
      )}
      <Notice look="problem">{problem}</Notice>
      {adding ? (
        <NewTag
          tags={tags}
          onAdded={(code) => {
            put(all.find((tag) => same(tag.code, code))?.code ?? code);
            setAdding(false);
          }}
          onClose={() => setAdding(false)}
        />
      ) : (
        !full && (
          <Button look="text" className="-ml-2 self-start" onClick={() => setAdding(true)}>
            New tag
          </Button>
        )
      )}
    </div>
  );
}

type NewTagProps = { tags: ReportTags; onAdded: (code: string) => void; onClose: () => void };

function NewTag({ tags, onAdded, onClose }: NewTagProps) {
  // Made here, so that adding it twice makes one.
  const [id] = useState(newId);
  const [draft, setDraft] = useState({ code: '', description: '' });
  const [problems, setProblems] = useState<Problems>({});
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const change = (part: Partial<typeof draft>) => {
    setDraft({ ...draft, ...part });
    setProblems({});
    setNote('');
  };

  async function add() {
    const code = draft.code.trim().replace(/\s+/g, ' ');
    // One that is there already only has to be put on the question.
    if (code && tags.known.some((tag) => same(tag.code, code))) return onAdded(code);
    const tag = { ...draft, code, checklistId: tags.checklistId };
    const found = tagProblems(tag);
    setProblems(found);
    if (busy || Object.keys(found).length > 0) return;
    setBusy(true);
    try {
      await tags.add(id, tag);
      onAdded(code);
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      const { fields } = error.detail;
      setProblems(fields);
      setNote(fields.code || fields.description ? '' : error.message);
      setBusy(false);
    }
  }

  const enter = (e: { key: string; preventDefault: () => void }) => {
    if (e.key !== 'Enter') return;
    e.preventDefault();
    void add();
  };
  return (
    <div role="group" aria-label="New report tag" className="flex flex-col gap-3 rounded-panel border border-hairline p-3 *:empty:-mb-3">
      <TextField label="Code" required autoFocus autoComplete="off" maxLength={maxTagCode} value={draft.code} error={problems.code} onKeyDown={enter} onChange={(code) => change({ code })} />
      <TextField label="Description" required autoComplete="off" value={draft.description} error={problems.description} onKeyDown={enter} onChange={(description) => change({ description })} />
      <Notice look="problem">{note}</Notice>
      <div className="flex flex-wrap gap-2">
        <Button look="secondary" aria-disabled={busy} onClick={() => void add()}>
          Add tag
        </Button>
        <Button look="text" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
