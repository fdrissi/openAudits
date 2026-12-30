import { useState } from 'react';
import { ask } from '../api/client';
import { newId } from '../ids';
import { useObjectUrl } from '../objectUrl';
import { hash } from '../scaling';
import { Button } from './Button';
import { CompanyMark } from './CompanyMark';
import { FileButton } from './FileButton';
import { Mark } from './Mark';

// A logo in a form. bytes is there when it was chosen just now and the server does not have it.
export type Logo = { id: string; bytes: ArrayBuffer | null };

const largest = 150 * 1024;

// The logo goes first, because what it is for points to it.
export async function sendLogo({ id, bytes }: Logo): Promise<void> {
  if (bytes) await ask('PUT', `/api/setup/logos/${id}`, { bytes, headers: { 'X-Content-Sha256': await hash(bytes) } });
}

type Props = { label?: string; name: string; logo: Logo; hint: string; error: string | undefined; onChange: (logo: Logo) => void };

export function LogoField({ label = 'Logo', name, logo, hint, error, onChange }: Props) {
  const [problem, setProblem] = useState('');

  async function choose(file: File) {
    setProblem('');
    if (file.size > largest) return setProblem('This file is too large. Choose one of up to 150 KB.');
    try {
      (await createImageBitmap(file)).close();
    } catch {
      return setProblem('This is not a PNG or JPG that can be opened. Choose another file.');
    }
    onChange({ id: newId(), bytes: await file.arrayBuffer() });
  }

  return (
    <div role="group" aria-label={label} className="flex flex-col gap-2">
      <span className="font-medium">{label}</span>
      <div className="flex flex-wrap items-center gap-3">
        <LogoMark name={name} logo={logo} large />
        <FileButton name="Choose a logo" accept="image/png,image/jpeg" error={problem || error} onFile={(file) => void choose(file)}>
          {logo.id ? 'Choose another' : 'Choose a file'}
        </FileButton>
        {logo.id && (
          <Button
            look="text"
            className="-ml-2"
            onClick={() => {
              setProblem('');
              onChange({ id: '', bytes: null });
            }}
          >
            Remove logo
          </Button>
        )}
      </div>
      <p className="text-small text-secondary">{`PNG or JPG, up to 150 KB. ${hint}`}</p>
    </div>
  );
}

export function LogoMark({ logo, ...rest }: { name: string; logo: Logo; alt?: string; large?: boolean }) {
  const url = useObjectUrl(logo.bytes);
  return logo.bytes ? <Mark src={url} {...rest} /> : <CompanyMark logoId={logo.id} {...rest} />;
}
