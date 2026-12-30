// The list of the browser. It leaves out names that mean the same as another one, such as UTC, so own is added.
export function timeZones(own: string): string[] {
  return [...new Set([own, ...Intl.supportedValuesOf('timeZone')])].sort();
}

export const zoneText = (zone: string) => zone.replaceAll('_', ' ');

export const ownZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;
