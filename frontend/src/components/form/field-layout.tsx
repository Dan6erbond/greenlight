import { type ReactNode, useId } from "react";
import { Label } from "@/components/ui/label";
import { useFieldContext } from "./context";

/**
 * The layout of a labelled field against the width of the surrounding
 * container (the sheet's form body, the add-repo dialog): label above the
 * control when narrow, a label column beside it once there is room. In a form
 * that is not in a container the label always stays above.
 */
export const fieldRow = "grid grid-cols-1 content-start gap-2 @lg:grid-cols-[8rem_minmax(0,1fr)] @lg:gap-x-4";
export const fieldLabel = "self-start @lg:pt-2.5";
export const fieldBody = "flex min-w-0 flex-col gap-2";

/** The field from the context with its error text and the attributes that tie its control to its label, help and error. */
export function useFieldControl<T>(hasHelp: boolean) {
  const field = useFieldContext<T>();
  const id = useId();
  const error = field.state.meta.errors.map((e) => e?.message).join(" ");
  const describedBy = [hasHelp && `${id}-help`, error && `${id}-error`].filter(Boolean).join(" ");
  return {
    field,
    error,
    control: { id, "aria-invalid": error ? true : undefined, "aria-describedby": describedBy || undefined },
  };
}

/** A field's error, under the id useFieldControl refers to. */
export function FieldError({ id, error }: { id: string; error: string }) {
  return error ? (
    <p id={`${id}-error`} className="text-sm text-danger">
      {error}
    </p>
  ) : null;
}

/**
 * A field's label, control, help and error. The label belongs to the control
 * with the given id; a `group` of controls names itself after `<id>-label`.
 */
export function FieldLayout({
  id,
  label,
  group = false,
  help,
  error,
  children,
}: {
  id: string;
  label: string;
  group?: boolean;
  help?: ReactNode;
  error: string;
  children: ReactNode;
}) {
  return (
    <div className={fieldRow}>
      <Label {...(group ? { id: `${id}-label` } : { htmlFor: id })} className={fieldLabel}>
        {label}
      </Label>
      <div className={fieldBody}>
        {children}
        {help ? (
          <p id={`${id}-help`} className="text-sm text-muted-foreground">
            {help}
          </p>
        ) : null}
        <FieldError id={id} error={error} />
      </div>
    </div>
  );
}
