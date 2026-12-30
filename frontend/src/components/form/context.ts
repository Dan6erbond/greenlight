import { createFormHookContexts } from "@tanstack/react-form";

/** The contexts through which app-form.ts hands the field and the form to the shared form components. */
export const { fieldContext, formContext, useFieldContext, useFormContext } = createFormHookContexts();
