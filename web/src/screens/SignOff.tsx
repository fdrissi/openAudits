import { useEffect, useState } from 'react';
import { useConnection } from '../connection';
import { dayInWords, timeAt } from '../dates';
import { fieldsOf } from '../fields';
import { useOpenAudit, useWork, type Work } from '../openAudit';
import { Button } from '../parts/Button';
import { useExtraFields } from '../parts/ExtraFields';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { Critical, Result, SectionTable } from '../parts/Result';
import { Screen } from '../parts/Screen';
import { SentBack } from '../parts/SentBack';
import { SignatureBox, signed } from '../parts/SignatureBox';
import { TextArea } from '../parts/TextArea';
import { SignedOut } from '../parts/Unsent';
import { judge } from '../scoring';
import { useSession } from '../session';
import { saveSignOff } from '../store/audits';
import type { LocalAudit } from '../store/db';
import { characters, maxText, validStrokes } from '../validation';
import { numbered } from '../wording';

export function SignOff() {
  const audit = useOpenAudit();
  const work = useWork(audit);
  return work && <Form audit={audit} work={work} />;
}

function Form({ audit, work: { answers, outcome, shown } }: { audit: LocalAudit; work: Work }) {
  const { id, content, checklistName, site, auditor, signature } = audit;
  const { offline } = useConnection();
  const { me, extraFields } = useSession();
  const [summary, setSummary] = useState(audit.summary);
  const failed = numbered(content).filter(({ question }) => shown.has(question.id) && judge(question, answers.get(question.id)?.value).how === 'failed');
  const ready = signed(signature);
  const extra = useExtraFields(fieldsOf(audit, extraFields), (fields) => void saveSignOff(id, { fields }));

  // Their saved signature is filled in once. Nobody signs for somebody else.
  const offer = !signature && !audit.signatureOffered && auditor.id === me.id && validStrokes(me.signature);
  useEffect(() => {
    if (offer) void saveSignOff(id, { signature: { strokes: me.signature, name: auditor.name, signedAt: new Date().toISOString() }, signatureOffered: true });
  }, [offer]);

  return (
    <Screen
      title="Sign off"
      detail={`${checklistName}, ${site.name}`}
      back={{ to: `/audits/${id}`, label: 'Back to the audit' }}
      footer={
        <>
          {offline && (
            <p className="flex gap-2 text-small text-secondary">
              <Icon name="offline" />
              You are offline. Everything is saved on this phone.
            </p>
          )}
          {ready && extra.right ? (
            <LinkButton to={`/audits/${id}/review`}>Continue to review</LinkButton>
          ) : (
            <Button disabled={!ready} onClick={extra.check}>
              {ready ? 'Continue to review' : 'Sign to continue'}
            </Button>
          )}
        </>
      }
    >
      <SignedOut />
      <SentBack audit={audit} />
      <div className="flex flex-col gap-6 pb-4">
        <div className="border-b border-hairline bg-surface px-4 [&_tbody>tr:last-child]:border-b-0">
          <div className="border-b border-hairline py-4">
            <Result content={content} outcome={outcome} asked={shown.size} />
          </div>
          <SectionTable content={content} outcome={outcome} />
        </div>
        {failed.length > 0 && (
          <section>
            <h2 className="px-4 pb-2 text-section font-semibold">What failed</h2>
            <ul className="border-y border-hairline bg-surface">
              {failed.map(({ number, question }) => (
                <li key={question.id} className="flex gap-2 border-t border-hairline px-4 py-3 first:border-t-0">
                  <span className="min-w-6 shrink-0 text-secondary">{number}</span>
                  <div className="min-w-0 break-words">
                    <p className="font-semibold">{question.text}</p>
                    {question.critical && outcome.critical.includes(question.id) && <Critical />}
                    <p className="text-small text-secondary">{answers.get(question.id)?.comment || 'No comment'}</p>
                  </div>
                </li>
              ))}
            </ul>
          </section>
        )}
        {extra.fields && (
          <section className="px-4">
            <h2 className="pb-2 text-section font-semibold">About this audit</h2>
            {extra.fields}
          </section>
        )}
        <div className="px-4">
          <TextArea
            label="Summary note"
            rows={3}
            maxLength={maxText}
            value={summary}
            onChange={(next) => {
              setSummary(next);
              void saveSignOff(id, { summary: next });
            }}
          />
          <p className="mt-1 text-right text-small text-secondary">{`${characters(summary).toLocaleString('en-GB')} of ${maxText.toLocaleString('en-GB')} characters`}</p>
        </div>
        <SignatureBox
          signature={signature}
          signer={auditor.name}
          required
          note={({ name, signedAt }) => `${name}. ${dayInWords(new Date(signedAt), site.timeZone, true)}, ${timeAt(new Date(signedAt), site.timeZone)}`}
          onSign={(signature) => void saveSignOff(id, { signature })}
        />
      </div>
    </Screen>
  );
}
