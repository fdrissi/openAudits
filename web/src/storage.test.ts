import { expect, it } from 'vitest';
import { cleanStorage, endpointFor, presets, providerName, refusalNote, storageProblems } from './storage';
import { sizeText } from './wording';

// What the documentation of each provider says, with the pages in storage.ts.
const documented = {
  amazon: { region: 'eu-central-1', endpoint: 'https://s3.eu-central-1.amazonaws.com', pathStyle: false },
  backblaze: { region: 'us-east-005', endpoint: 'https://s3.us-east-005.backblazeb2.com', pathStyle: false },
  wasabi: { region: 'eu-central-1', endpoint: 'https://s3.eu-central-1.wasabisys.com', pathStyle: true },
  cloudflare: { region: 'auto', endpoint: 'https://<account ID>.r2.cloudflarestorage.com', pathStyle: false },
  digitalocean: { region: 'us-east-1', endpoint: 'https://fra1.digitaloceanspaces.com', pathStyle: false },
  minio: { region: 'us-east-1', endpoint: 'http://127.0.0.1:9000', pathStyle: true },
  other: { region: '', endpoint: 'https://s3.example.com', pathStyle: false },
};

it('gives each provider the endpoint, region and path style of its documentation', () => {
  expect(presets.map(({ provider }) => provider).toSorted()).toEqual(Object.keys(documented).toSorted());
  for (const preset of presets) {
    const { region, endpoint, pathStyle } = documented[preset.provider];
    expect(preset, preset.name).toMatchObject({ region, example: endpoint, pathStyle });
    expect(endpointFor(preset, region), preset.name).toBe(preset.endpoint ? endpoint : '');
    expect(endpointFor(preset, ''), preset.name).toBe('');
    expect(preset.where, preset.name).toMatch(/\.$/);
    const storage = cleanStorage({
      provider: preset.provider, name: '', endpoint: endpoint.replace('<account ID>', '0123abcd'), region: region || 'eu-1', bucket: 'audit-photos', folder: '', pathStyle, keyId: 'made-up', secret: 'made-up',
    });
    expect(storageProblems(storage, false), preset.name).toEqual({});
  }
  expect(endpointFor(presets[0]!, ' EU-West-2 ')).toBe('https://s3.eu-west-2.amazonaws.com');
  const help = Object.fromEntries(presets.map(({ provider, where, mind }) => [provider, `${where} ${mind ?? ''}`]));
  expect(help.backblaze).toContain('The master app key does not work.');
  expect(help.backblaze).toContain('can stay in the bucket until a lifecycle rule deletes it');
  expect(help.cloudflare).toContain('https://<account ID>.eu.r2.cloudflarestorage.com');
  expect(providerName('local')).toBe('This computer');
});

it('says under the form only what the marked fields do not say', () => {
  const wrong = 'The key ID or the secret key is wrong.';
  const away = 'There is no answer from this address.';
  expect(refusalNote(`Writing a file did not work. ${wrong}`, { secret: wrong }, ['keyId', 'secret'])).toBe('Writing a file did not work. Look at the marked field.');
  expect(refusalNote(wrong, { secret: wrong }, ['keyId', 'secret'])).toBe('Look at the marked field.');
  expect(refusalNote(wrong, { secret: wrong, keyId: 'Type the key ID.' }, ['keyId', 'secret'])).toBe('Look at the marked fields.');
  // The mail form, where the server says the same in the message and under the field.
  const again = 'Type the password again, because the server, the port or the user name has changed.';
  expect(refusalNote(again, { password: again }, ['host', 'port', 'password'])).toBe('Look at the marked field.');
  // Nothing is marked, or it is a field that this form does not have.
  expect(refusalNote(`Writing a file did not work. ${away}`, {}, ['endpoint'])).toBe(`Writing a file did not work. ${away}`);
  expect(refusalNote(`Writing a file did not work. ${away}`, { endpoint: away }, ['keyId', 'secret'])).toBe(`Writing a file did not work. ${away}`);
});

it('writes a size in the unit that fits', () => {
  expect([300, 340_000, 2_500_000, 12_340_000_000].map(sizeText)).toEqual(['1 KB', '340 KB', '2.5 MB', '12.3 GB']);
});
