import { useForm } from "@tanstack/react-form";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RotateCcw, TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import {
  type AppSettings,
  appSettingsQuery,
  errorMessage,
  restoreDefaultIgnoreGlobsMutation,
  saveAppSettingsMutation,
  settingsKeys,
} from "@/lib/api";
import { CategoryEditor, categoriesFromDrafts, categoryDrafts, categoryDraftsSchema } from "./category-editor";
import { GlobField, globsFromText } from "./glob-field";

// The limits the Go store enforces (internal/store/types.go).
const maxReadingPace = 100_000;
const minRefreshMinutes = 2;
const maxRefreshMinutes = 1440;

const reviewSchema = z.object({
  readingPace: z
    .number({ error: "Enter the lines you read per hour." })
    .int("Enter a whole number of lines.")
    .min(1, "The reading pace must be at least 1 line per hour.")
    .max(maxReadingPace, `The reading pace can be at most ${maxReadingPace.toLocaleString()} lines per hour.`),
  refreshMinutes: z
    .number({ error: "Enter the minutes between refreshes." })
    .int("Enter a whole number of minutes.")
    .min(minRefreshMinutes, `Refresh at most every ${minRefreshMinutes} minutes, to stay within the forges' rate limits.`)
    .max(maxRefreshMinutes, "Refresh at least once a day."),
  globs: z.string(),
  categories: categoryDraftsSchema,
});

/**
 * The app settings that shape the dashboards: the reading pace behind the
 * time estimate, the background refresh interval and the app-wide ignore
 * globs with "restore shipped defaults".
 */
export function ReviewSection() {
  const settings = useQuery(appSettingsQuery);
  return (
    <Card>
      <CardHeader>
        <CardTitle>Dashboards</CardTitle>
        <CardDescription>How Greenlight counts, estimates and refreshes on every dashboard.</CardDescription>
      </CardHeader>
      <CardContent>
        {settings.isPending ? (
          <Skeleton className="h-64" />
        ) : settings.isError ? (
          <p role="alert" className="flex items-start gap-2 text-sm text-danger">
            <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
            The settings could not be loaded: {errorMessage(settings.error)}
          </p>
        ) : (
          <ReviewForm initial={settings.data} />
        )}
      </CardContent>
    </Card>
  );
}

function valuesOf(s: AppSettings) {
  return {
    readingPace: s.readingPaceLinesPerHour,
    refreshMinutes: s.refreshIntervalMinutes,
    globs: s.ignoreGlobs.join("\n"),
    categories: categoryDrafts(s.categories),
  };
}

function ReviewForm({ initial }: { initial: AppSettings }) {
  const client = useQueryClient();
  const save = useMutation(saveAppSettingsMutation);
  const restore = useMutation(restoreDefaultIgnoreGlobsMutation);
  const form = useForm({
    defaultValues: valuesOf(initial),
    validators: { onSubmit: reviewSchema },
    onSubmit: async ({ value, formApi }) => {
      // The theme changes on its own (profile menu, Appearance), so the
      // latest stored one is kept.
      const current = client.getQueryData<AppSettings>(settingsKeys.app) ?? initial;
      try {
        const saved = await save.mutateAsync({
          ...current,
          readingPaceLinesPerHour: value.readingPace,
          refreshIntervalMinutes: value.refreshMinutes,
          ignoreGlobs: globsFromText(value.globs),
          categories: categoriesFromDrafts(value.categories),
        });
        formApi.reset(valuesOf(saved));
        toast.success("Settings saved");
      } catch (error) {
        toast.error("The settings could not be saved", { description: errorMessage(error) });
      }
    },
  });

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void form.handleSubmit();
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <form.Field name="readingPace">
          {(field) => (
            <NumberField
              id="reading-pace"
              label="Reading pace"
              unit="lines per hour"
              help="The time estimate divides the lines left to review by this pace."
              value={field.state.value}
              onChange={field.handleChange}
              onBlur={field.handleBlur}
              error={field.state.meta.errors.map((e) => e?.message).join(" ")}
            />
          )}
        </form.Field>
        <form.Field name="refreshMinutes">
          {(field) => (
            <NumberField
              id="refresh-interval"
              label="Background refresh"
              unit="minutes"
              help={`How often an open dashboard syncs while the window is visible; at least every ${minRefreshMinutes} minutes.`}
              value={field.state.value}
              onChange={field.handleChange}
              onBlur={field.handleBlur}
              error={field.state.meta.errors.map((e) => e?.message).join(" ")}
            />
          )}
        </form.Field>
      </div>
      <Separator />
      <form.Field name="globs">
        {(field) => (
          <GlobField
            id="app-globs"
            label="Ignore globs on every repo"
            value={field.state.value}
            onChange={field.handleChange}
            onBlur={field.handleBlur}
          />
        )}
      </form.Field>
      <Separator />
      <form.Field name="categories">
        {(field) => (
          <CategoryEditor
            label="File categories on every repo"
            description="Dashboards and repos can add globs to these categories, by using the same name, or add their own."
            value={field.state.value}
            onChange={field.handleChange}
            onBlur={field.handleBlur}
            error={field.state.meta.errors.map((e) => e?.message).join(" ") || undefined}
          />
        )}
      </form.Field>
      <form.Subscribe selector={(s) => [s.isSubmitting, s.isDirty] as const}>
        {([submitting, dirty]) => (
          <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-between">
            <Button
              type="button"
              variant="outline"
              className="h-10"
              disabled={restore.isPending || dirty}
              title={dirty ? "Save or undo your changes first" : undefined}
              onClick={() =>
                restore.mutate(undefined, {
                  onSuccess: (res) => {
                    form.reset(valuesOf(res.settings));
                    toast.success(
                      res.added === 0
                        ? "Every shipped default is already there"
                        : res.added === 1
                          ? "1 shipped default added"
                          : `${res.added} shipped defaults added`,
                    );
                  },
                  onError: (e) => toast.error("The defaults could not be restored", { description: errorMessage(e) }),
                })
              }
            >
              <RotateCcw aria-hidden />
              Restore shipped defaults
            </Button>
            <Button type="submit" className="h-10" disabled={submitting || !dirty}>
              Save
            </Button>
          </div>
        )}
      </form.Subscribe>
    </form>
  );
}

function NumberField({
  id,
  label,
  unit,
  help,
  value,
  onChange,
  onBlur,
  error,
}: {
  id: string;
  label: string;
  unit: string;
  help: string;
  value: number;
  onChange: (v: number) => void;
  onBlur: () => void;
  error: string;
}) {
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{label}</Label>
      <div className="flex items-center gap-2">
        <Input
          id={id}
          type="number"
          inputMode="numeric"
          step={1}
          className="h-10 w-32"
          value={Number.isNaN(value) ? "" : value}
          onChange={(e) => onChange(e.target.valueAsNumber)}
          onBlur={onBlur}
          aria-invalid={error ? true : undefined}
          aria-describedby={`${id}-help${error ? ` ${id}-error` : ""}`}
        />
        <span className="text-sm text-muted-foreground">{unit}</span>
      </div>
      <p id={`${id}-help`} className="text-sm text-muted-foreground">
        {help}
      </p>
      {error ? (
        <p id={`${id}-error`} className="text-sm text-danger">
          {error}
        </p>
      ) : null}
    </div>
  );
}
