import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSelector } from "@tanstack/react-store";
import { RotateCcw, TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { z } from "zod";
import { useAppForm } from "@/components/form/app-form";
import { changedFields, useStoredDefaults } from "@/components/form/stored";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import {
  type AppSettings,
  appSettingsQuery,
  errorMessage,
  restoreDefaultIgnoreGlobsMutation,
  saveAppSettingsMutation,
} from "@/lib/api";
import { FileRulesFields, fileRulesOf, fileRulesSchema, fileRulesToSave } from "./file-rules";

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
  files: fileRulesSchema,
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
    files: fileRulesOf(s),
  };
}

/** What the form saves of the app settings. */
function toSave(v: ReturnType<typeof valuesOf>) {
  return {
    readingPaceLinesPerHour: v.readingPace,
    refreshIntervalMinutes: v.refreshMinutes,
    ...fileRulesToSave(v.files),
  };
}

function ReviewForm({ initial }: { initial: AppSettings }) {
  const client = useQueryClient();
  const save = useMutation(saveAppSettingsMutation);
  const restore = useMutation(restoreDefaultIgnoreGlobsMutation);
  const defaults = useStoredDefaults(valuesOf(initial));
  const form = useAppForm({
    defaultValues: defaults.values,
    validators: { onSubmit: reviewSchema },
    onSubmit: async ({ value, formApi }) => {
      try {
        const latest = await client.fetchQuery({ ...appSettingsQuery, staleTime: 0 });
        const saved = await save.mutateAsync({ ...latest, ...changedFields(toSave(defaults.values), toSave(value)) });
        formApi.reset(valuesOf(saved));
        toast.success("Settings saved");
      } catch (error) {
        toast.error("The settings could not be saved", { description: errorMessage(error) });
      }
    },
  });
  defaults.follow(useSelector(form.store, (s) => s.isTouched));

  return (
    <form.AppForm>
      <form.Form className="flex flex-col gap-4">
        <div className="grid gap-4 sm:grid-cols-2">
          <form.AppField name="readingPace">
            {(field) => (
              <field.NumberField
                label="Reading pace"
                unit="lines per hour"
                help="The time estimate divides the lines left to review by this pace."
              />
            )}
          </form.AppField>
          <form.AppField name="refreshMinutes">
            {(field) => (
              <field.NumberField
                label="Background refresh"
                unit="minutes"
                help={`How often an open dashboard syncs while the window is visible; at least every ${minRefreshMinutes} minutes.`}
              />
            )}
          </form.AppField>
        </div>
        <Separator />
        <FileRulesFields
          form={form}
          fields="files"
          scope="on every repo"
          categoriesDescription="Dashboards and repos can add globs to these categories, by using the same name, or add their own."
          layout={(globs, categories) => (
            <>
              {globs}
              <Separator />
              {categories}
            </>
          )}
        />
        <form.Subscribe selector={(s) => s.isDirty}>
          {(dirty) => (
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
              <form.SubmitButton />
            </div>
          )}
        </form.Subscribe>
      </form.Form>
    </form.AppForm>
  );
}
