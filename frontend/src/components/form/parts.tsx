import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { useFormContext } from "./context";

/** The form element, which submits through TanStack Form. */
export function Form({ className, children }: { className?: string; children: ReactNode }) {
  const form = useFormContext();
  return (
    <form
      className={className}
      onSubmit={(e) => {
        e.preventDefault();
        void form.handleSubmit();
      }}
    >
      {children}
    </form>
  );
}

/** The submit button. It waits for a change to save, unless `allowUnchanged` is set. */
export function SubmitButton({ label = "Save", allowUnchanged = false }: { label?: string; allowUnchanged?: boolean }) {
  const form = useFormContext();
  return (
    <form.Subscribe selector={(s) => s.isSubmitting || (!allowUnchanged && !s.isDirty)}>
      {(disabled) => (
        <Button type="submit" className="h-10" disabled={disabled}>
          {label}
        </Button>
      )}
    </form.Subscribe>
  );
}
