import { useEffect, useRef, useState } from 'react';
import { ApiError, request } from '../api/client';
import type { Download, DownloadRequest } from '../api/types';
import { useConnection } from '../connection';
import { newId } from '../ids';
import { contentsText, pieceOf, untilText } from '../reports';
import { useSession } from '../session';
import { download } from '../share';
import { counted } from '../setup';
import { sizeText } from '../wording';
import { Button } from './Button';
import { Icon } from './Icon';
import { LeftOutList } from './LeftOutList';
import { Notice } from './Notice';
import { Panel } from './Panel';
import { StatusText } from './StatusText';

const pause = 2_000;

// The files that the server makes for this person, also the ones that were asked for before the page was opened.
export function useDownloads() {
  const { offline } = useConnection();
  const [list, setList] = useState<Download[]>([]);
  const [problem, setProblem] = useState('');
  // The same question again, after an answer that never came, is the same file.
  const asked = useRef({ question: '', id: '' });
  const waits = list.some(({ status }) => status === 'waiting');

  async function call(work: () => Promise<unknown>): Promise<boolean> {
    try {
      await work();
      setProblem('');
      return true;
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
      return false;
    }
  }
  const load = async () => {
    try {
      setList(await request<Download[]>('GET', '/api/downloads'));
    } catch (error) {
      // The connection line says so, and it is asked again.
      if (!(error instanceof ApiError)) throw error;
    }
  };

  useEffect(() => {
    if (!offline) void load();
  }, [offline]);
  useEffect(() => {
    if (!waits || offline) return;
    const timer = setInterval(() => !document.hidden && void load(), pause);
    return () => clearInterval(timer);
  }, [waits, offline]);

  return {
    list,
    problem,
    ask: (body: DownloadRequest) =>
      call(async () => {
        const question = JSON.stringify(body);
        if (asked.current.question !== question) asked.current = { question, id: newId() };
        const made = await request<Download>('PUT', `/api/downloads/${asked.current.id}`, body);
        asked.current = { question: '', id: '' };
        setList((list) => [made, ...list.filter(({ id }) => id !== made.id)]);
      }),
    remove: (id: string) =>
      call(async () => {
        await request('DELETE', `/api/downloads/${id}`);
        setList((list) => list.filter((one) => one.id !== id));
      }),
  };
}

type Props = { downloads: ReturnType<typeof useDownloads> };

// Nothing while there are none.
export function Downloads({ downloads: { list, problem, remove } }: Props) {
  return (
    <>
      <Notice look="problem">{problem}</Notice>
      {list.length > 0 && (
        <Panel aria-label="Your files">
          <ul aria-live="polite">
            {list.map((one) => (
              <li key={one.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 border-t border-hairline py-2 pr-2 pl-4 first:border-t-0">
                <One download={one} onRemove={() => void remove(one.id)} />
              </li>
            ))}
          </ul>
        </Panel>
      )}
    </>
  );
}

function One({ download: one, onRemove }: { download: Download; onRemove: () => void }) {
  const { me } = useSession();
  const { id, kind, status, total, done, leftOut, problem, size, until } = one;
  const contents = contentsText(one);
  const piece = kind === 'export' ? '' : pieceOf[kind];
  const missing = `${leftOut.length.toLocaleString('en-GB')} could not be ${kind === 'photos' ? 'put in the file' : 'made'}:`;
  return (
    <>
      <div className="flex min-w-60 flex-1 flex-col gap-1 py-1">
        {status === 'waiting' && (
          <>
            <p className="font-medium">{`Making ${kind === 'photos' ? `a file with ${contents}` : piece ? contents : `the export with ${contents}`}`}</p>
            <p className="text-small text-secondary">
              {done > 0 ? `${done.toLocaleString('en-GB')} of ${total.toLocaleString('en-GB')} ready. ` : ''}
              You can leave this page meanwhile.
            </p>
          </>
        )}
        {status === 'ready' && (
          <>
            <p className="font-medium">{piece ? counted(total - leftOut.length, piece) + ' in one file' : `The export with ${contents}`}</p>
            <p className="text-small text-secondary">
              <StatusText status="pass">Ready</StatusText>
              {`, ${sizeText(size)}, until ${untilText(until, new Date(), me.timeZone)}`}
            </p>
            {piece && <LeftOutList title={missing} leftOut={leftOut} of={kind === 'photos' ? 'photo' : 'report'} />}
          </>
        )}
        {status === 'failed' && (
          <>
            <p className="font-medium">{piece ? contents : `The export with ${contents}`}</p>
            <StatusText status="fail">Not made</StatusText>
            <p className="text-small text-secondary">{problem}</p>
          </>
        )}
      </div>
      {status === 'ready' && (
        <Button look="secondary" onClick={() => download(`/api/downloads/${id}/file`)}>
          <Icon name="download" />
          Download
        </Button>
      )}
      <Button look="text" onClick={onRemove}>
        {status === 'waiting' ? 'Stop' : 'Remove'}
      </Button>
    </>
  );
}
