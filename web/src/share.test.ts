import { expect, test } from 'vitest';
import { nameIn } from './share';

test('reads the name that the server gives a file', () => {
  expect(nameIn('attachment; filename="Opening checks, Harbour Street, 2027-01-11.pdf"')).toBe('Opening checks, Harbour Street, 2027-01-11.pdf');
  expect(nameIn(String.raw`attachment; filename="The \"old\" bar.pdf"`)).toBe('The "old" bar.pdf');
  expect(nameIn("attachment; filename*=utf-8''Pr%C3%BCfung%20%221%22.pdf")).toBe('Prüfung "1".pdf');
  expect(nameIn('attachment; filename=Report.pdf')).toBe('Report.pdf');
  expect(nameIn('')).toBe('');
});
