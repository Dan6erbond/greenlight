import { FieldLayout, useFieldControl } from "@/components/form/field-layout";
import { Textarea } from "@/components/ui/textarea";

/** Splits the text of a glob field into globs, one per line, without empty lines. */
export function globsFromText(text: string): string[] {
  return text
    .split(/\r?\n/)
    .map((g) => g.trim())
    .filter((g) => g !== "");
}

/**
 * A list of ignore globs edited as text, one glob per line, with the rules
 * the globs follow. A field component of useAppForm.
 */
export function GlobField({ label }: { label: string }) {
  const { field, error, control } = useFieldControl<string>(true);
  return (
    <FieldLayout
      id={control.id}
      label={label}
      error={error}
      help={
        <>
          One glob per line. Files that match are left out of the counts. Patterns follow .gitignore rules:{" "}
          <code>**</code> only works as a whole path segment, character classes negate with <code>^</code> rather
          than <code>!</code>, and braces are not supported.
        </>
      }
    >
      <Textarea
        {...control}
        value={field.state.value}
        onChange={(e) => field.handleChange(e.target.value)}
        onBlur={field.handleBlur}
        rows={8}
        spellCheck={false}
        autoComplete="off"
        className="font-mono text-sm"
      />
    </FieldLayout>
  );
}
