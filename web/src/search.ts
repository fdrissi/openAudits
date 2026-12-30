// Finds rows by any part of their text, whatever the capitals. All the words typed must be there.
export function matches(query: string, ...texts: string[]): boolean {
  const text = texts.join('\n').toLowerCase();
  return query.toLowerCase().split(/\s+/).every((word) => text.includes(word));
}
