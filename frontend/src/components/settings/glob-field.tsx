import { Label } from "@/components/ui/label";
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
 * the globs follow.
 */
export function GlobField({
  id,
  label,
  value,
  onChange,
  onBlur,
  error,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (text: string) => void;
  onBlur: () => void;
  error?: string;
}) {
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Textarea
        id={id}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onBlur={onBlur}
        rows={8}
        spellCheck={false}
        autoComplete="off"
        className="font-mono text-sm"
        aria-invalid={error ? true : undefined}
        aria-describedby={`${id}-help${error ? ` ${id}-error` : ""}`}
      />
      <p id={`${id}-help`} className="text-sm text-muted-foreground">
        One glob per line. Files that match are left out of the counts. Patterns follow .gitignore rules:{" "}
        <code>**</code> only works as a whole path segment, character classes negate with <code>^</code> rather
        than <code>!</code>, and braces are not supported.
      </p>
      {error ? (
        <p id={`${id}-error`} className="text-sm text-danger">
          {error}
        </p>
      ) : null}
    </div>
  );
}
