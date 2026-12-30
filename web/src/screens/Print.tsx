import { useEffect, type ComponentProps } from 'react';
import { useLoaderData, type LoaderFunctionArgs } from 'react-router';
import { ask, read } from '../api/client';
import type { AuditReport, Mark as Drawn } from '../api/types';
import { copiesOf, logosOf, usualDesign } from '../design';
import { edges } from '../edges';
import { Mark } from '../parts/Mark';
import { Marks } from '../parts/Marks';
import { Photo } from '../parts/Picture';
import { ReportDocument, type Logo, type Picture } from '../parts/ReportDocument';
import { answersOf, judge } from '../scoring';
import { askedOf, askedText } from '../wording';

// missing names the photos that could not be read.
type Loaded = { report: AuditReport; Logo: Logo; Picture: Picture; missing: string[] };

// For all photos together. The server gives the whole page 3 minutes.
const longestPhotos = 90_000;

// The page that the server's own browser prints. The key to the audit is behind the # of the address, so that
// it never travels in an address, and it works once. With the audit comes the key to its photos.
export async function loadPrint({ params }: LoaderFunctionArgs): Promise<Loaded | null> {
  try {
    const response = await ask('GET', `/api/print/${params.id}`, { headers: { 'X-Print-Token': location.hash.slice(1) } });
    const report = await read<AuditReport>(response);
    const token = response.headers.get('X-Print-Token') ?? '';
    const [logos, addresses] = await Promise.all([
      Promise.all(logosOf(report).map(async (id) => [id, await load(`/api/print/${report.id}/logos/${id}`, token)] as const)).then((all) => new Map(all)),
      loadPhotos(report, token),
    ]);
    const Logo: Logo = ({ id, ...rest }) => <Mark src={logos.get(id) ?? null} {...rest} large />;
    const Picture = ({ copy, ...rest }: ComponentProps<Picture>) => {
      const src = addresses.get(`${rest.file.id} ${copy}`);
      return src ? <Photo {...rest} src={src} /> : <NoPhoto {...rest} />;
    };
    const missing = askedOf(report.content, answersOf(report.answers)).flatMap(({ question, number }) =>
      report.files
        .filter(({ kind, questionId }) => kind === 'photo' && questionId === question.id)
        .flatMap(({ id }, i) => (addresses.get(`${id} thumb`) === null || addresses.get(`${id} report`) === null ? [`photo ${i + 1} of question ${number}`] : [])),
    );
    return { report, Logo, Picture, missing };
  } catch {
    notPrinted();
    return null;
  }
}

// The server waits for this and logs that it did not work.
function notPrinted(): void {
  document.documentElement.dataset.print = 'failed';
}

// Every photo in the copies that the report shows of it. null stands for one that could not be read.
async function loadPhotos({ id, content, answers, files, design = usualDesign }: AuditReport, token: string): Promise<Map<string, string | null>> {
  const values = answersOf(answers);
  const failed = new Set(askedOf(content, values).flatMap(({ question }) => (judge(question, values[question.id]).how === 'failed' ? [question.id] : [])));
  const wanted = files
    .filter(({ kind }) => kind === 'photo')
    .flatMap((file) => {
      const { finding, answer } = copiesOf(design, failed.has(file.questionId));
      return [...new Set([finding, answer])].filter((copy) => copy !== null).map((copy) => `${file.id} ${copy}`);
    });
  return new Map(await Promise.all(wanted.map(async (key) => [key, await load(`/api/print/${id}/files/${key.replace(' ', '/')}`, token)] as const)));
}

// An address for one picture, or null when it could not be read.
async function load(path: string, token: string): Promise<string | null> {
  try {
    const response = await ask('GET', path, { headers: { 'X-Print-Token': token }, time: longestPhotos });
    return URL.createObjectURL(await response.blob());
  } catch {
    return null;
  }
}

function NoPhoto({ file: { width, height }, label, crop = false, className = '' }: Omit<ComponentProps<Picture>, 'copy'>) {
  return (
    <span
      className={`grid place-items-center border border-hairline bg-photo p-2 text-center text-small text-secondary ${className}`}
      style={crop ? undefined : { aspectRatio: width > 0 ? `${width} / ${height}` : '4 / 3' }}
    >
      {crop ? 'Not read' : `${label} could not be read`}
    </span>
  );
}

export function Print() {
  const loaded = useLoaderData<Loaded | null>();

  useEffect(() => {
    if (!loaded) return;
    const { report, missing } = loaded;
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(edges(`${report.company.name}. ${report.checklistName}, ${report.site.name}`, report.status === 'waiting' ? askedText() : ''));
    document.adoptedStyleSheets = [sheet];
    // Never a page with an empty frame.
    Promise.all([document.fonts.ready, ...Array.from(document.images, (image) => image.decode())]).then(() => {
      document.documentElement.dataset.print = missing.length > 0 ? 'gaps' : 'ready';
    }, notPrinted);
  }, [loaded]);

  if (!loaded) return null;
  const { report, Logo, Picture, missing } = loaded;
  return (
    <main>
      <title>{`${report.checklistName}, ${report.site.name}`}</title>
      <ReportDocument report={report} Logo={Logo} Picture={Picture} missing={missing} />
    </main>
  );
}

type Drawing = { width: number; height: number; marks: Drawn[] };

// What is drawn on a photo, by itself, for the copy that somebody downloads. The server's own browser takes a picture
// of it. All of it is behind the # of the address.
export async function loadMarks(): Promise<Drawing | null> {
  try {
    const drawing = JSON.parse(decodeURIComponent(location.hash.slice(1))) as Drawing;
    // The words are measured with it.
    await document.fonts.load("600 16px 'Public Sans'", drawing.marks.map(({ text }) => text).join(''));
    return drawing;
  } catch {
    notPrinted();
    return null;
  }
}

export function MarksAlone() {
  const drawing = useLoaderData<Drawing | null>();
  useEffect(() => {
    if (!drawing) return;
    // Nothing is behind it, not even the colour of a page.
    document.body.style.background = 'none';
    document.fonts.ready.then(() => {
      document.documentElement.dataset.print = 'ready';
    }, notPrinted);
  }, [drawing]);
  return drawing && <Marks {...drawing} />;
}
