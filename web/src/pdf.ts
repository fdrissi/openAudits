import { ask } from './api/client';

// How often to ask again when the server does not say.
const usualWait = 2;

// Waits until the server has made the PDF of a report, and says where it is. Nothing when nobody waits any more.
export async function pdfAddress(auditId: string, stopped: () => boolean): Promise<string> {
  const address = `/api/audits/${auditId}/report.pdf`;
  let response = await ask('GET', address);
  while (response.status === 202 && !stopped()) {
    await new Promise((done) => setTimeout(done, 1000 * (Number(response.headers.get('Retry-After')) || usualWait)));
    response = await ask('GET', address);
  }
  if (stopped()) return '';
  await response.body?.cancel();
  return address;
}
