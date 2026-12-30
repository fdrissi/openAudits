import { useState } from 'react';
import type { Signature } from '../api/types';
import { validStrokes } from '../validation';
import { Button } from './Button';
import { SignaturePad, useStrokes } from './SignaturePad';
import { TextField } from './TextField';

// Says whether something is signed: drawn, or with a typed name.
export function signed(signature: Signature | null): signature is Signature {
  return signature !== null && (signature.strokes.length === 0 ? signature.name.trim() !== '' : validStrokes(signature.strokes));
}

type Props = {
  signature: Signature | null;
  // Who signs, for a drawn signature.
  signer: string;
  required: boolean;
  // Below the box once it is signed.
  note?: (signature: Signature) => string;
  onSign: (signature: Signature | null) => void;
};

// A signature: drawn with a finger, or a typed name in its place.
export function SignatureBox({ signature, signer, required, note, onSign }: Props) {
  const [typing, setTyping] = useState(signature?.strokes.length === 0);
  const [name, setName] = useState(typing ? (signature?.name ?? '') : '');
  const sign = (strokes: number[][][], name: string) => onSign({ strokes, name, signedAt: new Date().toISOString() });
  const drawn = useStrokes(signature?.strokes ?? [], (strokes) => (strokes.length > 0 ? sign(strokes, signer) : onSign(null)));

  function clear(typed: boolean) {
    setTyping(typed);
    setName('');
    drawn.clear();
  }

  return (
    <section aria-labelledby="signature" className="flex flex-col gap-2 px-4">
      <div className="flex max-w-[420px] items-center justify-between">
        <h2 id="signature" className="font-medium">
          {required ? 'Signature' : 'Signature, optional'}
          {required && (
            <span aria-hidden="true" className="text-fail">
              {' *'}
            </span>
          )}
        </h2>
        <Button look="text" className="-my-3 -mr-2" disabled={!signature && drawn.strokes.length === 0} onClick={() => clear(typing)}>
          Clear
        </Button>
      </div>
      {typing ? (
        <TextField
          label="Your full name, in place of a drawn signature"
          autoComplete="name"
          maxLength={200}
          value={name}
          onChange={(next) => {
            setName(next);
            sign([], next);
          }}
        />
      ) : (
        <SignaturePad label="Signature box" strokes={drawn.strokes} onStroke={drawn.add} />
      )}
      {note && signed(signature) && <p className="text-small text-secondary">{note(signature)}</p>}
      <Button look="text" className="-ml-2 self-start" onClick={() => clear(!typing)}>
        {typing ? 'Draw it instead' : 'Type your name instead'}
      </Button>
    </section>
  );
}
