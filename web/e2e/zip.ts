import { crc32, inflateRawSync } from 'node:zlib';
import { readFileSync } from 'node:fs';

// Opens a zip file again, by the list at its end. A file that is not whole stops the test.
export function openZip(path: string) {
  const zip = readFileSync(path);
  const end = zip.lastIndexOf(Buffer.from('PK\x05\x06', 'latin1'));
  const files = new Map<string, Buffer>();
  for (let at = zip.readUInt32LE(end + 16), left = zip.readUInt16LE(end + 10); left > 0; left--) {
    const [size, name, extra, comment] = [zip.readUInt32LE(at + 20), zip.readUInt16LE(at + 28), zip.readUInt16LE(at + 30), zip.readUInt16LE(at + 32)];
    const local = zip.readUInt32LE(at + 42);
    const start = local + 30 + zip.readUInt16LE(local + 26) + zip.readUInt16LE(local + 28);
    const bytes = zip.subarray(start, start + size);
    const content = zip.readUInt16LE(at + 10) === 0 ? bytes : inflateRawSync(bytes);
    const called = zip.toString('utf8', at + 46, at + 46 + name);
    if (crc32(content) !== zip.readUInt32LE(at + 16)) throw new Error(`${called} is not whole.`);
    files.set(called, content);
    at += 46 + name + extra + comment;
  }
  return { names: [...files.keys()], read: (name: string) => files.get(name)! };
}

const plain = (text: string) => text.replaceAll('&lt;', '<').replaceAll('&gt;', '>').replaceAll('&#34;', '"').replaceAll('&#39;', "'").replaceAll('&amp;', '&');

// The rows of one sheet of an Excel file, the first one if nothing is said: texts as they are, and figures as numbers.
export function sheetRows(path: string, sheet = 1): (string | number)[][] {
  const xml = openZip(path).read(`xl/worksheets/sheet${sheet}.xml`).toString('utf8');
  return [...xml.matchAll(/<row [^>]*>(.*?)<\/row>/gs)].map(([, row]) => {
    const cells: (string | number)[] = [];
    for (const [, about, cell = ''] of row!.matchAll(/<c ([^>]*?)(?:\/>|>(.*?)<\/c>)/gs)) {
      // One with nothing in it can be left out of the file.
      const place = [.../r="([A-Z]+)/.exec(about!)![1]!].reduce((sum, letter) => sum * 26 + letter.charCodeAt(0) - 64, 0);
      while (cells.length < place - 1) cells.push('');
      const value = /<v>(.*?)<\/v>/.exec(cell)?.[1];
      cells.push(about!.includes('inlineStr') ? plain(/<t[^>]*>(.*?)<\/t>/s.exec(cell)?.[1] ?? '') : value === undefined ? '' : Number(value));
    }
    return cells;
  });
}
