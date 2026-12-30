import { useEffect, useState } from 'react';
import { Navigate, Outlet, useOutletContext, useParams } from 'react-router';
import { ApiError } from './api/client';
import type { AuditAction, Outcome } from './api/types';
import { useConnection } from './connection';
import { Button } from './parts/Button';
import { EmptyState } from './parts/EmptyState';
import { Screen } from './parts/Screen';
import { answersOf, score, shown } from './scoring';
import { refreshSoon, useSession } from './session';
import { isOpen } from './store/approval';
import { filesOf } from './store/audits';
import { bringBack } from './store/bringBack';
import { store, type LocalAnswer, type LocalAudit, type LocalFile } from './store/db';
import { useLive } from './store/live';

// Around the screens where an audit is done. An audit that is finished, or not on this phone, has only its
// report. Finishing it here leads to sending that first. One that was sent back comes from the server, on every phone
// of its auditor.
export function OpenAudit() {
  const id = useParams().id!;
  const { approvals } = useSession();
  const { offline } = useConnection();
  const audit = useLive(`audit ${id}`, async () => (await store().audits.get(id)) ?? null);
  // The audit that was open here.
  const [opened, setOpened] = useState('');
  const sentBack = audit ? audit.status === 'sent_back' : audit === null && approvals.some((one) => one.id === id && one.status === 'sent_back');
  const [problem, setProblem] = useState('');
  const [tries, setTries] = useState(0);
  useEffect(() => {
    if (!sentBack || offline) return;
    setProblem('');
    bringBack(id).catch((error: unknown) => {
      if (!(error instanceof ApiError)) throw error;
      // Finished on another phone in the meantime. The start-up data says so.
      if (error.status === 404) refreshSoon();
      setProblem(error.message);
    });
  }, [id, sentBack, offline, tries]);

  if (audit === undefined) return null;
  if (!audit && sentBack) {
    const why = offline ? 'You are offline. It opens as soon as there is a connection.' : problem;
    return (
      <Screen title="Audit" back={{ to: '/', label: 'Back to Today' }}>
        {why ? (
          <EmptyState title={<h2>This audit is not on this phone yet</h2>} action={!offline && <Button onClick={() => setTries(tries + 1)}>Try again</Button>}>
            {why}
          </EmptyState>
        ) : (
          <p role="status" className="p-4 text-secondary">
            Loading the audit
          </p>
        )}
      </Screen>
    );
  }
  if (audit && isOpen(audit) && opened !== id) setOpened(id);
  if (audit && !isOpen(audit) && opened === id) return <Navigate to={`/audits/${id}/send`} state={{ finished: true }} replace />;
  if (!audit || !isOpen(audit)) return <Navigate to={`/audits/${id}/report`} replace />;
  // A screen starts again when something from another phone took the place of what it shows.
  return <Outlet key={`${id} ${audit.changedAt}`} context={audit} />;
}

export function useOpenAudit(): LocalAudit {
  return useOutletContext<LocalAudit>();
}

// What has been filled in, both by the id of the question.
export type Work = {
  answers: ReadonlyMap<string, LocalAnswer>;
  actions: ReadonlyMap<string, AuditAction>;
  files: ReadonlyMap<string, LocalFile[]>;
  // The questions that have a photo.
  photos: ReadonlySet<string>;
  outcome: Outcome;
  // The questions that are asked with these answers. What the others have is kept, and nothing shows it.
  shown: ReadonlySet<string>;
};

export function useWork({ id, content }: LocalAudit): Work | undefined {
  return useLive(`work ${id}`, async () => {
    const [answers, actions, files] = await Promise.all([
      store().answers.where({ auditId: id }).toArray(),
      store().actions.where({ auditId: id }).toArray(),
      filesOf(id),
    ]);
    const byQuestion = new Map<string, LocalFile[]>();
    for (const file of files) byQuestion.set(file.questionId, [...(byQuestion.get(file.questionId) ?? []), file]);
    const values = answersOf(answers);
    return {
      answers: new Map(answers.map((answer) => [answer.questionId, answer])),
      actions: new Map(actions.map((action) => [action.questionId, action])),
      files: byQuestion,
      photos: new Set(files.filter(({ kind }) => kind === 'photo').map(({ questionId }) => questionId)),
      outcome: score(content, values),
      shown: shown(content, values),
    };
  });
}
