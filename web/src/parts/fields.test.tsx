import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { SelectField } from './SelectField';
import { TextField } from './TextField';

const ignore = () => {};
const options = [{ value: 'a', label: 'Harbour Street Warehouse' }];

const fields = {
  TextField: (error?: string) => renderToStaticMarkup(<TextField label="Name" required value="" error={error} onChange={ignore} />),
  SelectField: (error?: string) => renderToStaticMarkup(<SelectField label="Name" required value="a" options={options} error={error} onChange={ignore} />),
};

// The value of an attribute on the control itself, or undefined when it is not there.
const attribute = (html: string, name: string) => /<(?:input|select)[^>]*>/.exec(html)?.[0].match(new RegExp(` ${name}="([^"]*)"`))?.[1];

describe.each(Object.entries(fields))('%s', (_, render) => {
  it('ties the label to the control', () => {
    const html = render();
    expect(attribute(html, 'id')).toBeTruthy();
    expect(html).toContain(`<label for="${attribute(html, 'id')}"`);
  });

  it('is plain without an error, with an empty place that will announce one', () => {
    const html = render();
    expect(attribute(html, 'aria-invalid')).toBeUndefined();
    expect(attribute(html, 'aria-describedby')).toBeUndefined();
    expect(html).toMatch(/aria-live="polite"[^>]*><\/div>/);
  });

  it('shows an error beside the control and ties it to the control', () => {
    const html = render('Enter a name');
    expect(attribute(html, 'aria-invalid')).toBe('true');
    const id = attribute(html, 'aria-describedby');
    expect(html).toMatch(new RegExp(`id="${id}" aria-live="polite"[^>]*><p[^>]*>Enter a name</p>`));
  });

  it('says that it is required', () => expect(attribute(render(), 'aria-required')).toBe('true'));
});
