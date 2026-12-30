import { cn } from "cn";
import { Check, Plus, Trash2 } from "lucide-react";
import { RadioGroup } from "radix-ui";
import { z } from "zod";
import { FieldError, useFieldControl } from "@/components/form/field-layout";
import { globsFromText } from "@/components/settings/glob-field";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import type { Category } from "@/lib/api";
import { asCategoryColor, categoryBg, categoryColorLabels, categoryColors } from "@/lib/category-colors";

/**
 * A file category as the editor holds it: the globs stay text while they are
 * typed, one per line, so empty lines do not vanish under the cursor.
 */
export interface CategoryDraft {
  name: string;
  color: string;
  countsAsProgress: boolean;
  globs: string;
  /** Whether the user chose the colour or the switch; until then a new entry follows its name (see CategoryEditor). */
  colorChosen: boolean;
  switchChosen: boolean;
}

/** Stored categories as editor drafts. */
export function categoryDrafts(categories: Category[]): CategoryDraft[] {
  return categories.map((c) => ({ name: c.name, color: c.color, countsAsProgress: c.countsAsProgress, globs: c.globs.join("\n"), colorChosen: true, switchChosen: true }));
}

/** Editor drafts as the categories to save. */
export function categoriesFromDrafts(drafts: CategoryDraft[]): Category[] {
  return drafts.map((d) => ({ name: d.name.trim(), color: d.color, countsAsProgress: d.countsAsProgress, globs: globsFromText(d.globs) }));
}

/**
 * What is wrong with the drafts before they go to Go, which checks the same
 * and the globs' syntax too: a category without a name, or two with the
 * same name (ignoring case). Undefined when nothing is.
 */
export function categoryProblem(drafts: CategoryDraft[]): string | undefined {
  const seen = new Set<string>();
  for (const d of drafts) {
    const key = d.name.trim().toLowerCase();
    if (key === "") return "Every category needs a name.";
    if (seen.has(key)) return `The category "${d.name.trim()}" is listed twice; add its globs to one entry instead.`;
    seen.add(key);
  }
  return undefined;
}

/** The drafts as a form field's schema, reporting categoryProblem. */
export const categoryDraftsSchema = z
  .array(z.object({ name: z.string(), color: z.string(), countsAsProgress: z.boolean(), globs: z.string(), colorChosen: z.boolean(), switchChosen: z.boolean() }))
  .superRefine((drafts, ctx) => {
    const problem = categoryProblem(drafts);
    if (problem) ctx.addIssue({ code: "custom", message: problem });
  });

/**
 * The editor for one level's file categories (app-wide, a dashboard's or a
 * repo's): each category's name, colour, "Counts as progress" switch and
 * globs, plus adding and removing categories. `description` says how this
 * level adds to the others. `broader` are the categories of the broader
 * levels, the most specific first: a new entry with the name of one takes over
 * its colour and switch until the user changes them, because this level's
 * would otherwise replace them. Laid out with container queries, so it fits the
 * settings card, the dashboard sheet and the repo settings page alike. A field
 * component of useAppForm.
 */
export function CategoryEditor({
  label,
  description,
  broader = [],
}: {
  label: string;
  description: string;
  broader?: Category[];
}) {
  const { field, error, control } = useFieldControl<CategoryDraft[]>(true);
  const { id } = control;
  const { value } = field.state;
  const { handleChange: onChange, handleBlur: onBlur } = field;
  const update = (i: number, patch: Partial<CategoryDraft>) => onChange(value.map((d, j) => (j === i ? { ...d, ...patch } : d)));
  const freeColor = (others: CategoryDraft[]) => {
    const used = new Set(others.map((d) => d.color));
    return categoryColors.find((c) => !used.has(c)) ?? categoryColors[0];
  };
  const add = () =>
    onChange([
      ...value,
      { name: "", color: freeColor(value), countsAsProgress: false, globs: "", colorChosen: false, switchChosen: false },
    ]);
  const rename = (i: number, d: CategoryDraft, name: string) => {
    const same = broader.find((c) => c.name.trim().toLowerCase() === name.trim().toLowerCase());
    update(i, {
      name,
      color: d.colorChosen ? d.color : (same?.color ?? freeColor(value.filter((_, j) => j !== i))),
      countsAsProgress: d.switchChosen ? d.countsAsProgress : (same?.countsAsProgress ?? false),
    });
  };

  return (
    <fieldset className="@container flex flex-col gap-3" aria-describedby={control["aria-describedby"]}>
      <legend className="text-sm leading-none font-medium">{label}</legend>
      <p id={`${id}-help`} className="text-sm text-muted-foreground">
        {description}
      </p>
      {value.length > 0 ? (
        <ul className="flex flex-col gap-3">
          {value.map((d, i) => (
            <li key={i} className="flex flex-col gap-3 rounded-lg border p-3">
              <div className="flex flex-col gap-3 @xl:flex-row @xl:items-end">
                <div className="flex min-w-0 flex-1 flex-col gap-2">
                  <Label htmlFor={`${id}-${i}-name`}>Name</Label>
                  <Input
                    id={`${id}-${i}-name`}
                    value={d.name}
                    onChange={(e) => rename(i, d, e.target.value)}
                    onBlur={onBlur}
                    autoComplete="off"
                    aria-invalid={d.name.trim() === "" && error ? true : undefined}
                  />
                </div>
                <ColorPicker
                  label={`Colour of ${d.name.trim() || "the new category"}`}
                  value={d.color}
                  onChange={(color) => update(i, { color, colorChosen: true })}
                />
              </div>
              <div className="flex flex-col gap-2">
                <Label htmlFor={`${id}-${i}-globs`}>Globs</Label>
                <Textarea
                  id={`${id}-${i}-globs`}
                  value={d.globs}
                  onChange={(e) => update(i, { globs: e.target.value })}
                  onBlur={onBlur}
                  rows={4}
                  spellCheck={false}
                  autoComplete="off"
                  className="font-mono text-sm"
                />
              </div>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-2">
                  <Switch
                    id={`${id}-${i}-progress`}
                    checked={d.countsAsProgress}
                    onCheckedChange={(on) => update(i, { countsAsProgress: on, switchChosen: true })}
                  />
                  <Label htmlFor={`${id}-${i}-progress`}>Counts as progress</Label>
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  className="h-10"
                  onClick={() => onChange(value.filter((_, j) => j !== i))}
                  aria-label={`Remove the category ${d.name.trim() || "without a name"}`}
                >
                  <Trash2 aria-hidden />
                  Remove
                </Button>
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      <p className="text-sm text-muted-foreground">
        Globs follow the same .gitignore rules as the ignore globs, one per line. With "Counts as progress" on, a
        category's unviewed files fill the progress in its colour right away and stay out of the lines left and the
        time estimate. With it off, they count like any other file you still have to view.
      </p>
      <FieldError id={id} error={error} />
      <div>
        <Button type="button" variant="outline" className="h-10" onClick={add}>
          <Plus aria-hidden />
          Add category
        </Button>
      </div>
    </fieldset>
  );
}

/**
 * The swatch picker: Radix's radio group (arrow keys move between the
 * swatches), one round swatch per palette tone, the chosen one ringed and
 * checked.
 */
function ColorPicker({ label, value, onChange }: { label: string; value: string; onChange: (color: string) => void }) {
  return (
    <RadioGroup.Root
      aria-label={label}
      value={asCategoryColor(value)}
      onValueChange={onChange}
      orientation="horizontal"
      className="flex flex-wrap gap-1"
    >
      {categoryColors.map((c) => (
        <RadioGroup.Item
          key={c}
          value={c}
          aria-label={categoryColorLabels[c]}
          title={categoryColorLabels[c]}
          className="group flex size-10 items-center justify-center rounded-full outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
        >
          <span
            className={cn(
              "flex size-7 items-center justify-center rounded-full ring-offset-2 ring-offset-background transition-shadow",
              categoryBg[c],
              "group-data-[state=checked]:ring-2 group-data-[state=checked]:ring-foreground",
            )}
          >
            <RadioGroup.Indicator>
              <Check className="size-4 text-background" strokeWidth={3} aria-hidden />
            </RadioGroup.Indicator>
          </span>
        </RadioGroup.Item>
      ))}
    </RadioGroup.Root>
  );
}
