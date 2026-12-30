import { createFormHook } from "@tanstack/react-form";
import { CategoryEditor } from "@/components/settings/category-editor";
import { GlobField } from "@/components/settings/glob-field";
import { fieldContext, formContext } from "./context";
import { NumberField, SelectField, SwitchField, TextField, ToggleField } from "./fields";
import { Form, SubmitButton } from "./parts";

/**
 * The form hook of every form in Greenlight. The shared fields are on the
 * field that `form.AppField` passes to its children, the shared form parts on
 * the form itself, to be rendered inside `form.AppForm`.
 */
export const { useAppForm, withForm, withFieldGroup } = createFormHook({
  fieldContext,
  formContext,
  fieldComponents: { TextField, NumberField, SwitchField, SelectField, ToggleField, GlobField, CategoryEditor },
  formComponents: { Form, SubmitButton },
});
