const hour = 3_600_000;

// The moment a clock at a place shows a time of a day. A time that is left out when the clocks go forward is the next
// one that is there, and of one that comes twice it is the first.
export function momentAt(day: string, clock: string, timeZone: string): Date {
  const wanted = Date.parse(`${day}T${clock}:00Z`);
  const shown = clockIn(timeZone);
  // What the clocks there differ from UTC before and after any change around that day.
  const [early, late] = [wanted - 24 * hour, wanted + 24 * hour].map((at) => wanted - (shown(at) - at)).sort((a, b) => a - b) as [number, number];
  if (shown(early) === wanted) return new Date(early);
  if (shown(late) === wanted) return new Date(late);
  // The change is between the two.
  let [before, after] = [early, late];
  while (after - before > 60_000) {
    const middle = before + Math.floor((after - before) / 120_000) * 60_000;
    if (shown(middle) < wanted) before = middle;
    else after = middle;
  }
  return new Date(after);
}

// What the clocks at a place show at a moment, as if they were in UTC.
function clockIn(timeZone: string): (at: number) => number {
  const format = new Intl.DateTimeFormat('en-GB', {
    timeZone,
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
    hour: 'numeric',
    minute: 'numeric',
    second: 'numeric',
    hourCycle: 'h23',
  });
  return (at) => {
    const part = Object.fromEntries(format.formatToParts(at).map(({ type, value }) => [type, Number(value)]));
    return Date.UTC(part.year!, part.month! - 1, part.day, part.hour, part.minute, part.second);
  };
}
