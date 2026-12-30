// The line at the foot of every page and the words at its head, which only CSS can write there.
export function edges(foot: string, head: string): string {
  const quoted = Array.from(foot, (c) => (/[\p{L}\p{N} .,-]/u.test(c) ? c : `\\${c.codePointAt(0)!.toString(16)} `)).join('');
  const top = head && `@top-center { content: "${head}"; width: 100%; text-align: center; font-size: 11pt; font-weight: 600; color: var(--color-ink); background: var(--color-ground); border: 1px solid var(--color-hairline); margin: 4mm 0 } `;
  return `@page { ${top}@bottom-left { content: "${quoted}" } @bottom-right { content: "Page " counter(page) " of " counter(pages); white-space: nowrap } }`;
}
