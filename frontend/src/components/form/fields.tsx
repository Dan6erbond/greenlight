import type { LucideIcon } from "lucide-react";
import type { ComponentProps } from "react";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useFieldContext } from "./context";
import { FieldLayout, useFieldControl } from "./field-layout";

/** A line of text. Further props go to the input. */
export function TextField({ label, ...props }: { label: string } & ComponentProps<typeof Input>) {
  const { field, error, control } = useFieldControl<string>(false);
  return (
    <FieldLayout id={control.id} label={label} error={error}>
      <Input
        {...props}
        {...control}
        value={field.state.value}
        onChange={(e) => field.handleChange(e.target.value)}
        onBlur={field.handleBlur}
      />
    </FieldLayout>
  );
}

/** A whole number, NaN while the input is empty, with its unit behind it. */
export function NumberField({ label, unit, help, min }: { label: string; unit?: string; help?: string; min?: number }) {
  const { field, error, control } = useFieldControl<number>(help !== undefined);
  return (
    <FieldLayout id={control.id} label={label} help={help} error={error}>
      <div className="flex items-center gap-2">
        <Input
          {...control}
          type="number"
          inputMode="numeric"
          min={min}
          step={1}
          className="h-10 w-32"
          value={Number.isNaN(field.state.value) ? "" : field.state.value}
          onChange={(e) => field.handleChange(e.target.valueAsNumber)}
          onBlur={field.handleBlur}
        />
        {unit ? <span className="text-sm text-muted-foreground">{unit}</span> : null}
      </div>
    </FieldLayout>
  );
}

/** Only the switch: the forms place its label and help differently, so they bring their own. */
export function SwitchField(props: ComponentProps<typeof Switch>) {
  const field = useFieldContext<boolean>();
  return <Switch {...props} checked={field.state.value} onCheckedChange={field.handleChange} />;
}

/** One of several options, in a select. */
export function SelectField({
  label,
  help,
  options,
}: {
  label: string;
  help: string;
  options: readonly { value: string; label: string }[];
}) {
  const { field, error, control } = useFieldControl<string>(true);
  return (
    <FieldLayout id={control.id} label={label} help={help} error={error}>
      <Select value={field.state.value} onValueChange={field.handleChange}>
        <SelectTrigger {...control} className="h-10 w-full">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {options.map((o) => (
            <SelectItem key={o.value} value={o.value}>
              {o.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </FieldLayout>
  );
}

/**
 * One of a few options, all visible as segments. They keep their full text:
 * they share the row while they fit and wrap onto a second row when they do
 * not.
 */
export function ToggleField({
  label,
  help,
  options,
}: {
  label: string;
  help: string;
  options: readonly { value: string; label: string; icon?: LucideIcon }[];
}) {
  const { field, error, control } = useFieldControl<string>(true);
  return (
    <FieldLayout id={control.id} label={label} group help={help} error={error}>
      <ToggleGroup
        type="single"
        variant="outline"
        spacing={1}
        value={field.state.value}
        onValueChange={(v) => {
          if (v) field.handleChange(v);
        }}
        aria-labelledby={`${control.id}-label`}
        className="w-full flex-wrap"
      >
        {options.map(({ value, label, icon: Icon }) => (
          <ToggleGroupItem key={value} value={value} className="h-10 flex-1 basis-auto">
            {Icon ? <Icon aria-hidden /> : null}
            {label}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
    </FieldLayout>
  );
}
