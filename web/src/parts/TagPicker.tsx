import type { TagCategoryRow, TagUse } from '../api/types';
import { Choice } from './Choice';

type Props = { categories: TagCategoryRow[]; use: TagUse; chosen: string[]; onChange: (tagIds: string[]) => void };

// The tags that a site or a person can have, by category.
export function TagPicker({ categories, use, chosen, onChange }: Props) {
  const groups = categories
    .filter(({ active, shownOn }) => active && shownOn === use)
    .map((category) => ({ ...category, tags: category.tags.filter(({ archived }) => !archived) }))
    .filter(({ tags }) => tags.length > 0);
  const usable = new Set(groups.flatMap(({ tags }) => tags).map(({ id }) => id));
  const kept = categories.flatMap(({ tags }) => tags).filter(({ id }) => chosen.includes(id) && !usable.has(id));
  return (
    <>
      {groups.length === 0 && <p className="-mt-2 text-small text-secondary">{`There are no tags for ${use} yet. Add them under Sites, Tags.`}</p>}
      {groups.map(({ id, name, tags }) => (
        <div key={id} role="group" aria-label={name} className="flex flex-col gap-2">
          <span className="font-medium">{name}</span>
          <div className="flex flex-wrap gap-2">
            {tags.map((tag) => {
              const here = chosen.includes(tag.id);
              return (
                <Choice key={tag.id} chosen={here} onChoose={() => onChange(here ? chosen.filter((other) => other !== tag.id) : [...chosen, tag.id])}>
                  {tag.name}
                </Choice>
              );
            })}
          </div>
        </div>
      ))}
      {kept.length > 0 && <p className="text-small text-secondary">{`Archived, and still here: ${kept.map(({ name }) => name).join(', ')}.`}</p>}
    </>
  );
}
