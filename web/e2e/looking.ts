import type { Page } from '@playwright/test';

// What somebody needs who does not use a mouse, does not see the page, or needs larger text. Each function gives
// what is wrong on the page that is open, in words.

type Node = { ignored: boolean; role?: { value: string }; name?: { value: string }; properties?: { name: string; value: { value: unknown } }[]; backendDOMNodeId?: number };

const needsName = ['button', 'link', 'textbox', 'searchbox', 'combobox', 'checkbox', 'radio', 'switch', 'spinbutton', 'listbox', 'slider', 'menuitem', 'tab', 'image', 'img', 'dialog', 'Date', 'DateTime', 'InputTime', 'ColorWell'];

// The names that the browser gives to a screen reader.
export async function names(page: Page): Promise<string[]> {
  const wrong: string[] = [];
  const session = await page.context().newCDPSession(page);
  const { nodes } = (await session.send('Accessibility.getFullAXTree')) as { nodes: Node[] };
  for (const { ignored, role, name, backendDOMNodeId } of nodes) {
    if (ignored || !role || name?.value.trim() || !needsName.includes(role.value)) continue;
    const { outerHTML } = (await session.send('DOM.getOuterHTML', { backendNodeId: backendDOMNodeId })) as { outerHTML: string };
    wrong.push(`no name for a ${role.value}: ${outerHTML.slice(0, 200)}`);
  }
  await session.detach();
  const page_ = await page.evaluate(() => {
    const wrong: string[] = [];
    const count = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)].filter((one) => one.checkVisibility()).length;
    if (!document.title.trim()) wrong.push('the window has no title');
    if (!document.documentElement.lang) wrong.push('the page names no language');
    // The preview of a report has the title of the report in it.
    if (count('h1:not([role=group] *)') !== 1) wrong.push(`${count('h1')} headings of the first level`);
    if (count('main') !== 1) wrong.push(`${count('main')} main parts`);
    const ids = [...document.querySelectorAll('[id]')].map(({ id }) => id);
    for (const id of new Set(ids.filter((id, i) => ids.indexOf(id) !== i))) wrong.push(`the id ${id} twice`);
    for (const attribute of ['aria-labelledby', 'aria-describedby', 'for'])
      for (const one of document.querySelectorAll(`[${attribute}]`))
        for (const id of one.getAttribute(attribute)!.split(/\s+/)) if (id && !ids.includes(id)) wrong.push(`${attribute} leads to ${id}, which is not there`);
    return wrong;
  });
  return [...wrong, ...page_];
}

// Text against what is behind it, and the edge of each field against what is around it.
export const contrasts = (page: Page) =>
  page.evaluate(() => {
    type Colour = [number, number, number, number];
    const canvas = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
    const seen = new Map<string, Colour>();
    const colour = (text: string): Colour => {
      const known = seen.get(text);
      if (known) return known;
      canvas.clearRect(0, 0, 1, 1);
      canvas.fillStyle = text;
      canvas.fillRect(0, 0, 1, 1);
      const [r, g, b, a] = canvas.getImageData(0, 0, 1, 1).data;
      const made: Colour = [r!, g!, b!, a! / 255];
      seen.set(text, made);
      return made;
    };
    const over = ([r, g, b, a]: Colour, [x, y, z]: Colour): Colour => [r * a + x * (1 - a), g * a + y * (1 - a), b * a + z * (1 - a), 1];
    const light = ([r, g, b]: Colour) => {
      const [x, y, z] = [r, g, b].map((part) => (part / 255 <= 0.04045 ? part / 255 / 12.92 : ((part / 255 + 0.055) / 1.055) ** 2.4));
      return 0.2126 * x! + 0.7152 * y! + 0.0722 * z!;
    };
    const ratio = (a: Colour, b: Colour) => {
      const [x, y] = [light(a), light(b)].sort((x, y) => y - x);
      return (x! + 0.05) / (y! + 0.05);
    };
    const behind = (start: Element | null): Colour => {
      const layers: Colour[] = [];
      for (let one = start; one; one = one.parentElement) {
        const layer = colour(getComputedStyle(one).backgroundColor);
        if (layer[3] > 0) layers.push(layer);
        if (layer[3] === 1) break;
      }
      return layers.reduceRight((under, layer) => over(layer, under), [255, 255, 255, 1] as Colour);
    };
    const opacity = (start: Element | null) => {
      let all = 1;
      for (let one = start; one; one = one.parentElement) all *= Number(getComputedStyle(one).opacity);
      return all;
    };
    const wrong = new Set<string>();
    const look = (one: Element, text: string, given: string, needed: number, on: Colour) => {
      const [r, g, b, a] = colour(given);
      const found = ratio(over([r, g, b, a * opacity(one)], on), on);
      if (found < needed - 0.005) wrong.add(`${found.toFixed(2)} instead of ${needed} for "${text.slice(0, 40)}", ${given} on rgb(${on.slice(0, 3).map(Math.round).join(' ')})`);
    };
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    while (walker.nextNode()) {
      const text = walker.currentNode.textContent!.trim();
      const one = walker.currentNode.parentElement!;
      if (!text || one.closest('option, script, style, noscript') || !one.checkVisibility({ visibilityProperty: true })) continue;
      // What cannot be used now needs no contrast by the rule. Ours has it anyway.
      const { color, fill, fontSize, fontWeight } = getComputedStyle(one);
      const large = parseFloat(fontSize) >= 24 || (parseFloat(fontSize) >= 18.66 && Number(fontWeight) >= 700);
      look(one, text, one instanceof SVGElement ? fill : color, large ? 3 : 4.5, behind(one));
    }
    for (const one of document.querySelectorAll<HTMLElement>('input, select, textarea')) {
      if (!one.checkVisibility({ visibilityProperty: true, opacityProperty: true }) || one.offsetWidth < 4) continue;
      const { color, borderTopColor, borderTopWidth } = getComputedStyle(one);
      look(one, `the text in ${one.id || one.tagName}`, color, 4.5, behind(one));
      const { placeholder } = one as HTMLInputElement;
      if (placeholder) look(one, placeholder, getComputedStyle(one, '::placeholder').color, 4.5, behind(one));
      if (!(one as HTMLInputElement).disabled && parseFloat(borderTopWidth) > 0) look(one, `the edge of ${one.id || one.tagName}`, borderTopColor, 3, behind(one.parentElement));
    }
    return [...wrong];
  });

// Everything that can be used is reached with the Tab key, shows that it is, and is not under something else then.
export async function byKeyboard(page: Page): Promise<string[]> {
  await page.evaluate(() => {
    const reached = new Set<Element>();
    Object.assign(window, { reached });
    // Tab starts from the top of the page, or of the dialog that is open.
    (document.activeElement as HTMLElement | null)?.blur();
    getSelection()?.removeAllRanges();
  });
  const wrong = new Set<string>();
  // Tab goes on from what was pressed last, so it takes the end of the page and once more to have seen everything.
  // A dialog may have no end: there it is over when everything came a second time.
  let ends = 0;
  let again = 0;
  for (let i = 0; i < 1500 && ends < 2; i++) {
    await page.keyboard.press('Tab');
    const found = await page.evaluate(() => {
      const { reached } = window as unknown as { reached: Set<Element> };
      const one = document.activeElement;
      if (!one || one === document.body) return { end: true, wrong: '' };
      if (reached.has(one)) return { end: false, wrong: '', of: reached.size };
      reached.add(one);
      const what = one.outerHTML.slice(0, 160);
      const { outlineStyle, outlineWidth, outlineColor } = getComputedStyle(one);
      const shows = (at: Element | null | undefined) => {
        if (!at) return false;
        const { outlineStyle, outlineWidth } = getComputedStyle(at);
        return outlineStyle !== 'none' && parseFloat(outlineWidth) >= 2;
      };
      // A field that is drawn by the part around it or beside it shows it there.
      if (!shows(one) && !shows(one.nextElementSibling) && !shows(one.parentElement)) return { end: false, wrong: `no sign of the focus (${outlineStyle} ${outlineWidth} ${outlineColor}): ${what}` };
      const { left, top, right, bottom, width, height } = one.getBoundingClientRect();
      if (width < 4) return { end: false, wrong: '' };
      if (bottom <= 0 || top >= innerHeight || right <= 0 || left >= innerWidth) return { end: false, wrong: `outside of the screen while it has the focus: ${what}` };
      const [x, y] = [(Math.max(left, 0) + Math.min(right, innerWidth)) / 2, (Math.max(top, 0) + Math.min(bottom, innerHeight)) / 2];
      const points = [[x, y], [left + 6, y], [right - 6, y], [x, top + 6], [x, bottom - 6]] as const;
      const free = height > innerHeight || points.some(([x, y]) => {
        const at = document.elementFromPoint(x, y);
        return at && (one.contains(at) || at.contains(one) || one.closest('label')?.contains(at) || [...((one as HTMLInputElement).labels ?? [])].some((label) => label.contains(at)));
      });
      return { end: false, wrong: free ? '' : `under something else while it has the focus: ${what}` };
    });
    if (found.wrong) wrong.add(found.wrong);
    if (found.end) ends++;
    if (found.of && ++again > found.of) break;
  }
  const missed = await page.evaluate(() => {
    const { reached } = window as unknown as { reached: Set<Element> };
    const open = document.querySelector('dialog[open]') ?? document;
    return [...open.querySelectorAll<HTMLElement>('a[href], button, input, select, textarea, summary, [tabindex]')]
      .filter((one) => !reached.has(one) && one.checkVisibility({ visibilityProperty: true }) && !one.matches(':disabled, [tabindex="-1"]'))
      // Of a group of radio buttons one is reached, and the arrow keys go to the others.
      .filter((one) => !(one instanceof HTMLInputElement && one.type === 'radio' && [...reached].some((other) => other instanceof HTMLInputElement && other.name === one.name)))
      .map((one) => `not reached with the Tab key: ${one.outerHTML.slice(0, 160)}`);
  });
  return [...wrong, ...missed];
}

// Larger text, as somebody sets it in the browser, for every page that is opened after this.
export async function setText(page: Page, percent: number): Promise<void> {
  const session = await page.context().newCDPSession(page);
  await session.send('Page.setFontSizes', { fontSizes: { standard: (16 * percent) / 100 } });
}

// Nothing to scroll sideways, and no words cut off.
export const cutWords = (page: Page): Promise<string[]> =>
  page.evaluate(() => {
    const wrong = new Set<string>();
    const extra = document.documentElement.scrollWidth - document.documentElement.clientWidth;
    if (extra > 0) wrong.add(`${extra} pixels wider than the screen`);
    const root = document.querySelector('dialog[open]') ?? document.body;
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    while (walker.nextNode()) {
      const text = walker.currentNode.textContent!.trim();
      const one = walker.currentNode.parentElement!;
      const { whiteSpace } = getComputedStyle(one);
      if (!text || one.closest('option, script, style, svg') || !one.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
      const range = document.createRange();
      range.selectNodeContents(walker.currentNode);
      const rects = [...range.getClientRects()].filter(({ width }) => width > 0);
      const box = { left: Math.min(...rects.map((r) => r.left)), right: Math.max(...rects.map((r) => r.right)), top: Math.min(...rects.map((r) => r.top)), bottom: Math.max(...rects.map((r) => r.bottom)) };
      for (let around: HTMLElement | null = one; around && around !== document.body; around = around.parentElement) {
        const { overflowX, overflowY, display, position, borderTopWidth, borderRightWidth, textOverflow, webkitLineClamp } = getComputedStyle(around);
        const its = around.getBoundingClientRect();
        // Only for a screen reader.
        if (its.width <= 1 && its.height <= 1) break;
        if (display.startsWith('inline') && display === 'inline') continue;
        const cuts = overflowX !== 'visible' || overflowY !== 'visible';
        const edged = parseFloat(borderTopWidth) > 0 && parseFloat(borderRightWidth) > 0;
        const scrollsX = /auto|scroll/.test(overflowX) && around.scrollWidth > around.clientWidth;
        const scrollsY = /auto|scroll/.test(overflowY);
        if (cuts || edged || around === one) {
          const wide = Math.max(its.left - box.left, box.right - its.right);
          const high = Math.max(its.top - box.top, box.bottom - its.bottom);
          // A space at the end of a line may hang out.
          if (wide > (whiteSpace === 'pre-wrap' ? 6 : 2) && !scrollsX) wrong.add(`"${text.slice(0, 40)}" is ${Math.round(wide)} pixels wider than its box: ${around.outerHTML.slice(0, 140)}`);
          // The space above and below the letters may stand out.
          if (high > 6 && !scrollsY) wrong.add(`"${text.slice(0, 40)}" is ${Math.round(high)} pixels higher than its box: ${around.outerHTML.slice(0, 140)}`);
        }
        // What is shortened with dots here is not wider for the boxes around it.
        if (scrollsX || scrollsY || position === 'fixed' || textOverflow === 'ellipsis' || webkitLineClamp !== 'none') break;
      }
    }
    // A field shows its value on one line. A date or a time needs the room it has when nothing holds it back, less the space
    // before its button. What is chosen from a list needs that of its words, unless it has the whole row and cannot get more:
    // it is then shortened with dots, and whole in the list.
    const fields = [...root.querySelectorAll<HTMLElement>('input, select')].filter((field) => field.checkVisibility({ visibilityProperty: true }));
    const shares = (field: Element) => {
      const its = field.getBoundingClientRect();
      const form = field.closest('form, [role=group], section, main, dialog');
      return fields.some((other) => {
        const { top, bottom } = other.getBoundingClientRect();
        return other !== field && form?.contains(other) && top < its.bottom && bottom > its.top;
      });
    };
    for (const field of root.querySelectorAll<HTMLInputElement | HTMLSelectElement>('input[type=date], input[type=time], select')) {
      if (!fields.includes(field) || (field instanceof HTMLSelectElement && !shares(field))) continue;
      const name = field.labels?.[0]?.textContent ?? field.ariaLabel ?? field.id;
      let needs = 0;
      if (field instanceof HTMLSelectElement) {
        const look = getComputedStyle(field);
        const pen = document.createElement('canvas').getContext('2d')!;
        pen.font = look.font;
        needs = pen.measureText(field.selectedOptions[0]?.text ?? '').width + parseFloat(look.paddingLeft) + parseFloat(look.paddingRight);
      } else {
        const before = field.style.width;
        field.style.width = 'max-content';
        needs = field.getBoundingClientRect().width - 24;
        field.style.width = before;
      }
      const extra = Math.round(needs - field.getBoundingClientRect().width);
      if (extra > 2) wrong.add(`"${name}" is ${extra} pixels narrower than its value`);
    }
    for (const box of document.querySelectorAll<HTMLElement>('main')) {
      if (box.checkVisibility() && box.clientHeight < 160) wrong.add(`only ${box.clientHeight} pixels are left to read the page in`);
    }
    return [...wrong];
  });
