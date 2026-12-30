import type { Delivery, Recipient, Send, SiteRecipient } from './api/types';

// The checklist of an audit can be gone from this phone. The email then starts from this.
const plain: Omit<Delivery, 'checklistId'> = {
  siteRecipients: true,
  to: [],
  cc: [],
  bcc: [],
  subject: '[checklist], [site], [date]: [score]',
  message: '',
  attachPdf: true,
  highlights: true,
  combined: true,
};

export function deliveryOf(deliveries: Delivery[] | undefined, checklistId: string): Delivery {
  return deliveries?.find((delivery) => delivery.checklistId === checklistId) ?? { ...plain, checklistId };
}

const kinds = ['to', 'cc', 'bcc'] as const;

// Who usually gets a report: the people of the site and those of the checklist, everybody once.
export function usualRecipients(delivery: Delivery, siteRecipients: SiteRecipient[], siteId: string): Recipient[] {
  const site = delivery.siteRecipients ? siteRecipients.filter((r) => r.siteId === siteId) : [];
  const all = kinds.flatMap((kind) => [...site.filter((r) => r.kind === kind).map(({ email }) => email), ...delivery[kind]].map((email) => ({ kind, email })));
  return all.filter(({ email }, i) => all.findIndex((other) => same(other.email, email)) === i);
}

// Those that a send did not reach and that no later one is for. Sending again is only for them. All sends of the
// audit are here, the newest first.
export function leftOver(send: Pick<Send, 'id' | 'recipients'>, all: Pick<Send, 'id' | 'recipients'>[]): Recipient[] {
  const later = all.slice(0, all.findIndex(({ id }) => id === send.id)).flatMap(({ recipients }) => recipients);
  return send.recipients.filter(({ status, email }) => status === 'failed' && !later.some((other) => same(other.email, email))).map(({ kind, email }) => ({ kind, email }));
}

export const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();
