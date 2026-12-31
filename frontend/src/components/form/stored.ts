import { evaluate } from "@tanstack/react-form";
import { useState } from "react";

/**
 * The default values of a form over stored data, which another window or pane
 * can save too. They follow the stored values until the user touches the form
 * and then stay what the user started from, so that a save can tell what was
 * changed here (changedFields). TanStack Form also keeps a touched form's
 * values, but takes on new defaults, which then look like the user's changes.
 * Pass `follow` the form's isTouched on every render.
 */
export function useStoredDefaults<T>(stored: T) {
  const [values, setValues] = useState(stored);
  const follow = (touched: boolean) => {
    if (!touched && !evaluate(values, stored)) setValues(stored);
  };
  return { values, follow };
}

/**
 * The fields of `after` that differ from `before`. Spread over the latest
 * stored values, they save what was changed in a form and nothing else.
 */
export function changedFields<T extends object>(before: T, after: T): Partial<T> {
  const keys = Object.keys(after) as (keyof T)[];
  return Object.fromEntries(keys.filter((k) => !evaluate(before[k], after[k])).map((k) => [k, after[k]])) as Partial<T>;
}
