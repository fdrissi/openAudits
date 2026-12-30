type Props = { name: string; detail?: string | undefined; checked: boolean; disabled?: boolean; onChange: (checked: boolean) => void };

// Something to switch on or off, over the full width.
export function CheckRow({ name, detail, checked, disabled = false, onChange }: Props) {
  return (
    <label className="flex min-h-14 cursor-pointer items-center justify-between gap-3 border-b border-hairline px-4 py-2">
      <span className="min-w-0">
        <span className="block font-semibold break-words">{name}</span>
        {detail && <span className="block text-small break-words text-secondary">{detail}</span>}
      </span>
      <input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} className="size-6 shrink-0 accent-edge" />
    </label>
  );
}
