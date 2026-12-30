import { inflateSync } from 'node:zlib';

// The text of a PDF made by Chrome, page by page. It reads only what Chrome writes: plain objects, deflated
// streams, and fonts with a table from their codes to letters.
export const pdfText = (data: Buffer): string[] => pdfPages(data).map(({ text }) => text);

// The same, with how many pictures each page has.
export function pdfPages(data: Buffer): { text: string; pictures: number }[] {
  const file = data.toString('latin1');
  const objects = new Map<string, { head: string; stream: () => string }>();
  for (const { 1: id, 2: rest, index } of file.matchAll(/(?:^|\n)(\d+) 0 obj\s*([\s\S]*?)(?=stream\r?\n|endobj)/g)) {
    const head = rest!;
    objects.set(id!, {
      head,
      stream: () => {
        const start = file.indexOf('stream', index + head.length) + 'stream'.length;
        const from = file[start] === '\r' ? start + 2 : start + 1;
        const length = Number(/\/Length (\d+)/.exec(head)?.[1]);
        const bytes = data.subarray(from, from + length);
        return (head.includes('/FlateDecode') ? inflateSync(bytes) : bytes).toString('latin1');
      },
    });
  }
  const object = (id: string) => objects.get(id) ?? { head: '', stream: () => '' };
  const fontsOf = (page: string) => /\/Font <<([^>]*)>>/.exec(page)?.[1] ?? '';

  const letters = new Map<string, Map<string, string>>();
  const lettersOf = (font: string) => {
    let map = letters.get(font);
    if (!map) {
      const table = /\/ToUnicode (\d+) 0 R/.exec(object(font).head)?.[1];
      letters.set(font, (map = table ? readTable(object(table).stream()) : new Map()));
    }
    return map;
  };

  const pages: { text: string; pictures: number }[] = [];
  const visit = (id: string) => {
    const { head } = object(id);
    if (/\/Type\s*\/Pages/.test(head)) {
      for (const [, kid] of /\/Kids\s*\[([^\]]*)\]/.exec(head)![1]!.matchAll(/(\d+) 0 R/g)) visit(kid!);
      return;
    }
    const fonts = new Map([...fontsOf(head).matchAll(/\/(\w+) (\d+) 0 R/g)].map(([, name, font]) => [name!, font!]));
    const contents = /\/Contents \[?\s*(\d+) 0 R/.exec(head)![1]!;
    const content = object(contents).stream();
    pages.push({ text: readContent(content, (font) => lettersOf(fonts.get(font) ?? '')), pictures: content.match(/\/\w+ Do\b/g)?.length ?? 0 });
  };
  visit(/\/Pages (\d+) 0 R/.exec(file)![1]!);
  return pages;
}

function unicode(hex: string): string {
  return Buffer.from(hex, 'hex').swap16().toString('utf16le');
}

function readTable(table: string): Map<string, string> {
  const map = new Map<string, string>();
  for (const [, block] of table.matchAll(/beginbfchar([\s\S]*?)endbfchar/g)) {
    for (const [, code, text] of block!.matchAll(/<(\w+)>\s*<(\w+)>/g)) map.set(code!.toUpperCase(), unicode(text!));
  }
  for (const [, block] of table.matchAll(/beginbfrange([\s\S]*?)endbfrange/g)) {
    for (const [, from, to, text] of block!.matchAll(/<(\w+)>\s*<(\w+)>\s*<(\w+)>/g)) {
      const first = parseInt(from!, 16);
      for (let code = first; code <= parseInt(to!, 16); code++) {
        const letter = (parseInt(text!, 16) + code - first).toString(16).padStart(4, '0');
        map.set(code.toString(16).toUpperCase().padStart(from!.length, '0'), unicode(letter));
      }
    }
  }
  return map;
}

// Chrome puts every letter in its own place, so a new line or a wide gap is what parts two texts. The spaces
// inside a text are letters too.
function readContent(content: string, lettersOf: (font: string) => Map<string, string>): string {
  let map = new Map<string, string>();
  let size = 0;
  let x = 0;
  let y = 0;
  let last = { x: 0, y: 0 };
  let text = '';
  const number = '(-?[\\d.]+)';
  const parts = new RegExp(`/(\\w+) ${number} Tf|(?:${number} ){4}${number} ${number} Tm|${number} ${number} Td|((?:\\[[^\\]]*\\]|<\\w*>) ?T[jJ])`, 'g');
  for (const [, font, fontSize, , tx, ty, dx, dy, shown] of content.matchAll(parts)) {
    if (font) {
      map = lettersOf(font);
      size = Number(fontSize);
    } else if (tx) {
      x = Number(tx);
      y = Number(ty);
    } else if (dx) {
      x += Number(dx);
      y -= Number(dy);
    } else {
      if (Math.abs(y - last.y) > 1 || Math.abs(x - last.x) > 1.5 * size) text += ' ';
      const codes = [...shown!.matchAll(/<(\w*)>/g)].map(([, hex]) => hex!).join('');
      text += (codes.match(/.{4}/g) ?? []).map((code) => map.get(code.toUpperCase()) ?? '?').join('');
      last = { x, y };
    }
  }
  return text.replace(/\s+/g, ' ').trim();
}
