import { useEffect, useRef, useState } from 'react';
import { ApiError, ask, longestFile } from '../api/client';
import { pdfAddress } from '../pdf';
import { download, fileOf, share, sharesFiles } from '../share';
import { Button, type Look } from './Button';
import { Icon } from './Icon';
import { Notice } from './Notice';

const example = new File([''], 'Report.pdf', { type: 'application/pdf' });

// Asks for the PDF of a finished audit and waits while the server makes it. A phone that can share files then gets
// it for its share sheet, which opens on a second tap: by then the first is too long ago. Elsewhere it is a download.
// version is that of the report on the page. The server can bring a newer one while a PDF is made or lies ready: then
// the tap still counts, and an older PDF does not.
export function SharePdf({ auditId, version, look }: { auditId: string; version: string } & Look) {
  const [making, setMaking] = useState(false);
  const [ready, setReady] = useState<{ file: File; version: string } | null>(null);
  const [problem, setProblem] = useState('');
  const gone = useRef(false);
  const newest = useRef(version);
  const file = ready?.version === version ? ready.file : null;

  useEffect(() => {
    gone.current = false;
    return () => {
      gone.current = true;
    };
  }, []);
  useEffect(() => {
    newest.current = version;
  }, [version]);

  async function make() {
    if (making) return;
    setMaking(true);
    setProblem('');
    try {
      let made: string;
      let file: File;
      do {
        made = newest.current;
        const address = await pdfAddress(auditId, () => gone.current);
        if (!address) return;
        if (!sharesFiles(example)) return download(address);
        file = await fileOf(await ask('GET', address, { time: longestFile }), example.name);
      } while (made !== newest.current);
      setReady({ file, version: made });
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    } finally {
      setMaking(false);
    }
  }

  async function shareIt(file: File) {
    if (!(await share(file))) download(`/api/audits/${auditId}/report.pdf`);
  }

  return (
    <>
      <Notice look={problem ? 'problem' : 'plain'}>{problem || (making && 'Making the PDF. This takes a few seconds.')}</Notice>
      <Button look={look} className="w-full max-w-[360px]" aria-disabled={making} onClick={() => (file ? shareIt(file) : make())}>
        <Icon name="share" />
        {file ? 'PDF ready, share it' : 'Share as PDF'}
      </Button>
    </>
  );
}
