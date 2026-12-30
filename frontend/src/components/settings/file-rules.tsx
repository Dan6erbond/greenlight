import type { ReactNode } from "react";
import { z } from "zod";
import { withFieldGroup } from "@/components/form/app-form";
import type { Category } from "@/lib/api";
import { categoriesFromDrafts, categoryDrafts, categoryDraftsSchema } from "./category-editor";
import { globsFromText } from "./glob-field";

/** The file rules of the app or of a repo, as FileRulesFields edits them. */
export const fileRulesSchema = z.object({ globs: z.string(), categories: categoryDraftsSchema });

type FileRules = z.infer<typeof fileRulesSchema>;

/** Stored ignore globs and categories as the group's values. */
export function fileRulesOf(s: { ignoreGlobs: string[]; categories: Category[] }): FileRules {
  return { globs: s.ignoreGlobs.join("\n"), categories: categoryDrafts(s.categories) };
}

/** The group's values as the ignore globs and categories to save. */
export function fileRulesToSave(v: FileRules) {
  return { ignoreGlobs: globsFromText(v.globs), categories: categoriesFromDrafts(v.categories) };
}

/**
 * The ignore globs and the file categories, which the app settings and the
 * repo settings share. `scope` ends both labels ("on every repo"), `broader`
 * is the category editor's, and `layout` places the two fields in the form.
 */
export const FileRulesFields = withFieldGroup({
  defaultValues: { globs: "", categories: [] } as FileRules,
  props: {} as {
    scope: string;
    categoriesDescription: string;
    broader?: Category[];
    layout: (globs: ReactNode, categories: ReactNode) => ReactNode;
  },
  render: ({ group, scope, categoriesDescription, broader, layout }) =>
    layout(
      <group.AppField name="globs">{(field) => <field.GlobField label={`Ignore globs ${scope}`} />}</group.AppField>,
      <group.AppField name="categories">
        {(field) => (
          <field.CategoryEditor
            label={`File categories ${scope}`}
            description={categoriesDescription}
            broader={broader}
          />
        )}
      </group.AppField>,
    ),
});
