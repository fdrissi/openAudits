// A zip file with its contents as they are: photos do not get smaller, and every computer opens it.

type Entry = { path: string; bytes: Uint8Array<ArrayBuffer> };

const table = Uint32Array.from({ length: 256 }, (_, n) => {
  let c = n;
  for (let i = 0; i < 8; i++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  return c;
});

export function crc32(bytes: Uint8Array): number {
  let crc = 0xffffffff;
  for (const byte of bytes) crc = table[(crc ^ byte) & 0xff]! ^ (crc >>> 8);
  return (crc ^ 0xffffffff) >>> 0;
}

export function zip(entries: Entry[], at: Date): Uint8Array<ArrayBuffer>[] {
  const parts: Uint8Array<ArrayBuffer>[] = [];
  const list: Uint8Array<ArrayBuffer>[] = [];
  const time = (at.getHours() << 11) | (at.getMinutes() << 5) | (at.getSeconds() >> 1);
  const day = ((at.getFullYear() - 1980) << 9) | ((at.getMonth() + 1) << 5) | at.getDate();
  let offset = 0;
  for (const { path, bytes } of entries) {
    const name = new TextEncoder().encode(path);
    // The same fields stand before the file and in the list at the end. 0x800 says that names are UTF-8.
    const fields = [...u16(20, 0x800, 0, time, day), ...u32(crc32(bytes), bytes.length, bytes.length), ...u16(name.length, 0)];
    const head = Uint8Array.from([...u32(0x04034b50), ...fields, ...name]);
    parts.push(head, bytes);
    // Made on Unix (3), as a plain file that its owner can write (0100644). Without it some programs read the names as DOS names.
    list.push(Uint8Array.from([...u32(0x02014b50), ...u16(0x314), ...fields, ...u16(0, 0, 0), ...u32(0x81a40000, offset), ...name]));
    offset += head.length + bytes.length;
  }
  const size = list.reduce((sum, { length }) => sum + length, 0);
  const end = Uint8Array.from([...u32(0x06054b50), ...u16(0, 0, list.length, list.length), ...u32(size, offset), ...u16(0)]);
  return [...parts, ...list, end];
}

const u16 = (...numbers: number[]) => numbers.flatMap((n) => [n & 0xff, (n >>> 8) & 0xff]);
const u32 = (...numbers: number[]) => numbers.flatMap((n) => [n & 0xff, (n >>> 8) & 0xff, (n >>> 16) & 0xff, n >>> 24]);
